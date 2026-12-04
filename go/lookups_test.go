package main

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// The loops the lookups took the place of, as they were written, so each
// lookup can be held to the answer its loop gave.

// loopNextNumber is the old nextNumber: over every page and record.
func loopNextNumber(c *Catalog, f *Field, sr *Series) string {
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
	for _, pg := range c.Pages {
		see(pg.FM)
	}
	for _, r := range c.Records {
		see(r)
	}
	return sr.Prefix + strconv.Itoa(high+1)
}

// loopPagesNumbered is the old pagesNumbered.
func loopPagesNumbered(c *Catalog, v string) []*PageFile {
	f := serialField(c.S)
	if f == nil || v == "" {
		return nil
	}
	var out []*PageFile
	for _, pg := range c.Pages {
		if fv := pg.FM.fields[f.Name]; fv != nil && fv.State == "value" && fv.One == v {
			out = append(out, pg)
		}
	}
	return out
}

// loopNumberHolders is the old numberHolders: every value's holders.
func loopNumberHolders(sto *Store) map[string][][2]string {
	out := map[string][][2]string{}
	if sto == nil || sto.Cat == nil {
		return out
	}
	f := serialField(sto.Settings)
	if f == nil {
		return out
	}
	see := func(r *RecordFile, id string) {
		if r == nil {
			return
		}
		if fv := r.fields[f.Name]; fv != nil && fv.State == "value" && fv.One != "" {
			out[fv.One] = append(out[fv.One], [2]string{id, r.Path})
		}
	}
	for _, pg := range sto.Cat.Pages {
		see(pg.FM, pg.ID)
	}
	for _, r := range sto.Cat.Records {
		see(r, r.ID)
	}
	return out
}

// loopSerialFirst is the old serialAlone's search: the first path, before
// the page's own, of another holder of its value.
func loopSerialFirst(c *Catalog, f *Field, v, p string, was *PageFile) string {
	first := ""
	hold := func(r *RecordFile) {
		if fv := r.fields[f.Name]; fv != nil && fv.State == "value" && fv.One == v && r.Path < p && (first == "" || r.Path < first) {
			first = r.Path
		}
	}
	for _, x := range c.Pages {
		if x != was {
			hold(x.FM)
		}
	}
	for _, r := range c.Records {
		hold(r)
	}
	return first
}

// loopOpenChildren is the old openChildren.
func loopOpenChildren(sto *Store, id string) []*PageFile {
	var out []*PageFile
	for _, x := range sto.Cat.Pages {
		if x.Kind.Name == sto.Settings.TodoKind && parentOfPage(x) == id && !isClosed(stateCategory(sto.Settings, x.stateOrFirst(sto.Settings))) {
			out = append(out, x)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// loopTwins is the old openTwin's test, every page that passes it in order:
// openTwin took the first, the clash search on a remote went through all.
func loopTwins(sto *Store, topic, title string) []*PageFile {
	same := func(a, b string) bool { return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) }
	var out []*PageFile
	for _, pg := range sto.Cat.Pages {
		if pg.Kind.Name != sto.Settings.TodoKind || isClosed(stateCategory(sto.Settings, pg.stateOrFirst(sto.Settings))) {
			continue
		}
		t := ""
		if pg.place != nil && pg.place.topic != nil {
			t = pg.place.topic.Name
		} else if pg.FM != nil {
			t = pg.FM.one["topic"]
		}
		if same(t, topic) && same(pg.Title, title) {
			out = append(out, pg)
		}
	}
	return out
}

// loopStoredPlaces is the old storedPlaces' search over every item.
func loopStoredPlaces(sto *Store, old string) []*Item {
	var todos []*Item
	for _, it := range sto.Cat.Items {
		if it.Todo && it.ID != "" && it.BlockedBy == old {
			todos = append(todos, it)
		}
	}
	sort.Slice(todos, func(i, j int) bool { return todos[i].Path < todos[j].Path })
	return todos
}

// loopOfKind is the old gate's search for a kind's pages.
func loopOfKind(c *Catalog, kind string) []*PageFile {
	var pages []*PageFile
	for _, pg := range c.Pages {
		if pg.Kind.Name == kind {
			pages = append(pages, pg)
		}
	}
	return pages
}

// loopRecent is the old duplicate search's test of kind and time, over every
// item.
func loopRecent(c *Catalog, kind, since string) []*Item {
	var out []*Item
	for _, it := range c.Items {
		if it.Kind != kind || it.Topic != nil {
			continue
		}
		if it.Rec.Time < since {
			continue
		}
		out = append(out, it)
	}
	return out
}

// loopResolve is the old resolve, on the catalog's own maps.
func loopResolve(c *Catalog, name string) *TreeNode {
	if n := c.nodes[name]; n != nil {
		return canon(n)
	}
	return canon(c.alias[name])
}

// loopPageAt is the old search of the check-in for the page at a path.
func loopPageAt(c *Catalog, p string) *PageFile {
	var out *PageFile
	for _, pg := range c.Pages {
		if pg.Path == p {
			out = pg
		}
	}
	return out
}

// loopRefsTo reads what names an id from the items: a record item's keys,
// a task page item's parent and blocked_by, a page's lines.
func loopRefsTo(c *Catalog, id string) []string {
	var out []string
	if id == "" {
		return out
	}
	for _, it := range c.Items {
		switch {
		case it.Part == "record" && it.Topic == nil:
			for _, key := range []string{"replaces", "amends", "ref"} {
				if it.Rec.one[key] == id {
					out = append(out, key+" "+it.Path)
				}
			}
		case it.Part == "page" && it.Todo:
			if it.ParentID == id {
				out = append(out, "parent "+it.Path)
			}
			if it.BlockedBy == id {
				out = append(out, "blocked_by "+it.Path)
			}
		}
		if it.Part == "page" && strings.Contains(strings.Join(it.Page.Lines, "\n"), id) {
			for _, l := range it.Page.Lines {
				if contains(citedIDs(l), id) {
					out = append(out, "cites "+it.Path)
					break
				}
			}
		}
	}
	// A topic's records are items of one topic: each record names on its own.
	for _, it := range c.Items {
		if it.Topic == nil {
			continue
		}
		for _, r := range it.Topic.Records {
			for _, key := range []string{"replaces", "amends", "ref"} {
				if r.one[key] == id {
					out = append(out, key+" "+r.Path)
				}
			}
		}
	}
	sort.Strings(out)
	return out
}

// loopUsers reads the files that hold a list value from the items: the
// fields of each record, page, entry and checkbox, a task's owners.
func loopUsers(c *Catalog, list, value string) []string {
	if c.L.Tree != nil && c.L.Tree.Path == list {
		return loopNamers(c, value)
	}
	seen := map[string]bool{}
	var out []string
	add := func(p string) {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	holds := func(fvs []*FieldValue) bool {
		for _, fv := range fvs {
			if fv != nil && fv.Field != nil && fv.Field.Type == "list" && fv.State == "value" && c.L.Fields[fv.Field.Name] != nil &&
				c.L.Fields[fv.Field.Name].Path == list && (fv.One == value || contains(fv.Many, value)) {
				return true
			}
		}
		return false
	}
	values := func(r *RecordFile) []*FieldValue {
		var fvs []*FieldValue
		for _, fv := range r.fields {
			fvs = append(fvs, fv)
		}
		return fvs
	}
	for _, it := range c.Items {
		switch {
		case it.Topic != nil:
			for _, r := range it.Topic.Records {
				if holds(values(r)) {
					add(r.Path)
				}
			}
		case it.Part == "record":
			if holds(values(it.Rec)) {
				add(it.Path)
			}
		case it.Part == "page":
			if holds(values(it.Page.FM)) || (it.Todo && c.L.Owner != nil && c.L.Owner.Path == list && contains(it.Owner, value)) {
				add(it.Path)
			}
		default:
			if holds(it.Fields) {
				add(it.Path)
			}
		}
	}
	sort.Strings(out)
	return out
}

// loopNamers reads the files that write a name of the tree by reading each
// file's frontmatter again with YAML.
func loopNamers(c *Catalog, name string) []string {
	var out []string
	writes := func(p string, keys ...string) bool {
		m, ok := frontmatterTexts3(normalizeText(fileBytes(p)))
		if !ok {
			return false
		}
		for _, key := range keys {
			if contains(m[key], name) {
				return true
			}
		}
		return false
	}
	for _, pg := range c.Pages {
		if writes(pg.Path, "topic", "also", "detail") {
			out = append(out, pg.Path)
		}
	}
	for _, r := range c.Records {
		if writes(r.Path, "topic", "also", "detail", "slug", "under", "from", "related") {
			out = append(out, r.Path)
		}
	}
	sort.Strings(out)
	return out
}

// fileBytes reads a file of the store the process is in.
func fileBytes(p string) []byte {
	b, _ := os.ReadFile(p)
	return b
}

// paths writes out a list of pages.
func paths(ps []*PageFile) string {
	var out []string
	for _, pg := range ps {
		out = append(out, pg.Path)
	}
	return strings.Join(out, " ")
}

// itemNames writes out a list of items.
func itemNames(its []*Item) string {
	var out []string
	for _, it := range its {
		out = append(out, it.Part+":"+it.ID+":"+it.Path)
	}
	return strings.Join(out, " ")
}

// storeKeys are the keys a store's own files give, a few missing ones with
// them: ids, numbers, task topics and titles, list values.
type storeKeys struct {
	ids, numbers []string
	twins        [][2]string
	values       [][2]string // list file, value
}

func keysOf(sto *Store) storeKeys {
	c := sto.Cat
	var k storeKeys
	seen := map[string]bool{}
	id := func(v string) {
		if !seen[v] {
			seen[v] = true
			k.ids = append(k.ids, v)
		}
	}
	for _, r := range c.Records {
		id(r.ID)
		for _, key := range []string{"replaces", "amends", "ref"} {
			if v := r.one[key]; v != "" {
				id(v)
			}
		}
	}
	for _, pg := range c.Pages {
		if pg.held != "" {
			id(pg.held)
		}
		if v := parentOfPage(pg); v != "" {
			id(v)
		}
		if pg.BlockedBy != "" {
			id(pg.BlockedBy)
		}
		for _, it := range pg.items {
			if it.ID != "" {
				id(it.ID)
			}
		}
		for _, l := range pg.Lines {
			for _, v := range citedIDs(l) {
				id(v)
			}
		}
		if pg.Kind.Name == c.S.TodoKind {
			t := pageTopicName(pg)
			k.twins = append(k.twins, [2]string{t, pg.Title}, [2]string{"  " + strings.ToUpper(t) + " ", strings.ToLower(pg.Title) + "\t"}, [2]string{t, pg.Title + " more"})
		}
	}
	for anchor := range c.dupAnchor {
		id(anchor)
	}
	id("")
	id("20000101-000000-nobody-0000")
	id("no-such-page")
	if f := serialField(c.S); f != nil {
		seenN := map[string]bool{}
		for _, r := range append(pageFronts(c), c.Records...) {
			if fv := r.fields[f.Name]; fv != nil && fv.One != "" && !seenN[fv.One] {
				seenN[fv.One] = true
				k.numbers = append(k.numbers, fv.One)
			}
		}
		for _, sr := range f.Series {
			k.numbers = append(k.numbers, sr.Prefix+"999999", sr.Prefix+"0")
		}
	}
	k.numbers = append(k.numbers, "", "Q1")
	k.twins = append(k.twins, [2]string{"", ""}, [2]string{"no-such-topic", "No such title"})
	if c.L != nil {
		var files []*ListFile
		for _, lf := range c.L.Fields {
			files = append(files, lf)
		}
		files = append(files, c.L.Owner, c.L.Tree)
		for _, lf := range files {
			if lf == nil {
				continue
			}
			for _, v := range lf.Values {
				k.values = append(k.values, [2]string{lf.Path, v.Name})
				for _, w := range v.Was {
					k.values = append(k.values, [2]string{lf.Path, w})
				}
			}
			if lf == c.L.Tree {
				for name := range c.nodes {
					k.values = append(k.values, [2]string{lf.Path, name})
				}
				for name := range c.alias {
					k.values = append(k.values, [2]string{lf.Path, name})
				}
			}
			k.values = append(k.values, [2]string{lf.Path, "no-such-value"})
		}
		sort.Slice(k.values, func(i, j int) bool {
			return k.values[i][0]+"\x00"+k.values[i][1] < k.values[j][0]+"\x00"+k.values[j][1]
		})
	}
	return k
}

// pageFronts gives the frontmatter of each page.
func pageFronts(c *Catalog) []*RecordFile {
	var out []*RecordFile
	for _, pg := range c.Pages {
		out = append(out, pg.FM)
	}
	return out
}

// Each lookup gives what the loop it took the place of gave, on every example
// store, for the keys the store's files hold and for missing ones.
// The lookups the kept index answers give the same.
func TestLookupsAreTheLoops(t *testing.T) {
	stores := sampledStores(t)
	if len(stores) < 10 {
		t.Fatalf("only %d example stores found", len(stores))
	}
	asked, found := map[string]int{}, map[string]int{}
	for _, d := range stores {
		_, base := copyAt(t, d)
		sto := loadStore(base)
		if sto.Cat == nil {
			continue
		}
		compareLookups(t, d, sto, sto.Cat.lookups(), asked, found)
		l := sto.Cat.indexed()
		if _, ok := l.(indexLookups); !ok {
			if indexSettings(sto.Settings) {
				t.Errorf("%s: the index answers no lookups", d)
			}
			continue
		}
		compareLookups(t, d+" (index)", sto, l, asked, found)
	}
	for _, name := range []string{"holders", "pageAt", "highest", "numbered", "children", "twins", "refsTo", "users", "topicTree", "ofKind", "recent"} {
		if found[name] == 0 {
			t.Errorf("%s never found anything in %d questions", name, asked[name])
		}
	}
	t.Logf("%d stores; asked %v; found something %v", len(stores), asked, found)
}

// compareLookups asks each lookup about the keys a store's files hold, and
// missing ones, and holds it to the loop it took the place of.
func compareLookups(t *testing.T, d string, sto *Store, l lookups, asked, found map[string]int) {
	t.Helper()
	c := sto.Cat
	{
		k := keysOf(sto)
		fail := func(what, key, got, want string) {
			t.Helper()
			t.Errorf("%s, %s %q:\nlookup: %s\nloop:   %s", d, what, key, got, want)
		}

		// holders: the id allocator's test, the page and the record that keep an
		// id, every page that gives it, the item blocked_by names by it.
		for _, id := range k.ids {
			asked["holders"]++
			h := l.holders(id)
			if h.taken() {
				found["holders"]++
			}
			if got, want := h.taken(), c.ByID[id] != nil || c.pageByID[id] != nil; got != want {
				fail("taken", id, fmt.Sprint(got), fmt.Sprint(want))
			}
			if got, want := h.keeper(), c.pageByID[id]; got != want {
				fail("keeper", id, fmt.Sprint(got), fmt.Sprint(want))
			}
			if h.record != c.ByID[id] {
				fail("record", id, fmt.Sprint(h.record), fmt.Sprint(c.ByID[id]))
			}
			var giving []*PageFile
			for _, pg := range c.Pages {
				if pg.held == id && id != "" {
					giving = append(giving, pg)
				}
			}
			if got, want := paths(h.pages), paths(giving); got != want {
				fail("pages giving", id, got, want)
			}
			if h.item != c.byID[id] || h.anchors != c.dupAnchor[id] {
				fail("item", id, fmt.Sprint(h.item, h.anchors), fmt.Sprint(c.byID[id], c.dupAnchor[id]))
			}
		}

		// pageAt: the check-in's search by path.
		for _, pg := range append(append([]*PageFile{}, c.Pages...), &PageFile{Path: "no/such.md"}, &PageFile{Path: ""}) {
			asked["pageAt"]++
			if l.pageAt(pg.Path) != nil {
				found["pageAt"]++
			}
			if got, want := l.pageAt(pg.Path), loopPageAt(c, pg.Path); got != want {
				fail("pageAt", pg.Path, fmt.Sprint(got), fmt.Sprint(want))
			}
		}

		// highest and numbered: a new task's number, the pages a number names,
		// the holders of a number on a remote, a number held twice.
		if f := serialField(c.S); f != nil {
			for i := range f.Series {
				asked["highest"]++
				sr := &f.Series[i]
				if l.highest(f, sr) > 0 {
					found["highest"]++
				}
				if got, want := sr.Prefix+strconv.Itoa(l.highest(f, sr)+1), loopNextNumber(c, f, sr); got != want {
					fail("highest", sr.Prefix, got, want)
				}
			}
		}
		every := loopNumberHolders(sto)
		for _, v := range k.numbers {
			asked["numbered"]++
			if len(numberHolders(sto, v)) > 0 {
				found["numbered"]++
			}
			if got, want := paths(pagesNumbered(c, v)), paths(loopPagesNumbered(c, v)); got != want {
				fail("pagesNumbered", v, got, want)
			}
			if got, want := fmt.Sprint(numberHolders(sto, v)), fmt.Sprint(every[v]); got != want && !(len(every[v]) == 0 && len(numberHolders(sto, v)) == 0) {
				fail("numberHolders", v, got, want)
			}
			if f := serialField(c.S); f != nil {
				for _, pg := range append(append([]*PageFile{nil}, c.Pages...), &PageFile{Path: "zzzz.md"}) {
					p := "zzzz.md"
					if pg != nil {
						p = pg.Path
					}
					first := ""
					hold := func(r *RecordFile) {
						if r.Path < p && (first == "" || r.Path < first) {
							first = r.Path
						}
					}
					held := l.numbered(f, v)
					for _, x := range held.pages {
						if x != pg {
							hold(x.FM)
						}
					}
					for _, r := range held.records {
						hold(r)
					}
					if want := loopSerialFirst(c, f, v, p, pg); first != want && v != "" {
						fail("held twice", v+" "+p, first, want)
					}
				}
			}
		}

		// children: the open tasks under a task, also for a page without an id.
		for _, id := range append(k.ids, "") {
			asked["children"]++
			if len(l.children(id)) > 0 {
				found["children"]++
			}
			if got, want := paths(openChildren(sto, &PageFile{ID: id})), paths(loopOpenChildren(sto, id)); got != want {
				fail("children", id, got, want)
			}
		}

		// twins: an open task of a topic and title.
		for _, tw := range k.twins {
			asked["twins"]++
			if len(l.twins(tw[0], tw[1])) > 0 {
				found["twins"]++
			}
			if got, want := paths(l.twins(tw[0], tw[1])), paths(loopTwins(sto, tw[0], tw[1])); got != want {
				fail("twins", tw[0]+" / "+tw[1], got, want)
			}
		}

		// refsTo: the places that name an id by blocked_by, and what names an
		// id, read from the items.
		for _, id := range k.ids {
			asked["refsTo"]++
			if len(l.refsTo(id)) > 0 {
				found["refsTo"]++
			}
			var got []*Item
			for _, ref := range l.refsTo(id) {
				if ref.key != "blocked_by" || ref.page == nil {
					continue
				}
				for _, it := range ref.page.items {
					if it.Todo && it.ID != "" && it.BlockedBy == id {
						got = append(got, it)
					}
				}
			}
			sort.Slice(got, func(i, j int) bool { return got[i].Path < got[j].Path })
			if id != "" {
				if g, w := itemNames(got), itemNames(loopStoredPlaces(sto, id)); g != w {
					fail("stored places", id, g, w)
				}
			}
			var refs []string
			for _, ref := range l.refsTo(id) {
				refs = append(refs, ref.key+" "+ref.rec.Path)
			}
			sort.Strings(refs)
			if g, w := strings.Join(refs, ", "), strings.Join(loopRefsTo(c, id), ", "); g != w {
				fail("refsTo", id, g, w)
			}
		}

		// users: the files that hold a list value.
		for _, v := range k.values {
			asked["users"]++
			if len(l.users(v[0], v[1])) > 0 {
				found["users"]++
			}
			var got []string
			for _, ref := range l.users(v[0], v[1]) {
				got = append(got, ref.rec.Path)
			}
			sort.Strings(got)
			if g, w := strings.Join(got, " "), strings.Join(loopUsers(c, v[0], v[1]), " "); g != w {
				fail("users", v[0]+" "+v[1], g, w)
			}
		}

		// topicTree: every name and earlier name the tree has, and missing ones.
		var names []string
		for n := range c.nodes {
			names = append(names, n)
		}
		for n := range c.alias {
			names = append(names, n)
		}
		for _, r := range c.Records {
			names = append(names, r.one["topic"], r.one["slug"])
		}
		names = append(names, "", "no-such-topic")
		sort.Strings(names)
		for _, n := range names {
			asked["topicTree"]++
			if l.topicTree().resolve(n) != nil {
				found["topicTree"]++
			}
			// the store's own node: callers compare nodes with those its items
			// point at
			if got, want := l.topicTree().resolve(n), loopResolve(c, n); got != want {
				fail("resolve", n, nodeText(got), nodeText(want))
			}
		}
		if il, ok := l.(indexLookups); ok {
			if got, want := treeText(il.v.fold(c.S, c.L)), treeText(&c.topicTree); got != want {
				fail("the index's topic tree", "", got, want)
			}
		}

		// ofKind: the gate's pages of a kind.
		for _, kd := range append(append([]*PageKind{}, c.S.Kinds...), &PageKind{Name: "no-such-kind"}) {
			asked["ofKind"]++
			if len(l.ofKind(kd.Name)) > 0 {
				found["ofKind"]++
			}
			if got, want := paths(l.ofKind(kd.Name)), paths(loopOfKind(c, kd.Name)); got != want {
				fail("ofKind", kd.Name, got, want)
			}
		}

		// recent: the records a new record may repeat, from several times.
		var times []string
		for _, r := range c.Records {
			times = append(times, r.Time)
		}
		sort.Strings(times)
		if len(times) > 0 {
			times = []string{"", times[0], times[len(times)/2], times[len(times)-1], times[len(times)-1] + "Z"}
		}
		for _, kind := range []string{"decision", "note", "fix", "refile"} {
			for _, since := range times {
				asked["recent"]++
				if len(l.recent(kind, since)) > 0 {
					found["recent"]++
				}
				if got, want := itemNames(l.recent(kind, since)), itemNames(loopRecent(c, kind, since)); got != want {
					fail("recent", kind+" "+since, got, want)
				}
			}
		}
	}
}

// Two texts give one fold key exactly when strings.EqualFold holds for them
// without the spaces around them.
func TestFoldKeyIsEqualFold(t *testing.T) {
	texts := []string{"", "a", "A", " a ", "K", "k", "\u212a", "s", "S", "\u017f", "ß", "ẞ", "Σ", "σ", "ς", "İ", "i", "ı", "I", "ǅ", "ǆ", "Ǆ",
		"\xff", "\xfe", "\ufffd", "Topic", "TOPIC", "topic ", "tópic", "tópic", "Ω", "\u2126", "ω", "Å", "\u212b", "å"}
	for _, a := range texts {
		for _, b := range texts {
			if got, want := foldKey(a) == foldKey(b), strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)); got != want {
				t.Errorf("%q, %q: fold keys equal %v, EqualFold %v", a, b, got, want)
			}
		}
	}
}
