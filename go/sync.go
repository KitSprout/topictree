package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"topictree/internal/atomicfile"
	"topictree/internal/gitrun"
)

// Combining the store folder with the remote, the check before the push, and
// the push. A combination is made without touching the working tree:
// git merge-tree computes it, commit-tree makes its commits with TopicTree's
// identity, and it is checked before anything moves; then the branch moves, by
// a guarded update, with only the files it changes updated. A combination the
// check before the push stops is put in place all the same, and nothing is
// pushed until a later commit resolves what the check found. Each stop
// is kept in the store folder's git folder for status and find --json.

// pushTries bounds the attempts at a push: a failed one is followed by a fresh
// fetch and combination.
const pushTries = 3

// stop records why a sync could not finish: outcome is what follows "sync: "
// on sync's first line, in fixed words a program can match; pend is the
// sentence a write prints after "NOT pushed:"; advice says that sync prints it
// too, under its first line; reason is the stop's reason word.
func (s *State) stop(reason stopReason, outcome, pend string, advice bool) bool {
	s.outcome, s.pend, s.advice = outcome, pend, advice
	s.recordStop(reason)
	return false
}

// syncStop is the last stop of the store folder's sync, kept in its git folder until
// an attempt takes the remote in and pushes: when it was first seen,
// whether the store folder is held back (it holds the remote's commits but cannot
// push its own) or behind (it could not take the remote in), a reason word, the
// copy's commit that brings what the check found, and the outcome in sync's
// fixed words.
type syncStop struct{ since, state, reason, commit, outcome string }

// stopReason is the reason word of a kept stop, given where the stop is made.
type stopReason string

const (
	reasonCheck       stopReason = "check"
	reasonPushFailed  stopReason = "push failed"
	reasonConflict    stopReason = "conflict"
	reasonUncommitted stopReason = "uncommitted"
	reasonUnreachable stopReason = "unreachable"
	reasonRewritten   stopReason = "rewritten"
	reasonDiverged    stopReason = "diverged"
	reasonNewerFormat stopReason = "newer format"
	reasonOther       stopReason = "other"
	// reasonWaiting is only the derived view's (reads3.go): no stop is made with it.
	reasonWaiting stopReason = "waiting"
)

// stopState is the state a stop of this reason is kept in: held back for
// a check and a failed push, behind for the rest.
var stopState = map[stopReason]string{
	reasonCheck:       "held back",
	reasonPushFailed:  "held back",
	reasonConflict:    "behind",
	reasonUncommitted: "behind",
	reasonUnreachable: "behind",
	reasonRewritten:   "behind",
	reasonDiverged:    "behind",
	reasonNewerFormat: "behind",
	reasonOther:       "behind",
}

// recordStop keeps the stop just made; the same state and reason seen again
// keep the time they were first seen.
func (s *State) recordStop(reason stopReason) {
	if s.gitDir == "" {
		return
	}
	state := stopState[reason]
	since := s.stamp()
	old, had := s.readStop()
	if had && old.state == "held back" && state == "behind" && reason != reasonConflict {
		// format 3: the folder's own commits still bring the problem; a remote
		// out of reach does not end that, and a pull-request check-in still
		// sees it
		return
	}
	if had && old.state == state && old.reason == string(reason) {
		since = old.since
	}
	commit := ""
	if reason == reasonCheck {
		commit = s.stopCommit
	}
	one := func(v string) string { return strings.Join(strings.Fields(v), " ") }
	body := "since: " + since + "\nstate: " + state + "\nreason: " + string(reason) + "\ncommit: " + one(commit) + "\noutcome: " + one(s.outcome) + "\n"
	_ = atomicfile.Write(s.tt("sync-stop"), []byte(body), 0o644)
}

// readStop is the kept stop, if there is one.
func (s *State) readStop() (syncStop, bool) {
	x, ok, _ := s.readSavedStop()
	return x, ok
}

func (s *State) readSavedStop() (syncStop, bool, error) {
	var x syncStop
	if s.gitDir == "" {
		return x, false, nil
	}
	b, err := os.ReadFile(s.tt("sync-stop"))
	if os.IsNotExist(err) {
		return x, false, nil
	}
	if err != nil {
		return x, false, err
	}
	for _, l := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch k {
		case "since":
			x.since = v
		case "state":
			x.state = v
		case "reason":
			x.reason = v
		case "commit":
			x.commit = v
		case "outcome":
			x.outcome = v
		}
	}
	return x, x.state != "", nil
}

// clearStop forgets the kept stop once an attempt has taken the remote in;
// with keepHeld a held-back copy stays held back, since only a check that
// passes or a push ends that.
func (s *State) clearStop(keepHeld bool) {
	if s.gitDir == "" {
		return
	}
	if keepHeld {
		if x, ok := s.readStop(); ok && x.state == "held back" {
			return
		}
	}
	_ = os.Remove(s.tt("sync-stop"))
}

// stamp is now in the store's time zone, as records' times are written.
func (s *State) stamp() string {
	now, _ := clock()
	loc := time.UTC
	if set := headSettings(); set != nil && set.Loc != nil {
		loc = set.Loc
	}
	return now.In(loc).Format("2006-01-02T15:04:05")
}

// syncStopJSON is find --json's top-level key sync_stop: null when nothing
// stands in the way; the kept stop, else the state derived
// from the refs (reads3.go), with the remote's commits not taken in and a
// newer remote format beside it.
func syncStopJSON() string {
	x, ok, v := st.stopView3()
	if !ok {
		return "null"
	}
	commit, newer := "null", "null"
	if x.commit != "" {
		commit = jsonString(x.commit)
	}
	if v.newer != "" {
		newer = jsonString(v.newer)
	}
	return `{"state":` + jsonString(x.state) + `,"reason":` + jsonString(x.reason) + `,"outcome":` + jsonString(x.outcome) +
		`,"commit":` + commit + `,"since":` + jsonString(x.since) + `,"not_taken_in":` + strconv.Itoa(v.n) + `,"newer_format":` + newer + `}`
}

// autoSyncOff: is automatic sync switched off in this store folder? The switch is the
// machine's, kept in the store folder's git folder and never pushed.
func (s *State) autoSyncOff() bool {
	off, _ := s.readAutoSync()
	return off
}

func (s *State) readAutoSync() (bool, error) {
	if s.scratch {
		return true, nil // a batch's scratch worktree fetches and pushes nothing: the batch pushes once
	}
	b, err := os.ReadFile(s.tt("sync"))
	return err == nil && strings.TrimSpace(string(b)) == "off", err
}

// switchAutoSync is topictree sync off and topictree sync on.
func (s *State) switchAutoSync(on bool) {
	off := s.autoSyncOff()
	switch {
	case on && !off:
		say("automatic sync is already on for this store folder.")
	case !on && off:
		say("automatic sync is already off for this store folder.")
	case on:
		if err := os.Remove(s.tt("sync")); err != nil && !os.IsNotExist(err) {
			die("cannot turn automatic sync on: %v", err)
		}
		say("automatic sync turned on for this store folder: writes fetch, combine and push again.")
	default:
		if err := atomicfile.Write(s.tt("sync"), []byte("off\n"), 0o644); err != nil {
			die("cannot turn automatic sync off: %v", err)
		}
		say("automatic sync turned off for this store folder: writes stay here, and topictree sync pushes them; reading commands do not fetch.")
	}
}

// headSettings are the settings the store folder's HEAD holds: what its commits are
// made and combined by, whatever an uncommitted edit says.
func headSettings() *Settings {
	t, err := treeSource("HEAD")
	if err != nil {
		return loadSettings()
	}
	return settingsAt(t)
}

// syncMode is how this store folder combines: merge or rebase, as topictree.yaml says,
// or the safe form, with why, while the file cannot be used or its sync value
// is bad: then nothing is merged or re-applied under guessed settings.
func syncMode(set *Settings) (mode, why string) {
	switch {
	case set.Missing || set.NotPlain != "" || set.Broken || set.NoOwners || set.NotFormat3:
		return "safe", settingsFile + " cannot be used"
	case set.SyncBad:
		return "safe", "the sync value in " + settingsFile + " is not merge or rebase"
	}
	return set.Sync, ""
}

// syncIn fetches the configured branch and takes the remote in by the store's
// mode. When the store folder holds commits the remote lacks, the combination is made
// off the working tree and checked (the check before the push) before
// anything moves; then the branch moves and only the files the combination
// changes are updated, and nothing is changed when one of them holds an
// uncommitted change. A combination the check stops is put in place all
// the same, and the stop is returned: nothing is pushed until a later commit
// resolves it. Commits that arrive and fail the checks raise an ALERT
// once they are taken in, and are taken in all the same. It returns
// false with the reason set when it could not finish.
func (s *State) syncIn() bool {
	if !hasRemote() {
		return true
	}
	set := headSettings()
	if set.NewerFormat != "" {
		// A newer format stops TopicTree: nothing is taken in or pushed.
		w := fmt.Sprintf("the data is in format %s, newer than this topictree understands (%d); update topictree", set.NewerFormat, newestFormat)
		return s.stop(reasonOther, "stopped, "+w, w, false)
	}
	before, _ := git("rev-parse", "-q", "--verify", s.remoteRef())
	start := time.Now()
	if _, err := gitNet("fetch", "-q", "origin", "+refs/heads/"+s.branch+":"+s.remoteRef()); err != nil {
		if strings.Contains(err.Error(), "couldn't find remote ref") {
			if s.remoteNeverHeld() {
				return true // the store's first commit makes the branch
			}
			s.sawRemote("", start)
			w := "the branch '" + s.branch + "' does not exist on the remote"
			return s.stop(reasonOther, "stopped, "+w, w, false)
		}
		return s.stop(reasonUnreachable, "stopped, the remote cannot be reached: "+err.Error(), "cannot reach the remote: "+err.Error(), false)
	}
	_ = os.WriteFile(s.tt("last-fetch"), []byte(strconv.FormatInt(time.Now().Unix(), 10)+"\n"), 0o644)
	r, err := git("rev-parse", "-q", "--verify", s.remoteRef())
	if err != nil || r == "" {
		w := "the branch '" + s.branch + "' does not exist on the remote"
		return s.stop(reasonOther, "stopped, "+w, w, false)
	}
	s.sawRemote(r, start) // what the remote holds now, for the reads (reads3.go)
	{
		// The fetched commit's format, before any sweep or placing; only a
		// newer format holds back, so a repair of an unusable file still arrives.
		// Where the folder's own settings cannot be used, they are
		// read as format 3's: the check holds too.
		if t, err := treeSource(r); err == nil {
			if f := settingsAt(t).NewerFormat; f != "" {
				s.newerFormat = f
				// origin/<branch> stays as it was, so that no later call builds on
				// what this one held back
				w := newerRemote(f) + "; update topictree"
				if err := s.restoreRemoteRef(before); err != nil {
					w += "; and origin/" + s.branch + " could not be set back (" + err.Error() + "): tell the user before anything is written here"
				}
				return s.stop(reasonNewerFormat, "stopped, "+w, w, false)
			}
		}
	}
	if base := s.baseOr(""); base != "" && !gitOK("merge-base", "--is-ancestor", base, r) {
		s.rewritten = true
		return s.stop(reasonRewritten, "stopped, the remote branch was rewritten", "the remote branch was rewritten", false)
	}
	s.prSweep() // the branches of pr writes: merged or gone ones are dropped here, waiting ones pushed
	if err := s.writeBase(r); err != nil {
		// without it a later rewind of the remote would not be seen
		w := "the store folder's git folder cannot be written (" + err.Error() + ")"
		return s.stop(reasonOther, "stopped, "+w, w+"; nothing was taken in. Tell the user", true)
	}
	head, err := git("rev-parse", "HEAD")
	if err != nil {
		return s.stop(reasonOther, "stopped, the store folder has no commit", "the store folder has no commit", false)
	}
	if gitOK("merge-base", "--is-ancestor", r, head) {
		// Nothing arrived that the store folder lacks: the store folder is no longer behind,
		// but a held-back copy stays so until a check passes or a push.
		s.clearStop(true)
		return true
	}
	next, reapplied := r, 0
	var dropped []string
	var held error // what the check before the push found, the combination put in place all the same
	if !gitOK("merge-base", "--is-ancestor", head, r) {
		// Both moved: the store folder holds commits the remote lacks.
		mode, why := syncMode(set)
		if mode == "safe" {
			return s.stop(reasonDiverged, "stopped, diverged in the safe form: "+why,
				"the remote moved and this store folder holds commits it lacks; while "+why+", sync takes the remote in by fast-forward only and never merges. Fix "+settingsFile+" (topictree check lists its problems), then run topictree sync again", true)
		}
		if !gitrun.AtLeast(2, 38) {
			_, _, v := gitrun.Version()
			return s.stop(reasonOther, "stopped, git "+v+" cannot combine; TopicTree needs git 2.38 or later",
				"combining with the remote needs git 2.38 or later; this machine's git is "+v, false)
		}
		var conflict []string
		next, conflict, reapplied, dropped, err = s.combine(mode, head, r, set)
		if err != nil {
			return s.stop(reasonOther, "stopped, the combination failed: "+err.Error(), "the combination with the remote failed: "+err.Error()+"; nothing was changed. Tell the user", true)
		}
		if len(conflict) > 0 {
			paths := strings.Join(conflict, ", ")
			waiting := ""
			if n := len(s.proposals()); n > 0 {
				waiting = " First: " + waitWord(n) + " for the user's confirmation in this store folder (topictree status lists them); they stay as they are, and a reset of the store folder would lose them."
			}
			return s.stop(reasonConflict, "stopped, conflict in "+paths,
				"the combination with the remote stopped on a conflict in "+paths+"; nothing of it is left in the store folder, and TopicTree merges no text itself."+waiting+" Run topictree resolve: it sets aside this store folder's unpushed commits that changed "+paths+", keeps this store folder's version, takes the remote's commits in and pushes the rest; then the change is redone on the new version. A script, with no assistant to redo it, tells the user.", true)
		}
		held = s.pushCheck(r, next)
	}
	if !s.putInPlace(head, next) {
		return false
	}
	if reapplied > 0 {
		s.reapplied = reapplied // the last combination's count: a retry re-applies the same commits again
	}
	if len(dropped) > 0 {
		say("note: left out %s whose change the remote holds already: %s", countOf(len(dropped), "commit"), strings.Join(dropped, "; "))
	}
	for _, l := range arrivingLeaks(head, r) {
		s.alertLeak(l, "HEAD")
	}
	if held != nil {
		if c := findClash(s.remoteRef()); c != nil {
			// a number taken on the remote is told as such, naming the task
			// and its renumbering
			return s.stop(reasonOther, "stopped, a number taken on the remote", c.text(headSettings()), true)
		}
		return s.checkStop(held, true)
	}
	if x, ok := s.readStop(); ok && x.reason == "push failed" && next != r {
		// The store folder still holds commits the remote lacks, and no push has gone
		// through since the one that failed: only a push ends that.
		return true
	}
	s.clearStop(false)
	return true
}

// remoteNeverHeld says whether the remote holds no branch at all while this
// store folder never saw its configured branch there: the first push then
// makes the branch, init's own or a later one after init stopped.
func (s *State) remoteNeverHeld() bool {
	if s.emptyRemote {
		return true
	}
	if exists(s.basePath()) {
		return false
	}
	out, err := gitNet("ls-remote", "--heads", "origin")
	if err != nil || strings.TrimSpace(out) != "" {
		return false
	}
	s.emptyRemote = true
	return true
}

// checkStop is the stop of the check before the push. The commits it names
// were never pushed; TopicTree neither changes nor removes them, and nothing
// is pushed until what they bring is resolved, which is the user's. With
// combined, the combination was put in place all the same.
func (s *State) checkStop(err error, combined bool) bool {
	p := strings.TrimSuffix(err.Error(), ".")
	s.problem = p
	s.stopCommit = ""
	var b *broughtErr
	if errors.As(err, &b) {
		s.stopCommit = b.commit
	} else if m := reCommitLead.FindString(p); m != "" {
		// a problem one commit brings by itself: that commit's title
		s.stopCommit, _ = git("log", "-1", "--format=%s", strings.TrimSuffix(strings.TrimPrefix(m, "commit "), ": "))
	}
	taken := ""
	if combined {
		taken = "; the remote's commits are taken in all the same"
	}
	return s.stop(reasonCheck, "stopped by the check before the push: "+p,
		"the check before the push stopped it: "+p+taken+". Nothing is pushed until it is resolved: tell the user, and never add a commit to cover it", true)
}

// broughtErr is a problem the store folder's commits bring, with the title of the
// commit that brings it.
type broughtErr struct{ msg, commit string }

func (e *broughtErr) Error() string { return e.msg }

// mergeTree runs git merge-tree on two commits: the tree of their merge, or
// the paths in conflict.
func mergeTree(a, b string) (tree string, conflict []string, err error) {
	out, errOut, err := gitCmd(0, nil, "merge-tree", "--write-tree", "--name-only", "-z", a, b)
	f := strings.Split(out, "\x00")
	var ee *exec.ExitError
	switch {
	case err == nil && f[0] != "":
		return f[0], nil, nil
	case errors.As(err, &ee) && ee.ExitCode() == 1:
		seen := map[string]bool{}
		for _, p := range f[1:] {
			if p == "" {
				break
			}
			// a file here where the other side has a folder is named after its commit
			p = strings.TrimSuffix(strings.TrimSuffix(p, "~"+a), "~"+b)
			if !seen[p] {
				seen[p] = true
				conflict = append(conflict, p)
			}
		}
		if len(conflict) == 0 {
			conflict = []string{"a file git did not name"}
		}
		return "", conflict, nil
	}
	return "", nil, fmt.Errorf("%s", gitrun.FirstLine(errOut, err))
}

// commitTree makes a commit object of a tree, with these parents and this
// message, under the environment given (the identity); no ref moves.
func commitTree(tree string, parents []string, msg string, env []string) (string, error) {
	f, err := writeMessage(msg)
	if err != nil {
		return "", err
	}
	defer os.Remove(f)
	args := []string{"commit-tree", "--no-gpg-sign", tree}
	for _, p := range parents {
		args = append(args, "-p", p)
	}
	out, errOut, err := gitCmdEnv(0, nil, env, append(args, "-F", f)...)
	if err != nil {
		return "", fmt.Errorf("%s", gitrun.FirstLine(errOut, err))
	}
	return strings.TrimSpace(out), nil
}

// mergeCommit is the merge of the remote's head r into the store folder's head, made
// without touching the working tree; it carries TopicTree's identity and the
// message of 3.8. A conflict returns its paths and makes nothing.
func (s *State) mergeCommit(head, r string, set *Settings) (string, []string, error) {
	tree, conflict, err := mergeTree(head, r)
	if err != nil || len(conflict) > 0 {
		return "", conflict, err
	}
	c, err := commitTree(tree, []string{head, r}, syncMessage(s.host, s.branch, r, set), identEnv(set))
	return c, nil, err
}

// combine brings the store folder's head and the remote's head r together as
// the store's sync mode says. Where a re-apply would lose what a merge among
// the unpushed commits made of them, the remote is merged in a rebase store too.
func (s *State) combine(mode, head, r string, set *Settings) (next string, conflict []string, n int, dropped []string, err error) {
	if mode == "rebase" {
		same, err := s.reappliesWhole(head, r, set)
		if err != nil {
			return "", nil, 0, nil, err
		}
		if same {
			return s.reapply(head, r, set)
		}
	}
	next, conflict, err = s.mergeCommit(head, r, set)
	return next, conflict, 0, nil, err
}

// reappliesWhole says whether the store folder's unpushed commits, made again
// one after the other without the merges among them, give the files head holds.
// They do not where a merge holds changes of its own (words added while
// merging, a conflict settled by hand), nor where one line of history takes
// back what the other line changed too. Commits without a merge always do.
func (s *State) reappliesWhole(head, r string, set *Settings) (bool, error) {
	differ, can, err := s.reappliedApart(head, r, set, nil)
	return can && len(differ) == 0, err
}

// reappliedApart names the files that would differ from head's if the unpushed
// commits, but for those in skip, were made again without the merges among
// them; can is false where they cannot be made again at all.
func (s *State) reappliedApart(head, r string, set *Settings, skip map[string]bool) (differ []string, can bool, err error) {
	merges, err := git("rev-list", "--merges", r+".."+head)
	if err != nil || merges == "" {
		return nil, err == nil, err
	}
	base, err := git("merge-base", r, head)
	if err != nil {
		return nil, false, err
	}
	again, conflict, _, _, err := s.reapplyBut(head, base, set, skip)
	if err != nil || len(conflict) > 0 {
		return nil, false, nil // a merge of the whole is still possible
	}
	made, err := git("rev-parse", again+"^{tree}")
	if err != nil {
		return nil, false, err
	}
	own, err := git("rev-parse", head+"^{tree}")
	if err != nil || made == own {
		return nil, err == nil, err
	}
	differ = changedPaths(again, head)
	return differ, len(differ) > 0, nil
}

// tempIdent is the identity of the temporary commits a re-apply makes and
// drops; they never reach a branch.
var tempIdent = []string{"GIT_AUTHOR_NAME=topictree", "GIT_AUTHOR_EMAIL=topictree@topictree.invalid", "GIT_AUTHOR_DATE=1000000000 +0000",
	"GIT_COMMITTER_NAME=topictree", "GIT_COMMITTER_EMAIL=topictree@topictree.invalid", "GIT_COMMITTER_DATE=1000000000 +0000"}

// pickTree is the tree of commit c's change made on onto, as a cherry-pick
// makes it: git merge-tree of onto and c with c's parent as their merge base,
// pinned by two temporary commits that share a parent holding that tree, so
// that it works from git 2.38 on.
func pickTree(parent, onto, c string) (string, []string, error) {
	var trees [3]string
	for i, rev := range []string{parent, onto, c} {
		t, err := git("rev-parse", rev+"^{tree}")
		if err != nil {
			return "", nil, err
		}
		trees[i] = t
	}
	base, err := commitTree(trees[0], nil, "base\n", tempIdent)
	if err != nil {
		return "", nil, err
	}
	ours, err := commitTree(trees[1], []string{base}, "ours\n", tempIdent)
	if err != nil {
		return "", nil, err
	}
	theirs, err := commitTree(trees[2], []string{base}, "theirs\n", tempIdent)
	if err != nil {
		return "", nil, err
	}
	return mergeTree(ours, theirs)
}

// rawMessage is a commit's message exactly as stored.
func rawMessage(c string) (string, error) {
	out, err := git("cat-file", "commit", c)
	if err != nil {
		return "", err
	}
	_, msg, ok := strings.Cut(out, "\n\n")
	if !ok {
		return "", nil
	}
	return msg + "\n", nil
}

// reapply puts the store folder's unpushed commits on the remote's head r, oldest
// first, without touching the working tree: each keeps its author, its
// date and its message, TopicTree's own and hand commits alike, and takes
// TopicTree's identity as committer, so a machine without a git identity
// cannot stop it part-way. A commit whose change the remote holds already is
// left out, and named in dropped; one that was empty from the start is kept;
// a merge commit is not re-applied, the commits it joined are, as git rebase
// does (reappliesWhole says where that loses something). A conflict returns its paths and makes nothing.
func (s *State) reapply(head, r string, set *Settings) (next string, conflict []string, n int, dropped []string, err error) {
	return s.reapplyBut(head, r, set, nil)
}

// reapplyBut is reapply without the commits in skip.
func (s *State) reapplyBut(head, r string, set *Settings, skip map[string]bool) (next string, conflict []string, n int, dropped []string, err error) {
	list, err := git("rev-list", "--reverse", "--topo-order", "--no-merges", r+".."+head)
	if err != nil {
		return "", nil, 0, nil, err
	}
	env := committerEnv(set)
	onto := r
	for _, c := range strings.Fields(list) {
		if skip[c] {
			continue
		}
		parent, err := git("rev-parse", c+"^")
		if err != nil {
			return "", nil, 0, nil, err
		}
		was, _ := git("rev-parse", parent+"^{tree}")
		own, _ := git("rev-parse", c+"^{tree}")
		tree, conflict, err := pickTree(parent, onto, c)
		if err != nil || len(conflict) > 0 {
			return "", conflict, 0, nil, err
		}
		if t, _ := git("rev-parse", onto+"^{tree}"); t == tree && was != own {
			title, _ := git("log", "-1", "--format=%h %s", c)
			dropped = append(dropped, title) // its change is on the remote already
			continue
		}
		info, err := git("log", "-1", "--format=%an%x00%ae%x00%ad", "--date=raw", c)
		f := strings.Split(info, "\x00")
		if err != nil || len(f) != 3 {
			return "", nil, 0, nil, fmt.Errorf("cannot read the author of %s", short(c, 7))
		}
		msg, err := rawMessage(c)
		if err != nil {
			return "", nil, 0, nil, err
		}
		e := append(append([]string{}, env...), "GIT_AUTHOR_NAME="+f[0], "GIT_AUTHOR_EMAIL="+f[1], "GIT_AUTHOR_DATE="+f[2])
		made, err := commitTree(tree, []string{onto}, msg, e)
		if err != nil {
			return "", nil, 0, nil, err
		}
		onto, n = made, n+1
	}
	return onto, nil, n, dropped, nil
}

var reEntry = regexp.MustCompile(`(?:Entry|working tree file) '([^']+)'`)

// changedPaths are the paths whose entries differ between two commits.
func changedPaths(a, b string) []string {
	out, err := git("diff", "--name-only", "-z", "--no-renames", a, b)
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

// inTheWay names a file or folder of the working tree that git does not hold
// where the combination adds a file, at its path or at a folder above it. git's
// own update stops on an untracked file but overwrites one it ignores without
// a word; both count as uncommitted changes.
func inTheWay(old, next string) string {
	out, err := git("diff", "--name-only", "-z", "--no-renames", "--diff-filter=A", old, next)
	if err != nil || out == "" {
		return ""
	}
	var held map[string]bool
	tracked := func(p string) bool {
		if held == nil {
			held = map[string]bool{}
			all, _ := git("ls-files", "-z")
			for _, q := range strings.Split(all, "\x00") {
				held[q] = true
			}
		}
		return held[p]
	}
	for _, p := range strings.Split(out, "\x00") {
		if p == "" {
			continue
		}
		parts := strings.Split(p, "/")
		for i := 1; i <= len(parts); i++ {
			q := strings.Join(parts[:i], "/")
			fi, err := os.Lstat(filepath.FromSlash(q))
			if err != nil {
				break // absent from here on
			}
			if i < len(parts) && fi.IsDir() {
				continue
			}
			if fi.IsDir() {
				// a folder that next makes a file: what git holds in it is
				// checked by git itself
				if u := notHeld(q, tracked); u != "" {
					return u
				}
				break
			}
			if !tracked(q) {
				return q
			}
			break // a file git holds: its own check decides
		}
	}
	return ""
}

// stagedAcross names a staged file that commit old does not hold so, beneath
// one of the paths that differ in next or on the way to one: a file and a
// folder change places there. git's read-tree takes such an entry out of the
// index, and its file away, without a word. place is the topmost path where the
// two change places. An entry at a path that itself
// differs is git's own to refuse, and one that next holds the same loses
// nothing.
func stagedAcross(old, next string, paths []string) (file, place string, err error) {
	staged := func(c string) (map[string]bool, error) {
		out, _, err := gitCmd(0, nil, "diff-index", "--cached", "--name-only", "-z", "--no-renames", "--diff-filter=d", c, "--")
		if err != nil {
			return nil, err
		}
		m := map[string]bool{}
		for _, p := range strings.Split(out, "\x00") {
			if p != "" {
				m[p] = true
			}
		}
		return m, nil
	}
	mine, err := staged(old)
	if err != nil || len(mine) == 0 {
		return "", "", err
	}
	other, err := staged(next)
	if err != nil {
		return "", "", err
	}
	changed, above := map[string]bool{}, map[string]bool{}
	folders := func(p string, f func(string)) {
		for i := range p {
			if p[i] == '/' {
				f(p[:i])
			}
		}
	}
	for _, p := range paths {
		changed[p] = true
		folders(p, func(d string) { above[d] = true })
	}
	for p := range mine {
		if !other[p] || file != "" && file < p {
			continue
		}
		at := ""
		if above[p] {
			at = p
		}
		folders(p, func(d string) {
			if changed[d] && at == "" {
				at = d
			}
		})
		if at != "" {
			file, place = p, at
		}
	}
	return file, place, nil
}

// inPlaceOf names a file where git holds a folder over one of these paths, or
// a link there: git takes the files under it for absent, replaces a link
// without a word and refuses a file by the name of one of those, and neither
// can be checked in.
func inPlaceOf(old, next string, paths []string) string {
	p := onTheWay(next, paths)
	if p == "" {
		return ""
	}
	if fi, err := os.Lstat(filepath.FromSlash(p)); err == nil && fi.Mode()&os.ModeSymlink != 0 || gitOK("cat-file", "-e", old+":"+p) {
		return p
	}
	return ""
}

// notHeld names a file under a folder that git does not hold; the folder
// itself where it cannot be read.
func notHeld(dir string, held func(string) bool) string {
	found := ""
	err := filepath.WalkDir(filepath.FromSlash(dir), func(f string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p := filepath.ToSlash(f); !d.IsDir() && !held(p) {
			found = p
			return filepath.SkipAll
		}
		return nil
	})
	if err != nil {
		return dir
	}
	return found
}

// takeOut is how what is staged at a place is kept and taken out of the way of
// a sync. The command touches the index alone, so that nothing is lost where
// the move was forgotten.
func (s *State) takeOut(place string) string {
	return "move " + place + " out of the store folder, if it still lies there, and take it out of the index (git -C " + shellWords([]string{s.copy}) + " restore --staged -- " + shellWords([]string{":(literal)" + place}) + "), then run topictree sync"
}

// putInPlace updates the index and the working tree from old to next for the
// files that differ, and nothing else, then moves the store folder's branch to next,
// in the order git's own fast-forward takes. A dry run comes first, so that a
// file holding an uncommitted change, staged or not, or a file git does not
// hold where next adds one, stops it with nothing changed; the branch
// moves only by a guarded update, never over a commit another writer made
// meanwhile.
func (s *State) putInPlace(old, next string) bool {
	if old == next {
		return true
	}
	paths := changedPaths(old, next)
	p, place, err := stagedAcross(old, next, paths)
	if err != nil {
		return s.uncommittedStop("", err)
	}
	if p != "" {
		return s.stop(reasonUncommitted, "stopped, uncommitted change in "+p,
			p+" is staged and not committed, and in the combination with the remote a file and a folder change places there, which would take it away; TopicTree changed nothing. Tell the user, who can commit it (git -C "+shellWords([]string{s.copy})+" commit), or "+s.takeOut(place)+". Once the sync has gone through, git restore <file> brings back what git status names as deleted", true)
	}
	if p := inPlaceOf(old, next, paths); p != "" {
		return s.stop(reasonUncommitted, "stopped, uncommitted change in "+p,
			p+" stands where the combination with the remote has a folder, and would be replaced; TopicTree changed nothing. Tell the user, who can move it to another name or place, then run topictree sync. Once that has gone through, git restore <file> brings back what git status names as deleted", true)
	}
	if p := inTheWay(old, next); p != "" {
		return s.uncommittedAt(p)
	}
	// A file TopicTree wrote after a commit of its own holds what the index
	// names, with the index's note of its time and size out of date: the note
	// is refreshed, so that only a file whose content differs counts as changed.
	_, _, _ = gitCmd(0, nil, "update-index", "-q", "--refresh")
	if _, errOut, err := gitCmd(0, nil, "read-tree", "-m", "-u", "-n", old, next); err != nil {
		return s.uncommittedStop(errOut, err)
	}
	// A call killed between updating the files and moving the branch leaves
	// the combination staged: the mark lets the next call finish it.
	if err := atomicfile.Write(s.tt("placing"), []byte(old+" "+next+"\n"), 0o644); err != nil {
		w := strings.TrimSuffix(err.Error(), ".")
		return s.stop(reasonOther, "stopped, the store folder could not be updated: "+w, "the store folder could not be updated: "+w+"; nothing was changed. Tell the user", true)
	}
	if _, errOut, err := gitCmd(0, nil, "read-tree", "-m", "-u", old, next); err != nil {
		_ = os.Remove(s.tt("placing"))
		return s.uncommittedStop(errOut, err)
	}
	dieAt("after-files")
	ref := "refs/heads/" + s.branch
	if _, err := git("update-ref", "-m", "topictree sync", ref, next, old); err != nil {
		// Another writer committed between the two steps. Unless that commit
		// took the combination's files in, they go back as they were.
		cur, _ := git("rev-parse", "HEAD")
		if !sameAt(cur, next, changedPaths(old, next)) {
			_, _, _ = gitCmd(0, nil, "read-tree", "-m", "-u", next, old)
		}
		_ = os.Remove(s.tt("placing"))
		return s.stop(reasonOther, "stopped, the store folder's branch moved meanwhile",
			"the store folder's branch moved while TopicTree combined it with the remote (another writer committed); the combination was not put in place. Run the command again", true)
	}
	_ = os.Remove(s.tt("placing"))
	return true
}

// sameAt: do two commits hold the same entries at these paths?
func sameAt(a, b string, paths []string) bool {
	if len(paths) == 0 {
		return true
	}
	return gitOK(append([]string{"diff", "--quiet", "--no-renames", a, b, "--"}, paths...)...)
}

// indexAt: does the index hold commit c's entries at these paths?
func indexAt(c string, paths []string) bool {
	if len(paths) == 0 {
		return true
	}
	return gitOK(append([]string{"diff-index", "--cached", "--quiet", "--no-renames", c, "--"}, paths...)...)
}

// worktreeAt: does the working tree hold every one of these paths as commit
// a or commit b has it (absent where that commit has no entry)? Then nothing
// but an interrupted update of TopicTree's own touched them.
func worktreeAt(a, b string, paths []string) bool {
	blob := func(rev, p string) string {
		h, err := git("rev-parse", "-q", "--verify", rev+":"+p)
		if err != nil {
			return ""
		}
		return h
	}
	for _, p := range paths {
		have := ""
		if _, err := os.Lstat(filepath.FromSlash(p)); err == nil {
			h, err := git("hash-object", "--", p)
			if err != nil {
				return false
			}
			have = h
		}
		if have != blob(a, p) && have != blob(b, p) {
			return false
		}
	}
	return true
}

// onTheWay names a file or a link that stands where commit next has a folder
// over one of these paths, and that was put there since: git would replace it
// without a word. One that is itself among the paths is a file next turns into
// a folder, whose content worktreeAt has compared.
func onTheWay(next string, paths []string) string {
	changed := map[string]bool{}
	for _, p := range paths {
		changed[p] = true
	}
	const (
		folder = iota + 1
		absent
		other
	)
	kind := map[string]int{} // what stands at a folder's path
	for _, p := range paths {
		for i := range p {
			if p[i] != '/' {
				continue
			}
			d := p[:i]
			if kind[d] == 0 {
				switch fi, err := os.Lstat(filepath.FromSlash(d)); {
				case err != nil:
					kind[d] = absent
				case fi.IsDir():
					kind[d] = folder
				default:
					kind[d] = other
				}
			}
			if kind[d] == folder {
				continue
			}
			if kind[d] == other && !changed[d] && gitOK("cat-file", "-e", next+":"+p) {
				return d
			}
			break // absent from here on
		}
	}
	return ""
}

// finishPlacing completes what a call killed inside putInPlace left (its
// mark): with the branch still where it was, an index that holds the
// combination gets the branch moved to it, and files left half updated are
// brought to the combination first; files never touched mean nothing was
// changed. A later commit that took the combination in leaves nothing to do.
// It returns why it could not, the mark kept, so that a write waits.
func (s *State) finishPlacing() string {
	b, err := os.ReadFile(s.tt("placing"))
	if err != nil {
		return ""
	}
	f := strings.Fields(string(b))
	if len(f) != 2 {
		_ = os.Remove(s.tt("placing"))
		return ""
	}
	old, next := f[0], f[1]
	head, _ := git("rev-parse", "HEAD")
	paths := changedPaths(old, next)
	stuck := "an interrupted sync left the store folder part-way between its commit and the remote's (" + strings.Join(paths, ", ") + "); git -C " + shellWords([]string{s.copy}) + " status shows what differs"
	if lock := filepath.Join(s.gitDir, "index.lock"); exists(lock) {
		stuck += "; git's index lock (" + lock + ") is present: another git command is running there, or one was killed: remove it once no git command runs there, then run topictree sync"
	}
	switch {
	case head == next:
	case head == old:
		switch {
		case indexAt(next, paths):
		case indexAt(old, paths) && worktreeAt(old, old, paths):
			_ = os.Remove(s.tt("placing")) // the files were never updated: nothing was changed
			return ""
		case s.mergeByHand(paths) != "":
			// Finishing would take git's versions of a conflict, and what the
			// user settled of it in the file, away.
			return stuck + "; " + s.mergeByHand(paths)
		case indexAt(old, paths) && worktreeAt(old, next, paths):
			if p := onTheWay(next, paths); p != "" {
				return stuck + "; " + p + " is in the way of a folder that the remote's version has: move it to another name or place, then run topictree sync, which finishes this"
			}
			if p, place, err := stagedAcross(old, next, paths); err != nil {
				return stuck
			} else if p != "" {
				return stuck + "; " + p + " is staged where the remote's version has something else: " + s.takeOut(place) + ", which finishes this"
			}
			if _, _, err := gitCmd(0, nil, "read-tree", "--reset", "-u", old, next); err != nil {
				return stuck
			}
		default:
			return stuck
		}
		if _, err := git("update-ref", "-m", "topictree sync", "refs/heads/"+s.branch, next, old); err != nil {
			return stuck
		}
		s.finishedPlacing = true
		say("note: finished a combination with the remote that an interrupted call began")
	case sameAt(head, next, paths):
		// a later commit took the combination's files in
	case s.mergeByHand(paths) != "":
		return stuck + "; " + s.mergeByHand(paths)
	default:
		note := strings.Replace(stuck, "between its commit and the remote's", "between a later commit and the remote's", 1)
		if way := s.placedOver(head, next, paths); way != "" {
			say("note: %s; %s. Tell the user.", note, way)
			return "" // the mark stays until that is done
		}
		if !worktreeAt(head, head, paths) || !indexAt(head, paths) {
			say("note: %s. Tell the user.", note)
		}
	}
	_ = os.Remove(s.tt("placing"))
	return ""
}

// placedOver says how to put aside the files that an interrupted sync placed
// and that a commit by hand since does not hold; "" when there are none. They
// are named, not touched: only files that hold what the remote's version has,
// so that the next sync brings them again, and of which nothing is staged. A
// git stash keeps what a person writes in one of them meanwhile.
func (s *State) placedOver(head, next string, paths []string) string {
	var aside []string
	for _, p := range paths {
		one := []string{p}
		if !indexAt(head, one) || worktreeAt(head, head, one) {
			continue
		}
		fi, err := os.Lstat(filepath.FromSlash(p))
		switch {
		case err != nil:
			continue // a removal: it is not in a sync's way
		case fi.IsDir():
			// The remote's version has a folder in this file's place: the
			// file comes back where all in the folder is put aside.
			if notHeld(p, func(q string) bool { return worktreeAt(next, next, []string{q}) }) == "" {
				aside = append(aside, ":(top,literal)"+p)
			}
		case plainFile(p) == nil && worktreeAt(next, next, one):
			aside = append(aside, ":(top,literal)"+p)
		}
	}
	if len(aside) == 0 {
		return ""
	}
	in := "git -C " + shellWords([]string{s.copy})
	const entry = "placed by an interrupted topictree sync"
	return in + " stash push -a -m " + shellWords([]string{entry}) + " -- " + shellWords(aside) + " puts aside what it placed; then run topictree sync, which brings the remote's version again. Once that went through, the stash entry of that name (" + in + " stash list) can go, if nothing in it is yours"
}

// mergeByHand says what of a merge that topictree did not start is not ended in
// the store folder, and how to go on; "" for none. paths are those that the
// interrupted sync changes.
func (s *State) mergeByHand(paths []string) string {
	if exists(filepath.Join(s.gitDir, "MERGE_HEAD")) {
		return "a merge that topictree did not start is in progress there: end it with git commit, or give it up with git merge --abort, then run topictree sync, which finishes this or names what is left to do"
	}
	list, err := git("diff", "--name-only", "--diff-filter=U", "-z")
	if err != nil {
		return "git cannot tell whether a file there is in conflict (" + err.Error() + ")"
	}
	if list = strings.TrimSuffix(list, "\x00"); list != "" {
		way := "then git add it, then run topictree sync, which finishes this"
		for _, p := range strings.Split(list, "\x00") {
			if slices.Contains(paths, p) { // staged, it would differ from both versions
				way = "then git add it and commit it (git status says how, in a cherry-pick or a rebase), then run topictree sync, which names what is left to do"
			}
		}
		return strings.ReplaceAll(list, "\x00", ", ") + " is in conflict there: settle it in the file, " + way
	}
	return ""
}

// uncommittedStop names the file git would not overwrite.
func (s *State) uncommittedStop(errOut string, err error) bool {
	if m := reEntry.FindStringSubmatch(errOut); m != nil {
		return s.uncommittedAt(m[1])
	}
	l := strings.TrimSuffix(gitrun.FirstLine(errOut, err), ".")
	return s.stop(reasonOther, "stopped, the store folder could not be updated: "+l, "the store folder could not be updated: "+l+"; nothing was changed. Tell the user", true)
}

// uncommittedAt is the stop for a file that holds a change not committed, or
// a file git does not hold where the combination would put one.
func (s *State) uncommittedAt(p string) bool {
	if why := s.waitsAdvice(p); why != "" {
		return s.stop(reasonUncommitted, "stopped, uncommitted change in "+p, why, true)
	}
	return s.stop(reasonUncommitted, "stopped, uncommitted change in "+p,
		p+" holds a change that is not committed, and the combination with the remote would change that file; TopicTree changed nothing and does not overwrite it. When the change is this session's own, check it in first (topictree checkin <path>, a topic page with --why); otherwise tell the user", true)
}

// pushCheck is the check before the push: every commit from r, the
// remote's head, to h, the store folder's own, against TopicTree's rules, as the
// pre-push hook checks them; then what they bring to r, compared with r alone
// as a write's problems are compared. A re-applied commit is seen by no
// pre-commit hook, so this is what holds it to the rules.
func (s *State) pushCheck(r, h string) error {
	if r == h || s.checked == r+".."+h {
		return nil
	}
	if err := rangeCheck(r, h, true); err != nil {
		return err
	}
	if err := broughtCheck(r, h); err != nil {
		return err
	}
	s.checked = r + ".." + h
	return nil
}

// broughtCheck: a problem the store holds at h that it does not hold at r.
// While the settings at r cannot be used, the format is
// not compared, as the hooks do.
func broughtCheck(r, h string) error {
	if r == zeroSHA || r == "" {
		return nil
	}
	before, err := treeSource(r)
	if err != nil {
		return err
	}
	after, err := treeSource(h)
	if err != nil {
		return err
	}
	if b := settingsAt(before); b.NewerFormat != "" {
		// Nothing of a format-3 folder is pushed onto a newer format
		return fmt.Errorf("%s; update topictree", newerRemote(b.NewerFormat))
	}
	if why := settingsTrouble(settingsAt(before)); why != "" {
		if !addsSettings(before, after) {
			warnSettings(why)
		}
		return nil
	}
	// The routes that refuse whatever is confirmed, on the new head: the
	// settings the remote holds now decide, not those each commit was made
	// under.
	if err := routesOnHead(r, h, before, after); err != nil {
		return err
	}
	sides := []*Settings{settingsAt(before)}
	// The scoped check over what the range changes; the whole store when the
	// range changes topictree.yaml or a list file.
	var brought []Problem
	scoped := false
	if changed, ok := changedBetween(before, after); ok {
		if b, a := sidesOf(before, after, changed); b != nil {
			brought, scoped = scopedIntroduced(b, a, changed)
		}
	}
	if !scoped {
		brought = introduced(loadStore(before).Problems, loadStore(after).Problems)
	}
	for _, bad := range brought {
		// A format problem the user's own commits bring was warned of at the
		// commit and is listed for repair; it holds no push back.
		if allByOwners(r, h, sides, bad.Path) {
			continue
		}
		// A file that no commit of the range touched holds the problem because
		// the settings or a list file changed under it: the commits that changed
		// those bring it, and the user's own hold no push back either.
		if len(authorsOf(r, h, bad.Path)) == 0 && allByOwners(r, h, sides, settingsFile, sides[0].Lists, settingsAt(after).Lists) && settingsBring(before, after, bad) {
			continue
		}
		p := strings.TrimSuffix(bad.plain(), ".")
		// The store folder's commit that last changed that file is the one that brings it.
		c, err := git("log", "-1", "--format=%s", r+".."+h, "--", bad.Path)
		if err == nil && c != "" {
			p += " (brought by the store folder's commit '" + c + "')"
		} else {
			c = ""
		}
		return &broughtErr{p, c}
	}
	return nil
}

// routesOnHead holds what the store folder's unpushed commits change, taken together,
// to the routes of the remote's head r: a refused or a pr path and a protected
// section stop the push, whatever settings stood when each commit was made;
// what needs a confirmation is not asked again. A change every commit
// of which is the user's passes; a change made by TopicTree's own commits alone
// is not held to operations, which its command checked.
func routesOnHead(r, h string, before, after source) error {
	out, err := git("diff", "--raw", "--no-abbrev", "--no-renames", "--ignore-submodules=none", "-z", r, h)
	if err != nil {
		return err
	}
	ch := &change{before: before, after: after}
	rt := ch.routing()
	if rt == nil {
		return nil
	}
	branch := configuredBranch()
	ops := pairOps(parseRawZ(out), before, after)
	replaced := rt.protectedReplaced(ops)
	for _, o := range ops {
		mails := authorsOf(r, h, o.path, o.to)
		user, own := len(mails) > 0, len(mails) > 0
		for _, m := range mails {
			user = user && inOwners(m, ch.ownerSides())
			own = own && ownIdentity(m, ch.ownerSides()[0])
		}
		if user {
			continue
		}
		// The write modes of the remote's head hold too: a folder it set
		// add-only takes no change of a file it holds, made before or after.
		// Records keep their own checks.
		sides := []*Settings{settingsAt(before), settingsAt(after)}
		if folder, addOnly := addOnlyOf(o.path, sides...); addOnly && o.op != "add" && !sides[0].inRecords(o.path) && !sides[1].inRecords(o.path) {
			return fmt.Errorf("%s: %s is add-only (write: add-only) on the remote's head: a file there is added, never changed or removed", o.path, folder)
		}
		heading := rt.protectedChange(o)
		if heading == "" {
			heading = replaced[o.path]
		}
		if heading != "" {
			return fmt.Errorf("%s: the change touches the protected section '%s': only the user changes a protected section", o.path, heading)
		}
		if own {
			o.free = true
		} else if o.op == "delete" && ch.set().inRecords(o.path) {
			if rec, ok := ch.wasRecord(o.path); ok && rec.Test {
				o.free = true
			}
		}
		if hh := rt.holds(o); hh != nil && hh.class != "ask" {
			return fmt.Errorf("%s", hh.commitRefusal(branch))
		}
	}
	return nil
}

func pendingCount(remoteRef string) string {
	n, err := git("rev-list", "--count", remoteRef+"..HEAD")
	if err != nil {
		return "?"
	}
	return n
}

// pushOut pushes the configured branch with every commit the store folder holds
// beyond the remote, TopicTree's own and hand commits alike, once they pass
// the check before the push, or none of them; the pre-push hook
// checks them again. A failed push is tried again after a fresh fetch and
// combination, pushTries times at most.
func (s *State) pushOut() bool {
	defer debugPhase("push")()
	s.pushed = 0
	if !hasRemote() {
		return true
	}
	for attempt := 1; ; attempt++ {
		if !gitOK("rev-parse", "-q", "--verify", s.remoteRef()) && s.remoteNeverHeld() {
			// init's first push to a remote that held no branch makes it
			start := time.Now()
			n, _ := git("rev-list", "--count", "HEAD")
			if _, err := gitNet("push", "-q", "origin", "HEAD:refs/heads/"+s.branch); err != nil {
				return s.stop(reasonPushFailed, "stopped, the push failed: "+err.Error(), "the push failed: "+err.Error(), false)
			}
			if _, err := gitNet("fetch", "-q", "origin", "+refs/heads/"+s.branch+":"+s.remoteRef()); err == nil {
				_ = os.WriteFile(s.tt("last-fetch"), []byte(strconv.FormatInt(time.Now().Unix(), 10)+"\n"), 0o644)
				if r, err := git("rev-parse", s.remoteRef()); err == nil {
					s.sawRemote(r, start)
					_ = atomicfile.Write(s.basePath(), []byte(r+"\n"), 0o644)
				}
			}
			s.emptyRemote = false
			s.pushed, _ = strconv.Atoi(n)
			s.clearStop(false)
			return true
		}
		if !gitOK("rev-parse", "-q", "--verify", s.remoteRef()) {
			w := "the branch '" + s.branch + "' is not known from the remote yet"
			return s.stop(reasonOther, "stopped, "+w, w, false)
		}
		r, _ := git("rev-parse", s.remoteRef())
		head, _ := git("rev-parse", "HEAD")
		if gitOK("merge-base", "--is-ancestor", head, r) {
			s.clearStop(false)
			return true // nothing to push
		}
		// Format 3: a number this store folder holds unpushed and the remote
		// holds too stops the push, whatever the check below could compare; the
		// number this call gave is given anew. It is told first: the
		// check before the push would name only the value held twice, which a
		// store that re-applies its commits meets in the commit that added the
		// task.
		if c := findClash(s.remoteRef()); c != nil {
			if s.autoRenumber() {
				continue
			}
			return s.stop(reasonOther, "stopped, a number taken on the remote", c.text(headSettings()), true)
		}
		if err := s.pushCheck(r, head); err != nil {
			return s.checkStop(err, false)
		}
		n, _ := strconv.Atoi(pendingCount(s.remoteRef()))
		_, err := gitNetEnv([]string{pushCheckedVar + "=" + r + ".." + head}, "push", "-q", "origin", head+":refs/heads/"+s.branch)
		if err == nil {
			s.pushed = n
			s.pushedOnto = r
			if werr := s.writeBase(head); werr != nil {
				say("note: the store folder's git folder cannot be written (%v): a later rewind of the remote may not be seen. Tell the user.", werr)
			}
			_, _ = git("update-ref", s.remoteRef(), head)
			s.sawRemote(head, time.Now())
			s.clearStop(false)
			packLoose()
			return true
		}
		if attempt >= pushTries {
			return s.stop(reasonPushFailed, "stopped, the push failed: "+err.Error(), "the push failed: "+err.Error(), true)
		}
		if !s.syncIn() {
			if s.autoRenumber() {
				continue // the number this call gave was taken just before the push
			}
			return false
		}
	}
}

// looseLimit is how many loose objects the store folder's git folder holds
// before a push packs them: TopicTree's commits leave every object loose, and
// git reads a store's files from a pack many times faster than one by one.
var looseLimit = 1000

// packLoose packs the loose objects once there are more than looseLimit.
// Packing only adds a pack and drops the loose copies it holds; nothing else
// in the git folder changes.
func packLoose() {
	out, err := git("count-objects", "-v")
	if err != nil {
		return
	}
	for _, l := range strings.Split(out, "\n") {
		if v, ok := strings.CutPrefix(l, "count: "); ok {
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > looseLimit {
				_, _ = git("repack", "-d", "-q")
			}
		}
	}
}

// finish pushes and ends a write: exit 0 when pushed, 3 when the push waits.
func (s *State) finish(what string) {
	what += storeWhere()
	if s.scratch {
		say("%s; made in the batch.", what)
		panic(exitErr{code: 0, msg: ""})
	}
	if !hasRemote() {
		say("%s; this store folder has no remote, so nothing is pushed.", what)
		s.pagesNote(std.out)
		panic(exitErr{code: 0, msg: ""})
	}
	if s.autoSyncOff() {
		say("%s; written in this store folder. Automatic sync is off for this store folder: topictree sync pushes it (commits waiting: %s).", what, pendingCount(s.remoteRef()))
		s.pagesNote(std.out)
		panic(exitErr{code: 3, msg: ""})
	}
	if s.syncStopped && strings.HasPrefix(s.outcome, "stopped, uncommitted change in ") {
		// The file that stopped the combination may be the one this write has
		// just committed (a page checked in): combine once more.
		s.syncStopped = !s.syncIn()
	}
	pushed := !s.syncStopped && s.pushOut()
	if renumbered.from != "" { // the push gave the new task another number
		what = strings.Replace(what, " "+renumbered.from+" (", " "+renumbered.to+" (", 1)
		what = strings.ReplaceAll(what, renumbered.fromPath, renumbered.toPath)
	}
	if pushed {
		s.prPushWaiting3()
		for _, f := range s.prFailed {
			say("note: the pull-request branch %s; topictree sync pushes it.", f)
		}
		say("%s; pushed.", what)
		s.pagesNote(std.out)
		panic(exitErr{code: 0, msg: ""})
	}
	// Format 3: a number the remote took while this store folder held it unpushed
	// stops the push until that task is given another.
	if c := findClash(s.remoteRef()); c != nil {
		say("%s, written in this store folder but NOT pushed: %s.", what, c.text(headSettings()))
		once := "that task has another number"
		if c.twin {
			once = "one of the two is closed"
		}
		say("Commits waiting: %s; they are pushed once %s.", pendingCount(s.remoteRef()), once)
		s.pagesNote(std.out)
		panic(exitErr{code: 3, msg: ""})
	}
	say("%s, written in this store folder but NOT pushed: %s", what, s.pend)
	if s.rewritten {
		s.rewrittenMsg(std.out)
	}
	// A read never pushes, so the next call need not retry
	// (a confirmed conversion too: its commit is format 3's).
	n := pendingCount(s.remoteRef())
	it := "them"
	if n == "1" {
		it = "it"
	}
	if strings.HasPrefix(s.outcome, "stopped by the check before the push") {
		say("Commits waiting: %s. Do not repeat this write; nothing is pushed until that is resolved.", n)
	} else {
		say("Commits waiting: %s. Do not repeat this write; the next write or topictree sync pushes %s. Tell the user if it stays.", n, it)
	}
	s.pagesNote(std.out)
	panic(exitErr{code: 3, msg: ""})
}

// prepareWrite: the lock, the repair of an interrupted call, then, with
// automatic sync on, the fetch and the combination: combine, check, write,
// push. When the check before the push stops, the combination stays and
// the write is made on it, unpushed; when the combination itself stops,
// the write is made on the head before it and stays unpushed; a rewritten
// remote stops the write. Other writers' staged changes no longer stop it: its
// commit holds HEAD and its own change only.
func (s *State) prepareWrite() {
	if mode == "dry" {
		return // a kept write only built again: no lock, no fetch, nothing changed
	}
	// A refusal here (the lock, an interrupted call, the remote) says nothing of
	// whether a kept write can still be made.
	was := phase
	phase = "prepare"
	s.takeIn()
	phase = was
	s.rulesGate()
}

// takeIn is prepareWrite's work.
func (s *State) takeIn() {
	s.lockOrDie()
	s.recover(true)
	for _, f := range foreignRecords() {
		if f == s.keptRecord {
			continue // told just now, with what is wrong with it
		}
		say("warning: %s is a record file that is not committed; topictree leaves it as it is. Tell the user.", f)
	}
	s.syncStopped = false
	if s.autoSyncOff() {
		return
	}
	s.rewritten = false
	s.syncStopped = !s.syncIn()
	if s.rewritten {
		s.rewrittenMsg(std.err)
		die("nothing written")
	}
	if s.newerFormat != "" {
		// A machine not updated stops with "update topictree".
		if s.finishedPlacing {
			// the repair at the start is said, apart from the write
			die("%s; update topictree. Nothing of this write is written (the combination an interrupted call began, of this store folder's own, was finished first).", newerRemote(s.newerFormat))
		}
		die("%s; update topictree. Nothing written.", newerRemote(s.newerFormat))
	}
}

// refreshIfStale: a reading command's refresh, format 3's: a fetch
// when the last one is old, taken in when that is a fast-forward (reads3.go);
// a read writes no history and sweeps nothing.
func (s *State) refreshIfStale() {
	if !hasRemote() {
		return
	}
	s.refresh3(false)
}

// refused runs f and returns the message of the refusal it ends with, if it
// does: a refusal before a sync begins (the lock held, an interrupted call
// that cannot be repaired), which sync names on its first line.
func refused(f func()) (msg string) {
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(exitErr)
			if !ok || e.code != 1 {
				panic(r)
			}
			msg = e.msg
			if msg == "" {
				msg = "see above"
			}
		}
	}()
	f()
	return ""
}

// cmdSync is topictree sync: fetch, combine, check and push at once, its
// first line naming the outcome in fixed words; with off or on, the
// copy's automatic-sync switch. Exit 0 when pushed or nothing waits; a
// stop exits 3 when commits wait, else 1; a refusal exits 1.
func cmdSync(args []string) {
	if len(args) == 1 && (args[0] == "off" || args[0] == "on") {
		st.setup()
		st.switchAutoSync(args[0] == "on")
		return
	}
	if len(args) > 0 {
		die("usage: topictree sync | topictree sync off | topictree sync on")
	}
	// What the repair of an interrupted call and the ALERTs say comes after the
	// outcome's line; a refusal before the sync begins is an outcome too.
	var held bytes.Buffer
	std.say = &held
	defer func() {
		if std.say == io.Writer(&held) {
			std.say = std.out
			std.out.Write(held.Bytes())
		}
	}()
	if msg := refused(func() {
		st.setup()
		st.explicitSync = true // sync pushes a waiting pull-request branch whatever the switch
		st.needHost()
		st.lockOrDie()
		st.recover(true)
	}); msg != "" {
		std.say = std.out
		say("sync: refused, %s", msg)
		std.out.Write(held.Bytes())
		panic(exitErr{code: 1, msg: ""})
	}
	st.rewritten, st.reapplied = false, 0
	before, _ := git("rev-parse", "--verify", "-q", st.remoteRef())
	ok := st.syncIn()
	st.pushedOnto = ""
	ok = ok && st.pushOut()
	// What the remote gained while this call ran, up to what its last push
	// went onto: a push retry takes in what a second fetch found, and the
	// push itself moves the remote ref onto our own commits.
	upto := st.pushedOnto
	if upto == "" {
		upto = st.remoteRef()
	}
	took := tookCount(before, upto)
	if ok {
		st.prPushWaiting3() // only once the configured branch went through
	}
	std.say = std.out
	what := "" // the pull-request branches sync pushed
	switch len(st.prPushed) {
	case 0:
	case 1:
		what = "the pull-request branch " + st.prPushed[0]
	default:
		what = "the pull-request branches " + strings.Join(st.prPushed, ", ")
	}
	switch {
	case !ok:
		say("sync: %s", st.outcome)
		if st.advice {
			say("%s", st.pend)
		}
		if what != "" {
			say("Pushed %s.", what)
		}
		if st.rewritten {
			st.rewrittenMsg(std.out)
		}
	case !hasRemote():
		say("sync: no remote")
	case len(st.prFailed) > 0:
		// A branch that waits is no success; what did go
		// out is named too
		say("sync: stopped, the pull-request branch %s", strings.Join(st.prFailed, "; the pull-request branch "))
		var out []string
		if st.pushed > 0 {
			out = append(out, fmt.Sprintf("%d of %s", st.pushed, st.branch))
		}
		if what != "" {
			out = append(out, what)
		}
		if len(out) > 0 {
			say("Pushed %s.", strings.Join(out, ", and "))
		}
		say("Pull-request branches waiting in this store folder: %d; the next topictree sync pushes them.", len(st.prFailed))
	default:
		say("%s", syncOutcomeLine(took, st.pushed, st.reapplied, what))
	}
	std.out.Write(held.Bytes())
	loadStore(workSource()).repairList()
	if ok && len(st.prFailed) > 0 {
		say("Commits waiting: %s.", pendingCount(st.remoteRef()))
		st.pagesNote(std.out)
		panic(exitErr{code: 3, msg: ""})
	}
	if ok {
		st.pagesNote(std.out)
		return
	}
	if st.rewritten {
		// Refused: the store folder is reset, and nothing it holds is pushed again.
		st.pagesNote(std.out)
		panic(exitErr{code: 1, msg: ""})
	}
	n := pendingCount(st.remoteRef())
	say("Commits waiting: %s.", n)
	st.pagesNote(std.out)
	if n != "0" && n != "?" {
		panic(exitErr{code: 3, msg: ""})
	}
	panic(exitErr{code: 1, msg: ""})
}

// settingsBring says whether a problem is one that the new head's settings
// and list files bring to the store as it stood, with nothing else changed:
// then the commits that changed those files brought it, and no other commit
// of the range did.
func settingsBring(before, after source, bad Problem) bool {
	over := &overSource{base: before, put: map[string][]byte{}, gone: map[string]bool{}}
	lay := func(p string) {
		if b, err := after.bytes(p); err == nil {
			over.put[p] = b
		} else if _, err := before.bytes(p); err == nil {
			over.gone[p] = true
		}
	}
	lay(settingsFile)
	lists := map[string]bool{settingsAt(before).Lists: true, settingsAt(after).Lists: true}
	for _, from := range []source{before, after} {
		for _, p := range from.allFiles() {
			for dir := range lists {
				if strings.HasPrefix(p, dir) {
					lay(p)
				}
			}
		}
	}
	key := func(p Problem) string { return p.Path + "\x00" + p.Msg + "\x00" + p.Fix }
	for _, p := range introduced(loadStore(before).Problems, loadStore(over).Problems) {
		if key(p) == key(bad) {
			return true
		}
	}
	return false
}

// syncOutcomeLine is the first line of a sync that went through: the outcome
// in fixed opening words, then what the sync took in, when it took anything.
func syncOutcomeLine(took, pushed, reapplied int, what string) string {
	var line string
	switch {
	case what != "" && pushed == 0:
		line = "pushed " + what
	case what != "" && reapplied > 0:
		line = fmt.Sprintf("re-applied %d, pushed %d, and %s", reapplied, pushed, what)
	case what != "":
		line = fmt.Sprintf("pushed %d, and %s", pushed, what)
	case pushed == 0:
		line = "nothing to push"
	case reapplied > 0:
		line = fmt.Sprintf("re-applied %d, pushed %d", reapplied, pushed)
	default:
		line = fmt.Sprintf("pushed %d", pushed)
	}
	if in := tookIn(took); in != "" {
		line += "; " + in
	}
	return "sync: " + line
}

// tookCount counts the commits from the remote ref's value before a sync to
// upto; 0 when the ref did not exist before.
func tookCount(before, upto string) int {
	if before == "" {
		return 0
	}
	c, err := git("rev-list", "--count", before+".."+upto)
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(c))
	return n
}

// tookIn says how many commits sync took in from the remote; "" for none.
func tookIn(n int) string {
	switch {
	case n <= 0:
		return ""
	case n == 1:
		return "took in 1 commit"
	}
	return fmt.Sprintf("took in %d commits", n)
}
