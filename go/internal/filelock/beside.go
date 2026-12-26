// Package filelock holds TopicTree's file locks: the store folder's lock and
// the locks beside files it rewrites. Locks are released by the system when
// the process ends, however it ends.
package filelock

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// ErrLocked is the error of a lock another process holds past the wait.
var ErrLocked = errors.New("locked")

// Beside takes a lock file of TopicTree's own beside a file it rewrites
// (the config file, Claude Code's settings.json): the flock the store folder's
// lock uses, waiting 10 s. A lock path that is a link or anything but a plain
// file is refused, so that the lock never writes through it.
func Beside(lock string) (func(), error) { return BesideWait(lock, 10*time.Second) }

// errNotPlain is the refusal of a lock path that is a link or has another name.
func errNotPlain(lock string) error {
	return fmt.Errorf("%s is not a plain file of its own (a link, or a file with another name); move it aside", lock)
}

// BesideWait is Beside waiting as long as wait: 0 tries once.
func BesideWait(lock string, wait time.Duration) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(lock), 0o755); err != nil {
		return nil, err
	}
	if fi, err := os.Lstat(lock); err == nil && (!fi.Mode().IsRegular() || HardLinked(lock, fi)) {
		return nil, errNotPlain(lock)
	}
	return besideFile(lock, wait)
}

// BesideGone is Beside for a lock file in a folder that is not
// TopicTree's own: the file is removed when the lock is released.
func BesideGone(lock string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(lock), 0o755); err != nil {
		return nil, err
	}
	if fi, err := os.Lstat(lock); err == nil && (!fi.Mode().IsRegular() || HardLinked(lock, fi)) {
		return nil, errNotPlain(lock)
	}
	return besideGone(lock, 10*time.Second)
}
