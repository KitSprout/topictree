//go:build upgradetest

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// End-to-end upgrades: real topictree programs built from this source to
// say other versions (with the upgradetest tag, so that they read the
// release host the test serves), run as child processes on a machine of the
// test's own: HOME, the config folders, Claude Code's folder and the short
// commands' folder are the test's, and its stores are made by init --dir
// against local bare repositories.

var (
	e2eMu    sync.Mutex
	e2eBuilt = map[string][]byte{}
)

// e2eSum is the source sum a program built for version v names.
func e2eSum(v string) string {
	h := sha256.Sum256([]byte("e2e " + v))
	return hex.EncodeToString(h[:])
}

// e2eProgram is topictree built from this source to say version v.
func e2eProgram(t *testing.T, v string) []byte {
	t.Helper()
	e2eMu.Lock()
	defer e2eMu.Unlock()
	if b, ok := e2eBuilt[v]; ok {
		return b
	}
	out := filepath.Join(testRoot, "e2e-bin", v, binaryName())
	goTool := "go"
	for _, kv := range origEnv {
		if r, ok := strings.CutPrefix(kv, "GOROOT="); ok && r != "" {
			goTool = filepath.Join(r, "bin", "go")
		}
	}
	cmd := exec.Command(goTool, "build", "-mod=vendor", "-buildvcs=false", "-trimpath", "-tags", "upgradetest",
		"-ldflags", "-X main.version="+v+" -X main.srcsum="+e2eSum(v), "-o", out, ".")
	cmd.Env = append(append([]string(nil), origEnv...), "GOTOOLCHAIN=local", "GOFLAGS=", "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building topictree %s: %v\n%s", v, err, b)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	e2eBuilt[v] = b
	return b
}

// e2eMachine is one machine: its folders, its environment, the program file
// installed and the release host it reads.
type e2eMachine struct {
	t                       *testing.T
	root, home, claude, bin string
	prog                    string
	env                     []string
	rel                     *fakeRelease
}

// e2eDropped are the variables of the test's own environment a child never
// sees: the machine's folders, TopicTree's switches, an assistant's shell
// and git's own configuration.
func e2eDropped(k string) bool {
	k = strings.ToUpper(k)
	for _, p := range []string{"TT_", "TOPICTREE_", "GIT_CONFIG", "GIT_AUTHOR_", "GIT_COMMITTER_", "CLAUDE"} {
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

// newE2E is a machine with no TopicTree on it yet, whose release host serves
// the versions given, latest the newest release.
func newE2E(t *testing.T, latest string, versions ...string) *e2eMachine {
	t.Helper()
	root := t.TempDir()
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	m := &e2eMachine{t: t, root: root, home: filepath.Join(root, "home"), claude: filepath.Join(root, "claude"), bin: filepath.Join(root, "bin")}
	for _, d := range []string{m.home, m.claude, m.bin} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	m.prog = filepath.Join(m.bin, binaryName())
	m.rel = &fakeRelease{latest: latest, assets: map[string][]byte{}}
	for _, v := range versions {
		m.rel.assets[v] = e2eProgram(t, v)
	}
	srv := httptest.NewServer(m.rel)
	t.Cleanup(srv.Close)
	gitconfig := filepath.Join(root, "gitconfig")
	putTestFile(t, gitconfig, "")
	for _, kv := range origEnv {
		if k, _, _ := strings.Cut(kv, "="); !e2eDropped(k) {
			m.env = append(m.env, kv)
		}
	}
	m.env = append(m.env,
		"HOME="+m.home, "USERPROFILE="+m.home,
		"XDG_CONFIG_HOME="+filepath.Join(m.home, ".config"), "APPDATA="+filepath.Join(m.home, "AppData"),
		"CLAUDE_CONFIG_DIR="+m.claude, "TT_TEST_LINK_DIR="+m.bin,
		"TT_TEST_RELEASE_BASE="+srv.URL+"/rel",
		"GIT_CONFIG_GLOBAL="+gitconfig, "GIT_CONFIG_NOSYSTEM=1", "GIT_CEILING_DIRECTORIES="+root)
	return m
}

// configDir is TopicTree's folder in the machine's config folder, as
// os.UserConfigDir names it on this system.
func (m *e2eMachine) configDir() string {
	switch runtime.GOOS {
	case "windows":
		return filepath.Join(m.home, "AppData", "topictree")
	case "darwin":
		return filepath.Join(m.home, "Library", "Application Support", "topictree")
	}
	return filepath.Join(m.home, ".config", "topictree")
}

// install puts topictree <v> at the machine's program file.
func (m *e2eMachine) install(v string) {
	m.t.Helper()
	if err := os.WriteFile(m.prog, e2eProgram(m.t, v), 0o755); err != nil {
		m.t.Fatal(err)
	}
}

// run runs a program on the machine with more variables, and returns what
// it printed and its exit status.
func (m *e2eMachine) run(prog string, more []string, args ...string) (string, int) {
	m.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, prog, args...)
	cmd.Dir = m.root
	cmd.Env = append(append([]string(nil), m.env...), more...)
	out, err := cmd.CombinedOutput()
	var ee *exec.ExitError
	switch {
	case err == nil:
		return string(out), 0
	case errors.As(err, &ee):
		return string(out), ee.ExitCode()
	}
	m.t.Fatalf("%s %v: %v\n%s", prog, args, err, out)
	return "", 0
}

// git runs git on the machine.
func (m *e2eMachine) git(args ...string) {
	m.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = m.root
	cmd.Env = m.env
	if out, err := cmd.CombinedOutput(); err != nil {
		m.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// store makes store <name> as a user would: a repository with a store's
// settings on a bare remote, set up by the installed program's init --dir.
// Store main's topictree.yaml gives no name, as a store main's does.
func (m *e2eMachine) store(name string) string {
	m.t.Helper()
	bare := filepath.Join(m.root, "remotes", name+".git")
	seed := filepath.Join(m.root, "remotes", name+".seed")
	dir := filepath.Join(m.root, "stores", name)
	m.git("init", "-q", "--bare", "-b", "dev", bare)
	m.git("init", "-q", "-b", "dev", seed)
	settings := "format: 3\nowners: [owner@example.com]\n"
	if name != "main" {
		settings += "name: " + name + "\n"
	}
	putTestFile(m.t, filepath.Join(seed, "topictree.yaml"), settings)
	putTestFile(m.t, filepath.Join(seed, "topics", "home.md"), "# Home\n")
	m.git("-C", seed, "add", "-A")
	m.git("-C", seed, "-c", "user.name=seed", "-c", "user.email=seed@example.invalid", "commit", "-q", "-m", "seed")
	m.git("-C", seed, "push", "-q", bare, "dev")
	if out, code := m.run(m.prog, nil, "init", "--dir", dir, "--host", "nas", "--remote", bare, "--branch", "dev"); code != 0 {
		m.t.Fatalf("init of store %s gave %d:\n%s", name, code, out)
	}
	return dir
}

// stamp is the binary-version a store folder's hooks run.
func (m *e2eMachine) stamp(dir string) string { return hookStamp(dir) }

// holds checks that the program file is topictree <v>, as built.
func (m *e2eMachine) holds(v string) {
	m.t.Helper()
	if b, err := os.ReadFile(m.prog); err != nil || string(b) != string(e2eProgram(m.t, v)) {
		m.t.Errorf("the program file is not topictree %s (%v)", v, err)
	}
}

// says checks that a program file runs as topictree <v>.
func (m *e2eMachine) says(prog, v string) {
	m.t.Helper()
	out, code := m.run(prog, nil, "version")
	if code != 0 || !strings.HasPrefix(out, versionPrefix(v)) {
		m.t.Errorf("%s version gave %d %q; want topictree %s", prog, code, out, v)
	}
}

// stores checks that every store folder's hooks run topictree <v>.
func (m *e2eMachine) storesRun(v string, dirs ...string) {
	m.t.Helper()
	for _, d := range dirs {
		if !strings.HasPrefix(m.stamp(d), v+" "+e2eSum(v)+" ") {
			m.t.Errorf("%s's hooks run %q; want topictree %s", d, m.stamp(d), v)
		}
	}
}

func (m *e2eMachine) shortCmd(word string) string {
	if runtime.GOOS == "windows" {
		word += ".exe"
	}
	return filepath.Join(m.bin, word)
}

// skillVersion is the VERSION of Claude Code's skill topictree.
func (m *e2eMachine) skillVersion() string {
	b, _ := os.ReadFile(filepath.Join(m.claude, "skills", "topictree", "VERSION"))
	return string(b)
}

func TestE2EUpgradeForward(t *testing.T) {
	m := newE2E(t, "0.14.1", "0.14.1")
	m.install("0.14.0")
	work, home := m.store("work"), m.store("home")
	m.storesRun("0.14.0", work, home)
	if out, code := m.run(m.prog, nil, "setup", "claude"); code != 0 || m.skillVersion() != "topictree 0.14.0\n" {
		t.Fatalf("setup claude gave %d, skill %q:\n%s", code, m.skillVersion(), out)
	}
	out, code := m.run(m.prog, nil, "upgrade")
	if code != 0 {
		t.Fatalf("upgrade gave %d:\n%s", code, out)
	}
	m.holds("0.14.1")
	m.storesRun("0.14.1", work, home)
	if m.skillVersion() != "topictree 0.14.1\n" {
		t.Errorf("the skill is %q:\n%s", m.skillVersion(), out)
	}
	m.says(m.shortCmd("tt"), "0.14.1")
	if !strings.Contains(out, "The upgrade to topictree 0.14.1 is finished.") {
		t.Errorf("upgrade said:\n%s", out)
	}
	if runtime.GOOS == "windows" {
		// the old program moved aside is removed by the next status
		m.run(m.prog, nil, "status")
		for _, a := range asideNames(m.prog) {
			if exists(a) {
				t.Errorf("%s stayed after status", a)
			}
		}
	}
}

var reE2EConfirm = regexp.MustCompile(`(?m)^topictree confirm (u[0-9a-f]{12}) '([^']*)'$`)

// An assistant's upgrade on a machine with two stores and no primary store is
// a proposal; the user's confirm runs it.
func TestE2EAssistantProposalThenConfirm(t *testing.T) {
	m := newE2E(t, "0.14.1", "0.14.1")
	m.install("0.14.0")
	work, home := m.store("work"), m.store("home")
	cfg := filepath.Join(m.configDir(), "config")
	b, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, l := range strings.SplitAfter(string(b), "\n") {
		if !strings.HasPrefix(l, "primary") {
			kept = append(kept, l)
		}
	}
	putTestFile(t, cfg, strings.Join(kept, ""))

	out, code := m.run(m.prog, []string{"CLAUDECODE=1"}, "upgrade")
	match := reE2EConfirm.FindStringSubmatch(out)
	if code != 1 || match == nil || !strings.Contains(out, "topictree: proposed "+match[1]) {
		t.Fatalf("an assistant's upgrade gave %d:\n%s", code, out)
	}
	m.holds("0.14.0")
	if out, _ := m.run(m.prog, nil, "status"); !strings.Contains(out, "upgrade proposal waiting: "+match[1]) {
		t.Errorf("status does not list the proposal:\n%s", out)
	}
	if out, code := m.run(m.prog, nil, "status", "--json", "--store", "work"); code != 0 || !strings.Contains(out, `"upgrade_proposal":"`+match[1]+`"`) {
		t.Errorf("status --json does not name the proposal (exit %d):\n%s", code, out)
	}
	out, code = m.run(m.prog, nil, "confirm", match[1], match[2])
	if code != 0 {
		t.Fatalf("confirm gave %d:\n%s", code, out)
	}
	m.holds("0.14.1")
	m.storesRun("0.14.1", work, home)
	if exists(filepath.Join(m.configDir(), "proposals", match[1])) {
		t.Error("the proposal stayed")
	}
}

// Windows: the old program an earlier upgrade moved aside is still held by
// a program that runs it; the next upgrade uses the next aside name, the
// short command runs the new program, and a later run removes both asides.
func TestE2EWindowsHeldAside(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("the rename-aside swap is Windows'")
	}
	m := newE2E(t, "0.14.1", "0.14.1", "0.14.2")
	m.install("0.14.0")
	work := m.store("work")
	if out, code := m.run(m.prog, nil, "upgrade"); code != 0 {
		t.Fatalf("the first upgrade gave %d:\n%s", code, out)
	}
	aside := m.prog + ".old"
	if !exists(aside) {
		// removed already: put an old program there, as one left running
		putTestFile(t, aside, string(e2eProgram(t, "0.14.0")))
	}
	held, err := os.Open(aside)
	if err != nil {
		t.Fatal(err)
	}
	m.rel.setLatest("0.14.2")
	out, code := m.run(m.prog, nil, "upgrade")
	if code != 0 {
		held.Close()
		t.Fatalf("the second upgrade gave %d:\n%s", code, out)
	}
	if !strings.Contains(out, aside+"-2") {
		t.Errorf("the second upgrade did not use the next aside name:\n%s", out)
	}
	if !exists(aside) {
		t.Error("the held aside was removed")
	}
	m.holds("0.14.2")
	m.storesRun("0.14.2", work)
	m.says(m.shortCmd("tt"), "0.14.2")
	held.Close()
	m.run(m.prog, nil, "status")
	for _, a := range []string{aside, aside + "-2"} {
		if exists(a) {
			t.Errorf("%s stayed after status", a)
		}
	}
}

// Windows: tt.exe upgrade, tt.exe a hard link to topictree.exe, replaces
// topictree.exe, and tt.exe runs the new program after.
func TestE2EWindowsViaShortCommand(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("short commands are hard links on Windows only")
	}
	m := newE2E(t, "0.14.1", "0.14.1")
	m.install("0.14.0")
	work := m.store("work")
	tt := m.shortCmd("tt")
	_ = os.Remove(tt)
	if err := os.Link(m.prog, tt); err != nil {
		t.Fatalf("no hard link: %v", err)
	}
	out, code := m.run(tt, nil, "upgrade")
	if code != 0 {
		t.Fatalf("tt upgrade gave %d:\n%s", code, out)
	}
	m.holds("0.14.1")
	m.storesRun("0.14.1", work)
	m.says(tt, "0.14.1")
	if b, _ := os.ReadFile(tt); string(b) == string(e2eProgram(t, "0.14.0")) {
		t.Error("tt.exe is still the old program")
	}
}

// oldConfigText is the config file a rollback to 0.13.x wrote: the config
// file, or, once the installed program converted it again (a build of this
// source says 0.13.9 but writes the sectioned format), the copy that
// conversion kept.
func (m *e2eMachine) oldConfigText() string {
	m.t.Helper()
	b, err := os.ReadFile(filepath.Join(m.configDir(), "config"))
	if err != nil {
		m.t.Fatal(err)
	}
	if !strings.Contains(string(b), "[store") {
		return string(b)
	}
	b, err = os.ReadFile(filepath.Join(m.configDir(), "backups", "config-before-0.14.0"))
	if err != nil {
		m.t.Fatalf("the config file is sectioned and no conversion kept an old one: %v", err)
	}
	return string(b)
}

// 0.14.1 back to a program that says it is 0.13.9: the config file in the old
// format, the stores' hooks on 0.13.9, and the skills written by 0.13.9.
func TestE2ERollbackFakeOld(t *testing.T) {
	m := newE2E(t, "0.14.1", "0.13.9")
	m.install("0.14.1")
	work, main := m.store("work"), m.store("main")
	if out, code := m.run(m.prog, nil, "setup", "claude"); code != 0 || m.skillVersion() != "topictree 0.14.1\n" {
		t.Fatalf("setup claude gave %d, skill %q:\n%s", code, m.skillVersion(), out)
	}
	out, code := m.run(m.prog, nil, "upgrade", "--version", "0.13.9")
	if code != 0 {
		t.Fatalf("the rollback gave %d:\n%s", code, out)
	}
	m.holds("0.13.9")
	m.storesRun("0.13.9", work, main)
	if m.skillVersion() != "topictree 0.13.9\n" {
		t.Errorf("the skill is %q:\n%s", m.skillVersion(), out)
	}
	old := m.oldConfigText()
	if strings.Contains(old, "[") || !strings.Contains(old, "store.work="+work) || !strings.Contains(old, "store.main="+main) || strings.Contains(old, "store_dir=") {
		t.Errorf("the config file was not written in the old format:\n%s", old)
	}
	if b, err := os.ReadFile(filepath.Join(m.configDir(), "backups", "config-before-downgrade")); err != nil || !strings.Contains(string(b), `[store "work"]`) {
		t.Errorf("the sectioned file was not kept: %v\n%s", err, b)
	}
	// the program the rollback installed converts the file again, and names the copy the rollback kept
	kept := filepath.Join(m.configDir(), "backups", "config-before-downgrade")
	if n := strings.Count(out, "A rollback left settings out of that file; the file from before it is "+kept+": copy back by hand what you want, for example [log] usage.\n"); n != 1 {
		t.Errorf("the rollback's copy was named %d times:\n%s", n, out)
	}
	if !strings.Contains(out, "The rollback to topictree 0.13.9 is finished.") {
		t.Errorf("the rollback said:\n%s", out)
	}
}

// 0.14.2 back to 0.14.1 where Claude Code holds the skills topictree wrote but
// none of its permission entries: the skills are written again by 0.14.1, and
// no permission entry is added.
func TestRollbackWithin014SkillsOnlyKeepsSkills(t *testing.T) {
	m := newE2E(t, "0.14.2", "0.14.1")
	m.install("0.14.2")
	work := m.store("work")
	if out, code := m.run(m.prog, nil, "setup", "claude", "--skills"); code != 0 || m.skillVersion() != "topictree 0.14.2\n" {
		t.Fatalf("setup claude --skills gave %d, skill %q:\n%s", code, m.skillVersion(), out)
	}
	out, code := m.run(m.prog, nil, "upgrade", "--version", "0.14.1")
	if code != 0 {
		t.Fatalf("the rollback gave %d:\n%s", code, out)
	}
	m.holds("0.14.1")
	m.storesRun("0.14.1", work)
	if m.skillVersion() != "topictree 0.14.1\n" {
		t.Errorf("the skill is %q:\n%s", m.skillVersion(), out)
	}
	if b, _ := os.ReadFile(filepath.Join(m.claude, "settings.json")); strings.Contains(string(b), "topictree") {
		t.Errorf("a permission entry was added:\n%s", b)
	}
}

var reE2EVersion = regexp.MustCompile(`^topictree (0\.13\.[0-9]+) \(source `)

// 0.14.1 back to a real 0.13.x, named by TT_TEST_013_BINARY: that program
// finds both stores in the config file, store main (whose topictree.yaml
// gives no name) among them by its name and as the primary store, and
// installs its own skill. A clean rollback exits 0 and writes the stamps
// itself; on a second machine, both stores' hooks are blocked, and the init
// lines the rollback prints are run by the real 0.13.x.
func TestE2ERollbackReal013(t *testing.T) {
	real013 := os.Getenv("TT_TEST_013_BINARY")
	if real013 == "" {
		t.Skip("TT_TEST_013_BINARY names no 0.13.x program")
	}
	data, err := os.ReadFile(real013)
	if err != nil {
		t.Fatal(err)
	}
	vout, err := exec.Command(real013, "version").Output()
	match := reE2EVersion.FindStringSubmatch(string(vout))
	if err != nil || match == nil {
		t.Fatalf("%s is no 0.13.x topictree: %v %q", real013, err, vout)
	}
	old := match[1]
	twoStores := func() (m *e2eMachine, work, main string) {
		m = newE2E(t, "0.14.1")
		m.rel.set(old, data)
		m.install("0.14.1")
		work, main = m.store("work"), m.store("main")
		if out, code := m.run(m.prog, nil, "init", "--store", "main", "--host", "nas", "--primary"); code != 0 {
			t.Fatalf("making store main the primary store gave %d:\n%s", code, out)
		}
		if out, code := m.run(m.prog, nil, "setup", "claude"); code != 0 {
			t.Fatalf("setup claude gave %d:\n%s", code, out)
		}
		return m, work, main
	}

	// a clean rollback
	m, work, main := twoStores()
	out, code := m.run(m.prog, nil, "upgrade", "--version", old)
	if code != 0 {
		t.Fatalf("the rollback to %s gave %d:\n%s", old, code, out)
	}
	if !strings.Contains(out, fmt.Sprintf("The rollback to topictree %s is finished.", old)) {
		t.Errorf("the rollback said:\n%s", out)
	}
	if b, _ := os.ReadFile(m.prog); string(b) != string(data) {
		t.Error("the program file is not the 0.13.x program")
	}
	for _, d := range []string{work, main} {
		if s := m.stamp(d); !strings.HasPrefix(s, old+" ") {
			t.Errorf("the rollback left %s's hooks on %q", d, s)
		}
	}
	for name, dir := range map[string]string{"work": work, "main": main} {
		st, code := m.run(m.prog, nil, "status", "--store", name)
		if code != 0 || !strings.Contains(st, dir) {
			t.Errorf("topictree %s status --store %s gave %d:\n%s", old, name, code, st)
		}
	}
	if st, code := m.run(m.prog, nil, "status"); code != 0 || !strings.Contains(st, main) {
		t.Errorf("topictree %s status, naming no store, gave %d (want the primary store, store main):\n%s", old, code, st)
	}
	if m.skillVersion() != fmt.Sprintf("topictree %s\n", old) {
		t.Errorf("the skill is %q:\n%s", m.skillVersion(), out)
	}

	// both stores' hooks cannot be given their program: the printed lines
	m, work, main = twoStores()
	blockHooks(t, work, main)
	out, code = m.run(m.prog, nil, "upgrade", "--version", old)
	if code != 1 {
		t.Fatalf("the rollback to %s, which cannot give the hooks their program, gave %d, want 1:\n%s", old, code, out)
	}
	lines := printedInitLines(t, out, 2)
	unblockHooks(t, work, main)
	m.repairLinesRun(real013, lines)
	for _, d := range []string{work, main} {
		if s := m.stamp(d); !strings.HasPrefix(s, old+" ") {
			t.Errorf("after the repair lines, %s's hooks run %q", d, s)
		}
	}
}

// the rollback to 0.13.x of a machine with one store, store main, which the
// rollback writes without a name.
func TestE2ERollbackReal013OneStore(t *testing.T) {
	real013 := os.Getenv("TT_TEST_013_BINARY")
	if real013 == "" {
		t.Skip("TT_TEST_013_BINARY names no 0.13.x program")
	}
	data, err := os.ReadFile(real013)
	if err != nil {
		t.Fatal(err)
	}
	vout, err := exec.Command(real013, "version").Output()
	match := reE2EVersion.FindStringSubmatch(string(vout))
	if err != nil || match == nil {
		t.Fatalf("%s is no 0.13.x topictree: %v %q", real013, err, vout)
	}
	old := match[1]
	m := newE2E(t, "0.14.1")
	m.rel.set(old, data)
	m.install("0.14.1")
	main := m.store("main")
	blockHooks(t, main)
	out, code := m.run(m.prog, nil, "upgrade", "--version", old)
	if code != 1 {
		t.Fatalf("the rollback to %s, which cannot give the hooks their program, gave %d, want 1:\n%s", old, code, out)
	}
	lines := printedInitLines(t, out, 1)
	unblockHooks(t, main)
	m.repairLinesRun(real013, lines)
	if st := m.stamp(main); !strings.HasPrefix(st, old+" ") {
		t.Errorf("after the repair line, %s's hooks run %q", main, st)
	}
}

// the rollback to 0.13.x of a machine whose only store is a named one, and of
// a named store whose topictree.yaml names it differently since it was saved:
// 0.13.x refuses init --dir there, and accepts the line the rollback prints.
func TestE2ERollbackReal013NamedStore(t *testing.T) {
	real013 := os.Getenv("TT_TEST_013_BINARY")
	if real013 == "" {
		t.Skip("TT_TEST_013_BINARY names no 0.13.x program")
	}
	data, err := os.ReadFile(real013)
	if err != nil {
		t.Fatal(err)
	}
	vout, err := exec.Command(real013, "version").Output()
	match := reE2EVersion.FindStringSubmatch(string(vout))
	if err != nil || match == nil {
		t.Fatalf("%s is no 0.13.x topictree: %v %q", real013, err, vout)
	}
	old := match[1]
	m := newE2E(t, "0.14.1")
	m.rel.set(old, data)
	m.install("0.14.1")
	work := m.store("work")
	blockHooks(t, work)
	out, code := m.run(m.prog, nil, "upgrade", "--version", old)
	if code != 1 {
		t.Fatalf("the rollback to %s, which cannot give the hooks their program, gave %d, want 1:\n%s", old, code, out)
	}
	lines := printedInitLines(t, out, 1)
	unblockHooks(t, work)
	m.repairLinesRun(real013, lines)
	if st := m.stamp(work); !strings.HasPrefix(st, old+" ") {
		t.Errorf("after the repair line, %s's hooks run %q", work, st)
	}
	putTestFile(t, filepath.Join(work, "topictree.yaml"), "format: 3\nowners: [owner@example.com]\nname: renamed\n")
	m.git("-C", work, "add", "topictree.yaml")
	m.git("-C", work, "-c", "user.name=test", "-c", "user.email=test@example.invalid", "commit", "-q", "--no-verify", "-m", "rename")
	m.git("-C", work, "push", "-q", "--no-verify", "origin", "dev")
	if out, code := m.run(m.prog, nil, "init", "--dir", work, "--host", "nas"); code != 1 || !strings.Contains(out, "is saved on this machine as store work") || !strings.Contains(out, "take it off first (topictree deinit --store work)") {
		t.Errorf("init --dir of a store whose topictree.yaml names another store gave %d, want the refusal with exit 1:\n%s", code, out)
	}
	m.repairLinesRun(real013, lines)
}

// blockHooks puts a folder where the program a store's hooks run belongs, so
// that giving the hooks their program fails and the rollback prints the init
// line that does it.
func blockHooks(t *testing.T, dirs ...string) {
	t.Helper()
	for _, d := range dirs {
		p := filepath.Join(d, ".git", "topictree", binaryName())
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(p, "in-the-way"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func unblockHooks(t *testing.T, dirs ...string) {
	t.Helper()
	for _, d := range dirs {
		if err := os.RemoveAll(filepath.Join(d, ".git", "topictree", binaryName())); err != nil {
			t.Fatal(err)
		}
	}
}

// reRollbackInitLine takes the whole command a "Store ..." line names, up to
// the words that end the line.
var reRollbackInitLine = regexp.MustCompile(`; (topictree init .+) does it\.$`)

// printedInitLines takes from the rollback's output the init lines it names
// for the stores whose hooks it could not refresh, one per store.
func printedInitLines(t *testing.T, out string, want int) []string {
	t.Helper()
	var lines []string
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "Store ") && strings.Contains(l, "could not give its hooks") {
			if m := reRollbackInitLine.FindStringSubmatch(l); m != nil {
				lines = append(lines, m[1])
			}
		}
	}
	if len(lines) != want {
		t.Fatalf("the rollback printed %d init line(s), want %d:\n%s", len(lines), want, out)
	}
	return lines
}

// repairLinesRun runs, with the 0.13.x program installed on the machine, the
// init lines the rollback printed; each must exit 0.
func (m *e2eMachine) repairLinesRun(real013 string, lines []string) {
	m.t.Helper()
	for _, line := range lines {
		f := strings.Fields(line)
		if len(f) < 2 || f[0] != "topictree" {
			m.t.Fatalf("the repair line is %q", line)
		}
		if out, code := m.run(m.prog, nil, f[1:]...); code != 0 {
			m.t.Errorf("%s gave %d with %d store(s) on the machine (0.13.x binary %s):\n%s", line, code, len(lines), real013, out)
		}
	}
}

// upgrade --force goes past a config file that cannot be read: the program is
// replaced, the finish cannot tell the stores, so it is no "finished" and
// exits 1, and the steps to finish by hand give the general step for the
// stores, not one line per store.
func TestE2EUpgradeForceUnreadableConfig(t *testing.T) {
	m := newE2E(t, "0.14.1", "0.14.1")
	m.install("0.14.0")
	work := m.store("work")
	cfg := filepath.Join(m.configDir(), "config")
	if err := os.Remove(cfg); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(cfg, 0o755); err != nil { // a folder where the file goes
		t.Fatal(err)
	}
	out, code := m.run(m.prog, nil, "upgrade", "--force")
	m.holds("0.14.1")
	if code != 1 || strings.Contains(out, "is finished") || !strings.Contains(out, "cannot read "+cfg) {
		t.Errorf("upgrade --force gave %d:\n%s", code, out)
	}
	if strings.Count(out, "To finish the upgrade, run with the new program:") != 1 ||
		!strings.Contains(out, "  topictree init --store <name> --host <name>, for each store this machine saves") ||
		strings.Contains(out, "topictree init --store work --host nas") {
		t.Errorf("the steps to finish by hand:\n%s", out)
	}
	if !strings.HasPrefix(m.stamp(work), "0.14.0 ") {
		t.Errorf("a store's hooks were refreshed anyway: %q", m.stamp(work))
	}
}
