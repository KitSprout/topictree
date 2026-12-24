package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"topictree/internal/atomicfile"
	"topictree/internal/userconf"
)

// backupKeep is how many dated backup folders the default place keeps.
const backupKeep = 3

// backupNow is the clock that names a backup folder (the call's clock, local
// time); a test sets it.
var backupNow = func() time.Time {
	now, _ := clock()
	return now.Local()
}

// backupName matches the folder names this command makes: the stamp alone, or
// with -2 to -999 when several are made in one second. Anything else in the
// backups folder is not its own and is never counted or removed.
var backupNamePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}-\d{6}(-([2-9]|[1-9]\d{1,2}))?$`)

type backupNameMatcher struct{}

// MatchString says whether s is a name this command makes: the pattern, and a
// date and time that exist.
func (backupNameMatcher) MatchString(s string) bool {
	if !backupNamePattern.MatchString(s) {
		return false
	}
	_, err := time.Parse("2006-01-02-150405", s[:17])
	return err == nil
}

var backupName = backupNameMatcher{}

// backupParent is the default place for backups: backups/ in the config folder.
func backupParent() string {
	d := userconf.Dir()
	if d == "" {
		return ""
	}
	return filepath.Join(d, "backups")
}

// backupItem is one file to copy: its path inside the backup and where it is now.
type backupItem struct{ rel, src string }

// notAFileError is the error for a path of the config file, chat.yaml or
// commands.yaml that is there and is no regular file (a folder, a pipe), after
// links are followed: cmdBackup tells it from the others.
type notAFileError struct{ path string }

func (e *notAFileError) Error() string { return e.path + " is not a file" }

// backupNote is something a backup leaves out, and why.
type backupNote struct{ path, why string }

const (
	noteLink    = "a link is not followed"
	noteNoDir   = "it is not a folder"
	noteNoThing = "it is neither a file nor a folder"
)

// backupPlan lists what a backup holds and what it leaves out: a link, a plain
// file where a skill folder should be, and in a skill folder what is neither a
// file nor a folder. A skill folder that cannot be read, and a path of the
// three files that is there and is no file, are errors naming it. What is
// left out is named in a note, never in silence, with one exception: one of
// the three files that is a link leading nowhere counts as not there. A link
// inside a skill folder is left out and noted, and so is what a linked folder
// holds.
func backupPlan() (items []backupItem, notes []backupNote, err error) {
	files := []string{userconf.Path()}
	if p, err := chatConfigPath(); err == nil {
		files = append(files, p)
	}
	files = append(files, localCommandsFile())
	for _, p := range files {
		if p == "" {
			continue
		}
		// A file that is a link to a regular file is copied as the file it
		// names: a dotfiles setup keeps these files that way.
		fi, err := os.Stat(p)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, nil, fmt.Errorf("a TopicTree file cannot be read: %w", err)
		}
		if !fi.Mode().IsRegular() {
			return nil, nil, &notAFileError{p}
		}
		items = append(items, backupItem{filepath.Base(p), p})
	}
	cd := claudeDir()
	if cd == "" {
		return items, notes, nil
	}
	root := filepath.Join(cd, "skills")
	if _, err := os.ReadDir(root); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, fmt.Errorf("the skills folder cannot be read: %w", err)
	}
	prior, err := priorSkillsChecked(root)
	if err != nil {
		return nil, nil, fmt.Errorf("a skill record cannot be read: %w", err)
	}
	var names []string
	for name := range prior {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		top := filepath.Join(root, name)
		fi, err := os.Lstat(top)
		if err != nil {
			continue
		}
		if fi.Mode()&fs.ModeSymlink != 0 {
			notes = append(notes, backupNote{top, noteLink})
			continue
		}
		if !fi.IsDir() {
			notes = append(notes, backupNote{top, noteNoDir})
			continue
		}
		err = filepath.WalkDir(top, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return fmt.Errorf("a skill folder cannot be read: %w", err)
			}
			if p == top {
				return nil
			}
			rel, _ := filepath.Rel(root, p)
			switch {
			case d.Type()&fs.ModeSymlink != 0:
				notes = append(notes, backupNote{p, noteLink})
			case d.IsDir():
			case d.Type().IsRegular():
				items = append(items, backupItem{"skills/" + filepath.ToSlash(rel), p})
			default:
				notes = append(notes, backupNote{p, noteNoThing})
			}
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
	}
	return items, notes, nil
}

func fileDigest(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return string(h.Sum(nil)), nil
}

// backupFolders are the dated folders in parent, newest first by modification
// time (a clock change can put the names out of order), ties by name.
func backupFolders(parent string) []string {
	entries, _ := os.ReadDir(parent)
	type dated struct {
		name string
		mod  time.Time
	}
	var all []dated
	for _, e := range entries {
		if !backupName.MatchString(e.Name()) {
			continue
		}
		if fi, err := e.Info(); err == nil && fi.Mode().IsDir() {
			all = append(all, dated{e.Name(), fi.ModTime()})
		}
	}
	slices.SortFunc(all, func(a, b dated) int {
		if c := b.mod.Compare(a.mod); c != 0 {
			return c
		}
		return strings.Compare(b.name, a.name)
	})
	names := make([]string, len(all))
	for i, d := range all {
		names[i] = d.name
	}
	return names
}

// sameBackup says whether dir holds exactly these relative paths, bytes and execute bits.
func sameBackup(dir string, items []backupItem) bool {
	have := map[string]string{}
	haveExec := map[string]bool{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			rel, _ := filepath.Rel(dir, p)
			h, err := fileDigest(p)
			if err != nil {
				return err
			}
			have[filepath.ToSlash(rel)] = h
			if fi, err := d.Info(); err == nil {
				haveExec[filepath.ToSlash(rel)] = fi.Mode()&0o111 != 0
			}
		}
		return nil
	})
	if err != nil || len(have) != len(items) {
		return false
	}
	for _, it := range items {
		h, err := fileDigest(it.src)
		if err != nil || have[it.rel] != h {
			return false
		}
		if fi, err := os.Stat(it.src); err != nil || (fi.Mode()&0o111 != 0) != haveExec[it.rel] {
			return false
		}
	}
	return true
}

func copyBackupFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	mode := os.FileMode(0o600)
	if fi, err := in.Stat(); err == nil && fi.Mode()&0o111 != 0 {
		mode = 0o700
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// removeOldPartials removes the unfinished copies a killed run left, once an
// hour old.
func removeOldPartials(parent string) {
	entries, _ := os.ReadDir(parent)
	for _, e := range entries {
		base, ok := strings.CutSuffix(e.Name(), ".partial")
		if !ok || !backupName.MatchString(base) {
			continue
		}
		if fi, err := e.Info(); err == nil && fi.Mode().IsDir() && time.Since(fi.ModTime()) > time.Hour {
			_ = os.RemoveAll(filepath.Join(parent, e.Name()))
		}
	}
}

// upgradeBackupNow names the folder of a backup upgrade makes: the machine's
// clock, which no variable stands in for.
var upgradeBackupNow = func() time.Time { return time.Now().Local() }

// makeUpgradeBackup is the backup upgrade makes before it replaces the
// program: in the default place, rotated, its folder named by upgradeBackupNow.
func makeUpgradeBackup() (dir string, same bool, err error) {
	parent := backupParent()
	if parent == "" {
		return "", false, errors.New("the system names no user config folder")
	}
	r, err := backupRunAt(parent, true, upgradeBackupNow)
	return r.dir, r.same, err
}

type backupResult struct {
	dir   string
	same  bool
	files int
	notes []backupNote // what was left out
}

func backupRun(parent string, rotate bool) (r backupResult, err error) {
	return backupRunAt(parent, rotate, backupNow)
}

// backupRunAt is backupRun with the clock that names the folder.
func backupRunAt(parent string, rotate bool, now func() time.Time) (r backupResult, err error) {
	items, notes, err := backupPlan()
	if err != nil {
		return r, err
	}
	r.notes, r.files = notes, len(items)
	if len(items) == 0 {
		return r, nil
	}
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return r, err
	}
	if rotate {
		removeOldPartials(parent)
	}
	if latest := backupFolders(parent); len(latest) > 0 {
		if d := filepath.Join(parent, latest[0]); sameBackup(d, items) {
			r.dir, r.same = d, true
			return r, nil
		}
	}
	stamp := now().Format("2006-01-02-150405")
	name := stamp
	for n := 2; ; n++ {
		_, e1 := os.Lstat(filepath.Join(parent, name))
		_, e2 := os.Lstat(filepath.Join(parent, name+".partial"))
		if e1 != nil && e2 != nil {
			break
		}
		if n > 999 {
			return r, errors.New("999 backups in one second")
		}
		name = fmt.Sprintf("%s-%d", stamp, n)
	}
	partial := filepath.Join(parent, name+".partial")
	if err := os.Mkdir(partial, 0o700); err != nil {
		return r, err
	}
	for _, it := range items {
		dst := filepath.Join(partial, filepath.FromSlash(it.rel))
		err := os.MkdirAll(filepath.Dir(dst), 0o700)
		if err == nil {
			err = copyBackupFile(it.src, dst)
		}
		if err != nil {
			_ = os.RemoveAll(partial)
			return r, err
		}
	}
	final := filepath.Join(parent, name)
	if err := atomicfile.Rename(partial, final); err != nil {
		_ = os.RemoveAll(partial)
		return r, err
	}
	// The folder just made is the newest by modification time, even when the
	// clock stepped back and an older-named folder carries a later time.
	mtime := time.Now()
	for _, n := range backupFolders(parent) {
		if n == name {
			continue
		}
		if fi, err := os.Stat(filepath.Join(parent, n)); err == nil && !fi.ModTime().Before(mtime) {
			mtime = fi.ModTime().Add(time.Second)
		}
	}
	_ = os.Chtimes(final, mtime, mtime)
	r.dir = final
	if rotate {
		// The folder just made is never a candidate, whatever its modification
		// time says against older folders (a clock that stepped back).
		var others []string
		for _, n := range backupFolders(parent) {
			if n != name {
				others = append(others, n)
			}
		}
		if len(others) > backupKeep-1 {
			for _, old := range others[backupKeep-1:] {
				_ = os.RemoveAll(filepath.Join(parent, old))
			}
		}
	}
	return r, nil
}

// insideGitWorkTree says whether p, or a folder above it, holds a .git, as
// written or with its links resolved (a link into a repository).
func insideGitWorkTree(p string) bool {
	return holdsGitAbove(p) || holdsGitAbove(resolvedPath(p))
}

func holdsGitAbove(p string) bool {
	for {
		if _, err := os.Lstat(filepath.Join(p, ".git")); err == nil {
			return true
		}
		up := filepath.Dir(p)
		if up == p {
			return false
		}
		p = up
	}
}

// resolvedPath is p with links resolved on its deepest existing ancestor.
func resolvedPath(p string) string {
	p = filepath.Clean(p)
	rest := ""
	for {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return filepath.Join(r, rest)
		}
		up := filepath.Dir(p)
		if up == p {
			return filepath.Join(p, rest)
		}
		rest = filepath.Join(filepath.Base(p), rest)
		p = up
	}
}

func pathWithin(p, root string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// backupDirInside names the place p lies in that --dir must not use: the
// default backups folder (a later rotation would remove it) or Claude Code's
// skills folder (later backups would copy it, and the settings would land
// where the assistant loads skills); "" when p is in neither.
func backupDirInside(p string) string {
	rp := resolvedPath(p)
	places := []struct{ path, what string }{{backupParent(), "the backups folder beside the config file"}}
	if cd := claudeDir(); cd != "" {
		places = append(places, struct{ path, what string }{filepath.Join(cd, "skills"), "Claude Code's skills folder"})
	}
	for _, pl := range places {
		if pl.path != "" && (pathWithin(p, filepath.Clean(pl.path)) || pathWithin(rp, resolvedPath(pl.path))) {
			return pl.what
		}
	}
	return ""
}

const backupUsage = "topictree backup [--dir <folder>]"

func cmdBackup(args []string) {
	parent, rotate := backupParent(), true
	// A backup an assistant or a job runs deletes nothing: older backups are
	// removed only when a person runs it.
	byAgent := agentShell() || os.Getenv("TOPICTREE_JOB") != ""
	if byAgent {
		rotate = false
	}
	switch {
	case len(args) == 0:
	case len(args) == 2 && args[0] == "--dir":
		parent, rotate = args[1], false
		if !filepath.IsAbs(parent) {
			die("--dir must be an absolute path, not %s. Nothing backed up.", parent)
		}
		parent = filepath.Clean(parent)
		if place := backupDirInside(parent); place != "" {
			die("%s is inside %s, where backups must not go. Choose another folder. Nothing backed up.", parent, place)
		}
		if insideGitWorkTree(parent) {
			die("%s is inside a git work tree: machine settings must not go into a repository. Choose another folder. Nothing backed up.", parent)
		}
	default:
		die("usage: %s", backupUsage)
	}
	if parent == "" {
		die("the system names no user config folder (HOME, or on Windows %%AppData%%, is not set); name a folder with --dir. Nothing backed up.")
	}
	r, err := backupRun(parent, rotate)
	if err != nil {
		var nf *notAFileError
		if errors.As(err, &nf) {
			die("could not back up: %v. Nothing backed up.", err)
		}
		die("could not back up: %v", err)
	}
	for _, n := range r.notes {
		say("Left out %s: %s.", n.path, n.why)
	}
	switch {
	case r.dir == "":
		say("There are no TopicTree files on this machine to back up; none made.")
	case r.same:
		say("The latest backup, %s, holds the same files; none made.", r.dir)
	default:
		noun := "files"
		if r.files == 1 {
			noun = "file"
		}
		say("Backed up %d %s to %s.", r.files, noun, r.dir)
		if byAgent && parent == backupParent() && len(backupFolders(parent)) > backupKeep {
			say("Older backups were kept: only a backup a person runs removes them.")
		}
	}
}
