package main

import (
	"os"
	"path/filepath"
	"testing"
)

// The kept sync stop: each outcome's state and reason word.
func TestStopKind(t *testing.T) {
	for _, c := range []struct{ outcome, state, reason string }{
		{"stopped by the check before the push: x", "held back", "check"},
		{"stopped, the push failed: x", "held back", "push failed"},
		{"stopped, conflict in a.md", "behind", "conflict"},
		{"stopped, uncommitted change in a.md", "behind", "uncommitted"},
		{"stopped, the remote cannot be reached: x", "behind", "unreachable"},
		{"stopped, the remote branch was rewritten", "behind", "rewritten"},
		{"stopped, diverged in the safe form: x", "behind", "diverged"},
		{"stopped, the store folder's branch moved meanwhile", "behind", "other"},
	} {
		if s, r := stopKind(c.outcome); s != c.state || r != c.reason {
			t.Errorf("%q: %s, %s; want %s, %s", c.outcome, s, r, c.state, c.reason)
		}
	}
}

// The kept stop is read back into find --json's key, and a held-back stop
// survives a clear that keeps it.
func TestSyncStopFile(t *testing.T) {
	old := *st
	defer func() { *st = old }()
	// format 2's settings: a store folder whose settings cannot
	// be read shows format 3's view (reads3.go, derived3)
	storeIn(t, map[string]string{settingsFile: head})
	d := t.TempDir()
	st.gitDir = d
	if err := os.MkdirAll(filepath.Join(d, "topictree"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := syncStopJSON(); got != "null" {
		t.Errorf("no stop kept: %s", got)
	}
	body := "since: 2026-11-16T09:30:00\nstate: held back\nreason: check\ncommit: note lan: a \"hand\" note\noutcome: stopped by the check before the push: x: y\n"
	if err := os.WriteFile(st.tt("sync-stop"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	want := `{"state":"held back","reason":"check","outcome":"stopped by the check before the push: x: y","commit":"note lan: a \"hand\" note","since":"2026-11-16T09:30:00","not_taken_in":0,"newer_format":null}`
	if got := syncStopJSON(); got != want {
		t.Errorf("key:\n got %s\nwant %s", got, want)
	}
	st.clearStop(true)
	if _, ok := st.readStop(); !ok {
		t.Error("a clear that keeps a held-back stop removed it")
	}
	st.clearStop(false)
	if _, ok := st.readStop(); ok {
		t.Error("the stop was not cleared")
	}
	if err := os.WriteFile(st.tt("sync-stop"), []byte("since: 2026-11-16T09:30:00\nstate: behind\nreason: conflict\ncommit: \noutcome: stopped, conflict in a.md\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := syncStopJSON(); got != `{"state":"behind","reason":"conflict","outcome":"stopped, conflict in a.md","commit":null,"since":"2026-11-16T09:30:00","not_taken_in":0,"newer_format":null}` {
		t.Errorf("behind: %s", got)
	}
	st.clearStop(true)
	if _, ok := st.readStop(); ok {
		t.Error("a copy that took the remote in is still behind")
	}
}
