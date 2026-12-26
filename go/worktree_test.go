package main

import (
	"fmt"
	"os"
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

// A person whose git hides untracked files (status.showUntrackedFiles no) still
// sees a worktree's new file as uncommitted work: worktree list says so, worktree
// remove stops and leaves the file, and topictree git status shows it.
func TestWorktreeSeesUntrackedFilesWhenGitHidesThem(t *testing.T) {
	m, dir := pageMachine(t)
	addWorktree(t, m, "w2")
	file := filepath.Join(dir+".worktrees", "w2", "pages", "only.md")
	putUsageFile(t, file, "# Only here\n")
	out, errOut, code := m.run("", nil, "worktree", "list")
	if code != 0 || !strings.Contains(out, "uncommitted changes") {
		t.Errorf("worktree list gave %d:\n%s%s", code, out, errOut)
	}
	out, errOut, code = m.run("", nil, "git", "-w", "w2", "status", "--short")
	if code != 0 || !strings.Contains(out, "?? pages/") {
		t.Errorf("topictree git status gave %d:\n%s%s", code, out, errOut)
	}
	out, errOut, code = m.run("", nil, "worktree", "remove", "w2")
	if code != 1 || !strings.Contains(errOut, "has uncommitted changes") {
		t.Errorf("worktree remove gave %d:\n%s%s", code, out, errOut)
	}
	if b, err := os.ReadFile(file); err != nil || string(b) != "# Only here\n" {
		t.Errorf("the file is %q, %v", b, err)
	}
}

// A worktree folder git cannot read is not listed as unchanged: its state is
// told as unknown, with git's reason.
func TestWorktreeListSaysUnknownForAnUnreadableFolder(t *testing.T) {
	skipNoModes(t)
	m, dir := deinitMachine(t)
	addWorktree(t, m, "w2")
	modeZero(t, filepath.Join(dir+".worktrees", "w2"))
	out, errOut, code := m.run("", nil, "worktree", "list")
	if code != 0 || !strings.Contains(out, "uncommitted changes: unknown (") {
		t.Errorf("worktree list gave %d:\n%s%s", code, out, errOut)
	}
}

// A folder git cannot read below the top of a worktree is told as unknown too:
// git then warns on its standard error and still exits 0.
func TestWorktreeListSaysUnknownForAFolderUnreadableBelowTheTop(t *testing.T) {
	skipNoModes(t)
	m, dir := deinitMachine(t)
	addWorktree(t, m, "w2")
	sub := filepath.Join(dir+".worktrees", "w2", "sub")
	putUsageFile(t, filepath.Join(sub, "f.txt"), "x\n")
	modeZero(t, sub)
	out, errOut, code := m.run("", nil, "worktree", "list")
	if code != 0 || !strings.Contains(out, "uncommitted changes: unknown (") {
		t.Errorf("worktree list gave %d:\n%s%s", code, out, errOut)
	}
}
