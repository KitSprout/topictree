package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"topictree/internal/userconf"
)

// backupMachine sets up a machine: config, chat.yaml, commands.yaml, a logs
// file, two installed skills and one of someone else's. It returns the config
// folder and Claude's skills folder.
func backupMachine(t *testing.T) (conf, skills string) {
	t.Helper()
	home := isolateConfig(t)
	claude := filepath.Join(home, "claude")
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	conf = userconf.Dir()
	skills = filepath.Join(claude, "skills")
	put := func(p, s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put(userconf.Path(), "[log]\n")
	put(filepath.Join(conf, "chat.yaml"), "dir: ~/x\n")
	put(filepath.Join(conf, "commands.yaml"), "commands: {}\n")
	put(filepath.Join(conf, "logs", "usage.log"), "secret\n")
	put(filepath.Join(skills, "topictree", ".sources"), `{"topictree":{"files":{}},"topictree-main":{"files":{}}}`)
	put(filepath.Join(skills, "topictree", "SKILL.md"), "core\n")
	put(filepath.Join(skills, "topictree-main", "SKILL.md"), "main\n")
	put(filepath.Join(skills, "topictree-main", "sub", "a.md"), "a\n")
	put(filepath.Join(skills, "other", "SKILL.md"), "not ours\n")
	return conf, skills
}

func backupFiles(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	slices.Sort(out)
	return out
}

func TestBackupContents(t *testing.T) {
	conf, _ := backupMachine(t)
	dir, same, err := makeBackup(backupParent(), true)
	if err != nil || same {
		t.Fatalf("makeBackup: %q %v %v", dir, same, err)
	}
	want := []string{"chat.yaml", "commands.yaml", "config", "skills/topictree-main/SKILL.md", "skills/topictree-main/sub/a.md", "skills/topictree/.sources", "skills/topictree/SKILL.md"}
	if got := backupFiles(t, dir); !slices.Equal(got, want) {
		t.Fatalf("files %v, want %v", got, want)
	}
	if filepath.Dir(dir) != filepath.Join(conf, "backups") {
		t.Errorf("backup in %s", dir)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "chat.yaml")); string(b) != "dir: ~/x\n" {
		t.Errorf("chat.yaml copy: %q", b)
	}
	skipOnWindows(t, "file modes")
	for _, p := range []string{dir, filepath.Join(dir, "skills"), filepath.Join(dir, "skills", "topictree-main", "sub")} {
		if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o700 {
			t.Errorf("%s is %v", p, fi.Mode().Perm())
		}
	}
	for _, p := range []string{"config", "skills/topictree-main/sub/a.md"} {
		if fi, _ := os.Stat(filepath.Join(dir, p)); fi.Mode().Perm() != 0o600 {
			t.Errorf("%s is %v", p, fi.Mode().Perm())
		}
	}
}

func TestBackupNoClaudeFolderNoFiles(t *testing.T) {
	home := isolateConfig(t)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, "nothing"))
	if dir, same, err := makeBackup(backupParent(), true); dir != "" || same || err != nil {
		t.Errorf("empty machine: %q %v %v", dir, same, err)
	}
	if err := os.MkdirAll(userconf.Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(userconf.Path(), []byte("[log]\n"), 0o644)
	dir, _, err := makeBackup(backupParent(), true)
	if err != nil || !slices.Equal(backupFiles(t, dir), []string{"config"}) {
		t.Errorf("config only: %q %v", dir, err)
	}
}

func TestBackupIdentical(t *testing.T) {
	conf, _ := backupMachine(t)
	first, _, err := makeBackup(backupParent(), true)
	if err != nil {
		t.Fatal(err)
	}
	dir, same, err := makeBackup(backupParent(), true)
	if err != nil || !same || dir != first {
		t.Fatalf("second: %q %v %v", dir, same, err)
	}
	if n := len(backupFolders(filepath.Join(conf, "backups"))); n != 1 {
		t.Errorf("%d folders", n)
	}
	os.WriteFile(filepath.Join(conf, "chat.yaml"), []byte("dir: ~/y\n"), 0o644)
	if _, same, _ := makeBackup(backupParent(), true); same {
		t.Error("changed bytes counted as identical")
	}
	// A file that is no longer there is a difference too.
	latest, _, _ := makeBackup(backupParent(), true)
	os.Remove(filepath.Join(conf, "commands.yaml"))
	if d, same, _ := makeBackup(backupParent(), true); same || d == latest {
		t.Error("a removed file counted as identical")
	}
}

func TestBackupRotationKeepsThree(t *testing.T) {
	conf, _ := backupMachine(t)
	parent := filepath.Join(conf, "backups")
	os.MkdirAll(filepath.Join(parent, "mine"), 0o755)
	os.WriteFile(filepath.Join(parent, "config-before-0.14.0"), []byte("old"), 0o600)
	os.MkdirAll(filepath.Join(parent, "2020-01-01-000000.txt"), 0o755)
	base := time.Now().Add(-10 * time.Hour)
	for i := range 5 {
		d := filepath.Join(parent, time.Date(2026, 12, 1+i, 9, 0, 0, 0, time.Local).Format("2006-01-02-150405"))
		os.MkdirAll(d, 0o755)
		os.WriteFile(filepath.Join(d, "config"), []byte("x"), 0o600)
		mt := base.Add(time.Duration(i) * time.Hour)
		os.Chtimes(d, mt, mt)
	}
	dir, same, err := makeBackup(parent, true)
	if err != nil || same {
		t.Fatal(dir, same, err)
	}
	got := backupFolders(parent)
	want := []string{filepath.Base(dir), "2026-12-05-090000", "2026-12-04-090000"}
	if !slices.Equal(got, want) {
		t.Errorf("kept %v, want %v", got, want)
	}
	for _, keep := range []string{"mine", "config-before-0.14.0", "2020-01-01-000000.txt"} {
		if _, err := os.Lstat(filepath.Join(parent, keep)); err != nil {
			t.Errorf("%s: %v", keep, err)
		}
	}
}

func TestBackupRotationByModTime(t *testing.T) {
	conf, _ := backupMachine(t)
	parent := filepath.Join(conf, "backups")
	// Names run backwards after a clock change: the name that sorts last is the oldest.
	mk := func(name string, age time.Duration) {
		d := filepath.Join(parent, name)
		os.MkdirAll(d, 0o755)
		os.WriteFile(filepath.Join(d, "config"), []byte("x"), 0o600)
		mt := time.Now().Add(-age)
		os.Chtimes(d, mt, mt)
	}
	mk("2030-01-01-000000", 5*time.Hour) // oldest by time, newest by name
	mk("2026-01-01-000000", 1*time.Hour)
	mk("2026-02-01-000000", 2*time.Hour)
	mk("2026-03-01-000000", 3*time.Hour)
	if _, _, err := makeBackup(parent, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(parent, "2030-01-01-000000")); err == nil {
		t.Error("the oldest by time survived because its name sorts last")
	}
	if _, err := os.Stat(filepath.Join(parent, "2026-01-01-000000")); err != nil {
		t.Error("the newest by time was removed")
	}
}

func TestBackupNameClash(t *testing.T) {
	conf, _ := backupMachine(t)
	prev := backupNow
	backupNow = func() time.Time { return time.Date(2026, 12, 11, 9, 30, 0, 0, time.Local) }
	t.Cleanup(func() { backupNow = prev })
	a, _, err := makeBackup(backupParent(), true)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(conf, "chat.yaml"), []byte("dir: ~/z\n"), 0o644)
	b, same, err := makeBackup(backupParent(), true)
	if err != nil || same {
		t.Fatal(b, same, err)
	}
	if filepath.Base(a) != "2026-12-11-093000" || filepath.Base(b) != "2026-12-11-093000-2" {
		t.Errorf("names %s, %s", a, b)
	}
}

func TestBackupSkipsLinks(t *testing.T) {
	skipOnWindows(t, "symbolic links")
	_, skills := backupMachine(t)
	outside := filepath.Join(t.TempDir(), "outside.md")
	os.WriteFile(outside, []byte("outside\n"), 0o644)
	link := filepath.Join(skills, "topictree-main", "link.md")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	dirlink := filepath.Join(skills, "topictree-main", "linkdir")
	os.Symlink(filepath.Dir(outside), dirlink)
	r, err := backupRun(backupParent(), true)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range backupFiles(t, r.dir) {
		if strings.Contains(f, "link") || strings.Contains(f, "outside") {
			t.Errorf("copied %s", f)
		}
	}
	const why = "a link is not followed"
	want1 := []backupNote{{dirlink, why}, {link, why}}
	want2 := []backupNote{{link, why}, {dirlink, why}}
	if !slices.Equal(r.notes, want1) && !slices.Equal(r.notes, want2) {
		t.Errorf("notes %v", r.notes)
	}
}

func TestBackupDirNeverDeletes(t *testing.T) {
	backupMachine(t)
	dest := filepath.Join(t.TempDir(), "safe")
	for i := range 5 {
		d := filepath.Join(dest, time.Date(2026, 12, 1+i, 9, 0, 0, 0, time.Local).Format("2006-01-02-150405"))
		os.MkdirAll(d, 0o755)
		os.WriteFile(filepath.Join(d, "config"), []byte("x"), 0o600)
	}
	os.WriteFile(filepath.Join(dest, "keep.txt"), []byte("k"), 0o600)
	partial := filepath.Join(dest, "2020-01-01-000000.partial")
	os.MkdirAll(partial, 0o755)
	old := time.Now().Add(-5 * time.Hour)
	os.Chtimes(partial, old, old)
	if _, _, err := makeBackup(dest, false); err != nil {
		t.Fatal(err)
	}
	if n := len(backupFolders(dest)); n != 6 {
		t.Errorf("%d dated folders, want 6", n)
	}
	for _, p := range []string{"keep.txt", "2020-01-01-000000.partial"} {
		if _, err := os.Lstat(filepath.Join(dest, p)); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
}

func TestBackupPartialCleanup(t *testing.T) {
	conf, _ := backupMachine(t)
	parent := filepath.Join(conf, "backups")
	mk := func(name string, age time.Duration) string {
		d := filepath.Join(parent, name)
		os.MkdirAll(d, 0o755)
		mt := time.Now().Add(-age)
		os.Chtimes(d, mt, mt)
		return d
	}
	oldP := mk("2026-01-01-000000.partial", 2*time.Hour)
	newP := mk("2026-01-02-000000.partial", 5*time.Minute)
	other := mk("mine.partial", 5*time.Hour)
	if _, _, err := makeBackup(parent, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(oldP); err == nil {
		t.Error("old partial kept")
	}
	for _, p := range []string{newP, other} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s removed", p)
		}
	}
	if n := len(backupFolders(parent)); n != 1 {
		t.Errorf("partials counted: %d folders", n)
	}
}

func TestBackupDirInRepoRefused(t *testing.T) {
	backupMachine(t)
	repo := t.TempDir()
	if out, err := exec.Command("git", "-C", repo, "init", "-q").CombinedOutput(); err != nil {
		t.Skipf("no git: %v %s", err, out)
	}
	for _, d := range []string{repo, filepath.Join(repo, "new", "sub")} {
		if !insideGitWorkTree(d) {
			t.Errorf("%s not seen as in a work tree", d)
		}
	}
	if insideGitWorkTree(t.TempDir()) {
		t.Error("plain folder seen as in a work tree")
	}
	out, code := runCaptured(t, func() { cmdBackup([]string{"--dir", filepath.Join(repo, "b")}) })
	if code == 0 || !strings.Contains(out, "git work tree") {
		t.Errorf("code %d: %s", code, out)
	}
	if _, err := os.Stat(filepath.Join(repo, "b")); err == nil {
		t.Error("folder made in the repository")
	}
	if _, code := runCaptured(t, func() { cmdBackup([]string{"--dir", "relative"}) }); code == 0 {
		t.Error("relative --dir accepted")
	}
}

// runCaptured runs f, which may end in a refusal, and returns what it said
// and the exit status.
func runCaptured(t *testing.T, f func()) (out string, code int) {
	t.Helper()
	o, _ := captureStd(t)
	func() {
		defer func() {
			if r := recover(); r != nil {
				e, ok := r.(exitErr)
				if !ok {
					panic(r)
				}
				code = e.code
				o.WriteString(e.msg)
			}
		}()
		f()
	}()
	return o.String(), code
}

func TestBackupKeepsTheNewOneAfterAClockStepBack(t *testing.T) {
	conf, _ := backupMachine(t)
	parent := filepath.Join(conf, "backups")
	future := time.Now().Add(48 * time.Hour)
	names := []string{"2030-01-01-000000", "2030-01-02-000000", "2030-01-03-000000"}
	for i, n := range names {
		d := filepath.Join(parent, n)
		os.MkdirAll(d, 0o755)
		os.WriteFile(filepath.Join(d, "config"), []byte("x"), 0o600)
		mt := future.Add(time.Duration(i) * time.Hour)
		os.Chtimes(d, mt, mt)
	}
	dir, _, err := makeBackup(parent, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("the new backup was removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(parent, names[0])); err == nil {
		t.Error("the oldest of the others stayed")
	}
	if n := len(backupFolders(parent)); n != 3 {
		t.Errorf("%d folders", n)
	}
}

func TestBackupDirRefusedInBackupsOrSkills(t *testing.T) {
	conf, skills := backupMachine(t)
	for _, d := range []string{
		filepath.Join(conf, "backups"),
		filepath.Join(conf, "backups", "mine"),
		skills,
		filepath.Join(skills, "topictree-main", "x"),
	} {
		out, code := runCaptured(t, func() { cmdBackup([]string{"--dir", d}) })
		if code == 0 || !strings.Contains(out, "must not go") {
			t.Errorf("%s: code %d: %s", d, code, out)
		}
	}
	skipOnWindows(t, "symbolic links")
	link := filepath.Join(t.TempDir(), "viaLink")
	if err := os.Symlink(skills, link); err != nil {
		t.Fatal(err)
	}
	if _, code := runCaptured(t, func() { cmdBackup([]string{"--dir", filepath.Join(link, "new")}) }); code == 0 {
		t.Error("a link into the skills folder was accepted")
	}
	if _, code := runCaptured(t, func() { cmdBackup([]string{"--dir", filepath.Join(t.TempDir(), "ok")}) }); code != 0 {
		t.Error("an ordinary folder was refused")
	}
}

// A link to a folder inside a repository is refused as the repository is:
// the folders above the link hold no .git, the ones above its target do.
func TestBackupDirLinkIntoRepoRefused(t *testing.T) {
	needSymlink(t)
	backupMachine(t)
	repo := t.TempDir()
	if out, err := exec.Command("git", "-C", repo, "init", "-q").CombinedOutput(); err != nil {
		t.Skipf("no git: %v %s", err, out)
	}
	inner := filepath.Join(repo, "inner")
	if err := os.MkdirAll(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "viaLink")
	if err := os.Symlink(inner, link); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{link, filepath.Join(link, "new", "sub")} {
		if !insideGitWorkTree(d) {
			t.Errorf("%s, a link into a repository, not seen as in a work tree", d)
		}
	}
	out, code := runCaptured(t, func() { cmdBackup([]string{"--dir", filepath.Join(link, "b")}) })
	if code == 0 || !strings.Contains(out, "git work tree") {
		t.Errorf("code %d: %s", code, out)
	}
	if _, err := os.Stat(filepath.Join(inner, "b")); err == nil {
		t.Error("folder made in the repository")
	}
}

// A skill subfolder that cannot be read fails the backup, naming it, as an
// unreadable file does; nothing is made.
func TestBackupUnreadableSkillFolderFails(t *testing.T) {
	skipOnWindows(t, "folder permissions")
	if os.Geteuid() == 0 {
		t.Skip("root reads a folder of mode 000")
	}
	_, skills := backupMachine(t)
	sub := filepath.Join(skills, "topictree-main", "sub")
	if err := os.Chmod(sub, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(sub, 0o755) })
	dir, _, err := makeBackup(backupParent(), true)
	if err == nil || !strings.Contains(err.Error(), sub) {
		t.Errorf("backup %q: err %v; want an error naming %s", dir, err, sub)
	}
	if n := len(backupFolders(backupParent())); n != 0 {
		t.Errorf("%d backups made", n)
	}
	out, code := runCaptured(t, func() { cmdBackup(nil) })
	if code == 0 || !strings.Contains(out, "could not back up: a skill folder cannot be read: ") || !strings.Contains(out, sub) {
		t.Errorf("code %d: %s", code, out)
	}
}

func TestBackupUnreadableSingleFileFails(t *testing.T) {
	skipOnWindows(t, "directory permissions")
	conf, _ := backupMachine(t)
	if err := os.Chmod(conf, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(conf, 0o755) })
	if f, err := os.Open(conf); err == nil {
		f.Close()
		t.Skip("permissions are not enforced here")
	}
	_, _, err := backupPlan()
	if err == nil || !strings.Contains(err.Error(), "config") {
		t.Errorf("err %v, want one naming the file", err)
	}
}

func TestBackupUnreadableSkillsFolderFails(t *testing.T) {
	skipOnWindows(t, "directory permissions")
	_, skills := backupMachine(t)
	if err := os.Chmod(skills, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(skills, 0o755) })
	if f, err := os.Open(skills); err == nil {
		f.Close()
		t.Skip("permissions are not enforced here")
	}
	_, _, err := backupPlan()
	if err == nil || !strings.Contains(err.Error(), "skills") {
		t.Errorf("err %v, want one naming the folder", err)
	}
}

func TestBackupUnreadableSkillRecordFails(t *testing.T) {
	skipOnWindows(t, "directory permissions")
	_, skills := backupMachine(t)
	dir := filepath.Join(skills, "topictree")
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	if f, err := os.Open(dir); err == nil {
		f.Close()
		t.Skip("permissions are not enforced here")
	}
	_, _, err := backupPlan()
	if err == nil || !strings.Contains(err.Error(), "skill record") {
		t.Errorf("err %v, want one naming the unreadable skill record", err)
	}
}

func TestBackupFolderRecordLinkIsANote(t *testing.T) {
	skipOnWindows(t, "symbolic links")
	_, skills := backupMachine(t)
	target := filepath.Join(t.TempDir(), "rec")
	if err := os.WriteFile(target, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{".sources", "VERSION"} {
		link := filepath.Join(skills, "topictree-main", name)
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}
	items, notes, err := backupPlan()
	if err != nil {
		t.Fatal(err)
	}
	if len(items) == 0 {
		t.Error("no items")
	}
	for _, name := range []string{".sources", "VERSION"} {
		if !slices.Contains(notes, backupNote{filepath.Join(skills, "topictree-main", name), "a link is not followed"}) {
			t.Errorf("notes %v lack the %s link", notes, name)
		}
	}
}

func TestBackupSharedRecordLinkFails(t *testing.T) {
	skipOnWindows(t, "symbolic links")
	_, skills := backupMachine(t)
	rec := filepath.Join(skills, "topictree", ".sources")
	b, err := os.ReadFile(rec)
	if err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(t.TempDir(), "rec")
	if err := os.WriteFile(real, b, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(rec); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, rec); err != nil {
		t.Fatal(err)
	}
	_, _, err = backupPlan()
	if err == nil || !strings.Contains(err.Error(), rec) {
		t.Errorf("err %v, want one naming %s", err, rec)
	}
}

func TestBackupInvalidSharedRecordFails(t *testing.T) {
	_, skills := backupMachine(t)
	rec := filepath.Join(skills, "topictree", ".sources")
	for _, body := range []string{"{", "null"} {
		if err := os.WriteFile(rec, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		_, _, err := backupPlan()
		if err == nil || !strings.Contains(err.Error(), rec) {
			t.Errorf("%q: err %v, want one naming %s", body, err, rec)
		}
	}
}

func TestBackupModeOnlyChangeMakesNewBackup(t *testing.T) {
	skipOnWindows(t, "execute bits")
	_, skills := backupMachine(t)
	script := filepath.Join(skills, "topictree-main", "run.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(script, 0o644); err != nil {
		t.Fatal(err)
	}
	parent := backupParent()
	if _, same, err := makeBackup(parent, true); err != nil || same {
		t.Fatal(same, err)
	}
	if _, same, err := makeBackup(parent, true); err != nil || !same {
		t.Fatalf("unchanged: same %v, %v", same, err)
	}
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, same, err := makeBackup(parent, true); err != nil || same {
		t.Errorf("mode-only change: same %v, %v; want a new backup", same, err)
	}
}

func TestBackupFutureFolderStaysComparable(t *testing.T) {
	conf, _ := backupMachine(t)
	parent := filepath.Join(conf, "backups")
	d := filepath.Join(parent, "2030-01-01-000000")
	os.MkdirAll(d, 0o755)
	os.WriteFile(filepath.Join(d, "config"), []byte("x"), 0o600)
	future := time.Now().Add(48 * time.Hour)
	os.Chtimes(d, future, future)
	a, same, err := makeBackup(parent, true)
	if err != nil || same {
		t.Fatal(a, same, err)
	}
	fa, _ := os.Stat(a)
	if !fa.ModTime().After(future) {
		t.Errorf("new folder mtime %v is not after %v", fa.ModTime(), future)
	}
	b, same, err := makeBackup(parent, true)
	if err != nil || !same || b != a {
		t.Errorf("second run: %s %v %v, want same as %s", b, same, err, a)
	}
}

func TestBackupIgnoresImpossibleDates(t *testing.T) {
	conf, _ := backupMachine(t)
	parent := filepath.Join(conf, "backups")
	bogus := filepath.Join(parent, "2026-99-99-999999")
	os.MkdirAll(bogus, 0o755)
	for _, n := range []string{"2026-01-01-000000", "2026-02-01-000000", "2026-03-01-000000"} {
		os.MkdirAll(filepath.Join(parent, n), 0o755)
		os.WriteFile(filepath.Join(parent, n, "config"), []byte("x"), 0o600)
	}
	old := time.Now().Add(-100 * time.Hour)
	os.Chtimes(bogus, old, old)
	if slices.Contains(backupFolders(parent), "2026-99-99-999999") {
		t.Error("an impossible date was counted")
	}
	if _, _, err := makeBackup(parent, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(bogus); err != nil {
		t.Errorf("a folder the command never made was removed: %v", err)
	}
}

func TestBackupKeepsExecuteBit(t *testing.T) {
	skipOnWindows(t, "execute bits")
	_, skills := backupMachine(t)
	script := filepath.Join(skills, "topictree-main", "run.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	r, err := backupRun(backupParent(), true)
	if err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(r.dir, "skills", "topictree-main", "run.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o700 {
		t.Errorf("mode %v; want 0700", fi.Mode().Perm())
	}
	fi, err = os.Stat(filepath.Join(r.dir, "skills", "topictree-main", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("plain file mode %v, want 0600", fi.Mode().Perm())
	}
}

// A backup run from an assistant's shell or a job deletes nothing: the older
// backups stay, and it says so. A person's backup rotates as before.
func TestBackupByAssistantKeepsOlder(t *testing.T) {
	conf, _ := backupMachine(t)
	parent := filepath.Join(conf, "backups")
	base := time.Now().Add(-10 * time.Hour)
	for i := range 4 {
		d := filepath.Join(parent, time.Date(2026, 12, 1+i, 9, 0, 0, 0, time.Local).Format("2006-01-02-150405"))
		os.MkdirAll(d, 0o755)
		os.WriteFile(filepath.Join(d, "config"), []byte("x"), 0o600)
		mt := base.Add(time.Duration(i) * time.Hour)
		os.Chtimes(d, mt, mt)
	}
	partial := filepath.Join(parent, "2026-11-01-000000.partial")
	os.MkdirAll(partial, 0o700)
	old := time.Now().Add(-5 * time.Hour)
	os.Chtimes(partial, old, old)
	for i, env := range [][2]string{{"CLAUDECODE", "1"}, {"TOPICTREE_JOB", "nightly"}} {
		t.Run(env[0], func(t *testing.T) {
			t.Setenv(env[0], env[1])
			os.WriteFile(filepath.Join(conf, "chat.yaml"), []byte("dir: ~/assistant"+strconv.Itoa(i)+"\n"), 0o644)
			out, code := runCaptured(t, func() { cmdBackup(nil) })
			if code != 0 || !strings.Contains(out, "Backed up ") || !strings.Contains(out, "Older backups were kept: only a backup a person runs removes them.") {
				t.Errorf("backup gave %d %q", code, out)
			}
			if n := len(backupFolders(parent)); n != 5+i {
				t.Errorf("%d backup folders, want %d: %v", n, 5+i, backupFolders(parent))
			}
			if _, err := os.Stat(partial); err != nil {
				t.Errorf("the old .partial was removed: %v", err)
			}
		})
	}
	os.WriteFile(filepath.Join(conf, "chat.yaml"), []byte("dir: ~/person\n"), 0o644)
	out, code := runCaptured(t, func() { cmdBackup(nil) })
	if code != 0 || strings.Contains(out, "Older backups were kept") {
		t.Errorf("a person's backup gave %d %q", code, out)
	}
	if n := len(backupFolders(parent)); n != backupKeep {
		t.Errorf("a person's backup kept %d folders, want %d", n, backupKeep)
	}
	if _, err := os.Stat(partial); err == nil {
		t.Error("a person's backup left the old .partial")
	}
}

// makeBackup copies this machine's TopicTree files into a new dated folder in
// parent. With rotate, it first removes old unfinished copies and afterwards
// keeps only the newest backupKeep dated folders there. same: the newest
// backup held the same files, none was made, and dir names it. dir is "" when
// the machine has nothing to copy.
func makeBackup(parent string, rotate bool) (dir string, same bool, err error) {
	r, err := backupRun(parent, rotate)
	return r.dir, r.same, err
}

// Folders that look like a backup's name but are not one the command makes
// (a suffix of -0, -1, -01 or -1000) stay when the rotation runs.
func TestBackupRotationKeepsForeignLookalikes(t *testing.T) {
	conf, _ := backupMachine(t)
	parent := filepath.Join(conf, "backups")
	old := time.Now().Add(-48 * time.Hour)
	foreign := []string{"2026-01-01-120000-0", "2026-01-01-120000-1", "2026-01-01-120000-01", "2026-01-01-120000-1000"}
	for _, n := range foreign {
		d := filepath.Join(parent, n)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(d, old, old); err != nil {
			t.Fatal(err)
		}
	}
	var own []string
	for i := range 4 {
		n := time.Date(2026, 12, 1+i, 9, 0, 0, 0, time.Local).Format("2006-01-02-150405")
		own = append(own, n)
		d := filepath.Join(parent, n)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "config"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		mt := time.Now().Add(-time.Duration(10-i) * time.Hour)
		if err := os.Chtimes(d, mt, mt); err != nil {
			t.Fatal(err)
		}
	}
	dir, same, err := makeBackup(parent, true)
	if err != nil {
		t.Fatal(err)
	}
	if same || dir == "" {
		t.Fatalf("makeBackup gave dir %q, same %v, want a new backup", dir, same)
	}
	for _, n := range foreign {
		if _, err := os.Lstat(filepath.Join(parent, n)); err != nil {
			t.Errorf("%s was removed: %v", n, err)
		}
	}
	for _, n := range own[:2] {
		if _, err := os.Lstat(filepath.Join(parent, n)); !os.IsNotExist(err) {
			t.Errorf("the older backup %s stayed: %v", n, err)
		}
	}
	for _, p := range []string{filepath.Join(parent, own[2]), filepath.Join(parent, own[3]), dir} {
		if _, err := os.Lstat(p); err != nil {
			t.Errorf("%s was removed: %v", p, err)
		}
	}
	if n := len(backupFolders(parent)); n != backupKeep {
		t.Errorf("%d backups kept, want %d", n, backupKeep)
	}
}

func TestBackupNamePatternMatchesOnlyWhatIsMade(t *testing.T) {
	for n, want := range map[string]bool{
		"2026-12-11-093000": true, "2026-12-11-093000-2": true, "2026-12-11-093000-9": true,
		"2026-12-11-093000-10": true, "2026-12-11-093000-999": true,
		"2026-12-11-093000-0": false, "2026-12-11-093000-1": false, "2026-12-11-093000-01": false,
		"2026-12-11-093000-1000": false, "2026-12-11-093000-": false,
	} {
		if got := backupNamePattern.MatchString(n); got != want {
			t.Errorf("%s: matches %v, want %v", n, got, want)
		}
	}
}

// A path of the three files that is there and is no file stops the backup
// with an error cmdBackup can tell, and no dated folder is made.
func TestBackupFolderInPlaceOfAFileFails(t *testing.T) {
	for _, name := range []string{"config", "chat.yaml", "commands.yaml"} {
		t.Run(name, func(t *testing.T) {
			conf, _ := backupMachine(t)
			p := filepath.Join(conf, name)
			if name == "config" {
				p = userconf.Path()
			}
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(p, 0o755); err != nil {
				t.Fatal(err)
			}
			_, _, err := makeBackup(backupParent(), true)
			var nf *notAFileError
			if !errors.As(err, &nf) || err.Error() != p+" is not a file" {
				t.Fatalf("err %v, want %q", err, p+" is not a file")
			}
			if n := len(backupFolders(backupParent())); n != 0 {
				t.Errorf("%d backups made", n)
			}
			out, code := runCaptured(t, func() { cmdBackup(nil) })
			if code != 1 || !strings.Contains(out, "could not back up: "+p+" is not a file. Nothing backed up.") {
				t.Errorf("backup gave %d %q", code, out)
			}
		})
	}
}

// Another error of backup does not get the ending of the one for a path that
// is no file.
func TestBackupOtherErrorHasNoNothingBackedUpEnding(t *testing.T) {
	skipOnWindows(t, "directory permissions")
	_, skills := backupMachine(t)
	if err := os.Chmod(skills, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(skills, 0o755) })
	if f, err := os.Open(skills); err == nil {
		f.Close()
		t.Skip("permissions are not enforced here")
	}
	out, code := runCaptured(t, func() { cmdBackup(nil) })
	if code != 1 || strings.Contains(out, "Nothing backed up.") || !strings.Contains(out, "could not back up: ") {
		t.Errorf("backup gave %d %q", code, out)
	}
}

// The reasons of the notes: a link anywhere (also where a skill folder
// should be), a plain file where a skill folder should be, and, inside a skill
// folder, what is neither a file nor a folder.
func TestBackupNoteReasons(t *testing.T) {
	skipOnWindows(t, "symbolic links and FIFOs")
	_, skills := backupMachine(t)
	main := filepath.Join(skills, "topictree-main")
	outside := filepath.Join(t.TempDir(), "x")
	os.WriteFile(outside, []byte("x"), 0o644)
	link := filepath.Join(main, "link.md")
	if err := os.Symlink(outside, link); err != nil {
		t.Skip("no symbolic links here")
	}
	fifo := filepath.Join(main, "pipe")
	if !makeFIFO(t, fifo) {
		t.Skip("no FIFOs here")
	}
	// a plain file and a link where skill folders should be
	rec := filepath.Join(skills, "topictree", ".sources")
	if err := os.WriteFile(rec, []byte(`{"topictree":{"files":{}},"topictree-main":{"files":{}},"asfile":{"files":{}},"aslink":{"files":{}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	asfile := filepath.Join(skills, "asfile")
	os.WriteFile(asfile, []byte("x"), 0o644)
	aslink := filepath.Join(skills, "aslink")
	os.Symlink(filepath.Dir(outside), aslink)
	_, notes, err := backupPlan()
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []backupNote{
		{link, "a link is not followed"},
		{fifo, "it is neither a file nor a folder"},
		{asfile, "it is not a folder"},
		{aslink, "a link is not followed"},
	} {
		if !slices.Contains(notes, w) {
			t.Errorf("notes %v lack %v", notes, w)
		}
	}
	out, code := runCaptured(t, func() { cmdBackup(nil) })
	if code != 0 || !strings.Contains(out, "Left out "+fifo+": it is neither a file nor a folder.\n") || !strings.Contains(out, "Left out "+asfile+": it is not a folder.\n") || !strings.Contains(out, "Left out "+link+": a link is not followed.\n") {
		t.Errorf("backup gave %d %q", code, out)
	}
}

// A settings path that is a link to a regular file (a dotfiles setup) is
// copied as the file it names, and nothing is left out; a link to a folder is
// refused like a folder.
func TestBackupSettingsLinkIsCopiedAsItsFile(t *testing.T) {
	skipOnWindows(t, "symbolic links")
	conf, _ := backupMachine(t)
	elsewhere := t.TempDir()
	paths := map[string]string{
		"config":        userconf.Path(),
		"chat.yaml":     filepath.Join(conf, "chat.yaml"),
		"commands.yaml": filepath.Join(conf, "commands.yaml"),
	}
	want := map[string]string{}
	for name, p := range paths {
		body := "bytes of " + name + "\n"
		real := filepath.Join(elsewhere, "real-"+name)
		if err := os.WriteFile(real, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(real, p); err != nil {
			t.Skip("no symbolic links here")
		}
		want[filepath.Base(p)] = body
	}
	r, err := backupRun(backupParent(), true)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.notes) != 0 {
		t.Errorf("notes %v, want none", r.notes)
	}
	for name, body := range want {
		got, err := os.ReadFile(filepath.Join(r.dir, name))
		if err != nil || string(got) != body {
			t.Errorf("%s in the backup: %q, %v; want %q", name, got, err, body)
		}
	}
	// a link to a folder is refused like a folder
	for name, p := range paths {
		t.Run(name, func(t *testing.T) {
			saved, err := os.Readlink(p)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { os.Remove(p); os.Symlink(saved, p) }()
			os.Remove(p)
			if err := os.Symlink(elsewhere, p); err != nil {
				t.Fatal(err)
			}
			_, _, err = backupPlan()
			var nf *notAFileError
			if !errors.As(err, &nf) {
				t.Errorf("err %v, want a path that is not a file", err)
			}
		})
	}
}
