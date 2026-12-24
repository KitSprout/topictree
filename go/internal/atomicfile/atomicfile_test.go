package atomicfile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestWriteReplacesAndSetsMode(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	os.WriteFile(p, []byte("old"), 0o644)
	if err := Write(p, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if string(b) != "new" {
		t.Errorf("content %q", b)
	}
	if fi, _ := os.Stat(p); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode().Perm())
	}
}

func TestWriteLeavesNoTemp(t *testing.T) {
	dir := t.TempDir()
	// the target is a folder, so the rename fails after the temp file is written
	target := filepath.Join(dir, "f")
	os.Mkdir(target, 0o755)
	os.WriteFile(filepath.Join(target, "inside"), nil, 0o644)
	if err := Write(target, []byte("x"), 0o644); err == nil {
		t.Fatal("writing over a non-empty folder succeeded")
	}
	es, _ := os.ReadDir(dir)
	if len(es) != 1 {
		t.Errorf("folder holds %d entries, want 1", len(es))
	}
}

func TestWriteDurable(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "f")
	os.WriteFile(p, []byte("old"), 0o644)
	if err := WriteDurable(p, []byte("new"), 0o640); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "new" {
		t.Errorf("content %q", b)
	}
	if fi, _ := os.Stat(p); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o640 {
		t.Errorf("mode %v", fi.Mode().Perm())
	}
	ents, _ := os.ReadDir(dir)
	if len(ents) != 1 {
		t.Errorf("leftovers: %v", ents)
	}
}

// The mode is set before the temporary file is synced, so the sync that makes
// the content durable carries the mode too.
func TestWriteDurableModeBeforeSync(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file modes are not Unix permissions on Windows")
	}
	var at os.FileMode
	syncFile = func(f *os.File) error {
		if fi, err := f.Stat(); err == nil {
			at = fi.Mode().Perm()
		}
		return f.Sync()
	}
	t.Cleanup(func() { syncFile = (*os.File).Sync })
	p := filepath.Join(t.TempDir(), "f")
	if err := WriteDurable(p, []byte("new"), 0o640); err != nil {
		t.Fatal(err)
	}
	if at != 0o640 {
		t.Errorf("mode at the sync %v, want 0640", at)
	}
}

// withRetryHooks sets the system name and the pause for a test, with no real
// sleeping, and returns the pauses taken.
func withRetryHooks(t *testing.T, system string) *[]time.Duration {
	t.Helper()
	oldOS, oldPause := retryOS, retryPause
	var pauses []time.Duration
	retryOS = system
	retryPause = func(d time.Duration) { pauses = append(pauses, d) }
	t.Cleanup(func() { retryOS, retryPause = oldOS, oldPause })
	return &pauses
}

func TestRetryWindowsSucceedsAfterTwoFailures(t *testing.T) {
	pauses := withRetryHooks(t, "windows")
	calls := 0
	err := Retry(func() error {
		calls++
		if calls <= 2 {
			return errors.New("held")
		}
		return nil
	})
	if err != nil || calls != 3 {
		t.Fatalf("err %v after %d calls", err, calls)
	}
	if len(*pauses) != 2 || (*pauses)[0] != 100*time.Millisecond {
		t.Errorf("pauses %v", *pauses)
	}
}

func TestRetryWindowsGivesLastErrorAfterFive(t *testing.T) {
	pauses := withRetryHooks(t, "windows")
	calls := 0
	var last error
	err := Retry(func() error {
		calls++
		last = fmt.Errorf("try %d", calls)
		return last
	})
	if calls != 5 || err != last {
		t.Fatalf("err %v (want %v) after %d calls", err, last, calls)
	}
	// a pause between two tries, none after the last
	if len(*pauses) != 4 {
		t.Fatalf("pauses %v, want 4", *pauses)
	}
	for _, d := range *pauses {
		if d != 100*time.Millisecond {
			t.Errorf("pauses %v, want 100ms each", *pauses)
			break
		}
	}
}

func TestRetryElsewhereTriesOnce(t *testing.T) {
	pauses := withRetryHooks(t, "linux")
	calls := 0
	want := errors.New("no")
	if err := Retry(func() error { calls++; return want }); err != want || calls != 1 {
		t.Fatalf("err %v after %d calls", err, calls)
	}
	if len(*pauses) != 0 {
		t.Errorf("paused %v", *pauses)
	}
}

func TestRenameMovesAndKeepsPathError(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	os.WriteFile(a, []byte("x"), 0o644)
	if err := Rename(a, b); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(b); err != nil {
		t.Error(err)
	}
	withRetryHooks(t, "linux")
	err := Rename(filepath.Join(dir, "missing"), b)
	var pe *os.LinkError
	if !errors.As(err, &pe) {
		t.Errorf("want a link error, got %T %v", err, err)
	}
}

func TestWriteRetriesRenameOnWindows(t *testing.T) {
	withRetryHooks(t, "windows")
	p := filepath.Join(t.TempDir(), "f")
	calls := 0
	old := osRename
	osRename = func(from, to string) error {
		calls++
		if calls < 3 {
			return errors.New("held")
		}
		return old(from, to)
	}
	t.Cleanup(func() { osRename = old })
	if err := Write(p, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "new" || calls != 3 {
		t.Errorf("content %q after %d renames", b, calls)
	}
}

// A rename that fails on every one of its five tries leaves no temporary file
// and gives the last try's error.
func TestWriteGivesLastRenameErrorAndLeavesNoTemp(t *testing.T) {
	pauses := withRetryHooks(t, "windows")
	dir := t.TempDir()
	p := filepath.Join(dir, "f")
	if err := os.WriteFile(p, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	calls := 0
	var last error
	old := osRename
	osRename = func(from, to string) error {
		calls++
		last = fmt.Errorf("held %d", calls)
		return last
	}
	t.Cleanup(func() { osRename = old })
	err := Write(p, []byte("new"), 0o600)
	if calls != 5 || err != last {
		t.Fatalf("err %v (want %v) after %d renames", err, last, calls)
	}
	if len(*pauses) != 4 {
		t.Errorf("pauses %v, want 4", *pauses)
	}
	if b, _ := os.ReadFile(p); string(b) != "old" {
		t.Errorf("the file holds %q after a failed write", b)
	}
	if es, _ := os.ReadDir(dir); len(es) != 1 {
		t.Errorf("folder holds %d entries, want 1: %v", len(es), es)
	}
}
