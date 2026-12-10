package gitrun

import (
	"os"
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
	if err != nil || out != "-c\ncore.fsmonitor=false\n--git-dir=/x\nstatus\n" {
		t.Errorf("with prefix: %q %v", out, err)
	}
	out, _, err = Run([]string{"--git-dir=/x"}, 0, nil, nil, "-C", "/y", "status")
	if err != nil || out != "-c\ncore.fsmonitor=false\n-C\n/y\nstatus\n" {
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
	if err := os.WriteFile(hook, []byte("#!/bin/sh\ntouch '"+ran+"'\nexit 0\n"), 0o755); err != nil {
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
	if _, e, err := Run(nil, 0, nil, nil, "status", "--porcelain"); err != nil {
		t.Fatalf("status: %v %s", err, e)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("the fsmonitor program ran")
	}
}

func TestUnsetUnsafe(t *testing.T) {
	for _, k := range []string{"GIT_SSL_NO_VERIFY", "GIT_TRACE", "GIT_TRACE2_EVENT", "GIT_TRACE_PACKET", "GIT_DIR_KEEP"} {
		t.Setenv(k, "1")
	}
	UnsetUnsafe()
	for _, k := range []string{"GIT_SSL_NO_VERIFY", "GIT_TRACE", "GIT_TRACE2_EVENT", "GIT_TRACE_PACKET"} {
		if _, ok := os.LookupEnv(k); ok {
			t.Errorf("%s still set", k)
		}
	}
	if _, ok := os.LookupEnv("GIT_DIR_KEEP"); !ok {
		t.Error("the control variable was unset")
	}
}
