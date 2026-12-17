//go:build windows

package filelock

import (
	"errors"
	"os"
	"syscall"
	"time"
)

const errSharingViolation = syscall.Errno(32)

// File takes an exclusive lock on path, created if missing, which the system
// releases when the process ends, however it ends (the file is opened with no
// sharing).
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

// besideFile is File for a lock beside a file: on Windows the same open.
func besideFile(path string, wait time.Duration) (func(), error) { return File(path, wait) }

// besideGone is FileGone for a lock beside a file: on Windows the same open.
func besideGone(path string, wait time.Duration) (func(), error) { return FileGone(path, wait) }

// HardLinked says whether a file has more than one name, so that writing it
// would change a file of another name too. Windows keeps the link count in the
// file's handle information, so the file is opened for its attributes only.
func HardLinked(path string, fi os.FileInfo) bool {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	const shareAll = syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE | syscall.FILE_SHARE_DELETE
	h, err := syscall.CreateFile(p, 0, shareAll, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	var info syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(h, &info); err != nil {
		return false
	}
	return info.NumberOfLinks > 1
}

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
