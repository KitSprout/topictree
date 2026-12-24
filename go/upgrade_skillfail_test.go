//go:build upgradetest

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The finishing run of an upgrade, at a store whose skill file cannot be
// used: the permission entries go in, and what is left is said.
func TestFinishClaudeBadSkillFile(t *testing.T) {
	claude := finishMachine(t, "0.14.1")
	dir := finishStore(t, "work")
	stdoutOf(t, "", func() { setupClaude("") })
	putTestFile(t, filepath.Join(claude, "settings.json"), `{"permissions":{"allow":["Bash(topictree confirm *)"]}}`+"\n")
	yaml := filepath.Join(dir, settingsFile)
	if err := os.Remove(yaml); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(yaml, 0o755); err != nil {
		t.Fatal(err)
	}
	var code int
	out := stdoutOf(t, "", func() { code = finishUpgrade() })
	if !hasRules(filepath.Join(claude, "settings.json"), machineRules(dir)) {
		t.Errorf("the permission entries are not all there (exit %d):\n%s", code, out)
	}
	if !strings.Contains(out, "Claude Code: "+skillsFailed) || !strings.Contains(out, ". The permission entries are in place. Run topictree setup claude once that is mended.") {
		t.Errorf("the finishing run said (exit %d):\n%s", code, out)
	}
}
