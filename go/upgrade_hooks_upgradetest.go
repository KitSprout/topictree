//go:build upgradetest

package main

import "os"

// Under this build tag only, TT_TEST_UPGRADE_TARGET names the program file
// upgrade replaces instead of this one, and TT_TEST_UPGRADE_NO_FINISH=1
// skips the finishing run after the swap.
func init() {
	upgradeTargetHook = func() string { return os.Getenv("TT_TEST_UPGRADE_TARGET") }
	upgradeNoFinishHook = func() bool { return os.Getenv("TT_TEST_UPGRADE_NO_FINISH") == "1" }
}
