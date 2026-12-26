package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestSyncOutcomeLine(t *testing.T) {
	cases := []struct {
		took, pushed, reapplied int
		what, want              string
	}{
		{0, 0, 0, "", "sync: nothing to push"},
		{2, 0, 0, "", "sync: nothing to push; took in 2 commits"},
		{0, 2, 0, "", "sync: pushed 2"},
		{1, 2, 0, "", "sync: pushed 2; took in 1 commit"},
		{1, 1, 1, "", "sync: re-applied 1, pushed 1; took in 1 commit"},
		{0, 0, 0, "the pull-request branch X", "sync: pushed the pull-request branch X"},
		{1, 0, 0, "the pull-request branch X", "sync: pushed the pull-request branch X; took in 1 commit"},
		{0, 2, 0, "the pull-request branch X", "sync: pushed 2, and the pull-request branch X"},
		{3, 2, 1, "the pull-request branch X", "sync: re-applied 1, pushed 2, and the pull-request branch X; took in 3 commits"},
	}
	for _, c := range cases {
		if got := syncOutcomeLine(c.took, c.pushed, c.reapplied, c.what); got != c.want {
			t.Errorf("syncOutcomeLine(%d,%d,%d,%q) = %q, want %q", c.took, c.pushed, c.reapplied, c.what, got, c.want)
		}
	}
}

// tookCount counts up to the value a push went onto, not past it: the
// commits the push added are the store folder's own.
func TestTookCount(t *testing.T) {
	storeIn(t, nil)
	var c []string
	for _, a := range [][]string{{"init", "-q"}} {
		if _, err := git(a...); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 4; i++ {
		if _, err := git("-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "c"); err != nil {
			t.Fatal(err)
		}
		h, err := git("rev-parse", "HEAD")
		if err != nil {
			t.Fatal(err)
		}
		c = append(c, h)
	}
	for _, k := range []struct {
		before, upto string
		want         int
	}{
		{"", c[3], 0},
		{c[0], c[0], 0},
		{c[0], c[2], 2},
		{c[0], c[3], 3},
		{c[0], "no-such-ref", 0},
	} {
		if got := tookCount(k.before, k.upto); got != k.want {
			t.Errorf("tookCount(%.7s, %.7s) = %d, want %d", k.before, k.upto, got, k.want)
		}
	}
}

// The sync command's own line says how many commits it took in: a remote
// that gained two commits since the store folder last looked.
func TestSyncCommandSaysTookIn(t *testing.T) {
	m := newUsageMachine(t)
	dir := m.store("work", nil)
	bare := filepath.Join(m.root, "remotes", "work.git")
	other := filepath.Join(m.root, "other")
	m.git("clone", "-q", "-b", "dev", bare, other)
	for _, n := range []string{"one", "two"} {
		putUsageFile(t, filepath.Join(other, "topics", n+".md"), "# "+n+"\n")
		m.git("-C", other, "add", "-A")
		m.git("-C", other, "-c", "user.name=other", "-c", "user.email=other@example.invalid", "commit", "-q", "-m", n)
	}
	m.git("-C", other, "push", "-q", "origin", "dev")
	out, errOut, code := m.run("", nil, "sync", "--store", "work")
	if code != 0 {
		t.Fatalf("sync exit %d:\n%s%s", code, out, errOut)
	}
	first, _, _ := strings.Cut(out, "\n")
	if want := "sync: nothing to push; took in 2 commits"; first != want {
		t.Errorf("first line of sync %q, want %q\nstore %s\n%s%s", first, want, dir, out, errOut)
	}
}
