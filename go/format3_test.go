package main

import (
	"os"
	"testing"
)

// Format 3: the three readers that say which page kind a file is (the page
// reader, the check's own-path test and the routes' kinds) answer alike for
// every place a file can sit and every shape of kind value.
func TestFormat3KindDecidersAgree(t *testing.T) {
	files := map[string]string{
		settingsFile: head + "format: 3\nkind_key: type\nkinds:\n  device: {path: '{title}.md'}\n  memo: {path: '{title}.md'}\n  reference: {}\n" +
			"paths:\n  'devices/': {kind: device}\n  'devices/raw/': {kind: excluded}\n  'tasks/': {kind: task}\n  '_a/': {kind: asset}\n" +
			"  'records/': {kind: record}\n  'lists/': {kind: list}\n  'pages/': {kind: page}\n  'Private/': {kind: excluded}\n  'Private/dev/': {kind: memo}\n",
		"lists/area.md": "- home: the home\n",
	}
	page := func(fm string) string { return "---\n" + fm + "\n---\n# A page\n" }
	cases := map[string]string{
		// in a page kind's folder: always that kind
		"devices/a.md": page("id: 20261120-090000-nas-0101\ntype: device"),
		"devices/b.md": page("id: 20261120-090000-nas-0102\ntype: room"),
		"devices/c.md": page("id: 20261120-090000-nas-0103"),
		"devices/d.md": page("id: 20261120-090000-nas-0104\ntype: [device, reference]"),
		"devices/e.md": "---\nid: [open\n---\n# Unreadable\n",
		"tasks/t.md":   page("id: 20261120-090000-nas-0105\ntype: task"),
		"tasks/u.md":   page("id: 20261120-090000-nas-0106\ntype: device"),
		// excluded inside a kind's folder, and a kind under an excluded folder
		"devices/raw/x.md":  page("id: 20261120-090000-nas-0107\ntype: device"),
		"Private/x.md":      page("id: 20261120-090000-nas-0108\ntype: device"),
		"Private/dev/y.md":  page("id: 20261120-090000-nas-0109"),
		"Private/dev/z.txt": "not Markdown\n",
		// TopicTree's own folders and asset folders: never pages
		"_a/m.md":    page("type: device"),
		"pages/h.md": "# Home\n",
		// a kindless folder: the value decides; the task kind's value names
		// no kind there; no value or an unknown one: the store's own
		"docs/r.md":  page("id: 20261120-090000-nas-0110\ntype: reference"),
		"docs/d.md":  page("id: 20261120-090000-nas-0111\ntype: device"),
		"docs/t.md":  page("type: task"),
		"docs/n.md":  page("type: note"),
		"docs/o.md":  page("tags: [x]"),
		"docs/l.md":  page("type: [device]"),
		"docs/u.md":  "---\ntype: device\nid: [open\n---\n# Unreadable, with a type line\n",
		".hidden.md": page("type: device"),
	}
	for p, c := range cases {
		files[p] = c
	}
	c := pageCatalog(t, files)
	s := c.S
	read := map[string]string{}
	for _, pg := range c.Pages {
		read[pg.Path] = pg.Kind.Name
	}
	want := map[string]string{
		"devices/a.md": "device", "devices/b.md": "device", "devices/c.md": "device", "devices/d.md": "device", "devices/e.md": "device",
		"tasks/t.md": "task", "tasks/u.md": "task", "Private/dev/y.md": "memo",
		"docs/r.md": "reference", "docs/d.md": "device", "docs/u.md": "device",
	}
	for p := range cases {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		byRoutes := ""
		if ks := pageKindsOf(p, s, b); len(ks) == 1 {
			byRoutes = ks[0].Name
		} else if len(ks) > 1 {
			byRoutes = "several"
		}
		isPage := pageFileAt(p, s, src)
		if read[p] != want[p] || byRoutes != want[p] || isPage != (want[p] != "") {
			t.Errorf("%s: read as %q, routes %q, own path %v; want %q", p, read[p], byRoutes, isPage, want[p])
		}
	}
}

// Format 3: a store field named parent is not read on task pages, where
// parent is TopicTree's own link, as format 2 leaves a todo page's own
// keys to TopicTree; on another kind it is the store's field.
func TestFormat3ParentOnTaskPages(t *testing.T) {
	s := load(t, head+"format: 3\nkinds:\n  device: {path: '{title}.md'}\nfields:\n  parent: {type: text}\npaths:\n  'tasks/': {kind: task}\n  'devices/': {kind: device}\n")
	if len(s.Problems) != 0 {
		t.Fatalf("problems: %v", s.Problems)
	}
	names := func(k string) []string {
		var out []string
		for _, f := range pageFields(s.PageKind(k), s) {
			out = append(out, f.Name)
		}
		return out
	}
	if contains(names("task"), "parent") || !contains(names("device"), "parent") {
		t.Errorf("task: %v; device: %v", names("task"), names("device"))
	}
}
