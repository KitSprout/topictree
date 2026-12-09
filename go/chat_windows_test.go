//go:build windows

package main

import (
	"os"
	"os/exec"
	"testing"
)

// TestChatWindowsChild: on Windows chat waits for the program as a child and
// exits with its code.
func TestChatWindowsChild(t *testing.T) {
	shell, err := exec.LookPath("cmd")
	if err != nil {
		t.Skip("no cmd.exe")
	}
	dir := t.TempDir()
	code := startChat(chatStart{dir: dir, program: shell, argv: []string{"cmd", "/c", "exit 3"}, env: os.Environ()})
	if code != 3 {
		t.Fatalf("exit code %d, want 3", code)
	}
}
