// Package atomicfile writes a file so that no reader ever sees it half written.
package atomicfile

import (
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// Write writes a file through a temporary file of its own and a rename,
// so two calls at once never see a partial file.
func Write(path string, data []byte, mode os.FileMode) error {
	return write(path, data, mode, false)
}

// WriteDurable is Write that also syncs the temporary file before the rename
// and the folder after it, so the new content survives a crash or power loss.
// A folder that cannot be synced is ignored on Windows, where folders cannot
// be opened for it.
func WriteDurable(path string, data []byte, mode os.FileMode) error {
	return write(path, data, mode, true)
}

// retryOS, retryPause and osRename are test hooks: the system name Retry
// goes by, how it waits, and the rename underneath Rename.
var (
	retryOS    = runtime.GOOS
	retryPause = time.Sleep
	osRename   = os.Rename
)

// Retry runs a rename and, on Windows, runs it again up to 5 times in all,
// 100 ms apart, while it fails: a virus scanner or the search indexer can hold
// a file just written or run for a moment, and the rename of it then fails.
// Elsewhere it runs once. The error of the last try is returned as it came.
func Retry(rename func() error) error {
	err := rename()
	for try := 2; err != nil && retryOS == "windows" && try <= 5; try++ {
		retryPause(100 * time.Millisecond)
		err = rename()
	}
	return err
}

// Rename is os.Rename with Retry.
func Rename(from, to string) error {
	return Retry(func() error { return osRename(from, to) })
}

// syncFile syncs a file; a test hook.
var syncFile = (*os.File).Sync

func write(path string, data []byte, mode os.FileMode, durable bool) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, werr := f.Write(data)
	if werr == nil {
		// before the sync, so that a durable write's mode is durable too
		werr = f.Chmod(mode)
	}
	if werr == nil && durable {
		werr = syncFile(f)
	}
	cerr := f.Close()
	if werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = Rename(tmp, path)
	}
	if werr != nil {
		_ = os.Remove(tmp)
		return werr
	}
	if durable {
		return SyncDir(filepath.Dir(path))
	}
	return nil
}

// SyncDir flushes a folder's entries to disk, so a file just created or
// renamed in it survives a crash. Errors are ignored on Windows, where folders
// cannot be opened for it.
func SyncDir(dir string) error {
	if err := syncDir(dir); err != nil && runtime.GOOS != "windows" {
		return err
	}
	return nil
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	serr := d.Sync()
	if cerr := d.Close(); serr == nil {
		serr = cerr
	}
	return serr
}
