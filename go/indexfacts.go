package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// A file's facts: what reading that file alone gives that other files can
// depend on, under the settings and list files of the store. They are the
// same whatever the other files hold: a page's id is the one its frontmatter
// gives, also when another file holds it first, and so are its items' ids.
// The lookups take what depends on the other files from the store as read.

// fileFacts is one file's facts.
type fileFacts struct {
	path, blob string
	part       string // record, page
	id         string // a record's id; the id a page's frontmatter gives
	kind       string
	ok         bool        // a record file read as a record
	text       string      // a topic record's text, which the topic tree is folded from
	entries    [][2]string // key, value: what the file puts in the maps, sorted
}

// numberWidth is how wide a number of a series is written in a value, so
// that values sort as their numbers do.
const numberWidth = 20

// The maps' keys, each a letter and the key's text:
//
//	i id            the files that hold an id: a record's, a page's, an item's of a page
//	n field, value  the files whose number field holds a value
//	h field, prefix the numbers of a series: values <number> <path>
//	c id            the task pages whose parent is an id
//	t title         the task pages of a title, compared without letter case
//	r id            the files that name an id: replaces, amends, ref, parent, blocked_by, a citation
//	u list, value   the files that hold a value of a list file, or write a name of the tree
//	k kind          the pages of a page kind
//	d kind          the records of a kind: values <time> <path>
func ixKey(letter string, parts ...string) string {
	return letter + "\x1f" + strings.Join(parts, "\x1e")
}

// entryList gives the facts' entries; none for nil.
func (f *fileFacts) entryList() [][2]string {
	if f == nil {
		return nil
	}
	return f.entries
}

func (f *fileFacts) encode(w *ixWriter) {
	for _, s := range []string{f.path, f.blob, f.part, f.id, f.kind, f.text} {
		w.str(s)
	}
	ok := 0
	if f.ok {
		ok = 1
	}
	w.num(ok)
	w.num(len(f.entries))
	for _, e := range f.entries {
		w.str(e[0])
		w.str(e[1])
	}
}

func decodeFacts(r *ixReader) *fileFacts {
	f := &fileFacts{}
	for _, s := range []*string{&f.path, &f.blob, &f.part, &f.id, &f.kind, &f.text} {
		*s = r.str()
	}
	f.ok = r.num() == 1
	n := r.num()
	f.entries = make([][2]string, 0, min(n, len(r.b)))
	for ; n > 0 && !r.bad; n-- {
		k := r.str()
		f.entries = append(f.entries, [2]string{k, r.str()})
	}
	return f
}

// factsSame says whether two files' facts put the same entries.
func factsSame(a, b *fileFacts) bool {
	if (a == nil) != (b == nil) {
		return false
	}
	if a == nil {
		return true
	}
	if a.part != b.part || a.id != b.id || a.kind != b.kind || a.ok != b.ok || a.text != b.text || len(a.entries) != len(b.entries) {
		return false
	}
	for i := range a.entries {
		if a.entries[i] != b.entries[i] {
			return false
		}
	}
	return true
}

// recordPath says whether the records folder's walk (recordFiles) reads a
// path as a record file.
func recordPath(rel, mode string, s *Settings) bool {
	if s.Records == "" || !strings.HasPrefix(rel, s.Records) || (mode != "100644" && mode != "100755") {
		return false
	}
	tail := strings.TrimPrefix(rel, s.Records)
	parts := strings.Split(tail, "/")
	for i, p := range parts {
		if strings.HasPrefix(p, ".") {
			return false
		}
		if i < len(parts)-1 && s.Unread(s.Records+strings.Join(parts[:i+1], "/")+"/") {
			return false
		}
	}
	return !s.Unread(rel) && reRecTail.MatchString(tail)
}

// pageReadPath says whether reading the pages looks at a path.
func pageReadPath(rel string, s *Settings) bool {
	return len(s.Kinds) > 0 && pageCandidate(rel, s) && (s.KindKey != "" || kindAt(rel, s) != nil)
}

// factsReader reads files alone, for their facts.
type factsReader struct {
	s  *Settings
	ls *Lists
	c  *Catalog // a catalog of no file: the steps that read a page write into it
}

func newFactsReader(s *Settings, ls *Lists) *factsReader {
	c := newCatalog(s, ls)
	c.closedTree()
	return &factsReader{s: s, ls: ls, c: c}
}

// read gives the facts of a file of a source, nil when it is no record file
// and is read as no page. The source is the one the store is read from.
func (fr *factsReader) read(from source, rel, mode, blob string) *fileFacts {
	var f *fileFacts
	keep := unnormal
	unnormal = map[string][]string{}
	withSource(from, func() {
		switch {
		case recordPath(rel, mode, fr.s):
			f = fr.record(rel)
		case pageReadPath(rel, fr.s):
			f = fr.page(rel)
		}
	})
	unnormal = keep
	if f != nil {
		f.blob = blob
		sortEntries(f)
	}
	return f
}

func sortEntries(f *fileFacts) {
	sort.Slice(f.entries, func(i, j int) bool {
		a, b := f.entries[i], f.entries[j]
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		return a[1] < b[1]
	})
	out := f.entries[:0]
	for i, e := range f.entries {
		if i == 0 || e != f.entries[i-1] {
			out = append(out, e)
		}
	}
	f.entries = out
}

func (fr *factsReader) record(rel string) *fileFacts {
	r, ok := readRecordFile(rel, fr.s, fr.ls)
	f := &fileFacts{path: rel, part: "record", id: r.ID, kind: r.Kind}
	add := func(key, v string) { f.entries = append(f.entries, [2]string{key, v}) }
	if r.ID != "" {
		add(ixKey("i", r.ID), rel) // every file that holds an id, the second record too
	}
	if !ok {
		return f
	}
	f.ok = true
	if r.Kind == "topic" {
		if b, err := src.bytes(rel); err == nil {
			f.text = string(b)
		}
	}
	fr.fields(f, r)
	for _, key := range []string{"replaces", "amends", "ref"} {
		if v := r.one[key]; v != "" {
			add(ixKey("r", v), rel)
		}
	}
	fr.names(f, r, []string{"topic", "also", "detail", "slug", "under", "from", "related"})
	add(ixKey("d", r.Kind), r.Time+"\x1f"+rel) // a time that is no local time is "", before every other

	return f
}

func (fr *factsReader) page(rel string) *fileFacts {
	s, c := fr.s, fr.c
	c.byID, c.dupAnchor, c.pageProblems = map[string]*Item{}, map[string]bool{}, nil
	pg := c.readPage(rel)
	if pg == nil {
		return nil
	}
	f := &fileFacts{path: rel, part: "page", id: pg.ID, kind: pg.Kind.Name}
	add := func(key, v string) { f.entries = append(f.entries, [2]string{key, v}) }
	add(ixKey("k", pg.Kind.Name), rel)
	pg.held = pg.ID
	pg.place = c.place(pg.FM, true)
	c.pageItems(pg)
	for id := range c.byID {
		add(ixKey("i", id), rel)
	}
	for id := range c.dupAnchor {
		add(ixKey("i", id), rel)
	}
	if pg.ID != "" {
		add(ixKey("i", pg.ID), rel)
	}
	if pg.FM != nil {
		fr.fields(f, pg.FM)
		for _, it := range pg.items {
			if it.Part != "page" {
				fr.listValues(f, it.Fields)
			}
		}
		fr.names(f, pg.FM, []string{"topic", "also", "detail"})
	}
	if s.TodoKind != "" && pg.Kind.Name == s.TodoKind {
		v := parentOfPage(pg)
		add(ixKey("c", v), rel) // "" too: the tasks that name no parent
		if v != "" {
			add(ixKey("r", v), rel)
		}
		if pg.BlockedBy != "" {
			add(ixKey("r", pg.BlockedBy), rel)
		}
		add(ixKey("t", foldKey(pg.Title)), rel)
		if fr.ls != nil && fr.ls.Owner != nil {
			for _, o := range pg.Owner {
				add(ixKey("u", fr.ls.Owner.Path, o), rel)
			}
		}
	}
	for _, line := range pg.Lines {
		for _, id := range citedIDs(line) {
			add(ixKey("r", id), rel)
		}
	}
	return f
}

// fields puts a record's, or a page's frontmatter's, number and list values.
func (fr *factsReader) fields(f *fileFacts, r *RecordFile) {
	var fvs []*FieldValue
	for _, fv := range r.fields {
		fvs = append(fvs, fv)
	}
	fr.listValues(f, fvs)
	for name, fv := range r.fields {
		if fv == nil || fv.Field == nil || fv.Field.Type != "serial" || fv.One == "" {
			continue
		}
		if fv.State == "value" {
			f.entries = append(f.entries, [2]string{ixKey("n", name, fv.One), f.path})
		}
		if sr := seriesOf(fv.Field, fv.One); sr != nil {
			if n, err := strconv.Atoi(strings.TrimPrefix(fv.One, sr.Prefix)); err == nil && n > 0 {
				f.entries = append(f.entries, [2]string{ixKey("h", name, sr.Prefix), fmt.Sprintf("%0*d\x1f%s", numberWidth, n, f.path)})
			}
		}
	}
}

// listValues puts the values of list fields.
func (fr *factsReader) listValues(f *fileFacts, fvs []*FieldValue) {
	if fr.ls == nil {
		return
	}
	for _, fv := range fvs {
		if fv == nil || fv.Field == nil || fv.Field.Type != "list" || fv.State != "value" {
			continue
		}
		lf := fr.ls.Fields[fv.Field.Name]
		if lf == nil {
			continue
		}
		for _, v := range append([]string{fv.One}, fv.Many...) {
			if v != "" {
				f.entries = append(f.entries, [2]string{ixKey("u", lf.Path, v), f.path})
			}
		}
	}
}

// names puts the names of the tree a file writes, as written.
func (fr *factsReader) names(f *fileFacts, r *RecordFile, keys []string) {
	if fr.ls == nil || fr.ls.Tree == nil {
		return
	}
	for _, key := range keys {
		hv := r.Header[key]
		if hv == nil || hv.Empty {
			continue
		}
		var vs []string
		switch hv.Shape {
		case "a single value":
			vs = []string{hv.Text}
		case "a list":
			vs = hv.Items
		}
		for _, v := range vs {
			f.entries = append(f.entries, [2]string{ixKey("u", fr.ls.Tree.Path, v), f.path})
		}
	}
}
