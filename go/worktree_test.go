package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorktreeList(t *testing.T) {
	m := newUsageMachine(t)
	dir := m.store("work", nil)
	list := func(want string) {
		t.Helper()
		got, errOut, code := m.run("", []string{"TT_STORE_DIR=" + dir}, "worktree", "list")
		if code != 0 || errOut != "" || got != want {
			t.Errorf("worktree list exit %d, stderr %q:\n%q\nwant:\n%q", code, errOut, got, want)
		}
	}
	list("No worktrees (topictree worktree add <name> makes one).\n")
	edit := filepath.Join(dir+".worktrees", "中文")
	detached := filepath.Join(dir+".worktrees", "desk")
	m.git("-C", dir, "worktree", "add", "-q", "-b", "nas/edit", edit)
	m.git("-C", dir, "worktree", "add", "-q", "--detach", detached)
	putUsageFile(t, filepath.Join(edit, "uncommitted.txt"), "An edit.\n")
	list("Worktrees (2)\n" +
		fmt.Sprintf("desk  %-60s  %-8s  %s\n", "[detached]", "", detached) +
		"中文  [uncommitted changes, 0 commit(s) ahead, merged, not pushed]  nas/edit  " + edit + "\n")
}

func TestWorktreeRowsLayout(t *testing.T) {
	path := "/" + strings.Repeat("x", 100)
	rows := []worktreeRow{{"中文", "merged", "nas/edit", path}, {"desk", "", "main", "/short  "}}
	const heading = "Worktrees (2)"
	const first = "中文  [merged]  nas/edit  "
	const second = "desk            main      /short  "
	check := func(t *testing.T, l layout, want string) {
		t.Helper()
		out, _ := captureStd(t)
		oldStreams := streams
		t.Cleanup(func() { streams = oldStreams })
		streams = []stream{{w: out, l: l}}
		printWorktreeRows(rows)
		if got := out.String(); got != want {
			t.Errorf("worktree rows:\n%q\nwant:\n%q", got, want)
		}
	}
	t.Run("plain", func(t *testing.T) {
		check(t, layout{}, heading+"\n"+first+path+"\n"+second+"\n")
	})
	for _, width := range []int{40, 80} {
		for _, bold := range []bool{false, true} {
			t.Run(fmt.Sprintf("width_%d/bold_%t", width, bold), func(t *testing.T) {
				title := heading
				if bold {
					title = "\x1b[1m" + heading + "\x1b[0m"
				}
				// The prefix through the slash takes 27 cells, including four for 中文.
				cutPath := "/" + strings.Repeat("x", width-1-3-27) + "..."
				check(t, layout{on: true, width: width, bold: bold}, title+"\n"+first+cutPath+"\n"+second+"\n")
			})
		}
	}
}
