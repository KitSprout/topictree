package main

import (
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// A plain value followed by " #" ends there: the rest is a YAML comment. The
// check names each such value by its key and line, and nothing a comment
// cannot cut.
func TestInlineCommentCuts(t *testing.T) {
	rows := []struct {
		name, text string
		want       []cutValue
	}{
		{"a mapping value", "note: a #1 b\nx: y\n", []cutValue{{Key: "note", Line: 1}}},
		{"a sequence item", "tags:\n  - a #b\n  - c\n", []cutValue{{Key: "tags", Line: 2}}},
		{"a tab before #", "x: 1\nnote: a\t#b\n", []cutValue{{Key: "note", Line: 2}}},
		{"a nested value names its key", "m:\n  k: v #c\n", []cutValue{{Key: "m", Line: 2}}},
		{"two keys", "a: x #1\nb: y #2\n", []cutValue{{Key: "a", Line: 1}, {Key: "b", Line: 2}}},
		{"a value over two lines, at the comment's line", "note: a\n  b #c\nx: 1\n", []cutValue{{Key: "note", Line: 2}}},
		{"an entry over two lines", "x: 1\ntags:\n  - a\n    b\t#c\n", []cutValue{{Key: "tags", Line: 4}}},
		{"double-quoted", "note: \"a #1\"\n", nil},
		{"single-quoted", "note: 'a #1'\n", nil},
		{"a quoted value with a comment after it", "note: \"a\" # why\n", nil},
		{"a URL fragment", "url: http://x/y#z\n", nil},
		{"a literal block", "note: |\n  a #b\n", nil},
		{"a folded block", "note: >\n  a #b\n", nil},
		{"a whole-line comment", "# c\nnote: a\n", nil},
		{"a comment after the last line", "note: a\n# c\n", nil},
		{"a comment after a flow list", "tags: [a, b] # c\n", nil},
		{"no value, only a comment", "note: # c\nx: 1\n", []cutValue{{Key: "note", Line: 1, Empty: true, Lead: "note:", Comment: "# c"}}},
		{"an issue number read as a comment", "x: 1\nissue: #10\n", []cutValue{{Key: "issue", Line: 2, Empty: true, Lead: "issue:", Comment: "#10"}}},
		{"a hint where the value goes", "due: # yyyy-mm-dd\n", []cutValue{{Key: "due", Line: 1, Empty: true, Lead: "due:", Comment: "# yyyy-mm-dd"}}},
		{"an empty nested value", "m:\n  k: #c\n", []cutValue{{Key: "m", Line: 2, Empty: true, Lead: "k:", Comment: "#c"}}},
		{"an empty list entry", "tags:\n  - #garden\n  - b\n", []cutValue{{Key: "tags", Line: 2, Empty: true, Lead: "-", Comment: "#garden"}}},
		{"an empty last list entry", "tags:\n  - a\n  -   #garden\n", []cutValue{{Key: "tags", Line: 3, Empty: true, Lead: "-", Comment: "#garden"}}},
		{"an empty entry at the margin", "tags:\n- #g\nx: 1\n", []cutValue{{Key: "tags", Line: 2, Empty: true, Lead: "-", Comment: "#g"}}},
		{"a comment on its own line under a key", "issue:\n  # c\nx: 1\n", nil},
		{"a comment before a value on the next line", "issue: # c\n  value\n", nil},
		{"a comment before a list on the next lines", "tags: # c\n  - a\n", nil},
		{"an empty entry without a comment", "tags:\n  -\n  - b\n", nil},
		{"an explicit null", "a: ~\nb: null\nc:\n", nil},
		{"an explicit null with a comment after it", "a: ~ # hint\nb: null\t# x\n", []cutValue{{Key: "a", Line: 1, Null: true, Comment: "# hint"}, {Key: "b", Line: 2, Null: true, Comment: "# x"}}},
		{"a quoted empty value", "issue: \"\" # c\nhash: \"#10\"\n", nil},
		{"an empty value in a flow map, with a comment after its comma", "m: {\n  a:, # c\n  b: 1}\n", nil},
		// Accepted as rare: an empty entry of a nested list, or one that only
		// holds an anchor, is not told from one without a comment.
		{"an empty entry of a nested list", "tags:\n  - - #x\n", nil},
		{"an empty entry holding only an anchor", "tags:\n  - &a #x\n", nil},
		{"a block holding a dash and a #", "note: |\n  - #x\n", nil},
	}
	for _, r := range rows {
		var doc yaml.Node
		if err := yaml.Unmarshal([]byte(r.text), &doc); err != nil {
			t.Fatalf("%s: %v", r.name, err)
		}
		if got := inlineCommentCuts(&doc, strings.Split(r.text, "\n")); !reflect.DeepEqual(got, r.want) {
			t.Errorf("%s: got %v, want %v", r.name, got, r.want)
		}
	}
}

// A page's frontmatter value cut by a comment is a problem of the page, at the
// value's line of the file, with both fixes; a record's header is not a page's
// frontmatter and keeps its own checks.
func TestPageValueCutProblem(t *testing.T) {
	text := "---\nid: 20261114-090000-nas-0002\ntopic: storage\nnote: waiting on Issue #10 fix\n---\n# A\n"
	r := &RecordFile{Path: "Memos/a.md", Header: map[string]*headerValue{}, page: true}
	head := strings.Join(strings.Split(text, "\n")[1:4], "\n") + "\n"
	if !r.header(head) {
		t.Fatal("the frontmatter did not read")
	}
	var got []string
	for _, p := range r.Problems {
		got = append(got, p.plain())
	}
	want := []string{"Memos/a.md:4: note's value stops at ' #' and the rest is a comment. Fix: quote the value, or move the comment to its own line."}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	empty := &RecordFile{Path: "Memos/b.md", Header: map[string]*headerValue{}, page: true}
	if !empty.header("id: 20261114-090000-nas-0003\nissue: #10\n") {
		t.Fatal("the frontmatter did not read")
	}
	got = nil
	for _, p := range empty.Problems {
		got = append(got, p.plain())
	}
	want = []string{`Memos/b.md:3: issue's value is empty: YAML reads '#' and the rest of the line as a comment. Fix: write it as issue: "#10" if #10 is the value, or move #10 to a line of its own.`}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	// Each fix gives the line's own rewrite: an entry's, one whose comment
	// holds a quote or a backslash, and an explicit null's, which quoting
	// would turn into text.
	more := &RecordFile{Path: "Memos/c.md", Header: map[string]*headerValue{}, page: true}
	if !more.header("id: 20261114-090000-nas-0004\naliases:\n  - #home\nsay: #\"hi\" \\o/\ndue: ~ # yyyy-mm-dd\n") {
		t.Fatal("the frontmatter did not read")
	}
	got = nil
	for _, p := range more.Problems {
		got = append(got, p.plain())
	}
	want = []string{
		`Memos/c.md:4: an entry of aliases is empty: YAML reads '#' and the rest of the line as a comment. Fix: write it as - "#home" if #home is the value, or move #home to a line of its own.`,
		`Memos/c.md:5: say's value is empty: YAML reads '#' and the rest of the line as a comment. Fix: write it as say: "#\"hi\" \\o/" if #"hi" \o/ is the value, or move #"hi" \o/ to a line of its own.`,
		`Memos/c.md:6: due's value stops at ' #' and the rest is a comment. Fix: move # yyyy-mm-dd to a line of its own.`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	rec := &RecordFile{Path: "records/x.md", Header: map[string]*headerValue{}}
	if !rec.header(head) || len(rec.Problems) != 0 {
		t.Errorf("a record's header: %v", rec.Problems)
	}
}

// A template's frontmatter value filled with a title reads back as the title:
// a " #" or a ": " in it is quoted, and the template's own comment stays.
func TestFillValue(t *testing.T) {
	rows := []struct{ line, title, want string }{
		{"summary: {title}", "Fix Issue #3 now", `summary: "Fix Issue #3 now"`},
		{"summary: {title}", "Fix: lamp", `summary: "Fix: lamp"`},
		{"summary: {title}", "printer", "summary: printer"},
		{"summary: {title} # the title", "printer", `summary: "printer" # the title`},
		{"created: {date} # the day", "", `created: "2026-12-08" # the day`},
		{"summary: {title} # c", `say "hi" \o/`, `summary: "say \"hi\" \\o/" # c`},
		{"summary: {title}  # the title", "a #b", `summary: "a #b"  # the title`},
		{"summary: About {title}", "a #b", `summary: "About a #b"`},
		{`summary: "{title}"`, `say "hi" #1`, `summary: "say \"hi\" #1"`},
		{"summary: '{title}' # c", "it's #1", "summary: 'it''s #1' # c"},
		{"  - {title}", "Fix Issue #3", `  - "Fix Issue #3"`},
		{"- key: {title}", "Fix #3: lamp", `- key: "Fix #3: lamp"`},
		{"  - note: {title} # c", "x", `  - note: "x" # c`},
		{`"my key": {title}`, "Fix #3", `"my key": "Fix #3"`},
		{"'my key': {title}", "lamp", "'my key': lamp"},
		{`"{title}": x`, "lamp", `"lamp": x`},
		{`- "{title}": x`, "lamp", `- "lamp": x`},
		{"created: {date}", "", "created: 2026-12-08"},
		{"about: {none}", "", "about:"},
		{"due: {none} # yyyy-mm-dd", "", `due: "" # yyyy-mm-dd`},
		{"room: hall # the default room", "x", "room: hall # the default room"},
	}
	for _, r := range rows {
		vals := map[string]string{"title": r.title, "date": "2026-12-08", "none": ""}
		got := fillValue(r.line, vals)
		if got != r.want {
			t.Errorf("%q with %q: got %q, want %q", r.line, r.title, got, r.want)
			continue
		}
		var doc yaml.Node
		text := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(got), "- ")) + "\n"
		if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
			t.Errorf("%q does not read: %v", got, err)
		} else if cuts := inlineCommentCuts(&doc, strings.Split(text, "\n")); r.line != r.want && cuts != nil {
			t.Errorf("%q is cut by its comment: %v", got, cuts)
		}
	}
}
