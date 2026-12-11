package main

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// pageCatalog reads a store made of the files given, its settings and lists
// without problems.
func pageCatalog(t *testing.T, files map[string]string) *Catalog {
	t.Helper()
	storeIn(t, files)
	s := loadSettings()
	if len(s.Problems) > 0 {
		t.Fatalf("the test's settings have problems: %v", s.Problems)
	}
	ls, ps := loadLists(s)
	if len(ps) > 0 {
		t.Fatalf("the test's lists have problems: %v", ps)
	}
	return loadCatalog(s, ls)
}

// pageFound lists the problems outside records/ as "<path>:<line> <code>".
func pageFound(ps []Problem) []string {
	out := []string{}
	for _, p := range ps {
		if !strings.HasPrefix(p.Path, "records/") {
			out = append(out, p.Path+":"+strconv.Itoa(p.Line)+" "+p.Code)
		}
	}
	return out
}

type countingPageSource struct {
	source
	stats int
}

func (s *countingPageSource) stat(rel string) (string, int64) {
	s.stats++
	return s.source.stat(rel)
}

func TestReadPageStatCount(t *testing.T) {
	const rel = "tasks/x.md"
	storeIn(t, map[string]string{
		settingsFile: head3 + folders3 + "  'tasks/': {kind: task}\n",
		rel:          "# Example task\n",
	})
	c := &Catalog{S: loadSettings()}
	s := &countingPageSource{source: diskSource{}}
	withSource(s, func() {
		if pg := c.readPage(rel); pg == nil || pg.Title != "Example task" {
			t.Fatalf("readPage(%q) = %+v, want the example task", rel, pg)
		}
	})
	if s.stats > 3 {
		t.Errorf("readPage(%q) called stat %d times, want at most 3", rel, s.stats)
	}
}

func TestReadPageSymlinkParent(t *testing.T) {
	const rel = "tasks/x.md"
	storeIn(t, map[string]string{
		settingsFile: head3 + folders3 + "  'tasks/': {kind: task}\n",
		"real/x.md":  "# Example task\n",
	})
	c := &Catalog{S: loadSettings()}
	needSymlink(t)
	if err := os.Symlink("real", "tasks"); err != nil {
		t.Fatal(err)
	}
	if pg := c.readPage(rel); pg != nil {
		t.Fatalf("readPage(%q) = %+v, want nil", rel, pg)
	}
	want := []Problem{{
		Path: rel,
		Line: 1,
		Code: "rule-plain",
		Msg:  "not read: tasks is a symbolic link; only plain files belong in TopicTree.",
		Fix:  "put a plain file in its place.",
	}}
	if !reflect.DeepEqual(c.pageProblems, want) {
		t.Errorf("page problems = %+v, want %+v", c.pageProblems, want)
	}
}

// Every problem a page can have, each with the file and line it is reported
// at. The topic pages' own (page-folder, page-name, page-title) are
// TestFileRules'.
func TestPageProblems(t *testing.T) {
	const lists = "- storage: Disks.\n- network: Routers.\n"
	byPath := head3 + folders3 + "  'Daily/': {kind: day}\n  'Memos/': {kind: memo}\n  'Events/': {kind: event}\n  'Tasks/': {kind: task}\n" +
		"kinds:\n  day:\n    path: '{date}.md'\n    id: date\n    topic: none\n    entries:\n      - start: '### {time} {title}'\n    checkboxes: ['## Todo']\n" +
		"  memo:\n    path: '{title}.md'\n    topic: required\n  event:\n    path: '{date} {title}.md'\n" +
		"  task:\n    path: '{title}.md'\n    state: status\n"
	byKey := head3 + folders3 + "  'home/': {kind: device}\n  'Logs/': {kind: log}\n  'refs/': {kind: ref}\n" +
		"kind_key: type\nkinds:\n  device:\n    path: '{title}.md'\n  log:\n    path: '{date}.md'\n    id: date\n  ref:\n    path: '{title}.md'\n"
	rows := []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{"which file is a page", map[string]string{
			settingsFile: byPath, "lists/area.md": lists,
			"Memos/big.md":  "---\nid: 20261114-090000-nas-0002\ntopic: storage\n---\n" + strings.Repeat("x", maxPageSize),
			"Memos/open.md": "---\nid: 20261114-090000-nas-0003\ntopic: storage\n# never closed\n",
			"Memos/yaml.md": "---\nid: [20261114-090000-nas-0004\n---\n# A list never closed\n",
			"Memos/form.md": "---\n- a\n- b\n---\n# A list, not keys\n",
		}, []string{"Memos/big.md:1 page-too-large", "Memos/form.md:2 page-frontmatter-form",
			"Memos/open.md:1 page-frontmatter-open", "Memos/yaml.md:1 page-yaml"}},
		{"which kind, by the kind key", map[string]string{
			settingsFile: byKey, "lists/area.md": lists,
			"home/b.md":          "---\nid: 20261114-090000-nas-0011\ntype: device\n---\n# A device\n",
			"refs/c.md":          "# No type: here\n",
			"refs/d.md":          "---\nid: 20261114-090000-nas-0013\ntype: [ref, room]\n---\n# Two values\n",
			"elsewhere/e.md":     "---\ntype: log\n---\n# A log page outside its path, without a date\n",
			"elsewhere/f.md":     "---\nid: 20261114-090000-nas-0014\ntype: ref\n---\n# A ref page outside its path\n",
			"Logs/2026-11-14.md": "---\ntype: log\n---\n# A log on its path\n",
		}, []string{"elsewhere/e.md:1 page-no-date-id", "refs/c.md:1 page-folder-no-kind", "refs/c.md:1 page-no-id",
			"refs/d.md:3 page-folder-kind-shape"}},
		{"format 3: entries outside their section, a parent that names no task", map[string]string{
			settingsFile: head + "format: 3\npaths:\n  'tasks/': {kind: task}\n",
			"tasks/a.md": "---\nid: 20261120-090000-nas-0041\nstate: todo\nparent: 20261120-090000-nas-0099\n---\n# A\n\n## History\n- 2026-11-20 Started\n",
			"tasks/b.md": "---\nid: 20261120-090000-nas-0042\nstate: todo\nparent: 20261120-090000-nas-0041\n---\n# B\n\n## Log\n- 2026-11-20 Started\n",
		}, []string{"tasks/a.md:4 page-parent", "tasks/a.md:9 page-entry-outside"}},
		{"format 3: entries of the built-in section after the kind declared its own", map[string]string{
			settingsFile: head + "format: 3\nkinds:\n  task:\n    entries:\n      - upper: '## Work Log'\n        start: '### {date} {title}'\npaths:\n  'tasks/': {kind: task}\n",
			"tasks/c.md": "---\nid: 20261120-090000-nas-0043\nstate: todo\n---\n# C\n\n## Log\n- 2026-11-20 Started\n",
		}, []string{"tasks/c.md:8 page-entry-former"}},
		{"format 3: a folder's kind against the kind key, a serial value twice", map[string]string{
			settingsFile:    head + "format: 3\nkind_key: type\nfields:\n  q: {type: serial, series: {Q: open}, kinds: [device]}\nkinds:\n  device: {path: '{title}.md'}\npaths:\n  'devices/': {kind: device}\n  'tasks/': {kind: task}\n  'lists/': {kind: list}\n",
			"lists/area.md": lists,
			"devices/a.md":  "---\nid: 20261120-090000-nas-0031\ntype: room\nq: Q1\n---\n# A room page in the device folder\n",
			"devices/b.md":  "---\nid: 20261120-090000-nas-0032\nq: Q1\n---\n# No type, and A's number\n",
			"devices/c.md":  "---\nid: 20261120-090000-nas-0033\ntype: [device, room]\n---\n# Two values\n",
			"devices/d.md":  "---\nid: [unclosed\n---\n# The frontmatter cannot be read\n",
			"devices/e.md":  "---\nid: 20261120-090000-nas-0035\ntype: device\n---\n# A device page\n",
			"inbox/f.md":    "---\ntype: task\n---\n# The task kind's value outside its folder\n",
			"inbox/g.md":    "---\nid: 20261120-090000-nas-0037\ntype: device\n---\n# A device page outside its folder, found by its type\n",
		}, []string{"devices/a.md:3 page-folder-kind-other", "devices/b.md:1 page-folder-no-kind", "devices/b.md:3 page-serial-twice", "devices/c.md:3 page-folder-kind-shape",
			"devices/d.md:1 page-yaml", "devices/d.md:1 page-folder-kind-unread", "inbox/f.md:2 page-task-outside"}},
		{"ids and dates", map[string]string{
			settingsFile: byPath, "lists/area.md": lists,
			"records/2026-11/10/20261110-090000-nas-0021.md": "---\nid: 20261110-090000-nas-0021\ntime: 2026-11-10T09:00:00\nkind: note\nhost: nas\ntopic: storage\n---\nA note.\n",
			"Daily/2026-11-14.md":                            "---\nid: 20261114-090000-nas-0022\n---\n# A day page with an id it does not read\n",
			"Daily/2026-02-30.md":                            "# No such day\n",
			"Memos/a.md":                                     "---\nid: 20261101-090000-nas-0023\ntopic: storage\n---\n# A\n",
			"Memos/b.md":                                     "---\nid: 20261101-090000-nas-0023\ntopic: storage\n---\n# B, with A's id\n",
			"Memos/c.md":                                     "---\nid: 20261110-090000-nas-0021\ntopic: storage\n---\n# C, with a record's id\n",
			"Memos/d.md":                                     "---\nid: 2026-11-01\ntopic: storage\n---\n# D\n",
			"Memos/e.md":                                     "---\ntopic: storage\n---\n# E, without an id\n",
			"Events/2026-02-31 x.md":                         "---\nid: 20261101-090000-nas-0024\n---\n# An event on no day\n",
		}, []string{"Daily/2026-02-30.md:1 page-path-date", "Daily/2026-11-14.md:2 page-id-date", "Events/2026-02-31 x.md:1 page-path-day",
			"Memos/b.md:2 page-id-twice", "Memos/c.md:2 page-id-twice", "Memos/d.md:2 page-id", "Memos/e.md:1 page-no-id"}},
		{"keys and values", map[string]string{
			settingsFile: byPath, "lists/area.md": lists, "lists/owner.md": "- owner: The owner.\n",
			"Daily/2026-11-14.md": "---\ntopic: storage\n---\n# A day page takes no topic\n",
			"Memos/no-topic.md":   "---\nid: 20261114-090000-nas-0031\n---\n# A memo needs a topic\n",
			"Memos/bad-topic.md":  "---\nid: 20261114-090000-nas-0032\ntopic: nas-bakup\n---\n# Not in the tree\n",
			"Tasks/odd-state.md":  "---\nid: 20261114-090000-nas-0033\nstatus: started\n---\n# A state the store does not have\n",
			"Tasks/waiting.md":    "---\nid: 20261114-090000-nas-0034\nstatus: waiting\n---\n# Waits for nobody\n",
			"Tasks/monitoring.md": "---\nid: 20261114-090000-nas-0035\nstatus: monitoring\nrecheck: soon\n---\n# No day to look again\n",
			"Tasks/blocked.md":    "---\nid: 20261114-090000-nas-0036\nstatus: waiting\nblocked_by: 20261114-090000-nas-0034\nowner: [owner]\n---\n# Blocked by a page\n",
			"Tasks/nowhere.md":    "---\nid: 20261114-090000-nas-0037\nblocked_by: 20261114-090000-nas-ffff\n---\n# Blocked by nothing\n",
		}, []string{"Daily/2026-11-14.md:2 page-topic-none", "Memos/bad-topic.md:3 rec-node", "Memos/no-topic.md:1 page-no-topic",
			"Tasks/monitoring.md:1 page-needs", "Tasks/monitoring.md:4 rec-date", "Tasks/nowhere.md:3 rec-ref-page", "Tasks/odd-state.md:3 page-state",
			"Tasks/waiting.md:1 page-needs"}},
		{"entries and checkboxes", map[string]string{
			settingsFile: byPath, "lists/area.md": lists,
			"Daily/2026-11-14.md": "# 2026-11-14\n\n### 08:00 One\n### 08:00 Two in the same minute\n### 08:30—not the template\n```\n### 09:00 In a code block\n```\n\n## Todo\n- [ ] Open\n- [?] Odd\n- [x] Done\n- [ ] One ^m1\n- [ ] Two ^m1\n",
			"Tasks/second.md":     "---\nid: 20261114-090000-nas-0038\nblocked_by: day-2026-11-14#^m1-2\n---\n# Blocked by the second item of one anchor\n",
			"Tasks/first.md":      "---\nid: 20261114-090000-nas-0039\nblocked_by: day-2026-11-14#^m1\n---\n# Blocked by an anchored checkbox\n",
		}, []string{"Daily/2026-11-14.md:4 page-minute-twice", "Daily/2026-11-14.md:5 page-near-miss", "Daily/2026-11-14.md:12 page-checkbox", "Daily/2026-11-14.md:15 page-anchor-twice",
			"Tasks/second.md:3 rec-derived-anchor"}},
		// blocked_by may name a page or a time-anchored entry; a
		// derived entry id, a checkbox's id or a suffixed anchor moves when its
		// page changes, so it is never stored. Format 3: blocked_by
		// is a task page's.
		{"blocked_by naming pages", map[string]string{
			settingsFile: head3 + folders3 + "  'Daily/': {kind: day}\n  'Memos/': {kind: memo}\n  'Tasks/': {kind: task}\n" +
				"kinds:\n  day: {path: '{date}.md', id: date, entries: [{start: '### {time} {title}'}]}\n  memo: {path: '{title}.md'}\n  task: {path: '{title}.md'}\n",
			"lists/area.md":       lists,
			"Daily/2026-11-14.md": "# 2026-11-14\n\n### 09:30 A note\n",
			"Memos/a.md":          "---\nid: 20261101-090000-nas-0b01\n---\n# A\n",
			"Tasks/a1.md":         "---\nid: 20261110-090000-nas-00a1\nblocked_by: day-2026-11-14\n---\n# Waits on a day page\n",
			"Tasks/a2.md":         "---\nid: 20261110-090100-nas-00a2\nblocked_by: day-2026-11-13\n---\n# Waits on a day that has no page\n",
			"Tasks/a3.md":         "---\nid: 20261110-090200-nas-00a3\nblocked_by: day-2026-11-14#09:30\n---\n# Waits on an entry\n",
			"Tasks/a4.md":         "---\nid: 20261110-090300-nas-00a4\nblocked_by: 20261101-090000-nas-0b01/x/0123abcd\n---\n# Waits on a checkbox\n",
			"Tasks/a5.md":         "---\nid: 20261110-090400-nas-00a5\nblocked_by: 20261101-090000-nas-0b01\n---\n# Waits on a memo\n",
			"Tasks/a6.md":         "---\nid: 20261110-090500-nas-00a6\nblocked_by: day-2026-11-14#08:00\n---\n# Waits on an entry the page does not have\n",
			"Tasks/a7.md":         "---\nid: 20261110-090600-nas-00a7\nblocked_by: day-2026-11-14#09:30-2\n---\n# Waits on a repeated minute\n",
		}, []string{"Tasks/a2.md:3 rec-ref-page", "Tasks/a4.md:3 rec-derived", "Tasks/a6.md:3 rec-ref-page", "Tasks/a7.md:3 rec-derived-minute"}},
		// Where the path holds a date, a declared date field that differs from it
		// is reported on the field's line; a field that agrees, and a page
		// with no field, are not.
		{"a date field and the path's date", map[string]string{
			settingsFile: head3 + folders3 + "  'Events/': {kind: event}\nkinds:\n  event:\n    path: '{date} {title}.md'\n    date: happened\nfields:\n  happened: {type: date, kinds: [event]}\n", "lists/area.md": lists,
			"Events/2026-11-10 Party.md": "---\nid: 20261110-090000-nas-0071\nhappened: 2026-11-11\n---\n# The field and the path differ\n",
			"Events/2026-11-12 Fair.md":  "---\nid: 20261112-090000-nas-0072\nhappened: 2026-11-12\n---\n# The field and the path agree\n",
			"Events/2026-11-13 Talk.md":  "---\nid: 20261113-090000-nas-0073\n---\n# No field: the path gives the date\n",
		}, []string{"Events/2026-11-10 Party.md:3 page-date-differs"}},
		// A slip in a frontmatter does not hide a page whose kind key stands on a
		// line of its own; without that line, the patterns decide.
		{"a frontmatter that cannot be read, in a store with a kind key", map[string]string{
			settingsFile: strings.Replace(byKey, "kind_key:", "  'Diary/': {kind: diary}\nkind_key:", 1) + "  diary:\n    path: '{date}.md'\n    id: date\n    date: day\nfields:\n  day: {type: date, kinds: [diary]}\n", "lists/area.md": lists,
			"elsewhere/broken.md": "---\ntype: ref\ntopic: [storage\n---\n# The kind on a line of its own, a slip below it\n",
			"elsewhere/open.md":   "---\ntype: ref\nid: 20261114-090000-nas-0041\n# Never closed\n",
			"elsewhere/other.md":  "---\ntype: [ref\n---\n# The kind is not one value: the store's own file\n",
			"elsewhere/diary.md":  "---\ntype: diary\n---\n# A diary page off its path, its day not written\n",
			"refs/unread.md":      "---\nid: [20261114-090000-nas-0042\n---\n# No type: line, on the pattern\n",
		}, []string{"elsewhere/broken.md:1 page-yaml", "elsewhere/diary.md:1 page-no-date-id-field", "elsewhere/open.md:1 page-frontmatter-open",
			"refs/unread.md:1 page-yaml", "refs/unread.md:1 page-folder-kind-unread"}},
		{"detail and links on pages", map[string]string{
			settingsFile:    head3 + folders3 + "  'Memos/': {kind: memo}\ndetail: true\ntree: {levels: [area, part]}\nkinds:\n  memo: {path: '{title}.md', topic: required}\n",
			"lists/area.md": "- storage: Disks.\n  - nas: The NAS.\n- network: Routers.\n  - wifi: Wi-Fi.\n",
			"Memos/a.md":    "---\nid: 20261114-090000-nas-0051\ntopic: storage\ndetail: [nas]\n---\n# A\n",
			"Memos/b.md":    "---\nid: 20261114-090000-nas-0052\ntopic: storage\ndetail: [wifi]\n---\n# B\n",
			"Memos/c.md":    "---\nid: 20261114-090000-nas-0053\ntopic: \"[[storage]]\"\n---\n# C\n",
		}, []string{"Memos/b.md:4 page-detail-child", "Memos/c.md:3 rec-link"}},
		// Keys of the store's own hold whatever they hold; a declared field
		// holds one line, as on a record.
		{"Obsidian's properties, and a declared field on two lines", map[string]string{
			settingsFile: head3 + folders3 + "  'Memos/': {kind: memo}\nkinds:\n  memo: {path: '{title}.md'}\nfields:\n  summary: {type: text}\n", "lists/area.md": lists,
			"Memos/a.md": "---\nid: 20261114-090000-nas-0061\ndescription: |\n  Two lines\n  of text.\nnotes: \"a\\tb\"\ntags: [{x: 1}]\naliases:\n  - A\n---\n# Properties as Obsidian writes them\n",
			"Memos/b.md": "---\nid: 20261114-090000-nas-0062\nsummary: \"line one\\nline two\"\n---\n# A declared field on two lines\n",
		}, []string{"Memos/b.md:3 control"}},
		// A plain value ends at " #": the rest is a comment, reported on any
		// key; a quoted value, a block and a URL's fragment are not cut.
		{"a value cut by a comment", map[string]string{
			settingsFile: head3 + folders3 + "  'Memos/': {kind: memo}\nkinds:\n  memo: {path: '{title}.md'}\n", "lists/area.md": lists,
			"Memos/a.md": "---\nid: 20261114-090000-nas-0081\nnote: waiting on Issue #10 fix\naliases:\n  - A #b\n---\n# Two cut values\n",
			"Memos/b.md": "---\nid: 20261114-090000-nas-0082\nnote: \"waiting on Issue #10 fix\" # why\nurl: http://x/y#z\ndescription: |\n  a #b\n---\n# Nothing cut\n",
		}, []string{"Memos/a.md:3 page-value-cut", "Memos/a.md:5 page-value-cut"}},
		// An empty value whose line ends in a comment: YAML read the value as
		// one; an explicit null and a quoted value are not.
		{"an empty value followed by a comment", map[string]string{
			settingsFile: head3 + folders3 + "  'Memos/': {kind: memo}\nkinds:\n  memo: {path: '{title}.md'}\n", "lists/area.md": lists,
			"Memos/a.md": "---\nid: 20261114-090000-nas-0083\nissue: #10\naliases:\n  - #home\n---\n# Two empty values\n",
			"Memos/b.md": "---\nid: 20261114-090000-nas-0084\nissue: \"#10\"\ndue: ~\nseen: null\n# a comment of its own\n---\n# Nothing empty by a comment\n",
		}, []string{"Memos/a.md:3 page-value-commented", "Memos/a.md:5 page-value-commented"}},
	}
	produced := map[string]bool{"page-folder": true, "page-name": true, "page-title": true}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			c := pageCatalog(t, r.files)
			got := pageFound(c.Problems)
			if !reflect.DeepEqual(got, r.want) {
				t.Errorf("problems:\n got %v\nwant %v", got, r.want)
				for _, p := range c.Problems {
					t.Log(p)
				}
			}
			for _, p := range c.Problems {
				produced[p.Code] = true
				if p.Stops || p.route() != "" || strings.Contains(p.Msg+p.Fix, "%!") {
					t.Errorf("a page's problem stops no writing command, has no repair route and has every argument: %+v", p)
				}
			}
		})
	}
	var missing []string
	for code := range problemText {
		if strings.HasPrefix(code, "page-") && !produced[code] {
			missing = append(missing, code)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("no row produces these problems: %v", missing)
	}
}

// What a page's items hold: ids, dates, parents, states, inherited values.
func TestPageItems(t *testing.T) {
	c := pageCatalog(t, map[string]string{
		settingsFile: head3 + folders3 + "  'Projects/': {kind: project}\nkinds:\n  project:\n    path: '{title}.md'\n    date: created\n    entries:\n      - upper: '## Log'\n        start: '### {date} {title}'\n" +
			"      - upper: '## Steps'\n        start: '- step {title}'\n    checkboxes: ['## Todo']\n    protected: ['## Mine']\nfields:\n  created: {type: date}\n  hours: {type: number, kinds: [project]}\n",
		"lists/area.md": "- storage: Disks.\n",
		"Projects/p.md": "---\nid: 20261101-090000-nas-0a01\ncreated: 2026-11-01\ntopic: storage\nhours: 3\n---\n# P\nIntro.\n\n## Log\n### 2026-11-02 First\nA.\n### 2026-11-02 Second\n\n### 2026-11-03 Third\n## Mine\n### 2026-11-04 Not an entry\n\n" +
			"## Todo\n- [ ] Milk\n  - [x] Oat\n    continued\n  not continued: no deeper than the list marker\n- [-] Milk\n- [ ] Milk\n",
	})
	byID := map[string]*Item{}
	var order []string
	for _, it := range c.Items {
		byID[it.ID] = it
		order = append(order, it.ID)
	}
	const p = "20261101-090000-nas-0a01"
	want := []string{p, p + "/2026-11-02/1", p + "/2026-11-02/2", p + "/2026-11-03/1",
		p + "/x/" + fingerprint("Milk"), p + "/x/" + fingerprint("Oat\ncontinued"),
		p + "/x/" + fingerprint("Milk") + "-2", p + "/x/" + fingerprint("Milk") + "-3"}
	if !reflect.DeepEqual(order, want) {
		t.Fatalf("items:\n got %v\nwant %v", order, want)
	}
	page := byID[want[0]]
	// The page's own text: without its entries and checkboxes.
	ownText := "# P\nIntro.\n\n## Log\n\n## Mine\n### 2026-11-04 Not an entry\n\n## Todo\n  not continued: no deeper than the list marker"
	if page.Date != "2026-11-01" || page.Head != "P" || page.Text != ownText || len(page.Inherited) != 0 {
		t.Errorf("the page: %q %+v", page.Text, page)
	}
	second := byID[want[2]]
	if second.Text != "### 2026-11-02 Second" || second.ParentID != want[0] || second.IDStable || second.Fingerprint != fingerprint("### 2026-11-02 Second") {
		t.Errorf("an entry ends at the next start, its blank lines left out: %+v", second)
	}
	if third := byID[want[3]]; third.Text != "### 2026-11-03 Third" {
		t.Errorf("a protected section ends an entry: %q", third.Text)
	}
	if !reflect.DeepEqual(second.Inherited, []string{"topic", "created", "hours"}) {
		t.Errorf("an entry takes its page's topic and fields: %v", second.Inherited)
	}
	oat := byID[want[5]]
	if oat.ParentID != want[4] || oat.State != "done" || oat.Category != "closed-done" || oat.Date != "" || oat.Head != "Oat" {
		t.Errorf("a nested checkbox: %+v", oat)
	}
	if dropped := byID[want[6]]; dropped.State != "dropped" || dropped.ParentID != want[0] {
		t.Errorf("a dropped checkbox under the page: %+v", dropped)
	}
	// The totals never add an inherited copy: only the page's own hours count.
	q := &findQuery{sums: []*Field{c.S.Field("hours")}, parts: []string{"entry"}}
	if tt := q.totals(c.Items); tt.Sums[0].Sum != "0" {
		t.Errorf("the entries' inherited hours are not summed: %+v", tt.Sums[0])
	}
	q = &findQuery{sums: []*Field{c.S.Field("hours")}}
	if tt := q.totals(c.Items); tt.Sums[0].Sum != "3" || tt.Count != 1 {
		t.Errorf("without --part, records and pages are counted: %+v %+v", tt, tt.Sums[0])
	}
}

// In a line template {date}, {time} and {title} are the built-ins: a field of
// one of those names is the page's, inherited by its entries, never what the
// start line holds there.
func TestBuiltinPlaceholdersAreNotFields(t *testing.T) {
	c := pageCatalog(t, map[string]string{
		settingsFile:    head3 + folders3 + "  'Logs/': {kind: log}\nkinds:\n  log:\n    path: '{title}.md'\n    date: date\n    entries:\n      - start: '### {date} {title}'\nfields:\n  date: {type: date}\n  title: {type: text}\n",
		"lists/area.md": "- storage: Disks.\n",
		"Logs/a.md":     "---\nid: 20261101-090000-nas-0a02\ndate: 2026-11-01\ntitle: The log\n---\n# A\n### 2026-11-05 Fifth\n",
	})
	var entry *Item
	for _, it := range c.Items {
		if it.Part == "entry" {
			entry = it
		}
	}
	if entry == nil || entry.Date != "2026-11-05" || entry.ID != "20261101-090000-nas-0a02/2026-11-05/1" {
		t.Fatalf("the entry's date is its line's {date}: %+v", entry)
	}
	date, title := fieldOf(entry, c.S.Field("date")), fieldOf(entry, c.S.Field("title"))
	if date.One != "2026-11-01" || title.One != "The log" || !reflect.DeepEqual(entry.Inherited, []string{"date", "title"}) {
		t.Errorf("the fields named date and title are the page's: %+v %+v %v", date, title, entry.Inherited)
	}
}

// The fingerprint: NFC, LF, runs of spaces and tabs as one space,
// trimmed; the first 8 hex digits of the SHA-256.
func TestFingerprints(t *testing.T) {
	for _, r := range []struct{ text, want string }{
		{"Compare two models", "ba5a179e"},
		{"  Compare \t two   models \n", "ba5a179e"},
		{"### 2026-11-02 Measured the load\nAbout 180 W.", "4f5b4008"},
		{"### 2026-11-02 Measured the load\r\nAbout 180 W.", "4f5b4008"},
		{"Caf\xc3\xa9", "73473dcc"},  // é written as one character
		{"Cafe\xcc\x81", "73473dcc"}, // e and a combining accent: the same text in NFC
		{"\xe8\xb1\x88", "3efe6ddf"}, // a CJK ideograph
		{"\xef\xa4\x80", "3efe6ddf"}, // its compatibility ideograph, the same in NFC
		{"a \t b\nc", "24b366cf"},
	} {
		if got := fingerprint(r.text); got != r.want {
			t.Errorf("fingerprint(%q) = %s, want %s", r.text, got, r.want)
		}
	}
}

// Path patterns: placeholders that agree, a year or a month that is no date,
// a date that is no day, a pattern without placeholders.
func TestPathPatterns(t *testing.T) {
	for _, r := range []struct {
		pattern, path string
		ok            bool
		date, bad     string
	}{
		{"Daily/{yyyy}/{mm}/{date}.md", "Daily/2026/11/2026-11-14.md", true, "2026-11-14", ""},
		{"Daily/{yyyy}/{mm}/{date}.md", "Daily/2025/11/2026-11-14.md", false, "", ""},
		{"Daily/{yyyy}/{mm}/{dd}.md", "Daily/2026/11/14.md", true, "2026-11-14", ""},
		{"Notes/{title}/{title}.md", "Notes/garden/garden.md", true, "", ""},
		{"Notes/{title}/{title}.md", "Notes/garden/notes.md", false, "", ""},
		{"Notes/{title}.md", "Notes/a/b.md", false, "", ""},
		{"Chat/{yyyy}-{mm}.md", "Chat/2026-11.md", true, "", ""},
		{"Logs/{date}.md", "Logs/2026-02-30.md", true, "", "2026-02-30"},
		{"Logs/{date}.md", "Logs/2026-2-3.md", false, "", ""},
		{"POLICIES.md", "POLICIES.md", true, "", ""},
		{"POLICIES.md", "old/POLICIES.md", false, "", ""},
		{"Old notes (2025)/{title}.md", "Old notes (2025)/x.md", true, "", ""},
		{"ops/{date}_{title}.md", "ops/2026-11-12_ha_restart.md", true, "2026-11-12", ""},
	} {
		ok, date, bad := compilePattern(r.pattern).match(r.path)
		if ok != r.ok || date != r.date || bad != r.bad {
			t.Errorf("%s on %s: %v %q %q, want %v %q %q", r.pattern, r.path, ok, date, bad, r.ok, r.date, r.bad)
		}
	}
}

// Line templates: the whole line; text placeholders take
// as much as they can, typed ones their type or the field's pending text; the
// last text placeholder may be empty with the space before it; a near-miss
// matches the leading part.
func TestLineTemplates(t *testing.T) {
	s := load(t, head3+"fields:\n  hours: {type: number, pending: \"~\"}\n")
	c := &Catalog{S: s, templates: map[string]*lineTemplate{}}
	for _, r := range []struct {
		template, line string
		match, near    bool
		caps           map[string]string
	}{
		{"### {time} {title}", "### 09:30 Checked the UPS", true, false, map[string]string{"time": "09:30", "title": "Checked the UPS"}},
		{"### {time} {title}", "### 21:10", true, false, map[string]string{"time": "21:10", "title": ""}},
		{"### {time} {title}", "### 08:30—no space", false, true, map[string]string{"time": "08:30"}},
		{"### {time} {title}", "### 24:10 Late", false, false, nil},
		{"### {time} {title}", "#### 09:30 Deeper", false, false, nil},
		{"### {date} {title} ({hours} h)", "### 2026-11-14 Fix the - fan (2.5 h)", true, false, map[string]string{"date": "2026-11-14", "title": "Fix the - fan", "hours": "2.5"}},
		{"### {date} {title} ({hours} h)", "### 2026-11-14 Fix (~ h)", true, false, map[string]string{"date": "2026-11-14", "title": "Fix", "hours": "~"}},
		{"### {date} {title} ({hours} h)", "### 2026-11-14 Fix (two h)", false, true, map[string]string{"date": "2026-11-14"}},
		{"### {date} {title} ({hours} h)", "### 2026-13-14 Fix (2 h)", false, false, nil},
		{"## Step {title}", "## Step one", true, false, map[string]string{"title": "one"}},
		{"## Step {title}", "## Step", true, false, map[string]string{"title": ""}},
		{"## Step {title}", "## Steps overview", false, false, nil},
	} {
		lt := c.template(r.template)
		caps, match := lt.matchLine(r.line)
		_, near := lt.startsLike(r.line)
		near = near && !match
		if match != r.match || near != r.near || (match && !reflect.DeepEqual(caps, r.caps)) {
			t.Errorf("%q on %q: match %v %v, near %v; want %v %v, near %v", r.template, r.line, match, caps, near, r.match, r.caps, r.near)
		}
	}
	if c.template("### {time} {title}").firstTyped != "time" || c.template("### {date} {title} ({hours} h)").firstTyped != "date" || c.template("## Step {title}").lead != nil {
		t.Error("the first typed placeholder, and a leading part only where one is typed")
	}
}

// A list value and a link are typed placeholders: a list field
// takes only a value of its list, a link field only a link. A text placeholder
// that is not the template's last placeholder may not be empty.
func TestTypedPlaceholders(t *testing.T) {
	storeIn(t, map[string]string{
		settingsFile:    head3 + folders3 + "fields:\n  room: {type: list}\n  src: {type: link}\n  hours: {type: number}\n",
		"lists/room.md": "- office: The study. (was: study)\n- garage: Beside the house.\n",
	})
	s := loadSettings()
	ls, _ := loadLists(s)
	c := &Catalog{S: s, L: ls, templates: map[string]*lineTemplate{}}
	for _, r := range []struct {
		template, line string
		match, near    bool
		caps           map[string]string
	}{
		{"### {date} {room} {title}", "### 2026-11-14 office Fixed the light", true, false, map[string]string{"date": "2026-11-14", "room": "office", "title": "Fixed the light"}},
		{"### {date} {room} {title}", "### 2026-11-14 study Read", true, false, map[string]string{"date": "2026-11-14", "room": "study", "title": "Read"}},
		// The room is in the leading part: a value outside the list is no start
		// and no near-miss (a mistyped leading typed part is not one).
		{"### {date} {room} {title}", "### 2026-11-14 cellar Cleaned", false, false, nil},
		{"### {date} {title} ({src})", "### 2026-11-14 Read ([[Manual]])", true, false, map[string]string{"date": "2026-11-14", "title": "Read", "src": "[[Manual]]"}},
		{"### {date} {title} ({src})", "### 2026-11-14 Read (the manual)", false, true, nil},
		{"### {date} {title} ({hours} h)", "### 2026-11-14 (2 h)", false, true, nil},
		{"### {date} {title} ({hours} h)", "### 2026-11-14 Fix (2 h)", true, false, map[string]string{"date": "2026-11-14", "title": "Fix", "hours": "2"}},
	} {
		lt := c.template(r.template)
		caps, match := lt.matchLine(r.line)
		_, near := lt.startsLike(r.line)
		near = near && !match
		if match != r.match || near != r.near || (match && !reflect.DeepEqual(caps, r.caps)) {
			t.Errorf("%q on %q: match %v %v, near %v; want %v %v, near %v", r.template, r.line, match, caps, near, r.match, r.caps, r.near)
		}
	}
}

// A near-miss entry's own values cannot be read from its line: totals leave
// them out as invalid. In this example the title takes as much as it
// can, the hours stay at the end of the line.
func TestNearMissValues(t *testing.T) {
	c := pageCatalog(t, map[string]string{
		settingsFile:    head3 + folders3 + "  'Work/': {kind: work}\nkinds:\n  work:\n    path: '{title}.md'\n    entries:\n      - start: '### {date} {title} [{hour}h]'\nfields:\n  hour: {type: number, pending: \"~\"}\n",
		"lists/area.md": "- storage: Disks.\n",
		"Work/w.md":     "---\nid: 20261101-090000-nas-0c01\nhour: 5\n---\n# W\n### 2026-11-13 Port module [3] [2h]\n### 2026-11-14 Fix [v2h]\n### 2026-11-15 Plan [~h]\n",
		"records/2026-11/10/20261110-090000-nas-0001.md": recText("20261110-090000-nas-0001", "note", "topic: storage", "A note."),
	})
	var entries []*Item
	for _, it := range c.Items {
		if it.Part == "entry" {
			entries = append(entries, it)
		}
	}
	if len(entries) != 3 || entries[0].Head != "### 2026-11-13 Port module [3] [2h]" || !entries[1].Invalid {
		t.Fatalf("entries: %+v", entries)
	}
	hour := c.S.Field("hour")
	if fv := fieldOf(entries[0], hour); fv.State != "value" || fv.One != "2" {
		t.Errorf("the hours at the end of the line: %+v", fv)
	}
	if fv := fieldOf(entries[1], hour); fv.State != "invalid" || contains(entries[1].Inherited, "hour") {
		t.Errorf("a near-miss's hours are invalid, not its page's: %+v %v", fv, entries[1].Inherited)
	}
	q := &findQuery{parts: []string{"entry"}, sums: []*Field{hour}}
	if tt := q.totals(c.Items); tt.Count != 3 || tt.Sums[0].Sum != "2" || tt.Sums[0].Pending != 1 || tt.Sums[0].Invalid != 1 {
		t.Errorf("the sum leaves the near-miss out as invalid: %+v %+v", tt, tt.Sums[0])
	}
	// With --part entry the totals count the entries instead of the records
	// listed with them.
	q = &findQuery{parts: []string{"record", "entry"}, by: []byKey{{arg: "kind", what: "kind"}}}
	if tt := q.totals(c.Items); tt.Count != 3 {
		t.Errorf("with --part record --part entry the entries are counted: %+v", tt)
	}
}

// Code blocks as CommonMark fences them: a fence is closed by one of the same
// character, at least as long, with nothing after it.
func TestCodeFences(t *testing.T) {
	c := pageCatalog(t, map[string]string{
		settingsFile:    head3 + folders3 + "  'Logs/': {kind: log}\nkinds:\n  log:\n    path: '{title}.md'\n    entries:\n      - start: '### {date} {title}'\n",
		"lists/area.md": "- storage: Disks.\n",
		"Logs/l.md": "---\nid: 20261101-090000-nas-0d01\n---\n# L\n### 2026-11-01 One\n````\n### 2026-11-02 Inside four backticks\n```\n### 2026-11-03 Still inside\n````\n" +
			"### 2026-11-04 Two\n~~~\n~~~ info\n### 2026-11-05 Inside tildes\n~~~\n### 2026-11-06 Three\n    ```\n### 2026-11-07 Four, after an indented line\n",
	})
	var got []string
	for _, it := range c.Items {
		if it.Part == "entry" {
			got = append(got, it.Date)
		}
	}
	if want := []string{"2026-11-01", "2026-11-04", "2026-11-06", "2026-11-07"}; !reflect.DeepEqual(got, want) {
		t.Errorf("entries: %v, want %v", got, want)
	}
}

// A problem whose line moved is the one the store held before: a line added
// above it brings nothing new.
func TestIntroducedIgnoresLineMoves(t *testing.T) {
	before := []Problem{newProblem("a.md", 7, "page-no-id"), newProblem("a.md", 9, "page-near-miss", "### x", "### {time} {title}")}
	after := []Problem{newProblem("a.md", 8, "page-no-id"), newProblem("a.md", 10, "page-near-miss", "### x", "### {time} {title}"),
		newProblem("a.md", 12, "page-near-miss", "### x", "### {time} {title}")}
	if got := introduced(before, after); len(got) != 1 || got[0].Line != 12 {
		t.Errorf("introduced: %v", got)
	}
}

// Edges of reading pages: a day page's untimed text is its own;
// a minute repeated across two entry sections counts on one page; a page
// with a byte order mark and CRLF line endings reads as normalized and is
// listed for it; a symbolic link where a kind points is not read.
func TestPageReadingEdges(t *testing.T) {
	dir := storeIn(t, map[string]string{
		settingsFile: head3 + folders3 + "  'Daily/': {kind: day}\nkinds:\n  day:\n    path: '{date}.md'\n    id: date\n    topic: none\n    entries:\n" +
			"      - {upper: '## Entries', lower: '## Conversations', start: '### {time} {title}'}\n      - {upper: '## Conversations', start: '### {time} {title}'}\n",
		"lists/area.md":       "- storage: Disks.\n",
		"Daily/2026-11-14.md": "# 2026-11-14\n\n## Entries\nWoke early.\n### 09:30 Walk\nPark.\n\n## Conversations\n### 09:30 agent\nAbout the walk.\n",
		"Daily/2026-11-15.md": "\xef\xbb\xbf# 2026-11-15\r\n\r\n## Entries\r\n### 08:00 Tea\r\nGreen.\r\n",
		"Real/2026-11-16.md":  "# 2026-11-16\n",
	})
	needSymlink(t)
	if err := os.Symlink(filepath.Join(dir, "Real", "2026-11-16.md"), filepath.Join(dir, "Daily", "2026-11-16.md")); err != nil {
		t.Fatal(err)
	}
	sto := loadStore(diskSource{})
	byID := map[string]*Item{}
	for _, it := range sto.Cat.Items {
		byID[it.ID] = it
	}
	if day := byID["day-2026-11-14"]; day == nil || !strings.Contains(day.Text, "Woke early.") {
		t.Errorf("the day's untimed text is the page's own: %+v", day)
	}
	if byID["day-2026-11-14#09:30"] == nil || byID["day-2026-11-14#09:30-2"] == nil {
		t.Errorf("one minute in two sections: %v", byID)
	}
	if tea := byID["day-2026-11-15#08:00"]; tea == nil || tea.Fingerprint != fingerprint("### 08:00 Tea\nGreen.") {
		t.Errorf("a page with a byte order mark and CRLF reads as normalized: %+v", tea)
	}
	want := []string{"Daily/2026-11-14.md:9 page-minute-twice", "Daily/2026-11-15.md:1 normalize", "Daily/2026-11-16.md:1 rule-plain"}
	if got := pageFound(sto.Problems); !reflect.DeepEqual(got, want) {
		t.Errorf("problems:\n got %v\nwant %v", got, want)
	}
}

// A hidden file is the store's own, in the hooks as in check, also inside a
// path the store declares.
func TestHiddenFilesInDeclaredPaths(t *testing.T) {
	s := load(t, head3+"paths:\n  'Archive/': {route: ask}\n")
	if !ownPath("Archive/notes.txt", s, nil) || ownPath("Archive/.cache/notes.txt", s, nil) || ownPath("Archive/.DS_Store", s, nil) {
		t.Error("a declared path's files are TopicTree's, its hidden ones the store's own")
	}
}

func TestLinksInEscapes(t *testing.T) {
	for text, want := range map[string][]string{
		`see \[a](nope)`:            nil, // an escaped bracket opens no link
		`see [b\](nope)`:            nil,
		`see [c]\(nope)`:            nil,
		`see \[\[nope]]`:            nil,
		`see \\[d](real.md)`:        {"real.md"}, // an escaped backslash, then a link
		`see [e](my\_file.md)`:      {`my\_file.md`},
		"see `[f](code.md)`":        nil,
		`see [g](real.md) and \[h]`: {"real.md"},
	} {
		var got []string
		for _, l := range linksIn(text) {
			got = append(got, l.target)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("linksIn(%q) = %q, want %q", text, got, want)
		}
	}
}
