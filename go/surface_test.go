package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// The surface listing names what a caller and a store's files can meet. It is
// kept in testdata/surface.txt, so a new name or a changed wording shows in
// that file's diff. It holds:
//
//   - for the sources of format 2 (formatTwoFiles): every text they contain,
//     by the function or declaration it stands in: keys, accepted words,
//     patterns, problems, stop messages and what kinds prints;
//   - for the other sources: every text a `case` names or a comparison tests,
//     by function, which is where commands, sub-commands and options are read;
//   - the settings' defaults, the keys by place, and each problem's wording
//     with whether it stops writing commands;
//   - what each source of format 2 imports.
//
// To accept a change on purpose:
//
//	TT_UPDATE_SURFACE=1 go test -run TestSurface
func TestSurface(t *testing.T) {
	const golden = "testdata/surface.txt"
	got := surface(t)
	if os.Getenv("TT_UPDATE_SURFACE") == "1" {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	b, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("no surface listing (%v); write it with TT_UPDATE_SURFACE=1", err)
	}
	want := strings.ReplaceAll(string(b), "\r\n", "\n")
	if got == want {
		return
	}
	g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := 0; i < len(g) || i < len(w); i++ {
		a, b := "(nothing)", "(nothing)"
		if i < len(g) {
			a = g[i]
		}
		if i < len(w) {
			b = w[i]
		}
		if a != b {
			t.Fatalf("the surface changed at line %d of %s:\n  listed: %s\n  now:    %s\nIf the change is meant, update the listing with TT_UPDATE_SURFACE=1 and look at its diff.", i+1, golden, b, a)
		}
	}
}

// formatTwoFiles are the sources written or changed for format 2: every text
// in them is part of the surface (the ALERT, the journal's notes, the printed
// permission rules, the test switches among them). A new source of format 2
// is added here.
var formatTwoFiles = []string{"batch.go", "catalog.go", "chat.go", "chat_unix.go", "chat_windows.go", "check.go", "cmdcheck.go", "cmdconfirmed.go", "cmdfind.go", "cmdkinds.go", "cmdlist.go", "cmdproposal.go", "cmdread.go", "cmdrun.go", "cmdversion.go", "cmdwrite.go", "commands.go", "commit.go", "config.go", "help.go", "hooks.go",
	"copy.go", "done.go", "findwhere.go", "format3.go", "git.go", "gitcmd.go", "index.go", "indexfacts.go", "indexuse.go", "linkcheck.go", "lists.go", "listwrite.go", "lookups.go", "main.go", "modify.go", "names.go", "pages.go", "pagewrite.go", "pathtrust_unix.go", "pathtrust_windows.go", "pr.go", "prbranch.go", "problems.go", "proposal.go", "record.go", "recordfile.go", "routes.go", "rules.go", "scoped.go",
	"gone2.go", "reads3.go", "refuse.go", "resolve.go", "scancache.go", "settings.go", "setup.go", "skill_install.go", "skill_templates.go", "skills.go", "source.go", "stateneeds.go", "stdin.go", "stdin_other.go", "stdin_peek.go", "store.go", "stores.go", "sync.go", "tasks3.go", "totals.go", "treecheck.go", "write.go", "writes3.go"}

// The listing must not go stale silently: a format 2 source that is not named
// above would keep its texts out of it.
func TestSurfaceNamesTheFormatTwoSources(t *testing.T) {
	for _, f := range formatTwoFiles {
		if _, err := os.Stat(f); err != nil {
			t.Errorf("formatTwoFiles names %s: %v", f, err)
		}
	}
	// Every source is one of the earlier version's or one of format 2's: a new
	// source that is in neither list fails here, whatever it holds.
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		n := e.Name()
		if !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		if contains(formatTwoFiles, n) == contains(earlierFiles, n) {
			t.Errorf("%s must be named in exactly one of formatTwoFiles and earlierFiles, so its texts are listed", n)
		}
	}
}

// earlierFiles are the sources of the version before format 2 that it left
// as they were: the listing holds only the texts their code compares or names
// in a case.
var earlierFiles = []string{"key.go", "lock_unix.go", "lock_windows.go", "patterns.go", "worktree.go"}

// sharedProblems are the problems of a YAML form, which a record's header and
// topictree.yaml can both have.
var sharedProblems = []string{"alias", "anchor", "control", "documents", "duplicate", "key-form", "tag"}

// literals collects the texts of a source file: all of them when every is
// set, else those a case names or a comparison tests. They are grouped by the
// function or the declared name they stand in.
func literals(file *ast.File, every bool, into map[string][]string) {
	add := func(where string, e ast.Expr) {
		lit, ok := e.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return
		}
		s, err := strconv.Unquote(lit.Value)
		if err != nil || s == "" || contains(into[where], s) {
			return
		}
		into[where] = append(into[where], s)
	}
	walk := func(where string, root ast.Node) {
		ast.Inspect(root, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.BasicLit:
				if every {
					add(where, x)
				}
			case *ast.CaseClause:
				for _, e := range x.List {
					add(where, e)
				}
			case *ast.BinaryExpr:
				if x.Op == token.EQL || x.Op == token.NEQ {
					add(where, x.X)
					add(where, x.Y)
				}
			}
			return true
		})
	}
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			name := d.Name.Name
			if d.Recv != nil && len(d.Recv.List) == 1 {
				switch r := d.Recv.List[0].Type.(type) {
				case *ast.StarExpr:
					if id, ok := r.X.(*ast.Ident); ok {
						name = id.Name + "." + name
					}
				case *ast.Ident:
					name = r.Name + "." + name
				}
			}
			if d.Body != nil {
				walk(name, d.Body)
			}
		case *ast.GenDecl:
			if d.Tok == token.IMPORT {
				continue
			}
			for _, spec := range d.Specs {
				if vs, ok := spec.(*ast.ValueSpec); ok && len(vs.Names) > 0 {
					walk(vs.Names[0].Name, vs)
				}
			}
		}
	}
}

// onOneLine shows a text on one line of the listing.
func onOneLine(s string) string {
	s = strings.NewReplacer("\\", "\\\\", "\n", "\\n", "\t", "\\t", "\r", "\\r").Replace(s)
	// Any other control character as an escape, so that the listing stays a
	// text file whose diff git shows.
	var b strings.Builder
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			fmt.Fprintf(&b, "\\x%02x", r)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func surface(t *testing.T) string {
	var b strings.Builder
	section := func(title string) { fmt.Fprintf(&b, "\n== %s\n", title) }
	b.WriteString("The surface of topictree: see surface_test.go.\n")

	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(fi os.FileInfo) bool { return !strings.HasSuffix(fi.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	two, other := map[string][]string{}, map[string][]string{}
	imports := map[string][]string{}
	for _, pkg := range pkgs {
		for path, file := range pkg.Files {
			if contains(formatTwoFiles, path) {
				literals(file, true, two)
				for _, im := range file.Imports {
					imports[path] = append(imports[path], strings.Trim(im.Path.Value, `"`))
				}
			} else {
				literals(file, false, other)
			}
		}
	}
	list := func(m map[string][]string) {
		var names []string
		for n := range m {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			fmt.Fprintf(&b, "%s:\n", n)
			for _, s := range m[n] {
				fmt.Fprintf(&b, "    %s\n", onOneLine(s))
			}
		}
	}
	section("format 2 sources: every text, by function or declaration")
	list(two)
	section("other sources: the texts a case names or a comparison tests, by function")
	list(other)

	section("format 2 sources: imports")
	for _, f := range formatTwoFiles {
		sort.Strings(imports[f])
		fmt.Fprintf(&b, "%s: %s\n", f, strings.Join(imports[f], " "))
	}

	section("topictree.yaml: keys by place")
	for _, k := range []struct {
		place string
		keys  []string
	}{{"(top)", topKeys}, {"tree", treeKeys}, {"states[].<name>", stateKeys}, {"fields.<name>", fieldKeys3}, {"kinds.<name>", pageKindKeys},
		{"kinds.task", taskKindKeys3},
		{"kinds.<name>.entries[]", entryKeys}, {"paths.<path>", pathKeys3},
		{"operations", opKeys}, {"refuse", refuseKeys}, {"author", authorKeys}, {"reminders", reminderKeys}} {
		fmt.Fprintf(&b, "%s: %s\n", k.place, strings.Join(k.keys, " "))
	}

	section("topictree.yaml: the defaults")
	t.Setenv("TZ", "Etc/UTC")
	d := defaultSettings()
	fmt.Fprintf(&b, "format %d; language %s; commands %s; lists %s; levels %v; detail %v; sync %s\n", newestFormat, d.Language, d.Commands, d.Lists, d.Levels, d.Detail, d.Sync)
	fmt.Fprintf(&b, "states %v\n", d.States)
	fmt.Fprintf(&b, "operations delete=%s rename=%s move=%s; refuse secrets=%v personal_data=%v\n",
		d.Operations["delete"], d.Operations["rename"], d.Operations["move"], d.Refuse["secrets"], d.Refuse["personal_data"])
	fmt.Fprintf(&b, "todo kind %q; trailers %q; host %q; author %q %q; fields %d; kinds %d; paths %d\n",
		d.TodoKind, d.Trailers, d.Host, d.AuthorName, d.AuthorMail, len(d.Fields), len(d.Kinds), len(d.Paths))

	section("the help overview")
	b.WriteString(helpOverview())
	section("detailed help")
	b.WriteString(helpDetails(helpTable))
	section("general help")
	b.WriteString(helpDetails([]helpEntry{helpGeneral}))
	b.WriteString("\n" + helpExit + "\n")

	section("problems: code, whether it stops writing commands, what is wrong, how to fix it")
	var codes []string
	for c := range problemText {
		codes = append(codes, c)
	}
	sort.Strings(codes)
	for _, c := range codes {
		stops := "stops writing"
		switch {
		case strings.HasPrefix(c, "list-") || strings.HasPrefix(c, "rec-") || repairOnly[c]:
			stops = "listed for repair"
		case contains(sharedProblems, c):
			stops = "stops writing in topictree.yaml; listed for repair in a record"
		}
		fmt.Fprintf(&b, "%s (%s)\n    %s\n    Fix: %s\n", c, stops, problemText[c][0], problemText[c][1])
	}
	return b.String()
}

// A text that the listing would miss must be found by the walk: an option
// tested with == and a command named in a case.
func TestSurfaceFindsComparedTexts(t *testing.T) {
	src := `package p
func run(a string) {
	if a == "--json" || "find" != a {
	}
	switch a {
	case "kinds":
	}
	println("not listed for other sources")
}
var words = []string{"listed for format 2 only"}
`
	file, err := parser.ParseFile(token.NewFileSet(), "x.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	other, two := map[string][]string{}, map[string][]string{}
	literals(file, false, other)
	literals(file, true, two)
	if got := strings.Join(other["run"], " "); got != "--json find kinds" || len(other["words"]) != 0 {
		t.Errorf("compared and case texts: %q %v", got, other)
	}
	if got := strings.Join(two["run"], "|"); got != "--json|find|kinds|not listed for other sources" || len(two["words"]) != 1 {
		t.Errorf("every text: %q %v", got, two)
	}
}
