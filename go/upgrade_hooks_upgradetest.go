//go:build upgradetest

package main

import "os"

// Under this build tag only, TT_TEST_UPGRADE_TARGET names the program file
// upgrade replaces instead of this one, TT_TEST_UPGRADE_NO_FINISH=1 skips the
// finishing run after the swap (and a rollback's setup claude), and
// TT_TEST_UPGRADE_SWAP_FAIL=1 makes the swap fail.
func init() {
	upgradeTargetHook = func() string { return os.Getenv("TT_TEST_UPGRADE_TARGET") }
	upgradeNoFinishHook = func() bool { return os.Getenv("TT_TEST_UPGRADE_NO_FINISH") == "1" }
	upgradeSwapFailHook = func() bool { return os.Getenv("TT_TEST_UPGRADE_SWAP_FAIL") == "1" }
}
