package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"topictree/internal/gitrun"

	"go.yaml.in/yaml/v3"
)

// The gate: what TopicTree checks of a change, on its own paths only
// (records/, pages/, the lists folder, topictree.yaml). Any other path is the
// store's own file. A change that breaks a rule is refused where TopicTree's
// copy makes or pushes it, and a format problem is refused only when the
// change introduces it. A commit that arrives from the remote is held against
// the rules alone: one that breaks them raises an ALERT and is merged all the
// same, and its format problems go to the repair list.

const zeroSHA = "0000000000000000000000000000000000000000"

// noSource is a source without files.
type noSource struct{}

func (noSource) stat(string) (string, int64)        { return "", 0 }
func (noSource) entries(string) ([]srcEntry, error) { return nil, nil }
func (noSource) bytes(string) ([]byte, error)       { return nil, os.ErrNotExist }
func (noSource) crlfKept(string) bool               { return true }
func (noSource) allFiles() []string                 { return nil }

// settingsAt reads the settings a source holds; without the file, or with one
// that cannot be read, they are the defaults.
func settingsAt(from source) *Settings {
	var s *Settings
	withSource(from, func() { s = loadSettings() })
	return s
}

// recordOf reads one record's text by itself, as it would stand at a path.
func recordOf(path, content string, s *Settings) (*RecordFile, bool) {
	var r *RecordFile
	var ok bool
	withSource(overlay(noSource{}, path, []byte(content)), func() { r, ok = readRecordFile(path, s, nil) })
	return r, ok
}

// settingsTrouble says why a store's format cannot be checked against its
// settings: topictree.yaml is missing, not a plain file, of a newer format,
// without owners, or has a problem that stops writing commands; "" when it
// can be.
func settingsTrouble(s *Settings) string {
	switch {
	case s.NotPlain != "":
		return s.NotPlain + "."
	case s.Missing:
		return "there is no " + settingsFile + "; every store needs one, with owners."
	case s.NewerFormat != "":
		return fmt.Sprintf("%s is of format %s, newer than this topictree understands.", settingsFile, s.NewerFormat)
	case s.NotFormat3:
		return notFormat3Text
	case s.NoOwners:
		return settingsFile + " names no owners."
	}
	if _, _, stops := counts(s.Problems); stops > 0 {
		return stopLine(stops)
	}
	return ""
}

// warnPrefix names who warns: the hooks, or a command of topictree's own
// (the check before the push).
var warnPrefix = "topictree"

// addsSettings: does the change create topictree.yaml (init's commit), or
// repair it (the check-in of a repaired file)? The settings can be used
// after it, so the hooks do not warn that they cannot.
func addsSettings(before, after source) bool {
	b, _ := before.stat(settingsFile)
	a, _ := after.stat(settingsFile)
	if b == "" && a == "file" {
		return true
	}
	return a == "file" && settingsTrouble(settingsAt(after)) == ""
}

// warnSettings is what a hook says, on every commit, while the settings it
// would check the format against cannot be used: the format waits, and the
// rules that need no settings are checked all the same.
func warnSettings(why string) {
	fmt.Fprintf(std.err, "%s: warning: %s The format is not checked until it is fixed (topictree check lists the problems); leaks, add-only records, plain files and conflict markers still are.\n", warnPrefix, why)
}

// rawOwners reads the owners a topictree.yaml names, whatever else it holds:
// for settings that cannot be used, so that the user's own commit is still
// told apart.
func rawOwners(src source) []string {
	b, err := src.bytes(settingsFile)
	if err != nil {
		return nil
	}
	var doc struct {
		Owners []string `yaml:"owners"`
	}
	if yaml.Unmarshal(b, &doc) != nil {
		return nil
	}
	return doc.Owners
}

// unusableAgentCommit is the hooks' refusal of an agent's commit while the
// settings cannot be used.
func unusableAgentCommit(why string) string {
	return fmt.Sprintf("%s An agent's commit is refused while the settings cannot be used: topictree checkin %s checks in a repaired %s, which the user confirms; anything else waits until it loads", strings.TrimSpace(why), settingsFile, settingsFile)
}

// fixedPath says whether a path lies in the places that are TopicTree's
// whatever a store declares: records/, pages/, the lists folder and
// topictree.yaml.
func fixedPath(p string, s *Settings) bool {
	return p == settingsFile || inFolder(p, s.Records) || inFolder(p, s.Pages) || inFolder(p, s.Lists)
}

// ownPath says whether a path is one of TopicTree's own: a fixed place, a
// path declared in paths that is read, or a page kind's file. from holds the
// file, nil when only the path can be looked at: in a store with a kind key a
// Markdown file's frontmatter says whether it is a page.
func ownPath(p string, s *Settings, from source) bool {
	switch {
	case fixedPath(p, s):
		return true
	case s.Unread(p) || hiddenPath(p): // a hidden file is the store's own, as check reads it
		return false
	}
	return declaredPath(p, s) || pageFileAt(p, s, from)
}

// declaredPath says whether a paths entry covers a path.
func declaredPath(p string, s *Settings) bool {
	for _, r := range s.Paths {
		if r.Path == p || (strings.HasSuffix(r.Path, "/") && strings.HasPrefix(p, r.Path)) {
			return true
		}
	}
	return false
}

// pageFileAt says whether a file is a page kind's: one in a page kind's
// folder; in a store with a kind key, outside every such folder, a
// file whose key names a kind.
func pageFileAt(p string, s *Settings, from source) bool {
	if len(s.Kinds) == 0 || !pageCandidate(p, s) {
		return false
	}
	if kindAt(p, s) != nil {
		return true
	}
	if s.KindKey == "" || from == nil {
		return false
	}
	b, err := from.bytes(p)
	if err != nil || len(b) > maxPageSize {
		return false
	}
	if v, plain := kindValueOf(p, normalizeText(b), s.KindKey); plain {
		return s.kindByValue(v) != nil
	}
	return false
}

// kindValueOf reads the value a page's frontmatter holds under the store's
// kind key, as the page reader does: from the YAML, or, where the frontmatter
// cannot be read, from a line of its own; plain is false when it holds no
// single value.
func kindValueOf(p, text, key string) (v string, plain bool) {
	head, _, closed, has := frontmatterLines(strings.Split(text, "\n"))
	if !has {
		return "", false
	}
	// The line-break characters read as blanks, as readPage reads them, so
	// that the hook and the reader take a page for one kind.
	head = append([]string{}, head...)
	for i := range head {
		for _, ch := range lineBreakChars {
			head[i] = strings.ReplaceAll(head[i], ch, " ")
		}
	}
	r := &RecordFile{Path: p, Header: map[string]*headerValue{}, page: true}
	if !closed || !r.header(strings.Join(head, "\n")+"\n") {
		return keyLine(head, key)
	}
	if hv := r.Header[key]; hv != nil && hv.Shape == "a single value" && !hv.Empty {
		return hv.Text, true
	}
	return "", false
}

// flagged is a line of a file that looks like a key, a password or personal
// data of a kind the store refuses there.
type flagged struct {
	line  int // from 1
	kind  string
	text  string
	words bool // the line stands in a decision's Words section
}

// leakLines lists the lines of a file of TopicTree's own that look like a key,
// a password or personal data, except what the store's settings let through
// and what a decision's allow: names in its Words. allowing says whether the
// file is a decision with an allow: key.
func leakLines(path, content string, s *Settings) (out []flagged, allowing bool) {
	pass := passes(s)
	mail := map[int]bool{}
	var words map[string]bool
	var ownLines map[int]bool // refuse.add's entries, which its own patterns do not check
	var ownLabels []string
	switch {
	case path == settingsFile:
		// The e-mail pattern does not apply to owners and author.email; a file
		// that cannot be read as YAML does not say which lines those are.
		own := settingsAt(overlay(noSource{}, settingsFile, []byte(content)))
		ownLines, ownLabels = own.RefuseLines, patternLabels(own.RefuseAdd)
		if mail = own.MailLines; own.Broken {
			pass = with(pass, "e-mail address")
		}
	case s.inRecords(path):
		if r, ok := recordOf(path, content, s); ok && r.Kind == "decision" && len(r.lists["allow"]) > 0 {
			words = with(pass, r.lists["allow"]...)
		}
	}
	header, inWords := 0, false
	for i, line := range strings.Split(strings.ReplaceAll(content, "\r", ""), "\n") {
		switch {
		case i == 0 && line == "---":
			header = 1
		case header == 1 && line == "---":
			header = 2
		case header == 2 && strings.HasPrefix(line, "## "):
			inWords = strings.TrimSpace(line[3:]) == "Words"
		}
		allowed := pass
		switch {
		case mail[i+1]:
			allowed = with(pass, "e-mail address")
		case inWords && words != nil:
			allowed = words
		}
		if ownLines[i+1] {
			allowed = with(allowed, ownLabels...)
		}
		if k := lineKind(line, allowed); k != "" {
			out = append(out, flagged{line: i + 1, kind: k, text: line, words: inWords})
		}
	}
	return out, words != nil
}

// ruleFinding holds a file of TopicTree's own against the rules that need no
// format: where a page goes and how it starts, no git conflict marker, and
// nothing that looks like a key, a password or personal data, except what the
// store's settings let through and what a decision's allow: names in its
// Words. kind names the rule broken: page-rule, conflict or leak.
func ruleFinding(path, content string, s *Settings) (kind string, err error) {
	if s.Pages != "" && strings.HasPrefix(path, s.Pages) && strings.HasSuffix(path, ".md") { // the folder paths gives, its .md files alone
		rest := path[len(s.Pages):]
		if strings.Contains(rest, "/") {
			return "page-rule", fmt.Errorf("%s: no subfolders under %s", path, s.Pages)
		}
		if !strings.HasSuffix(rest, ".md") || !slugOK(strings.TrimSuffix(rest, ".md")) {
			return "page-rule", fmt.Errorf("%s: the file name must be a topic's name", path)
		}
		first, _, _ := strings.Cut(strings.ReplaceAll(content, "\r", ""), "\n")
		if !strings.HasPrefix(first, "# ") || strings.TrimSpace(first[2:]) == "" {
			return "page-rule", fmt.Errorf("%s: a page starts with '# <title>'", path)
		}
	}
	if n := conflictMarker(content); n > 0 {
		return "conflict", fmt.Errorf("%s: line %d is a git conflict marker; resolve the conflict first", path, n)
	}
	if bad, allowing := leakLines(path, content, s); len(bad) > 0 {
		if allowing {
			return "leak", fmt.Errorf("%s: line %d looks like %s; outside the Words section, or of a kind allow: does not name, nothing that looks like a key, password or personal contact detail may be written", path, bad[0].line, aKind(bad[0].kind))
		}
		return "leak", fmt.Errorf("%s: line %d looks like %s; nothing that looks like a key, password or personal contact detail may be written", path, bad[0].line, aKind(bad[0].kind))
	}
	return "", nil
}

// ruleBreak is ruleFinding's error alone.
func ruleBreak(path, content string, s *Settings) error {
	_, err := ruleFinding(path, content, s)
	return err
}

// pageCheck is ruleBreak for a topic page about to be checked in.
func pageCheck(path, content string, s *Settings) error {
	if s == nil {
		s = loadSettings()
	}
	return ruleBreak(path, content, s)
}

type nameStatus struct{ status, path, mode, oldSHA, newSHA string }

// parseNameStatusZ reads `git diff --name-status --no-renames -z` output.
func parseNameStatusZ(out string) []nameStatus {
	var r []nameStatus
	parts := strings.Split(out, "\x00")
	for i := 0; i+1 < len(parts); i += 2 {
		if parts[i] == "" {
			break
		}
		r = append(r, nameStatus{status: parts[i][:1], path: parts[i+1]})
	}
	return r
}

// parseRawZ reads `git diff --raw --no-renames --no-abbrev -z` (or diff-tree)
// output, one ":<old mode> <new mode> <old id> <new id> <status>" and one path
// per file; mode is the new one.
func parseRawZ(out string) []nameStatus {
	var r []nameStatus
	parts := strings.Split(out, "\x00")
	for i := 0; i+1 < len(parts); i += 2 {
		meta := strings.TrimLeft(parts[i], "\n")
		if !strings.HasPrefix(meta, ":") {
			break
		}
		f := strings.Fields(meta[1:])
		if len(f) < 5 || f[4] == "" {
			break
		}
		r = append(r, nameStatus{status: f[4][:1], path: parts[i+1], mode: f[1], oldSHA: f[2], newSHA: f[3]})
	}
	return r
}

// change is one side of what the gate looks at: the files before and after,
// each read as a store only when a check needs that.
type change struct {
	before, after  source
	sBefore        *Store
	sAfter         *Store
	settings       *Settings // after the change
	settingsBefore *Settings
	bare           *[]bareClose // format 3: the tasks the change closes without an entry, once found
	scoped         *changeScope // the scoped check's sides and affected set, once asked; nil for the whole store
	scopeAsked     bool
	whole          bool // the stores are read whole (a branch's check)
}

// changeScope is what the scoped check reads of a change (scoped.go).
type changeScope struct {
	b, a *scopeSide
	set  []string // the affected files
}

// scope gives the scoped check of the change, nil when it cannot be made: the
// stores are then read whole.
func (ch *change) scope() *changeScope {
	if ch.scopeAsked {
		return ch.scoped
	}
	ch.scopeAsked = true
	if ch.whole {
		return nil
	}
	changed, ok := changedBetween(ch.before, ch.after)
	if !ok {
		return nil
	}
	b, a := sidesOf(ch.before, ch.after, changed)
	if b == nil {
		return nil
	}
	set, ok := affected(b, a, changed)
	if !ok {
		return nil
	}
	ch.scoped = &changeScope{b: b, a: a, set: set}
	return ch.scoped
}

// problemsBefore and problemsAfter are the problems the change's check
// compares: of the affected files, or of the whole store.
func (ch *change) problemsBefore() []Problem {
	if sc := ch.scope(); sc != nil {
		return scopedProblems(ch.storeBefore().Problems, sc.set)
	}
	return ch.storeBefore().Problems
}

func (ch *change) problemsAfter() []Problem {
	if sc := ch.scope(); sc != nil {
		return scopedProblems(ch.storeAfter().Problems, sc.set)
	}
	return ch.storeAfter().Problems
}

func (ch *change) set() *Settings {
	if ch.settings == nil {
		ch.settings = settingsAt(ch.after)
	}
	return ch.settings
}

// storeBefore and storeAfter are the store before and after the change: read
// over the affected files and what they concern where the scoped check can be
// made (exact for the changed files, which is what is asked of them), else
// whole.
func (ch *change) storeBefore() *Store {
	if ch.sBefore == nil {
		if sc := ch.scope(); sc != nil {
			ch.sBefore = sc.b.store(sc.set)
		} else {
			ch.sBefore = loadStore(ch.before)
		}
	}
	return ch.sBefore
}

func (ch *change) storeAfter() *Store {
	if ch.sAfter == nil {
		if sc := ch.scope(); sc != nil {
			ch.sAfter = sc.a.store(sc.set)
		} else {
			ch.sAfter = loadStore(ch.after)
		}
	}
	return ch.sAfter
}

func textOf(from source, path string) string {
	b, err := from.bytes(path)
	if err != nil {
		return ""
	}
	return string(b)
}

// problemsAt lists a store's problems in one file.
func problemsAt(sto *Store, path string) []Problem {
	var out []Problem
	for _, p := range sto.Problems {
		if p.Path == path {
			out = append(out, p)
		}
	}
	return out
}

// The problems of a record's text; every other problem of a record is its
// header's, or of where the file stands.
var textProblems = []string{"rec-no-text", "rec-no-statement", "rec-sections", "rec-topic-lines"}

// splitRecord gives a record file's header and text as written, and where
// the text starts.
func splitRecord(content string) (head, body string, bodyLine int) {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	if len(lines) == 0 || strings.TrimRight(lines[0], " \t") != "---" {
		return "", content, 1
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimRight(lines[i], " \t") == "---" {
			return strings.Join(lines[:i+1], "\n"), strings.Join(lines[i+1:], "\n"), i + 2
		}
	}
	return content, "", len(lines) + 1
}

// wordsOf gives a decision's Words section as written.
func wordsOf(body string) string {
	var out []string
	in := false
	for _, l := range strings.Split(body, "\n") {
		if strings.HasPrefix(l, "## ") {
			in = strings.TrimSpace(l[3:]) == "Words"
			continue
		}
		if in {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// The problems of where a record file stands: its folder, its name.
var placeProblems = []string{"rec-folder", "rec-id-file"}

// repairBreak says which part of a record a repair changes that it may not:
// "" when nothing but the part that had the problem changed; else
// header, text or words, with the line of the old file where that part first
// differs. Both versions are compared normalized (LF, no byte order mark,
// NFC), so normalizing changes no part, and a record that only needed
// normalizing may change in nothing else. A header that was not closed is the
// header up to where the new version closes it; the rest was the text.
func repairBreak(had []Problem, oldText, newText string) (part string, line int) {
	oldHead, oldBody, bodyLine := splitRecord(oldText)
	newHead, newBody, _ := splitRecord(newText)
	if oldBody == "" && oldHead == oldText && newBody != "" && strings.HasSuffix(oldText, "\n"+newBody) {
		oldHead, oldBody = strings.TrimSuffix(oldText, "\n"+newBody), newBody
	}
	headBad, textBad := false, false
	for _, p := range had {
		switch {
		case p.Code == "normalize" || contains(placeProblems, p.Code):
			// frees no part: normalized, the two versions must agree there; a
			// problem of where the file stands is repaired by moving it
		case contains(textProblems, p.Code) || (strings.HasPrefix(p.Code, "rule-") && p.Line >= bodyLine):
			textBad = true
		default:
			headBad = true
		}
	}
	switch {
	case oldHead != newHead && !headBad:
		return "header", firstDiffering(oldHead, newHead)
	case oldBody != newBody && !textBad:
		return "text", bodyLine - 1 + firstDiffering(oldBody, newBody)
	}
	if w := wordsOf(oldBody); strings.TrimSpace(w) != "" && w != wordsOf(newBody) {
		return "words", 0
	}
	return "", 0
}

// repairs says whether a change of a record is a repair: the record
// had a problem before and has none after, nothing but the part that had the
// problem changed, and a decision's Words stayed as they were.
func (ch *change) repairs(path string) bool {
	had := problemsAt(ch.storeBefore(), path)
	if len(had) == 0 || len(problemsAt(ch.storeAfter(), path)) > 0 {
		return false
	}
	part, _ := repairBreak(had, normalizeText([]byte(textOf(ch.before, path))), normalizeText([]byte(textOf(ch.after, path))))
	return part == ""
}

// wasRecord says whether a file under records/ could be read as a record.
func (ch *change) wasRecord(path string) (r *RecordFile, ok bool) {
	return recordOf(path, textOf(ch.before, path), ch.set())
}

// hold says how a commit's changes are held: whose commit it is, where
// it is made and how it is looked at.
type hold struct {
	user      bool   // the user's commit: routes pass, and most breaks are warned of
	onBranch  bool   // on a branch that is not the configured one (a worktree's)
	confirmed bool   // TopicTree's own commit call says the user confirmed the write
	own       bool   // TopicTree's own commit: its command checked the routes, stating its own operation
	objects   bool   // a commit looked at as an object: before a push, in the branch check
	push      bool   // before the store folder's push: what needs a confirmation is not asked again
	branch    string // the configured branch
	history   string // the revision whose history holds a record's earlier versions
}

// lenient: may a repair, a restore, the removal of a file that was no record
// and a record's move pass on their measurable conditions? They need the
// user's confirmation on the configured branch, which TopicTree's confirmed
// commit carries; on a worktree's branch the user's merge gives it; before a
// push and in a branch's check the conditions are all that can be read.
func (hd hold) lenient() bool { return hd.user || hd.objects || hd.onBranch || hd.confirmed }

// finding is one file's break of a rule: not-plain, add-only, settings-deleted,
// unexpected, unreadable, page-rule, conflict or leak.
type finding struct {
	kind string
	err  error
}

// refusedFor says whether a finding refuses the commit: a leak and a deleted
// topictree.yaml for everyone, anything else for an agent only; the user is
// warned.
func (f *finding) refusedFor(hd hold) bool {
	return !hd.user || f.kind == "leak" || f.kind == "settings-deleted"
}

// restores says whether a record's new content, normalized, equals an earlier
// version of that path: then the change puts the record back.
func (ch *change) restores(path, history string) bool {
	if history == "" {
		return false
	}
	now, err := ch.after.bytes(path)
	if err != nil {
		return false
	}
	want := normalizeText(now)
	list, err := git("rev-list", history, "--", path)
	if err != nil {
		return false
	}
	for _, c := range strings.Fields(list) {
		out, _, err := gitCmd(0, nil, "cat-file", "-p", c+":"+path)
		if err == nil && normalizeText([]byte(out)) == want {
			return true
		}
	}
	return false
}

// fileChange checks one changed file. Only plain files belong on TopicTree's
// paths; records are add-only, except that a record marked test: yes may be
// removed, and that a repair or a restore may change a record, a file that
// was no record may go and a record may move to where it belongs, where the
// hold is lenient; topictree.yaml may not be deleted; what is added or changed
// passes the rules.
func (ch *change) fileChange(e nameStatus, all []nameStatus, hd hold) *finding {
	s := ch.set()
	if !ch.own(e) {
		return nil
	}
	if e.status != "D" && e.mode != "" && e.mode != "100644" {
		kind := "a file of mode " + e.mode
		switch e.mode {
		case "120000":
			kind = "a symbolic link"
		case "100755":
			kind = "an executable file"
		case "160000":
			kind = "a submodule"
		}
		return &finding{"not-plain", fmt.Errorf("%s: %s; only plain files belong in TopicTree", e.path, kind)}
	}
	// A record held add-only: under records/ in format 2; in format 3 in the
	// records folder paths gives, unless it is set write: edit.
	isRecord := s.inRecords(e.path)
	if f := ch.change3(e, all, s, hd); f != nil {
		return f
	}
	isRecord = ch.recordHeld3(e.path)
	switch e.status {
	case "A":
	case "M", "T":
		if isRecord && !(hd.lenient() && (ch.repairs(e.path) || ch.restores(e.path, hd.history))) {
			return &finding{"add-only", fmt.Errorf("%s: records are add-only (change %s); write a correcting record instead", e.path, e.status)}
		}
	case "D":
		if e.path == settingsFile {
			return &finding{"settings-deleted", fmt.Errorf("%s: this file may not be deleted", e.path)}
		}
		if !isRecord {
			return nil
		}
		r, ok := ch.wasRecord(e.path)
		switch {
		case ok && r.Test: // a test record may be removed
		case hd.lenient() && !ok: // a file that was no record
		case hd.lenient() && ch.moved(e, all): // a record moved to where it belongs
		case hd.lenient() && ok && s.Removable: // a removal the user confirmed, which the store allows (remove_records: true)
		default:
			return &finding{"add-only", fmt.Errorf("%s: records are add-only (change D); write a correcting record instead", e.path)}
		}
		return nil
	default:
		return &finding{"unexpected", fmt.Errorf("%s: unexpected change %s", e.path, e.status)}
	}
	b, err := ch.after.bytes(e.path)
	if err != nil {
		return &finding{"unreadable", fmt.Errorf("%s: cannot read it: %v", e.path, err)}
	}
	if !linesRead(e.path, b, s) {
		return nil
	}
	if kind, err := ruleFinding(e.path, string(b), s); err != nil {
		return &finding{kind, err}
	}
	return nil
}

// linesRead says whether the rules on lines reach a file: not a picture or the
// like in a declared path.
func linesRead(path string, b []byte, s *Settings) bool {
	return textFile(b) || fixedPath(path, s) || strings.HasSuffix(path, ".md")
}

// leaksBeside looks for keys, passwords and personal data in a file that the
// user's own commit is warned of for something else, which fileChange tells
// first. Every line is named, by where it is already: nowhere, in a commit
// that is not pushed yet, or on the remote as it was last fetched. A line of a
// file that the change moves counts as where the file was.
func (ch *change) leaksBeside(e nameStatus, all []nameStatus, branch string) (warnings []string) {
	s := ch.set()
	b, err := ch.after.bytes(e.path)
	if e.status == "D" || err != nil || !linesRead(e.path, b, s) {
		return nil
	}
	bad, _ := leakLines(e.path, string(b), s)
	if len(bad) == 0 {
		return nil
	}
	paths := []string{e.path}
	if e.status == "A" {
		for _, x := range all {
			if x.status == "D" {
				paths = append(paths, x.path)
			}
		}
	}
	remote, unpushed := linesHeld(paths, branch)
	var added, waiting, there []string
	for _, f := range bad {
		what := fmt.Sprintf("line %d looks like %s", f.line, aKind(f.kind))
		if e.mode == "120000" {
			what = "its target looks like " + aKind(f.kind)
		}
		switch {
		case remote[f.text] > 0:
			remote[f.text]--
			there = append(there, what)
		case unpushed[f.text] > 0:
			waiting = append(waiting, what)
		default:
			added = append(added, what)
		}
		if unpushed[f.text] > 0 {
			unpushed[f.text]--
		}
	}
	push := "the next push or topictree sync"
	if inLinkedWorktree() {
		push = "the next push"
	}
	tell := func(lines []string, words string) {
		if n := len(lines) - leaksNamed; n > 0 {
			lines = append(lines[:leaksNamed:leaksNamed], fmt.Sprintf("and %d more", n))
		}
		if len(lines) > 0 {
			warnings = append(warnings, e.path+": "+strings.Join(lines, ", ")+words)
		}
	}
	tell(added, ", and is not refused beside the other finding: "+push+" sends it out. Take it out of the file and git add the file before the commit; or do so after it, then git commit --amend, before anything is pushed (where nothing else is in the commit, git reset HEAD^ instead)")
	tell(waiting, "; a commit that is not pushed yet holds it already, and "+push+" sends that out: take it out of that commit first (git commit --amend changes the last commit only)")
	tell(there, "; the remote holds it already")
	return warnings
}

// leaksNamed is how many lines one warning of leaksBeside names.
const leaksNamed = 10

// linesHeld counts the lines that the files at paths hold, as many of each as
// the commit with the most of them: on the remote as it was last fetched, and
// in the commits behind HEAD, and behind the commit being merged, that are not
// pushed yet.
func linesHeld(paths []string, branch string) (remote, unpushed map[string]int) {
	remote, unpushed = map[string]int{}, map[string]int{}
	count := func(into map[string]int, rev string) {
		t, err := treeSource(rev)
		if err != nil {
			return
		}
		n := map[string]int{}
		for _, p := range paths {
			if b, err := t.bytes(p); err == nil {
				for _, l := range strings.Split(strings.ReplaceAll(string(b), "\r", ""), "\n") {
					n[l]++
				}
			}
		}
		for l, k := range n {
			into[l] = max(into[l], k)
		}
	}
	count(remote, "refs/remotes/origin/"+branch)
	var heads []string
	if c, err := git("rev-parse", "-q", "--verify", "HEAD"); err == nil && c != "" {
		heads = append(heads, c)
	}
	merged, _ := os.ReadFile(gitPath("MERGE_HEAD")) // a line for each branch being merged
	heads = append(heads, strings.Fields(string(merged))...)
	if len(heads) == 0 {
		return remote, unpushed
	}
	// The commits that are not pushed, and, marked "-", the pushed ones that
	// they stand on; a head that is not among them is pushed itself.
	out, err := git(append(append([]string{"rev-list", "--boundary"}, heads...), "--not", "--remotes=origin")...)
	listed := map[string]bool{}
	for _, c := range strings.Fields(out) {
		c, pushed := strings.CutPrefix(c, "-")
		if listed[c] = true; pushed {
			count(remote, c)
		}
	}
	for _, c := range heads {
		if err == nil && !listed[c] {
			count(remote, c)
		}
	}
	args := append(append([]string{"--literal-pathspecs", "rev-list", "--full-history"}, heads...), "--not", "--remotes=origin", "--")
	out, _ = git(append(args, paths...)...)
	for _, c := range strings.Fields(out) {
		count(unpushed, c)
	}
	return remote, unpushed
}

// routing gives what the change's routes are read from: the settings before
// it, and those after it too when it changes them (the stricter side holds);
// nil while the settings before it cannot be read, since routes need them.
func (ch *change) routing() *routing {
	if ch.settingsBefore == nil {
		ch.settingsBefore = settingsAt(ch.before)
	}
	if !routable(ch.settingsBefore) {
		return nil
	}
	rt := &routing{sides: []*Settings{ch.settingsBefore}}
	if routable(ch.set()) {
		rt.sides = append(rt.sides, ch.set())
	}
	rt.own = func(p string) bool {
		return ownPath(p, ch.settingsBefore, ch.before) || ownPath(p, ch.set(), ch.after)
	}
	return rt
}

// owners are the settings whose owners tell the user's commit: those before
// the change, and those after it as well when both can be read.
func (ch *change) ownerSides() []*Settings {
	if ch.settingsBefore == nil {
		ch.settingsBefore = settingsAt(ch.before)
	}
	sides := []*Settings{ch.settingsBefore}
	if routable(ch.set()) {
		sides = append(sides, ch.set())
	}
	return sides
}

// judged is what a commit's check found: what refuses it, what it is warned
// of, and, on a branch, the changes the user's merge confirms.
type judged struct {
	problems []string
	warnings []string
	named    []string
	files    map[string]bool // the files a rule's finding names already
}

// judge holds a commit's changes against the rules and the routes, as hd says.
func (ch *change) judge(changes []nameStatus, hd hold) *judged {
	res := &judged{files: map[string]bool{}}
	type at struct {
		path string
		text string
	}
	var probs []at
	done := map[string]bool{}
	for _, e := range changes {
		f := ch.fileChange(e, changes, hd)
		if f == nil {
			continue
		}
		done[e.path], res.files[e.path] = true, true
		warned := len(res.warnings)
		switch {
		case f.refusedFor(hd):
			probs = append(probs, at{e.path, f.err.Error()})
		case hd.objects: // the user was warned at the commit, where git ran its hook
		case f.kind == "add-only" || f.kind == "task-close":
			res.warnings = append(res.warnings, userWarned(f.err.Error()))
		case f.kind == "builtin-dropped":
			res.warnings = append(res.warnings, f.err.Error()+"; the commit is the user's, so it is not refused, but no command shows those files until the entry is back or they are moved")
		default:
			res.warnings = append(res.warnings, f.err.Error()+"; the commit is the user's, so it is not refused; topictree check lists it")
		}
		if len(res.warnings) > warned {
			res.warnings = append(res.warnings, ch.leaksBeside(e, changes, hd.branch)...)
		}
	}
	if rt := ch.routing(); rt != nil && !hd.user {
		ops := pairOps(changes, ch.before, ch.after)
		replaced := rt.protectedReplaced(ops)
		for _, o := range ops {
			if done[o.path] || (o.to != "" && done[o.to]) {
				continue
			}
			heading := rt.protectedChange(o)
			if heading == "" {
				heading = replaced[o.path]
			}
			if heading != "" {
				probs = append(probs, at{o.path, fmt.Sprintf("%s: the change touches the protected section '%s': only the user changes a protected section", o.path, heading)})
				continue
			}
			if o.op == "delete" && ch.set().inRecords(o.path) {
				if r, ok := ch.wasRecord(o.path); ok && r.Test {
					o.free = true // operations does not hold a test record's removal
				}
			}
			if hd.own {
				// A command of TopicTree's states its own operation, and held it
				// to operations itself; the paths' routes are checked again.
				o.free = true
			}
			h := rt.holds(o)
			if hd.onBranch {
				if c := rt.confirms(o); c != nil {
					res.named = append(res.named, c.short())
				}
			}
			switch {
			case h == nil:
			case h.class == "refused":
				probs = append(probs, at{o.path, h.commitRefusal(hd.branch)})
			case hd.onBranch:
			case h.class == "pr":
				probs = append(probs, at{o.path, h.commitRefusal(hd.branch)})
			case hd.confirmed || (hd.push && (!h.f3 || hd.own)):
				// At the push a held change passes as a confirmed proposal's
				// commit; in format 3 only TopicTree's own commit is one, so an
				// agent's commit that skipped the commit check (--no-verify) is
				// stopped here.
			default:
				probs = append(probs, at{o.path, h.commitRefusal(hd.branch)})
			}
		}
	}
	sort.SliceStable(probs, func(i, j int) bool { return probs[i].path < probs[j].path })
	for _, p := range probs {
		res.problems = append(res.problems, p.text)
	}
	return res
}

// own says whether a changed file is one of TopicTree's own, as the side of
// the change that holds it says. The settings on either side of the change
// count: while those after it cannot be used, or leave a kind out, the files
// the settings before it named are still held to the rules that need no
// settings.
func (ch *change) own(e nameStatus) bool {
	from := ch.after
	if e.status == "D" {
		from = ch.before
	}
	if ch.settingsBefore == nil {
		ch.settingsBefore = settingsAt(ch.before)
	}
	if ownPath(e.path, ch.set(), from) || ownPath(e.path, ch.settingsBefore, from) {
		return true
	}
	// While neither side's settings can be read, which files are pages is not
	// known: every Markdown file outside hidden folders is held to the rules
	// that need no settings, as the hooks' warning says.
	return unreadable(ch.set()) && unreadable(ch.settingsBefore) && strings.HasSuffix(e.path, ".md") && !hiddenPath(e.path)
}

// unreadable: a topictree.yaml that stands there and could not be read, so
// that every key is at its default. A store without one has declared no pages.
func unreadable(s *Settings) bool {
	return s.Broken || s.NotPlain != "" || s.NewerFormat != "" || s.NotFormat3
}

// moved says whether a removed record stands elsewhere under records/, where
// it has no problem, having had one where it stood: with the same bytes, or
// repaired on the way in nothing but the part that had the problem.
func (ch *change) moved(e nameStatus, all []nameStatus) bool {
	had := problemsAt(ch.storeBefore(), e.path)
	if e.oldSHA == "" || len(had) == 0 {
		return false
	}
	for _, a := range all {
		if a.status != "A" || !ch.set().inRecords(a.path) || len(problemsAt(ch.storeAfter(), a.path)) > 0 {
			continue
		}
		if a.newSHA == e.oldSHA {
			return true
		}
		if part, _ := repairBreak(had, normalizeText([]byte(textOf(ch.before, e.path))), normalizeText([]byte(textOf(ch.after, a.path)))); part == "" {
			return true
		}
	}
	return false
}

// touchesOwn says whether any of the changes is on one of TopicTree's paths;
// topictree.yaml is one, so a change of the settings always counts.
func (ch *change) touchesOwn(changes []nameStatus) bool {
	for _, e := range changes {
		if ch.own(e) {
			return true
		}
	}
	return false
}

// formatBreaks lists the format problems the change introduces: each problem
// the store holds after it that it did not hold before, as a refusal words it.
func (ch *change) formatBreaks(named map[string]bool) []string {
	var out []string
	for _, p := range ch.formatBreakProblems(named) {
		out = append(out, formatBreakText(p))
	}
	return out
}

// formatBreakProblems is formatBreaks's problems, as the store holds them.
func (ch *change) formatBreakProblems(named map[string]bool) []Problem {
	var out []Problem
	for _, p := range ch.removedTests(introduced(ch.problemsBefore(), ch.problemsAfter())) {
		if named[p.Path] {
			continue // a rule's finding names this file already
		}
		out = append(out, p)
	}
	return out
}

// formatBreakText words a problem a change brings; the caller ends the
// sentence, so the problem's own full stop goes.
func formatBreakText(p Problem) string {
	return "the change brings a format problem: " + strings.TrimSuffix(p.plain(), ".")
}

// first is a check's first problem, with how many more there are and where
// they are listed.
func first(problems []string, where string) string {
	if len(problems) == 1 {
		return problems[0]
	}
	return fmt.Sprintf("%s; and %d more (%s)", problems[0], len(problems)-1, where)
}

// removedTests leaves out of a change's new problems the pointers that name a
// record marked test: yes which the change removes: removing it is allowed,
// and the pointer it leaves is listed by check, not
// refused.
func (ch *change) removedTests(bad []Problem) []Problem {
	before := ch.storeBefore().Cat
	after := ch.storeAfter().Cat
	if before == nil || after == nil {
		return bad
	}
	var kept []Problem
	for _, p := range bad {
		if p.Code == "rec-ref" {
			id := ""
			if i := strings.LastIndex(p.Msg, ": '"); i >= 0 {
				id, _, _ = strings.Cut(p.Msg[i+3:], "'")
			}
			if r := before.ByID[id]; r != nil && r.Test && after.ByID[id] == nil {
				continue
			}
		}
		kept = append(kept, p)
	}
	return kept
}

// configuredBranch is the branch the store folder writes to.
func configuredBranch() string {
	if b, _ := git("config", "--local", "--get", "topictree.branch"); b != "" {
		return b
	}
	return "main"
}

// callerEnv is the environment topictree was called with, before it dropped
// git's own variables: check --staged reads the author a commit made by the
// caller would carry from it.
var callerEnv []string

// stagedAuthor is the e-mail of the author a commit made here would carry: in
// a hook, git's own answer; for check --staged, git's answer under the
// caller's environment, without the variables that could point git elsewhere.
func stagedAuthor() string {
	if callerEnv == nil {
		out, err := git("var", "GIT_AUTHOR_IDENT")
		if err != nil {
			return ""
		}
		return mailOf(out)
	}
	skip := append(append([]string{}, gitrun.LocationEnv...), "GIT_EXEC_PATH")
	var env []string
	for _, kv := range callerEnv {
		k, _, _ := strings.Cut(kv, "=")
		if slices.ContainsFunc(skip, func(n string) bool { return gitrun.SameName(k, n) }) {
			continue
		}
		env = append(env, kv)
	}
	args := append([]string{"-c", "core.fsmonitor=false"}, wtArgs...)
	args = append(args, "var", "GIT_AUTHOR_IDENT")
	cmd := exec.Command("git", args...)
	cmd.Env = internalEnv(append(env, "GIT_TERMINAL_PROMPT=0", "LC_ALL=C", "LANGUAGE=C"))
	start := time.Now()
	out, err := cmd.Output()
	var errOut string
	if ee, ok := err.(*exec.ExitError); ok {
		errOut = string(ee.Stderr)
	}
	observeGit(args, start, err, errOut)
	if err != nil {
		return ""
	}
	return mailOf(string(out))
}

// staged is what the check of what is staged found.
type staged struct {
	judged
	who     string // whose commit it was checked as
	nothing bool   // nothing is staged
}

// stagedCheck checks what is staged (the pre-commit hook, and check --staged).
// With `git commit -- <paths>` git points GIT_INDEX_FILE at the paths being
// committed. While a merge is being finished, a staged path that is exactly
// what the merged-in commit has is left out when a remote branch already holds
// that commit: it brings nothing new, and refusing it would keep the merge
// from ever finishing.
func stagedCheck() (*staged, error) {
	out, err := git("diff", "--cached", "--raw", "--no-abbrev", "--no-renames", "--ignore-submodules=none", "-z")
	if err != nil {
		return nil, err
	}
	entries := parseRawZ(out)
	if 2*len(entries) != strings.Count(out, "\x00") {
		return nil, fmt.Errorf("cannot read what is staged")
	}
	fromMerge := map[string]bool{}
	merging := false
	if mh, err := git("rev-parse", "-q", "--verify", "MERGE_HEAD"); err == nil && mh != "" {
		merging = true
		if heldByRemote(mh) {
			d, err := git("diff", "--cached", "--raw", "--no-abbrev", "--no-renames", "--ignore-submodules=none", "-z", mh)
			if err != nil {
				return nil, err
			}
			differs := parseRawZ(d)
			if 2*len(differs) != strings.Count(d, "\x00") {
				return nil, fmt.Errorf("cannot read what is staged against the merged-in commit")
			}
			other := map[string]bool{}
			for _, e := range differs {
				other[e.path] = true
			}
			for _, e := range entries {
				if !other[e.path] {
					fromMerge[e.path] = true
				}
			}
		}
	}
	after, err := indexSource()
	if err != nil {
		return nil, err
	}
	var before source = noSource{}
	history := ""
	if gitOK("rev-parse", "-q", "--verify", "HEAD") {
		t, err := treeSource("HEAD")
		if err != nil {
			return nil, err
		}
		before, history = t, "HEAD"
	}
	ch := &change{before: before, after: after}
	var mine []nameStatus
	for _, e := range entries {
		if !fromMerge[e.path] {
			mine = append(mine, e)
		}
	}
	// Whose commit this is: the user's when its author is in owners and
	// it is made outside an agent run or job; TopicTree's own commit is an
	// agent's, and says through its environment that it was confirmed.
	hd := hold{branch: configuredBranch(), history: history}
	cur, _ := git("symbolic-ref", "-q", "--short", "HEAD")
	hd.onBranch = cur != "" && cur != hd.branch // a detached HEAD is no branch of its own: it is held as the configured one
	shell, own := runByAgent(), os.Getenv(ownCommitVar) != ""
	hd.own, hd.confirmed = own, own && os.Getenv(confirmedVar) != ""
	mail := stagedAuthor()
	hd.user = !shell && !own && inOwners(mail, ch.ownerSides())
	res := &staged{nothing: len(entries) == 0, who: whoLine(hd.user, shell || own, mail)}
	res.judged = *ch.judge(mine, hd)
	if !inLinkedWorktree() {
		// A write waits for files of the store folder, not of its worktrees.
		// Every staged file counts: in a merge finished by hand the file from
		// before the write can equal what the merged-in commit has.
		if out := takesOutWaiting(entries, commonGitDir()); out != "" {
			res.problems = append([]string{out}, res.problems...)
		}
	}
	// The format is checked against the settings the store had before the
	// change; while those cannot be used, the hook warns instead. A change
	// that breaks good settings is a format problem it brings.
	if why := settingsTrouble(settingsAt(before)); why != "" {
		if shell && !own && len(entries) > 0 {
			// An agent commits nothing by hand while the settings cannot be
			// used, a replaced topictree.yaml included: its repair is checked in
			// and confirmed. The user's
			// own commit passes.
			res.problems = append(res.problems, unusableAgentCommit(why))
			return res, nil
		}
		if !addsSettings(before, after) {
			warnSettings(why)
		}
		return res, nil
	}
	// What a merge brings in was written elsewhere: its format problems go to
	// the repair list, like those of any arriving commit.
	if merging || !ch.touchesOwn(mine) {
		return res, nil
	}
	// TopicTree's own commit of a change its write checked already: the same
	// tree on the same HEAD is not checked again.
	if v := os.Getenv(commitCheckedVar); own && v != "" {
		h, _ := git("rev-parse", "-q", "--verify", "HEAD")
		t, _ := git("write-tree")
		if v == h+":"+t {
			return res, nil
		}
	}
	for _, pr := range ch.formatBreakProblems(res.files) {
		p := formatBreakText(pr)
		switch {
		case hd.onBranch && ch.listLeaves3(mine, pr):
			// On a worktree's branch a list file's edit that
			// leaves a value unlisted passes, and the user's merge confirms it
			res.named = append(res.named, pr.Path+": "+strings.TrimSuffix(pr.Msg, ".")+" (the list file's change)")
		case hd.user:
			res.warnings = append(res.warnings, p+"; the commit is the user's, so it is not refused; topictree check lists it for repair")
		default:
			res.problems = append(res.problems, p)
		}
	}
	return res, nil
}

// stagedWhere names the command that lists every problem of what is staged.
func stagedWhere() string {
	if inLinkedWorktree() {
		return "topictree check --staged -w <worktree> lists every problem of what is staged"
	}
	return "topictree check --staged lists every problem of what is staged"
}

// heldByRemote: does a remote-tracking branch hold commit c?
func heldByRemote(c string) bool {
	out, err := git("for-each-ref", "--count=1", "--contains", c, "--format=%(refname)", "refs/remotes")
	return err == nil && strings.TrimSpace(out) != ""
}

var reProductTrailer = regexp.MustCompile(`(?i)^(co-authored-by: [^<]*)<noreply@anthropic\.com>$`)

// messageText is a commit message as the checks read it: the product's address
// is taken out of its attribution trailer, and the name before it stays, since
// anything can stand there. Every line keeps its number.
func messageText(msg string) string {
	lines := strings.Split(msg, "\n")
	for i, l := range lines {
		lines[i] = reProductTrailer.ReplaceAllString(strings.TrimRight(l, "\r"), "$1")
	}
	return strings.Join(lines, "\n")
}

// messageCheck checks a commit message.
func messageCheck(c, msg string) error {
	text := messageText(msg)
	short := c
	if len(short) > 7 && !strings.HasPrefix(short, "(") { // a commit's id is cut; a label such as "(pull request)" is not
		short = short[:7]
	}
	if n := conflictMarker(text); n > 0 {
		return fmt.Errorf("message of commit %s: line %d is a git conflict marker", short, n)
	}
	// The kinds the store refuses are those of the settings the commit holds.
	s := defaultSettings()
	if t, err := treeSource(c); err == nil {
		s = settingsAt(t)
	}
	if n, kind := leakLine(text, s); n > 0 {
		return fmt.Errorf("message of commit %s: line %d looks like %s", short, n, aKind(kind))
	}
	return nil
}

// brought is what one commit brings: its changed files against its first
// parent, without what a merge takes unchanged from another parent, and the
// files before and after.
type brought struct {
	changes []nameStatus
	before  source
	after   source
	parents []string
	sides   []map[string]nameStatus // a merge's changes against each parent
}

// broughtBy reads what a commit brings. For a merge, a path that a parent
// already has with the same mode and content brings nothing new: it was
// checked on its way into that parent, or it reached the remote by a route
// without a gate, and refusing the merge would not take it out of the remote,
// only strand this store folder. "Same" is read from git's own tree comparison with
// each parent (no pathspecs, so no path can read as one); a failing
// comparison refuses.
func broughtBy(c string) (*brought, error) {
	var parents []string
	if ci := commitsRead[c]; ci != nil {
		parents = ci.parents
	} else {
		pl, err := git("rev-list", "--parents", "-n", "1", c)
		if err != nil {
			return nil, err
		}
		parents = strings.Fields(pl)[1:]
	}
	b := &brought{parents: parents}
	t, err := treeSource(c)
	if err != nil {
		return nil, err
	}
	b.after, b.before = t, noSource{}
	if len(b.parents) >= 1 {
		p, err := treeSource(b.parents[0])
		if err != nil {
			return nil, err
		}
		b.before = p
	}
	if len(b.parents) <= 1 {
		out, err := git("diff-tree", "-r", "--root", "--no-commit-id", "--raw", "--no-abbrev", "--no-renames", "--ignore-submodules=none", "-z", c)
		if err != nil {
			return nil, err
		}
		b.changes = parseRawZ(out)
		return b, nil
	}
	b.sides = make([]map[string]nameStatus, len(b.parents))
	var firstSide []nameStatus
	for i, p := range b.parents {
		out, err := git("diff", "--raw", "--no-abbrev", "--no-renames", "--ignore-submodules=none", "-z", p, c)
		if err != nil {
			return nil, err
		}
		list := parseRawZ(out)
		if 2*len(list) != strings.Count(out, "\x00") {
			return nil, fmt.Errorf("commit %s: cannot read git's comparison with its parent %s", short(c, 7), short(p, 7))
		}
		b.sides[i] = map[string]nameStatus{}
		for _, e := range list {
			b.sides[i][e.path] = e
		}
		if i == 0 {
			firstSide = list
		}
	}
	for _, e := range firstSide {
		fromParent := false
		for i := 1; i < len(b.parents); i++ {
			if _, differs := b.sides[i][e.path]; !differs {
				fromParent = true
				break
			}
		}
		if !fromParent {
			b.changes = append(b.changes, e)
		}
	}
	return b, nil
}

// commitCheckIn checks one commit's message and what it brings in, as an
// object: before the store folder's push (push), or as part of a worktree's
// branch. Whose it is is told by owners alone, since a commit carries no
// shell. The user's commit is refused for a leak and a deleted topictree.yaml
// only; an agent's also for a rule it breaks, a refused route, a protected
// section, on the configured branch a pr route, and before the store folder's
// push a format problem it introduces. A repair and a restore pass on their
// measurable conditions. For a merge, only what comes from none of its
// parents is checked. whole says that what the commits bring to the remote's
// head is compared afterwards, so this commit's format problems are not
// looked for on their own.
func commitCheckIn(c string, push, whole bool) error {
	ci := commitsRead[c]
	if ci == nil {
		msg, err := git("log", "-1", "--format=%B", c)
		if err != nil {
			return err
		}
		mail, _ := git("log", "-1", "--format=%ae", c)
		ci = &commitInfo{msg: msg, mail: mail}
	}
	msg := ci.msg
	if err := messageCheck(c, msg); err != nil {
		return err
	}
	b, err := broughtBy(c)
	if err != nil {
		return err
	}
	ch := &change{before: b.before, after: b.after}
	mail := ci.mail
	hd := hold{objects: true, push: push, onBranch: !push, branch: configuredBranch(), user: inOwners(mail, ch.ownerSides())}
	// A commit of TopicTree's own is told by the identity TopicTree commits
	// under: its command stated its operation and held it to operations;
	// the paths' routes and the protected sections are checked like any agent's.
	hd.own = ownIdentity(mail, ch.ownerSides()[0])
	if len(b.parents) > 0 {
		hd.history = b.parents[0]
	}
	changes := b.changes
	if len(b.parents) > 1 {
		// Records stay add-only through a merge: a record that one parent holds
		// may be changed or dropped by the merge only as another parent has it,
		// and only when the first of the two left it as their common ancestor had
		// it. So a removal or a repair that arrived is taken in, and a merge never
		// changes a record by itself.
		var recBad []string
		for i := range b.parents {
			for p, e := range b.sides[i] {
				if !ch.set().recordAddOnly(p) || e.status == "A" {
					continue
				}
				ok := false
				for j := range b.parents {
					if _, differs := b.sides[j][p]; j == i || differs {
						continue
					}
					base, err := git("merge-base", b.parents[i], b.parents[j])
					if err != nil || base == "" {
						continue
					}
					atBase, _ := git("rev-parse", "-q", "--verify", base+":"+p)
					atParent, _ := git("rev-parse", "-q", "--verify", b.parents[i]+":"+p)
					ok = ok || atBase == atParent
				}
				if !ok {
					recBad = append(recBad, fmt.Sprintf("%s: records are add-only (change %s against parent %s); write a correcting record instead", p, e.status, short(b.parents[i], 7)))
				}
			}
		}
		if len(recBad) > 0 && !hd.user {
			sort.Strings(recBad)
			return fmt.Errorf("%s", recBad[0])
		}
		var rest []nameStatus
		for _, e := range changes {
			if ch.set().recordAddOnly(e.path) && e.status != "A" {
				continue // judged above, against every parent
			}
			rest = append(rest, e)
		}
		changes = rest
	}
	res := ch.judge(changes, hd)
	if len(res.problems) > 0 {
		return fmt.Errorf("%s", res.problems[0])
	}
	if push && !hd.user && !hd.own && len(b.parents) <= 1 {
		// The same before the push, for a commit that passed no hook: an
		// agent's, told by the owners of the sides that name them (a repair
		// names them after it), and by the shell that pushes where no side
		// does.
		if why := settingsTrouble(settingsAt(b.before)); why != "" {
			var named []*Settings
			for _, x := range ch.ownerSides() {
				if x != nil && len(x.Owners) > 0 {
					named = append(named, x)
				}
			}
			if len(named) == 0 {
				// settings that are no format 3 may still name owners
				if ow := rawOwners(b.before); len(ow) > 0 {
					named = []*Settings{{Owners: ow}}
				}
			}
			user := !runByAgent()
			if len(named) > 0 {
				user = inOwners(mail, named)
			}
			if !user {
				return fmt.Errorf("commit %s is neither the user's nor TopicTree's, and is not pushed while the settings cannot be used: %s topictree checkin %s checks in a repaired %s, which the user confirms; the user pushes their own commits", short(c, 7), strings.TrimSpace(why), settingsFile, settingsFile)
			}
		}
	}
	if len(b.parents) > 1 || !push || hd.user || !ch.touchesOwn(changes) {
		return nil
	}
	if why := settingsTrouble(settingsAt(b.before)); why != "" {
		if !addsSettings(b.before, b.after) {
			warnSettings(why)
		}
		return nil
	}
	if whole {
		return nil
	}
	if bad := ch.formatBreaks(res.files); len(bad) > 0 {
		return fmt.Errorf("commit %s: %s", short(c, 7), first(bad, "topictree check file <path> <file> shows a file's problems before it is committed"))
	}
	return nil
}

// commitInfo is what the checks read of a commit's own record: its
// parents, its author's e-mail and its message.
type commitInfo struct {
	parents   []string
	mail, msg string
}

// commitsRead are the commits a range check read ahead with one git call,
// by their ids.
var commitsRead = map[string]*commitInfo{}

// readCommits reads the record of each commit named, with one git call.
func readCommits(ids []string) {
	if len(ids) == 0 {
		return
	}
	out, _, err := gitCmd(0, []byte(strings.Join(ids, "\n")+"\n"), "log", "--no-walk=unsorted", "--stdin", "--format=%H%x01%P%x01%ae%x01%B%x02")
	if err != nil {
		return
	}
	for _, rec := range strings.Split(out, "\x02") {
		f := strings.SplitN(strings.TrimLeft(rec, "\n"), "\x01", 4)
		if len(f) == 4 && fullID(f[0]) {
			commitsRead[f[0]] = &commitInfo{parents: strings.Fields(f[1]), mail: strings.TrimRight(f[2], "\n"), msg: strings.TrimRight(f[3], "\n")}
		}
	}
}

// rangeCheck checks every commit in old..new, oldest first: before the
// copy's push (push), or as a worktree's branch.
func rangeCheck(oldSHA, newSHA string, push bool) error {
	if newSHA == zeroSHA {
		return fmt.Errorf("deleting a branch is not allowed")
	}
	var list string
	var err error
	if oldSHA == zeroSHA {
		list, err = git("rev-list", "--reverse", newSHA, "--not", "--remotes")
	} else {
		if !gitOK("cat-file", "-e", oldSHA+"^{commit}") {
			return fmt.Errorf("the other side has commits this store folder has not fetched; run topictree sync")
		}
		list, err = git("rev-list", "--reverse", oldSHA+".."+newSHA)
	}
	if err != nil {
		return err
	}
	// Before a push onto a head whose settings can be used, what the commits
	// bring together is compared with that head afterwards (broughtCheck), so
	// the store is not read again for each commit.
	readCommits(strings.Fields(list))
	whole := false
	if push && oldSHA != zeroSHA && oldSHA != "" {
		if t, err := treeSource(oldSHA); err == nil {
			whole = settingsTrouble(settingsAt(t)) == ""
		}
	}
	for _, c := range strings.Fields(list) {
		if err := commitCheckIn(c, push, whole); err != nil {
			return err
		}
	}
	return nil
}

// leak is a line that looks like a key, a password or personal data, brought
// by a commit that arrived from the remote: the one break that raises an
// ALERT.
type leak struct {
	commit, author string
	path           string // "" for a line of the commit's message
	line           int    // in the file as the commit left it, or in the message
	kind           string
	hashes         []string // of each line of the file the commit brought that is flagged
	words          bool     // the line stands in a decision's Words
}

// lineHash names a line without keeping it.
func lineHash(text string) string {
	sum := sha256.Sum256([]byte(strings.TrimRight(text, "\r")))
	return hex.EncodeToString(sum[:8])
}

// arrivingLeaks checks each commit that arrives from the remote (old..new)
// and gives the leaks each brings by its own change: a flagged line the file
// did not hold before that commit. A later commit that touches a file still
// holding the line brings nothing (the debate's R5). Every other break of an
// arriving commit shows through check, status or check changes.
func arrivingLeaks(oldSHA, newSHA string) []leak {
	list, err := git("rev-list", "--reverse", oldSHA+".."+newSHA)
	if err != nil {
		return nil
	}
	var out []leak
	for _, c := range strings.Fields(list) {
		author, _ := git("log", "-1", "--format=%ae", c)
		if msg, err := git("log", "-1", "--format=%B", c); err == nil {
			s := defaultSettings()
			if t, err := treeSource(c); err == nil {
				s = settingsAt(t)
			}
			if n, kind := leakLine(messageText(msg), s); n > 0 {
				out = append(out, leak{commit: c, author: author, line: n, kind: kind})
			}
		}
		b, err := broughtBy(c)
		if err != nil {
			continue
		}
		ch := &change{before: b.before, after: b.after}
		if ch.settingsBefore == nil {
			ch.settingsBefore = settingsAt(ch.before)
		}
		// The flagged lines of the files this commit takes away: a file that
		// only moves brings none of them anew.
		moved := map[string]int{}
		for _, e := range b.changes {
			if e.status != "D" || !ch.own(e) {
				continue
			}
			if old, err := b.before.bytes(e.path); err == nil && textFile(old) {
				was, _ := leakLines(e.path, string(old), ch.settingsBefore)
				for _, f := range was {
					moved[f.text]++
				}
			}
		}
		for _, e := range b.changes {
			if e.status == "D" || !ch.own(e) || (e.mode != "" && e.mode != "100644") {
				continue
			}
			now, err := b.after.bytes(e.path)
			if err != nil || !linesRead(e.path, now, ch.set()) {
				continue
			}
			bad, _ := leakLines(e.path, string(now), ch.set())
			if len(bad) == 0 {
				continue
			}
			had := map[string]int{}
			if e.status == "A" {
				had = moved
			}
			if old, err := b.before.bytes(e.path); err == nil && e.status != "A" {
				was, _ := leakLines(e.path, string(old), ch.settingsBefore)
				for _, f := range was {
					had[f.text]++
				}
			}
			var l *leak
			for _, f := range bad {
				if had[f.text] > 0 {
					had[f.text]--
					continue
				}
				if l == nil {
					l = &leak{commit: c, author: author, path: e.path, line: f.line, kind: f.kind, words: f.words}
				}
				l.hashes = append(l.hashes, lineHash(f.text))
			}
			if l != nil {
				out = append(out, *l)
			}
		}
	}
	return out
}

// prePushCheck is the store folder's pre-push hook: only the configured branch, no
// deleted branch, no push that would overwrite the remote's history or bring
// back history the remote removed, every outgoing commit checked, and what
// they bring to the remote's head compared with that head alone.
// TopicTree's own push runs it too, but does not check again the range its
// check before the push passed.
func prePushCheck(in io.Reader, url string) error {
	branch, _ := git("config", "--local", "--get", "topictree.branch")
	if branch == "" {
		branch = "main"
	}
	var base string
	if b, err := os.ReadFile(filepath.Join(commonGitDir(), "topictree", "base-"+strings.ReplaceAll(branch, "/", "_"))); err == nil {
		base = strings.TrimSpace(string(b))
	}
	if inLinkedWorktree() {
		return prePushWorktree(in, branch, base, url)
	}
	sc := bufio.NewScanner(in)
	refs := 0 // the ref lines read; none while commits wait means the input was read before (below)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 4 {
			continue
		}
		refs++
		lsha, rref, rsha := f[1], f[2], f[3]
		if name, ok := strings.CutPrefix(rref, "refs/heads/"+prPrefix); ok && reID.MatchString(name) {
			// the branch of a pr write, under the rules a worktree's branch is pushed by;
			// only one that topictree checkin made in this store folder goes out under that name
			own, _ := git("rev-parse", "-q", "--verify", "refs/heads/"+prPrefix+name)
			note := filepath.Join(commonGitDir(), "topictree", "pr", name)
			if !exists(note) && !exists(note+keptNote) || own != lsha {
				return fmt.Errorf("%s is not a branch topictree checkin made in this store folder; a change for a pull request made by hand goes through a worktree (topictree worktree add <name>)", prPrefix+name)
			}
			if err := prPushCheck(lsha, rsha, prPrefix+name, branch, base); err != nil {
				return err
			}
			continue
		}
		if rref != "refs/heads/"+branch {
			return fmt.Errorf("a TopicTree store folder pushes only to its configured branch (%s) and the branches topictree checkin makes for pull requests (topictree/<id>), not to %s", branch, rref)
		}
		if lsha == zeroSHA {
			return fmt.Errorf("deleting a branch is not allowed")
		}
		if rsha == zeroSHA && base != "" {
			// The configured branch this store folder saw on the remote is gone
			// there: a push would make it again, as sync never does.
			// A first push to a remote that never held it passes.
			return fmt.Errorf("the branch %s was deleted on the remote, and this push would make it again; whether it comes back is the user's: tell the user (topictree sync stops on it too)", branch)
		}
		if rsha != zeroSHA {
			if !gitOK("cat-file", "-e", rsha+"^{commit}") {
				return fmt.Errorf("the remote has commits this store folder has not fetched; run topictree sync")
			}
			if !gitOK("merge-base", "--is-ancestor", rsha, lsha) {
				return fmt.Errorf("this push would overwrite the remote's history (not a fast-forward); TopicTree store folders never do that")
			}
			if base != "" && gitOK("cat-file", "-e", base+"^{commit}") &&
				!gitOK("merge-base", "--is-ancestor", base, rsha) && gitOK("merge-base", "--is-ancestor", base, lsha) {
				return fmt.Errorf("the remote branch was rewritten, and this push would bring back the history it removed; the store folder must be reset (topictree sync says how)")
			}
		}
		// TopicTree's own push names the range its check before the push just
		// passed; the same range is not checked again.
		if rsha != zeroSHA && os.Getenv(pushCheckedVar) == rsha+".."+lsha {
			continue
		}
		if err := rangeCheck(rsha, lsha, true); err != nil {
			return err
		}
		// What the pushed commits bring to the remote's head, compared with that
		// head alone.
		if rsha != zeroSHA {
			if err := broughtCheck(rsha, lsha); err != nil {
				return err
			}
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	if refs == 0 {
		if n, err := git("rev-list", "--count", "refs/remotes/origin/"+branch+"..refs/heads/"+branch); err == nil && n != "0" {
			return fmt.Errorf("the hook's standard input names no ref, while %s has commits to push: a line of the store's own pre-push hook may have read it first. Put TopicTree's pre-push line before the store's own lines that read the input", branch)
		}
	}
	return nil
}

// commonGitDir is the git folder the folder and all its worktrees share.
func commonGitDir() string {
	if d, err := git("rev-parse", "--path-format=absolute", "--git-common-dir"); err == nil && d != "" && !strings.HasPrefix(d, "--") {
		return filepath.FromSlash(d)
	}
	d, _ := git("rev-parse", "--absolute-git-dir")
	return filepath.FromSlash(d)
}

// inLinkedWorktree: does git run in a worktree of the folder, not the folder?
func inLinkedWorktree() bool {
	gd, err := git("rev-parse", "--absolute-git-dir")
	if err != nil {
		return false
	}
	return filepath.Clean(filepath.FromSlash(gd)) != filepath.Clean(commonGitDir())
}

// prePushWorktree is the pre-push gate in a worktree: only this machine's own
// branches (<host>/...), never the configured branch, main or dev (they
// change through topictree in the folder or a pull request the user merges);
// a branch is deleted only once the configured branch holds it; never a push
// that rewinds a branch, or one that carries history the remote removed from
// the configured branch, read live from the remote; every outgoing commit
// checked, and the branch checked as a whole.
func prePushWorktree(in io.Reader, branch, base, url string) error {
	host, _ := git("config", "--local", "--get", "topictree.host")
	target := "refs/remotes/origin/" + branch
	live := func() (string, error) {
		if url == "" {
			if !gitOK("rev-parse", "-q", "--verify", target) {
				return "", fmt.Errorf("the configured branch %s is not known from the remote yet; run topictree git fetch", branch)
			}
			return git("rev-parse", target)
		}
		out, err := gitNet("ls-remote", url, "refs/heads/"+branch)
		if err != nil {
			return "", fmt.Errorf("cannot read the remote's %s: %v", branch, err)
		}
		f := strings.Fields(out)
		if len(f) == 0 {
			return "", fmt.Errorf("the configured branch %s does not exist on the remote", branch)
		}
		if !gitOK("cat-file", "-e", f[0]+"^{commit}") {
			return "", fmt.Errorf("the remote's %s has commits this worktree has not fetched; run topictree git fetch", branch)
		}
		return f[0], nil
	}
	tip := ""
	sc := bufio.NewScanner(in)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 4 {
			continue
		}
		lsha, rref, rsha := f[1], f[2], f[3]
		name, isBranch := strings.CutPrefix(rref, "refs/heads/")
		if !isBranch {
			return fmt.Errorf("a worktree pushes only branches, not %s", rref)
		}
		if name == branch || name == "main" || name == "dev" {
			return fmt.Errorf("a worktree does not push to %s: the configured branch, main and dev change only through topictree in the folder or a pull request the user merges", name)
		}
		if host == "" || !strings.HasPrefix(name, host+"/") {
			return fmt.Errorf("a worktree of this machine pushes only its own branches, %s/<name>, not %s", host, name)
		}
		if tip == "" {
			t, err := live()
			if err != nil {
				return err
			}
			tip = t
		}
		if lsha == zeroSHA {
			if !gitOK("cat-file", "-e", rsha+"^{commit}") || !gitOK("merge-base", "--is-ancestor", rsha, tip) {
				return fmt.Errorf("only a branch that %s holds may be deleted (fetch first: topictree git fetch)", branch)
			}
			continue
		}
		if rsha != zeroSHA {
			if !gitOK("cat-file", "-e", rsha+"^{commit}") {
				return fmt.Errorf("the remote's %s has commits this worktree has not fetched; run topictree git fetch", name)
			}
			if !gitOK("merge-base", "--is-ancestor", rsha, lsha) {
				return fmt.Errorf("this push would overwrite the remote's %s (not a fast-forward); TopicTree branches are never rewound", name)
			}
		}
		if err := removedHistory(base, lsha, tip); err != nil {
			return fmt.Errorf("%s: %v", name, err)
		}
		// A branch made by hand is judged as a whole below: a format problem
		// it brings counts once, against what the branch started from.
		if err := rangeCheck(rsha, lsha, false); err != nil {
			return err
		}
		target = tip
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
	}
	return sc.Err()
}

// removedHistory: does tip carry history that a rewrite took out of the
// configured branch? base is the last commit this store folder saw on that branch;
// when target no longer holds it, the newest commit tip shares with the old
// history must still be in target.
func removedHistory(base, tip, target string) error {
	if base == "" || !gitOK("cat-file", "-e", base+"^{commit}") || gitOK("merge-base", "--is-ancestor", base, target) {
		return nil
	}
	mb, err := git("merge-base", base, tip)
	if err != nil || mb == "" {
		return nil
	}
	if !gitOK("merge-base", "--is-ancestor", mb, target) {
		return fmt.Errorf("it carries history that was removed from the configured branch (commit %s is no longer on it); make the branch again from the configured branch as it is now", short(mb, 7))
	}
	return nil
}
