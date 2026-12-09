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
	if err != nil || out != "--git-dir=/x\nstatus\n" {
		t.Errorf("with prefix: %q %v", out, err)
	}
	out, _, err = Run([]string{"--git-dir=/x"}, 0, nil, nil, "-C", "/y", "status")
	if err != nil || out != "-C\n/y\nstatus\n" {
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
