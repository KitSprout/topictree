package main

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"topictree/internal/atomicfile"
	"topictree/internal/gitrun"
)

// Writes that change files and make no record: a new value of a list file
// (topic add --closed, value add) and a repair in place
// (repair). Each builds its change on the store as HEAD
// holds it, has it checked as any write is, meets the routes at the gate,
// where it is kept as a proposal, and once confirmed is committed on HEAD
// with the working tree brought to it after.

// fileJob is one such write.
type fileJob struct {
	op   string // the commit's Op: line
	must string // why it needs the user's confirmation whatever its paths' routes; "" when the routes decide
	// build runs under the lock, on the store as HEAD holds it. It refuses by
	// dying, and may set must.
	build func(sto *Store, base source, j *fileJob) *fileChangeSet
	// ids are the ids (or task numbers) of the pages the write changes, when
	// build asks the store of nothing else than through its lookups: the
	// store is then read over those pages and the files they concern, and the
	// change is checked by the scoped check (scoped.go).
	ids []string
	// paths are files read with the pages ids names, by their paths.
	paths []string
	// lists: build reads the settings and the list files alone, and the store
	// is read over those files.
	lists bool
	// listAdd is the list file of a field or of the owners that the write
	// only adds a value to, a file that stands and is read: the file's own
	// problems are its only ones that can change (scoped.go).
	listAdd string
	// treeAdd: the write only adds a closed value to the tree's list file
	// (scoped.go); with ids empty, build asks the store of nothing but its
	// settings, lists and tree.
	treeAdd bool
}

// fileChangeSet is what a fileJob builds: the files it changes, its commit's
// title, the record and the topics its commit names, and the line it ends on.
type fileChangeSet struct {
	ops    []fileOp
	title  string
	body   string // the text the commit's message carries under its title
	record string
	topics []string
	done   string
	show   bool     // a generated write prints what it adds
	notes  []string // lines printed before the change
}

// fileMessage is the message of a commit that writes no record of its own.
func fileMessage(title, op, record string, topics []string, s *Settings) string {
	var records []string
	if record != "" {
		records = []string{record}
	}
	return fileMessageBody(title, "", op, records, topics, s)
}

// fileMessageBody is fileMessage with a text under the title and any number
// of records. A line of the text that fails the checks every machine runs on
// messages is left out, and one that reads as a line of the message's own is
// indented, as in a record's commit.
func fileMessageBody(title, body, op string, records, topics []string, s *Settings) string {
	if t := cutTitle(title); safeLine(t, s) {
		title = t
	} else {
		title = op
	}
	var b strings.Builder
	b.WriteString(title + "\n\n")
	if body = strings.TrimSpace(body); body != "" {
		lines := strings.Split(body, "\n")
		for i, l := range lines {
			if !safeLine(l, s) {
				lines[i] = "(a line left out here: it fails the pattern check)"
			} else if reOwnLine.MatchString(l) {
				lines[i] = "  " + l
			}
		}
		b.WriteString(strings.Join(lines, "\n") + "\n\n")
	}
	if noTrailers(s) {
		return strings.TrimRight(b.String(), "\n") + "\n"
	}
	for _, record := range records {
		b.WriteString("Record: " + record + "\n")
	}
	b.WriteString("Op: " + op + "\n")
	for _, t := range topics {
		b.WriteString("Topic: " + t + "\n")
	}
	if s := writerSession(); s != "" {
		b.WriteString("Session: " + s + "\n")
	}
	if j := jobName(); j != "" {
		b.WriteString("Job: " + j + "\n")
	}
	b.WriteString(trailer + "\n")
	return b.String()
}

// storeBlob puts a file's content into git's store and gives its name there.
func storeBlob(content []byte) string {
	sha, errOut, err := gitCmd(0, content, "hash-object", "-w", "--stdin")
	if err != nil {
		die("cannot store the new content: %s. Nothing written.", gitrun.FirstLine(errOut, err))
	}
	return strings.TrimSpace(sha)
}

// writeFiles runs a fileJob: lock and combine, build, check, the gate, the
// commit on HEAD, the working tree, the push.
func (s *State) writeFiles(j *fileJob) {
	s.needHost()
	jobName()
	s.prepareWrite()
	h0, _ := git("rev-parse", "-q", "--verify", "HEAD")
	base := headSource()
	var side *scopeSide
	if j.ids != nil && indexStands(base) {
		side = sideAt(base)
	}
	var sto *Store
	if j.lists {
		sto = listsStore(base)
	} else if side != nil {
		sto = side.store(append(side.named(j.ids), j.paths...))
		readAs[base] = sto
		defer delete(readAs, base)
	} else {
		sto = loadStore(base)
	}
	phase = "prepare"
	sto.mustWrite()
	phase = "build"
	set := j.build(sto, base, j)
	// Each changed file passes the rules and has no disallowed topic links.
	// The change also leaves the store with no new problems.
	over := &overSource{base: base, put: map[string][]byte{}, gone: map[string]bool{}}
	blobs := map[string][]byte{} // path -> content; nil for a file that goes
	for _, o := range set.ops {
		switch o.op {
		case "delete":
			over.gone[o.path], blobs[o.path] = true, nil
		case "rename", "move":
			over.gone[o.path], blobs[o.path] = true, nil
			over.put[o.to], blobs[o.to] = o.new, o.new
		default:
			over.put[o.path], blobs[o.path] = o.new, o.new
		}
	}
	var paths []string
	for p := range blobs {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	// The scoped check, where the store was read over the pages the write
	// names; else the whole store before and after.
	var bad []Problem
	scoped := false
	var afterSet *Settings
	switch {
	case j.lists && j.listAdd != "" && len(paths) == 1 && paths[0] == j.listAdd:
		afterSet = settingsAt(over)
		bad, scoped = listAddIntroduced(base, over, j.listAdd), true
	case j.treeAdd && side != nil && len(paths) == 1:
		afterSet = settingsAt(over)
		bad, scoped = treeAddIntroduced(side, over, paths[0])
	case side != nil:
		if a := sideAt(over); a != nil {
			afterSet = a.s
			before, after, ok := scopedChangeProblems(side, a, paths)
			if ok {
				bad, scoped = writeProblems(before, after, paths, false), true
			}
		}
	}
	if !scoped {
		after := loadStore(over)
		afterSet = after.Settings
		bad = writeProblems(loadStore(base).Problems, after.Problems, paths, false)
	}
	for _, p := range paths {
		if blobs[p] == nil {
			continue
		}
		if err := ruleBreak(p, string(blobs[p]), afterSet); err != nil {
			die("%v. Nothing written.", err)
		}
	}
	if len(bad) > 0 {
		refuseWriteProblem(func() *Store { return loadStore(over) }, paths, bad[0], false)
	}
	// Format 3: a file of an add-only folder takes no write of TopicTree's
	// own, so it is refused before anything is proposed; a record is
	// repaired in place.
	for _, o := range set.ops {
		if folder, ao := addOnlyOf(o.path, sto.Settings); ao && o.op != "add" && !sto.Settings.inRecords(o.path) {
			noAddOnly3(sto.Settings, o.path, folder)
		}
	}
	// TopicTree's writes never go inside a protected section: the command
	// checks that itself, whether or not the store folder's hooks hold TopicTree's line.
	prt := &routing{sides: []*Settings{sto.Settings}, own: func(string) bool { return true }}
	swapped := prt.protectedReplaced(set.ops)
	for _, o := range set.ops {
		heading := prt.protectedChange(o)
		if heading == "" {
			heading = swapped[o.path]
		}
		if heading != "" {
			die("%s: the write would go into the protected section '%s', where TopicTree writes nothing: only the user changes a protected section. Nothing written.", o.path, heading)
		}
	}
	// A generated write whose target differs from HEAD, in the working tree or
	// in the index, is refused.
	passing(func() {
		for _, p := range paths {
			if err := plainFile(p); err != nil {
				die("%v. Nothing written.", err)
			}
			if out, _ := git("status", "--porcelain", "--untracked-files=all", "--", p); strings.TrimSpace(out) != "" {
				if why := s.waitsAdvice(p); why != "" {
					die("%s. Nothing written.", why)
				}
				if sto.Settings.listPath(p) || sto.Settings.inRecords(p) {
					die("%s holds a change that is not committed, and topictree does not write over it. Nothing written.", p)
				}
				die("%s holds a change that is not committed, and topictree does not write over it: check it in first (%s %s), then run the command again. Nothing written.", p, "topictree checkin", shellWords([]string{p}))
			}
		}
	})
	for _, w := range linkCheck(base, set.ops, sto.Settings) {
		set.notes = append(set.notes, "warning: "+w)
	}
	gateNotes = set.notes
	s.gate(sto, set.ops, j.must)
	// A file git holds that is not normalized is normalized in a commit of its
	// own, before the change of its content.
	for _, o := range set.ops {
		if o.op != "change" || o.old == nil || !textFile(o.old) {
			continue
		}
		if clean := normalizeText(o.old); clean != string(o.old) {
			if err := commitOnHead(sto.Settings, fileMessage("normalize "+o.path, "normalize", "", nil, sto.Settings), map[string]string{o.path: storeBlob([]byte(clean))}); err != nil {
				die("the commit that normalizes %s was refused: %v. Nothing written.", o.path, err)
			}
			if err := os.WriteFile(filepath.FromSlash(o.path), []byte(clean), 0o644); err != nil {
				die("committed, but cannot write %s: %v. Tell the user.", o.path, err)
			}
		}
	}
	shas := map[string]string{}
	var mark strings.Builder
	var commits []string // what the commit holds of each path, "-" for a file that goes
	for _, p := range paths {
		if blobs[p] != nil {
			shas[p] = storeBlob(blobs[p])
		} else {
			shas[p] = ""
		}
		commits = append(commits, cmp.Or(shas[p], "-"))
		stood := "-"
		if out, err := git("rev-parse", "-q", "--verify", "HEAD:"+p); err == nil && out != "" {
			stood = out
		}
		mark.WriteString(p + "\t" + stood + "\n")
	}
	// The mark lets a later call bring the working tree to the commit when
	// this one is killed between the two. Its first line names the proposal
	// this write commits, "" for none, and by what a later call tells the
	// write's own commit: the commit it goes on and what it holds.
	from, _ := git("rev-parse", "HEAD")
	first := "confirmed\t" + s.confirmed
	if s.confirmed != "" {
		first += "\t" + from + "\t" + strings.Join(commits, ",")
	}
	if err := atomicfile.Write(s.tt("files"), []byte(first+"\n"+mark.String()), 0o644); err != nil {
		die("cannot write in the store folder's git folder: %v. Nothing written.", err)
	}
	var records []string
	if set.record != "" {
		records = []string{set.record}
	}
	dieAt("before-commit")
	checkedFrom = h0 // a normalization commit above moved HEAD: then the hook compares
	err := commitOnHead(sto.Settings, fileMessageBody(set.title, set.body, j.op, records, set.topics, sto.Settings), shas)
	checkedFrom = ""
	if err != nil {
		_ = os.Remove(s.tt("files"))
		die("the commit was refused: %v. Nothing written.", err)
	}
	dieAt("after-commit")
	if allocated.id != "" && allocated.commit == "" {
		allocated.commit, _ = git("rev-parse", "HEAD") // the commit that added this call's new page
		allocated.base, _ = git("rev-parse", "HEAD^")
	}
	s.placeFiles()
	s.settled()
	said(set.notes)
	if set.show {
		say("%s", (&built{ops: set.ops}).diff())
	}
	said(s.asideRedone(paths))
	s.finish(set.done)
}

// placeFiles brings the working tree to HEAD for the files a fileJob named in
// its mark, then removes the mark: after the commit, and by a later call when
// the one that made the commit was killed before it could. A file that cannot
// be written goes to a mark of its own, "unplaced", which no later write's
// mark replaces and every later write tries again.
func (s *State) placeFiles() {
	var left []string
	if b, err := os.ReadFile(s.tt("files")); err == nil {
		left = append(left, s.placeMark(string(b))...)
	}
	if b, err := os.ReadFile(s.tt("unplaced")); err == nil {
		left = append(left, s.placeMark(string(b))...)
	}
	if len(left) > 0 {
		if err := atomicfile.Write(s.tt("unplaced"), []byte(strings.Join(left, "\n")+"\n"), 0o644); err != nil {
			say("warning: cannot write in the store folder's git folder (%v): the files above are not tried again by itself. Tell the user.", err)
		}
	} else {
		_ = os.Remove(s.tt("unplaced"))
	}
	_ = os.Remove(s.tt("files"))
}

// markUnplaced moves a write's mark, its files committed, into the unplaced
// mark that later writes work through (placeFiles).
func (s *State) markUnplaced() {
	b, err := os.ReadFile(s.tt("files"))
	if err != nil {
		return
	}
	var lines []string
	if old, err := os.ReadFile(s.tt("unplaced")); err == nil {
		lines = strings.Split(strings.TrimRight(string(old), "\n"), "\n")
	}
	for i, l := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
		if (i == 0 && strings.HasPrefix(l, "confirmed\t")) || l == "" {
			continue
		}
		lines = append(lines, l)
	}
	if err := atomicfile.Write(s.tt("unplaced"), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err == nil {
		_ = os.Remove(s.tt("files"))
	}
}

// markLine is one file of a write's mark: what HEAD held of it before the write
// ("-" for no file). A check-in's line also says what the command was given and
// what its commit holds (the last not in a mark of topictree 0.14 or earlier).
type markLine struct{ path, stood, given, commits string }

// confirmedMade says whether the confirmed write of a mark was committed: a
// commit since the one it was to go on holds every file of it as the write has
// it. Another commit of the same files, by hand or from the remote, is not it.
// told is false for a mark that does not say what the write has: one of topictree
// 0.15.3 or earlier, or a check-in's, whose lines say it.
func confirmedMade(text string) (made, told bool) {
	first, _, _ := strings.Cut(text, "\n")
	f := strings.Split(first, "\t")
	if len(f) < 4 || f[0] != "confirmed" {
		return false, false
	}
	_, lines := parseMark(text)
	commits := strings.Split(f[3], ",")
	if len(commits) != len(lines) {
		return false, false
	}
	list, err := git("rev-list", f[2]+"..HEAD")
	if err != nil {
		return false, true // not known: the proposal stays
	}
	for _, c := range strings.Fields(list) {
		all := true
		for i, m := range lines {
			holds, err := git("rev-parse", "-q", "--verify", c+":"+m.path)
			if err != nil || holds == "" {
				holds = "-"
			}
			if all = holds == commits[i]; !all {
				break
			}
		}
		if all {
			return true, true
		}
	}
	return false, true
}

// parseMark reads a mark: the proposal its write commits, and its files.
func parseMark(text string) (confirmed string, lines []markLine) {
	for i, l := range strings.Split(text, "\n") {
		p, rest, _ := strings.Cut(l, "\t")
		if i == 0 && p == "confirmed" {
			confirmed, _, _ = strings.Cut(rest, "\t")
			continue
		}
		if p == "" {
			continue
		}
		m := markLine{path: p}
		m.stood, rest, _ = strings.Cut(rest, "\t")
		m.given, m.commits, _ = strings.Cut(rest, "\t")
		lines = append(lines, m)
	}
	return confirmed, lines
}

// heldAt says whether HEAD, which holds now of the file ("-" for no file),
// holds a change of its content that the write made; a change of its execute
// permission alone is not counted. A check-in's line of topictree 0.14 or
// earlier does not say what its commit holds, so it cannot tell.
func (m markLine) heldAt(now string) bool {
	if m.commits == "" && m.given != "" {
		return false
	}
	return now != m.stood && (m.commits == "" || now == m.commits)
}

// waitingFiles gives the files of a store folder's marks that HEAD holds the
// write of: what the working tree holds of them is from before that write, so
// a commit of it would take the write out again.
func waitingFiles(gitDir string) map[string]bool {
	var waiting map[string]bool
	for _, name := range []string{"files", "unplaced"} {
		b, err := os.ReadFile(filepath.Join(gitDir, "topictree", name))
		if err != nil {
			continue
		}
		_, lines := parseMark(string(b))
		for _, m := range lines {
			if m.heldAt(headName(m.path)) {
				if waiting == nil {
					waiting = map[string]bool{}
				}
				waiting[m.path] = true
			}
		}
	}
	return waiting
}

// takesOutWaiting names what a commit would take out of a write that waits for
// its file: "" for a commit that changes no such file.
func takesOutWaiting(changes []nameStatus, gitDir string) string {
	waiting := waitingFiles(gitDir)
	for _, e := range changes {
		if waiting[e.path] {
			way := "Run topictree sync first: it puts the file in place, or says what stands in the way"
			if cur, _ := git("symbolic-ref", "-q", "HEAD"); cur == "" {
				way = "In a rebase, go on with git rebase --continue once the file holds both changes; else go back to the branch, then run topictree sync, which puts the file in place"
			}
			return e.path + ": topictree committed a change of this file that the store folder may not hold yet, and this commit could take that change out again. " + way + ". To commit other files meanwhile, leave this one out: git reset -q -- " + shellWords([]string{":(top,literal)" + e.path}) + ", then git commit without -a"
		}
	}
	return ""
}

// indexFollows brings git's index to HEAD for the files of a write that was
// killed after its commit and before the index took it: the index then still
// holds what stood before, and a later commit of what is staged would take the
// write out again. It says why it could not.
func (s *State) indexFollows() error {
	b, err := os.ReadFile(s.tt("files"))
	if err != nil {
		return nil
	}
	_, lines := parseMark(string(b))
	for _, m := range lines {
		now := headName(m.path)
		if !m.heldAt(now) {
			continue
		}
		out, _, err := gitCmdEnv(0, nil, []string{literal3}, "ls-files", "--stage", "--", m.path)
		if err != nil {
			return err
		}
		staged := "-"
		if f := strings.Fields(out); len(f) > 2 {
			if f[2] != "0" {
				continue // a merge's conflict, which the user is to resolve
			}
			staged = f[1]
		}
		if staged != m.stood {
			continue // what the user staged since stays
		}
		if lock := filepath.Join(s.gitDir, "index.lock"); exists(lock) {
			return lockedText(lock)
		}
		if _, errOut, err := gitCmdEnv(0, nil, []string{literal3}, "reset", "-q", "HEAD", "--", m.path); err != nil {
			return errors.New(gitrun.FirstLine(errOut, err))
		}
	}
	return nil
}

// waitsAdvice is what to do about a file that differs from HEAD because a
// committed write of it still waits; "" for any other file. Checking it in, as
// such a file is else to be, would take the write out again.
func (s *State) waitsAdvice(p string) string {
	if !waitingFiles(s.gitDir)[p] {
		return ""
	}
	return p + " does not hold yet what topictree last committed of it (the warning above says why); once it can be written, run the command again"
}

// placeMark places the files one mark names and gives the lines of those it
// could not write. A check-in's mark can also stand without its commit, when
// the call was killed between the two: the user's change is then nowhere but in
// the file, which stays as it is.
func (s *State) placeMark(text string) (left []string) {
	committed := false
	confirmed, lines := parseMark(text)
	for _, m := range lines {
		p, stood, given, commits := m.path, m.stood, m.given, m.commits
		if err := plainFile(p); err != nil {
			if m.heldAt(headName(p)) {
				say("warning: topictree committed a change of %s that the store folder does not hold: %v. It is left as it is; a commit of it as it stands takes that change out again. Tell the user.", p, err)
			}
			continue
		}
		f := filepath.FromSlash(p)
		// Only a file that still holds what it held before the write, or what
		// the commit holds, is touched: a change made by hand since stays.
		has := "-"
		if _, err := os.Lstat(f); err == nil {
			has, _ = git("hash-object", "--", p)
		}
		now, _ := git("rev-parse", "-q", "--verify", "HEAD:"+p)
		if now == "" {
			now = "-"
		}
		if commits != "" && now != commits || commits == "" && given != "" && has == given && now == stood {
			continue // HEAD does not hold this check-in: it was never committed
		}
		committed = committed || now != stood
		if has != stood && has != now && (given == "" || has != given) {
			if m.heldAt(now) {
				say("warning: %s was changed by hand and topictree committed a change of it before that change was in the file. It is left as it is. See whether it holds that change (git -C %s diff HEAD -- %s shows what differs): a commit or check-in of a version without it takes the change out again. Tell the user.", p, shellWords([]string{s.copy}), shellWords([]string{p}))
			} else {
				say("warning: %s was changed by hand while topictree was writing it; it is left as it is, and git -C %s status shows the difference. Tell the user.", p, shellWords([]string{s.copy}))
			}
			continue
		}
		if now == "-" { // HEAD holds no such file: it goes
			_ = os.Remove(f)
			continue
		}
		out, _, err := gitCmd(0, nil, "cat-file", "-p", "HEAD:"+p)
		if err != nil {
			continue // not read: the file stays as it is
		}
		if sameFile(p, []byte(out)) {
			continue // written already; its permissions are the user's
		}
		if err := putFile(p, []byte(out)); err != nil {
			var pe *fs.PathError
			if errors.As(err, &pe) {
				err = pe.Err
			}
			say("warning: %s could not be written in the store folder (%v): the commit holds its version, the store folder does not yet; the next write tries again. Tell the user.", p, err)
			left = append(left, p+"\t"+stood+"\t"+given+"\t"+commits)
		}
	}
	if committed && confirmed != "" {
		if made, told := confirmedMade(text); told && !made {
			say("note: the confirmed change %s was interrupted, and no commit since holds its files as they were confirmed, though one changed them; the proposal is kept. Tell the user: topictree status %s shows whether it still can be made; topictree discard %s drops it, where the change is in.", confirmed, confirmed, confirmed)
		} else {
			s.dropProposal(confirmed) // the confirmed write was committed: its proposal goes
		}
	}
	return left
}

// ---- list files

// listFields names the store's field lists: its list fields, and owner.
func listFields(sto *Store) []string {
	out := []string{"owner"}
	for _, f := range sto.Settings.Fields {
		if f.Type == "list" && !contains(out, f.Name) {
			out = append(out, f.Name)
		}
	}
	sort.Strings(out)
	return out
}

const valueNameForm = "lowercase letters and digits, with hyphens only between them, at most 60 characters"

// definitionOK refuses a definition a list file would read as something else:
// its line's ending holds the value's own marks.
func definitionOK(def string) {
	end := strings.TrimSpace(def)
	marked := strings.HasSuffix(end, "(retired)")
	if j := strings.LastIndex(end, "(was:"); j >= 0 && strings.HasSuffix(end, ")") && !strings.ContainsAny(end[j+1:len(end)-1], "()") {
		marked = true
	}
	if marked {
		die("the definition may not end with (retired) or with a (was: …) group: a list file reads those as the value's own marks. Nothing written.")
	}
}

// indentOf is the white space a line starts with.
func indentOf(l string) string { return l[:len(l)-len(strings.TrimLeft(l, " \t"))] }

// withValue gives a list file's content with a new value line: after its
// parent's last child, or for a value without a parent after the file's last
// value, indented as the file is. The file's other text stays as it is,
// apart from the normalization every written file gets.
func withValue(lf *ListFile, base source, parent *ListValue, name, def string) fileOp {
	line := "- " + name + ": " + def
	if lf.Missing {
		return fileOp{path: lf.Path, op: "add", new: []byte(line + "\n")}
	}
	old, err := base.bytes(lf.Path)
	if err != nil {
		die("cannot read %s: %v. Nothing written.", lf.Path, err)
	}
	text := normalizeText(old)
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if text == "" {
		lines = nil
	}
	at := func(v *ListValue) string {
		if v.Line >= 1 && v.Line <= len(lines) {
			return lines[v.Line-1]
		}
		return ""
	}
	after := len(lines) // the line the new one follows, from 1; 0 for the top of an empty file
	indent := ""
	switch {
	case parent != nil:
		last := parent
		for len(last.Children) > 0 {
			last = last.Children[len(last.Children)-1]
		}
		after = last.Line
		if len(parent.Children) > 0 {
			indent = indentOf(at(parent.Children[0]))
		} else {
			unit := "  "
			for _, v := range lf.Values {
				if v.Parent != nil {
					if in, up := indentOf(at(v)), indentOf(at(v.Parent)); strings.HasPrefix(in, up) && len(in) > len(up) {
						unit = in[len(up):]
						break
					}
				}
			}
			indent = indentOf(at(parent)) + unit
		}
	case len(lf.Values) > 0:
		last := lf.Values[0]
		for _, v := range lf.Values {
			if v.Line > last.Line {
				last = v
			}
		}
		after = last.Line
		indent = indentOf(at(lf.Top[0]))
	}
	out := append(append(append([]string{}, lines[:after]...), indent+line), lines[after:]...)
	return fileOp{path: lf.Path, op: "change", old: old, new: []byte(strings.Join(out, "\n") + "\n")}
}

// readable refuses a list file that is not read.
func readable(lf *ListFile) {
	if lf.NotRead != "" {
		die("%s is not read (%s), so nothing is added to it. Nothing written.", lf.Path, lf.NotRead)
	}
}

// closedAdd is topictree value add <the tree's list file> <value> [--under
// <closed value>]: a new closed value of the tree, a line of the tree's list
// file.
func closedAdd(name, under string) {
	under = strings.TrimSpace(under)
	if !slugOK(name) {
		die("'%s' is not a value's name: %s. Nothing written.", name, valueNameForm)
	}
	st.setup()
	def := readNFC("definition (one line)")
	oneLine(def, "definition")
	definitionOK(def)
	st.writeFiles(&fileJob{op: "topic add", ids: []string{}, treeAdd: true, build: func(sto *Store, base source, _ *fileJob) *fileChangeSet {
		treeStill(sto.Settings) // value add of the tree's list file named by its path
		c, lf, levels := sto.Cat, sto.Lists.Tree, sto.Settings.Levels
		readable(lf)
		if n := c.indexed().topicTree().resolve(name); n != nil {
			switch {
			case n.Closed && n.Name == name:
				die("'%s' is a value of the tree's list, %s, already. Nothing written.", name, lf.Path)
			case n.Name == name:
				die("'%s' is an open topic already; a name the tree has or had is not added again. Nothing written.", name)
			}
			die("'%s' is an earlier name of %s, and a name stays with the one that had it; choose another name. Nothing written.", name, n.Name)
		}
		var parent *ListValue
		if under != "" {
			if len(levels) == 1 {
				die("this store's tree has one closed level (%s), so a closed value takes no --under; topictree topic add <slug> --under %s makes an open topic under it. Nothing written.", levels[0], under)
			}
			pn := c.indexed().topicTree().resolve(under)
			switch {
			case pn == nil:
				die("--under: '%s' is not in the store's tree (topictree topic list prints it).%s Nothing written.", under, likelyAfter(c, under, func(n *TreeNode) bool { return n.Closed && n.Depth < len(levels) }))
			case !pn.Closed:
				die("--under: '%s' is an open topic, and a closed value hangs under a value of the tree; topictree topic add <slug> --under %s makes an open topic under it. Nothing written.", pn.Name, pn.Name)
			case pn.Retired:
				die("--under: '%s' is retired in %s: it takes no new values. Nothing written.", pn.Name, lf.Path)
			case pn.Depth >= len(levels):
				die("--under: '%s' is a value of the tree's last closed level (%s); a closed value hangs under a value of a level above it; topictree topic add <slug> --under %s makes an open topic under it. Nothing written.", pn.Name, levels[len(levels)-1], pn.Name)
			}
			parent = lf.Lookup(pn.Name)
		}
		return &fileChangeSet{
			ops:    []fileOp{withValue(lf, base, parent, name, def)},
			title:  "topic add " + name + " (closed value): " + summary(def),
			topics: []string{name},
			done:   fmt.Sprintf("Added closed value %s to %s", name, lf.Path),
		}
	}})
}

// byWorktree ends a refusal of a list change no command makes: an edit
// checked in is a route too.
const byWorktree = "by an edit of %s checked in with topictree checkin <file>, which the user confirms (several changes: one edit, one check-in), or in a worktree (topictree worktree add <name>), which the user's merge of the pull request confirms, or by the user's own edit. Nothing written."

// cmdValue is topictree value add <list file> <value>: a new value of a list
// file, a field's or the tree's. The other forms are not
// built.
func cmdValue(args []string) {
	const usage = "topictree value add <list file> <value> [--under <closed value>] <<'EOF' (one-line definition) EOF"
	if len(args) == 0 {
		die("usage: %s. Nothing written.", usage)
	}
	switch args[0] {
	case "add":
	case "update", "rename", "merge", "retire":
		die("topictree value %s is not built: topictree value add <list file> <value> is the one value command. A value is renamed, merged or retired, or its definition changed, "+byWorktree, args[0], "its list file")
	default:
		die("usage: %s. Nothing written.", usage)
	}
	// The tree's list file takes --under <closed value>;
	// nothing else takes one.
	under := ""
	if len(args) == 5 && args[3] == "--under" {
		st.setup()
		if _, _, tree := valueTarget3(args[1]); tree {
			under, args = args[4], args[:3]
		}
	}
	for _, a := range args[1:] {
		if strings.HasPrefix(a, "-") && a != "-" {
			die("topictree value add takes no options (got %s): its field or list file, its value, and the definition on stdin; --under <closed value> for the tree's list file. Nothing written.", a)
		}
	}
	if len(args) != 3 {
		die("usage: %s. Nothing written.", usage)
	}
	field, name := args[1], args[2]
	st.setup()
	f, byFile, tree := valueTarget3(field)
	if tree {
		closedAdd(name, under) // the tree's list file
		return
	}
	field = f
	def := readNFC("definition (one line)")
	oneLine(def, "definition")
	definitionOK(def)
	st.writeFiles(&fileJob{op: "value add", lists: true, build: func(sto *Store, base source, j *fileJob) *fileChangeSet {
		s := sto.Settings
		listsStill(s)
		fields := listFields(sto)
		if byFile != "" { // a list file named: the field that reads it now
			if strings.Contains(byFile, "/") {
				if !strings.HasPrefix(byFile, s.Lists) || strings.Contains(strings.TrimPrefix(byFile, s.Lists), "/") {
					die("%s is no file of this store's lists folder, %s. Nothing written.", byFile, s.Lists)
				}
				byFile = strings.TrimPrefix(byFile, s.Lists)
			}
			if field = fieldReading(s, byFile); field == "" {
				die("no list field of this store reads %s%s; its field lists are %s. Nothing written.", s.Lists, byFile, andWords(fields))
			}
		}
		switch {
		case len(s.Levels) > 0 && field == s.Levels[0] && !contains(fields, field):
			die("'%s' is the tree's first closed level, not a field list: topictree value add %s %s adds a value to the tree. Nothing written.", field, s.Levels[0], name)
		case contains(s.Levels, field) && !contains(fields, field):
			die("'%s' is a level of the tree, not a field list: topictree value add %s %s --under <value> adds a value to the tree. Nothing written.", field, s.Levels[0], name)
		case !contains(fields, field):
			die("'%s' is not a field list of this store; its field lists are %s. Nothing written.", field, andWords(fields))
		case !slugOK(name):
			die("'%s' is not a value's name: %s. Nothing written.", name, valueNameForm)
		}
		lf := sto.Lists.Fields[field]
		if field == "owner" {
			lf = sto.Lists.Owner
		}
		readable(lf)
		if v := lf.Lookup(name); v != nil {
			if v.Name == name {
				die("'%s' is a value of %s already. Nothing written.", name, lf.Path)
			}
			die("'%s' is an earlier name of %s in %s, and a name stays with the one that had it; choose another name. Nothing written.", name, v.Name, lf.Path)
		}
		if !lf.Missing && lf.NotRead == "" && (sto.Lists.Tree == nil || sto.Lists.Tree.Path != lf.Path) {
			j.listAdd = lf.Path
		}
		return &fileChangeSet{
			ops:   []fileOp{withValue(lf, base, nil, name, def)},
			title: "value add " + field + " " + name + ": " + summary(def),
			done:  fmt.Sprintf("Added value %s to %s", name, lf.Path),
		}
	}})
}

// ---- repair

// wholeFile reads the corrected file a repair is given: all of stdin, as
// TopicTree writes a file (LF, no byte order mark, NFC), ending with a line
// break.
func wholeFile() string {
	if replay != nil {
		return replay.text
	}
	if stdinNow() != stdinReads {
		die("pass the whole corrected file on stdin through a quoted heredoc: topictree repair <id or path> <<'EOF' (the file) EOF. Nothing written.")
	}
	b, _ := io.ReadAll(os.Stdin)
	t := normalizeText(b)
	if strings.TrimSpace(t) == "" {
		die("the corrected file is empty. Nothing written.")
	}
	if !strings.HasSuffix(t, "\n") {
		t += "\n"
	}
	call.text = t
	return t
}

// earlierVersion says whether a text, normalized, is a version git's history
// of HEAD holds of a path (a restore).
func earlierVersion(p, text string) bool {
	list, err := git("rev-list", "HEAD", "--", p)
	if err != nil {
		return false
	}
	for _, c := range strings.Fields(list) {
		out, _, err := gitCmd(0, nil, "cat-file", "-p", c+":"+p)
		if err == nil && normalizeText([]byte(out)) == text {
			return true
		}
	}
	return false
}

// firstDiffering is the first line, from 1, at which two texts differ.
func firstDiffering(a, b string) int {
	la, lb := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := 0; i < len(la) || i < len(lb); i++ {
		if i >= len(la) || i >= len(lb) || la[i] != lb[i] {
			return i + 1
		}
	}
	return 0
}

// cmdRepair is topictree repair <id or path>, the whole corrected file on
// stdin, and topictree repair <path> --remove: a repair in place of a
// file under records/ that check lists, changing only the part with the problem; a file that is
// no record removed; a record changed by hand put back to a version it had.
// One file per call; always the user's confirmation.
func cmdRepair(args []string) {
	const cmd = "topictree repair"
	o := parseWrite(cmd, []string{"--remove"}, ", and the whole corrected file on stdin", args)
	noMore(o, 1, cmd+" <id or path> <<'EOF' (the whole corrected file) EOF | "+cmd+" <path> --remove")
	target, remove := o.pos[0], o.has["--remove"]
	st.setup()
	corrected := ""
	if !remove {
		corrected = wholeFile()
	}
	// The store is read over the record named, by its id or its path.
	job := &fileJob{op: "repair", ids: []string{}}
	if reID.MatchString(target) {
		job.ids = []string{target}
	} else {
		job.paths = []string{filepath.ToSlash(filepath.Clean(target))}
	}
	job.build = func(sto *Store, base source, j *fileJob) *fileChangeSet {
		s := sto.Settings
		// The file: by a record's id, or by its path.
		p := ""
		if reID.MatchString(target) {
			if r := sto.Cat.ByID[target]; r != nil {
				p = r.Path
			} else {
				for _, f := range base.allFiles() {
					if s.inRecords(f) && path.Base(f) == target+".md" {
						p = f
						break
					}
				}
			}
			if p == "" {
				die("no record %s in the store; for a file under %s that is no record, or a record that was removed, give its path.%s Nothing written.", target, s.Records, elsewhereNote("id", target))
			}
		} else {
			p = filepath.ToSlash(filepath.Clean(target))
			if !s.inRecords(p) || !insidePath(p) {
				die("topictree repair takes a record's id or the path of a file under %s; got '%s'. Nothing written.", s.Records, target)
			}
		}
		cur, err := base.bytes(p)
		there := err == nil
		// A repair is compared with the file as it stood when it was proposed.
		stood := "-"
		if there {
			sha, _, _ := gitCmd(0, cur, "hash-object", "--stdin")
			stood = strings.TrimSpace(sha)
		}
		if replay != nil && replay.base != "" && replay.base != stood {
			die("%s changed since this repair was proposed. Nothing written.", p)
		}
		st.proposalBase = stood
		topicsOf := func(r *RecordFile) []string {
			if r == nil {
				return nil
			}
			if t := r.one["topic"]; t != "" {
				return []string{t}
			}
			if t := r.one["slug"]; t != "" {
				return []string{t}
			}
			return nil
		}
		if remove {
			if !there {
				die("no file %s in the store. Nothing written.", p)
			}
			if r, ok := recordOf(p, string(cur), s); ok {
				if !s.Removable {
					die("%s is a record, and a record is not removed: --remove takes a file under records/ that is no record. Nothing written.", p)
				}
				// remove_records: true: a record filed in the wrong store is
				// removed, never without the user's confirmation; git's history
				// keeps it
				j.must = "a repair in place removes the record, as remove_records: true in " + settingsFile + " allows"
				return &fileChangeSet{
					ops:    []fileOp{{path: p, op: "delete", old: cur, free: true}},
					title:  "repair " + p + " (the record " + r.ID + " removed)",
					topics: topicsOf(r),
					done:   fmt.Sprintf("Removed the record %s (%s); git's history keeps it", r.ID, p),
				}
			}
			j.must = "a repair in place removes a file under records/ that is no record"
			return &fileChangeSet{
				ops:   []fileOp{{path: p, op: "delete", old: cur, free: true}},
				title: "repair " + p + " (a file that is no record, removed)",
				done:  fmt.Sprintf("Removed %s, a file that was no record", p),
			}
		}
		// Where the corrected file belongs: where its id and time put it.
		r, ok := recordOf(p, corrected, s)
		dest := p
		if ok && r.ID != "" && len(r.Time) >= 10 {
			dest = s.Records + r.Time[:7] + "/" + r.Time[8:10] + "/" + r.ID + ".md"
		}
		had := problemsAt(exactFor(sto, p), p)
		same := there && normalizeText(cur) == corrected
		// A restore: the file given is a version the record had. It is
		// judged by that test alone, whether or not the hand change also brought
		// a problem check lists (the conditions of a repair do not fit it).
		restore := !same && earlierVersion(p, corrected)
		if restore || !there || len(had) == 0 {
			if !restore {
				if !there {
					die("no file %s in the store, and the file given is no earlier version of it, so there is nothing to put back. Nothing written.", p)
				}
				die("%s has no problem that check lists, and the file given is no earlier version of it, so there is nothing to repair. A note's text is corrected by a record of its own: topictree fix <id>. Nothing written.", p)
			}
			if was, ok := recordOf(p, string(cur), s); there && ok && was.Kind == "decision" &&
				sectionText(string(cur), "## Words") != sectionText(corrected, "## Words") {
				// a decision's Words change only by the user's own commit,
				// and no repair changes them: a restore neither
				die("the earlier version's ## Words differ from the decision's as it stands: a decision's Words change only by the user's own commit. Nothing written.")
			}
			j.must = "a repair in place puts back an earlier version of a record"
			op := fileOp{path: p, op: "change", old: cur, new: []byte(corrected)}
			if !there {
				op = fileOp{path: p, op: "add", new: []byte(corrected)}
			}
			return &fileChangeSet{ops: []fileOp{op}, title: "repair " + p + " (an earlier version put back)", record: p,
				topics: topicsOf(r), done: fmt.Sprintf("Repaired %s (an earlier version put back)", p)}
		}
		if same && dest == p {
			die("the file given is %s as it stands: nothing in it is corrected. Nothing written.", p)
		}
		// A repair's conditions: no problem after, and only the part that has the
		// problem changed, a decision's Words never.
		over := &overSource{base: base, put: map[string][]byte{dest: []byte(corrected)}, gone: map[string]bool{}}
		if dest != p {
			over.gone[p] = true
		}
		after := afterFor(over)
		if ps := problemsAt(after, dest); len(ps) > 0 {
			hint := ""
			if after != nil && after.Cat != nil {
				if s := after.Cat.hintFor(ps[0]); s != "" {
					hint = " " + s
				}
			}
			die("the corrected file still has a problem: %s:%d: %s%s Nothing written.", ps[0].Path, ps[0].Line, ps[0].Msg, hint)
		}
		old := normalizeText(cur)
		switch part, line := repairBreak(had, old, corrected); part {
		case "words":
			die("the corrected file changes the decision's ## Words, which no repair changes. Nothing written.")
		case "text":
			die("the corrected file changes the record's text too (line %d of the file as it stands), and what check lists is in its header: a repair changes only the part that has the problem. Nothing written.", line)
		case "header":
			die("the corrected file changes the record's header too (line %d of the file as it stands), and what check lists is in its text: a repair changes only the part that has the problem. Nothing written.", line)
		}
		j.must = "a repair in place changes a record"
		set := &fileChangeSet{title: "repair " + p, record: dest, topics: topicsOf(r)}
		if _, err := base.bytes(dest); dest != p && err == nil {
			die("%s belongs at %s by its id and time, and another file stands there: two files carry one id. No repair moves one over the other; which of them stays is the user's to say. Nothing written.", p, dest)
		}
		if dest != p {
			set.ops = []fileOp{{path: p, to: dest, op: "move", old: cur, new: []byte(corrected), free: true}}
			set.done = fmt.Sprintf("Repaired %s, moved to %s", p, dest)
		} else {
			set.ops = []fileOp{{path: p, op: "change", old: cur, new: []byte(corrected)}}
			set.done = fmt.Sprintf("Repaired %s", p)
		}
		return set
	}
	st.writeFiles(job)
}
