// Package userconf reads and writes TopicTree's own per-user config file:
// topictree init --dir saves the store folder's path there, and every later
// call reads it, so no shell profile, plugin or agent has to pass the path. The file holds key=value
// lines; a line starting with # is a comment.
//
// Keys read: store_dir; commit_name:<Claude config folder> (topictree
// identity); and for topictree pr gh, gh_config, glab, glab_config and
// glab_create (each overridden by its TOPICTREE_ variable).
package userconf

import (
	"topictree/internal/atomicfile"
	"topictree/internal/filelock"

	"os"
	"path/filepath"
	"strings"
)

// Path is the config file's path: <the user's config folder>/topictree/config
// (Go's os.UserConfigDir: $XDG_CONFIG_HOME or ~/.config on Linux,
// ~/Library/Application Support on macOS, %AppData% on Windows), or "" when
// the system names no config folder.
func Path() string {
	d, err := os.UserConfigDir()
	if err != nil || d == "" {
		return ""
	}
	return filepath.Join(d, "topictree", "config")
}

// Read reads the config file's keys; a missing or unreadable file reads
// as empty.
func Read() map[string]string {
	out := map[string]string{}
	f := Path()
	if f == "" {
		return out
	}
	b, err := os.ReadFile(f)
	if err != nil {
		return out
	}
	for _, l := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		if k, v, ok := strings.Cut(l, "="); ok {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return out
}

// Value is a setting: its TOPICTREE_ variable when set, else the config
// file's key; name says where it came from.
func Value(env, key string) (value, name string) {
	if v := os.Getenv(env); v != "" {
		return v, env
	}
	if v := Read()[key]; v != "" {
		return v, key + " in " + Path()
	}
	return "", env
}

// Save sets one key in the config file, keeping its other lines, and
// reports whether the file changed and the value the key had, read under the
// file's lock.
func Save(key, value string) (changed bool, old string, err error) {
	err = With(func() error {
		changed, old, err = SetLine(key, value)
		return err
	})
	return changed, old, err
}

// With runs f holding the config file's lock, so that calls changing the
// file at once each keep their change.
func With(f func() error) error {
	file := Path()
	if file == "" {
		return os.ErrNotExist
	}
	unlock, err := filelock.Beside(file + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	return f()
}

// ReadStrict is Read for a call about to change the file: a
// file that cannot be read is an error, not an empty file.
func ReadStrict() (map[string]string, error) {
	ls, err := Lines()
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, l := range ls {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		if k, v, ok := strings.Cut(l, "="); ok {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return out, nil
}

// Lines reads the config file's lines; a missing file is none, a file
// that cannot be read is an error, so that a rewrite never drops what it could
// not read.
func Lines() ([]string, error) {
	b, err := os.ReadFile(Path())
	if os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	return strings.Split(strings.TrimRight(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n"), "\n"), nil
}

// SetLine sets one key, under the lock With holds.
func SetLine(key, value string) (changed bool, old string, err error) {
	f := Path()
	ls, err := Lines()
	if err != nil {
		return false, "", err
	}
	var lines []string
	found := false
	for _, l := range ls {
		if k, v, ok := strings.Cut(l, "="); ok && strings.TrimSpace(k) == key && !strings.HasPrefix(strings.TrimSpace(l), "#") {
			if !found {
				old = strings.TrimSpace(v)
				lines = append(lines, key+"="+value)
				found = true
			}
			continue
		}
		lines = append(lines, l)
	}
	if found && old == value {
		return false, old, nil
	}
	if !found {
		if len(lines) == 0 {
			lines = append(lines, "# TopicTree's settings for this user on this machine (topictree init --dir writes store_dir).")
		}
		lines = append(lines, key+"="+value)
	}
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		return false, old, err
	}
	return true, old, atomicfile.Write(f, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
}

// Get is Value's value alone.
func Get(env, key string) string {
	v, _ := Value(env, key)
	return v
}

// Remove drops one key's lines from the config file, keeping its other
// lines, and reports whether the file changed.
func Remove(key string) (changed bool, err error) {
	err = With(func() error {
		changed, err = DropLine(key)
		return err
	})
	return changed, err
}

// DropLine drops one key, under the lock With holds.
func DropLine(key string) (bool, error) {
	ls, err := Lines()
	if err != nil || ls == nil {
		return false, err
	}
	var lines []string
	found := false
	for _, l := range ls {
		if k, _, ok := strings.Cut(l, "="); ok && strings.TrimSpace(k) == key && !strings.HasPrefix(strings.TrimSpace(l), "#") {
			found = true
			continue
		}
		lines = append(lines, l)
	}
	if !found {
		return false, nil
	}
	return true, atomicfile.Write(Path(), []byte(strings.Join(lines, "\n")+"\n"), 0o644)
}
