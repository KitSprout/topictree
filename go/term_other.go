//go:build !windows

package main

import "os"

// consoleVT: a terminal here shows escape sequences without a switch, so
// there is nothing to turn on or put back.
func consoleVT(*os.File, bool) (shown bool, restore func()) { return true, func() {} }
