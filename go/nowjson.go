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
				`,"items":` + nowRowsJSON(sg.Rows) + `}`
		}
		notDue := "null"
		if g.Role == "deferred" {
			notDue = strconv.Itoa(g.NotDue)
		}
		groups[i] = `{"state":` + jsonText(g.State) + `,"role":` + jsonText(g.Role) + `,"count":` + strconv.Itoa(g.Count) +
			`,"subgroups":[` + strings.Join(subs, ",") + `],"items":` + nowRowsJSON(g.Rows) + `,"not_due":` + notDue + `}`
	}
	_, err := fmt.Fprintln(w, `{"version":1,"form":"list","sync_stop":`+v.SyncStop+`,"pages_edited":`+jsonList(paths)+
		`,"groups":[`+strings.Join(groups, ",")+`]}`)
	return err
}

// nowRowsJSON writes rows, each with the rows listed under it.
func nowRowsJSON(rows []nowRow) string {
	parts := make([]string, len(rows))
	for i, r := range rows {
		boxes := make([]string, len(r.Boxes))
		for j, x := range r.Boxes {
			boxes[j] = `{"id":` + jsonOr(x.ID) + `,"text":` + jsonText(x.Text) + `,"depth":` + strconv.Itoa(x.Depth) + `}`
		}
		parts[i] = `{"item":` + r.Item + `,"title":` + jsonText(r.Title) + `,"recheck_due":` + strconv.FormatBool(r.RecheckDue) +
			`,"blocked_by_closed":` + strconv.FormatBool(r.BlockedClosed) + `,"open_boxes":[` + strings.Join(boxes, ",") +
			`],"children":` + nowRowsJSON(r.Children) + `}`
	}
	return "[" + strings.Join(parts, ",") + "]"
}
