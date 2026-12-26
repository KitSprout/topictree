package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"topictree/internal/userconf"

	"topictree/internal/gitrun"
)

// testProgramVar makes the test binary run as topictree itself (TestMain):
// its own self-runs and the hooks then run this same binary, so a test can
// follow a call with every child it starts, without a build of its own.
const testProgramVar = "TT_TEST_AS_PROGRAM"

// testThen separates the calls one process makes, one after another.
const testThen = "--then--"

// testObserverVar names a file the program appends to after each call:
// whether the git observer was set for it.
const testObserverVar = "TT_TEST_OBSERVER_FILE"

// runAsProgram is main for the test binary run as topictree: each call
// between testThen words runs in this one process; the exit status is the
// last call's.
func runAsProgram(args []string) int {
	calledAs(os.Args[0])
	code := 0
	for {
		part, rest, more := args, []string(nil), false
		if i := slices.Index(args, testThen); i >= 0 {
			part, rest, more = args[:i], args[i+1:], true
		}
		code = run(part)
		if f := os.Getenv(testObserverVar); f != "" {
			state := "nil\n"
			if gitrun.Observe != nil {
				state = "set\n"
			}
			if fh, err := os.OpenFile(f, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
				_, _ = fh.WriteString(state)
				_ = fh.Close()
			}
		}
		if !more {
			return code
		}
		args = rest
	}
}

// usageMachine is a machine of the test's own: a HOME, config folder and
// Claude Code folder, and stores set up by init against local bare
// repositories, with this test binary as its topictree.
type usageMachine struct {
	t                *testing.T
	root, home, prog string
	env              []string
}

func newUsageMachine(t *testing.T) *usageMachine {
	t.Helper()
	root := t.TempDir()
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	prog, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	m := &usageMachine{t: t, root: root, home: filepath.Join(root, "home"), prog: prog}
	for _, d := range []string{m.home, filepath.Join(root, "claude"), filepath.Join(root, "bin")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	gitconfig := filepath.Join(root, "gitconfig")
	if err := os.WriteFile(gitconfig, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	dropped := func(k string) bool {
		k = strings.ToUpper(k)
		for _, p := range []string{"TT_", "TOPICTREE_", "GIT_CONFIG", "GIT_AUTHOR_", "GIT_COMMITTER_", "CLAUDE", "CODEX_"} {
			if strings.HasPrefix(k, p) {
				return true
			}
		}
		for _, v := range append([]string{"HOME", "USERPROFILE", "XDG_CONFIG_HOME", "APPDATA", "GIT_CEILING_DIRECTORIES"}, agentVars...) {
			if k == strings.ToUpper(v) {
				return true
			}
		}
		return false
	}
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); !dropped(k) {
			m.env = append(m.env, kv)
		}
	}
	m.env = append(m.env,
		"HOME="+m.home, "USERPROFILE="+m.home,
		"XDG_CONFIG_HOME="+filepath.Join(m.home, ".config"), "APPDATA="+filepath.Join(m.home, "AppData"),
		"CLAUDE_CONFIG_DIR="+filepath.Join(root, "claude"), "TT_TEST_LINK_DIR="+filepath.Join(root, "bin"),
		"GIT_CONFIG_GLOBAL="+gitconfig, "GIT_CONFIG_NOSYSTEM=1", "GIT_CEILING_DIRECTORIES="+root,
		testProgramVar+"=1", "TT_TEST_PROG="+prog)
	return m
}

// configDir is TopicTree's folder in the machine's config folder.
func (m *usageMachine) configDir() string {
	switch runtime.GOOS {
	case "windows":
		return filepath.Join(m.home, "AppData", "topictree")
	case "darwin":
		return filepath.Join(m.home, "Library", "Application Support", "topictree")
	}
	return filepath.Join(m.home, ".config", "topictree")
}

func (m *usageMachine) logFile() string {
	return filepath.Join(m.configDir(), "logs", "usage.log")
}

// setLog puts a [log] section with these lines at the end of the config
// file, replacing one an earlier call put there; "" takes it out.
func (m *usageMachine) setLog(lines string) {
	m.t.Helper()
	p := filepath.Join(m.configDir(), "config")
	b, err := os.ReadFile(p)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		m.t.Fatal(err)
	}
	text, _, _ := strings.Cut(string(b), "\n[log]\n")
	if lines != "" {
		text = strings.TrimRight(text, "\n") + "\n\n[log]\n" + lines
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		m.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		m.t.Fatal(err)
	}
}

// run runs topictree on the machine, in its root folder, with more
// variables and stdin, and gives what it printed and its exit status.
func (m *usageMachine) run(stdin string, more []string, args ...string) (stdout, stderr string, code int) {
	m.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, m.prog, args...)
	cmd.Dir = m.root
	cmd.Env = append(append([]string(nil), m.env...), more...)
	cmd.Stdin = strings.NewReader(stdin)
	var o, e bytes.Buffer
	cmd.Stdout, cmd.Stderr = &o, &e
	err := cmd.Run()
	var ee *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &ee):
		code = ee.ExitCode()
	default:
		m.t.Fatalf("topictree %q: %v\n%s", args, err, e.String())
	}
	return o.String(), e.String(), code
}

func (m *usageMachine) git(args ...string) {
	m.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = m.root
	cmd.Env = m.env
	if out, err := cmd.CombinedOutput(); err != nil {
		m.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// store makes store <name>, its files those given beside topictree.yaml,
// set up by init --dir against a bare repository.
func (m *usageMachine) store(name string, files map[string]string) string {
	m.t.Helper()
	bare := filepath.Join(m.root, "remotes", name+".git")
	seed := filepath.Join(m.root, "remotes", name+".seed")
	dir := filepath.Join(m.root, "stores", name)
	m.git("init", "-q", "--bare", "-b", "dev", bare)
	m.git("init", "-q", "-b", "dev", seed)
	all := map[string]string{
		"topictree.yaml":  "format: 3\nowners: [owner@example.com]\nname: " + name + "\npaths:\n  'Guides/': {route: ask}\n  'records/': {kind: record}\n  'lists/': {kind: list}\n",
		"topics/home.md":  "# Home\n",
		"Guides/howto.md": "# How to\n",
		"lists/area.md":   "- home: The house.\n",
		"lists/owner.md":  "- owner: The owner.\n",
	}
	for p, s := range files {
		all[p] = s
	}
	for p, s := range all {
		putUsageFile(m.t, filepath.Join(seed, p), s)
	}
	m.git("-C", seed, "add", "-A")
	m.git("-C", seed, "-c", "user.name=seed", "-c", "user.email=seed@example.invalid", "commit", "-q", "-m", "seed")
	m.git("-C", seed, "push", "-q", bare, "dev")
	if out, errOut, code := m.run("", nil, "init", "--dir", dir, "--host", "nas", "--remote", bare, "--branch", "dev"); code != 0 {
		m.t.Fatalf("init of store %s gave %d:\n%s%s", name, code, out, errOut)
	}
	return dir
}

func putUsageFile(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// usageEntry is one usage line read back.
type usageEntry struct {
	T        string   `json:"t"`
	V        string   `json:"v"`
	Cmd      string   `json:"cmd"`
	Flags    []string `json:"flags"`
	Store    string   `json:"store"`
	Caller   string   `json:"caller"`
	Session  string   `json:"session"`
	Depth    int      `json:"depth"`
	Code     int      `json:"code"`
	Ms       int64    `json:"ms"`
	Kind     string   `json:"kind"`
	Proposal bool     `json:"proposal"`
	Git      int      `json:"git"`
	Index    bool     `json:"index"`
}

// raw is the usage log's bytes, "" when it is missing.
func (m *usageMachine) raw() string {
	b, err := os.ReadFile(m.logFile())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		m.t.Fatal(err)
	}
	return string(b)
}

// entries reads the usage log's lines.
func (m *usageMachine) entries() []usageEntry {
	m.t.Helper()
	var out []usageEntry
	for _, l := range strings.Split(strings.TrimSuffix(m.raw(), "\n"), "\n") {
		if l == "" {
			continue
		}
		var e usageEntry
		if err := json.Unmarshal([]byte(l), &e); err != nil {
			m.t.Fatalf("a usage line is not JSON: %q: %v", l, err)
		}
		out = append(out, e)
	}
	return out
}

// call runs topictree and gives the usage lines it added.
func (m *usageMachine) call(stdin string, more []string, args ...string) (added []usageEntry, code int) {
	m.t.Helper()
	before := len(m.entries())
	_, _, code = m.run(stdin, more, args...)
	return m.entries()[before:], code
}

// one runs topictree and gives the one usage line it added.
func (m *usageMachine) one(stdin string, more []string, args ...string) usageEntry {
	m.t.Helper()
	added, _ := m.call(stdin, more, args...)
	if len(added) != 1 {
		m.t.Fatalf("topictree %q added %d usage lines, want 1: %+v", args, len(added), added)
	}
	return added[0]
}

func needUsageShell(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the user-defined commands of these tests run through a POSIX shell")
	}
}

const usageCommands = `seven:
  about: Ends with its own exit status
  sh: exit 7
preview:
  about: Asks before it runs
  sh: echo previewed
  ask: true
nested:
  about: Runs topictree itself
  sh: '"$TT_TEST_PROG" status'
`

// The usage line's keys, in order, with their types, and the kind each way
// a call ends gives.
func TestUsageLineKeys(t *testing.T) {
	t.Setenv("TT_TEST_NOW", "2026-12-12T10:20:30+08:00")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "s-1")
	t.Setenv("TOPICTREE_JOB", "")
	now, _ := clock()
	f := callFacts{start: now.Add(-1234 * time.Millisecond), cmd: "status", store: "work", flags: []string{"--json"}, git: 3, index: true}
	got := string(usageLine(f, 0, "", now))
	want := `{"t":"2026-12-12T10:20:30+08:00","v":"` + version + `","cmd":"status","flags":["--json"],"store":"work","caller":"user","session":"s-1","depth":0,"code":0,"ms":1234,"kind":"","proposal":false,"git":3,"index":true}`
	if got != want {
		t.Errorf("usage line\n got %s\nwant %s", got, want)
	}
	// every key is there, in order, with its type, for empty facts too
	dec := json.NewDecoder(strings.NewReader(string(usageLine(callFacts{start: now}, 1, kindRefused, now))))
	var keys, types []string
	if _, err := dec.Token(); err != nil {
		t.Fatal(err)
	}
	for dec.More() {
		k, _ := dec.Token()
		keys = append(keys, k.(string))
		var v any
		if err := dec.Decode(&v); err != nil {
			t.Fatal(err)
		}
		types = append(types, fmt.Sprintf("%T", v))
	}
	wantKeys := []string{"t", "v", "cmd", "flags", "store", "caller", "session", "depth", "code", "ms", "kind", "proposal", "git", "index"}
	wantTypes := []string{"string", "string", "string", "[]interface {}", "string", "string", "string", "float64", "float64", "float64", "string", "bool", "float64", "bool"}
	if !reflect.DeepEqual(keys, wantKeys) || !reflect.DeepEqual(types, wantTypes) {
		t.Errorf("keys %v types %v; want %v %v", keys, types, wantKeys, wantTypes)
	}

	for _, c := range []struct {
		name     string
		e        *exitErr
		code     int
		userExit bool
		want     string
	}{
		{"exit 0", nil, 0, false, ""},
		{"a plain die", &exitErr{code: 1, msg: "no"}, 1, false, kindRefused},
		{"a usage refusal", &exitErr{code: 1, kind: kindUsage}, 1, false, kindUsage},
		{"exit 3", nil, 3, false, kindPending},
		{"1 without a panic", nil, 1, false, kindRefused},
		{"a user-defined command's own 7", nil, 7, true, ""},
		{"a user-defined command's own 1", nil, 1, true, ""},
		{"rules turns a refusal into 0", &exitErr{code: 1, msg: "no"}, 0, false, kindRefused},
	} {
		if got := endKind(c.e, c.code, c.userExit); got != c.want {
			t.Errorf("%s: kind %q, want %q", c.name, got, c.want)
		}
	}

	// the same through real calls
	needUsageShell(t)
	m := newUsageMachine(t)
	m.store("work", map[string]string{"commands.yaml": usageCommands})
	m.setLog("usage = on\n")
	for _, c := range []struct {
		args      []string
		cmd, kind string
		code      int
	}{
		{[]string{"version"}, "version", "", 0},
		{[]string{"phoenix-deal"}, "unknown", kindRefused, 1},
		{[]string{"seven"}, "seven", "", 7},
		{[]string{"rules", "--store", "nosuch"}, "rules", kindRefused, 0},
	} {
		e := m.one("", nil, c.args...)
		if e.Cmd != c.cmd || e.Kind != c.kind || e.Code != c.code {
			t.Errorf("topictree %q: cmd %q kind %q code %d; want %q %q %d", c.args, e.Cmd, e.Kind, e.Code, c.cmd, c.kind, c.code)
		}
	}
}

// A value typed where a name is expected, a page name, a text, a path, an
// e-mail or what came on stdin never reaches the usage log.
func TestUsageLineHoldsNoValues(t *testing.T) {
	m := newUsageMachine(t)
	m.store("work", nil)
	m.setLog("usage = on\n")
	forbidden := []string{"my secret page", "phoenix", "Project Phoenix", "--version of the plan", "version of the plan",
		"a@b.example", "b.example", "/Users/you/x", "you/x", "Secret Host", "secret-garden", "a secret text from stdin",
		"Secret Page Name", "pages/secret-path.md", "secret words", "secret"}
	check := func(args []string, stdin string) usageEntry {
		t.Helper()
		e := m.one(stdin, nil, args...)
		raw := m.raw()
		for _, s := range forbidden {
			if strings.Contains(raw, s) || strings.Contains(strings.ToLower(raw), strings.ToLower(s)) {
				t.Errorf("after topictree %q the usage log holds %q:\n%s", args, s, raw)
			}
		}
		return e
	}
	if e := check([]string{"my secret page"}, ""); e.Cmd != "unknown" || len(e.Flags) != 0 || e.Store != "" {
		t.Errorf("a page name as the command word: %+v", e)
	}
	if e := check([]string{"phoenix-deal"}, ""); e.Cmd != "unknown" || len(e.Flags) != 0 {
		t.Errorf("no such command: %+v", e)
	}
	if e := check([]string{"phoenix-deal", "--store", "Project Phoenix"}, ""); e.Cmd != "unknown" || len(e.Flags) != 0 || e.Store != "" {
		t.Errorf("no such command in no such store: %+v", e)
	}
	if e := check([]string{"status", "--store", "Project Phoenix"}, ""); e.Cmd != "status" || !reflect.DeepEqual(e.Flags, []string{"--store"}) || e.Store != "" {
		t.Errorf("no such store: %+v", e)
	}
	if e := check([]string{"now", "--store=Project Phoenix"}, ""); !reflect.DeepEqual(e.Flags, []string{"--store"}) || e.Store != "" {
		t.Errorf("no such store, with =: %+v", e)
	}
	if e := check([]string{"add", "--version of the plan"}, "a secret text from stdin"); e.Cmd != "add" || len(e.Flags) != 0 {
		t.Errorf("a value that starts like an option: %+v", e)
	}
	if e := check([]string{"add", "note", "--topic", "secret-garden"}, "a secret text from stdin"); !reflect.DeepEqual(e.Flags, []string{"--topic"}) || e.Store != "work" {
		t.Errorf("a write with a text on stdin: %+v", e)
	}
	if e := check([]string{"now", "Secret Page Name"}, ""); len(e.Flags) != 0 {
		t.Errorf("a topic: %+v", e)
	}
	if e := check([]string{"find", "secret words", "--json"}, ""); !reflect.DeepEqual(e.Flags, []string{"--json"}) {
		t.Errorf("a search: %+v", e)
	}
	if e := check([]string{"checkin", "pages/secret-path.md", "--why", "secret words"}, ""); !reflect.DeepEqual(e.Flags, []string{"--why"}) {
		t.Errorf("a path: %+v", e)
	}
	// refused before anything is touched: the host name is not one
	if e := check([]string{"init", "--dir", "/Users/you/x", "--owner", "a@b.example", "--host", "Secret Host"}, ""); e.Cmd != "init" || !reflect.DeepEqual(e.Flags, []string{"--dir", "--owner", "--host"}) || e.Code != 1 {
		t.Errorf("init's values: %+v", e)
	}
}

func TestFlagNames(t *testing.T) {
	many := slices.Repeat([]string{"--json"}, 40)
	for _, c := range []struct {
		cmd  string
		rest []string
		want []string
	}{
		{"upgrade", []string{"--version=0.14.1"}, []string{"--version"}},
		{"check", []string{"-w", "x"}, []string{"-w"}},
		{"check", []string{"--worktree=x"}, []string{"--worktree"}},
		{"find", []string{"words", "--json", "--", "--text", "--json"}, []string{"--json", "--"}},
		{"now", []string{"--store", "work", "status"}, []string{"--store"}},
		{"now", []string{"--store", "--json"}, []string{"--store"}},
		{"now", []string{"--store=work"}, []string{"--store"}},
		{"now", []string{"garden", "--json"}, []string{"--json"}},
		{"now", []string{"--json", "garden", "--store", "home"}, []string{"--json", "--store"}},
		{"status", []string{"--secret", "-x", "--json-ish", "json"}, []string{}},
		{"add", []string{"--version of the plan", "--version"}, []string{}},
		{"find", many, many[:32]},
		{"phoenix-deal", []string{"--json"}, []string{}},
		{"init", []string{"--dir", "/Users/you/x", "--primary"}, []string{"--dir", "--primary"}},
	} {
		if got := flagNames(c.cmd, c.rest); got == nil || !slices.Equal(got, c.want) {
			t.Errorf("flagNames(%q, %q) = %#v, want %q", c.cmd, c.rest, got, c.want)
		}
	}
}

func TestCallerKind(t *testing.T) {
	for _, v := range append([]string{"TOPICTREE_JOB", commandByVar}, chatAssistantVars...) {
		t.Setenv(v, "")
	}
	if got := callerKind("status"); got != "user" {
		t.Errorf("a plain call: %q", got)
	}
	t.Setenv("CODEX_THREAD_ID", "thread-1")
	if got := callerKind("status"); got != "assistant" {
		t.Errorf("Codex's shell: %q", got)
	}
	t.Setenv("CODEX_THREAD_ID", "")
	t.Setenv("CLAUDECODE", "1")
	if got := callerKind("status"); got != "assistant" {
		t.Errorf("an assistant's shell: %q", got)
	}
	t.Setenv("TOPICTREE_JOB", "nightly")
	if got := callerKind("status"); got != "job" {
		t.Errorf("a job in an assistant's shell: %q", got)
	}
	if got := callerKind("hook"); got != "hook" {
		t.Errorf("a hook: %q", got)
	}
}

func TestSessionIdFiltered(t *testing.T) {
	for _, c := range []struct{ claude, codex, want string }{
		{"abc_DEF-123", "", "abc_DEF-123"},
		{"", "thread-9", "thread-9"},
		{"abc", "thread-9", "abc"},
		{"has space", "", ""},
		{"has space", "thread-9", ""},
		{strings.Repeat("a", 64), "", strings.Repeat("a", 64)},
		{strings.Repeat("a", 65), "", ""},
		{"a/b", "", ""},
		{"", "", ""},
	} {
		t.Setenv("CLAUDE_CODE_SESSION_ID", c.claude)
		t.Setenv("CODEX_THREAD_ID", c.codex)
		if got := usageSession(); got != c.want {
			t.Errorf("session from %q, %q: %q, want %q", c.claude, c.codex, got, c.want)
		}
	}
}

// With the switch anything but on, a call makes no logs folder and sets no
// git observer.
func TestUsageOffWritesNothing(t *testing.T) {
	m := newUsageMachine(t)
	m.store("work", nil)
	observed := filepath.Join(m.root, "observed")
	for _, lines := range []string{"", "usage = off\n", "usage = yes\n", "other = on\n"} {
		m.setLog(lines)
		_ = os.Remove(observed)
		more := []string{testObserverVar + "=" + observed}
		m.run("", more, "status")
		if _, _, code := m.run("a text", more, "add", "note", "--topic", "nosuch"); code != 1 {
			t.Errorf("[log] %q: the write was not refused (%d)", lines, code)
		}
		if _, err := os.Lstat(filepath.Join(m.configDir(), "logs")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("[log] %q: a logs folder is there (%v)", lines, err)
		}
		b, _ := os.ReadFile(observed)
		if len(b) == 0 || strings.Contains(string(b), "set") {
			t.Errorf("[log] %q: the git observer: %q, want nil each time", lines, b)
		}
	}
}

func TestUsageOnOneLinePerCall(t *testing.T) {
	needUsageShell(t)
	m := newUsageMachine(t)
	dir := m.store("work", map[string]string{"commands.yaml": usageCommands})
	m.setLog("usage = on\n")
	observed := filepath.Join(m.root, "observed")
	e := m.one("", []string{testObserverVar + "=" + observed}, "status")
	if e.Cmd != "status" || e.Code != 0 || e.Kind != "" || e.Git == 0 || e.Store != "work" || e.Caller != "user" || e.Depth != 0 || len(e.Flags) != 0 {
		t.Errorf("status: %+v", e)
	}
	if b, _ := os.ReadFile(observed); !strings.HasPrefix(string(b), "set") {
		t.Errorf("the git observer was not set: %q", b)
	}
	if e := m.one("a text", nil, "add", "note", "--topic", "nosuch"); e.Code != 1 || e.Kind == "" || e.Proposal {
		t.Errorf("a refused write: %+v", e)
	}
	if e := m.one("", nil, "now", "--bogus"); e.Code != 1 || e.Kind != kindUsage || len(e.Flags) != 0 {
		t.Errorf("a usage error: %+v", e)
	}
	if e := m.one("", nil, "seven"); e.Cmd != "seven" || e.Code != 7 || e.Kind != "" || len(e.Flags) != 0 {
		t.Errorf("a user-defined command: %+v", e)
	}
	if fi, err := os.Stat(m.logFile()); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("the usage log: %v %v", fi, err)
	}

	// the index file
	if err := os.RemoveAll(filepath.Join(dir, ".git", "topictree", "index")); err != nil {
		t.Fatal(err)
	}
	if e := m.one("", nil, "check", "--full"); !e.Index {
		t.Errorf("check --full after the index file was removed: %+v", e)
	}
	if e := m.one("", nil, "check", "--full"); e.Index || !reflect.DeepEqual(e.Flags, []string{"--full"}) {
		t.Errorf("check --full on a current index: %+v", e)
	}

	// proposals: an assistant's kept write, and a kept command proposal
	agent := []string{"CLAUDECODE=1", "CLAUDE_CODE_SESSION_ID=sess-1"}
	if err := os.WriteFile(filepath.Join(dir, "Guides", "howto.md"), []byte("# How to\n\nThen wait.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if e := m.one("", agent, "checkin", "Guides/howto.md"); !e.Proposal || e.Caller != "assistant" || e.Session != "sess-1" {
		t.Errorf("an assistant's kept write: %+v", e)
	}
	if e := m.one("", agent, "preview"); !e.Proposal || e.Cmd != "preview" || e.Code != 1 {
		t.Errorf("a kept command proposal: %+v", e)
	}
	if e := m.one("", nil, "version"); e.Proposal || e.Index || e.Git != 0 {
		t.Errorf("version: %+v", e)
	}
}

// TopicTree's own child runs write no line: one line per call the person made.
func TestUsageInternalChildrenSilent(t *testing.T) {
	needUsageShell(t)
	m := newUsageMachine(t)
	m.store("work", map[string]string{"commands.yaml": usageCommands})
	m.store("home", map[string]string{"lists/area.md": "- garden: The garden.\n"})
	m.setLog("usage = on\n")
	n := len(m.entries())
	_, errOut, code := m.run("a text", nil, "add", "note", "--topic", "garden", "--store", "work")
	if added := m.entries()[n:]; len(added) != 1 || code != 1 || added[0].Store != "work" {
		t.Errorf("a refused add with two stores: exit %d, lines %+v", code, added)
	}
	if !strings.Contains(errOut, "--store home") { // the look into the other store ran
		t.Errorf("the refusal does not name the store that has the topic: %s", errOut)
	}
	if added, _ := m.call("", nil, "status", "--store", "all"); len(added) != 1 || added[0].Store != "all" || !reflect.DeepEqual(added[0].Flags, []string{"--store"}) {
		t.Errorf("status --store all: lines %+v", added)
	}
	var added []usageEntry
	added, code = m.call("", nil, "nested", "--store", "work")
	if code != 0 || len(added) != 2 {
		t.Fatalf("a user-defined command that runs topictree: exit %d, lines %+v", code, added)
	}
	child, parent := added[0], added[1]
	if child.Cmd != "status" || child.Depth != 1 || parent.Cmd != "nested" || parent.Depth != 0 || parent.Store != "work" {
		t.Errorf("a user-defined command that runs topictree: %+v", added)
	}
}

// A log that cannot be written changes nothing a call prints or returns.
func TestUsageLogUnwritable(t *testing.T) {
	m := newUsageMachine(t)
	dir := m.store("work", nil)
	bare := filepath.Join(m.root, "remotes", "work.git")
	id := regexp.MustCompile(`[0-9]{8}-[0-9]{6}-nas-[0-9a-z]+|(?m)^(\+time: |index ).*$`)
	// write makes a successful write and gives what it printed and the commit
	// it landed as, its record's name, time and blob taken out.
	write := func(text string) string {
		t.Helper()
		before := m.gitOut("-C", dir, "rev-parse", "HEAD")
		out, errOut, code := m.run(text, nil, "add", "note", "--topic", "home")
		head := m.gitOut("-C", dir, "rev-parse", "HEAD")
		if code != 0 || head == before || m.gitOut("-C", bare, "rev-parse", "dev") != head ||
			m.gitOut("-C", dir, "rev-parse", "HEAD~1") != before {
			t.Fatalf("the write: exit %d, not one commit pushed:\n%s%s", code, out, errOut)
		}
		show := m.gitOut("-C", dir, "show", "--format=%an <%ae>%n%cn <%ce>%n%B", "HEAD")
		got := id.ReplaceAllString(fmt.Sprintf("exit %d\n%s\n%s\n%s", code, out, errOut, show), "ID")
		return strings.ReplaceAll(got, text, "TEXT")
	}
	calls := []struct {
		stdin string
		args  []string
	}{
		{"", []string{"version"}},
		{"", []string{"settings"}},
		{"a text", []string{"add", "note", "--topic", "nosuch"}},
		{"", []string{"phoenix-deal"}},
		{"", []string{"now", "--bogus"}},
	}
	type result struct {
		out, errOut string
		code        int
	}
	runAll := func() []result {
		var rs []result
		for _, c := range calls {
			o, e, code := m.run(c.stdin, nil, c.args...)
			rs = append(rs, result{o, e, code})
		}
		return rs
	}
	off := runAll()
	offWrite := write("the first text")
	m.setLog("usage = on\n")
	logs := filepath.Join(m.configDir(), "logs")
	if err := os.WriteFile(logs, []byte("not a folder\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	on := runAll()
	if onWrite := write("the second text"); onWrite != offWrite {
		t.Errorf("a write with a file named logs:\n%s\nwith the log off:\n%s", onWrite, offWrite)
	}
	for i := range calls {
		if !reflect.DeepEqual(off[i], on[i]) {
			t.Errorf("topictree %q with a file named logs:\n%+v\nwith the log off:\n%+v", calls[i].args, on[i], off[i])
		}
	}
	if b, err := os.ReadFile(logs); err != nil || string(b) != "not a folder\n" {
		t.Errorf("the file named logs: %q %v", b, err)
	}
}

// Two calls in one process: the second line holds the second call's facts.
func TestRunResetsFacts(t *testing.T) {
	m := newUsageMachine(t)
	m.store("work", nil)
	m.setLog("usage = on\n")
	added, _ := m.call("", nil, "status", "--json", testThen, "version")
	if len(added) != 2 {
		t.Fatalf("two calls gave %d lines: %+v", len(added), added)
	}
	first, second := added[0], added[1]
	if first.Git == 0 || !reflect.DeepEqual(first.Flags, []string{"--json"}) {
		t.Errorf("the first call: %+v", first)
	}
	if second.Cmd != "version" || second.Git != 0 || len(second.Flags) != 0 || second.Store != "" {
		t.Errorf("the second call: %+v", second)
	}
}

// gitOut runs git on the machine and gives its output.
func (m *usageMachine) gitOut(args ...string) string {
	m.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = m.root
	cmd.Env = m.env
	out, err := cmd.Output()
	if err != nil {
		m.t.Fatalf("git %v: %v", args, err)
	}
	return string(out)
}

// The hooks TopicTree's own commit and push fire write no line of their
// own; a hook fired by a git command the person ran in the store writes one.
func TestUsageOwnHooksSilent(t *testing.T) {
	needUsageShell(t)
	m := newUsageMachine(t)
	dir := m.store("work", nil)
	m.setLog("usage = on\n")
	before := m.gitOut("-C", dir, "rev-list", "--count", "HEAD")
	added, code := m.call("a hidden note text", nil, "add", "note", "--topic", "home")
	if code != 0 || len(added) != 1 || added[0].Cmd != "add" || added[0].Caller != "user" {
		t.Fatalf("a successful add: exit %d, lines %+v", code, added)
	}
	if after := m.gitOut("-C", dir, "rev-list", "--count", "HEAD"); after == before {
		t.Fatalf("the add made no commit")
	}
	if raw := m.raw(); strings.Contains(raw, "hidden") || strings.Contains(raw, "note text") {
		t.Errorf("the usage log holds the note's text:\n%s", raw)
	}

	// a commit made by hand in the store fires its pre-commit hook
	putUsageFile(t, filepath.Join(dir, "topics", "home.md"), "# Home\n\nBy hand.\n")
	n := len(m.entries())
	cmd := exec.Command("git", "-C", dir, "-c", "user.name=someone", "-c", "user.email=someone@example.com", "commit", "-q", "-am", "by hand")
	cmd.Dir = m.root
	cmd.Env = m.env
	_ = cmd.Run() // the hook may refuse the commit; it runs either way
	added = m.entries()[n:]
	if len(added) != 1 || added[0].Caller != "hook" || added[0].Cmd != "hook" || len(added[0].Flags) != 0 {
		t.Errorf("a commit by hand: lines %+v", added)
	}
}

// Under TT_STORE_DIR a name typed after --store that no saved store has is
// never logged: the folder names the store.
func TestUsageStoreDirTypedName(t *testing.T) {
	m := newUsageMachine(t)
	dir := m.store("work", nil)
	m.store("home", nil)
	m.setLog("usage = on\n")
	e := m.one("", []string{storeDirEnv + "=" + dir}, "status", "--store", "typo-name")
	if e.Store != "work" || strings.Contains(m.raw(), "typo-name") {
		t.Errorf("TT_STORE_DIR with a typed name no store has: %+v\n%s", e, m.raw())
	}
	other := filepath.Join(m.root, "elsewhere")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	if e := m.one("", []string{storeDirEnv + "=" + other}, "status", "--store", "typo-name"); e.Store != "main" && e.Store != "" {
		t.Errorf("TT_STORE_DIR naming no saved store's folder: %+v", e)
	}
}

// status says whether the usage log is on, on the line after the one about
// confirmation, and names a value that is neither on nor off.
func TestStatusUsageLine(t *testing.T) {
	m := newUsageMachine(t)
	m.store("work", nil)
	cfg := filepath.Join(m.configDir(), "config")
	cases := []struct {
		lines string
		want  string
	}{
		{"", ""},
		{"usage = off\n", ""},
		{"usage = on\n", "usage log: on (" + m.logFile() + ")\n"},
		{"usage = yes\n", "usage log: off (usage = yes in [log] of " + cfg + " is neither on nor off; read as off)\n"},
	}
	for _, confirmOff := range []bool{false, true} {
		if confirmOff {
			b, err := os.ReadFile(cfg)
			if err != nil {
				t.Fatal(err)
			}
			s := strings.ReplaceAll(string(b), "confirm_commands = on", "confirm_commands = off")
			if s == string(b) {
				t.Fatal("config lacks the confirmation setting")
			}
			putUsageFile(t, cfg, s)
		}
		for _, c := range cases {
			m.setLog(c.lines)
			out, errOut, code := m.run("", nil, "status")
			if code != 0 {
				t.Fatalf("[log] %q: status gave %d:\n%s%s", c.lines, code, out, errOut)
			}
			if c.want == "" {
				if strings.Contains(out, "\nusage log:") {
					t.Errorf("[log] %q: status showed the normal usage line:\n%s", c.lines, out)
				}
			} else if strings.Count(out, "\nusage log:") != 1 || !strings.Contains(out, "\n"+c.want) {
				t.Errorf("[log] %q: status should hold one line %q:\n%s", c.lines, c.want, out)
			}
			i, j := strings.Index(out, "\nrepository commands:"), strings.Index(out, "\nusage log:")
			if confirmOff != (i >= 0) || (i >= 0 && j >= 0 && j < i) {
				t.Errorf("[log] %q: confirmation off = %t, confirmation must precede usage when both appear:\n%s", c.lines, confirmOff, out)
			}
		}
	}
	m.setLog("")
	if out, _, _ := m.run("", nil, "status", "--json"); !strings.Contains(out, `"usage_log":"off"`) {
		t.Errorf("status --json lacks usage_log set to off: %s", out)
	}
}

// init and a plain setup claude end with the usage-off line; it is absent
// when the log is on, from setup claude --check and --skills, and from the
// setup an upgrade's finishing run does (the line is printed by the two
// commands only, not by setupClaude).
func TestInitAndSetupSayUsageOff(t *testing.T) {
	m := newUsageMachine(t)
	dir := m.store("work", nil)
	cfg := filepath.Join(m.configDir(), "config")
	line := fmt.Sprintf(usageOffHint, cfg)
	if want := "usage log: off. To keep one on this machine, add usage = on under [log] in " + cfg + "; topictree usage shows what it holds."; line != want {
		t.Fatalf("the line is %q, want %q", line, want)
	}
	initArgs := []string{"init", "--dir", dir, "--host", "nas"}
	m.setLog("")
	for _, args := range [][]string{initArgs, {"setup", "claude"}} {
		out, errOut, code := m.run("", nil, args...)
		if code != 0 || !strings.HasSuffix(out, line+"\n") || strings.Count(out+errOut, "usage log:") != 1 {
			t.Errorf("%v with the log off (exit %d): want it to end with the line:\n%s%s", args, code, out, errOut)
		}
	}
	m.setLog("usage = on\n")
	for _, args := range [][]string{initArgs, {"setup", "claude"}} {
		out, errOut, code := m.run("", nil, args...)
		if code != 0 || strings.Contains(out+errOut, "usage log:") {
			t.Errorf("%v with the log on (exit %d): the line is there:\n%s%s", args, code, out, errOut)
		}
	}
	m.setLog("")
	for _, mode := range []string{"--check", "--skills"} {
		out, errOut, code := m.run("", nil, "setup", "claude", mode)
		if code != 0 || strings.Contains(out+errOut, "usage log:") {
			t.Errorf("setup claude %s (exit %d): the line is there:\n%s%s", mode, code, out, errOut)
		}
	}
	// setupClaude, which an upgrade's finishing run calls, never prints it.
	isolateConfig(t)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv(storeDirEnv, dir)
	usage.read = false
	if on, _ := usageSwitch(); on || userconf.Path() == "" {
		t.Fatalf("the log should be off with a config file named (on %v, path %q)", on, userconf.Path())
	}
	if out := stdoutOf(t, "", func() { setupClaude("") }); strings.Contains(out, "usage log:") {
		t.Errorf("setupClaude prints the usage line:\n%s", out)
	}
}

// A run TopicTree starts of itself (a rollback's setup claude) does not end
// with the usage-off line.
func TestInternalRunSaysNoUsageOff(t *testing.T) {
	isolateConfig(t)
	setUsageConfig(t, "")
	usage.read = false
	t.Setenv(internalVar, "")
	if out := stdoutOf(t, "", sayUsageOff); !strings.Contains(out, "usage log: off.") {
		t.Fatalf("a person's call: %q", out)
	}
	t.Setenv(internalVar, "1")
	if out := stdoutOf(t, "", sayUsageOff); out != "" {
		t.Errorf("an internal run printed: %q", out)
	}
}

// A new store's init writes topictree.yaml and ends in finish; the line is
// still the last one printed, once, and only while the log is off.
func TestInitNewStoreSaysUsageOff(t *testing.T) {
	for _, c := range []struct {
		log  string
		name string
		on   bool
	}{{"", "off", false}, {"usage = on\n", "on", true}} {
		m := newUsageMachine(t)
		m.setLog(c.log)
		bare := filepath.Join(m.root, "remotes", "new-"+c.name+".git")
		seed := filepath.Join(m.root, "remotes", "new-"+c.name+".seed")
		m.git("init", "-q", "--bare", "-b", "dev", bare)
		m.git("init", "-q", "-b", "dev", seed)
		putUsageFile(t, filepath.Join(seed, "README.md"), "# New\n")
		m.git("-C", seed, "add", "-A")
		m.git("-C", seed, "-c", "user.name=seed", "-c", "user.email=seed@example.invalid", "commit", "-q", "-m", "seed")
		m.git("-C", seed, "push", "-q", bare, "dev")
		dir := filepath.Join(m.root, "stores", "new-"+c.name)
		out, errOut, code := m.run("", nil, "init", "--dir", dir, "--host", "nas", "--remote", bare, "--branch", "dev", "--owner", "a@b.example", "--timezone", "Asia/Taipei")
		if code != 0 && code != 3 {
			t.Fatalf("log %s: init exit %d:\n%s%s", c.name, code, out, errOut)
		}
		if !strings.Contains(out, "Wrote topictree.yaml") {
			t.Fatalf("log %s: init did not write the settings:\n%s", c.name, out)
		}
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		last := lines[len(lines)-1]
		if c.on {
			if strings.Contains(out+errOut, "usage log:") {
				t.Errorf("log on: the line is there:\n%s%s", out, errOut)
			}
		} else if !strings.HasPrefix(last, "usage log: off. ") || strings.Count(out+errOut, "usage log:") != 1 {
			t.Errorf("log off: the line should be the last, once:\n%s%s", out, errOut)
		}
	}
}

const wholeMachineRefusal = "topictree: --store is not taken by topictree %s: it works on the whole machine, not on one store; run it without --store. Nothing written.\n"

// backup, usage and upgrade work on the whole machine: a --store typed after
// the command word is refused, whatever it names, before the command does
// anything.
func TestStoreRefusedOnWholeMachineWords(t *testing.T) {
	m := newUsageMachine(t)
	m.store("home", nil)
	offline := []string{"HTTPS_PROXY=http://127.0.0.1:1", "HTTP_PROXY=http://127.0.0.1:1"}
	for _, word := range []string{"backup", "usage", "upgrade"} {
		for _, store := range [][]string{{"--store", "x"}, {"--store=x"}, {"--store", "all"}, {"--store", "home"}} {
			args := append([]string{word, "--check"}, store...)
			if word != "upgrade" {
				args = append([]string{word}, store...)
			}
			out, errOut, code := m.run("", offline, args...)
			if want := fmt.Sprintf(wholeMachineRefusal, word); code != 1 || errOut != want || out != "" {
				t.Errorf("topictree %q: exit %d, stdout %q, stderr %q; want exit 1, %q", args, code, out, errOut, want)
			}
		}
	}
	// A typed --store given twice, or without a name, or after other options, is
	// the same refusal: the question is asked over the words as typed.
	for _, args := range [][]string{
		{"backup", "--store", "a", "--store", "b"},
		{"backup", "--store"},
		{"backup", "--store=a", "--store", "home"},
		{"usage", "--store", "a", "--store=b"},
		{"upgrade", "--check", "--store", "a", "--store", "b"},
		{"upgrade", "--store"},
	} {
		out, errOut, code := m.run("", offline, args...)
		if want := fmt.Sprintf(wholeMachineRefusal, args[0]); code != 1 || errOut != want || out != "" {
			t.Errorf("topictree %q: exit %d, stdout %q, stderr %q; want exit 1, %q", args, code, out, errOut, want)
		}
	}
	if _, err := os.Stat(filepath.Join(m.configDir(), "backups")); err == nil {
		t.Errorf("a refused backup made a backup folder")
	}
}

// A refused usage --clear clears nothing.
func TestStoreRefusedUsageClearKeepsTheLog(t *testing.T) {
	m := newUsageMachine(t)
	m.store("home", nil)
	m.setLog("usage = on\n")
	m.run("", nil, "version")
	before := m.raw()
	if before == "" {
		t.Fatal("the usage log holds nothing to keep")
	}
	_, errOut, code := m.run("", nil, "usage", "--store", "home", "--clear")
	if want := fmt.Sprintf(wholeMachineRefusal, "usage"); code != 1 || errOut != want {
		t.Errorf("usage --store home --clear: exit %d, stderr %q", code, errOut)
	}
	if !strings.HasPrefix(m.raw(), before) {
		t.Errorf("a refused usage --clear changed the log:\n%s\nwas\n%s", m.raw(), before)
	}
}

// upgrade --finish keeps its own refusal, and version and help take a --store
// as they did.
func TestStoreRefusedWholeMachineLeavesOthers(t *testing.T) {
	m := newUsageMachine(t)
	m.store("home", nil)
	_, errOut, code := m.run("", nil, "upgrade", "--finish", "--store", "x")
	if code != 4 || !strings.Contains(errOut, "--finish takes no other option. Nothing done.") || strings.Contains(errOut, "whole machine") {
		t.Errorf("upgrade --finish --store x: exit %d, stderr %q", code, errOut)
	}
	_, errOut, code = m.run("", nil, "upgrade", "--store", "x", "--finish")
	if code != 4 || strings.Contains(errOut, "whole machine") {
		t.Errorf("upgrade --store x --finish: exit %d, stderr %q", code, errOut)
	}
	// the word after --store is its value, so here --finish is a store's name
	for _, args := range [][]string{{"upgrade", "--store", "--finish"}, {"upgrade", "--store", "--finish", "--check"}, {"upgrade", "--store", "x", "--", "--finish"}} {
		out, errOut, code := m.run("", []string{"HTTPS_PROXY=http://127.0.0.1:1"}, args...)
		if want := fmt.Sprintf(wholeMachineRefusal, "upgrade"); code != 1 || errOut != want || out != "" {
			t.Errorf("topictree %q: exit %d, stdout %q, stderr %q; want exit 1, %q", args, code, out, errOut, want)
		}
	}
	// after a --, the words are not options: usage keeps its own refusal
	_, errOut, code = m.run("", nil, "usage", "--", "--store", "x")
	if strings.Contains(errOut, "whole machine") {
		t.Errorf("usage -- --store x: stderr %q", errOut)
	}
	for _, word := range []string{"version", "help"} {
		_, errOut, code := m.run("", nil, word, "--store", "nosuch")
		if code != 0 || strings.Contains(errOut, "whole machine") {
			t.Errorf("%s --store nosuch: exit %d, stderr %q", word, code, errOut)
		}
	}
}

// A store's short command selects its store without a typed option, so the
// whole-machine words run through it; a short command with a typed --store
// is refused.
func TestStoreRefusedShortCommand(t *testing.T) {
	m := newUsageMachine(t)
	m.store("home", nil)
	link := filepath.Join(m.root, "bin", "tth")
	if _, err := os.Lstat(link); err != nil {
		t.Skipf("no short command link here: %v", err)
	}
	runLink := func(args ...string) (string, int) {
		cmd := exec.Command(link, args...)
		cmd.Dir, cmd.Env = m.root, append(append([]string(nil), m.env...), "HTTPS_PROXY=http://127.0.0.1:1")
		var e bytes.Buffer
		cmd.Stderr = &e
		code := 0
		if err := cmd.Run(); err != nil {
			var ee *exec.ExitError
			if !errors.As(err, &ee) {
				t.Fatal(err)
			}
			code = ee.ExitCode()
		}
		return e.String(), code
	}
	for _, args := range [][]string{{"backup", "--dir", filepath.Join(m.root, "bk")}, {"usage"}} {
		if errOut, code := runLink(args...); code != 0 || strings.Contains(errOut, "whole machine") {
			t.Errorf("tth %q: exit %d, stderr %q", args, code, errOut)
		}
	}
	// upgrade --check needs the network, which is not there; it is not refused.
	if errOut, _ := runLink("upgrade", "--check"); strings.Contains(errOut, "whole machine") {
		t.Errorf("tth upgrade --check: stderr %q", errOut)
	}
	for _, args := range [][]string{{"backup", "--store", "work2"}, {"upgrade", "--check", "--store", "home"}, {"upgrade", "--check", "--store", "work2"}, {"usage", "--store", "a", "--store", "b"}} {
		errOut, code := runLink(args...)
		if want := fmt.Sprintf(wholeMachineRefusal, args[0]); code != 1 || errOut != want {
			t.Errorf("tth %q: exit %d, stderr %q", args, code, errOut)
		}
	}
	for _, word := range []string{"backup", "usage"} {
		errOut, code := runLink(word, "--store", "home")
		if want := fmt.Sprintf(wholeMachineRefusal, word); code != 1 || errOut != want {
			t.Errorf("tth %s --store home: exit %d, stderr %q", word, code, errOut)
		}
	}
}
