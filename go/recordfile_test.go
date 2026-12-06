package main

import (
	"fmt"
	"os"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"
)

// recText writes a record whose time, folder and host follow from its id:
// <yyyymmdd>-<hhmmss>-<host>-<hex>. extra holds the header's other lines.
func recText(id, kind, extra, body string) string {
	d, tm := id[:8], id[9:15]
	host := id[16 : len(id)-5]
	head := fmt.Sprintf("---\nid: %s\ntime: %s-%s-%sT%s:%s:%s\nkind: %s\nhost: %s\n", id, d[:4], d[4:6], d[6:], tm[:2], tm[2:4], tm[4:], kind, host)
	if extra != "" {
		head += strings.TrimRight(extra, "\n") + "\n"
	}
	return head + "---\n" + body
}

// recPath gives the path a record's id belongs at.
func recPath(id string) string {
	return "records/" + id[:4] + "-" + id[4:6] + "/" + id[6:8] + "/" + id + ".md"
}

// A small store: a one-level tree, the default states, an owner list; the
// records and lists folders as format 3's paths entries give them.
var smallStore = map[string]string{
	settingsFile:     head3 + folders3,
	"lists/area.md":  "- storage: Disks.\n- network: Routers. (was: lan)\n- media: Old. (retired)\n",
	"lists/owner.md": "- owner: The owner.\n- partner: The second. (was: spouse)\n",
}

// catalogOf reads a store made of the base files and the records given, each
// record as id -> kind, extra header lines and text, or as a path -> content
// when the key holds a slash.
func catalogOf(t *testing.T, base map[string]string, records map[string][3]string, more map[string]string) *Catalog {
	t.Helper()
	files := map[string]string{}
	for k, v := range base {
		files[k] = v
	}
	for id, r := range records {
		files[recPath(id)] = recText(id, r[0], r[1], r[2])
	}
	for k, v := range more {
		files[k] = v
	}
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

// itemOf finds an item by the last part of its id.
func itemOf(c *Catalog) func(string) *Item {
	return func(tail string) *Item {
		for _, it := range c.Items {
			if strings.HasSuffix(it.ID, tail) {
				return it
			}
		}
		return nil
	}
}

// recFound lists problems as "<the id's tail>:<line> <code>".
func recFound(ps []Problem) []string {
	out := []string{}
	for _, p := range ps {
		name := strings.TrimSuffix(p.Path[strings.LastIndex(p.Path, "/")+1:], ".md")
		if i := strings.LastIndex(name, "-"); i >= 0 && strings.HasPrefix(p.Path, "records/2") && len(name) > 20 {
			name = name[i+1:]
		}
		out = append(out, fmt.Sprintf("%s:%d %s", name, p.Line, p.Code))
	}
	return out
}

const (
	sections = "\n\n## Words\n「好」\n\n## Premises\nNone.\n\n## Overrides\nNothing.\n"
	a1       = "20261110-090000-nas-00a1"
	a2       = "20261110-090100-nas-00a2"
	a3       = "20261110-090200-nas-00a3"
	a4       = "20261110-090300-nas-00a4"
	a5       = "20261110-090400-nas-00a5"
)

// Every problem a record can have, each with the file and line it is reported at.
func TestRecordProblems(t *testing.T) {
	detailStore := map[string]string{
		settingsFile:     head3 + folders3 + "detail: true\ntree: {levels: [group, domain, part]}\n",
		"lists/group.md": "- hardware: H.\n  - sensor: S.\n    - imu: I.\n    - tof: T.\n  - power: P.\n",
		"lists/owner.md": "- owner: The owner.\n",
	}
	fieldStore := map[string]string{
		settingsFile: head3 + folders3 + "fields:\n  hour: {type: number, min: 0, max: 24, pending: \"~\", kinds: [note]}\n  due: {type: date, kinds: [note]}\n" +
			"  at: {type: time, kinds: [note]}\n  src: {type: link, kinds: [note]}\n  room: {type: list, kinds: [note]}\n  tag: {type: list, many: true, kinds: [note]}\n" +
			"  must: {type: text, kinds: [decision], required: true}\n  low: {type: number, min: 5, kinds: [note]}\n  high: {type: number, max: 5, kinds: [note]}\n",
		"lists/area.md":  "- storage: Disks.\n",
		"lists/owner.md": "- owner: The owner.\n",
		"lists/room.md":  "- office: The office.\n",
		"lists/tag.md":   "- urgent: Today.\n",
	}
	note := func(extra string) [3]string { return [3]string{"note", "topic: storage\n" + extra, "A note."} }
	rows := []struct {
		name    string
		base    map[string]string
		records map[string][3]string
		more    map[string]string
		want    []string
	}{
		{"todo and progress records in a format-3 store",
			map[string]string{settingsFile: "format: 3\nowners: [o@example.com]\ntimezone: Asia/Taipei\npaths:\n  'records/': {kind: record}\n  'lists/': {kind: list}\n", "lists/area.md": "- storage: Disks.\n"},
			map[string][3]string{a1: {"todo", "topic: storage\n", "A todo"}, a2: {"progress", "ref: " + a1 + "\n", "Progress."}}, nil,
			[]string{"00a1:4 rec-todo3", "00a2:4 rec-todo3"}},
		{"topic links on a kind that takes no topic",
			map[string]string{
				settingsFile:    head3 + folders3 + "  'journal/': {kind: journal}\nkinds:\n  journal: {path: '{date}.md', id: date, topic: none}\n",
				"lists/area.md": "- storage: Disks.\n",
			}, nil,
			map[string]string{"journal/2026-12-01.md": "---\ntopic: storage\nalso: [storage]\ndetail:\n---\n# Journal\n"},
			[]string{"2026-12-01:2 page-topic-none", "2026-12-01:3 page-topic-none", "2026-12-01:4 page-topic-none"}},
		{"files that are not records", smallStore, map[string][3]string{a1: note("")},
			map[string]string{"records/readme.md": "x\n", "records/2026-11/10/notes.txt": "x\n", "records/2026-11/10/deep/" + a2 + ".md": "x\n", "records/.keep": "", "records/2026-11/.DS_Store": "x"},
			[]string{"00a2:1 rec-path", "readme:1 rec-path"}},
		{"no header, an open header, a header that is no map", smallStore, nil,
			map[string]string{recPath(a1): "Just text.\n", recPath(a2): "---\nid: " + a2 + "\nkind: note\n", recPath(a3): "---\n- a\n- b\n---\nx\n", recPath(a4): "---\njust words\n---\nx\n"},
			[]string{"00a1:1 rec-no-header", "00a2:1 rec-open-header", "00a3:2 rec-header-form", "00a4:2 rec-header-form"}},
		{"YAML that cannot be read", smallStore, nil,
			map[string]string{recPath(a1): "---\nid: " + a1 + "\ntopic: [storage\n---\nx\n", recPath(a2): "---\nid: " + a2 + "\n\tkind: note\n---\nx\n"},
			[]string{"00a1:1 rec-yaml", "00a2:1 rec-yaml"}},
		{"the YAML forms records do not use", smallStore, map[string][3]string{
			a1: {"note", "topic: &t storage\nalso: [*t]\nalso: [network]\nsession: !!str abc\n? [a, b]\n: c\n", "A note."},
			a3: {"note", "topic: \"sto\\trage\"\n", "A tab in a value."}},
			map[string]string{recPath(a2): "---\nid: " + a2 + "\nkind: note\n--- second\n---\ntext\n"},
			[]string{"00a1:6 anchor", "00a1:7 alias", "00a1:8 duplicate", "00a1:9 tag", "00a1:10 key-form",
				"00a2:1 rec-missing", "00a2:1 rec-missing", "00a2:1 rec-missing", "00a2:4 documents", "00a3:1 rec-missing", "00a3:6 control"}},
		{"no kind, an unknown kind, no id, an id in another form", smallStore, nil, map[string]string{
			recPath(a1): "---\nid: " + a1 + "\n---\nx\n", recPath(a2): "---\nid: " + a2 + "\nkind: memo\n---\nx\n",
			recPath(a3): "---\nkind: note\n---\nx\n", recPath(a4): "---\nid: note-4\nkind: note\n---\nx\n", recPath(a5): "---\n---\nx\n"},
			[]string{"00a1:1 rec-no-kind", "00a2:3 rec-kind", "00a3:1 rec-no-id", "00a4:2 rec-id", "00a5:1 rec-no-kind"}},
		{"an id that is not the file's name, and one id twice", smallStore, nil, map[string]string{
			recPath(a1): recText(a1, "note", "topic: storage", "First."), recPath(a2): recText(a1, "note", "topic: storage", "Second.")},
			[]string{"00a2:2 rec-id-file", "00a2:2 rec-id-twice"}},
		{"time, folder and host", smallStore, nil, map[string]string{
			recPath(a1): "---\nid: " + a1 + "\ntime: 2026-11-10T09:00:00Z\nkind: note\nhost: nas\ntopic: storage\n---\nx\n",
			recPath(a2): "---\nid: " + a2 + "\ntime: 2026-11-10T10:01:00\nkind: note\nhost: nas\ntopic: storage\n---\nx\n",
			recPath(a3): "---\nid: " + a3 + "\ntime: 2026-13-10T09:02:00\nkind: note\nhost: nas\ntopic: storage\n---\nx\n",
			recPath(a4): "---\nid: " + a4 + "\ntime: 2026-11-10T09:03:00\nkind: note\nhost: NAS\ntopic: storage\n---\nx\n",
			recPath(a5): "---\nid: " + a5 + "\ntime: 2026-11-10T09:04:00\nkind: note\nhost: mac\ntopic: storage\ntest: no\n---\nx\n",
			"records/2026-11/11/" + a1[:21] + "0b1.md":       "---\nid: " + a1[:21] + "0b1\ntime: 2026-11-10T09:00:00\nkind: note\nhost: nas\ntopic: storage\n---\nx\n",
			"records/2026-11/10/20261110-090500-nas-00b2.md": "---\nid: 20261110-090500-nas-00b2\nkind: note\ntopic: storage\ntime: [a]\n---\nx\n"},
			[]string{"00a1:3 rec-time", "00a2:3 rec-id-time", "00a3:3 rec-time", "00a4:5 rec-host", "00a5:5 rec-id-host", "00a5:7 rec-test",
				"00b2:1 rec-missing", "00b2:5 rec-shape", "00b1:1 rec-folder"}},
		{"missing keys", smallStore, map[string][3]string{
			a1: {"decision", "", "D." + sections}, a2: {"fix", "", "F."}, a3: {"change", "", "C."}, a4: {"refile", "", "R."}, a5: {"topic", "", "T."}}, nil,
			[]string{"00a1:1 rec-missing", "00a2:1 rec-missing", "00a3:1 rec-missing", "00a3:1 rec-missing", "00a4:1 rec-missing", "00a4:1 rec-missing", "00a5:1 rec-missing"}},
		{"keys the kind does not carry, and shapes", smallStore, map[string][3]string{
			a1: {"note", "topic: storage\ntopics: storage\nstate: done\nclear: [also]\n", "A note."},
			a2: {"decision", "topic: [storage, network]\nreplaces: [x]\nallow: {a: b}\nalso:\n  - [network]\n", "D." + sections},
			a3: {"fix", "ref: " + a1 + "\nallow: [x]\n", "A fix."}}, nil,
			[]string{"00a1:7 rec-unknown-key", "00a1:8 rec-unknown-key", "00a1:9 rec-unknown-key", "00a2:6 rec-topic-list", "00a2:7 rec-shape", "00a2:8 rec-shape", "00a2:10 rec-shape", "00a3:7 rec-unknown-key"}},
		{"texts", smallStore, map[string][3]string{
			a1: {"note", "topic: storage", ""}, a2: {"decision", "topic: storage", "D.\n\n## Words\n「好」\n\n## Premises\n\n## Other\nx"},
			a3: {"decision", "topic: storage\nreplaces: " + a2 + "\namends: " + a2 + "\nallow: [nonsense, e-mail address]\n", "## Words\nw\n\n## Premises\np\n\n## Overrides\no"},
			a4: {"decision", "topic: storage", ""}}, nil,
			[]string{"00a1:1 rec-no-text", "00a2:8 rec-sections", "00a3:8 rec-both", "00a3:9 rec-allow", "00a3:11 rec-no-statement", "00a4:1 rec-no-text"}},
		{"change and topic keys", smallStore, map[string][3]string{
			a1: {"change", "topic: storage\npage: pages/network.md\nop: deleted\n", "C."},
			a2: {"topic", "slug: nas\nunder: storage\nop: split\nnames: [NAS, 網路硬碟]\n", "The NAS.\nMore."},
			a3: {"topic", "slug: raid\nunder: storage\nop: rename\n", "The array."},
			a4: {"topic", "slug: pool\nunder: storage\nfrom: [raid]\n", "The pool."}}, nil,
			[]string{"00a1:7 rec-page-name", "00a1:8 rec-op", "00a2:8 rec-op", "00a2:9 rec-names", "00a2:11 rec-topic-lines", "00a3:8 rec-from-op", "00a4:8 rec-from-op"}},
		{"format 3: a change record's page by its name, a serial value", map[string]string{
			settingsFile:     head + "format: 3\nfields:\n  q: {type: serial, series: {Q: open}, kinds: [note]}\npaths:\n  'records/': {kind: record}\n  'topics/': {kind: page}\n  'lists/': {kind: list}\n",
			"lists/area.md":  "- storage: Disks.\n- network: Routers.\n",
			"lists/owner.md": "- owner: The owner.\n",
		}, map[string][3]string{
			a1: {"change", "topic: storage\npage: pages/storage.md\n", "Its file name still names the topic."},
			a2: {"change", "topic: storage\npage: topics/network.md\n", "Names another topic's page."},
			a3: {"note", "topic: storage\nq: X1\n", "A note."},
			a4: {"note", "topic: storage\nq: Q1\n", "A note."},
			a5: {"note", "topic: storage\nq: Q1\n", "The same number: a record's value counts."}}, nil,
			[]string{"00a2:7 rec-page-name", "00a3:7 rec-serial", "00a5:7 rec-serial-twice"}},
		{"clear", smallStore, map[string][3]string{
			a1: {"note", "topic: storage\n", "A note."},
			a2: {"refile", "ref: " + a1 + "\ntopic: network\nclear: [also, under]\n", "R."},
			a3: {"topic", "slug: nas\nunder: storage\nclear: [under, names]\n", "The NAS."},
			a4: {"refile", "ref: " + a1 + "\ntopic: network\nclear: [topic, also]\n", "R."}}, nil,
			[]string{"00a2:8 rec-clear", "00a3:8 rec-clear-set", "00a4:8 rec-clear-set"}},
		{"topics and the tree", smallStore, map[string][3]string{
			a1:                         {"topic", "slug: nas\nunder: storage\n", "The NAS."},
			a2:                         {"topic", "slug: Raid_1\nunder: storage\n", "A bad name."},
			a3:                         {"topic", "slug: lan\nunder: storage\n", "An earlier name of a value."},
			a4:                         {"topic", "slug: vpn\nunder: wan\nalso: [nas, storage, \"[[network]]\", moon]\nrelated: [nas, router]\n", "The VPN."},
			a5:                         {"topic", "slug: nas\nunder: nas\n", ""},
			"20261110-090500-nas-00a6": {"topic", "slug: raid\n", ""},
			"20261110-090600-nas-00a7": {"note", "topic: backups\nalso: [lan, \"[[nas]]\", cloud]\n", "A note."},
			"20261110-090700-nas-00a8": {"note", "topic: \"[[nas]]\"\n", "A note."},
			"20261110-090800-nas-00a9": {"topic", "slug: nas2\nunder: \"[[nas]]\"\nfrom: [ghost]\nop: rename\n", "From nothing."}}, nil,
			[]string{"00a2:6 rec-slug", "00a3:6 rec-name-twice", "00a4:7 rec-node", "00a4:8 rec-also-top", "00a4:8 rec-link", "00a4:8 rec-node", "00a4:9 rec-node",
				"00a5:7 rec-cycle", "00a6:1 rec-missing", "00a6:1 rec-no-text", "00a7:6 rec-node", "00a7:7 rec-link", "00a7:7 rec-node", "00a8:6 rec-link", "00a9:7 rec-link", "00a9:8 rec-from"}},
		{"detail", detailStore, map[string][3]string{
			a1: {"note", "topic: sensor\ndetail: [imu, power, gyro]\n", "A note."},
			a2: {"note", "topic: imu\n", "A note."},
			a3: {"topic", "slug: probe\nunder: sensor\n", "A probe."},
			a4: {"note", "topic: probe\n", "Under an open topic at the detail level."},
			a5: {"topic", "slug: drift\nunder: imu\n", "Below the detail level."}}, nil,
			[]string{"00a1:7 rec-node", "00a1:7 rec-detail-child", "00a2:6 rec-topic-level", "00a4:6 rec-topic-level", "00a5:7 rec-under-level"}},
		{"detail where the store has none", smallStore, map[string][3]string{a1: note("detail: [network]\n")}, nil, []string{"00a1:7 rec-detail-off"}},
		{"pointers", smallStore, map[string][3]string{
			a1:                         {"note", "topic: storage", "A note."},
			a2:                         {"decision", "topic: storage\namends: " + a1 + "\n", "D." + sections},
			a3:                         {"fix", "ref: 20261110-090500-nas-00a6\n", "F."},
			a4:                         {"fix", "ref: 20260101-000000-nas-ffff\n", "F."},
			a5:                         {"refile", "ref: " + a3 + "\ntopic: network\n", "R."},
			"20261110-090500-nas-00a6": {"decision", "topic: storage\nreplaces: " + a1 + "\n", "D." + sections},
			"20261110-090600-nas-00a7": {"decision", "topic: storage\namends: 20260101-000000-nas-ffff\n", "D." + sections},
			"20261110-090700-nas-00a8": {"fix", "ref: not-an-id\n", "F."}}, nil,
			[]string{"00a2:7 rec-ref-kind", "00a3:6 rec-ref-kind", "00a4:6 rec-ref", "00a5:6 rec-ref-kind", "00a6:7 rec-ref-kind", "00a7:7 rec-ref", "00a8:6 rec-ref-form"}},
		{"field values", fieldStore, map[string][3]string{
			a1: {"note", "topic: storage\nhour: v2\ndue: 2026-02-30\nat: 25:00\nsrc: nowhere\nroom: cellar\ntag: [urgent, late]\n", "A note."},
			a2: {"note", "topic: storage\nhour: 24.5\nlow: 4.99\nhigh: 5.01\nroom: [office]\ntag: {a: b}\n", "A note."},
			a3: {"decision", "topic: storage\n", "A decision without its required field." + sections},
			a4: {"decision", "topic: storage\nmust:\n", "A decision whose required field is empty." + sections}}, nil,
			[]string{"00a1:7 rec-number", "00a1:8 rec-date", "00a1:9 rec-clock", "00a1:10 rec-url", "00a1:11 rec-list-value", "00a1:12 rec-list-value",
				"00a2:7 rec-range", "00a2:8 rec-range", "00a2:9 rec-range", "00a2:10 rec-one", "00a2:11 rec-shape", "00a3:1 rec-required", "00a4:7 rec-required"}},
	}
	// Produced by other tests: TestRecordsAreReadSafely, TestBlockedByAndMissingLists, TestOutputIsBounded,
	// TestTestRecordsAreNotApplied.
	// blocked_by is a task page's (format 3): what it may name is TestPageProblems'.
	produced := map[string]bool{"rec-not-plain": true, "rec-blocked": true, "rec-more": true, "rec-too-large": true, "rec-test-target": true,
		"rec-derived-anchor": true, "rec-ref-page": true, "rec-derived": true, "rec-derived-minute": true}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			c := catalogOf(t, r.base, r.records, r.more)
			got := recFound(c.Problems)
			if !reflect.DeepEqual(got, r.want) {
				t.Errorf("problems:\n got %v\nwant %v", got, r.want)
				for _, p := range c.Problems {
					t.Log(p)
				}
			}
			for _, p := range c.Problems {
				produced[p.Code] = true
				folder := "records/"
				if p.Code == pageTopicDisallowed {
					folder = "journal/"
				}
				if p.Stops || !strings.HasPrefix(p.Path, folder) || strings.Contains(p.Msg+p.Fix, "%!") {
					t.Errorf("a problem names its file, has every argument and allows writes elsewhere: %+v", p)
				}
			}
		})
	}
	var missing []string
	for code := range problemText {
		if strings.HasPrefix(code, "rec-") && !produced[code] {
			missing = append(missing, code)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("no row produces these problems: %v", missing)
	}
	t.Run("a state needs a field allowed only on notes", func(t *testing.T) {
		s := load(t, head3+folders3+"fields:\n  source: {type: text, kinds: [note]}\nstates:\n  - todo: {category: open, needs: [source]}\n  - done: closed-done\n")
		if got := recFound(s.Problems); len(got) != 1 || !strings.HasSuffix(got[0], " state-need-key") || !s.Problems[0].Stops {
			t.Errorf("a state requiring a key unavailable on tasks should stop writes: %v", s.Problems)
		}
	})
}

// What the range of a number field says.
func TestRecordRangeWording(t *testing.T) {
	for _, r := range []struct{ min, max, v, want string }{
		{"0", "24", "25", "0 to 24"}, {"5", "", "4", "5 or more"}, {"", "5", "6", "5 or less"}, {"0", "24", "24", ""}, {"-1.50", "", "-1.5", ""},
	} {
		if got := outOfRange(&Field{Min: r.min, Max: r.max}, r.v); got != r.want {
			t.Errorf("%s in [%s, %s]: %q, want %q", r.v, r.min, r.max, got, r.want)
		}
	}
}

func TestPlainNumber(t *testing.T) {
	for in, want := range map[string]string{"007": "7", "1.50": "1.5", "-0": "0", "-0.0": "0", "0.25": "0.25", "10": "10", "-3.10": "-3.1", "000": "0", "5.000": "5"} {
		if got := plainNumber(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

// A record is never read through a symbolic link, nothing under a path the
// settings close is read, and files whose names start with a dot are no one's.
func TestRecordsAreReadSafely(t *testing.T) {
	base := map[string]string{
		settingsFile:    head3 + folders3 + "  'records/2026-10/': {kind: frozen}\n  'records/2026-11/11/': {route: review}\n",
		"lists/area.md": "- storage: Disks.\n",
	}
	files := map[string]string{
		recPath(a1):                    recText(a1, "note", "topic: storage", "Read."),
		"records/2026-10/15/broken.md": "not a record\n",
		"records/2026-11/11/broken.md": "not a record\n",
		"records/2026-11/10/.hidden":   "x",
		"outside.md":                   recText(a2, "note", "topic: storage", "Outside."),
	}
	for k, v := range base {
		files[k] = v
	}
	dir := storeIn(t, files)
	if runtime.GOOS != "windows" {
		if err := os.Symlink("../../../outside.md", recPath(a2)); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(dir, "records/2026-11/linked"); err != nil {
			t.Fatal(err)
		}
	}
	s := loadSettings()
	ls, _ := loadLists(s)
	c := loadCatalog(s, ls)
	want := []string{"00a2:1 rec-not-plain", "linked:1 rec-not-plain"}
	if runtime.GOOS == "windows" {
		want = []string{}
	}
	if got := recFound(c.Problems); !reflect.DeepEqual(got, want) {
		t.Errorf("problems: %v, want %v", got, want)
	}
	if len(c.Items) != 1 || c.Items[0].Rec.ID != a1 {
		t.Errorf("one record is read: %v", len(c.Items))
	}
}

// A store without a records folder has no records and no problem.
func TestNoRecordsFolder(t *testing.T) {
	c := catalogOf(t, smallStore, nil, nil)
	if len(c.Items) != 0 || len(c.Problems) != 0 {
		t.Errorf("%v %v", c.Items, c.Problems)
	}
	storeIn(t, map[string]string{settingsFile: head3 + folders3, "records": "a file where the folder belongs\n"})
	s := loadSettings()
	ls, _ := loadLists(s)
	if c := loadCatalog(s, ls); len(c.Problems) != 1 || c.Problems[0].Code != "rec-not-plain" {
		t.Errorf("records as a file: %v", c.Problems)
	}
}

// A record's text is read without a BOM, with LF line endings and in NFC, and
// values are read as the text written, never as YAML would type them.
func TestRecordTextAsWritten(t *testing.T) {
	base := map[string]string{
		settingsFile:    head3 + folders3 + "fields:\n  v: {type: text, kinds: [note]}\n  n: {type: number, kinds: [note]}\n  tags: {type: text, many: true, kinds: [note]}\n",
		"lists/area.md": "- storage: Disks.\n",
	}
	nfd := "Cafe\u0301"
	text := "\xEF\xBB\xBF" + strings.ReplaceAll(recText(a1, "note", "topic: storage\nv: yes\nn: 007.50\ntags: [null, ~, 2026]\nsession: 0123456e", "\n\n"+nfd+" first.\nSecond.\n\n\n"), "\n", "\r\n")
	c := catalogOf(t, base, nil, map[string]string{recPath(a1): text})
	if len(c.Problems) != 0 {
		t.Fatalf("problems: %v", c.Problems)
	}
	it := c.Items[0]
	if it.Text != "Caf\u00e9 first.\nSecond." || it.Rec.BodyLine != 14 {
		t.Errorf("text %q at line %d", it.Text, it.Rec.BodyLine)
	}
	if v := fieldOf(it, c.S.Field("v")); v.State != "value" || v.One != "yes" {
		t.Errorf("yes is the text yes: %+v", v)
	}
	if v := fieldOf(it, c.S.Field("n")); v.One != "7.5" {
		t.Errorf("a number is written in one form: %+v", v)
	}
	if v := fieldOf(it, c.S.Field("tags")); !reflect.DeepEqual(v.Many, []string{"null", "~", "2026"}) {
		t.Errorf("null, ~ and 2026 are texts: %+v", v)
	}
	if it.Rec.Session != "0123456e" {
		t.Errorf("session %q", it.Rec.Session)
	}
}

// The four states of a field's value.
func TestFieldValueStates(t *testing.T) {
	base := map[string]string{
		settingsFile: head3 + folders3 + "fields:\n  hour: {type: number, pending: \"~\", kinds: [note]}\n  memo: {type: text, pending: \"\", kinds: [note]}\n" +
			"  plain: {type: text, kinds: [note]}\n  room: {type: list, kinds: [note]}\n  tag: {type: list, many: true, pending: \"?\", kinds: [note]}\n",
		"lists/area.md": "- storage: Disks.\n",
		"lists/room.md": "- living-room: L. (was: lounge)\n- attic: A. (retired)\n",
		"lists/tag.md":  "- urgent: U.\n",
	}
	state := func(extra string) string {
		c := catalogOf(t, base, map[string][3]string{a1: {"note", "topic: storage\n" + extra, "A note."}}, nil)
		var out []string
		for _, fv := range c.Items[0].Fields {
			v := fv.One
			if fv.Field.Many {
				v = strings.Join(fv.Many, "+")
			}
			out = append(out, strings.TrimSuffix(fv.Field.Name+"="+fv.State+":"+v, ":"))
		}
		return strings.Join(out, " ")
	}
	for extra, want := range map[string]string{
		"":                                       "hour=not_recorded memo=not_recorded plain=not_recorded room=not_recorded tag=not_recorded",
		"hour: \"~\"\nmemo:\nplain:\ntag: \"?\"": "hour=pending memo=pending plain=not_recorded room=not_recorded tag=pending",
		"hour: 2\nmemo: \"\"\nplain: \"\"\nroom: lounge\ntag: urgent": "hour=value:2 memo=pending plain=not_recorded room=value:living-room tag=value:urgent",
		"room: attic\ntag: [urgent, urgent]\nhour: -0":                "hour=value:0 memo=not_recorded plain=not_recorded room=value:attic tag=value:urgent+urgent",
		"hour: two\nroom: cellar\ntag: [\"?\", urgent]":               "hour=invalid memo=not_recorded plain=not_recorded room=invalid tag=invalid",
		"tag: []\nroom: []\nhour: []":                                 "hour=not_recorded memo=not_recorded plain=not_recorded room=not_recorded tag=not_recorded",
	} {
		if got := state(extra); got != want {
			t.Errorf("%q:\n got %s\nwant %s", extra, got, want)
		}
	}
}
