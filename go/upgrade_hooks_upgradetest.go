//go:build upgradetest

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"topictree/internal/upgrade"
	"topictree/internal/userconf"
)

// Under this build tag only, TT_TEST_UPGRADE_TARGET names the program file
// upgrade replaces instead of this one, TT_TEST_UPGRADE_NO_FINISH=1 skips the
// finishing run after the swap (and a rollback's setup claude), and
// TT_TEST_UPGRADE_SWAP_FAIL makes the swap fail: 1 as if the system refused
// it, not-put-back as when the old program was moved aside and could not be
// put back (Windows), config-rewritten after writing the config file again
// in the sectioned format, config-unreadable after putting a folder in the
// config file's place, config-backup-missing after removing the backup of the
// config file.
func init() {
	upgradeTargetHook = func() string { return os.Getenv("TT_TEST_UPGRADE_TARGET") }
	upgradeNoFinishHook = func() bool { return os.Getenv("TT_TEST_UPGRADE_NO_FINISH") == "1" }
	upgradeSwapHook = func(staged, target string) (string, error) {
		switch v := os.Getenv("TT_TEST_UPGRADE_SWAP_FAIL"); v {
		case "":
			return upgrade.Swap(staged, target)
		case "1":
			return "", errors.New("the swap was made to fail for a test")
		case "not-put-back":
			aside := target + ".old"
			if err := os.Rename(target, aside); err != nil {
				return "", err
			}
			return aside, fmt.Errorf("%w (the swap was made to fail for a test)", upgrade.ErrNotPutBack)
		case "config-rewritten":
			if _, err := userconf.Convert(); err != nil {
				return "", err
			}
			return "", errors.New("the swap was made to fail for a test")
		case "config-unreadable":
			if err := os.Remove(userconf.Path()); err != nil {
				return "", err
			}
			if err := os.Mkdir(userconf.Path(), 0o755); err != nil {
				return "", err
			}
			return "", errors.New("the swap was made to fail for a test")
		case "config-backup-missing":
			if err := os.Remove(filepath.Join(backupParent(), "config-before-downgrade")); err != nil {
				return "", err
			}
			return "", errors.New("the swap was made to fail for a test")
		default:
			return "", fmt.Errorf("unknown TT_TEST_UPGRADE_SWAP_FAIL value %q", v)
		}
	}
}
