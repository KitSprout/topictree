package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"topictree/internal/gitrun"
)

// Only an address whose part before @ is exactly noreply or no-reply,
// in any letter case, passes; any other address on the line still counts.
func TestNoReply(t *testing.T) {
	for line, want := range map[string]string{
		"Alerts come from noreply@example.com":         "",
		"Mail from No-Reply@example.org is filtered":   "",
		"Co-authored-by: A Bot <NOREPLY@example.com>":  "",
		"noreply@example.com and someone@example.com":  "e-mail address",
		"someone@example.com and no-reply@example.com": "e-mail address",
		"noreply.team@example.com":                     "e-mail address",
		"donotreply@example.com":                       "e-mail address",
		"12345+someone@users.noreply.github.com":       "e-mail address",
		"no-reply@example.com, call 0912-345-678 (手機)": "mobile number",
	} {
		if got := lineKind(line, nil); got != want {
			t.Errorf("%q: got %q, want %q", line, got, want)
		}
	}
}

// The hook line can stand in a store's own hook file, and TopicTree knows the
// files it wrote, its earlier shims included, from the store's own.
func TestHookLine(t *testing.T) {
	for _, e := range hookEvents {
		own := hookFile(e)
		if !replaceable(own, e) || !hasHookLine(own, e) {
			t.Errorf("%s: TopicTree's own file is not recognized", e)
		}
		if replaceable(own+"echo a line the user added\n", e) {
			t.Errorf("%s: a file of TopicTree's that someone added to would be rewritten", e)
		}
		store := "#!/bin/sh\nset -e\n./scripts/scan\n  " + hookLine(e) + "\necho done\n"
		if replaceable(store, e) || !hasHookLine(store, e) {
			t.Errorf("%s: the line in a store's own file is not found, or the file is taken for TopicTree's", e)
		}
		if hasHookLine("#!/bin/sh\n# "+hookLine(e)+"\n", e) {
			t.Errorf("%s: a commented-out line counts", e)
		}
		if !strings.Contains(hookLine(e), `[ ! -e "$topictree_git/topictree/`+binaryName()+`" ] || `) {
			t.Errorf("%s: the line does not step aside in a clone without TopicTree's binary", e)
		}
	}
	if hasHookLine(hookFile("pre-push"), "pre-commit") {
		t.Error("the pre-push line counts for pre-commit")
	}
	if !replaceable("#!/bin/sh\n# written by topictree on every call; edits are overwritten\nexec x\n", "pre-commit") {
		t.Error("an earlier version's shim is not recognized as TopicTree's")
	}
	if !strings.Contains(hookLine("pre-push"), `hook pre-push "$@" <`) || !strings.Contains(hookLine("pre-push"), `exec <`) ||
		!strings.HasSuffix(hookLine("pre-push"), " || exit 1") || !strings.HasSuffix(hookLine("pre-commit"), "hook pre-commit || exit 1") {
		t.Error("the hook line does not pass the hook's arguments and input on, or does not fail the hook")
	}
}

// A sync value that is not merge or rebase is a settings problem that makes
// topictree sync run in its safe form; a key with nothing after
// it counts as not written.
func TestSyncValue(t *testing.T) {
	for text, want := range map[string][2]string{
		"sync: rebase\n":  {"rebase", "ok"},
		"sync: merge\n":   {"merge", "ok"},
		"sync: ff-only\n": {"merge", "bad"},
		"sync:\n":         {"merge", "ok"},
	} {
		var s *Settings
		withSource(mem(map[string]string{settingsFile: head3 + text}), func() { s = loadSettings() })
		bad := "ok"
		if s.SyncBad {
			bad = "bad"
		}
		if s.Sync != want[0] || bad != want[1] {
			t.Errorf("%q: sync %s, %s; want %s, %s", text, s.Sync, bad, want[0], want[1])
		}
	}
}

// trailers: false leaves out every line TopicTree adds at the end.
func TestNoTrailers(t *testing.T) {
	s := &Settings{Trailers: "false"}
	if got := plainMessage("init nas: topictree.yaml", "init", nil, s); got != "init nas: topictree.yaml\n" {
		t.Errorf("plain message: %q", got)
	}
	if got := plainMessage("init nas: topictree.yaml", "init", nil, &Settings{}); !strings.Contains(got, "Op: init\n") || !strings.Contains(got, trailer) {
		t.Errorf("plain message with trailers: %q", got)
	}
}

// identity: the store's author, else TopicTree <host>; each part on its own.
func TestIdentity(t *testing.T) {
	for _, v := range agentVars {
		t.Setenv(v, "") // no Claude Code session: a config folder's name plays no part
	}
	prev := st.host
	st.host = "nas"
	defer func() { st.host = prev }()
	for _, c := range []struct {
		s           *Settings
		name, email string
	}{
		{nil, "TopicTree nas", "nas@topictree.invalid"},
		{&Settings{AuthorName: "Home Agent"}, "Home Agent", "nas@topictree.invalid"},
		{&Settings{AuthorMail: "agent@example.com"}, "TopicTree nas", "agent@example.com"},
	} {
		if n, e := identity(c.s); n != c.name || e != c.email {
			t.Errorf("got %s <%s>, want %s <%s>", n, e, c.name, c.email)
		}
	}
	env := strings.Join(committerEnv(nil), " ")
	if strings.Contains(env, "GIT_AUTHOR") || !strings.Contains(env, "GIT_COMMITTER_NAME=TopicTree nas") {
		t.Errorf("a re-applied commit's environment touches its author: %s", env)
	}
}

// The combination is made off the working tree: a merge or a re-apply in
// objects only, a conflict named with nothing made; the branch moves only by
// a guarded update, and an uncommitted change in a file the combination
// changes stops it with nothing changed.
func TestCombineOffTheWorkingTree(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	if !gitrun.AtLeast(2, 38) {
		t.Skip("git older than 2.38")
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
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=hand", "GIT_AUTHOR_EMAIL=hand@example.invalid", "GIT_COMMITTER_NAME=hand", "GIT_COMMITTER_EMAIL=hand@example.invalid",
			"GIT_AUTHOR_DATE=1700000000 +0800", "GIT_COMMITTER_DATE=1700000000 +0800")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(p, c string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run("init", "-q", "-b", "dev")
	gd := run("rev-parse", "--absolute-git-dir")
	st.gitDir = gd
	if err := os.MkdirAll(filepath.Join(gd, "topictree"), 0o755); err != nil {
		t.Fatal(err)
	}
	write("a.md", "a\n")
	write("b.md", "b\n")
	run("add", "-A")
	run("commit", "-q", "-m", "base")
	base := run("rev-parse", "HEAD")
	write("a.md", "a, remote\n")
	run("commit", "-q", "-am", "remote")
	remote := run("rev-parse", "HEAD")
	run("reset", "-q", "--hard", base)
	write("c.md", "c\n")
	run("add", "c.md")
	run("commit", "-q", "-m", "mine")
	mine := run("rev-parse", "HEAD")

	m, conflict, err := st.mergeCommit(mine, remote, defaultSettings())
	if err != nil || len(conflict) > 0 || run("rev-parse", "HEAD") != mine {
		t.Fatalf("the merge moved HEAD or failed: %v %v", err, conflict)
	}
	if got := run("log", "-1", "--format=%an <%ae>|%cn|%P", m); got != "TopicTree nas <nas@topictree.invalid>|TopicTree nas|"+mine+" "+remote {
		t.Errorf("the merge commit: %s", got)
	}
	r, conflict, n, _, err := st.reapply(mine, remote, defaultSettings())
	if err != nil || len(conflict) > 0 || n != 1 {
		t.Fatalf("the re-apply: %v %v %d", err, conflict, n)
	}
	if got := run("log", "-1", "--format=%an|%ad|%cn|%P|%s", "--date=raw", r); got != "hand|1700000000 +0800|TopicTree nas|"+remote+"|mine" {
		t.Errorf("the re-applied commit: %s", got)
	}
	// An uncommitted change in a file the combination changes: nothing moves.
	write("a.md", "a, being edited\n")
	if st.putInPlace(mine, m) || run("rev-parse", "HEAD") != mine || !strings.HasPrefix(st.outcome, "stopped, uncommitted change in a.md") {
		t.Errorf("an uncommitted change in a.md did not stop the combination: %q", st.outcome)
	}
	if b, _ := os.ReadFile("a.md"); string(b) != "a, being edited\n" {
		t.Errorf("the uncommitted change was touched: %q", b)
	}
	// Beside it, the change goes in and only the changed files are touched.
	run("checkout", "-q", "--", "a.md")
	write("b.md", "b, being edited\n")
	if !st.putInPlace(mine, m) || run("rev-parse", "HEAD") != m {
		t.Fatalf("the combination beside an uncommitted change in b.md did not go in: %q", st.outcome)
	}
	if b, _ := os.ReadFile("a.md"); string(b) != "a, remote\n" {
		t.Errorf("a.md was not updated: %q", b)
	}
	if b, _ := os.ReadFile("b.md"); string(b) != "b, being edited\n" {
		t.Errorf("b.md was touched: %q", b)
	}
	// A branch that moved meanwhile is never moved over.
	run("checkout", "-q", "--", "b.md")
	if st.putInPlace(mine, r) || run("rev-parse", "HEAD") != m || st.outcome != "stopped, the store folder's branch moved meanwhile" {
		t.Errorf("the guard let a branch move from where it no longer is: %q", st.outcome)
	}
	// A conflict is named, and nothing is made.
	run("reset", "-q", "--hard", base)
	write("a.md", "a, here\n")
	run("commit", "-q", "-am", "here")
	here := run("rev-parse", "HEAD")
	if _, conflict, err := st.mergeCommit(here, remote, defaultSettings()); err != nil || len(conflict) != 1 || conflict[0] != "a.md" {
		t.Errorf("merge conflict: %v %v", conflict, err)
	}
	if _, conflict, _, _, err := st.reapply(here, remote, defaultSettings()); err != nil || len(conflict) != 1 || conflict[0] != "a.md" {
		t.Errorf("re-apply conflict: %v %v", conflict, err)
	}
	if run("rev-parse", "HEAD") != here || run("status", "--porcelain") != "" {
		t.Error("a conflict left something behind")
	}
}
