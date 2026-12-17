package main

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

// problemsOf reads a small store and gives its problems as "<tail>:<line> <code>".
func problemsOf(t *testing.T, base map[string]string, records map[string][3]string, more map[string]string) (*Catalog, []string) {
	t.Helper()
	c := catalogOf(t, base, records, more)
	return c, recFound(c.Problems)
}

// A required key written as an empty text is missing like one that is not
// written, quoted or not; a topic record without a usable slug says so.
func TestEmptyRequiredKeys(t *testing.T) {
	_, got := problemsOf(t, smallStore, map[string][3]string{
		a1: {"note", "topic: \"\"\n", "A note."},
		a2: {"fix", "ref: ''\n", "F."},
		a3: {"topic", "slug: \"\"\nunder: storage\n", "A topic."},
		a4: {"change", "topic: storage\npage: \"\"\n", "C."},
		a5: {"topic", "slug: nas\nunder: \"\"\n", "The NAS."},
		b1: {"refile", "ref: " + a1 + "\ntopic: ''\n", "R."},
	}, map[string]string{recPath(b2): "---\nid: " + b2 + "\ntime: \"\"\nkind: note\nhost: ''\ntopic: storage\n---\nx\n"})
	want := []string{"00a1:1 rec-missing", "00a2:1 rec-missing", "00a3:1 rec-missing", "00a4:1 rec-missing", "00a5:1 rec-missing",
		"00b1:1 rec-missing", "00b2:1 rec-missing", "00b2:1 rec-missing"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems:\n got %v\nwant %v", got, want)
	}
}

// A required field declared for topics is asked of the folded topic: an
// update, a rename or a merge need not repeat it.
func TestRequiredFieldOnATopic(t *testing.T) {
	base := map[string]string{
		settingsFile:    head3 + folders3 + "fields:\n  room: {type: list, required: true, kinds: [topic]}\n",
		"lists/area.md": "- storage: Disks.\n",
		"lists/room.md": "- office: The office.\n",
	}
	c, got := problemsOf(t, base, map[string][3]string{
		a1: {"topic", "slug: nas\nunder: storage\nroom: office\n", "The NAS."},
		a2: {"topic", "slug: nas\nnames: [NAS]\n", ""},
		a3: {"topic", "slug: nas-box\nfrom: [nas]\nop: rename\n", ""},
		a4: {"topic", "slug: raid\nunder: storage\n", "The array, with no room."},
		a5: {"topic", "slug: raid\nnames: [RAID]\n", ""},
	}, nil)
	if want := []string{"00a5:1 rec-required"}; !reflect.DeepEqual(got, want) {
		t.Errorf("problems: %v, want %v", got, want)
	}
	if fv := fieldOf(itemOf(c)("00a3"), c.S.Field("room")); fv.State != "value" || fv.One != "office" {
		t.Errorf("the renamed topic keeps its room: %+v", fv)
	}
}

// Merging a topic with the topic it hangs under, either way, leaves no cycle
// and no false problem on the records written before.
func TestMergeWithParentOrChild(t *testing.T) {
	// the child goes into its parent
	c, got := problemsOf(t, smallStore, map[string][3]string{
		a1: {"topic", "slug: backup\nunder: storage\n", "Backups."},
		a2: {"topic", "slug: offsite\nunder: backup\n", "Off site."},
		a3: {"topic", "slug: tape\nunder: offsite\n", "Tapes."},
		a4: {"topic", "slug: backup\nfrom: [offsite]\nop: merge\n", ""},
		a5: {"note", "topic: offsite\n", "Under the merged name."},
		b1: {"note", "topic: tape\n", "Below the merged topic."},
	}, nil)
	if len(got) != 0 {
		t.Errorf("child into parent: %v", got)
	}
	for tail, want := range map[string]string{"00a5": "backup", "00b1": "tape"} {
		it := itemOf(c)(tail)
		if shownTopic(it) != want || levelValue(it.Place.topic, 1) == nil || levelValue(it.Place.topic, 1).Name != "storage" {
			t.Errorf("%s: topic %s, under storage %v", tail, shownTopic(it), levelValue(it.Place.topic, 1))
		}
	}
	if n := c.resolve("tape"); parentOf(n) != c.resolve("backup") {
		t.Errorf("what hung under the merged topic hangs under the topic it became")
	}
	// the parent goes into its child, which takes the parent's home
	c, got = problemsOf(t, smallStore, map[string][3]string{
		a1: {"topic", "slug: nas\nunder: storage\n", "The NAS."},
		a2: {"topic", "slug: backup\nunder: nas\n", "Backups."},
		a3: {"topic", "slug: raid\nunder: nas\n", "The array."},
		a4: {"topic", "slug: backup\nfrom: [nas]\nop: merge\n", ""},
		a5: {"note", "topic: backup\n", "A note."},
		b1: {"note", "topic: nas\n", "Under the merged name."},
		b2: {"note", "topic: raid\n", "Under the other child."},
	}, nil)
	if len(got) != 0 {
		t.Errorf("parent into child: %v", got)
	}
	for _, tail := range []string{"00a5", "00b1", "00b2"} {
		it := itemOf(c)(tail)
		if v := levelValue(it.Place.topic, 1); v == nil || v.Name != "storage" {
			t.Errorf("%s (%s) is under storage: %v", tail, shownTopic(it), v)
		}
	}
	if n := c.resolve("raid"); parentOf(n) != c.resolve("backup") || parentOf(c.resolve("backup")).Name != "storage" {
		t.Errorf("backup hangs under storage, and raid under backup")
	}
	if got := ids(listed(t, c, "--topic", "storage")); got != "a4 a3 a5 b1 b2" && got != "a3 a4 a5 b1 b2" {
		t.Errorf("find --topic storage: %s", got)
	}
}

// An under: is read as the tree stood when its record was written, and tried
// again at the end when it named nothing then: a record can be older than the
// topic it names where two machines' clocks disagree. An under: that names
// nothing leaves the topic's earlier home in place.
func TestUnderInTimeOrder(t *testing.T) {
	c, got := problemsOf(t, smallStore, map[string][3]string{
		a1: {"topic", "slug: child\nunder: parent\n", "Written before its parent, by the clocks."},
		a2: {"topic", "slug: parent\nunder: storage\n", "The parent."},
		a3: {"topic", "slug: orphan\nunder: nowhere\n", "Hangs nowhere."},
		a4: {"topic", "slug: parent\nunder: nowhere\n", ""},
		a5: {"topic", "slug: loop\nunder: loop\n", "Under itself, from its first record."},
	}, nil)
	if want := []string{"00a3:7 rec-node", "00a4:7 rec-node", "00a5:7 rec-cycle"}; !reflect.DeepEqual(got, want) {
		t.Errorf("problems: %v, want %v", got, want)
	}
	if n := c.resolve("child"); parentOf(n) != c.resolve("parent") || depthOf(n) != 3 {
		t.Errorf("the child hangs under its parent")
	}
	if n := c.resolve("parent"); parentOf(n) == nil || parentOf(n).Name != "storage" {
		t.Errorf("an under: that names nothing leaves the earlier home")
	}
	var b bytes.Buffer
	printFindJSON(&b, c.Items, nil, c.S, false, nil)
	for _, want := range []string{`"under":"nowhere"`, `"under":"storage"`, `"under":"parent"`, `"slug":"loop","from":[]`} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("the JSON lacks %s:\n%s", want, b.String())
		}
	}
}

// A refile that names a topic or an also: value the tree does not have is
// reported and not applied.
func TestRefileNotApplied(t *testing.T) {
	c, got := problemsOf(t, smallStore, map[string][3]string{
		a1: {"note", "topic: storage\nalso: [network]\n", "A note."},
		a2: {"refile", "ref: " + a1 + "\ntopic: nowhere\n", "To a topic that is not there."},
		a3: {"refile", "ref: " + a1 + "\ntopic: network\nalso: [moon]\n", "With an also: that is not there."},
	}, nil)
	if want := []string{"00a2:7 rec-node", "00a3:8 rec-node"}; !reflect.DeepEqual(got, want) {
		t.Errorf("problems: %v, want %v", got, want)
	}
	if it := itemOf(c)("00a1"); shownTopic(it) != "storage" || !reflect.DeepEqual(it.Place.also, []string{"network"}) || len(it.Problems) != 0 {
		t.Errorf("the note stays where it was: %s %v %v", shownTopic(it), it.Place.also, it.Problems)
	}
}

// blocked_by holds an item's id or a link; an owner list without its file is
// an empty list, so every value is outside it.
func TestBlockedByAndMissingLists(t *testing.T) {
	// blocked_by and owner are a task page's in format 3
	task := func(id, more string) string {
		return "---\nid: " + id + "\ntopic: storage\n" + more + "---\n# A task\n"
	}
	tasks := map[string]string{}
	for k, v := range smallStore {
		tasks[k] = v
	}
	tasks[settingsFile] += "  'tasks/': {kind: task}\n"
	_, got := problemsOf(t, tasks, nil, map[string]string{
		"tasks/t1.md": task(a1, "blocked_by: someday maybe\n"),
		"tasks/t2.md": task(a2, "blocked_by: \"[[Vendor ticket]]\"\n"),
		"tasks/t3.md": task(a3, "blocked_by: \"[ticket](https://example.org/t/1_(a))\"\n"),
		"tasks/t4.md": task(a4, "blocked_by: https://example.org/t/1\n"),
		"tasks/t5.md": task(a5, "blocked_by: "+a1+"\n"),
	})
	if want := []string{"t1:4 rec-blocked"}; !reflect.DeepEqual(got, want) {
		t.Errorf("problems: %v, want %v", got, want)
	}
	base := map[string]string{
		settingsFile:    head3 + folders3 + "  'tasks/': {kind: task}\nfields:\n  room: {type: list, kinds: [note]}\n  src: {type: link, many: true, kinds: [note]}\n",
		"lists/area.md": "- storage: Disks.\n",
	}
	c, got := problemsOf(t, base, map[string][3]string{
		a1: {"note", "topic: storage\nroom: office\nsrc: [\"[[A page]]\", \"[text](https://example.org/a_(b))\", \"https://example.org\", \"mailto:someone\"]\n", "A note."},
	}, map[string]string{"tasks/t2.md": task(a2, "owner: [owner]\n")})
	if want := []string{"00a1:7 rec-list-value", "t2:4 rec-list-value"}; !reflect.DeepEqual(got, want) {
		t.Errorf("a declared list without its file counts as empty: %v, want %v", got, want)
	}
	if fv := fieldOf(itemOf(c)("00a1"), c.S.Field("src")); fv.State != "value" || len(fv.Many) != 4 {
		t.Errorf("the three forms of a link, and a URL of another scheme: %+v", fv)
	}
}

// A value or an entry that cannot be read makes its field invalid, with what
// was written kept: one text on a field that takes one value, a list on a
// field that takes many. Nothing is dropped from a field that stays a value.
func TestFieldsThatCannotBeRead(t *testing.T) {
	base := map[string]string{
		settingsFile: head3 + folders3 + "fields:\n  memo: {type: text, kinds: [note]}\n  tag: {type: text, many: true, kinds: [note]}\n" +
			"  n: {type: number, many: true, kinds: [note]}\n  one: {type: text, kinds: [note]}\n  must: {type: text, required: true, kinds: [note]}\n",
		"lists/area.md": "- storage: Disks.\n",
	}
	c, got := problemsOf(t, base, map[string][3]string{
		a1: {"note", "topic: storage\nmemo: \"a\\tb\"\ntag: [urgent, [nested]]\nn: [1, {a: b}, 2]\none: {k: v}\nmust: |\n  two\n  lines\n", "A note."},
		a2: {"note", "topic: storage\ntag: pricey\none: [x, y]\nmust: m\nalso: [\"\"]\n", "A note."},
	}, nil)
	want := []string{"00a1:7 control", "00a1:8 rec-shape", "00a1:9 rec-shape", "00a1:10 rec-shape", "00a1:11 control", "00a2:8 rec-one"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems:\n got %v\nwant %v", got, want)
	}
	var b bytes.Buffer
	printFindJSON(&b, c.Items, nil, c.S, false, nil)
	for _, want := range []string{
		`"memo":{"state":"invalid","value":null,"raw":"a\tb"}`,
		`"tag":{"state":"invalid","value":null,"raw":["urgent","[nested]"]}`,
		`"n":{"state":"invalid","value":null,"raw":["1","{a: b}","2"]}`,
		`"one":{"state":"invalid","value":null,"raw":"{k: v}"}`,
		`"must":{"state":"invalid","value":null,"raw":"two\nlines\n"}`,
		`"tag":{"state":"value","value":["pricey"]}`,
		`"one":{"state":"invalid","value":null,"raw":"[x, y]"}`,
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("the JSON lacks %s:\n%s", want, b.String())
		}
	}
	// A block scalar holds a line break wherever its key stands in the header.
	_, got = problemsOf(t, smallStore, nil, map[string]string{
		recPath(a1): "---\nid: " + a1 + "\ntime: 2026-11-10T09:00:00\nkind: note\nhost: nas\ntopic: |\n  storage\n---\nLast key.\n",
		recPath(a2): "---\nid: " + a2 + "\ntopic: |\n  storage\ntime: 2026-11-10T09:01:00\nkind: note\nhost: nas\n---\nNot the last key.\n",
	})
	if want := []string{"00a1:1 rec-missing", "00a1:6 control", "00a2:1 rec-missing", "00a2:3 control"}; !reflect.DeepEqual(got, want) {
		t.Errorf("a block scalar: %v, want %v", got, want)
	}
	// An empty entry writes nothing: a topic's also: is not emptied by it.
	c, got = problemsOf(t, smallStore, map[string][3]string{
		a1: {"topic", "slug: nas\nunder: storage\nalso: [network]\n", "The NAS."},
		a2: {"topic", "slug: nas\nalso: [\"\"]\n", ""},
		a3: {"topic", "slug: nas\nalso: [moon]\n", ""},
	}, nil)
	if want := []string{"00a3:7 rec-node"}; !reflect.DeepEqual(got, want) {
		t.Errorf("problems: %v, want %v", got, want)
	}
	if ts := itemOf(c)("00a3").Topic; !reflect.DeepEqual(ts.Also, []string{"network"}) {
		t.Errorf("an empty or unusable also: leaves the topic's also: as it was: %v", ts.Also)
	}
}

// A character YAML reads as a line break is reported and read as a blank,
// and the lines after it keep their numbers.
func TestLineSeparatorInAHeader(t *testing.T) {
	text := "---\nid: " + a1 + "\ntime: 2026-11-10T09:00:00\nkind: note\nhost: nas\nsession: ab\xe2\x80\xa8cd\ntopic: nowhere\n---\nA note.\n"
	c, got := problemsOf(t, smallStore, nil, map[string]string{recPath(a1): text})
	if want := []string{"00a1:6 control", "00a1:7 rec-node"}; !reflect.DeepEqual(got, want) {
		t.Errorf("problems: %v, want %v", got, want)
	}
	if s := c.Items[0].Rec.Session; s != "ab cd" {
		t.Errorf("session %q", s)
	}
}

// A decision's sections are found outside code blocks only, and a decision
// with sections and no text above them says so.
func TestDecisionSectionsAndCodeBlocks(t *testing.T) {
	body := "The decision.\n\n```\n## Words\nnot a section\n```\n\n## Words\n「好」\n\n## Premises\nNone.\n"
	_, got := problemsOf(t, smallStore, map[string][3]string{
		a1: {"decision", "topic: storage", body},
		a2: {"decision", "topic: storage", "## Words\nw\n\n## Premises\np\n\n## Overrides\no"},
	}, nil)
	if want := []string{"00a1:8 rec-sections", "00a2:8 rec-no-statement"}; !reflect.DeepEqual(got, want) {
		t.Errorf("problems: %v, want %v", got, want)
	}
	stmt, sections := sectionsOf(body)
	if stmt != "The decision.\n\n```\n## Words\nnot a section\n```" || sections["Words"] != "「好」" || sections["Overrides"] != "" {
		t.Errorf("stmt %q sections %v", stmt, sections)
	}
}

// Records written in one second: the list and "the latest record" use one
// order, in which a record id's hexadecimal end keeps its plain order.
func TestSameSecondOrder(t *testing.T) {
	id := func(hex string) string { return "20261110-100000-nas-" + hex }
	c := catalogOf(t, smallStore, map[string][3]string{
		a1:         {"note", "topic: storage", "A note"},
		id("0009"): {"refile", "ref: " + a1 + "\ntopic: storage", "By 0009."},
		id("000a"): {"refile", "ref: " + a1 + "\ntopic: network", "By 000a."},
		id("00ff"): {"note", "topic: storage", "ff"},
		id("0100"): {"note", "topic: storage", "100"},
	}, nil)
	var got []string
	for _, it := range c.Items {
		got = append(got, it.Rec.ID[len(it.Rec.ID)-4:])
	}
	if want := []string{"00a1", "0009", "000a", "00ff", "0100"}; !reflect.DeepEqual(got, want) {
		t.Errorf("order %v, want %v", got, want)
	}
	if it := itemOf(c)("00a1"); shownTopic(it) != "network" {
		t.Errorf("the greater id is the later record: %s", shownTopic(it))
	}
}

// A refile is listed when asked for and never counted; a number field's
// values are numbers in the totals as on the items; a topic made only of
// test records is a test item.
func TestTotalsOfRefilesNumbersAndTests(t *testing.T) {
	base := map[string]string{
		settingsFile:    head3 + folders3 + "fields:\n  year: {type: number, kinds: [note]}\n  n: {type: number, many: true, kinds: [note]}\n",
		"lists/area.md": "- storage: Disks.\n- network: Routers.\n",
	}
	c := catalogOf(t, base, map[string][3]string{
		a1: {"note", "topic: storage\nyear: 2019\nn: [1, 2.50]\n", "A note."},
		a2: {"note", "topic: storage\nyear: 2021\nn: [1]\n", "A note."},
		a3: {"refile", "ref: " + a1 + "\ntopic: network\n", "Moved."},
		a4: {"topic", "slug: probe\nunder: storage\ntest: yes\n", "A test topic."},
		a5: {"topic", "slug: probe\nnames: [P]\ntest: yes\n", ""},
		b1: {"topic", "slug: real\nunder: storage\n", "A topic."},
		b2: {"topic", "slug: real\nnames: [R]\n", ""},
	}, nil)
	if len(c.Problems) != 0 {
		t.Fatalf("problems: %v", c.Problems)
	}
	items := listed(t, c, "--kind", "refile", "--kind", "note", "--kind", "topic")
	if got := ids(items); got != "a1 a2 a3 a5 b2" {
		t.Fatalf("listed: %s", got)
	}
	q := parseFind([]string{"--by", "kind", "--by", "field:year", "--by", "n"})
	q.check(c.S)
	want := `{"count":3,"without_topic":0,"unknown_topic":0,"test_left_out":1,` +
		`"groups":{"kind":[{"value":"note","count":2,"share":66.7},{"value":"topic","count":1,"share":33.3}],` +
		`"field:year":[{"value":2019,"count":1,"share":50.0},{"value":2021,"count":1,"share":50.0},{"value":null,"count":1,"share":null}]},` +
		`"involved":{"n":[{"value":1,"count":2},{"value":2.5,"count":1}]},"sums":{},` +
		`"left_out":{"kind":{"pending":0,"invalid":0},"field:year":{"pending":0,"invalid":0},"n":{"pending":0,"invalid":0}}}`
	if got := q.totals(items).json(); got != want {
		t.Errorf("totals:\n got %s\nwant %s", got, want)
	}
	var doc any
	if err := json.Unmarshal([]byte(q.totals(items).json()), &doc); err != nil {
		t.Errorf("not JSON: %v", err)
	}
	if !itemOf(c)("00a5").Test || itemOf(c)("00b2").Test {
		t.Errorf("a topic is a test item only when every one of its records is")
	}
	if got := ids(listed(t, c, "--state", "closed-cancelled")); got != "" {
		t.Errorf("no todo is dropped here: %s", got)
	}
}

// Find preserves tabs and escapes other controls in record text. It cuts
// the summary and limits how many problems it shows for a file. A file
// larger than a record may be is not read.
func TestOutputIsBounded(t *testing.T) {
	long := strings.Repeat("word ", 100)
	var keys strings.Builder
	for i := 0; i < 30; i++ {
		keys.WriteString("extra" + string(rune('a'+i%26)) + string(rune('a'+i/26)) + ": x\n")
	}
	c := catalogOf(t, smallStore, map[string][3]string{
		a1: {"note", "topic: storage", "Esc \x1b[31mred\x1b[0m and a tab\there. " + long + "\nSecond \x07\u202e line.\n\nFourth."},
		a2: {"note", "topic: storage\n" + keys.String(), "Thirty keys the kind does not carry."},
	}, map[string]string{"records/2026-11/10/20261110-090500-nas-00a6.md": "---\nid: x\n---\n" + strings.Repeat("x", maxRecordSize)})
	var b bytes.Buffer
	c.printFindText(&b, c.Items[:1], nil, true)
	line, _, _ := strings.Cut(b.String(), "\n")
	const escaped = "Esc \\x1b[31mred\\x1b[0m and a tab\there."
	if strings.ContainsAny(line, "\x1b\x07\u202e") || !strings.HasSuffix(line, "...  "+a1) || len([]rune(line)) > 300 || !strings.Contains(line, escaped) {
		t.Errorf("line %q", line)
	}
	if out := b.String(); strings.ContainsAny(out, "\x1b\x07\u202e") || !strings.Contains(out, "\n    "+escaped) || !strings.Contains(out, "\n    Second \\a\\u202e line.\n\n    Fourth.\n") {
		t.Errorf("--text: %q", out)
	}
	shown := shownProblems(c.Problems)
	var codes []string
	for _, p := range shown {
		codes = append(codes, p.Code)
	}
	if len(c.Problems) != 31 || len(shown) != maxProblemsShown+2 || codes[maxProblemsShown-1] != "rec-unknown-key" || codes[maxProblemsShown] != "rec-more" || codes[maxProblemsShown+1] != "rec-too-large" {
		t.Errorf("%d problems, %d shown: %v", len(c.Problems), len(shown), codes)
	}
	if got := shown[maxProblemsShown].String(); !strings.Contains(got, ": 10 more problems in this file are not shown. Fix: ") {
		t.Errorf("%s", got)
	}
	if got := shown[maxProblemsShown+1].String(); !strings.HasPrefix(got, "records/2026-11/10/20261110-090500-nas-00a6.md:1: not read: the file holds 1048590 bytes, and a record holds at most 1048576.") {
		t.Errorf("%s", got)
	}
	if len(shownProblems(c.Problems[:5])) != 5 {
		t.Errorf("a few problems are shown as they are")
	}
}

// A folder that cannot be read is reported, not passed over. (Not run as
// root, for whom every folder can be read.)
func TestUnreadableFolder(t *testing.T) {
	skipOnWindows(t, "a folder is made unreadable with mode 000")
	if os.Geteuid() == 0 {
		t.Skip("root reads every folder")
	}
	storeIn(t, map[string]string{settingsFile: head3 + folders3, recPath(a1): recText(a1, "note", "topic: storage", "A note.")})
	if err := os.Chmod("records/2026-11", 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod("records/2026-11", 0o755) })
	s := loadSettings()
	ls, _ := loadLists(s)
	if c := loadCatalog(s, ls); len(c.Problems) != 1 || c.Problems[0].Code != "rec-not-plain" || !strings.Contains(c.Problems[0].Msg, "cannot be read") {
		t.Errorf("%v", c.Problems)
	}
}

// A record laid over the working folder in a folder the disk does not have
// yet (check file, a write tried before it is made) is read, and nothing is
// told of the folder: only one that stands there unread is a problem.
func TestOverlaidRecordInANewFolder(t *testing.T) {
	storeIn(t, map[string]string{settingsFile: head3 + folders3, recPath(a1): recText(a1, "note", "topic: storage", "A note.")})
	s := loadSettings()
	withSource(overlay(diskSource{}, recPath(b1), []byte(recText(b1, "note", "topic: storage", "Another note."))), func() {
		files, ps := recordFiles(s)
		if len(ps) != 0 || strings.Join(files, " ") != recPath(a1)+" "+recPath(b1) {
			t.Errorf("files %v, problems %v", files, ps)
		}
	})
}

// Text is compared in NFC, so a compatibility ideograph and the unified one
// it stands for are one character, in the store and in a word looked for.
func TestCompatibilityIdeographs(t *testing.T) {
	compat, unified := "\xef\xa4\x80", "\xe8\xb1\x88" // U+F900 and U+8C48
	c := catalogOf(t, smallStore, map[string][3]string{
		a1: {"note", "topic: storage", "Written with " + compat + "."},
		a2: {"note", "topic: storage", "Written with " + unified + "."},
	}, nil)
	for _, word := range []string{compat, unified} {
		if got := ids(listed(t, c, word)); got != "a1 a2" {
			t.Errorf("find %q: %s", word, got)
		}
	}
	if c.Items[0].Text != c.Items[1].Text {
		t.Errorf("both texts are read as one: %q %q", c.Items[0].Text, c.Items[1].Text)
	}
}
