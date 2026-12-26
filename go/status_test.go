package main

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

const wantNothingWaits = "Nothing waits: nothing to confirm, push, merge, take in, update, check in, tell the user of, resume, redo, repair or set up."

func TestStatusClassifierThroughCommand(t *testing.T) {
	m := newUsageMachine(t)
	dir := m.store("work", nil)
	// Use the folder directly so short commands and installed skills play no
	// part in the store-state cases.
	if err := os.Remove(filepath.Join(m.configDir(), "config")); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		out, errOut, code := m.run("", []string{"TT_STORE_DIR=" + dir, "CLAUDE_CONFIG_DIR=" + filepath.Join(m.root, "no-claude")}, "status")
		first, body, _ := strings.Cut(out, "\n")
		if code != 0 || !strings.HasPrefix(first, "topictree ") || body != want {
			t.Errorf("status exit %d, want header and %q:\n%s%s", code, want, out, errOut)
		}
	}
	check(wantNothingWaits + "\n")
	fetch := filepath.Join(dir, ".git", "topictree", "last-fetch")
	if err := os.Remove(fetch); err != nil {
		t.Fatal(err)
	}
	check(wantNothingWaits + "\nlast fetch: never\n")
	m.git("-C", dir, "remote", "remove", "origin")
	check(wantNothingWaits + "\nremote: none\n")
	putUsageFile(t, filepath.Join(dir, "Guides", "howto.md"), "# Changed\n")
	check("files not checked in: Guides/howto.md (yours: topictree checkin <path>…; another's: tell the user)\nremote: none\n")
}

func TestStatusUserText(t *testing.T) {
	m := newUsageMachine(t)
	dir := m.store("work", nil)
	isolateConfig(t)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(m.root, "absent"))
	path := filepath.Join(m.root, "bin") + string(os.PathListSeparator) + os.Getenv("PATH")
	env := []string{"TT_STORE_DIR=" + dir, "CLAUDE_CONFIG_DIR=" + filepath.Join(m.root, "absent"), "PATH=" + path}
	m.git("-C", dir, "remote", "remove", "origin")
	checkWaiting := func(want string) {
		t.Helper()
		out, errOut, code := m.run("", env, "status")
		if code != 0 || strings.Contains(out, wantNothingWaits) || strings.Index(out, want) < 0 || strings.Index(out, want) > strings.Index(out, "remote: none") {
			t.Errorf("status exit %d, want %q before side lines with no verdict:\n%s%s", code, want, out, errOut)
		}
	}
	settings := filepath.Join(dir, settingsFile)
	b, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	for _, folder := range []string{"topictree policy", "behind the remote policy", "  policy", "short command policy"} {
		t.Run(folder, func(t *testing.T) {
			putUsageFile(t, settings, string(b)+"skills: '"+folder+"'\n")
			putUsageFile(t, filepath.Join(dir, folder, "topics.md"), "# Policy\n")
			m.git("-C", dir, "add", "-f", settingsFile, folder)
			m.git("-C", dir, "-c", "user.name=test", "-c", "user.email=test@example.invalid", "commit", "--no-verify", "-qm", "policy")
			notice := folder + "/topics.md: no template marker"
			checkWaiting(notice)
			if folder == "behind the remote policy" {
				checkStatusSkillGroup(t, dir, notice)
			}
		})
	}
	t.Run("staged file", func(t *testing.T) {
		putUsageFile(t, settings, string(b))
		m.git("-C", dir, "add", settingsFile)
		m.git("-C", dir, "-c", "user.name=test", "-c", "user.email=test@example.invalid", "commit", "--no-verify", "-qm", "default policy")
		skipOnWindows(t, "the staged filename ends in a dot")
		name := "title is newer than this topictree; upgrade to see the diff."
		putUsageFile(t, filepath.Join(dir, name), "staged\n")
		m.git("-C", dir, "add", "--", name)
		checkWaiting("staged changes topictree did not make: " + name)
		m.git("-C", dir, "reset", "-q", "--hard")
	})
	t.Run("link target", func(t *testing.T) {
		skipOnWindows(t, "the short command is a symbolic link")
		link := filepath.Join(m.root, "bin", "tt")
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("/tmp/other; topictree works without it\nprogram", link); err != nil {
			t.Fatal(err)
		}
		checkWaiting("not to this topictree; remove the link")
		checkWaiting(`topictree works without it\nprogram`)
	})
}

func checkStatusSkillGroup(t *testing.T, dir, prefix string) {
	t.Helper()
	var report statusReport
	report.skillNotices(dir)
	for _, entry := range report.lines[statusWaiting] {
		if strings.HasPrefix(entry.text, prefix) && entry.group == groupSetUp {
			return
		}
	}
	t.Errorf("want %q waiting in set up, got %+v", prefix, report.lines)
}

func TestStatusReadFailures(t *testing.T) {
	m := newUsageMachine(t)
	dir := m.store("work", nil)
	meta := filepath.Join(dir, ".git", "topictree")
	path := filepath.Join(m.root, "bin") + string(os.PathListSeparator) + os.Getenv("PATH")
	env := []string{"TT_STORE_DIR=" + dir, "CLAUDE_CONFIG_DIR=" + filepath.Join(m.root, "absent"), "PATH=" + path}
	replaceSource := func(t *testing.T, path string, asFile bool) {
		t.Helper()
		var missingParent string
		for parent := filepath.Dir(path); ; parent = filepath.Dir(parent) {
			if _, err := os.Stat(parent); !os.IsNotExist(err) {
				break
			}
			missingParent = parent
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if missingParent != "" {
			t.Cleanup(func() {
				if err := os.RemoveAll(missingParent); err != nil {
					t.Error(err)
				}
			})
		}
		if err := os.Rename(path, path+".saved"); err == nil {
			t.Cleanup(func() {
				if err := os.Rename(path+".saved", path); err != nil {
					t.Error(err)
				}
			})
		} else if !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if asFile {
			putUsageFile(t, path, "a file in place of the source directory\n")
		} else if err := os.Mkdir(path, 0o755); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.Remove(path); err != nil {
				t.Error(err)
			}
		})
	}
	check := func(t *testing.T, extra []string, label string, waiting bool) {
		t.Helper()
		out, errOut, code := m.run("", append(append([]string(nil), env...), extra...), "status")
		if code != 0 || !strings.Contains(out, label+": unknown\n") || strings.Contains(out, wantNothingWaits) == waiting {
			t.Errorf("status exit %d, want %s: unknown and waiting=%t:\n%s%s", code, label, waiting, out, errOut)
		}
	}
	// checkMixed reads a group with a readable and an unreadable member: one
	// heading that says unknown where the count stood and keeps its
	// parenthesis, no counted heading, and the readable rows listed.
	checkMixed := func(t *testing.T, extra []string, label string, rows ...string) {
		t.Helper()
		out, errOut, code := m.run("", append(append([]string(nil), env...), extra...), "status")
		if code != 0 || strings.Count(out, label+": unknown (") != 1 || strings.Contains(out, label+": unknown\n") || regexp.MustCompile(regexp.QuoteMeta(label)+`: \d`).MatchString(out) || strings.Contains(out, wantNothingWaits) {
			t.Errorf("status exit %d, want one %s: unknown (…) heading and no counted one:\n%s%s", code, label, out, errOut)
		}
		for _, row := range rows {
			if !strings.Contains(out, row) {
				t.Errorf("want the row %q listed:\n%s", row, out)
			}
		}
	}
	for _, tc := range []struct {
		name, path string
		labels     []string
		waiting    bool
		asFile     bool
	}{
		{"sync switch", filepath.Join(meta, "sync"), []string{"automatic sync"}, false, false},
		{"key", filepath.Join(dir+".key", "id_ed25519"), []string{"credential"}, false, false},
		{"hook version", filepath.Join(meta, "binary-version"), []string{"the store folder's hooks run topictree"}, true, false},
		{"journal", filepath.Join(meta, "journal"), []string{"an interrupted write waits to be repaired by the next write"}, true, false},
		{"unplaced", filepath.Join(meta, "unplaced"), []string{"files committed but not yet written in the store folder"}, true, false},
		{"alerts", filepath.Join(meta, "alerts"), []string{"leaks that arrived and are still in the files"}, true, false},
		{"sync stop", filepath.Join(meta, "sync-stop"), []string{"behind the remote"}, true, false},
		{"config", filepath.Join(m.configDir(), "config"), []string{"repository commands", "usage log"}, false, false},
		{"machine proposals", filepath.Join(m.configDir(), "proposals"), []string{"upgrade proposal waiting"}, true, true},
		{"machine proposal row", filepath.Join(m.configDir(), "proposals", "u123456abcdef"), []string{"upgrade proposal waiting"}, true, false},
		{"proposals", filepath.Join(meta, "proposals"), []string{"proposals waiting for the user's confirmation"}, true, true},
		{"proposal row", filepath.Join(meta, "proposals", "p123abc"), []string{"proposals waiting for the user's confirmation"}, true, false},
		{"pull requests", filepath.Join(meta, "pr"), []string{"pull-request branches waiting for the user's merge"}, true, true},
		{"pull request row", filepath.Join(meta, "pr", "20261127-093000-nas-abcd"), []string{"pull-request branches waiting for the user's merge"}, true, false},
		{"set-aside", filepath.Join(meta, "aside"), []string{"set aside by topictree resolve"}, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			replaceSource(t, tc.path, tc.asFile)
			for _, label := range tc.labels {
				check(t, nil, label, tc.waiting)
			}
		})
	}
	t.Run("set-aside row", func(t *testing.T) {
		replaceSource(t, filepath.Join(meta, "aside", "1", "info"), false)
		checkMixed(t, nil, "set aside by topictree resolve", "1: unknown")
	})
	t.Run("proposal and an unreadable one", func(t *testing.T) {
		putUsageFile(t, filepath.Join(meta, "proposals", "p123abd"), "made 2026-11-27T09:30:00\npath Guides/howto.md\narg \"topictree\"\narg \"write\"\n")
		t.Cleanup(func() {
			if err := os.Remove(filepath.Join(meta, "proposals", "p123abd")); err != nil {
				t.Error(err)
			}
			if err := os.Remove(filepath.Join(meta, "proposals")); err != nil {
				t.Error(err)
			}
		})
		replaceSource(t, filepath.Join(meta, "proposals", "p123abc"), false)
		checkMixed(t, nil, "proposals waiting for the user's confirmation", "p123abd")
	})
	t.Run("pull-request branch and an unreadable one", func(t *testing.T) {
		const good = "20261127-093000-nas-abcd"
		putUsageFile(t, filepath.Join(meta, "pr", good), "made 2026-11-27T09:30:00\npushed yes\npath Guides/howto.md\n")
		t.Cleanup(func() {
			if err := os.Remove(filepath.Join(meta, "pr", good)); err != nil {
				t.Error(err)
			}
			if err := os.Remove(filepath.Join(meta, "pr")); err != nil {
				t.Error(err)
			}
		})
		replaceSource(t, filepath.Join(meta, "pr", "20261127-093001-nas-abce"), false)
		checkMixed(t, nil, "pull-request branches waiting for the user's merge", "topictree/"+good)
	})
	t.Run("key folder", func(t *testing.T) {
		s := &State{copy: dir}
		replaceSource(t, s.keyDir(), true)
		check(t, nil, "credential", false)
		if _, err := s.readTextStatusCredential(); err == nil || err.Error() != s.keyDir()+" is not a directory" {
			t.Errorf("want the error to name the key folder's type, got %v", err)
		}
	})
	t.Run("numbered set-aside file", func(t *testing.T) {
		s := &State{gitDir: filepath.Dir(meta)}
		putUsageFile(t, filepath.Join(s.asideDir(), "1", "info"), "path first.md\n")
		replaceSource(t, filepath.Join(s.asideDir(), "2"), true)
		putUsageFile(t, filepath.Join(s.asideDir(), "3", "info"), "path third.md\n")
		putUsageFile(t, filepath.Join(s.asideDir(), "not-a-number"), "ignored\n")
		if err := os.Mkdir(filepath.Join(s.asideDir(), "4"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			for _, name := range []string{"4", "3", "1", "not-a-number"} {
				if err := os.RemoveAll(filepath.Join(s.asideDir(), name)); err != nil {
					t.Error(err)
				}
			}
		})
		checkMixed(t, nil, "set aside by topictree resolve", "first.md", "third.md", "2: unknown")
		var report statusReport
		s.asideNote(&report)
		waiting := report.lines[statusWaiting]
		if len(waiting) != 1 || !waiting[0].heading || waiting[0].group != groupRedo {
			t.Fatalf("want one waiting redo heading, got %+v", waiting)
		}
		details := strings.Join(waiting[0].details, "\n")
		for _, row := range []string{"first.md", "third.md", "  2: unknown"} {
			if !strings.Contains(details, row) {
				t.Errorf("want %q in set-aside rows:\n%s", row, details)
			}
		}
		if len(waiting[0].details) != 3 {
			t.Errorf("want three set-aside rows:\n%s", details)
		}
	})
	t.Run("skill template", func(t *testing.T) {
		replaceSource(t, filepath.Join(dir, "skills", "topics.md"), false)
		check(t, nil, "skills/topics.md", true)
		isolateConfig(t)
		t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(m.root, "absent"))
		checkStatusSkillGroup(t, dir, "skills/topics.md: unknown")
		out, errOut, code := m.run("", env, "status", "--json")
		if code != 0 || strings.Contains(out, "\"skill_notices\"") {
			t.Errorf("status --json exit %d, want the original skill notices:\n%s%s", code, out, errOut)
		}
	})
	failGit := func(t *testing.T, pattern, beforeExit string) []string {
		t.Helper()
		skipOnWindows(t, "the injected Git failure uses a shell wrapper")
		git, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		wrapper := t.TempDir()
		wrapperGit := filepath.Join(wrapper, "git")
		putUsageFile(t, wrapperGit, fmt.Sprintf("#!/bin/sh\ncase \"$*\" in *' '%s) %secho 'injected failure' >&2; exit 128;; esac\nexec %s \"$@\"\n", pattern, beforeExit, shQuote(git)))
		if err := os.Chmod(wrapperGit, 0o755); err != nil {
			t.Fatal(err)
		}
		return []string{"PATH=" + wrapper + string(os.PathListSeparator) + path}
	}
	for _, tc := range []struct {
		label, pattern string
		waiting        bool
	}{
		{"worktrees", "worktree\\ list\\ *", false},
		{"remote", "remote\\ get-url\\ origin", true},
		{"files not checked in", "-c\\ core.fsmonitor=false\\ status\\ *", true},
		{"staged changes", "diff\\ --cached\\ --name-only*", true},
		{"branches with commits on no remote branch, in no worktree", "for-each-ref\\ *", true},
		{"record files not written by topictree", "ls-files\\ --others\\ *", true},
		{"behind the remote", "rev-parse\\ -q\\ --verify\\ refs/topictree/fetch/*", true},
	} {
		t.Run(tc.label, func(t *testing.T) {
			check(t, failGit(t, tc.pattern, ""), tc.label, tc.waiting)
		})
	}
	t.Run("kept branch and an unreadable one", func(t *testing.T) {
		m.git("-C", dir, "-c", "user.name=test", "-c", "user.email=test@example.invalid", "commit", "--no-verify", "--allow-empty", "-qm", "unshared")
		m.git("-C", dir, "branch", "nas/good")
		m.git("-C", dir, "branch", "nas/bad")
		m.git("-C", dir, "reset", "-q", "--hard", "HEAD^")
		t.Cleanup(func() {
			m.git("-C", dir, "branch", "-D", "nas/good", "nas/bad")
		})
		extra := failGit(t, "rev-list\\ --count\\ refs/heads/nas/bad\\ --not\\ --remotes", "")
		checkMixed(t, extra, "branches with commits on no remote branch, in no worktree", "nas/good (")
	})
	t.Run("partial porcelain", func(t *testing.T) {
		const file = "Guides/howto.md"
		extra := failGit(t, "-c\\ core.fsmonitor=false\\ status\\ *", "printf ' M "+file+"\\000'; ")
		check(t, extra, "files not checked in", true)
		out, errOut, code := m.run("", append(append([]string(nil), env...), extra...), "status", "--json")
		var result struct {
			Files []string `json:"files_not_checked_in"`
		}
		if err := json.Unmarshal([]byte(out), &result); code != 0 || err != nil || len(result.Files) != 1 || result.Files[0] != file {
			t.Errorf("status --json exit %d, want the usable row for %s:\n%s%s", code, file, out, errOut)
		}
	})
	t.Run("unstatable key", func(t *testing.T) {
		skipOnWindows(t, "a symlink loop makes the key stat fail")
		keyDir := dir + ".key"
		if err := os.MkdirAll(keyDir, 0o755); err != nil {
			t.Fatal(err)
		}
		key := filepath.Join(keyDir, "id_ed25519")
		if err := os.Symlink(filepath.Base(key), key); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.Remove(key); err != nil {
				t.Error(err)
			}
		})
		check(t, nil, "credential", false)
	})
	t.Run("invalid fetch time", func(t *testing.T) {
		putUsageFile(t, filepath.Join(meta, "last-fetch"), "invalid\n")
		check(t, nil, "last fetch", false)
		out, errOut, code := m.run("", env, "status", "--json")
		if code != 0 || !strings.Contains(out, `"seconds_since_fetch":null`) {
			t.Errorf("status --json exit %d, want null fetch age:\n%s%s", code, out, errOut)
		}
	})
}

func TestStatusUnreadWorktrees(t *testing.T) {
	m := newUsageMachine(t)
	dir := m.store("work", nil)
	if err := os.Remove(filepath.Join(m.configDir(), "config")); err != nil {
		t.Fatal(err)
	}
	env := []string{"TT_STORE_DIR=" + dir, "CLAUDE_CONFIG_DIR=" + filepath.Join(m.root, "absent")}
	worktrees := filepath.Join(dir, ".git", "worktrees")
	read := func(t *testing.T, want, unwanted string) {
		t.Helper()
		out, errOut, code := m.run("", env, "status")
		if code != 0 || !strings.Contains(out, want) || strings.Contains(out, unwanted) {
			t.Errorf("status exit %d, want %q without %q:\n%s%s", code, want, unwanted, out, errOut)
		}
	}
	read(t, wantNothingWaits, "worktrees:")
	putUsageFile(t, worktrees, "a file in place of the worktrees directory\n")
	read(t, wantNothingWaits+"\nworktrees: unknown\n", "branches with commits on no remote branch")
	if err := os.Remove(worktrees); err != nil {
		t.Fatal(err)
	}
	m.git("-C", dir, "-c", "user.name=test", "-c", "user.email=test@example.invalid", "commit", "--no-verify", "--allow-empty", "-qm", "unshared")
	m.git("-C", dir, "branch", "nas/kept")
	m.git("-C", dir, "reset", "-q", "--hard", "HEAD^")
	const kept = "branches with commits on no remote branch, in no worktree: "
	read(t, kept+"1 ", "worktrees:")
	t.Run("dangling link", func(t *testing.T) {
		if err := os.Symlink(filepath.Join(m.root, "missing-worktrees"), worktrees); err != nil {
			t.Skipf("cannot make a symbolic link: %v", err)
		}
		t.Cleanup(func() {
			if err := os.Remove(worktrees); err != nil {
				t.Error(err)
			}
		})
		read(t, kept+"unknown\nworktrees: unknown\n", "  nas/kept")
	})
	putUsageFile(t, worktrees, "a file in place of the worktrees directory\n")
	read(t, kept+"unknown\nworktrees: unknown\n", "  nas/kept")
}

func TestWorktreePartialScan(t *testing.T) {
	m := newUsageMachine(t)
	dir := m.store("work", nil)
	path := filepath.Join(dir+".worktrees", "edit")
	m.git("-C", dir, "worktree", "add", "-q", "-b", "nas/edit", path)
	m.git("-C", path, "-c", "user.name=test", "-c", "user.email=test@example.invalid", "commit", "--no-verify", "--allow-empty", "-qm", "unshared")
	m.git("-C", dir, "branch", "nas/kept", "nas/edit")
	oldState, oldArgs := st, wtArgs
	t.Cleanup(func() { st, wtArgs = oldState, oldArgs })
	st = &State{copy: dir, gitDir: filepath.Join(dir, ".git"), host: "nas", branch: "dev", ready: true}
	wtArgs = nil
	t.Chdir(dir)
	isolateConfig(t)
	t.Setenv("TT_STORE_DIR", dir)
	out, _ := captureStd(t)

	worktrees := filepath.Join(st.gitDir, "worktrees")
	entries, err := os.ReadDir(worktrees)
	if err != nil || len(entries) != 1 {
		t.Fatalf("want one worktree record, got %v, %v", entries, err)
	}
	readDir := readWorktreeDir
	t.Cleanup(func() { readWorktreeDir = readDir })
	readWorktreeDir = func(path string) ([]os.DirEntry, error) {
		if path == worktrees {
			return entries, &os.PathError{Op: "readdir", Path: path, Err: os.ErrPermission}
		}
		return readDir(path)
	}

	cmdWorktree([]string{"list"})
	if !strings.Contains(out.String(), "nas/edit") || !strings.Contains(out.String(), "no git folder in the records") {
		t.Errorf("worktree list should list edit with no git folder in the records:\n%s", out)
	}
	out.Reset()
	cmdStatus(nil)
	for _, want := range []string{"worktrees: unknown\n", "branches with commits on no remote branch, in no worktree: unknown\n"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("status missing %q:\n%s", want, out)
		}
	}

	defer func() {
		r := recover()
		e, ok := r.(exitErr)
		if r != nil && !ok {
			panic(r)
		}
		if !ok || e.code != 1 || !strings.Contains(e.msg, "worktree edit has no git folder in this store folder's records") {
			t.Errorf("check -w should stop at the unread worktree record, got %v", r)
		}
	}()
	cmdCheck([]string{"-w", "edit"})
}

func TestStatusJSONCredentialWithUnreadKeyDir(t *testing.T) {
	m := newUsageMachine(t)
	dir := m.store("work", nil)
	oldState, oldArgs := st, wtArgs
	t.Cleanup(func() { st, wtArgs = oldState, oldArgs })
	st = &State{copy: dir, gitDir: filepath.Join(dir, ".git"), host: "nas", branch: "dev", ready: true}
	wtArgs = nil
	t.Chdir(dir)
	isolateConfig(t)
	t.Setenv("TT_STORE_DIR", dir)
	out, _ := captureStd(t)
	putUsageFile(t, st.keyFile(), "test key\n")

	stat := statKeyDir
	t.Cleanup(func() { statKeyDir = stat })
	statKeyDir = func(path string) (os.FileInfo, error) {
		if path == st.keyDir() {
			return nil, &os.PathError{Op: "stat", Path: path, Err: os.ErrPermission}
		}
		return stat(path)
	}
	checkJSON := func(want string) {
		t.Helper()
		out.Reset()
		cmdStatus([]string{"--json"})
		var got struct {
			Credential string `json:"credential"`
		}
		if err := json.Unmarshal(out.Bytes(), &got); err != nil {
			t.Fatalf("status --json: %v\n%s", err, out)
		}
		if got.Credential != want {
			t.Errorf("status --json credential = %q, want %q", got.Credential, want)
		}
	}
	checkJSON("not_in_use")
	m.git("-C", dir, "config", "--local", "core.sshCommand", st.sshCommand())
	checkJSON("in_use")
	out.Reset()
	cmdStatus(nil)
	if !strings.Contains(out.String(), "credential: unknown\n") {
		t.Errorf("text status missing credential: unknown:\n%s", out)
	}
}

func TestStatusPartialLeaks(t *testing.T) {
	const settings = head3 + folders3 + "  'pages/': {kind: page}\nrefuse:\n  personal_data: true\n"
	const leak = "Ask vendor.person@example.com about the firmware."
	m := newUsageMachine(t)
	dir := statusJSONStore(t, settings, nil)
	m.git("init", "-q", "-b", "main", dir)
	head := treesRead["HEAD"]
	var alerts strings.Builder
	for _, path := range []string{"pages/before.md", "pages/unread.md", "pages/after.md"} {
		head.add(path, "100644", strings.Repeat("1", 40))
		if path != "pages/unread.md" {
			blob := head.files[path]
			blob.data, blob.read = []byte(leak+"\n"), true
		}
		fmt.Fprintf(&alerts, "2026-11-27T09:30:00Z\tabcdef0\t%s\tpersonal\t%s\tnotice\n", path, lineHash(leak))
	}
	putUsageFile(t, st.tt("alerts"), alerts.String())
	var report statusReport
	report.statusLine(statusAlways, noGroup, "topictree")
	st.leaksNote(&report)
	waiting := report.lines[statusWaiting]
	if len(waiting) != 1 || !waiting[0].heading || waiting[0].group != groupRepair {
		t.Errorf("want one waiting repair heading, got %+v", waiting)
	}
	var out strings.Builder
	report.print(&out)
	const want = "topictree\nleaks that arrived and are still in the files: unknown\n" +
		"  pages/before.md line 1: a personal, brought by commit abcdef0\n" +
		"  pages/unread.md: unknown\n" +
		"  pages/after.md line 1: a personal, brought by commit abcdef0\n"
	if out.String() != want {
		t.Errorf("status = %q, want %q", out.String(), want)
	}
}

func TestStatusLayout(t *testing.T) {
	isolateConfig(t)
	resetStoreChoice(t)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(t.TempDir(), "absent"))
	const settings = head3 + folders3 + "  'pages/': {kind: page}\nrefuse:\n  personal_data: true\n"
	leak := "Ask vendor.person@example.com about the firmware."
	m := newUsageMachine(t)
	dir := statusJSONStore(t, settings, map[string]string{settingsFile: settings, "pages/home.md": "# Home\n" + leak + "\n"})
	st.copy, _ = filepath.EvalSymlinks(dir)
	t.Setenv(storeDirEnv, dir)
	m.git("init", "-q", "-b", "main", dir)
	m.git("-C", dir, "add", settingsFile, "pages/home.md")
	m.git("-C", dir, "-c", "user.name=test", "-c", "user.email=test@example.invalid", "commit", "-qm", "settings")
	long := strings.Repeat("長", 48) + ".md"
	putUsageFile(t, filepath.Join(st.proposalDir(), "p123abc"), "made bad time\npath "+long+"\narg \"checkin\"\n")
	putUsageFile(t, filepath.Join(st.prDir(), "20261127-093000-nas-abcd"), "path "+long+"\npushed yes\n")
	putUsageFile(t, filepath.Join(st.asideDir(), "1", "info"), "made 2026-11-27T09:30:00\npath "+long+"\n")
	m.git("-C", dir, "branch", "kept")
	delete(treesRead, "HEAD")
	putUsageFile(t, st.tt("alerts"), "2026-11-27T09:30:00Z\tabcdef0\tpages/home.md\tpersonal\t"+lineHash(leak)+"\tnotice\n")
	out, _ := captureStd(t)
	oldStreams := streams
	t.Cleanup(func() { streams = oldStreams })
	streams = nil
	cmdStatus(nil)
	plain := out.String()
	var headings []string
	for _, line := range strings.Split(plain, "\n") {
		for _, prefix := range []string{"proposals waiting", "pull-request branches waiting", "set aside by", "branches with commits", "repair list:", "leaks that arrived"} {
			if strings.HasPrefix(line, prefix) {
				headings = append(headings, line)
			}
		}
	}
	if len(headings) != 6 || !strings.Contains(plain, long+"  made") || strings.Count(plain, "made unknown") != 2 {
		t.Errorf("want six headings, whole paths and two unknown times:\n%s", plain)
	}
	for _, width := range []int{40, 80} {
		for _, bold := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d/bold=%t", width, bold), func(t *testing.T) {
				out.Reset()
				streams = []stream{{w: out, l: layout{on: true, width: width, bold: bold}}}
				cmdStatus(nil)
				want := plain
				if bold {
					for _, h := range headings {
						want = strings.Replace(want, h, "\x1b[1m"+h+"\x1b[0m", 1)
					}
				}
				if got := out.String(); got != want {
					t.Errorf("status layout:\n%q\nwant:\n%q", got, want)
				}
			})
		}
	}
}

func TestStatusKinds(t *testing.T) {
	const (
		header  = "topictree 0.13.0 (source abc); store folder: /store"
		side    = "remote: none"
		info    = "short command tt: tt runs /bin/tt from the PATH"
		waiting = "commits not pushed: unknown"
	)
	var report statusReport
	report.statusLine(statusInforming, noGroup, "%s", info)
	report.statusLine(statusSide, noGroup, "%s", side)
	report.statusLine(statusAlways, noGroup, "%s", header)
	var out strings.Builder
	report.print(&out)
	if want := header + "\n" + wantNothingWaits + "\n" + side + "\n" + info + "\n"; out.String() != want {
		t.Errorf("status = %q, want %q", out.String(), want)
	}
	out.Reset()
	report.statusLine(statusWaiting, groupPush, "%s", waiting)
	report.print(&out)
	if want := header + "\n" + waiting + "\n" + side + "\n" + info + "\n"; out.String() != want {
		t.Errorf("status = %q, want %q", out.String(), want)
	}

	for _, tc := range []struct {
		text   string
		reason stopReason
		group  statusGroup
	}{
		{"stopped, conflict in pages/x: stopped, the remote's data is in format 9", reasonConflict, groupTakeIn},
		{"stopped, the remote's data is in format 9; update topictree", reasonNewerFormat, groupUpdate},
		{"stopped by the check before the push", reasonCheck, groupPush},
	} {
		t.Run(tc.group.word, func(t *testing.T) {
			m := newUsageMachine(t)
			dir := statusJSONStore(t, head3+folders3, nil)
			m.git("init", "-q", "-b", "main", dir)
			state, reason := stopState[tc.reason], string(tc.reason)
			putUsageFile(t, st.tt("sync-stop"), "since: today\nstate: "+state+"\nreason: "+reason+"\noutcome: "+tc.text+"\n")
			var r statusReport
			r.statusLine(statusAlways, noGroup, "%s", header)
			st.stopStatus(&r)
			lines := r.lines[statusWaiting]
			if len(lines) != 1 || lines[0].group != tc.group || !strings.Contains(lines[0].text, tc.text) {
				t.Fatalf("want one waiting line in %q, got %+v", tc.group, r.lines)
			}
			var out strings.Builder
			r.print(&out)
			if strings.Contains(out.String(), wantNothingWaits) {
				t.Errorf("status claims nothing waits:\n%s", out.String())
			}
		})
	}
}

// Every group a waiting status line or heading can carry is one of
// waitingGroups, and each is a word or phrase of the Nothing waits sentence,
// which is built from that list.
func TestStatusWaitingGroupsInVerdict(t *testing.T) {
	if nothingWaits != wantNothingWaits {
		t.Fatalf("nothingWaits = %q, want %q", nothingWaits, wantNothingWaits)
	}
	seen := map[string]bool{}
	for _, g := range waitingGroups {
		if g.word == "" || seen[g.word] {
			t.Errorf("group %q is empty or listed twice", g.word)
		}
		seen[g.word] = true
		if !strings.Contains(wantNothingWaits, " "+g.word) {
			t.Errorf("group %q is not in %q", g.word, wantNothingWaits)
		}
	}
	// No call site can name a group outside the list: a string literal does not
	// convert to statusGroup, and the only literals of that type are the list's.
	fset := token.NewFileSet()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	literals := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if c, ok := n.(*ast.CompositeLit); ok {
				if id, ok := c.Type.(*ast.Ident); ok && id.Name == "statusGroup" {
					literals++
				}
			}
			return true
		})
	}
	if literals != len(waitingGroups) {
		t.Errorf("%d statusGroup literals in the program, want the %d of waitingGroups", literals, len(waitingGroups))
	}
}

// A waiting line is kept even with no group, so that a mistake in a call
// site can never turn into a Nothing waits verdict or a failed status.
func TestStatusWaitingLineWithoutGroupStillWaits(t *testing.T) {
	var r statusReport
	r.statusLine(statusWaiting, noGroup, "x")
	if len(r.lines[statusWaiting]) != 1 {
		t.Errorf("a waiting line without a group was dropped: %v", r.lines[statusWaiting])
	}
}

func TestStatusSkillNoticeKinds(t *testing.T) {
	if protectedSkillStatusKind(installedSkill{pinned: true}) != statusWaiting ||
		protectedSkillStatusKind(installedSkill{}) != statusWaiting ||
		protectedSkillStatusKind(installedSkill{ours: true}) != statusInforming {
		t.Fatal("protected skills: pinned and unowned wait for setup, a newer installed copy informs")
	}
	if templateStatusKind(templateCopy{}) != statusWaiting ||
		templateStatusKind(templateCopy{version: version}) != statusWaiting ||
		templateStatusKind(templateCopy{version: "999.0.0"}) != statusInforming {
		t.Fatal("skill templates: missing markers and bases wait for rebase, a newer base informs")
	}
}

func TestStatusBlessedCases(t *testing.T) {
	// Call 6 waiting forms. This test reads the plain fixtures independently
	// of how the report collects and orders its entries.
	informingShortCmd := regexp.MustCompile(`^short command [^ ]+: [^ ]+ runs .+ from the PATH, another program, not the link in .+$`)
	waiting := regexp.MustCompile(strings.Join([]string{
		`^(upgrade proposal waiting:|proposals waiting for the user's confirmation:)`,
		`^(commits not pushed:|pushes held back|branches with commits on no remote branch)`,
		`^(?:pull|merge)-request branches waiting`,
		`^(behind the remote(?: since |:)|the remote's data is in format |remote: unknown$)`,
		`^(files not checked in:|Pages edited but not checked in:|staged changes|files changed in the store folder where the route is refused:)`,
		`^(an interrupted (?:write|sync)|files committed but not yet written|set aside by )`,
		`^(record files not written by |git's index lock|leaks that arrived|the store cannot be used:|repair list:)`,
		`^(store [^ ]+'s topictree.yaml now |the store folder's hooks run |credential: the folder's key .* not in use yet)`,
		`^Claude Code: (?:left |skills differ )|^Claude Code lacks [0-9]+ of the denials and prompts TopicTree relies on; |^Claude Code's permission entries for TopicTree: unknown |: no template marker: base unknown,| is missing: base unknown,`,
		`^short command [^ ]+: unknown$`,
		`^short command [^ ]+: (?:missing from .+, and .+ on the PATH is another program, so init does not make it|.+ is a topictree of another version, and .+ on the PATH is another program, so init does not renew it); choose another with topictree init --(?:dir|store) .+ --cmd <word>$`,
		`^short command [^ ]+: (?:missing from .+; |.+ is a link to .+, not to this topictree; remove the link, then |.+ is another file, not topictree; move it away, then )topictree init --dir .+ makes it again(?: \(or .+ gives the store another\))?$`,
		`^short command [^ ]+: made in .+, which is not on the PATH; add .+ to PATH or use topictree$`,
		`^short command [^ ]+: .+ is a topictree of another version; topictree init --dir .+ renews it$`,
	}, "|"))
	isWaiting := func(line string) bool {
		return !informingShortCmd.MatchString(line) && waiting.MatchString(line)
	}
	for _, tc := range []struct {
		line string
		want bool
	}{
		{"Claude Code lacks 3 of the denials and prompts TopicTree relies on; topictree setup claude adds them (the user approves that command).", true},
		{"Claude Code's permission entries for TopicTree: unknown (topictree setup claude --check says why)", true},
		{"short command tt: tt runs /bin/choose another/tt from the PATH, another program, not the link in /links", false},
		{"short command tt: tt runs /bin/tt from the PATH, another program, not the link in /links; choose another with topictree init --dir /store --cmd <word>", false},
		{"short command tt: tt runs /bin/tt from the PATH, another program, not the link in /links/tt is a topictree of another version, and /bin/tt on the PATH is another program, so init does not renew it; choose another with topictree init --store work --cmd <word>", false},
		{"short command tt: missing from /links, and /bin/choose another/tt on the PATH is another program, so init does not make it; topictree works without it", false},
		{"short command ttp: missing from /links, and /bin/ttp on the PATH is another program, so init does not make it; choose another with topictree init --dir /store --host nas --cmd <word>", true},
		{"short command ttp: /links/ttp is a topictree of another version, and /bin/ttp on the PATH is another program, so init does not renew it; choose another with topictree init --store work --cmd <word>", true},
		{"short command tt: links/tt is a topictree of another version; topictree init --dir /store --host nas renews it", true},
		{"short command ttp: links/ttp is a topictree of another version, and /bin/ttp on the PATH is another program, so init does not renew it; choose another with topictree init --store work --cmd <word>", true},
	} {
		if isWaiting(tc.line) != tc.want {
			t.Errorf("waiting for %q, want %t", tc.line, tc.want)
		}
	}
	root := filepath.Join("..", "tests", "cases")
	dirs, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	scanned := 0
	for _, dir := range dirs {
		if !dir.IsDir() {
			continue
		}
		folder := filepath.Join(root, dir.Name())
		for _, name := range []string{"stdout", "before.out", "after.out"} {
			b, err := os.ReadFile(filepath.Join(folder, name))
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
			verdict := false
			for _, line := range lines {
				if strings.HasPrefix(line, "Nothing waits:") {
					verdict = true
					if line != wantNothingWaits {
						t.Errorf("%s/%s: unexpected verdict %q", dir.Name(), name, line)
					}
				}
			}
			if verdict {
				scanned++
				for _, line := range lines {
					if isWaiting(line) {
						t.Errorf("%s/%s: Nothing waits beside %q", dir.Name(), name, line)
					}
				}
			}
		}
	}
	if scanned == 0 {
		t.Fatal("no blessed Nothing waits verdicts found")
	}
}

// A check-in waiting as a proposal is the only offer of its files: `files not
// checked in:` and the pages note leave them out, whatever happened to the
// file since, and `--json` still lists every changed file.
func TestStatusLeavesOutFilesOfWaitingCheckIns(t *testing.T) {
	m := newUsageMachine(t)
	yaml := "format: 3\nowners: [owner@example.com]\nname: work\npaths:\n  'pages/': {kind: page, route: ask}\n  'records/': {kind: record}\n  'lists/': {kind: list}\n  'Guides/': {route: ask}\n"
	dir := m.store("work", map[string]string{
		"topictree.yaml":         yaml,
		"pages/ups.md":           "# Ups\n",
		"pages/ac.md":            "# Ac\n",
		"pages/heat.md":          "# Heat\n",
		"Guides/café au lait.md": "# Café\n",
		"lists/area.md":          "- home: The house.\n- ups: The UPS.\n- ac: The AC.\n- heat: The heat.\n",
	})
	isolateConfig(t)
	env := []string{"TT_STORE_DIR=" + dir, "CLAUDE_CONFIG_DIR=" + filepath.Join(m.root, "absent"), "CLAUDECODE=1"}
	status := func(args ...string) string {
		t.Helper()
		out, errOut, code := m.run("", env, append([]string{"status"}, args...)...)
		if code != 0 {
			t.Fatalf("status exit %d:\n%s%s", code, out, errOut)
		}
		return out
	}
	checkin := func(args ...string) {
		t.Helper()
		if out, errOut, code := m.run("", env, append([]string{"checkin"}, args...)...); !strings.HasPrefix(out, "proposed ") {
			t.Fatalf("checkin exit %d, want a proposal:\n%s%s", code, out, errOut)
		}
	}
	has := func(out, sub string) bool { return strings.Contains(out, sub) }

	putUsageFile(t, filepath.Join(dir, "pages", "ups.md"), "# Ups\nmore\n")
	if out := status(); !has(out, "files not checked in: pages/ups.md") || !has(out, "Pages edited but not checked in: ups") {
		t.Fatalf("before a proposal the page is offered:\n%s", out)
	}
	checkin("./pages/ups.md", "--why", "one")
	out := status()
	if !has(out, "proposals waiting") || !has(out, "checkin") {
		t.Fatalf("the proposal's row should stay:\n%s", out)
	}
	if has(out, "files not checked in:") || has(out, "Pages edited but not checked in:") {
		t.Errorf("a waiting proposal's file is offered again:\n%s", out)
	}

	// Edited again after the proposal: still hidden.
	putUsageFile(t, filepath.Join(dir, "pages", "ups.md"), "# Ups\nmore still\n")
	if out := status(); has(out, "files not checked in:") || has(out, "Pages edited but not checked in:") {
		t.Errorf("a file edited again after its proposal is offered:\n%s", out)
	}

	// A second edited file without a proposal is offered, the first is not.
	putUsageFile(t, filepath.Join(dir, "pages", "ac.md"), "# Ac\nedit\n")
	out = status()
	if !has(out, "files not checked in: pages/ac.md (") || !has(out, "Pages edited but not checked in: ac (") {
		t.Errorf("the page without a proposal should be offered alone:\n%s", out)
	}

	// --json still lists every changed file.
	var doc struct {
		Files []string `json:"files_not_checked_in"`
	}
	if err := json.Unmarshal([]byte(status("--json")), &doc); err != nil {
		t.Fatal(err)
	}
	if strings.Join(doc.Files, " ") != "pages/ac.md pages/ups.md" {
		t.Errorf("files_not_checked_in = %v, want both changed files", doc.Files)
	}

	// One proposal naming two paths, one typed as an absolute path, hides both.
	putUsageFile(t, filepath.Join(dir, "pages", "heat.md"), "# Heat\nedit\n")
	checkin(filepath.Join(dir, "pages", "ac.md"), "pages/heat.md", "--why", "two")
	if out := status(); has(out, "files not checked in:") || has(out, "Pages edited but not checked in:") {
		t.Errorf("a proposal naming two paths should hide both:\n%s", out)
	}

	// A waiting proposal that is no check-in holds no file for check-in: an
	// edit by hand of the file it would change is still offered.
	if out, errOut, code := m.run("The new value.\n", env, "value", "add", "lists/area.md", "garage"); !strings.HasPrefix(out, "proposed ") {
		t.Fatalf("value add exit %d, want a proposal:\n%s%s", code, out, errOut)
	}
	putUsageFile(t, filepath.Join(dir, "lists", "area.md"), "- home: The house.\n- ups: The UPS.\n- ac: The AC.\n- heat: The heat.\n- by-hand: Written by hand.\n")
	if out := status(); !has(out, "files not checked in: lists/area.md (") {
		t.Errorf("a file only a value proposal would change should be offered:\n%s", out)
	}

	// A file whose name has a space and a character outside ASCII is
	// hidden while its check-in waits.
	putUsageFile(t, filepath.Join(dir, "Guides", "café au lait.md"), "# Café\nedit\n")
	if out := status(); !has(out, "Guides/café au lait.md") {
		t.Fatalf("before a proposal the page with the odd name is offered:\n%s", out)
	}
	checkin("./Guides/café au lait.md", "--why", "three")
	for _, l := range strings.Split(status(), "\n") {
		if strings.HasPrefix(l, "files not checked in:") && has(l, "café") {
			t.Errorf("a waiting check-in's file with a space and a non-ASCII character is offered again:\n%s", l)
		}
	}

	// Another command still prints its pages note.
	if out, _, _ := m.run("", env, "now"); !has(out, "Pages edited but not checked in: ") {
		t.Errorf("now should still print the pages note:\n%s", out)
	}
}

var reCheckInConfirm = regexp.MustCompile(`(?m)^topictree confirm (\S+) '([^']*)'$`)

// deadCheckInMachine is a store with a few pages, and what a test of check-in
// proposals needs: an assistant's calls, the user's confirm, and the files
// `status` offers.
type deadCheckInMachine struct {
	t         *testing.T
	m         *usageMachine
	dir       string
	assistant []string
	user      []string
}

func newDeadCheckInMachine(t *testing.T) *deadCheckInMachine {
	t.Helper()
	m := newUsageMachine(t)
	yaml := "format: 3\nowners: [owner@example.com]\nname: work\npaths:\n  'pages/': {kind: page, route: ask}\n  'records/': {kind: record}\n  'lists/': {kind: list}\n"
	dir := m.store("work", map[string]string{
		"topictree.yaml": yaml,
		"pages/ups.md":   "# Ups\n",
		"pages/ac.md":    "# Ac\n",
		"pages/heat.md":  "# Heat\n",
		"pages/gone.md":  "# Gone\n",
		"lists/area.md":  "- home: The house.\n- ups: The UPS.\n- ac: The AC.\n- heat: The heat.\n- gone: The gone.\n- new: The new.\n",
	})
	isolateConfig(t)
	base := []string{"TT_STORE_DIR=" + dir, "CLAUDE_CONFIG_DIR=" + filepath.Join(m.root, "absent")}
	return &deadCheckInMachine{t: t, m: m, dir: dir, assistant: append(append([]string(nil), base...), "CLAUDECODE=1"), user: base}
}

func (d *deadCheckInMachine) page(name, text string) {
	d.t.Helper()
	putUsageFile(d.t, filepath.Join(d.dir, "pages", name+".md"), text)
}

func (d *deadCheckInMachine) status() string {
	d.t.Helper()
	out, errOut, code := d.m.run("", d.assistant, "status")
	if code != 0 {
		d.t.Fatalf("status exit %d:\n%s%s", code, out, errOut)
	}
	return out
}

func (d *deadCheckInMachine) propose(names ...string) (id, text string) {
	d.t.Helper()
	args := []string{"checkin"}
	for _, n := range names {
		args = append(args, "./pages/"+n+".md")
	}
	out, errOut, code := d.m.run("", d.assistant, append(args, "--why", "w")...)
	match := reCheckInConfirm.FindStringSubmatch(out)
	if !strings.HasPrefix(out, "proposed ") || match == nil {
		d.t.Fatalf("checkin exit %d, want a proposal:\n%s%s", code, out, errOut)
	}
	return match[1], match[2]
}

func (d *deadCheckInMachine) confirm(id, text string) {
	d.t.Helper()
	if out, errOut, code := d.m.run("", d.user, "confirm", id, text); code != 0 {
		d.t.Fatalf("confirm exit %d:\n%s%s", code, out, errOut)
	}
}

// offeredPages gives the paths the line `files not checked in:` names and the
// page names the pages note names.
func offeredPages(out string) (files, pages []string) {
	for _, l := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(l, "files not checked in: "):
			list, _, _ := strings.Cut(strings.TrimPrefix(l, "files not checked in: "), " (")
			files = strings.Split(list, ", ")
		case strings.HasPrefix(l, "Pages edited but not checked in: "):
			list, _, _ := strings.Cut(strings.TrimPrefix(l, "Pages edited but not checked in: "), " (")
			pages = strings.Fields(list)
		}
	}
	return files, pages
}

func (d *deadCheckInMachine) wantOffered(label, out string, names ...string) {
	d.t.Helper()
	files, pages := offeredPages(out)
	var wantFiles, wantPages []string
	for _, n := range names {
		wantFiles = append(wantFiles, "pages/"+n+".md")
		wantPages = append(wantPages, n)
	}
	sort.Strings(files)
	sort.Strings(pages)
	if strings.Join(files, " ") != strings.Join(wantFiles, " ") || strings.Join(pages, " ") != strings.Join(wantPages, " ") {
		d.t.Errorf("%s: offered files %v and pages %v, want %v:\n%s", label, files, pages, names, out)
	}
}

// A check-in proposal hides its files only while it can still be confirmed as
// far as they go: once a file has changed in the store since, confirm refuses
// the whole proposal and its files are offered again.
func TestStatusOffersFilesOfDeadCheckIns(t *testing.T) {
	t.Run("propose, correct, propose again, confirm the second, edit by hand", func(t *testing.T) {
		d := newDeadCheckInMachine(t)
		d.page("ups", "# Ups\nfirst\n")
		first, _ := d.propose("ups")
		d.page("ups", "# Ups\ncorrected\n")
		second, text := d.propose("ups")
		d.confirm(second, text)
		d.page("ups", "# Ups\nby hand\n")
		out := d.status()
		d.wantOffered("after the edit by hand", out, "ups")
		if !strings.Contains(out, first) {
			t.Errorf("the first proposal's row is gone:\n%s", out)
		}
	})
	t.Run("the first is confirmed, the corrected text is on the disk", func(t *testing.T) {
		d := newDeadCheckInMachine(t)
		d.page("ac", "# Ac\nfirst\n")
		first, text := d.propose("ac")
		d.page("ac", "# Ac\ncorrected\n")
		d.propose("ac")
		d.confirm(first, text)
		d.wantOffered("corrected page", d.status(), "ac")
	})
	t.Run("a new page: propose, correct, propose again, confirm the second, edit by hand", func(t *testing.T) {
		d := newDeadCheckInMachine(t)
		d.page("new", "# New\nfirst\n")
		d.propose("new")
		d.page("new", "# New\ncorrected\n")
		second, text := d.propose("new")
		d.confirm(second, text)
		d.page("new", "# New\nby hand\n")
		d.wantOffered("new page edited by hand", d.status(), "new")
	})
	t.Run("a new file and a removed file stay hidden while they can be confirmed", func(t *testing.T) {
		d := newDeadCheckInMachine(t)
		d.page("new", "# New\n")
		d.propose("new")
		if err := os.Remove(filepath.Join(d.dir, "pages", "gone.md")); err != nil {
			t.Fatal(err)
		}
		d.propose("gone")
		out := d.status()
		d.wantOffered("new and removed file", out)
		if !strings.Contains(out, "proposals waiting") {
			t.Errorf("the proposals' rows are missing:\n%s", out)
		}
	})
	t.Run("a proposal of two files, one changed in the store since, hides none", func(t *testing.T) {
		d := newDeadCheckInMachine(t)
		d.page("ac", "# Ac\nedit\n")
		d.page("heat", "# Heat\nedit\n")
		d.propose("ac", "heat")
		d.wantOffered("both held by a live proposal", d.status())
		id, text := d.propose("heat")
		d.confirm(id, text)
		d.page("heat", "# Heat\nby hand\n")
		d.wantOffered("one file changed since", d.status(), "ac", "heat")
	})
}
