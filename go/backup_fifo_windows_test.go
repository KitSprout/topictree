//go:build windows

package main

import "testing"

// makeFIFO: Windows has no named pipes in the file tree.
func makeFIFO(t *testing.T, path string) bool { return false }
