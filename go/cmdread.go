package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// topics, log and now: what a store holds, by its tree and by its todos'
// states.

// nodeOrDie finds the node a command is asked about. A name the node had
// before is said so, on the command's first line.
func nodeOrDie(c *Catalog, name string, w io.Writer) *TreeNode {
	n, a := nodeNamed(c, name)
	if a.Kind != "" {
		fmt.Fprint(w, aliasLine(n.Closed, a))
	}
	return n
}

// nodeNamed finds the node a command is asked about, and how an earlier name
// of it led there; refused when the store's tree has no such name.
func nodeNamed(c *Catalog, name string) (*TreeNode, nowAlias) {
	n := c.resolve(name)
	if n == nil {
		die("'%s' is not in the store's tree; topictree topic list prints the tree.%s%s", name, likelyAfter(c, name, nil), unknownName3())
	}
	if n.Name == name {
		return n, nowAlias{}
	}
	kind := "renamed"
	if c.aliasHow[name] == "merged into" {
		kind = "merged"
	}
	return n, nowAlias{Kind: kind, From: name, To: n.Name}
}

// aliasLine says which earlier name led to a node.
func aliasLine(closed bool, a nowAlias) string {
	what, how := "Topic", "renamed to"
	if closed {
		what = "Value"
	}
	if a.Kind == "merged" {
		how = "merged into"
	}
	return fmt.Sprintf("%s %s was %s %s; showing %s.\n", what, escapeDisplayWithTabs(a.From), how, escapeDisplayWithTabs(a.To), escapeDisplayWithTabs(a.To))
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

// nodeOf copies what a node's heading shows of it.
func (c *Catalog) nodeOf(n *TreeNode) nowNode {
	v := nowNode{Name: n.Name, Description: c.described(n), Closed: n.Closed}
	if n.Closed {
		if n.Depth >= 1 && n.Depth <= len(c.S.Levels) {
			v.Level = c.S.Levels[n.Depth-1]
		}
		if lv := c.L.Tree.Lookup(n.Name); lv != nil {
			v.Was = append([]string(nil), lv.Was...)
		}
		v.Retired = n.Retired
		return v
	}
	t := n.state
	if p := parentOf(n); p != nil {
		v.Under = p.Name
	} else {
		v.NoHome = true
		if t != nil {
			v.UnderRaw = t.UnderRaw
		}
	}
	if t != nil {
		v.Also, v.Names = append([]string(nil), t.Also...), append([]string(nil), t.Names...)
		v.Related = once(t.Related)
	}
	v.Was = c.earlierNames(n)
	return v
}

// nodeMarks formats a node's marks. withHome shows the level of a closed
// value or the home of an open topic.
func nodeMarks(v nowNode, withHome bool) string {
	var b strings.Builder
	if v.Closed {
		if withHome && v.Level != "" {
			b.WriteString("  [" + v.Level + "]")
		}
	} else {
		if withHome {
			switch {
			case !v.NoHome:
				b.WriteString("  [under " + v.Under + "]")
			case v.UnderRaw != "":
				b.WriteString("  [no home: '" + v.UnderRaw + "' is not in the tree]")
			default:
				b.WriteString("  [no home]")
			}
		}
		if len(v.Also) > 0 {
			b.WriteString("  [also: " + joinList(v.Also) + "]")
		}
		if len(v.Names) > 0 {
			b.WriteString("  [names: " + joinList(v.Names) + "]")
		}
		if len(v.Related) > 0 {
			b.WriteString("  [related: " + joinList(v.Related) + "]")
		}
	}
	if len(v.Was) > 0 {
		b.WriteString("  [was: " + joinList(v.Was) + "]")
	}
	if v.Closed && v.Retired {
		b.WriteString("  [retired]")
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
	l := layoutOf(w)
	children := map[*TreeNode][]*TreeNode{}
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
	// Keep the tree's list order, with open topics first under a value and
	// homeless topics last at the root.
	var roots []*TreeNode
	for _, v := range c.L.Tree.Values {
		n := c.nodes[v.Name]
		if n == nil {
			continue
		}
		if p := n.Parent; p != nil {
			children[p] = append(children[p], n)
		} else {
			roots = append(roots, n)
		}
	}
	roots = append(roots, homeless...)
	if len(roots) == 0 {
		fmt.Fprintf(w, "The store's tree has no values yet: %s holds none. A topic's home is a value of the tree; the user adds the first ones to that file.\n", escapeDisplayWithTabs(c.L.Tree.Path))
	}

	var printSiblings func(nodes []*TreeNode, pad string, openDepth int)
	printSiblings = func(nodes []*TreeNode, pad string, openDepth int) {
		rows := make([][]string, len(nodes))
		for i, n := range nodes {
			v := c.nodeOf(n)
			marks := nodeMarks(v, n.Closed || pad == "")
			text := v.Description + marks
			if v.Description == "" {
				text = strings.TrimPrefix(text, "  ")
			}
			rows[i] = []string{escapeDisplayWithTabs(n.Name), escapeDisplayWithTabs(text)}
		}
		for i, line := range columns(rows) {
			fmt.Fprintln(w, l.mainLine(pad+line))
			n := nodes[i]
			switch {
			case n.Closed:
				printSiblings(children[n], pad+"  ", 0)
			case pad != "" && openDepth <= 50:
				printSiblings(children[n], pad+"  ", openDepth+1)
			}
		}
	}
	printSiblings(roots, "", 0)
	if note := c.indexed().topicTree().pairsNote(); note != "" {
		fmt.Fprintln(w, note)
	}
	st.pagesNote(std.out)
}

// matched says how an item is matched by a node, as find --topic matches: ""
// when its main topic is the node; "[<its topic>]" when it is filed below the
// node; "[also: <its topic>]" or "[detail: <its topic>]" when it reaches the
// node that way.
func matched(it *Item, node *TreeNode) (mark string, ok bool) {
	m, ok := matchOf(it, node)
	return m.mark(), ok
}

// matchOf says how an item is matched by a node, as find --topic matches.
func matchOf(it *Item, node *TreeNode) (nowMatch, bool) {
	p := it.Place
	if p == nil {
		return nowMatch{}, false
	}
	topic := shownTopic(it)
	if p.topic != nil {
		switch t := canon(p.topic); {
		case t == node:
			return nowMatch{Kind: "main", Topic: node.Name}, true
		case under(t, node):
			return nowMatch{Kind: "below", Topic: t.Name}, true
		}
	}
	for _, n := range it.Reach {
		if under(n, node) {
			return nowMatch{Kind: "also", Topic: topic}, true
		}
	}
	for _, n := range p.detailAt {
		if under(n, node) {
			return nowMatch{Kind: "detail", Topic: topic}, true
		}
	}
	return nowMatch{}, false
}

// mark is how a list marks a match: nothing for the item's main topic, the
// topic it is filed under, how it reaches the topic, or the ancestor a
// decision is filed on.
func (m nowMatch) mark() string {
	topic := m.Topic
	if topic == "" {
		topic = "(no topic)"
	}
	switch m.Kind {
	case "below":
		return "[" + topic + "]"
	case "also":
		return "[also: " + topic + "]"
	case "detail":
		return "[detail: " + topic + "]"
	case "inherited":
		return "[from " + topic + "]"
	}
	return ""
}

// dated is a record's day, as a list shows it.
func dated(r *RecordFile) string { return datedText(r.Date) }

// datedText is a day as a list shows it.
func datedText(d string) string {
	if d == "" {
		return "(no date)"
	}
	return d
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
	type logRow struct {
		main    []string // date, kind and title, which a row too wide for the terminal may cut
		lead    string   // the gap an empty title leaves before the marks and the id
		marks   string   // what sits between the title and the id
		id      string
		details []string
	}
	var rows []logRow
	for _, it := range c.Items {
		mark, ok := matched(it, node)
		if !ok {
			continue
		}
		switch {
		case it.Rec != nil && (it.Kind == "note" || it.Kind == "fix" || it.Kind == "change"):
			r := it.Rec
			var main, marks []string
			var details []string
			lead := ""
			if r.Body != "" {
				details = append(details, shownText(r.Body))
			}
			switch it.Kind {
			case "fix":
				details = append(details, "fixes "+r.one["ref"])
			case "change":
				main = append(main, r.one["page"])
				if r.one["page"] == "" {
					lead = "  "
				}
				if r.one["op"] == "removed" {
					marks = append(marks, "[removed]")
				}
			}
			if mark != "" {
				marks = append(marks, mark)
			}
			if r.Test {
				marks = append(marks, "[test]")
			}
			if r.Session != "" {
				marks = append(marks, "[session "+r.Session+"]")
			}
			if r.Job != "" {
				marks = append(marks, "[job "+r.Job+"]")
			}
			if fixes := c.fixedBy[r.ID]; len(fixes) > 0 {
				details = append(details, "corrected by "+strings.Join(fixes, ", "))
			}
			rows = append(rows, logRow{[]string{dated(r), it.Kind, strings.Join(main, "  ")}, lead, strings.Join(marks, "  "), r.ID, details})
		case it.Part == "page" && it.Todo:
			number := numberOf(sto.Settings, it.Page)
			title := strings.TrimSpace(number + " " + shownText(it.Head))
			closing := closingEntry(sto.Settings, it.Page)
			for _, x := range it.Page.items {
				if x.Part != "entry" {
					continue
				}
				var details []string
				var marks []string
				if closing == x {
					marks = append(marks, "[its closing entry]")
				}
				if mark != "" {
					marks = append(marks, mark)
				}
				if head := shownText(findEntryHead(x.Head, x.entryStart, x.Invalid)); head != "" {
					details = append(details, head)
				}
				if number == "" && it.ID != "" {
					details = append(details, "task "+it.ID)
				}
				rows = append(rows, logRow{[]string{datedText(x.Date), "entry", title}, "", strings.Join(marks, "  "), shownID(x), details})
			}
		}
	}
	// Task entries and records share the same date order.
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].main[0] < rows[j].main[0] })
	older := 0
	if n := 30; !all && len(rows) > n {
		older = len(rows) - n
		rows = rows[older:]
	}
	if len(rows) == 0 {
		say("No notes, fixes, page check-ins or task entries for %s.", escapeDisplayWithTabs(node.Name))
	}
	fields := make([][]string, len(rows))
	for i, row := range rows {
		for j, field := range row.main {
			row.main[j] = escapeDisplayWithTabs(field)
		}
		fields[i] = row.main
		rows[i].marks, rows[i].id = escapeDisplayWithTabs(row.marks), escapeDisplayWithTabs(row.id)
	}
	l := layoutOf(std.out)
	for i, p := range columnsParts(fields) {
		p.prefix += rows[i].lead
		lines, _ := l.fitRow(p, rows[i].marks, rows[i].id, "    ")
		for _, line := range lines {
			fmt.Fprintln(std.out, line)
		}
		for _, detail := range rows[i].details {
			for line := range strings.SplitSeq(detail, "\n") {
				fmt.Fprintln(std.out, escapeDisplayWithTabs(strings.TrimRight("    "+line, " ")))
			}
		}
	}
	if older > 0 {
		say("%d older not shown: topictree log %s --all", older, escapeDisplayWithTabs(node.Name))
	}
	st.pagesNote(std.out)
}

// shownText escapes the content of each line and preserves line breaks.
func shownText(t string) string {
	lines := strings.Split(t, "\n")
	for i, l := range lines {
		lines[i] = escapeDisplayWithTabs(strings.TrimRight(l, " \t"))
	}
	return strings.Join(lines, "\n")
}

// today is the store's local date.
func (sto *Store) today() string {
	now, _ := clock()
	return now.In(sto.Settings.Loc).Format("2006-01-02")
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

// reviewDueText is a due review date's mark, with how long ago it came.
func reviewDueText(d string, days int) string {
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
// as a count; then the store's other open states. The view is built by
// nowListOf and printed by renderNowListText.
func (sto *Store) openTodos(w io.Writer) {
	renderNowListText(w, sto.nowListOf(false))
}

func budget() int {
	if n, err := strconv.Atoi(os.Getenv("TT_BUDGET")); err == nil && n > 0 {
		return n
	}
	return 25000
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
	asJSON := false
	var names []string
	for _, a := range args {
		switch {
		case a == "--json":
			asJSON = true
		case strings.HasPrefix(a, "-"):
			dieKind(kindUsage, "unknown option %s for topictree now; it takes a topic, or nothing for every open task, and --json for one document.", a)
		default:
			names = append(names, a)
		}
	}
	if len(names) > 1 {
		die("usage: topictree now [<topic>] [--json]")
	}
	// A topic given, even an empty one (a name the tree does not have), is
	// asked about; only no topic at all lists every open task.
	topic := len(names) == 1
	name := ""
	if topic {
		name = names[0]
	}
	if asJSON {
		// Standard output holds the one document: what the store folder's
		// refresh says goes to standard error, from before the store is read.
		defer std.sayInto(std.err)()
	}
	sto := openReadNamed(name)
	if asJSON {
		var err error
		if !topic {
			err = renderNowListJSON(std.out, sto.nowListOf(true))
		} else {
			err = renderNowTopicJSON(std.out, sto.nowTopicOf(name, true))
		}
		if errors.Is(err, errNowNotDoc) {
			die("internal error: %v", err)
		}
		// A failed write to standard output is left as find --json leaves it.
		return
	}
	if !topic {
		sto.openTodos(std.out)
		st.pagesNote(std.out)
		return
	}
	renderNowTopicText(std.out, sto.nowTopicOf(name, false), budget(), say)
	st.pagesNote(std.out)
}

// ---- what a topic page cites

// citeProblem says what is wrong with a page citing id: neither a record nor
// a page (a task's id, say), a replaced decision, or a decision no longer in
// force; "" when nothing is.
func (c *Catalog) citeProblem(id string) string { return citeWhy(c.citeOf(id)) }

// citeOf says what is wrong with a page citing id, as facts.
func (c *Catalog) citeOf(id string) nowCite {
	r := c.ByID[id]
	switch {
	case r == nil && c.pageByID[id] != nil:
		return nowCite{ID: id}
	case r == nil:
		return nowCite{ID: id, Problem: "not_a_record"}
	case r.Kind != "decision":
		return nowCite{ID: id}
	case len(c.replacedBy[id]) > 0:
		return nowCite{ID: id, Problem: "replaced", ReplacedBy: append([]string(nil), c.replacedBy[id]...)}
	case !c.inForce(r):
		return nowCite{ID: id, Problem: "not_in_force"}
	}
	return nowCite{ID: id}
}

// citeWhy words what citeOf found; "" when nothing is wrong.
func citeWhy(f nowCite) string {
	switch f.Problem {
	case "not_a_record":
		return "is neither a record nor a page in this store folder"
	case "replaced":
		return "was replaced by " + strings.Join(f.ReplacedBy, " and ")
	case "not_in_force":
		return "is no longer in force (it amends a decision that was replaced)"
	}
	return ""
}

// oldAsOfDays is how old an "as of <date>" stamp on a topic page may be before
// now marks its line: a season, so that a page read often is not marked
// for values checked lately, and a value nobody checked since stands out.
const oldAsOfDays = 90

// reAsOf finds the skill's stamp for a value that cannot be read live,
// "as of <yyyy>-<mm>-<dd>", in any letter case.
var reAsOf = regexp.MustCompile(`(?i)\bas of (\d{4}-\d{2}-\d{2})\b`)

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
