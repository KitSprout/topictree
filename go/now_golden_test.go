package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// The now goldens pin every byte now prints, both forms, before its code is
// restructured: the sweep over the example stores under tests/stores, and the
// gap fixtures for the rare parts no example store produces. Each golden is
// one plain text file per call: the call's standard output, standard error,
// say output and exit code (nowGoldenText). A reserved line "(say)" in stdout
// stands for the next line in the say section, including a blank say line.
// The capture rejects plain stdout with a line equal to the marker. The
// store folder's absolute path is written <store>, and the separators after
// it on its line /, so that the same file holds in any temporary folder and
// on Windows. A golden is written only with the switch:
//
//	TT_UPDATE_NOW_GOLDEN=1 go test -run 'TestNowGolden|TestNowNestedEqualsBefore'
//
// and a missing one fails the test.
const (
	// nowGoldenNow is the clock of every call: 2026-12-03 in the stores' zone,
	// so that of the example stores' rechecks 2026-11-12 and 2026-12-01 are
	// due and 2026-12-05 is not.
	nowGoldenNow = "2026-12-03T01:30:00Z"
	// nowGoldenBudget is TT_BUDGET for the second pass over the example
	// stores' pages: below the bytes of any topic with a page, so the page is
	// cut to its headings, Rules and limits and Pitfalls.
	nowGoldenBudget    = "200"
	nowGoldenSayMarker = "(say)"
)

func nowGoldenDir(t *testing.T) string {
	t.Helper()
	nowGoldenWrite(t)
	d, err := filepath.Abs(filepath.Join("testdata", "now-golden"))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestNowGoldenSweep(t *testing.T) {
	goldens := filepath.Join(nowGoldenDir(t), "sweep")
	stores := filepath.Join("..", "tests", "stores")
	entries, err := os.ReadDir(stores)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		t.Fatal("no example store under tests/stores")
	}
	nowGoldenFolders(t, goldens, names)
	for _, store := range names {
		t.Run(store, func(t *testing.T) {
			from, err := filepath.Abs(filepath.Join(stores, store))
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			if err := copyTree(from, dir); err != nil {
				t.Fatal(err)
			}
			t.Chdir(dir)
			nowGoldenEnv(t, dir)
			want := filepath.Join(goldens, store)
			calls := nowGoldenCalls(t, dir)
			for _, c := range calls {
				got := nowGoldenRun(t, dir, c.args)
				checkNowGoldenFile(t, filepath.Join(want, c.file), got)
			}
			document := nowGoldenJSON(t, dir)
			checkNowGoldenJSON(t, filepath.Join(want, nowGoldenJSONFile), document)
			t.Run("oracle/now", func(t *testing.T) {
				checkNowOracle(t, nowGoldenCapture(t, dir, nil), document)
			})
			docs := nowGoldenTopicJSONs(t, dir, want, calls)
			// The second pass: the topics with a page, under a small budget.
			t.Setenv("TT_BUDGET", nowGoldenBudget)
			for _, c := range calls {
				if c.page {
					checkNowGoldenBudget(t, dir, filepath.Join(want, "budget-"+nowGoldenBudget, c.file), c.args[0])
				}
			}
			nowGoldenStale(t, want, append(append(calls, nowGoldenCall{file: nowGoldenJSONFile}), docs...))
		})
	}
}

// nowGoldenEnv fixes what the output depends on besides the store: the clock,
// the default budget, and no git (GIT_DIR names a folder that does not
// exist, as TestNowNestedEqualsBefore runs: no fetch, no note on edited pages).
func nowGoldenEnv(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("TT_TEST_NOW", nowGoldenNow)
	t.Setenv("TT_BUDGET", "")
	t.Setenv("GIT_DIR", filepath.Join(dir, "absent.git"))
}

type nowGoldenCall struct {
	args []string
	file string
	page bool // the name's page is a plain file
}

// nowGoldenCalls are now, then now <name> for every name of the store's
// tree (its topics and tree values), sorted.
func nowGoldenCalls(t *testing.T, dir string) []nowGoldenCall {
	t.Helper()
	oldState := st
	st = &State{copy: dir, ready: true}
	sto := loadStore(workSource())
	st = oldState
	if sto.Cat == nil {
		t.Fatalf("the store at %s cannot be read", dir)
	}
	var names []string
	for n := range sto.Cat.nodes {
		names = append(names, n)
	}
	sort.Strings(names)
	calls := []nowGoldenCall{{file: "now.txt"}}
	for _, n := range names {
		c := nowGoldenCall{args: []string{n}, file: "now-" + n + ".txt"}
		if p := sto.Settings.Pages; p != "" {
			if fi, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(p+n+".md"))); err == nil && fi.Mode().IsRegular() {
				c.page = true
			}
		}
		calls = append(calls, c)
	}
	return calls
}

// nowGoldenWrite says whether the goldens are written rather than compared,
// and fails the test when the switch is set in CI, so that a variable that
// leaks into a CI job cannot rewrite them.
func nowGoldenWrite(t *testing.T) bool {
	t.Helper()
	on := os.Getenv("TT_UPDATE_NOW_GOLDEN")
	if on != "" && os.Getenv("CI") != "" {
		t.Fatalf("TT_UPDATE_NOW_GOLDEN=%s is set in CI; the now goldens are written only by hand", on)
	}
	return on == "1"
}

// nowGoldenFolders fails on an entry of a goldens folder that is not the
// folder of one of the stores the test runs: a store or fixture that is gone
// would otherwise keep its goldens unread.
func nowGoldenFolders(t *testing.T, root string, stores []string) {
	t.Helper()
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !e.IsDir() || !contains(stores, e.Name()) {
			t.Errorf("golden %s belongs to no store of the test; remove it", filepath.Join(root, e.Name()))
		}
	}
}

// nowGoldenStale fails on a golden file of the folder that no call wrote: a
// name the store no longer has would otherwise keep its golden unread.
func nowGoldenStale(t *testing.T, want string, calls []nowGoldenCall) {
	t.Helper()
	known := map[string]bool{}
	for _, c := range calls {
		known[c.file] = true
		if c.page {
			known[filepath.Join("budget-"+nowGoldenBudget, c.file)] = true
		}
	}
	_ = filepath.WalkDir(want, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(want, p)
		if !known[rel] {
			t.Errorf("golden %s belongs to no call; remove it", p)
		}
		return nil
	})
}

// nowGoldenRun runs now in process against the store folder dir and returns
// the golden text of the call. A refusal is written as run writes it.
func nowGoldenRun(t *testing.T, dir string, args []string) []byte {
	t.Helper()
	return nowGoldenText(dir, nowGoldenCapture(t, dir, args))
}

func checkNowGoldenBudget(t *testing.T, dir, path, topic string) {
	t.Helper()
	got := nowGoldenCapture(t, dir, []string{topic})
	checkNowOracle(t, got, nowGoldenTopicJSON(t, dir, topic))
	checkNowGoldenFile(t, path, nowGoldenText(dir, got))
}

func TestNowGoldenAssignedReview(t *testing.T) {
	want := filepath.Join(nowGoldenDir(t), "assigned-review")
	const id = "20261122-090016-nas-0010"
	dir := storeIn(t, map[string]string{
		settingsFile: head3 + folders3 + "  'tasks/': {kind: task}\n" +
			"fields:\n  next_review: {type: date, kinds: [task]}\n" +
			"kinds:\n  task:\n    checkboxes: [\"## Steps\"]\n",
		"lists/area.md":                     "- home: The house.\n",
		"lists/owner.md":                    "- owner: The owner.\n",
		"tasks/2026-11-22 Test the pump.md": "---\nid: " + id + "\ntopic: home\nowner: owner\nnext_review: 2026-12-01\n---\n# Test the pump\n\n## Steps\n- [ ] Check the gauge ^gauge\n\n## Log\n",
	})
	nowGoldenEnv(t, dir)
	list := nowGoldenCapture(t, dir, nil)
	if !strings.Contains(list.stdout, "Test the pump  [owner: owner]  "+id) {
		t.Errorf("owner mark missing from the first group:\n%s", list.stdout)
	}
	got := nowGoldenCapture(t, dir, []string{"home"})
	if !strings.Contains(got.stdout, "[review 2026-12-01, due]  "+id) {
		t.Errorf("due review mark missing from the open task:\n%s", got.stdout)
	}
	checkNowOracle(t, got, nowGoldenTopicJSON(t, dir, "home"))
	checkNowGoldenFile(t, filepath.Join(want, "now.txt"), nowGoldenText(dir, list))
	checkNowGoldenFile(t, filepath.Join(want, "now-home.txt"), nowGoldenText(dir, got))
}

type nowGoldenOutput struct {
	stdout, stderr, say string
	code                int
	stdoutBytes         int // bytes the command would have written with say on stdout
}

type nowGoldenSayWriter struct {
	t      *testing.T
	stdout *bytes.Buffer
	text   bytes.Buffer
}

// Write leaves a marker at the start of each say line.
func (w *nowGoldenSayWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if out := w.stdout.Bytes(); len(out) > 0 && out[len(out)-1] != '\n' {
		w.t.Fatal("say output must start on a new stdout line")
	}
	lines := nowGoldenLineCount(p)
	if text := w.text.Bytes(); len(text) > 0 && text[len(text)-1] != '\n' {
		// The previous write already marked the line this write continues.
		lines--
	}
	w.stdout.WriteString(strings.Repeat(nowGoldenSayMarker+"\n", lines))
	return w.text.Write(p)
}

func nowGoldenLineCount(text []byte) int {
	lines := 0
	for range bytes.Lines(text) {
		lines++
	}
	return lines
}

func (w *nowGoldenSayWriter) capture(stderr string, code int) nowGoldenOutput {
	w.t.Helper()
	stdout, sayText := w.stdout.String(), w.text.String()
	sayLines := nowGoldenLineCount(w.text.Bytes())
	markers := 0
	for line := range strings.Lines(stdout) {
		if strings.TrimSuffix(line, "\n") == nowGoldenSayMarker {
			markers++
		}
	}
	if markers != sayLines {
		w.t.Fatalf("plain stdout contains the reserved %q marker", nowGoldenSayMarker)
	}
	return nowGoldenOutput{
		stdout:      stdout,
		stderr:      stderr,
		say:         sayText,
		code:        code,
		stdoutBytes: len(stdout) - sayLines*(len(nowGoldenSayMarker)+1) + len(sayText),
	}
}

// nowGoldenCapture runs now and keeps say output apart from plain stdout.
func nowGoldenCapture(t *testing.T, dir string, args []string) nowGoldenOutput {
	t.Helper()
	var out, errOut bytes.Buffer
	sayOut := nowGoldenSayWriter{t: t, stdout: &out}
	oldState, oldStd := st, std
	defer func() { st, std = oldState, oldStd }()
	st, std = &State{copy: dir, ready: true}, output{out: &out, err: &errOut, say: &sayOut}
	code := func() (code int) {
		defer func() {
			if r := recover(); r != nil {
				e, ok := r.(exitErr)
				if !ok {
					panic(r)
				}
				if e.msg != "" {
					errOut.WriteString("topictree: " + e.msg + "\n")
				}
				code = e.code
			}
		}()
		cmdNow(args)
		return 0
	}()
	return sayOut.capture(errOut.String(), code)
}

// nowGoldenText is the golden of one call. Each part follows a line of its
// own name; a part that does not end in a line break is followed by the
// line "(no line break at the end)".
func nowGoldenText(dir string, got nowGoldenOutput) []byte {
	var b strings.Builder
	for _, part := range []struct{ name, text string }{{"stdout", got.stdout}, {"stderr", got.stderr}, {"say", got.say}} {
		b.WriteString("#### " + part.name + "\n")
		b.WriteString(nowGoldenPart(dir, part.text))
	}
	b.WriteString("#### exit " + strconv.Itoa(got.code) + "\n")
	return []byte(b.String())
}

func TestNowGoldenUnterminatedSay(t *testing.T) {
	stdout := bytes.NewBufferString("before\n")
	sayOut := nowGoldenSayWriter{t: t, stdout: stdout}
	if _, err := sayOut.Write([]byte("complete\nfinal fragment")); err != nil {
		t.Fatal(err)
	}
	got := sayOut.capture("", 0)
	want := `#### stdout
before
(say)
(say)
#### stderr
#### say
complete
final fragment
(no line break at the end)
#### exit 0
`
	if text := string(nowGoldenText(t.TempDir(), got)); text != want {
		t.Fatalf("golden text = %q, want %q", text, want)
	}
	if wantBytes := len("before\ncomplete\nfinal fragment"); got.stdoutBytes != wantBytes {
		t.Fatalf("stdoutBytes = %d, want %d", got.stdoutBytes, wantBytes)
	}
}

// nowGoldenPart applies the same spelling to each output section.
func nowGoldenPart(dir, text string) string {
	text = nowGoldenPaths(dir, text)
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n(no line break at the end)\n"
	}
	return text
}

// nowGoldenPaths writes the store folder dir as <store>, and every \ after it
// on its line as /.
func nowGoldenPaths(dir, text string) string {
	if !strings.Contains(text, dir) {
		return text
	}
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if at := strings.Index(l, dir); at >= 0 {
			rest := strings.ReplaceAll(l[at+len(dir):], dir, "<store>")
			lines[i] = l[:at] + "<store>" + strings.ReplaceAll(rest, `\`, "/")
		}
	}
	return strings.Join(lines, "\n")
}

// nowGoldenJSONFile is the golden of now's list as the JSON document,
// beside the text one.
const nowGoldenJSONFile = "now.json"

// nowGoldenJSON renders now's list as the JSON document against the store
// folder dir, through the builder and the JSON renderer: the goldens call the
// renderers directly, while the cases run the command.
func nowGoldenJSON(t *testing.T, dir string) []byte {
	t.Helper()
	var out, errOut bytes.Buffer
	oldState, oldStd := st, std
	defer func() { st, std = oldState, oldStd }()
	st, std = &State{copy: dir, ready: true}, output{out: &out, err: &errOut, say: &out}
	var b bytes.Buffer
	if err := renderNowListJSON(&b, openReadNamed("").nowListOf(true)); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// nowGoldenTopicJSONs renders now <name> as the JSON document for each call
// with a name, through the builder and the JSON renderer, and compares it
// with its golden beside the text one (now-<name>.json, earlier-<name>.json).
// It returns the goldens' calls.
func nowGoldenTopicJSONs(t *testing.T, dir, want string, calls []nowGoldenCall) []nowGoldenCall {
	t.Helper()
	var out []nowGoldenCall
	for _, c := range calls {
		if len(c.args) != 1 || !strings.HasSuffix(c.file, ".txt") {
			continue
		}
		file := strings.TrimSuffix(c.file, ".txt") + ".json"
		document := nowGoldenTopicJSON(t, dir, c.args[0])
		checkNowGoldenDoc(t, filepath.Join(want, file), document, checkNowTopicJSONKeys)
		t.Run("oracle/"+c.args[0], func(t *testing.T) {
			checkNowOracle(t, nowGoldenCapture(t, dir, c.args), document)
		})
		out = append(out, nowGoldenCall{file: file})
	}
	return out
}

// nowGoldenTopicJSON renders now <name> as the JSON document against the
// store folder dir, as nowGoldenJSON renders the list.
func nowGoldenTopicJSON(t *testing.T, dir, name string) []byte {
	t.Helper()
	var out, errOut bytes.Buffer
	oldState, oldStd := st, std
	defer func() { st, std = oldState, oldStd }()
	st, std = &State{copy: dir, ready: true}, output{out: &out, err: &errOut, say: &out}
	var b bytes.Buffer
	if err := renderNowTopicJSON(&b, openReadNamed(name).nowTopicOf(name, true)); err != nil {
		t.Fatal(err)
	}
	if out.Len() != 0 {
		t.Errorf("building the document of now %s wrote %q", name, out.String())
	}
	return b.Bytes()
}

// checkNowGoldenJSON checks the list's document as checkNowGoldenDoc does.
func checkNowGoldenJSON(t *testing.T, path string, got []byte) {
	t.Helper()
	checkNowGoldenDoc(t, path, got, checkNowListJSONKeys)
}

// checkNowGoldenDoc checks that the document is one line with no space
// outside its texts, with every key of its kind once and in order, and
// compares it, indented, with its golden: indenting such a document is
// undone by compacting it, so the comparison holds every byte.
func checkNowGoldenDoc(t *testing.T, path string, got []byte, keys func(*testing.T, []byte)) {
	t.Helper()
	line := bytes.TrimSuffix(got, []byte("\n"))
	if !bytes.HasSuffix(got, []byte("\n")) || bytes.Contains(line, []byte("\n")) {
		t.Fatalf("the document is not one line: %q", got)
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, line); err != nil {
		t.Fatalf("the document does not read: %v", err)
	}
	if !bytes.Equal(compact.Bytes(), line) {
		t.Errorf("the document has space outside its texts")
	}
	keys(t, line)
	var indented bytes.Buffer
	if err := json.Indent(&indented, line, "", "  "); err != nil {
		t.Fatal(err)
	}
	indented.WriteString("\n")
	checkNowGoldenFile(t, path, indented.Bytes())
}

// checkNowGoldenFile compares a call's golden text with its file, or writes
// the file under the switch.
func checkNowGoldenFile(t *testing.T, path string, got []byte) {
	t.Helper()
	if nowGoldenWrite(t) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("no now golden (%v); write it with TT_UPDATE_NOW_GOLDEN=1 and read it", err)
	}
	want := string(b)
	if string(got) == want {
		return
	}
	g, w := strings.Split(string(got), "\n"), strings.Split(want, "\n")
	t.Errorf("now's output differs from %s (- golden, + now):\n%s", path, unifiedDiff(w, g, 3))
}

// TestNowGoldenGaps pins the parts of now's output that no example store
// produces, on three stores built here: nowGapFiles (the rare marks, headings,
// groups and page blocks), nowGapStatesFiles (a store whose first open
// state is not todo, with a detail level) and nowGapMarksFiles (the marks of
// a row no other store shows, and a page checked in). Each store runs now,
// then now <name> for every name of its tree, then the earlier names given,
// then the calls under a small budget and at the budget's edge.
func TestNowGoldenGaps(t *testing.T) {
	goldens := filepath.Join(nowGoldenDir(t), "gaps")
	fixtures := []struct {
		name    string
		files   map[string]string
		dirs    []string // folders made at a page's path
		earlier []string // names the store's nodes had before
		budget  string
		cut     []string // names called under the budget
		// edge: names whose page carries no marked line, called with the
		// budget at the edge of the page's fitting (nowGoldenEdge)
		edge []string
	}{
		{"pages", nowGapFiles(), []string{"pages/cellar.md"}, []string{"house", "old-nas"}, "300", []string{"boiler"}, nil},
		{"states", nowGapStatesFiles(), nil, nil, "", nil, nil},
		{"marks", nowGapMarksFiles(), nil, nil, "300", []string{"pump"}, []string{"pump"}},
	}
	var names []string
	for _, fx := range fixtures {
		names = append(names, fx.name)
	}
	nowGoldenFolders(t, goldens, names)
	for _, fx := range fixtures {
		t.Run(fx.name, func(t *testing.T) {
			dir := storeIn(t, fx.files)
			for _, d := range fx.dirs {
				if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(d), "inside"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			nowGoldenEnv(t, dir)
			want := filepath.Join(goldens, fx.name)
			calls := nowGoldenCalls(t, dir)
			for _, n := range fx.earlier {
				calls = append(calls, nowGoldenCall{args: []string{n}, file: "earlier-" + n + ".txt"})
			}
			for _, c := range calls {
				checkNowGoldenFile(t, filepath.Join(want, c.file), nowGoldenRun(t, dir, c.args))
			}
			document := nowGoldenJSON(t, dir)
			checkNowGoldenJSON(t, filepath.Join(want, nowGoldenJSONFile), document)
			t.Run("oracle/now", func(t *testing.T) {
				checkNowOracle(t, nowGoldenCapture(t, dir, nil), document)
			})
			calls = append(append(calls, nowGoldenCall{file: nowGoldenJSONFile}), nowGoldenTopicJSONs(t, dir, want, calls)...)
			if fx.name == "pages" {
				const file = "now-mixed-deferred.txt"
				t.Run("mixed-deferred", func(t *testing.T) {
					// One loft task is due on this date and the other is still folded.
					t.Setenv("TT_TEST_NOW", "2026-11-25T01:30:00Z")
					got := nowGoldenCapture(t, dir, nil)
					checkNowOracle(t, got, nowGoldenJSON(t, dir))
					checkNowGoldenFile(t, filepath.Join(want, file), nowGoldenText(dir, got))
				})
				calls = append(calls, nowGoldenCall{file: file})
			}
			var cut []nowGoldenCall
			if fx.budget != "" {
				t.Setenv("TT_BUDGET", fx.budget)
				for _, n := range fx.cut {
					c := nowGoldenCall{args: []string{n}, file: "budget-" + fx.budget + "/now-" + n + ".txt"}
					checkNowGoldenBudget(t, dir, filepath.Join(want, filepath.FromSlash(c.file)), n)
					cut = append(cut, c)
				}
			}
			for _, c := range cut {
				calls = append(calls, nowGoldenCall{file: filepath.FromSlash(c.file)})
			}
			for _, n := range fx.edge {
				calls = append(calls, nowGoldenEdge(t, dir, want, n)...)
			}
			nowGoldenStale(t, want, calls)
		})
	}
}

// nowGoldenEdge pins the byte count behind the budget: the page fits when the
// text before it, the page's head line and the page together are no longer
// than the budget; the blank line after the head is not counted. A page with
// no marked line is so shown whole with the budget one byte below what the
// call prints, and cut one byte lower. It returns the two calls.
func nowGoldenEdge(t *testing.T, dir, want, name string) []nowGoldenCall {
	t.Helper()
	t.Setenv("TT_BUDGET", "")
	whole := nowGoldenCapture(t, dir, []string{name})
	var calls []nowGoldenCall
	for i, edge := range []string{"edge-fits", "edge-cut"} {
		t.Setenv("TT_BUDGET", strconv.Itoa(whole.stdoutBytes-1-i))
		c := nowGoldenCall{args: []string{name}, file: edge + "/now-" + name + ".txt"}
		checkNowGoldenBudget(t, dir, filepath.Join(want, filepath.FromSlash(c.file)), name)
		calls = append(calls, nowGoldenCall{file: filepath.FromSlash(c.file)})
	}
	t.Setenv("TT_BUDGET", "")
	return calls
}

// nowGapID is a record's or task's id in the gap fixtures, on 2026-11-<day>.
func nowGapID(day, n int) string { return fmt.Sprintf("202611%02d-0900%02d-nas-%04x", day, n, n) }

// nowGapFiles is a store with a closed tree and open topics that, together,
// show the rare parts of now: a test decision; amends and amended by; a
// decision replaced by two; a decision with no date; a waiting task with no
// owner; a task with no id and no date; two tasks whose parents loop;
// deferred tasks whose rechecks are all due; a page whose review came the day
// before; topics with no home and with a home not in the tree; a topic whose
// page path is a folder; a page with old "as of" lines and a replaced
// citation, outside and inside the parts a cut keeps; a topic merged into
// another; a tree value with an earlier name.
func nowGapFiles() map[string]string {
	settings := head3 + "fields:\n  next_review: {type: date, kinds: [device]}\nkinds:\n  device:\n    path: '{title}.md'\n" +
		"paths:\n  'records/': {kind: record}\n  'pages/': {kind: page}\n  'lists/': {kind: list}\n  'tasks/': {kind: task}\n  'devices/': {kind: device}\n"
	files := map[string]string{
		settingsFile:     settings,
		"lists/area.md":  "- home: The house. (was: house)\n- garden: The garden.\n",
		"lists/owner.md": "- owner: The owner.\n- partner: The second.\n",
	}
	rec := func(day, n int, kind, extra, body string) string {
		id := nowGapID(day, n)
		files[recPath(id)] = recText(id, kind, extra, body)
		return id
	}
	topic := func(day, n int, extra, desc string) { rec(day, n, "topic", extra, desc+"\n") }
	topic(1, 1, "slug: nas\nunder: home", "The NAS in the office.")
	topic(1, 2, "slug: loft", "The loft, not yet placed.")
	topic(1, 3, "slug: shed\nunder: barn", "The shed by the barn.")
	topic(1, 4, "slug: cellar\nunder: home", "The cellar.")
	topic(1, 5, "slug: boiler\nunder: home", "The boiler.")
	topic(1, 6, "slug: old-nas\nunder: home", "The NAS before the move.")
	topic(2, 7, "slug: nas\nfrom: [old-nas]\nop: merge", "The NAS in the office, with the old one's history.")
	decision := func(day, n int, extra, text string) string {
		return rec(day, n, "decision", "topic: nas\n"+extra, text+sections)
	}
	decision(3, 8, "test: yes", "Try the new backup tool on a copy.")
	base := decision(3, 9, "", "Keep two copies of every share.")
	decision(4, 10, "amends: "+base, "Keep three copies of the photos share.")
	split := decision(4, 11, "", "Spin the disks down at night.")
	decision(5, 12, "replaces: "+split, "Never spin the disks down.")
	decision(5, 13, "replaces: "+split, "Spin the disks down after an hour idle.")
	undated := nowGapID(6, 14)
	files[recPath(undated)] = "---\nid: " + undated + "\nkind: decision\nhost: nas\ntopic: nas\n---\nLabel every disk." + sections
	task := func(path, head, body string) { files["tasks/"+path] = "---\n" + head + "---\n" + body }
	task("2026-11-07 Ask the vendor.md", "id: "+nowGapID(7, 15)+"\ntopic: nas\nstate: waiting\n", "# Ask the vendor about the fan\n\n## Log\n")
	task("Sort the cables.md", "topic: nas\n", "# Sort the cables\n\n## Log\n")
	task("2026-11-08 First of a loop.md", "id: "+nowGapID(8, 16)+"\ntopic: nas\nparent: "+nowGapID(8, 17)+"\n", "# First of a loop\n\n## Log\n")
	task("2026-11-08 Second of a loop.md", "id: "+nowGapID(8, 17)+"\ntopic: nas\nparent: "+nowGapID(8, 16)+"\n", "# Second of a loop\n\n## Log\n")
	task("2026-11-09 Paint the loft.md", "id: "+nowGapID(9, 18)+"\ntopic: loft\nstate: deferred\nrecheck: 2026-11-30\n", "# Paint the loft\n\n## Log\n")
	task("2026-11-09 Insulate the loft.md", "id: "+nowGapID(9, 19)+"\ntopic: loft\nstate: deferred\nrecheck: 2026-11-20\n", "# Insulate the loft\n\n## Log\n")
	files["devices/NAS box.md"] = "---\nid: " + nowGapID(10, 20) + "\ntopic: nas\nnext_review: 2026-12-02\n---\n# NAS box\n"
	files["pages/boiler.md"] = "# Boiler\n" + pointerHead + "boiler" + pointerTail + "\n\n## What it is\n" +
		"- A gas boiler, serviced as of 2026-01-10.\n- Set up as decided in " + split + ".\n- Pressure 1.5 bar as of 2026-02-01.\n\n" +
		"## Current setup\n- Runs from six to ten.\n\n## Rules and limits\n- Bleed the radiators each autumn (as of 2025-12-01).\n\n## Pitfalls\n- The pilot goes out in a draught.\n"
	return files
}

// nowGapStatesFiles is a store whose states begin with doing, not todo, and
// whose tree has a detail level: the first group is doing, a task in another
// open state carries its state under a topic, and a decision reaches a part
// through detail.
func nowGapStatesFiles() map[string]string {
	settings := head3 + "detail: true\ntree:\n  levels: [group, domain, part]\nstates:\n  - doing: open\n  - waiting: open\n  - done: closed-done\n" +
		"paths:\n  'records/': {kind: record}\n  'pages/': {kind: page}\n  'lists/': {kind: list}\n  'tasks/': {kind: task}\n"
	files := map[string]string{
		settingsFile:     settings,
		"lists/group.md": "- hardware: Boards and parts.\n\t- sensor: Sensor boards.\n\t\t- imu: Inertial sensors.\n\t\t- tof: Time-of-flight sensors.\n",
		"lists/owner.md": "- owner: The owner.\n",
	}
	id := nowGapID(11, 1)
	files[recPath(id)] = recText(id, "decision", "topic: sensor\ndetail: [imu]", "Sample the IMU at 200 Hz."+sections)
	files["tasks/2026-11-12 Solder the header.md"] = "---\nid: " + nowGapID(12, 2) + "\ntopic: sensor\n---\n# Solder the header\n\n## Log\n"
	files["tasks/2026-11-12 Wait for the boards.md"] = "---\nid: " + nowGapID(12, 3) + "\ntopic: sensor\nstate: waiting\nowner: owner\n---\n# Wait for the boards\n\n## Log\n"
	files["tasks/2026-11-13 Ship the samples.md"] = "---\nid: " + nowGapID(13, 4) + "\ntopic: sensor\nstate: done\n---\n# Ship the samples\n\n## Log\n"
	return files
}

// nowGapMarksFiles is a store with a state of its own (review) and tasks that
// show the marks of a row no other store shows: a waiting task with an owner,
// an open checkbox and a blocker that is closed (listed in the first group
// with its state and checkbox); a waiting task blocked by an open one; a
// monitoring task with an owner, a recheck that is due and a child task
// whose recheck is not; a deferred task with an owner and a due recheck; a
// task in the store's own state with an owner and a child. Its topic pump
// has a page checked in on 2026-11-15, a decision and a note after that and
// a decision before; two pages whose review came today and 13 days ago.
func nowGapMarksFiles() map[string]string {
	settings := head3 + "fields:\n  next_review: {type: date, kinds: [device]}\nkinds:\n  task:\n    checkboxes: [\"## Steps\"]\n  device:\n    path: '{title}.md'\n" +
		"states:\n  - todo: open\n  - waiting: open\n  - deferred: open\n  - monitoring: open\n  - review: open\n  - done: closed-done\n" +
		"paths:\n  'records/': {kind: record}\n  'pages/': {kind: page}\n  'lists/': {kind: list}\n  'tasks/': {kind: task}\n  'devices/': {kind: device}\n"
	files := map[string]string{
		settingsFile:     settings,
		"lists/area.md":  "- home: The house.\n",
		"lists/owner.md": "- owner: The owner.\n- partner: The second.\n",
	}
	rec := func(day, n int, kind, extra, body string) string {
		id := nowGapID(day, n)
		files[recPath(id)] = recText(id, kind, extra, body)
		return id
	}
	rec(1, 1, "topic", "slug: pump\nunder: home", "The heat pump.\n")
	rec(14, 2, "decision", "topic: pump", "Run the pump at 45 degrees."+sections)
	rec(15, 3, "change", "topic: pump\npage: pages/pump.md", "Wrote the page.\n")
	rec(20, 4, "decision", "topic: pump", "Defrost before seven."+sections)
	rec(21, 5, "note", "topic: pump", "The fan hums at night.\n")
	task := func(day, n int, title, head, body string) string {
		id := nowGapID(day, n)
		files["tasks/2026-11-"+fmt.Sprintf("%02d", day)+" "+title+".md"] = "---\nid: " + id + "\ntopic: pump\n" + head + "---\n# " + title + "\n\n" + body + "## Log\n"
		return id
	}
	done := task(16, 6, "Order the part", "state: done\n", "")
	task(16, 7, "Wait for the part", "state: waiting\nowner: partner\nblocked_by: "+done+"\n", "## Steps\n- [ ] Measure the box ^size\n\n")
	mon := task(17, 8, "Watch the defrost", "state: monitoring\nowner: owner\nrecheck: 2026-12-01\n", "")
	task(17, 9, "Watch the drain", "state: monitoring\nparent: "+mon+"\nrecheck: 2026-12-20\n", "")
	task(18, 10, "Wait for the defrost", "state: waiting\nblocked_by: "+mon+"\n", "")
	task(18, 11, "Repaint the casing", "state: deferred\nowner: owner\nrecheck: 2026-11-25\n", "")
	rev := task(19, 12, "Review the settings", "state: review\nowner: partner\n", "")
	task(19, 13, "Review the timer", "state: review\nparent: "+rev+"\n", "")
	files["devices/Pump unit.md"] = "---\nid: " + nowGapID(22, 14) + "\ntopic: pump\nnext_review: 2026-12-03\n---\n# Pump unit\n"
	files["devices/Pump valve.md"] = "---\nid: " + nowGapID(22, 15) + "\ntopic: pump\nnext_review: 2026-11-20\n---\n# Pump valve\n"
	files["pages/pump.md"] = "# Pump\n" + pointerHead + "pump" + pointerTail + "\n\n## What it is\n- An air-to-water heat pump.\n\n" +
		"## Current setup\n- Flow at 45 degrees.\n\n## Rules and limits\n- Keep the grille clear.\n\n## Pitfalls\n- Ice on the fan in January.\n"
	return files
}
