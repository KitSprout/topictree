package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// TopicTree's own per-user config file: topictree init --dir saves the
// store folder's path there, and every later call reads it, so no shell
// profile, plugin or agent has to pass the path. The file holds key=value
// lines; a line starting with # is a comment.
//
// Keys read: store_dir; commit_name:<Claude config folder> (topictree
// identity); and for topictree pr gh, gh_config, glab, glab_config and
// glab_create (each overridden by its TOPICTREE_ variable).

// configFile is the config file's path: <the user's config folder>/topictree/config
// (Go's os.UserConfigDir: $XDG_CONFIG_HOME or ~/.config on Linux,
// ~/Library/Application Support on macOS, %AppData% on Windows), or "" when
// the system names no config folder.
func configFile() string {
	d, err := os.UserConfigDir()
	if err != nil || d == "" {
		return ""
	}
	return filepath.Join(d, "topictree", "config")
}

// readConfig reads the config file's keys; a missing or unreadable file reads
// as empty.
func readConfig() map[string]string {
	out := map[string]string{}
	f := configFile()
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

// configValue is a setting: its TOPICTREE_ variable when set, else the config
// file's key; name says where it came from.
func configValue(env, key string) (value, name string) {
	if v := os.Getenv(env); v != "" {
		return v, env
	}
	if v := readConfig()[key]; v != "" {
		return v, key + " in " + configFile()
	}
	return "", env
}

// saveConfig sets one key in the config file, keeping its other lines, and
// reports whether the file changed and the value the key had, read under the
// file's lock.
func saveConfig(key, value string) (changed bool, old string, err error) {
	err = withConfig(func() error {
		changed, old, err = setConfigLine(key, value)
		return err
	})
	return changed, old, err
}

// withConfig runs f holding the config file's lock, so that calls changing the
// file at once each keep their change.
func withConfig(f func() error) error {
	file := configFile()
	if file == "" {
		return os.ErrNotExist
	}
	unlock, err := lockBeside(file + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	return f()
}

// readConfigStrict is readConfig for a call about to change the file: a
// file that cannot be read is an error, not an empty file.
func readConfigStrict() (map[string]string, error) {
	ls, err := configLines()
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

// configLines reads the config file's lines; a missing file is none, a file
// that cannot be read is an error, so that a rewrite never drops what it could
// not read.
func configLines() ([]string, error) {
	b, err := os.ReadFile(configFile())
	if os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	return strings.Split(strings.TrimRight(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n"), "\n"), nil
}

// setConfigLine sets one key, under the lock withConfig holds.
func setConfigLine(key, value string) (changed bool, old string, err error) {
	f := configFile()
	ls, err := configLines()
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
	return true, old, writeAtomic(f, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
}

// cfg is configValue's value alone.
func cfg(env, key string) string {
	v, _ := configValue(env, key)
	return v
}

// removeConfig drops one key's lines from the config file, keeping its other
// lines, and reports whether the file changed.
func removeConfig(key string) (changed bool, err error) {
	err = withConfig(func() error {
		changed, err = dropConfigLine(key)
		return err
	})
	return changed, err
}

// dropConfigLine drops one key, under the lock withConfig holds.
func dropConfigLine(key string) (bool, error) {
	ls, err := configLines()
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
	return true, writeAtomic(configFile(), []byte(strings.Join(lines, "\n")+"\n"), 0o644)
}

// lockBeside takes a lock file of TopicTree's own beside a file it rewrites
// (the config file, Claude Code's settings.json): the flock the store folder's
// lock uses, waiting 10 s. A lock path that is a link or anything but a plain
// file is refused, so that the lock never writes through it.
func lockBeside(lock string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(lock), 0o755); err != nil {
		return nil, err
	}
	if fi, err := os.Lstat(lock); err == nil && (!fi.Mode().IsRegular() || hardLinked(fi)) {
		return nil, fmt.Errorf("%s is not a plain file of its own (a link, or a file with another name); move it aside", lock)
	}
	return lockFile(lock, 10*time.Second)
}

// lockBesideGone is lockBeside for a lock file in a folder that is not
// TopicTree's own: the file is removed when the lock is released.
func lockBesideGone(lock string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(lock), 0o755); err != nil {
		return nil, err
	}
	if fi, err := os.Lstat(lock); err == nil && (!fi.Mode().IsRegular() || hardLinked(fi)) {
		return nil, fmt.Errorf("%s is not a plain file of its own (a link, or a file with another name); move it aside", lock)
	}
	return lockFileGone(lock, 10*time.Second)
}
