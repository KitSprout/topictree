package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// topics, log and now: what a store holds, by its tree and by its todos'
// states.

// nodeOrDie finds the node a command is asked about. A name the node had
// before is said so, on the command's first line.
func nodeOrDie(c *Catalog, name string, w io.Writer) *TreeNode {
	n := c.resolve(name)
	if n == nil {
		die("'%s' is not in the store's tree; topictree topic list prints the tree.%s", name, unknownName3())
	}
	if n.Name != name {
		what, how := "Topic", c.aliasHow[name]
		if n.Closed {
			what = "Value"
		}
		if how == "" {
			how = "renamed to"
		}
		fmt.Fprintf(w, "%s %s was %s %s; showing %s.\n", what, name, how, n.Name, n.Name)
	}
	return n
}

// earlierNames lists the names an open topic had before, in order.
func (c *Catalog) earlierNames(n *TreeNode) []string {
	var out []string
	for name, to := range c.alias {
		if canon(to) == n {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// nodeMarks is what follows a node's name and description: an open topic's
// home, also and names, a closed value's level, and the names it had before.
func (c *Catalog) nodeMarks(n *TreeNode, withHome bool) string {
	var b strings.Builder
	if n.Closed {
		v := c.L.Tree.Lookup(n.Name)
		if withHome && n.Depth >= 1 && n.Depth <= len(c.S.Levels) {
			b.WriteString("  [" + c.S.Levels[n.Depth-1] + "]")
		}
		if v != nil && len(v.Was) > 0 {
			b.WriteString("  (was: " + joinList(v.Was) + ")")
		}
		if n.Retired {
			b.WriteString("  (retired)")
		}
		return b.String()
	}
	t := n.state
	if withHome {
		switch {
		case parentOf(n) != nil:
			b.WriteString("  [under " + parentOf(n).Name + "]")
		case t != nil && t.UnderRaw != "":
			b.WriteString("  [no home: '" + t.UnderRaw + "' is not in the tree]")
		default:
			b.WriteString("  [no home]")
		}
	}
	if t != nil && len(t.Also) > 0 {
		b.WriteString("  [also: " + joinList(t.Also) + "]")
	}
	if t != nil && len(t.Names) > 0 {
		b.WriteString("  [names: " + joinList(t.Names) + "]")
	}
	if was := c.earlierNames(n); len(was) > 0 {
		b.WriteString("  (was: " + joinList(was) + ")")
	}
	return b.String()
}

// described is a node's description: a closed value's definition, an open
// topic's one line.
func (c *Catalog) described(n *TreeNode) string {
	if n.Closed {
		if v := c.L.Tree.Lookup(n.Name); v != nil {
			return v.Def
		}
		return ""
	}
	if n.state != nil {
		return n.state.Desc
	}
	return ""
}

// cmdTopicList is topictree topic list, format 3's name of topics.
func cmdTopicList(args []string) {
	printTree(args, "topictree topic list")
}

// printTree prints the store's tree: its closed values and the open topics
// under them.
func printTree(args []string, name string) {
	if len(args) > 0 {
		die("%s takes no argument; topictree now <topic> shows one topic.", name)
	}
	sto := openRead()
	c := sto.Cat
	w := std.out
	children := map[*TreeNode][]*TreeNode{} // a node -> the open topics that hang under it
	var homeless []*TreeNode
	for _, t := range c.topics {
		if t.merged || t.Last == nil {
			continue
		}
		if p := parentOf(t.Node); p != nil {
			children[p] = append(children[p], t.Node)
		} else {
			homeless = append(homeless, t.Node)
		}
	}
	var open func(n *TreeNode, pad string, depth int)
	open = func(n *TreeNode, pad string, depth int) {
		fmt.Fprintf(w, "%s%s - %s%s\n", pad, n.Name, c.described(n), c.nodeMarks(n, false))
		if depth > 50 {
			return
		}
		for _, k := range children[n] {
			open(k, pad+"  ", depth+1)
		}
	}
	var closed func(v *ListValue, pad string)
	closed = func(v *ListValue, pad string) {
		n := c.nodes[v.Name]
		if n == nil {
			return
		}
		fmt.Fprintf(w, "%s%s: %s%s\n", pad, v.Name, v.Def, c.nodeMarks(n, false))
		for _, k := range children[n] {
			open(k, pad+"  ", 0)
		}
		for _, k := range v.Children {
			closed(k, pad+"  ")
		}
	}
	if len(c.L.Tree.Top) == 0 && len(homeless) == 0 {
		fmt.Fprintf(w, "The store's tree has no values yet: %s holds none. A topic's home is a value of the tree; the user adds the first ones to that file.\n", c.L.Tree.Path)
	}
	for _, v := range c.L.Tree.Top {
		closed(v, "")
	}
	for _, n := range homeless {
		fmt.Fprintf(w, "%s - %s%s\n", n.Name, c.described(n), c.nodeMarks(n, true))
	}
	st.pagesNote(std.out)
}

// matched says how an item is matched by a node, as find --topic matches: ""
// when its main topic is the node; "[<its topic>]" when it is filed below the
// node; "[also: <its topic>]" or "[detail: <its topic>]" when it reaches the
// node that way.
func matched(it *Item, node *TreeNode) (mark string, ok bool) {
	p := it.Place
	if p == nil {
		return "", false
	}
	topic := shownTopic(it)
	if topic == "" {
		topic = "(no topic)"
	}
	if p.topic != nil {
		switch t := canon(p.topic); {
		case t == node:
			return "", true
		case under(t, node):
			return "[" + t.Name + "]", true
		}
	}
	for _, n := range it.Reach {
		if under(n, node) {
			return "[also: " + topic + "]", true
		}
	}
	for _, n := range p.detailAt {
		if under(n, node) {
			return "[detail: " + topic + "]", true
		}
	}
	return "", false
}

// dated is a record's day, as a list shows it.
func dated(r *RecordFile) string {
	if r.Date == "" {
		return "(no date)"
	}
	return r.Date
}

func cmdLog(args []string) {
	all := false
	var pos []string
	for _, a := range args {
		switch {
		case a == "--all":
			all = true
		case strings.HasPrefix(a, "-"):
			dieKind(kindUsage, "unknown option %s for topictree log; it takes --all.", a)
		default:
			pos = append(pos, a)
		}
	}
	if len(pos) != 1 {
		die("usage: topictree log <topic> [--all]")
	}
	sto := openReadNamed(pos[0])
	c := sto.Cat
	node := nodeOrDie(c, pos[0], std.out)
	var lines []string
	for _, it := range c.Items {
		r := it.Rec
		k := it.Kind
		if k != "note" && k != "fix" && k != "change" {
			continue
		}
		mark, ok := matched(it, node)
		if !ok {
			continue
		}
		s := "- " + r.ID + "  " + dated(r) + "  " + k
		text := r.Body
		switch k {
		case "fix":
			s += " of " + r.one["ref"]
			text = r.summaryLine()
		case "change":
			s += " " + r.one["page"]
			if r.one["op"] == "removed" {
				s += " (removed)"
			}
		}
		if mark != "" {
			s += "  " + mark
		}
		if r.Test {
			s += "  [test]"
		}
		if r.Session != "" {
			s += "  [session " + r.Session + "]"
		}
		if r.Job != "" {
			s += "  [job " + r.Job + "]"
		}
		if f := c.fixedBy[r.ID]; len(f) > 0 {
			s += "  (corrected by " + strings.Join(f, ", ") + ")"
		}
		lines = append(lines, s+"\n"+indent(shownText(text), "  "))
	}
	// The entries of task pages stand where progress records stood, by
	// their date.
	type dl struct {
		date, line string
	}
	var all3 []dl
	for i, it := range c.Items {
		_ = i
		switch {
		case it.Rec != nil && contains([]string{"note", "fix", "change"}, it.Kind):
			if _, ok := matched(it, node); !ok {
				continue
			}
			all3 = append(all3, dl{dated(it.Rec), ""})
		case it.Part == "page" && it.Todo:
			if _, ok := matched(it, node); !ok {
				continue
			}
			for _, x := range it.Page.items {
				if x.Part != "entry" {
					continue
				}
				lead := it.ID
				for _, fv := range it.Fields {
					if fv != nil && fv.Field.Type == "serial" && fv.State == "value" {
						lead = fv.One
					}
				}
				s := "- " + x.ID + "  " + x.Date + "  entry of task " + lead + " " + shownText(it.Head)
				if closingEntry(sto.Settings, it.Page) == x {
					s += "  (its closing entry)"
				}
				all3 = append(all3, dl{x.Date, s + "\n" + indent(shownText(x.Head), "  ")})
			}
		}
	}
	// the records' lines as built above, in their order, then all by date
	ri := 0
	for i := range all3 {
		if all3[i].line == "" && ri < len(lines) {
			all3[i].line = lines[ri]
			ri++
		}
	}
	sort.SliceStable(all3, func(i, j int) bool { return all3[i].date < all3[j].date })
	lines = lines[:0]
	for _, x := range all3 {
		if x.line != "" {
			lines = append(lines, x.line)
		}
	}
	if n := 30; !all && len(lines) > n {
		lines = append([]string{fmt.Sprintf("(%d older entries not shown; topictree log %s --all shows them)", len(lines)-n, node.Name)}, lines[len(lines)-n:]...)
	}
	if len(lines) == 0 {
		say("No notes, progress, fixes or page check-ins for %s.", node.Name)
	} else {
		fmt.Fprintln(std.out, strings.Join(lines, "\n"))
	}
	st.pagesNote(std.out)
}

// shownText is a record's text as a list prints it: no control character but
// the line break.
func shownText(t string) string {
	lines := strings.Split(t, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(plainLine(l), " \t")
	}
	return strings.Join(lines, "\n")
}

// today is the store's local date.
func (sto *Store) today() string {
	now, _ := clock()
	return now.In(sto.Settings.Loc).Format("2006-01-02")
}

// todoMarks is what follows a todo's id and day in a list: its test mark, its
// state when asked for, its owners when asked for, its recheck with (due)
// from that day on, and what it is blocked by, with (closed) when that is a
// todo that is closed.
func (sto *Store) todoMarks(it *Item, withState, withOwner bool) string {
	c := sto.Cat
	var b strings.Builder
	if it.Test {
		b.WriteString("  [test]")
	}
	if withState && it.State != firstOpen(sto.Settings) {
		b.WriteString("  [" + it.State + "]")
	}
	if withOwner && len(it.Owner) > 0 {
		b.WriteString("  owner: " + joinList(it.Owner))
	}
	if it.Recheck != "" {
		b.WriteString("  recheck " + it.Recheck)
		if realDate(it.Recheck) && it.Recheck <= sto.today() {
			b.WriteString(" (due)")
		}
	}
	if it.BlockedBy != "" {
		b.WriteString("  blocked by " + it.BlockedBy)
		if to := c.byID[it.BlockedBy]; to != nil && to.Todo && isClosed(to.Category) {
			b.WriteString(" (closed)")
		}
	}
	return b.String()
}

// reviewField is the name of the date field that holds a page's review date:
// a store that declares it as a date field has its pages listed in
// now <topic> once the date has come.
const reviewField = "next_review"

// reviewDate is a page's review date as written, or "".
func reviewDate(it *Item) string {
	for _, fv := range it.Fields {
		if fv.Field != nil && fv.Field.Name == reviewField && fv.Field.Type == "date" && fv.State == "value" {
			return fv.One
		}
	}
	return ""
}

// reviewDue is a due review date's mark, with how long ago it came.
func reviewDue(d, today string) string {
	a, err1 := time.Parse("2006-01-02", d)
	b, err2 := time.Parse("2006-01-02", today)
	days := 0
	if err1 == nil && err2 == nil {
		days = int(b.Sub(a).Hours() / 24)
	}
	switch days {
	case 0:
		return reviewField + " " + d + " (due today)"
	case 1:
		return reviewField + " " + d + " (due 1 day ago)"
	}
	return fmt.Sprintf("%s %s (due %d days ago)", reviewField, d, days)
}

// isOpen says whether a todo is still to be done: its state is open, or is
// not one of the store's, which closes nothing.
func isOpen(it *Item) bool { return it.Todo && !isClosed(it.Category) }

// todoLead is the start of a todo's line in a list: its id and day, and for a
// page the word page and its path, marked when the page is closed.
func todoLead(it *Item) string {
	id := it.ID
	if id == "" {
		id = "(no id)"
	}
	date := it.Date
	if date == "" {
		date = "(no date)"
	}
	l := "- " + id + "  " + date
	for _, fv := range it.Fields {
		// format 3: a task's number leads its line
		if it.Part == "page" && fv != nil && fv.Field.Type == "serial" && fv.State == "value" {
			l = "- " + fv.One + "  " + id + "  " + date
		}
	}
	if it.Part == "page" {
		l += "  page " + it.Path
		if it.Todo && isClosed(it.Category) {
			l += " (closed)"
		}
	}
	return l
}

// todoText is the line under a todo's: a record's summary, a page's title.
func todoText(it *Item) string {
	if it.Part == "page" {
		return shownText(it.Head)
	}
	return shownText(it.Rec.summaryLine())
}

// openBoxes lists a page's open checkboxes, in document order.
func openBoxes(it *Item) []*Item {
	var out []*Item
	if it.Page == nil {
		return nil
	}
	for _, x := range it.Page.items {
		if x.Part == "checkbox" && x.Category == "open" {
			out = append(out, x)
		}
	}
	return out
}

// boxLines writes a page's open checkboxes under it, each nested under the
// open checkboxes it sits in.
func boxLines(w io.Writer, boxes []*Item, pad string) {
	open := map[*Item]bool{}
	for _, x := range boxes {
		open[x] = true
	}
	for _, x := range boxes {
		depth := 0
		for p, i := x.parentBox, 0; p != nil && i < 100; p, i = p.parentBox, i+1 {
			if open[p] {
				depth++
			}
		}
		l := pad + strings.Repeat("  ", depth) + "- [ ] " + shownText(x.Head)
		if x.ID != "" {
			l += "  (" + x.ID + ")"
		}
		fmt.Fprintln(w, l)
	}
}

// todoTopic is the topic a todo's line carries.
func todoTopic(it *Item) string {
	if t := shownTopic(it); t != "" {
		return t
	}
	return "(no topic)"
}

// childrenByParent groups items with a parent, in the order they were given.
func childrenByParent(items []*Item) map[string][]*Item {
	children := map[string][]*Item{}
	for _, it := range items {
		if it.ParentID != "" {
			children[it.ParentID] = append(children[it.ParentID], it)
		}
	}
	return children
}

// openTodos prints every open todo, by state: the first open state by main
// topic; waiting by owner, with what is ready to resume first and what is
// blocked by an open item last; monitoring with what is due first; deferred
// as a count; then the store's other open states.
func (sto *Store) openTodos(w io.Writer) {
	s, c := sto.Settings, sto.Cat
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
	depth := map[*Item]int{} // format 3: a task listed under its parent
	line := func(it *Item, topic bool, withOwner bool) {
		pad := strings.Repeat("  ", depth[it])
		l := pad + todoLead(it)
		if topic {
			l += "  " + todoTopic(it)
		}
		fmt.Fprintln(w, l+sto.todoMarks(it, false, withOwner))
		fmt.Fprintln(w, indent(todoText(it), pad+"  "))
	}
	// nested orders a group's items with each task under its parent where the
	// parent is in the same group.
	nested := func(items []*Item) []*Item {
		children := childrenByParent(items)
		in := map[string]bool{}
		for _, it := range items {
			if it.Part == "page" && it.ID != "" {
				in[it.ID] = true
			}
		}
		var out []*Item
		seen := map[*Item]bool{}
		var put func(it *Item, d int)
		put = func(it *Item, d int) {
			if seen[it] || d > 50 {
				return
			}
			seen[it], depth[it] = true, d
			out = append(out, it)
			for _, k := range children[it.ID] {
				if k.Part == "page" && k != it {
					put(k, d+1)
				}
			}
		}
		for _, it := range items {
			if p := it.ParentID; it.Part != "page" || p == "" || p == it.ID || !in[p] {
				put(it, 0)
			}
		}
		for _, it := range items {
			put(it, 0) // a task whose parents loop is listed all the same
		}
		return out
	}
	// The Todo group also holds every open checkbox, under its page, whatever
	// the page's kind: a page that is not a todo of the group itself is shown
	// with them, marked with its state or as closed.
	type row struct {
		it    *Item
		own   bool // the item is a todo of the group itself
		boxes []*Item
	}
	var rows []row
	for _, it := range c.Items {
		own := isOpen(it) && it.State == first
		var boxes []*Item
		if it.Part == "page" {
			boxes = openBoxes(it)
		}
		if own || len(boxes) > 0 {
			rows = append(rows, row{it, own, boxes})
		}
	}
	group := func(title string, items []*Item) {
		if len(items) == 0 {
			return
		}
		fmt.Fprintf(w, "== %s (%d)\n", title, len(items))
		for _, it := range nested(items) {
			line(it, true, false)
		}
	}
	printed := 0
	for _, state := range order {
		items := byState[state]
		count := len(items)
		if state == first {
			count = 0
			for _, r := range rows {
				if r.own {
					count++
				}
				count += len(r.boxes)
			}
		}
		if count == 0 {
			continue
		}
		if printed > 0 {
			fmt.Fprintln(w)
		}
		printed++
		switch {
		case state == "deferred" && state != first:
			// Folded to a count, but a task whose recheck has come is
			// listed above it, the earliest first.
			today := sto.today()
			var due []*Item
			for _, it := range items {
				if realDate(it.Recheck) && it.Recheck <= today {
					due = append(due, it)
				}
			}
			if len(due) == 0 {
				fmt.Fprintf(w, "deferred (%d): topictree find --state deferred lists them.\n", len(items))
				continue
			}
			sort.SliceStable(due, func(i, j int) bool { return due[i].Recheck < due[j].Recheck })
			fmt.Fprintf(w, "deferred (%d)\n== recheck due (%d)\n", len(items), len(due))
			for _, it := range nested(due) {
				line(it, true, true)
			}
			if rest := len(items) - len(due); rest > 0 {
				fmt.Fprintf(w, "== not due (%d): topictree find --state deferred lists them.\n", rest)
			}
			continue
		}
		fmt.Fprintf(w, "%s (%d)\n", state, count)
		switch {
		case state == first:
			byTopic := map[string][]row{}
			counts := map[string]int{}
			var topics []string
			for _, r := range rows {
				t := todoTopic(r.it)
				if _, ok := byTopic[t]; !ok {
					topics = append(topics, t)
				}
				byTopic[t] = append(byTopic[t], r)
				counts[t] += len(r.boxes)
				if r.own {
					counts[t]++
				}
			}
			for _, t := range topics {
				fmt.Fprintf(w, "== %s (%d)\n", t, counts[t])
				// Format 3: a task listed here under its parent, when the parent is
				// listed here too.
				listed := map[string]bool{}
				for _, r := range byTopic[t] {
					if r.own && r.it.Part == "page" && r.it.ID != "" {
						listed[r.it.ID] = true
					}
				}
				children := map[string][]row{}
				var tops []row
				for _, r := range byTopic[t] {
					if p := r.it.ParentID; r.own && r.it.Part == "page" && p != "" && p != r.it.ID && listed[p] {
						children[p] = append(children[p], r)
						continue
					}
					tops = append(tops, r)
				}
				done := map[*Item]bool{}
				var put func(r row, pad string)
				put = func(r row, pad string) {
					if done[r.it] {
						return
					}
					done[r.it] = true
					if r.own {
						fmt.Fprintln(w, pad+todoLead(r.it)+sto.todoMarks(r.it, false, false))
					} else {
						fmt.Fprintln(w, pad+todoLead(r.it)+sto.todoMarks(r.it, r.it.Todo && !isClosed(r.it.Category), false))
					}
					fmt.Fprintln(w, indent(todoText(r.it), pad+"  "))
					boxLines(w, r.boxes, pad+"  ")
					for _, ch := range children[r.it.ID] {
						put(ch, pad+"  ")
					}
				}
				for _, r := range tops {
					put(r, "")
				}
				for _, r := range byTopic[t] {
					put(r, "") // a task whose parents loop is listed all the same
				}
			}
		case state == "waiting":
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
			group("ready to resume", ready)
			for _, o := range owners {
				group(o, byOwner[o])
			}
			group("(no owner)", nobody)
			group("blocked by an open item", blocked)
		case state == "monitoring":
			today := sto.today()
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
			for _, it := range nested(sorted) {
				line(it, true, true)
			}
		default:
			for _, it := range nested(items) {
				line(it, true, true)
			}
		}
	}
	if printed == 0 {
		fmt.Fprintln(w, "No open tasks.")
	}
}

func budget() int {
	if n, err := strconv.Atoi(os.Getenv("TT_BUDGET")); err == nil && n > 0 {
		return n
	}
	return 25000
}

func pageTemplate(topic, folder string) string {
	return fmt.Sprintf("\nNo page for %s yet. A page holds only how things are now, in this shape:\n  # <Title>\n  %s%s%s\n  ## What it is\n  ## Current setup\n  ## Rules and limits\n  ## Pitfalls\nWrite it at %s, then run %s %s%s.md --why '<one line>'.\n",
		topic, pointerHead, topic, pointerTail, filepath.Join(st.copy, filepath.FromSlash(folder+topic+".md")), "topictree checkin", folder, topic)
}

func section(page, heading string) string {
	var out []string
	in := false
	for _, l := range strings.Split(page, "\n") {
		if l == "## "+heading {
			in = true
		} else if strings.HasPrefix(l, "## ") {
			in = false
		}
		if in {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// pageState gives the time of a topic page's latest check-in, and whether
// that check-in removed the page.
func (c *Catalog) pageState(node *TreeNode) (at string, gone bool) {
	for _, r := range c.Records {
		if r.Kind != "change" || c.unapplied[r.ID] {
			continue
		}
		if p := c.own[r.ID]; p != nil && p.topic != nil && canon(p.topic) == node {
			at, gone = r.order, r.one["op"] == "removed"
		}
	}
	return at, gone
}

func cmdNow(args []string) {
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			dieKind(kindUsage, "unknown option %s for topictree now; it takes a topic, or nothing for every open task.", a)
		}
	}
	if len(args) > 1 {
		die("usage: topictree now [<topic>]")
	}
	name := ""
	if len(args) == 1 {
		name = args[0]
	}
	sto := openReadNamed(name)
	if len(args) == 0 {
		sto.openTodos(std.out)
		st.pagesNote(std.out)
		return
	}
	s, c := sto.Settings, sto.Cat
	var b strings.Builder
	node := nodeOrDie(c, args[0], &b)
	b.WriteString("== " + node.Name + ": " + c.described(node) + c.nodeMarks(node, true) + "\n")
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
		it   *Item
		mark string
	}
	var decs, todos, reviews []shown
	var pages []*Item
	pageMarks := map[*Item]string{}
	today := sto.today()
	newerDec, newerNotes := 0, 0
	for _, it := range c.Items {
		mark, ok := matched(it, node)
		if !ok {
			if it.Kind == "decision" && it.Place != nil && it.Place.topic != nil && above[canon(it.Place.topic)] && c.inForce(it.Rec) {
				decs = append(decs, shown{it, "[from " + canon(it.Place.topic).Name + "]"})
			}
			continue
		}
		if it.Part == "page" {
			// A page-kind todo, and a page's open checkboxes, under the page.
			if isOpen(it) || len(openBoxes(it)) > 0 {
				pages = append(pages, it)
				pageMarks[it] = mark
			}
			if d := reviewDate(it); realDate(d) && d <= today {
				reviews = append(reviews, shown{it, mark})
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
				fmt.Fprintf(&b, "!! %s is replaced by both %s; ask the user which one holds.\n", it.Rec.ID, strings.Join(c.replacedBy[it.Rec.ID], " and "))
			}
			if c.inForce(it.Rec) {
				decs = append(decs, shown{it, mark})
			}
		case isOpen(it):
			todos = append(todos, shown{it, mark})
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
	fmt.Fprintf(&b, "\nDecisions in force (%d):\n", len(decs))
	for _, d := range decs {
		r := d.it.Rec
		l := "- " + r.ID + "  " + dated(r)
		if d.mark != "" {
			l += "  " + d.mark
		}
		if pt != "" && r.order > pt {
			l += "  [newer than the page]"
		}
		if r.Test {
			l += "  [test]"
		}
		if a := c.amended(r); a != nil {
			l += "  (amends " + a.ID + ")"
		}
		stmt, _ := sectionsOf(r.Body)
		b.WriteString(l + "\n" + indent(shownText(stmt), "  ") + "\n")
		if am := amendments[r]; len(am) > 0 {
			b.WriteString("  amended by " + strings.Join(am, ", ") + "\n")
		}
	}
	open := len(todos)
	for _, p := range pages {
		if isOpen(p) {
			open++
		}
		open += len(openBoxes(p))
	}
	fmt.Fprintf(&b, "\nOpen tasks (%d):\n", open)
	listed := map[string]bool{}
	recordChildren := map[string][]shown{}
	for _, t := range todos {
		r := t.it.Rec
		listed[r.ID] = true
		parent := r.one["parent"]
		recordChildren[parent] = append(recordChildren[parent], t)
	}
	done := map[string]bool{}
	var tree func(t shown, pad string, depth int)
	tree = func(t shown, pad string, depth int) {
		r := t.it.Rec
		done[r.ID] = true
		l := pad + "- " + r.ID + "  " + dated(r)
		if t.mark != "" {
			l += "  " + t.mark
		}
		b.WriteString(l + sto.todoMarks(t.it, true, true) + "\n" + indent(shownText(r.summaryLine()), pad+"  ") + "\n")
		if depth > 50 {
			return
		}
		for _, k := range recordChildren[r.ID] {
			if !done[k.it.Rec.ID] {
				tree(k, pad+"  ", depth+1)
			}
		}
	}
	for _, t := range todos {
		if par := t.it.Rec.one["parent"]; done[t.it.Rec.ID] || (par != "" && listed[par]) {
			continue
		}
		tree(t, "", 0)
	}
	for _, t := range todos { // a todo whose parent chain loops is listed all the same
		if !done[t.it.Rec.ID] {
			tree(t, "", 0)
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
	var pageTree func(p *Item, pad string, depth int)
	pageTree = func(p *Item, pad string, depth int) {
		if pageDone[p] {
			return
		}
		pageDone[p] = true
		l := pad + todoLead(p)
		if mark := pageMarks[p]; mark != "" {
			l += "  " + mark
		}
		if p.Todo {
			l += sto.todoMarks(p, !isClosed(p.Category), true)
		}
		b.WriteString(l + "\n" + indent(todoText(p), pad+"  ") + "\n")
		boxLines(&b, openBoxes(p), pad+"  ")
		if depth > 50 {
			return
		}
		for _, k := range pageChildren[p.ID] {
			if k.ID != p.ID {
				pageTree(k, pad+"  ", depth+1)
			}
		}
	}
	for _, p := range pages {
		if p.ParentID == p.ID || !shownPage[p.ParentID] {
			pageTree(p, "", 0)
		}
	}
	for _, p := range pages {
		if pageDone[p] {
			continue // listed under its parent
		}
		pageTree(p, "", 0) // a task whose parents loop is listed all the same
	}
	if len(reviews) > 0 {
		// The pages whose review date has come, the earliest first.
		sort.SliceStable(reviews, func(i, j int) bool { return reviewDate(reviews[i].it) < reviewDate(reviews[j].it) })
		fmt.Fprintf(&b, "\nPages to review (%d):\n", len(reviews))
		for _, p := range reviews {
			l := todoLead(p.it)
			if p.mark != "" {
				l += "  " + p.mark
			}
			b.WriteString(l + "  " + reviewDue(reviewDate(p.it), today) + "\n" + indent(todoText(p.it), "  ") + "\n")
		}
	}
	text := b.String()
	abs := filepath.Join(st.copy, filepath.FromSlash(pg))
	if pg == "" {
		fmt.Fprint(std.out, text)
		st.pagesNote(std.out)
		return
	}
	if err := plainFile(pg); err != nil {
		fmt.Fprint(std.out, text)
		say("\nnote: %v, so the page is not shown; tell the user.", err)
		st.pagesNote(std.out)
		return
	}
	if !exists(pg) {
		fmt.Fprint(std.out, text)
		// A value of the tree may have a page; only a topic is asked for one.
		if !node.Closed && pg != "" {
			fmt.Fprint(std.out, pageTemplate(node.Name, s.Pages))
		}
		st.pagesNote(std.out)
		return
	}
	raw, _ := os.ReadFile(pg)
	page, marked := c.markPage(strings.TrimRight(normalizeText(raw), " \t\n") + "\n")
	page, old := markOld(page, sto.today())
	var head string
	if pt == "" {
		head = fmt.Sprintf("\nPage %s (not checked in yet). The decisions above override it.\n", abs)
	} else {
		head = fmt.Sprintf("\nPage %s, checked in %s; since then %d decision(s) and %d note(s). The decisions above override it.\n", abs, day(pt), newerDec, newerNotes)
		if out, _ := git("-C", st.copy, "status", "--porcelain", "--", pg); strings.TrimSpace(out) != "" {
			head = fmt.Sprintf("\nPage %s, checked in %s, shown with an edit that is not checked in; since then %d decision(s) and %d note(s). The decisions above override it.\n", abs, day(pt), newerDec, newerNotes)
		}
	}
	fits := len(text)+len(head)+len(page) <= budget()
	out := page
	if !fits {
		// Over the budget: the headings, then Rules and limits and Pitfalls.
		var short []string
		for _, l := range strings.Split(page, "\n") {
			if strings.HasPrefix(l, "#") {
				short = append(short, l)
			}
		}
		short = append(short, "")
		for _, h := range []string{"Rules and limits", "Pitfalls"} {
			if sec := section(page, h); sec != "" {
				short = append(short, sec)
			}
		}
		out = strings.Join(short, "\n") + "\n"
	}
	if marked > 0 {
		head += fmt.Sprintf("!! %d line(s) of the page cite a decision that was replaced or is no longer in force, or an id that is not a record", marked)
		if n := strings.Count(out, "  [!! "); n == marked {
			head += "; each is marked [!! ...] below.\n"
		} else {
			head += fmt.Sprintf("; %d of them are in the parts shown below, marked [!! ...]; read the others in the page.\n", n)
		}
	}
	if old > 0 {
		head += fmt.Sprintf("!! %d line(s) of the page carry an \"as of\" date more than %d days old", old, oldAsOfDays)
		if n := strings.Count(out, "  [old: as of "); n == old {
			head += "; each is marked [old ...] below."
		} else {
			head += fmt.Sprintf("; %d of them are in the parts shown below, marked [old ...]; read the others in the page.", n)
		}
		head += " Check those values where they are read before relying on them, then update the page and check it in.\n"
	}
	head += "\n"
	fmt.Fprint(std.out, text+head)
	if !fits {
		say("(The whole page would make this output too long: headings, Rules and limits and Pitfalls follow; read the rest at %s.)", abs)
	}
	fmt.Fprint(std.out, out)
	st.pagesNote(std.out)
}

// ---- what a topic page cites

// citeProblem says what is wrong with a page citing id: neither a record nor
// a page (a task's id, say), a replaced decision, or a decision no longer in
// force; "" when nothing is.
func (c *Catalog) citeProblem(id string) string {
	r := c.ByID[id]
	switch {
	case r == nil && c.pageByID[id] != nil:
		return ""
	case r == nil:
		return "is neither a record nor a page in this store folder"
	case r.Kind != "decision":
		return ""
	case len(c.replacedBy[id]) > 0:
		return "was replaced by " + strings.Join(c.replacedBy[id], " and ")
	case !c.inForce(r):
		return "is no longer in force (it amends a decision that was replaced)"
	}
	return ""
}

// markPage marks the page lines that cite a replaced decision, a decision no
// longer in force, or an id that is not a record; it returns how many.
func (c *Catalog) markPage(page string) (string, int) {
	lines := strings.Split(page, "\n")
	n := 0
	for i, l := range lines {
		var probs []string
		for _, id := range citedIDs(l) {
			if why := c.citeProblem(id); why != "" {
				probs = append(probs, id+" "+why)
			}
		}
		if len(probs) > 0 {
			lines[i] = l + "  [!! " + strings.Join(probs, "; ") + "]"
			n++
		}
	}
	return strings.Join(lines, "\n"), n
}

// oldAsOfDays is how old an "as of <date>" stamp on a topic page may be before
// now marks its line: a season, so that a page read often is not marked
// for values checked lately, and a value nobody checked since stands out.
const oldAsOfDays = 90

// reAsOf finds the skill's stamp for a value that cannot be read live,
// "as of <yyyy>-<mm>-<dd>", in any letter case.
var reAsOf = regexp.MustCompile(`(?i)\bas of (\d{4}-\d{2}-\d{2})\b`)

// markOld marks each line of a topic page whose oldest "as of" date lies more
// than oldAsOfDays before today, and counts them. A date that is no real day
// is left alone. Only now's output carries the mark; the page is not changed.
func markOld(page, today string) (string, int) {
	t, err := time.Parse("2006-01-02", today)
	if err != nil {
		return page, 0
	}
	lines := strings.Split(page, "\n")
	n := 0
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
			lines[i] = l + fmt.Sprintf("  [old: as of %s, %d days]", oldest, days)
			n++
		}
	}
	return strings.Join(lines, "\n"), n
}

// linesCiting maps each id a text cites to the lines that cite it, sorted.
func linesCiting(text string) map[string][]string {
	m := map[string][]string{}
	for _, l := range strings.Split(text, "\n") {
		for _, id := range citedIDs(l) {
			m[id] = append(m[id], strings.TrimSpace(l))
		}
	}
	for _, v := range m {
		sort.Strings(v)
	}
	return m
}

// replacedCitations are the lines of a page of any kind that cite a replaced
// decision or one no longer in force; an id that is neither a record
// nor a page is warned about on topic pages only (pageWarnings).
func (c *Catalog) replacedCitations(pg, cur string) []string {
	var out []string
	for n, l := range strings.Split(cur, "\n") {
		for _, id := range citedIDs(l) {
			if r := c.ByID[id]; r == nil || r.Kind != "decision" {
				continue
			}
			if why := c.citeProblem(id); why != "" {
				out = append(out, fmt.Sprintf("%s line %d cites %s, which %s; update the entry", pg, n+1, id, why))
			}
		}
	}
	return out
}

// pageWarnings are the warnings a page check-in prints: lines citing a replaced
// decision, a decision no longer in force or an unknown id; CJK quote marks in
// a line that cites no decision; and an entry citing a decision in force that
// was changed or removed since the last check-in (adding lines is not a
// change). cur is "" when the page is removed.
func (c *Catalog) pageWarnings(pg, cur, old string) []string {
	var out []string
	for n, l := range strings.Split(cur, "\n") {
		for _, id := range citedIDs(l) {
			if why := c.citeProblem(id); why != "" {
				out = append(out, fmt.Sprintf("%s line %d cites %s, which %s; update the entry", pg, n+1, id, why))
			}
		}
	}
	out = append(out, quoteWarnings(pg, cur)...)
	if old == "" {
		return out
	}
	was, is := linesCiting(old), linesCiting(cur)
	var ids []string
	for id := range was {
		if r := c.ByID[id]; r != nil && c.inForce(r) {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	if cur == "" {
		if len(ids) > 0 {
			out = append(out, fmt.Sprintf("the removed %s cited decisions in force (%s); they stay in force without it", pg, strings.Join(ids, ", ")))
		}
		return out
	}
	for _, id := range ids {
		for _, l := range was[id] {
			if !contains(is[id], l) {
				out = append(out, fmt.Sprintf("an entry of %s that cites %s, a decision in force, was changed or removed. A page edit does not change the user's decision: if the rule changed, record the user's new decision with topictree add decision --replaces %s; otherwise put the entry back as it was", pg, id, id))
				break
			}
		}
	}
	return out
}
