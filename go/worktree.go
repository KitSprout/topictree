package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"topictree/internal/atomicfile"
)

// Worktrees of the machine's folder: <folder>.worktrees/<name>, each on its
// own branch <host>/<name>, made from the configured branch as the remote has
// it. Files there are edited by hand and committed by the data README's
// convention; the branch goes to the remote and then into the configured
// branch through a pull request the user merges. The folder's own rules do
// not change: only topictree writes there.

type wtree struct {
	path   string // the worktree's top folder
	name   string // its folder name under <folder>.worktrees/, or its path
	branch string // its branch without refs/heads/; "" when detached
	linked bool   // false: the machine's folder itself
	gitdir string // its git folder, as the folder's own records name it
}

// wtArgs, while a command works in a linked worktree, go before every git
// command that does not name a folder with -C: the worktree's git folder and
// work tree given outright, so that the worktree's own .git file (which the
// printed rules let a session edit) is never followed; no fsmonitor program;
// the folder's hooks.
var wtArgs []string

// gitDirArgs are those arguments for a worktree.
func (w wtree) gitDirArgs() []string {
	return []string{"--git-dir=" + w.gitdir, "--work-tree=" + w.path, "-c", "core.fsmonitor=false",
		"-c", "core.hooksPath=" + filepath.ToSlash(filepath.Join(st.gitDir, "hooks"))}
}

var readWorktreeDir = os.ReadDir

// wtGitDirs maps each linked worktree's folder to its git folder, read from the
// folder's own records (<git folder>/worktrees/<id>/gitdir names <worktree>/.git;
// with git's worktree.useRelativePaths, git 2.48 and later, the path is
// relative to that record's own folder).
func (s *State) wtGitDirs(forStatus bool) (map[string]string, error) {
	m := map[string]string{}
	dir := filepath.Join(s.gitDir, "worktrees")
	ents, err := readWorktreeDir(dir)
	if err != nil {
		// Discard partial scans. For text status, only an absent path is quiet.
		if forStatus && len(ents) == 0 && os.IsNotExist(err) {
			if _, pathErr := os.Lstat(dir); os.IsNotExist(pathErr) {
				return m, nil
			}
		}
		return m, err
	}
	for _, e := range ents {
		gd := filepath.Join(dir, e.Name())
		b, err := os.ReadFile(filepath.Join(gd, "gitdir"))
		if err != nil {
			continue
		}
		p := filepath.FromSlash(strings.TrimSpace(string(b)))
		if filepath.Base(p) != ".git" {
			continue
		}
		if !filepath.IsAbs(p) {
			p = filepath.Join(gd, p)
		}
		m[filepath.Clean(filepath.Dir(p))] = gd
	}
	return m, nil
}

// gitdirFor finds a worktree's git folder in those records, by its path as
// written or with symbolic links resolved.
func gitdirFor(dirs map[string]string, path string) string {
	if gd, ok := dirs[filepath.Clean(path)]; ok {
		return gd
	}
	for p, gd := range dirs {
		if sameDir(p, path) {
			return gd
		}
	}
	return ""
}

// startDir is the folder the command was started in (setup moves to the store folder).
var startDir string

func (s *State) worktreesDir() string { return s.copy + ".worktrees" }

// wtNameOK: a worktree's name is a slug, at most 40 characters, not a name the
// configured branches use.
func wtNameOK(name string) bool {
	return slugOK(name) && len(name) <= 40 && name != "main" && name != "dev"
}

// gitVersionOK tells whether git is 2.31 or later (git rev-parse
// --path-format, which the hook shims use from a worktree).
func gitVersionOK() bool {
	out, err := git("version")
	if err != nil {
		return false
	}
	f := strings.Fields(out)
	if len(f) < 3 {
		return false
	}
	p := strings.Split(f[2], ".")
	if len(p) < 2 {
		return false
	}
	maj, min := 0, 0
	fmt.Sscanf(p[0], "%d", &maj)
	fmt.Sscanf(p[1], "%d", &min)
	return maj > 2 || (maj == 2 && min >= 31)
}

// worktrees lists the store folder's linked worktrees from git worktree list.
func (s *State) worktrees() []wtree {
	list, _ := s.readWorktrees(false)
	return list
}

func (s *State) readWorktrees(forStatus bool) ([]wtree, error) {
	out, err := git("worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	var list []wtree
	var cur *wtree
	dirs, dirsErr := s.wtGitDirs(forStatus)
	flush := func() {
		// a batch's scratch worktree is the batch's own, never listed
		if cur != nil && filepath.Clean(cur.path) != filepath.Clean(s.copy) && !within(cur.path, s.batchDir()) {
			cur.linked = true
			cur.name = s.wtName(cur.path)
			cur.gitdir = gitdirFor(dirs, cur.path)
			list = append(list, *cur)
		}
		cur = nil
	}
	for _, l := range strings.Split(out, "\n") {
		k, v, _ := strings.Cut(l, " ")
		switch k {
		case "worktree":
			flush()
			cur = &wtree{path: filepath.FromSlash(v)}
		case "branch":
			if cur != nil {
				cur.branch = strings.TrimPrefix(v, "refs/heads/")
			}
		}
	}
	flush()
	return list, dirsErr
}

func (s *State) wtName(path string) string {
	if rel, err := filepath.Rel(s.worktreesDir(), path); err == nil && !strings.Contains(filepath.ToSlash(rel), "/") && rel != ".." && rel != "." {
		return rel
	}
	return path
}

// resolveWorktree finds the worktree a command acts on: the one named (a name
// under <folder>.worktrees/, or a path), else the linked worktree the command
// was started in, else the folder itself.
func (s *State) resolveWorktree(arg string) wtree {
	list := s.worktrees()
	if arg != "" {
		var want string
		if filepath.IsAbs(arg) {
			want = filepath.Clean(arg)
		} else if strings.ContainsAny(arg, `/\`) {
			die("name a worktree by its name (topictree worktree list) or its absolute path, not %s", arg)
		} else {
			want = filepath.Join(s.worktreesDir(), arg)
		}
		for _, w := range list {
			if sameDir(w.path, want) {
				return w
			}
		}
		die("no worktree %s of this store folder; topictree worktree list shows them", arg)
	}
	if startDir != "" {
		for _, w := range list {
			if sameDir(w.path, startDir) || within(startDir, w.path) {
				return w
			}
		}
	}
	return wtree{path: s.copy, name: "(the folder)", branch: s.branch}
}

func sameDir(a, b string) bool {
	ra, err1 := filepath.EvalSymlinks(a)
	rb, err2 := filepath.EvalSymlinks(b)
	if err1 != nil || err2 != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	return ra == rb
}

// within: is dir inside top (not top itself)?
func within(dir, top string) bool {
	rd, err1 := filepath.EvalSymlinks(dir)
	rt, err2 := filepath.EvalSymlinks(top)
	if err1 != nil || err2 != nil {
		rd, rt = filepath.Clean(dir), filepath.Clean(top)
	}
	rel, err := filepath.Rel(rt, rd)
	return err == nil && rel != "." && !strings.HasPrefix(filepath.ToSlash(rel), "../") && rel != ".."
}

// enter moves the process into a worktree for the git commands that follow,
// which then go through its git folder as the folder's records name it.
func (w wtree) enter() {
	if w.linked {
		if w.gitdir == "" || !exists(filepath.Join(w.gitdir, "HEAD")) {
			die("worktree %s has no git folder in this store folder's records; tell the user (git -C %s worktree list shows it)", w.name, shellWords([]string{st.copy}))
		}
		wtArgs = w.gitDirArgs()
	} else {
		wtArgs = nil
	}
	if err := os.Chdir(w.path); err != nil {
		die("cannot enter %s: %v", w.path, err)
	}
}

// leave goes back to the folder, and to git commands on the folder.
func leave() {
	wtArgs = nil
	if err := os.Chdir(st.copy); err != nil {
		die("cannot enter %s: %v", st.copy, err)
	}
}

// wtGit runs a git command on a worktree without entering it.
func (w wtree) git(args ...string) (string, error) {
	return git(append(w.gitDirArgs(), args...)...)
}

// gitPath gives a path in the current worktree's own git folder.
func gitPath(name string) string {
	p, err := git("rev-parse", "--path-format=absolute", "--git-path", name)
	if err != nil {
		die("cannot find the worktree's git folder: %v", err)
	}
	return filepath.FromSlash(p)
}

// fetchAll fetches every branch of the remote, dropping the ones it deleted,
// and stops when the configured branch was rewritten. Under the lock.
func (s *State) fetchAll() bool {
	if !hasRemote() {
		return true
	}
	before, _ := git("-C", s.copy, "rev-parse", "-q", "--verify", s.remoteRef())
	start := time.Now()
	if _, err := gitNet("-C", s.copy, "fetch", "-q", "--prune", "--no-tags", "origin", "+refs/heads/*:refs/remotes/origin/*"); err != nil {
		s.pend = "cannot reach the remote: " + err.Error()
		return false
	}
	_ = atomicfile.Write(s.tt("last-fetch"), []byte(fmt.Sprintf("%d\n", time.Now().Unix())), 0o644)
	r, err := git("-C", s.copy, "rev-parse", "-q", "--verify", s.remoteRef())
	if err != nil || r == "" {
		s.sawRemote("", start) // the branch is gone: nothing to take in
		s.pend = "the branch '" + s.branch + "' does not exist on the remote"
		return false
	}
	s.sawRemote(r, start) // for the reads (reads3.go)
	{
		// A newer format is not taken into use, origin/<branch> is set
		// back, so no worktree or pull-request branch is made from it
		if t, err := treeSource(r); err == nil {
			if f := settingsAt(t).NewerFormat; f != "" {
				s.pend = newerRemote(f) + "; update topictree"
				if err := s.restoreRemoteRef(before); err != nil {
					s.pend += "; and origin/" + s.branch + " could not be set back (" + err.Error() + "): tell the user before anything is written here"
				}
				return false
			}
		}
	}
	if base := s.baseOr(""); base != "" && !gitOK("-C", s.copy, "merge-base", "--is-ancestor", base, r) {
		s.rewritten = true
		s.pend = "the remote branch was rewritten"
		return false
	}
	_ = s.writeBase(r)
	return true
}

// fetchOrDie: fetchAll, and stop with the reason when it cannot finish.
func (s *State) fetchOrDie() {
	s.rewritten = false
	if !s.fetchAll() {
		if s.rewritten {
			s.rewrittenMsg(std.err)
			die("nothing changed")
		}
		die("%s. Nothing changed.", s.pend)
	}
}

// target is the configured branch as the remote has it (the local branch when
// the store folder has no remote): what a worktree's branch is made from and merged into.
func (s *State) target() string {
	if hasRemote() && gitOK("-C", s.copy, "rev-parse", "-q", "--verify", s.remoteRef()) {
		return s.remoteRef()
	}
	return "refs/heads/" + s.branch
}

func cmdWorktree(args []string) {
	if len(args) == 0 {
		die("usage: topictree worktree add <name> | list | remove <name> [--force]")
	}
	switch args[0] {
	case "add":
		if len(args) != 2 {
			die("usage: topictree worktree add <name>")
		}
		worktreeAdd(args[1])
	case "list":
		if len(args) != 1 {
			die("usage: topictree worktree list")
		}
		worktreeList()
	case "remove":
		force := false
		var names []string
		for _, a := range args[1:] {
			if a == "--force" {
				force = true
			} else {
				names = append(names, a)
			}
		}
		if len(names) != 1 {
			die("usage: topictree worktree remove <name> [--force]")
		}
		worktreeRemove(names[0], force)
	default:
		die("usage: topictree worktree add <name> | list | remove <name> [--force]")
	}
}

func worktreeAdd(name string) {
	st.setup()
	st.needHost()
	if !wtNameOK(name) {
		die("'%s' is not a worktree name: lowercase letters, digits and hyphens, at most 40, not main or dev. Nothing changed.", name)
	}
	if !gitVersionOK() {
		die("worktrees need git 2.31 or later. Nothing changed.")
	}
	path := filepath.Join(st.worktreesDir(), name)
	branch := st.host + "/" + name
	if exists(path) {
		die("%s exists already; choose another name or remove it (topictree worktree list). Nothing changed.", path)
	}
	if gitOK("rev-parse", "-q", "--verify", "refs/heads/"+branch) {
		die("the branch %s exists already (a worktree removed before its branch was merged?); choose another name. Nothing changed.", branch)
	}
	st.lockOrDie()
	st.fetchOrDie()
	from := st.target()
	if err := os.MkdirAll(st.worktreesDir(), 0o755); err != nil {
		die("cannot create %s: %v", st.worktreesDir(), err)
	}
	if _, err := git("worktree", "add", "-q", "--no-track", "-b", branch, path, from); err != nil {
		die("git could not make the worktree: %v", err)
	}
	dirs, _ := st.wtGitDirs(false)
	w := wtree{path: path, name: name, branch: branch, linked: true, gitdir: gitdirFor(dirs, path)}
	if w.gitdir == "" {
		die("git made the worktree %s, but this store folder's git folder holds no record of it that topictree can read; tell the user (topictree worktree list shows it).", path)
	}
	say("Worktree %s: %s, on branch %s, made from %s.", name, path, branch, strings.TrimPrefix(from, "refs/remotes/"))
	// Hand commits there carry the machine's own git identity, as anywhere else:
	// the folder holds none, since TopicTree sets its own on each commit.
	say("Edit files there as the data README's \"Writing by hand\" says; then topictree git -w %s commit, topictree git -w %s push and topictree pr create %s.", name, name, name)
}

func worktreeList() {
	st.setup()
	list := st.worktrees()
	if len(list) == 0 {
		say("No worktrees (topictree worktree add <name> makes one).")
		return
	}
	target := st.target()
	rows := make([]worktreeRow, 0, len(list))
	for _, w := range list {
		state := []string{}
		if !exists(w.path) {
			state = append(state, "folder missing")
		} else if w.gitdir == "" {
			state = append(state, "no git folder in the records")
		} else if out, why := readGit(unopened, append(w.gitDirArgs(), "status", "--porcelain")...); why != "" {
			state = append(state, "uncommitted changes: unknown ("+why+")")
		} else if out != "" {
			state = append(state, "uncommitted changes")
		}
		if w.branch == "" {
			state = append(state, "detached")
			// A commit made on a detached head is held by this worktree alone:
			// deleting the folder loses it (the guide's steps for leaving).
			if w.gitdir != "" && exists(w.path) {
				if n, err := w.git("rev-list", "--count", "HEAD", "--not", "--remotes"); err == nil && n != "0" {
					state = append(state, n+" commit(s) on no branch of the remote")
				}
			}
		} else {
			if n, err := git("rev-list", "--count", target+".."+"refs/heads/"+w.branch); err == nil {
				state = append(state, n+" commit(s) ahead")
			}
			if gitOK("merge-base", "--is-ancestor", "refs/heads/"+w.branch, target) {
				state = append(state, "merged")
			}
			rb := "refs/remotes/origin/" + w.branch
			if r, err := git("rev-parse", "-q", "--verify", rb); err == nil && r != "" {
				if l, _ := git("rev-parse", "refs/heads/"+w.branch); l == r {
					state = append(state, "pushed")
				} else {
					state = append(state, "pushed, then changed")
				}
			} else {
				state = append(state, "not pushed")
			}
		}
		rows = append(rows, worktreeRow{w.name, strings.Join(state, ", "), w.branch, w.path})
	}
	printWorktreeRows(rows)
}

type worktreeRow struct {
	name, state, branch, path string
}

func printWorktreeRows(rows []worktreeRow) {
	table := make([][]string, 0, len(rows))
	for _, row := range rows {
		mark := ""
		if row.state != "" {
			mark = "[" + row.state + "]"
		}
		table = append(table, []string{escapeDisplay(row.name), mark, escapeDisplay(row.branch), escapeDisplay(row.path)})
	}
	l := layoutOf(std.say)
	say("%s", l.heading(fmt.Sprintf("Worktrees (%d)", len(rows))))
	for i, line := range columns(table) {
		// columns trims trailing spaces, which can be part of the path.
		path := rows[i].path
		line += path[len(strings.TrimRight(path, " ")):]
		say("%s", l.mainLine(line))
	}
}

func worktreeRemove(name string, force bool) {
	st.setup()
	w := st.resolveWorktree(name)
	if !w.linked {
		die("that is the machine's folder, not a worktree")
	}
	st.lockOrDie()
	st.fetchOrDie()
	if exists(w.path) && !force && w.gitdir != "" {
		if out, _ := w.git("status", "--porcelain"); out != "" {
			die("worktree %s has uncommitted changes; commit them (topictree git -w %s commit), or remove it with --force to throw them away. Nothing changed.", w.name, w.name)
		}
	}
	target := st.target()
	// Only this machine's own branches (<host>/...) are deleted, here or on the remote.
	own := w.branch != "" && strings.HasPrefix(w.branch, st.host+"/")
	merged := own && gitOK("merge-base", "--is-ancestor", "refs/heads/"+w.branch, target)
	rb := "refs/remotes/origin/" + w.branch
	onRemote := w.branch != "" && gitOK("rev-parse", "-q", "--verify", rb)
	// A merged branch is deleted on the remote from inside its worktree, where
	// the pre-push hook allows deleting a merged branch.
	if merged && onRemote && exists(w.path) && w.gitdir != "" {
		w.enter()
		err := pushOutput("-q", "origin", ":refs/heads/"+w.branch)
		leave()
		if err != nil {
			say("note: the merged branch %s stays on the remote: %v", w.branch, err)
		} else {
			_, _ = git("update-ref", "-d", rb)
			onRemote = false
		}
	}
	args := []string{"worktree", "remove"}
	if force {
		args = append(args, "--force")
	}
	if _, err := git(append(args, w.path)...); err != nil {
		die("git could not remove the worktree: %v", err)
	}
	switch {
	case w.branch == "":
		say("Removed worktree %s.", w.name)
	case merged:
		tip, _ := git("rev-parse", "refs/heads/"+w.branch)
		_, _ = git("update-ref", "-d", "refs/heads/"+w.branch, tip)
		_, _ = git("config", "--local", "--remove-section", "branch."+w.branch) // what push -u set
		if onRemote {
			say("Removed worktree %s; its branch %s holds nothing that %s lacks (merged, or no commits of its own) and is deleted here (it is still on the remote).", w.name, w.branch, st.branch)
		} else {
			say("Removed worktree %s; its branch %s holds nothing that %s lacks (merged, or no commits of its own) and is deleted.", w.name, w.branch, st.branch)
		}
	case !own:
		say("Removed worktree %s. Its branch %s is not one of this machine's (%s/...), so it is kept.", w.name, w.branch, st.host)
	default:
		pushed := "not pushed"
		if onRemote {
			pushed = "pushed"
		}
		say("Removed worktree %s. Its branch %s is not merged into %s, so it is kept (%s); topictree worktree add cannot reuse its name while it stays. Whether it goes is the user's: tell the user (status lists it).", w.name, w.branch, st.branch, pushed)
	}
}

// keptBranchesNote lists this machine's local branches that hold commits on
// no remote branch while no worktree holds them: a branch worktree remove
// kept, which status and worktree list would otherwise show nowhere, so that
// the leave steps never lose it. The configured
// branch (commits not pushed) and the pull-request branches (their own lines)
// are told apart.
func (s *State) keptBranchesNote(report *statusReport, worktrees []wtree, worktreesErr error, prs []*prBranchInfo, prsErr error) {
	const label = "branches with commits on no remote branch, in no worktree"
	out, err := git("for-each-ref", "--format=%(refname:short)", "refs/heads/")
	if err != nil {
		report.statusLine(statusWaiting, groupPush, label+": unknown")
		return
	}
	held := map[string]bool{s.branch: true}
	for _, w := range worktrees {
		held[w.branch] = true
	}
	for _, p := range prs {
		held[prPrefix+p.id] = true
	}
	var lines []string
	unknown := false
	for _, b := range strings.Split(out, "\n") {
		if b == "" || held[b] {
			continue
		}
		n, err := git("rev-list", "--count", "refs/heads/"+b, "--not", "--remotes")
		switch {
		case err != nil:
			unknown = true
			continue
		case n == "0":
			continue
		case worktreesErr != nil || prsErr != nil && strings.HasPrefix(b, prPrefix):
			unknown = true
			continue
		}
		word := "commits"
		if n == "1" {
			word = "commit"
		}
		lines = append(lines, fmt.Sprintf("  %s (%s %s)", b, n, word))
	}
	const what = " (deleting the store folder loses them; tell the user, who pushes, merges or deletes each)"
	switch {
	case unknown && len(lines) == 0:
		report.statusLine(statusWaiting, groupPush, label+": unknown")
	case unknown:
		report.statusHeading(groupPush, lines, label+": unknown"+what)
	case len(lines) > 0:
		report.statusHeading(groupPush, lines, label+": %d"+what, len(lines))
	}
}
