//go:build !windows

package main

import (
	"syscall"
	"testing"
)

// makeFIFO makes a named pipe at path; false when this system cannot.
func makeFIFO(t *testing.T, path string) bool {
	t.Helper()
	return syscall.Mkfifo(path, 0o644) == nil
}
