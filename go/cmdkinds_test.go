package main

import (
	"strings"
	"testing"
)

// kindsOf prints kinds for a store made of these files.
func kindsOf(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := storeIn(t, files)
	s := loadSettings()
	ls, ps := loadLists(s)
	var b strings.Builder
	printKinds(&b, &Store{Root: dir, Settings: s, Lists: ls, Problems: append(s.Problems, ps...)})
	return b.String()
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
		`  log       folder Logs/, new pages {title}.md; topic optional; id frontmatter; date field a-very-long-field-name`,
		`            template: _meta/log.md`,
		`            entries up to "## Old": ### {date} {title}`,
		`            entries in the whole body: - {time} {title}`,
		`            checkboxes under: "## Steps", "## Later"`,
		`  a-very-long-field-name  date, required`,
		`  room                    list, required, pending "?": no values (lists/room.md)`,
		`Tree: area (lists/area.md is missing): no values`,
		`  open: open-now, monitoring · closed-done: done`,
		`  monitoring needs recheck, the day to look again (choose one when none is given).`,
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
