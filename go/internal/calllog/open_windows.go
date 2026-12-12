package calllog

import (
	"os"
	"syscall"
)

// fileReadAttributes is Windows' access right to read a file's attributes,
// which its Stat needs.
const fileReadAttributes = 0x80

// openNoFollow opens a path for appending, creating it when the flag holds
// O_CREATE (and only creating it with O_EXCL); O_RDWR also allows reading.
// A link at the path is opened as the link itself, never its target, so that
// open finds it is not a plain file and refuses it before anything is
// written. The file is shared for deletion too, as os.OpenFile does not:
// another writer can rename it to the rotation while this one holds it open
// (the line then goes to the rotation), and an open never fails because a
// rename holds the file at that moment. Windows has no Unix modes: a new
// file takes its folder's permissions.
func openNoFollow(path string, flag int) (*os.File, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	access := uint32(syscall.FILE_APPEND_DATA | fileReadAttributes | syscall.SYNCHRONIZE)
	if flag&os.O_RDWR != 0 {
		access |= syscall.GENERIC_READ
	}
	create := uint32(syscall.OPEN_EXISTING)
	switch {
	case flag&(os.O_CREATE|os.O_EXCL) == os.O_CREATE|os.O_EXCL:
		create = syscall.CREATE_NEW
	case flag&os.O_CREATE != 0:
		create = syscall.OPEN_ALWAYS
	}
	const share = syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE | syscall.FILE_SHARE_DELETE
	h, err := syscall.CreateFile(p, access, share, nil, create,
		syscall.FILE_ATTRIBUTE_NORMAL|syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}

// linkCount is how many names the opened file has, read from its handle.
func linkCount(f *os.File, _ os.FileInfo) (n uint64, ok bool) {
	var info syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(syscall.Handle(f.Fd()), &info); err != nil {
		return 0, false
	}
	return uint64(info.NumberOfLinks), true
}

// openRead opens a path for reading; a link at the path is opened as the
// link itself, so that the caller finds it is not a plain file.
func openRead(path string) (*os.File, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	const share = syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE | syscall.FILE_SHARE_DELETE
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ, share, nil, syscall.OPEN_EXISTING,
		syscall.FILE_ATTRIBUTE_NORMAL|syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}
