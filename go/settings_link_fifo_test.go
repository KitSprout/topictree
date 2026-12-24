//go:build !windows

package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// runLimited runs the program as run does, but a call that waits for more than
// a few seconds is a failure, not a hang of the test.
func (m *linkMachine) runLimited(args ...string) (string, int) {
	m.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, m.prog, args...)
	cmd.Dir = m.root
	cmd.Env = m.env
	cmd.WaitDelay = time.Second
	var o bytes.Buffer
	cmd.Stdout, cmd.Stderr = &o, &o
	err := cmd.Run()
	if ctx.Err() != nil {
		m.t.Errorf("%v waits on the pipe:\n%s", args, o.String())
		return o.String(), -1
	}
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	}
	return o.String(), code
}

// A settings.json that is a link to a pipe is never opened: reading it would
// wait for ever, and setup holds a lock meanwhile.
func TestLinkedSettingsToAPipe(t *testing.T) {
	m := newLinkMachine(t)
	pipe := filepath.Join(m.dot, "pipe")
	if !makeFIFO(t, pipe) {
		t.Skip("no named pipes here")
	}
	m.link(pipe, m.settings)
	want := "it is a link to " + pipe + ", which is not a file"
	// init and deinit are only run: runLimited fails the test when one waits
	for _, args := range [][]string{
		{"setup", "claude"}, {"setup", "claude", "--check"}, {"setup", "claude", "--skills"},
		{"status"}, {"init", "--store", "main", "--host", "nas"}, {"deinit", "--store", "main"},
	} {
		out, code := m.runLimited(args...)
		if code == -1 {
			continue // runLimited has reported the wait
		}
		switch args[len(args)-1] {
		case "status":
			if code != 0 || !strings.Contains(out, claudeUnknownLine) {
				t.Errorf("%v (exit %d):\n%s", args, code, out)
			}
		case "--skills":
			if code != 0 || !strings.Contains(out, "could not preview permission entries in "+m.settings+" ("+want+")") {
				t.Errorf("%v (exit %d):\n%s", args, code, out)
			}
		case "claude", "--check":
			if code != 1 || !strings.Contains(out, want) {
				t.Errorf("%v (exit %d):\n%s", args, code, out)
			}
		}
	}
	if !m.isLink(m.settings) {
		t.Error("the link is gone")
	}
}

// What an upgrade's finishing step asks of the settings file does not wait on
// a pipe either: the file counts as one that cannot be read.
func TestClaudeSetupStateOnAPipe(t *testing.T) {
	d := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", d)
	pipe := filepath.Join(t.TempDir(), "pipe")
	if !makeFIFO(t, pipe) {
		t.Skip("no named pipes here")
	}
	if err := os.Symlink(pipe, filepath.Join(d, "settings.json")); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	got := make(chan claudeHolds, 1)
	go func() { got <- claudeSetupState() }()
	select {
	case s := <-got:
		if s != claudeNeither {
			t.Errorf("state %v, want the one of a file that cannot be read", s)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("claudeSetupState waits on the pipe")
	}
}
