package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
	"topictree/internal/gitrun"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

// mem is a source that holds the files given, and nothing else.
func mem(files map[string]string) *overSource {
	o := &overSource{base: noSource{}, put: map[string][]byte{}, gone: map[string]bool{}}
	for p, c := range files {
		o.put[p] = []byte(c)
	}
	return o
}

// with adds records to a store's files: id -> kind, the header's other lines, the text.
func withRecords(base map[string]string, records map[string][3]string) map[string]string {
	files := map[string]string{}
	for k, v := range base {
		files[k] = v
	}
	for id, r := range records {
		files[recPath(id)] = recText(id, r[0], r[1], r[2])
	}
	return files
}

// A value is written so that a YAML reader of either version reads the text
// written: plain where that is safe, quoted where a reader would take it for
// a number, a date, a truth value or nothing.
func TestYAMLScalar(t *testing.T) {
	for in, want := range map[string]string{
		"nas-backup":               "nas-backup",
		"e-mail address":           "e-mail address",
		"NAS backup":               "NAS backup",
		"pages/ups.md":             "pages/ups.md",
		"0f1e2d3c":                 "0f1e2d3c",
		"20261114-203000-nas-b002": "20261114-203000-nas-b002",
		"https://example.com/a?b":  "https://example.com/a?b",
		"備份":                       "備份",
		"2":                        `"2"`,
		"1.5":                      `"1.5"`,
		"-3":                       `"-3"`,
		"1e234567":                 `"1e234567"`,
		"12345678":                 `"12345678"`,
		"0x1f":                     `"0x1f"`,
		"1_000":                    `"1_000"`,
		"1:30":                     `"1:30"`,
		".inf":                     `".inf"`,
		"2026-12-10":               `"2026-12-10"`,
		"2026-12-10T09:30:00":      `"2026-12-10T09:30:00"`,
		"~":                        `"~"`,
		"null":                     `"null"`,
		"yes":                      `"yes"`,
		"No":                       `"No"`,
		"on":                       `"on"`,
		"true":                     `"true"`,
		"":                         `""`,
		" padded":                  `" padded"`,
		"[[Page]]":                 `"[[Page]]"`,
		"- item":                   `"- item"`,
		"key: value":               `"key: value"`,
		"a #comment":               `"a #comment"`,
		"ends:":                    `"ends:"`,
		`say "hi"`:                 `say "hi"`,
		`"quoted"`:                 `"\"quoted\""`,
		`back\slash`:               `back\slash`,
		"*star":                    `"*star"`,
		"&anchor":                  `"&anchor"`,
		"!tag":                     `"!tag"`,
		"@at":                      `"@at"`,
		"%percent":                 `"%percent"`,
	} {
		got := yamlScalar(in)
		if got != want {
			t.Errorf("yamlScalar(%q) = %s, want %s", in, got, want)
		}
		// Read back, as a value and as a list's entry, it is the text written.
		var doc yaml.Node
		if err := yaml.Unmarshal([]byte("k: "+got+"\nl:\n  - "+got+"\n"), &doc); err != nil {
			t.Errorf("%q, written %s, cannot be read back: %v", in, got, err)
			continue
		}
		m := doc.Content[0]
		if v, e := m.Content[1], m.Content[3].Content[0]; v.Value != in || e.Value != in || (in != "" && got == in && v.Tag != "!!str") {
			t.Errorf("%q, written %s, reads back as %q (%s) and %q", in, got, v.Value, v.Tag, e.Value)
		}
	}
}

// A record's keys stand in one order: id, time, kind, host, session, test,
// the kind's keys as kindKeys lists them, the store's fields as the
// settings declare them, clear; lists in block form.
func TestRender(t *testing.T) {
	storeIn(t, map[string]string{settingsFile: head3 + folders3 + "detail: true\ntree: {levels: [area, part]}\nfields:\n  hour: {type: number, kinds: [refile]}\n  room: {type: list, many: true, kinds: [refile]}\n"})
	s := loadSettings()
	d := newDraft("refile")
	d.Test = true
	d.Body = "Summary\nMore."
	d.one["topic"], d.one["ref"], d.one["hour"] = "storage", a1, "2"
	d.many["room"], d.many["also"] = []string{"office", "12"}, []string{"network"}
	d.clear = []string{"detail"}
	want := "---\nid: " + b1 + "\ntime: 2026-11-11T09:00:00\nkind: refile\nhost: nas\nsession: \"12345678\"\ntest: yes\n" +
		"ref: " + a1 + "\ntopic: storage\nalso:\n  - network\n" +
		"hour: \"2\"\nroom:\n  - office\n  - \"12\"\nclear:\n  - detail\n---\nSummary\nMore.\n"
	if got := d.render(b1, "2026-11-11T09:00:00", "nas", "12345678", "", s); got != want {
		t.Errorf("rendered:\n%s\nwant:\n%s", got, want)
	}
	// A record without text ends with its closing line.
	u := newDraft("topic")
	u.one["slug"], u.one["op"] = "ups", "rename"
	u.many["from"] = []string{"power-supply"}
	if got := u.render(b2, "2026-11-11T09:01:00", "nas", "", "", s); got != "---\nid: "+b2+"\ntime: 2026-11-11T09:01:00\nkind: topic\nhost: nas\nslug: ups\nfrom:\n  - power-supply\nop: rename\n---\n" {
		t.Errorf("a record without text:\n%s", got)
	}
	// What TopicTree writes, its reader reads without a problem.
	r, ok := recordOf(recPath(b1), d.render(b1, "2026-11-11T09:00:00", "nas", "12345678", "", s), s)
	if !ok || len(r.Problems) != 0 || r.one["ref"] != a1 || r.fields["hour"].One != "2" || !reflect.DeepEqual(r.lists["clear"], []string{"detail"}) {
		t.Errorf("read back: ok %v, problems %v", ok, r.Problems)
	}
}

// --set: one value per --set on a key with many values; a key with one value
// once; <key>= clears; a key the kind does not take is refused with the keys
// it takes.
func TestApplySets(t *testing.T) {
	storeIn(t, map[string]string{settingsFile: head3 + folders3 + "fields:\n  room: {type: list, kinds: [note, refile]}\n  tag: {type: text, many: true, kinds: [refile]}\n"})
	s := loadSettings()
	sets := func(kind string, fresh bool, pairs ...string) (*draft, string) {
		d := newDraft(kind)
		o := &wopts{}
		for _, p := range pairs {
			k, v, _ := strings.Cut(p, "=")
			o.sets = append(o.sets, setArg{k, v})
		}
		return d, stopsWith(func() { applySets(d, o, s, fresh) })
	}
	d, msg := sets("refile", true, "tag=a=b", "tag=c", "room=office")
	if msg != "" || !reflect.DeepEqual(d.many["tag"], []string{"a=b", "c"}) || d.one["room"] != "office" {
		t.Errorf("a refile's sets: %q %+v %+v", msg, d.one, d.many)
	}
	d, msg = sets("refile", false, "room=", "tag=")
	if msg != "" || !reflect.DeepEqual(d.clear, []string{"room", "tag"}) {
		t.Errorf("clearing on a refile: %q %v", msg, d.clear)
	}
	for _, c := range []struct {
		kind  string
		fresh bool
		pairs []string
		want  string
	}{
		{"note", true, []string{"colour=red"}, "'colour' is not a key --set takes on a note; it takes: room"},
		{"note", true, []string{"owner=owner"}, "'owner' is not a key --set takes on a note; it takes: room"},
		{"fix", true, []string{"room=office"}, "it takes none on a fix in this store"},
		{"refile", true, []string{"room=a", "room=b"}, "--set room is given twice, and room takes one value"},
		{"refile", false, []string{"tag=x", "tag="}, "--set tag is both given a value and cleared"},
		{"refile", true, []string{"tag="}, "a new refile has nothing to clear"},
		{"note", true, []string{"room="}, "a new note has nothing to clear"},
	} {
		if _, msg := sets(c.kind, c.fresh, c.pairs...); !strings.Contains(msg, c.want) {
			t.Errorf("%s %v: %q, want it to say %q", c.kind, c.pairs, msg, c.want)
		}
	}
}

// The problems a change introduces are those the store holds after it and did
// not hold before, counted: a second problem with the same line is new.
func TestIntroduced(t *testing.T) {
	p := func(path string, line int, msg string) Problem {
		return Problem{Path: path, Line: line, Msg: msg, Fix: "f."}
	}
	before := []Problem{p("a", 1, "x."), p("b", 2, "y.")}
	after := []Problem{p("b", 2, "y."), p("a", 1, "x."), p("a", 1, "x."), p("c", 3, "z.")}
	got := introduced(before, after)
	if len(got) != 2 || got[0].Path != "a" || got[1].Path != "c" {
		t.Errorf("introduced: %v", got)
	}
	if len(introduced(after, before)) != 0 {
		t.Error("a store that lost problems introduced some")
	}
	// On the record being written a problem is worded for the command; on
	// another file it names the file.
	rel := recPath(a1)
	own := newProblem(rel, 1, "rec-required", fixed("room"))
	other := newProblem(recPath(a2), 6, "rec-topic-level", "viewer")
	want := "the required field room is missing or empty. Fix: give it: --set room=<value>.\n" +
		"it would bring a problem to " + recPath(a2) + ": topic: 'viewer' sits at the detail level or below it.\nNothing written."
	if got := refusalLines(nil, []Problem{own, other}, rel); got != want {
		t.Errorf("refusal:\n%s\nwant:\n%s", got, want)
	}
}

// A value that a later record replaces no longer counts as a problem:
// a refile, a topic record (format 3 has no progress records). A test record is not such a
// later record, and a later record with a problem of its own takes the
// earlier one's place on the list.
func TestLaterRecordsReplaceValues(t *testing.T) {
	base := map[string]string{settingsFile: head3 + folders3 + "fields:\n  room: {type: list, kinds: [topic]}\n", "lists/area.md": "- storage: Disks.\n- network: Routers.\n",
		"lists/owner.md": "- owner: O.\n", "lists/room.md": "- office: The office.\n"}
	problems := func(records map[string][3]string) string {
		sto := loadStore(mem(withRecords(base, records)))
		got := recFound(sto.Problems)
		sort.Strings(got)
		return strings.Join(got, " ")
	}
	note := [3]string{"note", "topic: stroage\nalso: [netwrok]\n", "A note."}
	if got := problems(map[string][3]string{a1: note}); got != "00a1:6 rec-node 00a1:7 rec-node" {
		t.Errorf("the note alone: %s", got)
	}
	// A refile gives the topic; the also: stays as written unless the refile gives or clears it.
	if got := problems(map[string][3]string{a1: note, a2: {"refile", "ref: " + a1 + "\ntopic: storage\n", "Why."}}); got != "00a1:7 rec-node" {
		t.Errorf("after a refile of the topic: %s", got)
	}
	if got := problems(map[string][3]string{a1: note, a2: {"refile", "ref: " + a1 + "\ntopic: storage\nclear: [also]\n", "Why."}}); got != "" {
		t.Errorf("after a refile that clears also: %s", got)
	}
	if got := problems(map[string][3]string{a1: note, a2: {"refile", "ref: " + a1 + "\ntopic: storage\ntest: yes\n", "Why."}}); got != "00a1:6 rec-node 00a1:7 rec-node 00a2:8 rec-test-target" {
		t.Errorf("after a test refile: %s", got)
	}
	// A refile that names what the tree does not have is not applied: both stay.
	if got := problems(map[string][3]string{a1: note, a2: {"refile", "ref: " + a1 + "\ntopic: nowhere\n", "Why."}}); got != "00a1:6 rec-node 00a1:7 rec-node 00a2:7 rec-node" {
		t.Errorf("after a refile to nowhere: %s", got)
	}
	// A topic's under, also, names, description and fields, by a later topic record.
	topic := [3]string{"topic", "slug: nas\nunder: stroage\nalso: [nas]\nnames: [備份]\nroom: attic\n", "Line one.\nLine two."}
	if got := problems(map[string][3]string{a1: topic}); got != "00a1:10 rec-list-value 00a1:12 rec-topic-lines 00a1:7 rec-node 00a1:8 rec-node 00a1:9 rec-names" &&
		got != "00a1:10 rec-list-value 00a1:12 rec-topic-lines 00a1:7 rec-node 00a1:8 rec-also-top 00a1:9 rec-names" {
		t.Errorf("the topic alone: %s", got)
	}
	later := [3]string{"topic", "slug: nas\nunder: storage\nalso: [network]\nnames: [NAS]\nroom: office\n", "The NAS."}
	if got := problems(map[string][3]string{a1: topic, a2: later}); got != "" {
		t.Errorf("after a topic record that gives every key: %s", got)
	}
	if got := problems(map[string][3]string{a1: topic, a2: {"topic", "slug: nas\nunder: storage\n", ""}}); strings.Contains(got, "00a1:7 ") || !strings.Contains(got, "00a1:9 rec-names") {
		t.Errorf("after a topic record that gives only the home: %s", got)
	}
}

// A test record may not change a record that is not one: it is
// reported and not applied. A test record on a test record is applied.
func TestTestRecordsAreNotApplied(t *testing.T) {
	sto := loadStore(mem(withRecords(smallStore, map[string][3]string{
		a1: {"topic", "slug: nas\nunder: storage\n", "The NAS."},
		a2: {"note", "topic: nas\n", "A real note"},
		a3: {"refile", "ref: " + a2 + "\ntopic: storage\ntest: yes\n", "A test refile."},
		a4: {"topic", "slug: nas\nunder: network\ntest: yes\n", ""},
		a5: {"topic", "slug: wan\nfrom: [nas]\nop: rename\ntest: yes\n", ""},
		b1: {"note", "topic: nas\ntest: yes\n", "A test note."},
		b2: {"fix", "ref: " + b1 + "\ntest: yes\n", "A test fix of a test note."},
		b3: {"topic", "slug: trial\nunder: storage\ntest: yes\n", "A test topic."},
		b4: {"topic", "slug: trial\nunder: network\ntest: yes\n", ""},
		b5: {"note", "topic: nas\nparent: " + a2 + "\ntest: yes\n", "x"},
	})))
	c := sto.Cat
	got := recFound(sto.Problems)
	sort.Strings(got)
	// b5's parent is no key of a note: that is its only problem; filing a test
	// record under a real topic is no change of the topic.
	if want := "00a3:8 rec-test-target 00a4:8 rec-test-target 00a5:9 rec-test-target 00b5:7 rec-unknown-key"; strings.Join(got, " ") != want {
		t.Errorf("problems: %v\nwant %s", got, want)
	}
	it := itemOf(c)
	if note := it("00a2"); shownTopic(note) != "nas" {
		t.Errorf("the note a test record refiled: %s", shownTopic(note))
	}
	if n := c.resolve("nas"); n == nil || n.Name != "nas" || parentOf(n).Name != "storage" || c.resolve("wan") != nil {
		t.Errorf("the topic a test record moved and renamed: %+v", n)
	}
	if n := c.resolve("trial"); n == nil || parentOf(n).Name != "network" {
		t.Error("a test record on a test topic was not applied")
	}
	if len(c.fixedBy[b1]) != 1 {
		t.Error("a test fix on a test note was not applied")
	}
	if p := sto.Problems[0]; !strings.Contains(p.String(), "test: yes on a record that changes "+a2+", which is not written for testing.") || !strings.HasSuffix(p.String(), fileRoute) {
		t.Errorf("the problem's line: %s", p)
	}
}

// Records are add-only; a record marked test: yes may be removed; in a
// commit that arrives, a change that repairs a record passes, and so does the
// removal of a file that was no record. A decision's Words never change.
func TestRecordsAddOnlyAndRepairs(t *testing.T) {
	dec := func(topic, said string) string {
		return recText(b1, "decision", "topic: "+topic+"\n", "Keep it."+"\n\n## Words\n"+said+"\n\n## Premises\nNone.\n\n## Overrides\nNothing.\n")
	}
	base := withRecords(smallStore, map[string][3]string{
		a1: {"note", "topic: stroage\n", "A note with a slip in its topic."},
		a2: {"note", "topic: storage\n", "A note without a problem."},
		a3: {"note", "topic: storage\ntest: yes\n", "A test note."},
	})
	base[recPath(b1)] = dec("stroage", "「好」")
	base["records/2026-11/10/notes.md"] = "Not a record.\n"
	check := func(status, path, now string, arriving bool) error {
		after := map[string]string{}
		for k, v := range base {
			after[k] = v
		}
		if status == "D" {
			delete(after, path)
		} else {
			after[path] = now
		}
		ch := &change{before: mem(base), after: mem(after)}
		return ch.fileErr(nameStatus{status: status, path: path, mode: "100644"}, nil, arriving)
	}
	repaired := recText(a1, "note", "topic: storage\n", "A note with a slip in its topic.")
	// A note that only needs normalizing (a decomposed character), and one
	// whose header is not closed.
	const nfd = "Café opened."
	base[recPath(a4)] = recText(a4, "note", "topic: storage\n", nfd)
	open := strings.Replace(recText(a5, "note", "topic: storage\n", "An open header."), "---\nAn open", "An open", 1)
	base[recPath(a5)] = open
	for _, c := range []struct {
		what, status, path, now string
		arriving, ok            bool
	}{
		{"a repair, in the store folder", "M", recPath(a1), repaired, false, false},
		{"a repair that arrives", "M", recPath(a1), repaired, true, true},
		{"a repair that also changes the text", "M", recPath(a1), recText(a1, "note", "topic: storage\n", "Another text."), true, false},
		{"a change that leaves the problem", "M", recPath(a1), recText(a1, "note", "topic: stroage\n", "A note with a slip in its topic."), true, false},
		{"a change of a record without a problem", "M", recPath(a2), recText(a2, "note", "topic: network\n", "A note without a problem."), true, false},
		{"a repair of a decision's topic", "M", recPath(b1), dec("storage", "「好」"), true, true},
		{"a repair that changes a decision's Words", "M", recPath(b1), dec("storage", "「好的」"), true, false},
		{"the removal of a test record, in the store folder", "D", recPath(a3), "", false, true},
		{"the removal of a record", "D", recPath(a2), "", true, false},
		{"the removal of a file that was no record, arriving", "D", "records/2026-11/10/notes.md", "", true, true},
		{"the removal of a file that was no record, in the store folder", "D", "records/2026-11/10/notes.md", "", false, false},
		{"a new record", "A", recPath(b2), recText(b2, "note", "topic: storage\n", "New."), false, true},
		{"normalizing alone, arriving", "M", recPath(a4), recText(a4, "note", "topic: storage\n", "Café opened."), true, true},
		{"normalizing and a new text, arriving", "M", recPath(a4), recText(a4, "note", "topic: storage\n", "Another text."), true, false},
		{"normalizing and a new topic, arriving", "M", recPath(a4), recText(a4, "note", "topic: network\n", "Café opened."), true, false},
		{"an open header closed, arriving", "M", recPath(a5), recText(a5, "note", "topic: storage\n", "An open header."), true, true},
		{"an open header closed and the text changed, arriving", "M", recPath(a5), recText(a5, "note", "topic: storage\n", "Another text."), true, false},
	} {
		if err := check(c.status, c.path, c.now, c.arriving); (err == nil) != c.ok {
			t.Errorf("%s: %v", c.what, err)
		}
	}
}

// topictree.yaml and the list files are short texts, like records: a larger
// file is not read.
func TestSizeCaps(t *testing.T) {
	big := strings.Repeat("# padding padding padding padding padding\n", maxListSize/40)
	sto := loadStore(mem(map[string]string{settingsFile: head + big}))
	if s := sto.Settings; s.NotPlain == "" || !strings.Contains(sto.unusable(), "a settings file holds at most") || found(sto.Problems)[0] != "1 settings-not-plain" {
		t.Errorf("a topictree.yaml over the cap: %q %v", s.NotPlain, found(sto.Problems))
	}
	sto = loadStore(mem(map[string]string{settingsFile: head3 + folders3, "lists/area.md": "- storage: Disks.\n" + big, "lists/owner.md": "- owner: O.\n"}))
	if tree := sto.Lists.Tree; tree.NotRead == "" || len(tree.Values) != 0 || found(sto.Problems)[0] != "lists/area.md:1 list-not-plain" {
		t.Errorf("a list file over the cap: %+v %v", tree, found(sto.Problems))
	}
	if why := sto.unusable(); why != "" {
		t.Errorf("a list file that is not read stops nothing: %s", why)
	}
}

// The duplicate guard: the same kind, test mark, topic, also and text within
// 24 hours of the store's local time.
func TestDuplicateGuard(t *testing.T) {
	sto := loadStore(mem(withRecords(smallStore, map[string][3]string{
		a1: {"topic", "slug: nas\nunder: storage\n", "The NAS."},
		a2: {"note", "topic: nas\nalso: [lan]\n", "The same note."}, // 2026-11-10T09:01:00; lan is an earlier name of network
	})))
	try := func(now, kind, text string, set func(d *draft)) string {
		t.Setenv("TT_TEST_NOW", now)
		d := newDraft(kind)
		d.Body = text
		if set != nil {
			set(d)
		}
		if r := sto.duplicate(d, ""); r != nil {
			return r.ID
		}
		return ""
	}
	note := func(also ...string) func(d *draft) {
		return func(d *draft) { d.one["topic"], d.many["also"] = "nas", also }
	}
	// 09:01 local on the 10th is 01:01 UTC; a day later, 01:00 UTC is inside the window and 01:02 outside.
	if got := try("2026-11-11T01:00:00Z", "note", "The same note.", note("network")); got != a2 {
		t.Errorf("the same note within a day: %q", got)
	}
	if got := try("2026-11-11T01:02:00Z", "note", "The same note.", note("network")); got != "" {
		t.Errorf("the same note after a day: %q", got)
	}
	for what, set := range map[string]func(d *draft){
		"another also": note(), "a test record": func(d *draft) { note("network")(d); d.Test = true },
		"another topic": func(d *draft) { d.one["topic"], d.many["also"] = "storage", []string{"network"} },
	} {
		if got := try("2026-11-11T01:00:00Z", "note", "The same note.", set); got != "" {
			t.Errorf("%s counts as the same: %q", what, got)
		}
	}
}

// A file read through a source is read normalized, and what keeps it from
// being so is noted for check: a byte order mark, CRLF line endings, text
// that is not in NFC.
func TestFilesThatNeedNormalizing(t *testing.T) {
	sto := loadStore(mem(map[string]string{
		settingsFile:     "\xEF\xBB\xBF" + strings.ReplaceAll(head3+folders3, "\n", "\r\n"),
		"lists/area.md":  "- storage: Café.\n",
		"lists/owner.md": "- owner: O.\n",
		recPath(a1):      strings.ReplaceAll(recText(a1, "note", "topic: storage\n", "A note.\n"), "\n", "\r\n"),
	}))
	want := []string{
		"topictree.yaml:1: the file needs normalizing: a byte order mark, CRLF line endings.",
		"lists/area.md:1: the file needs normalizing: text that is not in NFC.",
		recPath(a1) + ":1: the file needs normalizing: CRLF line endings.",
	}
	if len(sto.Problems) != len(want) {
		t.Fatalf("problems: %v", sto.Problems)
	}
	for i, p := range sto.Problems {
		if !strings.HasPrefix(p.String(), want[i]) || p.Stops {
			t.Errorf("problem %d: %s (stops %v)\nwant: %s", i, p, p.Stops, want[i])
		}
	}
	if !strings.HasSuffix(sto.Problems[2].String(), fileRoute) || strings.Contains(sto.Problems[0].String(), "repair") {
		t.Errorf("only a record's line carries a route: %v", sto.Problems)
	}
	if sto.Settings.Zone != "Asia/Taipei" || len(sto.Cat.Records) != 1 {
		t.Error("the files were not read as if they were normalized")
	}
}

// Files laid over a source: what a folder holds, what stands at a path.
func TestOverlaySource(t *testing.T) {
	base := mem(map[string]string{"records/2026-11/10/a.md": "a", "lists/area.md": "x"})
	o := overlay(base, "records/2026-11/16/b.md", []byte("bb"))
	o.gone["lists/area.md"] = true
	names := func(dir string) string {
		var out []string
		ents, _ := o.entries(dir)
		for _, e := range ents {
			out = append(out, e.name+":"+e.kind)
		}
		return strings.Join(out, " ")
	}
	if got := names("records/2026-11"); got != "10:dir 16:dir" {
		t.Errorf("a folder with a file laid over: %s", got)
	}
	if got := names("records/2026-11/16"); got != "b.md:file" {
		t.Errorf("the new folder: %s", got)
	}
	if got := names("lists"); got != "" {
		t.Errorf("a file taken away is still listed: %s", got)
	}
	for p, want := range map[string]string{"records/2026-11/16/b.md": "file", "records/2026-11/16": "dir", "records": "dir", "lists/area.md": "", "nothing": ""} {
		if kind, _ := o.stat(p); kind != want {
			t.Errorf("stat(%s) = %q, want %q", p, kind, want)
		}
	}
	if b, err := o.bytes("records/2026-11/16/b.md"); err != nil || string(b) != "bb" {
		t.Errorf("the file laid over: %q %v", b, err)
	}
	if _, err := o.bytes("lists/area.md"); err == nil {
		t.Error("a file taken away can still be read")
	}
}

// The test clock stands in for the time a record is written at.
func TestClock(t *testing.T) {
	t.Setenv("TT_TEST_NOW", "2026-11-16T01:30:00Z")
	now, fixed := clock()
	if !fixed || now.UTC().Format("2006-01-02T15:04:05") != "2026-11-16T01:30:00" {
		t.Errorf("the test clock: %v %v", now, fixed)
	}
	t.Setenv("TT_TEST_NOW", "not a time")
	if _, fixed := clock(); fixed {
		t.Error("a value that is no instant set the clock")
	}
	storeIn(t, map[string]string{settingsFile: head3 + folders3})
	t.Setenv("TT_TEST_NOW", "2026-11-16T01:30:00Z")
	sto := loadStore(diskSource{})
	if id, tm, rel := sto.allocID("nas"); id != "20261116-093000-nas-0000" || tm != "2026-11-16T09:30:00" || rel != "records/2026-11/16/"+id+".md" {
		t.Errorf("the id under the test clock, in the store's zone: %s %s %s", id, tm, rel)
	}
	if sto.today() != "2026-11-16" {
		t.Errorf("today in the store's zone: %s", sto.today())
	}
}

// check also lists what breaks the rules that need no format, since a file
// that arrived with an ALERT still needs repair: a conflict marker, a line
// that looks like a key or personal data, a page that is no page, a link
// where a page belongs.
func TestFileRules(t *testing.T) {
	dir := storeIn(t, withRecords(smallStore, map[string][3]string{
		a1: {"note", "topic: storage\n", "The token is ghp_ABCDEFGHIJKLMNOPQRSTUV0123"},
		a2: {"decision", "topic: storage\nallow: [mobile number]\n", "Keep it.\n\n## Words\n「手機 0912345678」\n\n## Premises\n手機 0912345678\n\n## Overrides\nNothing.\n"},
	}))
	for p, c := range map[string]string{
		"pages/ok.md":       "# OK\n\nA page.\n",
		"pages/untitled.md": "No title.\n",
		"pages/Bad Name.md": "# X\n",
		"pages/sub/x.md":    "# X\n",
		"pages/marked.md":   "# M\n<<<<<<< HEAD\n",
		"lists/owner.md":    "- owner: reach me at someone@example.com\n",
		settingsFile:        head3 + folders3 + "  'pages/': {kind: page}\nrefuse:\n  personal_data: true\n", // personal data is refused only where a store turns it on
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, p), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	linked := os.Symlink("ok.md", filepath.Join(dir, "pages", "link.md")) == nil
	sto := loadStore(diskSource{})
	var got []string
	for _, p := range sto.Problems {
		got = append(got, p.Path+":"+strconv.Itoa(p.Line)+" "+p.Code)
	}
	want := []string{"lists/owner.md:1 rule-leak", "pages/Bad Name.md:1 page-name"}
	if linked {
		want = append(want, "pages/link.md:1 rule-plain")
	}
	want = append(want, "pages/marked.md:2 rule-conflict", "pages/sub:1 page-folder", "pages/untitled.md:1 page-title",
		recPath(a1)+":8 rule-leak", recPath(a2)+":15 rule-leak")
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems:\n got %v\nwant %v", got, want)
	}
	for _, p := range sto.Problems {
		// A line about a leak names its kind, never the text it matched.
		if strings.Contains(p.String(), "ghp_") || strings.Contains(p.String(), "0912") || strings.Contains(p.String(), "someone@") {
			t.Errorf("a problem repeats what it matched: %s", p)
		}
	}
}

// A record written by hand is held, in the branch check, to what the writing
// commands ask about the record a new one points to: a decision replaces or
// amends one that is in force and on a topic of its own (format 3 has no todo
// and progress records). The store asked is the one the record was
// written to, without the record.
func TestHandBreak(t *testing.T) {
	const b2 = "20261110-100100-nas-00b2"
	dec := "A statement." + sections
	base := map[string][3]string{
		a1: {"decision", "topic: storage\n", dec},
	}
	for _, c := range []struct {
		name  string
		more  map[string][3]string // what the store holds besides
		hand  [3]string            // the record written by hand
		wants string               // part of the sentence that refuses it; "" when nothing does
	}{
		{"a decision that replaces one in force", nil, [3]string{"decision", "topic: storage\nreplaces: " + a1 + "\n", dec}, ""},
		{"a decision that replaces one already replaced", map[string][3]string{a4: {"decision", "topic: storage\nreplaces: " + a1 + "\n", dec}},
			[3]string{"decision", "topic: storage\nreplaces: " + a1 + "\n", dec}, "decision " + a1 + " was already replaced by " + a4 + "; point to that one"},
		{"a decision that amends one already replaced", map[string][3]string{a4: {"decision", "topic: storage\nreplaces: " + a1 + "\n", dec}},
			[3]string{"decision", "topic: storage\namends: " + a1 + "\n", dec}, "was already replaced by " + a4},
		{"a decision that amends one out of force", map[string][3]string{
			a4: {"decision", "topic: storage\namends: " + a1 + "\n", dec}, a5: {"decision", "topic: storage\nreplaces: " + a1 + "\n", dec}},
			[3]string{"decision", "topic: storage\namends: " + a4 + "\n", dec}, "decision " + a4 + " is no longer in force: the decision it amends was replaced by " + a5},
		{"a decision that replaces one on another topic", nil, [3]string{"decision", "topic: network\nreplaces: " + a1 + "\n", dec},
			"is filed under storage, and this decision names none of them"},
		{"a decision that reaches the other's topic through also", nil, [3]string{"decision", "topic: network\nalso: [storage]\nreplaces: " + a1 + "\n", dec}, ""},
		{"a note", nil, [3]string{"note", "topic: storage\n", "A note."}, ""},
	} {
		before := map[string][3]string{}
		for k, v := range base {
			before[k] = v
		}
		for k, v := range c.more {
			before[k] = v
		}
		after := map[string][3]string{b2: c.hand}
		for k, v := range before {
			after[k] = v
		}
		r := loadStore(mem(withRecords(smallStore, after))).Cat.ByID[b2]
		if r == nil {
			t.Fatalf("%s: the record was not read", c.name)
		}
		got := handBreak(loadStore(mem(withRecords(smallStore, before))).Cat, r)
		if (c.wants == "") != (got == "") || !strings.Contains(got, c.wants) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.wants)
		}
		// Only a record that points back in one of these ways has its store read.
		if want := c.hand[0] == "decision"; pointsBack(r) != want {
			t.Errorf("%s: pointsBack is %v", c.name, pointsBack(r))
		}
	}
}

// A hook's output is repeated on one line and cut between characters, never
// inside one.
func TestAllLines(t *testing.T) {
	for _, c := range []struct {
		in   string
		n    int
		want string
	}{
		{"one\n  two\tthree\n", 100, "one two three"},
		{"abcdef", 3, "abc..."},
		{"備份備份", 6, "備份..."},
		{"備份備份", 7, "備份..."},
		{"備份備份", 8, "備份..."},
		{"備份備份", 12, "備份備份"},
	} {
		if got := gitrun.AllLines(c.in, c.n); got != c.want || !utf8.ValidString(got) {
			t.Errorf("gitrun.AllLines(%q, %d) = %q, want %q", c.in, c.n, got, c.want)
		}
	}
}

// Removing a record marked test: yes is allowed even where a real
// record points to it: the pointer is listed by check, not refused. Removing
// a real record that another points to stays a problem the change brings.
func TestRemovedTestRecordsLeavePointers(t *testing.T) {
	base := withRecords(smallStore, map[string][3]string{
		a1: {"note", "topic: storage\ntest: yes\n", "A test note."},
		a2: {"fix", "ref: " + a1 + "\n", "A real fix of it."},
		a3: {"note", "topic: storage\n", "A real note."},
		a4: {"fix", "ref: " + a3 + "\n", "A real fix."},
	})
	gone := func(id string) error {
		after := map[string]string{}
		for k, v := range base {
			after[k] = v
		}
		delete(after, recPath(id))
		return (&change{before: mem(base), after: mem(after)}).formatBreak()
	}
	if err := gone(a1); err != nil {
		t.Errorf("removing the test note: %v", err)
	}
	if err := gone(a3); err == nil || !strings.Contains(err.Error(), "names no record") {
		t.Errorf("removing the real note: %v", err)
	}
}

// The branch check prints its problems as check does: a path, a line,
// the problem and its fix; the same problem once.
func TestBranchLines(t *testing.T) {
	got := branchLines([]string{
		"commit 1234567: the change brings a format problem: records/2026-11/15/x.md:6: topic: 'nosuch' is not in the store's tree. Fix: add the topic first; and 1 more (topictree check file <path> <file> shows a file's problems before it is committed)",
		"records/2026-11/15/x.md:6: topic: 'nosuch' is not in the store's tree. Fix: add the topic first.",
		"records/2026-11/15/y.md: records are add-only (change M); write a correcting record instead",
		"pages/lan.md changes without a change record checking it in",
		"pages/lan.md: commit 89abcde changes it without the change record that checks it in",
		"lists/area.md: line 3 looks like a mobile number; nothing that looks like a key, password or personal contact detail may be written",
		"message of commit 1234567: line 2 looks like an e-mail address",
	})
	want := []string{
		"records/2026-11/15/x.md:6: topic: 'nosuch' is not in the store's tree. Fix: add the topic first.",
		"records/2026-11/15/y.md:1: records are add-only (change M). Fix: Write a correcting record instead.",
		"pages/lan.md:1: changes without a change record checking it in. Fix: Add the change record that checks it in, in the same commit.",
		"pages/lan.md:1: commit 89abcde changes it without the change record that checks it in. Fix: Add the change record that checks it in, in the same commit.",
		"lists/area.md:3: looks like a mobile number. Fix: Nothing that looks like a key, password or personal contact detail may be written.",
		"message of commit 1234567: line 2 looks like an e-mail address",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("branch lines:\n got %q\nwant %q", got, want)
	}
}

// A refused kind is named with its article.
func TestAKind(t *testing.T) {
	for k, want := range map[string]string{"e-mail address": "an e-mail address", "API key": "an API key", "mobile number": "a mobile number",
		"international phone number": "an international phone number", "labelled secret": "a labelled secret"} {
		if got := aKind(k); got != want {
			t.Errorf("aKind(%q) = %q, want %q", k, got, want)
		}
	}
}

// A value given twice is written once (an owner listed twice in now).
func TestOnce(t *testing.T) {
	if got := once([]string{"owner", "partner", "owner"}); !reflect.DeepEqual(got, []string{"owner", "partner"}) {
		t.Errorf("once: %q", got)
	}
}

// formatBreak says which format problem the change introduces: the first
// problem the store holds after it that it did not hold before.
func (ch *change) formatBreak() error {
	bad := ch.formatBreaks(nil)
	if len(bad) == 0 {
		return nil
	}
	return fmt.Errorf("%s", first(bad, "topictree check --staged lists every problem of what is staged"))
}
