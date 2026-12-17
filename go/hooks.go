package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"topictree/internal/atomicfile"
)

// TopicTree's hook line.
// topictree init writes TopicTree's pre-commit and pre-push files into the
// folder git runs the store folder's hooks from, when that folder holds no hook of the
// store's own; otherwise it prints the lines to add through the store's own
// hook source. Nothing rewrites a file once it is there, topictree check
// reports a missing line, and core.hooksPath is never set or changed. The
// copy's worktrees share its hooks through the git folder they have in common.

var hookEvents = []string{"pre-commit", "pre-push"}

// hookLine is TopicTree's line for a hook event. It runs the store folder's own
// binary, found through the git folder the store folder and its worktrees share (an
// older git without --path-format falls back to the git folder), and fails
// the hook when the check refuses, so it can stand in a store's own hook file,
// whose other lines keep running. In a clone without TopicTree's binary (a
// store's own hook source can carry the line into the user's own clone) it
// does nothing: such a clone runs only its own hooks, and its commits are
// checked when they arrive. The pre-push line keeps the hook's
// standard input in the git folder and hands it on, so the store's own lines
// after it read the same refs.
func hookLine(event string) string {
	bin := `"$topictree_git/topictree/` + binaryName() + `"`
	run := bin + ` hook pre-commit`
	if event == "pre-push" {
		in := `"$topictree_git/topictree/pre-push-input"`
		run = `{ cat >` + in + ` && ` + bin + ` hook pre-push "$@" <` + in + ` && exec <` + in + `; }`
	}
	return `topictree_git=$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null) && [ -d "$topictree_git/topictree" ] || topictree_git=$(git rev-parse --absolute-git-dir); [ ! -e ` +
		bin + ` ] || ` + run + ` || exit 1`
}

const hookMark = "# TopicTree's hook line, written by topictree init. TopicTree does not rewrite this file; topictree check reports the line when it is missing."

// oldShimHead starts the hook shims that earlier versions rewrote on every
// call; the shims said so themselves.
const oldShimHead = "#!/bin/sh\n# written by topictree on every call; edits are overwritten\n"

// hookFile is the whole hook file TopicTree writes for an event.
func hookFile(event string) string { return "#!/bin/sh\n" + hookMark + "\n" + hookLine(event) + "\n" }

// replaceable: may init write TopicTree's file over this one? Only over an
// earlier version's shim, which said edits are overwritten, or over its own
// file as it wrote it; a file of TopicTree's that someone has added to is
// left as it is (hook files are not rewritten).
func replaceable(text, event string) bool {
	return text == hookFile(event) || strings.HasPrefix(text, oldShimHead)
}

// hasHookLine: does a hook file hold TopicTree's line for the event?
func hasHookLine(text, event string) bool {
	for _, l := range strings.Split(text, "\n") {
		if strings.TrimSpace(strings.TrimRight(l, "\r")) == hookLine(event) {
			return true
		}
	}
	return false
}

// hookDir is the folder git runs the store folder's hooks from, found the way git
// finds it (core.hooksPath followed where it is set).
func hookDir() (string, error) {
	p, err := git("rev-parse", "--path-format=absolute", "--git-path", "hooks")
	if err != nil {
		return "", err
	}
	if p == "" || strings.HasPrefix(p, "--") {
		return "", fmt.Errorf("this git cannot say where the hooks are")
	}
	return filepath.Clean(filepath.FromSlash(p)), nil
}

// realPath is a path with its symbolic links resolved, where it can be.
func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return filepath.Clean(r)
	}
	return filepath.Clean(p)
}

// hookPlace says why TopicTree may not write its hook files in dir: the
// folder lies in the working tree, where git may track it, or a
// core.hooksPath set outside the repository names it, a folder every
// repository on the machine uses; "" when it may. outside tells the second
// case apart. own lists the store's own hook files there: anything but git's
// *.sample files and TopicTree's files that init may replace.
func (s *State) hookPlace(dir string) (why string, outside bool, own []string) {
	d, gd, top := realPath(dir), realPath(s.gitDir), realPath(s.copy)
	if (d == top || within(d, top)) && d != gd && !within(d, gd) {
		return fmt.Sprintf("the hook folder %s lies inside the working tree, where git may track it. Add these lines through the store's own hook source:", dir), false, nil
	}
	if out, err := git("config", "--show-origin", "--get", "core.hooksPath"); err == nil && out != "" {
		origin, _, _ := strings.Cut(out, "\t")
		f := strings.TrimPrefix(origin, "file:")
		if !filepath.IsAbs(f) {
			f = filepath.Join(s.copy, f)
		}
		if f = realPath(f); f != filepath.Join(gd, "config") && f != filepath.Join(gd, "config.worktree") {
			return fmt.Sprintf("the hook folder %s is named by core.hooksPath in %s, which serves every repository on this machine. Add these lines through the store's own hook source:", dir, origin), true, nil
		}
	}
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		n := e.Name()
		if strings.HasSuffix(n, ".sample") {
			continue
		}
		if contains(hookEvents, n) {
			if b, err := os.ReadFile(filepath.Join(dir, n)); err == nil && replaceable(string(b), n) {
				continue
			}
		}
		own = append(own, n)
	}
	sort.Strings(own)
	return "", false, own
}

// hookLinesNote is what init prints with the lines to add by hand.
const hookLinesNote = "The pre-push line reads the hook's standard input and hands it on: put it before the store's own lines that read it."

// installHooks writes TopicTree's hook files where git runs the store folder's hooks,
// or says why it writes nothing and prints the lines to add (topictree init).
// An earlier version's shim is replaced; a file of the store's own, or one of
// TopicTree's that someone has added to, is never touched.
func (s *State) installHooks() {
	dir, err := hookDir()
	if err != nil {
		say("note: TopicTree's hook line was not added: git does not say where this store folder's hooks are (%v).", err)
		return
	}
	why, _, own := s.hookPlace(dir)
	if why == "" && len(own) > 0 {
		why = fmt.Sprintf("the hook folder %s holds the store's own hooks (%s). Add these lines through the store's own hook source, after the user's review:", dir, strings.Join(own, ", "))
	}
	if why != "" {
		var missing []string
		for _, e := range hookEvents {
			if b, err := os.ReadFile(filepath.Join(dir, e)); err != nil || !hasHookLine(string(b), e) {
				missing = append(missing, e)
			}
		}
		if len(missing) == 0 {
			say("TopicTree's hook line is in place in %s (pre-commit and pre-push).", dir)
			return
		}
		say("note: TopicTree's hook line was not added: %s", why)
		for _, e := range missing {
			say("  %s: %s", e, hookLine(e))
		}
		say("%s", hookLinesNote)
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		die("cannot make the hook folder %s: %v", dir, err)
	}
	for _, e := range hookEvents {
		p := filepath.Join(dir, e)
		if b, err := os.ReadFile(p); err == nil && string(b) == hookFile(e) {
			continue
		}
		if err := atomicfile.Write(p, []byte(hookFile(e)), 0o755); err != nil {
			die("cannot write the %s hook: %v", e, err)
		}
	}
	say("TopicTree's hook line is in place in %s (pre-commit and pre-push).", dir)
}

// hookProblems is what check reports of TopicTree's hook line in the store folder: a
// missing line, with the exact line to add, and a hook file git does
// not run. check never writes the line back.
func (s *State) hookProblems() []Problem {
	if s.gitDir == "" {
		return nil
	}
	dir, err := hookDir()
	if err != nil {
		return nil
	}
	where := "through the store's own hook source where the store has one"
	if _, outside, _ := s.hookPlace(dir); outside {
		where = "through the store's own hook source, not to that folder: core.hooksPath set outside this repository names it, and every repository on this machine uses it"
	}
	var ps []Problem
	for _, e := range hookEvents {
		p := filepath.Join(dir, e)
		shown := p
		if rel, err := filepath.Rel(s.copy, p); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			shown = filepath.ToSlash(rel)
		}
		b, err := os.ReadFile(p)
		if err != nil || !hasHookLine(string(b), e) {
			fix := "add this line, " + where + ": " + hookLine(e)
			if e == "pre-push" {
				fix += " (" + strings.TrimSuffix(strings.ToLower(hookLinesNote[:1])+hookLinesNote[1:], ".") + ")"
			}
			ps = append(ps, Problem{Path: shown, Line: 1, Code: "hook-line",
				Msg: fmt.Sprintf("TopicTree's hook line is missing, so git runs no TopicTree check on %s in this store folder.", e),
				Fix: fix})
			continue
		}
		if fi, err := os.Stat(p); err == nil && runtime.GOOS != "windows" && fi.Mode()&0o111 == 0 {
			ps = append(ps, Problem{Path: shown, Line: 1, Code: "hook-line",
				Msg: "the hook file is not executable, so git does not run it.",
				Fix: "make it executable: chmod +x " + p})
		}
	}
	return ps
}
