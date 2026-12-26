//go:build !windows

package filelock

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"
)

// File takes an exclusive lock on path, created if missing, which the system
// releases when the process ends, however it ends. So a lock can never be left
// behind, and a live holder's lock is never taken away.
func File(path string, wait time.Duration) (func(), error) {
	return lockFile(path, wait, openPlain)
}

// openPlain opens a lock file as it is, following a link at the path.
func openPlain(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
}

// openBeside opens the lock file beside a file TopicTree rewrites without
// following a link at the path, and requires a regular file with no second
// name, so that a link put at the path after the caller's check can never make
// the program create, truncate or write another file. A count of 0 is not a
// second name: a holder that removes the file before it unlocks leaves a
// waiter that already has it open with no name at all.
func openBeside(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0o644)
	if err != nil {
		if fi, lerr := os.Lstat(path); lerr == nil && !fi.Mode().IsRegular() {
			return nil, errNotPlain(path)
		}
		return nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	if !fi.Mode().IsRegular() || HardLinked(path, fi) {
		f.Close()
		return nil, errNotPlain(path)
	}
	return f, nil
}

// besideFile is File for a lock beside a file, opened by openBeside.
func besideFile(path string, wait time.Duration) (func(), error) {
	return lockFile(path, wait, openBeside)
}

// besideGone is FileGone for a lock beside a file, opened by openBeside.
func besideGone(path string, wait time.Duration) (func(), error) {
	return lockFileGone(path, wait, openBeside)
}

func lockFile(path string, wait time.Duration, open func(string) (*os.File, error)) (func(), error) {
	f, err := open(path)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(wait)
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			_ = f.Truncate(0)
			fmt.Fprintf(f, "pid %d since %s\n", os.Getpid(), time.Now().UTC().Format(time.RFC3339))
			return func() {
				_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
				f.Close()
			}, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EAGAIN) {
			f.Close()
			return nil, err
		}
		if time.Now().After(deadline) {
			f.Close()
			return nil, ErrLocked
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// HardLinked says whether a file has more than one name, so that writing it
// would change a file of another name too.
func HardLinked(path string, fi os.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && st.Nlink > 1
}

// FileGone is File for a lock file that is removed when the lock is
// released, so that nothing stays behind in a folder that is not TopicTree's
// own. The holder removes the file before it lets go. A caller that opened the
// file before that finds, once it holds the lock, that the path now names
// another file or none, and opens the path again; so two callers never hold
// locks on different files of the same name.
func FileGone(path string, wait time.Duration) (func(), error) {
	return lockFileGone(path, wait, openPlain)
}

func lockFileGone(path string, wait time.Duration, open func(string) (*os.File, error)) (func(), error) {
	deadline := time.Now().Add(wait)
	for {
		f, err := open(path)
		if err != nil {
			return nil, err
		}
		for {
			err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
			if err == nil {
				break
			}
			if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EAGAIN) {
				f.Close()
				return nil, err
			}
			if time.Now().After(deadline) {
				f.Close()
				return nil, ErrLocked
			}
			time.Sleep(50 * time.Millisecond)
		}
		held, herr := f.Stat()
		named, nerr := os.Lstat(path)
		if herr == nil && nerr == nil && os.SameFile(held, named) {
			_ = f.Truncate(0)
			fmt.Fprintf(f, "pid %d since %s\n", os.Getpid(), time.Now().UTC().Format(time.RFC3339))
			return func() {
				_ = os.Remove(path)
				_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
				f.Close()
			}, nil
		}
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
		if time.Now().After(deadline) {
			return nil, ErrLocked
		}
	}
}
