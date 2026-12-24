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

// A folder in <store>.worktrees that git does not list as a worktree of the
// store stops deinit: it may hold work that exists nowhere else.
func TestDeinitStopsOnAFolderGitDoesNotListAsAWorktree(t *testing.T) {
	const part = "which git does not list as a worktree of this store (it was moved or renamed, say): copy out what you want to keep, then delete it"
	t.Run("store moved with its worktrees", func(t *testing.T) {
		m, dir := deinitMachine(t)
		addWorktree(t, m, "wip")
		putUsageFile(t, filepath.Join(dir+".worktrees", "wip", "mine.md"), "mine\n")
		moved := filepath.Join(filepath.Dir(dir), "moved")
		if err := os.Rename(dir, moved); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(dir+".worktrees", moved+".worktrees"); err != nil {
			t.Fatal(err)
		}
		if out, errOut, code := m.run("", nil, "init", "--dir", moved, "--host", "nas", "--store", "main"); code != 0 {
			t.Fatalf("init gave %d:\n%s%s", code, out, errOut)
		}
		cfg := filepath.Join(m.configDir(), "config")
		before, _ := os.ReadFile(cfg)
		_, errOut, code := m.run("", nil, "deinit", "--store", "main")
		if code != 1 || !strings.Contains(errOut, "the folder "+filepath.Join(moved+".worktrees", "wip")+", "+part) {
			t.Fatalf("deinit gave %d:\n%s", code, errOut)
		}
		if after, _ := os.ReadFile(cfg); string(before) != string(after) {
			t.Errorf("the config file changed:\n%s\nto\n%s", before, after)
		}
	})
	t.Run("renamed by hand", func(t *testing.T) {
		m, dir := deinitMachine(t)
		addWorktree(t, m, "wip")
		putUsageFile(t, filepath.Join(dir+".worktrees", "wip", "mine.md"), "mine\n")
		if err := os.Rename(dir+".worktrees/wip", dir+".worktrees/other"); err != nil {
			t.Fatal(err)
		}
		_, errOut, code := m.run("", nil, "deinit", "--store", "main")
		if code != 1 || !strings.Contains(errOut, "the folder "+filepath.Join(dir+".worktrees", "other")+", "+part) {
			t.Fatalf("deinit gave %d:\n%s", code, errOut)
		}
		// the advice: copy out, then delete the folder; nothing is left that
		// git or the worktrees folder names, so deinit goes through
		if err := os.RemoveAll(dir + ".worktrees/other"); err != nil {
			t.Fatal(err)
		}
		takesOff(t, m)
	})
	t.Run("nothing to stop on", func(t *testing.T) {
		m, dir := deinitMachine(t)
		addWorktree(t, m, "wip")
		putUsageFile(t, filepath.Join(dir+".worktrees", ".DS_Store"), "x")
		if err := os.MkdirAll(dir+".worktrees/empty", 0o755); err != nil {
			t.Fatal(err)
		}
		takesOff(t, m)
	})
	t.Run("no worktrees folder", func(t *testing.T) {
		m, _ := deinitMachine(t)
		takesOff(t, m)
	})
	t.Run("a worktree below a folder", func(t *testing.T) {
		m, dir := deinitMachine(t)
		addWorktree(t, m, "wip")
		if err := os.MkdirAll(dir+".worktrees/group", 0o755); err != nil {
			t.Fatal(err)
		}
		m.git("-C", dir, "worktree", "move", dir+".worktrees/wip", dir+".worktrees/group/wip")
		takesOff(t, m)
	})
	t.Run("the worktrees folder cannot be read", func(t *testing.T) {
		skipNoModes(t)
		m, dir := deinitMachine(t)
		if err := os.MkdirAll(dir+".worktrees", 0o755); err != nil {
			t.Fatal(err)
		}
		modeZero(t, dir+".worktrees")
		refusesDeinit(t, m, "the folder "+dir+".worktrees, which cannot be read (")
	})
	t.Run("the worktrees folder cannot be searched", func(t *testing.T) {
		skipNoModes(t)
		m, dir := deinitMachine(t)
		putUsageFile(t, filepath.Join(dir+".worktrees", "odd", "a"), "x")
		if err := os.Chmod(dir+".worktrees", 0o444); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir+".worktrees", 0o755) })
		refusesDeinit(t, m, "the folder "+filepath.Join(dir+".worktrees", "odd")+", which cannot be read (")
	})
	t.Run("a folder in it cannot be read", func(t *testing.T) {
		skipNoModes(t)
		m, dir := deinitMachine(t)
		putUsageFile(t, filepath.Join(dir+".worktrees", "odd", "a"), "x")
		modeZero(t, filepath.Join(dir+".worktrees", "odd"))
		refusesDeinit(t, m, "the folder "+filepath.Join(dir+".worktrees", "odd")+", which cannot be read (")
	})
}
