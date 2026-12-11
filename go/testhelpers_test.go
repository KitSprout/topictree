package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// needSymlink skips the test, with the reason, when a symbolic link cannot be
// made in a temp folder (Windows without Developer Mode or the privilege).
// Use it where the link is only a fixture; a test about topictree's own link
// making follows what the code really makes instead.
func needSymlink(t *testing.T) {
	t.Helper()
	d := t.TempDir()
	target := filepath.Join(d, "target")
	if err := os.WriteFile(target, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(d, "link")); err != nil {
		t.Skipf("a symbolic link cannot be made here: %v", err)
	}
}

// skipOnWindows skips a test that checks POSIX-only behaviour; why names it.
func skipOnWindows(t *testing.T, why string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX-only: " + why)
	}
}
