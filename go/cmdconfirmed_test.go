package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestConfirmedRoundTrip(t *testing.T) {
	store := t.TempDir()
	v := commandVersion{Entry: "preview", Files: map[string]string{"script.sh": "blob"}}
	if err := confirmedAdd(store, "preview", v); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(confirmedTestFile(store))
	if err != nil {
		t.Fatal(err)
	}
	if want := "preview " + v.key() + "\n"; string(data) != want {
		t.Errorf("confirmed-commands = %q, want %q", data, want)
	}
	if !confirmedHas(store, "preview", v) {
		t.Error("the recorded version is missing")
	}
	changed := commandVersion{Entry: v.Entry, Files: map[string]string{"script.sh": "other blob"}}
	if confirmedHas(store, "preview", changed) || confirmedHas(store, "inspect", v) {
		t.Error("a different version or word was confirmed")
	}
	if confirmedHas(t.TempDir(), "preview", v) {
		t.Error("a separate store has the confirmation")
	}
}

func TestConfirmedKeepsEveryVersion(t *testing.T) {
	store := t.TempDir()
	a, b := commandVersion{Entry: "first"}, commandVersion{Entry: "second"}
	for _, entry := range []struct {
		word    string
		version commandVersion
	}{{"preview", a}, {"preview", b}, {"inspect", a}, {"preview", a}} {
		if err := confirmedAdd(store, entry.word, entry.version); err != nil {
			t.Fatal(err)
		}
	}
	if !confirmedHas(store, "preview", a) || !confirmedHas(store, "preview", b) {
		t.Error("recording another version lost a confirmation")
	}
	lines := []string{"preview " + a.key(), "preview " + b.key(), "inspect " + a.key()}
	slices.Sort(lines)
	data, err := os.ReadFile(confirmedTestFile(store))
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Join(lines, "\n") + "\n"; string(data) != want {
		t.Errorf("confirmed-commands = %q, want sorted records %q", data, want)
	}
}

func TestConfirmedAny(t *testing.T) {
	store := t.TempDir()
	if confirmedAny(store, "preview") {
		t.Error("a missing file confirmed a word")
	}
	if err := confirmedAdd(store, "preview", commandVersion{Entry: "first"}); err != nil {
		t.Fatal(err)
	}
	if !confirmedAny(store, "preview") || confirmedAny(store, "pre") {
		t.Error("confirmedAny did not match the exact recorded word")
	}
}

func TestConfirmedUnreadableIsEmpty(t *testing.T) {
	store := t.TempDir()
	path := confirmedTestFile(store)
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	v := commandVersion{Entry: "first"}
	if confirmedHas(store, "preview", v) || confirmedAny(store, "preview") {
		t.Error("an unreadable file counted as a confirmation")
	}
	if err := confirmedAdd(store, "preview", v); err == nil || !strings.Contains(err.Error(), path) {
		t.Errorf("confirmedAdd error = %v, want an error naming %s", err, path)
	}
}

func TestConfirmedAtomic(t *testing.T) {
	skipOnWindows(t, "a read-only folder is made with mode bits")
	store := t.TempDir()
	a, b := commandVersion{Entry: "first"}, commandVersion{Entry: "second"}
	if err := confirmedAdd(store, "preview", a); err != nil {
		t.Fatal(err)
	}
	path := confirmedTestFile(store)
	dir := filepath.Dir(path)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Error(err)
		}
	})
	if f, err := os.CreateTemp(dir, "probe-"); err == nil {
		_ = f.Close()
		t.Skip("the process can create files in a read-only directory")
	}
	if err := confirmedAdd(store, "preview", b); err == nil || !strings.Contains(err.Error(), path) {
		t.Errorf("confirmedAdd error = %v, want an error naming %s", err, path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := "preview " + a.key() + "\n"; string(data) != want {
		t.Errorf("failed write left %q, want %q", data, want)
	}
}

func confirmedTestFile(store string) string {
	return filepath.Join(store, ".git", "topictree", "confirmed-commands")
}
