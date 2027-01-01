package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"topictree/internal/atomicfile"
	"topictree/internal/gitrun"
)

// The branch of a pr write. Where
// the strictest route among the paths of a check-in is pr, topictree checkin
// commits the change on a branch of its own, topictree/<id>, made from the
// configured branch as the remote holds it, and pushes that branch; nothing
// is written on the configured branch, and the hand edit leaves the store folder's
// working tree. Its first line is "pr topictree/<id>" and it exits 1, as a
// proposal does. The pull request is opened with topictree pr create
// topictree/<id>; the user merges it. TopicTree drops its local branch once
// the configured branch holds its commits or the remote branch is gone, but
// keeps one with commits that the remote never had, and never deletes a remote
// branch. Only done takes this branch.

const prPrefix = "topictree/"

// prBranchInfo is what the store folder keeps of a pr write's branch.
type prBranchInfo struct {
	id, made string
	pushed   bool
	kept     bool     // its request is over, and it holds commits that the remote was never seen to have
	sent     []string // its commits known to have been at the remote, each as the branch's last
	paths    []string
}

func (s *State) prDir() string { return s.tt("pr") }

// keptNote ends the name of the note of a branch that is kept. An earlier
// topictree passes over such a name, and would drop the branch by another.
const keptNote = ".kept"

// forgetPR takes the note of a branch away.
func (s *State) forgetPR(id string) {
	_ = os.Remove(filepath.Join(s.prDir(), id))
	_ = os.Remove(filepath.Join(s.prDir(), id+keptNote))
}

func (s *State) savePR(p *prBranchInfo) error {
	var b strings.Builder
	b.WriteString("made " + p.made + "\n")
	if p.pushed {
		b.WriteString("pushed yes\n")
	} else {
		b.WriteString("pushed no\n")
	}
	for _, c := range p.sent {
		b.WriteString("sent " + c + "\n")
	}
	for _, x := range p.paths {
		b.WriteString("path " + x + "\n")
	}
	if err := os.MkdirAll(s.prDir(), 0o755); err != nil {
		return err
	}
	name, other := p.id, p.id+keptNote
	if p.kept {
		name, other = other, name
	}
	if err := atomicfile.Write(filepath.Join(s.prDir(), name), []byte(b.String()), 0o644); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(s.prDir(), other))
	return nil
}

// went notes a commit that the remote held as the branch's last; it says
// whether that was not noted yet.
func (p *prBranchInfo) went(c string) bool {
	if c == "" || slices.Contains(p.sent, c) {
		return false
	}
	p.sent = append(p.sent, c)
	return true
}

// prBranches lists the pr writes' branches this store folder keeps, oldest first.
func (s *State) prBranches() []*prBranchInfo {
	bs, _ := s.readPRBranches()
	return bs
}

func (s *State) readPRBranches() ([]*prBranchInfo, error) {
	if s.gitDir == "" {
		return nil, nil
	}
	ents, err := readMetadataDir(s.prDir())
	var out []*prBranchInfo
	for _, e := range ents {
		id, kept := strings.CutSuffix(e.Name(), keptNote)
		if !reID.MatchString(id) || !kept && exists(filepath.Join(s.prDir(), id+keptNote)) {
			continue
		}
		b, readErr := os.ReadFile(filepath.Join(s.prDir(), e.Name()))
		if readErr != nil {
			if err == nil {
				err = readErr
			}
			continue
		}
		p := &prBranchInfo{id: id, kept: kept}
		for _, l := range strings.Split(string(b), "\n") {
			k, v, _ := strings.Cut(l, " ")
			switch k {
			case "made":
				p.made = v
			case "pushed":
				p.pushed = v == "yes"
			case "sent":
				p.sent = append(p.sent, v)
			case "path":
				p.paths = append(p.paths, v)
			}
		}
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].made != out[j].made {
			return out[i].made < out[j].made
		}
		return out[i].id < out[j].id
	})
	return out, err
}

// prNote lists the branches waiting, as status shows them.
func (s *State) prNote(report *statusReport, bs []*prBranchInfo, err error) {
	if len(bs) == 0 && err == nil {
		return
	}
	label := hw("pull-request branches waiting for the user's merge")
	what := " (" + hw("topictree pr drop <branch> forgets one whose pull request was merged another way or closed") + ")"
	if len(bs) == 0 {
		report.statusLine(statusWaiting, groupMerge, "%s: unknown", label)
		return
	}
	rows := make([][]string, 0, len(bs))
	for _, p := range bs {
		pushed := "pushed"
		if p.kept {
			pushed = hw("its pull request is over, and it holds commits that topictree never saw at the remote: topictree pr create <branch> pushes it for a new one, topictree pr drop <branch> deletes it with them")
		} else if !p.pushed {
			pushed = storeCmds("NOT pushed yet; topictree sync pushes it")
		}
		rows = append(rows, []string{prPrefix + p.id, escapeDisplay(strings.Join(p.paths, ", ")), statusMade(p.made) + "; " + pushed})
	}
	if err != nil {
		report.statusHeading(groupMerge, statusRows(rows), label+": unknown"+what)
		return
	}
	report.statusHeading(groupMerge, statusRows(rows), label+": %d"+what, len(bs))
}

// pushPR pushes a pr write's branch; it says why it could not.
func (s *State) pushPR(p *prBranchInfo) string {
	switch {
	case !hasRemote():
		return "this store folder has no remote"
	case s.autoSyncOff() && !s.explicitSync:
		return "automatic sync is off for this store folder"
	}
	ref := "refs/heads/" + prPrefix + p.id
	tip, _ := git("rev-parse", "-q", "--verify", ref)
	if err := pushOutput("-q", "origin", ref+":"+ref); err != nil {
		return "the push failed: " + err.Error()
	}
	p.pushed, p.kept = true, false
	p.went(tip)
	_ = s.savePR(p) // kept as not pushed, the next sync pushes it again: no harm
	return ""
}

// prSweep runs after a fetch of the configured branch: a pr write's branch
// whose commits the configured branch holds, or that the remote no longer
// has, is dropped in this store folder; one that was never pushed is pushed. A remote
// branch is never deleted.
func (s *State) prSweep() {
	bs := s.prBranches()
	if len(bs) == 0 || !hasRemote() {
		return
	}
	if s.reading {
		return // a format-3 read sweeps nothing; writes and sync do
	}
	// What the remote was last seen to hold, before the fetch takes it away.
	for _, p := range bs {
		if p.kept { // a call killed while it renamed the note leaves both
			_ = os.Remove(filepath.Join(s.prDir(), p.id))
		}
		if p.pushed && len(p.sent) == 0 && p.went(s.firstCommitOf("refs/heads/"+prPrefix+p.id)) {
			_ = s.savePR(p) // pushed by an earlier topictree, which did not note it
		}
		if seen, err := git("rev-parse", "-q", "--verify", "refs/remotes/origin/"+prPrefix+p.id); err == nil && p.went(seen) {
			_ = s.savePR(p)
		}
	}
	fetched := true
	if _, err := gitNet("fetch", "-q", "--prune", "origin", "+refs/heads/"+prPrefix+"*:refs/remotes/origin/"+prPrefix+"*"); err != nil {
		fetched = false
	}
	for _, p := range bs {
		branch := prPrefix + p.id
		ref := "refs/heads/" + branch
		tip, _ := git("rev-parse", "-q", "--verify", ref)
		drop := func() bool { // only as it was looked at: a commit made since stays
			if _, err := git("update-ref", "-d", ref, tip); err != nil {
				return false
			}
			s.forgetPR(p.id)
			return true
		}
		if p.kept && gitOK("rev-parse", "-q", "--verify", "refs/remotes/origin/"+branch) {
			p.kept = false // pushed again, by hand
			_ = s.savePR(p)
		}
		switch {
		case tip == "":
			s.forgetPR(p.id)
		case gitOK("merge-base", "--is-ancestor", tip, s.remoteRef()):
			if !drop() {
				continue
			}
			sayH("note: %s holds the commits of %s (its pull request was merged); this store folder's branch of that name is dropped.", s.branch, branch)
		case fetched && p.pushed && !gitOK("rev-parse", "-q", "--verify", "refs/remotes/origin/"+branch):
			if look := s.neverSent(p, tip); look != "" {
				if !p.kept { // said once; status lists it from then on
					p.kept = true
					_ = s.savePR(p)
					sayH("note: the remote no longer has %s (its pull request was merged another way, or closed), but this store folder's branch of that name holds commits that topictree never saw at the remote, so it is kept. Tell the user, who looks at them (%s); topictree pr create %s pushes it for a new pull request, and topictree pr drop %s deletes it with them.", branch, look, branch, branch)
				}
				continue
			}
			if !drop() {
				continue
			}
			sayH("note: the remote no longer has %s (its pull request was merged another way, or closed); this store folder's branch of that name is dropped.", branch)
		}
	}
}

// neverSent looks for commits of a pushed pr write's branch, as of its last
// commit tip, that the remote was never seen to have: made on it by hand since,
// on top or by an amend, and not pushed. It gives the git command that lists
// them, "" when there are none. Where it cannot be told what went out, every
// commit that no branch of the remote holds counts.
func (s *State) neverSent(p *prBranchInfo, tip string) string {
	not := []string{"--not", "--remotes=origin"}
	for _, c := range p.sent {
		if gitOK("cat-file", "-e", c+"^{commit}") {
			not = append(not, c)
		}
	}
	out, err := git(append([]string{"rev-list", tip}, not...)...)
	if err == nil && out == "" {
		return ""
	}
	return "git -C " + shellWords(append([]string{s.copy, "log", "-p", prPrefix + p.id}, not...))
}

// firstCommitOf is the commit a branch was made with, by git's log of the
// branch; "" when the log does not reach back to it.
func (s *State) firstCommitOf(ref string) string {
	b, err := os.ReadFile(filepath.Join(s.gitDir, "logs", filepath.FromSlash(ref)))
	if err != nil {
		return ""
	}
	first, _, _ := strings.Cut(string(b), "\n")
	if f := strings.Fields(first); len(f) > 1 && f[0] == zeroSHA {
		return f[1]
	}
	return ""
}

// prPushWaiting3 pushes, on a format-3 store, the pull-request branches that
// wait, once the configured branch's push went through or nothing of it
// waited: a held-back, conflicting or unreachable sync pushes nothing.
// topictree sync pushes them whatever the switch, and names them on its
// first line; a refused push is kept for that line.
func (s *State) prPushWaiting3() {
	if !hasRemote() || (s.autoSyncOff() && !s.explicitSync) {
		return
	}
	for _, p := range s.prBranches() {
		branch := prPrefix + p.id
		if p.pushed || !gitOK("rev-parse", "-q", "--verify", "refs/heads/"+branch) {
			continue
		}
		if why := s.pushPR(p); why != "" {
			s.prFailed = append(s.prFailed, branch+" is not pushed: "+why)
			continue
		}
		if s.explicitSync {
			s.prPushed = append(s.prPushed, branch)
		} else {
			sayH("note: pushed the pull-request branch %s, which waited in this store folder.", branch)
		}
	}
}

// prBranch commits a check-in on a branch of its own and pushes it.
func (s *State) prBranch(set *Settings, files []*doneFile, all []fileOp, msg string, notes []string, alloc *idAlloc) {
	if err := indexLock3(); err != nil { // a pull-request branch too waits for the lock
		dieH("%v. Nothing written.", err)
	}
	target := s.target()
	tsha, err := git("rev-parse", "-q", "--verify", target)
	if err != nil || tsha == "" {
		dieH("the branch %s is not known yet, so no pull-request branch can be made from it; run topictree sync. Nothing written.", s.branch)
	}
	// The branch starts from the configured branch as the remote holds it, so
	// that it carries no unpushed commit of this store folder.
	blobAt := func(rev, p string) string {
		out, err := git("rev-parse", "-q", "--verify", rev+":"+p)
		if err != nil || out == "" {
			return "-"
		}
		return out
	}
	for _, f := range files {
		if blobAt(tsha, f.path) != blobAt("HEAD", f.path) {
			dieH("%s was changed by a commit of this store folder that is not pushed yet, and a pull-request branch starts from %s as the remote holds it; the next write pushes them; then topictree checkin again. Nothing written.", f.path, s.branch)
		}
	}
	id := ""
	for _, f := range files {
		if f.recID != "" && id == "" {
			id = f.recID
		}
	}
	if id == "" {
		id, _, _ = alloc.next()
	}
	branch := prPrefix + id
	ref := "refs/heads/" + branch
	if gitOK("rev-parse", "-q", "--verify", ref) || exists(filepath.Join(s.prDir(), id)) {
		die("the branch %s exists already (two check-ins in one second); run the command again. Nothing written.", branch)
	}
	idx := s.tt("pr-index")
	_ = os.Remove(idx)
	defer os.Remove(idx)
	env := []string{"GIT_INDEX_FILE=" + idx}
	run := func(args ...string) string {
		out, errOut, err := gitCmdEnv(0, nil, env, args...)
		if err != nil {
			dieH("the pull-request branch could not be made: %s. Nothing written.", gitrun.FirstLine(errOut, err))
		}
		return strings.TrimSpace(out)
	}
	run("read-tree", tsha)
	parent := tsha
	var unnormal []string
	for _, f := range files {
		if f.old == nil || f.new == nil || !f.own || !textFile(f.old) {
			continue
		}
		if clean := normalizeText(f.old); clean != string(f.old) {
			run("update-index", "--add", "--cacheinfo", "100644,"+storeBlob([]byte(clean))+","+f.path)
			unnormal = append(unnormal, f.path)
		}
	}
	if len(unnormal) > 0 {
		c0, err := commitTree(run("write-tree"), []string{tsha}, fileMessage("normalize "+strings.Join(unnormal, ", "), "normalize", "", nil, set), identEnv(set))
		if err != nil {
			dieH("the pull-request branch could not be made: %v. Nothing written.", err)
		}
		parent = c0
		notes = append(notes, fmt.Sprintf("note: %s was not normalized in the store (line endings, a byte order mark or NFC); that is committed alone first, on the branch.", strings.Join(unnormal, ", ")))
	}
	var paths []string
	for _, f := range files {
		paths = append(paths, f.path)
		if f.new == nil {
			run("update-index", "--force-remove", "--", f.path)
			continue
		}
		mode := "100644"
		if f.exec {
			mode = "100755"
		}
		run("update-index", "--add", "--cacheinfo", mode+","+storeBlob(f.new)+","+f.path)
	}
	for _, op := range all {
		if op.record {
			run("update-index", "--add", "--cacheinfo", "100644,"+storeBlob(op.new)+","+op.path)
		}
	}
	tree := run("write-tree")
	c, err := commitTree(tree, []string{parent}, msg, identEnv(set))
	if err != nil {
		dieH("the pull-request branch could not be made: %v. Nothing written.", err)
	}
	if _, err := git("update-ref", "-m", "topictree: pull-request branch", ref, c, zeroSHA); err != nil {
		dieH("the pull-request branch could not be made: %v. Nothing written.", err)
	}
	info := &prBranchInfo{id: id, made: s.stamp(), paths: paths}
	if err := s.savePR(info); err != nil {
		// Without its bookkeeping the branch is one status and sync never see:
		// it is taken back, and the hand edit stays.
		_, _ = git("update-ref", "-d", ref, c)
		var pe *fs.PathError
		if errors.As(err, &pe) {
			err = pe.Err
		}
		dieH("the pull-request branch's bookkeeping could not be saved in %s (%v). Nothing written; the hand edit stays in the store folder.", s.prDir(), err)
	}
	// The hand edit leaves the store folder's working tree: the paths go back to what
	// the configured branch holds, and the change arrives with the merge.
	for _, f := range files {
		if sameFile(f.path, f.given) || sameFile(f.path, f.new) {
			if err := putFile(f.path, f.old); err != nil {
				notes = append(notes, fmt.Sprintf("warning: %s could not be put back as %s holds it (%v): it still holds the change, which is on the branch. Tell the user.", f.path, s.branch, err))
			}
			unstage(f.path) // the index too is left as HEAD has it
		} else {
			notes = append(notes, fmt.Sprintf("warning: %s was changed while topictree checked it in: the version read is on the branch, and the file is left as it is now.", f.path))
		}
	}
	var pend string
	if x, ok := s.readStop(); ok && x.state == "held back" {
		// While the folder is held back nothing is pushed, this branch
		// neither
		pend = "pushes from this store folder are held back (" + x.outcome + ") until that is resolved"
	} else {
		pend = s.pushPR(info)
		if n := pendingCount(s.remoteRef()); n == "0" {
			// the branches that waited go too, once nothing of the configured
			// branch waits
			s.prPushWaiting3()
		}
	}
	say("pr %s", branch)
	for _, f := range s.prFailed {
		say("note: the pull-request branch %s; topictree sync pushes it.", f)
	}
	said(notes)
	say("%s", shownChange(all))
	what := "the path is"
	if len(paths) > 1 {
		what = "the paths are"
	}
	from := "as the remote holds it"
	if !hasRemote() {
		from = "as this store folder holds it"
	}
	back := fmt.Sprintf(hw("Nothing is written on %s: %s back as %s holds %s in this store folder, and the change arrives when the user merges the pull request."), s.branch, what, s.branch, map[bool]string{true: "them", false: "it"}[len(paths) > 1])
	if !hasRemote() {
		say("The change is committed on the branch %s, made from %s %s. This store folder has no remote, so the branch stays in this store folder, and nothing is written on %s: %s back as %s holds %s.", branch, s.branch, from, s.branch, what, s.branch, map[bool]string{true: "them", false: "it"}[len(paths) > 1])
		said(s.asideRedone(paths))
		panic(exitErr{code: 3, msg: ""})
	}
	if pend != "" {
		say("The change is committed on the branch %s, made from %s %s, but that branch is NOT pushed: %s; topictree sync pushes it. %s", branch, s.branch, from, pend, back)
		said(s.asideRedone(paths))
		panic(exitErr{code: 3, msg: ""})
	}
	say("The change is committed on the branch %s, made from %s %s, and that branch is pushed. %s", branch, s.branch, from, back)
	// topictree pr can open the request where the store's host setting and
	// the store folder's remote agree; where they do not, it is opened by hand.
	url, _ := git("-C", s.copy, "config", "--get", "remote.origin.url")
	switch kind, _ := storeHost(); {
	case kind == "github" && githubRepo(url) != "", kind == "gitlab" && !githubHost(url):
		sayH("Open the pull request, for the user to merge: topictree pr create %s <<'EOF' (its title, a blank line, its description) EOF", branch)
	case kind == "gitlab":
		say("The store's host setting is gitlab and this store folder's remote is on github.com, so topictree pr cannot open the merge request (topictree pr list says what to change): it is opened by hand for that branch.")
	default:
		say("This store folder's remote is not on github.com and the store's host setting is not gitlab, so topictree pr cannot open the pull request: it is opened by hand for that branch (a store on GitLab writes host: gitlab in topictree.yaml, and topictree pr then opens it).")
	}
	said(s.asideRedone(paths))
	panic(exitErr{code: 1, msg: ""})
}

// prPushCheck is the pre-push check of a pr write's branch, under the rules
// a worktree's branch is pushed by: never deleted, never rewound, no
// history the remote removed from the configured branch, every commit
// checked, and the branch checked as a whole against the configured branch.
func prPushCheck(lsha, rsha, name, branch, base string) error {
	if lsha == zeroSHA {
		return fmt.Errorf("deleting a branch is not allowed")
	}
	target := "refs/remotes/origin/" + branch
	if !gitOK("rev-parse", "-q", "--verify", target) {
		return fmt.Errorf("the configured branch %s is not known from the remote yet; run topictree sync", branch)
	}
	if rsha != zeroSHA {
		if !gitOK("cat-file", "-e", rsha+"^{commit}") {
			return fmt.Errorf("the remote's %s has commits this store folder has not fetched; run topictree sync", name)
		}
		if !gitOK("merge-base", "--is-ancestor", rsha, lsha) {
			return fmt.Errorf("this push would overwrite the remote's %s (not a fast-forward); TopicTree branches are never rewound", name)
		}
	}
	if err := removedHistory(base, lsha, target); err != nil {
		return fmt.Errorf("%s: %v", name, err)
	}
	if err := rangeCheck(rsha, lsha, false); err != nil {
		return err
	}
	mb, err := git("merge-base", lsha, target)
	if err != nil {
		return fmt.Errorf("%s has no history in common with %s", name, branch)
	}
	if err := pairCheck(mb, lsha); err != nil {
		return err
	}
	if errs, _ := treeCheck(mb, target, lsha); len(errs) > 0 {
		return fmt.Errorf("%s fails the whole-tree check: %s", name, strings.Join(errs, "; "))
	}
	return nil
}

// prCreateBranch is topictree pr create topictree/<id>: the pull request of
// a pr write's branch.
func prCreateBranch(branch string) {
	st.setup()
	branchSettings3(branch) // as pr create of a worktree's branch
	st.needHost()
	id := strings.TrimPrefix(branch, prPrefix)
	ref := "refs/heads/" + branch
	if !reID.MatchString(id) || !gitOK("rev-parse", "-q", "--verify", ref) {
		dieH("no pull-request branch %s in this store folder; topictree status lists those that wait. Nothing done.", branch)
	}
	text := readText(hw("pull request: its title on the first line, then a blank line and its description"))
	title, body, _ := strings.Cut(text, "\n")
	title, body = strings.TrimSpace(title), strings.TrimSpace(body)
	if title == "" {
		dieH("the first line, the pull request's title, is empty. Nothing done.")
	}
	if err := messageCheck(hw("(pull request)"), title+"\n"+body); err != nil {
		die("%v; leave the value out. Nothing done.", err)
	}
	h := prTool()
	h.command() // the tool is found before anything is pushed
	h.quickAction(body)
	st.lockOrDie()
	st.fetchOrDie()
	target := st.target()
	tip, _ := git("rev-parse", ref)
	if gitOK("merge-base", "--is-ancestor", tip, target) {
		die("nothing to propose: %s holds nothing that %s lacks", branch, st.branch)
	}
	base, err := git("merge-base", tip, target)
	if err != nil {
		die("%s and %s have no common history", branch, st.branch)
	}
	if err := rangeCheck(base, tip, false); err != nil {
		die("a commit of %s fails TopicTree's checks: %v. Nothing done.", branch, err)
	}
	if err := pairCheck(base, tip); err != nil {
		die("%v. Nothing done.", err)
	}
	errs, warns := treeCheck(base, target, tip)
	for _, x := range warns {
		say("warning: %s", x)
	}
	if len(errs) > 0 {
		die("the change fails TopicTree's whole-tree check:\n  %s\nNothing done.", strings.Join(errs, "\n  "))
	}
	if r, err := git("rev-parse", "-q", "--verify", "refs/remotes/origin/"+branch); err != nil || r != tip {
		if err := pushOutput("-q", "origin", ref+":"+ref); err != nil {
			die("the push of %s was refused: %v. Nothing done.", branch, err)
		}
		for _, p := range st.prBranches() {
			if p.id == id {
				p.pushed, p.kept = true, false
				p.went(tip)
				_ = st.savePR(p) // as in pushPR: kept as not pushed at worst
			}
		}
	}
	if named := mergeConfirms(base, tip); len(named) > 0 {
		sayMergeConfirms(named, st.branch)
		body = hw("Merging this pull request confirms these changes, each of which needs the user's confirmation (listed by topictree):\n- ") + strings.Join(named, "\n- ") + "\n\n" + body
	}
	if !hasDisclosure(body) {
		say("note: the description has no disclosure line; an assistant ends it with one line, 🤖 Written by an AI assistant (Name). or 🤖 Written with an AI assistant (Name)., with Name replaced by the assistant product's own name, such as Claude Code.")
	}
	f := st.tt("pr-body")
	if err := atomicfile.Write(f, []byte(body+"\n"), 0o644); err != nil {
		die("cannot write the description: %v", err)
	}
	defer os.Remove(f)
	out, err := h.create(st.branch, branch, title, f)
	if err != nil {
		die("%v. The branch is pushed; nothing else was done.", err)
	}
	say("%s", strings.TrimSpace(out))
	sayH("Opened a pull request of %s into %s. The user reviews and merges it; topictree never merges. After the merge, the next topictree sync brings the change in and drops this store folder's branch.", branch, st.branch)
}

// prDrop is topictree pr drop topictree/<id>: this store folder forgets a pr write's
// branch whose pull request was merged in a way that leaves no trace of its
// commits (a squash), or closed, while the remote keeps the branch. The
// remote branch is never deleted.
func prDrop(branch string) {
	st.setup()
	st.lockOrDie()
	id := strings.TrimPrefix(branch, prPrefix)
	ref := "refs/heads/" + branch
	known, kept := false, false
	for _, p := range st.prBranches() {
		if p.id == id {
			known, kept = true, p.kept
		}
	}
	if !reID.MatchString(id) || !known {
		dieH("no pull-request branch %s in this store folder; topictree status lists those that wait. Nothing changed.", branch)
	}
	tip, err := git("rev-parse", "-q", "--verify", ref)
	if err == nil && tip != "" {
		_, _ = git("update-ref", "-d", ref, tip)
	}
	st.forgetPR(id)
	if kept {
		sayH("Deleted the pull-request branch %s in this store folder, with its commits that topictree never saw at the remote. Its last commit was %s, which git keeps for a time.", branch, tip)
		return
	}
	sayH("Forgot the pull-request branch %s in this store folder; the branch on the remote is left as it is.", branch)
}
