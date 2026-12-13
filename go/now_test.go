package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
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
// key twice and exactly the keys of its kind, in order.
func checkNowListJSONKeys(t *testing.T, doc []byte) {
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
	keys := map[string][]string{
		"document": {"version", "form", "sync_stop", "pages_edited", "groups"},
		"group":    {"state", "role", "count", "subgroups", "items", "not_due"},
		"subgroup": {"kind", "name", "count", "items"},
		"row":      {"item", "title", "recheck_due", "blocked_by_closed", "open_boxes", "children"},
		"box":      {"id", "text", "depth"},
		"item":     append(append([]string{}, itemKeys...), "after_close", "closing"),
	}
	var check func(v any, kind, at string)
	list := func(v any, kind, at string) {
		a, ok := v.([]any)
		if !ok {
			t.Errorf("%s is not a list", at) // null included: a list is [] when empty
			return
		}
		for i, x := range a {
			check(x, kind, fmt.Sprintf("%s[%d]", at, i))
		}
	}
	check = func(v any, kind, at string) {
		o, ok := v.(*nowJSONObject)
		if !ok {
			if kind == "item" && v == nil {
				t.Errorf("%s: a row has no find object", at)
			} else if kind != "sync_stop" {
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
			switch {
			case kind == "document" && k == "groups":
				list(o.vals[i], "group", sub)
			case kind == "document" && k == "sync_stop":
				check(o.vals[i], "sync_stop", sub)
			case kind == "group" && k == "subgroups":
				list(o.vals[i], "subgroup", sub)
			case (kind == "group" || kind == "subgroup") && k == "items", kind == "row" && k == "children":
				list(o.vals[i], "row", sub)
			case kind == "row" && k == "open_boxes":
				list(o.vals[i], "box", sub)
			case kind == "row" && k == "item":
				check(o.vals[i], "item", sub)
			default:
				// any other object (a field's value, the sync stop's) is
				// checked for duplicates only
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
	}
	check(v, "document", "document")
}
