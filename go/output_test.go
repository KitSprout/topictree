package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// captureStd points the call's output, its errors and say at buffers for the
// test, and puts them back afterwards.
func captureStd(t *testing.T) (out, errOut *bytes.Buffer) {
	t.Helper()
	was := std
	out, errOut = &bytes.Buffer{}, &bytes.Buffer{}
	std = output{out: out, err: errOut, say: out}
	t.Cleanup(func() { std = was })
	return out, errOut
}

// Every text a call prints goes through std (output.go), so the logs and the
// terminal's emphasis can attach in one place. Allowed besides output.go: a
// child process's wiring (an assignment to its Stdin, Stdout or Stderr, or
// those keys in a composite literal) and terminal checks (.Stat(), .Fd()).
func TestWritesGoThroughStd(t *testing.T) {
	var files []string
	_ = filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (p == "vendor" || p == "testdata" || p == "assistant") {
			return filepath.SkipDir
		}
		if !d.IsDir() && strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") && p != "output.go" {
			files = append(files, p)
		}
		return nil
	})
	fset := token.NewFileSet()
	for _, f := range files {
		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		allowed := map[ast.Node]bool{}
		logName := "" // the name the standard logger is imported under, if it is
		for _, im := range file.Imports {
			if im.Path.Value == `"log"` {
				logName = "log"
				if im.Name != nil {
					logName = im.Name.Name
				}
			}
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.AssignStmt:
				for i, l := range x.Lhs {
					if sel, ok := l.(*ast.SelectorExpr); ok && isChildWire(sel.Sel.Name) && i < len(x.Rhs) {
						allowed[x.Rhs[i]] = true
					}
				}
			case *ast.KeyValueExpr:
				if id, ok := x.Key.(*ast.Ident); ok && isChildWire(id.Name) {
					allowed[x.Value] = true
				}
			case *ast.CallExpr:
				if sel, ok := x.Fun.(*ast.SelectorExpr); ok && (sel.Sel.Name == "Stat" || sel.Sel.Name == "Fd") {
					allowed[sel.X] = true
				}
			}
			return true
		})
		ast.Inspect(file, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkg, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			bad := pkg.Name == "os" && (sel.Sel.Name == "Stdout" || sel.Sel.Name == "Stderr") && !allowed[sel] ||
				pkg.Name == "fmt" && (sel.Sel.Name == "Print" || sel.Sel.Name == "Printf" || sel.Sel.Name == "Println") ||
				logName != "" && pkg.Name == logName && sel.Sel.Name != "New" // the standard logger writes to stderr
			if bad {
				t.Errorf("%s: %s.%s: write through std.out / std.err (go/output.go)", fset.Position(sel.Pos()), pkg.Name, sel.Sel.Name)
			}
			return true
		})
	}
}

func isChildWire(name string) bool { return name == "Stdin" || name == "Stdout" || name == "Stderr" }

func TestSayIntoRestores(t *testing.T) {
	out, _ := captureStd(t)
	var x bytes.Buffer
	restore := std.sayInto(&x)
	say("hi")
	restore()
	if x.String() != "hi\n" {
		t.Errorf("sayInto's writer got %q", x.String())
	}
	if std.say != io.Writer(out) {
		t.Errorf("say not restored")
	}
}

// A proposal's dry rebuild prints nothing, and say is put back after it,
// whether the command finished or refused.
func TestBuildNowRestoresSay(t *testing.T) {
	out, errOut := captureStd(t)
	for _, args := range [][]string{{"version"}, {"chat"}} {
		buildNow(&proposal{id: "p1", args: args})
		if std.say != io.Writer(out) {
			t.Errorf("%v: say not restored", args)
		}
	}
	if out.Len() != 0 || errOut.Len() != 0 {
		t.Errorf("the dry rebuild printed %q, on stderr %q", out.String(), errOut.String())
	}
}
