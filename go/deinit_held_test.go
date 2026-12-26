package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const heldEnd = "topictree status and topictree worktree list show all but a stash: push, confirm or discard, redo and drop, or check in each first."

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

// stashIn puts a change of a tracked file into a git stash of the repository
// that folder belongs to.
func stashIn(t *testing.T, m *usageMachine, folder string, change ...string) {
	t.Helper()
	text := "changed"
	if len(change) > 0 {
		text = change[0]
	}
	putUsageFile(t, filepath.Join(folder, "topics", "home.md"), "# Home\n"+text+"\n")
	m.git("-C", folder, "-c", "user.name=a", "-c", "user.email=a@example.invalid", "stash", "push", "-q")
}

// A git stash holds work nowhere else has, and deleting the store folder loses
// it: one made in the store folder and one made in a worktree each stop
// deinit, counted with the others, and the closing advice says it is not
// shown by status or worktree list.
func TestDeinitStopsOnAGitStash(t *testing.T) {
	for _, where := range []string{"store folder", "worktree"} {
		t.Run(where, func(t *testing.T) {
			m, dir := deinitMachine(t)
			folder := dir
			if where == "worktree" {
				addWorktree(t, m, "wip")
				folder = dir + ".worktrees/wip"
			}
			stashIn(t, m, folder)
			got := deinitMessage(t, m)
			want := "store main is not taken off this machine yet: its store folder holds 1 git stash(es) (git -C " + shellWords([]string{dir}) + " stash list shows them; the user applies each, checks it in and then drops it, or drops it at once), which deleting the folder would lose. " + heldEnd + " Nothing changed."
			if got != want {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

// The two lines deinit ends with say what it did not look at, and which
// folders are left: one where the store folder is there, one where none that
// topictree set up is.
func TestDeinitClosingLinesSayWhatWasNotLookedAt(t *testing.T) {
	t.Run("store folder there", func(t *testing.T) {
		m, dir := deinitMachine(t)
		out, errOut, code := m.run("", nil, "deinit", "--store", "main")
		if code != 0 {
			t.Fatalf("deinit gave %d:\n%s%s", code, out, errOut)
		}
		want := "  look first at what was not looked at: files git ignores, files put in " + dir + ".worktrees by hand, and commits made on no branch in a worktree whose folder is gone (git -C " + shellWords([]string{dir}) + " worktree list marks it prunable or locked, until git clears its record away; git -C " + shellWords([]string{dir}) + " fsck then names them as dangling commits); topictree no longer uses " + dir + ", " + dir + ".worktrees and " + dir + ".key: delete them, where they are there, once nothing in them is missed, and before this machine leaves your hands;"
		if !strings.Contains(out, want+"\n") {
			t.Errorf("want the line:\n%s\nin:\n%s", want, out)
		}
	})
	t.Run("no store folder", func(t *testing.T) {
		m, dir := deinitMachine(t)
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		out, errOut, code := m.run("", nil, "deinit", "--store", "main")
		if code != 0 {
			t.Fatalf("deinit gave %d:\n%s%s", code, out, errOut)
		}
		want := "  no store folder topictree set up is at " + dir + ", so nothing there or in " + dir + ".worktrees was looked at: copy out what you want to keep, then delete what is left of the store there, and " + dir + ".key where it is there;"
		if !strings.Contains(out, want+"\n") {
			t.Errorf("want the line:\n%s\nin:\n%s", want, out)
		}
	})
}

// The way out the message names works step by step: git keeps a stash that
// was applied, so after the apply and the check-in deinit still names it, and
// only the drop lets the store come off.
func TestDeinitStashWayOutEndsWithTheDrop(t *testing.T) {
	m, dir := deinitMachine(t)
	stashIn(t, m, dir)
	const way = "stash list shows them; the user applies each, checks it in and then drops it, or drops it at once)"
	if got := deinitMessage(t, m); !strings.Contains(got, way) {
		t.Fatalf("got:\n%s", got)
	}
	m.git("-C", dir, "stash", "apply", "-q")
	if out, errOut, code := m.run("", nil, "checkin", "topics/home.md", "--why", "the stashed change"); code != 0 {
		t.Fatalf("checkin gave %d:\n%s%s", code, out, errOut)
	}
	if got := deinitMessage(t, m); !strings.Contains(got, "1 git stash(es) (") {
		t.Errorf("an applied stash is still there, and deinit should say so:\n%s", got)
	}
	m.git("-C", dir, "stash", "drop", "-q")
	if out, errOut, code := m.run("", nil, "deinit", "--store", "main"); code != 0 {
		t.Errorf("deinit after the drop gave %d:\n%s%s", code, out, errOut)
	}
}

// Two stashes are counted as two.
func TestDeinitCountsEachGitStash(t *testing.T) {
	m, dir := deinitMachine(t)
	stashIn(t, m, dir, "first")
	stashIn(t, m, dir, "second")
	if got := deinitMessage(t, m); !strings.Contains(got, "holds 2 git stash(es) (") {
		t.Errorf("got:\n%s", got)
	}
}

// A store folder whose path holds a space and a quote has it quoted in the
// command the message names.
func TestDeinitQuotesTheStoreFolderOfAStash(t *testing.T) {
	m := newUsageMachine(t)
	bare := filepath.Join(m.root, "remotes", "q.git")
	seed := filepath.Join(m.root, "remotes", "q.seed")
	m.git("init", "-q", "--bare", "-b", "dev", bare)
	m.git("init", "-q", "-b", "dev", seed)
	putUsageFile(t, filepath.Join(seed, "topictree.yaml"), "format: 3\nowners: [owner@example.com]\nname: main\npaths:\n  'records/': {kind: record}\n")
	putUsageFile(t, filepath.Join(seed, "topics/home.md"), "# Home\n")
	m.git("-C", seed, "add", "-A")
	m.git("-C", seed, "-c", "user.name=seed", "-c", "user.email=seed@example.invalid", "commit", "-q", "-m", "seed")
	m.git("-C", seed, "push", "-q", bare, "dev")
	dir := filepath.Join(m.root, "my stores", "it's")
	if out, errOut, code := m.run("", nil, "init", "--dir", dir, "--host", "nas", "--remote", bare, "--branch", "dev"); code != 0 {
		t.Fatalf("init gave %d:\n%s%s", code, out, errOut)
	}
	stashIn(t, m, dir)
	want := "git -C '" + strings.ReplaceAll(dir, "'", `'\''`) + "' stash list shows them"
	if got := deinitMessage(t, m); !strings.Contains(got, want) {
		t.Errorf("want %q in:\n%s", want, got)
	}
}

// A gone worktree that was locked is shown by git as locked, not prunable: the
// closing line names both words, and git's list holds the one it names.
func TestDeinitClosingLineFitsALockedWorktree(t *testing.T) {
	m, dir := deinitMachine(t)
	look := dir + ".worktrees/look"
	m.git("-C", dir, "worktree", "add", "-q", "--lock", "--detach", look)
	putUsageFile(t, filepath.Join(look, "topics", "home.md"), "# Home\nlost\n")
	m.git("-C", look, "-c", "user.name=a", "-c", "user.email=a@example.invalid", "commit", "-q", "-a", "-m", "lost", "--no-verify")
	if err := os.RemoveAll(look); err != nil {
		t.Fatal(err)
	}
	if list := m.gitOut("-C", dir, "worktree", "list"); !strings.Contains(list, "locked") {
		t.Fatalf("git worktree list does not say locked:\n%s", list)
	}
	out, errOut, code := m.run("", nil, "deinit", "--store", "main")
	if code != 0 || !strings.Contains(out, "worktree list marks it prunable or locked, until git clears its record away;") {
		t.Fatalf("deinit gave %d:\n%s%s", code, out, errOut)
	}
}

// Once git has cleared the record of such a worktree away (newer gits do it by
// themselves), its list shows nothing: git fsck, which the closing line names,
// still names the commit.
func TestDeinitClosingLineFitsAWorktreeGitForgot(t *testing.T) {
	m, dir := deinitMachine(t)
	look := dir + ".worktrees/look"
	m.git("-C", dir, "worktree", "add", "-q", "--detach", look)
	m.git("-C", look, "-c", "user.name=a", "-c", "user.email=a@example.invalid", "commit", "-q", "--allow-empty", "-m", "lost", "--no-verify")
	lost := strings.TrimSpace(m.gitOut("-C", look, "rev-parse", "HEAD"))
	if err := os.RemoveAll(look); err != nil {
		t.Fatal(err)
	}
	m.git("-C", dir, "worktree", "prune", "--expire", "now")
	if list := m.gitOut("-C", dir, "worktree", "list"); strings.Contains(list, "look") {
		t.Fatalf("git still lists the worktree:\n%s", list)
	}
	out, errOut, code := m.run("", nil, "deinit", "--store", "main")
	if code != 0 || !strings.Contains(out, "git -C "+shellWords([]string{dir})+" fsck then names them as dangling commits)") {
		t.Fatalf("deinit gave %d:\n%s%s", code, out, errOut)
	}
	if got := m.gitOut("-C", dir, "fsck"); !strings.Contains(got, "dangling commit "+lost) {
		t.Errorf("git fsck does not name %s:\n%s", lost, got)
	}
}
