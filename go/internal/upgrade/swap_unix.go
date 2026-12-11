//go:build !windows

package upgrade

import (
	"fmt"
	"os"
	"path/filepath"

	"topictree/internal/atomicfile"
)

const stagedSuffix = ""

// Swap moves the staged file over target with one rename, so target holds the
// old or the new program and never a partial one. The folder is synced before
// and after, so the new program survives a crash. The aside is always "".
func Swap(staged, target string) (aside string, err error) {
	dir := filepath.Dir(target)
	if err := atomicfile.SyncDir(dir); err != nil {
		return "", fmt.Errorf("syncing %s: %w", dir, err)
	}
	if err := os.Rename(staged, target); err != nil {
		return "", err
	}
	if err := atomicfile.SyncDir(dir); err != nil {
		return "", fmt.Errorf("the new program is in place but %s could not be synced: %w", dir, err)
	}
	return "", nil
}
