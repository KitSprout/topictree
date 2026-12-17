package atomicfile

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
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
