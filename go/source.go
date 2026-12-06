package main

import (
	"fmt"
	"os"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"
)

// A source gives the reader a store's files. The commands read the working
// folder, where a record counts only when git holds it; the pre-commit hook
// reads git's index; arriving commits, the pre-push hook and the branch check
// read a commit's tree; a write is tried with the new record laid over the
// working folder. One reader serves all of them.
type source interface {
	// stat says what stands at a path: "" (nothing), "file", "dir", "link"
	// (a symbolic link) or "other"; and a file's size.
	stat(rel string) (kind string, size int64)
	// entries lists what stands directly in a folder, by name; the error
	// says the folder could not be read (its permissions).
	entries(dir string) ([]srcEntry, error)
	// bytes reads a file.
	bytes(rel string) ([]byte, error)
	// committed says whether git would commit CRLF line endings for a file
	// whose bytes hold them.
	crlfKept(rel string) bool
	// allFiles lists every file the source holds, in path order: for the
	// working folder, those git holds, since a file no commit or index entry
	// has is not the store's yet.
	allFiles() []string
}

type srcEntry struct {
	name string
	kind string // file, dir, link or other
}

// src is the source the reader reads from.
var src source = diskSource{}

// withSource runs f with another source in place.
func withSource(s source, f func()) {
	prev := src
	src = s
	defer func() { src = prev }()
	f()
}

// maxListSize is the largest topictree.yaml or list file that is read; like a
// record, each is a short text.
const maxListSize = 1 << 20

// ---- the working folder

// diskSource reads the folder the process is in. held, when set, names the
// files git holds: under records/, and among the pages, only those count,
// since a file that no commit or index entry has (left by hand or by a killed
// call) is not a record or a page yet.
type diskSource struct {
	held map[string]bool
	eol  *eolIndex
}

// recordsHeld is the records folder the last walk of the records read
// (recordFiles sets it): records/ in format 2, the folder kind: record gives in
// format 3, "" for none.
var recordsHeld = "records/"

// workSource is the working folder of the store folder the process is in.
func workSource() source {
	d := diskSource{eol: &eolIndex{}}
	out, err := git("ls-files", "-z")
	if err != nil {
		return d
	}
	d.held = map[string]bool{}
	for _, p := range strings.Split(out, "\x00") {
		if p != "" {
			d.held[p] = true
		}
	}
	return d
}

func kindOfMode(m os.FileMode) string {
	switch {
	case m&os.ModeSymlink != 0:
		return "link"
	case m.IsDir():
		return "dir"
	case m.IsRegular():
		return "file"
	}
	return "other"
}

func (d diskSource) stat(rel string) (string, int64) {
	fi, err := os.Lstat(rel)
	if err != nil {
		return "", 0
	}
	return kindOfMode(fi.Mode()), fi.Size()
}

func (d diskSource) entries(dir string) ([]srcEntry, error) {
	ents, err := os.ReadDir(dir)
	if os.IsNotExist(err) { // nothing stands there (yet: a folder only a laid-over file is in)
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	inRecords := recordsHeld != "" && (dir+"/" == recordsHeld || strings.HasPrefix(dir+"/", recordsHeld))
	var out []srcEntry
	for _, e := range ents {
		k := kindOfMode(e.Type())
		if d.held != nil && inRecords && k != "dir" && !d.held[dir+"/"+e.Name()] {
			continue
		}
		out = append(out, srcEntry{e.Name(), k})
	}
	return out, nil
}

func (d diskSource) bytes(rel string) ([]byte, error) { return os.ReadFile(rel) }

func (d diskSource) allFiles() []string {
	var out []string
	if d.held != nil {
		for p := range d.held {
			out = append(out, p)
		}
		sort.Strings(out)
		return out
	}
	// Without git's list, every file in the folder, hidden folders left out.
	var walk func(dir string)
	walk = func(dir string) {
		ents, _ := d.entries(dir)
		for _, e := range ents {
			if strings.HasPrefix(e.name, ".") {
				continue
			}
			rel := e.name
			if dir != "." {
				rel = dir + "/" + e.name
			}
			if e.kind == "dir" {
				walk(rel)
			} else {
				out = append(out, rel)
			}
		}
	}
	walk(".")
	sort.Strings(out)
	return out
}

// eolIndex holds git's index line-ending fields, loaded on the first lookup.
type eolIndex struct {
	fields map[string]string
	loaded bool
}

func eolTextPath(rel string) bool {
	switch path.Ext(rel) {
	case ".md", ".yaml", ".yml":
		return true
	}
	return false
}

// Git reads working-file contents for --eol. Limit the batch to store text
// extensions and apply the working settings even if reading those settings
// triggered the lookup.
func (d diskSource) eolPathspecs() []string {
	specs := []string{"*.md", "*.yaml", "*.yml"}
	text, err := readDiskCommandsFile(".", settingsFile, maxListSize)
	if os.IsNotExist(err) {
		return specs
	}
	if err != nil {
		return nil
	}
	s := defaultSettings()
	decodeSettings(s, normalizeText([]byte(text)))
	for _, rule := range s.Paths {
		if !rule.Closed && rule.Kind != "excluded" {
			continue
		}
		// A more specific kind can reopen part of an excluded folder.
		// In that case exclude only the tracked paths still unread there.
		if strings.HasSuffix(rule.Path, "/") && slices.ContainsFunc(s.Paths, func(child PathRule) bool {
			return child.Path != rule.Path && inFolder(child.Path, rule.Path) && child.Kind != "" && child.Kind != "excluded" && !child.Closed
		}) {
			for p := range d.held {
				if inFolder(p, rule.Path) && eolTextPath(p) && s.Unread(p) {
					specs = append(specs, ":(exclude,literal)"+p)
				}
			}
		} else if strings.HasSuffix(rule.Path, "/") || d.held[rule.Path] {
			specs = append(specs, ":(exclude,literal)"+rule.Path)
		}
	}
	slices.Sort(specs[3:])
	return slices.Compact(specs)
}

func readEOLFields(args ...string) map[string]string {
	out, err := git(args...)
	if err != nil {
		return nil
	}
	fields := map[string]string{}
	for entry := range strings.SplitSeq(out, "\x00") {
		meta, p, ok := strings.Cut(entry, "\t")
		end := strings.IndexByte(meta, ' ')
		if _, seen := fields[p]; ok && end >= 0 && !seen { // keep the first stage of an unmerged path
			fields[p] = meta[:end]
		}
	}
	return fields
}

func (d diskSource) eolField(rel string) (field string, held bool) {
	if !eolTextPath(rel) {
		return "", false
	}
	if e := d.eol; e != nil && d.held != nil {
		if !e.loaded {
			e.loaded = true
			if specs := d.eolPathspecs(); specs != nil {
				e.fields = readEOLFields(append([]string{"ls-files", "--eol", "-z", "--"}, specs...)...)
			}
		}
		if e.fields != nil {
			field, held = e.fields[rel]
			return field, held
		}
	}
	// Without a usable batch, check only the file already read by TopicTree.
	field, held = readEOLFields("--literal-pathspecs", "ls-files", "--eol", "-z", "--", rel)[rel]
	return field, held
}

// crlfKept checks what git's index holds for the file: a checkout that turns
// LF into CRLF does not make the file one that needs normalizing.
func (d diskSource) crlfKept(rel string) bool {
	field, held := d.eolField(rel)
	if !held {
		return !crlfOnCommit(rel) // untracked or outside the batch: what git would commit
	}
	return field == "i/crlf" || field == "i/mixed"
}

// ---- git's index, or a commit's tree

type gitBlob struct {
	mode, sha string
	data      []byte
	read      bool
}

// gitSource holds the files of git's index or of one commit.
type gitSource struct {
	files   map[string]*gitBlob
	dirs    map[string][]srcEntry
	listed  map[string]bool // a folder and a name in it, joined by NUL: in dirs
	records bool            // the records' blobs are read
	key     string          // what it holds, once sourceKey has named it
	rev     string          // the commit it holds, as treeSource was asked for it; "" for git's index
	commit  string          // that commit's id, once asked
	staged  bool            // it holds git's index
}

func modeKind(mode string) string {
	switch mode {
	case "100644", "100755":
		return "file"
	case "120000":
		return "link"
	}
	return "other"
}

func newGitSource() *gitSource {
	return &gitSource{files: map[string]*gitBlob{}, dirs: map[string][]srcEntry{}, listed: map[string]bool{}}
}

func (g *gitSource) add(p, mode, sha string) {
	g.files[p] = &gitBlob{mode: mode, sha: sha}
	for child := p; ; {
		dir := path.Dir(child)
		kind := "dir"
		if child == p {
			kind = modeKind(mode)
		}
		name := path.Base(child)
		seen := g.listed[dir+"\x00"+name]
		if !seen {
			g.listed[dir+"\x00"+name] = true
			g.dirs[dir] = append(g.dirs[dir], srcEntry{name, kind})
		}
		if dir == "." || seen {
			break
		}
		child = dir
	}
}

// treeSource reads the files of a commit. A commit named by its full id
// holds the same files for as long as the process runs: it is listed once.
func treeSource(rev string) (*gitSource, error) {
	if g := treesRead[rev]; g != nil {
		return g, nil
	}
	out, err := git("ls-tree", "-r", "-z", "--full-tree", rev)
	if err != nil {
		return nil, err
	}
	g := newGitSource()
	g.rev = rev
	if fullID(rev) {
		defer func() { treesRead[rev] = g }()
	}
	for _, e := range strings.Split(out, "\x00") {
		meta, p, ok := strings.Cut(e, "\t")
		f := strings.Fields(meta)
		if !ok || len(f) != 3 {
			continue
		}
		g.add(p, f[0], f[2])
	}
	return g, nil
}

// indexSource reads what git's index holds (the index git points a hook at).
func indexSource() (*gitSource, error) {
	out, err := git("ls-files", "-s", "-z")
	if err != nil {
		return nil, err
	}
	g := newGitSource()
	g.staged = true
	for _, e := range strings.Split(out, "\x00") {
		meta, p, ok := strings.Cut(e, "\t")
		f := strings.Fields(meta)
		if !ok || len(f) != 3 || f[2] != "0" {
			continue // an entry of an unfinished merge is not a file yet
		}
		g.add(p, f[0], f[1])
	}
	return g, nil
}

func (g *gitSource) stat(rel string) (string, int64) {
	if b := g.files[rel]; b != nil {
		k := modeKind(b.mode)
		if k != "file" {
			return k, 0
		}
		data, err := g.bytes(rel)
		if err != nil {
			return "other", 0
		}
		return "file", int64(len(data))
	}
	if _, ok := g.dirs[rel]; ok {
		return "dir", 0
	}
	return "", 0
}

func (g *gitSource) entries(dir string) ([]srcEntry, error) { return g.dirs[dir], nil }

// treesRead are the commits treeSource listed, by their full ids.
var treesRead = map[string]*gitSource{}

// blobsRead are the files read from git in this process, by their object
// ids: commits read one after another share most of their files.
var blobsRead = map[string][]byte{}

// fullID says whether a name is a commit's full id rather than a name that
// may come to point elsewhere (HEAD, a branch, a parent's ^).
func fullID(rev string) bool {
	if len(rev) != 40 && len(rev) != 64 {
		return false
	}
	for _, c := range rev {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func (g *gitSource) bytes(rel string) ([]byte, error) {
	b := g.files[rel]
	if b == nil {
		return nil, os.ErrNotExist
	}
	if data, ok := blobsRead[b.sha]; ok && !b.read {
		b.data, b.read = data, true
	}
	if !b.read && inFolder(rel, recordsHeld) && !g.records {
		g.records = true
		g.readAll(recordsHeld)
	}
	if !b.read {
		out, errOut, err := gitCmd(0, nil, "cat-file", "blob", b.sha)
		if err != nil {
			return nil, fmt.Errorf("git cat-file: %s", firstLine(errOut, err))
		}
		b.data, b.read = []byte(out), true
		blobsRead[b.sha] = b.data
	}
	return b.data, nil
}

// readAll reads the plain files under a folder in batches.
func (g *gitSource) readAll(prefix string) {
	var paths []string
	for p := range g.files {
		if strings.HasPrefix(p, prefix) {
			paths = append(paths, p)
		}
	}
	g.prefetch(paths)
}

// prefetch reads each missing blob once and shares the bytes across paths.
// Batches limit how much Git's response buffer holds at once.
func (g *gitSource) prefetch(paths []string) {
	var want []*gitBlob
	var shas []string
	seen := map[string]bool{}
	for _, p := range paths {
		b := g.files[p]
		if b == nil || modeKind(b.mode) != "file" || b.read {
			continue
		}
		if data, ok := blobsRead[b.sha]; ok {
			b.data, b.read = data, true
			continue
		}
		want = append(want, b)
		if !seen[b.sha] {
			seen[b.sha] = true
			shas = append(shas, b.sha)
		}
	}
	for batch := range slices.Chunk(shas, 1000) {
		prefetchBatch(batch)
	}
	for _, b := range want {
		if data, ok := blobsRead[b.sha]; ok {
			b.data, b.read = data, true
		}
	}
}

func prefetchBatch(shas []string) {
	o, _, err := gitCmd(0, []byte(strings.Join(shas, "\n")+"\n"), "cat-file", "--batch")
	if err != nil {
		return
	}
	for _, sha := range shas {
		header, body, ok := strings.Cut(o, "\n")
		if !ok {
			return
		}
		h := strings.Fields(header)
		if len(h) != 3 || h[0] != sha || h[1] != "blob" {
			return
		}
		n, err := strconv.Atoi(h[2])
		if err != nil || n < 0 || n >= len(body) || body[n] != '\n' {
			return
		}
		blobsRead[sha] = []byte(body[:n])
		o = body[n+1:]
	}
}

func (g *gitSource) crlfKept(string) bool { return true }

// prefetchAll reads ahead the files of git's index or of a commit that a
// reader is about to read one by one. The working folder needs no read-ahead.
func prefetchAll(from source, paths []string) {
	switch x := from.(type) {
	case *gitSource:
		x.prefetch(paths)
	case *overSource:
		prefetchAll(x.base, paths)
	}
}

func (g *gitSource) allFiles() []string {
	out := make([]string, 0, len(g.files))
	for p := range g.files {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// ---- files laid over a source

// overSource is a source with files laid over it: a record about to be
// written, a file check asks about, a file taken away.
type overSource struct {
	base source
	put  map[string][]byte
	gone map[string]bool
	// onDisk: the files laid over are files on disk that git would commit
	// through its filters (check file), not bytes that are committed already.
	onDisk bool
}

func overlay(base source, rel string, data []byte) *overSource {
	return &overSource{base: base, put: map[string][]byte{rel: data}, gone: map[string]bool{}}
}

func (o *overSource) stat(rel string) (string, int64) {
	if b, ok := o.put[rel]; ok {
		return "file", int64(len(b))
	}
	if o.gone[rel] {
		return "", 0
	}
	for p := range o.put {
		if strings.HasPrefix(p, rel+"/") {
			return "dir", 0
		}
	}
	return o.base.stat(rel)
}

func (o *overSource) entries(dir string) ([]srcEntry, error) {
	var out []srcEntry
	seen := map[string]bool{}
	ents, err := o.base.entries(dir)
	if err != nil {
		return nil, err
	}
	for _, e := range ents {
		if o.gone[dir+"/"+e.name] {
			continue
		}
		if _, ok := o.put[dir+"/"+e.name]; ok {
			e.kind = "file"
		}
		seen[e.name] = true
		out = append(out, e)
	}
	for p := range o.put {
		rest, ok := strings.CutPrefix(p, dir+"/")
		if !ok {
			continue
		}
		name, _, deeper := strings.Cut(rest, "/")
		if seen[name] {
			continue
		}
		seen[name] = true
		kind := "file"
		if deeper {
			kind = "dir"
		}
		out = append(out, srcEntry{name, kind})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out, nil
}

func (o *overSource) bytes(rel string) ([]byte, error) {
	if b, ok := o.put[rel]; ok {
		return b, nil
	}
	if o.gone[rel] {
		return nil, os.ErrNotExist
	}
	return o.base.bytes(rel)
}

func (o *overSource) crlfKept(rel string) bool {
	if _, ok := o.put[rel]; ok {
		return !o.onDisk || !crlfOnCommit(rel)
	}
	return o.base.crlfKept(rel)
}

func (o *overSource) allFiles() []string {
	var out []string
	for _, p := range o.base.allFiles() {
		if _, put := o.put[p]; !put && !o.gone[p] {
			out = append(out, p)
		}
	}
	for p := range o.put {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// pathMode is a file and the mode git holds it with.
type pathMode struct{ path, mode string }

// oddModes lists, in path order, the files under the given paths that git
// holds as an executable file or a submodule: a break of the rule that only
// plain files belong in TopicTree, which a file's kind on disk does not show.
// For the working folder, git's index says.
func oddModes(from source, under []string) []pathMode {
	odd := func(p, mode string) bool {
		if mode != "100755" && mode != "160000" {
			return false
		}
		for _, u := range under {
			if p == u || strings.HasPrefix(p, u+"/") {
				return true
			}
		}
		return false
	}
	var out []pathMode
	switch x := from.(type) {
	case *gitSource:
		for p, b := range x.files {
			if odd(p, b.mode) {
				out = append(out, pathMode{p, b.mode})
			}
		}
	case *overSource:
		for _, m := range oddModes(x.base, under) {
			if _, put := x.put[m.path]; !put && !x.gone[m.path] {
				out = append(out, m)
			}
		}
	case diskSource:
		list, err := git("ls-files", "-s", "-z") // no pathspec: none can read as one
		if err != nil {
			return nil
		}
		for _, e := range strings.Split(list, "\x00") {
			meta, p, ok := strings.Cut(e, "\t")
			if f := strings.Fields(meta); ok && len(f) == 3 && odd(p, f[0]) {
				out = append(out, pathMode{p, f[0]})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].path < out[j].path })
	return out
}

// crlfOnCommit says whether git would turn a file's CRLF into LF when the
// file is committed at this path: its text attribute is set, or auto (a
// record is text), or, without the attribute, core.autocrlf is true or input.
func crlfOnCommit(rel string) bool {
	out, err := git("check-attr", "text", "--", rel)
	if err != nil {
		return false
	}
	switch v := strings.TrimSpace(out[strings.LastIndex(out, ":")+1:]); v {
	case "set", "auto":
		return true
	case "unspecified":
		ac, _ := git("config", "--get", "core.autocrlf")
		return ac == "true" || ac == "input"
	}
	return false
}

// ---- reading through a source

// plainIn says why a path of the source is not read: a symbolic link on the
// way, or something that is not a plain file in its place; "" when it is a
// plain file or absent.
func plainIn(rel string) string {
	_, _, why := statPlain(rel)
	return why
}

// statPlain checks every component of the path and gives the file's size.
func statPlain(rel string) (size int64, missing bool, notPlain string) {
	parts := strings.Split(rel, "/")
	for i := range parts {
		q := strings.Join(parts[:i+1], "/")
		kind, size := src.stat(q)
		last := i == len(parts)-1
		switch {
		case kind == "":
			return 0, true, ""
		case kind == "link":
			return 0, false, q + " is a symbolic link; only plain files belong in TopicTree"
		case last && kind != "file":
			return 0, false, q + " is not a plain file; only plain files belong in TopicTree"
		case !last && kind != "dir":
			return 0, false, q + " is not a folder"
		case last:
			return size, false, ""
		}
	}
	return 0, true, ""
}

// unnormal notes, per file read, what keeps it from being normalized: a byte
// order mark, CRLF line endings, text that is not in NFC. The reader reads
// each file as if it were normalized; check lists these files.
var unnormal = map[string][]string{}

// readPlain reads a file of the store through the source. It never reads
// through a symbolic link or anything that is not a plain file; notPlain then
// says what stands in the way.
func readPlain(rel string) (text string, missing bool, notPlain string) {
	text, missing, notPlain, _ = readPlainLimited(rel, 0)
	return text, missing, notPlain
}

// readPlainLimited reports the size of a file that exceeds limit without
// reading it. A zero limit allows any size.
func readPlainLimited(rel string, limit int64) (text string, missing bool, notPlain string, tooLarge int64) {
	size, missing, notPlain := statPlain(rel)
	if missing || notPlain != "" {
		return "", missing, notPlain, 0
	}
	if limit > 0 && size > limit {
		return "", false, "", size
	}
	b, err := src.bytes(rel)
	if err != nil {
		return "", true, "", 0
	}
	var needs []string
	s := string(b)
	if strings.HasPrefix(s, "\xEF\xBB\xBF") {
		needs = append(needs, "a byte order mark")
	}
	if strings.Contains(s, "\r") && src.crlfKept(rel) {
		needs = append(needs, "CRLF line endings")
	}
	if !norm.NFC.IsNormalString(s) {
		needs = append(needs, "text that is not in NFC")
	}
	if len(needs) > 0 {
		unnormal[rel] = needs
	} else {
		delete(unnormal, rel)
	}
	return normalizeText(b), false, "", 0
}

// plainDir: a path in the store that is a folder, with no symbolic link on
// the way.
func plainDir(rel string) bool {
	parts := strings.Split(rel, "/")
	for i := range parts {
		if kind, _ := src.stat(strings.Join(parts[:i+1], "/")); kind != "dir" {
			return false
		}
	}
	return true
}

// ---- the clock

// clock is the instant a command runs at. TT_TEST_NOW, an RFC 3339 instant,
// stands in for it in tests, so that a case can state a new record's id and
// bytes; under it a second's first id ends 0000.
func clock() (now time.Time, fixed bool) {
	if v := os.Getenv("TT_TEST_NOW"); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			return t, true
		}
	}
	return time.Now(), false
}
