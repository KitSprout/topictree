package main

import (
	"os"
	"path/filepath"
	"testing"
)

// The kept sync stop: each reason's state.
func TestStopState(t *testing.T) {
	for r, want := range map[stopReason]string{
		reasonCheck: "held back", reasonPushFailed: "held back",
		reasonConflict: "behind", reasonUncommitted: "behind", reasonUnreachable: "behind",
		reasonRewritten: "behind", reasonDiverged: "behind", reasonNewerFormat: "behind", reasonOther: "behind",
	} {
		if got := stopState[r]; got != want {
			t.Errorf("%q: %q; want %q", r, got, want)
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

// A stop's reason is given where the stop is made: an outcome that carries
// text of its own (git's, a path) never changes it.
func TestStopReasonFromProducer(t *testing.T) {
	old := *st
	defer func() { *st = old }()
	st.gitDir = t.TempDir()
	if err := os.MkdirAll(filepath.Join(st.gitDir, "topictree"), 0o755); err != nil {
		t.Fatal(err)
	}
	st.stop(reasonOther, "stopped, the combination failed: x not taken in, because this store folder's own commits wait", "x", true)
	got, ok := st.readStop()
	if !ok || got.reason != "other" || got.state != "behind" {
		t.Errorf("state %q, reason %q (kept %v); want behind, other", got.state, got.reason, ok)
	}
}
