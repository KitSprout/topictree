package filelock

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestFileExcludes(t *testing.T) {
	p := filepath.Join(t.TempDir(), "lock")
	un, err := File(p, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := File(p, 300*time.Millisecond); err != ErrLocked {
		t.Fatalf("second lock: %v, want ErrLocked", err)
	}
	un()
	un2, err := File(p, time.Second)
	if err != nil {
		t.Fatalf("after unlock: %v", err)
	}
	un2()
}

func TestBesideRefusesSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	os.WriteFile(target, nil, 0o644)
	lock := filepath.Join(dir, "x.lock")
	if err := os.Symlink(target, lock); err != nil {
		t.Fatal(err)
	}
	if _, err := Beside(lock); err == nil || !strings.Contains(err.Error(), "is not a plain file of its own") {
		t.Fatalf("got %v", err)
	}
}

func TestBesideRefusesHardLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("hard links are taken as one name on Windows")
	}
	dir := t.TempDir()
	other := filepath.Join(dir, "other")
	os.WriteFile(other, nil, 0o644)
	lock := filepath.Join(dir, "x.lock")
	if err := os.Link(other, lock); err != nil {
		t.Fatal(err)
	}
	if _, err := BesideGone(lock); err == nil || !strings.Contains(err.Error(), "is not a plain file of its own") {
		t.Fatalf("got %v", err)
	}
}

func TestFileGoneRemovesFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "lock")
	un, err := FileGone(p, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	un()
	if _, err := os.Lstat(p); !os.IsNotExist(err) {
		t.Fatalf("lock file left: %v", err)
	}
}
