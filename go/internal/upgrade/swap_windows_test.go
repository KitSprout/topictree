package upgrade

import (
	"errors"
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

// failRename makes the renames of the staged file onto target fail the first
// n times, and the put-backs of an aside onto target the first back times
// (all of them for a count < 0). It counts both.
func failRename(t *testing.T, staged, target string, n, back int) (in, putBack *int) {
	t.Helper()
	ins, backs := 0, 0
	rename = func(from, to string) error {
		switch {
		case from == staged && to == target:
			ins++
			if n < 0 || ins <= n {
				return errors.New("held by another program")
			}
		case to == target:
			backs++
			if back < 0 || backs <= back {
				return errors.New("held by another program")
			}
		}
		return os.Rename(from, to)
	}
	t.Cleanup(func() { rename = os.Rename })
	return &ins, &backs
}

// The staged program held for a moment, as a virus scanner does right after
// it ran: the rename onto the target is tried again, and the swap succeeds.
func TestSwapWindowsRetriesRenameIn(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "topictree.exe")
	os.WriteFile(target, []byte("old"), 0o755)
	staged, err := Stage(target, []byte("new"))
	if err != nil {
		t.Fatal(err)
	}
	calls, _ := failRename(t, staged, target, 2, 0)
	aside, err := Swap(staged, target)
	if err != nil || aside != target+".old" || *calls != 3 {
		t.Fatalf("Swap gave %q %v after %d tries", aside, err, *calls)
	}
	if b, _ := os.ReadFile(target); string(b) != "new" {
		t.Errorf("target holds %q", b)
	}
}

// The new program cannot be moved in and the old one cannot be put back:
// the error says so (ErrNotPutBack) and names the aside, which holds the
// old program; target is missing.
func TestSwapWindowsNotPutBack(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "topictree.exe")
	os.WriteFile(target, []byte("old"), 0o755)
	staged, err := Stage(target, []byte("new"))
	if err != nil {
		t.Fatal(err)
	}
	calls, backs := failRename(t, staged, target, -1, -1)
	aside, err := Swap(staged, target)
	if !errors.Is(err, ErrNotPutBack) || aside != target+".old" || *calls != 5 || *backs != 5 {
		t.Fatalf("Swap gave %q %v after %d tries and %d put-backs", aside, err, *calls, *backs)
	}
	if _, err := os.Lstat(target); err == nil {
		t.Error("target is there")
	}
	if b, _ := os.ReadFile(aside); string(b) != "old" {
		t.Errorf("aside holds %q", b)
	}
}

// The new program cannot be moved in, the old one is put back: a plain
// error, no aside, target the old program.
func TestSwapWindowsPutBack(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "topictree.exe")
	os.WriteFile(target, []byte("old"), 0o755)
	staged, err := Stage(target, []byte("new"))
	if err != nil {
		t.Fatal(err)
	}
	failRename(t, staged, target, -1, 0)
	aside, err := Swap(staged, target)
	if err == nil || errors.Is(err, ErrNotPutBack) || aside != "" {
		t.Fatalf("Swap gave %q %v", aside, err)
	}
	if b, _ := os.ReadFile(target); string(b) != "old" {
		t.Errorf("target holds %q", b)
	}
}

// The old program held for a moment when it is put back, as by the scanner
// that failed the move in: putting it back is tried again, and it succeeds.
func TestSwapWindowsRetriesPutBack(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "topictree.exe")
	os.WriteFile(target, []byte("old"), 0o755)
	staged, err := Stage(target, []byte("new"))
	if err != nil {
		t.Fatal(err)
	}
	_, backs := failRename(t, staged, target, -1, 2)
	aside, err := Swap(staged, target)
	if err == nil || errors.Is(err, ErrNotPutBack) || aside != "" || *backs != 3 {
		t.Fatalf("Swap gave %q %v after %d put-backs", aside, err, *backs)
	}
	if b, _ := os.ReadFile(target); string(b) != "old" {
		t.Errorf("target holds %q", b)
	}
}
