package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"topictree/internal/atomicfile"
)

// topictree resolve: the way out of a sync
// that stopped on a conflict, for the agent that meets it. It sets aside the
// copy's own unpushed commits that changed a conflicting file, keeping the
// copy's version of that file in the store folder's git folder, never pushed; puts
// the store folder's other unpushed commits on the remote's head and pushes them, so
// the store folder is no longer cut off; and prints the store folder's version against the
// one now in place. The agent then redoes its change on the new version and
// checks it in by the path's route. No pushed commit is touched, and
// TopicTree merges no text itself.

// asideInfo is what the store folder keeps of one resolve.
type asideInfo struct {
	n       int
	made    string
	paths   []string
	commits []string // "<id> <title>" of each commit set aside
}

func (s *State) asideDir() string { return s.tt("aside") }

func (s *State) asides() []*asideInfo {
	as, _, _ := s.readAsides()
	return as
}

func (s *State) readAsides() ([]*asideInfo, []string, error) {
	if s.gitDir == "" {
		return nil, nil, nil
	}
	ents, err := readMetadataDir(s.asideDir())
	var out []*asideInfo
	var unread []string
	for _, e := range ents {
		n, parseErr := strconv.Atoi(e.Name())
		if parseErr != nil {
			continue
		}
		if !e.IsDir() {
			unread = append(unread, e.Name())
			continue
		}
		b, readErr := os.ReadFile(filepath.Join(s.asideDir(), e.Name(), "info"))
		if readErr != nil {
			if !os.IsNotExist(readErr) {
				if err == nil {
					err = readErr
				}
				unread = append(unread, e.Name())
			}
			continue
		}
		a := &asideInfo{n: n}
		for _, l := range strings.Split(string(b), "\n") {
			k, v, _ := strings.Cut(l, " ")
			switch k {
			case "made":
				a.made = v
			case "path":
				a.paths = append(a.paths, v)
			case "commit":
				a.commits = append(a.commits, v)
			}
		}
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].n < out[j].n })
	return out, unread, err
}

func (s *State) saveAside(a *asideInfo) error {
	var b strings.Builder
	b.WriteString("made " + a.made + "\n")
	for _, p := range a.paths {
		b.WriteString("path " + p + "\n")
	}
	for _, c := range a.commits {
		b.WriteString("commit " + c + "\n")
	}
	dir := filepath.Join(s.asideDir(), strconv.Itoa(a.n))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return atomicfile.Write(filepath.Join(dir, "info"), []byte(b.String()), 0o644)
}

func (s *State) dropAside(n int) {
	_ = os.RemoveAll(filepath.Join(s.asideDir(), strconv.Itoa(n)))
	_, _, _ = gitCmd(0, nil, "update-ref", "-d", "refs/topictree/aside/"+strconv.Itoa(n))
}

// asideNote lists what is set aside, as status shows it.
func (s *State) asideNote(report *statusReport) {
	const label = "set aside by topictree resolve"
	const what = " (this store folder's version of a file whose change met a conflict; redo the change, then drop it with topictree resolve --drop <n>)"
	as, unread, err := s.readAsides()
	rows := make([][]string, 0, len(as)+len(unread))
	for _, a := range as {
		rows = append(rows, []string{strconv.Itoa(a.n), escapeDisplay(strings.Join(a.paths, ", ")), statusMade(a.made)})
	}
	for _, name := range unread {
		rows = append(rows, []string{name + ": unknown"})
	}
	switch {
	case len(rows) == 0 && err != nil:
		report.statusLine(statusWaiting, groupRedo, label+": unknown")
	case len(rows) > 0 && (err != nil || len(unread) > 0):
		report.statusHeading(groupRedo, statusRows(rows), label+": unknown"+what)
	case len(rows) > 0:
		report.statusHeading(groupRedo, statusRows(rows), label+": %d"+what, len(as))
	}
}

// asideRedone runs after a write committed these paths: where one of them has
// a version set aside, it returns a line that says how that version is dropped
// once the change is redone. Nothing is dropped by itself: whether a write
// redid the change that was set aside, only the one who made it knows.
func (s *State) asideRedone(paths []string) (notes []string) {
	for _, a := range s.asides() {
		var hit []string
		for _, p := range a.paths {
			if contains(paths, p) {
				hit = append(hit, p)
			}
		}
		if len(hit) > 0 {
			notes = append(notes, fmt.Sprintf("note: a version of %s is set aside as %d (topictree status lists it). Once everything of it is redone, drop it: topictree resolve --drop %d.", strings.Join(hit, ", "), a.n, a.n))
		}
	}
	return notes
}

// pickOnto puts one commit's change on another commit, as a re-apply does:
// its author, date and message kept, TopicTree's identity as committer. It
// gives the paths in conflict, or says that the change is there already.
func (s *State) pickOnto(c, onto string, set *Settings) (made string, conflict []string, there bool, err error) {
	parent, err := git("rev-parse", c+"^")
	if err != nil {
		return "", nil, false, err
	}
	was, _ := git("rev-parse", parent+"^{tree}")
	own, _ := git("rev-parse", c+"^{tree}")
	tree, conflict, err := pickTree(parent, onto, c)
	if err != nil || len(conflict) > 0 {
		return "", conflict, false, err
	}
	if t, _ := git("rev-parse", onto+"^{tree}"); t == tree && was != own {
		return "", nil, true, nil
	}
	info, err := git("log", "-1", "--format=%an%x00%ae%x00%ad", "--date=raw", c)
	f := strings.Split(info, "\x00")
	if err != nil || len(f) != 3 {
		return "", nil, false, fmt.Errorf("cannot read the author of %s", short(c, 7))
	}
	msg, err := rawMessage(c)
	if err != nil {
		return "", nil, false, err
	}
	e := append(committerEnv(set), "GIT_AUTHOR_NAME="+f[0], "GIT_AUTHOR_EMAIL="+f[1], "GIT_AUTHOR_DATE="+f[2])
	made, err = commitTree(tree, []string{onto}, msg, e)
	return made, nil, false, err
}

// pathsOf lists the paths a commit changed.
func pathsOf(c string) []string {
	out, err := git("diff-tree", "-r", "--root", "--no-commit-id", "--name-only", "--no-renames", "-z", c)
	if err != nil {
		return nil
	}
	var ps []string
	for _, p := range strings.Split(out, "\x00") {
		if p != "" {
			ps = append(ps, p)
		}
	}
	return ps
}

const resolveUsage = "topictree resolve | topictree resolve --drop <n>"

// cmdResolve is topictree resolve.
func cmdResolve(args []string) {
	if len(args) == 2 && args[0] == "--drop" {
		st.setup()
		st.lockOrDie()
		n, err := strconv.Atoi(args[1])
		for _, a := range st.asides() {
			if err == nil && a.n == n {
				st.dropAside(n)
				say("Dropped the set-aside version %d (%s); nothing else was changed.", n, strings.Join(a.paths, ", "))
				return
			}
		}
		die("nothing is set aside as %s in this store folder; topictree status lists what is. Nothing changed.", args[1])
	}
	if len(args) != 0 {
		die("usage: %s", resolveUsage)
	}
	s := st
	s.setup()
	s.needHost()
	s.lockOrDie()
	s.recover(true)
	for _, a := range s.asides() {
		// a resolve killed before it moved the branch left its note: the commits are still in the branch
		if tip, err := git("rev-parse", "-q", "--verify", "refs/topictree/aside/"+strconv.Itoa(a.n)); err == nil && tip != "" && gitOK("merge-base", "--is-ancestor", tip, "HEAD") {
			s.dropAside(a.n)
		}
	}
	const nothing = "nothing to resolve: this store folder's last sync did not stop on a conflict (topictree status says where the store folder stands). Nothing changed."
	if x, ok := s.readStop(); !ok || x.reason != "conflict" || !hasRemote() {
		die(nothing)
	}
	set := headSettings()
	before, _ := git("rev-parse", "-q", "--verify", s.remoteRef())
	start := time.Now()
	if _, err := gitNet("fetch", "-q", "origin", "+refs/heads/"+s.branch+":"+s.remoteRef()); err != nil {
		die("cannot reach the remote: %v. Nothing changed.", err)
	}
	_ = os.WriteFile(s.tt("last-fetch"), []byte(strconv.FormatInt(time.Now().Unix(), 10)+"\n"), 0o644)
	r, err := git("rev-parse", "-q", "--verify", s.remoteRef())
	if err != nil || r == "" {
		die("the branch '%s' does not exist on the remote. Nothing changed.", s.branch)
	}
	s.sawRemote(r, start)
	// Nothing of a newer format is placed, and origin/<branch> is set
	// back
	if t, err := treeSource(r); err == nil {
		if f := settingsAt(t).NewerFormat; f != "" {
			if err := s.restoreRemoteRef(before); err != nil {
				die("%s; update topictree; and origin/%s could not be set back (%v): tell the user before anything is written here. Nothing changed.", newerRemote(f), s.branch, err)
			}
			die("%s; update topictree. Nothing changed.", newerRemote(f))
		}
	}
	if base := s.baseOr(""); base != "" && !gitOK("merge-base", "--is-ancestor", base, r) {
		s.rewritten = true
		s.rewrittenMsg(std.err)
		die("nothing changed")
	}
	// the remote head remembered before anything is placed, as syncIn does: a
	// later rewind of it is then seen
	if err := s.writeBase(r); err != nil {
		die("the store folder's git folder cannot be written (%v). Nothing changed.", err)
	}
	head, _ := git("rev-parse", "HEAD")
	var conflict []string
	if !gitOK("merge-base", "--is-ancestor", r, head) && !gitOK("merge-base", "--is-ancestor", head, r) {
		mode, why := syncMode(set)
		if mode == "safe" {
			// a conflict stop made before the folder's settings became unusable
			die("while %s, the store folder takes the remote in by fast-forward only and never combines: fix %s (topictree check lists its problems), then run topictree sync. Nothing changed.", why, settingsFile)
		}
		_, conflict, _, _, err = s.combine(mode, head, r, set)
		if err != nil {
			die("the combination with the remote failed: %v. Nothing changed.", err)
		}
	}
	if len(conflict) == 0 {
		// No conflict is left: an ordinary sync brings the two together.
		if s.syncIn() && s.pushOut() {
			say("resolve: no conflict is left; pushed %d", s.pushed)
			return
		}
		say("resolve: no conflict is left; sync: %s", s.outcome)
		if s.advice {
			say("%s", s.pend)
		}
		panic(exitErr{code: 3, msg: ""})
	}
	// A merge among the store folder's unpushed commits is not re-applied (the commits
	// it joined are). One that holds changes of its own, made by hand while
	// merging, would lose them: resolve leaves such a store folder to the user.
	merges, _ := git("rev-list", "--merges", r+".."+head)
	for _, m := range strings.Fields(merges) {
		ps, _ := git("rev-list", "--parents", "-n", "1", m)
		f := strings.Fields(ps)
		if len(f) != 3 {
			die("this store folder's unpushed commit %s joins more than two lines of history; topictree resolve does not take such a history apart. %s", short(m, 7), s.byMerge())
		}
		tree, conf, err := mergeTree(f[1], f[2])
		own, _ := git("rev-parse", m+"^{tree}")
		if err != nil || len(conf) > 0 || tree != own {
			die("this store folder's unpushed merge %s holds changes of its own (a conflict settled by hand), which topictree resolve would lose; it leaves this store folder as it is. %s", short(m, 7), s.byMerge())
		}
	}
	list, err := git("rev-list", "--reverse", "--topo-order", "--no-merges", r+".."+head)
	if err != nil {
		die("cannot list this store folder's unpushed commits: %v. Nothing changed.", err)
	}
	commits := strings.Fields(list)
	in := map[string]bool{}
	for _, p := range conflict {
		in[p] = true
	}
	var aside []string
	next, reapplied := r, 0
	// A commit in conflict at a path it did not change (the remote renamed its
	// file) is set aside by itself, or the loop would come to it for ever.
	whole := map[string]bool{}
	for {
		// A commit that changed a conflicting file is set aside, whole; the others
		// go on the remote's head. One of those that then conflicts (it rests on
		// a commit set aside) is set aside too.
		aside = nil
		next, reapplied = r, 0
		again := false
		for _, c := range commits {
			touches := whole[c]
			for _, p := range pathsOf(c) {
				touches = touches || in[p]
			}
			if touches {
				aside = append(aside, c)
				continue
			}
			made, conf, there, err := s.pickOnto(c, next, set)
			if err != nil {
				die("this store folder's commit %s could not be put on the remote's head: %v. Nothing changed.", short(c, 7), err)
			}
			if len(conf) > 0 {
				for _, p := range conf {
					in[p] = true
				}
				whole[c] = true
				again = true
				break
			}
			if !there {
				next, reapplied = made, reapplied+1
			}
		}
		if !again {
			break
		}
	}
	if len(aside) == 0 {
		die("no commit of this store folder changed %s, so there is nothing to set aside; tell the user. Nothing changed.", strings.Join(conflict, ", "))
	}
	// What is set aside: every file the commits set aside changed, not only the
	// one in conflict, since a commit goes whole. Their records are kept with
	// them and are written again by the write that is run again.
	seen := map[string]bool{}
	var paths, records []string
	// The records folder is the one the settings give (format 3: paths). Where the records are set write: edit, a
	// record the commits set aside changed (not added) was changed by hand,
	// and is redone with a check-in like a page.
	byHand := func(p string) bool {
		m, _ := set.mode3(p)
		return m == "edit" && changedNotAdded(aside, p)
	}
	for _, c := range aside {
		for _, p := range pathsOf(c) {
			if seen[p] {
				continue
			}
			seen[p] = true
			if set.inRecords(p) && !byHand(p) {
				records = append(records, p)
			} else {
				paths = append(paths, p)
			}
		}
	}
	sort.Strings(paths)
	sort.Strings(records)
	// The rest is made again without the merges. A file that would then differ
	// and is not kept with what is set aside would lose a change.
	skip := map[string]bool{}
	for _, c := range aside {
		skip[c] = true
	}
	differ, can, err := s.reappliedApart(head, r, set, skip)
	if err != nil {
		die("this store folder's unpushed commits cannot be read: %v. Nothing changed.", err)
	}
	for _, p := range differ {
		can = can && seen[p]
	}
	if !can {
		die("this store folder's unpushed commits hold a merge, and made again one by one they would not give the same files, so topictree resolve would lose a change; it leaves this store folder as it is. %s", s.byMerge())
	}
	held := s.pushCheck(r, next)
	// It is kept in the store folder's git folder before anything moves, so that a call
	// killed part-way never leaves the commits without a name: the commits,
	// under a name of their own that is never pushed, and this store folder's version
	// of each file.
	n := 1
	for _, a := range s.asides() {
		if a.n >= n {
			n = a.n + 1
		}
	}
	a := &asideInfo{n: n, made: s.stamp(), paths: paths}
	for _, c := range aside {
		title, _ := git("log", "-1", "--format=%s", c)
		a.commits = append(a.commits, short(c, 7)+" "+title)
	}
	if _, err := git("update-ref", "refs/topictree/aside/"+strconv.Itoa(n), head); err != nil {
		die("what would be set aside could not be kept (%v), so nothing is set aside. Nothing changed.", err)
	}
	if err := s.saveAside(a); err != nil {
		s.dropAside(n)
		die("what would be set aside could not be written in the store folder's git folder (%v), so nothing is set aside. Nothing changed.", err)
	}
	dir := filepath.Join(s.asideDir(), strconv.Itoa(n), "files")
	mine := map[string][]byte{}
	for _, p := range append(append([]string{}, paths...), records...) {
		if out, _, err := gitCmd(0, nil, "cat-file", "blob", head+":"+p); err == nil {
			mine[p] = []byte(out)
			f := filepath.Join(dir, filepath.FromSlash(p))
			err := os.MkdirAll(filepath.Dir(f), 0o755)
			if err == nil {
				err = atomicfile.Write(f, []byte(out), 0o644)
			}
			if err != nil {
				s.dropAside(n)
				die("this store folder's version of %s could not be kept (%v), so nothing is set aside. Nothing changed.", p, err)
			}
		}
	}
	dieAt("after-aside")
	if !s.putInPlace(head, next) {
		s.dropAside(n)
		die("topictree resolve could not put the result in place: %s. Nothing was changed; once that is settled, run topictree resolve again.", strings.TrimSuffix(s.pend, "."))
	}
	for _, l := range arrivingLeaks(head, r) {
		s.alertLeak(l, "HEAD")
	}
	s.clearStop(false)
	pushed := false
	if held != nil {
		s.checkStop(held, true)
	} else {
		pushed = s.pushOut()
	}
	first := fmt.Sprintf("resolve: set aside %s (%s); ", countOf(len(aside), "commit"), strings.Join(conflict, ", "))
	if reapplied > 0 {
		first += fmt.Sprintf("re-applied %d, ", reapplied)
	}
	if pushed {
		say("%spushed %d", first, s.pushed)
	} else {
		say("%sNOT pushed: %s", first, s.pend)
	}
	say("Set aside as %d, kept in this store folder only and never pushed:", n)
	for _, c := range a.commits {
		say("  commit %s", c)
	}
	var redo []string
	for _, p := range paths {
		kept := filepath.Join(dir, filepath.FromSlash(p))
		now, err := os.ReadFile(filepath.FromSlash(p))
		switch {
		case mine[p] == nil && err != nil:
			say("%s: this store folder had removed it, and it is gone on the remote too.", p)
			continue
		case mine[p] == nil:
			say("%s is now as the remote holds it; this store folder had removed it.", p)
		case err != nil:
			say("%s is not in the store folder now, as on the remote; this store folder's version is kept in %s.", p, kept)
		case string(now) == string(mine[p]):
			say("%s is as this store folder had it: the commit that held it was set aside whole, and the file's change went with it; this store folder's version is kept in %s.", p, kept)
			continue
		case !textFile(now) || !textFile(mine[p]):
			say("%s is now as the remote holds it; this store folder's version is kept in %s (not a text file: no lines are shown).", p, kept)
		default:
			say("%s is now as the remote holds it; this store folder's version is kept in %s. This store folder's version against the one now in place:", p, kept)
			say("%s", strings.Join(hunks(lineDiff(linesOf(now), linesOf(mine[p]))), "\n"))
		}
		// the redo goes by HEAD's settings as they are now, the remote's taken
		// in, not a draft in the folder
		hs := headSettings()
		cmd := "topictree checkin" + " " + shellWords([]string{p})
		if _, topic := topicSlugIn(p, hs.Pages); topic && hs.Pages != "" {
			cmd += " --why '<one line>'"
		}
		redo = append(redo, cmd)
	}
	if len(records) > 0 {
		say("The records of those commits went with them (%s; kept under %s): the write that made one is run again, and a topic page's change record comes with its check-in.", strings.Join(records, ", "), dir)
	}
	say("Redo each change on the file as it is now and check it in again (%s); a generated write (an entry, a checkbox, a record) is run again. When everything is redone, drop what was set aside: topictree resolve --drop %d.", strings.Join(redo, "; "), n)
	loadStore(workSource()).repairList()
	if !pushed {
		say("Commits waiting: %s.", pendingCount(s.remoteRef()))
		panic(exitErr{code: 3, msg: ""})
	}
}

// changedNotAdded: did one of these commits change p where it already was
// (not add it)? Then a record there was changed by hand.
func changedNotAdded(commits []string, p string) bool {
	for _, c := range commits {
		out, err := git("diff-tree", "--no-commit-id", "--name-status", "--no-renames", "-r", c+"^", c, "--", p)
		if err != nil {
			continue
		}
		if strings.HasPrefix(strings.TrimSpace(out), "M") {
			return true
		}
	}
	return false
}

// byMerge is the way on for the user where resolve leaves a store folder
// whose unpushed commits hold a merge: sync keeps a merge of the remote that
// is made by hand, whatever the store's sync mode.
func (s *State) byMerge() string {
	return "Tell the user, who can settle it by hand: in the store folder, git merge " + shellWords([]string{"origin/" + s.branch}) + ", put both changes into the conflicting files and take git's markers out, git commit -a, then topictree sync. Nothing changed."
}
