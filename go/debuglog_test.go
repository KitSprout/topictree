package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"topictree/internal/calllog"
	"topictree/internal/gitrun"
)

// debugEntry is one debug line read back.
type debugEntry struct {
	time, pid, id, kind, rest string
}

// reFetchAge is the line of status that changes from one call to the next.
var reFetchAge = regexp.MustCompile(`(?m)^last fetch: .*$`)

// sameOutput compares two outputs of status, the age of the last fetch left out.
func sameOutput(a, b string) bool {
	return reFetchAge.ReplaceAllString(a, "") == reFetchAge.ReplaceAllString(b, "")
}

var reDebugTime = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}(Z|[+-]\d\d:\d\d)$`)

// readDebug reads a debug file's lines, the header of a named file left
// out; a missing file has none.
func readDebug(t *testing.T, p string) []debugEntry {
	t.Helper()
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []debugEntry
	for _, l := range strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") {
		if l == "" || l == calllog.NamedHeader {
			continue
		}
		f := strings.SplitN(l, " ", 5)
		if len(f) < 4 {
			t.Fatalf("a debug line has too few fields: %q", l)
		}
		e := debugEntry{time: f[0], pid: f[1], id: f[2], kind: f[3]}
		if len(f) == 5 {
			e.rest = f[4]
		}
		if !reDebugTime.MatchString(e.time) || !regexp.MustCompile(`^\d+$`).MatchString(e.pid) || !regexp.MustCompile(`^[0-9a-f]{8}$`).MatchString(e.id) {
			t.Errorf("a debug line's time, pid or call id: %q", l)
		}
		out = append(out, e)
	}
	return out
}

func (m *usageMachine) debugFile() string {
	return filepath.Join(m.configDir(), "logs", "topictree-debug.log")
}

// kinds lists the entries of one kind.
func kinds(es []debugEntry, kind string) []debugEntry {
	var out []debugEntry
	for _, e := range es {
		if e.kind == kind {
			out = append(out, e)
		}
	}
	return out
}

// pids lists the processes that wrote the entries, in order of first line.
func pids(es []debugEntry) []string {
	var out []string
	for _, e := range es {
		if !slices.Contains(out, e.pid) {
			out = append(out, e.pid)
		}
	}
	return out
}

// With TOPICTREE_DEBUG unset or empty and the usage log off, a call makes no
// logs folder and sets no git observer; a phase costs no clock reading or
// allocation.
func TestDebugOffTouchesNothing(t *testing.T) {
	m := newUsageMachine(t)
	m.store("work", nil)
	observed := filepath.Join(m.root, "observed")
	for _, v := range [][]string{nil, {"TOPICTREE_DEBUG="}} {
		_ = os.Remove(observed)
		more := append([]string{testObserverVar + "=" + observed}, v...)
		if _, errOut, code := m.run("", more, "status"); code != 0 || errOut != "" {
			t.Errorf("%q: status gave %d: %s", v, code, errOut)
		}
		if _, _, code := m.run("a text", more, "add", "note", "--topic", "nosuch"); code != 1 {
			t.Errorf("%q: the write was not refused (%d)", v, code)
		}
		if _, err := os.Lstat(filepath.Join(m.configDir(), "logs")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%q: a logs folder is there (%v)", v, err)
		}
		if b, _ := os.ReadFile(observed); len(b) == 0 || strings.Contains(string(b), "set") {
			t.Errorf("%q: the git observer: %q, want nil each time", v, b)
		}
	}
	debugOn = false
	if n := testing.AllocsPerRun(100, func() { debugPhase("setup")() }); n != 0 {
		t.Errorf("a phase with the debug log off allocates %v times", n)
	}
}

// A value that is neither 1 nor an absolute path: one line on stderr, no
// file, the exit status unchanged.
func TestDebugBadValue(t *testing.T) {
	m := newUsageMachine(t)
	m.store("work", nil)
	out0, _, code0 := m.run("", nil, "status")
	for _, v := range []string{"yes", "0", filepath.Join("logs", "debug.log")} {
		out, errOut, code := m.run("", []string{"TOPICTREE_DEBUG=" + v}, "status")
		if code != code0 || !sameOutput(out, out0) {
			t.Errorf("%q: status gave %d, want %d; output changed:\n%s", v, code, code0, out)
		}
		if strings.Count(errOut, debugRefused) != 1 || strings.Count(errOut, "\n") != 1 {
			t.Errorf("%q: stderr should be the one line:\n%s", v, errOut)
		}
		if _, err := os.Lstat(filepath.Join(m.configDir(), "logs")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%q: a logs folder is there (%v)", v, err)
		}
		for _, d := range []string{m.root, filepath.Join(m.root, "stores", "work")} {
			if _, err := os.Lstat(filepath.Join(d, "logs")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("%q: the relative path was made in %s (%v)", v, d, err)
			}
		}
	}
}

// A named file is taken only under its guards; each refusal says why, and
// leaves the file as it was, never renamed or grown.
func TestDebugNamedFileGuards(t *testing.T) {
	m := newUsageMachine(t)
	dir := m.store("work", nil)
	_, _, code0 := m.run("", nil, "status")

	big := filepath.Join(m.root, "data.db")
	var b bytes.Buffer
	for b.Len() < 2<<20 {
		b.WriteString("a row of the user's own data, not a debug log\n")
	}
	if err := os.WriteFile(big, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	notes := filepath.Join(m.root, "notes.md")
	putUsageFile(t, notes, "# My notes\n")
	header := filepath.Join(m.root, "ours.log")
	putUsageFile(t, header, calllog.NamedHeader+"\n")
	empty := filepath.Join(m.root, "empty.rc")
	putUsageFile(t, empty, "")
	putUsageFile(t, filepath.Join(m.root, "proj", "README.md"), "# Project\n")
	// .GIT names the store's git folder where the file system ignores case
	caseDir := filepath.Join(dir, ".GIT")
	_, err := os.Stat(caseDir)
	caseFold := err == nil
	if !caseFold {
		t.Logf("the file system tells .GIT from .git: the .GIT folder case is left out")
	}
	type guard struct {
		name, path string
		more       []string
	}
	guards := []guard{
		{"a 2 MiB file without the header", big, nil},
		{"a typo naming notes", notes, nil},
		{"the config file", filepath.Join(m.configDir(), "config"), nil},
		{"a hook in the store's git folder", filepath.Join(dir, ".git", "hooks", "pre-push"), nil},
		{"a new file in the store's git folder", filepath.Join(dir, ".git", "hooks", "post-merge"), nil},
		{"a folder that is missing", filepath.Join(m.root, "missing", "debug.log"), nil},
		{"a path with ..", m.root + string(filepath.Separator) + "stores" + string(filepath.Separator) + ".." + string(filepath.Separator) + "fresh.log", nil},
		{"an assistant's shell", filepath.Join(m.root, "agent.log"), []string{"CLAUDECODE=1"}},
		{"an assistant's shell, a file with the header", header, []string{"CLAUDECODE=1"}},
		{"a job", filepath.Join(m.root, "job.log"), []string{"TOPICTREE_JOB=x"}},
		{"Codex's shell", filepath.Join(m.root, "codex.log"), []string{"CODEX_THREAD_ID=x"}},
		{"a path that ends in a separator", filepath.Join(m.root, "newlogs") + string(filepath.Separator), nil},
		{"an empty file of the user's", empty, nil},
		{"a path that ends in .git", filepath.Join(m.root, "proj", ".git"), nil},
		{"a path that ends in .GIT", filepath.Join(m.root, "proj", ".GIT"), nil},
		{"a path through a .GIT folder", filepath.Join(caseDir, "hooks", "post-merge"), nil},
	}
	if !caseFold {
		guards = guards[:len(guards)-1] // the folder is not the git folder there
	}
	if runtime.GOOS != "windows" {
		link := filepath.Join(m.root, "link.log")
		if err := os.Symlink(header, link); err != nil {
			t.Fatal(err)
		}
		hooks := filepath.Join(m.root, "hooks")
		if err := os.Symlink(filepath.Join(dir, ".git", "hooks"), hooks); err != nil {
			t.Fatal(err)
		}
		guards = append(guards,
			guard{"a link to a file with the header", link, nil},
			guard{"a folder that is a link into the git folder", filepath.Join(hooks, "post-merge"), nil})
	}
	hard := filepath.Join(m.root, "hard.log")
	if err := os.Link(header, hard); err == nil {
		guards = append(guards, guard{"a file with a second name", hard, nil})
	}
	read := func(p string) []byte {
		b, err := os.ReadFile(p)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		if err != nil {
			return nil
		}
		return b
	}
	beside := func(g guard) map[string]bool {
		there := map[string]bool{}
		for _, p := range []string{g.path + ".1", g.path + ".lock", header + ".1", header + ".lock"} {
			_, err := os.Lstat(p)
			there[p] = err == nil
		}
		return there
	}
	for _, g := range guards {
		before, beforeHeader, besideBefore := read(g.path), read(header), beside(g)
		_, errOut, code := m.run("", append([]string{"TOPICTREE_DEBUG=" + g.path}, g.more...), "status")
		if code != code0 {
			t.Errorf("%s: status gave %d, want %d", g.name, code, code0)
		}
		if strings.Count(errOut, debugRefused+": ") != 1 {
			t.Errorf("%s: stderr should name the refusal and its reason once:\n%s", g.name, errOut)
		}
		if after := read(g.path); !bytes.Equal(after, before) {
			t.Errorf("%s: the file changed: %d bytes, was %d", g.name, len(after), len(before))
		}
		if !bytes.Equal(read(header), beforeHeader) {
			t.Errorf("%s: the file with the header changed", g.name)
		}
		for p, there := range beside(g) {
			if there && !besideBefore[p] {
				t.Errorf("%s: %s was made", g.name, p)
			}
		}
		if _, err := os.Lstat(filepath.Join(m.configDir(), "logs")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: a logs folder was made (%v)", g.name, err)
		}
	}
	for _, p := range []string{filepath.Join(m.root, "missing"), filepath.Join(m.root, "newlogs")} {
		if _, err := os.Lstat(p); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s was made (%v)", p, err)
		}
	}
}

// A fresh named file starts with the header; a second call appends; at the
// cap it takes no more and one line says so.
func TestDebugNamedFile(t *testing.T) {
	m := newUsageMachine(t)
	m.store("work", nil)
	file := filepath.Join(m.root, "debug.log")
	more := []string{"TOPICTREE_DEBUG=" + file}
	if _, errOut, code := m.run("", more, "status"); code != 0 || errOut != "" {
		t.Fatalf("status gave %d: %s", code, errOut)
	}
	first, err := os.ReadFile(file)
	if err != nil || !strings.HasPrefix(string(first), calllog.NamedHeader+"\n") {
		t.Fatalf("the named file: %q %v", first, err)
	}
	if es := readDebug(t, file); len(kinds(es, "start")) != 1 || len(kinds(es, "end")) != 1 {
		t.Errorf("the first call's lines: %+v", es)
	}
	if _, err := os.Lstat(filepath.Join(m.configDir(), "logs")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a logs folder was made (%v)", err)
	}
	m.run("", more, "version")
	second, _ := os.ReadFile(file)
	if !bytes.HasPrefix(second, first) || len(second) == len(first) || strings.Count(string(second), calllog.NamedHeader) != 1 {
		t.Errorf("the second call did not append:\n%s", second)
	}
	if es := readDebug(t, file); len(kinds(es, "start")) != 2 || len(pids(es)) != 2 {
		t.Errorf("two calls' lines: %+v", es)
	}

	// at the cap
	var b bytes.Buffer
	b.WriteString(calllog.NamedHeader + "\n")
	for b.Len() < calllog.Cap {
		b.WriteString(strings.Repeat("f", 99) + "\n")
	}
	if err := os.WriteFile(file, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	_, errOut, code := m.run("", more, "status")
	if code != 0 || strings.Count(errOut, "\n") != 1 || !strings.Contains(errOut, "is full") {
		t.Errorf("at the cap: exit %d, stderr:\n%s", code, errOut)
	}
	if got, _ := os.ReadFile(file); !bytes.Equal(got, b.Bytes()) {
		t.Errorf("the full file changed")
	}
	if _, err := os.Lstat(file + ".1"); err == nil {
		t.Errorf("the full file was rotated")
	}
}

// A path with a doubled separator is taken in its plain form.
func TestDebugNamedFileDoubledSeparator(t *testing.T) {
	m := newUsageMachine(t)
	m.store("work", nil)
	sep := string(filepath.Separator)
	file := filepath.Join(m.root, "debug.log")
	given := m.root + sep + sep + "debug.log"
	if _, errOut, code := m.run("", []string{"TOPICTREE_DEBUG=" + given}, "version"); code != 0 || errOut != "" {
		t.Fatalf("version gave %d: %s", code, errOut)
	}
	if es := readDebug(t, file); len(kinds(es, "start")) != 1 || len(kinds(es, "end")) != 1 {
		t.Errorf("the file at the plain path: %+v", es)
	}
}

// One status call with TOPICTREE_DEBUG=1: its start, its git runs, the setup
// phase and its end, all of one process and call id.
func TestDebugLinesOfOneCall(t *testing.T) {
	m := newUsageMachine(t)
	m.store("work", nil)
	if _, errOut, code := m.run("", []string{"TOPICTREE_DEBUG=1"}, "status"); code != 0 || errOut != "" {
		t.Fatalf("status gave %d: %s", code, errOut)
	}
	es := readDebug(t, m.debugFile())
	if len(es) == 0 {
		t.Fatal("no debug line")
	}
	if es[0].kind != "start" || es[0].rest != version+` ["status"]` || len(kinds(es, "start")) != 1 {
		t.Errorf("the start line: %+v", es[0])
	}
	if es[1].kind != "env" || !strings.Contains(es[1].rest, `"TOPICTREE_DEBUG=1"`) {
		t.Errorf("the env line: %+v", es[1])
	}
	reGit := regexp.MustCompile(`^(\[.*\]) ms=\d+ exit=(-?\d+)( stderr=".*")?$`)
	gits, ok := kinds(es, "git"), false
	for _, g := range gits {
		mm := reGit.FindStringSubmatch(g.rest)
		if mm == nil {
			t.Errorf("a git line: %q", g.rest)
			continue
		}
		var args []string
		if err := json.Unmarshal([]byte(mm[1]), &args); err != nil || len(args) == 0 {
			t.Errorf("a git line's arguments: %q %v", mm[1], err)
		}
		if mm[2] == "0" && slices.Contains(args, "rev-parse") {
			ok = true
		}
	}
	if !ok {
		t.Errorf("no git rev-parse line with exit 0 among %d git lines", len(gits))
	}
	if ps := kinds(es, "phase"); len(ps) == 0 || !regexp.MustCompile(`^setup ms=\d+$`).MatchString(ps[0].rest) {
		t.Errorf("the setup phase: %+v", ps)
	}
	if ends := kinds(es, "end"); len(ends) != 1 || es[len(es)-1].kind != "end" || ends[0].rest != `code=0 kind="" msg=""` {
		t.Errorf("the end line: %+v", ends)
	}
	for _, e := range es {
		if e.pid != es[0].pid || e.id != es[0].id {
			t.Errorf("a line of another process or call: %+v, the first %+v", e, es[0])
		}
	}
	if fi, err := os.Stat(m.debugFile()); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("the debug file: %v %v", fi, err)
	}
}

// The env line names TopicTree's own variables with their values, sorted,
// and no others; there is none when none is set.
func TestDebugEnvLine(t *testing.T) {
	m := newUsageMachine(t)
	m.store("work", nil)
	m.run("", []string{"TOPICTREE_DEBUG=1", "TT_NET_SECS=5", "TOPICTREE_JOB=nightly"}, "version")
	envs := kinds(readDebug(t, m.debugFile()), "env")
	if len(envs) != 1 {
		t.Fatalf("env lines: %+v", envs)
	}
	var vars []string
	if err := json.Unmarshal([]byte(envs[0].rest), &vars); err != nil {
		t.Fatalf("the env line is not a JSON array: %q", envs[0].rest)
	}
	for _, want := range []string{"TT_NET_SECS=5", "TOPICTREE_JOB=nightly", "TOPICTREE_DEBUG=1"} {
		if !slices.Contains(vars, want) {
			t.Errorf("the env line lacks %s: %q", want, envs[0].rest)
		}
	}
	if !slices.IsSorted(vars) || strings.Contains(envs[0].rest, "HOME=") {
		t.Errorf("the env line: %q", envs[0].rest)
	}

	if got := debugEnv([]string{"HOME=/home/you", "GIT_DIR=/x", "PATH=/bin", "TTX=1"}); got != "" {
		t.Errorf("no TopicTree variable: %q, want no line", got)
	}
	if got := debugEnv([]string{"TT_B=2", "GIT_DIR=/x", "TOPICTREE_A=1", "HOME=/home/you"}); got != `["TOPICTREE_A=1","TT_B=2"]` {
		t.Errorf("two TopicTree variables: %q", got)
	}
	if got := debugEnv([]string{"TT_REMOTE=https://u:p@h.example/x", "TT_TOKEN=abc"}); got != `["TT_REMOTE=https://***@h.example/x","TT_TOKEN=abc"]` {
		t.Errorf("a URL in a value: %q", got)
	}
}

// debugTo turns the debug log on for this test process, to the default file
// of an isolated config folder, and turns it off at the end.
func debugTo(t *testing.T) string {
	t.Helper()
	isolateConfig(t)
	captureStd(t)
	t.Setenv("TOPICTREE_DEBUG", "1")
	t.Setenv(internalVar, "")
	t.Cleanup(func() { debugOn, gitrun.Observe = false, nil })
	usage.read = false
	debugStart([]string{"test"})
	setGitObserver()
	if !debugOn {
		t.Fatal("the debug log is not on")
	}
	return debugFileDefault()
}

// A captured git run that failed: git's own exit status and the first line
// of what it printed on stderr.
func TestDebugFailedGitHasStderr(t *testing.T) {
	file := debugTo(t)
	notRepo := t.TempDir()
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(notRepo))
	if _, _, err := gitrun.Run(nil, 0, nil, nil, "-C", notRepo, "rev-parse", "HEAD"); err == nil {
		t.Fatal("git rev-parse outside a repository passed")
	}
	gits := kinds(readDebug(t, file), "git")
	if len(gits) != 1 {
		t.Fatalf("git lines: %+v", gits)
	}
	if !regexp.MustCompile(`^\["-c","core.fsmonitor=false","-c","status.showUntrackedFiles=normal","-C",".*","rev-parse","HEAD"\] ms=\d+ exit=128 stderr="fatal: not a git repository[^"\\]*"$`).MatchString(gits[0].rest) {
		t.Errorf("the failed git line: %q", gits[0].rest)
	}
}

// A user name, password or token written in a URL is masked in what the
// debug file holds: the arguments of start and git lines and git's stderr.
func TestDebugMasksURLCredentials(t *testing.T) {
	file := debugTo(t)
	debugStart([]string{"init", "--remote", "https://user:tok3n@example.invalid/x.git", "--host", "nas"})
	debugStart([]string{"hook", "pre-push", "origin", "https://tok3n@example.invalid/x.git"})
	debugGit([]string{"-c", "core.fsmonitor=false", "ls-remote", "https://user:tok3n@example.invalid/x.git"}, 0, 128,
		"fatal: unable to access 'https://user:tok3n@example.invalid/x.git/': could not resolve host\n")
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "tok3n") || strings.Contains(string(b), "user:") {
		t.Errorf("the debug file holds the credentials:\n%s", b)
	}
	if strings.Count(string(b), "https://***@example.invalid/x.git") != 4 {
		t.Errorf("the masked URL should be there four times:\n%s", b)
	}
	if got := maskURLs("ssh://git@example.invalid/x.git git@example.invalid:x.git https://example.invalid/a@b"); got != "ssh://***@example.invalid/x.git git@example.invalid:x.git https://example.invalid/a@b" {
		t.Errorf("maskURLs: %q", got)
	}
}

// The end line's message and a git line's stderr cut at 200 bytes hold no
// credential of a URL they quote.
func TestDebugMasksEndAndCutStderr(t *testing.T) {
	file := debugTo(t)
	debugEnd(1, kindUsage, "find: unknown option --remote=https://u:pAss@h.example/x; topictree help find lists them")
	url := "https://u:pAss@h.example/x.git"
	pad := strings.Repeat("x", 200-len("fatal: ")-len("https://u:pA"))
	debugGit([]string{"ls-remote", "origin"}, 0, 128, "fatal: "+pad+url+"\n")
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "pAss") || strings.Contains(string(b), "u:") || strings.Contains(string(b), "pA") {
		t.Errorf("the debug file holds the credentials:\n%s", b)
	}
	if !strings.Contains(string(b), `msg="find: unknown option --remote=https://***@h.example/x;`) {
		t.Errorf("the end line's message is not masked as expected:\n%s", b)
	}
}

// A refusal ends with its exit status, its kind and its message.
func TestDebugEndHasMessage(t *testing.T) {
	m := newUsageMachine(t)
	m.store("work", nil)
	_, errOut, code := m.run("a text", []string{"TOPICTREE_DEBUG=1"}, "add", "note", "--topic", "nosuch")
	if code != 1 {
		t.Fatalf("the write was not refused: %d", code)
	}
	ends := kinds(readDebug(t, m.debugFile()), "end")
	if len(ends) != 1 {
		t.Fatalf("end lines: %+v", ends)
	}
	rest, ok := strings.CutPrefix(ends[0].rest, `code=1 kind="refused" msg=`)
	var msg string
	if err := json.Unmarshal([]byte(rest), &msg); !ok || err != nil || "topictree: "+msg+"\n" != errOut {
		t.Errorf("the end line: %q\nstderr: %s", ends[0].rest, errOut)
	}
}

// The child runs of a call write to the same file, each with its own pid: a
// hook git runs during a write, a batch's writes, a user-defined command's
// own topictree call and topictree git. An internal child writes no usage
// line.
func TestDebugInherited(t *testing.T) {
	needUsageShell(t)
	m := newUsageMachine(t)
	m.store("work", map[string]string{"commands.yaml": usageCommands})
	m.setLog("usage = on\n")
	file := filepath.Join(m.root, "debug.log")
	more := []string{"TOPICTREE_DEBUG=" + file}
	call := func(name, stdin string, args ...string) []debugEntry {
		t.Helper()
		before := len(readDebug(t, file))
		lines := len(m.entries())
		if _, errOut, code := m.run(stdin, more, args...); code != 0 {
			t.Fatalf("%s: exit %d: %s", name, code, errOut)
		}
		if n := len(m.entries()) - lines; n != 1 && name != "a user-defined command" || n != 2 && name == "a user-defined command" {
			t.Errorf("%s: %d usage lines", name, n)
		}
		return readDebug(t, file)[before:]
	}
	starts := func(es []debugEntry) []string {
		var out []string
		for _, e := range kinds(es, "start") {
			out = append(out, strings.TrimPrefix(e.rest, version+" "))
		}
		return out
	}
	hasStart := func(es []debugEntry, prefix string) bool {
		return slices.ContainsFunc(starts(es), func(s string) bool { return strings.HasPrefix(s, prefix) })
	}

	es := call("a write", "a note text", "add", "note", "--topic", "home")
	if len(pids(es)) < 2 || !hasStart(es, `["hook"`) {
		t.Errorf("a write's hook: starts %q, pids %q", starts(es), pids(es))
	}
	es = call("a batch", `{"args":["add","note","--topic","home"],"text":"a batch note"}`+"\n", "batch")
	if len(pids(es)) < 2 || !hasStart(es, `["batch"]`) || !hasStart(es, `["add",`) {
		t.Errorf("a batch: starts %q, pids %q", starts(es), pids(es))
	}
	es = call("a user-defined command", "", "nested")
	if len(pids(es)) != 2 || !reflect.DeepEqual(starts(es), []string{`["nested"]`, `["status"]`}) {
		t.Errorf("a user-defined command: starts %q, pids %q", starts(es), pids(es))
	}
	es = call("topictree git", "", "git", "status")
	if len(pids(es)) != 1 || !reflect.DeepEqual(starts(es), []string{`["git","status"]`}) {
		t.Errorf("topictree git: starts %q, pids %q", starts(es), pids(es))
	}
	if !slices.ContainsFunc(kinds(es, "git"), func(e debugEntry) bool {
		return strings.HasPrefix(e.rest, `["--no-pager",`) && strings.Contains(e.rest, `"status"`) && strings.HasSuffix(e.rest, "exit=0")
	}) {
		t.Errorf("topictree git's own git run: %+v", kinds(es, "git"))
	}
}

// A debug file that cannot be written: one line says so, and the call is
// otherwise as with the log off.
func TestDebugWriteFailureSaidOnce(t *testing.T) {
	m := newUsageMachine(t)
	m.store("work", nil)
	out0, _, code0 := m.run("", nil, "status")
	logs := filepath.Join(m.configDir(), "logs")
	if err := os.WriteFile(logs, []byte("not a folder\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, errOut, code := m.run("", []string{"TOPICTREE_DEBUG=1"}, "status")
	if code != code0 || !sameOutput(out, out0) {
		t.Errorf("status gave %d (want %d), output:\n%s", code, code0, out)
	}
	if strings.Count(errOut, "\n") != 1 || !strings.Contains(errOut, "cannot be written") {
		t.Errorf("stderr should be one line:\n%s", errOut)
	}
	if b, _ := os.ReadFile(logs); string(b) != "not a folder\n" {
		t.Errorf("the file named logs changed: %q", b)
	}
}

// The usage summary never reads the debug file.
func TestDebugNotInSummary(t *testing.T) {
	captureStd(t)
	isolateConfig(t)
	t.Setenv("TOPICTREE_DEBUG", "")
	setUsageConfig(t, "[log]\nusage = on\n")
	for _, args := range [][]string{{"version"}, {"usage"}, {"nosuch-word"}} {
		run(args)
	}
	before, err := loadUsage(usageFile(), false)
	if err != nil {
		t.Fatal(err)
	}
	line := `{"t":"2026-12-12T10:00:00+08:00","v":"0.0.1","cmd":"phoenix","flags":[],"store":"","caller":"user","session":"","depth":0,"code":0,"ms":1,"kind":"","proposal":false,"git":0,"index":false}`
	for _, p := range []string{debugFileDefault(), debugFileDefault() + ".1"} {
		putUsageFile(t, p, line+"\n2026-12-12T10:00:00.000+08:00 1 0000abcd start 0.0.1 [\"status\"]\n")
	}
	after, err := loadUsage(usageFile(), false)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) || before.text() != after.text() {
		t.Errorf("the summary changed with a debug file there:\n%s\n%s", before.text(), after.text())
	}
}

// The line that says the store's index was built from every file goes to the
// debug log when it is on, and stderr holds nothing either way.
func TestDebugIndexRebuiltNotice(t *testing.T) {
	m := newUsageMachine(t)
	dir := m.store("work", nil)
	const notice = "the store's index was built from every file"
	for _, on := range []bool{false, true} {
		if err := os.RemoveAll(filepath.Join(dir, ".git", "topictree", "index")); err != nil {
			t.Fatal(err)
		}
		var more []string
		if on {
			more = []string{"TOPICTREE_DEBUG=1"}
		}
		_, errOut, code := m.run("", more, "check", "--full")
		if code != 0 || errOut != "" {
			t.Errorf("debug %v: check --full gave %d, stderr %q; want 0 and nothing", on, code, errOut)
		}
		found := false
		for _, e := range readDebug(t, m.debugFile()) {
			if strings.Contains(e.rest, notice) {
				found = e.kind == "index"
			}
		}
		if found != on {
			t.Errorf("debug %v: the notice in the debug log is %v", on, found)
		}
	}
}

// Each reason the store's index is built again appears in the debug log's
// index line, in the situation that causes it; the cases that once held the
// line on stderr (fb19c, ff07b, im01) now have it empty.
func TestDebugIndexRebuiltReasons(t *testing.T) {
	m := newUsageMachine(t)
	dir := m.store("work", nil)
	manifest := filepath.Join(dir, ".git", "topictree", "index", "manifest")
	for _, tc := range []struct {
		name   string
		set    func()
		reason string
	}{
		{"settings changed", func() {
			if _, _, code := m.run("", nil, "check", "--full"); code != 0 {
				t.Fatal("check --full did not keep an index")
			}
			putUsageFile(t, filepath.Join(dir, "topictree.yaml"), "format: 3\nowners: [owner@example.com]\nname: work2\npaths:\n  'Guides/': {route: ask}\n  'records/': {kind: record}\n  'lists/': {kind: list}\n")
			m.git("-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "--no-verify", "-am", "settings")
		}, "topictree.yaml or a list file changed"},
		{"none kept", func() {
			if err := os.RemoveAll(filepath.Join(dir, ".git", "topictree", "index")); err != nil {
				t.Fatal(err)
			}
		}, "none was kept"},
		{"cannot be read", func() {
			if _, _, code := m.run("", nil, "check", "--full"); code != 0 {
				t.Fatal("check --full did not keep an index")
			}
			b, err := os.ReadFile(manifest)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(manifest, []byte(strings.Replace(string(b), "pieces 64\n", "pieces 4294967296\n", 1)), 0o644); err != nil {
				t.Fatal(err)
			}
		}, "it cannot be read"},
		{"commit gone", func() {
			if _, _, code := m.run("", nil, "check", "--full"); code != 0 {
				t.Fatal("check --full did not keep an index")
			}
			b, err := os.ReadFile(manifest)
			if err != nil {
				t.Fatal(err)
			}
			gone := regexp.MustCompile(`(?m)^commit [0-9a-f]+$`).ReplaceAllString(string(b), "commit "+strings.Repeat("0", 40))
			if gone == string(b) {
				t.Fatal("the manifest names no commit")
			}
			if err := os.WriteFile(manifest, []byte(gone), 0o644); err != nil {
				t.Fatal(err)
			}
		}, "the commit it was kept at is gone"},
		{"another format", func() {
			if _, _, code := m.run("", nil, "check", "--full"); code != 0 {
				t.Fatal("check --full did not keep an index")
			}
			b, err := os.ReadFile(manifest)
			if err != nil {
				t.Fatal(err)
			}
			_, rest, _ := strings.Cut(string(b), "\n")
			if err := os.WriteFile(manifest, []byte("an older format\n"+rest), 0o644); err != nil {
				t.Fatal(err)
			}
		}, "it was kept in another format"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.set()
			if err := os.Remove(m.debugFile()); err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
			_, errOut, code := m.run("", []string{"TOPICTREE_DEBUG=1"}, "check", "--full")
			if code != 0 || errOut != "" {
				t.Fatalf("check --full gave %d, stderr %q; want 0 and nothing", code, errOut)
			}
			lines := kinds(readDebug(t, m.debugFile()), "index")
			want := "the store's index was built from every file (" + tc.reason + ")"
			if len(lines) != 1 || lines[0].rest != want {
				t.Errorf("index lines %+v; want one line %q", lines, want)
			}
		})
	}
}
