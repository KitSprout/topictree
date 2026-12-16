package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// skillMarker is a marker or an exit code the skill (go/assistant/) tells an
// assistant to rely on. A case folder's contract file names the markers its
// expected output pins, so a reworded marker fails TestSkillContract even after
// a bless rewrote the expected files; the row, the skill file and the cases
// then change in one commit.
type skillMarker struct {
	id     string
	re     string // matched against the expected stream in (?m) mode; \A anchors the first line
	stream string // stdout, stderr or after.out
	codes  []int  // the exit codes the skill allows with it; none: any
	skill  string // the file under go/assistant/ that makes the promise
	phrase string // the words in that file that make it
}

var skillMarkers = []skillMarker{
	// The built-in write outcomes and their exit codes.
	{id: "exit-done", re: `; pushed\.$`, stream: "stdout", codes: []int{0},
		skill: "core/SKILL.md", phrase: "**Exit 0** means done and pushed"},
	{id: "already", re: `^Already: `, stream: "stdout", codes: []int{0},
		skill: "core/SKILL.md", phrase: `or with "Already:" that nothing needed writing`},
	{id: "exit-refused", re: `^topictree: \S`, stream: "stderr", codes: []int{1},
		skill: "core/SKILL.md", phrase: "**Exit 1** means nothing was written on the store's branch"},
	{id: "diagnostic-prefix", re: `^topictree: \S`, stream: "stderr",
		skill: "core/SKILL.md", phrase: "TopicTree reports its own diagnostics on stderr with `topictree:`"},
	{id: "exit-pending", re: `NOT pushed`, stream: "stdout", codes: []int{3},
		skill: "core/SKILL.md", phrase: "**Exit 3** means written here or on a pull-request branch, with a push still pending"},

	// Proposals.
	{id: "proposed-id", re: `^proposed \S+$`, stream: "stdout", codes: []int{1},
		skill: "core/SKILL.md", phrase: "**`proposed <id>`**: nothing is written yet"},
	{id: "confirm-line", re: `^topictree confirm \S+ '`, stream: "stdout", codes: []int{1},
		skill: "core/SKILL.md", phrase: "run the printed `topictree confirm <id> '<text>'`"},
	{id: "command-proposed", re: `^topictree: proposed \S+$`, stream: "stderr", codes: []int{1},
		skill: "core/SKILL.md", phrase: "When stderr shows `topictree: proposed <id>`"},
	{id: "status-proposals", re: `^proposals waiting for the user's confirmation: \d+ \(topictree status <id> shows one`, stream: "stdout", codes: []int{0},
		skill: "core/SKILL.md", phrase: "(`topictree status` lists proposals)"},
	{id: "status-proposal", re: `\A(command )?proposal \S+: \S[^\n]*\n(?s:.*)^topictree confirm \S+ '`, stream: "stdout", codes: []int{0},
		skill: "core/SKILL.md", phrase: "use `topictree status <id>` in the same store to verify the pending proposal and show the saved invocation"},

	// What stops.md covers.
	{id: "pr-branch", re: `^pr topictree/\S+$`, stream: "stdout", codes: []int{1, 3},
		skill: "core/stops.md", phrase: "pushed when the exit code is 1 (with exit 3, `topictree sync` pushes the branch first)"},
	{id: "pr-create", re: `topictree pr create topictree/\S+`, stream: "stdout",
		skill: "core/stops.md", phrase: "Open the request as the output says (`topictree pr create topictree/<id>`"},
	{id: "conflict-resolve", re: `Run topictree resolve\b`, stream: "stdout",
		skill: "core/stops.md", phrase: "**A stop on a conflict**"},
	{id: "resolve-drop", re: `topictree resolve --drop \d+`, stream: "stdout",
		skill: "core/stops.md", phrase: "`topictree resolve --drop <n>`"},
	{id: "kept-back", re: `\S holds a change that is not committed`, stream: "stdout",
		skill: "core/stops.md", phrase: "holds a change that is not checked in** (the message names the file)"},
	{id: "after-close", re: `^Already: .*topictree entry \S+ --after-close`, stream: "stdout", codes: []int{0},
		skill: "core/stops.md", phrase: "the output names `topictree entry <task> --after-close`"},
	{id: "already-recorded", re: `^topictree: already recorded as \S+`, stream: "stderr", codes: []int{1},
		skill: "core/stops.md", phrase: `**"already recorded as <id>"** (exit 1)`},
	{id: "renumber", re: `topictree update \S+ --renumber`, stream: "stdout",
		skill: "core/stops.md", phrase: "run the `topictree update <task> --renumber` it prints"},
	{id: "alert", re: `^ALERT: .*\btopictree (repair|checkin|worktree add) \S`, stream: "stdout",
		skill: "core/stops.md", phrase: "take the line out by the step the ALERT names"},
	{id: "held-back", re: `^pushes held back since `, stream: "stdout",
		skill: "core/stops.md", phrase: "**Pushes held back"},
	{id: "tell-the-user", re: `(?:^|[.:;] )[Tt]ell the user\b`, stream: "stdout",
		skill: "core/stops.md", phrase: "anything else topictree says to tell the user"},
	{id: "pr-cannot-open", re: `\btopictree pr cannot open the (?:merge|pull) request\b`, stream: "stdout", codes: []int{1},
		skill: "core/stops.md", phrase: "Where the output says topictree cannot open the request on this store's host"},
	{id: "repair-count", re: `\d+ (format )?problems? in \d+ files?; topictree check lists them`, stream: "stdout",
		skill: "core/stops.md", phrase: "appears in `status` and each sync when the store has problems"},
	{id: "not-set-up", re: `^topictree: the store folder's path is not set: run topictree init `, stream: "stderr", codes: []int{1},
		skill: "core/stops.md", phrase: "it names what is missing and writes nothing"},
	{id: "git-missing", re: `^topictree: git is not installed; `, stream: "stderr", codes: []int{1},
		skill: "core/stops.md", phrase: "git missing), it names what is missing"},
	{id: "refused-kind", re: `^topictree: line \d+ of the text looks like an? [^;]+;`, stream: "stderr", codes: []int{1},
		skill: "core/stops.md", phrase: "Name the kind topictree reported"},

	// Reads and settings.
	{id: "find-json-path", re: `"path":"[^"]+"`, stream: "stdout", codes: []int{0},
		skill: "core/SKILL.md", phrase: "`topictree find <id>… --json` gives each item's `path`"},
	{id: "usage-clear-refused", re: `^topictree: topictree usage --clear is for the user to run; it is refused in an assistant's shell`, stream: "stderr", codes: []int{1},
		skill: "core/SKILL.md", phrase: "`topictree usage --clear` is the user's: it is refused in your shell"},
	{id: "settings-language", re: `^Store [^\n]*, prose \S+`, stream: "stdout", codes: []int{0},
		skill: "core/SKILL.md", phrase: "the `Store …` line of `topictree settings`"},
	{id: "settings-about", re: `^About this store\b`, stream: "stdout", codes: []int{0},
		skill: "core/SKILL.md", phrase: `is what ` + "`topictree settings`" + ` prints under "About this store"`},
	{id: "settings-refusals", re: `^Refusals\b`, stream: "stdout", codes: []int{0},
		skill: "core/SKILL.md", phrase: "what `settings` lists under Refusals"},
	{id: "settings-folders", re: `^Folders\b`, stream: "stdout", codes: []int{0},
		skill: "core/folder.md", phrase: "`topictree settings` lists the store's folders under \"Folders\""},
	{id: "status-store-path", re: `^topictree \S+ [^\n]*; store folder: \S`, stream: "stdout", codes: []int{0},
		skill: "core/SKILL.md", phrase: "this machine's clone is the store folder (`topictree status` prints its path)"},
	{id: "now-order", re: `^Decisions in force(?:: none| \(\d+\))$(?s:.*)^Open tasks(?:: none| \(\d+\))$(?s:.*)^Page \S`, stream: "stdout", codes: []int{0},
		skill: "core/SKILL.md", phrase: "the decisions in force (they override the page), the open tasks, then the page"},
	{id: "check-fix", re: `^\S+:\d+: .*\. Fix: \S`, stream: "stdout",
		skill: "core/stops.md", phrase: "`topictree check` lists each problem with its fix"},
	{id: "hand-close", re: `: task \S+ closed without an entry \(`, stream: "stdout", codes: []int{0},
		skill: "core/stops.md", phrase: "**A task closed by hand without its closing entry** (`topictree check changes` lists it)"},
	{id: "pages-edited", re: `^Pages edited but not checked in: \S`, stream: "stdout", codes: []int{0},
		skill: "core/folder.md", phrase: "and `topictree now` names an edited topic page"},
}

// goPromise is a promise of the skill that no case can pin (its output
// holds a value that changes from run to run, or only a test build makes
// it); the Go test named pins it instead.
type goPromise struct {
	id     string
	skill  string // the file under go/assistant/ that makes the promise
	phrase string // the words in that file that make it
	test   string // the Go test that pins it
	file   string // the _test.go file that holds that test
}

var goPinnedPromises = []goPromise{
	// The message names the last remote commit this store folder saw, by its hash.
	{id: "rewritten", skill: "core/stops.md", phrase: "a remote that was rewritten",
		test: "TestRewrittenRemoteMessage", file: "contract_test.go"},
	// Only the upgradetest build can point upgrade at a release host of a test's own.
	{id: "upgrade-proposed", skill: "core/SKILL.md", phrase: "it prints `proposed u…` with the upgrade",
		test: "TestUpgradeAssistantProposes", file: "upgrade_test.go"},
	{id: "upgrade-proposed-e2e", skill: "core/SKILL.md", phrase: "it prints `proposed u…` with the upgrade",
		test: "TestE2EAssistantProposalThenConfirm", file: "upgrade_e2e_test.go"},
}

// contractCase is a case folder that names markers in a contract file.
type contractCase struct {
	name    string
	ids     []string
	streams map[string]string // stdout, stderr, after.out; a missing file is empty
	code    int               // the code file; missing means 0
	problem string            // why the folder cannot be checked
}

// readContractCases reads the case folders under root that hold a contract
// file: one marker id a line, blank lines and lines starting with # left out.
// A scenario case (a scenario file) is left out unless it has a contract
// file, which is a problem for now: its scenario.out holds check ids, not
// the program's output.
func readContractCases(root string) ([]contractCase, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var out []contractCase
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(root, e.Name())
		b, err := os.ReadFile(filepath.Join(dir, "contract"))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		c := contractCase{name: e.Name(), streams: map[string]string{}}
		for _, l := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
			if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
				c.ids = append(c.ids, l)
			}
		}
		if _, err := os.Stat(filepath.Join(dir, "scenario")); err == nil {
			c.problem = "a scenario case has a contract file, and the contract test does not read scenario cases yet: their scenario.out holds check ids, not the program's output"
		}
		for _, s := range []string{"stdout", "stderr", "after.out"} {
			b, err := os.ReadFile(filepath.Join(dir, s))
			if err != nil && !os.IsNotExist(err) {
				return nil, err
			}
			c.streams[s] = strings.ReplaceAll(string(b), "\r\n", "\n")
		}
		if b, err := os.ReadFile(filepath.Join(dir, "code")); err == nil {
			n, err := strconv.Atoi(strings.TrimSpace(string(b)))
			if err != nil && c.problem == "" {
				c.problem = fmt.Sprintf("its code file holds no number: %q", b)
			}
			c.code = n
		} else if !os.IsNotExist(err) {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// contractProblems lists what does not hold: every tagged case's expected
// stream holds each marker it names and its code is one the marker allows,
// and every marker is pinned by at least one case.
func contractProblems(markers []skillMarker, cases []contractCase) []string {
	var problems []string
	byID := map[string]skillMarker{}
	res := map[string]*regexp.Regexp{}
	for _, m := range markers {
		if _, ok := byID[m.id]; ok {
			problems = append(problems, fmt.Sprintf("marker %s is in the table twice", m.id))
			continue
		}
		byID[m.id] = m
		if !slices.Contains([]string{"stdout", "stderr", "after.out"}, m.stream) {
			problems = append(problems, fmt.Sprintf("marker %s: stream %s is none of stdout, stderr and after.out", m.id, m.stream))
		}
		re, err := regexp.Compile("(?m)" + m.re)
		if err != nil {
			problems = append(problems, fmt.Sprintf("marker %s: its regular expression does not compile: %v", m.id, err))
			continue
		}
		res[m.id] = re
	}
	pinned := map[string]int{}
	for _, c := range cases {
		if c.problem != "" {
			problems = append(problems, c.name+": "+c.problem)
			continue
		}
		if len(c.ids) == 0 {
			problems = append(problems, c.name+": its contract file names no marker")
		}
		seen := map[string]bool{}
		for _, id := range c.ids {
			m, ok := byID[id]
			switch {
			case !ok:
				problems = append(problems, fmt.Sprintf("%s: unknown marker id %s in its contract file", c.name, id))
				continue
			case seen[id]:
				problems = append(problems, fmt.Sprintf("%s: its contract file names marker %s twice", c.name, id))
				continue
			}
			seen[id] = true
			re := res[id]
			if re == nil {
				continue
			}
			ok = true
			if !re.MatchString(c.streams[m.stream]) {
				ok = false
				problems = append(problems, fmt.Sprintf("%s: %s holds no line matching marker %s (%s), which %s promises: %q", c.name, m.stream, id, m.re, m.skill, m.phrase))
			}
			if len(m.codes) > 0 && !slices.Contains(m.codes, c.code) {
				ok = false
				problems = append(problems, fmt.Sprintf("%s: exits %d, and marker %s allows %s only (%s: %q)", c.name, c.code, id, codeList(m.codes), m.skill, m.phrase))
			}
			if ok {
				pinned[id]++
			}
		}
	}
	told := map[string]bool{}
	for _, m := range markers {
		if _, ok := res[m.id]; ok && pinned[m.id] == 0 && !told[m.id] {
			told[m.id] = true
			problems = append(problems, fmt.Sprintf("marker %s is pinned by no case: name it in the contract file of a case whose expected %s holds it (%s: %q)", m.id, m.stream, m.skill, m.phrase))
		}
	}
	return problems
}

func codeList(codes []int) string {
	s := make([]string, len(codes))
	for i, c := range codes {
		s[i] = strconv.Itoa(c)
	}
	return strings.Join(s, " or ")
}

// promiseProblems lists the markers whose phrase is no longer in their skill
// file; read gives a file under go/assistant/ by its slash path.
func promiseProblems(markers []skillMarker, read func(string) (string, error)) []string {
	var problems []string
	for _, m := range markers {
		if m.phrase == "" {
			problems = append(problems, fmt.Sprintf("marker %s has no phrase: the words of %s that make the promise", m.id, m.skill))
			continue
		}
		text, err := read(m.skill)
		if err != nil {
			problems = append(problems, fmt.Sprintf("marker %s: cannot read %s: %v", m.id, m.skill, err))
			continue
		}
		if !strings.Contains(strings.ReplaceAll(text, "\r\n", "\n"), m.phrase) {
			problems = append(problems, fmt.Sprintf("marker %s: %s no longer says %q; change the row, its cases and the skill file together", m.id, m.skill, m.phrase))
		}
	}
	return problems
}

func readAssistantFile(rel string) (string, error) {
	b, err := os.ReadFile(filepath.Join("assistant", filepath.FromSlash(rel)))
	return string(b), err
}

func wantProblems(t *testing.T, got []string, want []string) {
	t.Helper()
	if len(want) == 0 {
		if len(got) > 0 {
			t.Errorf("problems where none were expected:\n%s", strings.Join(got, "\n"))
		}
		return
	}
	all := strings.Join(got, "\n")
	for _, w := range want {
		if !strings.Contains(all, w) {
			t.Errorf("no problem says %q; the problems:\n%s", w, all)
		}
	}
}

// The markers the skill relies on are pinned by tagged cases, and the checks
// themselves catch what they are for, on made-up inputs.
func TestSkillContract(t *testing.T) {
	done := skillMarker{id: "done", re: `^Done\.$`, stream: "stdout", codes: []int{0}, skill: "core/SKILL.md", phrase: "done"}
	first := skillMarker{id: "first", re: `\AStore `, stream: "stdout", skill: "core/SKILL.md", phrase: "first"}
	out := func(s string) map[string]string { return map[string]string{"stdout": s} }
	for _, c := range []struct {
		name    string
		markers []skillMarker
		cases   []contractCase
		want    []string
	}{
		{"a case that holds its markers passes", []skillMarker{done, first},
			[]contractCase{{name: "c1", ids: []string{"done", "first"}, streams: out("Store x\nDone.\n")}}, nil},
		{"a stream without the marker fails", []skillMarker{done},
			[]contractCase{{name: "c1", ids: []string{"done"}, streams: out("Finished.\n")}}, []string{"c1", "stdout holds no line matching marker done"}},
		{"a marker on the wrong stream fails", []skillMarker{done},
			[]contractCase{{name: "c1", ids: []string{"done"}, streams: map[string]string{"stderr": "Done.\n"}}}, []string{"c1", "marker done"}},
		{"a first-line marker on a later line fails", []skillMarker{first},
			[]contractCase{{name: "c1", ids: []string{"first"}, streams: out("note: x\nStore y\n")}}, []string{"c1", "marker first"}},
		{"a code the marker does not allow fails", []skillMarker{done},
			[]contractCase{{name: "c1", ids: []string{"done"}, streams: out("Done.\n"), code: 1}}, []string{"c1", "exits 1", "marker done allows 0"}},
		{"an unknown id fails", []skillMarker{done},
			[]contractCase{{name: "c1", ids: []string{"done", "nosuch"}, streams: out("Done.\n")}}, []string{"c1", "unknown marker id nosuch"}},
		{"a contract file naming no id fails", []skillMarker{done},
			[]contractCase{{name: "c1", ids: []string{"done"}, streams: out("Done.\n")}, {name: "c2"}}, []string{"c2", "names no marker"}},
		{"a marker no case pins fails", []skillMarker{done, first},
			[]contractCase{{name: "c1", ids: []string{"done"}, streams: out("Done.\n")}}, []string{"marker first is pinned by no case"}},
		{"a folder that cannot be checked fails", []skillMarker{done},
			[]contractCase{{name: "c1", ids: []string{"done"}, streams: out("Done.\n")}, {name: "c2", problem: "a scenario case"}}, []string{"c2: a scenario case"}},
		{"a bad row fails", []skillMarker{done, done, {id: "bad", re: `(`, stream: "stdin"}},
			nil, []string{"marker done is in the table twice", "marker bad: stream stdin", "marker bad: its regular expression does not compile"}},
	} {
		t.Run(c.name, func(t *testing.T) { wantProblems(t, contractProblems(c.markers, c.cases), c.want) })
	}

	t.Run("reading case folders", func(t *testing.T) {
		root := t.TempDir()
		put := func(rel, s string) {
			t.Helper()
			putUsageFile(t, filepath.Join(root, filepath.FromSlash(rel)), s)
		}
		put("a/cmd", "status\n")
		put("a/contract", "# what the skill relies on\n\ndone\n  first  \n")
		put("a/stdout", "Store x\nDone.\n")
		put("a/after.out", "after\n")
		put("b/cmd", "status\n") // no contract file: not read
		put("c/contract", "done\n")
		put("c/code", "3\n")
		put("d/scenario", "")
		put("d/contract", "done\n")
		put("e/scenario", "") // a scenario case without a contract file is not read
		put("f/contract", "done\n")
		put("f/code", "x\n")
		got, err := readContractCases(root)
		if err != nil {
			t.Fatal(err)
		}
		names := []string{}
		for _, c := range got {
			names = append(names, c.name)
		}
		if !slices.Equal(names, []string{"a", "c", "d", "f"}) {
			t.Fatalf("the folders read: %v", names)
		}
		a, c, d, f := got[0], got[1], got[2], got[3]
		if !slices.Equal(a.ids, []string{"done", "first"}) || a.code != 0 || a.streams["stdout"] != "Store x\nDone.\n" ||
			a.streams["stderr"] != "" || a.streams["after.out"] != "after\n" || a.problem != "" {
			t.Errorf("a: %+v", a)
		}
		if c.code != 3 || c.streams["stdout"] != "" || c.problem != "" {
			t.Errorf("c: %+v", c)
		}
		if !strings.Contains(d.problem, "scenario") {
			t.Errorf("d, a scenario case with a contract file: %+v", d)
		}
		if !strings.Contains(f.problem, "code") {
			t.Errorf("f, an unreadable code file: %+v", f)
		}
	})

	t.Run("the cases", func(t *testing.T) {
		if len(skillMarkers) == 0 {
			t.Fatal("the table of markers is empty")
		}
		cases, err := readContractCases(filepath.Join("..", "tests", "cases"))
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range contractProblems(skillMarkers, cases) {
			t.Error(p)
		}
	})
}

// Each marker's phrase is still in its skill file: a reworded promise fails
// here, and its row changes with it.
func TestSkillPromises(t *testing.T) {
	m := skillMarker{id: "done", re: `^Done`, stream: "stdout", skill: "core/stops.md", phrase: "Exit 0 means done"}
	files := map[string]string{"core/stops.md": "When it ends, Exit 0 means done.\n"}
	read := func(rel string) (string, error) {
		s, ok := files[rel]
		if !ok {
			return "", fmt.Errorf("no file %s", rel)
		}
		return s, nil
	}
	t.Run("a phrase in its file passes", func(t *testing.T) { wantProblems(t, promiseProblems([]skillMarker{m}, read), nil) })
	gone := m
	gone.phrase = "Exit 0 means finished"
	t.Run("a phrase gone from its file fails", func(t *testing.T) {
		wantProblems(t, promiseProblems([]skillMarker{gone}, read), []string{"marker done", "core/stops.md no longer says", "Exit 0 means finished"})
	})
	missing := m
	missing.skill = "core/nosuch.md"
	t.Run("a missing skill file fails", func(t *testing.T) {
		wantProblems(t, promiseProblems([]skillMarker{missing}, read), []string{"marker done", "core/nosuch.md"})
	})
	empty := m
	empty.phrase = ""
	t.Run("a row without a phrase fails", func(t *testing.T) {
		wantProblems(t, promiseProblems([]skillMarker{empty}, read), []string{"marker done has no phrase"})
	})
	t.Run("the skill files", func(t *testing.T) {
		if len(skillMarkers) == 0 {
			t.Fatal("the table of markers is empty")
		}
		for _, p := range promiseProblems(skillMarkers, readAssistantFile) {
			t.Error(p)
		}
	})
	t.Run("the promises Go tests pin", func(t *testing.T) {
		var rows []skillMarker
		for _, g := range goPinnedPromises {
			rows = append(rows, skillMarker{id: g.id, skill: g.skill, phrase: g.phrase})
			b, err := os.ReadFile(g.file)
			if err != nil || !strings.Contains(string(b), "\nfunc "+g.test+"(t *testing.T) {") {
				t.Errorf("promise %s: %s holds no test %s (%v)", g.id, g.file, g.test, err)
			}
		}
		for _, p := range promiseProblems(rows, readAssistantFile) {
			t.Error(p)
		}
	})
}

// The message a rewritten remote stops with, which stops.md tells an
// assistant to pass on to the user, keeps its stable words; the cases cannot
// pin it, since it names a commit by its hash.
func TestRewrittenRemoteMessage(t *testing.T) {
	git := t.TempDir()
	putUsageFile(t, filepath.Join(git, "topictree", "base-dev"), "0123456789abcdef0123456789abcdef01234567\n")
	s := &State{copy: filepath.Join(t.TempDir(), "store"), gitDir: git, host: "nas", branch: "dev"}
	var b strings.Builder
	s.rewrittenMsg(&b)
	for _, re := range []string{
		`\AThe remote branch 'dev' was rewritten \(`,
		`(?m)^Reset this store folder \(ask the user first\): `,
		`log --name-status 0123456789abcdef0123456789abcdef01234567\.\.HEAD`,
		`topictree init --host nas --remote <url> --branch dev`,
	} {
		if !regexp.MustCompile(re).MatchString(b.String()) {
			t.Errorf("the message does not match %q:\n%s", re, b.String())
		}
	}
}

// The exit codes the skill names, through run's own mapping: 0 for a read
// that finishes, 1 for a refusal (its message on stderr), 3 for a write made
// here whose push is pending, and rules, which reports a refusal on stdout
// and exits 0.
func TestRunExitCodes(t *testing.T) {
	m := newUsageMachine(t)
	dir := m.store("work", nil)
	check := func(what string, wantCode int, stdout, stderr string, code int, outRe, errRe string) {
		t.Helper()
		if code != wantCode {
			t.Errorf("%s: exit %d, want %d\nstdout:\n%sstderr:\n%s", what, code, wantCode, stdout, stderr)
		}
		if !regexp.MustCompile(outRe).MatchString(stdout) {
			t.Errorf("%s: stdout does not match %q:\n%s", what, outRe, stdout)
		}
		if !regexp.MustCompile(errRe).MatchString(stderr) {
			t.Errorf("%s: stderr does not match %q:\n%s", what, errRe, stderr)
		}
	}
	o, e, code := m.run("", nil, "status")
	check("a read", 0, o, e, code, `\Atopictree \S+ [^\n]*; store folder: \S`, `\A\z`)
	o, e, code = m.run("A note.\n", nil, "add", "note", "--topic", "nosuch")
	check("a refused write", 1, o, e, code, `\A\z`, `(?s)\Atopictree: .*Nothing written\.\n\z`)
	o, e, code = m.run("", nil, "rules", "--store", "nosuch")
	check("rules on a refusal", 0, o, e, code, `(?m)\Atopictree: --store nosuch names no store`, `\A\z`)
	m.git("-C", dir, "remote", "set-url", "origin", filepath.Join(m.root, "remotes", "gone.git"))
	o, e, code = m.run("A note written while the remote is gone.\n", nil, "add", "note", "--topic", "home")
	check("a write whose push is pending", 3, o, e, code, `(?m)^Recorded note \S+ .*NOT pushed`, ``)
}
