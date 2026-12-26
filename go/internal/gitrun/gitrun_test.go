package gitrun

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// fakeGit puts a script named git first on PATH.
func fakeGit(t *testing.T, script string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for git")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestRunAddsPrefixUnlessDashC(t *testing.T) {
	fakeGit(t, `for a; do echo "$a"; done`)
	out, _, err := Run([]string{"--git-dir=/x"}, 0, nil, nil, "status")
	if err != nil || out != "-c\ncore.fsmonitor=false\n-c\nstatus.showUntrackedFiles=normal\n--git-dir=/x\nstatus\n" {
		t.Errorf("with prefix: %q %v", out, err)
	}
	out, _, err = Run([]string{"--git-dir=/x"}, 0, nil, nil, "-C", "/y", "status")
	if err != nil || out != "-c\ncore.fsmonitor=false\n-c\nstatus.showUntrackedFiles=normal\n-C\n/y\nstatus\n" {
		t.Errorf("with -C: %q %v", out, err)
	}
}

func TestRunSetsLocale(t *testing.T) {
	fakeGit(t, `echo "$LC_ALL $GIT_TERMINAL_PROMPT $EXTRA"`)
	out, _, err := Run(nil, 0, nil, []string{"EXTRA=e"}, "x")
	if err != nil || out != "C 0 e\n" {
		t.Errorf("got %q %v", out, err)
	}
}

func TestRunTimeout(t *testing.T) {
	fakeGit(t, `exec sleep 5`)
	start := time.Now()
	_, _, err := Run(nil, 100*time.Millisecond, nil, nil, "x")
	if err == nil || err.Error() != "timed out after 100ms" {
		t.Errorf("got %v", err)
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("took %s", time.Since(start))
	}
}

func TestFirstLineSkipsHints(t *testing.T) {
	if got := FirstLine("hint: x\n\n fatal: y\n", nil); got != "fatal: y" {
		t.Errorf("got %q", got)
	}
}

func TestAllLinesCutsAtRuneStart(t *testing.T) {
	got := AllLines(strings.Repeat("é", 10), 7)
	if !strings.HasSuffix(got, "...") || !utf8.ValidString(got) {
		t.Errorf("got %q", got)
	}
}

func TestRunDisablesFsmonitor(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for the fsmonitor program")
	}
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repo")
	if err := os.Mkdir(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	ran := filepath.Join(tmp, "ran")
	hook := filepath.Join(tmp, "fsm.sh")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\ntouch \"$(dirname \"$0\")/ran\"\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(repo)
	for _, a := range [][]string{{"init", "-q"}, {"config", "core.fsmonitor", hook}} {
		if _, e, err := Run(nil, 0, nil, nil, a...); err != nil {
			t.Fatalf("git %v: %v %s", a, err, e)
		}
	}
	if err := os.WriteFile(filepath.Join(repo, "f"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A control: plain git runs the program here, so its absence below means
	// Run stopped it.
	if out, err := exec.Command("git", "status", "--porcelain").CombinedOutput(); err != nil {
		t.Fatalf("plain status: %v %s", err, out)
	}
	if _, err := os.Stat(ran); err != nil {
		t.Skip("git does not run the fsmonitor program on this machine, so the check would prove nothing")
	}
	if err := os.Remove(ran); err != nil {
		t.Fatal(err)
	}
	if _, e, err := Run(nil, 0, nil, nil, "status", "--porcelain"); err != nil {
		t.Fatalf("status: %v %s", err, e)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("the fsmonitor program ran")
	}
}

func TestUnsetUnsafe(t *testing.T) {
	for _, k := range []string{"GIT_SSL_NO_VERIFY", "GIT_TRACE", "GIT_TRACE2_EVENT", "GIT_TRACE_PACKET", "GIT_DIR_KEEP",
		"GIT_CURL_VERBOSE", "GIT_REDIRECT_STDIN", "GIT_REDIRECT_STDOUT", "GIT_REDIRECT_STDERR",
		"GIT_SSL_CAINFO", "HTTPS_PROXY"} {
		t.Setenv(k, "1")
	}
	UnsetUnsafe()
	for _, k := range []string{"GIT_SSL_NO_VERIFY", "GIT_TRACE", "GIT_TRACE2_EVENT", "GIT_TRACE_PACKET",
		"GIT_CURL_VERBOSE", "GIT_REDIRECT_STDIN", "GIT_REDIRECT_STDOUT", "GIT_REDIRECT_STDERR"} {
		if _, ok := os.LookupEnv(k); ok {
			t.Errorf("%s still set", k)
		}
	}
	if _, ok := os.LookupEnv("GIT_DIR_KEEP"); !ok {
		t.Error("the control variable was unset")
	}
	for _, k := range []string{"GIT_SSL_CAINFO", "HTTPS_PROXY"} {
		if _, ok := os.LookupEnv(k); !ok {
			t.Errorf("%s was unset; TLS and proxy settings are taken as given", k)
		}
	}
}

func TestUnsetUnsafeFiltersAllowProtocol(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"https:ssh", "https:ssh"},
		{"https:ext", "https"},
		{"ext", ""},
		{"EXT:file", "file"},
		{"ext:Ext", ""},
	} {
		t.Setenv("GIT_ALLOW_PROTOCOL", c.in)
		UnsetUnsafe()
		got, ok := os.LookupEnv("GIT_ALLOW_PROTOCOL")
		if !ok || got != c.want {
			t.Errorf("%q: got %q (set %v), want %q set", c.in, got, ok, c.want)
		}
	}
	t.Setenv("GIT_ALLOW_PROTOCOL", "x")
	_ = os.Unsetenv("GIT_ALLOW_PROTOCOL")
	UnsetUnsafe()
	if v, ok := os.LookupEnv("GIT_ALLOW_PROTOCOL"); ok {
		t.Errorf("an unset variable became %q", v)
	}
}

func TestUnsetRepoEnvDropsAskpass(t *testing.T) {
	names := []string{"GIT_ASKPASS", "SSH_ASKPASS", "SSH_ASKPASS_REQUIRE", "GIT_SSH_COMMAND", "GIT_DIR"}
	for _, k := range names {
		t.Setenv(k, "1")
	}
	Unset(RepoEnv)
	for _, k := range names {
		if _, ok := os.LookupEnv(k); ok {
			t.Errorf("%s still set after dropping RepoEnv", k)
		}
	}
}

func TestNameCase(t *testing.T) {
	cases := []struct {
		goos       string
		a, b       string
		eq, prefix bool
	}{
		{"windows", "git_dir", "GIT_DIR", true, true},
		{"windows", "Git_Trace2", "GIT_TRACE", false, true},
		{"linux", "git_dir", "GIT_DIR", false, false},
		{"linux", "GIT_DIR", "GIT_DIR", true, true},
		{"darwin", "git_trace", "GIT_TRACE", false, false},
		{"linux", "GIT_TRACE2", "GIT_TRACE", false, true},
	}
	for _, c := range cases {
		if got := nameEqual(c.goos, c.a, c.b); got != c.eq {
			t.Errorf("nameEqual(%s,%s,%s)=%v", c.goos, c.a, c.b, got)
		}
		if got := namePrefix(c.goos, c.a, c.b); got != c.prefix {
			t.Errorf("namePrefix(%s,%s,%s)=%v", c.goos, c.a, c.b, got)
		}
	}
}

// realRepo makes a repository with one file git has not been told of, under a
// global git configuration that hides such files.
func realRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	tmp := t.TempDir()
	conf := filepath.Join(tmp, "gitconfig")
	if err := os.WriteFile(conf, []byte("[status]\n\tshowUntrackedFiles = no\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", conf)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	repo := filepath.Join(tmp, "repo")
	if err := os.Mkdir(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "new.md"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, e, err := Run(nil, 0, nil, nil, "-C", repo, "init", "-q"); err != nil {
		t.Fatalf("init: %v %s", err, e)
	}
	return repo
}

// A user's status.showUntrackedFiles=no must not hide a file from a status
// TopicTree reads: every call runs with it at normal.
func TestRunShowsUntrackedFilesWhateverTheUsersSetting(t *testing.T) {
	repo := realRepo(t)
	out, _, err := Run(nil, 0, nil, nil, "-C", repo, "config", "status.showUntrackedFiles")
	if err != nil || out != "normal\n" {
		t.Errorf("the setting under Run: %q %v", out, err)
	}
	out, _, err = Run(nil, 0, nil, nil, "-C", repo, "status", "--porcelain")
	if err != nil || out != "?? new.md\n" {
		t.Errorf("status under Run: %q %v", out, err)
	}
	// A call that asks for its own kind keeps it.
	out, _, err = Run(nil, 0, nil, nil, "-C", repo, "status", "--porcelain", "--untracked-files=no")
	if err != nil || out != "" {
		t.Errorf("status --untracked-files=no under Run: %q %v", out, err)
	}
}

// A setting the caller hands git through GIT_CONFIG_COUNT (a hook keeps one on
// purpose) still reaches git, and a commit still carries its author.
func TestRunKeepsTheCallersGitSettingsAndTheCommitAuthor(t *testing.T) {
	repo := realRepo(t)
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "zz.mine")
	t.Setenv("GIT_CONFIG_VALUE_0", "kept")
	if out, _, err := Run(nil, 0, nil, nil, "-C", repo, "config", "zz.mine"); err != nil || out != "kept\n" {
		t.Errorf("the caller's setting: %q %v", out, err)
	}
	author := []string{"GIT_AUTHOR_NAME=An Author", "GIT_AUTHOR_EMAIL=author@example.invalid",
		"GIT_COMMITTER_NAME=A Committer", "GIT_COMMITTER_EMAIL=committer@example.invalid"}
	if _, e, err := Run(nil, 0, nil, author, "-C", repo, "commit", "-q", "--allow-empty", "-m", "one"); err != nil {
		t.Fatalf("commit: %v %s", err, e)
	}
	out, _, err := Run(nil, 0, nil, nil, "-C", repo, "log", "-1", "--format=%an <%ae>")
	if err != nil || out != "An Author <author@example.invalid>\n" {
		t.Errorf("the commit's author: %q %v", out, err)
	}
}
