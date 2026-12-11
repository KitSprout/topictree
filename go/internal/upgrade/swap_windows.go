package upgrade

import (
	"fmt"
	"os"
	"path/filepath"

	"topictree/internal/atomicfile"
)

const stagedSuffix = ".exe"

// Swap puts the staged file in place of target. A running program cannot be
// overwritten on Windows but can be renamed, so target is renamed aside first
// (.old, .old-2, ...: the next name that is free, or that holds an old copy of
// the program that can be removed; one held open, or a file that is not such
// a copy, is skipped and kept), then the staged file is renamed in. When that fails the aside is put back,
// so target holds a complete program at every moment but the one between the
// renames. The returned aside holds the old program; the caller removes it
// when it can. Folder sync is best effort: folders cannot be opened for it.
func Swap(staged, target string) (aside string, err error) {
	if _, err := os.Stat(staged); err != nil {
		return "", err
	}
	for i := 1; i <= 100; i++ {
		name := target + ".old"
		if i > 1 {
			name = fmt.Sprintf("%s.old-%d", target, i)
		}
		if _, err := os.Lstat(name); err == nil {
			// left by an earlier upgrade: remove it if nothing holds it open; a
			// file of that name that is no copy of the program is the user's
			if !isOldProgram(name) || os.Remove(name) != nil {
				continue
			}
		}
		if err := os.Rename(target, name); err != nil {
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
	if err := os.Rename(staged, target); err != nil {
		if rerr := os.Rename(aside, target); rerr != nil {
			return "", fmt.Errorf("%v; and the old program, now %s, could not be put back: %v", err, aside, rerr)
		}
		return "", err
	}
	_ = atomicfile.SyncDir(filepath.Dir(target))
	return aside, nil
}
