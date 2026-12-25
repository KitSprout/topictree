package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// The view of now without a topic: what is listed, in what order and under
// which heading, as plain values copied from the catalog. nowListOf holds
// every rule that decides it; renderNowListText and renderNowListJSON print
// it and read nothing else.

// nowList is every open task, by state.
type nowList struct {
	// Doc: the view was built for the document (nowListOf with doc set), so
	// it holds what only the document carries; the JSON renderer refuses a
	// view without it.
	Doc bool
	// SyncStop is the store folder's sync stop as find --json writes it
	// (JSON, "null" when there is none), and PagesEdited the pages edited and
	// not checked in, as paths from the store folder: filled only for a
	// document (nowListOf with doc set); the text form prints the note on
	// edited pages after the list itself.
	SyncStop    string
	PagesEdited []string
	Groups      []nowGroup // in display order; none: no open task
}

// nowGroup is one state's group.
type nowGroup struct {
	State string
	// Role is how the group is listed: "first" (the store's first open
	// state, by main topic, with every open checkbox), "waiting" (by owner),
	// "monitoring" (what is due first), "deferred" (folded to a count but
	// what is due), "other" (the store's other open states and states it
	// does not have).
	Role   string
	Count  int      // JSON count: open tasks, plus open checkboxes in the first group
	Subs   []nowSub // first: by topic; waiting: ready, owners, no owner, blocked; deferred: the due ones
	Rows   []nowRow // monitoring and other
	NotDue int      // deferred: how many are not listed
}

// nowSub is a group within a state's group.
type nowSub struct {
	Kind  string // "topic", "ready", "owner", "no_owner", "blocked", "due"
	Name  string // the topic ("" for none) or the owner; "" for the other kinds
	Count int    // JSON count: includes open checkboxes by topic and counts a waiting task under each owner
	Rows  []nowRow
}

// nowRow is one listed item, with the items listed under it.
type nowRow struct {
	ID, Date  string
	Serial    string // a format-3 task page's number
	HasSerial bool
	Title     string // a page's title, a record's summary line, as written
	Topic     string // its main topic, "" for none
	Path      string
	Page      bool // the item is a page
	Task      bool // the item is a task (a todo)
	Closed    bool // a task in a closed state
	Own       bool // an open task of the group it is listed in (first: not a page listed only for its checkboxes)
	// BoxesOnly: the item is listed only because it has open checkboxes
	// (the first group; the open tasks of a topic): the JSON count
	// includes its checkboxes. Text headings count open tasks once.
	BoxesOnly bool
	Test      bool
	State     string
	FirstOpen bool // the state is the store's first open state
	Owners    []string
	Recheck   string
	// RecheckDue: the recheck is a date that has come.
	RecheckDue bool
	BlockedBy  string
	// BlockedClosed: what it is blocked by is a task that is closed.
	BlockedClosed bool
	Boxes         []nowBox // the first group, a topic's open tasks: a page's open checkboxes, in document order
	Children      []nowRow // tasks listed under it
	// Match is why the item is listed under the topic now <topic> shows;
	// zero in the list of every open task.
	Match nowMatch
	// Item is the object find --json writes for the item, without its text:
	// filled only for a document, as it costs more than the text form takes.
	Item string
}

// nowBox is an open checkbox of a page.
type nowBox struct {
	ID, Text string
	Depth    int // how many open checkboxes it sits in
}

// nowListOf builds the view of every open todo, by state: the first open
// state by main topic; waiting by owner, with what is ready to resume first
// and what is blocked by an open item last; monitoring with what is due
// first; deferred as a count, with what is due listed; then the store's
// other open states. With doc set it also holds what only the document
// carries: the sync stop, the pages edited and each row's find object.
func (sto *Store) nowListOf(doc bool) nowList {
	s, c := sto.Settings, sto.Cat
	v := nowList{Doc: doc}
	if doc {
		v.SyncStop = syncStopJSON()
		v.PagesEdited, _ = st.pagesEdited()
	}
	rw := sto.nowRower(doc)
	today, row := rw.today, rw.row
	byState := map[string][]*Item{}
	var unknown []string
	for _, it := range c.Items {
		if !isOpen(it) {
			continue
		}
		if it.Category == "" && !contains(unknown, it.State) {
			unknown = append(unknown, it.State)
		}
		byState[it.State] = append(byState[it.State], it)
	}
	sort.Strings(unknown)
	// The Todo group, by main topic: the state todo where the store has it
	// (the default set), else its first open state.
	first := firstOpen(s)
	if stateCategory(s, "todo") == "open" {
		first = "todo"
	}
	order := []string{first}
	for _, st := range []string{"waiting", "monitoring", "deferred"} {
		if st != first && stateCategory(s, st) == "open" {
			order = append(order, st)
		}
	}
	for _, sv := range s.States {
		if sv.Category == "open" && !contains(order, sv.Value) {
			order = append(order, sv.Value)
		}
	}
	order = append(order, unknown...)
	// nested lists a group's items with each task under its parent where the
	// parent is in the same group, 50 levels deep at most.
	nested := func(items []*Item) []nowRow {
		children := childrenByParent(items)
		in := map[string]bool{}
		for _, it := range items {
			if it.Part == "page" && it.ID != "" {
				in[it.ID] = true
			}
		}
		var out []nowRow
		seen := map[*Item]bool{}
		var put func(it *Item, d int) (nowRow, bool)
		put = func(it *Item, d int) (nowRow, bool) {
			if seen[it] || d > 50 {
				return nowRow{}, false
			}
			seen[it] = true
			r := row(it, true)
			for _, k := range children[it.ID] {
				if k.Part == "page" && k != it {
					if kr, ok := put(k, d+1); ok {
						r.Children = append(r.Children, kr)
					}
				}
			}
			return r, true
		}
		for _, it := range items {
			if p := it.ParentID; it.Part != "page" || p == "" || p == it.ID || !in[p] {
				if r, ok := put(it, 0); ok {
					out = append(out, r)
				}
			}
		}
		for _, it := range items {
			if r, ok := put(it, 0); ok { // a task whose parents loop is listed all the same
				out = append(out, r)
			}
		}
		return out
	}
	// The Todo group also holds every open checkbox, under its page, whatever
	// the page's kind: a page that is not a todo of the group itself is shown
	// with them, marked with its state or as closed.
	type entry struct {
		it    *Item
		own   bool // the item is a todo of the group itself
		boxes []*Item
	}
	var entries []entry
	for _, it := range c.Items {
		own := isOpen(it) && it.State == first
		var boxes []*Item
		if it.Part == "page" {
			boxes = openBoxes(it)
		}
		if own || len(boxes) > 0 {
			entries = append(entries, entry{it, own, boxes})
		}
	}
	sub := func(kind, name string, items []*Item) []nowSub {
		if len(items) == 0 {
			return nil
		}
		return []nowSub{{Kind: kind, Name: name, Count: len(items), Rows: nested(items)}}
	}
	for _, state := range order {
		items := byState[state]
		count := len(items)
		if state == first {
			count = 0
			for _, e := range entries {
				if e.own {
					count++
				}
				count += len(e.boxes)
			}
		}
		if count == 0 {
			continue
		}
		g := nowGroup{State: state, Role: "other", Count: count}
		switch {
		case state == first:
			g.Role = "first"
			byTopic := map[string][]entry{}
			counts := map[string]int{}
			var topics []string
			names := map[string]string{}
			for _, e := range entries {
				t := shownTopic(e.it)
				if t == "" {
					t = "(no topic)"
				}
				if _, ok := byTopic[t]; !ok {
					topics = append(topics, t)
					names[t] = shownTopic(e.it)
				}
				byTopic[t] = append(byTopic[t], e)
				counts[t] += len(e.boxes)
				if e.own {
					counts[t]++
				}
			}
			for _, t := range topics {
				sg := nowSub{Kind: "topic", Name: names[t], Count: counts[t]}
				// Format 3: a task listed here under its parent, when the parent is
				// listed here too.
				listed := map[string]bool{}
				for _, e := range byTopic[t] {
					if e.own && e.it.Part == "page" && e.it.ID != "" {
						listed[e.it.ID] = true
					}
				}
				children := map[string][]entry{}
				var tops []entry
				for _, e := range byTopic[t] {
					if p := e.it.ParentID; e.own && e.it.Part == "page" && p != "" && p != e.it.ID && listed[p] {
						children[p] = append(children[p], e)
						continue
					}
					tops = append(tops, e)
				}
				done := map[*Item]bool{}
				var put func(e entry) (nowRow, bool)
				put = func(e entry) (nowRow, bool) {
					if done[e.it] {
						return nowRow{}, false
					}
					done[e.it] = true
					r := row(e.it, e.own)
					r.BoxesOnly = !e.own
					r.Boxes = boxesOf(e.boxes)
					for _, ch := range children[e.it.ID] {
						if cr, ok := put(ch); ok {
							r.Children = append(r.Children, cr)
						}
					}
					return r, true
				}
				for _, e := range tops {
					if r, ok := put(e); ok {
						sg.Rows = append(sg.Rows, r)
					}
				}
				for _, e := range byTopic[t] {
					if r, ok := put(e); ok { // a task whose parents loop is listed all the same
						sg.Rows = append(sg.Rows, r)
					}
				}
				g.Subs = append(g.Subs, sg)
			}
		case state == "deferred":
			// Folded to a count, but a task whose recheck has come is
			// listed, the earliest first.
			g.Role = "deferred"
			var due []*Item
			for _, it := range items {
				if realDate(it.Recheck) && it.Recheck <= today {
					due = append(due, it)
				}
			}
			sort.SliceStable(due, func(i, j int) bool { return due[i].Recheck < due[j].Recheck })
			g.Subs = sub("due", "", due)
			g.NotDue = len(items) - len(due)
		case state == "waiting":
			g.Role = "waiting"
			var ready, blocked, nobody []*Item
			byOwner := map[string][]*Item{}
			var owners []string
			for _, v := range c.L.Owner.Values {
				owners = append(owners, v.Name)
			}
			for _, it := range items {
				to := c.byID[it.BlockedBy]
				switch {
				case len(it.Owner) > 0:
					for _, o := range it.Owner {
						if !contains(owners, o) {
							owners = append(owners, o)
						}
						if l := byOwner[o]; len(l) == 0 || l[len(l)-1] != it { // an owner written twice
							byOwner[o] = append(l, it)
						}
					}
				case to != nil && to.Todo && isClosed(to.Category):
					ready = append(ready, it)
				case s.namesItem(it.BlockedBy):
					blocked = append(blocked, it)
				default:
					nobody = append(nobody, it)
				}
			}
			g.Subs = append(g.Subs, sub("ready", "", ready)...)
			for _, o := range owners {
				g.Subs = append(g.Subs, sub("owner", o, byOwner[o])...)
			}
			g.Subs = append(g.Subs, sub("no_owner", "", nobody)...)
			g.Subs = append(g.Subs, sub("blocked", "", blocked)...)
		case state == "monitoring":
			g.Role = "monitoring"
			rank := func(it *Item) int {
				switch {
				case realDate(it.Recheck) && it.Recheck <= today:
					return 0
				case realDate(it.Recheck):
					return 1
				}
				return 2
			}
			sorted := append([]*Item{}, items...)
			sort.SliceStable(sorted, func(i, j int) bool {
				a, b := sorted[i], sorted[j]
				if rank(a) != rank(b) {
					return rank(a) < rank(b)
				}
				return rank(a) < 2 && a.Recheck < b.Recheck
			})
			g.Rows = nested(sorted)
		default:
			g.Rows = nested(items)
		}
		v.Groups = append(v.Groups, g)
	}
	return v
}

// nowRower makes the rows of either view from the catalog's items: what both
// builders share, so that a task reads the same in the list and under a
// topic.
type nowRower struct {
	s      *Settings
	c      *Catalog
	today  string // the store's date, once per build
	first0 string // the store's first open state
	doc    bool   // each row also holds its find object
}

func (sto *Store) nowRower(doc bool) nowRower {
	return nowRower{s: sto.Settings, c: sto.Cat, today: sto.today(), first0: firstOpen(sto.Settings), doc: doc}
}

// row copies what a row shows of an item; own: the item is an open task of
// what it is listed in.
func (rw nowRower) row(it *Item, own bool) nowRow {
	r := nowRow{ID: it.ID, Date: it.Date, Path: it.Path, Topic: shownTopic(it), Page: it.Part == "page",
		Task: it.Todo, Closed: it.Todo && isClosed(it.Category), Own: own, Test: it.Test, State: it.State,
		FirstOpen: it.State == rw.first0, Owners: append([]string(nil), it.Owner...), Recheck: it.Recheck, BlockedBy: it.BlockedBy}
	for _, fv := range it.Fields {
		// format 3: a task's number leads its line
		if it.Part == "page" && fv != nil && fv.Field.Type == "serial" && fv.State == "value" {
			r.Serial, r.HasSerial = fv.One, true
		}
	}
	if it.Part == "page" {
		r.Title = it.Head
	} else {
		r.Title = it.Rec.summaryLine()
	}
	r.RecheckDue = it.Recheck != "" && realDate(it.Recheck) && it.Recheck <= rw.today
	if it.BlockedBy != "" {
		if to := rw.c.byID[it.BlockedBy]; to != nil && to.Todo && isClosed(to.Category) {
			r.BlockedClosed = true
		}
	}
	if rw.doc {
		r.Item = itemJSON(it, rw.s, false)
	}
	return r
}

// boxesOf copies a page's open checkboxes, each with how many of the open
// checkboxes it sits in.
func boxesOf(boxes []*Item) []nowBox {
	open := map[*Item]bool{}
	for _, x := range boxes {
		open[x] = true
	}
	var out []nowBox
	for _, x := range boxes {
		depth := 0
		for p, i := x.parentBox, 0; p != nil && i < 100; p, i = p.parentBox, i+1 {
			if open[p] {
				depth++
			}
		}
		out = append(out, nowBox{ID: x.ID, Text: x.Head, Depth: depth})
	}
	return out
}

// The view of now <topic>: the topic, the decisions in force for it, its open
// tasks, the pages to review and its page, as plain values. nowTopicOf holds
// every rule that decides it and makes every git call; renderNowTopicText
// and renderNowTopicJSON print it and read nothing else.

// nowTopic is one topic or tree value.
type nowTopic struct {
	// Doc, SyncStop and PagesEdited as nowList has them; each row's Item
	// likewise is filled only for the document.
	Doc         bool
	SyncStop    string
	PagesEdited []string
	Alias       nowAlias // how the name asked for led here
	Node        nowNode
	Conflicts   []nowConflict // the topic's decisions replaced by more than one
	Decisions   []nowDecision // in force: the topic's, and those of its ancestors
	OpenCount   int           // JSON count: open tasks and their open checkboxes
	Records     []nowRow      // open tasks that are records, nested by parent
	Pages       []nowRow      // task pages and pages with open checkboxes, nested by parent
	Reviews     []nowReview   // pages whose review date has come, the earliest first
	Page        nowPage
}

// nowAlias is an earlier name that led to the node.
type nowAlias struct {
	Kind     string // "renamed", "merged"; "" when the name asked for is the node's own
	From, To string // the name asked for, the name shown
}

// nowNode is a topic or tree value as its heading shows it.
type nowNode struct {
	Name        string
	Description string // a value's definition, a topic's one line
	Closed      bool   // a value of the closed tree
	Retired     bool   // a value marked retired
	Level       string // a value: the tree level of its depth, "" when its depth has none
	Under       string // a topic: the topic or value it hangs under, "" for none
	NoHome      bool   // a topic that hangs under nothing
	UnderRaw    string // NoHome: the home it names that is not in the tree, as written
	Also, Names []string
	Related     []string
	Was         []string // the names it had before
}

// nowMatch is why an item is listed under a topic.
type nowMatch struct {
	// Kind: "main" (its main topic is the topic), "below" (filed under a
	// topic below it), "also", "detail" (it reaches the topic that way),
	// "inherited" (a decision filed on an ancestor).
	Kind string
	// Topic: main: the topic; below: the topic it is filed under; also,
	// detail: its main topic, "" for none; inherited: the ancestor.
	Topic string
}

// nowConflict is a decision replaced by more than one decision.
type nowConflict struct {
	ID         string
	ReplacedBy []string
}

// nowDecision is a decision in force.
type nowDecision struct {
	Row           nowRow
	Statement     string   // as written
	Amends        string   // the decision it amends, when the store has it
	AmendedBy     []string // the decisions in force that amend it
	NewerThanPage bool     // recorded after the page's last check-in
}

// nowReview is a page whose review date has come.
type nowReview struct {
	Row     nowRow
	Date    string // the review date, as written
	DaysDue int    // how many days ago it came
}

// nowPage is the topic's page.
type nowPage struct {
	// Kind: "none" (the store gives no pages folder), "not_plain" (the
	// path is no plain file), "missing" (no page yet), "shown".
	Kind     string
	Path     string // from the store folder, "" for none
	Abs      string // the absolute path the text form prints
	Folder   string // the store's pages folder
	Err      string // not_plain: why, as plainFile words it
	ErrKind  string // not_plain: "symlink", "not_a_file", "not_a_folder"
	ErrPath  string // not_plain: the component it is about, from the store folder
	Template bool   // missing: the text form offers the page's shape (a topic, not a value)
	// CheckedIn: the day of the page's last check-in, "" for none; Dirty:
	// the page has an edit that is not checked in; NewerDecisions,
	// NewerNotes: what was recorded for the topic since that check-in.
	CheckedIn      string
	Dirty          bool
	NewerDecisions int
	NewerNotes     int
	Text           string    // shown: the file's text as it is
	Marks          []nowMark // shown: its marked lines, by line
}

// nowMark is a marked line of a page.
type nowMark struct {
	Line  int    // counted from 1, in the text with its line breaks read as one
	Kind  string // "replaced_citation", "old_as_of"
	Cites []nowCite
	Date  string // old_as_of: the oldest "as of" date of the line
	Days  int    // old_as_of: how old it is
}

// nowCite is an id a page line cites, and what is wrong with citing it.
type nowCite struct {
	ID string
	// Problem: "replaced", "not_in_force", "not_a_record"; "" for none.
	Problem    string
	ReplacedBy []string // replaced: by what
}

// nowTopicOf builds the view of the node a name finds: refused when the
// store's tree has no such name. With doc set it also holds what only the
// document carries.
func (sto *Store) nowTopicOf(name string, doc bool) nowTopic {
	s, c := sto.Settings, sto.Cat
	node, alias := nodeNamed(c, name)
	rw := sto.nowRower(doc)
	v := nowTopic{Doc: doc, Alias: alias, Node: c.nodeOf(node)}
	if doc {
		v.SyncStop = syncStopJSON()
		v.PagesEdited, _ = st.pagesEdited()
	}
	// The page's last check-in, when there is a page to compare with.
	pg := ""
	if s.Pages != "" { // a format-3 store that gives no topic-pages folder has no pages
		pg = s.Pages + node.Name + ".md"
	}
	pt := ""
	if exists(pg) && plainFile(pg) == nil {
		if at, gone := c.pageState(node); !gone {
			pt = at
		}
	}
	// The decisions in force: those the node matches, and those filed under one
	// of its ancestors, which hold for it too.
	above := map[*TreeNode]bool{}
	for n, i := parentOf(node), 0; n != nil && i < 1000; n, i = parentOf(n), i+1 {
		above[n] = true
	}
	type shown struct {
		it *Item
		m  nowMatch
	}
	var decs, todos, reviews []shown
	var pages []*Item
	pageMatch := map[*Item]nowMatch{}
	today := rw.today
	newerDec, newerNotes := 0, 0
	for _, it := range c.Items {
		m, ok := matchOf(it, node)
		if !ok {
			if it.Kind == "decision" && it.Place != nil && it.Place.topic != nil && above[canon(it.Place.topic)] {
				// Counted as the topic's own are, replaced or not; only one in force has a row.
				if pt != "" && it.Rec.order > pt && !it.Test {
					newerDec++
				}
				if c.inForce(it.Rec) {
					decs = append(decs, shown{it, nowMatch{Kind: "inherited", Topic: canon(it.Place.topic).Name}})
				}
			}
			continue
		}
		if it.Part == "page" {
			// A page-kind todo, and a page's open checkboxes, under the page.
			if isOpen(it) || len(openBoxes(it)) > 0 {
				pages = append(pages, it)
				pageMatch[it] = m
			}
			if d := reviewDate(it); realDate(d) && d <= today {
				reviews = append(reviews, shown{it, m})
			}
			continue
		}
		if it.Rec == nil {
			continue // an entry or a checkbox: shown with its page
		}
		if pt != "" && it.Rec.order > pt && !it.Test {
			switch it.Kind {
			case "decision":
				newerDec++
			case "note":
				newerNotes++
			}
		}
		switch {
		case it.Kind == "decision":
			if n := len(c.replacedBy[it.Rec.ID]); n > 1 {
				v.Conflicts = append(v.Conflicts, nowConflict{ID: it.Rec.ID, ReplacedBy: append([]string(nil), c.replacedBy[it.Rec.ID]...)})
			}
			if c.inForce(it.Rec) {
				decs = append(decs, shown{it, m})
			}
		case isOpen(it):
			todos = append(todos, shown{it, m})
		}
	}
	amendments := map[*RecordFile][]string{}
	if len(decs) > 0 {
		for _, r := range c.Records {
			if r.Kind == "decision" {
				if target := c.amended(r); target != nil && c.inForce(r) {
					amendments[target] = append(amendments[target], r.ID)
				}
			}
		}
	}
	for _, d := range decs {
		r := d.it.Rec
		row := rw.row(d.it, false)
		row.Match = d.m
		dec := nowDecision{Row: row, NewerThanPage: pt != "" && r.order > pt, AmendedBy: append([]string(nil), amendments[r]...)}
		if a := c.amended(r); a != nil {
			dec.Amends = a.ID
		}
		dec.Statement, _ = sectionsOf(r.Body)
		v.Decisions = append(v.Decisions, dec)
	}
	v.OpenCount = len(todos)
	for _, p := range pages {
		if isOpen(p) {
			v.OpenCount++
		}
		v.OpenCount += len(openBoxes(p))
	}
	// Open tasks that are records, each under its parent when the parent is
	// listed too, 50 levels deep at most.
	listed := map[string]bool{}
	recordChildren := map[string][]shown{}
	for _, t := range todos {
		r := t.it.Rec
		listed[r.ID] = true
		parent := r.one["parent"]
		recordChildren[parent] = append(recordChildren[parent], t)
	}
	done := map[string]bool{}
	var tree func(t shown, depth int) nowRow
	tree = func(t shown, depth int) nowRow {
		r := t.it.Rec
		done[r.ID] = true
		row := rw.row(t.it, true)
		row.Match = t.m
		if depth > 50 {
			return row
		}
		for _, k := range recordChildren[r.ID] {
			if !done[k.it.Rec.ID] {
				row.Children = append(row.Children, tree(k, depth+1))
			}
		}
		return row
	}
	for _, t := range todos {
		if par := t.it.Rec.one["parent"]; done[t.it.Rec.ID] || (par != "" && listed[par]) {
			continue
		}
		v.Records = append(v.Records, tree(t, 0))
	}
	for _, t := range todos { // a todo whose parent chain loops is listed all the same
		if !done[t.it.Rec.ID] {
			v.Records = append(v.Records, tree(t, 0))
		}
	}
	// Format 3: a task under its parent, when the parent is listed here too.
	pageChildren := childrenByParent(pages)
	shownPage := map[string]bool{}
	for _, p := range pages {
		if p.ID != "" {
			shownPage[p.ID] = true
		}
	}
	pageDone := map[*Item]bool{}
	var pageTree func(p *Item, depth int) (nowRow, bool)
	pageTree = func(p *Item, depth int) (nowRow, bool) {
		if pageDone[p] {
			return nowRow{}, false
		}
		pageDone[p] = true
		row := rw.row(p, isOpen(p))
		row.Match = pageMatch[p]
		row.BoxesOnly = !isOpen(p)
		row.Boxes = boxesOf(openBoxes(p))
		if depth > 50 {
			return row, true
		}
		for _, k := range pageChildren[p.ID] {
			if k.ID != p.ID {
				if kr, ok := pageTree(k, depth+1); ok {
					row.Children = append(row.Children, kr)
				}
			}
		}
		return row, true
	}
	for _, p := range pages {
		if p.ParentID == p.ID || !shownPage[p.ParentID] {
			if r, ok := pageTree(p, 0); ok {
				v.Pages = append(v.Pages, r)
			}
		}
	}
	for _, p := range pages {
		if r, ok := pageTree(p, 0); ok { // a task whose parents loop is listed all the same
			v.Pages = append(v.Pages, r)
		}
	}
	// The pages whose review date has come, the earliest first.
	sort.SliceStable(reviews, func(i, j int) bool { return reviewDate(reviews[i].it) < reviewDate(reviews[j].it) })
	for _, p := range reviews {
		row := rw.row(p.it, false)
		row.Match = p.m
		d := reviewDate(p.it)
		v.Reviews = append(v.Reviews, nowReview{Row: row, Date: d, DaysDue: reviewDays(d, today)})
	}
	// The page.
	pv := nowPage{Path: pg, Folder: s.Pages, NewerDecisions: newerDec, NewerNotes: newerNotes}
	if pg != "" {
		pv.Abs = filepath.Join(st.copy, filepath.FromSlash(pg))
	}
	switch kind, at := plainFileFacts(pg); {
	case pg == "":
		pv.Kind = "none"
	case kind != "":
		pv.Kind, pv.Err, pv.ErrKind, pv.ErrPath = "not_plain", plainFileErr(kind, at).Error(), kind, at
	case !exists(pg):
		// A value of the tree may have a page; only a topic is asked for one.
		pv.Kind, pv.Template = "missing", !node.Closed
	default:
		pv.Kind = "shown"
		raw, _ := os.ReadFile(pg)
		pv.Text = string(raw)
		pv.Marks = c.pageMarks(nowPageLines(pv.Text), rw.today)
		if pt != "" {
			pv.CheckedIn = day(pt)
			if out, _ := git("-C", st.copy, "status", "--porcelain", "--", pg); strings.TrimSpace(out) != "" {
				pv.Dirty = true
			}
		}
	}
	v.Page = pv
	return v
}

// nowPageLines is a page's text as its lines, read as now shows it: line breaks
// of any kind as one, trailing space and blank lines dropped.
func nowPageLines(text string) []string {
	return strings.Split(strings.TrimRight(normalizeText([]byte(text)), " \t\n")+"\n", "\n")
}

// pageMarks finds a page's marked lines: those that cite a decision that was
// replaced or is no longer in force, or an id that is not a record; then
// those whose oldest "as of" date lies more than oldAsOfDays before today (a
// date that is no real day is left alone). Sorted by line, a line's cites
// before its date.
func (c *Catalog) pageMarks(lines []string, today string) []nowMark {
	var marks []nowMark
	for i, l := range lines {
		var cites []nowCite
		for _, id := range citedIDs(l) {
			if f := c.citeOf(id); f.Problem != "" {
				cites = append(cites, f)
			}
		}
		if len(cites) > 0 {
			marks = append(marks, nowMark{Line: i + 1, Kind: "replaced_citation", Cites: cites})
		}
	}
	if t, err := time.Parse("2006-01-02", today); err == nil {
		for i, l := range lines {
			oldest := ""
			for _, m := range reAsOf.FindAllStringSubmatch(l, -1) {
				if realDate(m[1]) && (oldest == "" || m[1] < oldest) {
					oldest = m[1]
				}
			}
			if oldest == "" {
				continue
			}
			d, _ := time.Parse("2006-01-02", oldest)
			if days := int(t.Sub(d).Hours() / 24); days > oldAsOfDays {
				marks = append(marks, nowMark{Line: i + 1, Kind: "old_as_of", Date: oldest, Days: days})
			}
		}
	}
	sort.SliceStable(marks, func(i, j int) bool { return marks[i].Line < marks[j].Line })
	return marks
}

// reviewDays is how many days ago a review date came.
func reviewDays(d, today string) int {
	a, err1 := time.Parse("2006-01-02", d)
	b, err2 := time.Parse("2006-01-02", today)
	days := 0
	if err1 == nil && err2 == nil {
		days = int(b.Sub(a).Hours() / 24)
	}
	return days
}
