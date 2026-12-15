package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
)

// The JSON document is the oracle for the headings and the ordered plain
// rows. It exposes checkbox-only pages, deferred tasks that text folds, and
// the individual owner memberships that text combines into one heading.
type nowOracleRow struct {
	Item struct {
		ID, Part, Date, Path string
		Owner                []string
		BlockedBy            string `json:"blocked_by"`
		Amends               string
	}
	Title, Serial   string
	BoxesOnly       bool     `json:"boxes_only"`
	BlockedClosed   bool     `json:"blocked_by_closed"`
	Boxes           []nowBox `json:"open_boxes"`
	Children        []nowOracleRow
	Statement       *string
	AmendedBy       []string `json:"amended_by"`
	ReviewDate      string   `json:"review_date"`
	amendmentTarget string
}

type nowOracleSub struct {
	Kind, Name string
	Items      []nowOracleRow
}

func checkNowOracle(t *testing.T, got nowGoldenOutput, document []byte) {
	t.Helper()
	for _, problem := range nowOracleProblems(t, got, document) {
		t.Error(problem)
	}
}

func nowOracleProblems(t *testing.T, got nowGoldenOutput, document []byte) []string {
	t.Helper()
	var doc struct {
		Form   string
		Groups []struct {
			State, Role string
			Count       int
			NotDue      int `json:"not_due"`
			Subgroups   []nowOracleSub
			Items       []nowOracleRow
		}
		Decisions, Reviews []nowOracleRow
		Alias              nowAlias
		Topic              struct {
			Name, Description string
			Closed            bool
		}
		Conflicts []struct {
			ID         string
			ReplacedBy []string `json:"replaced_by"`
		}
		Page struct {
			Kind, Path string
			Template   bool
		}
		PagesEdited []string `json:"pages_edited"`
		OpenTasks   struct {
			Records, Pages []nowOracleRow
		} `json:"open_tasks"`
	}
	if err := json.Unmarshal(document, &doc); err != nil {
		return []string{err.Error()}
	}
	o := nowOracle{lines: strings.Split(strings.TrimSuffix(nowOracleStdout(got), "\n"), "\n")}
	if doc.Form == "topic" {
		nowOracleResolveAmendments(t, doc.Decisions)
		if doc.Alias.Kind != "" {
			o.line(strings.TrimSuffix(aliasLine(doc.Topic.Closed, doc.Alias), "\n"))
		}
		title := strings.TrimSpace(doc.Topic.Name + "  " + oracleSingleLine(doc.Topic.Description))
		o.next("topic heading "+title, func(line string) bool {
			return line == title || strings.HasPrefix(line, title+"  ")
		})
		for _, conflict := range doc.Conflicts {
			o.line(fmt.Sprintf("!! %s is replaced by both %s; ask the user which one holds.", conflict.ID, strings.Join(conflict.ReplacedBy, " and ")))
		}
		o.line("")
		o.section("Decisions in force", doc.Decisions)
		o.line("")
		open := append(doc.OpenTasks.Records, doc.OpenTasks.Pages...)
		pages := map[string]bool{}
		var collect func([]nowOracleRow)
		collect = func(rows []nowOracleRow) {
			for _, r := range rows {
				pages[r.Item.Path] = true
				collect(r.Children)
			}
		}
		collect(doc.OpenTasks.Pages)
		o.reviewDates = map[string]string{}
		reviews := slices.DeleteFunc(doc.Reviews, func(r nowOracleRow) bool {
			if !pages[r.Item.Path] {
				return false
			}
			o.reviewDates[r.Item.Path] = r.ReviewDate
			return true
		})
		o.heading("Open tasks", nowOracleCount(open), len(open) == 0)
		o.rows(open, 2)
		o.line("")
		o.section("Pages to review", reviews)
		switch doc.Page.Kind {
		case "shown":
			o.line("")
			o.next("page header for "+doc.Page.Path, func(line string) bool {
				return strings.HasPrefix(line, "Page ") &&
					strings.Contains(strings.ReplaceAll(line, "\\", "/"), "/"+doc.Page.Path+" (")
			})
			// The page body (including any excerpt) is checked by its text golden.
			return o.problems
		case "missing":
			if doc.Page.Template {
				o.line("")
				o.next("missing-page hint", func(line string) bool { return strings.HasPrefix(line, "Page none yet: ") })
			}
		case "not_plain":
			o.line("")
			o.next("unreadable-page note", func(line string) bool {
				return strings.HasPrefix(line, "note: ") && strings.HasSuffix(line, ", so the page is not shown; tell the user.")
			})
		}
		if len(doc.PagesEdited) != 0 {
			o.pagesEdited()
		}
		o.end()
		return o.problems
	}

	// The JSON first group holds every checkbox. For text, move a
	// checkbox-only row's details when its page appears in another group.
	listed := map[string]bool{}
	var listPages func([]nowOracleRow)
	listPages = func(rows []nowOracleRow) {
		for _, r := range rows {
			if r.Item.Part == "page" {
				listed[r.Item.Path] = true
			}
			listPages(r.Children)
		}
	}
	for _, g := range doc.Groups {
		if g.Role != "first" {
			listPages(g.Items)
			for _, sub := range g.Subgroups {
				listPages(sub.Items)
			}
		}
	}
	o.movedBoxes = map[string][]nowBox{}
	shown := false
	for _, g := range doc.Groups {
		count := g.Count
		if g.Role == "first" {
			count = 0
			for i, sub := range g.Subgroups {
				g.Subgroups[i].Items = slices.DeleteFunc(sub.Items, func(r nowOracleRow) bool {
					if r.BoxesOnly && r.Item.Part == "page" && listed[r.Item.Path] {
						o.movedBoxes[r.Item.Path] = r.Boxes
						return true
					}
					return false
				})
				count += nowOracleCount(g.Subgroups[i].Items)
			}
			if !slices.ContainsFunc(g.Subgroups, func(sub nowOracleSub) bool { return len(sub.Items) > 0 }) {
				continue
			}
		}
		if shown {
			o.line("")
		}
		shown = true
		if g.Role == "deferred" && len(g.Subgroups) == 0 {
			o.line(fmt.Sprintf("deferred (%d): topictree find --state deferred", count))
			continue
		}
		o.heading(g.State, count, false)
		for i, sub := range g.Subgroups {
			switch sub.Kind {
			case "topic":
				if len(sub.Items) == 0 {
					continue
				}
				name := sub.Name
				if name == "" {
					name = "(no topic)"
				}
				o.group("topic "+name, sub.Items)
			case "ready":
				o.group("ready to resume", sub.Items)
			case "owner":
				if i == 0 || g.Subgroups[i-1].Kind != "owner" {
					o.owners(g.Subgroups[i:])
				}
			case "no_owner":
				o.group("no owner", sub.Items)
			case "blocked":
				o.group("blocked by an open item", sub.Items)
			case "due":
				o.group("recheck due", sub.Items)
			}
		}
		o.rows(g.Items, 2)
		if g.NotDue > 0 {
			o.line(fmt.Sprintf("not due (%d): topictree find --state deferred", g.NotDue))
		}
	}
	if len(doc.Groups) == 0 {
		o.line("No open tasks.")
	}
	if len(doc.PagesEdited) != 0 {
		o.pagesEdited()
	}
	o.end()
	return o.problems
}

func nowOracleResolveAmendments(t *testing.T, decisions []nowOracleRow) {
	t.Helper()
	if !slices.ContainsFunc(decisions, func(r nowOracleRow) bool { return r.Item.Amends != "" }) {
		return
	}
	// JSON holds the raw reference. The catalog resolves it even when the
	// target decision is outside the topic and has no row in the document.
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	oldState := st
	defer func() { st = oldState }()
	st = &State{copy: dir, ready: true}
	catalog := loadStore(workSource()).Cat
	if catalog == nil {
		t.Fatal("cannot load the catalog for the amendment oracle")
	}
	for i := range decisions {
		r := &decisions[i]
		if decision := catalog.ByID[r.Item.ID]; decision != nil {
			if target := catalog.amended(decision); target != nil {
				r.amendmentTarget = target.ID
			}
		}
	}
}

func nowOracleStdout(got nowGoldenOutput) string {
	var out strings.Builder
	notes := strings.Split(got.say, "\n")
	for line := range strings.Lines(got.stdout) {
		if line == nowGoldenSayMarker+"\n" {
			line, notes = notes[0]+"\n", notes[1:]
		}
		out.WriteString(line)
	}
	return out.String()
}

type nowOracle struct {
	lines       []string
	problems    []string
	movedBoxes  map[string][]nowBox
	reviewDates map[string]string
}

func (o *nowOracle) problem(format string, args ...any) {
	o.problems = append(o.problems, fmt.Sprintf(format, args...))
}

func (o *nowOracle) next(want string, match func(string) bool) (string, bool) {
	if len(o.lines) == 0 {
		o.problem("expected %s at end of output", want)
		return "", false
	}
	line := o.lines[0]
	o.lines = o.lines[1:]
	if !match(line) {
		o.problem("expected %s, got %q", want, line)
		return line, false
	}
	return line, true
}

func (o *nowOracle) line(want string) {
	o.next(fmt.Sprintf("%q", want), func(line string) bool { return line == want })
}

func (o *nowOracle) end() {
	if len(o.lines) > 0 {
		o.problem("%d unexpected line(s) at end of output, starting with %q", len(o.lines), o.lines[0])
	}
}

func (o *nowOracle) pagesEdited() {
	o.next("edited-pages note", func(line string) bool { return strings.HasPrefix(line, "Pages edited but not checked in: ") })
}

func oracleSingleLine(s string) string {
	return strings.TrimSpace(strings.ReplaceAll(shownText(s), "\n", " "))
}

func (o *nowOracle) heading(name string, count int, empty bool) {
	if empty {
		o.line(name + ": none")
	} else {
		o.line(fmt.Sprintf("%s (%d)", name, count))
	}
}

func (o *nowOracle) section(name string, rows []nowOracleRow) {
	o.heading(name, len(rows), len(rows) == 0)
	o.rows(rows, 2)
}

func (o *nowOracle) group(name string, rows []nowOracleRow) {
	o.heading(name, nowOracleCount(rows), false)
	o.rows(rows, 2)
}

func nowOracleCount(rows []nowOracleRow) int {
	count := 0
	for _, r := range rows {
		if !r.BoxesOnly {
			count++
		}
		count += nowOracleCount(r.Children)
	}
	return count
}

func nowOraclePagePath(line string, r nowOracleRow) string {
	// Non-task page rows have no topic column. Keep spaces inside the path.
	beforeDate, path, _ := strings.Cut("  "+strings.TrimSpace(line), "  "+datedText(r.Item.Date)+"  ")
	path = strings.TrimLeft(path, " ")
	if r.Serial != "" && beforeDate == "" {
		path = strings.TrimPrefix(path, r.Serial+" ")
	}
	if r.Item.ID == "" {
		// The path is the final field after any marks.
		for path != r.Item.Path && strings.HasPrefix(path, "[") {
			_, rest, found := strings.Cut(path, "]  ")
			if !found {
				break
			}
			path = rest
		}
		return path
	}
	path = strings.TrimSuffix(path, "  "+r.Item.ID)
	// Review and match marks can intervene between the path and ID.
	for strings.HasSuffix(path, "]") {
		mark := strings.LastIndex(path, "  [")
		if mark < 0 {
			break
		}
		path = path[:mark]
	}
	return path
}

func (o *nowOracle) rows(rows []nowOracleRow, depth int) {
	for _, r := range rows {
		handle := r.Item.ID
		if handle == "" {
			handle = r.Item.Path
		}
		if handle == "" {
			handle = "(no id)"
		}
		want := fmt.Sprintf("main line at indent %d ending in %q", depth, handle)
		line, ok := o.next(want, func(line string) bool {
			return len(indentOf(line)) == depth && strings.HasSuffix(line, "  "+handle)
		})
		fields := strings.Split(strings.TrimSpace(line), "  ")
		if ok && r.Item.Date != "" && !slices.Contains(fields, r.Item.Date) {
			o.problem("main line lacks date %q: %q", r.Item.Date, line)
		}
		if ok && r.Serial != "" && !slices.Contains(strings.Fields(line), r.Serial) {
			o.problem("main line lacks serial %q: %q", r.Serial, line)
		}
		if date := o.reviewDates[r.Item.Path]; ok && r.Item.Part == "page" && date != "" {
			if mark := "[review " + date + ", due]"; !slices.Contains(fields, mark) {
				o.problem("main line lacks %s: %q", mark, line)
			}
		}
		// The owner field is populated for tasks, even with no owners.
		// Other pages use the path field in place of the title.
		pageUsesPath := r.Item.Part == "page" && r.Item.Owner == nil
		if ok && pageUsesPath {
			if path := nowOraclePagePath(line, r); path != r.Item.Path {
				o.problem("main line path is %q, want %q: %q", path, r.Item.Path, line)
				ok = false
			}
		}
		pad := strings.Repeat(" ", depth+4)
		title := oracleSingleLine(r.Title)
		if ok && title != "" {
			switch {
			case pageUsesPath && !strings.Contains(r.Item.Path, title):
				o.line(pad + title)
			case !pageUsesPath && !strings.Contains(line, title):
				o.problem("row lacks title %q: %q", title, line)
			}
		}
		if r.Statement != nil {
			statement := shownText(*r.Statement)
			if statement != title {
				for _, line := range strings.Split(statement, "\n") {
					o.line(pad + line)
				}
			}
			if r.amendmentTarget != "" {
				o.line(pad + "(amends " + r.amendmentTarget + ")")
			}
			if len(r.AmendedBy) > 0 {
				o.line(pad + "amended by " + strings.Join(r.AmendedBy, ", "))
			}
		}
		if r.Item.BlockedBy != "" {
			blocker := pad + "blocked by " + r.Item.BlockedBy
			if r.BlockedClosed {
				blocker += " (closed)"
			}
			o.line(blocker)
		}
		boxes := r.Boxes
		if r.Item.Part == "page" && !r.BoxesOnly && len(boxes) == 0 {
			boxes = o.movedBoxes[r.Item.Path]
		}
		for _, box := range boxes {
			line := pad + strings.Repeat("  ", box.Depth) + "[ ] " + oracleSingleLine(box.Text)
			if box.ID != "" {
				line += "  " + box.ID
			}
			o.line(line)
		}
		o.rows(r.Children, depth+2)
	}
}

func TestNowOracleRejectsDuplicate(t *testing.T) {
	document := []byte(`{"form":"list","groups":[
		{"state":"todo","role":"first","count":1,"subgroups":[{"kind":"topic","name":"roof","items":[
		{"item":{"id":"task-1","part":"page","path":"tasks/roofer.md"},"boxes_only":true,
		"open_boxes":[{"id":"task-1#^quote","text":"Compare quotes","depth":0}]}]}]},
		{"state":"waiting","role":"waiting","count":2,
		"subgroups":[{"kind":"owner","name":"owner","items":[{"item":{"id":"task-1","part":"page","path":"tasks/roofer.md","owner":["owner","partner"]},"title":"Choose the roofer"}]},
		{"kind":"owner","name":"partner","items":[{"item":{"id":"task-1","part":"page","path":"tasks/roofer.md","owner":["owner","partner"]},"title":"Choose the roofer"},
		{"item":{"id":"task-2","owner":["partner"]},"title":"Agree on the fence colour"}]}]}]}`)
	const row = "  2026-11-10  roof  Choose the roofer  task-1\n"
	const checkbox = "      [ ] Compare quotes  task-1#^quote\n"
	const heading = "owner partner (1)\n"
	const text = "waiting (2)\nowner owner, partner (1)\n" + row + checkbox +
		heading + "  2026-11-10  fence  Agree on the fence colour  task-2\n"
	checkNowOracle(t, nowGoldenOutput{stdout: text}, document)
	for _, edit := range []struct{ name, text string }{
		{"duplicate main row", strings.Replace(text, row+checkbox, row+checkbox+row, 1)},
		{"duplicate heading", strings.Replace(text, heading, heading+heading, 1)},
		{"extra trailing row", text + row},
		{"malformed main row", strings.Replace(text, heading, "  malformed row\n"+heading, 1)},
		{"changed checkbox id", strings.Replace(text, "task-1#^quote", "task-1#^wrong", 1)},
	} {
		t.Run(edit.name, func(t *testing.T) {
			if problems := nowOracleProblems(t, nowGoldenOutput{stdout: edit.text}, document); len(problems) == 0 {
				t.Fatalf("oracle accepted %s", edit.name)
			}
		})
	}
	t.Run("changed page path", func(t *testing.T) {
		const fixture = "testdata/now-golden/gaps/marks/now-home"
		document, err := os.ReadFile(fixture + ".json")
		if err != nil {
			t.Fatal(err)
		}
		text, err := os.ReadFile(fixture + ".txt")
		if err != nil {
			t.Fatal(err)
		}
		stdout, hasStdout := strings.CutPrefix(string(text), "#### stdout\n")
		stdout, _, hasStderr := strings.Cut(stdout, "#### stderr\n")
		const path = "devices/Pump valve.md"
		if !hasStdout || !hasStderr || !strings.Contains(stdout, path) {
			t.Fatalf("fixture stdout lacks %q", path)
		}
		checkNowOracle(t, nowGoldenOutput{stdout: stdout}, document)
		got := nowGoldenOutput{stdout: strings.Replace(stdout, path, "devices/wrong.md", 1)}
		if problems := nowOracleProblems(t, got, document); len(problems) == 0 {
			t.Fatal("oracle accepted a changed page path")
		}
	})
	t.Run("changed amendment target", func(t *testing.T) {
		const target = "20261120-090000-0-0001"
		const amendment = "20261120-090000-0-0002"
		dir := storeIn(t, map[string]string{
			settingsFile:       smallStore[settingsFile],
			"lists/area.md":    smallStore["lists/area.md"],
			recPath(target):    recText(target, "decision", "topic: network", "Set the schedule."+sections),
			recPath(amendment): recText(amendment, "decision", "topic: storage\namends: "+target, "Set the storage schedule."+sections),
		})
		nowGoldenEnv(t, dir)
		document := nowGoldenTopicJSON(t, dir, "storage")
		got := nowGoldenCapture(t, dir, []string{"storage"})
		checkNowOracle(t, got, document)
		const detail = "(amends " + target + ")"
		if !strings.Contains(got.stdout, detail) {
			t.Fatalf("fixture lacks %q", detail)
		}
		got.stdout = strings.Replace(got.stdout, detail, "(amends "+amendment+")", 1)
		if problems := nowOracleProblems(t, got, document); len(problems) == 0 {
			t.Fatal("oracle accepted a changed amendment target")
		}
	})
}

func TestNowOraclePageTitleMatchesDate(t *testing.T) {
	document := []byte(`{"form":"list","groups":[{"state":"todo","role":"first","subgroups":[
		{"kind":"topic","name":"power","items":[{"item":{"id":"page-1","part":"page",
		"path":"Projects/ups-replacement.md","date":"2026-11-01"},"title":"2026-11-01",
		"boxes_only":true,"open_boxes":[{"text":"Compare two models"}]}]}]}]}`)
	const text = "todo (0)\ntopic power (0)\n" +
		"  2026-11-01  Projects/ups-replacement.md  page-1\n" +
		"      2026-11-01\n" +
		"      [ ] Compare two models\n"
	checkNowOracle(t, nowGoldenOutput{stdout: text}, document)
	t.Run("path without id", func(t *testing.T) {
		const path = "Projects/ups-replacement.md"
		noIDDocument := bytes.Replace(document, []byte(`"id":"page-1",`), nil, 1)
		stdout := strings.Replace(text, path+"  page-1", "[test]  "+path, 1)
		checkNowOracle(t, nowGoldenOutput{stdout: stdout}, noIDDocument)
		got := nowGoldenOutput{stdout: strings.Replace(stdout, path, "Other  "+path, 1)}
		if problems := nowOracleProblems(t, got, noIDDocument); len(problems) == 0 {
			t.Fatal("oracle accepted a changed page path without an ID")
		}
	})
}

func (o *nowOracle) owners(subs []nowOracleSub) {
	var names []string
	rows := map[string][]nowOracleRow{}
	nested := map[string]map[string][]nowOracleRow{}
	seen := map[string]bool{}
	var collect func([]nowOracleRow, string, string)
	collect = func(items []nowOracleRow, parent, parentGroup string) {
		for _, r := range items {
			owners := slices.Clone(r.Item.Owner)
			slices.Sort(owners)
			name := "owner " + strings.Join(slices.Compact(owners), ", ")
			if nested[name] == nil {
				names = append(names, name)
				nested[name] = map[string][]nowOracleRow{}
			}
			key := r.Item.ID
			if key == "" {
				key = r.Item.Path
			}
			if !seen[key] {
				seen[key] = true
				if name == parentGroup && parent != "" {
					nested[name][parent] = append(nested[name][parent], r)
				} else {
					rows[name] = append(rows[name], r)
				}
			}
			collect(r.Children, key, name)
		}
	}
	for _, s := range subs {
		if s.Kind != "owner" {
			break
		}
		collect(s.Items, "", "")
	}
	var attach func(string, []nowOracleRow)
	attach = func(name string, items []nowOracleRow) {
		for i := range items {
			key := items[i].Item.ID
			if key == "" {
				key = items[i].Item.Path
			}
			items[i].Children = nested[name][key]
			attach(name, items[i].Children)
		}
	}
	for _, name := range names {
		attach(name, rows[name])
		o.group(name, rows[name])
	}
}

func TestNowTerminalList(t *testing.T) {
	row := nowRow{
		ID: "20261120-090000-nas-0a01", Date: "2026-11-20", Title: strings.Repeat("門é ", 36),
		Task: true, Own: true, BlockedBy: strings.Repeat("b", 90),
	}
	view := nowList{Groups: []nowGroup{{State: "monitoring", Role: "monitoring", Count: 1, Rows: []nowRow{row}}}}
	checkNowTerminal(t, "monitoring (1)", "  2026-11-20", "      blocked by "+row.BlockedBy, false, func(w io.Writer) {
		renderNowListText(w, view)
	})
}

func TestNowTerminalTopic(t *testing.T) {
	row := nowRow{ID: "20261120-090000-nas-0a01", Date: "2026-11-20", Title: strings.Repeat("門e\u0301 ", 42) + "off\tsite."}
	for _, tc := range []struct {
		name              string
		statement         string
		detailOnlyWhenCut bool
	}{
		{"distinct statement", strings.Repeat("Rules apply. ", 12) + "End.", false},
		{"statement equals title", row.Title, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			view := nowTopic{
				Node:      nowNode{Name: "home", Description: "The house.", Closed: true},
				Decisions: []nowDecision{{Row: row, Statement: tc.statement}},
				Page:      nowPage{Kind: "none"},
			}
			checkNowTerminal(t, "Decisions in force (1)", "  2026-11-20", "      "+tc.statement, tc.detailOnlyWhenCut, func(w io.Writer) {
				renderNowTopicText(w, view, 25000, func(string, ...any) {})
			})
		})
	}
}

func checkNowTerminal(t *testing.T, heading, rowPrefix, detail string, detailOnlyWhenCut bool, render func(io.Writer)) {
	t.Helper()
	old := streams
	t.Cleanup(func() { streams = old })
	var plain bytes.Buffer
	render(&plain)
	var main string
	for line := range strings.Lines(plain.String()) {
		if strings.HasPrefix(line, rowPrefix) {
			main = strings.TrimSuffix(line, "\n")
			break
		}
	}
	if !strings.HasSuffix(main, "20261120-090000-nas-0a01") || strings.Contains(plain.String(), "\x1b") {
		t.Fatalf("plain layout lost the full main line or added styling: %q", plain.String())
	}
	detailLine := "\n" + detail + "\n"
	if wantDetail := !detailOnlyWhenCut; strings.Contains(plain.String(), detailLine) != wantDetail {
		t.Errorf("plain layout detail present, want %t: %q", wantDetail, plain.String())
	}
	fittingWidth := cutCells(main) + 1
	for _, width := range []int{40, 80, fittingWidth} {
		for _, bold := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d/bold=%t", width, bold), func(t *testing.T) {
				var out bytes.Buffer
				streams = []stream{{w: &out, l: layout{on: true, width: width, bold: bold}}}
				render(&out)
				got := out.String()
				wantMain, _ := cut(main, width-1)
				rowCut := width < fittingWidth
				if strings.HasSuffix(wantMain, "...") != rowCut || !strings.Contains(got, "\n"+wantMain+"\n") {
					t.Errorf("main line at width %d, want %q: %q", width, wantMain, got)
				}
				plainHeading, styledHeading := heading+"\n", "\x1b[1m"+heading+"\x1b[0m\n"
				if (bold && !strings.Contains(got, styledHeading)) || (!bold && (!strings.Contains(got, plainHeading) || strings.Contains(got, "\x1b"))) {
					t.Errorf("heading with bold=%t: %q", bold, got)
				}
				if wantDetail := !detailOnlyWhenCut || rowCut; strings.Contains(got, detailLine) != wantDetail {
					t.Errorf("full detail at width %d present, want %t: %q", width, wantDetail, got)
				}
			})
		}
	}
}
