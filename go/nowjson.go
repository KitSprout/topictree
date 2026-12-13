package main

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// errNowNotDoc is the JSON renderers' refusal of a view built for the text
// form only: such a view lacks the sync stop, the pages edited and each
// row's find object, and would read as a document that leaves them out.
var errNowNotDoc = errors.New("the view of now was built for the text form, not for the JSON document")

// renderNowListJSON writes the view of now without a topic as one JSON
// document on one line, every key always present: version, form "list",
// sync_stop as find --json writes it, pages_edited, and the groups in the
// order the text lists them. A row holds the object find --json writes for
// its item, without the text, beside what only now knows. It reads nothing
// but the view, and refuses one that was not built for the document.
func renderNowListJSON(w io.Writer, v nowList) error {
	if !v.Doc {
		return errNowNotDoc
	}
	paths := v.PagesEdited
	if paths == nil {
		paths = []string{}
	}
	groups := make([]string, len(v.Groups))
	for i, g := range v.Groups {
		subs := make([]string, len(g.Subs))
		for j, sg := range g.Subs {
			name := "null"
			if sg.Kind == "topic" || sg.Kind == "owner" {
				name = jsonOr(sg.Name)
			}
			subs[j] = `{"kind":` + jsonText(sg.Kind) + `,"name":` + name + `,"count":` + strconv.Itoa(sg.Count) +
				`,"items":` + nowRowsJSON(sg.Rows, false) + `}`
		}
		notDue := "null"
		if g.Role == "deferred" {
			notDue = strconv.Itoa(g.NotDue)
		}
		groups[i] = `{"state":` + jsonText(g.State) + `,"role":` + jsonText(g.Role) + `,"count":` + strconv.Itoa(g.Count) +
			`,"subgroups":[` + strings.Join(subs, ",") + `],"items":` + nowRowsJSON(g.Rows, false) + `,"not_due":` + notDue + `}`
	}
	_, err := fmt.Fprintln(w, `{"version":1,"form":"list","sync_stop":`+v.SyncStop+`,"pages_edited":`+jsonList(paths)+
		`,"groups":[`+strings.Join(groups, ",")+`]}`)
	return err
}

// nowRowsJSON writes rows, each with the rows listed under it; under a
// topic each also says why it is listed there.
func nowRowsJSON(rows []nowRow, topic bool) string {
	parts := make([]string, len(rows))
	for i, r := range rows {
		parts[i] = nowRowJSON(r, topic, "")
	}
	return "[" + strings.Join(parts, ",") + "]"
}

// nowRowJSON writes one row: find's object for its item, what only now
// knows of it, the rows under it, then extra (the keys of a decision or a
// review, each with its leading comma) and, under a topic, its match.
func nowRowJSON(r nowRow, topic bool, extra string) string {
	boxes := make([]string, len(r.Boxes))
	for j, x := range r.Boxes {
		boxes[j] = `{"id":` + jsonOr(x.ID) + `,"text":` + jsonText(x.Text) + `,"depth":` + strconv.Itoa(x.Depth) + `}`
	}
	serial := "null" // a task page's number, as the text leads its line with it
	if r.HasSerial {
		serial = jsonText(r.Serial)
	}
	s := `{"item":` + r.Item + `,"title":` + jsonText(r.Title) + `,"serial":` + serial + `,"recheck_due":` + strconv.FormatBool(r.RecheckDue) +
		`,"blocked_by_closed":` + strconv.FormatBool(r.BlockedClosed) + `,"boxes_only":` + strconv.FormatBool(r.BoxesOnly) +
		`,"open_boxes":[` + strings.Join(boxes, ",") + `],"children":` + nowRowsJSON(r.Children, topic) + extra
	if topic {
		s += `,"match":{"kind":` + jsonText(r.Match.Kind) + `,"topic":` + jsonOr(r.Match.Topic) + `}`
	}
	return s + "}"
}

// renderNowTopicJSON writes the view of now <topic> as one JSON document on
// one line, every key always present: version, form "topic", sync_stop and
// pages_edited as the list has them, the earlier name that led here, the
// topic, the decisions replaced by more than one, the decisions in force,
// the open tasks, the pages to review and the page, its text as the file
// holds it with its marked lines; no budget applies. It reads nothing but the
// view, and refuses one that was not built for the document.
func renderNowTopicJSON(w io.Writer, v nowTopic) error {
	if !v.Doc {
		return errNowNotDoc
	}
	list := func(xs []string) string { // a list that is never null
		if xs == nil {
			xs = []string{}
		}
		return jsonList(xs)
	}
	alias := "null"
	if v.Alias.Kind != "" {
		alias = `{"kind":` + jsonText(v.Alias.Kind) + `,"from":` + jsonText(v.Alias.From) + `,"to":` + jsonText(v.Alias.To) + `}`
	}
	n := v.Node
	noHomeValue := "null" // the home a topic with no home names, as written
	if n.NoHome {
		noHomeValue = jsonOr(n.UnderRaw)
	}
	topic := `{"name":` + jsonText(n.Name) + `,"description":` + jsonOr(n.Description) + `,"closed":` + strconv.FormatBool(n.Closed) +
		`,"retired":` + strconv.FormatBool(n.Retired) + `,"level":` + jsonOr(n.Level) + `,"under":` + jsonOr(n.Under) +
		`,"no_home":` + strconv.FormatBool(n.NoHome) + `,"no_home_value":` + noHomeValue + `,"also":` + list(n.Also) + `,"names":` + list(n.Names) + `,"was":` + list(n.Was) + `}`
	conflicts := make([]string, len(v.Conflicts))
	for i, x := range v.Conflicts {
		conflicts[i] = `{"id":` + jsonText(x.ID) + `,"replaced_by":` + list(x.ReplacedBy) + `}`
	}
	decisions := make([]string, len(v.Decisions))
	for i, d := range v.Decisions {
		// only what can apply to a decision: no task's keys, and the
		// ancestor of an inherited one is its match's topic
		decisions[i] = `{"item":` + d.Row.Item + `,"title":` + jsonText(d.Row.Title) + `,"statement":` + jsonText(d.Statement) +
			`,"amended_by":` + list(d.AmendedBy) + `,"newer_than_page":` + strconv.FormatBool(d.NewerThanPage) +
			`,"match":{"kind":` + jsonText(d.Row.Match.Kind) + `,"topic":` + jsonOr(d.Row.Match.Topic) + `}}`
	}
	reviews := make([]string, len(v.Reviews))
	for i, p := range v.Reviews {
		reviews[i] = nowRowJSON(p.Row, true, `,"review_date":`+jsonText(p.Date)+`,"days_due":`+strconv.Itoa(p.DaysDue))
	}
	pv := v.Page
	path, errText, errPath, checkedIn, text := "null", "null", "null", "null", "null"
	newerDecisions, newerNotes := "null", "null" // counted from a check-in only
	if pv.Path != "" {
		path = jsonText(pv.Path)
	}
	if pv.Kind == "not_plain" {
		errText, errPath = jsonText(pv.ErrKind), jsonText(pv.ErrPath)
	}
	if pv.CheckedIn != "" {
		checkedIn = jsonText(pv.CheckedIn)
		newerDecisions, newerNotes = strconv.Itoa(pv.NewerDecisions), strconv.Itoa(pv.NewerNotes)
	}
	if pv.Kind == "shown" {
		text = jsonText(pv.Text)
	}
	marks := make([]string, len(pv.Marks))
	for i, m := range pv.Marks {
		cites := make([]string, len(m.Cites))
		for j, f := range m.Cites {
			cites[j] = `{"id":` + jsonText(f.ID) + `,"problem":` + jsonText(f.Problem) + `,"replaced_by":` + list(f.ReplacedBy) + `}`
		}
		date, days := "null", "null"
		if m.Kind == "old_as_of" {
			date, days = jsonText(m.Date), strconv.Itoa(m.Days)
		}
		marks[i] = `{"line":` + strconv.Itoa(m.Line) + `,"kind":` + jsonText(m.Kind) + `,"cites":[` + strings.Join(cites, ",") +
			`],"date":` + date + `,"days":` + days + `}`
	}
	page := `{"kind":` + jsonText(pv.Kind) + `,"path":` + path + `,"error":` + errText + `,"error_path":` + errPath + `,"template":` + strconv.FormatBool(pv.Template) +
		`,"checked_in":` + checkedIn + `,"dirty":` + strconv.FormatBool(pv.Dirty) + `,"newer_decisions":` + newerDecisions +
		`,"newer_notes":` + newerNotes + `,"text":` + text + `,"marks":[` + strings.Join(marks, ",") + `]}`
	_, err := fmt.Fprintln(w, `{"version":1,"form":"topic","sync_stop":`+v.SyncStop+`,"pages_edited":`+list(v.PagesEdited)+
		`,"alias":`+alias+`,"topic":`+topic+`,"conflicts":[`+strings.Join(conflicts, ",")+`],"decisions":[`+strings.Join(decisions, ",")+
		`],"open_tasks":{"count":`+strconv.Itoa(v.OpenCount)+`,"records":`+nowRowsJSON(v.Records, true)+`,"pages":`+nowRowsJSON(v.Pages, true)+
		`},"reviews":[`+strings.Join(reviews, ",")+`],"page":`+page+`}`)
	return err
}
