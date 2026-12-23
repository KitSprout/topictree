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
		ID: nowTestID, Date: "2026-11-20", Title: strings.Repeat("門é ", 36),
		Task: true, Own: true, BlockedBy: strings.Repeat("b", 90),
	}
	view := nowList{Groups: []nowGroup{{State: "monitoring", Role: "monitoring", Count: 1, Rows: []nowRow{row}}}}
	checkNowTerminal(t, "monitoring (1)", "  2026-11-20  (no topic)  ", "      ", "      blocked by "+row.BlockedBy, false, func(w io.Writer) {
		renderNowListText(w, view)
	})
}

func TestNowTerminalTopic(t *testing.T) {
	row := nowRow{ID: nowTestID, Date: "2026-11-20", Title: strings.Repeat("門e\u0301 ", 42) + "off\tsite."}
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
			checkNowTerminal(t, "Decisions in force (1)", "  2026-11-20  ", "      ", "      "+tc.statement, tc.detailOnlyWhenCut, func(w io.Writer) {
				renderNowTopicText(w, view, 25000, func(string, ...any) {})
			})
		})
	}
}

const nowTestID = "20261120-090000-nas-0a01"

// wantNowRow is the rule for a row on a terminal, written out from the cell
// counts: the lines of the row at a width, and whether the title was cut.
func wantNowRow(width int, prefix, title, marks, id, next string) (lines []string, titleCut bool) {
	lim := width - 1
	tabs := func(s string) string { return strings.ReplaceAll(s, "\t", " ") }
	prefix, title, marks, id, next = tabs(prefix), tabs(title), tabs(marks), tabs(id), tabs(next)
	tail := id
	if marks != "" {
		tail = marks + "  " + id
	}
	one := strings.TrimRight(prefix+title+"  "+tail, " ")
	if title == "" {
		one = prefix + tail
	}
	if cutCells(one) <= lim {
		return []string{one}, false
	}
	if room := lim - cutCells(prefix) - 2 - cutCells(tail); title != "" && room >= minTitleCells {
		t, c := cut(title, room)
		return []string{prefix + t + "  " + tail}, c
	}
	if cutCells(next+tail) <= lim || marks == "" {
		first, c := cut(strings.TrimRight(prefix+title, " "), lim)
		return []string{first, next + tail}, c
	}
	// The marks do not fit with the id: they stay beside a title where both fit
	// whole, else they go above the id.
	if row := prefix + joinGap(title, marks); cutCells(row) <= lim {
		return []string{row, next + id}, false
	}
	lines, titleCut = wantNowRow(width, prefix, title, "", strings.Repeat("i", width), next)
	return append(append(lines[:1], wantMarkLines(lim, marks, next)...), next+id), titleCut
}

// wantMarkLines are the lines of marks above an id: as many to a line as fit.
func wantMarkLines(lim int, marks, next string) (lines []string) {
	for _, m := range strings.Split(marks, "  ") {
		m, _ = cut(next+m, lim)
		if n := len(lines) - 1; n >= 0 && cutCells(lines[n]+"  "+strings.TrimPrefix(m, next)) <= lim {
			lines[n] += "  " + strings.TrimPrefix(m, next)
			continue
		}
		lines = append(lines, m)
	}
	return lines
}

func checkNowTerminal(t *testing.T, heading, titlePrefix, next, detail string, detailOnlyWhenCut bool, render func(io.Writer)) {
	t.Helper()
	old := streams
	t.Cleanup(func() { streams = old })
	var plain bytes.Buffer
	render(&plain)
	var main string
	for line := range strings.Lines(plain.String()) {
		if strings.HasPrefix(line, titlePrefix) {
			main = strings.TrimSuffix(line, "\n")
			break
		}
	}
	if !strings.HasSuffix(main, nowTestID) || strings.Contains(plain.String(), "\x1b") {
		t.Fatalf("plain layout lost the full main line or added styling: %q", plain.String())
	}
	title := strings.TrimSuffix(strings.TrimPrefix(main, titlePrefix), "  "+nowTestID)
	detailLine := "\n" + detail + "\n"
	if wantDetail := !detailOnlyWhenCut; strings.Contains(plain.String(), detailLine) != wantDetail {
		t.Errorf("plain layout detail present, want %t: %q", wantDetail, plain.String())
	}
	fittingWidth := cutCells(main) + 1
	switchWidth := cutCells(titlePrefix) + minTitleCells + 2 + cutCells(nowTestID) + 1
	for _, width := range []int{40, 80, switchWidth, switchWidth - 1, fittingWidth, fittingWidth - 1} {
		for _, bold := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d/bold=%t", width, bold), func(t *testing.T) {
				var out bytes.Buffer
				streams = []stream{{w: &out, l: layout{on: true, width: width, bold: bold}}}
				render(&out)
				got := out.String()
				want, rowCut := wantNowRow(width, titlePrefix, title, "", nowTestID, next)
				if !strings.Contains(got, "\n"+strings.Join(want, "\n")+"\n") {
					t.Errorf("row at width %d, want %q: %q", width, want, got)
				}
				for _, line := range want {
					if cutCells(line) > width-1 {
						t.Errorf("row line wider than the window at width %d: %q", width, line)
					}
				}
				if rowCut != (width < fittingWidth) {
					t.Errorf("cut flag at width %d: %v", width, rowCut)
				}
				if width == switchWidth && len(want) != 1 || width == switchWidth-1 && len(want) != 2 {
					t.Errorf("lines at width %d: %q", width, want)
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

// nowTestRow gives rows distinct ids of one length.
func nowTestRow(n int, title string) nowRow {
	return nowRow{
		ID: fmt.Sprintf("20261120-09000%d-nas-0a0%d", n, n), Date: "2026-11-20", Title: title,
		Task: true, Own: true,
	}
}

// TestNowTerminalRows: a row keeps its marks and its id at every depth, at
// the widths around the switch to two lines, and a row whose marks and id do
// not fit on one line has the marks above the id.
func TestNowTerminalRows(t *testing.T) {
	old := streams
	t.Cleanup(func() { streams = old })
	long := strings.TrimSpace(strings.Repeat("門é ", 30))
	top := nowTestRow(1, long)
	top.Test = true
	child := nowTestRow(2, long)
	child.Closed = true
	grand := nowTestRow(3, long)
	grand.Test, grand.Closed = true, true
	grand.Recheck, grand.RecheckDue = "2026-12-01 "+strings.Repeat("w", 30), true
	short := nowTestRow(4, "short")
	short.Closed = true
	child.Children = []nowRow{grand}
	top.Children = []nowRow{child}
	view := nowList{Groups: []nowGroup{{State: "monitoring", Role: "monitoring", Count: 2, Rows: []nowRow{top, short}}}}
	type want struct {
		row                 nowRow
		depth               int
		title, marks, topic string
	}
	rows := []want{
		{top, 0, long, "[test]", ""},
		{child, 1, long, "[closed]", ""},
		{grand, 2, long, "[test]  [closed]  [recheck " + grand.Recheck + ", due]", ""},
		{short, 0, "short", "[closed]", ""},
	}
	var plain bytes.Buffer
	renderNowListText(&plain, view)
	for _, w := range rows {
		pad := strings.Repeat("  ", w.depth+1)
		prefix := pad + "2026-11-20  (no topic)  "
		next := pad + "    "
		cases := []int{40, 80}
		tail := w.marks + "  " + w.row.ID
		switchWidth := cutCells(prefix) + minTitleCells + 2 + cutCells(tail) + 1
		cases = append(cases, switchWidth, switchWidth-1, cutCells(prefix)+cutCells(w.title)+2+cutCells(tail)+1, 60)
		for _, width := range cases {
			t.Run(fmt.Sprintf("%s/%d", w.row.ID, width), func(t *testing.T) {
				var out bytes.Buffer
				streams = []stream{{w: &out, l: layout{on: true, width: width}}}
				renderNowListText(&out, view)
				lines, _ := wantNowRow(width, prefix, w.title, w.marks, w.row.ID, next)
				if !strings.Contains(out.String(), "\n"+strings.Join(lines, "\n")+"\n") {
					t.Errorf("row at width %d, want %q: %q", width, lines, out.String())
				}
				if !strings.Contains(out.String(), w.row.ID) {
					t.Errorf("id lost at width %d: %q", width, out.String())
				}
				for _, line := range lines {
					if cutCells(line) > width-1 {
						t.Errorf("line wider than the window at width %d: %q", width, line)
					}
				}
				if w.title == long && (width == switchWidth && len(lines) != 1 || width == switchWidth-1 && len(lines) != 2 && cutCells(next+tail) <= width-1) {
					t.Errorf("lines at width %d: %q", width, lines)
				}
			})
		}
	}
	// A row with three marks wide enough that marks and id do not fit on one
	// line: at width 60 the id is alone on the last.
	var out bytes.Buffer
	streams = []stream{{w: &out, l: layout{on: true, width: 60}}}
	renderNowListText(&out, view)
	if !strings.Contains(out.String(), "\n          "+grand.ID+"\n") {
		t.Errorf("a row whose marks and id do not fit keeps its id alone on its line: %q", out.String())
	}
	// Off a terminal the row is the old plain line, byte for byte.
	for _, w := range rows {
		pad := strings.Repeat("  ", w.depth+1)
		old := pad + "2026-11-20  (no topic)  " + w.title + "  " + w.marks + "  " + w.row.ID
		if !strings.Contains(plain.String(), "\n"+old+"\n") {
			t.Errorf("plain line moved, want %q: %q", old, plain.String())
		}
	}
}

// TestNowTerminalStatement: a decision whose statement is its title gets the
// statement line only when its title was cut, after the line with its id.
func TestNowTerminalStatement(t *testing.T) {
	old := streams
	t.Cleanup(func() { streams = old })
	render := func(width int, row nowRow) string {
		var out bytes.Buffer
		streams = []stream{{w: &out, l: layout{on: true, width: width}}}
		view := nowTopic{
			Node:      nowNode{Name: "home", Description: "The house."},
			Decisions: []nowDecision{{Row: row, Statement: row.Title}},
			Page:      nowPage{Kind: "none"},
		}
		renderNowTopicText(&out, view, 25000, func(string, ...any) {})
		return out.String()
	}
	prefix := "  2026-11-20  "
	// The title fits, its id does not: the id moves, nothing is cut, no
	// statement line.
	short := nowTestRow(1, "A decision of twenty ch")
	// Its room on the line would be 10 cells, below minTitleCells, and the
	// whole title is shorter than the window.
	width := cutCells(prefix) + cutCells(short.Title) + 14
	if room := width - 1 - cutCells(prefix) - 2 - cutCells(short.ID); room >= minTitleCells || cutCells(prefix+short.Title) > width-1 {
		t.Fatalf("test setup: room %d at width %d", room, width)
	}
	got := render(width, short)
	if want := "\n" + prefix + short.Title + "\n      " + short.ID + "\n"; !strings.Contains(got, want) || strings.Contains(got, "      "+short.Title+"\n") {
		t.Errorf("a title that fits whose id moved, at width %d: %q", width, got)
	}
	// A title that is cut: the line with the id, then the statement line.
	long := nowTestRow(2, strings.Repeat("Rule one applies. ", 8)+"End.")
	for _, width := range []int{40, 60, 80} {
		lines, cutDone := wantNowRow(width, prefix, long.Title, "", long.ID, "      ")
		got := render(width, long)
		want := "\n" + strings.Join(lines, "\n") + "\n      " + long.Title + "\n"
		if !cutDone || !strings.Contains(got, want) {
			t.Errorf("a cut title at width %d, want %q: %q", width, want, got)
		}
	}
}

// TestNowTerminalStatementMarksAbove: when the marks and id are too wide for
// one line, the statement line still follows only a title that was cut, and the
// mark is whole.
func TestNowTerminalStatementMarksAbove(t *testing.T) {
	old := streams
	t.Cleanup(func() { streams = old })
	prefix := "  2026-11-20  "
	next := "      "
	marks := "[newer than the page]"
	render := func(width int, row nowRow) string {
		var out bytes.Buffer
		streams = []stream{{w: &out, l: layout{on: true, width: width}}}
		view := nowTopic{
			Node:      nowNode{Name: "home", Description: "The house."},
			Decisions: []nowDecision{{Row: row, Statement: row.Title, NewerThanPage: true}},
			Page:      nowPage{Kind: "none"},
		}
		renderNowTopicText(&out, view, 25000, func(string, ...any) {})
		return out.String()
	}
	for _, tc := range []struct {
		name  string
		title string
		cut   bool
	}{
		{"whole title", "A deci", false},
		{"cut title", "A decision whose title is cut", true},
	} {
		row := nowTestRow(1, tc.title)
		tail := marks + "  " + row.ID
		// A width where the mark and id do not fit on one line, nor the title
		// and the mark on the first.
		width := cutCells(prefix+"A deci  "+marks) - 6 + 1
		if cutCells(next+tail) <= width-1 || width-1-cutCells(prefix)-2-cutCells(tail) >= minTitleCells || cutCells(prefix+row.Title+"  "+marks) <= width-1 {
			t.Fatalf("%s: test setup at width %d", tc.name, width)
		}
		got := render(width, row)
		if !strings.Contains(got, "\n"+next+marks+"\n"+next+row.ID+"\n") {
			t.Errorf("%s at width %d: the mark is not whole above the id: %q", tc.name, width, got)
		}
		if has := strings.Contains(got, "\n"+next+row.Title+"\n"); has != tc.cut {
			t.Errorf("%s at width %d: statement line present %v, want %v: %q", tc.name, width, has, tc.cut, got)
		}
	}
}

// TestNowTerminalPageBudget: the page budget counts the plain line, so a
// terminal that moves ids to lines of their own, or cuts titles, shows the
// page whole at the same budget as plain output does.
func TestNowTerminalPageBudget(t *testing.T) {
	old := streams
	t.Cleanup(func() { streams = old })
	row := nowTestRow(1, strings.Repeat("Rule one applies. ", 6)+"End.")
	pageText := "# home\n\n## Overview\n" + strings.Repeat("Some text.\n", 40) + "\n## Rules and limits\nA rule.\n\n## Pitfalls\nA pitfall.\n"
	view := nowTopic{
		Node:      nowNode{Name: "home", Description: "The house."},
		Decisions: []nowDecision{{Row: row, Statement: row.Title}},
		Page:      nowPage{Kind: "shown", Abs: "~/pages/home.md", Text: pageText},
	}
	render := func(width, budget int) string {
		var out bytes.Buffer
		if width == 0 {
			streams = []stream{{w: &out}}
		} else {
			streams = []stream{{w: &out, l: layout{on: true, width: width}}}
		}
		renderNowTopicText(&out, view, budget, func(string, ...any) {})
		return out.String()
	}
	shown := func(s string) bool { return strings.Contains(s, "Some text.") }
	edge := 1
	for !shown(render(0, edge)) {
		edge++
	}
	for _, width := range []int{45, 60, 80} {
		if !shown(render(width, edge)) || shown(render(width, edge-1)) {
			t.Errorf("page budget at width %d differs from plain, plain edge %d", width, edge)
		}
	}
}
