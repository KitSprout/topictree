package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
)

func TestRebuildArgsAllowed(t *testing.T) {
	for _, c := range []struct {
		sub  string
		in   []string
		want string
	}{
		{"status", nil, "--"},
		{"status", []string{"-s", "pages"}, "-s -- pages"},
		{"status", []string{"--porcelain=v2", "--untracked-files=all"}, "--porcelain=v2 --untracked-files=all --"},
		{"log", []string{"--oneline", "-5"}, "--no-ext-diff --no-textconv --no-color --oneline -n 5 --"},
		{"log", []string{"--grep", "^Topic: printer$", "--all-match", "--grep=^Op: note$"},
			"--no-ext-diff --no-textconv --no-color --grep=^Topic: printer$ --all-match --grep=^Op: note$ --"},
		{"log", []string{"--author=^TopicTree nas <", "--since", "2026-11-01", "dev..nas/x", "--", "pages/printer.md"},
			"--no-ext-diff --no-textconv --no-color --author=^TopicTree nas < --since=2026-11-01 dev..nas/x -- pages/printer.md"},
		{"log", []string{"--follow", "-p", "--", "pages/a.md"}, "--no-ext-diff --no-textconv --no-color --follow -p -- pages/a.md"},
		{"log", []string{"-n", "3", "--format=%h %s%n%(trailers:key=Topic,valueonly,separator=%x20)"},
			"--no-ext-diff --no-textconv --no-color -n 3 --format=%h %s%n%(trailers:key=Topic,valueonly,separator=%x20) --"},
		{"show", []string{"HEAD~1:pages/a.md"}, "--no-ext-diff --no-textconv --no-color HEAD~1:pages/a.md --"},
		{"show", []string{"--stat", "abc123"}, "--no-ext-diff --no-textconv --no-color --stat abc123 --"},
		{"diff", []string{"--cached", "-U3"}, "--no-ext-diff --no-textconv --no-color --cached -U 3 --"},
		{"diff", []string{"origin/dev...HEAD", "--", "records"}, "--no-ext-diff --no-textconv --no-color origin/dev...HEAD -- records"},
		{"branch", nil, "--no-color"},
		{"branch", []string{"-a", "-v", "--merged"}, "--no-color -a -v --merged"},
		{"branch", []string{"--merged=origin/dev"}, "--no-color --merged=origin/dev"},
		{"branch", []string{"--list", "nas/*"}, "--no-color --list nas/*"},
		{"branch", []string{"--contains", "HEAD"}, "--no-color --contains=HEAD"},
	} {
		got, err := rebuildArgs(c.sub, c.in)
		if err != nil {
			t.Errorf("%s %q refused: %v", c.sub, c.in, err)
			continue
		}
		if g := strings.Join(got, " "); g != c.want {
			t.Errorf("%s %q gave %q, want %q", c.sub, c.in, g, c.want)
		}
	}
}

func TestRebuildArgsRefused(t *testing.T) {
	for _, c := range []struct {
		sub string
		in  []string
	}{
		{"log", []string{"--output=/tmp/x"}},
		{"log", []string{"--output", "/tmp/x"}},
		{"log", []string{"--ext-diff"}},
		{"log", []string{"--textconv"}},
		{"log", []string{"--show-signature"}},
		{"log", []string{"--format=%G?"}},
		{"log", []string{"--pretty", "%GS"}},
		{"log", []string{"-c", "core.pager=sh"}},
		{"log", []string{"--exec=x"}},
		{"log", []string{"-n", "x"}},
		{"log", []string{"--date=$(id)"}},
		{"log", []string{"--grep"}},
		{"log", []string{"--grep", "a\nb"}},
		{"log", []string{"--", "../outside"}},
		{"log", []string{"--", "/etc/passwd"}},
		{"log", []string{"--", ".git/config"}},
		{"log", []string{"--", "pages/../.git/config"}},
		{"log", []string{"--", ":(attr:x)pages"}},
		{"log", []string{"a b"}},
		{"show", []string{"--output=x"}},
		{"diff", []string{"--no-index", "a", "b"}},
		{"diff", []string{"--output=x"}},
		{"diff", []string{"-U", "x"}},
		{"diff", []string{"--", "C:/Windows"}},
		{"status", []string{"--ignored"}},
		{"status", []string{"../x"}},
		{"status", []string{"--porcelain=v3"}},
		{"branch", []string{"newbranch"}},
		{"branch", []string{"-d", "x"}},
		{"branch", []string{"-D", "x"}},
		{"branch", []string{"-m", "a", "b"}},
		{"branch", []string{"--set-upstream-to=origin/dev"}},
		{"branch", []string{"-f", "x"}},
		{"branch", []string{"--edit-description"}},
		{"branch", []string{"--format=%(signature:grade)"}},
		{"fetch", nil},
		{"push", nil},
		{"config", []string{"--list"}},
		{"grep", []string{"x"}},
	} {
		if got, err := rebuildArgs(c.sub, c.in); err == nil {
			t.Errorf("%s %q was not refused: %q", c.sub, c.in, got)
		}
	}
}

func TestValidPathAndRev(t *testing.T) {
	for _, p := range []string{"pages/a.md", "records/2026-11/12", "README.md", "docs/procedures.md", "a b.md"} {
		if !validPath(p) {
			t.Errorf("validPath(%q) = false", p)
		}
	}
	for _, p := range []string{"", "/x", `\x`, "C:/x", "../x", "a/../../x", ".git", "a/.GIT/x", ":(top)x", "-x", "a\nb"} {
		if validPath(p) {
			t.Errorf("validPath(%q) = true", p)
		}
	}
	for _, r := range []string{"HEAD", "HEAD~2", "origin/dev", "nas/fix-typo", "a1b2c3", "dev..nas/x", "HEAD@{1}", "HEAD^2", "HEAD:pages/a.md"} {
		if !validRev(r) {
			t.Errorf("validRev(%q) = false", r)
		}
	}
	for _, r := range []string{"", "-x", "--all", "a b", "a;b", "$(x)", "a\nb", "`x`"} {
		if validRev(r) {
			t.Errorf("validRev(%q) = true", r)
		}
	}
}

func TestGitHubRepo(t *testing.T) {
	for in, want := range map[string]string{
		"https://github.com/example/TopicTree.git":       "example/TopicTree",
		"https://github.com/example/TopicTree":           "example/TopicTree",
		"https://github.com/o/r.git/":                    "o/r",
		"git@github.com:example/TopicTree.git":           "example/TopicTree",
		"git@github.com:o/r":                             "o/r",
		"ssh://git@github.com/o/r.git":                   "o/r",
		"ssh://git@ssh.github.com:443/o/r.git":           "o/r",
		"https://gitlab.com/o/r.git":                     "",
		"https://github.com.evil.example/o/r.git":        "",
		"https://user:secret@github.com/o/r.git":         "",
		"/srv/git/topictree.git":                         "",
		"git@github.com:o/r/extra.git":                   "",
		"https://github.com/o/r.git?x=1":                 "",
		"https://github.com/o/r;rm -rf/":                 "",
		"file:///home/x/remote.git":                      "",
		"git@github.com:o/r.git\nhttps://github.com/a/b": "",
	} {
		if g := githubRepo(in); g != want {
			t.Errorf("githubRepo(%q) = %q, want %q", in, g, want)
		}
	}
}

func TestWorktreeNamesAndQuoting(t *testing.T) {
	for _, n := range []string{"fix-typo", "readme", "a1"} {
		if !wtNameOK(n) {
			t.Errorf("wtNameOK(%q) = false", n)
		}
	}
	for _, n := range []string{"", "main", "dev", "Fix", "a/b", "-x", "con", strings.Repeat("a", 41), "a_b"} {
		if wtNameOK(n) {
			t.Errorf("wtNameOK(%q) = true", n)
		}
	}
	if g := shQuote("/boot/top'tree.key/id_ed25519"); g != `'/boot/top'\''tree.key/id_ed25519'` {
		t.Errorf("shQuote gave %s", g)
	}
	s := &State{copy: "/srv/topictree"}
	if g := s.sshCommand(); g != `ssh -F /dev/null -i '/srv/topictree.key/id_ed25519' -o IdentitiesOnly=yes -o 'UserKnownHostsFile="/srv/topictree.key/known_hosts"' -o StrictHostKeyChecking=yes -o BatchMode=yes` {
		t.Errorf("sshCommand gave %s", g)
	}
	s = &State{copy: "/data/First  Last/topictree"}
	if g := s.sshCommand(); g != `ssh -F /dev/null -i '/data/First  Last/topictree.key/id_ed25519' -o IdentitiesOnly=yes -o 'UserKnownHostsFile="/data/First  Last/topictree.key/known_hosts"' -o StrictHostKeyChecking=yes -o BatchMode=yes` {
		t.Errorf("sshCommand with spaces gave %s", g)
	}
	// ssh checks -i's path before expanding %-tokens, so a key folder with %
	// cannot be named at all (neither raw nor as %%): it is refused.
	for _, d := range []string{"/data/t%dt.key", "/data/a\"b.key", "/data/a\nb.key", "/data/a\rb.key", "/data/a${HOME}b.key", "/data/a$b.key"} {
		if !keyDirBad(d) {
			t.Errorf("keyDirBad(%q) = false", d)
		}
	}
	for _, d := range []string{"/srv/topictree.key", "/data/First  Last/topictree.key", "C:/Users/x/topictree.key", "/data/top'tree.key"} {
		if keyDirBad(d) {
			t.Errorf("keyDirBad(%q) = true", d)
		}
	}
	if strings.Count(githubHostKeys, "\n") != 3 || !strings.Contains(githubHostKeys, "github.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl\n") {
		t.Errorf("the built-in host keys changed shape")
	}
}

func TestHasDisclosure(t *testing.T) {
	if !hasDisclosure("Adds a page.\n\n🤖 Written by an AI assistant (Claude Code, a model).") ||
		!hasDisclosure("x\n🤖 Written with an AI assistant (Claude Code).") || hasDisclosure("Adds a page.") {
		t.Errorf("hasDisclosure")
	}
}

// TestTreeSource reads the files of a commit, the records through one git
// cat-file --batch.
func TestTreeSource(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := chdirTemp(t)
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	run("init", "-q", "-b", "main")
	if err := os.MkdirAll(filepath.Join(dir, "records", "2026-11", "12"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{"records/2026-11/12/a.md": "---\nid: a\n---\nfirst\n", "records/2026-11/12/b.md": "", "pages/x.md": "# X\n\nline\n"}
	for p, c := range files {
		_ = os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755)
		if err := os.WriteFile(filepath.Join(dir, p), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run("add", "-A")
	run("commit", "-q", "-m", "x")
	g, err := treeSource("HEAD")
	if err != nil {
		t.Fatal(err)
	}
	for p, c := range files {
		if b, err := g.bytes(p); err != nil || string(b) != c {
			t.Errorf("%s: %q (%v), want %q", p, b, err, c)
		}
		if kind, size := g.stat(p); kind != "file" || size != int64(len(c)) {
			t.Errorf("%s: %s of %d bytes", p, kind, size)
		}
	}
	if kind, _ := g.stat("records/2026-11"); kind != "dir" {
		t.Errorf("a folder of the commit is a %q", kind)
	}
	if kind, _ := g.stat("records/2026-12"); kind != "" {
		t.Errorf("a folder the commit does not have is a %q", kind)
	}
	var names []string
	ents, _ := g.entries("records/2026-11/12")
	for _, e := range ents {
		names = append(names, e.name+":"+e.kind)
	}
	sort.Strings(names)
	if got := strings.Join(names, " "); got != "a.md:file b.md:file" {
		t.Errorf("the folder's entries: %s", got)
	}
}

// Only plain files belong on TopicTree's paths; any other path is the store's
// own file, whatever its mode. A page may be deleted; topictree.yaml
// may not.
func TestParseRawAndModes(t *testing.T) {
	out := ":000000 100644 0000000 1111111 A\x00pages/a.md\x00:100644 120000 2222222 3333333 T\x00README.md\x00:100644 000000 4444444 0000000 D\x00docs/x.md\x00"
	got := parseRawZ(out)
	if len(got) != 3 || got[0].status != "A" || got[0].path != "pages/a.md" || got[0].mode != "100644" || got[0].newSHA != "1111111" ||
		got[1].status != "T" || got[1].path != "README.md" || got[1].mode != "120000" || got[2].status != "D" || got[2].oldSHA != "4444444" {
		t.Fatalf("parseRawZ gave %+v", got)
	}
	ch := &change{before: noSource{}, after: overlay(noSource{}, "pages/a.md", []byte("# A\n"))}
	if err := ch.fileErr(nameStatus{status: "A", path: "pages/a.md", mode: "100644"}, nil, false); err != nil {
		t.Errorf("a plain page refused: %v", err)
	}
	for mode, word := range map[string]string{"120000": "symbolic link", "100755": "executable", "160000": "submodule"} {
		if err := ch.fileErr(nameStatus{status: "A", path: "pages/a.md", mode: mode}, nil, false); err == nil || !strings.Contains(err.Error(), word) {
			t.Errorf("mode %s on a page: %v", mode, err)
		}
		if err := ch.fileErr(nameStatus{status: "A", path: "docs/k.md", mode: mode}, nil, false); err != nil {
			t.Errorf("mode %s on the store's own file: %v", mode, err)
		}
	}
	if err := ch.fileErr(nameStatus{status: "D", path: "pages/a.md", mode: "000000"}, nil, false); err != nil {
		t.Errorf("a deleted page refused: %v", err)
	}
	if err := ch.fileErr(nameStatus{status: "D", path: settingsFile, mode: "000000"}, nil, false); err == nil {
		t.Error("deleting topictree.yaml passed")
	}
}

// TestMergeModes: in a merge, a path a parent already has with the same mode
// and content passes, whatever its mode (it reached the remote by a route
// without a gate, and refusing the merge would strand the store folder); a mode change
// hidden in a merge is refused, and so is a file in neither parent whose name
// git would read as pathspec magic. The commits are built with git's plumbing,
// so the test does not depend on the file system's executable bit.
func TestMergeModes(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := chdirTemp(t)
	run := func(stdin string, env []string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Env = append(append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid", "GIT_CONFIG_NOSYSTEM=1", "HOME="+dir), env...)
		cmd.Stdin = strings.NewReader(stdin)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("", nil, "init", "-q", "-b", "dev")
	blob := func(c string) string { return run(c, nil, "hash-object", "-w", "--stdin") }
	idx := []string{"GIT_INDEX_FILE=" + filepath.Join(dir, "idx")}
	tree := func(entries ...[3]string) string { // mode, path, object
		_ = os.Remove(filepath.Join(dir, "idx"))
		for _, e := range entries {
			run("", idx, "update-index", "--add", "--cacheinfo", e[0]+","+e[2]+","+e[1])
		}
		return run("", idx, "write-tree")
	}
	commit := func(tr string, parents ...string) string {
		args := []string{"commit-tree", tr, "-m", "c"}
		for _, p := range parents {
			args = append(args, "-p", p)
		}
		return run("", nil, args...)
	}
	// The files stand on TopicTree's own paths: on any other path a file's mode
	// is the store's own matter.
	lan, helper, notes := blob("# LAN\n"), blob("# A helper\n"), blob("# Notes\n")
	tok := blob("secret ghp_ABCDEFGHIJKLMNOPQRSTUV0123\n")
	base := commit(tree([3]string{"100644", "pages/lan.md", lan}))
	remote := commit(tree([3]string{"100644", "pages/lan.md", lan}, [3]string{"100755", "pages/helper.md", helper}), base)
	local := commit(tree([3]string{"100644", "pages/lan.md", lan}, [3]string{"100644", "pages/notes.md", notes}), base)
	both := [][3]string{{"100755", "pages/helper.md", helper}, {"100644", "pages/notes.md", notes}}
	if err := commitCheck(commit(tree(append(both, [3]string{"100644", "pages/lan.md", lan})...), local, remote), true); err != nil {
		t.Errorf("a merge bringing an executable file unchanged from a parent was refused: %v", err)
	}
	if err := commitCheck(commit(tree(append(both, [3]string{"100755", "pages/lan.md", lan})...), local, remote), true); err == nil || !strings.Contains(err.Error(), "pages/lan.md") {
		t.Errorf("a mode change hidden in a merge passed: %v", err)
	}
	t.Setenv("GIT_ICASE_PATHSPECS", "1") // would make git read every path as a pathspec that fails
	for _, name := range []string{"pages/:x.md", "pages/:!y.md", "pages/:(glob)z.md"} {
		if runtime.GOOS == "windows" {
			// NTFS forbids ':' in a name, and git refuses such a path there
			t.Log("skipped on Windows: POSIX-only, a file name holding a colon")
			continue
		}
		m := commit(tree(append(both, [3]string{"100644", "pages/lan.md", lan}, [3]string{"100755", name, tok})...), local, remote)
		if err := commitCheck(m, true); err == nil {
			t.Errorf("a merge adding %s (executable, a token inside, in neither parent) passed", name)
		}
	}
	// On a path that is not TopicTree's, the same file is the store's own.
	own := commit(tree(append(both, [3]string{"100644", "pages/lan.md", lan}, [3]string{"100755", "tools/run.sh", helper})...), local, remote)
	if err := commitCheck(own, true); err != nil {
		t.Errorf("a merge adding an executable outside TopicTree's paths was refused: %v", err)
	}
}

// TestWtGitDirsRelative: a worktree record that holds a relative path (git's
// worktree.useRelativePaths) is read relative to the record's own folder.
func TestWtGitDirsRelative(t *testing.T) {
	dir := t.TempDir()
	gd := filepath.Join(dir, "W", ".git")
	for name, rec := range map[string]string{"x": "../../../../W.worktrees/x/.git", "y": filepath.ToSlash(filepath.Join(dir, "W.worktrees", "y", ".git"))} {
		if err := os.MkdirAll(filepath.Join(gd, "worktrees", name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(gd, "worktrees", name, "gitdir"), []byte(rec+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := &State{gitDir: gd}
	m, err := s.wtGitDirs(false)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"x", "y"} {
		if got := m[filepath.Join(dir, "W.worktrees", name)]; got != filepath.Join(gd, "worktrees", name) {
			t.Errorf("worktree %s: record %q, want %q (map %v)", name, got, filepath.Join(gd, "worktrees", name), m)
		}
	}
}

// TestPlainFile: topictree reads and writes pages only as plain files, never
// through a symbolic link, the link's own folder included.
func TestPlainFile(t *testing.T) {
	dir := chdirTemp(t)
	_ = os.MkdirAll(filepath.Join(dir, "pages"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "README.md"), []byte("# R\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "pages", "a.md"), []byte("# A\n"), 0o644)
	if err := os.Symlink("../README.md", filepath.Join(dir, "pages", "b.md")); err != nil {
		t.Skip("no symbolic links here")
	}
	_ = os.Symlink("pages", filepath.Join(dir, "linked"))
	_ = os.Mkdir(filepath.Join(dir, "pages", "c.md"), 0o755)
	for p, bad := range map[string]bool{"pages/a.md": false, "pages/none.md": false, "nowhere/none.md": false,
		"pages/b.md": true, "linked/a.md": true, "pages/c.md": true, "README.md/x.md": true} {
		if err := plainFile(p); (err != nil) != bad {
			t.Errorf("plainFile(%q) = %v, want refused %v", p, err, bad)
		}
	}
}

func TestCommitArgsMessages(t *testing.T) {
	for _, c := range []struct {
		args []string
		want []string
	}{
		{[]string{"-m", "a"}, []string{"a"}},
		{[]string{"-m", "a", "-m", "b"}, []string{"a", "b"}},
		{[]string{"-m", "a", "--message=b", "--message", "c", "--", "lists/area.md"}, []string{"a", "b", "c"}},
		{nil, nil},
	} {
		msgs, _ := commitArgs(c.args)
		if strings.Join(msgs, "|") != strings.Join(c.want, "|") || len(msgs) != len(c.want) {
			t.Errorf("commitArgs(%q) gave %q, want %q", c.args, msgs, c.want)
		}
	}
	_, paths := commitArgs([]string{"-m", "a", "--", "lists/area.md"})
	if len(paths) != 1 || paths[0] != "lists/area.md" {
		t.Errorf("paths %q", paths)
	}
}

func TestSplitMessage(t *testing.T) {
	for _, c := range []struct{ msg, summary, body string }{
		{"Fix", "Fix", ""},
		{"Fix\n", "Fix", ""},
		{"Fix\n\nWhy.", "Fix", "Why."},
		{"Fix\n \nWhy.  \r\n\n\nCo-Authored-By: A <a@example.invalid>\n\n", "Fix", "Why.\n\n\nCo-Authored-By: A <a@example.invalid>"},
		{"Fix\n\n  Indented stays.", "Fix", "  Indented stays."},
		{strings.Join([]string{"Fix", "Why.", "Co-Authored-By: A <a@example.invalid>"}, "\n\n"), "Fix", "Why.\n\nCo-Authored-By: A <a@example.invalid>"},
	} {
		summary, body, ok := splitMessage(c.msg)
		if !ok || summary != c.summary || body != c.body {
			t.Errorf("splitMessage(%q) = %q, %q, %v; want %q, %q", c.msg, summary, body, ok, c.summary, c.body)
		}
	}
	if _, _, ok := splitMessage("Fix\nWhy."); ok {
		t.Error("a second line that is not blank was taken")
	}
}

func TestWorktreeMessage(t *testing.T) {
	long := strings.Repeat("x", 80)
	for _, c := range []struct{ title, body, session, want string }{
		{"Fix", "", "", "Fix\n"},
		{"Fix", "", "abcd1234", "Fix\n\nSession: abcd1234\n"},
		{"Fix", "Why.", "", "Fix\n\nWhy.\n"},
		{"Fix", "Why.", "abcd1234", "Fix\n\nWhy.\n\nSession: abcd1234\n"},
		{"Fix", "Why.\n\nCo-Authored-By: A <a@example.invalid>", "abcd1234",
			"Fix\n\nWhy.\n\nCo-Authored-By: A <a@example.invalid>\nSession: abcd1234\n"},
		{"Fix", "Co-Authored-By: A <a@example.invalid>\n  continued\nRefs: 12", "abcd1234",
			"Fix\n\nCo-Authored-By: A <a@example.invalid>\n  continued\nRefs: 12\nSession: abcd1234\n"},
		{"Fix", "Note: this is prose\nthat goes on.", "abcd1234", "Fix\n\nNote: this is prose\nthat goes on.\n\nSession: abcd1234\n"},
		{long, "", "", cutTitle(long) + "\n"},
	} {
		if got := worktreeMessage(c.title, c.body, c.session); got != c.want {
			t.Errorf("worktreeMessage(%q, %q, %q) = %q, want %q", c.title, c.body, c.session, got, c.want)
		}
	}
}

func TestMessageTrouble(t *testing.T) {
	s := defaultSettings()
	if why := messageTrouble("Fix\n\nWhy.\n\nCo-Authored-By: Claude <noreply@anthropic.com>\n", s); why != "" {
		t.Errorf("the product's trailer refused: %s", why)
	}
	if why := messageTrouble("Fix\n\nWhy.\n\nCo-Authored-By: password: hunter2x9Kq <noreply@anthropic.com>\n", s); !strings.Contains(why, "line 5") || !strings.Contains(why, "labelled secret") {
		t.Errorf("a password in the product's trailer gave %q", why)
	}
	if why := messageTrouble("Fix\n\nA\n=======\nB\n", s); !strings.Contains(why, "line 4") || !strings.Contains(why, "conflict marker") {
		t.Errorf("a conflict marker gave %q", why)
	}
	if why := messageTrouble("Fix\n\nkey: AKIAIOSFODNN7EXAMPLE\n", s); !strings.Contains(why, "line 3") {
		t.Errorf("a key gave %q", why)
	}
}

func TestOwnLineTrouble(t *testing.T) {
	for msg, want := range map[string]string{
		"Fix\n\nWhy.\n\nCo-Authored-By: A <a@example.invalid>": "",
		"Topic: printer":                    "line 1 of the commit message starts with 'Topic:', one of TopicTree's own message lines; reword it.",
		"Fix\n\nWhy.\n\nSession: abcd1234":  "line 5 of the commit message starts with 'Session:', one of TopicTree's own message lines; reword it.",
		"Fix\n\nWritten-by: topictree":      "line 3 of the commit message starts with 'Written-by:', one of TopicTree's own message lines; reword it.",
		"Fix\n\ntopic: lower case is prose": "",
		"Fix\n\n Op: indented":              "",
	} {
		if got := ownLineTrouble(msg); got != want {
			t.Errorf("ownLineTrouble(%q) = %q, want %q", msg, got, want)
		}
	}
}

// commitCheck checks one commit's message and what it brings in, as an
// object: before the store folder's push (push), or as part of a worktree's branch.
// Whose it is is told by owners alone, since a commit carries no shell.
// The user's commit is refused for a leak and a deleted topictree.yaml only;
// an agent's also for a rule it breaks, a refused route, a protected section,
// on the configured branch a pr route, and before the store folder's push a format
// problem it introduces. A repair and a restore pass on their measurable
// conditions. For a merge, only what comes from none of its parents is checked.
func commitCheck(c string, push bool) error { return commitCheckIn(c, push, false) }
