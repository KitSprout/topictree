package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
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
	}
	Title, Serial string
	BoxesOnly     bool `json:"boxes_only"`
	Children      []nowOracleRow
}

type nowOracleSub struct {
	Kind, Name string
	Items      []nowOracleRow
}

func checkNowOracle(t *testing.T, got nowGoldenOutput, document []byte) {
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
		OpenTasks          struct {
			Records, Pages []nowOracleRow
		} `json:"open_tasks"`
	}
	if err := json.Unmarshal(document, &doc); err != nil {
		t.Fatal(err)
	}
	o := nowOracle{t: t, lines: strings.Split(nowOracleStdout(got), "\n")}
	if doc.Form == "topic" {
		o.section("Decisions in force", doc.Decisions)
		open := append(doc.OpenTasks.Records, doc.OpenTasks.Pages...)
		o.heading("Open tasks", nowOracleCount(open), len(open) == 0)
		o.rows(open, 2)
		o.section("Pages to review", doc.Reviews)
		return
	}
	for _, g := range doc.Groups {
		count := g.Count
		if g.Role == "first" {
			count = 0
			for _, sub := range g.Subgroups {
				count += nowOracleCount(sub.Items)
			}
		}
		if g.Role == "deferred" && len(g.Subgroups) == 0 {
			o.line(fmt.Sprintf("deferred (%d): topictree find --state deferred", count))
			continue
		}
		o.heading(g.State, count, false)
		for i, sub := range g.Subgroups {
			switch sub.Kind {
			case "topic":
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
	t     *testing.T
	lines []string
}

func (o *nowOracle) next(find func(string) bool) (string, bool) {
	for i, line := range o.lines {
		if find(line) {
			o.lines = o.lines[i+1:]
			return line, true
		}
	}
	return "", false
}

func (o *nowOracle) line(want string) {
	if _, ok := o.next(func(line string) bool { return line == want }); !ok {
		o.t.Errorf("missing line in order: %q", want)
	}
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

func (o *nowOracle) rows(rows []nowOracleRow, depth int) {
	for _, r := range rows {
		handle := r.Item.ID
		if handle == "" {
			handle = r.Item.Path
		}
		if handle == "" {
			handle = "(no id)"
		}
		line, ok := o.next(func(line string) bool {
			return len(indentOf(line)) == depth && strings.HasSuffix(line, "  "+handle)
		})
		if !ok {
			o.t.Errorf("missing main line at indent %d ending in %q", depth, handle)
			continue
		}
		fields := strings.Split(strings.TrimSpace(line), "  ")
		if r.Item.Date != "" && !slices.Contains(fields, r.Item.Date) {
			o.t.Errorf("main line lacks date %q: %q", r.Item.Date, line)
		}
		if r.Serial != "" && !slices.Contains(strings.Fields(line), r.Serial) {
			o.t.Errorf("main line lacks serial %q: %q", r.Serial, line)
		}
		title := strings.TrimSpace(strings.ReplaceAll(shownText(r.Title), "\n", " "))
		if title != "" && !strings.Contains(line, title) {
			// A page's path can occupy the title field. A distinct title
			// still follows on an indented detail line.
			detail := strings.Repeat(" ", depth+4) + title
			if r.Item.Part != "page" || len(o.lines) == 0 || o.lines[0] != detail {
				o.t.Errorf("row lacks title %q: %q", title, line)
			}
		}
		o.rows(r.Children, depth+2)
	}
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
	checkNowTerminal(t, "monitoring (1)", "  2026-11-20", "      blocked by "+row.BlockedBy, func(w io.Writer) {
		renderNowListText(w, view)
	})
}

func TestNowTerminalTopic(t *testing.T) {
	row := nowRow{ID: "20261120-090000-nas-0a01", Date: "2026-11-20", Title: strings.Repeat("門e\u0301 ", 42)}
	statement := strings.Repeat("Rules apply. ", 12) + "End."
	view := nowTopic{
		Node:      nowNode{Name: "home", Description: "The house.", Closed: true},
		Decisions: []nowDecision{{Row: row, Statement: statement}},
		Page:      nowPage{Kind: "none"},
	}
	checkNowTerminal(t, "Decisions in force (1)", "  2026-11-20", "      "+statement, func(w io.Writer) {
		renderNowTopicText(w, view, 25000, func(string, ...any) {})
	})
}

func checkNowTerminal(t *testing.T, heading, rowPrefix, detail string, render func(io.Writer)) {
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
	for _, width := range []int{40, 80} {
		for _, bold := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d/bold=%t", width, bold), func(t *testing.T) {
				var out bytes.Buffer
				streams = []stream{{w: &out, l: layout{on: true, width: width, bold: bold}}}
				render(&out)
				got := out.String()
				wantMain := cut(main, width-1)
				if !strings.HasSuffix(wantMain, "...") || !strings.Contains(got, "\n"+wantMain+"\n") {
					t.Errorf("main line was not cut to width %d: %q", width, got)
				}
				plainHeading, styledHeading := heading+"\n", "\x1b[1m"+heading+"\x1b[0m\n"
				if (bold && !strings.Contains(got, styledHeading)) || (!bold && (!strings.Contains(got, plainHeading) || strings.Contains(got, "\x1b"))) {
					t.Errorf("heading with bold=%t: %q", bold, got)
				}
				if !strings.Contains(got, "\n"+detail+"\n") {
					t.Errorf("detail was cut or styled: %q", got)
				}
			})
		}
	}
}
