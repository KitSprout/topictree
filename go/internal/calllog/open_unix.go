//go:build !windows

package calllog

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

// openNoFollow opens a path with mode 0600 when it creates it; a link at
// the path is not followed and is refused, and a FIFO swapped in at the path
// is not waited on.
func openNoFollow(path string, flag int) (*os.File, error) {
	f, err := os.OpenFile(path, flag|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0o600)
	if errors.Is(err, syscall.ELOOP) {
		return nil, fmt.Errorf("%s is %w", path, errNotPlain)
	}
	return f, err
}

// openRead opens a path for reading without following a link at it and
// without waiting on a special file.
func openRead(path string) (*os.File, error) {
	return openNoFollow(path, os.O_RDONLY)
}
