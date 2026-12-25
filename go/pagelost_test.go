package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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

// A page that is in HEAD but whose edit git's status cannot show (the index
// flag skip-worktree or assume-unchanged) is not moved either: the edit would
// be lost with the old file. Checking it in is the way out.
func TestTopicMoveRefusesAnEditStatusHides(t *testing.T) {
	for _, flag := range []string{"--skip-worktree", "--assume-unchanged"} {
		for _, tc := range []struct {
			name string
			args []string
		}{
			{"rename", []string{"topic", "rename", "aaa", "ccc"}},
			{"merge", []string{"topic", "merge", "aaa", "bbb"}},
		} {
			t.Run(tc.name+" with "+flag, func(t *testing.T) {
				m, dir := pageMachine(t)
				for _, n := range []string{"aaa", "bbb"} {
					if _, errOut, code := m.run("About "+n+".\n", nil, "topic", "add", n, "--under", "home"); code != 0 {
						t.Fatalf("topic add %s gave %d: %s", n, code, errOut)
					}
				}
				page := filepath.Join(dir, "pages", "aaa.md")
				putUsageFile(t, page, "# Aaa\n\nChecked in.\n")
				if out, errOut, code := m.run("", nil, "checkin", "pages/aaa.md", "--why", "first page"); code != 0 {
					t.Fatalf("checkin gave %d:\n%s%s", code, out, errOut)
				}
				m.git("-C", dir, "update-index", flag, "pages/aaa.md")
				committed, err := os.ReadFile(page)
				if err != nil {
					t.Fatal(err)
				}
				edited := string(committed) + "\nAn edit status cannot see.\n"
				putUsageFile(t, page, edited)
				out, errOut, code := m.run("", nil, tc.args...)
				if code != 1 || !strings.Contains(errOut, "has changes not checked in") || !strings.Contains(errOut, "Nothing written.") {
					t.Errorf("gave %d:\n%s%s", code, out, errOut)
				}
				if b, err := os.ReadFile(page); err != nil || string(b) != edited {
					t.Errorf("the page is %q, %v; want the edit kept", b, err)
				}
				if out, errOut, code := m.run("", nil, "checkin", "pages/aaa.md", "--why", "the edit"); code != 0 {
					t.Fatalf("checkin gave %d:\n%s%s", code, out, errOut)
				}
				if out, errOut, code := m.run("", nil, tc.args...); code != 0 {
					t.Fatalf("%s after checkin gave %d:\n%s%s", tc.name, code, out, errOut)
				}
			})
		}
	}
}

// A file whose committed bytes differ from the disk only by line endings that
// git converts on a commit (core.autocrlf) is what HEAD holds; one that differs
// otherwise, or that HEAD lacks, is not.
func TestDiskIsHEADByTheHashGitWouldGive(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	conf := filepath.Join(dir, "gitconfig")
	putUsageFile(t, conf, "[core]\n\tautocrlf = true\n[user]\n\tname = t\n\temail = t@example.invalid\n")
	t.Setenv("GIT_CONFIG_GLOBAL", conf)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	repo := filepath.Join(dir, "repo")
	putUsageFile(t, filepath.Join(repo, "page.md"), "one\r\ntwo\r\n") // committed as LF
	for _, a := range [][]string{{"init", "-q"}, {"add", "page.md"}, {"commit", "-q", "-m", "page"}} {
		c := exec.Command("git", a...)
		c.Dir = repo
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
	t.Chdir(repo)
	if !diskIsHEAD("page.md") {
		t.Error("a page that differs by line endings only is not HEAD's")
	}
	putUsageFile(t, filepath.Join(repo, "page.md"), "one\r\ntwo\r\nthree\r\n")
	if diskIsHEAD("page.md") {
		t.Error("an edited page is HEAD's")
	}
	putUsageFile(t, filepath.Join(repo, "new.md"), "x\n")
	if diskIsHEAD("new.md") {
		t.Error("a file HEAD lacks is HEAD's")
	}
}

// When git cannot be asked whether the page has changes, the page is not moved.
func TestTopicRenameRefusesWhenGitCannotSayAboutThePage(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for git")
	}
	m, dir := pageMachine(t)
	if _, errOut, code := m.run("About a.\n", nil, "topic", "add", "aaa", "--under", "home"); code != 0 {
		t.Fatalf("topic add gave %d: %s", code, errOut)
	}
	page := filepath.Join(dir, "pages", "aaa.md")
	putUsageFile(t, page, "# Aaa\n\nChecked in.\n")
	if out, errOut, code := m.run("", nil, "checkin", "pages/aaa.md", "--why", "first page"); code != 0 {
		t.Fatalf("checkin gave %d:\n%s%s", code, out, errOut)
	}
	before, err := os.ReadFile(page)
	if err != nil {
		t.Fatal(err)
	}
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	wrap := filepath.Join(t.TempDir(), "wrap")
	putUsageFile(t, filepath.Join(wrap, "git"), "#!/bin/sh\ncase \"$*\" in *' status --porcelain -- pages/aaa.md') echo 'injected failure' >&2; exit 128;; esac\nexec '"+realGit+"' \"$@\"\n")
	if err := os.Chmod(filepath.Join(wrap, "git"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := "PATH=" + wrap + string(os.PathListSeparator) + os.Getenv("PATH")
	out, errOut, code := m.run("", []string{path}, "topic", "rename", "aaa", "ccc")
	if code != 1 || !strings.Contains(errOut, "has changes not checked in") {
		t.Errorf("rename gave %d:\n%s%s", code, out, errOut)
	}
	if b, err := os.ReadFile(page); err != nil || string(b) != string(before) {
		t.Errorf("the page is %q, %v", b, err)
	}
}

// crlfPageMachine is a store with the template's .gitattributes (text=auto) and
// a topic page committed with CRLF bytes, which git keeps as they are.
func crlfPageMachine(t *testing.T) (*usageMachine, string, string) {
	t.Helper()
	m := newUsageMachine(t)
	dir := m.store("main", map[string]string{
		"topictree.yaml": "format: 3\nowners: [owner@example.com]\nname: main\npaths:\n  'records/': {kind: record}\n  'lists/': {kind: list}\n  'pages/': {kind: page}\n",
		".gitattributes": "* text=auto eol=lf\n",
	})
	for _, n := range []string{"aaa", "bbb"} {
		if _, errOut, code := m.run("About "+n+".\n", nil, "topic", "add", n, "--under", "home"); code != 0 {
			t.Fatalf("topic add %s gave %d: %s", n, code, errOut)
		}
	}
	page := filepath.Join(dir, "pages", "aaa.md")
	putUsageFile(t, page, "# Aaa\r\n\r\nChecked in with CRLF.\r\n")
	blob := strings.TrimSpace(m.gitOut("-C", dir, "hash-object", "-w", "--no-filters", "pages/aaa.md"))
	m.git("-C", dir, "update-index", "--add", "--cacheinfo", "100644,"+blob+",pages/aaa.md")
	m.git("-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "--no-verify", "-m", "a page with CRLF")
	return m, dir, page
}

// A page that HEAD holds with CRLF under a text=auto attribute is HEAD's: git's
// status is clean, only the hash with conversions differs, and the bytes equal
// to HEAD's cannot be lost. Rename and merge go through, with the page's text.
func TestTopicMoveKeepsACRLFPageUnderTextAuto(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		to   string
	}{
		{"rename", []string{"topic", "rename", "aaa", "ccc"}, "ccc"},
		{"merge", []string{"topic", "merge", "aaa", "bbb"}, "bbb"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, dir, page := crlfPageMachine(t)
			if out, errOut, code := m.run("", nil, tc.args...); code != 0 {
				t.Fatalf("%s gave %d:\n%s%s", tc.name, code, out, errOut)
			}
			b, err := os.ReadFile(filepath.Join(dir, "pages", tc.to+".md"))
			if err != nil || !strings.Contains(string(b), "Checked in with CRLF.") {
				t.Errorf("pages/%s.md: %q, %v", tc.to, b, err)
			}
			if _, err := os.Stat(page); err == nil {
				t.Errorf("pages/aaa.md is still there")
			}
		})
	}
}

// An edit that an index flag hides on such a page still stops the move.
func TestTopicMoveRefusesAnEditStatusHidesOnACRLFPage(t *testing.T) {
	m, dir, page := crlfPageMachine(t)
	m.git("-C", dir, "update-index", "--skip-worktree", "pages/aaa.md")
	const edited = "# Aaa\r\n\r\nChecked in with CRLF.\r\nAn edit.\r\n"
	putUsageFile(t, page, edited)
	out, errOut, code := m.run("", nil, "topic", "rename", "aaa", "ccc")
	if code != 1 || !strings.Contains(errOut, "has changes not checked in") {
		t.Errorf("gave %d:\n%s%s", code, out, errOut)
	}
	if b, err := os.ReadFile(page); err != nil || string(b) != edited {
		t.Errorf("the page is %q, %v", b, err)
	}
}
