//go:build darwin || linux

package main

import (
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

// fionread asks how many bytes a pipe or socket holds. The Linux value is the
// one amd64 and arm64 use (the release targets); a few other architectures,
// such as ppc64 and mips, use another.
var fionread = map[string]uintptr{"darwin": 0x4004667f, "linux": 0x541b}[runtime.GOOS]

// peekSocket looks at a socket's next byte without reading it or waiting.
func peekSocket(f *os.File) peek {
	rc, err := f.SyscallConn()
	if err != nil {
		return peekUnknown
	}
	res := peekUnknown
	_ = rc.Control(func(fd uintptr) {
		var b [1]byte
		n, _, err := syscall.Recvfrom(int(fd), b[:], syscall.MSG_PEEK|syscall.MSG_DONTWAIT)
		switch {
		case err == syscall.EAGAIN || err == syscall.EWOULDBLOCK:
			res = peekNothing
		case n > 0:
			res = peekData
		case n == 0 && err == nil:
			res = peekEnd
		}
	})
	return res
}

// readableNow is how many bytes a pipe or socket holds now.
func readableNow(f *os.File) int {
	rc, err := f.SyscallConn()
	if err != nil {
		return 0
	}
	var n int32
	_ = rc.Control(func(fd uintptr) {
		if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, fionread, uintptr(unsafe.Pointer(&n))); e != 0 {
			n = 0
		}
	})
	return int(n)
}
