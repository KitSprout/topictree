package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"topictree/internal/calllog"
	"topictree/internal/userconf"
)

// ul is one usage line, made as the program makes one.
func ul(at string, cmd, caller, session, store string, code int, ms int64, kind string, proposal bool, git int) []byte {
	b, _ := json.Marshal(usageRecord{
		T: at, V: "0.14.0", Cmd: cmd, Flags: []string{}, Store: store, Caller: caller,
		Session: session, Code: code, Ms: ms, Kind: kind, Proposal: proposal, Git: git,
	})
	return b
}

// numbersFixture is a log of 12 lines.
func numbersFixture() [][]byte {
	const t0 = "2026-12-01T09:00:00+08:00"
	return [][]byte{
		ul(t0, "add", "user", "", "main", 0, 10, "", false, 1),
		ul("2026-12-01T09:01:00+08:00", "add", "assistant", "s1", "main", 0, 20, "", true, 2),
		ul("2026-12-01T09:02:00+08:00", "add", "assistant", "s1", "main", 1, 40, "refused", false, 3),
		ul("2026-12-01T09:03:00+08:00", "add", "user", "", "main", 0, 30, "", false, 4),
		ul("2026-12-01T09:04:00+08:00", "find", "user", "", "main", 0, 5, "", false, 0),
		ul("2026-12-01T09:05:00+08:00", "find", "user", "", "main", 0, 15, "", false, 0),
		ul("2026-12-01T09:06:00+08:00", "find", "user", "", "main", 3, 25, "locked", false, 1),
		ul("2026-12-01T09:07:00+08:00", "help", "user", "", "", 1, 1, "refused", false, 0),
		ul("2026-12-01T09:08:00+08:00", "help", "assistant", "s1", "", 0, 2, "", false, 0),
		ul("2026-12-01T09:09:00+08:00", "help", "assistant", "s1", "", 0, 3, "", false, 0),
		ul("2026-12-01T09:10:00+08:00", "status", "assistant", "s2", "main", 1, 7, "refused", false, 0),
		ul("2026-12-02T10:00:00+08:00", "status", "assistant", "s2", "main", 1, 9, "usage", false, 0),
	}
}

func cmdRow(t *testing.T, s usageSummary, name string) usageCommand {
	t.Helper()
	for _, c := range s.Commands {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("no row for %s in %+v", name, s.Commands)
	return usageCommand{}
}

func usageCountOf(rows []usageCount, label, caller string) int {
	for _, r := range rows {
		if r.Label == label && r.Caller == caller {
			return r.N
		}
	}
	return 0
}

func TestUsageSummaryNumbers(t *testing.T) {
	s := summarise(numbersFixture(), false)
	if s.Calls != 12 || s.Skipped != 0 {
		t.Fatalf("calls %d skipped %d", s.Calls, s.Skipped)
	}
	// the lower middle of an even count; average git to one decimal in the text
	add := cmdRow(t, s, "add")
	if add.Calls != 4 || add.Median != 20 || add.Slowest != 40 || add.AvgGit != 2.5 {
		t.Errorf("add %+v", add)
	}
	find := cmdRow(t, s, "find")
	if find.Calls != 3 || find.Median != 15 || find.Slowest != 25 || fmt.Sprintf("%.1f", find.AvgGit) != "0.3" {
		t.Errorf("find %+v", find)
	}
	if h := cmdRow(t, s, "help"); h.Calls != 3 || h.Median != 2 || h.Slowest != 3 {
		t.Errorf("help %+v", h)
	}
	if s.Commands[0].Name != "add" {
		t.Errorf("commands are not by calls: %+v", s.Commands)
	}
	// a help call with exit 1 is not a refusal
	want := map[[2]string]int{{"refused", "assistant"}: 2, {"usage", "assistant"}: 1, {"locked", "user"}: 1}
	n := 0
	for _, r := range s.Refusals {
		n += r.N
		if want[[2]string{r.Label, r.Caller}] != r.N {
			t.Errorf("refusal %+v", r)
		}
	}
	if n != 4 {
		t.Errorf("%d refusals: %+v", n, s.Refusals)
	}
	// every non-zero exit counts, but the bare help call
	if a, u := usageCountOf(s.Exits, "assistant", ""), usageCountOf(s.Exits, "user", ""); a != 3 || u != 1 {
		t.Errorf("non-zero exits: assistant %d, user %d: %+v", a, u, s.Exits)
	}
	text := s.text()
	for _, w := range []string{"12 calls", "2026-12-01T09:00:00+08:00", "2026-12-02T10:00:00+08:00", "2.5", "0.3"} {
		if !strings.Contains(text, w) {
			t.Errorf("the text lacks %q:\n%s", w, text)
		}
	}
	if !strings.Contains(text, "killed") {
		t.Errorf("the text does not say that a killed run leaves no line:\n%s", text)
	}
}

func TestUsageSummaryColumnCells(t *testing.T) {
	const combining = "cafe\u0301"
	s := summarise([][]byte{
		ul("", combining, "user", "", "", 0, 5, "", false, 0),
		ul("", "資料整理", "user", "", "", 0, 25, "", false, 2),
	}, false)
	want := "Commands\n" +
		"  command   calls  median ms  slowest ms  avg git\n" +
		"  " + combining + "          1          5           5      0.0\n" +
		"  資料整理      1         25          25      2.0\n"
	if got := s.text(); !strings.Contains(got, want) {
		t.Errorf("command columns should align in terminal cells:\n%s\nwant table:\n%s", got, want)
	}
}

func TestUsageSummarySessions(t *testing.T) {
	var lines [][]byte
	at := func(i int) string { return time.Date(2026, 12, 1, 9, i, 0, 0, time.UTC).Format(time.RFC3339) }
	i := 0
	add := func(cmd, session string, code int, kind string, proposal bool) {
		lines = append(lines, ul(at(i), cmd, "assistant", session, "main", code, 5, kind, proposal, 0))
		i++
	}
	add("add", "old", 0, "", false)
	add("add", "a", 0, "", true)
	add("update", "a", 1, "refused", false)
	add("update", "a", 1, "refused", false) // the same refusal again: one repeat
	add("update", "a", 1, "refused", false) // and again: a second
	add("add", "a", 1, "refused", false)    // another command: no repeat
	add("help", "a", 0, "", false)
	add("help", "a", 1, "refused", false) // a help lookup that found nothing: no refusal
	add("help", "a", 1, "refused", false)
	add("find", "b", 0, "", false)
	add("find", "a", 0, "", false) // session a is the newest again
	s := summarise(lines, false)
	if len(s.Sessions) != 3 || s.Sessions[0].ID != "a" || s.Sessions[1].ID != "b" || s.Sessions[2].ID != "old" {
		t.Fatalf("sessions: %+v", s.Sessions)
	}
	a := s.Sessions[0]
	if a.Calls != 9 || a.Proposals != 1 || a.Refusals != 4 || a.Repeats != 2 || a.Help != 3 {
		t.Errorf("session a: %+v", a)
	}
	// at most ten, newest first
	lines = nil
	i = 0
	for n := 0; n < 15; n++ {
		add("find", fmt.Sprintf("s%02d", n), 0, "", false)
	}
	s = summarise(lines, false)
	if len(s.Sessions) != 10 || s.Sessions[0].ID != "s14" || s.Sessions[9].ID != "s05" {
		t.Errorf("sessions: %+v", s.Sessions)
	}
}

func TestUsageSummarySkipsBadLines(t *testing.T) {
	good1 := ul("2026-12-01T09:00:00+08:00", "add", "user", "", "main", 0, 10, "", false, 0)
	good2 := ul("2026-12-01T09:01:00+08:00", "find", "user", "", "main", 0, 20, "", false, 0)
	huge := []byte(`{"cmd":"` + strings.Repeat("x", 5<<20) + `"}`)
	lines := [][]byte{
		good1,
		{},
		[]byte(`{"t":"2026-12-01T09:00:00+08:00","cmd":"add"`),
		[]byte(`["cmd","add"]`),
		huge,
		[]byte(`{"cmd":7}`),
		[]byte(`2026-12-01T09:00:00.123+08:00 4242 0a1b2c3d start ["add"]`),
		good2,
	}
	s := summarise(lines, false)
	if s.Calls != 2 || s.Skipped != 6 {
		t.Fatalf("calls %d skipped %d", s.Calls, s.Skipped)
	}
	if !strings.Contains(s.text(), "6 lines") {
		t.Errorf("the text does not report the skipped lines:\n%s", s.text())
	}

	// through the file, and the command: exit 0. A blank line is dropped by
	// the reader and is not counted; a line over the reader's limit is.
	isolateConfig(t)
	file := usageFile()
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	var b []byte
	for _, l := range lines {
		b = append(append(b, l...), '\n')
	}
	if err := os.WriteFile(file, b, 0o600); err != nil {
		t.Fatal(err)
	}
	out, code := usageRun(t, nil)
	if code != 0 || !strings.Contains(out, "2 calls") || !strings.Contains(out, "5 lines") {
		t.Errorf("exit %d:\n%s", code, out)
	}
}

func TestUsageHandEditedLog(t *testing.T) {
	// control characters and escape sequences in a hand-edited line are not printed as they are
	bad := ul("2026-12-01T09:00:00+08:00", "add\x1b[31m", "user\nforged", "id\x07", "m\x1b", 1, -5, "bogus\r", false, -1)
	s := summarise([][]byte{bad}, false)
	text := s.text()
	if strings.ContainsAny(text, "\x1b\x07\r") || strings.Contains(text, "\nforged") {
		t.Errorf("control characters in the text: %q", text)
	}
	if s.Calls != 1 {
		t.Errorf("calls %d", s.Calls)
	}
}

func TestUsageNoNames(t *testing.T) {
	at := func(i int) string { return time.Date(2026, 12, 1, 9, i, 0, 0, time.UTC).Format(time.RFC3339) }
	lines := [][]byte{
		ul(at(0), "add", "user", "sess-private-1", "phoenix", 0, 5, "", false, 0),
		ul(at(1), "deploy-site", "user", "sess-private-2", "phoenix", 0, 5, "", false, 0),
		ul(at(2), "deploy-site", "user", "sess-private-1", "main", 0, 5, "", false, 0),
		ul(at(3), "unknown", "user", "", "all", 1, 5, "refused", false, 0),
		ul(at(4), "help", "user", "", "", 0, 5, "", false, 0),
		ul(at(5), "nightly-sync", "job", "sess-private-3", "phoenix", 0, 5, "", false, 0),
	}
	want := `6 calls, 2026-12-01T09:00:00Z to 2026-12-01T09:05:00Z

Commands
  command    calls  median ms  slowest ms  avg git
  command-1      2          5           5      0.0
  add            1          5           5      0.0
  command-2      1          5           5      0.0
  help           1          5           5      0.0
  unknown        1          5           5      0.0

Refusals by kind and caller
  kind     caller  calls
  refused    user      1

Non-zero exits by caller
  caller  calls
  user        1

Calls by store
  store    calls
  store-1      3
  all          1
  store-2      1

Sessions, newest first (at most 10)
  session    calls  proposals  refusals  repeated  help
  session-3      1          0         0         0     0
  session-1      2          0         0         0     0
  session-2      1          0         0         0     0

A call that is killed leaves no line, so it is not counted here.
`
	if text := summarise(lines, true).text(); text != want {
		t.Errorf("--no-names summary:\n%s\nwant:\n%s", text, want)
	}
	s := summarise(lines, true)
	// labels by first appearance: the same name is the same label
	cmdRow(t, s, "command-1") // deploy-site
	if cmdRow(t, s, "command-1").Calls != 2 || cmdRow(t, s, "command-2").Calls != 1 {
		t.Errorf("commands: %+v", s.Commands)
	}
	names := summarise(lines, false).text()
	if !strings.Contains(names, "phoenix") || !strings.Contains(names, "sess-private-1") || !strings.Contains(names, "deploy-site") {
		t.Errorf("the names are left out without --no-names:\n%s", names)
	}
}

// usageRun runs cmdUsage and gives what it printed and its exit status.
func usageRun(t *testing.T, args []string) (out string, code int) {
	t.Helper()
	usage.read = false
	return runCaptured(t, func() { cmdUsage(args) })
}

func setUsageConfig(t *testing.T, lines string) {
	t.Helper()
	p := userconf.Path()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestUsageNoFile(t *testing.T) {
	isolateConfig(t)
	// off, and no file: it says so, and how to turn the log on
	out, code := usageRun(t, nil)
	want := fmt.Sprintf(usageOffHint, userconf.Path())
	if code != 0 || !strings.Contains(out, want) {
		t.Errorf("off: exit %d\n%s\nwant the line %q", code, out, want)
	}
	if _, err := os.Stat(filepath.Dir(usageFile())); err == nil {
		t.Error("the call made the logs folder")
	}
	// on, no file yet
	setUsageConfig(t, "[log]\nusage = on\n")
	out, code = usageRun(t, nil)
	if code != 0 || !strings.Contains(out, "no call was recorded yet") || strings.Contains(out, "usage log: off") {
		t.Errorf("on: exit %d\n%s", code, out)
	}
	// off, with a file left from before: the summary is shown, with the note that the log is off
	setUsageConfig(t, "[log]\nusage = off\n")
	if err := calllog.Append(usageFile(), ul("2026-12-01T09:00:00+08:00", "add", "user", "", "main", 0, 10, "", false, 0)); err != nil {
		t.Fatal(err)
	}
	out, code = usageRun(t, nil)
	if code != 0 || !strings.Contains(out, "1 call") || !strings.Contains(out, "usage log: off") {
		t.Errorf("off with a file: exit %d\n%s", code, out)
	}
}

func TestUsageOptions(t *testing.T) {
	isolateConfig(t)
	for _, args := range [][]string{{"--clear", "--no-names"}, {"--no-names", "--clear"}, {"--json"}, {"x"}, {"--clear", "--clear"}} {
		usage.read = false
		var kind string
		out, code := runCaptured(t, func() {
			defer func() {
				if r := recover(); r != nil {
					kind = r.(exitErr).kind
					panic(r)
				}
			}()
			cmdUsage(args)
		})
		if code != 1 || kind != kindUsage || !strings.Contains(out, "usage: topictree usage") {
			t.Errorf("%v: exit %d kind %q: %s", args, code, kind, out)
		}
	}
}

func TestUsageClear(t *testing.T) {
	home := isolateConfig(t)
	setUsageConfig(t, "[log]\nusage = on\n")
	logs := filepath.Dir(usageFile())
	mine := filepath.Join(home, "mine.log")
	put := func(p string) {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	files := []string{"usage.log", "usage.log.1", "usage.log.lock", "topictree-debug.log", "topictree-debug.log.1", "topictree-debug.log.lock"}
	fill := func() {
		for _, f := range files {
			put(filepath.Join(logs, f))
		}
		put(mine)
	}
	exists := func(p string) bool { _, err := os.Lstat(p); return err == nil }

	// an assistant and a job: refused, nothing removed
	for _, env := range [][2]string{{"CLAUDECODE", "1"}, {"TOPICTREE_JOB", "nightly"}} {
		fill()
		t.Setenv(env[0], env[1])
		var kind string
		out, code := runCaptured(t, func() {
			defer func() {
				if r := recover(); r != nil {
					kind = r.(exitErr).kind
					panic(r)
				}
			}()
			usage.read = false
			cmdUsage([]string{"--clear"})
		})
		if code != 1 || kind != kindRefused {
			t.Errorf("%s: exit %d kind %q: %s", env[0], code, kind, out)
		}
		for _, f := range files {
			if !exists(filepath.Join(logs, f)) {
				t.Errorf("%s: %s was removed", env[0], f)
			}
		}
		t.Setenv(env[0], "")
	}

	// a person: the files of the default place go, and are named; a file
	// TOPICTREE_DEBUG names stays
	fill()
	t.Setenv("TOPICTREE_DEBUG", mine)
	out, code := usageRun(t, []string{"--clear"})
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	for _, f := range files {
		p := filepath.Join(logs, f)
		if exists(p) {
			t.Errorf("%s is still there", f)
		}
		if !strings.Contains(out, p) {
			t.Errorf("the output does not name %s:\n%s", p, out)
		}
	}
	if !exists(mine) || strings.Contains(out, mine) {
		t.Errorf("the file TOPICTREE_DEBUG names was touched:\n%s", out)
	}
	if exists(usageFile()) {
		t.Error("usage.log exists after --clear")
	}

	// the debug file named is the default one: it stays too
	fill()
	t.Setenv("TOPICTREE_DEBUG", filepath.Join(logs, "topictree-debug.log"))
	if out, code = usageRun(t, []string{"--clear"}); code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	if !exists(filepath.Join(logs, "topictree-debug.log")) || exists(usageFile()) {
		t.Errorf("clear with the debug file named:\n%s", out)
	}
	t.Setenv("TOPICTREE_DEBUG", "")

	// nothing to remove
	usageRun(t, []string{"--clear"})
	for _, f := range files {
		os.Remove(filepath.Join(logs, f))
	}
	out, code = usageRun(t, []string{"--clear"})
	if code != 0 || !strings.Contains(out, "Nothing to remove") {
		t.Errorf("nothing there: exit %d\n%s", code, out)
	}
}

// run() writes no usage line for a usage --clear that was carried out; a
// refused one writes its line.
func TestUsageClearWritesNoLine(t *testing.T) {
	captureStd(t)
	isolateConfig(t)
	setUsageConfig(t, "[log]\nusage = on\n")
	if code := run([]string{"usage"}); code != 0 {
		t.Fatalf("usage exit %d", code)
	}
	if !fileExists(usageFile()) {
		t.Fatal("usage wrote no line")
	}
	t.Setenv("CLAUDECODE", "1")
	if code := run([]string{"usage", "--clear"}); code != 1 {
		t.Fatalf("clear from an assistant's shell: exit %d", code)
	}
	t.Setenv("CLAUDECODE", "")
	b, err := os.ReadFile(usageFile())
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	var last usageEntry
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &last); err != nil || len(lines) != 2 ||
		last.Cmd != "usage" || !reflect.DeepEqual(last.Flags, []string{"--clear"}) || last.Kind != kindRefused || last.Code != 1 {
		t.Fatalf("a refused clear: %d lines, the last %+v %v", len(lines), last, err)
	}
	if code := run([]string{"usage", "--clear"}); code != 0 {
		t.Fatalf("clear exit %d", code)
	}
	if fileExists(usageFile()) {
		t.Error("usage --clear left a usage line")
	}
}

// Codex's shell is an assistant's shell: its clear is refused and removes
// nothing.
func TestUsageClearRefusedInCodex(t *testing.T) {
	captureStd(t)
	isolateConfig(t)
	for _, v := range append([]string{"TOPICTREE_JOB", commandByVar}, chatAssistantVars...) {
		t.Setenv(v, "")
	}
	setUsageConfig(t, "[log]\nusage = on\n")
	run([]string{"version"})
	before, err := os.ReadFile(usageFile())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEX_THREAD_ID", "thread-1")
	if code := run([]string{"usage", "--clear"}); code != 1 {
		t.Fatalf("clear in Codex's shell: exit %d", code)
	}
	after, err := os.ReadFile(usageFile())
	if err != nil || !strings.HasPrefix(string(after), string(before)) || !strings.Contains(string(after[len(before):]), `"caller":"assistant"`) {
		t.Errorf("the log after a refused clear: %q %v", after, err)
	}
}

// With no call recorded, --no-names does not print the config file's path.
func TestUsageNoNamesEmptyHidesPath(t *testing.T) {
	isolateConfig(t)
	out, code := usageRun(t, []string{"--no-names"})
	if code != 0 || strings.Contains(out, userconf.Path()) || !strings.Contains(out, "<the config file>") {
		t.Errorf("exit %d:\n%s", code, out)
	}
}

// A bare call (help, exit 1) is neither a refusal nor a non-zero exit.
func TestUsageHelpNotAnExit(t *testing.T) {
	const t0 = "2026-12-01T09:00:00+08:00"
	s := summarise([][]byte{ul(t0, "help", "user", "", "", 1, 1, "", false, 0), ul(t0, "add", "user", "", "work", 1, 1, kindRefused, false, 1)}, false)
	if len(s.Exits) != 1 || s.Exits[0].N != 1 {
		t.Errorf("exits: %+v", s.Exits)
	}
}

func fileExists(p string) bool { _, err := os.Lstat(p); return err == nil }
