//go:build !windows

package filelock

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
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
	fi, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if HardLinked(lock, fi) {
		t.Fatal("count 0 judged a second name")
	}
	f2, err := openBeside(lock)
	if err != nil {
		t.Fatal(err)
	}
	f2.Close()
}

// A holder of a lock taken with BesideGone removes the file, then unlocks. A
// waiter that had opened that file before then gets the lock only on a file it
// opens again, not on the removed one. The steps are ordered by channels: the
// waiter is BesideGone's own loop (lockFileGone over openBeside), with an open
// that reports each time it has opened the file (without blocking), and the holder lets go only
// after the first report, so the waiter holds the old file open when it does.
func TestBesideGoneHandsOverToWaiterOnFreshFile(t *testing.T) {
	lock := filepath.Join(t.TempDir(), "x.lock")
	release, err := BesideGone(lock)
	if err != nil {
		t.Fatal(err)
	}
	old, err := os.Lstat(lock)
	if err != nil {
		release()
		t.Fatal(err)
	}
	// A descriptor of the test's own keeps the old inode from being freed
	// (and its number reused by the waiter's new file) until the comparison
	// below is made; a plain open takes no lock.
	keep, err := os.Open(lock)
	if err != nil {
		release()
		t.Fatal(err)
	}
	defer keep.Close()
	opened := make(chan int, 2)
	opens := 0
	open := func(path string) (*os.File, error) {
		f, err := openBeside(path)
		opens++
		select { // never blocks, so a waiter that loops ends at its deadline
		case opened <- opens:
		default:
		}
		return f, err
	}
	type result struct {
		release func()
		err     error
	}
	done := make(chan result, 1)
	go func() {
		r, err := lockFileGone(lock, 10*time.Second, open)
		done <- result{r, err}
	}()
	if n := <-opened; n != 1 {
		release()
		t.Fatalf("the first report is open number %d", n)
	}
	// best effort: this catches a waiter that has already finished, not one
	// that merely waits
	select {
	case r := <-done:
		release()
		t.Fatalf("the waiter got the lock while the holder had it: %v", r.err)
	default:
	}
	release() // removes the file, then unlocks
	if _, err := os.Lstat(lock); !os.IsNotExist(err) {
		t.Fatalf("the holder left the lock file: %v", err)
	}
	r := <-done
	if r.err != nil {
		t.Fatal(r.err)
	}
	if opens != 2 { // read after the waiter finished: ordered by the channel
		t.Errorf("the waiter opened the file %d times, want 2", opens)
	}
	fresh, err := os.Lstat(lock)
	if err != nil {
		r.release()
		t.Fatalf("the waiter holds a lock but the path names no file: %v", err)
	}
	if os.SameFile(old, fresh) {
		t.Error("the waiter holds the lock on the file the holder removed")
	}
	r.release()
	if _, err := os.Lstat(lock); !os.IsNotExist(err) {
		t.Errorf("the waiter left the lock file: %v", err)
	}
}
