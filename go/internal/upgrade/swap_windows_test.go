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
	// an old copy of the program that a running program still holds open
	os.WriteFile(target+".old", []byte("older "+ProgramMarker), 0o755)
	held, err := os.Open(target + ".old")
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

// A file of the user's under the aside name is never removed: the next name
// is used.
func TestSwapWindowsKeepsUsersFile(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "topictree.exe")
	os.WriteFile(target, []byte("old"), 0o755)
	os.WriteFile(target+".old", []byte("my own notes"), 0o644)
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
	if b, _ := os.ReadFile(target + ".old"); string(b) != "my own notes" {
		t.Errorf("the user's file holds %q", b)
	}
	if b, _ := os.ReadFile(target); string(b) != "new" {
		t.Errorf("target holds %q", b)
	}
}

// Every aside name taken by a file of the user's: Swap uses no name past the
// last of AsideNames, which the cleanup removes, and refuses.
func TestSwapWindowsAsideNamesBounded(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "topictree.exe")
	os.WriteFile(target, []byte("old"), 0o755)
	for _, a := range AsideNames(target) {
		os.WriteFile(a, []byte("my own notes"), 0o644)
	}
	staged, err := Stage(target, []byte("new"))
	if err != nil {
		t.Fatal(err)
	}
	if aside, err := Swap(staged, target); err == nil {
		t.Fatalf("swapped to %s past the last aside name", aside)
	}
	if b, _ := os.ReadFile(target); string(b) != "old" {
		t.Errorf("target holds %q", b)
	}
}
