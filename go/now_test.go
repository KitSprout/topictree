package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// nowViewStore is a small store built in memory, as TestNowNestedLinear
// builds its items, on 2026-12-03 (nowGoldenNow): a todo with open
// checkboxes and a child, a note page listed only for its checkbox, two todos
// whose parents loop, waiting tasks under two owners, ready, blocked and with
// no owner, deferred tasks of which two are due, and monitoring tasks.
func nowViewStore(t *testing.T) *Store {
	t.Helper()
	t.Setenv("TT_TEST_NOW", nowGoldenNow)
	id := func(n int) string { return nowTaskID(n) }
	task := func(n int, state, topic string) *Item {
		cat := "open"
		if state == "done" {
			cat = "closed-done"
		}
		return &Item{ID: id(n), Date: "2026-11-20", Part: "page", Kind: "task", Path: fmt.Sprintf("tasks/t%d.md", n),
			Todo: true, State: state, Category: cat, Head: fmt.Sprintf("Task %d", n), Place: &placing{topicRaw: topic}}
	}
	a := task(1, "todo", "home")
	outer := &Item{Part: "checkbox", Category: "open", Head: "Outer box", ID: id(1) + "#^outer"}
	inner := &Item{Part: "checkbox", Category: "open", Head: "Inner box", parentBox: outer}
	shut := &Item{Part: "checkbox", Category: "closed", Head: "Shut box"}
	a.Page = &PageFile{items: []*Item{a, outer, inner, shut}}
	b := task(2, "todo", "home")
	b.ParentID = a.ID
	note := &Item{ID: id(3), Date: "2026-11-21", Part: "page", Kind: "note", Path: "notes/n.md", Head: "A note", Place: &placing{topicRaw: "garden"}}
	nb := &Item{Part: "checkbox", Category: "open", Head: "Note box"}
	note.Page = &PageFile{items: []*Item{note, nb}}
	l1, l2 := task(4, "todo", "home"), task(5, "todo", "home")
	l1.ParentID, l2.ParentID = l2.ID, l1.ID
	closed := task(6, "done", "home")
	w1 := task(7, "waiting", "home")
	w1.Owner = []string{"owner", "partner"}
	w2 := task(8, "waiting", "home")
	w2.BlockedBy = closed.ID
	w3 := task(9, "waiting", "home")
	w3.BlockedBy = a.ID
	w4 := task(10, "waiting", "")
	d1, d2, d3 := task(11, "deferred", "home"), task(12, "deferred", "home"), task(13, "deferred", "home")
	d1.Recheck, d2.Recheck, d3.Recheck = "2026-11-20", "2026-12-20", "2026-11-10"
	m1, m2 := task(14, "monitoring", "home"), task(15, "monitoring", "home")
	m2.Recheck = "2026-12-01"
	items := []*Item{a, b, note, l1, l2, closed, w1, w2, w3, w4, d1, d2, d3, m1, m2}
	byID := map[string]*Item{}
	for _, it := range items {
		byID[it.ID] = it
	}
	return &Store{
		Settings: defaultSettings(),
		Cat:      &Catalog{Items: items, byID: byID, L: &Lists{Owner: &ListFile{Values: []*ListValue{{Name: "owner"}}}}},
	}
}

// nowRowIDs is a list of rows as ids, each with its children in brackets.
func nowRowIDs(rows []nowRow) string {
	var parts []string
	for _, r := range rows {
		p := strings.TrimPrefix(r.ID, "20261120-090000-0-")
		if len(r.Children) > 0 {
			p += "[" + nowRowIDs(r.Children) + "]"
		}
		parts = append(parts, p)
	}
	return strings.Join(parts, " ")
}

func TestNowListBuilds(t *testing.T) {
	v := nowViewStore(t).nowListOf(false)
	type sub struct {
		kind, name string
		count      int
		rows       string
	}
	type group struct {
		state, role   string
		count, notDue int
		subs          []sub
		rows          string
	}
	var got []group
	for _, g := range v.Groups {
		gg := group{state: g.State, role: g.Role, count: g.Count, notDue: g.NotDue, rows: nowRowIDs(g.Rows)}
		for _, sg := range g.Subs {
			gg.subs = append(gg.subs, sub{sg.Kind, sg.Name, sg.Count, nowRowIDs(sg.Rows)})
		}
		got = append(got, gg)
	}
	want := []group{
		// the first group counts its own todos and every open checkbox; the
		// two todos whose parents loop are listed at the top after the nested pass
		{"todo", "first", 7, 0, []sub{{"topic", "home", 6, "0001[0002] 0004[0005]"}, {"topic", "garden", 1, "0003"}}, ""},
		// an item under two owners is listed under each; the heading counts it once
		{"waiting", "waiting", 4, 0, []sub{{"ready", "", 1, "0008"}, {"owner", "owner", 1, "0007"}, {"owner", "partner", 1, "0007"},
			{"no_owner", "", 1, "000a"}, {"blocked", "", 1, "0009"}}, ""},
		{"monitoring", "monitoring", 2, 0, nil, "000f 000e"},
		{"deferred", "deferred", 3, 1, []sub{{"due", "", 2, "000d 000b"}}, ""},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("groups:\n got %+v\nwant %+v", got, want)
	}
	home := v.Groups[0].Subs[0].Rows[0]
	if want := []nowBox{{ID: nowTaskID(1) + "#^outer", Text: "Outer box"}, {Text: "Inner box", Depth: 1}}; !reflect.DeepEqual(home.Boxes, want) {
		t.Errorf("boxes: got %+v, want %+v", home.Boxes, want)
	}
	noteRow := v.Groups[0].Subs[1].Rows
	if len(noteRow) != 1 || noteRow[0].Own || noteRow[0].Task || len(noteRow[0].Boxes) != 1 || noteRow[0].Title != "A note" {
		t.Errorf("the note page listed for its checkbox: %+v", noteRow)
	}
	ready := v.Groups[1].Subs[0].Rows[0]
	blocked := v.Groups[1].Subs[4].Rows[0]
	if !ready.BlockedClosed || blocked.BlockedClosed {
		t.Errorf("blocked_by_closed: ready %v, blocked %v", ready.BlockedClosed, blocked.BlockedClosed)
	}
	if v.Groups[1].Subs[3].Rows[0].Topic != "" {
		t.Errorf("a task with no topic carries topic %q", v.Groups[1].Subs[3].Rows[0].Topic)
	}
	due := v.Groups[3].Subs[0].Rows
	if !due[0].RecheckDue || !due[1].RecheckDue {
		t.Errorf("the due deferred tasks are not marked due: %+v", due)
	}
	mon := v.Groups[2].Rows
	if !mon[0].RecheckDue || mon[1].RecheckDue {
		t.Errorf("monitoring: due %v then %v, want true then false", mon[0].RecheckDue, mon[1].RecheckDue)
	}
	for _, g := range v.Groups {
		for _, sg := range g.Subs {
			for _, r := range sg.Rows {
				if r.Item != "" {
					t.Fatalf("the text form's view carries find objects: %s", r.Item)
				}
			}
		}
	}
	// the deferred group with nothing due is folded: no subgroup, every task not due
	sto := nowViewStore(t)
	for _, it := range sto.Cat.Items {
		if it.State == "deferred" {
			it.Recheck = "2027-01-01"
		}
	}
	d := sto.nowListOf(false).Groups[3]
	if d.Role != "deferred" || d.Count != 3 || d.NotDue != 3 || len(d.Subs) != 0 {
		t.Errorf("folded deferred: %+v", d)
	}
	if v := (&Store{Settings: defaultSettings(), Cat: &Catalog{L: &Lists{Owner: &ListFile{}}}}).nowListOf(false); len(v.Groups) != 0 {
		t.Errorf("a store with no open task has groups: %+v", v.Groups)
	}
}

// TestNowListDepth: nesting outside the first group stops 50 levels down;
// the rest of the chain is listed at the top, nested again.
func TestNowListDepth(t *testing.T) {
	t.Setenv("TT_TEST_NOW", nowGoldenNow)
	items := make([]*Item, 60)
	for i := range items {
		items[i] = &Item{ID: nowTaskID(i), Part: "page", Todo: true, State: "waiting", Category: "open", Head: "Task"}
		if i > 0 {
			items[i].ParentID = nowTaskID(i - 1)
		}
	}
	sto := &Store{Settings: defaultSettings(), Cat: &Catalog{Items: items, L: &Lists{Owner: &ListFile{}}}}
	rows := sto.nowListOf(false).Groups[0].Subs[0].Rows
	chain := func(r nowRow) (n int, last string) {
		for {
			n, last = n+1, r.ID
			if len(r.Children) == 0 {
				return n, last
			}
			r = r.Children[0]
		}
	}
	if len(rows) != 2 {
		t.Fatalf("%d top rows, want 2", len(rows))
	}
	if n, last := chain(rows[0]); n != 51 || last != nowTaskID(50) {
		t.Errorf("the first chain holds %d rows to %s, want 51 to %s", n, last, nowTaskID(50))
	}
	if n, _ := chain(rows[1]); rows[1].ID != nowTaskID(51) || n != 9 {
		t.Errorf("the rest starts at %s with %d rows, want %s with 9", rows[1].ID, n, nowTaskID(51))
	}
}

// nowListDoc builds the document's view of a store in memory, with no git.
func nowListDoc(t *testing.T, sto *Store) nowList {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("GIT_DIR", filepath.Join(dir, "absent.git"))
	old := st
	defer func() { st = old }()
	st = &State{copy: dir, ready: true}
	return sto.nowListOf(true)
}

func TestNowListJSON(t *testing.T) {
	full := nowViewStore(t)
	empty := &Store{Settings: defaultSettings(), Cat: &Catalog{L: &Lists{Owner: &ListFile{}}}}
	for _, c := range []struct {
		name   string
		sto    *Store
		groups int
	}{{"empty", empty, 0}, {"full", full, 4}} {
		t.Run(c.name, func(t *testing.T) {
			var b bytes.Buffer
			if err := renderNowListJSON(&b, nowListDoc(t, c.sto)); err != nil {
				t.Fatal(err)
			}
			out := b.String()
			if strings.Count(out, "\n") != 1 || !strings.HasSuffix(out, "\n") {
				t.Fatalf("the document is not one line: %q", out)
			}
			var doc struct {
				Version     int
				Form        string
				SyncStop    any      `json:"sync_stop"`
				PagesEdited []string `json:"pages_edited"`
				Groups      []json.RawMessage
			}
			if err := json.Unmarshal(b.Bytes(), &doc); err != nil {
				t.Fatalf("the document does not decode: %v\n%s", err, out)
			}
			if doc.Version != 1 || doc.Form != "list" || doc.SyncStop != nil || doc.PagesEdited == nil || len(doc.Groups) != c.groups {
				t.Errorf("document %+v", doc)
			}
			checkNowListJSONKeys(t, b.Bytes())
		})
	}
	// nested rows: the child under its parent, the loop's second task under the first
	var b bytes.Buffer
	if err := renderNowListJSON(&b, nowListDoc(t, full)); err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Groups []struct {
			Subgroups []struct {
				Items []struct {
					Item      struct{ ID string }
					Title     string
					OpenBoxes []struct {
						ID    *string
						Text  string
						Depth int
					} `json:"open_boxes"`
					Children []struct {
						Item struct{ ID string }
					}
				}
			}
		}
	}
	if err := json.Unmarshal(b.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	home := doc.Groups[0].Subgroups[0].Items
	if len(home) != 2 || home[0].Item.ID != nowTaskID(1) || len(home[0].Children) != 1 || home[0].Children[0].Item.ID != nowTaskID(2) ||
		home[1].Item.ID != nowTaskID(4) || len(home[1].Children) != 1 || home[1].Children[0].Item.ID != nowTaskID(5) {
		t.Errorf("nested rows: %+v", home)
	}
	if boxes := home[0].OpenBoxes; len(boxes) != 2 || boxes[1].ID != nil || boxes[1].Depth != 1 || boxes[1].Text != "Inner box" {
		t.Errorf("open boxes: %+v", boxes)
	}
}

// TestNowListJSONRefusesTextView: a view built for the text form renders as
// no document; the renderer says so and writes nothing.
func TestNowListJSONRefusesTextView(t *testing.T) {
	var b bytes.Buffer
	if err := renderNowListJSON(&b, nowViewStore(t).nowListOf(false)); err == nil || b.Len() != 0 {
		t.Errorf("a text view rendered as JSON: error %v, %q", err, b.String())
	}
}

// TestNowListDocSame: the view lists the same with and without the
// document's fields.
func TestNowListDocSame(t *testing.T) {
	text := nowViewStore(t).nowListOf(false)
	doc := nowListDoc(t, nowViewStore(t))
	var clear func(rows []nowRow)
	clear = func(rows []nowRow) {
		for i := range rows {
			if rows[i].Item == "" {
				t.Errorf("a row of the document's view has no find object: %s", rows[i].ID)
			}
			rows[i].Item = ""
			clear(rows[i].Children)
		}
	}
	for _, g := range doc.Groups {
		clear(g.Rows)
		for _, sg := range g.Subs {
			clear(sg.Rows)
		}
	}
	if !doc.Doc || text.Doc {
		t.Errorf("Doc: text %v, document %v", text.Doc, doc.Doc)
	}
	doc.Doc, doc.SyncStop, doc.PagesEdited = false, "", nil
	if !reflect.DeepEqual(text, doc) {
		t.Errorf("the two views differ:\n text %+v\n doc  %+v", text, doc)
	}
}

// TestNowRowOwnersCopied: a row's owners are its own, not the catalog's.
func TestNowRowOwnersCopied(t *testing.T) {
	sto := nowViewStore(t)
	v := sto.nowListOf(false)
	r := v.Groups[1].Subs[1].Rows[0]
	r.Owners[0] = "changed"
	for _, it := range sto.Cat.Items {
		if contains(it.Owner, "changed") {
			t.Fatalf("changing a row's owners changed the catalog's item %s", it.ID)
		}
	}
}

// nowJSONObject is a JSON object read token by token: its keys in order,
// duplicates kept, and its values.
type nowJSONObject struct {
	keys []string
	vals []any
}

// nowJSONRead reads one value: an object as *nowJSONObject, an array as
// []any, anything else as its token.
func nowJSONRead(d *json.Decoder) (any, error) {
	tok, err := d.Token()
	if err != nil {
		return nil, err
	}
	switch tok {
	case json.Delim('{'):
		o := &nowJSONObject{}
		for d.More() {
			k, err := d.Token()
			if err != nil {
				return nil, err
			}
			v, err := nowJSONRead(d)
			if err != nil {
				return nil, err
			}
			o.keys, o.vals = append(o.keys, k.(string)), append(o.vals, v)
		}
		_, err := d.Token()
		return o, err
	case json.Delim('['):
		var a []any
		for d.More() {
			v, err := nowJSONRead(d)
			if err != nil {
				return nil, err
			}
			a = append(a, v)
		}
		_, err := d.Token()
		return a, err
	}
	return tok, nil
}

// checkNowListJSONKeys walks the whole list document: every object has no
// key twice and exactly the keys of its kind, in order; a list is never null.
func checkNowListJSONKeys(t *testing.T, doc []byte) { checkNowJSONKeys(t, doc, "document") }

// checkNowTopicJSONKeys walks the whole document of now <topic> the same way.
func checkNowTopicJSONKeys(t *testing.T, doc []byte) { checkNowJSONKeys(t, doc, "topic_document") }

// nowJSONRowKeys are the keys of a row, in order.
var nowJSONRowKeys = []string{"item", "title", "serial", "recheck_due", "blocked_by_closed", "boxes_only", "open_boxes", "children"}

func checkNowJSONKeys(t *testing.T, doc []byte, top string) {
	t.Helper()
	d := json.NewDecoder(bytes.NewReader(doc))
	d.UseNumber()
	v, err := nowJSONRead(d)
	if err != nil {
		t.Fatalf("the document does not read: %v", err)
	}
	if _, err := d.Token(); err != io.EOF {
		t.Fatalf("more than one value in the document: %v", err)
	}
	row := func(more ...string) []string { return append(append([]string{}, nowJSONRowKeys...), more...) }
	keys := map[string][]string{
		"document": {"version", "form", "sync_stop", "pages_edited", "groups"},
		"group":    {"state", "role", "count", "subgroups", "items", "not_due"},
		"subgroup": {"kind", "name", "count", "items"},
		"row":      row(),
		"box":      {"id", "text", "depth"},
		"item":     append(append([]string{}, itemKeys...), "after_close", "closing"),
		"topic_document": {"version", "form", "sync_stop", "pages_edited", "alias", "topic", "conflicts", "decisions",
			"open_tasks", "reviews", "page"},
		"alias":      {"kind", "from", "to"},
		"topic":      {"name", "description", "closed", "retired", "level", "under", "no_home", "no_home_value", "also", "names", "was"},
		"conflict":   {"id", "replaced_by"},
		"decision":   {"item", "title", "statement", "amended_by", "newer_than_page", "match"},
		"topic_row":  row("match"),
		"review":     row("review_date", "days_due", "match"),
		"open_tasks": {"count", "records", "pages"},
		"match":      {"kind", "topic"},
		"page":       {"kind", "path", "error", "error_path", "template", "checked_in", "dirty", "newer_decisions", "newer_notes", "text", "marks"},
		"mark":       {"line", "kind", "cites", "date", "days"},
		"cite":       {"id", "problem", "replaced_by"},
	}
	// what each key of a kind holds: a list of objects of a kind, a list of
	// texts ("texts"), or one object of a kind
	lists := map[string]string{
		"document.groups": "group", "document.pages_edited": "texts", "group.subgroups": "subgroup", "group.items": "row",
		"subgroup.items": "row", "row.children": "row", "row.open_boxes": "box",
		"topic_document.pages_edited": "texts", "topic_document.conflicts": "conflict", "topic_document.decisions": "decision",
		"topic_document.reviews": "review", "topic.also": "texts", "topic.names": "texts", "topic.was": "texts",
		"conflict.replaced_by": "texts", "open_tasks.records": "topic_row", "open_tasks.pages": "topic_row",
		"page.marks": "mark", "mark.cites": "cite", "cite.replaced_by": "texts",
	}
	objects := map[string]string{
		"row.item": "item", "topic_document.alias": "alias", "topic_document.topic": "topic", "topic_document.open_tasks": "open_tasks",
		"topic_document.page": "page", "document.sync_stop": "sync_stop", "topic_document.sync_stop": "sync_stop",
	}
	objects["decision.item"], objects["decision.match"] = "item", "match"
	for _, kind := range []string{"topic_row", "review"} {
		lists[kind+".children"], lists[kind+".open_boxes"], objects[kind+".item"], objects[kind+".match"] = "topic_row", "box", "item", "match"
	}
	lists["decision.amended_by"] = "texts"
	var check func(v any, kind, at string)
	check = func(v any, kind, at string) {
		o, ok := v.(*nowJSONObject)
		if !ok {
			switch {
			case kind == "item" && v == nil:
				t.Errorf("%s: a row has no find object", at)
			case (kind == "sync_stop" || kind == "alias") && v == nil:
			default:
				t.Errorf("%s is not an object", at)
			}
			return
		}
		seen := map[string]bool{}
		for _, k := range o.keys {
			if seen[k] {
				t.Errorf("%s: key %s twice", at, k)
			}
			seen[k] = true
		}
		if want, ok := keys[kind]; ok && !reflect.DeepEqual(o.keys, want) {
			t.Errorf("%s: keys\n got %v\nwant %v", at, o.keys, want)
		}
		for i, k := range o.keys {
			sub := at + "." + k
			if el, ok := lists[kind+"."+k]; ok {
				a, ok := o.vals[i].([]any)
				if !ok {
					t.Errorf("%s is not a list", sub) // null included: a list is [] when empty
					continue
				}
				for j, x := range a {
					if el == "texts" {
						if _, ok := x.(string); !ok {
							t.Errorf("%s[%d] is not a text", sub, j)
						}
						continue
					}
					check(x, el, fmt.Sprintf("%s[%d]", sub, j))
				}
				continue
			}
			if el, ok := objects[kind+"."+k]; ok {
				check(o.vals[i], el, sub)
				continue
			}
			// any other object (a field's value, the sync stop's) is checked
			// for duplicates only
			if x, ok := o.vals[i].(*nowJSONObject); ok {
				check(x, "other", sub)
			} else if a, ok := o.vals[i].([]any); ok {
				for j, y := range a {
					if x, ok := y.(*nowJSONObject); ok {
						check(x, "other", fmt.Sprintf("%s[%d]", sub, j))
					}
				}
			}
		}
	}
	check(v, top, "document")
}

// nowTopicView builds the view of now <name> over a store written from
// files, at nowGoldenNow, with no git; dirs are folders made at a page's
// path.
func nowTopicView(t *testing.T, files map[string]string, dirs []string, name string, doc bool) nowTopic {
	t.Helper()
	dir := storeIn(t, files)
	for _, d := range dirs {
		if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(d), "inside"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	nowGoldenEnv(t, dir)
	var out, errOut bytes.Buffer
	oldState, oldStd := st, std
	defer func() { st, std = oldState, oldStd }()
	st, std = &State{copy: dir, ready: true}, output{out: &out, err: &errOut, say: &out}
	v := openReadNamed(name).nowTopicOf(name, doc)
	if out.Len() != 0 {
		t.Errorf("building the view of now %s wrote %q", name, out.String())
	}
	return v
}

func TestNowTopicBuilds(t *testing.T) {
	cellar := []string{"pages/cellar.md"}
	t.Run("conflict, amendments, missing page with the template", func(t *testing.T) {
		v := nowTopicView(t, nowGapFiles(), cellar, "nas", false)
		if want := []nowConflict{{ID: nowGapID(4, 11), ReplacedBy: []string{nowGapID(5, 12), nowGapID(5, 13)}}}; !reflect.DeepEqual(v.Conflicts, want) {
			t.Errorf("conflicts: got %+v, want %+v", v.Conflicts, want)
		}
		if len(v.Decisions) != 6 {
			t.Fatalf("%d decisions in force, want 6", len(v.Decisions))
		}
		base, amend := v.Decisions[1], v.Decisions[2]
		if !reflect.DeepEqual(base.AmendedBy, []string{nowGapID(4, 10)}) || amend.Amends != nowGapID(3, 9) || base.Amends != "" {
			t.Errorf("amendments: base %+v, amendment %+v", base, amend)
		}
		if d := v.Decisions[0]; !d.Row.Test || d.Row.Match != (nowMatch{Kind: "main", Topic: "nas"}) ||
			d.Statement != "Try the new backup tool on a copy." {
			t.Errorf("first decision: %+v", d)
		}
		if v.Alias.Kind != "" || v.Node.Under != "home" || v.Node.NoHome || !reflect.DeepEqual(v.Node.Was, []string{"old-nas"}) {
			t.Errorf("node %+v, alias %+v", v.Node, v.Alias)
		}
		if v.OpenCount != 4 || len(v.Pages) != 3 || len(v.Pages[2].Children) != 1 || len(v.Records) != 0 {
			t.Errorf("open tasks: count %d, pages %s, records %d", v.OpenCount, nowRowIDs(v.Pages), len(v.Records))
		}
		if len(v.Reviews) != 1 || v.Reviews[0].Date != "2026-12-02" || v.Reviews[0].DaysDue != 1 {
			t.Errorf("reviews: %+v", v.Reviews)
		}
		if p := v.Page; p.Kind != "missing" || !p.Template || p.Path != "pages/nas.md" || p.Text != "" || p.CheckedIn != "" {
			t.Errorf("page: %+v", p)
		}
	})
	t.Run("alias and closed value, missing page without the template", func(t *testing.T) {
		v := nowTopicView(t, nowGapFiles(), cellar, "house", false)
		if v.Alias != (nowAlias{Kind: "renamed", From: "house", To: "home"}) {
			t.Errorf("alias: %+v", v.Alias)
		}
		if n := v.Node; !n.Closed || n.Level != "area" || n.Under != "" || n.NoHome || !reflect.DeepEqual(n.Was, []string{"house"}) {
			t.Errorf("node: %+v", n)
		}
		if p := v.Page; p.Kind != "missing" || p.Template {
			t.Errorf("page: %+v", p)
		}
		if v.Decisions[0].Row.Match != (nowMatch{Kind: "below", Topic: "nas"}) {
			t.Errorf("match: %+v", v.Decisions[0].Row.Match)
		}
		if m := nowTopicView(t, nowGapFiles(), cellar, "old-nas", false).Alias; m != (nowAlias{Kind: "merged", From: "old-nas", To: "nas"}) {
			t.Errorf("merged alias: %+v", m)
		}
	})
	t.Run("a page that cites a replaced decision and old dates", func(t *testing.T) {
		v := nowTopicView(t, nowGapFiles(), cellar, "boiler", false)
		want := []nowMark{
			{Line: 5, Kind: "old_as_of", Date: "2026-01-10", Days: 327},
			{Line: 6, Kind: "replaced_citation", Cites: []nowCite{{ID: nowGapID(4, 11), Problem: "replaced", ReplacedBy: []string{nowGapID(5, 12), nowGapID(5, 13)}}}},
			{Line: 7, Kind: "old_as_of", Date: "2026-02-01", Days: 305},
			{Line: 13, Kind: "old_as_of", Date: "2025-12-01", Days: 367},
		}
		if p := v.Page; p.Kind != "shown" || !reflect.DeepEqual(p.Marks, want) || !strings.HasPrefix(p.Text, "# Boiler\n") || p.CheckedIn != "" || p.Dirty {
			t.Errorf("page: %+v\nwant marks %+v", p, want)
		}
	})
	t.Run("a path that is no plain file", func(t *testing.T) {
		p := nowTopicView(t, nowGapFiles(), cellar, "cellar", false).Page
		if p.Kind != "not_plain" || !strings.Contains(p.Err, "is not a plain file") {
			t.Errorf("page: %+v", p)
		}
	})
	t.Run("no home", func(t *testing.T) {
		if n := nowTopicView(t, nowGapFiles(), cellar, "loft", false).Node; !n.NoHome || n.UnderRaw != "" || n.Under != "" {
			t.Errorf("loft: %+v", n)
		}
		if n := nowTopicView(t, nowGapFiles(), cellar, "shed", false).Node; !n.NoHome || n.UnderRaw != "barn" {
			t.Errorf("shed: %+v", n)
		}
	})
	t.Run("an inherited decision", func(t *testing.T) {
		v := nowTopicView(t, nowGapStatesFiles(), nil, "tof", false)
		if len(v.Decisions) != 1 || v.Decisions[0].Row.Match != (nowMatch{Kind: "inherited", Topic: "sensor"}) {
			t.Errorf("decisions: %+v", v.Decisions)
		}
		if v.Node.Level != "part" {
			t.Errorf("level %q", v.Node.Level)
		}
	})
	t.Run("a page checked in, with decisions and notes since", func(t *testing.T) {
		v := nowTopicView(t, nowGapMarksFiles(), nil, "pump", false)
		if p := v.Page; p.Kind != "shown" || p.CheckedIn != "2026-11-15" || p.NewerDecisions != 1 || p.NewerNotes != 1 || p.Dirty || len(p.Marks) != 0 {
			t.Errorf("page: %+v", p)
		}
		if len(v.Decisions) != 2 || v.Decisions[0].NewerThanPage || !v.Decisions[1].NewerThanPage {
			t.Errorf("decisions: %+v", v.Decisions)
		}
		waiting := v.Pages[0]
		if waiting.BoxesOnly || len(waiting.Boxes) != 1 || !waiting.BlockedClosed || !reflect.DeepEqual(waiting.Owners, []string{"partner"}) {
			t.Errorf("the waiting task: %+v", waiting)
		}
		if len(v.Reviews) != 2 || v.Reviews[0].DaysDue != 13 || v.Reviews[1].DaysDue != 0 {
			t.Errorf("reviews: %+v", v.Reviews)
		}
	})
	t.Run("no pages folder", func(t *testing.T) {
		files := nowGapStatesFiles()
		files[settingsFile] = strings.Replace(files[settingsFile], "  'pages/': {kind: page}\n", "", 1)
		if p := nowTopicView(t, files, nil, "sensor", false).Page; p.Kind != "none" || p.Path != "" || p.Abs != "" {
			t.Errorf("page: %+v", p)
		}
	})
}

// nowTopicRowsDoc clears the find objects of rows, failing on a row that
// has none.
func nowTopicRowsDoc(t *testing.T, rows []nowRow) {
	t.Helper()
	for i := range rows {
		if rows[i].Item == "" {
			t.Errorf("a row of the document's view has no find object: %s", rows[i].ID)
		}
		rows[i].Item = ""
		nowTopicRowsDoc(t, rows[i].Children)
	}
}

// TestNowTopicDocSame: the view of a topic is the same with and without the
// document's fields; a text view renders as no document.
func TestNowTopicDocSame(t *testing.T) {
	for _, name := range []string{"nas", "home", "boiler"} {
		text := nowTopicView(t, nowGapFiles(), []string{"pages/cellar.md"}, name, false)
		doc := nowTopicView(t, nowGapFiles(), []string{"pages/cellar.md"}, name, true)
		if !doc.Doc || text.Doc {
			t.Errorf("%s: Doc: text %v, document %v", name, text.Doc, doc.Doc)
		}
		nowTopicRowsDoc(t, doc.Records)
		nowTopicRowsDoc(t, doc.Pages)
		for i := range doc.Decisions {
			nowTopicRowsDoc(t, []nowRow{doc.Decisions[i].Row})
			doc.Decisions[i].Row.Item = ""
		}
		for i := range doc.Reviews {
			nowTopicRowsDoc(t, []nowRow{doc.Reviews[i].Row})
			doc.Reviews[i].Row.Item = ""
		}
		doc.Doc, doc.SyncStop, doc.PagesEdited = false, "", nil
		// the page's absolute path holds each test's own folder
		doc.Page.Abs, text.Page.Abs = "", ""
		if !reflect.DeepEqual(text, doc) {
			t.Errorf("%s: the two views differ:\n text %+v\n doc  %+v", name, text, doc)
		}
		var b bytes.Buffer
		if err := renderNowTopicJSON(&b, text); err == nil || b.Len() != 0 {
			t.Errorf("%s: a text view rendered as JSON: error %v, %q", name, err, b.String())
		}
	}
}

func TestNowTopicJSON(t *testing.T) {
	for _, c := range []struct {
		name, topic string
		files       map[string]string
	}{
		{"bare", "garden", nowGapFiles()},
		{"full", "nas", nowGapFiles()},
		{"alias", "house", nowGapFiles()},
		{"page", "boiler", nowGapFiles()},
		{"checked in", "pump", nowGapMarksFiles()},
		{"inherited", "tof", nowGapStatesFiles()},
	} {
		t.Run(c.name, func(t *testing.T) {
			var b bytes.Buffer
			if err := renderNowTopicJSON(&b, nowTopicView(t, c.files, []string{"pages/cellar.md"}, c.topic, true)); err != nil {
				t.Fatal(err)
			}
			out := b.String()
			if strings.Count(out, "\n") != 1 || !strings.HasSuffix(out, "\n") {
				t.Fatalf("the document is not one line: %q", out)
			}
			var doc struct {
				Version     int
				Form        string
				SyncStop    any      `json:"sync_stop"`
				PagesEdited []string `json:"pages_edited"`
				Topic       struct{ Name string }
			}
			if err := json.Unmarshal(b.Bytes(), &doc); err != nil {
				t.Fatalf("the document does not decode: %v\n%s", err, out)
			}
			if doc.Version != 1 || doc.Form != "topic" || doc.SyncStop != nil || doc.PagesEdited == nil {
				t.Errorf("document %+v", doc)
			}
			checkNowTopicJSONKeys(t, b.Bytes())
		})
	}
	// a page's text as the file holds it, and a nested task under its parent
	var b bytes.Buffer
	if err := renderNowTopicJSON(&b, nowTopicView(t, nowGapMarksFiles(), nil, "pump", true)); err != nil {
		t.Fatal(err)
	}
	var doc struct {
		OpenTasks struct {
			Count int
			Pages []struct {
				Item      struct{ ID string }
				BoxesOnly bool `json:"boxes_only"`
				Match     struct{ Kind, Topic string }
				Children  []struct{ Item struct{ ID string } }
			}
		} `json:"open_tasks"`
		Page struct {
			Text      string
			CheckedIn string `json:"checked_in"`
		}
	}
	if err := json.Unmarshal(b.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if want := nowGapMarksFiles()["pages/pump.md"]; doc.Page.Text != want || doc.Page.CheckedIn != "2026-11-15" {
		t.Errorf("page: %+v", doc.Page)
	}
	if n := nowJSONAt(t, b.Bytes(), "page"); n["newer_decisions"] != json.Number("1") || n["newer_notes"] != json.Number("1") {
		t.Errorf("a page checked in: newer %v, %v", n["newer_decisions"], n["newer_notes"])
	}
	p := doc.OpenTasks.Pages
	if doc.OpenTasks.Count != 8 || len(p) != 5 || p[1].Item.ID != nowGapID(17, 8) || len(p[1].Children) != 1 ||
		p[1].Children[0].Item.ID != nowGapID(17, 9) || p[0].Match.Kind != "main" || p[0].Match.Topic != "pump" {
		t.Errorf("open tasks: %+v", doc.OpenTasks)
	}
}

// nowJSONAt decodes the document of now <topic> and gives the object under
// key, its numbers kept as written.
func nowJSONAt(t *testing.T, doc []byte, key string) map[string]any {
	t.Helper()
	d := json.NewDecoder(bytes.NewReader(doc))
	d.UseNumber()
	var v map[string]any
	if err := d.Decode(&v); err != nil {
		t.Fatal(err)
	}
	o, _ := v[key].(map[string]any)
	return o
}

// TestNowTopicJSONNulls: a topic with no home says so with a boolean, the
// home it names beside it; the newer counts of a page are null without a
// check-in.
func TestNowTopicJSONNulls(t *testing.T) {
	for _, c := range []struct {
		topic, noHome string
		value         any
	}{{"loft", "true", nil}, {"shed", "true", "barn"}, {"nas", "false", nil}} {
		var b bytes.Buffer
		if err := renderNowTopicJSON(&b, nowTopicView(t, nowGapFiles(), []string{"pages/cellar.md"}, c.topic, true)); err != nil {
			t.Fatal(err)
		}
		topic := nowJSONAt(t, b.Bytes(), "topic")
		if fmt.Sprint(topic["no_home"]) != c.noHome || topic["no_home_value"] != c.value {
			t.Errorf("%s: no_home %v, no_home_value %v", c.topic, topic["no_home"], topic["no_home_value"])
		}
		page := nowJSONAt(t, b.Bytes(), "page")
		if page["checked_in"] != nil || page["newer_decisions"] != nil || page["newer_notes"] != nil {
			t.Errorf("%s: not checked in, yet %v, %v, %v", c.topic, page["checked_in"], page["newer_decisions"], page["newer_notes"])
		}
	}
}

// nowCmdRun runs cmdNow with args over a store written from files, as a
// call would: say goes to standard output until the command moves it. A
// refusal is given back as its message, "" when there is none.
func nowCmdRun(t *testing.T, files map[string]string, args ...string) (out, errOut *bytes.Buffer, refused string) {
	t.Helper()
	dir := storeIn(t, files)
	nowGoldenEnv(t, dir)
	t.Setenv("TT_BUDGET", "300") // cuts the text form of now pump
	out, errOut = &bytes.Buffer{}, &bytes.Buffer{}
	oldState, oldStd := st, std
	defer func() { st, std = oldState, oldStd }()
	st, std = &State{copy: dir, ready: true}, output{out: out, err: errOut, say: out}
	func() {
		defer func() {
			if r := recover(); r != nil {
				e, ok := r.(exitErr)
				if !ok {
					panic(r)
				}
				refused = e.msg
			}
		}()
		cmdNow(args)
	}()
	if std.say != io.Writer(out) {
		t.Errorf("now %s left say moved", strings.Join(args, " "))
	}
	return out, errOut, refused
}

// TestNowJSONCmd: now --json writes one document whole on standard output,
// with --json before or after the topic, the page not cut by the budget,
// and say back where it was once the command returns.
func TestNowJSONCmd(t *testing.T) {
	files := nowGapMarksFiles()
	// the text form is cut under the same budget
	if out, _, refused := nowCmdRun(t, files, "pump"); refused != "" || strings.Contains(out.String(), files["pages/pump.md"]) ||
		!strings.Contains(out.String(), "The whole page would make this output too long") {
		t.Errorf("now pump under the budget is not cut (refused %q):\n%s", refused, out)
	}
	for _, args := range [][]string{{"pump", "--json"}, {"--json", "pump"}} {
		out, errOut, refused := nowCmdRun(t, files, args...)
		if refused != "" || errOut.Len() != 0 || strings.Count(out.String(), "\n") != 1 {
			t.Fatalf("now %v: stdout %q, stderr %q", args, out, errOut)
		}
		checkNowTopicJSONKeys(t, out.Bytes())
		var doc struct {
			Form string
			Page struct{ Kind, Text string }
		}
		if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
			t.Fatal(err)
		}
		if doc.Form != "topic" || doc.Page.Kind != "shown" || doc.Page.Text != files["pages/pump.md"] {
			t.Errorf("now %v: form %q, page %+v", args, doc.Form, doc.Page)
		}
	}
	out, errOut, refused := nowCmdRun(t, files, "--json")
	if refused != "" || errOut.Len() != 0 || strings.Count(out.String(), "\n") != 1 || !strings.HasPrefix(out.String(), `{"version":1,"form":"list",`) {
		t.Fatalf("now --json: stdout %q, stderr %q", out, errOut)
	}
	checkNowListJSONKeys(t, out.Bytes())
	// a refusal prints no document, and say is back all the same; an empty
	// name is a name the tree does not have, in either form
	for _, args := range [][]string{{"nosuch", "--json"}, {"", "--json"}, {""}} {
		out, _, refused := nowCmdRun(t, files, args...)
		if want := "'" + args[0] + "' is not in the store's tree; topictree topic list prints the tree."; refused != want || out.Len() != 0 {
			t.Errorf("now %q: refused %q, stdout %q", args, refused, out)
		}
	}
}

// TestFindJSONPutsSayBack: find --json writes its document on standard
// output and gives say back to where it was once the command returns.
func TestFindJSONPutsSayBack(t *testing.T) {
	dir := storeIn(t, nowGapMarksFiles())
	nowGoldenEnv(t, dir)
	out, errOut := &bytes.Buffer{}, &bytes.Buffer{}
	oldState, oldStd := st, std
	defer func() { st, std = oldState, oldStd }()
	st, std = &State{copy: dir, ready: true}, output{out: out, err: errOut, say: out}
	cmdFind([]string{"--json"})
	if std.say != io.Writer(out) {
		t.Error("find --json left say moved")
	}
	if !strings.HasPrefix(out.String(), `{"version":1,"items":[`) || errOut.Len() != 0 {
		t.Errorf("find --json: stdout %q, stderr %q", out, errOut)
	}
}

// TestPlainFileFacts: plainFileFacts says which of plainFile's three cases a
// path meets, and the path of the component it is about; plainFile words the
// same facts as it always has.
func TestPlainFileFacts(t *testing.T) {
	storeIn(t, map[string]string{"pages/a.md": "# A\n", "notdir": "a file\n"})
	if err := os.MkdirAll(filepath.Join("pages", "dir.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	cases := []struct{ p, kind, at, text string }{
		{"pages/a.md", "", "", ""},
		{"pages/none.md", "", "", ""},
		{"pages/dir.md", "not_a_file", "pages/dir.md", "pages/dir.md is not a plain file; only plain files belong in TopicTree"},
		{"notdir/x.md", "not_a_folder", "notdir", "notdir is not a folder"},
	}
	if os.Symlink("a.md", filepath.Join("pages", "link.md")) == nil && os.Symlink("pages", "lnk") == nil {
		cases = append(cases,
			struct{ p, kind, at, text string }{"pages/link.md", "symlink", "pages/link.md", "pages/link.md is a symbolic link; only plain files belong in TopicTree"},
			struct{ p, kind, at, text string }{"lnk/a.md", "symlink", "lnk", "lnk is a symbolic link; only plain files belong in TopicTree"})
	}
	for _, c := range cases {
		kind, at := plainFileFacts(c.p)
		text := ""
		if err := plainFile(c.p); err != nil {
			text = err.Error()
		}
		if kind != c.kind || at != c.at || text != c.text {
			t.Errorf("%s: facts %q %q, plainFile %q; want %q %q, %q", c.p, kind, at, text, c.kind, c.at, c.text)
		}
	}
}

// TestNowTopicJSONNotPlain: a page path that is a folder is a word and a
// path in the document.
func TestNowTopicJSONNotPlain(t *testing.T) {
	var b bytes.Buffer
	if err := renderNowTopicJSON(&b, nowTopicView(t, nowGapFiles(), []string{"pages/cellar.md"}, "cellar", true)); err != nil {
		t.Fatal(err)
	}
	page := nowJSONAt(t, b.Bytes(), "page")
	if page["kind"] != "not_plain" || page["error"] != "not_a_file" || page["error_path"] != "pages/cellar.md" {
		t.Errorf("page %v", page)
	}
	b.Reset()
	if err := renderNowTopicJSON(&b, nowTopicView(t, nowGapFiles(), []string{"pages/cellar.md"}, "nas", true)); err != nil {
		t.Fatal(err)
	}
	if page := nowJSONAt(t, b.Bytes(), "page"); page["error"] != nil || page["error_path"] != nil {
		t.Errorf("a page with no error: %v", page)
	}
}

// nowPageOutput renders a topic view that holds only the given page, under a
// budget of one byte, so that the page is always cut.
func nowPageOutput(t *testing.T, pv nowPage, budget int) string {
	t.Helper()
	var out bytes.Buffer
	renderNowTopicText(&out, nowTopic{Page: pv}, budget, func(format string, a ...any) {
		fmt.Fprintf(&out, format+"\n", a...)
	})
	return out.String()
}

func TestNowPageCutNote(t *testing.T) {
	page := func(sections ...string) nowPage {
		text := "# home\n\n## Overview\nText.\n"
		for _, s := range sections {
			text += "\n## " + s + "\nA line.\n"
		}
		return nowPage{Kind: "shown", Abs: "/s/pages/home.md", Text: text}
	}
	for _, c := range []struct {
		sections []string
		want     string
	}{
		{nil, "(The whole page would make this output too long: its headings follow; read the rest at /s/pages/home.md.)"},
		{[]string{"Rules and limits"}, "(The whole page would make this output too long: its headings and Rules and limits follow; read the rest at /s/pages/home.md.)"},
		{[]string{"Pitfalls"}, "(The whole page would make this output too long: its headings and Pitfalls follow; read the rest at /s/pages/home.md.)"},
		{[]string{"Rules and limits", "Pitfalls"}, "(The whole page would make this output too long: its headings, Rules and limits and Pitfalls follow; read the rest at /s/pages/home.md.)"},
	} {
		if got := nowPageOutput(t, page(c.sections...), 1); !strings.Contains(got, c.want+"\n") {
			t.Errorf("sections %v: got %q, want the note %q", c.sections, got, c.want)
		}
	}
}

func TestNowPageMarkedCountWording(t *testing.T) {
	text := "# home\n\n## Overview\nOld one (as of 2020-01-01).\nOld two (as of 2020-01-02).\n\n## Pitfalls\nOld three (as of 2020-01-03).\n"
	marks := func(lines ...int) []nowMark {
		var ms []nowMark
		for _, l := range lines {
			ms = append(ms, nowMark{Line: l, Kind: "old_as_of", Date: "2020-01-0" + fmt.Sprint(l), Days: 900})
		}
		return ms
	}
	one := nowPage{Kind: "shown", Abs: "/s/home.md", Text: text, Marks: marks(7, 4)}
	// Lines 4 and 7 are marked; with a one-byte budget only Pitfalls is shown.
	got := nowPageOutput(t, one, 1)
	if !strings.Contains(got, "; 1 of them is in the parts shown below, marked [old ...]") {
		t.Errorf("old marks: %q", got)
	}
	cite := nowPage{Kind: "shown", Abs: "/s/home.md", Text: text, Marks: []nowMark{
		{Line: 4, Kind: "replaced_citation", Cites: []nowCite{{ID: "x", Problem: "replaced"}}},
		{Line: 7, Kind: "replaced_citation", Cites: []nowCite{{ID: "y", Problem: "replaced"}}},
	}}
	if got = nowPageOutput(t, cite, 1); !strings.Contains(got, "; 1 of them is in the parts shown below, marked [!! ...]") {
		t.Errorf("citation marks: %q", got)
	}
	// Two of three shown: the plural.
	pl := nowPage{Kind: "shown", Abs: "/s/home.md", Text: "# h\n\n## Rules and limits\nA (as of 2020-01-01).\nB (as of 2020-01-02).\n\n## Overview\nC (as of 2020-01-03).\n", Marks: []nowMark{
		{Line: 4, Kind: "old_as_of", Date: "2020-01-01", Days: 900},
		{Line: 5, Kind: "old_as_of", Date: "2020-01-02", Days: 900},
		{Line: 8, Kind: "old_as_of", Date: "2020-01-03", Days: 900},
	}}
	if got = nowPageOutput(t, pl, 1); !strings.Contains(got, "; 2 of them are in the parts shown below, marked [old ...]") {
		t.Errorf("two of three shown: %q", got)
	}
}

func TestNowPageHeaderCountsInheritedDecisions(t *testing.T) {
	// Parts of the pump: the fan has a page checked in on day 15 and the
	// shelf has none. Of the decisions on the pump (days 14 and 20) the later
	// one is newer than the fan's page.
	build := func(extra map[string]string) map[string]string {
		files := nowGapMarksFiles()
		add := func(day, n int, kind, extra, body string) string {
			id := nowGapID(day, n)
			files[recPath(id)] = recText(id, kind, extra, body)
			return id
		}
		add(1, 30, "topic", "slug: fan\nunder: pump", "The fan.\n")
		add(1, 33, "topic", "slug: shelf\nunder: pump", "The shelf.\n")
		add(1, 34, "topic", "slug: attic\nunder: home", "The attic.\n")
		add(15, 31, "change", "topic: fan\npage: pages/fan.md", "Wrote the page.\n")
		files["pages/fan.md"] = "# Fan\n\n## What it is\n- The fan.\n"
		files["pages/shelf.md"] = "# Shelf\n\n## What it is\n- The shelf.\n"
		// After the page: a test decision on the pump, and a decision on a
		// topic that is not above the fan.
		add(23, 32, "decision", "topic: pump\ntest: yes", "A test decision."+sections)
		add(22, 35, "decision", "topic: attic", "Close the hatch."+sections)
		for path, text := range extra {
			files[path] = text
		}
		return files
	}
	rec := func(files map[string]string, day, n int, kind, extra, body string) string {
		id := nowGapID(day, n)
		files[recPath(id)] = recText(id, kind, extra, body)
		return id
	}
	for _, c := range []struct {
		name      string
		topic     string
		more      func(files map[string]string)
		wantCount int // newer_decisions
		wantRows  int // decision rows marked newer than the page
	}{
		{"in force", "fan", func(map[string]string) {}, 1, 1},
		{"replaced above, still counted", "fan", func(f map[string]string) {
			rec(f, 21, 36, "decision", "topic: pump\nreplaces: "+nowGapID(20, 4), "Defrost before eight."+sections)
		}, 2, 1},
		{"replaced on the topic itself, still counted", "fan", func(f map[string]string) {
			old := rec(f, 20, 37, "decision", "topic: fan", "Spin slowly."+sections)
			rec(f, 21, 38, "decision", "topic: fan\nreplaces: "+old, "Spin fast."+sections)
		}, 3, 2},
		{"a page not checked in", "shelf", func(map[string]string) {}, 0, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			files := build(nil)
			c.more(files)
			v := nowTopicView(t, files, []string{"pages"}, c.topic, false)
			rows := 0
			for _, d := range v.Decisions {
				if d.NewerThanPage {
					rows++
				}
			}
			// The row of the test decision is marked too; the count leaves it out.
			if c.topic == "fan" {
				rows--
			}
			if rows != c.wantRows || v.Page.NewerDecisions != c.wantCount {
				t.Errorf("rows newer than the page %d (want %d), page counts %d (want %d)", rows, c.wantRows, v.Page.NewerDecisions, c.wantCount)
			}
			var out bytes.Buffer
			renderNowTopicText(&out, v, 1<<20, func(format string, a ...any) { fmt.Fprintf(&out, format+"\n", a...) })
			if c.topic == "shelf" {
				if strings.Contains(out.String(), "since then") {
					t.Errorf("a page never checked in has a count: %q", out.String())
				}
				var doc bytes.Buffer
				if err := renderNowTopicJSON(&doc, nowTopicView(t, files, []string{"pages"}, c.topic, true)); err != nil {
					t.Fatal(err)
				}
				if n := nowJSONAt(t, doc.Bytes(), "page"); n["newer_decisions"] != nil {
					t.Errorf("newer_decisions without a check-in: %v", n["newer_decisions"])
				}
				return
			}
			want := fmt.Sprintf("since then %d %s and 0 notes", c.wantCount, nowPlural(c.wantCount, "decision"))
			if !strings.Contains(out.String(), want) {
				t.Errorf("header lacks %q: %q", want, out.String())
			}
		})
	}
}
