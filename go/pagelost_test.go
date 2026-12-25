package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// pageMachine is a machine with one store that has a topic-pages folder, whose
// git hides untracked files (status.showUntrackedFiles no in the user's own
// git configuration, as some people set it).
func pageMachine(t *testing.T) (*usageMachine, string) {
	t.Helper()
	m := newUsageMachine(t)
	dir := m.store("main", map[string]string{
		"topictree.yaml": "format: 3\nowners: [owner@example.com]\nname: main\npaths:\n  'records/': {kind: record}\n  'lists/': {kind: list}\n  'pages/': {kind: page}\n",
	})
	m.git("config", "--file", filepath.Join(m.home, ".gitconfig"), "status.showUntrackedFiles", "no")
	return m, dir
}

// A topic whose page was never checked in, because git hides it (the setting at
// no, or an ignore rule), is not renamed or merged: the move would delete the
// only copy and the failed staging would find nothing to restore it from.
func TestTopicMoveRefusesAPageGitHides(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"rename", []string{"topic", "rename", "aaa", "ccc"}},
		{"merge", []string{"topic", "merge", "aaa", "bbb"}},
	} {
		for _, ignored := range []bool{false, true} {
			label := tc.name + " with the setting at no"
			if ignored {
				label = tc.name + " with an ignore rule"
			}
			t.Run(label, func(t *testing.T) {
				m, dir := pageMachine(t)
				if ignored {
					if err := os.Remove(filepath.Join(m.home, ".gitconfig")); err != nil {
						t.Fatal(err)
					}
					putUsageFile(t, filepath.Join(dir, ".git", "info", "exclude"), "aaa.md\n")
				}
				for _, n := range []string{"aaa", "bbb"} {
					if _, errOut, code := m.run("About "+n+".\n", nil, "topic", "add", n, "--under", "home"); code != 0 {
						t.Fatalf("topic add %s gave %d: %s", n, code, errOut)
					}
				}
				page := filepath.Join(dir, "pages", "aaa.md")
				const text = "# Aaa\n\nText nobody checked in.\n"
				putUsageFile(t, page, text)
				head := m.gitOut("-C", dir, "rev-parse", "HEAD")
				out, errOut, code := m.run("", nil, tc.args...)
				if code != 1 || !strings.Contains(errOut, "has changes not checked in") || !strings.Contains(errOut, "Nothing written.") {
					t.Errorf("gave %d:\n%s%s", code, out, errOut)
				}
				if b, err := os.ReadFile(page); err != nil || string(b) != text {
					t.Errorf("the page is %q, %v; want it unchanged", b, err)
				}
				if got := m.gitOut("-C", dir, "rev-parse", "HEAD"); got != head {
					t.Errorf("HEAD moved from %s to %s", head, got)
				}
				if _, err := os.Stat(filepath.Join(dir, "pages", "ccc.md")); err == nil {
					t.Errorf("pages/ccc.md was written")
				}
			})
		}
	}
}

// The way out the refusal names works: check the page in, then rename.
func TestTopicRenameAfterCheckinOfAHiddenPage(t *testing.T) {
	m, dir := pageMachine(t)
	putUsageFile(t, filepath.Join(dir, ".git", "info", "exclude"), "aaa.md\n")
	if _, errOut, code := m.run("About a.\n", nil, "topic", "add", "aaa", "--under", "home"); code != 0 {
		t.Fatalf("topic add gave %d: %s", code, errOut)
	}
	putUsageFile(t, filepath.Join(dir, "pages", "aaa.md"), "# Aaa\n\nText nobody checked in.\n")
	if out, errOut, code := m.run("", nil, "checkin", "pages/aaa.md", "--why", "first page"); code != 0 {
		t.Fatalf("checkin gave %d:\n%s%s", code, out, errOut)
	}
	if out, errOut, code := m.run("", nil, "topic", "rename", "aaa", "ccc"); code != 0 {
		t.Fatalf("rename gave %d:\n%s%s", code, out, errOut)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "pages", "ccc.md")); err != nil || !strings.Contains(string(b), "Text nobody checked in.") {
		t.Errorf("pages/ccc.md: %q, %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "pages", "aaa.md")); err == nil {
		t.Errorf("pages/aaa.md is still there")
	}
}
