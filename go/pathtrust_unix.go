//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// trustedPathTarget resolves an absolute PATH entry only through symlinks that
// the user cannot change: every directory read on the way and every symlink
// followed must belong to root and allow no group or other writes. A
// distribution's /bin -> usr/bin passes; a link an assistant made does not.
func trustedPathTarget(dir string) (string, bool) {
	rest := strings.Split(strings.TrimPrefix(filepath.Clean(dir), "/"), "/")
	cur, followed := "/", false
	for hops := 0; len(rest) > 0; {
		name := rest[0]
		rest = rest[1:]
		if name == "" || name == "." {
			continue
		}
		if name == ".." {
			cur = filepath.Dir(cur)
			continue
		}
		if !rootOnly(cur) {
			return "", false
		}
		next := filepath.Join(cur, name)
		info, err := os.Lstat(next)
		if err != nil {
			return "", false
		}
		if info.Mode()&os.ModeSymlink == 0 {
			cur = next
			continue
		}
		if hops++; hops > 40 || !rootOwned(info) {
			return "", false
		}
		target, err := os.Readlink(next)
		if err != nil {
			return "", false
		}
		if filepath.IsAbs(target) {
			cur = "/"
		}
		rest = append(strings.Split(target, "/"), rest...)
		followed = true
	}
	return cur, followed
}

func rootOnly(dir string) bool {
	info, err := os.Lstat(dir)
	return err == nil && info.IsDir() && rootOwned(info) && info.Mode().Perm()&0o022 == 0
}

func rootOwned(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && st.Uid == 0
}
