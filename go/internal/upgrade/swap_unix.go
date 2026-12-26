//go:build !windows

package upgrade

import (
	"fmt"
	"os"
	"path/filepath"

	"topictree/internal/atomicfile"
)

const stagedSuffix = ""

// syncFolder syncs a folder; a variable so that a test can make it fail.
var syncFolder = atomicfile.SyncDir

// Swap moves the staged file over target with one rename, so target holds the
// old or the new program and never a partial one. The folder is synced before
// and after, so the new program survives a crash. The aside is always "". A
// folder sync that fails before the rename is a plain error and nothing has
// changed. One that fails after it returns an error wrapping
// ErrSwappedNotSynced: the target holds the new program; its folder entry may
// not be on disk yet.
func Swap(staged, target string) (aside string, err error) {
	dir := filepath.Dir(target)
	if err := syncFolder(dir); err != nil {
		return "", fmt.Errorf("syncing %s: %w", dir, err)
	}
	if err := os.Rename(staged, target); err != nil {
		return "", err
	}
	if err := syncFolder(dir); err != nil {
		return "", fmt.Errorf("%w (syncing %s: %v)", ErrSwappedNotSynced, dir, err)
	}
	return "", nil
}
