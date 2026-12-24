package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const heldEnd = "topictree status and topictree worktree list show them: push, confirm or discard, redo and drop, or check in each first."

// untoldEnd is what the message says to do about the parts that cannot be told.
func untoldEnd(dir string) string {
	return "Make each readable, or copy out what you want to keep from the store folder and from " + dir + ".worktrees and move the store folder aside; then run topictree deinit again. Nothing changed."
}

// deinitMessage runs deinit of the store main and returns what it said on the
// error stream, wanting it stopped.
func deinitMessage(t *testing.T, m *usageMachine) string {
	t.Helper()
	_, errOut, code := m.run("", nil, "deinit", "--store", "main")
	if code != 1 {
		t.Fatalf("deinit gave %d, want 1:\n%s", code, errOut)
	}
	return strings.TrimPrefix(strings.TrimSpace(errOut), "topictree: ")
}

// What is held (counted work) and what cannot be told are two lists, and the
// closing words follow: the advice to push, confirm or check in belongs to the
// first only.
func TestDeinitSaysWhatIsHeldAndWhatCannotBeTold(t *testing.T) {
	const what = "store main is not taken off this machine yet: "
	t.Run("held only", func(t *testing.T) {
		m, dir := deinitMachine(t)
		putUsageFile(t, filepath.Join(dir, "mine.md"), "mine\n")
		want := what + "its store folder holds uncommitted changes in the store folder, which deleting the folder would lose. " + heldEnd + " Nothing changed."
		if got := deinitMessage(t, m); got != want {
			t.Errorf("got:\n%s\nwant:\n%s", got, want)
		}
	})
	t.Run("untold only", func(t *testing.T) {
		m, dir := deinitMachine(t)
		if err := os.WriteFile(filepath.Join(dir, ".git", "refs", "heads", "stray"), []byte("garbage\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		got := deinitMessage(t, m)
		pre := what + "what deleting its folders would lose cannot be told because of branches that cannot be read ("
		if !strings.HasPrefix(got, pre) || !strings.HasSuffix(got, "). "+untoldEnd(dir)) || strings.Contains(got, heldEnd) {
			t.Errorf("got:\n%s", got)
		}
	})
	t.Run("both", func(t *testing.T) {
		m, dir := deinitMachine(t)
		putUsageFile(t, filepath.Join(dir, "mine.md"), "mine\n")
		if err := os.WriteFile(filepath.Join(dir, ".git", "refs", "heads", "stray"), []byte("garbage\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		got := deinitMessage(t, m)
		pre := what + "its store folder holds uncommitted changes in the store folder, which deleting the folder would lose. " + heldEnd + " What else would be lost cannot be told because of branches that cannot be read ("
		if !strings.HasPrefix(got, pre) || !strings.HasSuffix(got, "). "+untoldEnd(dir)) || strings.Count(got, "Nothing changed.") != 1 {
			t.Errorf("got:\n%s", got)
		}
	})
	t.Run("store folder that cannot be read", func(t *testing.T) {
		m, dir := deinitMachine(t)
		if err := os.Remove(filepath.Join(dir, ".git", "HEAD")); err != nil {
			t.Fatal(err)
		}
		got := deinitMessage(t, m)
		if !strings.HasSuffix(got, "Make it readable first, or, where that cannot be done, copy out what you want to keep, move the folder aside and run topictree deinit again. Nothing changed.") {
			t.Errorf("got:\n%s", got)
		}
	})
}

// The advice for what cannot be told works: with the store folder moved aside,
// deinit goes through.
func TestDeinitFollowsItsOwnAdviceForWhatCannotBeTold(t *testing.T) {
	states := map[string]func(t *testing.T, m *usageMachine, dir string){
		"untracked folder git cannot open": func(t *testing.T, m *usageMachine, dir string) {
			skipNoModes(t)
			putUsageFile(t, filepath.Join(dir, "notes", "a.md"), "mine\n")
			modeZero(t, filepath.Join(dir, "notes"))
		},
		"broken branch ref": func(t *testing.T, m *usageMachine, dir string) {
			if err := os.WriteFile(filepath.Join(dir, ".git", "refs", "heads", "stray"), []byte("garbage\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"HEAD missing": func(t *testing.T, m *usageMachine, dir string) {
			if err := os.Remove(filepath.Join(dir, ".git", "HEAD")); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, damage := range states {
		t.Run(name, func(t *testing.T) {
			m, dir := deinitMachine(t)
			damage(t, m, dir)
			_, errOut, code := m.run("", nil, "deinit", "--store", "main")
			if code != 1 || !strings.Contains(errOut, "move") {
				t.Fatalf("deinit gave %d:\n%s", code, errOut)
			}
			aside := dir + ".aside"
			if err := os.Rename(dir, aside); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(filepath.Join(aside, "notes"), 0o755) })
			takesOff(t, m)
		})
	}
}
