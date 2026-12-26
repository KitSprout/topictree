package main

import (
	"fmt"
	"io"
	"slices"
	"strings"
)

type nowText struct {
	w          io.Writer
	layout     layout
	plainBytes int
	movedBoxes map[string][]nowBox
}

func (o *nowText) line(s string) {
	s = escapeDisplayWithTabs(s)
	o.plainBytes += len(s) + 1
	fmt.Fprintln(o.w, s)
}

func (o *nowText) heading(s string) {
	s = escapeDisplayWithTabs(s)
	o.plainBytes += len(s) + 1
	fmt.Fprintln(o.w, o.layout.heading(s))
}

func (o *nowText) section(name string, count int, empty bool) {
	if empty {
		o.heading(name + ": none")
	} else {
		o.heading(fmt.Sprintf("%s (%d)", name, count))
	}
}

type nowTextItem struct {
	row            nowRow
	depth          int
	marks          []string
	details        []string
	statementOnCut string
}

func (o *nowText) items(items []nowTextItem, withTopic bool) {
	numberColumn := len(items) > 0
	for _, item := range items {
		numberColumn = numberColumn && item.row.HasSerial
	}
	fields := make([][]string, 0, len(items))
	marks, ids := make([]string, 0, len(items)), make([]string, 0, len(items))
	for _, item := range items {
		r := item.row
		var fixed, rest []string
		if numberColumn {
			fixed = append(fixed, r.Serial)
		} else if r.HasSerial {
			rest = append(rest, r.Serial)
		}
		fixed = append(fixed, datedText(r.Date))
		if withTopic {
			topic := r.Topic
			if topic == "" {
				topic = "(no topic)"
			}
			fixed = append(fixed, topic)
		}
		title := nowSingleLine(r.Title)
		handle := r.ID
		if r.Page && !r.Task {
			title = r.Path
		}
		if handle == "" {
			handle = r.Path
			if title == handle {
				title = ""
			}
		}
		if handle == "" {
			handle = "(no id)"
		}
		// A serial in a mixed section leads the title field.
		switch {
		case title != "" && len(rest) != 0:
			rest[0] += " " + title
		case title != "":
			rest = append(rest, title)
		}
		row := append(fixed, strings.Join(rest, "  "))
		for i, field := range row {
			row[i] = escapeDisplayWithTabs(field)
		}
		fields = append(fields, row)
		marks = append(marks, escapeDisplayWithTabs(strings.Join(item.marks, "  ")))
		ids = append(ids, escapeDisplayWithTabs(handle))
	}
	for i, p := range columnsParts(fields) {
		item := items[i]
		pad := strings.Repeat("  ", item.depth+1)
		detail := pad + "    "
		p.prefix = pad + p.prefix
		// The page budget counts the plain line only.
		plain, _ := layout{}.fitRow(p, marks[i], ids[i], detail)
		o.plainBytes += len(plain[0]) + 1
		lines, titleCut := o.layout.fitRow(p, marks[i], ids[i], detail)
		for _, line := range lines {
			fmt.Fprintln(o.w, line)
		}
		if titleCut && item.statementOnCut != "" {
			fmt.Fprintln(o.w, escapeDisplayWithTabs(detail+item.statementOnCut))
		}
		r := item.row
		title := nowSingleLine(r.Title)
		if r.Page && title != "" && !r.Task && !strings.Contains(r.Path, title) {
			o.line(detail + title)
		}
		for _, s := range item.details {
			for line := range strings.SplitSeq(s, "\n") {
				o.line(detail + line)
			}
		}
		if r.BlockedBy != "" {
			blocker := "blocked by " + r.BlockedBy
			if r.BlockedClosed {
				blocker += " (closed)"
			}
			o.line(detail + blocker)
		}
		boxes := r.Boxes
		if r.Own && r.Page && len(boxes) == 0 {
			boxes = o.movedBoxes[r.Path]
		}
		for _, box := range boxes {
			line := "[ ] " + nowSingleLine(box.Text)
			if box.ID != "" {
				line += "  " + box.ID
			}
			o.line(detail + strings.Repeat("  ", box.Depth) + line)
		}
	}
}

func nowSingleLine(s string) string {
	return strings.TrimSpace(strings.ReplaceAll(shownText(s), "\n", " "))
}

func nowTaskItem(r nowRow, depth int, state, owner bool) nowTextItem {
	item := nowTextItem{row: r, depth: depth}
	if mark := r.Match.mark(); mark != "" {
		item.marks = append(item.marks, mark)
	}
	if r.Test {
		item.marks = append(item.marks, "[test]")
	}
	if r.Closed {
		item.marks = append(item.marks, "[closed]")
	} else if state && !r.FirstOpen && r.State != "" {
		item.marks = append(item.marks, "["+r.State+"]")
	}
	if owner && len(r.Owners) != 0 {
		item.marks = append(item.marks, "[owner: "+joinList(r.Owners)+"]")
	}
	if r.Recheck != "" {
		recheck := "[recheck " + r.Recheck
		if r.RecheckDue {
			recheck += ", due"
		}
		item.marks = append(item.marks, recheck+"]")
	}
	return item
}

func nowTaskItems(items []nowTextItem, rows []nowRow, depth int, state, owner bool) []nowTextItem {
	for _, r := range rows {
		items = append(items, nowTaskItem(r, depth, state && !r.Own, owner))
		items = nowTaskItems(items, r.Children, depth+1, state, owner)
	}
	return items
}

func nowTaskCount(items []nowTextItem) int {
	count := 0
	for _, item := range items {
		if item.row.Own {
			count++
		}
	}
	return count
}

// nowOwnerGroups gives every task to the first of its owners in the view's
// owner order. Tasks with the same set of owners share a heading and remain
// nested when their parent has that same set.
func nowOwnerGroups(subs []nowSub) ([]string, map[string][]nowTextItem) {
	order := map[string]int{}
	for i, sub := range subs {
		order[sub.Name] = i
	}
	var names []string
	groups := map[string][]nowTextItem{}
	var put func([]nowRow, int, string, int)
	put = func(rows []nowRow, owner int, parent string, parentDepth int) {
		for _, r := range rows {
			owners := slices.Clone(r.Owners)
			slices.Sort(owners)
			owners = slices.Compact(owners)
			name := strings.Join(owners, ", ")
			depth := 0
			if name == parent {
				depth = parentDepth + 1
			}
			first := owner
			for _, name := range owners {
				first = min(first, order[name])
			}
			if first == owner {
				if groups[name] == nil {
					names = append(names, name)
				}
				groups[name] = append(groups[name], nowTaskItem(r, depth, false, false))
			}
			put(r.Children, owner, name, depth)
		}
	}
	for i, sub := range subs {
		put(sub.Rows, i, "", -1)
	}
	return names, groups
}

// nowMovedBoxes finds checkbox-only task pages that have a main row in
// another state group. A folded deferred task has no such row.
func nowMovedBoxes(groups []nowGroup) map[string][]nowBox {
	if len(groups) < 2 || groups[0].Role != "first" {
		return nil
	}
	pending := map[string][]nowBox{}
	for _, sub := range groups[0].Subs {
		for _, r := range sub.Rows {
			if r.BoxesOnly && r.Task {
				pending[r.Path] = r.Boxes
			}
		}
	}
	if len(pending) == 0 {
		return nil
	}
	moved := map[string][]nowBox{}
	var visit func([]nowRow)
	visit = func(rows []nowRow) {
		for _, r := range rows {
			if r.Page && r.Own {
				if boxes, ok := pending[r.Path]; ok {
					moved[r.Path] = boxes
					delete(pending, r.Path)
				}
			}
			visit(r.Children)
		}
	}
	for _, g := range groups[1:] {
		visit(g.Rows)
		for _, s := range g.Subs {
			visit(s.Rows)
		}
	}
	return moved
}

// renderNowListText prints the list of open tasks from its view.
func renderNowListText(w io.Writer, v nowList) {
	o := nowText{w: w, layout: layoutOf(w), movedBoxes: nowMovedBoxes(v.Groups)}
	group := func(name string, items []nowTextItem, topic bool) {
		o.section(name, nowTaskCount(items), false)
		o.items(items, topic)
	}
	shownGroup := false
	for _, g := range v.Groups {
		count := g.Count
		var topics [][]nowTextItem
		if g.Role == "first" {
			topics = make([][]nowTextItem, len(g.Subs))
			count = 0
			shown := false
			for i, s := range g.Subs {
				items := nowTaskItems(nil, s.Rows, 0, true, true)
				topics[i] = slices.DeleteFunc(items, func(item nowTextItem) bool {
					return item.row.BoxesOnly && o.movedBoxes[item.row.Path] != nil
				})
				count += nowTaskCount(topics[i])
				shown = shown || len(topics[i]) > 0
			}
			if !shown {
				continue
			}
		}
		if shownGroup {
			o.line("")
		}
		shownGroup = true
		if g.Role == "deferred" && len(g.Subs) == 0 {
			say("deferred (%d): topictree find --state deferred", g.Count)
			continue
		}
		o.section(g.State, count, false)
		for i, sub := range g.Subs {
			switch sub.Kind {
			case "topic":
				if len(topics[i]) == 0 {
					continue
				}
				name := sub.Name
				if name == "" {
					name = "(no topic)"
				}
				group("topic "+name, topics[i], false)
			case "ready":
				group("ready to resume", nowTaskItems(nil, sub.Rows, 0, false, false), true)
			case "owner":
				if i == 0 || g.Subs[i-1].Kind != "owner" {
					end := i
					for end < len(g.Subs) && g.Subs[end].Kind == "owner" {
						end++
					}
					names, groups := nowOwnerGroups(g.Subs[i:end])
					for _, name := range names {
						group("owner "+name, groups[name], true)
					}
				}
			case "no_owner":
				group("no owner", nowTaskItems(nil, sub.Rows, 0, false, false), true)
			case "blocked":
				group("blocked by an open item", nowTaskItems(nil, sub.Rows, 0, false, false), true)
			case "due":
				group("recheck due", nowTaskItems(nil, sub.Rows, 0, false, true), true)
			}
		}
		o.items(nowTaskItems(nil, g.Rows, 0, false, true), true)
		if g.NotDue > 0 {
			say("not due (%d): topictree find --state deferred", g.NotDue)
		}
	}
	if len(v.Groups) == 0 {
		o.line("No open tasks.")
	}
}

// renderNowTopicText prints the topic, its decisions, tasks, due reviews and
// page. The page's byte budget counts the plain lines before the page, its
// header and its text.
func renderNowTopicText(w io.Writer, v nowTopic, budget int, say func(format string, a ...any)) {
	o := nowText{w: w, layout: layoutOf(w)}
	if v.Alias.Kind != "" {
		line := aliasLine(v.Node.Closed, v.Alias)
		o.plainBytes += len(line)
		fmt.Fprint(w, line)
	}
	topic := escapeDisplayWithTabs(strings.TrimRight(v.Node.Name+"  "+nowSingleLine(v.Node.Description), " ") + nodeMarks(v.Node, true))
	o.plainBytes += len(topic) + 1
	fmt.Fprintln(w, o.layout.heading(o.layout.mainLine(topic)))
	for _, x := range v.Conflicts {
		o.line(fmt.Sprintf("!! %s is replaced by both %s; ask the user which one holds.", x.ID, strings.Join(x.ReplacedBy, " and ")))
	}
	o.line("")
	o.section("Decisions in force", len(v.Decisions), len(v.Decisions) == 0)
	decisions := make([]nowTextItem, 0, len(v.Decisions))
	for _, d := range v.Decisions {
		item := nowTaskItem(d.Row, 0, false, false)
		if d.NewerThanPage {
			item.marks = append(item.marks, "[newer than the page]")
		}
		if statement := shownText(d.Statement); statement != nowSingleLine(d.Row.Title) {
			item.details = append(item.details, statement)
		} else {
			item.statementOnCut = statement
		}
		if d.Amends != "" {
			item.details = append(item.details, "(amends "+d.Amends+")")
		}
		if len(d.AmendedBy) > 0 {
			item.details = append(item.details, "amended by "+strings.Join(d.AmendedBy, ", "))
		}
		decisions = append(decisions, item)
	}
	o.items(decisions, false)
	o.line("")
	open := nowTaskItems(nil, v.Records, 0, false, true)
	open = nowTaskItems(open, v.Pages, 0, false, true)
	reviewDates := make(map[string]string, len(v.Reviews))
	for _, p := range v.Reviews {
		reviewDates[p.Row.Path] = p.Date
	}
	for i, item := range open {
		r := item.row
		if !r.FirstOpen && !r.Closed && r.Task && r.State != "" {
			open[i].marks = append(open[i].marks, "["+r.State+"]")
		}
		if date, ok := reviewDates[r.Path]; r.Page && ok {
			open[i].marks = append(open[i].marks, "[review "+date+", due]")
			delete(reviewDates, r.Path)
		}
	}
	o.section("Open tasks", nowTaskCount(open), len(open) == 0)
	o.items(open, false)
	o.line("")
	reviews := make([]nowTextItem, 0, len(reviewDates))
	for _, p := range v.Reviews {
		if _, shown := reviewDates[p.Row.Path]; !shown {
			continue
		}
		item := nowTaskItem(p.Row, 0, false, true)
		item.marks = append(item.marks, "["+reviewDueText(p.Date, p.DaysDue)+"]")
		reviews = append(reviews, item)
	}
	o.section("Pages to review", len(reviews), len(reviews) == 0)
	o.items(reviews, false)
	pv := v.Page
	pageAbs := escapeDisplayWithTabs(pv.Abs)
	switch pv.Kind {
	case "none":
		return
	case "not_plain":
		say("\nnote: %s, so the page is not shown; tell the user.", escapeDisplayWithTabs(fmt.Sprint(pv.Err)))
		return
	case "missing":
		if pv.Template {
			o.line("")
			say("Page none yet: write %s in the shape topictree help checkin shows, then run topictree checkin %s --why '<one line>'.", pageAbs, escapeDisplayWithTabs(shellWords([]string{pv.Path})))
		}
		return
	}
	pg, marked, old := nowPageText(pv)
	head := fmt.Sprintf("\nPage %s (not checked in yet; the decisions above override it)\n", pageAbs)
	if pv.CheckedIn != "" {
		edit := ""
		if pv.Dirty {
			edit = ", shown with an edit that is not checked in"
		}
		head = fmt.Sprintf("\nPage %s (checked in %s%s; since then %d %s and %d %s; the decisions above override it)\n",
			pageAbs, pv.CheckedIn, edit, pv.NewerDecisions, nowPlural(pv.NewerDecisions, "decision"), pv.NewerNotes, nowPlural(pv.NewerNotes, "note"))
	}
	fits := o.plainBytes+len(head)+len(pg) <= budget
	out := pg
	var kept []string // the sections shown whole besides the headings
	if !fits {
		// Over the budget: the headings, then Rules and limits and Pitfalls.
		var short []string
		for _, l := range strings.Split(pg, "\n") {
			if strings.HasPrefix(l, "#") {
				short = append(short, l)
			}
		}
		short = append(short, "")
		for _, h := range []string{"Rules and limits", "Pitfalls"} {
			if sec := section(pg, h); sec != "" {
				short = append(short, sec)
				kept = append(kept, h)
			}
		}
		out = strings.Join(short, "\n") + "\n"
	}
	if marked > 0 {
		head += fmt.Sprintf("!! %d line(s) of the page cite a decision that was replaced or is no longer in force, or an id that is not a record", marked)
		if n := strings.Count(out, "  [!! "); n == marked {
			head += "; each is marked [!! ...] below.\n"
		} else {
			head += fmt.Sprintf("; %d of them %s in the parts shown below, marked [!! ...]; read the others in the page.\n", n, nowIs(n))
		}
	}
	if old > 0 {
		wording := "lines carry"
		if old == 1 {
			wording = "line carries"
		}
		head += fmt.Sprintf("!! %d %s an \"as of\" date over %d days old", old, wording, oldAsOfDays)
		if n := strings.Count(out, "  [old: as of "); n == old {
			head += ", marked [old ...] below: check those values"
		} else {
			head += fmt.Sprintf("; %d of them %s in the parts shown below, marked [old ...]; read the others in the page. Check those values", n, nowIs(n))
		}
		head += " where they are read, then update the page and check it in.\n"
	}
	fmt.Fprint(w, head+"\n")
	if !fits {
		say("(The whole page would make this output too long: %s follow; read the rest at %s.)", nowKept(kept), pageAbs)
	}
	fmt.Fprint(w, out)
}

// nowIs is the verb that goes with a count: "1 of them is", "2 of them are".
func nowIs(n int) string {
	if n == 1 {
		return "is"
	}
	return "are"
}

// nowKept names what a cut page still shows: its headings and the sections
// kept whole.
func nowKept(sections []string) string {
	switch len(sections) {
	case 0:
		return "its headings"
	case 1:
		return "its headings and " + sections[0]
	}
	return "its headings, " + strings.Join(sections[:len(sections)-1], ", ") + " and " + sections[len(sections)-1]
}

func nowPlural(n int, noun string) string {
	if n == 1 {
		return noun
	}
	return noun + "s"
}

// nowPageText is a shown page's text with its marked lines marked: a line
// that cites what it should not ends in [!! <id> <what is wrong>; …], then a
// line with an old "as of" date in [old: as of <date>, <days> days]. It
// returns how many lines carry each mark.
func nowPageText(pv nowPage) (page string, marked, old int) {
	lines := nowPageLines(pv.Text)
	for _, m := range pv.Marks {
		i := m.Line - 1
		if i < 0 || i >= len(lines) {
			continue
		}
		switch m.Kind {
		case "replaced_citation":
			probs := make([]string, len(m.Cites))
			for j, f := range m.Cites {
				probs[j] = f.ID + " " + citeWhy(f)
			}
			lines[i] += "  [!! " + strings.Join(probs, "; ") + "]"
			marked++
		case "old_as_of":
			lines[i] += fmt.Sprintf("  [old: as of %s, %d days]", m.Date, m.Days)
			old++
		}
	}
	for i, line := range lines {
		lines[i] = escapeDisplayWithTabs(line)
	}
	return strings.Join(lines, "\n"), marked, old
}
