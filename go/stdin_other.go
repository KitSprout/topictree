//go:build !darwin && !linux

package main

import "os"

// Elsewhere (Windows) a socket or pipe is not looked into: stdin is read as
// before, and a body on a pipe is not seen.
func peekSocket(*os.File) peek { return peekUnknown }

func readableNow(*os.File) int { return 0 }
