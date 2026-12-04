package main

import (
	"bufio"
	"os"
	"strings"
	"testing"
	"unicode/utf8"
)

// The parts of routes, proposals, scan and the hook that a case cannot hold
// exactly: the routes' table, the text a proposal's confirm command carries,
// the spans scan reports, the hook's reading of a shell command, the small
// JSON reader.

const routeYAML = `owners: [owner@example.com]
format: 3
paths:
  "records/": {kind: record}
  "lists/": {kind: list}
  "Guides/": {route: ask}
  "Guides/open/": {route: main}
  "Plans/": {route: pr}
  "Legal/": {route: refused}
  "Private/": {kind: excluded}
  "Private/shared/": {kind: excluded, route: ask}
  "Old/": {write: frozen}
  "Old/2020.md": {write: edit, route: main}
`

func TestPathRoute(t *testing.T) {
	s := load(t, routeYAML)
	for _, row := range []struct {
		path        string
		own         bool
		route, kind string
	}{
		{"Guides/howto.md", true, "ask", "route"},
		{"Guides/open/a.md", true, "main", "route"}, // the deepest entry applies
		{"Plans/roadmap.md", true, "pr", "route"},
		{"Legal/terms.md", true, "refused", "route"},
		{"Private/secret.md", false, "refused", "excluded"},
		{"Private/shared/a.md", false, "ask", "route"}, // an excluded entry that names a route
		{"Old/2019.md", true, "main", "route"},         // an archive folder without a route: a TopicTree path
		{"records/2026-11/16/x.md", true, "main", "route"},
		{"README.md", false, "", "route"}, // the store's own file: not routed
		{"topictree.yaml", true, "ask", "settings"},
		{"lists/room.md", true, "ask", "list"},
	} {
		if route, kind := s.pathRoute(row.path, row.own); route != row.route || kind != row.kind {
			t.Errorf("%s: route %q (%s), want %q (%s)", row.path, route, kind, row.route, row.kind)
		}
	}
	// default_route routes every path no entry covers, by path only; the
	// built-in ask of the settings and the list files gives way to a stricter one.
	d := load(t, routeYAML+"default_route: pr\n")
	for path, want := range map[string]string{"README.md": "pr", "records/x.md": "pr", "topictree.yaml": "pr", "lists/room.md": "pr", "Guides/howto.md": "ask"} {
		if route, _ := d.pathRoute(path, false); route != want {
			t.Errorf("default_route pr: %s goes to %q, want %q", path, route, want)
		}
	}
	if !s.archived("Old/2019.md") || s.archived("Old/2020.md") || s.archived("Guides/howto.md") {
		t.Errorf("archived: a folder's files are, a file with an entry of its own is not")
	}
}

func TestHolds(t *testing.T) {
	s := load(t, routeYAML)
	rt := &routing{sides: []*Settings{s}, own: func(string) bool { return true }}
	old := []byte("---\ntags: [old]\n---\n# 2019\n\nText.\n")
	for _, row := range []struct {
		name        string
		op          fileOp
		class, kind string
	}{
		{"a change on main", fileOp{path: "pages/ups.md", op: "change"}, "", ""},
		{"a delete takes operations", fileOp{path: "pages/ups.md", op: "delete"}, "ask", "operations"},
		{"a free delete does not", fileOp{path: "pages/ups.md", op: "delete", free: true}, "", ""},
		{"a move takes the strictest path", fileOp{path: "Guides/a.md", to: "Plans/a.md", op: "move"}, "pr", "route"},
		{"an archived body", fileOp{path: "Old/2019.md", op: "change", old: old, new: []byte(string(old) + "More.\n")}, "ask", "archive"},
		{"an archived file's labels", fileOp{path: "Old/2019.md", op: "change", old: old, new: []byte(strings.Replace(string(old), "[old]", "[old, kept]", 1))}, "", ""},
		{"an archived file normalized", fileOp{path: "Old/2019.md", op: "change", old: old, new: []byte("\xEF\xBB\xBF" + strings.ReplaceAll(string(old), "\n", "\r\n"))}, "", ""},
		{"an archived file deleted", fileOp{path: "Old/2019.md", op: "delete", old: old}, "ask", "archive-delete"},
		{"a file added to an archive", fileOp{path: "Old/2021.md", op: "add", new: old}, "", ""},
		{"a refused path", fileOp{path: "Legal/terms.md", op: "change"}, "refused", "route"},
	} {
		h := rt.holds(row.op)
		class, kind := "", ""
		if h != nil {
			class, kind = h.class, h.kind
		}
		if class != row.class || kind != row.kind {
			t.Errorf("%s: held as %q (%s), want %q (%s)", row.name, class, kind, row.class, row.kind)
		}
	}
	// Several files: refused, then pr, then ask.
	if h := rt.strictest([]fileOp{{path: "Guides/a.md", op: "change"}, {path: "Legal/a.md", op: "change"}, {path: "Plans/a.md", op: "change"}}); h == nil || h.class != "refused" {
		t.Errorf("strictest: %+v, want the refused path", h)
	}
	// A commit that changes the settings is held by the stricter side (the debate's R14).
	open := load(t, strings.Replace(routeYAML, `  "Legal/": {route: refused}`+"\n", "", 1))
	both := &routing{sides: []*Settings{s, open}, own: func(string) bool { return true }}
	if h := both.holds(fileOp{path: "Legal/terms.md", op: "change"}); h == nil || h.class != "refused" {
		t.Errorf("the stricter side: %+v, want refused", h)
	}
}

// dayYAML3 is a format-3 store with a kind whose pages carry a protected section.
const dayYAML3 = "owners: [o@example.com]\nformat: 3\nkinds:\n  day:\n    path: \"{date}.md\"\n    id: date\n    topic: none\n    protected: [\"## Agent Log\"]\npaths:\n  'Daily/': {kind: day}\n"

func TestProtectedSections(t *testing.T) {
	text := "# Day\n\n## Entries\n\n### 09:00 A\nx\n\n## Agent Log\n\n- one\n\n### deeper\n- two\n\n```\n## Notes\n```\n\n## Notes\nfree\n"
	got := sectionTexts(text, []string{"## Agent Log"})["## Agent Log"]
	if !strings.Contains(got, "- one") || !strings.Contains(got, "- two") || !strings.Contains(got, "## Notes\n```") || strings.Contains(got, "free") {
		t.Errorf("a section runs to the next heading of its level or higher, code blocks not counted: %q", got)
	}
	s := load(t, dayYAML3)
	if len(s.Problems) != 0 {
		t.Fatalf("problems: %v", s.Problems)
	}
	rt := &routing{sides: []*Settings{s}, own: func(string) bool { return true }}
	page := func(log string) []byte { return []byte("# 2026-11-15\n\n## Entries\n\ntext\n\n## Agent Log\n\n" + log) }
	if h := rt.protectedChange(fileOp{path: "Daily/2026-11-15.md", op: "change", old: page("- a\n"), new: page("- a\n- b\n")}); h != "## Agent Log" {
		t.Errorf("a line added to a protected section: %q", h)
	}
	if h := rt.protectedChange(fileOp{path: "Daily/2026-11-15.md", op: "change", old: page("- a\n"), new: []byte(strings.Replace(string(page("- a\n")), "text", "other text", 1))}); h != "" {
		t.Errorf("a change outside the protected section is held as one: %q", h)
	}
	if h := rt.protectedChange(fileOp{path: "Daily/2026-11-16.md", op: "add", new: page("- a\n")}); h != "" {
		t.Errorf("a new page changes no section: %q", h)
	}
}

func TestProposalText(t *testing.T) {
	list := []byte("# Room\n\n- office: The office.\n- hall: The hall.\n")
	one := &built{id: "pabc123", ops: []fileOp{{path: "lists/room.md", op: "change", old: list, new: []byte(string(list) + "- garage: The owner's garage.\n")}}}
	if got, want := one.text(), "lists/room.md\n+- garage: The owner's garage."; got != want {
		t.Errorf("a short change is its own text:\n%s\nwant\n%s", got, want)
	}
	if got, want := confirmCommand(one.id, one.text()), "topictree confirm pabc123 'lists/room.md\n+- garage: The owner'\\''s garage.'"; got != want {
		t.Errorf("the confirm command quotes its text for a shell:\n%s\nwant\n%s", got, want)
	}
	if got, want := one.diff(), "lists/room.md\n@@ line 5\n - hall: The hall.\n+- garage: The owner's garage."; got != want {
		t.Errorf("the whole change:\n%s\nwant\n%s", got, want)
	}
	// Two runs of changes far apart are two hunks; a changed line shows both sides.
	a := []string{"1", "2", "3", "4", "5", "6", "7", "8"}
	b := []string{"1", "two", "3", "4", "5", "6", "7", "8", "9"}
	if got, want := strings.Join(hunks(lineDiff(a, b)), "\n"), "@@ line 2\n 1\n-2\n+two\n 3\n@@ line 9\n 8\n+9"; got != want {
		t.Errorf("hunks:\n%s\nwant\n%s", got, want)
	}
	// A long change is summarized within the room the prompt was tested for.
	var long []string
	for i := 0; i < 40; i++ {
		long = append(long, "- value"+string(rune('a'+i%26))+strings.Repeat("x", i)+": A definition that is rather long, to fill the lines.")
	}
	many := &built{id: "pabc123", ops: []fileOp{{path: "lists/room.md", op: "add", new: []byte(strings.Join(long, "\n") + "\n")}}}
	text := many.text()
	if n := len(strings.Split(text, "\n")); n > textLines || len(text) > textBytes || !strings.HasPrefix(text, "lists/room.md (new file, 40 lines)\n") || !strings.HasSuffix(text, "more changed lines; topictree status pabc123 shows the whole change)") {
		t.Errorf("a long change is a summary of at most %d lines and %d bytes, got %d lines, %d bytes:\n%s", textLines, textBytes, n, len(text), text)
	}
	// A line that looks like a key, a password or personal data is named by
	// its kind, never shown; a control character is replaced.
	risky := &built{id: "pabc123", ops: []fileOp{{path: "Guides/a.md", op: "add", new: []byte("Write to vendor.person@example.com.\nA bell\x07 here.\n")}}}
	if got, want := risky.text(), "Guides/a.md (new file)\n+(a line that looks like an e-mail address: not shown)\n+A bell? here."; got != want {
		t.Errorf("what the command never carries:\n%s\nwant\n%s", got, want)
	}
	// A new record: its kind and keys in one line, then its text; nothing the
	// time of the confirmation decides.
	d := newDraft("decision")
	d.one["topic"], d.one["replaces"], d.one["hour"] = "ups", a1, "2"
	d.many["also"] = []string{"network", "power"}
	d.many["allow"] = []string{"mobile number"}
	if got, want := recordLabel(d), "kind: decision, topic: ups, also: network, power, replaces: "+a1+", allow: mobile number, hour: 2"; got != want {
		t.Errorf("a record's label: %q, want %q", got, want)
	}
}

func TestRepairBreak(t *testing.T) {
	old := "---\nid: x\nkind: note\ncolour: red\n---\nThe text.\n"
	header := []Problem{{Code: "rec-unknown-key", Line: 4}}
	if part, _ := repairBreak(header, old, "---\nid: x\nkind: note\n---\nThe text.\n"); part != "" {
		t.Errorf("a header repaired in the header: %q", part)
	}
	if part, line := repairBreak(header, old, "---\nid: x\nkind: note\n---\nAnother text.\n"); part != "text" || line != 6 {
		t.Errorf("the text changed for a header's problem: %q at %d, want text at 6", part, line)
	}
	if part, line := repairBreak([]Problem{{Code: "rec-no-text"}}, old, "---\nid: y\nkind: note\ncolour: red\n---\nThe text.\n"); part != "header" || line != 2 {
		t.Errorf("the header changed for a text's problem: %q at %d, want header at 2", part, line)
	}
	dec := "---\nid: x\nkind: decision\n---\nDo it.\n\n## Words\n「好」\n"
	if part, _ := repairBreak([]Problem{{Code: "rec-sections"}}, dec, strings.Replace(dec, "「好」", "「不好」", 1)+"\n## Premises\nNone.\n"); part != "words" {
		t.Errorf("a decision's Words changed: %q, want words", part)
	}
}

func TestScanSpans(t *testing.T) {
	// On every sample line, scan finds a place exactly where the commit check
	// refuses the line; and replacing every reported span leaves no hit (the
	// debate's R9): a program that cuts the spans out has a text that passes.
	f, err := os.Open("../tests/patterns-samples.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		_, line, ok := strings.Cut(sc.Text(), "\t")
		if !ok {
			continue
		}
		spans := lineSpans(line, nil)
		if (lineKind(line, nil) != "") != (len(spans) > 0) {
			t.Errorf("scan and the commit check disagree on %q: kind %q, %d spans", line, lineKind(line, nil), len(spans))
			continue
		}
		cut := []byte(line)
		for _, s := range spans {
			if s.start < 0 || s.end > len(line) || s.start >= s.end || !utf8.ValidString(line[s.start:s.end]) {
				t.Errorf("a span outside the line or inside a character on %q: %d to %d", line, s.start, s.end)
				continue
			}
			for i := s.start; i < s.end; i++ {
				cut[i] = '_'
			}
		}
		if k := lineKind(string(cut), nil); k != "" {
			t.Errorf("with every span of %q replaced the line still looks like %s: %q", line, k, cut)
		}
	}
	// The spans leave out the characters a pattern reads only to find its edges.
	hits := scanText("call 0912-345-678 now\n", nil)
	if len(hits) != 1 || hits[0].start != 5 || hits[0].end != 17 || hits[0].label != "mobile number" {
		t.Errorf("a number between spaces: %+v, want 5 to 17", hits)
	}
	// A key block runs to its END line, or to the text's end.
	if hits := scanText("-----BEGIN RSA PRIVATE KEY-----\nabc\n", nil); len(hits) != 2 || hits[1].line != 2 || hits[1].end != 3 {
		t.Errorf("a key block without its END line: %+v", hits)
	}
}

func TestWithValue(t *testing.T) {
	read := func(text string, levels []string) (*ListFile, source) {
		from := overlay(noSource{}, "lists/x.md", []byte(text))
		var lf *ListFile
		withSource(from, func() { lf, _ = readListFile("lists/x.md", levels) })
		return lf, from
	}
	// After the file's last value, the file's other text kept.
	lf, from := read("# X\n\n- a: A.\n- b: B.\n\nA closing line.\n", nil)
	if got, want := string(withValue(lf, from, nil, "c", "C.").new), "# X\n\n- a: A.\n- b: B.\n- c: C.\n\nA closing line.\n"; got != want {
		t.Errorf("a value after the last one:\n%q\nwant\n%q", got, want)
	}
	// Under a parent: after its last child's own children, indented as its children are.
	lf, from = read("- a: A.\n    - a1: A1.\n        - a11: A11.\n- b: B.\n", []string{"one", "two", "three"})
	if got, want := string(withValue(lf, from, lf.Lookup("a"), "a2", "A2.").new), "- a: A.\n    - a1: A1.\n        - a11: A11.\n    - a2: A2.\n- b: B.\n"; got != want {
		t.Errorf("a child after the parent's last child:\n%q\nwant\n%q", got, want)
	}
	// A parent without children: one step deeper, by the step the file uses.
	if got, want := string(withValue(lf, from, lf.Lookup("b"), "b1", "B1.").new), "- a: A.\n    - a1: A1.\n        - a11: A11.\n- b: B.\n    - b1: B1.\n"; got != want {
		t.Errorf("a first child takes the file's step:\n%q\nwant\n%q", got, want)
	}
	// A file that is not normalized is written normalized.
	lf, from = read("\xEF\xBB\xBF- a: A.\r\n", nil)
	if got, want := string(withValue(lf, from, nil, "b", "B.").new), "- a: A.\n- b: B.\n"; got != want {
		t.Errorf("a written file is normalized: %q, want %q", got, want)
	}
	// A list without a file gets one.
	if op := withValue(&ListFile{Path: "lists/y.md", Missing: true}, noSource{}, nil, "a", "A."); op.op != "add" || string(op.new) != "- a: A.\n" {
		t.Errorf("a missing list file: %+v", op)
	}
}

func TestInOwners(t *testing.T) {
	a, b := load(t, "owners: [owner@example.com, second@example.com]\nformat: 3\n"), load(t, "owners: [owner@example.com]\nformat: 3\n")
	if !inOwners("Owner@Example.com", []*Settings{a}) || inOwners("second@example.com", []*Settings{a, b}) || inOwners("", []*Settings{a}) || inOwners("owner@example.com", nil) {
		t.Errorf("an author is the user's only when every side's owners hold the e-mail")
	}
	if mailOf("A Name <a.name@example.com> 1700000000 +0800") != "a.name@example.com" || mailOf("no mail here") != "" {
		t.Errorf("the e-mail of an identity line")
	}
}

// Edge cases of proposals, scans and repairs, each held by a test.
func TestProposalAndScanEdges(t *testing.T) {
	// A line is never cut, so two changes that differ late in a long line
	// carry two texts.
	list := []byte("- office: The office.\n")
	text := func(def string) string {
		b := &built{id: "pabc123", ops: []fileOp{{path: "lists/room.md", op: "change", old: list, new: []byte(string(list) + "- garage: " + def + "\n")}}}
		return b.text()
	}
	long := strings.Repeat("x", 150)
	if a, b := text(long+" keys"), text(long+" nothing"); a == b || !strings.HasSuffix(a, " keys") {
		t.Errorf("two changes that differ after 150 characters carry one text, or a cut one: %q", a)
	}
	// A line too long for the command is counted, not shown in part.
	if got := text(strings.Repeat("y", 600)); strings.Contains(got, "yyy") || !strings.Contains(got, "(1 more changed line; topictree status pabc123 shows the whole change)") {
		t.Errorf("a line longer than the text's room: %q", got)
	}
	// Matches that share the character between them are each found, and
	// a text with every span replaced passes.
	for _, line := range []string{"手機 0912345678 0912345679", "call 0912345678,0912345679", "call (02) 2345-6789,(03) 2345-6789", "(212) 555-1234 (212) 555-9876"} {
		spans := lineSpans(line, nil)
		if len(spans) != 2 {
			t.Errorf("%q: %d places, want 2", line, len(spans))
		}
		cut := []byte(line)
		for _, s := range spans {
			for i := s.start; i < s.end; i++ {
				cut[i] = '_'
			}
		}
		if k := lineKind(string(cut), nil); k != "" {
			t.Errorf("with every span of %q replaced the line still looks like %s", line, k)
		}
	}
	// A carriage return inside a line is a character of it.
	if hits := scanText("ab\rcd 手機 0912345678\r\n", nil); len(hits) != 1 || hits[0].start != 9 || hits[0].end != 19 {
		t.Errorf("positions with a carriage return in the line: %+v, want 9 to 19", hits)
	}
	// A problem of where a record stands frees no part of it.
	old := "---\nid: x\nkind: note\ntopic: ups\n---\nThe text.\n"
	if part, _ := repairBreak([]Problem{{Code: "rec-folder"}}, old, strings.Replace(old, "topic: ups", "topic: lan", 1)); part != "header" {
		t.Errorf("a misplaced record's header changed in its repair: %q, want header", part)
	}
	// A page that takes a deleted page's place with another text in a
	// protected section is a change of that section; a new page beside no
	// deleted one is free.
	s := load(t, dayYAML3)
	rt := &routing{sides: []*Settings{s}, own: func(string) bool { return true }}
	page := func(log string) []byte { return []byte("# Day\n\n## Agent Log\n\n" + log) }
	gone := fileOp{path: "Daily/2026-11-15.md", op: "delete", old: page("- a\n")}
	if m := rt.protectedReplaced([]fileOp{gone, {path: "Daily/2026-11-14.md", op: "add", new: page("- a\n- b\n")}}); m["Daily/2026-11-14.md"] != "## Agent Log" {
		t.Errorf("a page renamed and changed in its protected section: %v", m)
	}
	if m := rt.protectedReplaced([]fileOp{gone, {path: "Daily/2026-11-14.md", op: "add", new: page("- a\n")}}); len(m) != 0 {
		t.Errorf("a page that moves with its protected section unchanged: %v", m)
	}
	if m := rt.protectedReplaced([]fileOp{{path: "Daily/2026-11-16.md", op: "add", new: page("- new\n")}}); len(m) != 0 {
		t.Errorf("a new page where none is deleted: %v", m)
	}
}
