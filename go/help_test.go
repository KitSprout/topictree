package main

import (
	"fmt"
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
topic update <slug> [--under <node>] [--also …] [--related …] [--names …] [--add-related …] [--add-names …] [--set <key>=<value>]… [--test]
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
deinit [--store <name>]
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

// overviewGroups splits the plain overview into its groups: heading, rows.
func overviewGroups(t *testing.T, overview string) (intro []string, names []string, rows map[string][]string) {
	t.Helper()
	rows = map[string][]string{}
	blocks := strings.Split(strings.TrimSuffix(overview, "\n"), "\n\n")
	intro = strings.Split(blocks[0], "\n")
	for _, block := range blocks[1:] {
		lines := strings.Split(block, "\n")
		names = append(names, lines[0])
		rows[lines[0]] = lines[1:]
	}
	return intro, names, rows
}

// aboutColumn is the cell at which a plain overview row's about text starts:
// after the form, two or more spaces from it.
func aboutColumn(row string) int {
	i := strings.Index(row[2:], "  ")
	if i < 0 {
		return -1
	}
	j := i + 2
	for row[j] == ' ' {
		j++
	}
	return cells(row[:j])
}

func TestHelpOverviewForm(t *testing.T) {
	overview := helpOverview()
	if strings.Contains(overview, "—") {
		t.Errorf("the overview holds a dash:\n%s", overview)
	}
	intro, names, rows := overviewGroups(t, overview)
	if len(intro) != 3 || !strings.HasPrefix(intro[0], "topictree ") {
		t.Errorf("the overview's intro is %q, want three lines", intro)
	}
	want := []string{"Read", "Write", "Proposals and conflicts", "Checks", "Sync", "Set up", "Git and branches", "About", "For every command"}
	if !slices.Equal(names, want) {
		t.Fatalf("the overview's groups are %q, want %q", names, want)
	}
	for _, name := range names {
		col := -1
		for _, row := range rows[name] {
			if !strings.HasPrefix(row, "  ") || strings.HasPrefix(row, "   ") || strings.HasSuffix(row, " ") {
				t.Errorf("%s: bad row %q", name, row)
			}
			if i := strings.Index(row[2:], "  "); i >= 0 {
				if about := strings.TrimLeft(row[2+i:], " "); about != "" && about[0] >= 'a' && about[0] <= 'z' {
					t.Errorf("%s: the about text of %q starts in lower case", name, row)
				}
			}
			if c := aboutColumn(row); col < 0 {
				col = c
			} else if c != col {
				t.Errorf("%s: about text starts at cell %d in %q, want %d", name, c, row, col)
			}
		}
	}
}

func TestHelpOverviewWidth(t *testing.T) {
	plain := helpOverview()
	strip := func(s string) string { return strings.ReplaceAll(strings.ReplaceAll(s, "\x1b[1m", ""), "\x1b[0m", "") }
	for _, width := range []int{40, 80, 120} {
		for _, bold := range []bool{false, true} {
			t.Run(fmt.Sprintf("width_%d/bold_%t", width, bold), func(t *testing.T) {
				got := helpOverviewFor(layout{on: true, width: width, bold: bold})
				if !bold && strings.Contains(got, "\x1b") {
					t.Errorf("escapes with bold off:\n%q", got)
				}
				for _, line := range strings.Split(strip(got), "\n") {
					if cutCells(line) > min(width, 100) {
						t.Errorf("line over %d cells: %q", min(width, 100), line)
					}
					if strings.HasSuffix(line, " ") {
						t.Errorf("line ends in a space: %q", line)
					}
				}
				if a, b := strings.Fields(strip(got)), strings.Fields(plain); !slices.Equal(a, b) {
					t.Errorf("the words differ from the plain overview's")
				}
				for _, name := range []string{"Read", "For every command"} {
					styled := "\n" + name + "\n"
					if bold {
						styled = "\n\x1b[1m" + name + "\x1b[0m\n"
					}
					if !strings.Contains(got, styled) {
						t.Errorf("heading %q is not on a line of its own: %q", name, got)
					}
				}
			})
		}
	}
	// A line that does not fit hangs its about text under the about column.
	_, _, rows := overviewGroups(t, plain)
	var chat string
	for _, row := range rows["Set up"] {
		if strings.HasPrefix(row, "  chat ") {
			chat = row
		}
	}
	got := strings.Split(helpOverviewFor(layout{on: true, width: 80}), "\n")
	i := slices.IndexFunc(got, func(l string) bool { return strings.HasPrefix(l, "  chat ") })
	if i < 0 || len(got[i+1]) == 0 || got[i+1][0] != ' ' || aboutColumn(got[i]) != aboutColumn(chat) ||
		strings.TrimLeft(got[i+1], " ") == "" || cells(got[i+1])-cells(strings.TrimLeft(got[i+1], " ")) != aboutColumn(chat) {
		t.Errorf("the long chat row does not hang under its about column at 80:\n%s", strings.Join(got[i:i+2], "\n"))
	}
	// A prose line of the plain overview stays whole.
	if !strings.Contains(plain, chat+"\n") {
		t.Errorf("the plain overview does not hold the whole chat row")
	}
}

func TestHelpOverviewUserCommands(t *testing.T) {
	contents := commandEntry("deploy", "中文 说明") + commandEntry("up", "Short")
	commandListStore(t, contents, contents)
	got := captureCommandOutput(t, "help")
	tail := got[strings.Index(got, "Commands of this store\n"):]
	want := "Commands of this store\nRepository commands from disk, disk differences relative to HEAD\n  deploy  中文 说明\n  up      Short\n"
	if tail != want {
		t.Errorf("user commands in the overview:\n%q\nwant:\n%q", tail, want)
	}
	// A wide about wraps by cells, hanging under the about column.
	about := strings.Repeat("中文说明 ", 12) + "end"
	contents = commandEntry("deploy", about) + commandEntry("up", "Short")
	commandListStore(t, contents, contents)
	for _, width := range []int{40, 80, 120} {
		for _, bold := range []bool{false, true} {
			got := captureCommandLayout(t, layout{on: true, width: width, bold: bold}, "help")
			head := "Commands of this store"
			if bold {
				head = "\x1b[1m" + head + "\x1b[0m"
			}
			i := strings.Index(got, "\n"+head+"\n")
			if i < 0 {
				t.Errorf("width %d bold %t: no heading", width, bold)
				continue
			}
			lines := strings.Split(strings.TrimSuffix(got[i+len(head)+2:], "\n"), "\n")[1:] // after the version line
			for _, line := range lines {
				if cutCells(line) > min(width, 100) {
					t.Errorf("width %d bold %t: line over the width: %q", width, bold, line)
				}
			}
			// deploy and up share a column: the about text hangs at cell 10
			if !strings.HasPrefix(lines[0], "  deploy  中文说明") || !strings.HasPrefix(lines[1], strings.Repeat(" ", 10)+"中文说明") && width < 120 {
				t.Errorf("width %d bold %t: the wide about does not hang under its column: %q", width, bold, lines)
			}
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

// helpFooterStarts are how the exit footer of each kind of command begins.
var helpFooterStarts = map[string]string{
	exitRead:  "Exit 0 shown; 1 refused",
	exitWrite: "Exit 0 done and pushed",
	exitCheck: "Exit 0 nothing found; 1 something found",
	exitSetup: "Exit 0 done; 1 refused or failed",
	exitChat:  "Exit: chat ends with the program's exit status",
}

// Each entry of the help table has a kind, and its kind is what the command's
// exit status is: reads end 0 or 1, check and scan 1 when they find something,
// the setup commands 0 or 1 (init and setup key also 3).
func TestHelpEveryEntryHasItsKind(t *testing.T) {
	want := map[string]string{
		"now": exitRead, "log": exitRead, "find": exitRead, "topic list": exitRead, "settings": exitRead,
		"rules": exitRead, "status": exitRead, "commands": exitRead, "version": exitRead, "help": exitRead,
		"check changes": exitRead,
		"add note":      exitWrite, "add decision": exitWrite, "add task": exitWrite, "add <kind>": exitWrite,
		"entry": exitWrite, "update": exitWrite, "checkbox": exitWrite, "checkin": exitWrite, "fix": exitWrite,
		"refile": exitWrite, "topic add": exitWrite, "topic update": exitWrite, "topic rename|merge": exitWrite,
		"value add": exitWrite, "anchor": exitWrite, "repair": exitWrite, "batch": exitWrite,
		"confirm": exitWrite, "resolve": exitWrite, "sync": exitWrite, "git": exitWrite,
		"check": exitCheck, "scan": exitCheck,
		"sync off": exitSetup, "init": exitSetup, "deinit": exitSetup, "backup": exitSetup, "usage": exitSetup,
		"upgrade": exitSetup, "setup claude": exitSetup, "setup key": exitSetup, "skill": exitSetup,
		"identity": exitSetup, "worktree": exitSetup, "pr": exitSetup,
		"chat": exitChat,
	}
	seen := map[string]bool{}
	for _, entry := range helpTable {
		if !slices.Contains(helpExitOrder, entry.Exit) {
			t.Errorf("%s has the kind %q", entry.Forms[0], entry.Exit)
		}
		form := strings.Fields(entry.Forms[0])
		for n := len(form); n > 0; n-- {
			key := strings.Join(form[:n], " ")
			if kind, ok := want[key]; ok {
				seen[key] = true
				if entry.Exit != kind {
					t.Errorf("%s is of the kind %q, want %q", entry.Forms[0], entry.Exit, kind)
				}
				break
			}
			if n == 1 {
				t.Errorf("no expected kind for %s", entry.Forms[0])
			}
		}
	}
	for key := range want {
		if !seen[key] {
			t.Errorf("no entry for %s", key)
		}
	}
	for _, kind := range helpExitOrder {
		if !strings.HasPrefix(helpFooters[kind], helpFooterStarts[kind]) {
			t.Errorf("the %s footer is %q", kind, helpFooters[kind])
		}
	}
}

// The footers keep the meanings the skill reads: 0 done and pushed (also
// "Already"), 1 nothing written on the store's branch, 3 written here or on a
// pull-request branch with a push pending.
func TestHelpWriteFooterKeepsTheSkillsMeanings(t *testing.T) {
	f := helpFooters[exitWrite]
	for _, phrase := range []string{`Exit 0 done and pushed`, `"Already: …"`, `1 nothing written on the store's branch`,
		`3 written here or on a pull-request branch, push pending`, `topictree sync`} {
		if !strings.Contains(f, phrase) {
			t.Errorf("the write footer lacks %q: %s", phrase, f)
		}
	}
	if strings.Contains(f, "setup key") {
		t.Errorf("the write footer holds setup key's clause: %s", f)
	}
	if f := helpFooters[exitSetup]; f != "Exit 0 done; 1 refused or failed, with the reason on standard error." {
		t.Errorf("the setup footer is %q: it carries no command's own clause", f)
	}
	if strings.Contains(helpFooters[exitSetup], "init") || strings.Contains(helpFooters[exitSetup], "upgrade") {
		t.Errorf("the setup footer names a command: %s", helpFooters[exitSetup])
	}
}

// An entry whose exits differ from its kind's carries its own footer, and
// each one says what is true of the code: the clauses are pinned here.
func TestHelpOwnFooters(t *testing.T) {
	want := map[string][]string{
		"git": {"Exit 0 done: a read shown, a worktree commit committed on the worktree's branch and not pushed, a push or merge made",
			"3 only for a commit, push or pull in the store folder, which end as a write or a sync does: written here, push pending"},
		"confirm": {helpWriteExits, "A confirmed user-defined command ends with that command's own exit status (127 when it cannot start), but a user-defined command's proposal refused before it runs (its entry, launch or files changed since it was proposed) ends 1",
			"a confirmed upgrade ends 0 or 1", "discard ends 0: the proposal is dropped and nothing is written"},
		"sync":      {"0 done and pushed", "1 stopped, with nothing waiting to be pushed (the reason on standard error)", "3 commits wait to be pushed"},
		"init":      {"3 written here, a push from the store folder not working yet"},
		"setup key": {"3 the key waits to be added on GitHub"},
		"upgrade":   {"from an assistant's shell or a job, kept as a proposal"},
	}
	own := map[string]bool{}
	for _, entry := range helpTable {
		if entry.Footer == "" {
			continue
		}
		key := entry.Forms[0]
		for k := range want {
			if strings.HasPrefix(key, k+" ") || key == k {
				key = k
			}
		}
		own[key] = true
		clauses, ok := want[key]
		if !ok {
			t.Errorf("%s has an own footer that no test pins", entry.Forms[0])
		}
		for _, c := range clauses {
			if !strings.Contains(entry.Footer, c) {
				t.Errorf("the footer of %s lacks %q: %s", key, c, entry.Footer)
			}
		}
		if !strings.HasPrefix(entry.Footer, "Exit") {
			t.Errorf("the footer of %s does not begin with Exit: %s", key, entry.Footer)
		}
		if page := helpPage(layout{}, []helpEntry{entry}, nil); !strings.HasSuffix(page, "\n"+entry.Footer+"\n") {
			t.Errorf("help %s does not end with its own footer, whole and without a lead-in:\n%s", key, page)
		}
	}
	for k := range want {
		if !own[k] {
			t.Errorf("%s has no own footer", k)
		}
	}
	// the kinds of the pages that used to print a foreign clause carry none
	for _, word := range []string{"worktree", "pr", "deinit", "backup", "identity"} {
		if out := helpPage(layout{}, helpEntries([]string{word}), nil); !strings.HasSuffix(out, "\n"+helpFooters[exitSetup]+"\n") {
			t.Errorf("help %s does not end with the plain setup footer:\n%s", word, out)
		}
	}
}

// A page holds each distinct footer of its entries once, after the entries,
// in the order read, write, check, setup, chat (an own footer after the
// kind's shared one), and, when it holds several, each leads with the
// commands it belongs to.
func TestHelpFootersOncePerKindInOrder(t *testing.T) {
	for _, c := range []struct {
		words []string
		lines []string // the footer lines, in order
	}{
		{[]string{"find"}, []string{helpFooters[exitRead]}},
		{[]string{"entry"}, []string{helpFooters[exitWrite]}},
		{[]string{"check"}, []string{ // check changes is a read; the rest of check are checks
			"check changes: " + helpFooters[exitRead],
			"check, check -w, check file, check --staged: " + helpFooters[exitCheck]}},
		{[]string{"scan"}, []string{helpFooters[exitCheck]}},
		{[]string{"deinit"}, []string{helpFooters[exitSetup]}},
		{[]string{"now"}, []string{helpFooters[exitRead]}},
		{[]string{"check", "changes"}, []string{helpFooters[exitRead]}},
		{[]string{"sync"}, []string{"sync: " + helpSyncExits, "sync off, sync on: " + helpFooters[exitSetup]}},
		{[]string{"chat"}, []string{helpFooters[exitChat]}},
		{[]string{"update"}, []string{helpFooters[exitWrite]}},
		{[]string{"git"}, []string{helpGitExits}},
		{[]string{"confirm"}, []string{helpConfirmExits}},
		{[]string{"init"}, []string{helpInitExits}},
		{[]string{"upgrade"}, []string{helpUpgradeExits}},
		{[]string{"setup", "key"}, []string{helpKeyExits}},
		{[]string{"setup"}, []string{"setup claude: " + helpFooters[exitSetup], "setup key: " + helpKeyExits}},
		{[]string{"worktree"}, []string{helpFooters[exitSetup]}},
		{[]string{"pr"}, []string{helpFooters[exitSetup]}},
		{[]string{"topic"}, []string{"topic list: " + helpFooters[exitRead], "topic add, topic update, topic rename|merge: " + helpFooters[exitWrite]}},
	} {
		out := helpPage(layout{}, helpEntries(c.words), nil)
		pos := 0
		for _, line := range c.lines {
			if n := strings.Count(out, "\n"+line+"\n"); n != 1 {
				t.Errorf("help %v prints %q %d times, want once:\n%s", c.words, line, n, out)
				continue
			}
			at := strings.Index(out, "\n"+line+"\n")
			if at < pos {
				t.Errorf("help %v: %q is out of order", c.words, line)
			}
			pos = at
		}
		if lastEntry := strings.LastIndex(out, "Examples\n"); pos > 0 && lastEntry > pos {
			t.Errorf("help %v: a footer comes before the last entry's examples", c.words)
		}
		// nothing else on the page reads as a footer
		if n := strings.Count(out, "Exit"); n != len(c.lines) {
			t.Errorf("help %v has %d lines naming Exit, want %d:\n%s", c.words, n, len(c.lines), out)
		}
		if len(c.lines) == 1 && !strings.HasSuffix(out, "\n"+c.lines[0]+"\n") {
			t.Errorf("help %v: a page with one footer ends with a lead-in or something else:\n%s", c.words, out)
		}
	}
	if out := helpPage(layout{}, []helpEntry{helpGeneral}, nil); strings.Contains(out, "Exit 0") {
		t.Errorf("help options holds a kind's footer:\n%s", out)
	}
}

// Per-command help: Usage, Options and Examples headings, none of the
// overview's three intro lines, the stdin line where the command reads stdin.
func TestHelpEntryHeadings(t *testing.T) {
	out := helpPage(layout{}, helpEntries([]string{"add", "note"}), nil)
	for _, want := range []string{"Usage\n  topictree add note ", "\nStdin: The note text.\n", "\nOptions\n  --topic <t>  ", "\nExamples\n  topictree add note "} {
		if !strings.Contains(out, want) {
			t.Errorf("help add note lacks %q:\n%s", want, out)
		}
	}
	if !strings.HasPrefix(out, "Usage\n") {
		t.Errorf("help add note does not begin with the Usage heading:\n%s", out)
	}
	for _, not := range []string{"Use a quoted heredoc", "Run topictree help <command> for details", "topictree " + version + "\n", "—"} {
		if strings.Contains(out, not) {
			t.Errorf("help add note holds %q:\n%s", not, out)
		}
	}
	// no stdin line where the command reads none; no Options heading without options
	if out := helpDetails(helpEntries([]string{"topic", "list"})); strings.Contains(out, "Stdin") || strings.Contains(out, "Options") {
		t.Errorf("help topic list:\n%s", out)
	}
	// the option rows are in two columns by cells
	var col int
	for _, line := range strings.Split(helpDetails(helpEntries([]string{"find"})), "\n") {
		if !strings.HasPrefix(line, "  --") {
			continue
		}
		c := aboutColumn(line)
		if col == 0 {
			col = c
		}
		if c != col {
			t.Errorf("help find: the explanation starts at cell %d in %q, want %d", c, line, col)
		}
	}
}

// On a terminal the prose wraps at min(width, 100); headings are bold only
// when bold is on; off a terminal nothing is wrapped or styled.
func TestHelpEntryLayouts(t *testing.T) {
	strip := func(s string) string { return strings.ReplaceAll(strings.ReplaceAll(s, "\x1b[1m", ""), "\x1b[0m", "") }
	for _, words := range [][]string{{"find"}, {"init"}, {"update"}, {"usage"}, {"chat"}, {"check"}, {"git"}, {"sync"}, {"confirm"}} {
		entries := helpEntries(words)
		plain := helpPage(layout{}, entries, nil)
		for _, width := range []int{40, 80, 120} {
			if words[0] == "git" && width < 60 {
				continue // git's subcommand list is one word of 58 cells, which wrap cuts on a 40-cell terminal
			}
			for _, bold := range []bool{false, true} {
				name := fmt.Sprintf("%s/width_%d/bold_%t", strings.Join(words, "_"), width, bold)
				t.Run(name, func(t *testing.T) {
					got := helpPage(layout{on: true, width: width, bold: bold}, entries, nil)
					if !bold && strings.Contains(got, "\x1b") {
						t.Errorf("escapes with bold off:\n%q", got)
					}
					section := ""
					for _, line := range strings.Split(strip(got), "\n") {
						switch line {
						case "Usage", "Options", "Examples":
							section = line
						}
						// an example's first line is never wrapped; the Usage lines,
						// the first of a wrapped form included, are
						if cutCells(line) > min(width, 100) && !(section == "Examples" && strings.HasPrefix(line, "  topictree ")) {
							t.Errorf("line over %d cells in %s: %q", min(width, 100), section, line)
						}
						if strings.HasSuffix(line, " ") {
							t.Errorf("line ends in a space: %q", line)
						}
					}
					if a, b := strings.Fields(strip(got)), strings.Fields(plain); !slices.Equal(a, b) {
						t.Errorf("the words differ from the plain page's")
					}
					for _, name := range []string{"Usage", "Examples"} {
						styled := "\n" + name + "\n"
						if bold {
							styled = "\n\x1b[1m" + name + "\x1b[0m\n"
						}
						if !strings.Contains("\n"+got, styled) {
							t.Errorf("heading %q is not on a line of its own: %q", name, got)
						}
					}
				})
			}
		}
	}
	// A footer is a prose line: whole in plain output, wrapped on a terminal.
	for _, kind := range helpExitOrder {
		if !strings.Contains(helpExits(layout{}, []helpEntry{{Exit: kind}})[0], helpFooters[kind]) {
			t.Errorf("the plain %s footer is not whole", kind)
		}
		for _, line := range strings.Split(helpExits(layout{on: true, width: 40}, []helpEntry{{Exit: kind}})[0], "\n") {
			if cutCells(line) > 40 {
				t.Errorf("the %s footer has a line over 40 cells: %q", kind, line)
			}
		}
	}
}

// help options names exit 2 and 128+n once, after the two sentences about a
// user-defined command's child and its exit 127, which stay together.
func TestHelpOptionsExitNoteOrder(t *testing.T) {
	notes := helpGeneral.Notes
	child := slices.IndexFunc(notes, func(n string) bool { return strings.HasPrefix(n, "The child receives") })
	missing := slices.IndexFunc(notes, func(n string) bool { return strings.HasPrefix(n, "If TopicTree cannot find or start the program") })
	codes := slices.IndexFunc(notes, func(n string) bool { return strings.HasPrefix(n, "Exit codes:") })
	if child < 0 || missing != child+1 || codes != missing+1 {
		t.Errorf("the notes are out of order: child %d, 127 %d, exit codes %d", child, missing, codes)
	}
	if strings.Contains(notes[codes], "held up") || !strings.Contains(notes[codes], "a write interrupted by Ctrl-C (130)") {
		t.Errorf("the exit note does not say interrupted: %s", notes[codes])
	}
}

// help options names exit 2 and 128+n once.
func TestHelpOptionsNamesTheOtherExits(t *testing.T) {
	out := helpDetails([]helpEntry{helpGeneral})
	for _, want := range []string{"2 means", "128 plus n", "130", "143"} {
		if strings.Count(out, want) != 1 {
			t.Errorf("help options names %q %d times:\n%s", want, strings.Count(out, want), out)
		}
	}
}

// chat and usage --clear name the variables the code reads.
func TestHelpNamesTheAssistantVariables(t *testing.T) {
	for _, v := range chatAssistantVars {
		for _, word := range []string{"chat", "usage"} {
			if out := helpDetails(helpEntries([]string{word})); !strings.Contains(out, v) {
				t.Errorf("help %s does not name %s", word, v)
			}
		}
	}
	if out := helpDetails(helpEntries([]string{"usage"})); !strings.Contains(out, "TOPICTREE_BY=agent") {
		t.Errorf("help usage does not name TOPICTREE_BY=agent, which assistantShell also reads")
	}
	for _, old := range []string{"Refused in an assistant's shell"} {
		if strings.Contains(helpDetails(helpTable), old) {
			t.Errorf("the help still says %q", old)
		}
	}
}

// The wording fixes: --allow takes kinds, the decision example ends
// "Nothing.", batch names the forms it takes, the overview's --test sentence
// tells find --test apart, sync's last sentence ends in the command.
func TestHelpWordingFixes(t *testing.T) {
	details := helpDetails(helpTable)
	for _, want := range []string{"--allow '<kind>,…'", "a built-in kind, or a store pattern's label", "## Overrides\nNothing.\nEOF",
		"Accepts " + batchHeld + ".", "To push them, run topictree sync."} {
		if !strings.Contains(details, want) {
			t.Errorf("the help lacks %q", want)
		}
	}
	for _, not := range []string{"refusal kinds", "refusal labels", "--allow '<label>", "- None.", "Accepts add, entry, update, checkbox, fix, refile, topic and anchor", "Run topictree sync to push."} {
		if strings.Contains(details, not) {
			t.Errorf("the help still holds %q", not)
		}
	}
	if !strings.Contains(helpOverview(), "find --test shows only such records.") {
		t.Errorf("the overview's --test sentence does not name find --test")
	}
}

// help <word> for a user-defined command opens as commands <word> does, the
// heading bold on a terminal that styles.
func TestHelpWordFirstLineIsCommandsFirstLine(t *testing.T) {
	contents := commandEntry("deploy", "Ship it")
	commandListStore(t, contents, contents)
	for _, l := range []layout{{}, {on: true, width: 80}, {on: true, width: 80, bold: true}} {
		h := captureCommandLayout(t, l, "help", "deploy")
		c := captureCommandLayout(t, l, "commands", "deploy")
		first := func(s string) string { return strings.SplitN(s, "\n", 2)[0] }
		if first(h) != first(c) || !strings.Contains(first(h), "disk differences relative to HEAD") || strings.Contains(first(h), "(") {
			t.Errorf("layout %+v: help deploy opens %q, commands deploy %q", l, first(h), first(c))
		}
	}
}

// A footer's lead-in names the commands it belongs to: forms up to their first
// argument or option, a flag straight after the command word kept.
func TestHelpFooterLead(t *testing.T) {
	for form, want := range map[string]string{
		"check [--full]":                              "check",
		"check -w|--worktree <worktree>":              "check -w",
		"check file <repository path> <file on disk>": "check file",
		"check --staged [-w|--worktree <worktree>]":   "check --staged",
		"check changes [--date <when>] [--json]":      "check changes",
		"add note --topic <t>":                        "add note",
		"sync off":                                    "sync off",
	} {
		if got := helpLead(helpEntry{Forms: []string{form}}); got != want {
			t.Errorf("the lead of %q is %q, want %q", form, got, want)
		}
	}
	if got := helpLead(helpEntry{Forms: []string{"sync off", "sync on"}}); got != "sync off, sync on" {
		t.Errorf("the lead of sync off and sync on is %q", got)
	}
}
