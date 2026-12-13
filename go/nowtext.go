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
