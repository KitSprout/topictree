package main

import "sort"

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
	Count  int      // the number its heading shows
	Subs   []nowSub // first: by topic; waiting: ready, owners, no owner, blocked; deferred: the due ones
	Rows   []nowRow // monitoring and other
	NotDue int      // deferred: how many are not listed
}

// nowSub is a group within a state's group.
type nowSub struct {
	Kind  string // "topic", "ready", "owner", "no_owner", "blocked", "due"
	Name  string // the topic ("" for none) or the owner; "" for the other kinds
	Count int    // the number its heading shows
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
	Boxes         []nowBox // the first group: a page's open checkboxes, in document order
	Children      []nowRow // tasks listed under it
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
	today := sto.today()
	first0 := firstOpen(s)
	row := func(it *Item, own bool) nowRow {
		r := nowRow{ID: it.ID, Date: it.Date, Path: it.Path, Topic: shownTopic(it), Page: it.Part == "page",
			Task: it.Todo, Closed: it.Todo && isClosed(it.Category), Own: own, Test: it.Test, State: it.State,
			FirstOpen: it.State == first0, Owners: append([]string(nil), it.Owner...), Recheck: it.Recheck, BlockedBy: it.BlockedBy}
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
		r.RecheckDue = it.Recheck != "" && realDate(it.Recheck) && it.Recheck <= today
		if it.BlockedBy != "" {
			if to := c.byID[it.BlockedBy]; to != nil && to.Todo && isClosed(to.Category) {
				r.BlockedClosed = true
			}
		}
		if doc {
			r.Item = itemJSON(it, s, false)
		}
		return r
	}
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
				t := todoTopic(e.it)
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
