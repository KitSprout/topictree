package main

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"topictree/internal/gitrun"

	"go.yaml.in/yaml/v3"
)

// Format 3's writes and check-in:
// checkin, the record commands, value add, repair, anchor, topictree git
// commit, worktrees and pull requests write on a format-3 store, under each
// folder's write mode.

// inRecords says whether a path lies in the records folder: records/ in
// format 2, the folder paths gives the record kind in format 3 (none where
// the store gives none).
func (s *Settings) inRecords(p string) bool {
	// format 3: only .md files are a kind's files; another file there is
	// the store's own, under the folder's write mode
	return s.Records != "" && strings.HasPrefix(p, s.Records) && strings.HasSuffix(p, ".md")
}

// mode3 gives a path's write mode in a format-3 store, and the
// folder it is told by: the entry that sets the mode, else the kind's folder.
// Format 2 has no write modes: every path is edit, as far as this is asked.
func (s *Settings) mode3(p string) (mode, folder string) {
	r := s.rules3(p)
	folder = r.WriteAt
	if folder == "" {
		folder = r.KindAt
	}
	return r.Write, folder
}

// plainCommit3 is the way a change an agent's plain commit may not make does
// reach the store in format 3: checked in, for the user's confirmation, or
// on a worktree's branch.
func plainCommit3(branch string, paths ...string) string {
	return "a plain commit on " + branch + " carries no confirmation of the user's: check it in with topictree checkin " +
		shellWords(paths) + ", which keeps it for the user's confirmation, or " + worktreeWay
}

// ---- a task closed without an entry

// bareClose is a task page a change closes without adding an entry to it.
type bareClose struct {
	path, id, name string // name: the task's number where the store gives one, else its id
	field, was, is string // the state field and its value before and after
}

// bareCloses lists the task pages a change closes without an entry added to
// them: open before, closed after, the entries without the after-close mark
// no more than before. check changes, the hooks and checkin share it.
func bareCloses(set *Settings, before, after source, changes []nameStatus) []bareClose {
	return bareClosesIn(set, before, after, changes, nil, nil)
}

// bareClosesIn is bareCloses with the stores the pages are read in, each
// exact for the changed files (the scoped check's); nil reads the whole store.
func bareClosesIn(set *Settings, before, after source, changes []nameStatus, inBefore, inAfter *Store) []bareClose {
	set = settingsAt(after) // the after side by the settings after the change (a folder moved with its line)
	if set.Tasks == "" {
		return nil
	}
	type side struct {
		sto *Store
		pg  *PageFile
	}
	read := func(src source, p string) (side, bool) {
		body, err := src.bytes(p)
		if err != nil {
			return side{}, false
		}
		sto := inBefore
		if src == after {
			sto = inAfter
		}
		if sto == nil {
			sto = loadStore(src)
		}
		pg := sto.pageAlone(src, p, string(body))
		if sto == nil || pg == nil || pg.ID == "" || pg.Kind.Name != sto.Settings.TodoKind {
			return side{}, false
		}
		return side{sto, pg}, true
	}
	// Each side by its own task folder, so that a task moved with the
	// folder's line is joined by its id too.
	beforeTasks := settingsAt(before).Tasks
	was, is := map[string]side{}, map[string]side{}
	for _, e := range changes {
		if beforeTasks != "" && strings.HasPrefix(e.path, beforeTasks) {
			if x, ok := read(before, e.path); ok {
				was[x.pg.ID] = x
			}
		}
		if strings.HasPrefix(e.path, set.Tasks) {
			if x, ok := read(after, e.path); ok {
				is[x.pg.ID] = x
			}
		}
	}
	var ids []string
	for id := range is {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var out []bareClose
	for _, id := range ids {
		w, ok := was[id]
		if !ok {
			continue // a task added in this change
		}
		n := is[id]
		sw, si := w.pg.stateOrFirst(w.sto.Settings), n.pg.stateOrFirst(n.sto.Settings)
		if isClosed(stateCategory(w.sto.Settings, sw)) || !isClosed(stateCategory(n.sto.Settings, si)) || entryAdded(w.pg, n.pg) {
			continue
		}
		name := id
		if num := numberOf(n.sto.Settings, n.pg); num != "" {
			name = num
		}
		out = append(out, bareClose{path: n.pg.Path, id: id, name: name, field: n.sto.Settings.TodoState, was: sw, is: si})
	}
	return out
}

// closeWay is how a task closed by hand gets its closing entry.
func (b bareClose) closeWay() string {
	// the hand edit of the state is taken back first: the update refuses to
	// write over it
	return "set its " + b.field + " back to " + b.was + " in the file by hand, then close it with topictree update " + b.name + " --set state=" + b.is + ", its text on stdin, which writes the closing entry"
}

// ---- the hooks: a hand change against the write modes

// change3 holds one file of a hand change against a format-3 store's write
// modes, where format 2's rules say nothing of it: a change or a removal in
// an add-only folder other than the records; in a records folder set write:
// edit, a key that never changes, a removal, and a decision's words, which
// change only by the user's own commit; a task closed without an
// entry, a rename included. nil when nothing holds it. A path is held
// add-only when the settings on either side of the change say so, so that a
// change cannot lift the lock and use it at once. A
// records folder held add-only stays fileChange's own case.
func (ch *change) change3(e nameStatus, all []nameStatus, s *Settings, hd hold) *finding {
	sb := ch.before3()
	rec := s.inRecords(e.path) || sb.inRecords(e.path)
	folder, addOnly := addOnlyOf(e.path, s, sb)
	switch {
	case e.path == settingsFile && e.status == "M":
		if why := builtinDropped(sb, s, ch.after); why != "" { // in every commit too
			return &finding{"builtin-dropped", fmt.Errorf("%s: %s", e.path, why)}
		}
	case !rec && addOnly && e.status != "A":
		return &finding{"add-only", fmt.Errorf("%s: %s is add-only (change %s); write a new file instead", e.path, folder, e.status)}
	case rec && !addOnly && e.status == "D":
		if r, ok := ch.wasRecord(e.path); ok && r.Test {
			return nil // a test record may be removed
		}
		return &finding{"add-only", fmt.Errorf("%s: a record is not removed (change D); a correction is a later record (topictree fix <id>)", e.path)}
	case rec && !addOnly && (e.status == "M" || e.status == "T"):
		old, err1 := ch.before.bytes(e.path)
		now, err2 := ch.after.bytes(e.path)
		if err1 != nil || err2 != nil {
			return nil
		}
		why := recordEdit(e.path, old, now, s)
		switch {
		case why == "":
		case strings.Contains(why, "## Words"):
			if hd.user {
				return nil // the user's own commit changes the words
			}
			// no repair or restore changes them either
			return &finding{"words", fmt.Errorf("%s: %s", e.path, why)}
		case hd.lenient() && (ch.repairs(e.path) || ch.restores(e.path, hd.history)):
			return nil // a confirmed repair or a restore
		default:
			return &finding{"add-only", fmt.Errorf("%s: %s", e.path, why)}
		}
	case (e.status == "M" || e.status == "A") && s.Tasks != "" && strings.HasPrefix(e.path, s.Tasks):
		if ch.bare == nil {
			// Each changed file is read as the scoped check reads it, where it
			// can be made: exactly as the whole store reads it.
			var sb, sa *Store
			if indexStands(ch.before) && ch.scope() != nil {
				sb, sa = ch.storeBefore(), ch.storeAfter()
			}
			bc := bareClosesIn(s, ch.before, ch.after, all, sb, sa)
			ch.bare = &bc
		}
		for _, b := range *ch.bare {
			if b.path == e.path {
				return &finding{"task-close", fmt.Errorf("%s: the task is closed (%s: %s) in this commit and no entry is added to it; %s", e.path, b.field, b.is, b.closeWay())}
			}
		}
	}
	return nil
}

// before3 is the settings before the change, read once.
func (ch *change) before3() *Settings {
	if ch.settingsBefore == nil {
		ch.settingsBefore = settingsAt(ch.before)
	}
	return ch.settingsBefore
}

// addOnlyOf says whether either side's settings hold a path add-only, and
// the folder that tells it.
func addOnlyOf(p string, sides ...*Settings) (folder string, addOnly bool) {
	for _, x := range sides {
		if x == nil {
			continue
		}
		if m, f := x.mode3(p); m == "add-only" {
			return f, true
		}
	}
	return "", false
}

// recordHeld3 says whether a path is a record held add-only by format 3's
// settings on either side of the change.
func (ch *change) recordHeld3(p string) bool {
	s, sb := ch.set(), ch.before3()
	if !s.inRecords(p) && !sb.inRecords(p) {
		return false
	}
	_, held := addOnlyOf(p, s, sb)
	return held
}

// fixedKeys are a record's keys that never change, in a records folder set
// write: edit too.
var fixedKeys = []string{"id", "time", "kind", "host", "ref", "replaces", "amends", "parent"}

// recordEdit says why a hand change of a record in a records folder set
// write: edit may not be made: a key that never changes changed, or a
// decision's ## Words; "" when it may.
func recordEdit(p string, old, now []byte, s *Settings) string {
	was, ok1 := recordOf(p, string(old), s)
	is, ok2 := recordOf(p, string(now), s)
	if !ok1 || !ok2 {
		return "" // the reader's own problems say what is wrong
	}
	if was.Kind == "decision" && sectionText(string(old), "## Words") != sectionText(string(now), "## Words") {
		// told first: no repair or restore changes a decision's Words,
		// whatever else the change holds
		return "a decision's ## Words are the user's own words: they change only by the user's own commit"
	}
	text := func(r *RecordFile, k string) string {
		if hv := r.Header[k]; hv != nil {
			return hv.Text + "\x00" + strings.Join(hv.Raw, "\x00")
		}
		return ""
	}
	for _, k := range fixedKeys {
		if text(was, k) != text(is, k) {
			return "a record's " + k + " never changes (id, time, kind, host, ref, replaces, amends and parent stay as written)"
		}
	}
	if was.Kind == "decision" && sectionText(string(old), "## Words") != sectionText(string(now), "## Words") {
		return "a decision's ## Words are the user's own words: they change only by the user's own commit"
	}
	return ""
}

// sectionText is the text of a level-2 section of a record's body, its
// heading's line up to the next level-2 heading.
func sectionText(text, heading string) string {
	var b strings.Builder
	in := false
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if strings.HasPrefix(l, "## ") {
			in = strings.TrimSpace(l) == heading
		}
		if in {
			b.WriteString(strings.TrimRight(l, " \t") + "\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// userWarned is a finding's text as the user's own commit is warned of it:
// without the way an agent is told to take, and naming check changes.
func userWarned(msg string) string {
	for _, tail := range []string{"; write a correcting record instead", "; write a new file instead", "; a correction is a later record", "; set its "} {
		if i := strings.Index(msg, tail); i >= 0 {
			msg = msg[:i]
		}
	}
	return msg + "; the commit is the user's, so it is not refused; topictree check changes lists it"
}

// ---- the frozen and append modes, and TopicTree's own writes

// appended says whether a path lies in a folder set write: append.
func (s *Settings) appended(p string) bool {
	m, _ := s.mode3(p)
	return m == "append"
}

// appendsOnly says whether a change of a file in an append folder only adds
// at its body's end: the body after the frontmatter, compared as an archive's
// is, may only grow, so the frontmatter may change.
func appendsOnly(p string, old, now []byte) bool {
	was, is := archiveBody(p, old), archiveBody(p, now)
	// The earlier body whole, up to its last line's break: a change of that
	// line is no append, and blank lines at its end
	// may give way to the new text.
	body := strings.TrimRight(was, "\n")
	return body == "" || is == body || is == was || strings.HasPrefix(is, body+"\n")
}

// noBodyWrite3 refuses a write of TopicTree's own into a file's body in a
// format-3 folder that takes none: frozen and add-only.
// An append folder's write takes the route's proposal when it lands before
// the body's end (holds).
func noBodyWrite3(s *Settings, p string) {
	mode, folder := s.mode3(p)
	switch mode {
	case "frozen":
		die("%s lies in a frozen folder (write: frozen), where TopicTree writes nothing of its own into a file's body; a change there is made by hand and checked in with topictree checkin %s, which the user confirms. Nothing written.", p, shellWords([]string{p}))
	case "add-only":
		noAddOnly3(s, p, folder)
	}
}

// noAddOnly3 refuses any write of TopicTree's own into a file that stands in
// an add-only folder: its body and its frontmatter.
func noAddOnly3(s *Settings, p, folder string) {
	if s.inRecords(p) {
		return // records are written by their commands, never changed
	}
	die("%s lies in %s, whose files are add-only (write: add-only): TopicTree writes nothing into a file there once it is written. Nothing written.", p, folder)
}

// checkIn3 holds one file of a check-in against a format-3 store's write
// modes: an add-only folder takes new files only; a records folder set write:
// edit takes a change of a record in the fields that may change (fixedKeys never), and no new record
// and no removal (records are written by their commands).
func checkIn3(set *Settings, f *doneFile) {
	mode, folder := set.mode3(f.path)
	switch {
	case set.inRecords(f.path): // set write: edit, as the caller holds an add-only one
		switch {
		case f.old == nil:
			die("%s lies in the records folder %s: records are written by their commands (topictree add decision, add note, fix, refile, topic). Nothing written.", f.path, set.Records)
		case f.new == nil:
			if r, ok := recordOf(f.path, string(f.old), set); ok && r.Test {
				return // a test record may be removed
			}
			die("%s: a record is not removed; a correction is a later record (topictree fix <id>). Nothing written.", f.path)
		}
		if why := recordEdit(f.path, f.old, f.new, set); why != "" {
			die("%s: %s. Nothing written.", f.path, why)
		}
	case mode == "add-only" && f.old != nil:
		die("%s lies in %s, whose files are add-only (write: add-only): a file there is added, never changed or removed; write a new file instead. Nothing written.", f.path, folder)
	}
}

// ---- value add on format 3

// valueTarget3 reads value add's first argument on a format-3 store: a list
// field, or a list file by its name (room, room.md) or path (lists/room.md);
// tree says that it names the tree's list file, whose values are the tree's
// (0.8.0's topic add --closed). A file named is given back as file, for the
// write to find the field that reads it once the remote's commits are taken
// in.
func valueTarget3(arg string) (field, file string, tree bool) {
	s := headSettings()
	if arg == "owner" || s.Field(arg) != nil {
		return arg, "", false
	}
	if strings.Contains(arg, "/") {
		// a path names that file: the lists folder must still be the one it
		// names when the write is made
		listsNamed = s.Lists
		if !strings.HasPrefix(filepath.ToSlash(filepath.Clean(arg)), s.Lists) {
			die("%s is no file of this store's lists folder, %s. Nothing written.", arg, s.Lists)
		}
	}
	base := strings.TrimSuffix(strings.TrimPrefix(arg, s.Lists), ".md")
	if len(s.Levels) > 0 && base == s.Levels[0] {
		if strings.Contains(arg, "/") {
			fileNamed = s.Lists + base + ".md" // still the tree's file at the write
		}
		return "", "", true
	}
	if base == "owner" {
		if strings.Contains(arg, "/") {
			fileNamed = s.Lists + "owner.md"
		}
		return "owner", "", false
	}
	if strings.Contains(arg, "/") { // a path: that file, in the lists folder as it is then
		return "", filepath.ToSlash(filepath.Clean(arg)), false
	}
	return "", base + ".md", false
}

// listsNamed is the lists folder a list file named by its path lies in, for
// the write to check once the remote's commits are taken in; "" when no path
// was named.
var listsNamed string

// fileNamed is the tree's or the owner list's file named by its path, for the
// write to check that it is still that list's file; "" otherwise.
var fileNamed string

// listsStill refuses a write whose list file was named by its path in a lists
// folder the store no longer has.
func listsStill(s *Settings) {
	if listsNamed != "" && s.Lists != listsNamed {
		die("the list file named lies in %s, and this store's lists folder is %s now. Nothing written.", listsNamed, s.Lists)
	}
}

// treeStill refuses a write to the tree's list file named by its path when
// the tree now reads another file.
func treeStill(s *Settings) {
	listsStill(s)
	if fileNamed != "" && fileNamed != s.Lists+"owner.md" && (len(s.Levels) == 0 || s.Lists+s.Levels[0]+".md" != fileNamed) {
		die("%s is no longer the file of the topic tree's list (the store's settings changed meanwhile). Nothing written.", fileNamed)
	}
}

// fieldReading gives the list field that reads a list file, "" for none.
func fieldReading(s *Settings, file string) string {
	for _, f := range s.Fields {
		if f.Type == "list" && f.ListFile() == file {
			return f.Name
		}
	}
	return ""
}

// builtinDropped says why a settings change may not take a built-in folder's
// paths entry away: the folder still holds files after the change, as the
// tree given holds it; "" when it may. Only
// settings without format: 3 give no folders to compare: their own problem
// (format-not3) is told instead.
func builtinDropped(before, after *Settings, base source) string {
	if before.NotFormat3 || after.NotFormat3 {
		return ""
	}
	for _, x := range []struct{ was, is, what string }{
		{before.Records, after.Records, "the records folder"},
		{before.Pages, after.Pages, "the topic-pages folder"},
		{before.Lists, after.Lists, "the lists folder"},
		{before.Tasks, after.Tasks, "the task folder"},
	} {
		if x.was == "" || x.was == x.is {
			continue
		}
		if ents, _ := base.entries(strings.TrimSuffix(x.was, "/")); len(ents) > 0 {
			return fmt.Sprintf("the change takes away the paths entry of %s, %s, while it still holds files: its files would no longer be read as what they are; move them out first, or keep the entry", x.was, x.what)
		}
	}
	return ""
}

// recordAddOnly says whether a path is a record held add-only: under
// records/ in format 2; in format 3 in the records folder paths gives,
// unless that folder is set write: edit. A merge keeps such records
// as their parents have them.
func (s *Settings) recordAddOnly(p string) bool {
	if !s.inRecords(p) {
		return false
	}
	m, _ := s.mode3(p)
	return m == "add-only"
}

// inPages says whether a path lies in the topic-pages folder: pages/ in
// format 2, the folder paths gives the page kind in format 3 (none where the
// store gives none).
func (s *Settings) inPages(p string) bool {
	return s.Pages != "" && strings.HasPrefix(p, s.Pages) && strings.HasSuffix(p, ".md")
}

// ---- the store folder's index around a write

// entry3 is a path as git holds it in the index or a tree: its mode and blob,
// or absent.
type entry3 struct{ mode, blob string }

// indexEntry3 is a path in the store folder's index; absent when the index
// holds none (a staged removal among them).
func indexEntry3(p string) entry3 { return indexEntryIn3("", p) }

// indexEntryIn3 is a path in an index file ("" for the store folder's own).
func indexEntryIn3(file, p string) entry3 {
	env := []string{literal3} // the path as it is, never a pattern
	if file != "" {
		env = append(env, "GIT_INDEX_FILE="+file)
	}
	out, _, err := gitCmdEnv(0, nil, env, "ls-files", "-s", "--", p)
	if f := strings.Fields(out); err == nil && len(f) >= 2 {
		return entry3{f[0], f[1]}
	}
	return entry3{}
}

// literal3 makes git read the paths it is given as they are: a file named
// note-*.txt is that file, not a pattern.
const literal3 = "GIT_LITERAL_PATHSPECS=1"

// treeEntry3 is a path in a commit's tree; absent when it holds none.
func treeEntry3(rev, p string) entry3 {
	out, _, err := gitCmdEnv(0, nil, []string{literal3}, "ls-tree", rev, "--", p)
	if f := strings.Fields(out); err == nil && len(f) >= 3 {
		return entry3{f[0], f[2]}
	}
	return entry3{}
}

// asStaged3 is a file's bytes as git would stage them at that path (its
// attributes and filters, line endings among them), never written to the
// object store.
func asStaged3(p string, data []byte, exec bool) entry3 {
	out, _, err := gitCmd(0, data, "hash-object", "--path="+p, "--stdin")
	if err != nil {
		return entry3{"?", "?"}
	}
	mode := "100644"
	if exec {
		mode = "100755"
	}
	return entry3{mode, strings.TrimSpace(out)}
}

// workingEntry3 is the file in the store folder as git would stage it now.
func workingEntry3(p string) entry3 {
	fi, err := os.Lstat(filepath.Join(st.copy, filepath.FromSlash(p)))
	if err != nil {
		return entry3{}
	}
	b, err := os.ReadFile(filepath.Join(st.copy, filepath.FromSlash(p)))
	if err != nil {
		return entry3{"?", "?"}
	}
	return asStaged3(p, b, fi.Mode()&0o111 != 0)
}

// stagedApart3 stops a check-in before anything is prepared when a path it
// takes holds a change staged by hand that is neither HEAD's version nor the
// file as it stands (a content, a mode, a removal): the check-in commits the
// file, and the staged change would be lost. commitOnHead holds the same at
// the commit, for what changes meanwhile.
func stagedApart3(kept []keptFile) {
	for _, k := range kept {
		idx := indexEntry3(k.path)
		head := treeEntry3("HEAD", k.path)
		if idx == head {
			continue // nothing staged on this path
		}
		if head.mode == "040000" {
			continue // a folder in HEAD: the check-in's own folder check refuses it (dn40)
		}
		now := entry3{}
		if k.has {
			now = asStaged3(k.path, k.data, k.exec)
		}
		if idx == now {
			continue // the change staged is the file as it stands
		}
		die("%s holds a change staged by hand (%s) that is neither the committed version nor the file as it stands, and the check-in would drop it: unstage it (git --literal-pathspecs -C %s restore --staged -- %s) or check that version in first. Nothing written.", k.path, stagedWhat(idx, treeEntry3("HEAD", k.path)), st.copy, shellWords([]string{k.path}))
	}
}

// stagedWhat names what is staged on a path against HEAD.
func stagedWhat(idx, head entry3) string {
	switch {
	case idx == entry3{}:
		return "its removal"
	case head == entry3{}:
		return "a new file"
	case idx.blob == head.blob:
		return "a mode " + idx.mode
	}
	return "another version"
}

// indexHolds3 stops a format-3 write before the branch moves when the store
// folder's index cannot take the write's files afterwards: git's index is
// locked (another git at work, or one that stopped and left the lock), or a
// path the write commits holds a change staged by hand that is neither HEAD's
// nor what the write commits, nor the file as it stands where the write
// commits that file normalized; updating the index would drop it. A change
// staged by hand on another path stays staged and out of the commit.
func indexHolds3(head string, blobs map[string]string, mode func(string) string, file string) error {
	var paths []string
	for p := range blobs {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		idx, was := indexEntryIn3(file, p), treeEntry3(head, p)
		target := entry3{}
		if blobs[p] != "" {
			target = entry3{mode(p), blobs[p]}
		}
		if idx == was || idx == target {
			continue
		}
		if now := workingEntry3(p); idx == now && now != (entry3{}) && blobs[p] != "" && idx.mode == mode(p) {
			// (a mode staged apart from the one the write commits stays a change apart)
			// git staged the file as it stands (its filters, line endings): kept
			// when the write commits that file, as it is or normalized; a newer
			// file than the one the write commits is a change apart
			b, err1 := os.ReadFile(filepath.Join(st.copy, filepath.FromSlash(p)))
			committed, _, err2 := gitCmd(0, nil, "cat-file", "blob", blobs[p])
			if err1 == nil && err2 == nil && (string(b) == committed || normalizeText(b) == committed) {
				continue
			}
		}
		what := stagedWhat(idx, was)
		if idx.blob == target.blob && idx.mode != target.mode {
			what = "a mode " + idx.mode
		}
		return fmt.Errorf("%s holds a change staged by hand (%s) that is neither the committed version nor the one this write commits, and the write would drop it: unstage it (git --literal-pathspecs -C %s restore --staged -- %s) or check that version in first", p, what, st.copy, shellWords([]string{p}))
	}
	return nil
}

// indexLock3 is the refusal while git's index in the store folder is locked.
func indexLock3() error {
	lock := filepath.Join(st.gitDir, "index.lock")
	if _, err := os.Lstat(lock); err == nil {
		return fmt.Errorf("git's index in the store folder is locked (%s): another git is at work there, or one stopped and left the lock; nothing is written until it is gone", lock)
	}
	return nil
}

// ---- a new page's values under their present names

// presentNames writes each value of a list field in a new page's frontmatter
// under its present name, with presentName's note, and refuses a retired one:
// the values a template brings as well as those --set gives. A value as one line, a flow list
// or a block list.
func presentNames(sto *Store, k *PageKind, content string, notes *[]string) string {
	lines := strings.Split(content, "\n")
	head, _, closed, has := frontmatterLines(lines)
	if !has || !closed {
		return content
	}
	listed := map[string]bool{"owner": k.Name == sto.Settings.TodoKind}
	for _, f := range pageFields(k, sto.Settings) {
		if f.Type == "list" {
			listed[f.Name] = true
		}
	}
	key := ""
	for i := range head {
		l := lines[1+i]
		if l != "" && l[0] != ' ' && l[0] != '\t' && l[0] != '-' && l[0] != '#' {
			var v string
			key, v, _ = strings.Cut(l, ":")
			key = strings.Trim(strings.TrimSpace(key), `"'`) // a key in quotes is the same key
			// a comment after the value, a flow list's too
			v, comment := cutComment(strings.TrimSpace(v))
			if !listed[key] || v == "" {
				continue
			}
			if strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]") {
				var out []string
				for _, x := range strings.Split(v[1:len(v)-1], ",") {
					if x = yamlText3(strings.TrimSpace(x)); x != "" {
						out = append(out, presentName(sto, key, x, notes))
					}
				}
				lines[1+i] = key + ": [" + strings.Join(out, ", ") + "]" + comment
			} else {
				if v != "" && !strings.ContainsAny(v, "#{|>&*!%@`") {
					if now := presentName(sto, key, yamlText3(v), notes); now != yamlText3(v) {
						lines[1+i] = key + ": " + now + comment
					}
				}
			}
			continue
		}
		if t := strings.TrimSpace(l); listed[key] && strings.HasPrefix(t, "- ") {
			v, comment := cutComment(strings.TrimSpace(t[2:]))
			v = yamlText3(v)
			if now := presentName(sto, key, v, notes); now != v {
				lines[1+i] = l[:strings.Index(l, "-")] + "- " + now + comment
			}
		}
	}
	out := strings.Join(lines, "\n")
	// As YAML reads the result, every value under its present name: a form
	// the lines above do not take (a flow list over several lines) is told
	// by its value.
	if m, ok := frontmatterTexts3(out); ok {
		for key := range listed {
			for _, v := range m[key] {
				var ignored []string
				if now := presentName(sto, key, v, &ignored); now != v {
					die("%s: '%s' is now '%s'; write the template's value on one line, under its present name. Nothing written.", key, v, now)
				}
			}
		}
	}
	return out
}

// addOnly3 says whether a path lies in a format-3 folder set add-only.
func addOnly3(s *Settings, p string) bool {
	_, ao := addOnlyOf(p, s)
	return ao
}

// frozenRenames3 pairs a commit's removals of archived files with its added
// files, one to one: those with the same bytes first, then those with the same
// body, so that a rename or a move, which keeps an archived body,
// is told from a removal beside it. It gives the
// removed paths that are renames.
func frozenRenames3(b *brought, set *Settings) map[string]bool {
	type file struct {
		path   string
		data   []byte
		frozen bool
	}
	var gone, added []file
	for _, e := range b.changes {
		switch {
		case e.status == "D":
			// every removal: an ordinary file's rename takes its own added file
			// first, never lending it to an archived removal
			if d, err := b.before.bytes(e.path); err == nil {
				gone = append(gone, file{e.path, d, set.archived(e.path)})
			}
		case e.status == "A":
			if d, err := b.after.bytes(e.path); err == nil {
				added = append(added, file{e.path, d, false})
			}
		}
	}
	out, used, paired := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for pass, same := range []func(g, a file) bool{
		func(g, a file) bool { return normalizeText(g.data) == normalizeText(a.data) },
		func(g, a file) bool { return archiveBody(g.path, g.data) == archiveBody(a.path, a.data) },
	} {
		for _, g := range gone {
			if paired[g.path] || (pass > 0 && !g.frozen) {
				continue // the body pass is the archive's alone
			}
			for _, a := range added {
				if !used[a.path] && same(g, a) {
					paired[g.path], used[a.path] = true, true
					out[g.path] = g.frozen
					break
				}
			}
		}
	}
	return out
}

// noRecords3 refuses a write that makes a record in a format-3 store that
// gives no records folder: a record command, or a topic page's check-in,
// whose change record is one.
func noRecords3() {
	die("this store has no records folder, so it holds no records: give one a line in %s's paths ('records/': {kind: record}) and check it in with topictree checkin %s, which the user confirms. Nothing written.", settingsFile, settingsFile)
}

// namedPath says whether a path is one of the paths a command names, or lies
// in a folder it names.
func namedPath(p string, named []string) bool {
	for _, n := range named {
		n = strings.TrimSuffix(filepath.ToSlash(filepath.Clean(n)), "/")
		if p == n || strings.HasPrefix(p, n+"/") {
			return true
		}
	}
	return false
}

// touchesList says whether a change touches a file of the lists folder.
func touchesList(changes []nameStatus, s *Settings) bool {
	for _, e := range changes {
		if s.listPath(e.path) {
			return true
		}
	}
	return false
}

// stagedApartWorktree3 stops a worktree's commit, nothing staged or
// committed, when a path it would stage holds a change staged by hand and a
// newer one in the folder: staging the folder's version would drop it.
func stagedApartWorktree3(w wtree, paths []string) {
	out, _ := git(append([]string{"status", "--porcelain", "--no-renames", "--untracked-files=no", "-z", "--"}, paths...)...)
	var apart []string
	for _, e := range strings.Split(out, "\x00") {
		switch {
		case len(e) <= 3:
		case e[0] == 'U' || e[1] == 'U' || e[:2] == "AA" || e[:2] == "DD":
			// a conflict git records, which the merge's resolution stages
		case e[0] != ' ' && e[0] != '?' && e[1] != ' ':
			apart = append(apart, e[3:])
		case e[0] == 'D' && lexists3(filepath.Join(w.path, filepath.FromSlash(e[3:]))):
			apart = append(apart, e[3:]) // a removal staged by hand, the file made again in the folder
		}
	}
	if len(apart) > 0 {
		die("worktree %s holds a change staged by hand and a newer one in the folder on %s: committing would stage the newer one and drop the first: unstage it (git -C %s restore --staged -- <path>) or stage the version meant. Nothing committed.", w.name, strings.Join(apart, ", "), w.path)
	}
}

// holdsMarkdown says whether a folder holds a .md file, at any depth, as the
// source reads it.
func holdsMarkdown(dir string) bool {
	ents, _ := src.entries(dir)
	for _, e := range ents {
		switch {
		case strings.HasPrefix(e.name, "."):
		case e.kind == "dir":
			if holdsMarkdown(dir + "/" + e.name) {
				return true
			}
		case strings.HasSuffix(e.name, ".md"):
			return true
		}
	}
	return false
}

// heldIndex3 is git's index lock as a format-3 write holds it (git's own
// way): the lock file stands while the write works on a copy of the index
// beside it, which takes the index's place once the commit is made; the
// index itself is never touched before then, so a refusal leaves it as it
// was.
type heldIndex3 struct {
	index string // the index file
	lock  string // index.lock
	work  string // the copy the write reads and updates; absent for an index git has none of
	dir   string // the folder whose index it is: the store folder, or a worktree
	env   bool   // GIT_INDEX_FILE names the copy for every git call meanwhile (a worktree's commit)
	done  bool
	mu    sync.Mutex
	stop  func() // the signals let go
}

// lockedText is the refusal while an index lock stands.
func lockedText(lock string) error {
	return fmt.Errorf("git's index is locked (%s): another git is at work there, or one stopped and left the lock; nothing is written until it is gone", lock)
}

// holdIndex3 takes git's lock of an index file: refused while another git
// holds it, or one that stopped left it.
func holdIndex3(index string) (*heldIndex3, error) {
	lock := index + ".lock"
	f, err := os.OpenFile(lock, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if os.IsExist(err) {
			return nil, lockedText(lock) // a link that leads nowhere too
		}
		return nil, fmt.Errorf("cannot take git's index lock (%s): %v", lock, err)
	}
	_ = f.Close()
	h := &heldIndex3{index: index, lock: lock, work: index + ".topictree", dir: st.copy, stop: func() {}}
	_ = os.Remove(h.work)
	h.watch()
	if err := copyIndex3(index, h.work); err != nil {
		h.release()
		return nil, fmt.Errorf("cannot copy git's index (%s): %v", index, err)
	}
	return h, nil
}

// copyIndex3 copies an index file with its mode; nothing where git has no
// index (an empty one, as git reads it).
func copyIndex3(from, to string) error {
	fi, err := os.Stat(from)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	b, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return os.WriteFile(to, b, fi.Mode().Perm())
}

// prepare writes the write's paths into the copy, before the branch moves: a
// path the index cannot take refuses the write, nothing committed.
func (h *heldIndex3) prepare(paths []string, blobs map[string]string, mode func(string) string) error {
	env := []string{"GIT_INDEX_FILE=" + h.work}
	for _, p := range paths {
		args := []string{"update-index", "--add", "--cacheinfo", mode(p) + "," + blobs[p] + "," + p}
		if blobs[p] == "" {
			args = []string{"update-index", "--force-remove", "--", p}
		}
		if _, errOut, err := gitCmdEnv(0, nil, env, args...); err != nil {
			return fmt.Errorf("git's index cannot take %s as this write commits it (%s): what is staged there stays as it is", p, gitrun.FirstLine(errOut, err))
		}
	}
	return nil
}

// install puts the copy in the index's place and gives the lock back.
func (h *heldIndex3) install(paths []string) {
	h.mu.Lock() // an interruption waits for the rename
	defer h.mu.Unlock()
	if h.done {
		return
	}
	if h.env {
		_ = os.Unsetenv("GIT_INDEX_FILE")
	}
	why := ""
	if _, err := os.Stat(h.work); err != nil {
		why = "its copy is gone" // a hook took it: the index stays as it was
	} else if err := os.Rename(h.work, h.index); err != nil {
		_ = os.Remove(h.work)
		why = err.Error()
	}
	if why != "" {
		repair := fmt.Sprintf("git --literal-pathspecs -C %s reset -q -- %s puts those paths right", h.dir, shellWords(paths)) // the paths as they are
		if len(paths) == 0 {
			// never a reset of the whole index, which would drop what is staged
			repair = fmt.Sprintf("git -C %s status shows what the index holds against the commit", h.dir)
		}
		say("warning: committed, but git's index could not take the commit (%s); %s. Tell the user.", why, repair)
	}
	_ = os.Remove(h.lock)
	h.done = true
	h.stop()
}

// holdWorktree3 holds a format-3 worktree's index for its commit: every git
// call works on the copy until install or release.
func holdWorktree3(w wtree) *heldIndex3 {
	h, err := holdIndex3(gitPath("index"))
	if err != nil {
		die("%v. Nothing committed.", err)
	}
	h.dir, h.env = w.path, true
	_ = os.Setenv("GIT_INDEX_FILE", h.work)
	return h
}

// release gives the lock back, the index as it was, where the write did not
// install its copy.
func (h *heldIndex3) release() {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.drop()
	h.stop()
}

func (h *heldIndex3) drop() {
	if h.env {
		_ = os.Unsetenv("GIT_INDEX_FILE")
	}
	if !h.done {
		_ = os.Remove(h.work)
		_ = os.Remove(h.lock)
		h.done = true
	}
}

// watch gives the lock back when the write is interrupted (Ctrl-C, a
// terminal closed, a TERM), as git does with its own locks; a write killed
// outright leaves it, as git's does, and the next write names it.
func (h *heldIndex3) watch() {
	c := make(chan os.Signal, 1)
	signal.Notify(c, interrupts3...)
	h.stop = func() { signal.Stop(c) }
	go func() {
		sig, ok := <-c
		if !ok {
			return
		}
		h.mu.Lock()
		h.drop()
		h.mu.Unlock()
		os.Exit(exitOnSignal3(sig))
	}()
}

// listLeaves3 says whether a problem a change brings is a value its list
// file no longer lists because the change edits that list file: the page's
// frontmatter as it was, the field reading the same list file on both sides,
// and that file changed. On a worktree's branch such an edit passes and the
// user's merge confirms it; a value the change writes, or a
// field it binds to another list, stays refused.
func (ch *change) listLeaves3(changes []nameStatus, p Problem) bool {
	s, was := ch.set(), ch.before3()
	if p.Code != "rec-list-value" {
		return false
	}
	field, rest, ok := strings.Cut(p.Msg, ": '")
	_, file, ok2 := strings.Cut(rest, "' is not a value of ")
	if !ok || !ok2 {
		return false
	}
	file = strings.TrimSuffix(file, ".")
	if listFileOf(s, field) != file || listFileOf(was, field) != file {
		return false
	}
	edited := false
	for _, e := range changes {
		edited = edited || (e.path == file && e.status == "M")
	}
	if !edited {
		return false
	}
	b, err1 := ch.before.bytes(p.Path)
	a, err2 := ch.after.bytes(p.Path)
	if err1 != nil || err2 != nil {
		return false
	}
	vb, ok1 := frontmatterValue3(b, field)
	va, ok2 := frontmatterValue3(a, field)
	return ok1 && ok2 && vb == va // the field's value as it was, whatever else changed
}

// listFileOf is the list file a field reads, from the store's top folder; ""
// for a field that reads none.
func listFileOf(s *Settings, field string) string {
	if s == nil {
		return ""
	}
	if field == "owner" {
		return s.Lists + "owner.md"
	}
	if f := s.Field(field); f != nil && f.Type == "list" {
		return s.Lists + f.ListFile()
	}
	return ""
}

// frontmatterValue3 is a key's value in a page's frontmatter as YAML reads
// it, written out; false where the frontmatter cannot be read.
func frontmatterValue3(b []byte, key string) (string, bool) {
	m, ok := frontmatterTexts3(normalizeText(b))
	if !ok {
		return "", false
	}
	return strings.Join(m[key], "\x00"), true
}

// frontmatterTexts3 reads a page's frontmatter with YAML, each key's value as
// its scalars' text, as the page reader keeps it (0123 stays 0123, never the
// number): a scalar, or a sequence's items.
func frontmatterTexts3(text string) (map[string][]string, bool) {
	lines := strings.Split(text, "\n")
	head, _, closed, has := frontmatterLines(lines)
	if !has || !closed {
		return nil, false
	}
	var doc yaml.Node
	if yaml.Unmarshal([]byte(strings.Join(head, "\n")), &doc) != nil {
		return nil, false
	}
	out := map[string][]string{}
	if len(doc.Content) == 0 {
		return out, true
	}
	m := doc.Content[0]
	if m.Kind != yaml.MappingNode {
		return nil, false
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Kind != yaml.ScalarNode {
			continue // an alias or another node as a key: the page reader leaves it out
		}
		k, v := m.Content[i].Value, m.Content[i+1]
		if _, seen := out[k]; seen {
			continue // a key written twice: the first, as the page reader reads it
		}
		switch v.Kind {
		case yaml.ScalarNode:
			out[k] = []string{v.Value}
		case yaml.SequenceNode:
			vals := []string{}
			for _, x := range v.Content {
				if x.Kind == yaml.ScalarNode {
					vals = append(vals, x.Value)
				}
			}
			out[k] = vals
		default:
			out[k] = []string{"\x00another form"}
		}
	}
	return out, true
}

// ownPlain3 says whether a file is one of the store's own files in a fixed
// folder of a format-3 store (a file there that is not .md): read by the
// scan as a declared path's file is.
func ownPlain3(p string, s *Settings) bool {
	return !strings.HasSuffix(p, ".md") && !hiddenPath(p) &&
		(inFolder(p, s.Records) || inFolder(p, s.Pages) || inFolder(p, s.Lists))
}

// cutComment parts a YAML value from a comment after it (a # after a blank,
// outside quotes); the comment keeps its blank.
func cutComment(v string) (value, comment string) {
	var quote rune
	for i, r := range v {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'':
			quote = r
		case r == '#' && i > 0 && (v[i-1] == ' ' || v[i-1] == '\t'):
			return strings.TrimRight(v[:i], " \t"), " " + v[i:]
		}
	}
	return v, ""
}

// interrupts3 are the signals that interrupt a write, as git's own locks
// take them.
var interrupts3 = []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP}

// exitOnSignal3 is the exit status a shell gives a command a signal ended.
func exitOnSignal3(sig os.Signal) int {
	if n, ok := sig.(syscall.Signal); ok {
		return 128 + int(n)
	}
	return 130
}

// lexists3 says whether a path stands in the folder, a link that leads
// nowhere included.
func lexists3(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// listLeftNote ends a warning for a value a branch's list edit leaves
// unlisted.
const listLeftNote = " (the list file's change, for the user's merge)"

// listLeft gives those warnings, without the note.
func listLeft(warns []string) []string {
	var out []string
	for _, w := range warns {
		if s, ok := strings.CutSuffix(w, listLeftNote); ok {
			out = append(out, s)
		}
	}
	return out
}

// nested3 says whether a file lies in a subfolder of the pages or lists
// folder (their own walks tell the files right in them).
func nested3(p string, s *Settings) bool {
	for _, f := range []string{s.Pages, s.Lists} {
		if f != "" && inFolder(p, f) && strings.Contains(strings.TrimPrefix(p, f), "/") {
			return true
		}
	}
	return false
}

// yamlText3 is a YAML scalar's text as YAML reads it: a quoted one with its
// escapes read ("h\u0061ll" is hall), a plain one as
// it stands.
func yamlText3(v string) string {
	if strings.HasPrefix(v, `"`) || strings.HasPrefix(v, "'") {
		var x string
		if yaml.Unmarshal([]byte(v), &x) == nil {
			return x
		}
	}
	return strings.Trim(v, `"'`)
}

// nestedList3 says whether a file lies in a subfolder of a format-3 store's
// lists folder, a .md file included: no list reads it, and it is scanned and
// told as the store's own.
func nestedList3(p string, s *Settings) bool {
	return s.Lists != "" && inFolder(p, s.Lists) && strings.Contains(strings.TrimPrefix(p, s.Lists), "/")
}

// branchSettings3 stops a worktree branch's push or pull request while the
// branch's format-3 settings hold a problem that stops writing commands.
func branchSettings3(branch string) {
	if branch == "" {
		return
	}
	if t, err := treeSource("refs/heads/" + branch); err == nil {
		if why := settingsTrouble(settingsAt(t)); why != "" {
			die("%s The branch %s is not pushed. Nothing done.", why, branch)
		}
	}
}
