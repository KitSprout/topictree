package main

import (
	"fmt"
	"io"
	"strings"
)

// renderNowListText prints the view of now without a topic as text: each
// state's group after a blank line, the first by main topic, waiting by
// owner, deferred folded to a count but what is due; "No open tasks." when
// there is no group. It reads nothing but the view.
func renderNowListText(w io.Writer, v nowList) {
	// line prints a row of a group other than the first, with the rows
	// under it, two spaces further in for each level.
	var line func(r nowRow, depth int, topic bool, withOwner bool)
	line = func(r nowRow, depth int, topic bool, withOwner bool) {
		pad := strings.Repeat("  ", depth)
		l := pad + nowLead(r)
		if topic {
			l += "  " + nowTopicText(r)
		}
		fmt.Fprintln(w, l+nowMarks(r, false, withOwner))
		fmt.Fprintln(w, indent(shownText(r.Title), pad+"  "))
		for _, ch := range r.Children {
			line(ch, depth+1, topic, withOwner)
		}
	}
	group := func(title string, sg nowSub) {
		fmt.Fprintf(w, "== %s (%d)\n", title, sg.Count)
		for _, r := range sg.Rows {
			line(r, 0, true, false)
		}
	}
	// put prints a row of the first group: its state when it is not a todo
	// of the group itself, its open checkboxes, then the rows under it.
	var put func(r nowRow, pad string)
	put = func(r nowRow, pad string) {
		if r.Own {
			fmt.Fprintln(w, pad+nowLead(r)+nowMarks(r, false, false))
		} else {
			fmt.Fprintln(w, pad+nowLead(r)+nowMarks(r, r.Task && !r.Closed, false))
		}
		fmt.Fprintln(w, indent(shownText(r.Title), pad+"  "))
		nowBoxLines(w, r.Boxes, pad+"  ")
		for _, ch := range r.Children {
			put(ch, pad+"  ")
		}
	}
	for i, g := range v.Groups {
		if i > 0 {
			fmt.Fprintln(w)
		}
		if g.Role == "deferred" {
			if len(g.Subs) == 0 {
				fmt.Fprintf(w, "deferred (%d): topictree find --state deferred lists them.\n", g.Count)
				continue
			}
			fmt.Fprintf(w, "deferred (%d)\n== recheck due (%d)\n", g.Count, g.Subs[0].Count)
			for _, r := range g.Subs[0].Rows {
				line(r, 0, true, true)
			}
			if g.NotDue > 0 {
				fmt.Fprintf(w, "== not due (%d): topictree find --state deferred lists them.\n", g.NotDue)
			}
			continue
		}
		fmt.Fprintf(w, "%s (%d)\n", g.State, g.Count)
		switch g.Role {
		case "first":
			for _, sg := range g.Subs {
				t := sg.Name
				if t == "" {
					t = "(no topic)"
				}
				fmt.Fprintf(w, "== %s (%d)\n", t, sg.Count)
				for _, r := range sg.Rows {
					put(r, "")
				}
			}
		case "waiting":
			for _, sg := range g.Subs {
				switch sg.Kind {
				case "ready":
					group("ready to resume", sg)
				case "owner":
					group(sg.Name, sg)
				case "no_owner":
					group("(no owner)", sg)
				case "blocked":
					group("blocked by an open item", sg)
				}
			}
		default:
			for _, r := range g.Rows {
				line(r, 0, true, true)
			}
		}
	}
	if len(v.Groups) == 0 {
		fmt.Fprintln(w, "No open tasks.")
	}
}

// nowLead is the start of a row's line: its id and day, and for a page the
// word page and its path, marked when the page is closed.
func nowLead(r nowRow) string {
	id := r.ID
	if id == "" {
		id = "(no id)"
	}
	date := r.Date
	if date == "" {
		date = "(no date)"
	}
	l := "- " + id + "  " + date
	if r.HasSerial {
		// format 3: a task's number leads its line
		l = "- " + r.Serial + "  " + id + "  " + date
	}
	if r.Page {
		l += "  page " + r.Path
		if r.Closed {
			l += " (closed)"
		}
	}
	return l
}

// nowTopicText is the topic a row's line carries.
func nowTopicText(r nowRow) string {
	if r.Topic != "" {
		return r.Topic
	}
	return "(no topic)"
}

// nowMarks is what follows a row's id and day: its test mark, its state when
// asked for, its owners when asked for, its recheck with (due) from that day
// on, and what it is blocked by, with (closed) when that is a todo that is
// closed.
func nowMarks(r nowRow, withState, withOwner bool) string {
	var b strings.Builder
	if r.Test {
		b.WriteString("  [test]")
	}
	if withState && !r.FirstOpen {
		b.WriteString("  [" + r.State + "]")
	}
	if withOwner && len(r.Owners) > 0 {
		b.WriteString("  owner: " + joinList(r.Owners))
	}
	if r.Recheck != "" {
		b.WriteString("  recheck " + r.Recheck)
		if r.RecheckDue {
			b.WriteString(" (due)")
		}
	}
	if r.BlockedBy != "" {
		b.WriteString("  blocked by " + r.BlockedBy)
		if r.BlockedClosed {
			b.WriteString(" (closed)")
		}
	}
	return b.String()
}

// nowBoxLines prints a page's open checkboxes under it, each nested under the
// open checkboxes it sits in.
func nowBoxLines(w io.Writer, boxes []nowBox, pad string) {
	for _, x := range boxes {
		l := pad + strings.Repeat("  ", x.Depth) + "- [ ] " + shownText(x.Text)
		if x.ID != "" {
			l += "  (" + x.ID + ")"
		}
		fmt.Fprintln(w, l)
	}
}

// renderNowTopicText prints the view of now <topic> as text: the earlier
// name that led here, the heading, the decisions replaced by more than one,
// the decisions in force, the open tasks, the pages to review, then the page
// block. It owns the budget: the page is shown whole when the text before
// it, the page's head line and the page together take no more than budget
// bytes, else cut to its headings, Rules and limits and Pitfalls. The two
// notes of the page block go through say, as every other note does. It reads
// nothing but the view.
func renderNowTopicText(w io.Writer, v nowTopic, budget int, say func(format string, a ...any)) {
	var b strings.Builder
	if v.Alias.Kind != "" {
		b.WriteString(aliasLine(v.Node.Closed, v.Alias))
	}
	b.WriteString("== " + v.Node.Name + ": " + v.Node.Description + nodeMarksText(v.Node, true) + "\n")
	for _, x := range v.Conflicts {
		fmt.Fprintf(&b, "!! %s is replaced by both %s; ask the user which one holds.\n", x.ID, strings.Join(x.ReplacedBy, " and "))
	}
	fmt.Fprintf(&b, "\nDecisions in force (%d):\n", len(v.Decisions))
	for _, d := range v.Decisions {
		l := "- " + d.Row.ID + "  " + datedText(d.Row.Date)
		if mark := d.Row.Match.mark(); mark != "" {
			l += "  " + mark
		}
		if d.NewerThanPage {
			l += "  [newer than the page]"
		}
		if d.Row.Test {
			l += "  [test]"
		}
		if d.Amends != "" {
			l += "  (amends " + d.Amends + ")"
		}
		b.WriteString(l + "\n" + indent(shownText(d.Statement), "  ") + "\n")
		if len(d.AmendedBy) > 0 {
			b.WriteString("  amended by " + strings.Join(d.AmendedBy, ", ") + "\n")
		}
	}
	fmt.Fprintf(&b, "\nOpen tasks (%d):\n", v.OpenCount)
	var record func(r nowRow, pad string)
	record = func(r nowRow, pad string) {
		l := pad + "- " + r.ID + "  " + datedText(r.Date)
		if mark := r.Match.mark(); mark != "" {
			l += "  " + mark
		}
		b.WriteString(l + nowMarks(r, true, true) + "\n" + indent(shownText(r.Title), pad+"  ") + "\n")
		for _, k := range r.Children {
			record(k, pad+"  ")
		}
	}
	for _, r := range v.Records {
		record(r, "")
	}
	var page func(r nowRow, pad string)
	page = func(r nowRow, pad string) {
		l := pad + nowLead(r)
		if mark := r.Match.mark(); mark != "" {
			l += "  " + mark
		}
		if r.Task {
			l += nowMarks(r, !r.Closed, true)
		}
		b.WriteString(l + "\n" + indent(shownText(r.Title), pad+"  ") + "\n")
		nowBoxLines(&b, r.Boxes, pad+"  ")
		for _, k := range r.Children {
			page(k, pad+"  ")
		}
	}
	for _, r := range v.Pages {
		page(r, "")
	}
	if len(v.Reviews) > 0 {
		fmt.Fprintf(&b, "\nPages to review (%d):\n", len(v.Reviews))
		for _, p := range v.Reviews {
			l := nowLead(p.Row)
			if mark := p.Row.Match.mark(); mark != "" {
				l += "  " + mark
			}
			b.WriteString(l + "  " + reviewDueText(p.Date, p.DaysDue) + "\n" + indent(shownText(p.Row.Title), "  ") + "\n")
		}
	}
	text := b.String()
	pv := v.Page
	switch pv.Kind {
	case "none":
		fmt.Fprint(w, text)
		return
	case "not_plain":
		fmt.Fprint(w, text)
		say("\nnote: %v, so the page is not shown; tell the user.", pv.Err)
		return
	case "missing":
		fmt.Fprint(w, text)
		if pv.Template {
			fmt.Fprint(w, pageTemplate(v.Node.Name, pv.Folder, pv.Abs))
		}
		return
	}
	pg, marked, old := nowPageText(pv)
	var head string
	if pv.CheckedIn == "" {
		head = fmt.Sprintf("\nPage %s (not checked in yet). The decisions above override it.\n", pv.Abs)
	} else {
		head = fmt.Sprintf("\nPage %s, checked in %s; since then %d decision(s) and %d note(s). The decisions above override it.\n", pv.Abs, pv.CheckedIn, pv.NewerDecisions, pv.NewerNotes)
		if pv.Dirty {
			head = fmt.Sprintf("\nPage %s, checked in %s, shown with an edit that is not checked in; since then %d decision(s) and %d note(s). The decisions above override it.\n", pv.Abs, pv.CheckedIn, pv.NewerDecisions, pv.NewerNotes)
		}
	}
	fits := len(text)+len(head)+len(pg) <= budget
	out := pg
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
	fmt.Fprint(w, text+head)
	if !fits {
		say("(The whole page would make this output too long: headings, Rules and limits and Pitfalls follow; read the rest at %s.)", pv.Abs)
	}
	fmt.Fprint(w, out)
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
	return strings.Join(lines, "\n"), marked, old
}
