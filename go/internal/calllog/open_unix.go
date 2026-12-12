//go:build !windows

package calllog

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

// openNoFollow opens a path with mode 0600 when it creates it; a link at
// the path is not followed and is refused.
func openNoFollow(path string, flag int) (*os.File, error) {
	f, err := os.OpenFile(path, flag|syscall.O_NOFOLLOW, 0o600)
	if errors.Is(err, syscall.ELOOP) {
		return nil, fmt.Errorf("%s is %w", path, errNotPlain)
	}
	return f, err
}
