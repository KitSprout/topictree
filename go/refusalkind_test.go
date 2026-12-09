package main

import (
	"topictree/internal/filelock"

	"os"
	"path/filepath"
	"testing"
)

// kindOf runs f and gives the kind of the refusal it panics with.
func kindOf(t *testing.T, f func()) (kind string) {
	t.Helper()
	defer func() {
		r := recover()
		e, ok := r.(exitErr)
		if !ok {
			t.Fatalf("want an exitErr panic, got %v", r)
		}
		kind = e.refusalKind()
	}()
	f()
	return ""
}

func TestRefusalKindDefaults(t *testing.T) {
	for _, c := range []struct {
		e    exitErr
		want string
	}{{exitErr{code: 1}, kindRefused}, {exitErr{code: 3}, kindPending}, {exitErr{code: 0}, ""}, {exitErr{code: 1, kind: kindUsage}, kindUsage}} {
		if got := c.e.refusalKind(); got != c.want {
			t.Errorf("%+v: got %q, want %q", c.e, got, c.want)
		}
	}
}

func TestRefusalKindUsage(t *testing.T) {
	if k := kindOf(t, func() { cmdLog([]string{"--bogus"}) }); k != kindUsage {
		t.Errorf("got %q", k)
	}
	if k := kindOf(t, func() { die("plain refusal") }); k != kindRefused {
		t.Errorf("got %q", k)
	}
}

func TestRefusalKindLocked(t *testing.T) {
	git := t.TempDir()
	if err := os.MkdirAll(filepath.Join(git, "topictree"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := &State{gitDir: git}
	unlock, err := filelock.File(s.tt("lock"), 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	t.Setenv("TOPICTREE_LOCK_WAIT", "0")
	if k := kindOf(t, (&State{gitDir: git}).lockOrDie); k != kindLocked {
		t.Errorf("got %q", k)
	}
}
