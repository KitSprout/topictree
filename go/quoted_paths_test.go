package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// shSplit gives the words a shell reads in a printed command's text.
func shSplit(t *testing.T, text string) []string {
	t.Helper()
	out, err := exec.Command("sh", "-c", `t=$1; set --; eval "set -- $t" || exit 3; for a in "$@"; do printf '%s\n' "$a"; done`, "sh", text).Output()
	if err != nil {
		t.Fatalf("sh could not read %q: %v", text, err)
	}
	return strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
}

// storeInOddFolder sets a store up in a folder whose name holds a space and a
// quote.
func storeInOddFolder(t *testing.T, m *usageMachine) string {
	t.Helper()
	bare := filepath.Join(m.root, "remotes", "odd.git")
	seed := filepath.Join(m.root, "remotes", "odd.seed")
	dir := filepath.Join(m.root, "stores", "my store's folder")
	m.git("init", "-q", "--bare", "-b", "dev", bare)
	m.git("init", "-q", "-b", "dev", seed)
	putUsageFile(t, filepath.Join(seed, "topictree.yaml"), "format: 3\nowners: [owner@example.com]\nname: main\nhost: gitlab\npaths:\n  'records/': {kind: record}\n")
	putUsageFile(t, filepath.Join(seed, "topics/home.md"), "# Home\n")
	m.git("-C", seed, "add", "-A")
	m.git("-C", seed, "-c", "user.name=seed", "-c", "user.email=seed@example.invalid", "commit", "-q", "-m", "seed")
	m.git("-C", seed, "push", "-q", bare, "dev")
	if out, errOut, code := m.run("", nil, "init", "--dir", dir, "--host", "nas", "--remote", bare, "--branch", "dev"); code != 0 {
		t.Fatalf("init gave %d:\n%s%s", code, out, errOut)
	}
	return dir
}

// A command a message prints holds the paths it names as a shell reads them
// back, whatever the path holds.
func TestPrintedCommandsQuoteTheirPaths(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a folder name with a quote, and sh")
	}
	m := newUsageMachine(t)
	dir := storeInOddFolder(t, m)

	t.Run("the folder is on another branch", func(t *testing.T) {
		m.git("-C", dir, "checkout", "-q", "-b", "other")
		_, errOut, code := m.run("", nil, "status")
		if code != 1 {
			t.Fatalf("status gave %d:\n%s", code, errOut)
		}
		got := regexp.MustCompile(`git -C (.*) switch dev`).FindStringSubmatch(errOut)
		if got == nil {
			t.Fatalf("no git -C command in:\n%s", errOut)
		}
		if w := shSplit(t, got[1]); len(w) != 1 || w[0] != dir {
			t.Errorf("the command's path reads as %q, want %q", w, dir)
		}
		m.git("-C", dir, "checkout", "-q", "dev")
	})

	t.Run("a worktree without a git folder", func(t *testing.T) {
		if out, errOut, code := m.run("", nil, "worktree", "add", "wip"); code != 0 {
			t.Fatalf("worktree add gave %d:\n%s%s", code, out, errOut)
		}
		ents, err := os.ReadDir(filepath.Join(dir, ".git", "worktrees"))
		if err != nil || len(ents) != 1 {
			t.Fatalf("worktree records: %v %v", ents, err)
		}
		if err := os.Remove(filepath.Join(dir, ".git", "worktrees", ents[0].Name(), "HEAD")); err != nil {
			t.Fatal(err)
		}
		_, errOut, code := m.run("", nil, "check", "--staged", "-w", "wip")
		if code != 1 {
			t.Fatalf("check gave %d:\n%s", code, errOut)
		}
		got := regexp.MustCompile(`git -C (.*) worktree list`).FindStringSubmatch(errOut)
		if got == nil {
			t.Fatalf("no git -C command in:\n%s", errOut)
		}
		if w := shSplit(t, got[1]); len(w) != 1 || w[0] != dir {
			t.Errorf("the command's path reads as %q, want %q", w, dir)
		}
	})
}

func TestPrintedPageCommandQuotesThePage(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh")
	}
	pg := &PageFile{Path: "Guides/it's here.md", Kind: &PageKind{}, Lines: []string{"# T", ""}}
	_, _, why := withBox(nil, pg, "## Open", "x")
	got := regexp.MustCompile(`topictree checkin (.*)$`).FindStringSubmatch(why)
	if got == nil {
		t.Fatalf("no checkin command in %q", why)
	}
	if w := shSplit(t, got[1]); len(w) != 1 || w[0] != pg.Path {
		t.Errorf("the command's path reads as %q, want %q", w, pg.Path)
	}
}

func TestRollbackInitLineQuotesTheFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh")
	}
	dir := filepath.Join(t.TempDir(), "my store's folder")
	line := rollbackInitLine(storeEntry{name: "main", dir: dir}, 1)
	got := regexp.MustCompile(`init --dir (.*) --host`).FindStringSubmatch(line)
	if got == nil {
		t.Fatalf("no --dir in %q", line)
	}
	if w := shSplit(t, got[1]); len(w) != 1 || w[0] != dir {
		t.Errorf("the path reads as %q, want %q", w, dir)
	}
}

// pr stops on a second remote or a push URL, and names the repair with the
// store folder's path as a shell reads it.
func TestPrintedPRRepairsQuoteTheFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a folder name with a quote, and sh")
	}
	m := newUsageMachine(t)
	dir := storeInOddFolder(t, m)
	url, err := exec.Command("git", "-C", dir, "remote", "get-url", "origin").Output()
	if err != nil {
		t.Fatal(err)
	}
	m.git("-C", dir, "config", "url."+strings.TrimSpace(string(url))+".insteadOf", "http://gitlab.example.com:8929/owner/store.git")
	m.git("-C", dir, "remote", "set-url", "origin", "http://gitlab.example.com:8929/owner/store.git")
	check := func(re string) {
		t.Helper()
		_, errOut, code := m.run("", nil, "pr", "list")
		got := regexp.MustCompile(re).FindStringSubmatch(errOut)
		if code != 1 || got == nil {
			t.Fatalf("pr list gave %d, no %s in:\n%s", code, re, errOut)
		}
		if w := shSplit(t, got[1]); len(w) != 1 || w[0] != dir {
			t.Errorf("the command's path reads as %q, want %q", w, dir)
		}
	}
	m.git("-C", dir, "remote", "add", "upstream", "http://gitlab.example.com:8929/someone/else.git")
	check(`git -C (.*) remote remove`)
	m.git("-C", dir, "remote", "remove", "upstream")
	m.git("-C", dir, "config", "remote.origin.pushurl", "http://gitlab.example.com:8929/other.git")
	check(`git -C (.*) config --unset`)
}

func TestQuotedFolderKeepsPlainFoldersAsTheyAre(t *testing.T) {
	for in, want := range map[string]string{"": "", "pages/": "pages/", "my pages/": "'my pages/'", "it's/": `'it'\''s/'`} {
		if got := quotedFolder(in); got != want {
			t.Errorf("quotedFolder(%q) = %q, want %q", in, got, want)
		}
	}
}
