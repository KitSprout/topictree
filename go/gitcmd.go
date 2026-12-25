package main

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"time"
	"topictree/internal/atomicfile"
	"topictree/internal/gitrun"
)

// topictree git: a short list of git commands, run in the machine's folder or
// in one of its worktrees, with their arguments rebuilt from a list for each
// command. Nothing is accepted before the command except -w <worktree>; the
// environment's GIT_* settings are dropped; reads never page, never run an
// external diff or textconv program and never verify signatures. Writes go
// through topictree's own steps: in the folder, a commit checks pages in and
// push or pull is a sync; in a worktree, a commit follows the data README's
// convention, a push passes the worktree gate, and pull or merge brings in the
// configured branch after checking what arrives.

const gitUsage = `usage: topictree git [-w <worktree>] <command> [<arguments>]
  reads:  status, log, show, diff, branch (listing), worktree list, fetch (no arguments)
  writes: commit [-m '<summary>'] [-- <paths>], push, pull, merge [--abort]
Without -w it acts on the worktree the command runs in, else on the machine's folder.
Anything else goes through plain git in a separate clone.`

// gitSpec lists what one read command accepts.
type gitSpec struct {
	flags  []string // options taken as written
	values []string // options with a value: --name=<v>, --name <v>, or -n <v> for short ones
	opt    []string // options whose value is optional, given only as --name=<v>
	revs   bool     // revisions before --
	paths  bool     // paths after -- (for status also without --)
}

var gitSpecs = map[string]gitSpec{
	"status": {flags: []string{"-s", "--short", "-b", "--branch", "--long", "--porcelain", "--show-stash"},
		opt: []string{"--porcelain", "--untracked-files"}, paths: true},
	"log": {flags: []string{"--oneline", "--stat", "--shortstat", "--numstat", "--name-only", "--name-status",
		"-p", "--patch", "--no-patch", "--reverse", "--follow", "--all", "--first-parent", "--merges", "--no-merges",
		"--all-match", "-i", "--regexp-ignore-case", "-E", "--extended-regexp", "-F", "--fixed-strings",
		"--invert-grep", "--graph", "--decorate", "--no-decorate", "--abbrev-commit", "--date-order", "--topo-order",
		"--full-history", "--source"},
		values: []string{"-n", "--max-count", "--skip", "--grep", "--author", "--committer", "--since", "--after",
			"--until", "--before", "--format", "--pretty", "--date"},
		revs: true, paths: true},
	"show": {flags: []string{"--stat", "--shortstat", "--numstat", "--name-only", "--name-status", "--oneline",
		"-s", "--no-patch", "--abbrev-commit", "--summary"},
		values: []string{"--format", "--pretty", "--date"}, revs: true, paths: true},
	"diff": {flags: []string{"--cached", "--staged", "--stat", "--shortstat", "--numstat", "--name-only",
		"--name-status", "--summary", "--check", "--word-diff", "-w", "--ignore-all-space", "-b",
		"--ignore-space-change", "--minimal", "--patience", "--histogram"},
		values: []string{"--unified", "-U", "--word-diff", "--diff-filter"}, revs: true, paths: true},
	"branch": {flags: []string{"-a", "--all", "-r", "--remotes", "-v", "-vv", "--verbose", "--list",
		"--show-current", "--merged", "--no-merged"},
		values: []string{"--contains", "--no-contains", "--points-at", "--sort", "--format"},
		opt:    []string{"--merged", "--no-merged"}},
}

var (
	reRev     = regexp.MustCompile(`^[A-Za-z0-9/._~^@{}:+-]{1,200}$`)
	reNumber  = regexp.MustCompile(`^[0-9]{1,7}$`)
	reDateFmt = regexp.MustCompile(`^(relative|local|iso|iso8601|iso-strict|iso8601-strict|rfc|rfc2822|short|raw|human|unix|default)(-local)?$`)
	reSortKey = regexp.MustCompile(`^-?[a-z:()*]{1,40}$`)
	reFilter  = regexp.MustCompile(`^[ACDMRTUXBacdmrtuxb*]{1,12}$`)
)

func validRev(s string) bool {
	return reRev.MatchString(s) && !strings.HasPrefix(s, "-")
}

// validPath: a path inside the tree, relative, outside .git, without pathspec magic.
func validPath(p string) bool {
	if p == "" || strings.ContainsAny(p, "\x00\n\r") || strings.HasPrefix(p, ":") || strings.HasPrefix(p, "-") {
		return false
	}
	q := strings.ReplaceAll(p, `\`, "/")
	if strings.HasPrefix(q, "/") || (len(q) >= 2 && q[1] == ':') {
		return false
	}
	for _, c := range strings.Split(q, "/") {
		if c == ".." || strings.EqualFold(c, ".git") {
			return false
		}
	}
	return true
}

// checkValue says what is wrong with an option's value, or "".
func checkValue(name, v string) string {
	if strings.ContainsAny(v, "\x00\n\r") {
		return "a value on more than one line"
	}
	switch name {
	case "-n", "--max-count", "--skip", "--unified", "-U":
		if !reNumber.MatchString(v) {
			return "not a number"
		}
	case "--date":
		if !reDateFmt.MatchString(v) && !strings.HasPrefix(v, "format:") && !strings.HasPrefix(v, "format-local:") {
			return "not a date format git knows"
		}
	case "--format", "--pretty":
		if strings.Contains(v, "%G") || strings.Contains(v, "%(signature") {
			return "signature placeholders (%G…, %(signature)) run gpg"
		}
	case "--sort":
		if !reSortKey.MatchString(v) {
			return "not a sort key"
		}
	case "--contains", "--no-contains", "--points-at", "--merged", "--no-merged":
		if !validRev(v) {
			return "not a revision"
		}
	case "--untracked-files":
		if v != "no" && v != "normal" && v != "all" {
			return "not no, normal or all"
		}
	case "--porcelain":
		if v != "v1" && v != "v2" {
			return "not v1 or v2"
		}
	case "--word-diff":
		if v != "plain" && v != "porcelain" && v != "none" {
			return "not plain, porcelain or none"
		}
	case "--diff-filter":
		if !reFilter.MatchString(v) {
			return "not a diff filter"
		}
	}
	return ""
}

// rebuildArgs checks a read command's arguments against its list and gives
// them back as git will get them: options, then revisions, then -- and paths.
func rebuildArgs(sub string, in []string) ([]string, error) {
	spec, ok := gitSpecs[sub]
	if !ok {
		return nil, fmt.Errorf("topictree git does not run '%s'", sub)
	}
	has := func(list []string, s string) bool { return contains(list, s) }
	var opts, revs, paths []string
	listPatterns := false
	for i := 0; i < len(in); i++ {
		a := in[i]
		if a == "--" {
			for _, p := range in[i+1:] {
				if !spec.paths || !validPath(p) {
					return nil, fmt.Errorf("'%s' is not a path inside the tree", p)
				}
				paths = append(paths, p)
			}
			break
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			name, val, hasVal := strings.Cut(a, "=")
			if sub == "log" && reNumber.MatchString(a[1:]) { // -5: the last five
				opts = append(opts, "-n", a[1:])
				continue
			}
			if !strings.HasPrefix(a, "--") && len(a) > 2 && !hasVal {
				// a short option with its value attached: -n5, -U3
				if short := a[:2]; has(spec.values, short) {
					if why := checkValue(short, a[2:]); why != "" {
						return nil, fmt.Errorf("%s: %s", a, why)
					}
					opts = append(opts, short, a[2:])
					continue
				}
			}
			switch {
			case !hasVal && has(spec.flags, name):
				opts = append(opts, name)
				if sub == "branch" && name == "--list" {
					listPatterns = true
				}
			case hasVal && (has(spec.values, name) || has(spec.opt, name)) && strings.HasPrefix(name, "--"):
				if why := checkValue(name, val); why != "" {
					return nil, fmt.Errorf("%s: %s", a, why)
				}
				opts = append(opts, name+"="+val)
			case !hasVal && has(spec.values, name):
				if i+1 >= len(in) {
					return nil, fmt.Errorf("%s needs a value", name)
				}
				i++
				if why := checkValue(name, in[i]); why != "" {
					return nil, fmt.Errorf("%s %s: %s", name, in[i], why)
				}
				if strings.HasPrefix(name, "--") {
					opts = append(opts, name+"="+in[i])
				} else {
					opts = append(opts, name, in[i])
				}
			default:
				return nil, fmt.Errorf("topictree git %s does not take %s", sub, a)
			}
			continue
		}
		switch {
		case sub == "status":
			if !validPath(a) {
				return nil, fmt.Errorf("'%s' is not a path inside the tree", a)
			}
			paths = append(paths, a)
		case sub == "branch" && listPatterns:
			if !validRev(strings.ReplaceAll(a, "*", "x")) {
				return nil, fmt.Errorf("'%s' is not a branch pattern", a)
			}
			revs = append(revs, a)
		case spec.revs:
			if !validRev(a) {
				return nil, fmt.Errorf("'%s' is not a revision (paths go after --)", a)
			}
			revs = append(revs, a)
		default:
			return nil, fmt.Errorf("topictree git %s lists only; it does not take '%s'", sub, a)
		}
	}
	out := opts
	switch sub {
	case "log", "show", "diff":
		out = append([]string{"--no-ext-diff", "--no-textconv", "--no-color"}, out...)
	case "branch":
		out = append([]string{"--no-color"}, out...)
	}
	out = append(out, revs...)
	if sub != "branch" {
		out = append(out, "--")
		out = append(out, paths...)
	}
	return out, nil
}

// cleanEnv is the environment without git's own settings, which could point
// git at another repository, index or program.
func cleanEnv() []string {
	var env []string
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "GIT_") {
			env = append(env, e)
		}
	}
	return append(env, "GIT_TERMINAL_PROMPT=0", "GIT_PAGER=cat", "LC_ALL=C", "LANGUAGE=C")
}

// gitRun runs git in a worktree (or the folder) with the clean environment,
// its output passed through; a linked worktree through its git folder as the
// folder's records name it. Untracked files show whatever the user's setting,
// as in the status lines TopicTree itself reads.
func gitRun(w wtree, args ...string) int {
	full := []string{"--no-pager", "-c", "core.fsmonitor=false", "-c", "log.showSignature=false",
		"-c", "color.ui=never", "-c", "core.quotepath=false", "-c", "status.showUntrackedFiles=normal"}
	if w.linked {
		if w.gitdir == "" {
			die("worktree %s has no git folder in this store folder's records; tell the user", w.name)
		}
		full = append(w.gitDirArgs(), full...)
	}
	cmd := exec.Command("git", append(full, args...)...)
	cmd.Dir = w.path
	cmd.Env = internalEnv(cleanEnv()) // a hook it fires is part of this call
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	start := time.Now()
	err := cmd.Run()
	observeGit(cmd.Args[1:], start, err, "") // its standard error went to the terminal
	if err != nil {
		return 1
	}
	return 0
}

func cmdGit(args []string) {
	wt := ""
	if len(args) >= 1 && (args[0] == "-w" || args[0] == "--worktree") {
		if len(args) < 2 {
			die("%s", gitUsage)
		}
		wt, args = args[1], args[2:]
	}
	if len(args) == 0 {
		die("%s", gitUsage)
	}
	sub, rest := args[0], args[1:]
	st.setup()
	w := st.resolveWorktree(wt)
	switch sub {
	case "status", "log", "show", "diff", "branch":
		argv, err := rebuildArgs(sub, rest)
		if err != nil {
			die("%v; %s", err, "topictree git help lists what it runs")
		}
		if code := gitRun(w, append([]string{sub}, argv...)...); code != 0 {
			panic(exitErr{code: 1, msg: ""})
		}
	case "worktree":
		if len(rest) == 0 || rest[0] != "list" {
			die("topictree git worktree only lists (worktree list); topictree worktree add|remove makes and removes them")
		}
		var argv []string
		for _, a := range rest[1:] {
			if a != "--porcelain" && a != "-v" && a != "--verbose" {
				die("topictree git worktree list does not take %s", a)
			}
			argv = append(argv, a)
		}
		if code := gitRun(wtree{path: st.copy}, append([]string{"worktree", "list"}, argv...)...); code != 0 {
			panic(exitErr{code: 1, msg: ""})
		}
	case "fetch":
		if len(rest) > 0 {
			die("topictree git fetch takes no arguments: it fetches every branch of the remote")
		}
		st.lockOrDie()
		st.fetchOrDie()
		r, _ := git("rev-parse", "--short", st.target())
		say("Fetched; %s on the remote is at %s.", st.branch, r)
	case "commit":
		gitCommit(w, rest)
	case "push", "pull":
		if len(rest) > 0 {
			die("topictree git %s takes no arguments", sub)
		}
		if !w.linked {
			cmdSync(nil) // in the folder, push and pull are a sync
			return
		}
		if sub == "push" {
			worktreePush(w)
		} else {
			st.lockOrDie()
			st.fetchOrDie()
			worktreeMerge(w)
		}
	case "merge":
		if !w.linked {
			die("the folder merges only through topictree sync")
		}
		switch {
		case len(rest) == 1 && rest[0] == "--abort":
			mergeAbort(w)
		case len(rest) == 0 || (len(rest) == 1 && (rest[0] == st.branch || rest[0] == "origin/"+st.branch)):
			st.lockOrDie()
			worktreeMerge(w)
		default:
			die("topictree git merge brings in only the configured branch (%s), or takes --abort", st.branch)
		}
	case "help", "--help", "-h":
		say("%s", gitUsage)
	default:
		die("%s", gitUsage)
	}
}

// commitArgs reads each -m '<message>', in order, and the paths after --.
func commitArgs(args []string) (msgs []string, paths []string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			for _, p := range args[i+1:] {
				if !validPath(p) {
					die("'%s' is not a path inside the tree", p)
				}
				paths = append(paths, p)
			}
			return
		case a == "-m" || a == "--message":
			if i+1 >= len(args) {
				die("%s needs a summary", a)
			}
			i++
			msgs = append(msgs, args[i])
		case strings.HasPrefix(a, "--message="):
			msgs = append(msgs, strings.TrimPrefix(a, "--message="))
		default:
			die("topictree git commit takes only -m '<summary>' and -- <paths>, not %s", a)
		}
	}
	return
}

func gitCommit(w wtree, args []string) {
	msgs, paths := commitArgs(args)
	if !w.linked {
		if len(msgs) > 1 {
			die("in the folder, -m is the check-in's reason, once. Nothing written.")
		}
		folderCommit(strings.Join(msgs, ""), len(msgs) > 0, paths)
		return
	}
	// several -m are paragraphs of one message, as git joins them
	worktreeCommit(w, strings.Join(msgs, "\n\n"), len(msgs) > 0, paths)
}

// folderCommit: in the folder, topictree git commit checks in the edited
// pages, each with its change record, as topictree checkin does.
func folderCommit(why string, set bool, paths []string) {
	st.needHost()
	folder := headSettings().Pages // HEAD's: pages/ in format 2; format 3's from paths, not a conversion's draft
	if folder == "" {
		die("nothing to check in: in the folder, topictree git commit checks in edited topic pages, and this store gives no topic-pages folder (records are written by their commands)")
	}
	out, _ := git("status", "--porcelain", "--no-renames", "--untracked-files=all", "-z", "--", strings.TrimSuffix(folder, "/"))
	var pages []string
	for _, e := range strings.Split(out, "\x00") {
		if len(e) > 3 && strings.HasSuffix(e[3:], ".md") {
			pages = append(pages, e[3:])
		}
	}
	sort.Strings(pages)
	if len(paths) > 0 {
		var named []string // each page once, however often it is named
		for _, p := range paths {
			if !contains(pages, p) {
				die("%s is not an edited page; in the folder, topictree git commit checks in edited pages only (records are written by their commands)", p)
			}
			if !contains(named, p) {
				named = append(named, p)
			}
		}
		pages = named
	}
	if len(pages) == 0 {
		die("nothing to check in: in the folder, topictree git commit checks in edited pages (records are written by their commands)")
	}
	if !set {
		why = readText("reason for the check-in (one line)")
	}
	oneLine(why, "reason")
	// Every page is checked before any is written, so a refusal writes nothing.
	for _, pg := range pages {
		slug := strings.TrimSuffix(strings.TrimPrefix(pg, folder), ".md")
		if !slugOK(slug) || strings.Contains(slug, "/") {
			die("%s is not a page (%s<topic>.md). Nothing written.", pg, folder)
		}
		if err := plainFile(pg); err != nil {
			die("%v. Nothing written.", err)
		}
		if b, err := os.ReadFile(pg); err == nil {
			content, _ := setPointer(normalizeText(b), slug)
			if err := pageCheck(pg, content, nil); err != nil {
				die("%v\nNothing written; fix it and run the commit again.", err)
			}
		} else if !inHEAD(pg) {
			die("no page %s. Nothing written.", pg)
		}
	}
	// One check-in for all of them, as topictree checkin makes it: one commit, each
	// page with its change record.
	st.checkIn(&wopts{val: map[string]string{}, has: map[string]bool{}}, why, readKept(pages))
}

func worktreeCommit(w wtree, title string, titleSet bool, paths []string) {
	w.enter()
	if exists(gitPath("MERGE_HEAD")) {
		finishMerge(w)
		return
	}
	// An ordinary commit takes its whole message in -m: the summary, a blank
	// line, the body. Stdin is not read; text put there would be lost, so it
	// refuses. The whole message is checked before the index is locked, by
	// the settings the commit is expected to hold, and again under the lock by
	// the settings it holds.
	var body string
	if bodyOnStdin(os.Stdin) {
		die("a worktree commit takes its whole message in -m and does not read stdin, so the text there would be lost: %s; if the text on stdin is not for this commit, give </dev/null. Nothing committed.", messageForm(w.name))
	}
	if titleSet {
		summary, b, ok := splitMessage(title)
		if !ok {
			die("the message's first line is the summary, and the second is blank before the body: %s. Nothing committed.", messageForm(w.name))
		}
		title, body = summary, b
		if t := strings.TrimSpace(title); t != "" {
			es := expectedSettings(paths)
			if n, kind := leakLine(title, es); n > 0 {
				die("the summary looks like %s. Nothing committed.", aKind(kind))
			}
			// the caller's lines may not read as TopicTree's own (a Topic: line
			// would count the commit as that topic's); the Session: line is added
			// after them
			if why := ownLineTrouble(worktreeMessage(t, body, "")); why != "" {
				die("%s Nothing committed.", why)
			}
			if why := messageTrouble(worktreeMessage(t, body, sessionID()), es); why != "" {
				die("%s Nothing committed.", why)
			}
		}
	}
	// Format 3: git's index lock of the worktree is held from the check of
	// what is staged to the commit, every git call working on a copy of the
	// index that takes the index's place once the commit is made; a refusal
	// leaves the index as it was, and no other git stages in between.
	held := holdWorktree3(w)
	defer held.release()
	// What the index held before, so that a refusal puts back exactly that.
	saved, _ := git("write-tree")
	// A change staged by hand beside a newer one in the folder would be
	// dropped by staging the folder's version.
	stagedApartWorktree3(w, paths)
	addArgs := []string{"add", "-A"}
	if len(paths) > 0 {
		addArgs = append(append(addArgs, "--"), paths...)
	}
	if _, err := git(addArgs...); err != nil {
		die("cannot stage the changes: %v", err)
	}
	unstageAll := func() {
		if saved != "" {
			_, _, _ = gitCmd(0, nil, "read-tree", saved)
		} else {
			_, _, _ = gitCmd(0, nil, "reset", "-q")
		}
	}
	out, _ := git("diff", "--cached", "--name-status", "--no-renames", "-z")
	entries := parseNameStatusZ(out)
	if len(entries) == 0 {
		die("nothing to commit in worktree %s", w.name)
	}
	// The worktree's own settings give its records and topic-pages folders:
	// records/ and pages/ in format 2, from paths in format 3.
	// The settings the commit holds: HEAD's, or the staged ones where the
	// commit takes topictree.yaml; never a draft left aside.
	only3 := len(paths) > 0
	if only3 {
		// The paths named, as git reads the pathspec (globs too), alone: a
		// change staged by hand beside them stays staged and out.
		out, _ := git(append([]string{"diff", "--cached", "--name-only", "--no-renames", "-z", "--"}, paths...)...)
		chosen := map[string]bool{}
		for _, p := range strings.Split(out, "\x00") {
			if p != "" {
				chosen[p] = true
			}
		}
		var named []nameStatus
		for _, e := range entries {
			if chosen[e.path] {
				named = append(named, e)
			}
		}
		entries = named
		if len(entries) == 0 {
			unstageAll()
			die("nothing to commit in worktree %s among the paths named", w.name)
		}
	}
	ws := defaultSettings()
	if t, err := treeSource("HEAD"); err == nil {
		ws = settingsAt(t)
	}
	for _, e := range entries {
		if e.path == settingsFile {
			if staged, err := indexSource(); err == nil {
				ws = settingsAt(staged)
			}
		}
	}
	// A settings problem that stops writing commands stops the commit too,
	// unless the commit's own settings are free of it.
	if why := settingsTrouble(ws); why != "" {
		unstageAll()
		die("%s Nothing committed.", why)
	}
	if titleSet {
		// by the settings the commit holds, never a draft left aside
		if n, kind := leakLine(title, ws); n > 0 {
			unstageAll()
			die("the summary looks like %s. Nothing committed.", aKind(kind))
		}
	}
	var recs, pages, others []nameStatus
	for _, e := range entries {
		switch {
		case ws.inRecords(e.path) && (e.status == "A" || ws.recordAddOnly(e.path)):
			// a new record takes its own commit; in a records folder set write:
			// edit a changed record goes as any file, held by the commit check
			// to the fields that may change
			recs = append(recs, e)
		case ws.inPages(e.path): // format 3: its .md files alone
			pages = append(pages, e)
		default:
			others = append(others, e)
		}
	}
	var msg string
	switch {
	case len(recs) > 1:
		unstageAll()
		var names []string
		for _, r := range recs {
			names = append(names, r.path)
		}
		die("one operation per commit, as the data README's \"Writing by hand\" says: %d records are staged (%s). Commit each with its own page: topictree git -w %s commit -- <record> [<page>]. Nothing committed.", len(recs), strings.Join(names, ", "), w.name)
	case len(recs) == 1:
		if titleSet {
			unstageAll()
			die("a record's commit takes its title from the record (the data README's \"Commit messages\"); leave out -m. Nothing committed.")
		}
		if recs[0].status != "A" {
			unstageAll()
			die("%s: records are add-only; write a correcting record instead. Nothing committed.", recs[0].path)
		}
		content, err := git("cat-file", "-p", ":"+recs[0].path)
		if err != nil {
			unstageAll()
			die("cannot read %s: %v", recs[0].path, err)
		}
		_ = content
		// The record is read with the store the index holds: what would be committed.
		staged, err := indexSource()
		if err != nil {
			unstageAll()
			die("cannot read what is staged: %v", err)
		}
		sto := loadStore(staged)
		var r *RecordFile
		if sto.Cat != nil {
			for _, x := range sto.Cat.Records {
				if x.Path == recs[0].path {
					r = x
				}
			}
		}
		if r == nil {
			why := "it has no header, no kind or no id"
			if ps := problemsAt(sto, recs[0].path); len(ps) > 0 {
				why = ps[0].Msg
			}
			unstageAll()
			die("%s cannot be read as a record: %s Nothing committed.", recs[0].path, why)
		}
		allowed := map[string]bool{}
		switch r.Kind {
		case "change":
			allowed[r.one["page"]] = true
		case "topic":
			if r.one["op"] != "" {
				for _, f := range r.lists["from"] {
					allowed[ws.Pages+f+".md"] = true
				}
				allowed[ws.Pages+r.one["slug"]+".md"] = true
			}
		}
		for _, e := range append(append([]nameStatus{}, pages...), others...) {
			if !allowed[e.path] {
				unstageAll()
				die("one operation per commit: %s goes in a commit of its own; only the record's own page may come with %s. Nothing committed.", e.path, recs[0].path)
			}
		}
		if r.Kind == "change" {
			found := false
			for _, e := range pages {
				found = found || e.path == r.one["page"]
			}
			if !found {
				unstageAll()
				die("%s checks in %s, which is not changed here. Nothing committed.", recs[0].path, r.one["page"])
			}
		}
		replaced := ""
		if head, err := treeSource("HEAD"); err == nil && r.Kind == "refile" {
			replaced = loadStore(head).replacedTopic(r)
		}
		msg = composeMessage(opFor(r, sto.Cat), r, sto.Cat, "", replaced, false)
	default:
		if len(pages) > 0 {
			unstageAll()
			die("a page change is committed with its change record (the data README's \"Writing by hand\", \"A page\"): write the change record and commit both. Nothing committed.")
		}
		if !titleSet || strings.TrimSpace(title) == "" {
			unstageAll()
			die("a change outside records/ and pages/ (a page of a declared kind, the README, docs/ or the layout) needs a plain summary: topictree git -w %s commit -m '<summary>'. Nothing committed.", w.name)
		}
		oneLine(title, "summary")
		msg = worktreeMessage(strings.TrimSpace(title), body, sessionID())
	}
	if why := messageTrouble(msg, ws); why != "" {
		unstageAll()
		die("%s Nothing committed.", why)
	}
	f := gitPath("topictree-commit-message")
	if err := atomicfile.Write(f, []byte(msg), 0o644); err != nil {
		unstageAll()
		die("cannot write the commit message: %v", err)
	}
	defer os.Remove(f)
	commitArgs := append([]string{"commit", "-q", "--cleanup=whitespace", "-F", f}, assistantSign()...)
	if only3 {
		commitArgs = append(append(commitArgs, "--"), paths...) // those paths alone; other staging stays staged
	}
	// an assistant's commit carries the assistant's identity, never the
	// user's own from git's config, and is not signed
	if _, errOut, err := gitCmdEnv(0, nil, assistantEnv(), commitArgs...); err != nil {
		unstageAll()
		die("the commit was refused: %s. Nothing committed.", gitrun.AllLines(errOut, refusalRoom))
	}
	var ps []string
	for _, e := range entries {
		ps = append(ps, e.path)
	}
	held.install(ps)
	t, _, _ := strings.Cut(msg, "\n")
	say("Committed on %s: %s", w.branch, t)
	say("Next: topictree git -w %s push, then topictree pr create %s.", w.name, w.name)
}

// splitMessage parts a worktree commit's message into its summary (the first
// line) and its body (after a blank second line), the body as git's
// whitespace cleanup leaves it: without CRs, trailing whitespace or blank
// lines around it. ok is false when the second line is not blank.
func splitMessage(msg string) (summary, body string, ok bool) {
	lines := strings.Split(strings.ReplaceAll(msg, "\r", ""), "\n")
	if len(lines) > 1 && strings.TrimSpace(lines[1]) != "" {
		return "", "", false
	}
	summary = lines[0]
	if len(lines) > 2 {
		rest := lines[2:]
		for i, l := range rest {
			rest[i] = strings.TrimRight(l, " \t")
		}
		body = strings.Trim(strings.Join(rest, "\n"), "\n")
	}
	return summary, body, true
}

// messageForm shows a worktree commit's message with a body.
func messageForm(wt string) string {
	return "topictree git -w " + wt + " commit -m \"$(cat <<'EOF'\n<summary>\n\n<body, trailers last>\nEOF\n)\""
}

// worktreeMessage is an ordinary worktree commit's message: the summary cut to
// 72 characters, the body after a blank line, and the Session: line, which
// joins the body's last paragraph when that paragraph is trailers.
func worktreeMessage(title, body, session string) string {
	msg := cutTitle(title) + "\n"
	if body != "" {
		msg += "\n" + body + "\n"
	}
	if session != "" {
		if !trailerParagraph(body) {
			msg += "\n"
		}
		msg += "Session: " + session + "\n"
	}
	return msg
}

var reTrailerLine = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*: `)

// trailerParagraph: is the body's last paragraph trailers ("Token: value"
// lines, a continuation line indented)?
func trailerParagraph(body string) bool {
	if body == "" {
		return false
	}
	last := body
	if i := strings.LastIndex(body, "\n\n"); i >= 0 {
		last = body[i+2:]
	}
	for i, l := range strings.Split(last, "\n") {
		continued := i > 0 && (strings.HasPrefix(l, " ") || strings.HasPrefix(l, "\t"))
		if !continued && !reTrailerLine.MatchString(l) {
			return false
		}
	}
	return true
}

// ownLineTrouble names the first line of a message that starts with one of
// TopicTree's own message keys (Topic:, Op:, Session: …); "" when none does.
func ownLineTrouble(msg string) string {
	for i, l := range strings.Split(msg, "\n") {
		if m := reOwnLine.FindStringSubmatch(l); m != nil {
			return fmt.Sprintf("line %d of the commit message starts with '%s:', one of TopicTree's own message lines; reword it.", i+1, m[1])
		}
	}
	return ""
}

// messageTrouble says why a commit message would fail the checks every
// machine runs on messages (messageCheck) under the settings s; "" when it
// passes.
func messageTrouble(msg string, s *Settings) string {
	lines := strings.Split(msg, "\n")
	for i, l := range lines {
		if reProductTrailer.MatchString(strings.TrimRight(l, "\r")) {
			lines[i] = "" // the line keeps its number
		}
	}
	text := strings.Join(lines, "\n")
	if n := conflictMarker(text); n > 0 {
		return fmt.Sprintf("line %d of the commit message is a git conflict marker.", n)
	}
	if n, kind := leakLine(text, s); n > 0 {
		return fmt.Sprintf("line %d of the commit message looks like %s.", n, aKind(kind))
	}
	return ""
}

// expectedSettings are the settings a worktree commit is expected to hold,
// read before the index is locked: HEAD's, or the worktree's topictree.yaml
// where the commit would take it.
func expectedSettings(paths []string) *Settings {
	head, err := treeSource("HEAD")
	if err != nil {
		return defaultSettings()
	}
	s := settingsAt(head)
	out, _ := git(append([]string{"status", "--porcelain", "--no-renames", "--untracked-files=all", "-z", "--"}, paths...)...)
	for _, e := range strings.Split(out, "\x00") {
		if len(e) > 3 && e[3:] == settingsFile {
			if b, err := os.ReadFile(settingsFile); err == nil {
				s = settingsAt(overlay(head, settingsFile, b))
			}
		}
	}
	return s
}

// finishMerge commits a merge whose conflicts were resolved by hand, with
// git's merge message; in an agent run, under the assistant's identity and
// unsigned.
func finishMerge(w wtree) {
	// Format 3: the index held as for a commit, and a resolution staged by
	// hand beside a newer file in the folder kept.
	held := holdWorktree3(w)
	defer held.release()
	stagedApartWorktree3(w, nil)
	// The conflicted files, checked for leftover markers before anything is
	// staged, so that git's record of the conflict stays until they are clean.
	u, _ := git("diff", "--name-only", "--diff-filter=U", "-z")
	var conflicted []string
	for _, p := range strings.Split(u, "\x00") {
		if p == "" {
			continue
		}
		conflicted = append(conflicted, p)
		if b, err := os.ReadFile(p); err == nil && conflictMarker(string(b)) > 0 {
			die("%s still has conflict markers; resolve them, then run the commit again. Nothing committed.", p)
		}
	}
	// Only the resolved files and changes to tracked files go in; untracked files stay out.
	if len(conflicted) > 0 {
		if _, err := git(append([]string{"add", "--"}, conflicted...)...); err != nil {
			die("cannot stage the resolved files: %v", err)
		}
	}
	if _, err := git("add", "-u"); err != nil {
		die("cannot stage the resolved files: %v", err)
	}
	// the settings the merge commits, free of a problem that stops writing
	// commands
	if staged, err := indexSource(); err == nil {
		if why := settingsTrouble(settingsAt(staged)); why != "" {
			die("%s Nothing committed; the merge stays in progress.", why)
		}
	}
	if _, errOut, err := gitCmdEnv(0, nil, assistantEnv(), append([]string{"commit", "-q", "--no-edit", "--cleanup=strip"}, assistantSign()...)...); err != nil {
		die("the merge commit was refused: %s", gitrun.AllLines(errOut, refusalRoom))
	}
	// the paths the merge brings into the branch, for the repair advice
	// should the index not take them
	ps := append([]string{}, conflicted...) // the conflicts too, which a merge that keeps one side's text brings no change for
	if out, err := git("diff", "--name-only", "--no-renames", "-z", "HEAD^1", "HEAD"); err == nil {
		for _, p := range strings.Split(out, "\x00") {
			if p != "" && !contains(ps, p) {
				ps = append(ps, p)
			}
		}
	}
	held.install(ps)
	_ = os.Remove(gitPath("topictree-merging"))
	say("Merged %s into %s in worktree %s.", st.branch, w.branch, w.name)
}

// worktreePush pushes a worktree's branch after a fetch; the pre-push hook
// runs the worktree gate (only its own branch, the base check, every commit
// and the whole tree checked).
func worktreePush(w wtree) {
	if w.branch == "" {
		die("worktree %s is not on a branch", w.name)
	}
	branchSettings3(w.branch)
	st.lockOrDie()
	st.fetchOrDie()
	w.enter()
	tip, _ := git("rev-parse", "refs/heads/"+w.branch)
	if r, err := git("rev-parse", "-q", "--verify", "refs/remotes/origin/"+w.branch); err == nil && r == tip {
		say("Nothing to push: %s on the remote is the same.", w.branch)
		return
	}
	if gitOK("merge-base", "--is-ancestor", tip, st.target()) {
		die("nothing to push: %s holds nothing that %s lacks", w.branch, st.branch)
	}
	if out, _ := git("status", "--porcelain"); out != "" {
		say("note: worktree %s has changes not committed; they are not pushed.", w.name)
	}
	if err := pushOutput("-q", "-u", "origin", "refs/heads/"+w.branch+":refs/heads/"+w.branch); err != nil {
		die("the push was refused: %v", err)
	}
	n, _ := git("rev-list", "--count", st.target()+".."+tip)
	say("Pushed %s (%s commit(s) beyond %s). Next: topictree pr create %s.", w.branch, n, st.branch, w.name)
}

// worktreeMerge brings the configured branch into a worktree's branch: no
// rebase, no autostash, no strategy options. An arriving commit that fails
// the checks raises the ALERT and is merged, as in the folder: the configured
// branch on the remote holds it already. A merge that stops on conflicts stays
// for the hand to finish (topictree git commit) or undo (topictree git merge
// --abort). In an agent run the merge commit carries the assistant's
// identity and is not signed.
func worktreeMerge(w wtree) {
	w.enter()
	if exists(gitPath("MERGE_HEAD")) {
		die("a merge is in progress in worktree %s: resolve it and run topictree git -w %s commit, or topictree git -w %s merge --abort", w.name, w.name, w.name)
	}
	if out, _ := git("status", "--porcelain", "--untracked-files=no"); out != "" {
		die("worktree %s has changes not committed; commit them first (no autostash). Nothing merged.", w.name)
	}
	target := st.target()
	if base := st.baseOr(""); base != "" && gitOK("cat-file", "-e", base+"^{commit}") && !gitOK("merge-base", "--is-ancestor", base, target) {
		st.rewrittenMsg(std.err)
		die("the configured branch was rewritten; nothing merged")
	}
	if gitOK("merge-base", "--is-ancestor", target, "HEAD") {
		say("Already up to date with %s.", st.branch)
		return
	}
	head, _ := git("rev-parse", "HEAD")
	for _, l := range arrivingLeaks(head, target) {
		st.alertLeak(l, target)
	}
	marker := gitPath("topictree-merging")
	_ = os.WriteFile(marker, nil, 0o644)
	mergeArgs := append([]string{"-c", "merge.autoStash=false", "merge", "-q", "--no-edit", "--no-log",
		"--no-verify-signatures"}, assistantSign()...)
	_, errOut, err := gitCmdEnv(0, nil, assistantEnv(), append(mergeArgs, target)...)
	if err == nil {
		_ = os.Remove(marker)
		say("Merged %s into %s in worktree %s.", st.branch, w.branch, w.name)
		return
	}
	if exists(gitPath("MERGE_HEAD")) {
		u, _ := git("diff", "--name-only", "--diff-filter=U")
		say("The merge stopped on conflicts in: %s. Edit those files in %s, then topictree git -w %s commit; or undo it with topictree git -w %s merge --abort.", strings.Join(strings.Fields(u), ", "), w.path, w.name, w.name)
		panic(exitErr{code: 1, msg: ""})
	}
	_ = os.Remove(marker)
	die("the merge failed: %s", gitrun.AllLines(errOut, 300))
}

// mergeAbort undoes a merge in a worktree, only one topictree began.
func mergeAbort(w wtree) {
	w.enter()
	if !exists(gitPath("MERGE_HEAD")) {
		die("no merge is in progress in worktree %s", w.name)
	}
	if !exists(gitPath("topictree-merging")) {
		die("the merge in worktree %s was not begun by topictree; topictree does not undo it", w.name)
	}
	if _, err := git("merge", "--abort"); err != nil {
		die("git could not undo the merge: %v", err)
	}
	_ = os.Remove(gitPath("topictree-merging"))
	say("Undid the merge in worktree %s.", w.name)
}
