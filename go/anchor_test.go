package main

import (
	"strings"
	"testing"
)

// Modifications' own pieces: the anchor at a line's
// end, a frontmatter key's lines, and the anchor an item is given.

func TestCutAnchor(t *testing.T) {
	for _, c := range []struct{ line, bare, anchor string }{
		{"- [ ] Clean the vents ^v1ab2c", "- [ ] Clean the vents", "v1ab2c"},
		{"- 2026-11-01 312 Second look ^w2  ", "- 2026-11-01 312 Second look", "w2"},
		{"- [ ] Order the battery", "- [ ] Order the battery", ""},
		{"- [ ] 2^10 is 1024", "- [ ] 2^10 is 1024", ""},                     // no blank before the caret
		{"- [ ] see ^note below", "- [ ] see ^note below", ""},               // not at the line's end
		{"- [ ] a mark with a dot ^a.b", "- [ ] a mark with a dot ^a.b", ""}, // not letters, digits and dashes
		{"- [ ] quote-of-the-day ^quote-of-the-day", "- [ ] quote-of-the-day", "quote-of-the-day"},
		{"\t- [ ] tabbed\t^T1", "\t- [ ] tabbed", "T1"},
	} {
		bare, anchor := cutAnchor(c.line)
		if bare != c.bare || anchor != c.anchor {
			t.Errorf("cutAnchor(%q) = %q, %q; want %q, %q", c.line, bare, anchor, c.bare, c.anchor)
		}
	}
}

func TestNamesAnAnchoredItem(t *testing.T) {
	s := &Settings{Kinds: []*PageKind{{Name: "day", ID: "date"}}}
	for id, want := range map[string]bool{
		"20261105-090000-nas-0b01#^v1ab2c": true,
		"day-2026-11-15#^morning":          true,
		"day-2026-11-15#09:00":             true,
		"20261105-090000-nas-0b01#^":       false,
		"20261105-090000-nas-0b01#^a b":    false,
		"nothing#^v1ab2c":                  false,
	} {
		if got := s.namesItem(id); got != want {
			t.Errorf("namesItem(%q) = %v, want %v", id, got, want)
		}
	}
}

func TestKeyExtent(t *testing.T) {
	head := strings.Split("id: 20261105-090000-nas-0b01\nowner:\n  - owner\n  - amy\nalso:\n- network\n- power\npriority: high\nnote: |\n  first\n  second\ntopics: x\ntopic: power", "\n")
	for _, c := range []struct {
		key         string
		from, to, n int
	}{
		{"id", 0, 1, 1},
		{"owner", 1, 4, 1},
		{"also", 4, 7, 1}, // a list written at the left margin
		{"priority", 7, 8, 1},
		{"note", 8, 11, 1},
		{"topic", 12, 13, 1}, // "topics:" is another key
		{"recheck", -1, 0, 0},
	} {
		from, to, n := keyExtent(head, c.key)
		if from != c.from || to != c.to || n != c.n {
			t.Errorf("keyExtent(%s) = %d, %d, %d; want %d, %d, %d", c.key, from, to, n, c.from, c.to, c.n)
		}
	}
	if _, _, n := keyExtent([]string{"topic: a", "topic: b"}, "topic"); n != 2 {
		t.Errorf("a key written twice is counted %d times, want 2", n)
	}
	// A key that YAML would read as another type is written in quotes, as
	// keyLines writes it; it is found that way too, in either kind of quote.
	quoted := strings.Split("id: 20261105-090000-nas-0b01\n\"no\": T3\n'on': x\nstate: todo", "\n")
	for _, c := range []struct {
		key         string
		from, to, n int
	}{
		{"no", 1, 2, 1},
		{"on", 2, 3, 1},
		{"state", 3, 4, 1},
	} {
		from, to, n := keyExtent(quoted, c.key)
		if from != c.from || to != c.to || n != c.n {
			t.Errorf("keyExtent(%s) in quotes = %d, %d, %d; want %d, %d, %d", c.key, from, to, n, c.from, c.to, c.n)
		}
	}
	if _, _, n := keyExtent([]string{"no: T1", "\"no\": T2"}, "no"); n != 2 {
		t.Errorf("a key written once plain and once in quotes is counted %d times, want 2", n)
	}
}

func TestCommented(t *testing.T) {
	for l, want := range map[string]bool{
		"ref: a":                   false,
		"ref: a # why":             true,
		"ref: a\t# why":            true,
		"# a line of its own":      true,
		"  # indented":             true,
		"ref: a#b":                 false, // a hash inside a word is text
		`ref: "MR #12"`:            false, // inside quotes, as keyLines writes it
		`ref: 'MR #12'`:            false,
		`ref: 'it''s #3'`:          false, // a doubled single quote stays inside
		`ref: "a \" #b"`:           false, // an escaped double quote stays inside
		`ref: "MR #12" # a remark`: true,
		`  - "item #1"`:            false,
		`ref: don't #1`:            true, // a quote inside a word opens nothing
	} {
		if got := commented([]string{l}); got != want {
			t.Errorf("commented(%q) = %v, want %v", l, got, want)
		}
	}
}

func TestKeyLines(t *testing.T) {
	for _, c := range []struct {
		c    keyChange
		want string
	}{
		{keyChange{key: "priority", values: []string{"low"}}, "priority: low"},
		{keyChange{key: "recheck", values: []string{"2026-12-01"}}, "recheck: 2026-12-01"}, // a day is written plain
		{keyChange{key: "reading", values: []string{"1520"}}, "reading: 1520"},
		{keyChange{key: "note", values: []string{"yes"}}, `note: "yes"`}, // what YAML would read as another type is quoted
		{keyChange{key: "owner", values: []string{"amy"}, many: true}, "owner:\n  - amy"},
		{keyChange{key: "also", values: []string{"network", "power"}, many: true}, "also:\n  - network\n  - power"},
		{keyChange{key: "priority"}, ""},
	} {
		if got := strings.Join(keyLines(c.c), "\n"); got != c.want {
			t.Errorf("keyLines(%+v) = %q, want %q", c.c, got, c.want)
		}
	}
}

func TestNewAnchor(t *testing.T) {
	pg := &PageFile{items: []*Item{{Anchor: "f2ef84"}, {Anchor: ""}, {Anchor: "aaaaaa"}}}
	for fp, want := range map[string]string{
		"bcb8528b": "bcb852",  // the first six digits of the fingerprint
		"f2ef8416": "f2ef841", // taken: one digit more
		"aaaaaa11": "aaaaaa1",
	} {
		if got := newAnchor(pg, fp); got != want {
			t.Errorf("newAnchor(%s) = %s, want %s", fp, got, want)
		}
	}
	full := &PageFile{items: []*Item{{Anchor: "abcdef"}, {Anchor: "abcdef0"}, {Anchor: "abcdef01"}}}
	if got := newAnchor(full, "abcdef01"); got != "abcdef01-2" {
		t.Errorf("newAnchor with every prefix taken = %s, want abcdef01-2", got)
	}
}

func TestBoxRef(t *testing.T) {
	for id, want := range map[string]bool{
		"20261101-090000-nas-0a01/x/f2ef8416":   true,
		"20261101-090000-nas-0a01/x/f2ef8416-2": true,
		"20261105-090000-nas-0b01#^v1ab2c":      true,
		"20261101-090000-nas-0a01":              false,
		"20261101-090000-nas-0a01/2026-11-02/1": false,
		"day-2026-11-15#09:00":                  false,
	} {
		if got := boxRef(id); got != want {
			t.Errorf("boxRef(%q) = %v, want %v", id, got, want)
		}
	}
}
