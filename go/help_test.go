package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// sourceOptions returns every option topictree's own parsers compare an
// argument with, by source file: the literals of case clauses, == and !=
// comparisons, map indexes (o.has["--x"]), the option lists given to
// parseWrite and the variables that hold them (…Options, takes). gitcmd.go
// is left out: the options it lets through are git's own, and the help names
// them as git's.
func sourceOptions(t *testing.T) map[string][]string {
	t.Helper()
	re := regexp.MustCompile(`^--[a-z][a-z-]*`)
	seen := map[string][]string{}
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "gitcmd.go" {
			continue
		}
		af, err := parser.ParseFile(token.NewFileSet(), f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(af, func(n ast.Node) bool {
			var lits []ast.Node
			collect := func(root ast.Node) {
				ast.Inspect(root, func(m ast.Node) bool {
					if _, ok := m.(*ast.BasicLit); ok {
						lits = append(lits, m)
					}
					return true
				})
			}
			switch x := n.(type) {
			case *ast.CaseClause:
				for _, e := range x.List {
					lits = append(lits, e)
				}
			case *ast.BinaryExpr:
				if x.Op == token.EQL || x.Op == token.NEQ {
					lits = append(lits, x.X, x.Y)
				}
			case *ast.IndexExpr:
				lits = append(lits, x.Index)
			case *ast.CallExpr:
				if id, ok := x.Fun.(*ast.Ident); ok && id.Name == "parseWrite" && len(x.Args) > 1 {
					collect(x.Args[1])
				}
			case *ast.ValueSpec:
				for i, nm := range x.Names {
					if strings.HasSuffix(nm.Name, "Options") && i < len(x.Values) {
						collect(x.Values[i])
					}
				}
			case *ast.AssignStmt:
				for i, l := range x.Lhs {
					if id, ok := l.(*ast.Ident); ok && id.Name == "takes" && i < len(x.Rhs) {
						collect(x.Rhs[i])
					}
				}
			}
			for _, e := range lits {
				b, ok := e.(*ast.BasicLit)
				if !ok || b.Kind != token.STRING {
					continue
				}
				s, _ := strconv.Unquote(b.Value)
				if m := re.FindString(s); m != "" && (s == m || strings.HasPrefix(s, m+" ")) {
					seen[m] = append(seen[m], f)
				}
			}
			return true
		})
	}
	return seen
}

// fg01: every command and every option topictree takes is in the help
// (complete help for every command); a new option
// without a help line fails here.
func TestHelpComplete(t *testing.T) {
	lines := strings.Split(helpText, "\n")
	for c := range commands {
		switch c {
		case "hook", "--version", "--help", "-h":
			continue // hook is git's; the others are spellings of version and help
		}
		if len(helpEntries(lines, []string{c})) == 0 {
			t.Errorf("the help has no entry for %s", c)
		}
	}
	opts := sourceOptions(t)
	if len(opts) < 30 {
		t.Fatalf("only %d options found in the sources: the collection is broken", len(opts))
	}
	var missing []string
	for o, files := range opts {
		switch o {
		case "--help", "--version":
			continue // the commands' other spellings
		}
		if !regexp.MustCompile(regexp.QuoteMeta(o) + `\b`).MatchString(helpText) {
			missing = append(missing, o+" ("+strings.Join(files, ", ")+")")
		}
	}
	sort.Strings(missing)
	for _, m := range missing {
		t.Errorf("an option the code takes is not in the help: %s", m)
	}
	// The old names are gone from the help.
	for _, old := range []string{"topictree decide", "topictree note", "topictree todo", "topictree topics", "topictree kinds", "topictree set ", "topictree done", "topictree tests", "entry add", "--closed", "--key", "--state <s>"} {
		if strings.Contains(helpText, old) {
			t.Errorf("the help still names %q", old)
		}
	}
}

// fg03: help <words> finds each form of an entry: forms after " | ", a word
// such as rename|merge, and the words after an option group in brackets.
func TestHelpForms(t *testing.T) {
	lines := strings.Split(helpText, "\n")
	for _, c := range []struct{ words, want string }{
		{"topic merge", "  topictree topic rename|merge "},
		{"topic rename", "  topictree topic rename|merge "},
		{"topic list", "  topictree topic list "},
		{"pr list", "  topictree pr create "},
		{"pr drop", "  topictree pr create "},
		{"git status", "  topictree git "},
		{"git commit", "  topictree git "},
		{"git worktree", "  topictree git "},
		{"worktree remove", "  topictree worktree add "},
		{"sync off", "  topictree sync off "},
		{"setup key", "  topictree setup key "},
		{"skill copy", "  topictree skill copy "},
		{"discard", "  topictree confirm "},
		{"add task", "  topictree add task "},
		{"add note", "  topictree add note "},
		{"add decision", "  topictree add decision "},
		{"add <kind>", "  topictree add <kind> "},
		{"value add", "  topictree value add <field or list file> "},
		{"entry", "  topictree entry <page id> "},
		{"checkin", "  topictree checkin "},
		{"check changes", "  topictree check changes "},
		{"repair", "  topictree repair "},
		{"status", "  topictree status "},
		{"commands", "  topictree commands [<word>] "},
	} {
		out := helpEntries(lines, strings.Fields(c.words))
		if len(out) == 0 || !strings.HasPrefix(out[0], c.want) {
			t.Errorf("help %s: got %q, want an entry starting %q", c.words, out, c.want)
		}
	}
	if out := helpEntries(lines, []string{"update"}); !strings.Contains(strings.Join(out, "\n"), updateEntryUsage) {
		t.Errorf("help update: missing the entry form in %q", out)
	}
	for _, c := range []struct{ word, phrase string }{
		{"confirm", "proposed write or user-defined command"},
		{"status", "command proposals"},
		{"check", "repository and local commands files"},
		{"check", "working-copy command definition errors"},
		{"batch", "user-defined commands are refused"},
		{"commands", "propose repository command versions"},
		{"help", "topictree help <word>"},
		{"help", "usage and examples include --store"},
		{"setup claude", "ask rule for edits to the local commands.yaml"},
	} {
		if out := helpEntries(lines, strings.Fields(c.word)); !strings.Contains(strings.Join(out, "\n"), c.phrase) {
			t.Errorf("help %s: missing %q in %q", c.word, c.phrase, out)
		}
	}
	// Words from an option group or the description are no command.
	for _, w := range [][]string{{"--amends"}, {"now", "open"}} {
		if out := helpEntries(lines, w); len(out) > 0 {
			t.Errorf("help %s finds %q: not a command form", strings.Join(w, " "), out)
		}
	}
	for _, old := range []string{"decide", "note", "todo", "kinds", "done", "set", "topics", "tests"} {
		if out := helpEntries(lines, []string{old}); len(out) > 0 {
			t.Errorf("help %s finds %q: an old name", old, out)
		}
	}
}

// fg08: the documents name only commands that exist: every `topictree <word>`
// in code spans and code blocks of the READMEs, the guide, the development
// notes, the skill and the data repository's starting files (topictree.yaml
// and topictree/<id> branches aside).
func TestDocsNameKnownCommands(t *testing.T) {
	var docs []string
	for _, g := range []string{"../README*.md", "../docs/*.md", "assistant/core/*.md", "assistant/templates/*.md", "../template/*.md", "../template/docs/*.md"} {
		m, _ := filepath.Glob(g)
		docs = append(docs, m...)
	}
	if len(docs) < 10 {
		t.Fatalf("only %d documents found", len(docs))
	}
	span := regexp.MustCompile("`[^`\n]*`")
	word := regexp.MustCompile(`(?:^|[^\w./-])topictree ([a-z-]+)`)
	removed := regexp.MustCompile(`topictree (decide|note|todo|topics|kinds|set|done|tests|page|import)\b|\bentry add\b|init --claude|init --key|topic add [^\n]*--closed|TOPICTREE_COPY`)
	for _, d := range docs {
		b, err := os.ReadFile(d)
		if err != nil {
			t.Fatal(err)
		}
		var code []string
		inBlock := false
		for _, l := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(strings.TrimSpace(l), "```") {
				inBlock = !inBlock
				continue
			}
			if inBlock {
				code = append(code, l)
				continue
			}
			code = append(code, span.FindAllString(l, -1)...)
		}
		// Removed forms are found in the prose too.
		if m := removed.FindString(string(b)); m != "" {
			t.Errorf("%s names a removed form: %q", d, m)
		}
		for _, c := range code {
			for _, m := range word.FindAllStringSubmatch(c, -1) {
				if !commands[m[1]] || m[1] == "hook" {
					t.Errorf("%s names topictree %s, which is no command: %s", d, m[1], strings.TrimSpace(c))
				}
			}
		}
	}
}
