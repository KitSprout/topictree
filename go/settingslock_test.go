package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// setup claude's lock on settings.json leaves no file behind in Claude Code's
// config folder, which is not TopicTree's own.
func TestSettingsLockLeavesNothing(t *testing.T) {
	isolateConfig(t)
	d := t.TempDir()
	f := filepath.Join(d, "settings.json")
	if _, _, err := mergeSettings(f, rulesFor("/data/store")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(f + ".topictree-lock"); !os.IsNotExist(err) {
		t.Errorf("the lock file stayed behind: %v", err)
	}
	unlock, err := lockSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(f + ".topictree-lock"); err != nil {
		t.Errorf("no lock file while the lock is held: %v", err)
	}
	unlock()
	if _, err := os.Lstat(f + ".topictree-lock"); !os.IsNotExist(err) {
		t.Errorf("the lock file stayed behind after unlock: %v", err)
	}
}

// The lock still lets one holder in at a time while each holder removes the
// file as it lets go: no update to a shared file is lost.
func TestSettingsLockOneAtATime(t *testing.T) {
	d := t.TempDir()
	f := filepath.Join(d, "settings.json")
	counter := filepath.Join(d, "counter")
	_ = os.WriteFile(counter, []byte("0"), 0o644)
	const n = 24
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			unlock, err := lockSettings(f)
			if err != nil {
				errs <- err
				return
			}
			b, _ := os.ReadFile(counter)
			v, _ := strconv.Atoi(strings.TrimSpace(string(b)))
			_ = os.WriteFile(counter, []byte(strconv.Itoa(v+1)), 0o644)
			unlock()
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if b, _ := os.ReadFile(counter); string(b) != strconv.Itoa(n) {
		t.Errorf("counter %s, want %d: two holders at once", b, n)
	}
	if _, err := os.Lstat(f + ".topictree-lock"); !os.IsNotExist(err) {
		t.Errorf("the lock file stayed behind: %v", err)
	}
}
