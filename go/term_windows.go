//go:build windows

package main

import (
	"os"

	"golang.org/x/sys/windows"
)

// consoleVT reads the mode of f's console and says whether it shows escape
// sequences (virtual-terminal processing). With turnOn it turns that on when
// it is off, and restore puts the mode read back, so the shell that started
// the call keeps its own; a mode that cannot be put back is noted in the debug
// log. Off a console nothing is changed.
func consoleVT(f *os.File, turnOn bool) (shown bool, restore func()) {
	restore = func() {}
	h := windows.Handle(f.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(h, &mode); err != nil {
		return false, restore
	}
	if mode&windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING != 0 {
		return true, restore
	}
	if !turnOn || windows.SetConsoleMode(h, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING) != nil {
		return false, restore
	}
	return true, func() {
		if err := windows.SetConsoleMode(h, mode); err != nil {
			consoleNotRestored(mode, err)
		}
	}
}
