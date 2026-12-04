package main

import (
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// The questions a write asks about files other than the ones it changes.
// Each is asked by its key and answered for that key alone: no question asks
// for every page or record, so an answer can come from a kept index as well as
// from the store as read.

// lookups answers those questions for one store.
type lookups interface {
	// holders gives what holds an id: the record, the pages whose
	// frontmatter gives it, and the item a blocked_by may name by it.
	holders(id string) idHolders
	// pageAt gives the page read at a path, nil for none.
	pageAt(path string) *PageFile
	// highest gives the highest number of a series of a number field that a
	// page or a record holds, 0 when none holds one.
	highest(f *Field, sr *Series) int
	// numbered gives the pages and the records whose number field holds a
	// value.
	numbered(f *Field, v string) numberHeld
	// children gives the task pages whose parent is an id, by path.
	children(id string) []*PageFile
	// twins gives the open task pages of a topic and title, both compared
	// without the spaces around them and without letter case, by path.
	twins(topic, title string) []*PageFile
	// refsTo gives the files that name an id: a record's replaces, amends or
	// ref; a task page's parent or blocked_by; a page line that cites it.
	refsTo(id string) []fileRef
	// users gives the files that hold a value of a list file: in a list
	// field of a record, of a page's frontmatter or of its entries and
	// checkboxes, or among a task page's owners; for the tree's list file, a
	// name as written in a topic, also or detail, and in a topic record's
	// slug, under, from or related.
	users(list, value string) []fileRef
	// topicTree gives the tree as its list file and the topic records fold
	// it: nodes, names, earlier names, open topics.
	topicTree() *topicTree
	// ofKind gives the pages of a page kind, by path.
	ofKind(kind string) []*PageFile
	// recent gives the items of the records of a kind written at a time or
	// later, in the order find lists them.
	recent(kind, since string) []*Item
}

// idHolders is what holds one id.
type idHolders struct {
	record  *RecordFile // the record that holds it, nil for none
	pages   []*PageFile // the pages whose frontmatter gives it, by path: the first keeps it when no record holds it
	item    *Item       // the record's, the topic's, the page's, or the entry's or checkbox's that carries it as an anchor
	anchors bool        // an anchor that an earlier item of a page carries too: no one item has it as its id
}

// keeper is the page that keeps the id, nil when a record holds it or no
// page does.
func (h idHolders) keeper() *PageFile {
	if h.record != nil || len(h.pages) == 0 {
		return nil
	}
	return h.pages[0]
}

// taken says whether a record or a page holds the id, so a new one may not
// take it.
func (h idHolders) taken() bool { return h.record != nil || len(h.pages) > 0 }

// numberHeld is what holds one value of a number field.
type numberHeld struct {
	pages   []*PageFile   // by path
	records []*RecordFile // by time and id
}

// fileRef is one file a lookup names, and the key it names it by.
type fileRef struct {
	key  string      // replaces, amends, ref, parent, blocked_by, cites; a field's name for a list value
	rec  *RecordFile // the record, or the page's frontmatter
	page *PageFile   // nil for a record
}

// topicTree is the tree as its list file and the topic records fold it.
type topicTree struct {
	nodes    map[string]*TreeNode // by current name
	alias    map[string]*TreeNode // by earlier name
	aliasHow map[string]string    // an open topic's earlier name -> how it left it: renamed to, merged into
	topics   []*TopicState
}

// resolve finds a node by its name or by a name it had before.
func (t *topicTree) resolve(name string) *TreeNode {
	if n := t.nodes[name]; n != nil {
		return canon(n)
	}
	return canon(t.alias[name])
}

// lookups answers the questions from the store as read.
func (c *Catalog) lookups() lookups { return readLookups{c} }

// readLookups answers each question from the catalog of a store as read.
type readLookups struct{ c *Catalog }

func (l readLookups) holders(id string) idHolders {
	c := l.c
	return idHolders{record: c.ByID[id], pages: c.pagesHolding[id], item: c.byID[id], anchors: c.dupAnchor[id]}
}

func (l readLookups) pageAt(p string) *PageFile {
	ps := l.c.Pages
	i := sort.Search(len(ps), func(i int) bool { return ps[i].Path >= p })
	if i < len(ps) && ps[i].Path == p {
		return ps[i]
	}
	return nil
}

func (l readLookups) highest(f *Field, sr *Series) int {
	high := 0
	see := func(r *RecordFile) {
		if r == nil {
			return
		}
		fv := r.fields[f.Name]
		if fv == nil || fv.One == "" || seriesOf(f, fv.One) != sr {
			return
		}
		if n, err := strconv.Atoi(strings.TrimPrefix(fv.One, sr.Prefix)); err == nil && n > high {
			high = n
		}
	}
	for _, pg := range l.c.Pages {
		see(pg.FM)
	}
	for _, r := range l.c.Records {
		see(r)
	}
	return high
}

func (l readLookups) numbered(f *Field, v string) numberHeld {
	var out numberHeld
	if f == nil || v == "" {
		return out
	}
	holds := func(r *RecordFile) bool {
		fv := r.fields[f.Name]
		return fv != nil && fv.State == "value" && fv.One == v
	}
	for _, pg := range l.c.Pages {
		if pg.FM != nil && holds(pg.FM) {
			out.pages = append(out.pages, pg)
		}
	}
	for _, r := range l.c.Records {
		if holds(r) {
			out.records = append(out.records, r)
		}
	}
	return out
}

func (l readLookups) children(id string) []*PageFile {
	var out []*PageFile
	for _, x := range l.c.Pages {
		if x.Kind.Name == l.c.S.TodoKind && parentOfPage(x) == id {
			out = append(out, x)
		}
	}
	return out
}

func (l readLookups) twins(topic, title string) []*PageFile {
	s := l.c.S
	want := [2]string{foldKey(topic), foldKey(title)}
	var out []*PageFile
	for _, pg := range l.c.Pages {
		if pg.Kind.Name != s.TodoKind || isClosed(stateCategory(s, pg.stateOrFirst(s))) {
			continue
		}
		if [2]string{foldKey(pageTopicName(pg)), foldKey(pg.Title)} == want {
			out = append(out, pg)
		}
	}
	return out
}

// foldKey writes a text so that two texts give one key exactly when
// strings.EqualFold holds for them without the spaces around them: each
// character as the smallest of those it folds to.
func foldKey(t string) string {
	t = strings.TrimSpace(t)
	var b strings.Builder
	for _, r := range t {
		least := r
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			if f < least {
				least = f
			}
		}
		b.WriteRune(least)
	}
	return b.String()
}

func (l readLookups) refsTo(id string) []fileRef {
	var out []fileRef
	if id == "" {
		return out
	}
	for _, pg := range l.c.Pages {
		if pg.FM == nil {
			continue
		}
		if pg.Kind.Name == l.c.S.TodoKind {
			if parentOfPage(pg) == id {
				out = append(out, fileRef{key: "parent", rec: pg.FM, page: pg})
			}
			if pg.BlockedBy == id {
				out = append(out, fileRef{key: "blocked_by", rec: pg.FM, page: pg})
			}
		}
		for _, line := range pg.Lines {
			if contains(citedIDs(line), id) {
				out = append(out, fileRef{key: "cites", rec: pg.FM, page: pg})
				break
			}
		}
	}
	for _, r := range l.c.Records {
		for _, key := range []string{"replaces", "amends", "ref"} {
			if r.one[key] == id {
				out = append(out, fileRef{key: key, rec: r})
			}
		}
	}
	return out
}

func (l readLookups) users(list, value string) []fileRef {
	c := l.c
	var out []fileRef
	if c.L == nil || list == "" {
		return out
	}
	// The name of the first field of a set of values that reads the list
	// file and holds the value, "" for none.
	inFields := func(fvs []*FieldValue) string {
		for _, fv := range fvs {
			if fv == nil || fv.Field == nil || fv.Field.Type != "list" || fv.State != "value" {
				continue
			}
			if lf := c.L.Fields[fv.Field.Name]; lf == nil || lf.Path != list {
				continue
			}
			if fv.One == value || contains(fv.Many, value) {
				return fv.Field.Name
			}
		}
		return ""
	}
	own := func(r *RecordFile) []*FieldValue {
		var names []string
		for n := range r.fields {
			names = append(names, n)
		}
		sort.Strings(names)
		var fvs []*FieldValue
		for _, n := range names {
			fvs = append(fvs, r.fields[n])
		}
		return fvs
	}
	if c.L.Tree != nil && c.L.Tree.Path == list {
		return l.namers(value)
	}
	for _, pg := range c.Pages {
		if pg.FM == nil {
			continue
		}
		key := inFields(own(pg.FM))
		for _, it := range pg.items {
			if key == "" && it.Part != "page" {
				key = inFields(it.Fields)
			}
		}
		if key == "" && c.L.Owner != nil && c.L.Owner.Path == list && pg.Kind.Name == c.S.TodoKind && contains(pg.Owner, value) {
			key = "owner"
		}
		if key != "" {
			out = append(out, fileRef{key: key, rec: pg.FM, page: pg})
		}
	}
	for _, r := range c.Records {
		if key := inFields(own(r)); key != "" {
			out = append(out, fileRef{key: key, rec: r})
		}
	}
	return out
}

// namers gives the files that write a name of the tree, as written: a
// value of a key, or an item of a list.
func (l readLookups) namers(name string) []fileRef {
	var out []fileRef
	names := func(r *RecordFile, keys []string) string {
		for _, key := range keys {
			hv := r.Header[key]
			if hv == nil || hv.Empty {
				continue
			}
			if (hv.Shape == "a single value" && hv.Text == name) || (hv.Shape == "a list" && contains(hv.Items, name)) {
				return key
			}
		}
		return ""
	}
	for _, pg := range l.c.Pages {
		if pg.FM == nil {
			continue
		}
		if key := names(pg.FM, []string{"topic", "also", "detail"}); key != "" {
			out = append(out, fileRef{key: key, rec: pg.FM, page: pg})
		}
	}
	for _, r := range l.c.Records {
		if key := names(r, []string{"topic", "also", "detail", "slug", "under", "from", "related"}); key != "" {
			out = append(out, fileRef{key: key, rec: r})
		}
	}
	return out
}

func (l readLookups) topicTree() *topicTree { return &l.c.topicTree }

func (l readLookups) ofKind(kind string) []*PageFile {
	var out []*PageFile
	for _, pg := range l.c.Pages {
		if pg.Kind.Name == kind {
			out = append(out, pg)
		}
	}
	return out
}

func (l readLookups) recent(kind, since string) []*Item {
	var out []*Item
	for _, it := range l.c.Items {
		if it.Part == "record" && it.Topic == nil && it.Kind == kind && it.Rec != nil && it.Rec.Time >= since {
			out = append(out, it)
		}
	}
	return out
}
