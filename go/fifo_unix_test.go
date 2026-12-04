//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// TestUndoMoveNeverReadsThroughALink: the repair of an interrupted move leaves
// a target page that is a symbolic link where it is, without reading it (a
// link to a FIFO would block a read forever).
func TestUndoMoveNeverReadsThroughALink(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := chdirTemp(t)
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid", "GIT_CONFIG_NOSYSTEM=1", "HOME="+dir)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	run("init", "-q", "-b", "dev")
	_ = os.MkdirAll(filepath.Join(dir, "pages"), 0o755)
	if err := os.WriteFile(filepath.Join(dir, "pages", "a.md"), []byte("# A\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "-A")
	run("commit", "-q", "-m", "x")
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe"), 0o644); err != nil {
		t.Skip("no FIFOs here")
	}
	if err := os.Symlink("../pipe", filepath.Join(dir, "pages", "b.md")); err != nil {
		t.Skip("no symbolic links here")
	}
	done := make(chan struct{})
	go func() {
		(&State{}).undoMove("pages/a.md", "pages/b.md", true)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the repair read the target page through its link (it blocked on a FIFO)")
	}
	if fi, err := os.Lstat(filepath.Join(dir, "pages", "b.md")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link was not left in place: %v", err)
	}
}
