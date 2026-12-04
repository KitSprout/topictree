package main

import (
	"reflect"
	"strings"
	"testing"
)

const (
	b1 = "20261111-090000-nas-00b1"
	b2 = "20261111-090100-nas-00b2"
	b3 = "20261111-090200-nas-00b3"
	b4 = "20261111-090300-nas-00b4"
	b5 = "20261111-090400-nas-00b5"
)

// A task's state, owner, recheck and blocked_by are its page's (format 3:
// the todo and progress records' folding is gone); any state of a
// closed category closes it; a task whose page sets no state is in the first
// open state; a store's own field on task pages is the page's.
func TestTaskPageState(t *testing.T) {
	base := map[string]string{
		settingsFile:     head3 + folders3 + "  'tasks/': {kind: task}\nfields:\n  priority: {type: text, kinds: [task]}\nstates:\n  - todo: open\n  - waiting: open\n  - review: open\n  - done: closed-done\n  - void: closed-cancelled\n",
		"lists/area.md":  "- storage: Disks.\n",
		"lists/owner.md": "- owner: O.\n- partner: P.\n",
	}
	page := func(id, more string) string {
		return "---\nid: " + id + "\ntopic: storage\n" + more + "---\n# A task\n"
	}
	c := catalogOf(t, base, nil, map[string]string{
		"tasks/2026-11-10 First.md":  page(a1, "state: waiting\nowner: [owner, partner]\nblocked_by: "+b1+"\npriority: high\n"),
		"tasks/2026-11-11 Second.md": page(b1, "state: void\n"),
		"tasks/2026-11-11 Third.md":  page(b5, ""),
	})
	if len(c.Problems) != 0 {
		t.Fatalf("problems: %v", c.Problems)
	}
	it := itemOf(c)
	first := it("00a1")
	if first.State != "waiting" || first.Category != "open" || !reflect.DeepEqual(first.Owner, []string{"owner", "partner"}) || first.Recheck != "" || first.BlockedBy != b1 {
		t.Errorf("the first task: %+v", first)
	}
	if v := fieldOf(first, c.S.Field("priority")); v.One != "high" {
		t.Errorf("a store's own field on a task page: %q", v.One)
	}
	if second := it("00b1"); second.State != "void" || second.Category != "closed-cancelled" {
		t.Errorf("a closed state closes the task: %+v", second)
	}
	if third := it("00b5"); third.State != "todo" || third.Category != "open" {
		t.Errorf("a task whose page sets no state is in the first open state: %+v", third)
	}
}

// The latest record is the latest time, then the greater id; in a zone with
// daylight saving the repeated hour is ordered as written (a recorded risk).
// The latest refile of a note gives its topic.
func TestLatestRecordWins(t *testing.T) {
	area := "- storage: S.\n- network: N.\n- backup: B.\n"
	c := catalogOf(t, map[string]string{settingsFile: head3 + folders3, "lists/area.md": area}, nil, map[string]string{
		recPath(a1): recText(a1, "note", "topic: storage", "A note."),
		// two refiles at one second: the greater id is the later
		"records/2026-11/10/20261110-100000-nas-00c2.md": recText("20261110-100000-nas-00c2", "refile", "ref: "+a1+"\ntopic: network", "By the greater id."),
		"records/2026-11/10/20261110-100000-nas-00c1.md": recText("20261110-100000-nas-00c1", "refile", "ref: "+a1+"\ntopic: backup", "By the smaller id."),
	})
	if len(c.Problems) != 0 {
		t.Fatalf("problems: %v", c.Problems)
	}
	if it := itemOf(c)("00a1"); shownTopic(it) != "network" {
		t.Errorf("at one time the greater id wins: %q", shownTopic(it))
	}
	// 2026-10-25 02:30 comes twice in Europe/Berlin; the record written second
	// carries the later id only by its hex part, and nothing tells the two apart.
	c = catalogOf(t, map[string]string{settingsFile: "owners: [o@example.com]\ntimezone: Europe/Berlin\nformat: 3\n" + folders3, "lists/area.md": area}, nil, map[string]string{
		"records/2026-10/25/20261025-020000-nas-00d1.md": recText("20261025-020000-nas-00d1", "note", "topic: storage", "A note."),
		"records/2026-10/25/20261025-023000-nas-00d3.md": recText("20261025-023000-nas-00d3", "refile", "ref: 20261025-020000-nas-00d1\ntopic: network", "02:30, the first time."),
		"records/2026-10/25/20261025-021500-nas-00d2.md": recText("20261025-021500-nas-00d2", "refile", "ref: 20261025-020000-nas-00d1\ntopic: backup", "02:15, the second time: written later, read as earlier."),
	})
	if len(c.Problems) != 0 {
		t.Fatalf("problems: %v", c.Problems)
	}
	if it := itemOf(c)("00d1"); shownTopic(it) != "network" {
		t.Errorf("records in a repeated hour are ordered by the time written: %q", shownTopic(it))
	}
}

// A refile replaces only what it names; a change of topic clears the detail
// unless it gives one; the latest refile wins; fix records follow the note
// they refer to.
func TestRefiles(t *testing.T) {
	base := map[string]string{
		settingsFile:     head3 + folders3 + "detail: true\ntree: {levels: [group, domain, part]}\n",
		"lists/group.md": "- hardware: H.\n  - sensor: S.\n    - imu: I.\n    - tof: T.\n  - power: P.\n    - cell: C.\n- software: W.\n  - tool: L.\n",
	}
	c := catalogOf(t, base, map[string][3]string{
		a1: {"note", "topic: sensor\nalso: [tool]\ndetail: [imu]\n", "A note."},
		a2: {"note", "topic: sensor\ndetail: [imu, tof]\n", "A second note."},
		a3: {"fix", "ref: " + a2 + "\n", "A fix of the second note."},
		a4: {"fix", "ref: " + a2 + "\n", "Another fix of it."},
		a5: {"decision", "topic: sensor\nalso: [tool]\n", "A decision." + sections},
		// the note: the same topic, new also; then another topic without a detail
		b1: {"refile", "ref: " + a1 + "\ntopic: sensor\nalso: [power]\n", "Also power."},
		b2: {"refile", "ref: " + a1 + "\ntopic: power\n", "It is about power."},
		// the second note: another topic with its own detail
		b3: {"refile", "ref: " + a2 + "\ntopic: power\ndetail: [cell]\n", "The cell."},
		// the decision: also cleared
		b4: {"refile", "ref: " + a5 + "\ntopic: sensor\nclear: [also]\n", "Not the tool."},
	}, nil)
	if len(c.Problems) != 0 {
		t.Fatalf("problems: %v", c.Problems)
	}
	place := func(tail string) string {
		it := itemOf(c)(tail)
		p := it.Place
		return shownTopic(it) + " also=" + strings.Join(p.also, "+") + " detail=" + strings.Join(p.detail, "+") + " inherited=" + strings.Join(it.Inherited, "+")
	}
	for tail, want := range map[string]string{
		"00a1": "power also=power detail= inherited=",
		"00a2": "power also= detail=cell inherited=",
		"00a3": "power also= detail=cell inherited=topic+detail",
		"00a4": "power also= detail=cell inherited=topic+detail",
		"00a5": "sensor also= detail= inherited=",
		"00b2": "power also= detail= inherited=",
	} {
		if got := place(tail); got != want {
			t.Errorf("%s: %s, want %s", tail, got, want)
		}
	}
}

// A topic's state folds its records: each key from the latest record that
// writes it, the description from the latest that has one; its item takes the
// latest record's id. A renamed or merged topic is read under its new name.
func TestTopicsFold(t *testing.T) {
	c := catalogOf(t, smallStore, map[string][3]string{
		a1: {"topic", "slug: wifi\nunder: network\nalso: [storage]\nnames: [WiFi, Wi-Fi]\nrelated: [nas]\n", "Wi-Fi at home."},
		a2: {"topic", "slug: nas\nunder: storage\n", "The NAS."},
		a3: {"topic", "slug: wifi\nclear: [names]\n", ""},
		a4: {"topic", "slug: mesh\nfrom: [wifi]\nop: rename\n", "The mesh."},
		a5: {"topic", "slug: wlan\nfrom: [mesh]\nop: rename\nunder: lan\n", ""},
		b1: {"topic", "slug: backup\nunder: nas\n", "Backups."},
		b2: {"topic", "slug: snapshot\nunder: nas\n", "Snapshots."},
		b3: {"topic", "slug: backup\nfrom: [snapshot]\nop: merge\n", ""},
		b4: {"note", "topic: wifi\nalso: [snapshot]\n", "Under the first name."},
		b5: {"note", "topic: snapshot\n", "Under the merged name."},
	}, nil)
	if len(c.Problems) != 0 {
		t.Fatalf("problems: %v", c.Problems)
	}
	var topics []string
	for _, it := range c.Items {
		if it.Kind != "topic" {
			continue
		}
		ts := it.Topic
		topics = append(topics, ts.Node.Name+"<"+canon(ts.Node.Parent).Name+" id="+it.Rec.ID[len(it.Rec.ID)-4:]+" also="+strings.Join(ts.Also, "+")+
			" names="+strings.Join(ts.Names, "+")+" related="+strings.Join(ts.Related, "+")+" from="+strings.Join(ts.From, "+")+" op="+ts.Op+" desc="+it.Text)
	}
	want := []string{
		"nas<storage id=00a2 also= names= related= from= op= desc=The NAS.",
		"wlan<network id=00a5 also=storage names= related=nas from=mesh op=rename desc=The mesh.",
		"backup<nas id=00b3 also= names= related= from=snapshot op=merge desc=Backups.",
	}
	if !reflect.DeepEqual(topics, want) {
		t.Errorf("topics:\n got %q\nwant %q", topics, want)
	}
	for name, want := range map[string]string{"wifi": "wlan", "mesh": "wlan", "wlan": "wlan", "snapshot": "backup", "lan": "network", "nowhere": ""} {
		got := ""
		if n := c.resolve(name); n != nil {
			got = n.Name
		}
		if got != want {
			t.Errorf("%s is read as %q, want %q", name, got, want)
		}
	}
	if it := itemOf(c)("00b4"); shownTopic(it) != "wlan" || !reflect.DeepEqual(it.Place.also, []string{"backup"}) {
		t.Errorf("a record under an earlier name is read under the current one: %s %v", shownTopic(it), it.Place.also)
	}
	if n := c.resolve("backup"); depthOf(n) != 3 || levelValue(n, 1).Name != "storage" || !under(n, c.resolve("nas")) || under(c.resolve("nas"), n) {
		t.Errorf("backup hangs under nas, under storage")
	}
}

// Items are listed by date, those without one last, then by id with the
// numbers inside it compared as numbers.
func TestItemOrder(t *testing.T) {
	for _, r := range [][2]string{
		{"20261110-090000-nas-0001", "20261110-100000-nas-0001"}, {"a/2", "a/10"}, {"p#09:30", "p#09:30-2"}, {"p#09:30-2", "p#09:30-10"},
		{"day-2026-11-09", "day-2026-11-10"}, {"x/2026-11-14/2", "x/2026-11-14/10"}, {"a-01", "a-1x"}, {"x-0009", "x-000a"}, {"x-00ff", "x-0100"}, {"x-000a", "x-0010"}, {"x-0009", "x-0010"}, {"a", "ab"},
	} {
		if !naturalLess(r[0], r[1]) || naturalLess(r[1], r[0]) {
			t.Errorf("%s comes before %s", r[0], r[1])
		}
	}
	if naturalLess("a/2", "a/2") {
		t.Error("an id is not before itself")
	}
	c := catalogOf(t, smallStore, nil, map[string]string{
		recPath(a2): recText(a2, "note", "topic: storage", "Second."),
		recPath(a1): recText(a1, "note", "topic: storage", "First."),
		recPath(b1): "---\nid: " + b1 + "\ntime: never\nkind: note\nhost: nas\ntopic: storage\n---\nNo date.\n",
		"records/2026-10/01/20261001-090000-nas-00e1.md": recText("20261001-090000-nas-00e1", "note", "topic: storage", "Earliest."),
	})
	var got []string
	for _, it := range c.Items {
		got = append(got, it.Rec.ID[len(it.Rec.ID)-4:])
	}
	if want := []string{"00e1", "00a1", "00a2", "00b1"}; !reflect.DeepEqual(got, want) {
		t.Errorf("order %v, want %v", got, want)
	}
}

// A topic's also: holds for everything filed under the topic: an item
// reaches its own also: values, its main topic's and those of every open
// topic above it.
func TestAlsoOfTheTopicsAbove(t *testing.T) {
	c := catalogOf(t, smallStore, map[string][3]string{
		a1: {"topic", "slug: nas\nunder: storage\nalso: [network]\n", "The NAS."},
		a2: {"topic", "slug: backup\nunder: nas\nalso: [media]\n", "Backups."},
		a3: {"topic", "slug: snapshot\nunder: backup\n", "Snapshots."},
		a4: {"note", "topic: snapshot\nalso: [nas]\n", "Two levels below the NAS."},
		a5: {"note", "topic: storage\n", "Under the closed value."},
		b1: {"note", "topic: backup\n", "A note under backup."},
		b2: {"fix", "ref: " + b1 + "\n", "Its fix."},
	}, nil)
	if len(c.Problems) != 0 {
		t.Fatalf("problems: %v", c.Problems)
	}
	names := func(tail string) string {
		var out []string
		for _, n := range itemOf(c)(tail).Reach {
			out = append(out, n.Name)
		}
		return strings.Join(out, " ")
	}
	for tail, want := range map[string]string{
		"00a1": "network", "00a2": "media network", "00a3": "media network", "00a4": "nas media network", "00a5": "", "00b1": "media network", "00b2": "media network",
	} {
		if got := names(tail); got != want {
			t.Errorf("%s reaches %q, want %q", tail, got, want)
		}
	}
	if got := ids(listed(t, c, "--topic", "network")); got != "a1 a2 a3 a4 b1 b2" {
		t.Errorf("find --topic network: %s", got)
	}
	if got := ids(listed(t, c, "--topic", "media")); got != "a2 a3 a4 b1 b2" {
		t.Errorf("find --topic media: %s", got)
	}
	// The JSON's also is the item's own.
	if it := itemOf(c)("00a4"); !reflect.DeepEqual(it.Place.also, []string{"nas"}) {
		t.Errorf("also %v", it.Place.also)
	}
	q := parseFind([]string{"--by", "area", "--by", "also"})
	q.check(c.S)
	want := `{"count":7,"without_topic":0,"unknown_topic":0,"test_left_out":0,"groups":{"area":[{"value":"storage","count":7,"share":100.0}]},` +
		`"involved":{"area":[{"value":"network","count":6},{"value":"media","count":5},{"value":"storage","count":1}],"also":[{"value":"media","count":1},{"value":"nas","count":1},{"value":"network","count":1}]},` +
		`"sums":{},"left_out":{"area":{"pending":0,"invalid":0},"also":{"pending":0,"invalid":0}}}`
	if got := q.totals(c.Items).json(); got != want {
		t.Errorf("totals:\n got %s\nwant %s", got, want)
	}
}
