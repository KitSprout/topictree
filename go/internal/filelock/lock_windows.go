//go:build windows

package filelock

import (
	"errors"
	"os"
	"syscall"
	"time"
)

const errSharingViolation = syscall.Errno(32)

// File takes the store folder's lock: the lock file opened with no sharing, which
// Windows releases when the process ends, however it ends.
func File(path string, wait time.Duration) (func(), error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(wait)
	for {
		h, err := syscall.CreateFile(p, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil,
			syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
		if err == nil {
			return func() { syscall.CloseHandle(h) }, nil
		}
		if !errors.Is(err, errSharingViolation) {
			return nil, err
		}
		if time.Now().After(deadline) {
			return nil, ErrLocked
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// HardLinked: Windows' lock file is opened with no sharing and never
// truncated through another name here; it is taken as having one name.
func HardLinked(fi os.FileInfo) bool { return false }

// Windows' access right and flag for a file removed when its last handle closes.
const (
	accessDelete          = 0x00010000
	fileFlagDeleteOnClose = 0x04000000
)

// FileGone is File for a lock file that is removed when the lock is
// released, so that nothing stays behind in a folder that is not TopicTree's
// own: the file is opened with no sharing and deleted when its handle closes.
func FileGone(path string, wait time.Duration) (func(), error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(wait)
	for {
		h, err := syscall.CreateFile(p, syscall.GENERIC_READ|syscall.GENERIC_WRITE|accessDelete, 0, nil,
			syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL|fileFlagDeleteOnClose, 0)
		if err == nil {
			return func() { syscall.CloseHandle(h) }, nil
		}
		if !errors.Is(err, errSharingViolation) && !errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
			return nil, err
		}
		if time.Now().After(deadline) {
			return nil, ErrLocked
		}
		time.Sleep(200 * time.Millisecond)
	}
}
