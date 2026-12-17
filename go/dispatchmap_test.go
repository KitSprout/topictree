package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"sort"
	"strconv"
	"testing"
)

// Every built-in word must have its case in dispatch, and every case word must
// be a built-in word: a word missing from the map is looked up as a
// user-defined command first, and a map word without a case falls through to
// that lookup too.
func TestDispatchCasesMatchCommands(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]bool{}
	for _, d := range file.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "dispatch" {
			continue
		}
		for _, stmt := range fn.Body.List {
			sw, ok := stmt.(*ast.SwitchStmt)
			if !ok {
				continue
			}
			if id, ok := sw.Tag.(*ast.Ident); !ok || id.Name != "cmd" {
				continue
			}
			for _, c := range sw.Body.List {
				for _, e := range c.(*ast.CaseClause).List {
					if lit, ok := e.(*ast.BasicLit); ok && lit.Kind == token.STRING {
						s, _ := strconv.Unquote(lit.Value)
						cases[s] = true
					}
				}
			}
		}
	}
	if len(cases) == 0 {
		t.Fatal("found no `switch cmd` in dispatch")
	}
	var noCase, notInMap []string
	for w := range commands {
		if !cases[w] {
			noCase = append(noCase, w)
		}
	}
	for w := range cases {
		if !commands[w] {
			notInMap = append(notInMap, w)
		}
	}
	sort.Strings(noCase)
	sort.Strings(notInMap)
	for _, w := range noCase {
		t.Errorf("a built-in word dispatch does not handle: %s (it would run as a user-defined command)", w)
	}
	for _, w := range notInMap {
		t.Errorf("dispatch handles a word the map does not name: %s (it is looked up as a user-defined command first)", w)
	}
}
