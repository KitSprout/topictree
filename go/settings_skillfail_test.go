package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A store whose skill file setup cannot use does not keep the permission
// entries out; an unreadable settings file still means nothing is written.

const skillsFailed = "could not set up Claude Code's skills: "

// badSkillMachine has one store whose topictree.yaml is a link (so the
// skills cannot be set up) and no settings.json.
func badSkillMachine(t *testing.T) *linkMachine {
	m := newLinkMachine(t)
	dir := filepath.Join(m.root, "stores", "main")
	yaml := filepath.Join(dir, "topictree.yaml")
	real := filepath.Join(dir, "real-settings.yaml")
	if err := os.Rename(yaml, real); err != nil {
		t.Fatal(err)
	}
	m.link("real-settings.yaml", yaml)
	os.Remove(m.settings)
	for _, b := range m.backups() {
		os.Remove(b)
	}
	return m
}

func TestSetupClaudeEntriesBeforeBadSkillFile(t *testing.T) {
	m := badSkillMachine(t)

	out, errOut, code := m.run("", nil, "setup", "claude", "--check")
	if code != 1 || !strings.Contains(out, "would add to the permissions lists of "+m.settings) || !strings.Contains(errOut, skillsFailed) || strings.Contains(errOut, "permission entries are in place") {
		t.Errorf("--check (exit %d):\n%s%s", code, out, errOut)
	}
	if _, err := os.Stat(m.settings); err == nil {
		t.Error("--check wrote the settings file")
	}

	out, errOut, code = m.run("", nil, "setup", "claude", "--skills")
	if code != 1 || !strings.Contains(errOut, skillsFailed) || strings.Contains(out+errOut, "permission") {
		t.Errorf("--skills (exit %d):\n%s%s", code, out, errOut)
	}
	if _, err := os.Stat(m.settings); err == nil {
		t.Error("--skills wrote the settings file")
	}

	out, errOut, code = m.run("", nil, "setup", "claude")
	if code != 1 || !strings.Contains(errOut, skillsFailed) || !strings.Contains(errOut, ". The permission entries are in place.") {
		t.Errorf("setup (exit %d):\n%s%s", code, out, errOut)
	}
	if !strings.Contains(out, "added to the permissions lists of "+m.settings) || !strings.Contains(out, "Bash(topictree *)") || strings.Contains(out, "A new Claude Code session loads the skill.") {
		t.Errorf("setup's output:\n%s", out)
	}
	if got := m.read(m.settings); !strings.Contains(got, "Bash(topictree *)") || !strings.Contains(got, `"deny"`) {
		t.Errorf("the entries are not in the settings file:\n%s", got)
	}
}

func TestSetupClaudeBothFailWritesNothing(t *testing.T) {
	m := badSkillMachine(t)
	const bad = "not json\n"
	m.write(m.settings, bad)

	for _, args := range [][]string{{"setup", "claude"}, {"setup", "claude", "--check"}} {
		out, errOut, code := m.run("", nil, args...)
		if code != 1 || !strings.Contains(errOut, skillsFailed) || !strings.Contains(errOut, ". Nor could TopicTree's permission entries be added to "+m.settings+": ") || out != "" {
			t.Errorf("%v (exit %d):\n%s%s", args, code, out, errOut)
		}
		if m.read(m.settings) != bad || len(m.backups()) != 0 {
			t.Errorf("%v wrote something", args)
		}
	}
}

func TestSetupClaudeBadSettingsOnly(t *testing.T) {
	m := newLinkMachine(t)
	const bad = "not json\n"
	m.write(m.settings, bad)

	out, errOut, code := m.run("", nil, "setup", "claude")
	if code != 1 || !strings.Contains(errOut, "could not add TopicTree's permission entries to "+m.settings+": ") || !strings.HasSuffix(errOut, ". Nothing was added.\n") || strings.Contains(errOut, skillsFailed) {
		t.Errorf("setup (exit %d):\n%s%s", code, out, errOut)
	}
	out, errOut, code = m.run("", nil, "setup", "claude", "--check")
	if code != 1 || !strings.Contains(errOut, "could not preview TopicTree's permission entries in "+m.settings+": ") || !strings.HasSuffix(errOut, ". Nothing changed.\n") {
		t.Errorf("--check (exit %d):\n%s%s", code, out, errOut)
	}
	if m.read(m.settings) != bad || len(m.backups()) != 0 {
		t.Error("something was written")
	}
}

// ownSkillMachine has a store with a skill of its own, set up once, then a
// local file in the installed skill's references folder while the store's
// references folder becomes a file: updateSkills then fails.
func ownSkillMachine(t *testing.T) *linkMachine {
	m := &linkMachine{usageMachine: newUsageMachine(t)}
	dir := m.store("main", map[string]string{
		"topictree.yaml":               "format: 3\nowners: [owner@example.com]\nname: main\nskill: own\npaths:\n  'Guides/': {route: ask}\n  'records/': {kind: record}\n  'lists/': {kind: list}\n",
		"skills/SKILL.md":              "# Store skill\n",
		"skills/references/managed.md": "Managed reference.\n",
	})
	m.settings = filepath.Join(m.root, "claude", "settings.json")
	m.dot = filepath.Join(m.root, "dot")
	if err := os.MkdirAll(m.dot, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, errOut, code := m.run("", nil, "setup", "claude", "--skills"); code != 0 {
		t.Fatalf("setup claude --skills: %d\n%s%s", code, out, errOut)
	}
	m.write(filepath.Join(m.root, "claude", "skills", "topictree", "references", "local.md"), "Local reference.\n")
	refs := filepath.Join(dir, "skills", "references")
	if err := os.RemoveAll(refs); err != nil {
		t.Fatal(err)
	}
	m.write(refs, "Replacement file.\n")
	os.Remove(m.settings)
	for _, b := range m.backups() {
		os.Remove(b)
	}
	return m
}

func TestSetupClaudeEntriesBeforeFailedSkillUpdate(t *testing.T) {
	m := ownSkillMachine(t)
	out, errOut, code := m.run("", nil, "setup", "claude")
	if code != 1 || !strings.Contains(errOut, skillsFailed+"local skill file ") || !strings.HasSuffix(errOut, ". The permission entries are in place.\n") {
		t.Errorf("setup (exit %d):\n%s%s", code, out, errOut)
	}
	if got := m.read(m.settings); !strings.Contains(got, "Bash(topictree *)") || strings.Contains(out, "A new Claude Code session") {
		t.Errorf("entries or output:\n%s\n%s", got, out)
	}
}

// The settings write fails after the skills failed: both are said, and the
// file the link leads to is as it was.
func TestSetupClaudeSettingsWriteFailsAfterSkills(t *testing.T) {
	skipOnWindows(t, "modes")
	if os.Geteuid() == 0 {
		t.Skip("root writes into any folder")
	}
	m := ownSkillMachine(t)
	real := filepath.Join(m.dot, "settings.json")
	m.write(real, linkedSettings)
	m.link(real, m.settings)
	if err := os.Chmod(m.dot, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(m.dot, 0o755) })
	out, errOut, code := m.run("", nil, "setup", "claude")
	if code != 1 || !strings.Contains(errOut, skillsFailed+"local skill file ") || !strings.Contains(errOut, ". Nor could TopicTree's permission entries be added to "+m.settings+": ") || strings.Contains(errOut, "The skill is written") {
		t.Errorf("setup (exit %d):\n%s%s", code, out, errOut)
	}
	if m.read(real) != linkedSettings || !m.isLink(m.settings) {
		t.Error("the linked file changed")
	}
}
