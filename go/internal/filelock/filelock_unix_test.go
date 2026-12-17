//go:build !windows

package filelock

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const notPlain = "is not a plain file of its own"

func TestOpenBesideDanglingLinkCreatesNothing(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	lock := filepath.Join(dir, "x.lock")
	if err := os.Symlink(target, lock); err != nil {
		t.Fatal(err)
	}
	f, err := openBeside(lock)
	if err == nil {
		f.Close()
		t.Fatal("opened through a dangling link")
	}
	if _, serr := os.Lstat(target); !os.IsNotExist(serr) {
		t.Fatalf("target created: %v", serr)
	}
}

func TestOpenBesideLinkToFileLeavesItAlone(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(dir, "x.lock")
	if err := os.Symlink(target, lock); err != nil {
		t.Fatal(err)
	}
	f, err := openBeside(lock)
	if err == nil {
		f.Close()
		t.Fatal("opened through a link")
	}
	if !strings.Contains(err.Error(), notPlain) {
		t.Fatalf("got %v", err)
	}
	got, _ := os.ReadFile(target)
	fi, _ := os.Stat(target)
	if string(got) != "keep me" || fi.Mode().Perm() != 0o600 {
		t.Fatalf("target changed: %q %v", got, fi.Mode())
	}
}

func TestOpenBesideRefusesSecondName(t *testing.T) {
	dir := t.TempDir()
	other := filepath.Join(dir, "other")
	if err := os.WriteFile(other, []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(dir, "x.lock")
	if err := os.Link(other, lock); err != nil {
		t.Fatal(err)
	}
	f, err := openBeside(lock)
	if err == nil {
		f.Close()
		t.Fatal("opened a file with another name")
	}
	if !strings.Contains(err.Error(), notPlain) {
		t.Fatalf("got %v", err)
	}
}

func TestOpenBesideAcceptsPlainAndRemovedFile(t *testing.T) {
	lock := filepath.Join(t.TempDir(), "x.lock")
	f, err := openBeside(lock)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	// A holder removing the file leaves count 0: not a second name.
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	fi, _ := f.Stat()
	if HardLinked(lock, fi) {
		t.Fatal("count 0 judged a second name")
	}
	f2, err := openBeside(lock)
	if err != nil {
		t.Fatal(err)
	}
	f2.Close()
}
