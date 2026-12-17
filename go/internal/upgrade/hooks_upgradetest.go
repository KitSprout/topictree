//go:build upgradetest

package upgrade

import "os"

// Under this build tag only, TT_TEST_RELEASE_BASE replaces the release
// address and may be a plain http address of a local server.
func init() {
	testHooks = true
	allowHTTP = true
	baseHook = func() string { return os.Getenv("TT_TEST_RELEASE_BASE") }
}
