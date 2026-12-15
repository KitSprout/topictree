package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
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

// A new command or option must be covered by detailed help.
func TestHelpComplete(t *testing.T) {
	for c := range commands {
		switch c {
		case "hook", "--version", "--help", "-h":
			continue // hook is git's; the others are spellings of version and help
		}
		if len(helpEntries([]string{c})) == 0 {
			t.Errorf("the help has no entry for %s", c)
		}
	}
	opts := sourceOptions(t)
	if len(opts) < 30 {
		t.Fatalf("only %d options found in the sources: the collection is broken", len(opts))
	}
	explained := map[string]bool{}
	for _, entry := range append(slices.Clone(helpTable), helpGeneral) {
		for _, option := range entry.Options {
			for name := range strings.SplitSeq(option.Name, "|") {
				explained[name] = strings.TrimSpace(option.Explain) != "" || explained[name]
			}
		}
	}
	var missing []string
	for o, files := range opts {
		switch o {
		case "--help", "--version":
			continue // the commands' other spellings
		case "--finish":
			continue // upgrade's own finishing run, which the new program does; not for people
		}
		if !explained[o] {
			missing = append(missing, o+" ("+strings.Join(files, ", ")+")")
		}
	}
	sort.Strings(missing)
	for _, m := range missing {
		t.Errorf("an option the code takes is not in the help: %s", m)
	}
	// The old names are gone from the help, and upgrade's finishing run is
	// not offered to people.
	details := helpDetails(helpTable)
	if strings.Contains(details, "--finish") {
		t.Error("the help names upgrade --finish")
	}
	for _, old := range []string{"topictree decide", "topictree note", "topictree todo", "topictree topics", "topictree kinds", "topictree set ", "topictree done", "topictree tests", "entry add", "--closed", "--key", "--state <s>"} {
		if strings.Contains(details, old) {
			t.Errorf("the help still names %q", old)
		}
	}
}

// Help <words> finds each form of an entry: forms after " | ", a word
// such as rename|merge, and the words after an option group in brackets.
func TestHelpForms(t *testing.T) {
	// The full forms for existing commands.
	const shipped = `now [<topic>] [--json]
log <topic> [--all]
topic list
settings
find [<words>…] [--date <when>] [--part record|page|entry|checkbox]… [--kind <kind>]… [--topic <node>] [--state <state>] [--where <filter>]… [--by <key>]… [--sum <field>]… [--all-words] [--json] [--text] [--test]
add note --topic <t> [--also <t>,…] [--detail <d>,…] [--set <key>=<value>]… [--test]
add decision --topic <t> [--also <t>,…] [--detail <d>,…] [--replaces <id> | --amends <id>] [--allow '<kind>,…'] [--set <key>=<value>]… [--test]
add task --title '<text>' [--date <yyyy>-<mm>-<dd>] [--topic <t>] [--also <t>,…] [--detail <d>,…] [--parent <task>] [--series <letters>] [--set state=<s>] [--set <key>=<value>]…
add <kind> [--title '<text>'] [--date <yyyy>-<mm>-<dd>] [--topic <t>] [--also <t>,…] [--detail <d>,…] [--series <letters>] [--set <key>=<value>]…
entry <page id> [--section '<heading>'] [--time <hh>:<mm>] [--date <yyyy>-<mm>-<dd>] [--set <key>=<value>]… [--after-close]
update <task> --set state=<s> [--set owner=|recheck=|blocked_by=<value>] [--set <key>=<value>]… [--section '<heading>'] [--date <yyyy>-<mm>-<dd>] [--time <hh>:<mm>]
update <checkbox id> --set state=<s>
update <entry id> --set <field>=<value> [--was <old value> | --was-pending]
update <id> [--topic <t>] [--also <t>,…] [--detail <d>,…] [--parent <task>] [--set <key>=<value>]…
update <task> --renumber
checkbox <page id> [--section '<heading>']
checkin <path>… [--why '<one line>'] [--set <key>=<value>]… [--test]
fix <note id> [--set <key>=<value>]… [--test]
refile <decision or note id> --topic <t> [--also <t>,…] [--detail <d>,…] [--set <key>=<value>]… [--test]
topic add <slug> --under <node> [--also <top-level>,…] [--related <t>,…] [--names <n>,…] [--set <key>=<value>]… [--test]
topic update <slug> [--under <node>] [--also …] [--related …] [--names …] [--set <key>=<value>]… [--test]
topic rename|merge <from> <to> [--set <key>=<value>]… [--test]
value add <field or list file> <value>
value add <tree's list file> <value> [--under <closed value>]
anchor <entry id or checkbox id> [--fingerprint <fingerprint>]
repair <id or path> | repair <path> --remove
confirm <id> '<text>' | discard <id>
resolve [--drop <n>]
check [--full]
check -w|--worktree <worktree>
check file <repository path> <file on disk>
check --staged [-w|--worktree <worktree>]
check changes [--date <when>] [--json]
scan [--json]
sync
sync off | sync on
batch [--dry-run]
status [--json] | status <proposal id>
version [--source]
commands [<word>]
help [<command>…]
init [--dir <folder>] --host <name> [--remote <url>] [--branch <name>] [--name <store name>] [--owner <e-mail>]… [--timezone <zone>] [--primary] [--cmd <word>]
deinit
backup [--dir <folder>]
setup claude [--check | --skills]
setup key
skill list
skill copy <template>
skill diff <template>
skill rebase <template>
rules
identity [<name> | --remove]
worktree add <name> | worktree list | worktree remove <name> [--force]
git [-w|--worktree <worktree>] status|log|show|diff|branch|fetch|commit|push|pull|merge|help | git worktree list
pr create <worktree or topictree/<id>> | pr list | pr view <number> | pr drop topictree/<id>`
	var renderedForms []string
	for _, entry := range helpTable {
		renderedForms = append(renderedForms, strings.Join(entry.Forms, " | "))
	}
	for form := range strings.SplitSeq(shipped, "\n") {
		if !slices.ContainsFunc(renderedForms, func(line string) bool {
			return line == form || strings.HasPrefix(line, form+" | ")
		}) {
			t.Errorf("missing shipped form %q", form)
		}
	}

	for _, c := range []struct{ words, want string }{
		{"topic merge", "  topictree topic rename|merge "},
		{"topic rename", "  topictree topic rename|merge "},
		{"topic list", "  topictree topic list\n"},
		{"pr list", "  topictree pr create "},
		{"pr drop", "  topictree pr create "},
		{"git status", "  topictree git "},
		{"git commit", "  topictree git "},
		{"git worktree", "  topictree git "},
		{"worktree remove", "  topictree worktree add "},
		{"sync off", "  topictree sync off "},
		{"setup key", "  topictree setup key\n"},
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
		{"commands", "  topictree commands [<word>]\n"},
	} {
		entries := helpEntries(strings.Fields(c.words))
		if len(entries) == 0 || !strings.Contains(helpDetails(entries[:1]), "\n"+c.want) {
			t.Errorf("help %s: got %v, want an entry starting %q", c.words, entries, c.want)
		}
	}
	if entries := helpEntries([]string{"update", "<task>"}); len(entries) != 2 ||
		!strings.Contains(helpDetails(entries), "--renumber") || !strings.Contains(helpDetails(entries), "--set state=<s>") {
		t.Errorf("help update <task> should show both task forms, got %v", entries)
	}
	if out := helpDetails(helpEntries([]string{"update"})); !strings.Contains(out, updateEntryUsage) {
		t.Errorf("help update: missing the entry form in %q", out)
	}
	for _, c := range []struct{ word, phrase string }{
		{"confirm", "proposed write or user-defined command"},
		{"status", "command proposals"},
		{"check", "repository and local commands files"},
		{"check", "working-copy command definition errors"},
		{"batch", "User-defined commands are refused"},
		{"commands", "propose repository command versions"},
		{"help", "topictree help <word>"},
		{"help", "usage and examples include --store"},
		{"setup claude", "ask rule for edits to the local commands.yaml"},
	} {
		if out := helpDetails(helpEntries(strings.Fields(c.word))); !strings.Contains(out, c.phrase) {
			t.Errorf("help %s: missing %q in %q", c.word, c.phrase, out)
		}
	}
	// Words from an option group or the description are no command.
	for _, w := range [][]string{{"--amends"}, {"now", "open"}} {
		if out := helpEntries(w); len(out) > 0 {
			t.Errorf("help %s finds %v: not a command form", strings.Join(w, " "), out)
		}
	}
	for _, old := range []string{"decide", "note", "todo", "kinds", "done", "set", "topics", "tests"} {
		if out := helpEntries([]string{old}); len(out) > 0 {
			t.Errorf("help %s finds %v: an old name", old, out)
		}
	}
}

func TestHelpOverviewWidth(t *testing.T) {
	for _, line := range strings.Split(helpOverview(), "\n") {
		if len([]rune(line)) > 100 {
			t.Errorf("overview line over 100 columns: %q", line)
		}
		form, _, hasSummary := strings.Cut(line, "  — ")
		if hasSummary {
			form += "  — "
		}
		if len([]rune(form)) > 80 {
			t.Errorf("overview wraps before the summary: %q", line)
		}
	}
}

func TestHelpEveryOptionExplained(t *testing.T) {
	optionName := regexp.MustCompile(`--[a-z][a-z-]*|-[a-zA-Z]\b|-- `)
	for _, entry := range helpTable {
		names := map[string]bool{}
		given := map[string]bool{}
		for _, form := range entry.Forms {
			for _, name := range optionName.FindAllString(form, -1) {
				names[strings.TrimSpace(name)] = true
			}
		}
		for _, option := range entry.Options {
			for name := range strings.SplitSeq(option.Name, "|") {
				if !names[name] {
					t.Errorf("%s explains %s, which is absent from the forms", entry.Forms[0], name)
				}
				if strings.TrimSpace(option.Explain) == "" || strings.Contains(option.Explain, "\n") {
					t.Errorf("%s needs a one-line explanation of %s", entry.Forms[0], name)
				}
				if given[name] {
					t.Errorf("%s explains %s twice", entry.Forms[0], name)
				}
				given[name] = true
			}
		}
		for name := range names {
			if !given[name] {
				t.Errorf("%s lacks an explanation of %s", entry.Forms[0], name)
			}
		}
	}
	out := captureCommandOutput(t, "help", "find")
	for _, option := range []string{"--date", "--part", "--kind", "--topic", "--state", "--where", "--by", "--sum", "--all-words", "--json", "--text", "--test"} {
		if !strings.Contains(out, "\n  "+option+" ") {
			t.Errorf("help find lacks an explanation line for %s", option)
		}
	}
}

func TestHelpGroupsNonEmpty(t *testing.T) {
	lines := strings.Split(helpOverview(), "\n")
	groups := []struct{ name, words string }{
		{"Read", "now log find topic settings rules status commands"},
		{"Write", "add entry update checkbox checkin fix refile topic value anchor repair batch"},
		{"Proposals and conflicts", "confirm resolve"},
		{"Checks", "check scan"},
		{"Sync", "sync sync"},
		{"Set up", "init deinit chat backup usage upgrade setup setup skill identity"},
		{"Git and branches", "git worktree pr"},
		{"About", "version help"},
	}
	prev := -1
	for _, group := range groups {
		i := slices.Index(lines, group.name)
		if i <= prev {
			t.Errorf("overview is missing %q in group order", group.name)
			continue
		}
		prev = i
		var words []string
		for _, line := range lines[i+1:] {
			if !strings.HasPrefix(line, "  ") {
				break
			}
			words = append(words, strings.Fields(line)[0])
		}
		if got := strings.Join(words, " "); got != group.words {
			t.Errorf("overview group %s has %q, want %q", group.name, got, group.words)
		}
	}
}

func TestHelpExamplesStartWithCommand(t *testing.T) {
	for _, entry := range append(slices.Clone(helpTable), helpGeneral) {
		if len(entry.Examples) < 1 || len(entry.Examples) > 2 {
			t.Errorf("%s has %d examples, want one or two", entry.Forms[0], len(entry.Examples))
		}
		for _, example := range entry.Examples {
			words := strings.Fields(example)
			if len(words) < 2 || words[0] != "topictree" || !commands[words[1]] || words[1] == "hook" {
				t.Errorf("%s example does not begin with a public command: %q", entry.Forms[0], example)
			}
		}
	}
}

func TestHelpOptionsWord(t *testing.T) {
	contents := commandEntry("options", "Custom help text")
	commandListStore(t, contents, contents)
	out := captureCommandOutput(t, "help", "options")
	for _, want := range []string{"--store all", "--set", "--test", "127", "TOPICTREE_JOB", "TOPICTREE_LOCK_WAIT",
		"TOPICTREE_GH_CONFIG", "TOPICTREE_GLAB_CONFIG", "TOPICTREE_GLAB_CREATE", "CLAUDE_CONFIG_DIR",
		"Reading commands", "tracked store files"} {
		if !strings.Contains(out, want) {
			t.Errorf("help options is missing %q", want)
		}
	}
	if strings.Contains(out, "Custom help text") {
		t.Error("help options printed the store's command")
	}
	listing := captureCommandOutput(t, "commands", "options")
	if !strings.Contains(listing, "\n  options\n    the word is a built-in command\n") {
		t.Errorf("commands options did not report the collision:\n%s", listing)
	}
}

// The documents name only commands that exist: every `topictree <word>`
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
