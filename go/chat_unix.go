//go:build !windows

package main

import (
	"fmt"
	"os"
	"syscall"
)

// startChat replaces this process with the program, in its folder, so that
// nothing of TopicTree stays running.
func startChat(s chatStart) int {
	if err := os.Chdir(s.dir); err != nil {
		return chatFailed(fmt.Errorf("cannot change to chat's folder %s (%v).", s.dir, err))
	}
	return chatFailed(chatCannotStart(s, syscall.Exec(s.program, s.argv, s.env)))
}
