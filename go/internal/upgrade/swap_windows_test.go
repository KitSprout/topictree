package upgrade

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSwapWindowsAsideTaken(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "topictree.exe")
	os.WriteFile(target, []byte("old"), 0o755)
	held, err := os.Create(target + ".old")
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	staged, err := Stage(target, []byte("new"))
	if err != nil {
		t.Fatal(err)
	}
	aside, err := Swap(staged, target)
	if err != nil {
		t.Fatal(err)
	}
	if aside != target+".old-2" {
		t.Errorf("aside = %s; want .old-2", aside)
	}
	if b, _ := os.ReadFile(aside); string(b) != "old" {
		t.Errorf("aside holds %q", b)
	}
}
