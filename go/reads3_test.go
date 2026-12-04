package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// As case fd32: a format-3 kind folder that cannot be read,
// or a folder under it, is told as the records folder is: a pages, task,
// lists, asset or store kind's folder. Root reads every folder, so the test
// skips there (the Linux suites run as root), as TestUnreadableFolder does.
func TestUnreadableKindFolders3(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every folder")
	}
	for _, dir := range []string{"topics", "tasks/2026", "lists", "devices", "reports"} {
		t.Run(dir, func(t *testing.T) {
			storeIn(t, map[string]string{
				settingsFile: head + "format: 3\nkinds:\n  device: {path: '{title}.md'}\n" +
					"paths:\n  'records/': {kind: record}\n  'topics/': {kind: page}\n  'lists/': {kind: list}\n" +
					"  'tasks/': {kind: task}\n  'devices/': {kind: device}\n  'reports/': {kind: asset}\n  'private/': {kind: excluded}\n",
				"lists/area.md":                  "- home: the home\n",
				"topics/home.md":                 "# Home\n",
				"tasks/2026/2026-11-20 Paint.md": "---\nid: 20261120-090000-nas-0101\ntopic: home\nstate: todo\n---\n# Paint\n",
				"devices/nas.md":                 "---\nid: 20261120-090000-nas-0102\ntopic: home\n---\n# nas\n",
				"reports/w47.md":                 "# Week 47\n",
				"private/x/y.md":                 "# Not read\n",
			})
			if err := os.Chmod(dir, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
			sto := loadStore(diskSource{})
			n := 0
			for _, p := range sto.Problems {
				if p.Code == "rec-not-plain" && p.Path == dir && strings.Contains(p.plain(), dir+" cannot be read") {
					n++
				}
			}
			if n != 1 {
				t.Errorf("%s: %v", dir, sto.Problems)
			}
		})
	}
	// An excluded folder is never read, so it is never told.
	t.Run("excluded", func(t *testing.T) {
		storeIn(t, map[string]string{
			settingsFile:     head + "format: 3\npaths:\n  'records/': {kind: record}\n  'lists/': {kind: list}\n  'private/': {kind: excluded}\n",
			"lists/area.md":  "- home: the home\n",
			"private/x/y.md": "# Not read\n",
		})
		if err := os.Chmod("private/x", 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod("private/x", 0o755) })
		for _, p := range loadStore(diskSource{}).Problems {
			if p.Code == "rec-not-plain" {
				t.Errorf("%v", p)
			}
		}
	})
}

// The check before the push (the
// pre-push hook's too) refuses to push a format-3 folder's commits onto a
// remote whose topictree.yaml says a newer format.
func TestBroughtCheckHoldsANewerRemoteFormat(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := chdirTemp(t)
	t.Setenv("HOME", dir)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	prev := *st
	defer func() { *st = prev }()
	st.copy, st.host, st.branch = dir, "nas", "dev"
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=hand", "GIT_AUTHOR_EMAIL=hand@example.invalid", "GIT_COMMITTER_NAME=hand", "GIT_COMMITTER_EMAIL=hand@example.invalid")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	settings := func(format string) {
		t.Helper()
		text := "format: " + format + "\nowners: [owner@example.com]\ntimezone: Asia/Taipei\npaths:\n  'records/': {kind: record}\n  'lists/': {kind: list}\n"
		if err := os.WriteFile(settingsFile, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll("lists", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile("lists/area.md", []byte("- home: the home\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		run("add", "-A")
		run("commit", "-q", "-m", "format "+format)
	}
	run("init", "-q", "-b", "dev")
	st.gitDir = run("rev-parse", "--absolute-git-dir")
	settings("4")
	newer := run("rev-parse", "HEAD")
	settings("3")
	mine := run("rev-parse", "HEAD")
	if err := broughtCheck(newer, mine); err == nil || !strings.Contains(err.Error(), "the remote's data is in format 4, newer than this topictree understands (3); update topictree") {
		t.Errorf("a format-3 folder's commits onto format 4: %v", err)
	}
	// settings without format: 3 after it are held the same (no format-2 case)
	settings("2")
	if err := broughtCheck(newer, run("rev-parse", "HEAD")); err == nil || !strings.Contains(err.Error(), "the remote's data is in format 4") {
		t.Errorf("commits that leave format: 3 out, onto format 4: %v", err)
	}
}
