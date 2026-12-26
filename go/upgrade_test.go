//go:build upgradetest

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"topictree/internal/filelock"
	"topictree/internal/upgrade"
	"topictree/internal/userconf"
)

// fakeProgramSource stands in for a release of topictree: it answers version
// and version --source as topictree does, with the version it was built to
// say. Where FAKE_CALLS names a file, each call adds its arguments to it.
const fakeProgramSource = `package main

import (
	"fmt"
	"os"
	"strings"
)

var v, s = "0.0.0", "fakesource"

func main() {
	if p := os.Getenv("FAKE_CALLS"); p != "" {
		if f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644); err == nil {
			fmt.Fprintln(f, strings.Join(os.Args[1:], " "))
			f.Close()
		}
	}
	switch {
	case len(os.Args) == 3 && os.Args[1] == "version" && os.Args[2] == "--source":
		fmt.Println(s)
	case len(os.Args) == 2 && os.Args[1] == "version":
		self, _ := os.Executable()
		fmt.Printf("topictree %s (source %.12s), %s\n", v, s, self)
	case len(os.Args) >= 3 && os.Args[1] == "setup" && os.Args[2] == "claude":
		fmt.Println("fake: Claude Code set up")
	case len(os.Args) == 3 && os.Args[1] == "upgrade" && os.Args[2] == "--finish" && os.Getenv("FAKE_FINISH_TOKEN") != "":
		// a finishing run that takes the token, then has a store it could not
		// do, or refuses as finishRefused
		os.Remove(os.Getenv("FAKE_FINISH_TOKEN"))
		if os.Getenv("FAKE_FINISH_EXIT") == "4" {
			fmt.Fprintln(os.Stderr, "fake: refused. Nothing done.")
			os.Exit(4)
		}
		fmt.Println("fake: store work failed; topictree init --store work does it")
		os.Exit(1)
	default:
		fmt.Fprintln(os.Stderr, "fake topictree: nothing built for", os.Args[1:])
		os.Exit(2)
	}
}
`

var (
	fakeMu    sync.Mutex
	fakeBuilt = map[string][]byte{}
)

// fakeProgram is a program for this system that says it is topictree
// <says>; programs built with another extra differ in their bytes.
func fakeProgram(t *testing.T, says, extra string) []byte {
	t.Helper()
	fakeMu.Lock()
	defer fakeMu.Unlock()
	key := says + "/" + extra
	if b, ok := fakeBuilt[key]; ok {
		return b
	}
	src := filepath.Join(testRoot, "fake-src")
	if _, err := os.Stat(filepath.Join(src, "main.go")); err != nil {
		if err := os.MkdirAll(src, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(src, "go.mod"), []byte("module fake\n\ngo 1.21\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(src, "main.go"), []byte(fakeProgramSource), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out := filepath.Join(testRoot, "fake-bin", fmt.Sprint(len(fakeBuilt)), binaryName())
	goTool := "go"
	for _, kv := range origEnv {
		if r, ok := strings.CutPrefix(kv, "GOROOT="); ok && r != "" {
			goTool = filepath.Join(r, "bin", "go")
		}
	}
	cmd := exec.Command(goTool, "build", "-trimpath", "-ldflags", "-X main.v="+says+" -X main.s=fakesource"+extra, "-o", out, ".")
	cmd.Dir = src
	cmd.Env = append(append([]string(nil), origEnv...), "GOTOOLCHAIN=local", "GOFLAGS=", "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building a fake topictree: %v\n%s", err, b)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	fakeBuilt[key] = b
	return b
}

func sumOf(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// fakeRelease serves releases as the release host does: <base>/latest
// redirects to the newest tag, and each version has SHA256SUMS and the
// program file for this system.
type fakeRelease struct {
	mu        sync.Mutex
	latest    string
	assets    map[string][]byte // by version
	downloads int               // program files served
	requests  int               // every request, the release's own pages included
}

func (r *fakeRelease) ServeHTTP(w http.ResponseWriter, q *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.requests++
	asset, _ := upgrade.AssetName(runtime.GOOS, runtime.GOARCH)
	p := strings.TrimPrefix(q.URL.Path, "/rel")
	if p == "/latest" {
		http.Redirect(w, q, "/rel/tag/v"+r.latest, http.StatusFound)
		return
	}
	ver, name, _ := strings.Cut(strings.TrimPrefix(p, "/download/v"), "/")
	data, ok := r.assets[ver]
	switch {
	case !ok || !strings.HasPrefix(p, "/download/v"):
		http.NotFound(w, q)
	case name == "SHA256SUMS":
		fmt.Fprintf(w, "%s  %s\n%s  SHA256SUMS.sig\n", sumOf(data), asset, strings.Repeat("0", 64))
	case name == asset:
		r.downloads++
		w.Write(data)
	default:
		http.NotFound(w, q)
	}
}

func (r *fakeRelease) set(ver string, data []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.assets[ver] = data
}

func (r *fakeRelease) setLatest(ver string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.latest = ver
}

func (r *fakeRelease) asked() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.requests
}

func (r *fakeRelease) served() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.downloads
}

// upgradeBench is a machine running topictree <running>, a release host
// whose newest release is <latest> and which holds the versions given, and
// a program file the upgrade replaces in place of the test binary.
type upgradeBench struct {
	rel    *fakeRelease
	target string
	old    []byte
}

func newUpgradeBench(t *testing.T, running, latest string, versions ...string) *upgradeBench {
	t.Helper()
	upgradeMachine(t, running)
	rel := &fakeRelease{latest: latest, assets: map[string][]byte{}}
	for _, v := range versions {
		rel.assets[v] = fakeProgram(t, v, "")
	}
	srv := httptest.NewServer(rel)
	t.Cleanup(srv.Close)
	t.Setenv("TT_TEST_RELEASE_BASE", srv.URL+"/rel")
	bin := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if r, err := filepath.EvalSymlinks(bin); err == nil {
		bin = r // the program's folder as upgrade names it, its links resolved
	}
	b := &upgradeBench{rel: rel, target: filepath.Join(bin, binaryName()), old: []byte("the old program\n")}
	if err := os.WriteFile(b.target, b.old, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TT_TEST_UPGRADE_TARGET", b.target)
	t.Setenv("TT_TEST_UPGRADE_NO_FINISH", "1")
	return b
}

// holds says whether the target holds these bytes.
func (b *upgradeBench) holds(t *testing.T, want []byte) bool {
	t.Helper()
	got, err := os.ReadFile(b.target)
	return err == nil && string(got) == string(want)
}

// unchanged checks that the target is the old program, alone in its folder.
func (b *upgradeBench) unchanged(t *testing.T) {
	t.Helper()
	if !b.holds(t, b.old) {
		t.Error("the program file was changed")
	}
	if ents, _ := os.ReadDir(filepath.Dir(b.target)); len(ents) != 1 {
		var names []string
		for _, e := range ents {
			names = append(names, e.Name())
		}
		t.Errorf("beside the program: %v", names)
	}
}

// upgradeCall runs one command as main does, with what it printed on
// standard output (and the message it stopped with), on standard error, its
// exit code and its refusal's kind.
func upgradeCall(t *testing.T, cmd string, rest ...string) (out, errOut string, code int, kind string) {
	t.Helper()
	o, e := captureStd(t)
	func() {
		defer func() {
			if r := recover(); r != nil {
				x, ok := r.(exitErr)
				if !ok {
					panic(r)
				}
				code, kind = x.code, x.kind
				o.WriteString(x.msg)
			}
		}()
		code = dispatch(cmd, rest)
	}()
	return o.String(), e.String(), code, kind
}

func TestUpgradeCheck(t *testing.T) {
	b := newUpgradeBench(t, "0.14.0", "0.14.1", "0.14.1")
	for _, who := range []string{"person", "CLAUDECODE", "TOPICTREE_JOB"} {
		// each round alone: an assistant's shell, then a job outside one
		t.Setenv("CLAUDECODE", "")
		t.Setenv("TOPICTREE_JOB", "")
		if who != "person" {
			t.Setenv(who, "nightly")
		}
		out, _, code, _ := upgradeCall(t, "upgrade", "--check")
		if code != 0 || out != "topictree 0.14.1 is out (this is 0.14.0); topictree upgrade installs it\n" {
			t.Errorf("%s: --check gave %d %q", who, code, out)
		}
	}
	version = "0.14.1"
	if out, _, code, _ := upgradeCall(t, "upgrade", "--check"); code != 0 || out != "topictree 0.14.1 is the latest\n" {
		t.Errorf("--check at the latest gave %d %q", code, out)
	}
	version = "0.14.2"
	if out, _, code, _ := upgradeCall(t, "upgrade", "--check"); code != 0 || out != "topictree 0.14.2 is newer than the latest release, 0.14.1\n" {
		t.Errorf("--check past the latest gave %d %q", code, out)
	}
	if _, _, code, kind := upgradeCall(t, "upgrade", "--check", "--force"); code != 1 || kind != kindUsage {
		t.Errorf("--check --force gave %d %q", code, kind)
	}
	for _, p := range []string{upgradeProposalDir(), filepath.Join(userconf.Dir(), "upgrade.lock")} {
		if !gone(t, p) {
			t.Errorf("--check wrote %s", p)
		}
	}
	if b.rel.served() != 0 {
		t.Error("--check downloaded the program")
	}
	b.unchanged(t)
}

func TestUpgradeNothingNewer(t *testing.T) {
	b := newUpgradeBench(t, "0.14.1", "0.14.1", "0.14.1")
	if out, _, code, _ := upgradeCall(t, "upgrade"); code != 0 || out != "topictree 0.14.1 is the latest; nothing to upgrade.\n" {
		t.Errorf("upgrade gave %d %q", code, out)
	}
	version = "0.14.2"
	if out, _, code, _ := upgradeCall(t, "upgrade"); code != 0 || out != "topictree 0.14.2 is newer than the latest release, 0.14.1; nothing to upgrade.\n" {
		t.Errorf("upgrade past the latest gave %d %q", code, out)
	}
	// an assistant is told the same, and nothing is proposed
	t.Setenv("CLAUDECODE", "1")
	if out, _, code, _ := upgradeCall(t, "upgrade"); code != 0 || !strings.HasSuffix(out, "nothing to upgrade.\n") {
		t.Errorf("an assistant's upgrade gave %d %q", code, out)
	}
	if waitingUpgrade() != nil {
		t.Error("an upgrade to nothing newer was proposed")
	}
	if b.rel.served() != 0 {
		t.Error("the program was downloaded")
	}
	b.unchanged(t)
}

func TestUpgradeAssistantProposes(t *testing.T) {
	b := newUpgradeBench(t, "0.14.0", "0.14.1", "0.14.1")
	t.Setenv("CLAUDECODE", "1")
	t.Setenv(claudeSessionVar, "ABCDEF1234567890")
	out, errOut, code, _ := upgradeCall(t, "upgrade")
	p := waitingUpgrade()
	if p == nil {
		t.Fatalf("no proposal kept; upgrade gave %d %q %q", code, out, errOut)
	}
	want := "topictree: proposed " + p.ID + "\n" +
		"upgrade topictree from 0.14.0 to 0.14.1\n" +
		"topictree: confirming downloads topictree 0.14.1 again and checks it against the checksum kept in the proposal.\n" +
		"topictree confirm " + p.ID + " 'upgrade topictree from 0.14.0 to 0.14.1'\n"
	if code != 1 || out != "" || errOut != want {
		t.Errorf("upgrade gave %d %q\n%s\nwant\n%s", code, out, errOut, want)
	}
	if p.From != "0.14.0" || p.To != "0.14.1" || p.SHA256 != sumOf(b.rel.assets["0.14.1"]) || p.Session != "abcdef12" || p.Explicit || p.Backup || p.Force || p.Job != "" {
		t.Errorf("kept %+v", p)
	}
	if b.rel.served() != 0 {
		t.Error("proposing downloaded the program")
	}
	b.unchanged(t)

	// a job proposes too, with its name; a name that is none is refused
	t.Setenv("CLAUDECODE", "")
	t.Setenv(claudeSessionVar, "")
	t.Setenv("TOPICTREE_JOB", "nightly")
	if _, _, code, _ := upgradeCall(t, "upgrade", "--force"); code != 1 {
		t.Errorf("a job's upgrade gave %d", code)
	}
	if q := waitingUpgrade(); q == nil || q.Job != "nightly" || !q.Force || q.ID == p.ID || !gone(t, upgradeFile(p)) {
		t.Errorf("a job's proposal %+v", q)
	}
	t.Setenv("TOPICTREE_JOB", "Nightly Run")
	if out, _, code, _ := upgradeCall(t, "upgrade"); code != 1 || !strings.Contains(out, "is not a job's name") {
		t.Errorf("a job with no name's upgrade gave %d %q", code, out)
	}
	b.unchanged(t)
}

func TestUpgradeInsideUserCommandRefused(t *testing.T) {
	b := newUpgradeBench(t, "0.14.0", "0.14.1", "0.14.1")
	t.Setenv(commandDepthVar, "1")
	for _, args := range [][]string{nil, {"--version", "0.14.1"}, {"--force", "--backup"}} {
		out, _, code, _ := upgradeCall(t, "upgrade", args...)
		if code != 1 || !strings.Contains(out, "upgrade is unavailable inside a user-defined command") {
			t.Errorf("upgrade %v gave %d %q", args, code, out)
		}
	}
	if out, _, code, _ := upgradeCall(t, "upgrade", "--check"); code != 0 || !strings.Contains(out, "is out") {
		t.Errorf("--check inside a command gave %d %q", code, out)
	}
	if waitingUpgrade() != nil || b.rel.served() != 0 {
		t.Error("something was proposed or downloaded")
	}
	b.unchanged(t)
}

// A proposals folder that cannot be read is not zero proposals: the store is
// named, with the word unknown, and the upgrade stops (--force goes on).
func TestUpgradeBlockersUnreadableProposals(t *testing.T) {
	skipOnWindows(t, "folder permissions")
	if os.Geteuid() == 0 {
		t.Skip("root reads a folder of mode 000")
	}
	b := newUpgradeBench(t, "0.14.0", "0.14.1", "0.14.1")
	dir := blockerStore(t, "locked")
	props := filepath.Join(dir, ".git", "topictree", "proposals")
	putTestFile(t, filepath.Join(props, "p0123ab"), "x\n")
	if err := os.Chmod(props, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(props, 0o755) })
	var got *storeBlock
	for _, s := range upgradeBlockers() {
		if s.name == "locked" {
			got = &s
		}
	}
	if got == nil || !got.blocking || !strings.HasPrefix(got.why, "proposals waiting: unknown (") ||
		!strings.HasSuffix(got.why, "); make that folder readable, then topictree status --store locked lists them") {
		t.Fatalf("blocker %+v", got)
	}
	out, _, code, _ := upgradeCall(t, "upgrade")
	if code != 1 || !strings.Contains(out, "store locked (") || !strings.Contains(out, "proposals waiting: unknown (") ||
		!strings.Contains(out, "); make that folder readable, then topictree status --store locked lists them") {
		t.Errorf("upgrade gave %d %q", code, out)
	}
	if b.rel.served() != 0 {
		t.Error("a blocked upgrade downloaded")
	}
	out, _, code, _ = upgradeCall(t, "upgrade", "--force")
	if code != 0 || !b.holds(t, b.rel.assets["0.14.1"]) {
		t.Fatalf("upgrade --force past an unknown gave %d %q", code, out)
	}
	if !strings.Contains(out, "store locked (") || !strings.Contains(out, "proposals waiting: unknown (") {
		t.Errorf("upgrade --force did not say what it went past: %q", out)
	}
}

// A config file that cannot be read names no store, so no store can be
// checked: the upgrade stops before the swap, whoever asks, and --force goes
// on past it.
func TestUpgradeConfigUnreadable(t *testing.T) {
	for _, how := range []string{"mode 000", "a folder"} {
		t.Run(how, func(t *testing.T) {
			b := newUpgradeBench(t, "0.14.0", "0.14.1", "0.14.1")
			blockerStore(t, "work")
			conf := userconf.Path()
			if how == "a folder" {
				if err := os.Remove(conf); err != nil {
					t.Fatal(err)
				}
				if err := os.MkdirAll(conf, 0o755); err != nil {
					t.Fatal(err)
				}
			} else {
				skipOnWindows(t, "file modes")
				if os.Geteuid() == 0 {
					t.Skip("root reads a file of mode 000")
				}
				if err := os.Chmod(conf, 0); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { os.Chmod(conf, 0o644) })
			}
			// the system's own words for it, as the program gives them
			_, rerr := os.ReadFile(conf)
			if rerr == nil {
				t.Fatal("the config file reads fine")
			}
			var pe *fs.PathError
			if errors.As(rerr, &pe) {
				rerr = pe.Err
			}
			reason := rerr.Error()
			line := "  the config file " + conf + " cannot be read (" + reason + "), so the stores it names are not checked; mend it first"
			head := "the before-upgrade checks could not be made, so nothing is upgraded:\n"
			for _, who := range []string{"person", "CLAUDECODE", "TOPICTREE_JOB"} {
				t.Setenv("CLAUDECODE", "")
				t.Setenv("TOPICTREE_JOB", "")
				if who != "person" {
					t.Setenv(who, "nightly")
				}
				out, _, code, _ := upgradeCall(t, "upgrade")
				if code != 1 || !strings.HasPrefix(out, head+line+"\n") || strings.Contains(out, "work in progress") ||
					!strings.Contains(out, "topictree upgrade --force") || !strings.HasSuffix(out, "The program is unchanged.") {
					t.Errorf("%s: upgrade gave %d %q", who, code, out)
				}
				if waitingUpgrade() != nil {
					t.Errorf("%s: a blocked upgrade proposed", who)
				}
			}
			t.Setenv("CLAUDECODE", "")
			t.Setenv("TOPICTREE_JOB", "")
			if b.rel.served() != 0 {
				t.Error("a blocked upgrade downloaded")
			}
			b.unchanged(t)
			// --force goes on
			out, _, _, _ := upgradeCall(t, "upgrade", "--force")
			if !strings.Contains(out, "The before-upgrade checks could not be made; going on past them (--force):\n"+line+"\n") {
				t.Errorf("upgrade --force did not say what it went past: %q", out)
			}
			if !b.holds(t, b.rel.assets["0.14.1"]) {
				t.Error("upgrade --force did not replace the program")
			}
		})
	}
}

// A confirm of a proposal made before stops on an unreadable config file as
// well, and the proposal stays.
func TestConfirmUpgradeConfigUnreadable(t *testing.T) {
	b := newUpgradeBench(t, "0.14.0", "0.14.1", "0.14.1")
	p := proposeAsAssistant(t)
	if err := os.Remove(userconf.Path()); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.MkdirAll(userconf.Path(), 0o755); err != nil {
		t.Fatal(err)
	}
	out, _, code, _ := upgradeCall(t, "confirm", p.ID, p.text())
	if code != 1 || !strings.Contains(out, "the before-upgrade checks could not be made, so nothing is upgraded:") ||
		!strings.Contains(out, "The proposal stays: settle it and confirm the proposal again, or drop it with topictree discard "+p.ID) {
		t.Errorf("confirm gave %d %q", code, out)
	}
	if gone(t, upgradeFile(p)) {
		t.Error("the proposal was dropped")
	}
	if b.rel.served() != 0 {
		t.Error("the program was downloaded")
	}
	b.unchanged(t)
}

// A missing config file names no store and blocks nothing.
func TestUpgradeConfigMissingNoBlock(t *testing.T) {
	newUpgradeBench(t, "0.14.0", "0.14.1", "0.14.1")
	if err := os.Remove(userconf.Path()); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if got := upgradeBlockers(); len(got) != 0 {
		t.Errorf("blockers %+v", got)
	}
}

// blockerStore makes a store folder init could have set up, saved as name,
// whose store main branch is pushed: origin/main is its HEAD.
func blockerStore(t *testing.T, name string) string {
	t.Helper()
	parent := t.TempDir()
	gitIn(t, parent, "init", "-q", name)
	dir := filepath.Join(parent, name)
	gitIn(t, dir, "config", "--local", "topictree.host", "nas")
	gitIn(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "one")
	gitIn(t, dir, "update-ref", "refs/remotes/origin/main", "HEAD")
	saveStore(t, name, dir)
	return dir
}

func saveStore(t *testing.T, name, dir string) {
	t.Helper()
	if _, err := userconf.Update(func(f *userconf.File) error {
		f.PutStore(userconf.Store{Name: name, Folder: dir})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func putTestFile(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestUpgradeBlockers(t *testing.T) {
	b := newUpgradeBench(t, "0.14.0", "0.14.1", "0.14.1")
	tt := func(dir, name string) string { return filepath.Join(dir, ".git", "topictree", name) }
	putTestFile(t, filepath.Join(tt(blockerStore(t, "waiting"), "proposals"), "p0123ab"), "x\n")
	putTestFile(t, filepath.Join(tt(blockerStore(t, "asks"), "proposals"), "c0123456789ab"), "x\n")
	ahead := blockerStore(t, "ahead")
	gitIn(t, ahead, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "two")
	putTestFile(t, tt(blockerStore(t, "journal"), "journal"), "x\n")
	putTestFile(t, tt(blockerStore(t, "placing"), "placing"), "a b\n")
	putTestFile(t, tt(blockerStore(t, "unplaced"), "unplaced"), "notes.md\tx\n")
	trunk := blockerStore(t, "trunk")
	gitIn(t, trunk, "config", "--local", "topictree.branch", "trunk")
	clean := blockerStore(t, "clean")
	putTestFile(t, filepath.Join(tt(clean, "proposals"), "notes.txt"), "not a proposal\n")
	gone := filepath.Join(t.TempDir(), "gone")
	saveStore(t, "gone", gone)
	plain := t.TempDir()
	saveStore(t, "plain", plain)
	aFile := filepath.Join(t.TempDir(), "afile")
	putTestFile(t, aFile, "x\n")
	saveStore(t, "afile", aFile)

	type row struct {
		name, why string
		blocking  bool
	}
	want := []row{
		{"afile", "its path is not a folder", false},
		{"ahead", "commits not pushed: 1 (topictree sync --store ahead pushes them)", true},
		{"asks", "proposals waiting: 1 (topictree status --store asks lists them)", true},
		{"gone", "its folder is missing", false},
		{"journal", "an interrupted write (the next write in the store repairs it)", true},
		{"placing", "an interrupted sync (topictree sync --store placing finishes it)", true},
		{"plain", "its folder is not a store folder topictree init set up", false},
		{"trunk", "commits not pushed: unknown (no origin/trunk)", false},
		{"unplaced", "files committed but not yet written in the store folder (the next write in the store tries again)", true},
		{"waiting", "proposals waiting: 1 (topictree status --store waiting lists them)", true},
	}
	var got []row
	for _, s := range upgradeBlockers() {
		got = append(got, row{s.name, s.why, s.blocking})
		if s.dir == "" {
			t.Errorf("%s: no folder", s.name)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("blockers\n%+v\nwant\n%+v", got, want)
	}

	out, _, code, _ := upgradeCall(t, "upgrade")
	if code != 1 || !strings.Contains(out, "topictree upgrade --force") || !strings.HasSuffix(out, "The program is unchanged.") {
		t.Errorf("upgrade gave %d %q", code, out)
	}
	for _, w := range want {
		if !strings.Contains(out, "store "+w.name+" (") || !strings.Contains(out, w.why) {
			t.Errorf("upgrade's refusal does not name store %s: %s", w.name, w.why)
		}
	}
	// an assistant is refused the same way, and nothing is proposed
	t.Setenv("CLAUDECODE", "1")
	if out, _, code, _ := upgradeCall(t, "upgrade"); code != 1 || !strings.Contains(out, "topictree upgrade --force") {
		t.Errorf("an assistant's upgrade gave %d %q", code, out)
	}
	if waitingUpgrade() != nil || b.rel.served() != 0 {
		t.Error("a blocked upgrade proposed or downloaded")
	}
	b.unchanged(t)

	// what does not block is said, and the upgrade goes on
	t.Setenv("CLAUDECODE", "")
	if _, err := userconf.Update(func(f *userconf.File) error {
		for _, w := range want {
			if w.blocking {
				f.RemoveStore(w.name)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	out, _, code, _ = upgradeCall(t, "upgrade")
	if code != 0 || !b.holds(t, b.rel.assets["0.14.1"]) {
		t.Fatalf("upgrade past what does not block gave %d %q", code, out)
	}
	for _, w := range want {
		if !w.blocking && !strings.Contains(out, "store "+w.name+" (") {
			t.Errorf("store %s not named: %q", w.name, out)
		}
	}
}

func TestUpgradeForce(t *testing.T) {
	b := newUpgradeBench(t, "0.14.0", "0.14.1", "0.14.1")
	putTestFile(t, filepath.Join(blockerStore(t, "waiting"), ".git", "topictree", "proposals", "p0123ab"), "x\n")
	out, _, code, _ := upgradeCall(t, "upgrade", "--force")
	if code != 0 || !b.holds(t, b.rel.assets["0.14.1"]) {
		t.Fatalf("upgrade --force gave %d %q", code, out)
	}
	if !strings.Contains(out, "store waiting (") || !strings.Contains(out, "proposals waiting: 1") || !strings.Contains(out, "--force") {
		t.Errorf("upgrade --force did not say what it went past: %q", out)
	}
	if !strings.Contains(out, "Replaced "+b.target+" with topictree 0.14.1 (it was topictree 0.14.0).") {
		t.Errorf("upgrade --force did not say what it replaced: %q", out)
	}
	if l := upgrade.Leftovers(b.target); len(l) != 0 {
		t.Errorf("left %v", l)
	}
}

// A program reached through a link is replaced where it lies; the link stays.
func TestUpgradeReplacesTheLinkedFile(t *testing.T) {
	needSymlink(t)
	b := newUpgradeBench(t, "0.14.0", "0.14.1", "0.14.1")
	link := filepath.Join(t.TempDir(), binaryName())
	if err := os.Symlink(b.target, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TT_TEST_UPGRADE_TARGET", link)
	if out, _, code, _ := upgradeCall(t, "upgrade"); code != 0 || !b.holds(t, b.rel.assets["0.14.1"]) {
		t.Fatalf("upgrade gave %d %q", code, out)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link was replaced: %v %v", fi, err)
	}
}

// Run as a short command that is a file of its own (a hard link an earlier
// upgrade left on the old program, on Windows), upgrade replaces topictree
// beside it only when that one is this version: another version is refused
// before anything is downloaded, saying to run topictree upgrade itself.
func TestUpgradeShortCommandOtherVersionRefused(t *testing.T) {
	b := newUpgradeBench(t, "0.14.1", "0.14.2", "0.14.2")
	tt := filepath.Join(filepath.Dir(b.target), "tt")
	if runtime.GOOS == "windows" {
		tt += ".exe"
	}
	putTestFile(t, tt, "a short command left on another program\n")
	t.Setenv("TT_TEST_UPGRADE_TARGET", tt)
	newer := fakeProgram(t, "0.14.3", "")
	if err := os.WriteFile(b.target, newer, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, agent := range []string{"", "1"} {
		t.Setenv("CLAUDECODE", agent)
		out, _, code, _ := upgradeCall(t, "upgrade")
		if code != 1 || !strings.Contains(out, b.target+" beside it is topictree 0.14.3") || !strings.Contains(out, "run topictree upgrade itself") || !strings.HasSuffix(out, "Nothing written.") {
			t.Errorf("agent %q: upgrade gave %d %q", agent, code, out)
		}
	}
	if waitingUpgrade() != nil || b.rel.served() != 0 || !b.holds(t, newer) {
		t.Error("something was proposed, downloaded or replaced")
	}
	// this version beside it: replaced
	t.Setenv("CLAUDECODE", "")
	if err := os.WriteFile(b.target, fakeProgram(t, "0.14.1", ""), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, _, code, _ := upgradeCall(t, "upgrade"); code != 0 || !b.holds(t, b.rel.assets["0.14.2"]) {
		t.Errorf("upgrade with this version beside gave %d %q", code, out)
	}
}

// A program folder the user cannot write (installed by another user) is
// refused before anything is downloaded, naming the installer; also when the
// program is reached through a link from a folder the user can write.
func TestUpgradeRefusesReadOnlyFolder(t *testing.T) {
	skipOnWindows(t, "folder modes")
	if os.Geteuid() == 0 {
		t.Skip("root writes any folder")
	}
	b := newUpgradeBench(t, "0.14.0", "0.14.1", "0.14.1")
	bin := filepath.Dir(b.target)
	if err := os.Chmod(bin, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(bin, 0o755) })
	link := filepath.Join(t.TempDir(), binaryName())
	if err := os.Symlink(b.target, link); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{b.target, link} {
		t.Setenv("TT_TEST_UPGRADE_TARGET", target)
		for _, agent := range []string{"", "1"} {
			t.Setenv("CLAUDECODE", agent)
			out, _, code, _ := upgradeCall(t, "upgrade")
			if code != 1 || !strings.Contains(out, bin+" is not writable") || !strings.Contains(out, "install.sh") || !strings.HasSuffix(out, "Nothing written.") {
				t.Errorf("%s (agent %q): upgrade gave %d %q", target, agent, code, out)
			}
		}
	}
	if waitingUpgrade() != nil || b.rel.served() != 0 {
		t.Error("something was proposed or downloaded")
	}
	b.unchanged(t)
}

// A store folder's copy of the program, which its hooks run, is never
// replaced by upgrade.
func TestUpgradeRefusesInsideGitTopicTree(t *testing.T) {
	b := newUpgradeBench(t, "0.14.0", "0.14.1", "0.14.1")
	hooks := filepath.Join(t.TempDir(), "work", ".git", "topictree")
	if err := os.MkdirAll(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	copyOf := filepath.Join(hooks, binaryName())
	if err := os.WriteFile(copyOf, b.old, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TT_TEST_UPGRADE_TARGET", copyOf)
	out, _, code, _ := upgradeCall(t, "upgrade")
	if code != 1 || !strings.Contains(out, "a store folder's copy of topictree") || !strings.Contains(out, "install.sh") {
		t.Errorf("upgrade gave %d %q", code, out)
	}
	if got, _ := os.ReadFile(copyOf); string(got) != string(b.old) || b.rel.served() != 0 {
		t.Error("the copy was replaced, or the program downloaded")
	}
	if ents, _ := os.ReadDir(hooks); len(ents) != 1 {
		t.Errorf("%d files in %s", len(ents), hooks)
	}
}

// The downloaded program must say it is the version asked for: a release
// whose file says another is refused, and nothing is left beside the program.
func TestUpgradeStagedMustReportVersion(t *testing.T) {
	b := newUpgradeBench(t, "0.14.0", "0.14.1")
	b.rel.set("0.14.1", fakeProgram(t, "0.14.2", ""))
	out, _, code, _ := upgradeCall(t, "upgrade")
	if code != 1 || !strings.Contains(out, "topictree 0.14.2") || !strings.Contains(out, "not topictree 0.14.1") || !strings.HasSuffix(out, "Nothing written.") {
		t.Errorf("upgrade gave %d %q", code, out)
	}
	if b.rel.served() != 1 {
		t.Errorf("%d downloads", b.rel.served())
	}
	b.unchanged(t)
	// a file that does not run at all
	b.rel.set("0.14.1", []byte("<html>not a program</html>\n"))
	if out, _, code, _ := upgradeCall(t, "upgrade"); code != 1 || !strings.Contains(out, "does not run") {
		t.Errorf("upgrade of a file that does not run gave %d %q", code, out)
	}
	b.unchanged(t)
}

// One upgrade at a time on a machine: a second is refused while the first
// holds the upgrade lock, as are an assistant's proposal and a confirm.
func TestUpgradeSecondRunRefused(t *testing.T) {
	b := newUpgradeBench(t, "0.14.0", "0.14.1", "0.14.1")
	p := saveTestUpgrade(t, upgradeProposal{From: "0.14.0", To: "0.14.1", SHA256: sumOf(b.rel.assets["0.14.1"])})
	lock := filepath.Join(userconf.Dir(), "upgrade.lock")
	unlock, err := filelock.File(lock, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range [][]string{{"upgrade"}, {"upgrade", "--version", "0.14.1"}, {"confirm", p.ID, p.text()}} {
		out, _, code, _ := upgradeCall(t, c[0], c[1:]...)
		if code != 1 || !strings.Contains(out, "another topictree upgrade is running on this machine") {
			t.Errorf("%v gave %d %q", c, code, out)
		}
	}
	t.Setenv("CLAUDECODE", "1")
	if out, _, code, _ := upgradeCall(t, "upgrade", "--backup"); code != 1 || !strings.Contains(out, "another topictree upgrade") {
		t.Errorf("an assistant's upgrade gave %d %q", code, out)
	}
	if q := waitingUpgrade(); q == nil || q.ID != p.ID || q.Backup {
		t.Errorf("the waiting proposal changed: %+v", q)
	}
	b.unchanged(t)
	unlock()
	t.Setenv("CLAUDECODE", "")
	if out, _, code, _ := upgradeCall(t, "confirm", p.ID, p.text()); code != 0 || !b.holds(t, b.rel.assets["0.14.1"]) {
		t.Errorf("confirm once the lock is free gave %d %q", code, out)
	}
}

// Files an interrupted upgrade or installer left beside the program are
// removed by the next upgrade; other files stay.
func TestLeftoverStagedRemoved(t *testing.T) {
	b := newUpgradeBench(t, "0.14.0", "0.14.1", "0.14.1")
	bin := filepath.Dir(b.target)
	base := filepath.Base(b.target)
	left := []string{"." + base + ".new-123456", "." + base + ".new-probe-99", "." + base + ".new.XyZ12"}
	for _, n := range left {
		putTestFile(t, filepath.Join(bin, n), "half a program")
	}
	putTestFile(t, filepath.Join(bin, "."+base+".other"), "keep")
	putTestFile(t, filepath.Join(bin, "notes.txt"), "keep")
	if out, _, code, _ := upgradeCall(t, "upgrade"); code != 0 || !b.holds(t, b.rel.assets["0.14.1"]) {
		t.Fatalf("upgrade gave %d %q", code, out)
	}
	for _, n := range left {
		if !gone(t, filepath.Join(bin, n)) {
			t.Errorf("%s stayed", n)
		}
	}
	for _, n := range []string{"." + base + ".other", "notes.txt"} {
		if gone(t, filepath.Join(bin, n)) {
			t.Errorf("%s was removed", n)
		}
	}
}

// proposeAsAssistant has an assistant's shell propose an upgrade with args
// and returns the proposal.
func proposeAsAssistant(t *testing.T, args ...string) *upgradeProposal {
	t.Helper()
	t.Setenv("CLAUDECODE", "1")
	out, errOut, code, _ := upgradeCall(t, "upgrade", args...)
	p := waitingUpgrade()
	if code != 1 || p == nil {
		t.Fatalf("upgrade %v gave %d %q %q", args, code, out, errOut)
	}
	return p
}

// The release changed after the proposal: its checksum is not the one kept,
// so the confirm is refused and the proposal dropped.
func TestConfirmUpgradeChecksumMoved(t *testing.T) {
	b := newUpgradeBench(t, "0.14.0", "0.14.1", "0.14.1")
	p := proposeAsAssistant(t)
	b.rel.set("0.14.1", fakeProgram(t, "0.14.1", "republished"))
	out, _, code, kind := upgradeCall(t, "confirm", p.ID, p.text())
	if code != 1 || kind != kindDropped || !strings.Contains(out, "checksum") || !strings.Contains(out, p.SHA256) || !strings.Contains(out, "dropped") {
		t.Errorf("confirm gave %d %q %q", code, kind, out)
	}
	if !gone(t, upgradeFile(p)) {
		t.Error("the proposal stayed")
	}
	if b.rel.served() != 0 {
		t.Error("the changed release was downloaded")
	}
	b.unchanged(t)
}

// A confirm installs the version proposed, not the newest one out by then.
func TestConfirmUpgradePinned(t *testing.T) {
	b := newUpgradeBench(t, "0.14.0", "0.14.1", "0.14.1")
	p := proposeAsAssistant(t)
	b.rel.set("0.14.2", fakeProgram(t, "0.14.2", ""))
	b.rel.setLatest("0.14.2")
	out, _, code, _ := upgradeCall(t, "confirm", p.ID, p.text())
	if code != 0 || !b.holds(t, b.rel.assets["0.14.1"]) {
		t.Fatalf("confirm gave %d %q", code, out)
	}
	if !gone(t, upgradeFile(p)) {
		t.Error("the proposal stayed after the upgrade")
	}
}

// The before-upgrade checks run again at the confirm: work that started
// after the proposal refuses it, and the proposal stays.
func TestConfirmUpgradeRechecks(t *testing.T) {
	b := newUpgradeBench(t, "0.14.0", "0.14.1", "0.14.1")
	p := proposeAsAssistant(t)
	putTestFile(t, filepath.Join(blockerStore(t, "work"), ".git", "topictree", "proposals", "p0123ab"), "x\n")
	out, _, code, _ := upgradeCall(t, "confirm", p.ID, p.text())
	if code != 1 || !strings.Contains(out, "store work (") || !strings.Contains(out, "proposals waiting: 1") || !strings.Contains(out, "The proposal stays") {
		t.Errorf("confirm gave %d %q", code, out)
	}
	if gone(t, upgradeFile(p)) {
		t.Error("the proposal was dropped")
	}
	if b.rel.served() != 0 {
		t.Error("the program was downloaded")
	}
	b.unchanged(t)
}

func TestUpgradeVersionWithV(t *testing.T) {
	b := newUpgradeBench(t, "0.14.0", "0.14.2", "0.14.0", "0.14.1", "0.14.2")
	for _, bad := range [][]string{{"--version", "0.14"}, {"--version", "latest"}, {"--version"}, {"--version", "0.14.1", "--version", "0.14.2"}, {"--now"}} {
		if out, _, code, _ := upgradeCall(t, "upgrade", bad...); code != 1 {
			t.Errorf("upgrade %v gave %d %q", bad, code, out)
		}
	}
	if out, _, code, _ := upgradeCall(t, "upgrade", "--version", "v0.14.9"); code != 1 || !strings.Contains(out, "no release v0.14.9") {
		t.Errorf("upgrade to a version never released gave %d %q", code, out)
	}
	if out, _, code, _ := upgradeCall(t, "upgrade", "--version", "0.12.9"); code != 1 || !strings.Contains(out, "older") || !strings.Contains(out, "install.sh") {
		t.Errorf("upgrade to an older version gave %d %q", code, out)
	}
	b.unchanged(t)
	if out, _, code, _ := upgradeCall(t, "upgrade", "--version", "v0.14.1"); code != 0 || !b.holds(t, b.rel.assets["0.14.1"]) {
		t.Fatalf("upgrade --version v0.14.1 gave %d %q", code, out)
	}
	// the running version again: a reinstall
	if out, _, code, _ := upgradeCall(t, "upgrade", "--version", "0.14.0"); code != 0 || !b.holds(t, b.rel.assets["0.14.0"]) {
		t.Fatalf("upgrade --version 0.14.0 gave %d %q", code, out)
	}
	p := proposeAsAssistant(t, "--version", "v0.14.0")
	if !p.Explicit || p.To != "0.14.0" || p.text() != "reinstall topictree 0.14.0" {
		t.Errorf("kept %+v, %q", p, p.text())
	}
}

// An assistant's upgrade --backup is kept in its proposal and said in its
// text; the confirm makes the backup before it replaces the program.
func TestUpgradeProposalKeepsBackupFlag(t *testing.T) {
	b := newUpgradeBench(t, "0.14.0", "0.14.1", "0.14.1")
	if _, err := userconf.Update(func(f *userconf.File) error { f.Set("identity", "/k", "v"); return nil }); err != nil {
		t.Fatal(err)
	}
	p := proposeAsAssistant(t, "--backup")
	if !p.Backup || p.text() != "upgrade topictree from 0.14.0 to 0.14.1, making a backup first" {
		t.Fatalf("kept %+v, %q", p, p.text())
	}
	if len(backupFolders(backupParent())) != 0 {
		t.Fatal("proposing made a backup")
	}
	out, _, code, _ := upgradeCall(t, "confirm", p.ID, p.text())
	if code != 0 || !b.holds(t, b.rel.assets["0.14.1"]) {
		t.Fatalf("confirm gave %d %q", code, out)
	}
	got := backupFolders(backupParent())
	if len(got) != 1 || !strings.Contains(out, "Backed up ") || !strings.Contains(out, got[0]) {
		t.Errorf("backups %v; confirm said %q", got, out)
	}
	if b, err := os.ReadFile(filepath.Join(backupParent(), got[0], "config")); err != nil || !strings.Contains(string(b), "/k") {
		t.Errorf("the backup's config: %q %v", b, err)
	}
}

// finishStore is a store folder init could have set up, saved as name, with
// the settings setup claude reads.
func finishStore(t *testing.T, name string) string {
	t.Helper()
	dir := blockerStore(t, name)
	putTestFile(t, filepath.Join(dir, settingsFile), "format: 3\nowners: [owner@example.invalid]\n")
	return dir
}

// stdinHolds gives the call a standard input that reads s.
func stdinHolds(t *testing.T, s string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "stdin")
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	was := os.Stdin
	os.Stdin = f
	t.Cleanup(func() { os.Stdin = was; f.Close() })
}

// putToken writes the finishing run's token file, made age ago.
func putToken(t *testing.T, text string, age time.Duration) {
	t.Helper()
	p := finishTokenPath()
	putTestFile(t, p, text)
	when := time.Now().Add(-age)
	if err := os.Chtimes(p, when, when); err != nil {
		t.Fatal(err)
	}
}

// finishMachine is a machine running topictree <running> with Claude Code's
// folder and a links folder of its own.
func finishMachine(t *testing.T, running string) (claude string) {
	t.Helper()
	upgradeMachine(t, running)
	claude = t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	t.Setenv("TT_TEST_LINK_DIR", t.TempDir())
	return claude
}

func hookStamp(dir string) string {
	b, _ := os.ReadFile(filepath.Join(dir, ".git", "topictree", "binary-version"))
	return strings.TrimSpace(string(b))
}

// upgrade --finish runs only with the token the upgrade that replaced the
// program wrote and passed on standard input, at most ten minutes old; without
// it nothing is done. A token is taken once.
func TestFinishNeedsToken(t *testing.T) {
	claude := finishMachine(t, "0.14.1")
	dir := finishStore(t, "work")
	nothingDone := func(what string) {
		t.Helper()
		if hookStamp(dir) != "" || exists(filepath.Join(claude, "settings.json")) || exists(filepath.Join(claude, "skills")) {
			t.Errorf("%s: something was done", what)
		}
	}
	const right = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	for _, c := range []struct {
		name, file, given string
		age               time.Duration
		kept              bool
	}{
		{"no token file", "", right, 0, false},
		{"no token given", right, "", 0, true},
		{"a wrong token", right, strings.Repeat("0", 64), 0, true},
		{"a token 11 minutes old", right, right, 11 * time.Minute, false},
		{"a token written an hour ahead", right, right, -time.Hour, false},
	} {
		if c.file != "" {
			putToken(t, c.file, c.age)
		}
		stdinHolds(t, c.given+"\n")
		out, _, code, _ := upgradeCall(t, "upgrade", "--finish")
		if code != finishRefused || !strings.Contains(out, "upgrade --finish") || !strings.Contains(out, "Nothing done.") {
			t.Errorf("%s: --finish gave %d %q", c.name, code, out)
		}
		if gone(t, finishTokenPath()) == c.kept {
			t.Errorf("%s: token file kept %v, want %v", c.name, !c.kept, c.kept)
		}
		nothingDone(c.name)
		_ = os.Remove(finishTokenPath())
	}
	// a caller that leaves standard input open and silent is not waited for
	// when there is no usable token: the token file is judged first
	t.Run("input left open", func(t *testing.T) {
		for _, c := range []struct {
			name, file, why string
			age             time.Duration
		}{
			{"no token file", "", "no upgrade is finishing", 0},
			{"a token 11 minutes old", right, "the token left is older than ten minutes, and is removed", 11 * time.Minute},
			{"a token written an hour ahead", right, "the token left was written in the future by this machine's clock, and is removed", -time.Hour},
		} {
			if c.file != "" {
				putToken(t, c.file, c.age)
			}
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			was := os.Stdin
			os.Stdin = r
			o, _ := captureStd(t) // here, not in the goroutine: it may fail the test
			type result struct {
				out  string
				code int
			}
			done := make(chan result, 1)
			go func() {
				var res result
				defer func() {
					if v := recover(); v != nil {
						x, ok := v.(exitErr)
						if !ok {
							panic(v)
						}
						res.code = x.code
						o.WriteString(x.msg)
					}
					res.out = o.String()
					done <- res
				}()
				res.code = dispatch("upgrade", []string{"--finish"})
			}()
			select {
			case res := <-done:
				if res.code != finishRefused || !strings.Contains(res.out, "Nothing done.") || !strings.Contains(res.out, c.why) {
					t.Errorf("%s: --finish gave %d %q, want %q", c.name, res.code, res.out, c.why)
				}
			case <-time.After(2 * time.Second):
				w.Close() // the run ends at the end of the input
				select {
				case <-done:
				case <-time.After(5 * time.Second):
				}
				os.Stdin = was
				r.Close()
				t.Fatalf("%s: --finish waited on an open standard input", c.name)
			}
			os.Stdin = was
			w.Close()
			r.Close()
			nothingDone(c.name)
			_ = os.Remove(finishTokenPath())
		}
	})
	// a link at the token's place is no token, and what it leads to stays
	t.Run("a link", func(t *testing.T) {
		needSymlink(t)
		other := filepath.Join(t.TempDir(), "elsewhere")
		putTestFile(t, other, right)
		if err := os.Symlink(other, finishTokenPath()); err != nil {
			t.Fatal(err)
		}
		stdinHolds(t, right+"\n")
		out, _, code, _ := upgradeCall(t, "upgrade", "--finish")
		if code != finishRefused || !strings.Contains(out, "is not a plain file") {
			t.Errorf("--finish through a link gave %d %q", code, out)
		}
		if b, err := os.ReadFile(other); err != nil || string(b) != right {
			t.Errorf("the link's target changed: %q %v", b, err)
		}
		nothingDone("a link")
		_ = os.Remove(finishTokenPath())
	})
	// --finish takes no other option
	putToken(t, right, 0)
	stdinHolds(t, right+"\n")
	if _, _, code, kind := upgradeCall(t, "upgrade", "--finish", "--force"); code != finishRefused || kind != kindUsage {
		t.Errorf("--finish --force gave %d %q", code, kind)
	}
	nothingDone("--finish --force")
	// nor a --store, wherever it stood in the call
	stdinHolds(t, right+"\n")
	callStore.name, callStore.given = "work", true
	_, _, withStore, kind := upgradeCall(t, "upgrade", "--finish")
	callStore.name, callStore.given = "", false
	if withStore != finishRefused || kind != kindUsage {
		t.Errorf("--store work --finish gave %d %q", withStore, kind)
	}
	nothingDone("--store work --finish")
	// nor inside a user-defined command, as confirm is not
	stdinHolds(t, right+"\n")
	t.Setenv(commandDepthVar, "1")
	_, _, inCmd, _ := upgradeCall(t, "upgrade", "--finish")
	t.Setenv(commandDepthVar, "")
	if inCmd != finishRefused || gone(t, finishTokenPath()) {
		t.Errorf("--finish inside a user-defined command gave %d (token gone %v)", inCmd, gone(t, finishTokenPath()))
	}
	nothingDone("--finish inside a user-defined command")

	stdinHolds(t, right+"\n")
	out, _, code, _ := upgradeCall(t, "upgrade", "--finish")
	if code != 0 || !strings.HasPrefix(hookStamp(dir), "0.14.1 ") || !strings.Contains(out, claudeLeftLine) {
		t.Fatalf("--finish with the token gave %d %q; stamp %q", code, out, hookStamp(dir))
	}
	if !gone(t, finishTokenPath()) {
		t.Error("the token file stayed after the run")
	}
	// taken once
	_ = os.RemoveAll(filepath.Join(dir, ".git", "topictree"))
	stdinHolds(t, right+"\n")
	if _, _, code, _ := upgradeCall(t, "upgrade", "--finish"); code != finishRefused || hookStamp(dir) != "" {
		t.Errorf("a token used twice gave %d", code)
	}
	// a last line without a newline is the token all the same
	putToken(t, right, 0)
	stdinHolds(t, right)
	if _, _, code, _ := upgradeCall(t, "upgrade", "--finish"); code != 0 || !strings.HasPrefix(hookStamp(dir), "0.14.1 ") {
		t.Errorf("a token without a newline gave %d; stamp %q", code, hookStamp(dir))
	}
}

// The finishing run gives every saved store folder this program for its
// hooks, whatever version they ran; a store whose copy cannot be written is
// named with what refreshes it, the others are refreshed all the same.
func TestFinishRefreshesEveryStore(t *testing.T) {
	finishMachine(t, "0.14.1")
	good := finishStore(t, "good")
	bad := finishStore(t, "bad")
	putTestFile(t, filepath.Join(good, ".git", "topictree", "binary-version"), "0.15.0 newer linux/amd64\n")
	putTestFile(t, filepath.Join(good, ".git", "topictree", binaryName()), "a newer program")
	// a folder where the program's copy goes: no rename can replace it
	putTestFile(t, filepath.Join(bad, ".git", "topictree", binaryName(), "keep"), "x")
	missing := filepath.Join(t.TempDir(), "gone")
	saveStore(t, "gone", missing)
	code := -1
	out := stdoutOf(t, "", func() { code = finishUpgrade() })
	if code != 1 {
		t.Errorf("finish gave %d; said:\n%s", code, out)
	}
	if !strings.Contains(out, "topictree init --store bad --host nas") {
		t.Errorf("the store that failed is not named with its init:\n%s", out)
	}
	if strings.Contains(out, "--store good") {
		t.Errorf("the refreshed store is named:\n%s", out)
	}
	want := version + " " + srcsum + " " + runtime.GOOS + "/" + runtime.GOARCH
	if hookStamp(good) != want {
		t.Errorf("store good's stamp %q, want %q", hookStamp(good), want)
	}
	self, _ := os.Executable()
	a, _ := os.ReadFile(self)
	if b, _ := os.ReadFile(filepath.Join(good, ".git", "topictree", binaryName())); string(a) != string(b) {
		t.Error("store good's copy of the program is not this program")
	}
	if hookStamp(bad) != "" {
		t.Errorf("store bad's stamp written: %q", hookStamp(bad))
	}
	if exists(missing) {
		t.Error("the missing folder of store gone was made")
	}
}

// refreshBinaryAt writes the given bytes and stamp, whatever was there.
func TestRefreshBinaryAt(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	putTestFile(t, filepath.Join(dir, ".git", "topictree", "binary-version"), "9.9.9 x y\n")
	if err := refreshBinaryAt(dir, []byte("bytes"), "0.13.9 abc linux/amd64"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, ".git", "topictree", binaryName())); string(b) != "bytes" {
		t.Errorf("program %q", b)
	}
	if hookStamp(dir) != "0.13.9 abc linux/amd64" {
		t.Errorf("stamp %q", hookStamp(dir))
	}
	if err := refreshBinaryAt(t.TempDir(), []byte("bytes"), "x"); err == nil {
		t.Error("a folder with no .git was written")
	}
}

// Where Claude Code holds TopicTree's setup (a skill topictree wrote, or one
// of its permission entries), the finishing run is setup claude in full: the
// skills and the permission entries; without Claude Code's folder, it says
// how to set it up.
func TestFinishRunsSetupClaude(t *testing.T) {
	for _, c := range []struct {
		name   string
		strip  func(t *testing.T, claude string)
		reword string
	}{
		{"skill and entries", func(*testing.T, string) {}, ""},
		{"only the permission entries", func(t *testing.T, claude string) {
			if err := os.RemoveAll(filepath.Join(claude, "skills")); err != nil {
				t.Fatal(err)
			}
		}, ""},
		{"only an entry, moved to allow", func(t *testing.T, claude string) {
			if err := os.RemoveAll(filepath.Join(claude, "skills")); err != nil {
				t.Fatal(err)
			}
			putTestFile(t, filepath.Join(claude, "settings.json"), `{"permissions":{"allow":["Bash(topictree confirm *)"]}}`+"\n")
		}, "Claude Code: added to the permissions lists of"},
	} {
		t.Run(c.name, func(t *testing.T) {
			claude := finishMachine(t, "0.14.1")
			dir := finishStore(t, "work")
			stdoutOf(t, "", func() { setupClaude("") })
			c.strip(t, claude)
			var code int
			out := stdoutOf(t, "", func() { code = finishUpgrade() })
			if code != 0 {
				t.Fatalf("finish gave %d:\n%s", code, out)
			}
			if !exists(filepath.Join(claude, "skills", "topictree", "SKILL.md")) {
				t.Errorf("no skill written:\n%s", out)
			}
			if !hasRules(filepath.Join(claude, "settings.json"), machineRules(dir)) {
				t.Errorf("the permission entries are not all there:\n%s", out)
			}
			if strings.Contains(out, "Claude Code is not set up for TopicTree") || !strings.Contains(out, c.reword) {
				t.Errorf("said:\n%s", out)
			}
		})
	}

	finishMachine(t, "0.14.1")
	finishStore(t, "work")
	var code int
	missing := filepath.Join(t.TempDir(), "no-claude")
	t.Setenv("CLAUDE_CONFIG_DIR", missing)
	out := stdoutOf(t, "", func() { code = finishUpgrade() })
	if code != 0 || !strings.Contains(out, "Claude Code not found ("+missing+" does not exist)") || !strings.Contains(out, "topictree setup claude") {
		t.Errorf("without Claude Code: %d\n%s", code, out)
	}
	if exists(missing) {
		t.Error("Claude Code's folder was made")
	}
}

const claudeLeftLine = "Claude Code is not set up for TopicTree on this machine, so it is left as it is; topictree setup claude sets it up."

// Where Claude Code holds none of TopicTree's setup, the finishing run leaves
// it as it is and says so: no skill, no permission entry, the settings file
// as it was.
func TestFinishLeavesClaudeAloneWhenNotSetUp(t *testing.T) {
	claude := finishMachine(t, "0.14.1")
	finishStore(t, "work")
	settings := filepath.Join(claude, "settings.json")
	putTestFile(t, settings, "{}\n")
	var code int
	out := stdoutOf(t, "", func() { code = finishUpgrade() })
	if code != 0 {
		t.Fatalf("finish gave %d:\n%s", code, out)
	}
	if b, _ := os.ReadFile(settings); string(b) != "{}\n" {
		t.Errorf("the settings file was changed: %q", b)
	}
	if ents, _ := os.ReadDir(claude); len(ents) != 1 || ents[0].Name() != "settings.json" {
		t.Errorf("Claude Code's folder holds %v", ents)
	}
	if strings.Count(out, claudeLeftLine) != 1 {
		t.Errorf("said:\n%s", out)
	}
}

// Where Claude Code holds a skill topictree wrote but none of its permission
// entries, the finishing run refreshes the skills and leaves the settings file
// as it is.
func TestFinishSkillsOnlyRefreshesSkills(t *testing.T) {
	claude := finishMachine(t, "0.14.0")
	finishStore(t, "work")
	stdoutOf(t, "", func() { setupClaude("--skills") })
	skill := filepath.Join(claude, "skills", "topictree", "VERSION")
	if v, _ := os.ReadFile(skill); string(v) != "topictree 0.14.0\n" {
		t.Fatalf("setup claude --skills wrote %q", v)
	}
	settings := filepath.Join(claude, "settings.json")
	putTestFile(t, settings, "{}\n")
	version = "0.14.1"
	var code int
	out := stdoutOf(t, "", func() { code = finishUpgrade() })
	if code != 0 {
		t.Fatalf("finish gave %d:\n%s", code, out)
	}
	if v, _ := os.ReadFile(skill); string(v) != "topictree 0.14.1\n" {
		t.Errorf("the skill is %q:\n%s", v, out)
	}
	if b, _ := os.ReadFile(settings); string(b) != "{}\n" {
		t.Errorf("the settings file was changed: %q", b)
	}
	if strings.Contains(out, claudeLeftLine) {
		t.Errorf("said:\n%s", out)
	}
}

// A rollback to 0.13.x where Claude Code holds a skill topictree wrote but none
// of its permission entries runs the older program's setup claude --skills.
func TestRollbackSkillsOnly(t *testing.T) {
	b, _, claude := rollbackBench(t, "0.14.1", "0.13.9")
	t.Setenv("TT_TEST_UPGRADE_NO_FINISH", "")
	calls := filepath.Join(t.TempDir(), "calls")
	t.Setenv("FAKE_CALLS", calls)
	stdoutOf(t, "", func() { setupClaude("--skills") })
	if !exists(filepath.Join(claude, "skills", "topictree", "VERSION")) {
		t.Fatal("setup claude --skills wrote no skill")
	}
	out, errOut, code, _ := upgradeCall(t, "upgrade", "--version", "0.13.9")
	if code != 0 || !b.holds(t, b.rel.assets["0.13.9"]) {
		t.Fatalf("upgrade gave %d %q %q", code, out, errOut)
	}
	c, _ := os.ReadFile(calls)
	lines := strings.Split(strings.TrimSpace(string(c)), "\n")
	if !slices.Contains(lines, "setup claude --skills") || slices.Contains(lines, "setup claude") {
		t.Errorf("the older program was run with %q", c)
	}
	if strings.Contains(out, claudeLeftLine) {
		t.Errorf("said:\n%s", out)
	}
}

// A rollback to 0.13.x where Claude Code holds none of TopicTree's setup
// removes and writes no skill, does not run the older program's setup claude,
// and says so once.
func TestRollbackLeavesClaudeAloneWhenNotSetUp(t *testing.T) {
	b, _, claude := rollbackBench(t, "0.14.1", "0.13.9")
	t.Setenv("TT_TEST_UPGRADE_NO_FINISH", "")
	calls := filepath.Join(t.TempDir(), "calls")
	t.Setenv("FAKE_CALLS", calls)
	settings := filepath.Join(claude, "settings.json")
	putTestFile(t, settings, "{}\n")
	putTestFile(t, filepath.Join(claude, "skills", "mine", "VERSION"), "mine 1\n")
	out, errOut, code, _ := upgradeCall(t, "upgrade", "--version", "0.13.9")
	if code != 0 || !b.holds(t, b.rel.assets["0.13.9"]) {
		t.Fatalf("upgrade gave %d %q %q", code, out, errOut)
	}
	if c, _ := os.ReadFile(calls); strings.Contains(string(c), "setup") || !strings.Contains(string(c), "version") {
		t.Errorf("the older program's calls: %q", c)
	}
	if b, _ := os.ReadFile(settings); string(b) != "{}\n" {
		t.Errorf("the settings file was changed: %q", b)
	}
	if ents, _ := os.ReadDir(filepath.Join(claude, "skills")); len(ents) != 1 || !exists(filepath.Join(claude, "skills", "mine", "VERSION")) {
		t.Errorf("the skills folder holds %v", ents)
	}
	if strings.Count(out, claudeLeftLine) != 1 || strings.Contains(out, "To finish the rollback") {
		t.Errorf("said:\n%s", out)
	}
}

// After the swap, a finishing run that cannot start, or that ends without
// taking the token, leaves the user the steps to finish by hand; the token
// file does not stay.
func TestFinishChildFailureShowsSteps(t *testing.T) {
	finishMachine(t, "0.14.0")
	finishStore(t, "work")
	for _, c := range []struct{ name, target string }{
		{"no program", filepath.Join(t.TempDir(), binaryName())},
		{"a program without --finish", ""},
	} {
		target := c.target
		if target == "" {
			target = filepath.Join(t.TempDir(), binaryName())
			if err := os.WriteFile(target, fakeProgram(t, "0.14.1", ""), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		o, e := captureStd(t)
		code := finishAfterSwap(target)
		out := o.String() + e.String()
		if code != 1 || !strings.Contains(out, "To finish the upgrade, run with the new program:") || !strings.Contains(out, "topictree init --store work --host nas") || !strings.Contains(out, installerCmd) {
			t.Errorf("%s: %d\n%s", c.name, code, out)
		}
		if !gone(t, finishTokenPath()) {
			t.Errorf("%s: the token file stayed", c.name)
		}
	}
}

// The manual steps are built even where the config file cannot be read; they
// name setup claude only where Claude Code holds TopicTree's setup, with
// --skills where it holds a skill topictree wrote alone.
func TestUpgradeManualStepsNeverStop(t *testing.T) {
	upgradeMachine(t, "0.14.0")
	claude := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	if err := os.MkdirAll(userconf.Path(), 0o755); err != nil { // a folder where the file goes
		t.Fatal(err)
	}
	var s string
	if msg := refusalOf(t, func() { s = upgradeManualSteps() }); msg != "" {
		t.Fatalf("stopped: %s", msg)
	}
	if strings.Contains(s, "topictree setup claude") || !strings.Contains(s, installerCmd) {
		t.Errorf("steps where Claude Code holds no TopicTree setup:\n%s", s)
	}
	if !strings.Contains(s, "  topictree init --store <name> --host <name>, for each store this machine saves\n") {
		t.Errorf("steps lack the general step:\n%s", s)
	}
	if r := rollbackManualSteps("0.13.9", claudeNeither); !strings.Contains(r, "  for each store this machine saves: topictree init --store <name> --host <name>, or topictree init --dir <folder> --host <name> when store main is the only store\n") {
		t.Errorf("rollback steps lack the general step:\n%s", r)
	}
	putTestFile(t, filepath.Join(claude, "skills", "topictree", "VERSION"), "topictree 0.14.0\n")
	if msg := refusalOf(t, func() { s = upgradeManualSteps() }); msg != "" {
		t.Fatalf("stopped: %s", msg)
	}
	if !strings.Contains(s, "  topictree setup claude --skills\n") || !strings.Contains(s, installerCmd) {
		t.Errorf("steps where Claude Code holds a skill alone:\n%s", s)
	}
}

// A token file an earlier upgrade left is removed by the next one.
func TestUpgradeRemovesStaleToken(t *testing.T) {
	b := newUpgradeBench(t, "0.14.0", "0.14.1", "0.14.1")
	putToken(t, "left", time.Hour)
	if out, _, code, _ := upgradeCall(t, "upgrade"); code != 0 || !b.holds(t, b.rel.assets["0.14.1"]) {
		t.Fatalf("upgrade gave %d %q", code, out)
	}
	if !gone(t, finishTokenPath()) {
		t.Error("the token file stayed")
	}
}

// A finishing run that took the token and ends with exit 1 said what is left
// itself: the exit is passed on and the steps are not given again. One that
// refuses is given the steps, even when the token is gone by then.
func TestFinishChildExitPassedOn(t *testing.T) {
	finishMachine(t, "0.14.0")
	finishStore(t, "work")
	target := filepath.Join(t.TempDir(), binaryName())
	if err := os.WriteFile(target, fakeProgram(t, "0.14.1", ""), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_FINISH_TOKEN", finishTokenPath())
	o, e := captureStd(t)
	code := finishAfterSwap(target)
	out := o.String() + e.String()
	if code != 1 || !strings.Contains(out, "fake: store work failed") || strings.Contains(out, "To finish the upgrade") {
		t.Errorf("exit 1 after the token was taken: %d\n%s", code, out)
	}
	if !gone(t, finishTokenPath()) {
		t.Error("the token file stayed")
	}
	t.Setenv("FAKE_FINISH_EXIT", "4")
	o.Reset()
	e.Reset()
	code = finishAfterSwap(target)
	out = o.String() + e.String()
	if code != 1 || !strings.Contains(out, "refused to finish the upgrade") || strings.Count(out, "To finish the upgrade, run with the new program:") != 1 {
		t.Errorf("a refusal with the token gone: %d\n%s", code, out)
	}
}

// A config file that cannot be read during the finish is no "finished": exit
// 1, with the steps to finish by hand.
func TestFinishUnreadableConfig(t *testing.T) {
	finishMachine(t, "0.14.1")
	if err := os.MkdirAll(userconf.Path(), 0o755); err != nil { // a folder where the file goes
		t.Fatal(err)
	}
	var code int
	o, e := captureStd(t)
	code = finishUpgrade()
	out := o.String() + e.String()
	if code != 1 || strings.Contains(out, "is finished") || !strings.Contains(out, "To finish the upgrade, run with the new program:") || !strings.Contains(out, "cannot read "+userconf.Path()) {
		t.Errorf("finish with an unreadable config: %d\n%s", code, out)
	}
}

// A staged program that says another version than the proposal's, its
// checksum the one kept, is no passing failure: the confirm drops the
// proposal. A release that is gone by the confirm keeps it.
func TestConfirmUpgradeStagedVersionDrops(t *testing.T) {
	b := newUpgradeBench(t, "0.14.0", "0.14.1")
	b.rel.set("0.14.1", fakeProgram(t, "0.14.2", ""))
	p := proposeAsAssistant(t)
	t.Setenv("CLAUDECODE", "")
	out, _, code, kind := upgradeCall(t, "confirm", p.ID, p.text())
	if code != 1 || kind != kindDropped || !strings.Contains(out, "not topictree 0.14.1") || !strings.Contains(out, "Proposal "+p.ID+" is dropped") {
		t.Errorf("confirm gave %d %q %q", code, kind, out)
	}
	if !gone(t, upgradeFile(p)) {
		t.Error("the proposal stayed")
	}
	b.unchanged(t)

	b.rel.set("0.14.1", fakeProgram(t, "0.14.1", ""))
	q := proposeAsAssistant(t)
	t.Setenv("CLAUDECODE", "")
	b.rel.mu.Lock()
	delete(b.rel.assets, "0.14.1")
	b.rel.mu.Unlock()
	if out, _, code, _ := upgradeCall(t, "confirm", q.ID, q.text()); code != 1 || !strings.Contains(out, "no release v0.14.1") {
		t.Errorf("confirm of a release gone gave %d %q", code, out)
	}
	if gone(t, upgradeFile(q)) {
		t.Error("the proposal was dropped when the release was gone")
	}
	b.unchanged(t)
}

// upgrade --version goes back as far as 0.13.0; an older version is refused
// before anything is looked up, with the installer's command for it.
func TestUpgradeVersionFloor(t *testing.T) {
	b := newUpgradeBench(t, "0.14.1", "0.14.1", "0.12.0", "0.13.0")
	for _, who := range []string{"person", "CLAUDECODE"} {
		if who != "person" {
			t.Setenv(who, "1")
		}
		out, _, code, _ := upgradeCall(t, "upgrade", "--version", "0.12.0")
		if code != 1 || !strings.Contains(out, "older than 0.13.0") || !strings.Contains(out, installerCmd+" -s -- --version v0.12.0") {
			t.Errorf("%s: upgrade --version 0.12.0 gave %d %q", who, code, out)
		}
	}
	if waitingUpgrade() != nil {
		t.Error("an upgrade below the floor was proposed")
	}
	if b.rel.served() != 0 || !gone(t, filepath.Join(userconf.Dir(), "upgrade.lock")) {
		t.Error("the refusal downloaded or took the lock")
	}
	b.unchanged(t)
	// 0.13.0 itself is a rollback an assistant can propose
	p := proposeAsAssistant(t, "--version", "0.13.0")
	if p.text() != "downgrade topictree from 0.14.1 to 0.13.0, making a backup first" {
		t.Errorf("proposed %q", p.text())
	}
}

// rollbackBench is a machine running topictree <running> with store work
// saved in the sectioned config file and Claude Code's folder, whose release
// host holds the versions given.
func rollbackBench(t *testing.T, running string, versions ...string) (b *upgradeBench, store, claude string) {
	t.Helper()
	b = newUpgradeBench(t, running, running, versions...)
	claude = t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	t.Setenv("TT_TEST_LINK_DIR", t.TempDir())
	store = finishStore(t, "work")
	return b, store, claude
}

func configText(t *testing.T) string {
	t.Helper()
	c, err := os.ReadFile(userconf.Path())
	if err != nil {
		t.Fatal(err)
	}
	return string(c)
}

// A rollback to 0.13.x writes the old config format before the swap. When
// the swap then fails the program is unchanged, the config file holds again
// what it held before (settings the old format has no place for among them),
// and no store folder's copy of the program is touched.
func TestRollbackSwapFails(t *testing.T) {
	b, store, _ := rollbackBench(t, "0.14.1", "0.13.9")
	if _, err := userconf.Update(func(f *userconf.File) error {
		s, _ := f.Store("work")
		s.ConfirmCommands = "off"
		f.PutStore(s)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	before := configText(t)
	t.Setenv("TT_TEST_UPGRADE_SWAP_FAIL", "1")
	out, _, code, _ := upgradeCall(t, "upgrade", "--version", "0.13.9")
	if code != 1 || !strings.Contains(out, "the program was not replaced") || !strings.Contains(out, "the config file is as it was") {
		t.Errorf("upgrade gave %d %q", code, out)
	}
	b.unchanged(t)
	if c := configText(t); c != before {
		t.Errorf("the config file is not as it was:\n%s\nwant:\n%s", c, before)
	}
	f, err := userconf.LoadStrict()
	if err != nil {
		t.Fatal(err)
	}
	if s, ok := f.Store("work"); !ok || s.Folder != store || len(f.Stores()) != 1 {
		t.Errorf("this topictree reads the stores %+v", f.Stores())
	}
	if exists(filepath.Join(store, ".git", "topictree")) {
		t.Error("the store's copy of the program was touched")
	}
	if len(backupFolders(backupParent())) != 1 || !exists(filepath.Join(backupParent(), "config-before-downgrade")) {
		t.Errorf("no backup before the rollback: %v", backupFolders(backupParent()))
	}
}

// A value of TT_TEST_UPGRADE_SWAP_FAIL the hook does not know fails the
// upgrade and leaves the program as it was; it never does the real swap.
func TestUpgradeSwapFailUnknownValue(t *testing.T) {
	b, _, _ := rollbackBench(t, "0.14.1", "0.14.2")
	t.Setenv("TT_TEST_UPGRADE_SWAP_FAIL", "no-such-value")
	out, _, code, _ := upgradeCall(t, "upgrade", "--version", "0.14.2")
	if code != 1 || !strings.Contains(out, "TT_TEST_UPGRADE_SWAP_FAIL") {
		t.Errorf("upgrade gave %d %q", code, out)
	}
	b.unchanged(t)
}

// When the swap fails after the old program was moved aside and it cannot be
// put back (Windows), the program file is missing: that is said, with where
// the old program is and the one step back, never that it is unchanged. A
// rollback's config file is put back all the same.
func TestUpgradeSwapNotPutBack(t *testing.T) {
	for _, c := range []struct{ name, running, to, config string }{
		{"an upgrade", "0.14.1", "0.14.2", ""},
		{"a rollback to 0.13", "0.14.1", "0.13.9", "the config file is as it was"},
	} {
		t.Run(c.name, func(t *testing.T) {
			b, _, _ := rollbackBench(t, c.running, c.to)
			before := configText(t)
			t.Setenv("TT_TEST_UPGRADE_SWAP_FAIL", "not-put-back")
			out, _, code, _ := upgradeCall(t, "upgrade", "--version", c.to)
			aside := b.target + ".old"
			if code != 1 || strings.Contains(out, "unchanged") || !strings.Contains(out, b.target+" is missing now") ||
				!strings.Contains(out, "the old program is "+aside) || !strings.Contains(out, "rename it back to "+filepath.Base(b.target)) ||
				!strings.Contains(out, `in cmd or PowerShell: move "`+aside+`" "`+b.target+`"`) ||
				!strings.Contains(out, "run the installer in Git Bash: "+installerCmd) || !strings.Contains(out, c.config) {
				t.Errorf("upgrade gave %d %q", code, out)
			}
			if b, err := os.ReadFile(aside); err != nil || string(b) != "the old program\n" {
				t.Errorf("the old program is not at %s: %q %v", aside, b, err)
			}
			if c.config != "" && configText(t) != before {
				t.Errorf("the config file is not as it was:\n%s", configText(t))
			}
		})
	}
}

// When the config file was written again in the sectioned format between a
// rollback's downgrade and its failed swap, it is left as it is and said so;
// no advice to copy the backup over it.
func TestRollbackSwapFailsConfigRewritten(t *testing.T) {
	b, _, _ := rollbackBench(t, "0.14.1", "0.13.9")
	t.Setenv("TT_TEST_UPGRADE_SWAP_FAIL", "config-rewritten")
	out, _, code, _ := upgradeCall(t, "upgrade", "--version", "0.13.9")
	if code != 1 || !strings.Contains(out, "the config file was written again since, in the format this topictree reads, and is left as it is") ||
		strings.Contains(out, "copy ") || !strings.Contains(out, "config-before-downgrade") {
		t.Errorf("upgrade gave %d %q", code, out)
	}
	b.unchanged(t)
	if c := configText(t); !strings.Contains(c, "[store") {
		t.Errorf("the config file written since was changed:\n%s", c)
	}
}

// When the config file cannot be put back after a failed swap (here a folder
// stands in its place), the message says only what is known: it may be in
// the 0.13 format, and the backup holds the file from before the rollback, to
// look at before copying it over the config file.
func TestRollbackSwapFailsConfigNotPutBack(t *testing.T) {
	b, _, _ := rollbackBench(t, "0.14.1", "0.13.9")
	t.Setenv("TT_TEST_UPGRADE_SWAP_FAIL", "config-unreadable")
	out, _, code, _ := upgradeCall(t, "upgrade", "--version", "0.13.9")
	backup := filepath.Join(backupParent(), "config-before-downgrade")
	if code != 1 || !strings.Contains(out, "the config file could not be put back (") || !strings.Contains(out, "may be in the 0.13 format") ||
		!strings.Contains(out, backup+" holds the file from before the rollback") || !strings.Contains(out, "look at "+userconf.Path()+" before copying") ||
		strings.Contains(out, "is in the 0.13 format now") {
		t.Errorf("upgrade gave %d %q", code, out)
	}
	b.unchanged(t)
	if !exists(backup) {
		t.Error("the backup is gone")
	}
}

// When the backup of the config file cannot be read either, the message says
// so and names the unreadable backup, not that it holds the file; it also
// names the copy of the config file from before the rollback in this
// rollback's backup folder, by its path, and that copy holds that config. The
// config file itself is left as the downgrade wrote it.
func TestRollbackSwapFailsConfigBackupUnreadable(t *testing.T) {
	b, _, _ := rollbackBench(t, "0.14.1", "0.13.9")
	before := configText(t)
	t.Setenv("TT_TEST_UPGRADE_SWAP_FAIL", "config-backup-missing")
	out, _, code, _ := upgradeCall(t, "upgrade", "--version", "0.13.9")
	missing := filepath.Join(backupParent(), "config-before-downgrade")
	folders := backupFolders(backupParent())
	if len(folders) != 1 {
		t.Fatalf("backup folders %v, want the one the rollback made", folders)
	}
	folder := filepath.Join(backupParent(), folders[0])
	copyPath := filepath.Join(folder, filepath.Base(userconf.Path()))
	if code != 1 || !strings.Contains(out, "the config file could not be put back (the backup could not be read: ") ||
		strings.Count(out, missing) != 2 || // said once in the error, once in the first line
		!strings.Contains(out, "the backup folder "+folder+" holds the config file from before the rollback as "+copyPath+": look at "+userconf.Path()+" before copying that over it") ||
		strings.Contains(out, "holds the file from before the rollback") || !strings.Contains(out, "may be in the 0.13 format") {
		t.Errorf("upgrade gave %d %q", code, out)
	}
	if kept, err := os.ReadFile(copyPath); err != nil || string(kept) != before {
		t.Errorf("the copy in the backup folder is %q (%v), want the config from before the rollback %q", kept, err, before)
	}
	if configText(t) == before {
		t.Error("the config file was put back although its backup is missing")
	}
	b.unchanged(t)
}

// When the latest backup already holds the same files, a rollback reuses its
// folder, and says that one holds the config file from before the rollback.
func TestRollbackSwapFailsConfigBackupReused(t *testing.T) {
	b, _, _ := rollbackBench(t, "0.14.1", "0.13.9")
	before := configText(t)
	folder, _, err := makeUpgradeBackup()
	if err != nil || folder == "" {
		t.Fatalf("backup %q %v", folder, err)
	}
	t.Setenv("TT_TEST_UPGRADE_SWAP_FAIL", "config-backup-missing")
	out, _, code, _ := upgradeCall(t, "upgrade", "--version", "0.13.9")
	copyPath := filepath.Join(folder, filepath.Base(userconf.Path()))
	if got := backupFolders(backupParent()); len(got) != 1 {
		t.Errorf("backup folders %v, want the one made before", got)
	}
	if code != 1 || !strings.Contains(out, "the backup folder "+folder+" holds the config file from before the rollback as "+copyPath+": look at ") ||
		strings.Contains(out, "of this rollback") {
		t.Errorf("upgrade gave %d %q", code, out)
	}
	if kept, err := os.ReadFile(copyPath); err != nil || string(kept) != before {
		t.Errorf("the copy in the backup folder is %q (%v), want %q", kept, err, before)
	}
	b.unchanged(t)
}

// A rollback removes the skill folders topictree wrote, after the swap, and
// they are in the backup made first; a skill topictree did not write stays,
// and one no backup holds is named and kept.
func TestRollbackRemovesNewerSkills(t *testing.T) {
	b, store, claude := rollbackBench(t, "0.14.1", "0.13.9")
	stdoutOf(t, "", func() { setupClaude("") })
	skills := filepath.Join(claude, "skills")
	if v, err := os.ReadFile(filepath.Join(skills, "topictree", "VERSION")); err != nil || string(v) != "topictree 0.14.1\n" {
		t.Fatalf("setup wrote no skill: %q %v", v, err)
	}
	putTestFile(t, filepath.Join(skills, "mine", "VERSION"), "mine 1\n")
	putTestFile(t, filepath.Join(skills, "mine", "SKILL.md"), "my own skill\n")
	putTestFile(t, filepath.Join(skills, "unrecorded", "VERSION"), "topictree 0.14.1\n")
	out, errOut, code, _ := upgradeCall(t, "upgrade", "--version", "0.13.9")
	if code != 0 || !b.holds(t, b.rel.assets["0.13.9"]) {
		t.Fatalf("upgrade gave %d %q %q", code, out, errOut)
	}
	if exists(filepath.Join(skills, "topictree")) {
		t.Errorf("the skill topictree wrote stayed:\n%s", out)
	}
	if !exists(filepath.Join(skills, "mine", "SKILL.md")) {
		t.Error("a skill topictree did not write was removed")
	}
	if !exists(filepath.Join(skills, "unrecorded")) || !strings.Contains(out, "left the skill "+filepath.Join(skills, "unrecorded")) {
		t.Errorf("a skill no backup holds was removed or not named:\n%s", out)
	}
	got := backupFolders(backupParent())
	if len(got) != 1 || !exists(filepath.Join(backupParent(), got[0], "skills", "topictree", "SKILL.md")) {
		t.Errorf("the backup does not hold the skill: %v", got)
	}
	if want := "0.13.9 fakesource " + runtime.GOOS + "/" + runtime.GOARCH; hookStamp(store) != want {
		t.Errorf("store work's stamp %q, want %q", hookStamp(store), want)
	}
	if c, _ := os.ReadFile(filepath.Join(store, ".git", "topictree", binaryName())); string(c) != string(b.rel.assets["0.13.9"]) {
		t.Error("store work's hooks do not run the downloaded program")
	}
	if c := configText(t); strings.Contains(c, "[store") {
		t.Errorf("the config file is not in the old format:\n%s", c)
	}
}

// A rollback within 0.14 keeps the sectioned config file and finishes as an
// upgrade does; the backup is made all the same.
func TestRollbackWithin014KeepsConfig(t *testing.T) {
	b, _, _ := rollbackBench(t, "0.14.2", "0.14.1")
	before := configText(t)
	out, _, code, _ := upgradeCall(t, "upgrade", "--version", "0.14.1")
	if code != 0 || !b.holds(t, b.rel.assets["0.14.1"]) {
		t.Fatalf("upgrade gave %d %q", code, out)
	}
	if configText(t) != before || exists(filepath.Join(backupParent(), "config-before-downgrade")) {
		t.Error("the config file was rewritten")
	}
	if len(backupFolders(backupParent())) != 1 {
		t.Errorf("no backup before the rollback:\n%s", out)
	}
}

// A rollback to 0.13.x says what it leaves: a skill folder that is a link to
// one topictree wrote (left as it is), a saved store whose folder is missing,
// and the comment lines the old config format drops.
func TestRollbackSaysWhatItLeaves(t *testing.T) {
	b, _, claude := rollbackBench(t, "0.14.1", "0.13.9")
	missing := filepath.Join(t.TempDir(), "gone")
	if _, err := userconf.Update(func(f *userconf.File) error {
		f.PutStore(userconf.Store{Name: "gone", Folder: missing, ConfirmCommands: "on"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	putTestFile(t, userconf.Path(), "# my note\n# and another\n"+configText(t))
	linked := filepath.Join(t.TempDir(), "elsewhere")
	putTestFile(t, filepath.Join(linked, "VERSION"), "topictree 0.14.1\n")
	link := filepath.Join(claude, "skills", "topictree-linked")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	symlinked := os.Symlink(linked, link) == nil
	out, errOut, code, _ := upgradeCall(t, "upgrade", "--version", "0.13.9")
	if !b.holds(t, b.rel.assets["0.13.9"]) {
		t.Fatalf("upgrade gave %d %q %q", code, out, errOut)
	}
	if !strings.Contains(out, "2 comment lines") {
		t.Errorf("the dropped comments are not said:\n%s", out)
	}
	if !strings.Contains(out, "Store gone: its folder "+missing+" is missing") {
		t.Errorf("the missing store folder is not said:\n%s", out)
	}
	if symlinked {
		if !strings.Contains(out, "left the skill "+link+", a link to "+linked+", as it is") {
			t.Errorf("the linked skill is not said:\n%s", out)
		}
		if !exists(filepath.Join(linked, "VERSION")) {
			t.Error("the folder the link leads to was changed")
		}
	}
}

// A rollback to 0.13.x with store main the only store leaves its short command
// out of the 0.13 config file, but its file is still renewed with the others
// where short commands are hard links: left on this program, it would convert
// the config file back at its next write.
func TestRollbackRenewsLeftOutShortCommand(t *testing.T) {
	windowsLinks = true
	t.Cleanup(func() { windowsLinks = runtime.GOOS == "windows" })
	b := newUpgradeBench(t, "0.14.1", "0.14.1", "0.13.9")
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("TT_TEST_LINK_DIR", t.TempDir())
	store := finishStore(t, "main")
	if _, err := userconf.Update(func(f *userconf.File) error {
		f.PutStore(userconf.Store{Name: "main", Folder: store, Command: "tm"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"tt", "tm"} {
		putTestFile(t, cmdFile(w), testMarker+" the program before\n")
	}
	out, errOut, code, _ := upgradeCall(t, "upgrade", "--version", "0.13.9")
	if !b.holds(t, b.rel.assets["0.13.9"]) {
		t.Fatalf("upgrade gave %d %q %q", code, out, errOut)
	}
	if c := configText(t); strings.Contains(c, "=tm\n") {
		t.Errorf("the 0.13 config file names tm:\n%s", c)
	}
	if !strings.Contains(out, "command tm (") || !strings.Contains(out, "tm stays and runs as topictree") {
		t.Errorf("the left-out short command is not said:\n%s", out)
	}
	for _, w := range []string{"tt", "tm"} {
		if !samePathFile(cmdFile(w), b.target) {
			t.Errorf("the command %s was not renewed to the program:\n%s", w, out)
		}
	}
}

// A path of chat.yaml, commands.yaml or the config file that is there and is
// no file stops upgrade --backup and a rollback before the swap, with the
// program unchanged and the upgrade's own ending.
func TestUpgradeBackupStopsOnAFolderInPlaceOfAFile(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"rollback", []string{"--version", "0.13.9"}},
		{"backup", []string{"--version", "0.14.2", "--backup"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, _, _ := rollbackBench(t, "0.14.1", "0.13.9", "0.14.2")
			chat := filepath.Join(userconf.Dir(), "chat.yaml")
			if err := os.Mkdir(chat, 0o755); err != nil {
				t.Fatal(err)
			}
			out, _, code, _ := upgradeCall(t, "upgrade", tc.args...)
			if code != 1 || !strings.Contains(out, "could not back up: "+chat+" is not a file. The program is unchanged.") {
				t.Errorf("upgrade gave %d %q", code, out)
			}
			if strings.Contains(out, "Nothing backed up.") {
				t.Errorf("the ending of backup is in upgrade's message: %q", out)
			}
			if n := len(backupFolders(backupParent())); n != 0 {
				t.Errorf("%d backups made", n)
			}
			b.unchanged(t)
		})
	}
}

// A store whose folder line ends in a slash had entries written for it that
// name the wrong paths; the finishing run puts the right ones in. The test
// covers the whole path of that run, where the folder is cleaned in several
// places (the registry, the copy's path, the entries); it fails only when all
// of them lose the slash's cleaning, so no one of them is pinned here: the
// registry's own is held by the two TestFolderLine tests in setup_test.go.
func TestFinishPutsRightEntriesForAFolderWithASlash(t *testing.T) {
	claude := finishMachine(t, "0.14.1")
	dir := finishStore(t, "work")
	writeConfig(t, "[store \"work\"]\nfolder = "+dir+"/\n")
	stdoutOf(t, "", func() { setupClaude("") })
	// the settings file as the older program wrote it: the store's own
	// entries built from the folder with its slash, and the shared ones
	p, k, wt := rulePath(dir+"/"), rulePath(dir+"/.key"), rulePath(dir+"/.worktrees")
	old := rulesFor("")
	old.Allow = []string{"Bash(topictree *)", "Read(" + p + "/**)", "Edit(" + p + "/**)", "Read(" + wt + "/**)", "Edit(" + wt + "/**)"}
	old.Deny = append([]string{"Read(" + k + "/**)", "Edit(" + k + "/**)", "Edit(" + p + "/.git/**)", "Edit(" + wt + "/*/.git)"}, sharedRules().Deny...)
	old.Ask = sharedRules().Ask
	b, err := json.Marshal(map[string]any{"permissions": map[string]any{"allow": old.Allow, "ask": old.Ask, "deny": old.Deny}})
	if err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(claude, "settings.json")
	putTestFile(t, settings, string(b)+"\n")
	if hasRules(settings, machineRules(dir)) {
		t.Fatal("the entries of the older program already hold the right ones")
	}
	var code int
	out := stdoutOf(t, "", func() { code = finishUpgrade() })
	if code != 0 {
		t.Fatalf("finish gave %d:\n%s", code, out)
	}
	if !hasRules(settings, machineRules(dir)) {
		t.Errorf("the right entries are not all there:\n%s", out)
	}
}

// A rollback backs the config file up first, so --force does not pass a config
// file that cannot be read for it: the message says so, and offers no --force.
func TestUpgradeRollbackConfigUnreadableOffersNoForce(t *testing.T) {
	const rollbackEnd = "Settle it and run the command again; --force does not pass this for a rollback, which backs the config file up first. The program is unchanged."
	unreadable := func(t *testing.T) {
		t.Helper()
		if err := os.Remove(userconf.Path()); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if err := os.MkdirAll(userconf.Path(), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("a person", func(t *testing.T) {
		b := newUpgradeBench(t, "0.14.0", "0.14.1", "0.13.9")
		unreadable(t)
		out, _, code, _ := upgradeCall(t, "upgrade", "--version", "0.13.9")
		if code != 1 || !strings.HasSuffix(out, "\n"+rollbackEnd) || strings.Contains(out, "go past the checks") {
			t.Errorf("upgrade gave %d %q", code, out)
		}
		b.unchanged(t)
	})
	t.Run("an upgrade still offers it", func(t *testing.T) {
		newUpgradeBench(t, "0.14.0", "0.14.1", "0.14.1")
		unreadable(t)
		out, _, code, _ := upgradeCall(t, "upgrade")
		if code != 1 || !strings.HasSuffix(out, "\nSettle it and run topictree upgrade again, or run topictree upgrade --force to go past the checks. The program is unchanged.") {
			t.Errorf("upgrade gave %d %q", code, out)
		}
	})
	t.Run("a confirmed proposal", func(t *testing.T) {
		b := newUpgradeBench(t, "0.14.0", "0.14.1", "0.13.9")
		p := proposeAsAssistant(t, "--version", "0.13.9")
		unreadable(t)
		out, _, code, _ := upgradeCall(t, "confirm", p.ID, p.text())
		if code != 1 || !strings.HasSuffix(out, "\nThe proposal stays: settle it and confirm the proposal again. The program is unchanged.") {
			t.Errorf("confirm gave %d %q", code, out)
		}
		if gone(t, upgradeFile(p)) {
			t.Error("the proposal was dropped")
		}
		b.unchanged(t)
	})
}

// A rollback stopped by work in progress (not by the config file) is still
// passed by --force: only a config file that cannot be read takes it away.
func TestUpgradeRollbackWaitingWorkOffersForce(t *testing.T) {
	b := newUpgradeBench(t, "0.14.0", "0.14.1", "0.13.9")
	ahead := blockerStore(t, "work")
	gitIn(t, ahead, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "two")
	out, _, code, _ := upgradeCall(t, "upgrade", "--version", "0.13.9")
	if code != 1 || !strings.HasPrefix(out, "the before-upgrade checks found work in progress, so nothing is upgraded:\n") ||
		!strings.HasSuffix(out, "\nSettle it and run topictree upgrade --version 0.13.9 again, or run topictree upgrade --version 0.13.9 --force to go past the checks. The program is unchanged.") ||
		strings.Contains(out, "does not pass this for a rollback") {
		t.Errorf("rollback gave %d %q", code, out)
	}
	b.unchanged(t)
}
