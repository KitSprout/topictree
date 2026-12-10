package main

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"topictree/internal/gitrun"
)

// The branch check: what a branch changes, checked as one change against the
// branch it is meant for. Each changed file passes the rules; the branch
// brings no format problem that the commit it started from did not have; a
// new record that points to another is held to what the writing commands ask
// (a decision replaces or amends one that is in force and on a topic of its
// own), against the store it was written to; each new record also
// stands against the target as it is now, and what only the target would
// refuse is a warning; every topic page the branch changes is
// checked in by a change record of the same branch, or moved by a rename or
// merge record. It runs before a worktree's branch is pushed, in topictree pr
// create, in topictree check -w, and as the advisory verdict of topictree pr
// view.

// pointsBack says whether a record points to another in a way the writing
// commands hold to a rule of their own: a decision that replaces or amends.
func pointsBack(r *RecordFile) bool {
	return r.Kind == "decision" && (r.one["replaces"] != "" || r.one["amends"] != "")
}

// writtenAt maps each record that a commit of base..tip adds (merges left
// out) to that commit's parent: the store the record was written to.
func writtenAt(base, tip string) map[string]string {
	m := map[string]string{}
	list, err := git("rev-list", "--reverse", "--no-merges", "--parents", base+".."+tip)
	if err != nil {
		return m
	}
	ts := defaultSettings() // the tip's records folder: records/ in format 2, from paths in format 3
	if t, err := treeSource(tip); err == nil {
		ts = settingsAt(t)
	}
	for _, l := range strings.Split(list, "\n") {
		f := strings.Fields(l)
		if len(f) != 2 {
			continue // a root commit: left to base
		}
		out, err := git("diff-tree", "-r", "--no-commit-id", "--name-status", "--no-renames", "--ignore-submodules=none", "-z", f[0])
		if err != nil {
			continue
		}
		for _, e := range parseNameStatusZ(out) {
			if _, seen := m[e.path]; !seen && e.status == "A" && ts.inRecords(e.path) {
				m[e.path] = f[1]
			}
		}
	}
	return m
}

// treeCheck checks the change base..tip, meant to be merged into target. errs
// refuse; warns only inform.
func treeCheck(base, target, tip string) (errs, warns []string) {
	out, err := git("diff", "--raw", "--no-abbrev", "--no-renames", "--ignore-submodules=none", "-z", base, tip)
	if err != nil {
		return []string{err.Error()}, nil
	}
	changes := parseRawZ(out)
	tb, err := treeSource(base)
	if err != nil {
		return []string{"cannot read the files of " + base + ": " + err.Error()}, nil
	}
	tt, err := treeSource(tip)
	if err != nil {
		return []string{"cannot read the files of " + tip + ": " + err.Error()}, nil
	}
	if ts := settingsAt(tt); ts.Missing || ts.NotPlain != "" || ts.Broken || ts.NotFormat3 {
		// a tip whose settings cannot be used is checked by nothing: refused,
		// whether or not its base shared the problem (a plain git
		// push of such a worktree branch)
		return []string{"its " + settingsFile + " cannot be used: " + strings.TrimSuffix(settingsTrouble(ts), ".")}, nil
	}
	ch := &change{before: tb, after: tt, whole: true}
	// The branch as a whole is held as an agent's: whose each commit is, and
	// what the routes do with it, is judged commit by commit (rangeCheck).
	hd := hold{objects: true, onBranch: true, branch: configuredBranch(), history: base}
	var newRecs []string
	pagesChanged := map[string]string{} // page path -> its change (A, M, D)
	for _, e := range changes {
		if f := ch.fileChange(e, changes, hd); f != nil {
			errs = append(errs, f.err.Error())
			continue
		}
		switch {
		case ch.set().inRecords(e.path) && e.status == "A":
			newRecs = append(newRecs, e.path)
		case ch.set().inPages(e.path):
			pagesChanged[e.path] = e.status
		}
	}
	sort.Strings(newRecs)
	// A protected section, over the branch as a whole: a page deleted in one
	// commit and added again in another, or renamed and changed in one, is a
	// change of its section that no single commit shows. The user's own
	// commits pass, as everywhere.
	if rt := ch.routing(); rt != nil {
		ops := pairOps(changes, tb, tt)
		replaced := rt.protectedReplaced(ops)
		for _, o := range ops {
			h := rt.protectedChange(o)
			if h == "" {
				h = replaced[o.path]
			}
			if h != "" && !allByOwners(base, tip, ch.ownerSides(), o.path, o.to) {
				errs = append(errs, fmt.Sprintf("%s: the change touches the protected section '%s': only the user changes a protected section", o.path, h))
			}
		}
	}
	if !ch.touchesOwn(changes) {
		return errs, warns
	}
	// What the branch brings: a problem the store holds at its tip and did
	// not hold where it started.
	said := map[string]bool{}
	for _, p := range ch.removedTests(introduced(ch.storeBefore().Problems, ch.storeAfter().Problems)) {
		if ch.listLeaves3(changes, p) {
			// The branch's list edit leaves the value unlisted;
			// the user's merge confirms it
			warns = append(warns, p.Path+": "+strings.TrimSuffix(p.Msg, ".")+listLeftNote)
			said[p.Path+"\x00"+p.Msg] = true // not told again as the target's
			continue
		}
		errs = append(errs, p.plain())
		said[p.Msg] = true
	}
	after := ch.storeAfter()
	checkedIn := map[string]bool{}
	moved := map[string]bool{}
	var hand []*RecordFile         // the branch's new records, as its tip reads them
	refused := map[string]string{} // record path -> the rule that refuses it
	if c := after.Cat; c != nil {
		byPath := map[string]*RecordFile{}
		for _, x := range c.Records {
			byPath[x.Path] = x
		}
		at := writtenAt(base, tip)
		catAt := map[string]*Catalog{}
		for _, p := range newRecs {
			r := byPath[p]
			if r == nil {
				continue
			}
			hand = append(hand, r)
			// What the writing commands ask about the record a new one points
			// to, asked of the store the record was written to: the commit
			// before the one that added it. So of two records of the branch
			// that cannot both stand, the one committed later is refused,
			// whatever order their ids sort in.
			if pointsBack(r) {
				rev := at[p]
				if rev == "" {
					rev = base
				}
				c0, seen := catAt[rev]
				if !seen {
					if t, err := treeSource(rev); err == nil {
						c0 = loadStore(t).Cat
					}
					catAt[rev] = c0
				}
				if c0 != nil {
					if why := handBreak(c0, r); why != "" {
						errs = append(errs, p+": "+why)
						refused[p] = why
					}
				}
			}
			switch r.Kind {
			case "change":
				pg := r.one["page"]
				checkedIn[pg] = true
				chg, changed := pagesChanged[pg]
				switch {
				case !changed:
					warns = append(warns, fmt.Sprintf("%s checks in %s, which this change does not touch", p, pg))
				case r.one["op"] == "removed" && chg != "D":
					errs = append(errs, fmt.Sprintf("%s says %s was removed, but this change keeps it", p, pg))
				case r.one["op"] != "removed" && chg == "D":
					errs = append(errs, fmt.Sprintf("%s removes %s; its change record needs op: removed", pg, pg))
				}
			case "topic":
				if r.one["op"] != "" {
					for _, f := range r.lists["from"] {
						moved[ch.set().Pages+f+".md"] = true
					}
					moved[ch.set().Pages+r.one["slug"]+".md"] = true
				}
			}
		}
	}
	// Against the target as it is now: the branch's files laid over it.
	if tg, err := treeSource(target); err == nil {
		over := &overSource{base: tg, put: map[string][]byte{}, gone: map[string]bool{}}
		for _, e := range changes {
			if !ch.own(e) {
				continue
			}
			if e.status == "D" {
				over.gone[e.path] = true
			} else if b, err := tt.bytes(e.path); err == nil {
				over.put[e.path] = b
			}
		}
		now := loadStore(tg)
		where := strings.TrimPrefix(target, "refs/remotes/")
		onTarget := &change{before: tg, after: over, whole: true}
		for _, p := range introduced(now.Problems, loadStore(over).Problems) {
			if onTarget.listLeaves3(changes, p) && !said[p.Path+"\x00"+p.Msg] {
				// a page the target holds, its value left unlisted by the
				// branch's list edit: the user's merge confirms it
				warns = append(warns, p.Path+": "+strings.TrimSuffix(p.Msg, ".")+listLeftNote)
				continue
			}
			if !said[p.Msg] && !said[p.Path+"\x00"+p.Msg] {
				warns = append(warns, fmt.Sprintf("%s (in %s as it is now; the branch was made before that)", p.plain(), where))
			}
		}
		if tc := now.Cat; tc != nil {
			for _, r := range hand {
				if tc.ByID[r.ID] != nil {
					continue // the target holds the record already
				}
				if why := handBreak(tc, r); why != "" && refused[r.Path] != why {
					warns = append(warns, fmt.Sprintf("%s: %s (in %s as it is now; the branch was made before that)", r.Path, why, where))
				}
			}
		}
	}
	var pages []string
	for pg := range pagesChanged {
		pages = append(pages, pg)
	}
	sort.Strings(pages)
	for _, pg := range pages {
		if !checkedIn[pg] && !moved[pg] {
			errs = append(errs, fmt.Sprintf("%s changes without a change record checking it in", pg))
		}
	}
	return errs, warns
}

// wholeCheck is topictree check -w <worktree>: what a worktree's branch holds
// beyond the configured branch, checked commit by commit and as a whole.
func wholeCheck(args []string) {
	if len(args) != 2 {
		die("usage: topictree check [-w <worktree>] | topictree check file <repository path> <file on disk>")
	}
	st.setup()
	w := st.resolveWorktree(args[1])
	target := st.target()
	w.enter()
	if out, _ := git("status", "--porcelain"); out != "" && w.linked {
		say("note: changes not committed in worktree %s are not checked; commit them first.", w.name)
	}
	tip, err := git("rev-parse", "HEAD")
	if err != nil {
		die("cannot read HEAD: %v", err)
	}
	if gitOK("merge-base", "--is-ancestor", tip, target) {
		say("Nothing beyond %s to check in %s.", st.branch, w.name)
		return
	}
	base, err := git("merge-base", tip, target)
	if err != nil {
		die("%s has no history in common with %s", w.name, st.branch)
	}
	sayMergeConfirms(mergeConfirms(base, tip), st.branch)
	var problems []string
	if err := rangeCheck(base, tip, false); err != nil {
		problems = append(problems, err.Error())
	}
	if err := pairCheck(base, tip); err != nil {
		problems = append(problems, err.Error())
	}
	errs, warns := treeCheck(base, target, tip)
	problems = append(problems, errs...)
	for _, x := range warns {
		say("warning: %s", x)
	}
	n, _ := git("rev-list", "--count", base+".."+tip)
	if len(problems) > 0 {
		lines := branchLines(problems)
		fmt.Fprintf(std.out, "%s fails TopicTree's checks (%s commit(s) beyond %s, checked one by one and as a whole):\n", w.name, n, st.branch)
		for _, l := range lines {
			fmt.Fprintln(std.out, l)
		}
		fmt.Fprintf(std.out, "%s.\n", countOf(len(lines), "problem"))
		panic(exitErr{code: 1, msg: ""})
	}
	say("%s passes TopicTree's checks: %s commit(s) beyond %s, checked one by one and as a whole.", w.name, n, st.branch)
}

// The fixes of the branch check's problems that do not say their own.
var branchFixes = []struct{ tail, fix string }{
	{"changes without a change record checking it in", "add the change record that checks it in, in the same commit."},
	{"without the change record that checks it in", "add the change record that checks it in, in the same commit."},
	{"but this change keeps it", "remove the page in the same commit, or leave op: removed out."},
	{"this file may not be deleted", "keep it: every store needs its topictree.yaml."},
}

// branchLines gives the branch check's problems as check prints a problem:
// <path>:<line>: <problem> Fix: <how>, a problem of a whole file at
// line 1, each once; a problem that is about no file (a commit message, the
// branch itself) as it was said.
func branchLines(problems []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range problems {
		l := branchLine(p)
		if !seen[l] {
			seen[l] = true
			out = append(out, l)
		}
	}
	return out
}

var (
	reCommitLead = regexp.MustCompile(`^commit [0-9a-f]+: `)
	reFileLine   = regexp.MustCompile(`^(?:records|pages)/\S+:[0-9]+: |^topictree\.yaml:[0-9]+: |^[^ :]+/\S+:[0-9]+: `)
	reFileLead   = regexp.MustCompile(`^((?:records|pages)/[^ :]+|topictree\.yaml|[^ :]+/[^ :]+\.(?:md|yaml)):? (.*)$`)
	reLineLead   = regexp.MustCompile(`^line ([0-9]+) (.*)$`)
	reMoreTail   = regexp.MustCompile(`; and [0-9]+ more \(.*\)$`)
)

func branchLine(p string) string {
	p = reCommitLead.ReplaceAllString(p, "")
	p = strings.TrimPrefix(p, "the change brings a format problem: ")
	p = reMoreTail.ReplaceAllString(p, "") // the branch's own lines name the others
	if reFileLine.MatchString(p) {
		return strings.TrimSuffix(p, ".") + "."
	}
	m := reFileLead.FindStringSubmatch(p)
	if m == nil {
		return p
	}
	path, rest, line := m[1], m[2], "1"
	if lm := reLineLead.FindStringSubmatch(rest); lm != nil {
		line, rest = lm[1], lm[2]
	}
	what, how, ok := strings.Cut(rest, "; ")
	if !ok {
		how = ""
		for _, f := range branchFixes {
			if strings.HasSuffix(what, f.tail) {
				how = f.fix
			}
		}
	}
	what = strings.TrimSuffix(what, ".") + "."
	if how == "" {
		return path + ":" + line + ": " + what
	}
	if r := []rune(how); len(r) > 0 {
		how = strings.ToUpper(string(r[0])) + string(r[1:])
	}
	return path + ":" + line + ": " + what + " Fix: " + strings.TrimSuffix(how, ".") + "."
}

// pairCheck: in a branch made by hand, each commit that changes a topic page
// also adds the change record that checks it in, or the rename or merge record
// that moves it (one operation per commit). Merge commits are left out: a
// conflict resolved by hand combines two versions of a page.
func pairCheck(base, tip string) error {
	list, err := git("rev-list", "--reverse", "--no-merges", base+".."+tip)
	if err != nil {
		return err
	}
	for _, c := range strings.Fields(list) {
		out, err := git("diff-tree", "-r", "--root", "--no-commit-id", "--name-status", "--no-renames", "--ignore-submodules=none", "-z", c)
		if err != nil {
			return err
		}
		var pages []string
		covered := map[string]bool{}
		s := defaultSettings() // the commit's records and topic-pages folders
		if t, err := treeSource(c); err == nil {
			s = settingsAt(t)
		}
		for _, e := range parseNameStatusZ(out) {
			switch {
			case s.inPages(e.path):
				pages = append(pages, e.path)
			case s.inRecords(e.path) && e.status == "A":
				content, err := git("cat-file", "-p", c+":"+e.path)
				if err != nil {
					continue
				}
				r, ok := recordOf(e.path, content, s)
				if !ok {
					continue
				}
				switch r.Kind {
				case "change":
					covered[r.one["page"]] = true
				case "topic":
					if r.one["op"] != "" {
						for _, f := range r.lists["from"] {
							covered[s.Pages+f+".md"] = true
						}
						covered[s.Pages+r.one["slug"]+".md"] = true
					}
				}
			}
		}
		for _, pg := range pages {
			if !covered[pg] {
				return fmt.Errorf("%s: commit %s changes it without the change record that checks it in", pg, c[:7])
			}
		}
	}
	return nil
}

// pushOutput is git's whole error output for a refused push: the hook's or the
// remote's reason comes after git's "To <url>" line.
func pushOutput(args ...string) error {
	_, errOut, err := gitCmd(gitrun.NetTimeout(), nil, append([]string{"push"}, args...)...)
	if err != nil {
		var keep []string
		for _, l := range strings.Split(errOut, "\n") {
			if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "To ") && !strings.HasPrefix(l, "hint:") {
				keep = append(keep, l)
			}
		}
		if len(keep) == 0 {
			return err
		}
		return fmt.Errorf("%s", gitrun.AllLines(strings.Join(keep, " "), 600))
	}
	return nil
}

// mergeConfirms lists what a branch changes that would need the user's
// confirmation on the configured branch: an ask route, an operations change,
// a list file, topictree.yaml, the body of an archived file. On a branch such
// a change passes at the commit, and the user's merge of the pull request is
// the confirmation, so the branch check and pr create name it first.
func mergeConfirms(base, tip string) []string {
	out, err := git("diff", "--raw", "--no-abbrev", "--no-renames", "--ignore-submodules=none", "-z", base, tip)
	if err != nil {
		return nil
	}
	tb, err := treeSource(base)
	if err != nil {
		return nil
	}
	tt, err := treeSource(tip)
	if err != nil {
		return nil
	}
	ch := &change{before: tb, after: tt, whole: true}
	rt := ch.routing()
	if rt == nil {
		return nil
	}
	var named []string
	for _, o := range pairOps(parseRawZ(out), tb, tt) {
		if o.op == "delete" && ch.set().inRecords(o.path) {
			if r, ok := ch.wasRecord(o.path); ok && r.Test {
				o.free = true
			}
		}
		if h := rt.confirms(o); h != nil {
			named = append(named, h.short())
		}
	}
	return named
}

// sayMergeConfirms prints that list as the branch check heads its verdict.
func sayMergeConfirms(named []string, branch string) {
	if len(named) == 0 {
		return
	}
	sayH("On %s each of these would need the user's confirmation; on this branch it passes, and the user's merge of the pull request confirms it:", branch)
	for _, n := range named {
		say("  %s", n)
	}
}

// allByOwners says whether every commit of old..new that touches one of these
// paths has an author in owners: then the change there is the user's own.
func allByOwners(old, tip string, sides []*Settings, paths ...string) bool {
	args := []string{"log", "--format=%ae", old + ".." + tip, "--"}
	for _, p := range paths {
		if p != "" {
			args = append(args, p)
		}
	}
	out, err := git(args...)
	if err != nil || strings.TrimSpace(out) == "" {
		return false
	}
	for _, mail := range strings.Fields(out) {
		if !inOwners(mail, sides) {
			return false
		}
	}
	return true
}

// authorsOf lists the author e-mails of the commits of old..new that touch
// one of these paths.
func authorsOf(old, tip string, paths ...string) []string {
	args := []string{"log", "--format=%ae", old + ".." + tip, "--"}
	for _, p := range paths {
		if p != "" {
			args = append(args, p)
		}
	}
	out, _, err := gitCmdEnv(0, nil, []string{literal3}, args...) // paths as they are
	if err != nil {
		return nil
	}
	return strings.Fields(out)
}

// ownIdentity says whether an author e-mail is one TopicTree commits under in
// this store: its author.email, or an e-mail at @topictree.invalid, which
// TopicTree builds for <host> and for a Claude config folder's name, in
// every store. A commit it names is held to
// the paths' routes and protected sections, not to operations, and at
// a push made by hand on a format-3 store passes as a confirmed proposal's
// commit; it is no security boundary: a commit made by hand under
// such an e-mail passes as TopicTree's own, as one without author always did.
// An e-mail at the assistants' domain is an assistant's, never TopicTree's.
func ownIdentity(mail string, s *Settings) bool {
	if atAssistantDomain(mail) {
		return false
	}
	if s != nil && s.AuthorMail != "" && strings.EqualFold(mail, s.AuthorMail) {
		return true
	}
	return strings.HasSuffix(strings.ToLower(mail), "@topictree.invalid")
}
