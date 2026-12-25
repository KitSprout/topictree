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
		if code != 1 || !strings.Contains(errOut, "branch stray, whose state cannot be read (fatal: bad object refs/heads/stray)") {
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
		if code != 0 || !strings.Contains(out, "no store folder topictree set up is at ") {
			t.Fatalf("deinit gave %d:\n%s%s", code, out, errOut)
		}
	})
	t.Run("folder without a store folder", func(t *testing.T) {
		m, dir := deinitMachine(t)
		if err := os.RemoveAll(filepath.Join(dir, ".git")); err != nil {
			t.Fatal(err)
		}
		out, errOut, code := m.run("", nil, "deinit", "--store", "main")
		if code != 0 || !strings.Contains(out, "no store folder topictree set up is at ") {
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
	skipNoModes(t)
	m, dir := deinitMachine(t)
	p := filepath.Join(dir, ".git", "topictree", "journal")
	if err := os.WriteFile(p, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	modeZero(t, p)
	refusesDeinit(t, m, "an interrupted write or sync that cannot be told (")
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

// commitTwiceDroppingTheFirst makes two commits in folder and removes the
// first one's object, so that walking the history from the second fails.
func commitTwiceDroppingTheFirst(t *testing.T, m *usageMachine, folder string) {
	t.Helper()
	commit := func(msg string) string {
		m.git("-C", folder, "-c", "user.name=a", "-c", "user.email=a@example.invalid", "commit", "-q", "--allow-empty", "-m", msg)
		out, err := exec.Command("git", "-C", folder, "rev-parse", "HEAD").Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	first := commit("one")
	commit("two")
	gd, err := exec.Command("git", "-C", folder, "rev-parse", "--git-common-dir").Output()
	if err != nil {
		t.Fatal(err)
	}
	g := strings.TrimSpace(string(gd))
	if !filepath.IsAbs(g) {
		g = filepath.Join(folder, g)
	}
	obj := filepath.Join(g, "objects", first[:2], first[2:])
	if err := os.Chmod(obj, 0o644); err == nil {
		_ = os.Remove(obj)
	}
	if _, err := os.Stat(obj); err == nil {
		t.Fatalf("object %s stays", obj)
	}
}

// What git leaves out with a good exit, and what an error of a call hides,
// stops deinit too.
func TestDeinitStopsOnWhatGitLeavesOut(t *testing.T) {
	t.Run("untracked folder git cannot open", func(t *testing.T) {
		skipNoModes(t)
		m, dir := deinitMachine(t)
		putUsageFile(t, filepath.Join(dir, "notes", "a.md"), "mine\n")
		modeZero(t, filepath.Join(dir, "notes"))
		refusesDeinit(t, m, "changes that cannot be looked at (")
	})
	t.Run("untracked folder git cannot open in a worktree", func(t *testing.T) {
		skipNoModes(t)
		m, dir := deinitMachine(t)
		if out, errOut, code := m.run("", nil, "worktree", "add", "wip"); code != 0 {
			t.Fatalf("worktree add gave %d:\n%s%s", code, out, errOut)
		}
		putUsageFile(t, filepath.Join(dir+".worktrees", "wip", "notes", "a.md"), "mine\n")
		modeZero(t, filepath.Join(dir+".worktrees", "wip", "notes"))
		refusesDeinit(t, m, "worktree wip, whose state cannot be read (")
	})
	t.Run("a ref git ignores", func(t *testing.T) {
		m, dir := deinitMachine(t)
		if err := os.WriteFile(filepath.Join(dir, ".git", "refs", "heads", "stray"), []byte("garbage\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		refusesDeinit(t, m, "branches that cannot be read (")
	})
	t.Run("a refs folder that cannot be read", func(t *testing.T) {
		skipNoModes(t)
		m, dir := deinitMachine(t)
		p := filepath.Join(dir, ".git", "refs", "heads", "x")
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		modeZero(t, p)
		refusesDeinit(t, m, "branches that cannot be read (")
	})
	for name, change := range map[string]func(t *testing.T, gitdir string){
		"gitdir file mode 000": func(t *testing.T, gd string) { modeZero(t, filepath.Join(gd, "gitdir")) },
		"gitdir file missing":  func(t *testing.T, gd string) { _ = os.Remove(filepath.Join(gd, "gitdir")) },
		"gitdir file garbage": func(t *testing.T, gd string) {
			if err := os.WriteFile(filepath.Join(gd, "gitdir"), []byte("garbage\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"record folder mode 000": func(t *testing.T, gd string) { modeZero(t, gd) },
	} {
		t.Run("worktree record, "+name, func(t *testing.T) {
			skipNoModes(t)
			m, dir := deinitMachine(t)
			if out, errOut, code := m.run("", nil, "worktree", "add", "wip"); code != 0 {
				t.Fatalf("worktree add gave %d:\n%s%s", code, out, errOut)
			}
			putUsageFile(t, filepath.Join(dir+".worktrees", "wip", "mine.md"), "mine\n")
			ents, err := os.ReadDir(filepath.Join(dir, ".git", "worktrees"))
			if err != nil || len(ents) != 1 {
				t.Fatalf("records: %v %v", ents, err)
			}
			change(t, filepath.Join(dir, ".git", "worktrees", ents[0].Name()))
			refusesDeinit(t, m, "worktree ")
		})
	}
	t.Run("worktrees folder mode 000", func(t *testing.T) {
		skipNoModes(t)
		m, dir := deinitMachine(t)
		if out, errOut, code := m.run("", nil, "worktree", "add", "wip"); code != 0 {
			t.Fatalf("worktree add gave %d:\n%s%s", code, out, errOut)
		}
		modeZero(t, filepath.Join(dir, ".git", "worktrees"))
		refusesDeinit(t, m, "worktree")
	})
	t.Run("worktree folder cannot be looked at", func(t *testing.T) {
		skipNoModes(t)
		m, dir := deinitMachine(t)
		if out, errOut, code := m.run("", nil, "worktree", "add", "wip"); code != 0 {
			t.Fatalf("worktree add gave %d:\n%s%s", code, out, errOut)
		}
		modeZero(t, dir+".worktrees")
		refusesDeinit(t, m, "worktree wip, whose state cannot be read (")
	})
	t.Run("pull-request records", func(t *testing.T) {
		skipNoModes(t)
		m, dir := deinitMachine(t)
		p := filepath.Join(dir, ".git", "topictree", "pr")
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		modeZero(t, p)
		refusesDeinit(t, m, "pull-request branches that cannot be read (")
	})
	t.Run("history that cannot be walked", func(t *testing.T) {
		m, dir := deinitMachine(t)
		commitTwiceDroppingTheFirst(t, m, dir)
		refusesDeinit(t, m, "commits whose number not pushed is unknown (")
	})
	t.Run("history of a worktree that cannot be walked", func(t *testing.T) {
		m, dir := deinitMachine(t)
		if out, errOut, code := m.run("", nil, "worktree", "add", "wip"); code != 0 {
			t.Fatalf("worktree add gave %d:\n%s%s", code, out, errOut)
		}
		commitTwiceDroppingTheFirst(t, m, dir+".worktrees/wip")
		refusesDeinit(t, m, "worktree wip, whose state cannot be read (")
	})
	t.Run("a folder above the store folder", func(t *testing.T) {
		skipNoModes(t)
		m, dir := deinitMachine(t)
		modeZero(t, filepath.Dir(dir))
		refusesDeinit(t, m, "its store folder "+dir+" cannot be read (")
	})
	t.Run("the store folder inside another repository", func(t *testing.T) {
		skipNoModes(t)
		m, dir := deinitMachine(t)
		m.git("init", "-q", filepath.Join(m.root, "stores"))
		modeZero(t, filepath.Join(dir, ".git"))
		refusesDeinit(t, m, "its store folder "+dir+" cannot be read (")
	})
	t.Run("the journal's folder", func(t *testing.T) {
		skipNoModes(t)
		m, dir := deinitMachine(t)
		modeZero(t, filepath.Join(dir, ".git", "topictree"))
		refusesDeinit(t, m, "an interrupted write or sync that cannot be told (")
	})
}

// A store path that is a plain file, or lies below one, holds no store folder:
// deinit goes on as it did.
func TestDeinitGoesOnWhereAFileStands(t *testing.T) {
	for _, below := range []bool{false, true} {
		m, dir := deinitMachine(t)
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		file := dir
		if below {
			file = filepath.Dir(dir)
			if err := os.RemoveAll(file); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, errOut, code := m.run("", nil, "deinit", "--store", "main"); code != 0 {
			t.Fatalf("deinit (file below: %v) gave %d:\n%s%s", below, code, out, errOut)
		}
	}
}

// A folder whose .git is a file, or whose repository is no store folder, is
// taken as it was: deinit goes on.
func TestDeinitGoesOnWhereNoStoreFolderStands(t *testing.T) {
	for _, name := range []string{"git file", "repository without the store key"} {
		t.Run(name, func(t *testing.T) {
			m, dir := deinitMachine(t)
			if err := os.RemoveAll(filepath.Join(dir, ".git")); err != nil {
				t.Fatal(err)
			}
			if name == "git file" {
				if err := os.WriteFile(filepath.Join(dir, ".git"), []byte("gitdir: elsewhere\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			} else {
				m.git("init", "-q", dir)
			}
			out, errOut, code := m.run("", nil, "deinit", "--store", "main")
			if code != 0 || !strings.Contains(out, "no store folder topictree set up is at ") {
				t.Fatalf("deinit gave %d:\n%s%s", code, out, errOut)
			}
		})
	}
}

func addWorktree(t *testing.T, m *usageMachine, name string) {
	t.Helper()
	if out, errOut, code := m.run("", nil, "worktree", "add", name); code != 0 {
		t.Fatalf("worktree add gave %d:\n%s%s", code, out, errOut)
	}
}

func takesOff(t *testing.T, m *usageMachine, more ...string) {
	t.Helper()
	if out, errOut, code := m.run("", more, "deinit", "--store", "main"); code != 0 {
		t.Fatalf("deinit gave %d:\n%s%s", code, out, errOut)
	}
}

// A clean store whose path is spelled otherwise than git spells it, or whose
// .git is a link, is taken off: the store folder is not a worktree with no
// record.
func TestDeinitTakesOffAStoreGitNamesOtherwise(t *testing.T) {
	for _, withWorktree := range []bool{false, true} {
		suffix := map[bool]string{false: " without a worktree", true: " with a clean worktree"}[withWorktree]
		t.Run(".git a link"+suffix, func(t *testing.T) {
			m, dir := deinitMachine(t)
			if withWorktree {
				addWorktree(t, m, "wip")
			}
			real := dir + ".gitreal"
			if err := os.Rename(filepath.Join(dir, ".git"), real); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(real, filepath.Join(dir, ".git")); err != nil {
				t.Skip("no symbolic link here")
			}
			takesOff(t, m)
		})
		t.Run("another letter case"+suffix, func(t *testing.T) {
			m, dir := deinitMachine(t)
			other := filepath.Join(filepath.Dir(filepath.Dir(dir)), "STORES", filepath.Base(dir))
			if _, err := os.Stat(other); err != nil {
				t.Skip("this file system tells the cases apart")
			}
			if withWorktree {
				addWorktree(t, m, "wip")
			}
			cfg := filepath.Join(m.configDir(), "config")
			b, err := os.ReadFile(cfg)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(b), "folder = "+dir) {
				t.Fatalf("no folder line in:\n%s", b)
			}
			if err := os.WriteFile(cfg, []byte(strings.Replace(string(b), "folder = "+dir, "folder = "+other, 1)), 0o600); err != nil {
				t.Fatal(err)
			}
			takesOff(t, m)
		})
	}
}

func TestDeinitStopsOnARefGitRejects(t *testing.T) {
	m, dir := deinitMachine(t)
	head, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "refs", "heads", "stray 2"), head, 0o644); err != nil {
		t.Fatal(err)
	}
	refusesDeinit(t, m, "branches that cannot be read (warning: ignoring ref with broken name")
}

// For a store another user owns, the reason is git's own.
func TestDeinitNamesGitsOwnershipReason(t *testing.T) {
	m, dir := deinitMachine(t)
	env := []string{"GIT_TEST_ASSUME_DIFFERENT_OWNER=1"}
	probe := exec.Command("git", "-C", dir, "rev-parse", "--git-dir")
	probe.Env = append(os.Environ(), env...)
	if err := probe.Run(); err == nil {
		t.Skip("this git has no test switch for another owner")
	}
	_, errOut, code := m.run("", env, "deinit", "--store", "main")
	if code != 1 || !strings.Contains(errOut, "dubious ownership") || strings.Contains(errOut, "not a git repository") {
		t.Errorf("deinit gave %d:\n%s", code, errOut)
	}
}

// What git says about something that is not a part of what deinit looks at
// does not stop it; what it says of a part left out does.
func TestDeinitIgnoresAWarningThatLeavesNothingOut(t *testing.T) {
	skipNoModes(t)
	m, dir := deinitMachine(t)
	exclude := filepath.Join(dir, ".git", "info", "exclude")
	putUsageFile(t, exclude, "x\n")
	modeZero(t, exclude)
	probe, err := exec.Command("sh", "-c", `git -C "$1" status --porcelain --untracked-files=all 2>&1 >/dev/null`, "sh", dir).Output()
	if err != nil || len(strings.TrimSpace(string(probe))) == 0 {
		t.Skip("git prints no warning for this here")
	}
	takesOff(t, m)
}

// A stand-in for git that fails the way a missing developer tool does: exit 1
// with a message is no "key not set".
func TestDeinitDoesNotTakeAnErrorOfGitForAMissingKey(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh")
	}
	m, _ := deinitMachine(t)
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	fake := t.TempDir()
	script := "#!/bin/sh\ncase \"$*\" in\n*\"--get topictree.host\"*) echo 'xcrun: error: invalid active developer path' >&2; exit 1;;\nesac\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(fake, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	_, errOut, code := m.run("", []string{"PATH=" + fake + string(os.PathListSeparator) + os.Getenv("PATH")}, "deinit", "--store", "main")
	if code != 1 || !strings.Contains(errOut, "xcrun") {
		t.Errorf("deinit gave %d:\n%s", code, errOut)
	}
}

// A worktree listed under a relative gitdir is read as any other.
func TestDeinitTakesOffAWorktreeWithARelativeGitdir(t *testing.T) {
	m, dir := deinitMachine(t)
	addWorktree(t, m, "wip")
	repair := exec.Command("git", "-C", dir, "worktree", "repair", "--relative-paths")
	repair.Env = m.env
	if out, err := repair.CombinedOutput(); err != nil {
		if strings.Contains(string(out), "unknown option") {
			t.Skip("git before 2.48 has no relative gitdir")
		}
		t.Fatalf("git worktree repair: %v\n%s", err, out)
	}
	ents, _ := os.ReadDir(filepath.Join(dir, ".git", "worktrees"))
	b, err := os.ReadFile(filepath.Join(dir, ".git", "worktrees", ents[0].Name(), "gitdir"))
	if err != nil || filepath.IsAbs(strings.TrimSpace(string(b))) {
		t.Skip("this git writes no relative gitdir")
	}
	takesOff(t, m)
}

// A plain file where the worktrees folder was counts as nothing there.
func TestDeinitGoesOnWhereAFileStandsForTheWorktreesFolder(t *testing.T) {
	m, dir := deinitMachine(t)
	addWorktree(t, m, "wip")
	if err := os.RemoveAll(dir + ".worktrees"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+".worktrees", []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	takesOff(t, m)
}

// A user's setting that hides untracked files hides none from deinit.
func TestDeinitSeesUntrackedFilesWhateverTheSetting(t *testing.T) {
	m, dir := deinitMachine(t)
	addWorktree(t, m, "wip")
	m.git("-C", dir, "config", "status.showUntrackedFiles", "no")
	putUsageFile(t, filepath.Join(dir+".worktrees", "wip", "mine.md"), "mine\n")
	refusesDeinit(t, m, "worktree wip has uncommitted changes")
}

// A record git lists no worktree for says what to do: copy the work out, then
// delete the record. Deleting it lets deinit go on, and a branch with commits
// on no branch of the remote is still refused.
func TestDeinitNamesWhatClearsAWorktreeRecord(t *testing.T) {
	states := map[string]func(t *testing.T, gd string){
		"gitdir missing": func(t *testing.T, gd string) { _ = os.Remove(filepath.Join(gd, "gitdir")) },
		"gitdir empty":   func(t *testing.T, gd string) { _ = os.WriteFile(filepath.Join(gd, "gitdir"), nil, 0o644) },
		"gitdir garbage": func(t *testing.T, gd string) {
			_ = os.WriteFile(filepath.Join(gd, "gitdir"), []byte("garbage\n"), 0o644)
		},
		"gitdir mode 000": func(t *testing.T, gd string) {
			skipNoModes(t)
			if err := os.Chmod(filepath.Join(gd, "gitdir"), 0); err != nil {
				t.Fatal(err)
			}
		},
		"a locked file and no gitdir": func(t *testing.T, gd string) {
			_ = os.Remove(filepath.Join(gd, "gitdir"))
			_ = os.WriteFile(filepath.Join(gd, "locked"), nil, 0o644)
		},
		"only a locked file": func(t *testing.T, gd string) {
			_ = os.RemoveAll(gd)
			_ = os.MkdirAll(gd, 0o755)
			_ = os.WriteFile(filepath.Join(gd, "locked"), nil, 0o644)
		},
		"only logs": func(t *testing.T, gd string) {
			_ = os.RemoveAll(gd)
			_ = os.MkdirAll(filepath.Join(gd, "logs"), 0o755)
		},
	}
	for name, damage := range states {
		t.Run(name, func(t *testing.T) {
			m, dir := deinitMachine(t)
			// Newer gits delete such a record by themselves, in the clean-up
			// that a commit or a fetch starts; the commit below would start it.
			// What is said of a record that is still there is tested without it.
			m.git("-C", dir, "config", "maintenance.auto", "false")
			addWorktree(t, m, "wip")
			m.git("-C", dir+".worktrees/wip", "-c", "user.name=a", "-c", "user.email=a@example.invalid", "commit", "-q", "--allow-empty", "-m", "work")
			putUsageFile(t, filepath.Join(dir+".worktrees", "wip", "mine.md"), "mine\n")
			ents, _ := os.ReadDir(filepath.Join(dir, ".git", "worktrees"))
			gd := filepath.Join(dir, ".git", "worktrees", ents[0].Name())
			damage(t, gd)
			_, errOut, code := m.run("", nil, "deinit", "--store", "main")
			want := "; the worktree's own folder (in " + shellWords([]string{dir + ".worktrees"}) + ", unless it was made elsewhere) may hold work: copy that out first, then delete git's record of it, " + shellWords([]string{gd}) + ")"
			if code != 1 || !strings.Contains(errOut, want) {
				t.Fatalf("deinit gave %d, want %q:\n%s", code, want, errOut)
			}
			if err := os.RemoveAll(gd); err != nil {
				t.Fatal(err)
			}
			// git lists nothing now: the worktree's folder is named next
			refusesDeinit(t, m, "the folder "+filepath.Join(dir+".worktrees", "wip")+", which git does not list as a worktree of this store")
			if err := os.RemoveAll(filepath.Join(dir+".worktrees", "wip")); err != nil {
				t.Fatal(err)
			}
			refusesDeinit(t, m, "branch nas/wip has 1 commit(s) on no branch of the remote")
			m.git("-C", dir, "branch", "-D", "nas/wip")
			takesOff(t, m)
		})
	}
}

// A record folder that cannot be read gets no advice.
func TestDeinitGivesNoAdviceForARecordItCannotRead(t *testing.T) {
	skipNoModes(t)
	m, dir := deinitMachine(t)
	addWorktree(t, m, "wip")
	ents, _ := os.ReadDir(filepath.Join(dir, ".git", "worktrees"))
	modeZero(t, filepath.Join(dir, ".git", "worktrees", ents[0].Name()))
	_, errOut, code := m.run("", nil, "deinit", "--store", "main")
	if code != 1 || strings.Contains(errOut, "may hold work") {
		t.Errorf("deinit gave %d:\n%s", code, errOut)
	}
}

// .git a link to a folder that is itself named .git: the store folder is not
// a worktree with no record, and what a worktree holds still stops deinit.
func TestDeinitWithAGitLinkNamedDotGit(t *testing.T) {
	link := func(t *testing.T, dir string) {
		t.Helper()
		parent := dir + ".n"
		if err := os.MkdirAll(parent, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(filepath.Join(dir, ".git"), filepath.Join(parent, ".git")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(parent, ".git"), filepath.Join(dir, ".git")); err != nil {
			t.Skip("no symbolic link here")
		}
	}
	t.Run("clean", func(t *testing.T) {
		m, dir := deinitMachine(t)
		link(t, dir)
		takesOff(t, m)
	})
	t.Run("a clean worktree", func(t *testing.T) {
		m, dir := deinitMachine(t)
		addWorktree(t, m, "wip")
		link(t, dir)
		takesOff(t, m)
	})
	t.Run("a dirty worktree", func(t *testing.T) {
		m, dir := deinitMachine(t)
		addWorktree(t, m, "wip")
		putUsageFile(t, filepath.Join(dir+".worktrees", "wip", "mine.md"), "mine\n")
		link(t, dir)
		refusesDeinit(t, m, "worktree wip has uncommitted changes")
	})
}

// A dirty worktree moved by hand, with a link to the store's git folder left
// in its place, is not taken for the store folder.
func TestDeinitRefusesAMovedWorktreeLeftALink(t *testing.T) {
	m, dir := deinitMachine(t)
	addWorktree(t, m, "wip")
	putUsageFile(t, filepath.Join(dir+".worktrees", "wip", "mine.md"), "mine\n")
	wt := filepath.Join(dir+".worktrees", "wip")
	if err := os.Rename(wt, filepath.Join(dir+".worktrees", "other")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, ".git"), wt); err != nil {
		t.Skip("no symbolic link here")
	}
	_, errOut, code := m.run("", nil, "deinit", "--store", "main")
	if code != 1 {
		t.Errorf("deinit gave %d:\n%s", code, errOut)
	}
}

// A git stash that git cannot show stops deinit as one that cannot be told:
// its ref is there and the list is empty (the log is gone), or the ref is
// broken.
func TestDeinitStopsOnAGitStashItCannotRead(t *testing.T) {
	t.Run("log gone", func(t *testing.T) {
		m, dir := deinitMachine(t)
		stashIn(t, m, dir)
		if err := os.Remove(filepath.Join(dir, ".git", "logs", "refs", "stash")); err != nil {
			t.Fatal(err)
		}
		refusesDeinit(t, m, "a git stash that cannot be read (git stash list does not show it)")
	})
	t.Run("broken ref", func(t *testing.T) {
		m, dir := deinitMachine(t)
		stashIn(t, m, dir)
		if err := os.WriteFile(filepath.Join(dir, ".git", "refs", "stash"), []byte("garbage\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		refusesDeinit(t, m, "a git stash that cannot be read (")
	})
}

// A subfolder of <store>.worktrees that holds a listed worktree is gone into
// by the rule for the folders directly in it: a folder beside the worktree
// that git does not list stops deinit, and the worktree's own is not named.
func TestDeinitGoesIntoASubfolderOfTheWorktreesFolder(t *testing.T) {
	setup := func(t *testing.T) (m *usageMachine, dir string) {
		m, dir = deinitMachine(t)
		addWorktree(t, m, "wip")
		if err := os.MkdirAll(dir+".worktrees/group", 0o755); err != nil {
			t.Fatal(err)
		}
		m.git("-C", dir, "worktree", "move", dir+".worktrees/wip", dir+".worktrees/group/wip")
		return m, dir
	}
	t.Run("a folder git does not list stops it", func(t *testing.T) {
		m, dir := setup(t)
		putUsageFile(t, filepath.Join(dir+".worktrees", "group", "notes", "a.md"), "mine\n")
		_, errOut, code := m.run("", nil, "deinit", "--store", "main")
		note := "the folder " + filepath.Join(dir+".worktrees", "group", "notes") + ", which git does not list as a worktree of this store"
		if code != 1 || !strings.Contains(errOut, note) || strings.Contains(errOut, filepath.Join(dir+".worktrees", "group", "wip")+",") {
			t.Fatalf("deinit gave %d:\n%s", code, errOut)
		}
	})
	t.Run("two folders deep", func(t *testing.T) {
		m, dir := deinitMachine(t)
		addWorktree(t, m, "wip")
		if err := os.MkdirAll(dir+".worktrees/group/deeper", 0o755); err != nil {
			t.Fatal(err)
		}
		m.git("-C", dir, "worktree", "move", dir+".worktrees/wip", dir+".worktrees/group/deeper/wip")
		putUsageFile(t, filepath.Join(dir+".worktrees", "group", "deeper", "notes", "a.md"), "mine\n")
		_, errOut, code := m.run("", nil, "deinit", "--store", "main")
		if code != 1 || !strings.Contains(errOut, "the folder "+filepath.Join(dir+".worktrees", "group", "deeper", "notes")+", which git does not list") {
			t.Fatalf("deinit gave %d:\n%s", code, errOut)
		}
	})
	t.Run("the worktree alone goes on", func(t *testing.T) {
		m, _ := setup(t)
		takesOff(t, m)
	})
	t.Run("a worktree whose folder is gone is not looked at", func(t *testing.T) {
		m, dir := setup(t)
		putUsageFile(t, filepath.Join(dir+".worktrees", "group", "notes", "a.md"), "mine\n")
		if err := os.RemoveAll(filepath.Join(dir+".worktrees", "group", "wip")); err != nil {
			t.Fatal(err)
		}
		_, errOut, code := m.run("", nil, "deinit", "--store", "main")
		if code != 1 || !strings.Contains(errOut, "the folder "+filepath.Join(dir+".worktrees", "group")+", which git does not list") {
			t.Fatalf("deinit gave %d:\n%s", code, errOut)
		}
	})
}

// A worktree whose folder cannot be read is named once, as a worktree that
// cannot be read, and not again as a folder git does not list.
func TestDeinitNamesAWorktreeItCannotReadOnce(t *testing.T) {
	skipNoModes(t)
	m, dir := deinitMachine(t)
	addWorktree(t, m, "wip")
	modeZero(t, filepath.Join(dir+".worktrees", "wip"))
	_, errOut, code := m.run("", nil, "deinit", "--store", "main")
	if code != 1 || strings.Count(errOut, "wip") != 1 || !strings.Contains(errOut, "worktree wip, whose state cannot be read (") {
		t.Fatalf("deinit gave %d:\n%s", code, errOut)
	}
}

// goesThrough runs deinit of the store main, wanting it taken off: exit 0 and
// the store out of the config file.
func goesThrough(t *testing.T, m *usageMachine) {
	t.Helper()
	out, errOut, code := m.run("", nil, "deinit", "--store", "main")
	if code != 0 {
		t.Fatalf("deinit gave %d:\n%s%s", code, out, errOut)
	}
	cfg, err := os.ReadFile(filepath.Join(m.configDir(), "config"))
	if err == nil && strings.Contains(string(cfg), `[store "main"]`) {
		t.Errorf("the store is still in the config file:\n%s", cfg)
	}
	if strings.Contains(out+errOut, "blog") {
		t.Errorf("another project's folder is named:\n%s%s", out, errOut)
	}
}

// seedCommit puts a commit on branch dev of the store's remote, from the seed
// repository init was fed by.
func seedCommit(t *testing.T, m *usageMachine, msg string) (seed, bare string) {
	t.Helper()
	seed = filepath.Join(m.root, "remotes", "main.seed")
	bare = filepath.Join(m.root, "remotes", "main.git")
	m.git("-C", seed, "-c", "user.name=a", "-c", "user.email=a@example.invalid", "commit", "-q", "--allow-empty", "-m", msg)
	m.git("-C", seed, "push", "-q", bare, "dev")
	return seed, bare
}

// States git or the program leaves that hold no work of the user's: deinit
// goes through each. A ref no branch has is not work (a prefetch, a fetched
// pull request), nor is a scratch worktree a killed batch left, nor a clean
// detached worktree whose folder is gone after the remote's history was
// rewritten; and a link in <store>.worktrees is not gone into.
func TestDeinitGoesThroughWhatHoldsNoWork(t *testing.T) {
	t.Run("git maintenance's prefetch ref", func(t *testing.T) {
		m, dir := deinitMachine(t)
		seedCommit(t, m, "other")
		m.git("-C", dir, "maintenance", "run", "--task=prefetch")
		if m.gitOut("-C", dir, "for-each-ref", "refs/prefetch") == "" {
			t.Skip("this git leaves no prefetch ref")
		}
		goesThrough(t, m)
	})
	t.Run("a fetched pull-request ref", func(t *testing.T) {
		m, dir := deinitMachine(t)
		seed, bare := seedCommit(t, m, "other")
		m.git("-C", seed, "checkout", "-q", "-b", "f")
		m.git("-C", seed, "-c", "user.name=a", "-c", "user.email=a@example.invalid", "commit", "-q", "--allow-empty", "-m", "pr")
		m.git("-C", seed, "push", "-q", bare, "f:refs/pull/1/head")
		m.git("-C", dir, "fetch", "-q", bare, "refs/pull/1/head:refs/pull/1/head")
		if m.gitOut("-C", dir, "for-each-ref", "refs/pull") == "" {
			t.Fatal("no pull ref made")
		}
		goesThrough(t, m)
	})
	t.Run("what a killed batch leaves", func(t *testing.T) {
		m, dir := deinitMachine(t)
		scratch := filepath.Join(dir, ".git", "topictree", "batch", "b1")
		if err := os.MkdirAll(filepath.Dir(scratch), 0o755); err != nil {
			t.Fatal(err)
		}
		m.git("-C", dir, "worktree", "add", "-q", "--detach", scratch)
		putUsageFile(t, filepath.Join(scratch, "topics", "home.md"), "# Home\nbatch\n")
		m.git("-C", scratch, "-c", "user.name=a", "-c", "user.email=a@example.invalid", "commit", "-q", "-a", "-m", "b", "--no-verify")
		goesThrough(t, m)
	})
	t.Run("a clean detached worktree gone after the remote was rewritten", func(t *testing.T) {
		m, dir := deinitMachine(t)
		look := dir + ".worktrees/look"
		m.git("-C", dir, "worktree", "add", "-q", "--detach", look)
		if err := os.RemoveAll(look); err != nil {
			t.Fatal(err)
		}
		seed, bare := seedCommit(t, m, "other")
		m.git("-C", seed, "checkout", "-q", "--orphan", "fresh")
		m.git("-C", seed, "-c", "user.name=a", "-c", "user.email=a@example.invalid", "commit", "-q", "--allow-empty", "-m", "rewritten")
		m.git("-C", seed, "push", "-q", "-f", bare, "fresh:dev")
		m.git("-C", dir, "fetch", "-q", "origin")
		m.git("-C", dir, "reset", "-q", "--hard", "origin/dev")
		goesThrough(t, m)
	})
	t.Run("a link to a folder with a listed worktree beside another project", func(t *testing.T) {
		m, dir := deinitMachine(t)
		projects := filepath.Join(m.root, "projects")
		putUsageFile(t, filepath.Join(projects, "blog", "post.md"), "p\n")
		m.git("-C", dir, "worktree", "add", "-q", "-b", "look", filepath.Join(projects, "look"))
		if err := os.MkdirAll(dir+".worktrees", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(projects, dir+".worktrees/projects"); err != nil {
			t.Skip("no symbolic link here")
		}
		goesThrough(t, m)
	})
	t.Run("a link to the worktrees folder itself", func(t *testing.T) {
		m, dir := deinitMachine(t)
		addWorktree(t, m, "wip")
		if err := os.Symlink(".", dir+".worktrees/loop"); err != nil {
			t.Skip("no symbolic link here")
		}
		goesThrough(t, m)
	})
}

// A stash that git stash list shows is held although for-each-ref prints no
// ref: the refs folder is searchable but not readable.
func TestDeinitAsksForTheStashListWhateverTheRefsFolderSays(t *testing.T) {
	skipNoModes(t)
	m, dir := deinitMachine(t)
	stashIn(t, m, dir)
	refs := filepath.Join(dir, ".git", "refs")
	if err := os.Chmod(refs, 0o311); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(refs, 0o755) })
	if m.gitOut("-C", dir, "stash", "list") == "" {
		t.Skip("this git does not show the stash through a refs folder of mode 311")
	}
	if got := deinitMessage(t, m); !strings.Contains(got, "1 git stash(es) (") {
		t.Errorf("got:\n%s", got)
	}
}

// A git stash list that fails is said, with or without a stash ref.
func TestDeinitSaysAGitStashListThatFails(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh")
	}
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	fake := t.TempDir()
	script := "#!/bin/sh\ncase \"$*\" in\n*\"stash list\"*) echo 'fatal: stash list broke' >&2; exit 1;;\nesac\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(fake, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, withStash := range []bool{false, true} {
		m, dir := deinitMachine(t)
		if withStash {
			stashIn(t, m, dir)
		}
		_, errOut, code := m.run("", []string{"PATH=" + fake + string(os.PathListSeparator) + os.Getenv("PATH")}, "deinit", "--store", "main")
		if code != 1 || !strings.Contains(errOut, "a git stash that cannot be read (") || !strings.Contains(errOut, "stash list broke") {
			t.Errorf("with a stash %v: deinit gave %d:\n%s", withStash, code, errOut)
		}
	}
}
