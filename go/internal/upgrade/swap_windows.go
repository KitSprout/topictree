package upgrade

import (
	"fmt"
	"os"
	"path/filepath"

	"topictree/internal/atomicfile"
)

const stagedSuffix = ".exe"

// rename is os.Rename; a variable so that a test can make it fail.
var rename = os.Rename

// renameIn moves a file onto target: the staged file, or the old program put
// back, tried again as atomicfile.Retry does.
func renameIn(from, target string) error {
	return atomicfile.Retry(func() error { return rename(from, target) })
}

// Swap puts the staged file in place of target. A running program cannot be
// overwritten on Windows but can be renamed, so target is renamed aside first
// (AsideNames: the next name that is free, or that holds an old copy of the
// program that can be removed; one held open, or a file that is not such a
// copy, is skipped and kept), then the staged file is renamed in. When that
// fails the aside is put back, retried as the move in is, so target holds a
// complete program at every moment but the one between the renames. The
// returned aside holds the old program; a later Swap, or `topictree status`,
// removes it once nothing holds it open.
// When the aside cannot be put back, the error wraps ErrNotPutBack and the
// aside is returned with it: target is missing, and the aside is the old
// program. Folder sync is best effort: folders cannot be opened for it.
func Swap(staged, target string) (aside string, err error) {
	if _, err := os.Stat(staged); err != nil {
		return "", err
	}
	for _, name := range AsideNames(target) {
		if _, err := os.Lstat(name); err == nil {
			// left by an earlier upgrade: remove it if nothing holds it open; a
			// file of that name that is no copy of the program is the user's
			if !IsOldProgram(name) || os.Remove(name) != nil {
				continue
			}
		}
		if err := rename(target, name); err != nil {
			if _, serr := os.Lstat(name); serr == nil {
				continue
			}
			return "", err
		}
		aside = name
		break
	}
	if aside == "" {
		return "", fmt.Errorf("no free name for the old program beside %s", target)
	}
	if err := renameIn(staged, target); err != nil {
		if rerr := renameIn(aside, target); rerr != nil {
			return aside, fmt.Errorf("%w (moving the new program in: %v; putting the old one back: %v)", ErrNotPutBack, err, rerr)
		}
		return "", err
	}
	_ = atomicfile.SyncDir(filepath.Dir(target))
	return aside, nil
}
