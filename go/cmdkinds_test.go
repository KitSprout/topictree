package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// kindsOf prints kinds for a store made of these files.
func kindsOf(t *testing.T, files map[string]string) string {
	t.Helper()
	return settingsWithLayout(t, files, layout{})
}

func settingsWithLayout(t *testing.T, files map[string]string, l layout) string {
	t.Helper()
	dir := storeIn(t, files)
	s := loadSettings()
	ls, ps := loadLists(s)
	var b strings.Builder
	oldStreams := streams
	streams = []stream{{w: &b, l: l}}
	t.Cleanup(func() { streams = oldStreams })
	printKinds(&b, &Store{Root: dir, Settings: s, Lists: ls, Problems: append(s.Problems, ps...)})
	return b.String()
}

func TestSettingsSectionsAndDefaults(t *testing.T) {
	out := kindsOf(t, map[string]string{settingsFile: head + `format: 3
about:
  - A place for shared work.
paths:
  '記録/': {kind: record}
  'notes/': {kind: asset, write: append, route: ask}
`})
	sections := strings.Split(strings.TrimRight(out, "\n"), "\n\n")
	if len(sections) != 9 {
		t.Errorf("got %d sections, want 9", len(sections))
	}
	for i, prefix := range []string{"Store ", "About this store", "Rules for assistants", "Record kinds", "Page kinds", "Fields", "Tree", "States", "Folders"} {
		if i >= len(sections) || !strings.HasPrefix(sections[i], prefix) {
			t.Errorf("section %d should start with %q", i+1, prefix)
		}
	}
	for _, omitted := range []string{"skills: skills", "skill: shared", "reminders: {topic_page: true}", "(the kind's default)", "(no route written)", " · ", " → "} {
		if strings.Contains(out, omitted) {
			t.Errorf("settings still prints %q", omitted)
		}
	}
	for _, rule := range assistantRules() {
		wantLines(t, out, "  "+rule)
	}
	wantLines(t, out, "  Which state: someone on the owner list must answer or decide, or another item must finish -> waiting;")
	if _, folders, ok := strings.Cut(out, "\nFolders\n"); ok {
		var rows []string
		for _, row := range strings.Split(folders, "\n") {
			if !strings.HasPrefix(row, "    ") {
				rows = append(rows, row)
			}
		}
		for i, fields := range [][]string{{"folder", "kind", "write", "route"}, {"記録/", "record", "add-only", "main"}, {"notes/", "asset", "append", "ask"}} {
			if i >= len(rows) {
				t.Fatalf("missing folder row %d", i)
			}
			for j, field := range fields {
				start := strings.Index(rows[i], field)
				header := strings.Index(rows[0], []string{"folder", "kind", "write", "route"}[j])
				if start < 0 || header < 0 || cells(rows[i][:start]) != cells(rows[0][:header]) {
					t.Errorf("column %d misaligned in row %q under %q", j+1, rows[i], rows[0])
				}
			}
		}
	} else {
		t.Error("missing Folders heading on its own line")
	}
}

func TestSettingsNonDefaults(t *testing.T) {
	out := kindsOf(t, map[string]string{settingsFile: head + `format: 3
skills: policies
skill: own
reminders: {topic_page: false}
refuse: {secrets: false}
paths:
  topictree.yaml: {route: pr}
`})
	wantLines(t, out, "skills: policies", "skill: own", "reminders: {topic_page: false}",
		"Refusals (from its settings):", "  keys and passwords let through; personal data let through.",
		"  topictree.yaml               pr",
		"    TopicTree's own settings: a change goes by a pull request, or the user's own commit")
}

// The settings file's row says, for each route it can show, how a change goes.
func TestSettingsFileRowRoutes(t *testing.T) {
	for _, c := range []struct{ name, paths, route, detail string }{
		{"no route", "  'a/': {kind: page}\n  topictree.yaml: {write: edit}\n", "ask", "TopicTree's own settings: every change is a proposal the user confirms, or the user's own commit"},
		{"main becomes ask", "  topictree.yaml: {route: main}\n", "ask", "TopicTree's own settings: every change is a proposal the user confirms, or the user's own commit"},
		{"ask", "  topictree.yaml: {route: ask}\n", "ask", "TopicTree's own settings: every change is a proposal the user confirms, or the user's own commit"},
		{"pr", "  topictree.yaml: {route: pr}\n", "pr", "TopicTree's own settings: a change goes by a pull request, or the user's own commit"},
		{"default pr", "default_route: pr\npaths:\n  topictree.yaml: {write: edit}\n", "pr (default_route)", "TopicTree's own settings: a change goes by a pull request, or the user's own commit"},
		{"refused", "  topictree.yaml: {route: refused}\n", "refused", "TopicTree's own settings: TopicTree refuses every change; only the user's own commit can change it"},
		{"default refused", "default_route: refused\npaths:\n  topictree.yaml: {write: edit}\n", "refused (default_route)", "TopicTree's own settings: TopicTree refuses every change; only the user's own commit can change it"},
	} {
		t.Run(c.name, func(t *testing.T) {
			body := head + "format: 3\npaths:\n" + c.paths
			if strings.HasPrefix(c.paths, "default_route") {
				body = head + "format: 3\n" + c.paths
			}
			out := kindsOf(t, map[string]string{settingsFile: body})
			if !strings.Contains(out, "\n  topictree.yaml") {
				t.Fatalf("no row for the settings file:\n%s", out)
			}
			var row string
			for _, ln := range strings.Split(out, "\n") {
				if strings.HasPrefix(ln, "  topictree.yaml") {
					row = ln
				}
			}
			if f := strings.Fields(row); strings.Join(f[1:], " ") != c.route {
				t.Errorf("the row is %q, want the route %q", row, c.route)
			}
			if strings.Contains(row, "settings") {
				t.Errorf("the row names an invented kind: %q", row)
			}
			wantLines(t, out, "    "+c.detail)
		})
	}
}

// With no folder entries the Folders block has no header row.
func TestSettingsEmptyFolders(t *testing.T) {
	out := kindsOf(t, map[string]string{settingsFile: head + "format: 3\n"})
	if strings.Contains(out, "folder  kind") {
		t.Errorf("a header row stands over no rows:\n%s", out)
	}
	if !strings.Contains(out, "\nFolders\n  none\n") {
		t.Errorf("the empty Folders block does not read none:\n%s", out)
	}
}

func TestSettingsTerminalLayout(t *testing.T) {
	for _, width := range []int{40, 80, 120} {
		for _, bold := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d/bold=%t", width, bold), func(t *testing.T) {
				about := strings.Repeat("shared work ", 11) + "ends here."
				folder := strings.Repeat("資料", 24) + "/"
				out := settingsWithLayout(t, map[string]string{settingsFile: head + "format: 3\nabout:\n  - " + about + "\npaths:\n  '" + folder + "': {kind: record}\n"}, layout{on: true, width: width, bold: bold})
				for _, heading := range []string{"About this store (from its settings):", "Rules for assistants (every store):", "Folders"} {
					if bold {
						heading = "\x1b[1m" + heading + "\x1b[0m"
					}
					if !strings.Contains(out, "\n\n"+heading+"\n") {
						t.Errorf("missing heading %q", heading)
					}
				}
				if !bold && strings.Contains(out, "\x1b") {
					t.Error("escape in output with bold off")
				}
				for _, text := range []string{about, assistantRules()[0], stateRule[0]} {
					wrapped := wrap("  "+text, min(width, 100), 4)
					if !strings.Contains(out, "\n"+wrapped+"\n") {
						t.Errorf("missing wrapped prose %q", wrapped)
					}
				}
				cutFolder, _ := cut("  "+folder, width-1)
				if width < 100 && !strings.Contains(out, "\n"+cutFolder+"\n") {
					t.Error("long folder row not cut at width minus one")
				}
			})
		}
	}
}

func wantLines(t *testing.T, out string, lines ...string) {
	t.Helper()
	for _, l := range lines {
		if !strings.Contains("\n"+out, "\n"+l+"\n") {
			t.Errorf("kinds does not print the line\n  %s\nin\n%s", l, out)
		}
	}
}

// The forms of kinds' lines that the cases under tests/cases do not show.
func TestKindsLines(t *testing.T) {
	out := kindsOf(t, map[string]string{
		settingsFile: head + `format: 3
fields:
  a-very-long-field-name: {type: date, required: true}
  room: {type: list, required: true, pending: "?"}
kinds:
  log:
    path: "{title}.md"
    template: "_meta/log.md"
    date: a-very-long-field-name
    entries:
      - lower: "## Old"
        start: "### {date} {title}"
      - start: "- {time} {title}"
    checkboxes: ["## Steps", "## Later"]
states:
  - open-now: open
  - monitoring: open
  - done: closed-done
paths:
  'Logs/': {kind: log}
  'lists/': {kind: list}
`,
		"lists/room.md":  "# Room\n\nNo values yet.\n",
		"lists/owner.md": "- lead: The lead.\n- old-lead: Before. (retired)\n",
	})
	wantLines(t, out,
		`  log  folder Logs/, new pages {title}.md; topic optional; id frontmatter; date field a-very-long-field-name`,
		`       template: _meta/log.md`,
		`       entries up to "## Old": ### {date} {title}`,
		`       entries in the whole body: - {time} {title}`,
		`       checkboxes under: "## Steps", "## Later"`,
		`  a-very-long-field-name  date, required`,
		`  room                    list, required, pending "?": no values (lists/room.md)`,
		`Tree: area (lists/area.md is missing): no values`,
		`  open: open-now, monitoring; closed-done: done`,
		`  Needs: open-now (none), monitoring (recheck), done (none)`,
		`  Owner values (lists/owner.md): lead, old-lead (retired)`,
	)
	for _, not := range []string{"Which state:", "Dropped for a stated time", "waiting needs"} {
		if strings.Contains(out, not) {
			t.Errorf("a store without the default states does not get their rule (%q):\n%s", not, out)
		}
	}
}

func TestKindsDetailAndEmptyTree(t *testing.T) {
	out := kindsOf(t, map[string]string{
		settingsFile:     head + "format: 3\ndetail: true\ntree: {levels: [group, part]}\npaths:\n  'records/': {kind: record}\n  'lists/': {kind: list}\n",
		"lists/group.md": "Nothing here yet.\n",
	})
	wantLines(t, out,
		`  decision  topic, also, detail; replaces or amends; allow`,
		`            topictree add note --topic <t> [--also <t>,…] [--detail <d>,…]`,
		`  refile    ref: a decision or a note; topic, also, detail`,
		`Tree: group > part (lists/group.md): no values`,
		`  Owner values (lists/owner.md is missing): no values`,
	)
	if strings.Contains(out, "%!") {
		t.Errorf("a line is missing an argument:\n%s", out)
	}
}

func TestKindsZoneNotKnown(t *testing.T) {
	st := &Store{Root: "/x", Settings: defaultSettings(), Lists: &Lists{Tree: &ListFile{Path: "lists/area.md", Missing: true}, Owner: &ListFile{Path: "lists/owner.md", Missing: true}}}
	st.Settings.Zone, st.Settings.ZoneNote = "", "topictree.yaml names none"
	var b strings.Builder
	printKinds(&b, st)
	wantLines(t, b.String(), "Store /x: format 3, time zone not known (this machine's; topictree.yaml names none), prose en")
}

// help add <kind> pads its name column by cells (at least 8) and joins the
// state groups as settings does: ", " inside a group, "; " between groups.
func TestHelpAddKindColumnsAndStates(t *testing.T) {
	dir := storeIn(t, map[string]string{
		settingsFile: head + `format: 3
kinds:
  log:
    path: "{title}.md"
    entries:
      - start: "- {time} {title}"
  todo-list: {path: "T/{title}.md", checkboxes: ["## Steps"]}
paths:
  'Logs/': {kind: log}
  'tasks/': {kind: task}
`,
		"lists/owner.md": "- lead: The lead.\n",
	})
	s := loadSettings()
	ls, ps := loadLists(s)
	sto := &Store{Root: dir, Settings: s, Lists: ls, Problems: append(s.Problems, ps...)}
	var b strings.Builder
	if !printKindHelp(&b, layout{}, sto, "log") {
		t.Fatal("no log kind")
	}
	out := b.String()
	wantLines(t, out, `  log       folder Logs/, new pages {title}.md; topic optional; id frontmatter`)
	for _, line := range strings.Split(strings.TrimSuffix(out, "\n"), "\n")[1:] {
		if strings.HasPrefix(line, "  ") && !strings.HasPrefix(line, "  log ") && !strings.HasPrefix(line, "            ") && line != "" {
			t.Errorf("a continuation line is not under the second column: %q", line)
		}
	}
	// the task kind's states, as settings prints them
	b.Reset()
	if sto.Settings.TodoKind == "" {
		t.Fatal("no task kind in this store")
	}
	if !printKindHelp(&b, layout{}, sto, "task") {
		t.Fatal("no task kind")
	}
	plainTask := b.String()
	if strings.Contains(b.String(), " · ") {
		t.Errorf("state groups are joined with a dot:\n%s", b.String())
	}
	if !strings.Contains(b.String(), "; closed-done: ") || !strings.Contains(b.String(), "open: todo, waiting") {
		t.Errorf("state groups are not as settings joins them:\n%s", b.String())
	}
	// on a terminal the long lines wrap by cells, hanging under the second column
	for _, width := range []int{40, 80, 120} {
		b.Reset()
		if !printKindHelp(&b, layout{on: true, width: width}, sto, "task") {
			t.Fatal("no task kind")
		}
		for _, line := range strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n")[1:] {
			if cutCells(line) > min(width, 100) || strings.HasSuffix(line, " ") || strings.TrimSpace(line) == "" {
				t.Errorf("width %d: a bad line %q", width, line)
			}
		}
		if got := strings.Fields(b.String()); !slices.Equal(got, strings.Fields(plainTask)) {
			t.Errorf("width %d: the words differ from the plain block's", width)
		}
	}
}

// help add <kind> measures its columns and wraps by cells: a CJK folder name
// in the about text is two cells a character, and a name longer than 8 cells
// sets the second column's start, which every continuation line hangs under.
func TestHelpAddKindCJKTextAlignsByCells(t *testing.T) {
	dir := storeIn(t, map[string]string{
		settingsFile: head + `format: 3
kinds:
  journal-notes:
    path: "{title}.md"
    entries:
      - start: "- {time} {title}"
paths:
  'Logs/日記日記日記日記日記日記/': {kind: journal-notes}
  'tasks/': {kind: task}
`,
		"lists/owner.md": "- lead: The lead.\n",
	})
	s := loadSettings()
	ls, ps := loadLists(s)
	sto := &Store{Root: dir, Settings: s, Lists: ls, Problems: append(s.Problems, ps...)}
	const name = "journal-notes"
	var plain string
	for _, l := range []layout{{}, {on: true, width: 40}, {on: true, width: 80}} {
		var b strings.Builder
		if !printKindHelp(&b, l, sto, name) {
			t.Fatalf("no %s kind (problems %v)", name, sto.Problems)
		}
		if plain == "" {
			plain = b.String()
		} else if !slices.Equal(strings.Fields(b.String()), strings.Fields(plain)) {
			t.Errorf("layout %+v: the words differ from the plain block's", l)
		}
		lines := strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n")[1:]
		stacked := l.on && l.width < 60 // a narrow terminal stacks the about text under the name
		if len(lines) < 2 || (!stacked && !strings.HasPrefix(lines[0], "  "+name+"  ")) || !strings.Contains(b.String(), "日記") {
			t.Fatalf("layout %+v: unexpected rows:\n%s", l, b.String())
		}
		for _, line := range lines[1:] {
			if lead := len(line) - len(strings.TrimLeft(line, " ")); !stacked && lead != 2+len(name)+2 {
				t.Errorf("layout %+v: a continuation line is indented %d, want %d: %q", l, lead, 2+len(name)+2, line)
			}
		}
		for _, line := range lines {
			if l.on && cutCells(line) > min(l.width, 100) {
				t.Errorf("layout %+v: a line over its width in cells: %q", l, line)
			}
		}
	}
}

// help add <kind> shows a bidirectional control in a store's text escaped, as
// settings does.
func TestHelpAddKindEscapesBidiControls(t *testing.T) {
	dir := storeIn(t, map[string]string{
		settingsFile: head + `format: 3
kinds:
  journal-notes:
    path: "{title}.md"
    template: "tpl/a` + "\u202e" + `b.md"
    entries:
      - start: "- {time} {title}"
paths:
  'Logs/a` + "\u202e" + `b/': {kind: journal-notes}
  'tasks/': {kind: task}
`,
		"lists/owner.md": "- lead: The lead.\n",
	})
	s := loadSettings()
	ls, ps := loadLists(s)
	sto := &Store{Root: dir, Settings: s, Lists: ls, Problems: append(s.Problems, ps...)}
	var b strings.Builder
	if !printKindHelp(&b, layout{}, sto, "journal-notes") {
		t.Fatalf("no kind (problems %v)", sto.Problems)
	}
	out := b.String()
	if strings.ContainsRune(out, '\u202e') {
		t.Errorf("a bidirectional control reaches the output raw:\n%q", out)
	}
	if !strings.Contains(out, `\u202e`) {
		t.Errorf("the control is not shown escaped:\n%s", out)
	}
}

// The example of a page's check-in names the pages folder as a shell reads it:
// a folder with a space is quoted, with the topic's file name outside the quotes.
func TestSettingsPagesFolderExampleIsQuoted(t *testing.T) {
	for folder, want := range map[string]string{
		"pages/":    "topictree checkin pages/<topic>.md --why '<one line>'",
		"my pages/": "topictree checkin 'my pages/'<topic>.md --why '<one line>'",
	} {
		out := kindsOf(t, map[string]string{settingsFile: head + "format: 3\npaths:\n  '" + folder + "': {kind: page}\n"})
		if !strings.Contains(out, " "+want+"\n") {
			t.Errorf("settings does not print %q in\n%s", want, out)
		}
	}
}
