package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// deinitMachine is a machine with one store, main, for deinit to take off.
func deinitMachine(t *testing.T) (m *usageMachine, dir string) {
	t.Helper()
	m = newUsageMachine(t)
	dir = m.store("main", nil)
	return m, dir
}

func skipNoModes(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("a folder mode 000 is read all the same here")
	}
}

// refusesDeinit runs deinit and wants it stopped with part in its message,
// the config file as it was.
func refusesDeinit(t *testing.T, m *usageMachine, part string) {
	t.Helper()
	cfg := filepath.Join(m.configDir(), "config")
	before, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	out, errOut, code := m.run("", nil, "deinit", "--store", "main")
	if code != 1 || !strings.Contains(errOut, part) || !strings.Contains(errOut, "Nothing changed.") {
		t.Errorf("deinit gave %d, want 1 with %q:\n%s%s", code, part, out, errOut)
	}
	after, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Errorf("the config file changed:\n%s\nto\n%s", before, after)
	}
}

func modeZero(t *testing.T, p string) {
	t.Helper()
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(p, 0o755) })
}

func TestDeinitStopsOnWhatItCannotRead(t *testing.T) {
	t.Run("proposals", func(t *testing.T) {
		skipNoModes(t)
		m, dir := deinitMachine(t)
		p := filepath.Join(dir, ".git", "topictree", "proposals")
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		modeZero(t, p)
		refusesDeinit(t, m, "proposals that cannot be read (")
	})
	t.Run("set-aside folder", func(t *testing.T) {
		skipNoModes(t)
		m, dir := deinitMachine(t)
		p := filepath.Join(dir, ".git", "topictree", "aside")
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		modeZero(t, p)
		refusesDeinit(t, m, "versions set aside that cannot be read (")
	})
	t.Run("one set-aside entry", func(t *testing.T) {
		m, dir := deinitMachine(t)
		p := filepath.Join(dir, ".git", "topictree", "aside")
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "3"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		refusesDeinit(t, m, "versions set aside that cannot be read (")
	})
	t.Run("status fails", func(t *testing.T) {
		m, dir := deinitMachine(t)
		if err := os.WriteFile(filepath.Join(dir, ".git", "index"), []byte("not an index"), 0o644); err != nil {
			t.Fatal(err)
		}
		refusesDeinit(t, m, "changes that cannot be looked at (")
	})
	t.Run("no remote branch", func(t *testing.T) {
		m, dir := deinitMachine(t)
		m.git("-C", dir, "update-ref", "-d", "refs/remotes/origin/dev")
		refusesDeinit(t, m, "commits whose number not pushed is unknown (no origin/dev)")
	})
	t.Run("worktree index", func(t *testing.T) {
		m, dir := deinitMachine(t)
		if out, errOut, code := m.run("", nil, "worktree", "add", "wip"); code != 0 {
			t.Fatalf("worktree add gave %d:\n%s%s", code, out, errOut)
		}
		ents, err := os.ReadDir(filepath.Join(dir, ".git", "worktrees"))
		if err != nil || len(ents) != 1 {
			t.Fatalf("worktree records: %v %v", ents, err)
		}
		idx := filepath.Join(dir, ".git", "worktrees", ents[0].Name(), "index")
		if err := os.WriteFile(idx, []byte("not an index"), 0o644); err != nil {
			t.Fatal(err)
		}
		refusesDeinit(t, m, "worktree wip, whose state cannot be read (")
	})
	t.Run("branch", func(t *testing.T) {
		m, dir := deinitMachine(t)
		ref := filepath.Join(dir, ".git", "refs", "heads", "stray")
		if err := os.WriteFile(ref, []byte("1111111111111111111111111111111111111111\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		out, errOut, code := m.run("", nil, "deinit", "--store", "main")
		if code != 1 || !strings.Contains(errOut, "stray") || !strings.Contains(errOut, "cannot be read") {
			t.Errorf("deinit gave %d:\n%s%s", code, out, errOut)
		}
	})
	t.Run("store folder", func(t *testing.T) {
		skipNoModes(t)
		m, dir := deinitMachine(t)
		modeZero(t, dir)
		refusesDeinit(t, m, "its store folder "+dir+" cannot be read (")
	})
	t.Run("git config", func(t *testing.T) {
		skipNoModes(t)
		m, dir := deinitMachine(t)
		cfg := filepath.Join(dir, ".git", "config")
		modeZero(t, cfg)
		refusesDeinit(t, m, "its store folder "+dir+" cannot be read (")
	})
}

// A store whose state is all readable is taken off as before: with no
// worktree, with a worktree that holds nothing, and with its folder gone or
// holding no store folder.
func TestDeinitGoesOnWhenNothingIsUnread(t *testing.T) {
	t.Run("no worktrees", func(t *testing.T) {
		m, _ := deinitMachine(t)
		if out, errOut, code := m.run("", nil, "deinit", "--store", "main"); code != 0 {
			t.Fatalf("deinit gave %d:\n%s%s", code, out, errOut)
		}
	})
	t.Run("a clean worktree", func(t *testing.T) {
		m, _ := deinitMachine(t)
		if out, errOut, code := m.run("", nil, "worktree", "add", "wip"); code != 0 {
			t.Fatalf("worktree add gave %d:\n%s%s", code, out, errOut)
		}
		if out, errOut, code := m.run("", nil, "deinit", "--store", "main"); code != 0 {
			t.Fatalf("deinit gave %d:\n%s%s", code, out, errOut)
		}
	})
	t.Run("a worktree whose folder is gone", func(t *testing.T) {
		m, dir := deinitMachine(t)
		if out, errOut, code := m.run("", nil, "worktree", "add", "wip"); code != 0 {
			t.Fatalf("worktree add gave %d:\n%s%s", code, out, errOut)
		}
		if err := os.RemoveAll(dir + ".worktrees"); err != nil {
			t.Fatal(err)
		}
		if out, errOut, code := m.run("", nil, "deinit", "--store", "main"); code != 0 {
			t.Fatalf("deinit gave %d:\n%s%s", code, out, errOut)
		}
	})
	t.Run("folder gone", func(t *testing.T) {
		m, dir := deinitMachine(t)
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		out, errOut, code := m.run("", nil, "deinit", "--store", "main")
		if code != 0 || !strings.Contains(out, "is gone already") {
			t.Fatalf("deinit gave %d:\n%s%s", code, out, errOut)
		}
	})
	t.Run("folder without a store folder", func(t *testing.T) {
		m, dir := deinitMachine(t)
		if err := os.RemoveAll(filepath.Join(dir, ".git")); err != nil {
			t.Fatal(err)
		}
		out, errOut, code := m.run("", nil, "deinit", "--store", "main")
		if code != 0 || !strings.Contains(out, "is gone already") {
			t.Fatalf("deinit gave %d:\n%s%s", code, out, errOut)
		}
	})
}

// A worktree whose folder was deleted leaves its branch in the store folder:
// with commits on no branch of the remote, deleting the store folder loses
// them.
func TestDeinitCountsTheBranchOfAGoneWorktree(t *testing.T) {
	m, dir := deinitMachine(t)
	if out, errOut, code := m.run("", nil, "worktree", "add", "wip"); code != 0 {
		t.Fatalf("worktree add gave %d:\n%s%s", code, out, errOut)
	}
	wt := dir + ".worktrees/wip"
	m.git("-C", wt, "-c", "user.name=a", "-c", "user.email=a@example.invalid", "commit", "-q", "--allow-empty", "-m", "work")
	if err := os.RemoveAll(dir + ".worktrees"); err != nil {
		t.Fatal(err)
	}
	refusesDeinit(t, m, "branch nas/wip has 1 commit(s) on no branch of the remote")
}

// An interrupted write's journal, or a sync's mark, that cannot be read stops
// deinit: whether one is waiting is not known.
func TestDeinitStopsOnAMarkItCannotRead(t *testing.T) {
	for _, name := range []string{"journal"} {
		t.Run(name, func(t *testing.T) {
			skipNoModes(t)
			m, dir := deinitMachine(t)
			p := filepath.Join(dir, ".git", "topictree", name)
			if err := os.WriteFile(p, []byte("x\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			modeZero(t, p)
			refusesDeinit(t, m, "an interrupted write or sync that cannot be told (")
		})
	}
}

// A store reached through a link, with worktrees that are clean, locked or
// listed by git as prunable with their folder there, is taken off as before.
func TestDeinitGoesOnWithWorktreesOfAnyKind(t *testing.T) {
	m := newUsageMachine(t)
	real := filepath.Join(m.root, "real")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(m.root, "linked")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("no symbolic link here")
	}
	bare := filepath.Join(m.root, "remotes", "l.git")
	seed := filepath.Join(m.root, "remotes", "l.seed")
	m.git("init", "-q", "--bare", "-b", "dev", bare)
	m.git("init", "-q", "-b", "dev", seed)
	putUsageFile(t, filepath.Join(seed, "topictree.yaml"), "format: 3\nowners: [owner@example.com]\nname: main\npaths:\n  'records/': {kind: record}\n")
	putUsageFile(t, filepath.Join(seed, "topics/home.md"), "# Home\n")
	m.git("-C", seed, "add", "-A")
	m.git("-C", seed, "-c", "user.name=seed", "-c", "user.email=seed@example.invalid", "commit", "-q", "-m", "seed")
	m.git("-C", seed, "push", "-q", bare, "dev")
	dir := filepath.Join(link, "store")
	if out, errOut, code := m.run("", nil, "init", "--dir", dir, "--host", "nas", "--remote", bare, "--branch", "dev"); code != 0 {
		t.Fatalf("init gave %d:\n%s%s", code, out, errOut)
	}
	for _, n := range []string{"clean", "locked", "stale"} {
		if out, errOut, code := m.run("", nil, "worktree", "add", n); code != 0 {
			t.Fatalf("worktree add %s gave %d:\n%s%s", n, code, out, errOut)
		}
	}
	m.git("-C", dir, "worktree", "lock", dir+".worktrees/locked")
	// its folder stays, but no git folder is named in it any more
	if err := os.Remove(dir + ".worktrees/stale/.git"); err != nil {
		t.Fatal(err)
	}
	listed, _ := exec.Command("git", "-C", dir, "worktree", "list", "--porcelain").Output()
	t.Logf("git lists:\n%s", listed)
	if out, errOut, code := m.run("", nil, "deinit", "--store", "main"); code != 0 {
		t.Fatalf("deinit gave %d:\n%s%s", code, out, errOut)
	}
}
