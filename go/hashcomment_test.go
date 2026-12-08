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
		{"a mapping value", "note: a #1 b\nx: y\n", []cutValue{{"note", 1}}},
		{"a sequence item", "tags:\n  - a #b\n  - c\n", []cutValue{{"tags", 2}}},
		{"a tab before #", "x: 1\nnote: a\t#b\n", []cutValue{{"note", 2}}},
		{"a nested value names its key", "m:\n  k: v #c\n", []cutValue{{"m", 2}}},
		{"two keys", "a: x #1\nb: y #2\n", []cutValue{{"a", 1}, {"b", 2}}},
		{"a value over two lines, at the comment's line", "note: a\n  b #c\nx: 1\n", []cutValue{{"note", 2}}},
		{"an entry over two lines", "x: 1\ntags:\n  - a\n    b\t#c\n", []cutValue{{"tags", 4}}},
		{"double-quoted", "note: \"a #1\"\n", nil},
		{"single-quoted", "note: 'a #1'\n", nil},
		{"a quoted value with a comment after it", "note: \"a\" # why\n", nil},
		{"a URL fragment", "url: http://x/y#z\n", nil},
		{"a literal block", "note: |\n  a #b\n", nil},
		{"a folded block", "note: >\n  a #b\n", nil},
		{"a whole-line comment", "# c\nnote: a\n", nil},
		{"a comment after the last line", "note: a\n# c\n", nil},
		{"a comment after a flow list", "tags: [a, b] # c\n", nil},
		{"no value, only a comment", "note: # c\nx: 1\n", nil},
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
		{"summary: {title} # the title", "printer", "summary: printer # the title"},
		{"summary: {title}  # the title", "a #b", `summary: "a #b"  # the title`},
		{"summary: About {title}", "a #b", `summary: "About a #b"`},
		{`summary: "{title}"`, `say "hi" #1`, `summary: "say \"hi\" #1"`},
		{"summary: '{title}' # c", "it's #1", "summary: 'it''s #1' # c"},
		{"  - {title}", "Fix Issue #3", `  - "Fix Issue #3"`},
		{"created: {date}", "", "created: 2026-12-08"},
		{"about: {none}", "", "about:"},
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
		if err := yaml.Unmarshal([]byte(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(got), "- "))+"\n"), &doc); err != nil {
			t.Errorf("%q does not read: %v", got, err)
		}
	}
}
