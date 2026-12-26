package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

const checkLocalCommandsEnv = "_TOPICTREE_CHECK_LOCAL_COMMANDS"

// checkLocalCommands is shared by the checks in an all-store call so they
// resolve collisions against the same copy of the local file.
type checkLocalCommands struct {
	Path      string
	Text      []byte
	ReadError string
}

func snapshotLocalCommands() checkLocalCommands {
	path, text, err := readLocalCommandsFile()
	snapshot := checkLocalCommands{Path: path, Text: []byte(text)}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		snapshot.ReadError = err.Error()
	}
	return snapshot
}

func (snapshot checkLocalCommands) parse() commandFile {
	var err error
	if snapshot.ReadError != "" {
		err = errors.New(snapshot.ReadError)
	}
	return parseCommandFile(string(snapshot.Text), err, "local", snapshot.Path, "")
}

func commandsForCheck() commandSet {
	agent := runByAgent()
	if os.Getenv(checkLocalCommandsEnv) != "1" {
		return loadCommandsWithLocal(agent, readLocalCommands(), true)
	}
	var snapshot checkLocalCommands
	if err := json.NewDecoder(io.LimitReader(os.Stdin, 2*maxCommandsSize)).Decode(&snapshot); err != nil {
		die("cannot read the local commands snapshot: %v", err)
	}
	local := snapshot.parse()
	local.problems = nil // The parent prints parse problems after the store checks.
	return loadCommandsWithLocal(agent, local, true)
}

// check, in its three forms: the store's problems; a worktree's branch as a
// whole; one file as it would stand in the store. Each prints one line per
// problem, <path>:<line>: <what is wrong> Fix: <how>, then a count; the exit
// status is 1 when there is a problem, else 0.

func cmdCheck(args []string) {
	defer debugPhase("check")()
	switch {
	case len(args) == 0:
		storeCheck(false)
	case args[0] == "--full" && len(args) == 1:
		storeCheck(true)
	case args[0] == "-w" || args[0] == "--worktree":
		wholeCheck(args)
	case args[0] == "--staged":
		stagedList(args[1:])
	case args[0] == "changes":
		changesList(args[1:])
	case args[0] == "file" && len(args) == 3:
		fileCheck(args[1], args[2])
	default:
		die("usage: topictree check [--full] | topictree check -w <worktree> | topictree check file <repository path> <file on disk> | topictree check --staged [-w <worktree>] | topictree check changes [--date <when>] [--json]")
	}
}

// quoteWarnings: quote marks attribute words to the user only in a decision's
// Words; a page line that holds them cites the decision.
func quoteWarnings(name, content string) []string {
	var out []string
	for n, l := range strings.Split(content, "\n") {
		if strings.ContainsAny(l, "「『") && len(citedIDs(l)) == 0 {
			out = append(out, fmt.Sprintf("%s line %d holds 「」 quote marks but cites no decision: quote marks attribute words to the user only in a decision's Words; cite the decision, or write it without them", name, n+1))
		}
	}
	return out
}

// printProblems prints problems as check does: the lines, a note about missing
// list files, and one closing line with the count (and, when the settings stop
// writing, the clause that says so). It returns how many there are. When more
// findings follow (check --full's), a store with no problem of its own does
// not get the verdict line.
func printProblems(w io.Writer, lines []string, ps []Problem, missing []string, more bool) int {
	n, files, stops := counts(ps)
	// A declared list whose file is missing counts as empty; nothing stops. The
	// note follows the verdict, or comes before the problem lines, so the count
	// stays last.
	note := ""
	if len(missing) > 0 {
		note = fmt.Sprintf("note: missing list files, each read as an empty list: %s.", joinList(missing))
	}
	if n == 0 {
		for _, l := range lines {
			fmt.Fprintln(w, l)
		}
		if !more {
			fmt.Fprintln(w, "No problems.")
		}
		if note != "" {
			fmt.Fprintln(w, note)
		}
		return 0
	}
	if note != "" {
		fmt.Fprintln(w, note)
	}
	for _, l := range lines {
		fmt.Fprintln(w, l)
	}
	inFiles := n
	for _, p := range ps {
		if p.Path == "" {
			inFiles--
		}
	}
	var count string
	switch {
	case files == 0:
		count = countOf(n, "problem")
	case inFiles == n:
		count = fmt.Sprintf("%s in %s", countOf(n, "problem"), countOf(files, "file"))
	default:
		count = fmt.Sprintf("%s for the store and %s in %s", countOf(n-inFiles, "problem"), countOf(inFiles, "problem"), countOf(files, "file"))
	}
	if stops > 0 {
		fmt.Fprintf(w, "%s; writing commands stop until %s is fixed.\n", count, settingsFile)
	} else {
		fmt.Fprintf(w, "%s.\n", count)
	}
	return n
}

// storeCheck lists every problem the store holds: the repair list; full adds
// what reading every file takes, run only by hand: the internal links, the
// pages citing a replaced decision, and a comparison of the store's index
// with one built from every file of HEAD.
func storeCheck(full bool) {
	st.setup()
	st.refreshIfStale()
	sto := loadStore(workSource())
	if sto.Settings.NewerFormat != "" {
		die("%s Nothing written.", sto.unusable())
	}
	var lines, missing []string
	// TopicTree's hook line in this store folder, where check runs: a missing one is
	// reported with the exact line to add, never written back.
	ps := append(append([]Problem{}, sto.Problems...), st.hookProblems()...)
	if crlfCheckout(sto.Settings) {
		ps = append(ps, newProblem("", 0, "checkout-crlf"))
	}
	for _, p := range ps {
		lines = append(lines, p.String())
	}
	commands := commandsForCheck()
	settings := sto.Settings
	settingsUnreadable := settings.Missing || settings.NotPlain != "" || settings.FormatBad ||
		slices.ContainsFunc(settings.Problems, commandsSettingsUnreadable)
	// Settings validation already reports why an unreadable settings file
	// could not supply a commands path.
	for _, p := range commands.Problems {
		if slices.Contains(settings.Problems, p) || (settingsUnreadable && slices.Contains(commands.settingsReadProblems, p)) {
			continue
		}
		ps = append(ps, p)
		if commands.workingCopyProblems[p] {
			p.Msg = fmt.Sprintf("[working copy] %s", p.Msg)
		}
		lines = append(lines, escapeDisplay(p.String()))
	}
	if sto.Lists != nil {
		missing = sto.Lists.missing()
	}
	// The full report and the index comparison print to the standard output
	// themselves; they run first, their output held back, so that the verdict
	// line knows whether they found anything. The comparison builds the index
	// again, once, and nothing printed before it reads the index.
	var held bytes.Buffer
	extra := 0
	if full {
		extra += fullReport(&held, sto)
		if indexDiffers(&held, sto) {
			extra++
		}
	}
	n := printProblems(std.out, lines, ps, missing, extra > 0)
	for _, p := range sto.Settings.Warnings {
		fmt.Fprintln(std.out, "warning: "+p.plain())
	}
	assetNote(std.out, sto.Settings)
	st.pagesNote(std.out)
	std.out.Write(held.Bytes())
	n += extra
	if n > 0 {
		panic(exitErr{code: 1, msg: ""})
	}
}

// crlfCheckout looks for a CRLF-only difference from the index. Git can reuse
// cached file stats after core.autocrlf changes, so sample the index as well
// as the files status reports. One match is enough for the store.
func crlfCheckout(settings *Settings) bool {
	const maxFiles = 32
	checked := map[string]bool{}
	check := func(path, oid string) bool {
		if checked[path] || settings.Unread(path) {
			return false
		}
		checked[path] = true
		return crlfCheckoutFile(path, oid)
	}
	out, err := git("--no-optional-locks", "-c", "core.fsmonitor=false", "status", "--porcelain=v2", "--no-renames", "--untracked-files=no", "--ignore-submodules=all", "-z")
	if err != nil {
		return false
	}
	for entry := range strings.SplitSeq(out, "\x00") {
		// Ordinary entries have kind, XY, submodule state, three modes,
		// HEAD and index blob IDs, then the whole path.
		fields := strings.SplitN(entry, string(' '), 9)
		if len(fields) != 9 || fields[0] != "1" || len(fields[1]) != 2 || fields[1][1] != 'M' {
			continue
		}
		indexMode, workMode := fields[4], fields[5]
		if indexMode != workMode || modeKind(indexMode) != "file" {
			continue
		}
		if check(fields[8], fields[7]) {
			return true
		}
		if len(checked) == maxFiles {
			return false
		}
	}
	out, err = git("ls-files", "-s", "-z")
	if err != nil {
		return false
	}
	checkIndex := func(path, meta string) bool {
		f := strings.Fields(meta)
		return len(f) == 3 && f[2] == "0" && modeKind(f[0]) == "file" && check(path, f[1])
	}
	// Check the settings before the first paths in index order.
	for entry := range strings.SplitSeq(out, "\x00") {
		meta, path, ok := strings.Cut(entry, "\t")
		if ok && path == settingsFile {
			if checkIndex(path, meta) {
				return true
			}
			break
		}
	}
	for entry := range strings.SplitSeq(out, "\x00") {
		if len(checked) == maxFiles {
			break
		}
		meta, path, ok := strings.Cut(entry, "\t")
		if ok && path != settingsFile && checkIndex(path, meta) {
			return true
		}
	}
	return false
}

func crlfCheckoutFile(rel, indexBlob string) bool {
	const maxBytes = 1 << 20
	size, missing, notPlain := statPlain(rel)
	if missing || notPlain != "" || size > maxBytes {
		return false
	}
	f, err := os.Open(filepath.FromSlash(rel))
	if err != nil {
		return false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil || len(b) > maxBytes || bytes.IndexByte(b, 0) >= 0 {
		return false
	}
	crlf := []byte("\r\n")
	if n := bytes.Count(b, crlf); n == 0 || n != bytes.Count(b, []byte("\n")) {
		return false
	}
	lf := bytes.ReplaceAll(b, crlf, []byte("\n"))
	if bytes.IndexByte(lf, '\r') >= 0 {
		return false
	}
	// Hash the exact LF bytes in this repository's object format. Git does
	// not apply clean filters or write an object for this invocation.
	oid, _, err := gitCmd(0, lf, "hash-object", "--stdin", "--no-filters")
	if err != nil || strings.TrimSpace(oid) != indexBlob {
		return false
	}
	// An explicit eol attribute can make CRLF the intended checkout.
	attr, _ := git("check-attr", "-z", "eol", "--", rel)
	return !strings.HasSuffix(attr, "\x00eol\x00crlf\x00")
}

// fullReport is check --full's part: every broken internal link, ambiguous
// wikilink and case difference, then every page line citing a replaced
// decision or one no longer in force, on pages of every kind. It
// returns how many lines it printed.
func fullReport(w io.Writer, sto *Store) int {
	found := fullLinks()
	if sto.Cat != nil {
		pages := map[string]bool{}
		for _, pg := range sto.Cat.Pages {
			pages[pg.Path] = true
		}
		for _, p := range workSource().allFiles() {
			if !pages[p] && (sto.Settings.Pages == "" || !strings.HasPrefix(p, sto.Settings.Pages) || !strings.HasSuffix(p, ".md")) {
				continue
			}
			if b, err := os.ReadFile(p); err == nil && textFile(b) {
				found = append(found, sto.Cat.replacedCitations(p, normalizeText(b))...)
			}
		}
	}
	if len(found) == 0 {
		fmt.Fprintln(w, "Links and citations: no broken internal link, and no page cites a replaced decision.")
		return 0
	}
	fmt.Fprintln(w, "Links and citations:")
	for _, l := range found {
		fmt.Fprintln(w, "  "+l)
	}
	fmt.Fprintf(w, "%s.\n", countOf(len(found), "finding"))
	return len(found)
}

// indexDiffers says, for check --full, where the store's index differs from
// one built from every file of HEAD, and builds it again.
func indexDiffers(w io.Writer, sto *Store) bool {
	head, err := git("rev-parse", "-q", "--verify", "HEAD^{commit}")
	if err != nil || head == "" || !indexSettings(sto.Settings) {
		return false
	}
	t, err := treeSource(head)
	if err != nil {
		return false
	}
	at := loadStore(t)
	drift, ok := indexDrift(at)
	if !ok || len(drift) == 0 {
		return false
	}
	more := ""
	if len(drift) > 3 {
		more = fmt.Sprintf(" and %d more", len(drift)-3)
		drift = drift[:3]
	}
	fmt.Fprintf(w, "The store's index differs from a full read: %s%s. It is built again.\n", strings.Join(drift, "; "), more)
	if x, err := buildIndex(filepath.Join(commonGitDir(), "topictree", "index"), head, at.Settings, at.Lists); err == nil {
		facts.index = true
		ixAt[head] = x
		keepIndex(x)
	}
	return true
}

// fileCheck is topictree check file: the problems one file would have at a
// path of the store, and those it would bring to other files. The file is not
// stored, so a problem has no route yet.
func fileCheck(path, file string) {
	if !filepath.IsAbs(file) && startDir != "" {
		file = filepath.Join(startDir, file)
	}
	b, err := os.ReadFile(file)
	if err != nil {
		die("cannot read %s: %v", file, err)
	}
	path = filepath.ToSlash(filepath.Clean(path))
	if !insidePath(path) {
		die("'%s' is not a path from the store's top folder; usage: topictree check file <repository path> <file on disk>", path)
	}
	st.setup()
	base := workSource()
	over := overlay(base, path, b)
	over.onDisk = true // the file is judged as git would commit it
	before, after := loadStore(base), loadStore(over)
	if after.Settings.NewerFormat != "" {
		die("%s Nothing written.", after.unusable())
	}
	if as := after.Settings; (as.NotFormat3 || as.Missing || as.NotPlain != "") && path != settingsFile {
		// a file is judged by settings that can be used: no "No problems." for a store not read
		die("%s Nothing shown.", after.unusable())
	}
	brought := map[string]bool{}
	for _, p := range introduced(before.Problems, after.Problems) {
		brought[p.plain()] = true
	}
	var ps []Problem
	var lines []string
	for _, p := range after.Problems {
		if p.Path == path || brought[p.plain()] {
			ps = append(ps, p)
			lines = append(lines, p.plain())
		}
	}
	s := before.Settings
	if path == s.CommandsPath() && !s.FormatBad && !slices.ContainsFunc(s.Problems, commandsSettingsUnreadable) {
		text := ""
		var err error
		if len(b) > maxCommandsSize {
			err = commandFileTooLarge(path, maxCommandsSize)
		} else {
			text = string(b)
		}
		commands := parseRepositoryCommands(text, err, path, "")
		for _, p := range commands.problems {
			ps = append(ps, p)
			lines = append(lines, escapeDisplay(p.String()))
		}
	}
	if n := printProblems(std.out, lines, ps, nil, false); n > 0 {
		panic(exitErr{code: 1, msg: ""})
	}
}

// stagedList is topictree check --staged [-w <worktree>]: the checks the
// pre-commit hook runs, on what is staged, without committing, with every
// problem listed. It checks as the hook would for a commit made from
// this shell, by the author git would give it.
func stagedList(args []string) {
	wt := ""
	switch {
	case len(args) == 2 && (args[0] == "-w" || args[0] == "--worktree"):
		wt = args[1]
	case len(args) != 0:
		die("usage: topictree check --staged [-w <worktree>]")
	}
	st.setup()
	w := st.resolveWorktree(wt)
	w.enter()
	res, err := stagedCheck()
	if err != nil {
		die("%v", err)
	}
	if res.nothing {
		say("Nothing is staged.")
		return
	}
	if len(res.named) > 0 {
		sayH("On %s each of these would need the user's confirmation; on this branch it passes, and the user's merge of the pull request confirms it:", st.branch)
		for _, n := range res.named {
			say("  %s", n)
		}
	}
	for _, x := range res.warnings {
		say("warning: %s", x)
	}
	for _, p := range res.problems {
		say("%s", p)
	}
	if len(res.problems) > 0 {
		say("%s in what is staged.", countOf(len(res.problems), "problem"))
	} else {
		say("What is staged passes the commit check.")
	}
	say("%s", res.who)
	if len(res.problems) > 0 {
		panic(exitErr{code: 1, msg: ""})
	}
}

// handChange is one change topictree check changes lists: a commit that
// changed the frozen body of an archived file, or changed or removed a record
// by hand.
type handChange struct {
	date, commit, author, path string
	kind                       string // archive or record
	change                     string // changed or removed
	added, removed             int
	restored                   bool   // the store holds again what stood before the change
	task                       string // format 3: a task closed without an entry, by its number or id
}

// handChanges reads the store folder's history for such changes, oldest first. A
// repair, a restore, the removal of a test record or of a file that was no
// record and a record's move to where it belongs are not among them; nor is a
// change of an archived file's frontmatter, or its normalization. Which folders are archive folders is read from the settings
// the store folder holds now.
func handChanges() []handChange {
	set := headSettings()
	// The records folder (from paths), and the archive folders (frozen and
	// append).
	args := []string{"log", "--format=%H", "--reverse", "-m", "--no-renames", "--diff-filter=MD", "HEAD", "--"}
	n := len(args)
	if set.Records != "" {
		args = append(args, strings.TrimSuffix(set.Records, "/"))
	}
	for _, r := range set.Paths {
		held := r.Write == "frozen" || r.Write == "append" || (r.Write == "add-only" && r.Kind != "record")
		if held && !r.Closed {
			args = append(args, strings.TrimSuffix(r.Path, "/"))
		}
	}
	if len(args) == n {
		return nil
	}
	list, err := git(args...)
	if err != nil {
		die("cannot read the store folder's history: %v", err)
	}
	head, _ := treeSource("HEAD")
	now := func(p string) ([]byte, bool) {
		if head == nil {
			return nil, false
		}
		b, err := head.bytes(p)
		return b, err == nil
	}
	loc := set.Loc
	if loc == nil {
		loc = time.UTC
	}
	var out []handChange
	seen := map[string]bool{}
	for _, c := range strings.Fields(list) {
		if seen[c] {
			continue // a merge is listed once per parent
		}
		seen[c] = true
		// For a merge: what comes from none of its parents.
		b, err := broughtBy(c)
		if err != nil || len(b.parents) == 0 {
			continue
		}
		info, _ := git("log", "-1", "--format=%ae%x00%at", c)
		author, at, _ := strings.Cut(info, "\x00")
		secs, _ := strconv.ParseInt(at, 10, 64)
		date := time.Unix(secs, 0).In(loc).Format("2006-01-02")
		ch := &change{before: b.before, after: b.after, whole: true}
		renamed := frozenRenames3(b, set) // the archived files the commit renames or moves, its body kept
		for _, e := range b.changes {
			if e.status != "M" && e.status != "T" && e.status != "D" {
				continue
			}
			old, _ := b.before.bytes(e.path)
			cur, _ := b.after.bytes(e.path)
			hc := handChange{date: date, commit: c, author: author, path: e.path}
			switch {
			case set.inRecords(e.path): // the records folder from paths
				hc.kind = "record"
				if e.status == "D" {
					r, ok := ch.wasRecord(e.path)
					if !ok || r.Test || ch.moved(e, b.changes) {
						continue
					}
					hc.change = "removed"
				} else {
					if ch.repairs(e.path) || ch.restores(e.path, b.parents[0]) {
						continue
					}
					hc.change = "changed"
				}
				if hc.change == "removed" {
					hc.removed = len(linesOf(old))
				} else {
					for _, ed := range lineDiff(linesOf(old), linesOf(cur)) {
						switch ed.sign {
						case '+':
							hc.added++
						case '-':
							hc.removed++
						}
					}
				}
				if held, ok := now(e.path); ok {
					hc.restored = normalizeText(held) == normalizeText(old)
				}
			case set.archived(e.path):
				hc.kind = "archive"
				was, is := archiveBody(e.path, old), archiveBody(e.path, cur)
				if e.status == "D" && renamed[e.path] {
					continue // a rename or a move keeps the body: no archived body is gone
				}
				if e.status == "D" {
					hc.change, hc.removed = "removed", len(linesOf([]byte(was)))
				} else {
					if was == is {
						continue
					}
					hc.change = "changed"
					for _, ed := range lineDiff(linesOf([]byte(was)), linesOf([]byte(is))) {
						switch ed.sign {
						case '+':
							hc.added++
						case '-':
							hc.removed++
						}
					}
				}
				if held, ok := now(e.path); ok {
					hc.restored = archiveBody(e.path, held) == was
				}
			case !set.inRecords(e.path) && addOnly3(set, e.path):
				hc.kind = "add-only" // a file of an add-only folder changed or removed by hand
				if e.status == "D" {
					hc.change, hc.removed = "removed", len(linesOf(old))
				} else {
					hc.change = "changed"
					for _, ed := range lineDiff(linesOf(old), linesOf(cur)) {
						switch ed.sign {
						case '+':
							hc.added++
						case '-':
							hc.removed++
						}
					}
				}
				if held, ok := now(e.path); ok {
					hc.restored = normalizeText(held) == normalizeText(old)
				}
			case set.appended(e.path): // earlier text of an append folder's file
				hc.kind = "append"
				was, is := archiveBody(e.path, old), archiveBody(e.path, cur)
				if e.status == "D" {
					hc.change, hc.removed = "removed", len(linesOf([]byte(was)))
				} else {
					if appendsOnly(e.path, old, cur) {
						continue
					}
					hc.change = "changed"
					for _, ed := range lineDiff(linesOf([]byte(was)), linesOf([]byte(is))) {
						switch ed.sign {
						case '+':
							hc.added++
						case '-':
							hc.removed++
						}
					}
				}
				if held, ok := now(e.path); ok {
					hc.restored = archiveBody(e.path, held) == was
				}
			default:
				continue
			}
			out = append(out, hc)
		}
	}
	return out
}

// changesList is topictree check changes [--date <when>] [--json]: read-only,
// it keeps nothing and prints the same on every store folder that holds the same
// history.
func changesList(args []string) {
	const usage = "usage: topictree check changes [--date <when>] [--json]"
	asJSON, when := false, ""
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--json":
			asJSON = true
		case "--date":
			if i+1 >= len(args) || when != "" {
				die("%s", usage)
			}
			i++
			when = args[i]
		default:
			die("%s", usage)
		}
	}
	from, to := "", ""
	if when != "" {
		var ok bool
		if from, to, ok = dateRange(when); !ok {
			die("check changes: --date '%s' is not a day (2026-11-14), a range of days (2026-11-01..2026-11-15), a month (2026-11), a quarter (2026-Q4) or a year (2026)", when)
		}
	}
	st.setup()
	if asJSON {
		// what the refresh says never breaks the document
		defer std.sayInto(std.err)()
	}
	st.refreshIfStale()
	var list []handChange
	set := headSettings()
	all := append(handChanges(), taskCloses(set)...)
	sort.SliceStable(all, func(i, j int) bool { return all[i].date < all[j].date })
	for _, hc := range all {
		if when == "" || (hc.date >= from && hc.date <= to) {
			list = append(list, hc)
		}
	}
	if asJSON {
		var items []string
		for _, hc := range list {
			items = append(items, fmt.Sprintf(`{"date":%s,"commit":%s,"author":%s,"path":%s,"kind":%s,"change":%s,"added":%d,"removed":%d,"restored":%v}`,
				jsonString(hc.date), jsonString(hc.commit), jsonString(hc.author), jsonString(hc.path), jsonString(hc.kind), jsonString(hc.change), hc.added, hc.removed, hc.restored))
		}
		fmt.Fprintln(std.out, `{"changes":[`+strings.Join(items, ",")+`]}`)
		return
	}
	std.say = std.out
	if len(list) == 0 {
		if when != "" {
			say("No change of an archived body, of a record by hand or of a task closed without an entry in that time.")
		} else {
			say("No change of an archived body, of a record by hand or of a task closed without an entry.")
		}
		return
	}
	tasks := false
	for _, hc := range list {
		what := "a record " + hc.change + " by hand"
		switch hc.kind {
		case "archive":
			what = "a frozen body " + hc.change
		case "append":
			what = "earlier text of a file in an append folder " + hc.change
		case "add-only":
			what = "a file of an add-only folder " + hc.change
		case "task":
			what = "task " + hc.task + " closed without an entry (" + hc.change + ")"
			tasks = true
		}
		l := fmt.Sprintf("%s commit %s by %s: %s: %s (+%d -%d lines)", hc.date, short(hc.commit, 7), hc.author, hc.path, what, hc.added, hc.removed)
		if hc.kind == "task" {
			l = fmt.Sprintf("%s commit %s by %s: %s: %s", hc.date, short(hc.commit, 7), hc.author, hc.path, what)
		}
		if hc.restored {
			l += "; put back since"
		}
		say("%s", l)
	}
	records, bodies, addOnly := false, false, false
	for _, hc := range list {
		records = records || hc.kind == "record"
		bodies = bodies || hc.kind == "archive" || hc.kind == "append"
		addOnly = addOnly || hc.kind == "add-only"
	}
	say("%s.", countOf(len(list), "change"))
	// One line per kind present, none for a kind that is absent.
	if records {
		say("fix record: topictree repair <path>, the earlier content on stdin, puts an unintended change back.")
	}
	if bodies {
		say("fix body: check the earlier text in with topictree checkin <path>, which the user confirms, or in a worktree (topictree worktree add <name>) for a pull request the user merges; the user's own edit also puts it back.")
	}
	if addOnly {
		say("fix add-only: only the user's own edit puts the file back; an assistant tells the user rather than editing it.")
	}
	if tasks {
		say("fix task: topictree update <task> --set state=<the state it has>, a text that names where the close came from on stdin, gives the task its closing entry.")
	}
}

// cmdScan is topictree scan [--json]: each place where a text on stdin meets
// the refusal patterns, with its line (from 1), its start and end within the
// line (characters from 0, the end not included), the pattern's label and its
// kind, never the matched text. The store's refuse settings apply;
// outside a copy, the defaults. It writes nothing. Exit 0 with no hit, 1 with
// a hit or when it cannot run.
func cmdScan(args []string) {
	asJSON := false
	switch {
	case len(args) == 1 && args[0] == "--json":
		asJSON = true
	case len(args) != 0:
		die("usage: topictree scan [--json], with the text on stdin")
	}
	if stdinNow() != stdinReads {
		die("pass the text on stdin: topictree scan <<'EOF' (text) EOF")
	}
	b, err := io.ReadAll(os.Stdin)
	if err != nil {
		die("cannot read the text: %v", err)
	}
	// The store's refuse settings, where this runs for a store folder; else the defaults.
	set := defaultSettings()
	if c, _ := storeDirValue(); c != "" && filepath.IsAbs(c) {
		if fi, err := os.Stat(filepath.Join(c, ".git")); err == nil && fi.IsDir() && os.Chdir(c) == nil {
			if _, err := exec.LookPath("git"); err == nil {
				set = headSettings()
			}
		}
	}
	hits := scanText(string(b), passes(set))
	if asJSON {
		var items []string
		for _, h := range hits {
			items = append(items, fmt.Sprintf(`{"line":%d,"start":%d,"end":%d,"label":%s,"kind":%s}`, h.line, h.start, h.end, jsonString(h.label), jsonString(kindOfLabel(h.label))))
		}
		fmt.Fprintln(std.out, `{"hits":[`+strings.Join(items, ",")+`]}`)
	} else if len(hits) == 0 {
		say("No hit.")
	} else {
		for _, h := range hits {
			say("%d:%d-%d: %s (%s)", h.line, h.start, h.end, h.label, kindOfLabel(h.label))
		}
		say("%s. Nothing of the text is shown or kept.", countOf(len(hits), "hit"))
	}
	if len(hits) > 0 {
		panic(exitErr{code: 1, msg: ""})
	}
}

// kindOfLabel says whether a pattern's label names personal data, a secret,
// or a pattern of the store's own.
func kindOfLabel(label string) string {
	if contains(personalKinds, label) {
		return "personal data"
	}
	for _, p := range storePatterns {
		if p.label == label {
			return "the store's own" // refuse.add
		}
	}
	return "secret"
}
