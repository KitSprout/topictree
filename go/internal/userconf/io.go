package userconf

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"topictree/internal/atomicfile"
	"topictree/internal/filelock"
)

// renderHook is a test hook that changes the rendered text before it is
// checked and written; nil in builds.
var renderHook func(string) string

// writeHook is a test hook that replaces the final write; nil in builds.
var writeHook func(path string, data []byte, mode os.FileMode) error

// ErrRewritten is UndoDowngrade's refusal when the config file was written
// again since the downgrade, in the sectioned format: it is left as it is.
var ErrRewritten = errors.New("the config file was written again since, in the sectioned format")

// ErrBackupUnread is UndoDowngrade's failure when the backup it should put
// back could not be read; the read error is wrapped with it.
var ErrBackupUnread = errors.New("the backup could not be read")

// Dir is the config file's folder, the folder of everything TopicTree keeps
// on this machine; "" when the system names no config folder.
func Dir() string {
	p := Path()
	if p == "" {
		return ""
	}
	return filepath.Dir(p)
}

// Load reads the config file in either format; a missing or unreadable file
// reads as empty.
func Load() *File {
	f, err := LoadStrict()
	if err != nil {
		f, _ = Parse("")
	}
	return f
}

// LoadStrict is Load for a call about to change the file: a file that cannot
// be read is an error; a missing one is empty.
func LoadStrict() (*File, error) {
	f, _, err := load()
	return f, err
}

func load() (f *File, old bool, err error) {
	text, err := readText()
	if err != nil {
		return nil, false, err
	}
	f, old = Parse(text)
	return f, old, nil
}

func readText() (string, error) {
	p := Path()
	if p == "" {
		return "", nil
	}
	b, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	return string(b), nil
}

// render is Render with the test hook applied.
func render(f *File) string {
	s := f.Render()
	if renderHook != nil {
		s = renderHook(s)
	}
	return s
}

// checkRender renders f, parses the text back and compares the settings; the
// text is returned when they agree.
func checkRender(f *File) (string, error) {
	text := render(f)
	back, _ := Parse(text)
	if d := firstDiff(f.Pairs(), back.Pairs()); d != "" {
		return "", fmt.Errorf("the config file could not be converted safely: %s", d)
	}
	return text, nil
}

func pairName(p string) string {
	parts := strings.SplitN(p, "\x00", 3)
	for len(parts) < 3 {
		parts = append(parts, "")
	}
	name := parts[1]
	if parts[0] != "" {
		name = "[" + parts[0] + "] " + name
	}
	return name
}

// firstDiff names the first setting present in one sorted pair list and not
// in the other, "" when they are equal.
func firstDiff(a, b []string) string {
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			i++
			j++
		case j >= len(b) || (i < len(a) && a[i] < b[j]):
			return pairName(a[i])
		default:
			return pairName(b[j])
		}
	}
	return ""
}

// backupFile creates the next free backups/<name>[-N] with the old bytes and
// returns its path.
func backupFile(old, base string) (string, error) {
	dir := filepath.Join(Dir(), "backups")
	_, serr := os.Stat(dir)
	made := serr != nil
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	_ = os.Chmod(dir, 0o700)
	if made {
		if err := atomicfile.SyncDir(Dir()); err != nil {
			return "", err
		}
	}
	for n := 1; ; n++ {
		name := base
		if n > 1 {
			name += "-" + strconv.Itoa(n)
		}
		p := filepath.Join(dir, name)
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, werr := f.WriteString(old)
		if werr == nil {
			werr = f.Sync()
		}
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		if werr == nil {
			werr = atomicfile.SyncDir(dir)
		}
		if werr != nil {
			os.Remove(p)
			return "", werr
		}
		return p, nil
	}
}

// Update changes the config file under its lock: it re-reads the file, runs
// fn on the model and writes the result. An old-format file is converted
// first, its bytes copied to backups/config-before-0.14.0 (backup names the
// copy); a conversion whose settings do not survive a render and a parse
// back is refused and nothing is written. A config file that is a symbolic
// link stays one: the file it leads to is written. The file is written only when it
// was old, held old-style keys, or fn changed it; fn returning an error
// writes nothing.
func Update(fn func(f *File) error) (backup string, err error) {
	path := Path()
	if path == "" {
		return "", os.ErrNotExist
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	unlock, err := filelock.Beside(path + ".lock")
	if err != nil {
		return "", err
	}
	defer unlock()
	target, err := writeTarget(path)
	if err != nil {
		return "", err
	}
	text, err := readText()
	if err != nil {
		return "", err
	}
	f, old := Parse(text)
	before := f.Render()
	rewrite := old || f.NeedsRewrite()
	if err := fn(f); err != nil {
		return "", err
	}
	if !rewrite && f.Render() == before {
		return "", nil
	}
	out, err := checkRender(f)
	if err != nil {
		return "", err
	}
	mode, err := targetMode(target)
	if err != nil {
		return "", err
	}
	if old {
		if backup, err = backupFile(text, "config-before-0.14.0"); err != nil {
			return "", err
		}
	}
	// A failed write keeps the backup: the rename may have happened before
	// the error (a folder sync), and a stray copy of the old bytes is harmless.
	if err := writeConfig(path, target, []byte(out), mode); err != nil {
		return backup, err
	}
	return backup, nil
}

// writeTarget is the file Update writes for the config file at path: the
// path itself, or, when it is a symbolic link (a dotfiles folder's file, say),
// the file it leads to, so the link stays a link. A link that leads nowhere
// is an error naming its target.
func writeTarget(path string) (string, error) {
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode()&os.ModeSymlink == 0 {
		return path, nil
	}
	t, err := filepath.EvalSymlinks(path)
	if err != nil {
		dest, _ := os.Readlink(path)
		return "", fmt.Errorf("the config file %s is a link to %s, which cannot be followed (%v); nothing was written", path, dest, err)
	}
	return t, nil
}

// targetMode is the permission bits a config write gives the file at target:
// those it already has, so a file kept private stays private, or 0644 when
// there is none yet. A file that cannot be looked at is an error: its mode is
// not known, so nothing is written over it.
func targetMode(target string) (os.FileMode, error) {
	fi, err := os.Stat(target)
	if errors.Is(err, fs.ErrNotExist) {
		return 0o644, nil
	}
	if err != nil {
		return 0, err
	}
	return fi.Mode().Perm(), nil
}

// Convert writes the config file in the sectioned format when it is in the
// old one, and returns the backup's path, "" when nothing was converted.
func Convert() (backup string, err error) {
	return Update(func(*File) error { return nil })
}

// Downgrade writes the config file in the key=value format of 0.13.x, which
// finds no store in the sectioned one, for a rollback to that version. Under
// the config lock it reads the file, renders the old format, parses that back
// and compares the settings the old format holds; only then is the sectioned
// file copied to backups/config-before-downgrade[-N] (backup names the copy)
// and the old text written. dropped lists the settings the old format cannot
// hold (each store's confirm_commands, the [log] keys, the short command of
// store main written without a name) and the number of comment lines it
// drops. A missing file, or one in the old format already,
// is left as it is: backup is "".
func Downgrade() (backup string, dropped []string, err error) {
	path := Path()
	if path == "" {
		return "", nil, os.ErrNotExist
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", nil, err
	}
	unlock, err := filelock.Beside(path + ".lock")
	if err != nil {
		return "", nil, err
	}
	defer unlock()
	target, err := writeTarget(path)
	if err != nil {
		return "", nil, err
	}
	if _, err := os.Stat(target); os.IsNotExist(err) {
		return "", nil, nil
	}
	text, err := readText()
	if err != nil {
		return "", nil, err
	}
	f, old := Parse(text)
	if old {
		return "", nil, nil
	}
	out, dropped := f.RenderOld()
	if n := droppedComments(text, out); n == 1 {
		dropped = append(dropped, "1 comment line")
	} else if n > 1 {
		dropped = append(dropped, strconv.Itoa(n)+" comment lines")
	}
	back, _ := Parse(out)
	if d := firstDiff(oldPairs(f), oldPairs(back)); d != "" {
		return "", nil, fmt.Errorf("the config file could not be written in the 0.13 format safely: %s", d)
	}
	mode, err := targetMode(target)
	if err != nil {
		return "", nil, err
	}
	if backup, err = backupFile(text, "config-before-downgrade"); err != nil {
		return "", nil, err
	}
	if err := writeConfig(path, target, []byte(out), mode); err != nil {
		return backup, nil, err
	}
	return backup, dropped, nil
}

// UndoDowngrade puts back, under the config lock, the config file a
// Downgrade kept as backup, when the file is still in the 0.13 format: a
// rollback whose program was not replaced leaves the settings as they were.
// A file written again since in the sectioned format is left as it is
// (ErrRewritten).
func UndoDowngrade(backup string) error {
	path := Path()
	if path == "" || backup == "" {
		return os.ErrNotExist
	}
	kept, err := os.ReadFile(backup)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrBackupUnread, err)
	}
	unlock, err := filelock.Beside(path + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	target, err := writeTarget(path)
	if err != nil {
		return err
	}
	text, err := readText()
	if err != nil {
		return err
	}
	if _, old := Parse(text); !old {
		return ErrRewritten
	}
	mode, err := targetMode(target)
	if err != nil {
		return err
	}
	return writeConfig(path, target, kept, mode)
}

// droppedComments counts the comment lines of text that out does not hold;
// the header a conversion wrote above the comments it carried over is the
// program's own line, not counted.
func droppedComments(text, out string) int {
	kept := map[string]bool{}
	for _, l := range strings.Split(out, "\n") {
		kept[strings.TrimSpace(l)] = true
	}
	n := 0
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if t := strings.TrimSpace(l); strings.HasPrefix(t, "#") && !kept[t] && t != carriedHeader {
			n++
		}
	}
	return n
}

// oldPairs is Pairs without what the 0.13 format cannot hold: confirm_commands
// (which a conversion writes again), the [log] keys, and the short command of
// store main written without a name.
func oldPairs(f *File) []string {
	var out []string
	alone := f.mainAlone()
	for _, p := range f.Pairs() {
		parts := strings.SplitN(p, "\x00", 3)
		if parts[0] == secLog || (strings.HasPrefix(parts[0], "store ") && parts[1] == "confirm_commands") {
			continue
		}
		if alone && parts[0] == `store "main"` && parts[1] == "command" {
			continue
		}
		out = append(out, p)
	}
	return out
}

// ConversionProblem is "" for a file in the sectioned format, a missing one
// and an old one that converts safely; otherwise one line naming the problem.
// It writes nothing.
func ConversionProblem() string {
	text, err := readText()
	if err != nil {
		return fmt.Sprintf("the config file %s cannot be read (%v); TopicTree runs as if it held no settings", Path(), err)
	}
	f, old := Parse(text)
	if !old {
		return ""
	}
	if _, err := checkRender(f); err != nil {
		return strings.ReplaceAll(err.Error(), "\n", " ")
	}
	return ""
}

// Value is a setting: its TOPICTREE_ variable when set, else the config
// file's key in the section; from says where it came from.
func Value(env, section, key string) (value, from string) {
	if v := os.Getenv(env); v != "" {
		return v, env
	}
	if v := Load().Get(section, key); v != "" {
		return v, "[" + section + "] " + key + " in " + Path()
	}
	return "", env
}

// Get is Value's value alone.
func Get(env, section, key string) string {
	v, _ := Value(env, section, key)
	return v
}

// writeConfig puts data in the file at target, the file the config path leads
// to. When that is not the config path itself (a link), a failure says where
// the link leads, so that the error does not name a file the user never made;
// the cause is wrapped.
func writeConfig(path, target string, data []byte, mode os.FileMode) error {
	write := atomicfile.WriteDurable
	if writeHook != nil {
		write = writeHook
	}
	err := write(target, data, mode)
	if err != nil && target != path {
		return fmt.Errorf("the file is a link to %s, and it could not be written there: %w", target, err)
	}
	return err
}

// LatestDowngradeBackup is the path of the newest copy a Downgrade kept:
// backups/config-before-downgrade (the first) or config-before-downgrade-N
// with the highest N (a whole number of 2 or more); "" when there is none.
func LatestDowngradeBackup() string {
	const base = "config-before-downgrade"
	dir := filepath.Join(Dir(), "backups")
	ents, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	best, bestN := "", 0
	for _, e := range ents {
		name := e.Name()
		n := 0
		switch {
		case name == base:
			n = 1
		case strings.HasPrefix(name, base+"-"):
			s := strings.TrimPrefix(name, base+"-")
			v, err := strconv.Atoi(s)
			if err != nil || v < 2 || s != strconv.Itoa(v) {
				continue
			}
			n = v
		default:
			continue
		}
		if fi, err := os.Lstat(filepath.Join(dir, name)); err != nil || !fi.Mode().IsRegular() {
			continue
		}
		if n > bestN {
			best, bestN = name, n
		}
	}
	if best == "" {
		return ""
	}
	return filepath.Join(dir, best)
}
