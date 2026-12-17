//go:build !windows

package upgrade

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSwapSyncFailures(t *testing.T) {
	old := syncFolder
	defer func() { syncFolder = old }()
	for _, tc := range []struct {
		failOn      int
		wantSwapped bool
	}{{1, false}, {2, true}} {
		dir := t.TempDir()
		target := filepath.Join(dir, "topictree")
		os.WriteFile(target, []byte("old"), 0o755)
		staged, err := Stage(target, []byte("new"))
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		syncFolder = func(string) error {
			n++
			if n == tc.failOn {
				return errors.New("disk trouble")
			}
			return nil
		}
		_, err = Swap(staged, target)
		if err == nil {
			t.Fatalf("failOn %d: no error", tc.failOn)
		}
		b, _ := os.ReadFile(target)
		if got := errors.Is(err, ErrSwappedNotSynced); got != tc.wantSwapped {
			t.Errorf("failOn %d: errors.Is(ErrSwappedNotSynced) = %v", tc.failOn, got)
		}
		if tc.wantSwapped != (string(b) == "new") {
			t.Errorf("failOn %d: target holds %q", tc.failOn, b)
		}
	}
}
