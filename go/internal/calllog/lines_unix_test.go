//go:build !windows

package calllog

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// Lines does not follow a link at the path.
func TestLinesRefusesALink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("one\ntwo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "usage.log")
	if err := os.Symlink(target, file); err != nil {
		t.Fatal(err)
	}
	_, err := Lines(file, func([]byte) { t.Error("a line from a file behind a link") })
	if err == nil {
		t.Fatal("a link was read")
	}
	// the same for the rotation
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, file+".1"); err != nil {
		t.Fatal(err)
	}
	if _, err := Lines(file, func([]byte) { t.Error("a line from a rotation behind a link") }); err == nil {
		t.Fatal("a link as the rotation was read")
	}
}

// Lines does not wait on a special file, and Append does not either.
func TestLinesAndAppendDoNotBlockOnAFifo(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "usage.log")
	if err := syscall.Mkfifo(file, 0o600); err != nil {
		t.Skip("no FIFO here:", err)
	}
	done := make(chan error, 2)
	go func() {
		_, err := Lines(file, func([]byte) { t.Error("a line from a FIFO") })
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Error("a FIFO was read")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Lines waits on a FIFO")
	}
	go func() { done <- Append(file, []byte("x")) }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("a FIFO was appended to")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Append waits on a FIFO")
	}
}
