//go:build !upgradetest

package main

import "testing"

// Without the upgradetest build tag no variable changes what upgrade
// replaces, whether it finishes, or whether its swap fails.
func TestUpgradeHooksNeedTag(t *testing.T) {
	t.Setenv("TT_TEST_UPGRADE_TARGET", "/Users/you/elsewhere/topictree")
	t.Setenv("TT_TEST_UPGRADE_NO_FINISH", "1")
	t.Setenv("TT_TEST_UPGRADE_SWAP_FAIL", "1")
	if upgradeTargetHook != nil || upgradeNoFinishHook != nil || upgradeSwapFailHook != nil {
		t.Fatal("a test hook is set in a build without the upgradetest tag")
	}
}
