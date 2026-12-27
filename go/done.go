package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"topictree/internal/atomicfile"
)

// checkin <path>…: the one check-in of what was edited by hand in the
// store folder. It takes pages of declared kinds and task pages, new and changed;
// topic pages, with --why, each with its change record; topictree.yaml and
// list files, always for the user's confirmation; and the store's own files,
// by path only. It refuses a file in the records folder and an excluded path. Several paths make one commit, all or nothing,
// under the strictest route among them: refused refuses, pr goes onto a
// branch of its own, ask is kept as a proposal that holds the files
// as they were given, main is committed on HEAD with nothing else
// and pushed.

// keptFile is one file a check-in was given: its content as it stood in the
// copy when the command read it, and the version git held then.
type keptFile struct {
	path string
	base string // HEAD's name for the file's content, "-" for none
	has  bool   // false: the file was absent (a removal)
	exec bool   // the file may be executed
	data []byte
}

// encodeKept writes the files a check-in was given as a proposal's text.
func encodeKept(kept []keptFile) string {
	var b strings.Builder
	for _, k := range kept {
		h := "0"
		if k.has {
			h = "1"
		}
		if k.exec {
			h += "x"
		}
		b.WriteString("p " + strconv.Quote(k.path) + "\nb " + k.base + "\nh " + h + "\nd " + strconv.Quote(string(k.data)) + "\n")
	}
	return b.String()
}

// decodeKept reads them back.
func decodeKept(text string) []keptFile {
	var out []keptFile
	for _, l := range strings.Split(text, "\n") {
		key, v, _ := strings.Cut(l, " ")
		switch key {
		case "p":
			p, _ := strconv.Unquote(v)
			out = append(out, keptFile{path: p})
		case "b":
			if len(out) > 0 {
				out[len(out)-1].base = v
			}
		case "h":
			if len(out) > 0 {
				out[len(out)-1].has = strings.HasPrefix(v, "1")
				out[len(out)-1].exec = strings.HasSuffix(v, "x")
			}
		case "d":
			if len(out) > 0 {
				d, _ := strconv.Unquote(v)
				out[len(out)-1].data = []byte(d)
			}
		}
	}
	return out
}

// headName is HEAD's name for the file at path, "-" for none (or when git
// cannot say).
func headName(path string) string {
	if out, err := git("rev-parse", "-q", "--verify", "HEAD:"+path); err == nil && out != "" {
		return out
	}
	return "-"
}

// donePaths reads the paths a check-in names: files of the store folder, as they
// stand from its top folder, each once, in order.
func donePaths(args []string) []string {
	var out []string
	for _, a := range args {
		p := a
		if filepath.IsAbs(p) {
			rel, err := filepath.Rel(st.copy, p)
			if err != nil {
				rel = ".."
			}
			p = rel
		}
		p = filepath.ToSlash(filepath.Clean(p))
		if p == "." || p == ".." || strings.HasPrefix(p, "../") || p == ".git" || strings.HasPrefix(p, ".git/") || !insidePath(p) {
			die("'%s' is not a path inside the store folder: topictree checkin takes paths of the store folder's files, as they stand from its top folder. Nothing written.", a)
		}
		if !contains(out, p) {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// readKept reads the files as the store folder holds them now.
func readKept(paths []string) []keptFile {
	var out []keptFile
	for _, p := range paths {
		if err := plainFile(p); err != nil {
			if fi, e := os.Lstat(filepath.FromSlash(p)); e == nil && fi.IsDir() {
				die("%s is a folder: name the files to check in. Nothing written.", p)
			}
			die("%v. Nothing written.", err)
		}
		k := keptFile{path: p}
		b, err := os.ReadFile(filepath.FromSlash(p))
		switch {
		case err == nil:
			k.has, k.data = true, b
			if fi, err := os.Stat(filepath.FromSlash(p)); err == nil && runtime.GOOS != "windows" {
				k.exec = fi.Mode()&0o111 != 0
			}
		case !errors.Is(err, fs.ErrNotExist):
			// only a file that does not exist is a removal
			var pe *fs.PathError
			if errors.As(err, &pe) {
				err = pe.Err
			}
			die("%s cannot be read (%v): make it readable, then check it in. Nothing written.", p, err)
		}
		out = append(out, k)
	}
	return out
}

// topicSlugIn says whether a path is a topic page in a topic-pages folder:
// pages/ in format 2, the folder paths gives the page kind in format 3 (none
// where it gives none).
func topicSlugIn(p, folder string) (string, bool) {
	if folder == "" {
		return "", false
	}
	rest, ok := strings.CutPrefix(p, folder)
	if !ok || strings.Contains(rest, "/") || !strings.HasSuffix(rest, ".md") {
		return "", false
	}
	slug := strings.TrimSuffix(rest, ".md")
	return slug, slugOK(slug)
}

// nextID gives the id after one: the same second and host, the next number.
func nextID(id string) string {
	i := strings.LastIndex(id, "-")
	n, _ := strconv.ParseUint(id[i+1:], 16, 32)
	return id[:i+1] + fmt.Sprintf("%04x", n+1)
}

// idAlloc hands out ids no record and no page of the store holds, each once.
type idAlloc struct {
	sto  *Store
	last string
	tm   string
}

func (a *idAlloc) next() (id, tm, rel string) {
	if a.last == "" {
		a.last, a.tm, _ = a.sto.allocID(st.host)
	} else {
		a.last = nextID(a.last)
	}
	for a.sto.Cat != nil && a.sto.Cat.indexed().holders(a.last).taken() {
		a.last = nextID(a.last)
	}
	return a.last, a.tm, a.sto.Settings.Records + a.tm[:7] + "/" + a.tm[8:10] + "/" + a.last + ".md"
}

// withID gives a page's text with an id in its frontmatter.
func withID(text, id string) string {
	lines := strings.Split(text, "\n")
	if head, _, closed, has := frontmatterLines(lines); has && closed {
		for i, l := range head {
			if strings.TrimSpace(strings.TrimPrefix(l, "id:")) == "" && strings.HasPrefix(l, "id:") {
				lines[i+1] = "id: " + id // an id: line left empty takes the id
				return strings.Join(lines, "\n")
			}
		}
		return lines[0] + "\nid: " + id + "\n" + strings.Join(lines[1:], "\n")
	}
	return "---\nid: " + id + "\n---\n" + text
}

// lastUsableSettings is the last version of topictree.yaml in HEAD's history
// that loaded, nil when none did: what routes the file while HEAD's version
// cannot be used.
func lastUsableSettings() *Settings {
	list, err := git("rev-list", "--max-count=200", "HEAD", "--", settingsFile)
	if err != nil {
		return nil
	}
	for _, c := range strings.Fields(list) {
		t, err := treeSource(c)
		if err != nil {
			continue
		}
		if s := settingsAt(t); routable(s) && !s.NoOwners && settingsTrouble(s) == "" {
			return s
		}
	}
	return nil
}

// sameFile compares a file's content with a wanted one; nil stands for a
// file that is absent.
func sameFile(p string, want []byte) bool {
	b, err := os.ReadFile(filepath.FromSlash(p))
	if err != nil {
		return want == nil
	}
	return want != nil && bytes.Equal(b, want)
}

// putFile makes a file of the store folder hold a content; nil removes it.
// It says why it could not.
func putFile(p string, content []byte) error {
	f := filepath.FromSlash(p)
	if content == nil {
		if err := os.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		return err
	}
	return atomicfile.Write(f, content, 0o644)
}

// placeCheckedIn gives the store folder's files what a check-in committed,
// where they still hold what the command was given (or what git held
// before); a file changed since is left. A file that cannot be written is
// told, and failed says so: its mark's lines then go to the unplaced mark,
// so that later writes put the committed version there.
func placeCheckedIn(files []*doneFile, recOps []fileOp) (notes []string, failed bool) {
	cannot := func(p string, err error) {
		var pe *fs.PathError
		if errors.As(err, &pe) {
			err = pe.Err
		}
		failed = true
		notes = append(notes, fmt.Sprintf("warning: %s could not be written in the store folder (%v): the commit holds the version checked in, and the store folder still holds the earlier one; the next topictree write puts it there once it can be written. Tell the user.", p, err))
	}
	for _, f := range files {
		switch {
		case sameFile(f.path, f.new):
		case sameFile(f.path, f.given) || sameFile(f.path, f.old):
			if err := putFile(f.path, f.new); err != nil {
				cannot(f.path, err)
			}
		case replay != nil:
			notes = append(notes, fmt.Sprintf("warning: %s was changed again after this check-in was proposed: the version proposed is committed, and the file is left as it is now (topictree checkin %s checks the newer change in).", f.path, shellWords([]string{f.path})))
		default:
			notes = append(notes, fmt.Sprintf("warning: %s was changed while topictree checked it in: the version read is committed, and the file is left as it is now (topictree checkin %s checks the newer change in).", f.path, shellWords([]string{f.path})))
		}
	}
	for _, op := range recOps {
		if err := putFile(op.path, op.new); err != nil {
			cannot(op.path, err)
		}
	}
	return notes, failed
}

// doneFile is one file of a check-in, as it is built.
type doneFile struct {
	path     string
	old, new []byte // nil: absent
	given    []byte // as the command was given it, before TopicTree's own changes (an id, the pointer line, normalization)
	has      bool
	exec     bool // committed as an executable file: one of the store's own that is one
	own      bool // one of TopicTree's paths: held to the rules
	topic    string
	record   string // a topic page's change record
	newID    string // the id this check-in gives the page
	recID    string
}

const checkinUsage = "topictree checkin <path>… [--why '<one line>']: the files edited by hand in the store folder, by their paths from its top folder; a topic page (in the topic-pages folder) needs --why"

// cmdCheckin is topictree checkin, format 3's name for done.
func cmdCheckin(args []string) {
	const cmd, usage = "topictree checkin", checkinUsage
	o := parseWrite(cmd, []string{"--why '<one line>'", "--set <key>=<value>", "--test"}, "", args)
	if len(o.pos) == 0 {
		die("usage: %s. Nothing written.", usage)
	}
	why := strings.TrimSpace(o.val["--why"])
	oneLine(why, "reason")
	if o.has["--why"] && why == "" {
		die("--why takes the reason, one line. Nothing written.")
	}
	st.setup()
	paths := donePaths(o.pos)
	var kept []keptFile
	if replay != nil {
		kept = decodeKept(replay.text)
	} else {
		kept = readKept(paths)
	}
	st.checkIn(o, why, kept)
}

// checkIn checks the files in: one commit, or a proposal, or a branch.
func (s *State) checkIn(o *wopts, why string, kept []keptFile) {
	s.needHost()
	job := jobName()
	// What is refused before anything is prepared is refused as preparation,
	// so that a kept check-in waits.
	was := phase
	phase = "prepare"
	stagedApart3(kept) // before anything is prepared
	phase = was
	// The files were read before the sync: each is compared with the head
	// they were read against, so that a file the sync changed is never
	// checked in over the remote's change.
	pre := ""
	var waiting map[string]bool
	if replay == nil {
		pre, _ = git("rev-parse", "-q", "--verify", "HEAD")
		waiting = waitingFiles(s.gitDir) // before the call puts them in place
	}
	s.prepareWrite()
	for _, k := range kept {
		given := entry3{} // a removal
		if k.has {
			given = asStaged3(k.path, k.data, k.exec)
		}
		if waiting[k.path] && given != treeEntry3("HEAD", k.path) {
			phase = "prepare"
			die("%s: topictree had committed a change of this file that the store folder did not hold yet, so what was given to check in is from before that change. See what still differs: git -C %s diff HEAD -- %s. Leave the file while topictree status says that it waits to be written; else check in what is still to change. Nothing written.", k.path, shellWords([]string{s.copy}), shellWords([]string{k.path}))
		}
	}
	if now, _ := git("rev-parse", "-q", "--verify", "HEAD"); pre != "" && now != pre {
		phase = "prepare"
		for _, k := range kept {
			held, after := treeEntry3(pre, k.path), treeEntry3("HEAD", k.path)
			if held == after {
				continue
			}
			mine := entry3{}
			if k.has {
				mine = asStaged3(k.path, k.data, k.exec)
			}
			if mine == held {
				die("%s has no change to check in: it is as this store folder last held it, and the sync brought in the remote's version. Nothing written.", k.path)
			}
			die("%s changed on the remote while this store folder holds a change of its own, made on the version before it; TopicTree merges no text itself. Redo the change on the remote's version, then check it in. Nothing written.", k.path)
		}
		phase = was
	}
	base := headSource()
	// The store is read over the files checked in and those they concern,
	// and the change is checked by the scoped check, where it can be made: it
	// changes neither topictree.yaml nor a list file, and the kept index
	// stands. Else the whole store is read before and after.
	var keptPaths []string
	for _, k := range kept {
		keptPaths = append(keptPaths, k.path)
	}
	var side *scopeSide
	if !settingsChange(keptPaths, settingsAt(base)) && indexStands(base) {
		side = sideAt(base)
	}
	var sto *Store
	if side != nil {
		sto = side.store(keptPaths)
	} else {
		sto = loadStore(base)
	}
	set := sto.Settings
	var over *overSource
	var files []*doneFile
	// readAfter reads the store as the check-in leaves it so far: exact for
	// the files it lays and for what their texts, old and new, cite.
	readAfter := func() *Store {
		if side != nil {
			var texts []string
			for _, f := range files {
				texts = append(texts, string(f.new), normalizeText(f.old))
			}
			if _, a := scopedAfter(over, nil, texts); a != nil {
				return a
			}
		}
		return loadStore(over)
	}
	phase = "prepare"
	repair := false
	if _, _, stops := counts(sto.Problems); sto.unusable() != "" || stops > 0 {
		// While the settings cannot be used, the one write allowed is the
		// check-in of a repaired topictree.yaml.
		if len(kept) == 1 && kept[0].path == settingsFile {
			repair = true
		} else {
			msg := refused(func() { sto.mustWrite() })
			die("%s topictree checkin %s checks in a repaired %s, which the user confirms. Nothing written.", strings.TrimSpace(strings.TrimSuffix(msg, "Nothing written.")), settingsFile, settingsFile)
		}
	}
	phase = "build"
	for i := range kept {
		b := headName(kept[i].path)
		switch {
		case replay == nil:
			kept[i].base = b
		case kept[i].base != b:
			// A check-in is compared with the files as they stood when it was
			// proposed.
			die("%s changed in the store since this check-in was proposed. Nothing written.", kept[i].path)
		}
	}
	if replay == nil {
		call.text = encodeKept(kept)
	}
	// What each path is, and what is refused whatever its content.
	over = &overSource{base: base, put: map[string][]byte{}, gone: map[string]bool{}}
	for _, k := range kept {
		p := k.path
		recMode, _ := set.mode3(p)
		switch {
		case set.inRecords(p) && recMode != "edit":
			die("%s lies in the records folder %s, whose records are add-only: records are written by their commands (topictree add decision, add note, fix, refile, topic), and one that topictree check lists is repaired with topictree repair <id or path>. Nothing written.", p, set.Records)
		case hiddenPath(p):
			die("%s is a hidden file, and a hand edit of a hidden file is not checked in by topictree checkin: it changes in a worktree (topictree worktree add <name>) or by the user's own edit. Nothing written.", p)
		}
		if r := set.pathRule(p); !repair && r != nil && (r.Closed || r.Kind == "excluded") {
			die("%s lies in a path the store excludes (%s, paths): TopicTree never reads or writes there. Nothing written.", p, settingsFile)
		}
		if kind, _ := base.stat(p); kind == "dir" {
			die("%s is a folder in the store, and a file cannot take a folder's place in one check-in: name the files under it. Nothing written.", p)
		}
		for q := dirOf(p); q != ""; q = dirOf(q) {
			if kind, _ := base.stat(q); kind == "file" || kind == "link" {
				die("%s is a file in the store, so %s cannot lie under it: check in the removal of %s first. Nothing written.", q, p, q)
			}
		}
		f := &doneFile{path: p, has: k.has, exec: k.has && k.exec}
		wasExec := false
		if out, err := git("ls-tree", "HEAD", "--", p); err == nil {
			wasExec = strings.HasPrefix(out, "100755 ")
		}
		if b, err := base.bytes(p); err == nil {
			f.old = b
		}
		if k.has {
			f.new, f.given = k.data, k.data
			if f.new == nil {
				f.new, f.given = []byte{}, []byte{}
			}
		}
		switch {
		case f.old == nil && f.new == nil:
			die("no file %s, neither in the store folder nor in its last commit. Nothing written.", p)
		case f.old != nil && f.new != nil && bytes.Equal(f.old, f.new) && f.exec == wasExec:
			die("%s has no change to check in. Nothing written.", p)
		}
		checkIn3(set, f)
		if f.new != nil {
			over.put[p] = f.new
		} else {
			over.gone[p] = true
		}
		files = append(files, f)
	}
	var notes []string
	// TopicTree's own files are written normalized; a topic page gets its
	// pointer line.
	for _, f := range files {
		f.own = ownPath(f.path, set, over) || (f.old != nil && ownPath(f.path, set, base))
		if slug, ok := topicSlugIn(f.path, set.Pages); ok {
			f.topic = slug
		}
		if f.own && f.exec {
			// only plain files belong on TopicTree's paths
			die("%s is an executable file; only plain files belong in TopicTree: take its execute permission off (chmod -x), then check it in. Nothing written.", f.path)
		}
		if f.new == nil || !f.own || !textFile(f.new) {
			continue
		}
		text := normalizeText(f.new)
		if f.topic != "" {
			var added bool
			if text, added = setPointer(text, f.topic); added {
				notes = append(notes, "note: added the pointer line under the title of "+f.path)
			}
		}
		f.new = []byte(text)
		over.put[f.path] = f.new
	}
	alloc := &idAlloc{sto: sto}
	// A page of a declared kind that has no id gets one.
	after := readAfter()
	if after.Cat == nil { // settings that cannot be used (a newer format): refused, never a panic
		why := after.unusable()
		if why == "" {
			why = "the " + settingsFile + " given cannot be read."
		}
		die("the %s given cannot be used: %s Nothing written.", settingsFile, why)
	}
	added := false
	for _, f := range files {
		if f.new == nil || f.topic != "" {
			continue
		}
		for _, pg := range after.Cat.Pages {
			if hv := pg.FM.Header["id"]; pg.Path != f.path || pg.Kind.ID == "date" || pg.broken || (hv != nil && !hv.Empty) {
				continue
			}
			// A page the store holds with an id keeps that id: a hand edit that
			// lost the line never gives the page another one.
			id := ""
			if sto.Cat != nil {
				if was := sto.Cat.indexed().pageAt(f.path); was != nil && reID.MatchString(was.ID) {
					id = was.ID
				}
			}
			if id != "" {
				notes = append(notes, fmt.Sprintf("note: %s had lost its id; it keeps id: %s", f.path, id))
			} else {
				id, _, _ = alloc.next()
				notes = append(notes, fmt.Sprintf("note: %s had no id; it gets id: %s", f.path, id))
				f.newID = id
			}
			f.new = []byte(withID(string(f.new), id))
			over.put[f.path] = f.new
			added = true
		}
	}
	// Topic pages: each gets its change record, with the one reason.
	var topics []string
	var recOps []fileOp
	var records []string
	for _, f := range files {
		if f.topic == "" {
			continue
		}
		if why == "" {
			die("%s is a topic page: its check-in needs --why '<one line>', the reason its change record keeps. Nothing written.", f.path)
		}
		if set.Records == "" {
			noRecords3() // the change record needs a records folder
		}
		slug := f.topic
		n := sto.Cat.indexed().topicTree().resolve(slug)
		d := newDraft("change")
		d.Test = o.has["--test"]
		switch {
		case n == nil:
			noTopic(sto, slug, sto.Cat.takes("topic", false, nil))
		case n.Name != slug:
			die("'%s' is an earlier name of %s; its page is %s%s.md. Nothing written.", slug, n.Name, set.Pages, n.Name)
		case d.Test && (n.Closed || n.state == nil || !topicIsTest(n.state)):
			die("--test: this check-in changes %s%s.md, the page of %s, which is not written for testing; leave --test out. Nothing written.", set.Pages, slug, n.Name)
		}
		d.one["topic"], d.one["page"] = slug, f.path
		if f.new == nil {
			d.one["op"] = "removed"
		}
		d.Body = why
		applySets(d, o, set, true)
		notes = append(notes, sto.settle(d)...)
		if f.new != nil {
			for _, l := range strings.Split(string(f.new), "\n") {
				if strings.HasPrefix(l, "## ") {
					switch l {
					case "## What it is", "## Current setup", "## Rules and limits", "## Pitfalls":
					default:
						notes = append(notes, fmt.Sprintf("warning: '%s' is not one of the four headings (What it is; Current setup; Rules and limits; Pitfalls)", l))
					}
				}
			}
		}
		// Citations are read against the store as this check-in leaves it, so
		// that a task or page checked in with the page is known.
		for _, x := range after.Cat.pageWarnings(f.path, string(f.new), normalizeText(f.old)) {
			notes = append(notes, "warning: "+x)
		}
		id, tm, rel := alloc.next()
		content := d.render(id, tm, s.host, writerSession(), job, set)
		sto.leakCheck(d, content)
		over.put[rel] = []byte(content)
		f.record, f.recID = rel, id
		records = append(records, rel)
		topics = append(topics, slug)
		recOps = append(recOps, fileOp{path: rel, op: "add", new: []byte(content), record: true, label: recordLabel(d), body: d.Body})
		added = true
	}
	if len(topics) == 0 && (len(o.sets) > 0 || o.has["--test"]) {
		die("--set and --test go to a topic page's change record, and no topic page (%s<topic>.md) is among the paths. Nothing written.", set.Pages)
	}
	if added {
		after = readAfter()
	}
	// A page of any other kind: a line citing a replaced decision, or one no
	// longer in force, is warned about too.
	for _, f := range files {
		if f.new == nil || f.topic != "" {
			continue
		}
		for _, pg := range after.Cat.Pages {
			if pg.Path == f.path {
				for _, x := range after.Cat.replacedCitations(f.path, string(f.new)) {
					notes = append(notes, "warning: "+x)
				}
			}
		}
	}
	if as := after.Settings; !repair {
		// The new settings hold the files too: a change that makes a folder
		// add-only, or keeps it so, takes no change of its files, as the commit check holds both sides.
		for _, f := range files {
			if f.old == nil || f.path == settingsFile {
				continue
			}
			if r, ok := recordOf(f.path, string(f.old), as); f.new == nil && as.inRecords(f.path) && ok && r.Test {
				continue // a test record may be removed; a file outside the records is none
			}
			if folder, ao := addOnlyOf(f.path, as); ao {
				if as.inRecords(f.path) {
					die("%s lies in the records folder %s, whose records are add-only: records are written by their commands (topictree add decision, add note, fix, refile, topic). Nothing written.", f.path, as.Records)
				}
				die("%s lies in %s, whose files are add-only (write: add-only): a file there is added, never changed or removed; write a new file instead. Nothing written.", f.path, folder)
			}
		}
	}
	// The rules, on TopicTree's paths; the store's own files are taken by path
	// only.
	for _, f := range files {
		if f.new == nil || !f.own {
			continue
		}
		if !textFile(f.new) && !fixedPath(f.path, set) && !strings.HasSuffix(f.path, ".md") {
			continue
		}
		if err := ruleBreak(f.path, string(f.new), after.Settings); err != nil {
			die("%v. Nothing written.", err)
		}
	}
	var changed []nameStatus // every file, so that a task renamed and closed is joined by its id
	for _, f := range files {
		st := "M"
		switch {
		case f.old == nil:
			st = "A"
		case f.new == nil:
			st = "D"
		}
		changed = append(changed, nameStatus{status: st, path: f.path})
	}
	var sb, sa *Store
	if side != nil {
		if a := sideAt(over); a != nil {
			paths := laid(over)
			sb, sa = side.store(paths), a.store(paths)
		}
	}
	bc := bareClosesIn(set, base, over, changed, sb, sa)
	if len(bc) > 0 {
		die("%s: the task is closed (%s: %s) and no entry is added to it; %s. Nothing written.", bc[0].path, bc[0].field, bc[0].is, bc[0].closeWay())
	}
	if repair {
		if why := after.unusable(); why != "" {
			die("the %s given cannot be used either: %s Nothing written.", settingsFile, why)
		}
		if ps := after.Settings.Problems; len(ps) > 0 {
			die("the %s given still has a problem: %s Nothing written.", settingsFile, ps[0].plain())
		}
	} else if bad := checkinProblems(side, base, over); len(bad) > 0 {
		if over.put[settingsFile] != nil {
			refuseSettingsNeeds(after, bad)
		}
		refuseWriteProblem(func() *Store { return after }, filePaths(files), bad[0], true)
	}
	var changes []nameStatus
	touchesSettings := false
	for _, f := range files {
		status := "M"
		switch {
		case f.old == nil:
			status = "A"
		case f.new == nil:
			status = "D"
		}
		changes = append(changes, nameStatus{status: status, path: f.path})
		touchesSettings = touchesSettings || f.path == settingsFile
	}
	if touchesSettings && !repair {
		if why := builtinDropped(set, after.Settings, over); why != "" { // the folder as the change leaves it
			die("%s. Nothing written.", why)
		}
	}
	ops := pairOps(changes, base, over)
	for i := range ops {
		for _, f := range files {
			if f.path != ops[i].path && f.path != ops[i].to {
				continue
			}
			if f.path == ops[i].to || ops[i].to == "" {
				ops[i].exec = f.exec
				if f.newID != "" {
					// the id is given when the page is written
					ops[i].vary = map[string]string{"id: " + f.newID: "id: <given when the page is written>"}
				}
			}
		}
	}
	// The routes: the settings before the change and, where it changes them,
	// those after it; while HEAD's cannot be used, the last version that
	// loaded.
	var sides []*Settings
	switch {
	case repair:
		if last := lastUsableSettings(); last != nil {
			sides = append(sides, last)
		}
	case routable(set):
		sides = append(sides, set)
	}
	if (touchesSettings || len(sides) == 0) && routable(after.Settings) {
		sides = append(sides, after.Settings)
	}
	rt := &routing{sides: sides, own: func(p string) bool {
		return ownPath(p, set, base) || ownPath(p, after.Settings, over)
	}}
	replaced := rt.protectedReplaced(ops)
	for _, op := range ops {
		heading := rt.protectedChange(op)
		if heading == "" {
			heading = replaced[op.path]
		}
		if heading != "" {
			die("%s: the change touches the protected section '%s': only the user changes a protected section. Nothing written.", op.path, heading)
		}
	}
	if touchesSettings && routable(after.Settings) {
		// The gate runs when topictree.yaml is checked in: a kind whose
		// writes it keeps off is named.
		for _, k := range after.Settings.Kinds {
			if gw := gateWhy(after, over, k); gw != "" {
				notes = append(notes, "note: "+gw+".")
			}
		}
	}
	all := append(append([]fileOp{}, recOps...), ops...)
	idSet := set
	if repair {
		idSet = after.Settings
	}
	// The commit's message.
	var named []string
	for _, f := range files {
		if f.new == nil {
			named = append(named, f.path+" (removed)")
		} else {
			named = append(named, f.path)
		}
	}
	verb := "checkin" // format 3's name
	title := verb + " " + strings.Join(named, ", ")
	if len(named) > 3 {
		title = fmt.Sprintf("%s %d files", verb, len(named))
	}
	if why != "" {
		title += ": " + summary(why)
	}
	msg := fileMessageBody(title, why, verb, records, topics, idSet)

	for _, w := range linkCheck(base, all, after.Settings) {
		notes = append(notes, "warning: "+w)
		gateNotes = append(gateNotes, "warning: "+w)
	}
	h := rt.strictest(all)
	switch {
	case h != nil && h.class == "refused":
		die("%s", h.writeRefusal())
	case h != nil && h.class == "pr":
		if replay != nil {
			die("%s now goes by a pull request (%s); run topictree %s again for it. Nothing written.", h.op.show(), h.reason(), verb)
		}
		s.prBranch(idSet, files, all, msg, notes, alloc)
		return
	}
	s.gateBy(rt, all, "")
	var normalized []string
	// A file git holds that is not normalized is normalized in a commit of its
	// own, before the change of its content.
	for _, f := range files {
		if f.old == nil || f.new == nil || !f.own || !textFile(f.old) {
			continue
		}
		if clean := normalizeText(f.old); clean != string(f.old) {
			if err := commitOnHead(idSet, fileMessage("normalize "+f.path, "normalize", "", nil, idSet), map[string]string{f.path: storeBlob([]byte(clean))}); err != nil {
				die("the commit that normalizes %s was refused: %v. Nothing written.", f.path, err)
			}
			notes = append(notes, fmt.Sprintf("note: %s was not normalized in the store (line endings, a byte order mark or NFC); that is committed alone first.", f.path))
			normalized = append(normalized, f.path)
		}
	}
	shas, modes := map[string]string{}, map[string]string{}
	var paths []string
	var mark strings.Builder
	mark.WriteString("confirmed\t" + s.confirmed + "\n") // the proposal this check-in commits, "" for none
	stood := func(p string) string {
		if out, err := git("rev-parse", "-q", "--verify", "HEAD:"+p); err == nil && out != "" {
			return out
		}
		return "-"
	}
	for _, f := range files {
		shas[f.path] = ""
		if f.new != nil {
			shas[f.path] = storeBlob(f.new)
		}
		if f.exec {
			modes[f.path] = "100755"
		}
		paths = append(paths, f.path)
		given := "-"
		if f.given != nil {
			given = storeBlob(f.given)
		}
		commits := "-"
		if f.new != nil {
			commits = shas[f.path]
		}
		mark.WriteString(f.path + "\t" + stood(f.path) + "\t" + given + "\t" + commits + "\n")
	}
	for _, op := range recOps {
		shas[op.path] = storeBlob(op.new)
		mark.WriteString(op.path + "\t-\n")
	}
	// What setup claude installed before the change: a removed skill folder
	// leaves the installed skill behind until setup runs.
	installs := false
	for _, p := range paths {
		if skillInstalls(after.Settings, p, func(f string) bool { return stood(f) != "-" }) {
			installs = true
			break
		}
	}
	installs = installs || touchesSettings && skillSettingsChanged(set, after.Settings)
	// The mark lets a later call finish this one when it is killed between its
	// commit and what follows: the files a record of it needs, and its proposal.
	// It also says what the commit holds for each file checked in, by which that
	// call tells whether the commit was made.
	if err := atomicfile.Write(s.tt("files"), []byte(mark.String()), 0o644); err != nil {
		die("cannot write in the store folder's git folder: %v. Nothing written.", err)
	}
	dieAt("before-commit")
	if err := commitOnHead(idSet, msg, shas, modes); err != nil {
		_ = os.Remove(s.tt("files"))
		if len(normalized) > 0 {
			die("the commit was refused: %v. The change is not written; the normalization of %s, committed first, stays.", err, andWords(normalized))
		}
		die("the commit was refused: %v. Nothing written.", err)
	}
	dieAt("after-commit")
	placed, failed := placeCheckedIn(files, recOps)
	notes = append(notes, placed...)
	if failed {
		s.markUnplaced() // the files not placed are tried again by later writes
	} else {
		_ = os.Remove(s.tt("files"))
	}
	s.settled()
	said(notes)
	say("%s", shownChange(all))
	said(s.asideRedone(paths))
	// A committed change to what setup claude installs waits for it on this
	// machine; said before the push outcome, so a push that waits shows it too.
	for _, p := range paths {
		if installs || skillInstalls(after.Settings, p, func(f string) bool { return exists(filepath.Join(s.copy, filepath.FromSlash(f))) }) {
			say("Run topictree setup claude to update the skill on this machine.")
			break
		}
	}
	s.finish(doneLine(files))
}

// checkinProblems checks the changed files and what they affect.
func checkinProblems(side *scopeSide, base source, over *overSource) []Problem {
	paths := laid(over)
	if side != nil {
		if a := sideAt(over); a != nil {
			if before, after, ok := scopedChangeProblems(side, a, paths); ok {
				return writeProblems(before, after, paths, true)
			}
		}
	}
	return writeProblems(loadStore(base).Problems, loadStore(over).Problems, paths, true)
}

// shownChange is a change as a successful write prints it: the whole of it
// when it is short, else its first lines and a count.
func shownChange(ops []fileOp) string {
	const room = 80
	lines := strings.Split((&built{ops: ops}).diff(), "\n")
	if len(lines) <= room {
		return strings.Join(lines, "\n")
	}
	return strings.Join(lines[:room], "\n") + fmt.Sprintf("\n(and %d more lines; topictree git show HEAD shows the whole commit)", len(lines)-room)
}

// doneLine words what a check-in did.
func doneLine(files []*doneFile) string {
	if len(files) == 1 && files[0].record != "" {
		if files[0].new == nil {
			return fmt.Sprintf("Removed %s with change record %s", files[0].path, files[0].recID)
		}
		return fmt.Sprintf("Checked in %s with change record %s", files[0].path, files[0].recID)
	}
	var in, out []string
	for _, f := range files {
		name := f.path
		if f.record != "" {
			name += " (change record " + f.recID + ")"
		}
		if f.new == nil {
			out = append(out, name)
		} else {
			in = append(in, name)
		}
	}
	switch {
	case len(in) == 0:
		return "Removed " + andWords(out)
	case len(out) == 0:
		return "Checked in " + andWords(in)
	}
	return "Checked in " + andWords(in) + "; removed " + andWords(out)
}

// filePaths lists the files a check-in changes.
func filePaths(files []*doneFile) []string {
	var out []string
	for _, f := range files {
		out = append(out, f.path)
	}
	return out
}
