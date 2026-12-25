package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestFindOracle compares normal command output with the ordered JSON results.
func TestFindOracle(t *testing.T) {
	root := filepath.Join("..", "tests", "stores")
	stores, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(stores) == 0 {
		t.Fatal("no example stores")
	}
	for _, store := range stores {
		if !store.IsDir() {
			continue
		}
		t.Run(store.Name(), func(t *testing.T) {
			dir := t.TempDir()
			if err := copyTree(filepath.Join(root, store.Name()), dir); err != nil {
				t.Fatal(err)
			}
			t.Chdir(dir)
			nowGoldenEnv(t, dir)
			var document struct {
				Items []struct{ ID, Part, Path string }
			}
			if err := json.Unmarshal([]byte(findOracleRun(t, dir, "--json")), &document); err != nil {
				t.Fatal(err)
			}
			plain := findOracleRun(t, dir)
			if len(document.Items) == 0 {
				if plain != "No items.\n" {
					t.Fatalf("empty result: got %q, want %q", plain, "No items.\n")
				}
				return
			}
			lines := strings.Split(strings.TrimSuffix(plain, "\n"), "\n")
			if len(lines) != len(document.Items) {
				t.Fatalf("got %d text rows for %d JSON items", len(lines), len(document.Items))
			}
			for i, item := range document.Items {
				line := lines[i]
				handle := item.ID
				if handle == "" {
					handle = item.Path
					if item.Part == "entry" || item.Part == "checkbox" {
						_, pos, ok := strings.Cut(line, "  "+handle+":")
						if n, err := strconv.Atoi(pos); ok && err == nil && n > 0 {
							handle += ":" + pos
						}
					}
				}
				if handle == "" || !strings.HasSuffix(line, "  "+handle) {
					t.Fatalf("row %d must end in %q, got %q", i+1, handle, line)
				}
			}
		})
	}
}

func TestFindIDLessRows(t *testing.T) {
	dir := storeIn(t, map[string]string{
		settingsFile: head3 + folders3 + `  'Projects/': {kind: project}
kinds:
  project:
    path: '{title}.md'
    entries:
      - upper: '## Log'
        start: '{date} {title}'
    checkboxes: ['## Todo']
`,
		"Projects/Filter.md": `# Filter

## Log
2026-11-11 1. Replace filter

## Todo
- [ ] Order spares
`,
	})
	nowGoldenEnv(t, dir)
	want := `Totals
  counted: 2
  without a main topic: 2
by kind:
  project  2  100.0%

2026-11-11  entry    (no topic)  1. Replace filter  Projects/Filter.md:4
(no date)   project  (no topic)  Order spares  [todo]  Projects/Filter.md:7
`
	if got := findOracleRun(t, dir, "--part", "entry", "--part", "checkbox", "--by", "kind"); got != want {
		t.Errorf("find rows:\n got\n%swant\n%s", got, want)
	}
}

func findOracleRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	var out, errOut, sayOut bytes.Buffer
	oldState, oldStd := st, std
	defer func() { st, std = oldState, oldStd }()
	st, std = &State{copy: dir, ready: true}, output{out: &out, err: &errOut, say: &sayOut}
	if stop := stopsWith(func() { cmdFind(args) }); stop != "" {
		t.Fatalf("find %v stopped: %s (%s)", args, stop, errOut.String())
	}
	return out.String()
}

// stopsWith runs f and gives the message it stops with; "" when it does not stop.
func stopsWith(f func()) (msg string) {
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(exitErr)
			if !ok {
				panic(r)
			}
			msg = e.msg
		}
	}()
	f()
	return ""
}

func TestDateRange(t *testing.T) {
	for in, want := range map[string]string{
		"2026-11-14":             "2026-11-14 2026-11-14",
		"2026-11-01..2026-11-15": "2026-11-01 2026-11-15",
		"2026-11-14..2026-11-14": "2026-11-14 2026-11-14",
		"2026-11":                "2026-11-01 2026-11-30",
		"2026-02":                "2026-02-01 2026-02-28",
		"2028-02":                "2028-02-01 2028-02-29",
		"2026-12":                "2026-12-01 2026-12-31",
		"2026-Q1":                "2026-01-01 2026-03-31",
		"2026-Q2":                "2026-04-01 2026-06-30",
		"2026-Q3":                "2026-07-01 2026-09-30",
		"2026-Q4":                "2026-10-01 2026-12-31",
		"2026":                   "2026-01-01 2026-12-31",
	} {
		from, to, ok := dateRange(in)
		if !ok || from+" "+to != want {
			t.Errorf("%s: %s %s %v, want %s", in, from, to, ok, want)
		}
	}
	for _, bad := range []string{"", "2026-13", "2026-00", "2026-11-31", "2026-02-29", "2026-Q5", "2026-Q0", "26", "20261114", "2026-11-15..2026-11-01",
		"2026-11..2026-12", "2026-11-01..", "..2026-11-01", "yesterday", "2026-11-14T09:00:00", "2026-1-4", "2026-W46"} {
		if _, _, ok := dateRange(bad); ok {
			t.Errorf("%q is read as a date", bad)
		}
	}
}

func TestPeriod(t *testing.T) {
	for _, r := range [][3]string{
		{"2026-11-10", "week", "2026-W46"}, {"2026-10-15", "week", "2026-W42"}, {"2026-01-01", "week", "2026-W01"}, {"2027-01-01", "week", "2026-W53"},
		{"2025-12-29", "week", "2026-W01"}, {"2026-11-10", "day", "2026-11-10"}, {"2026-11-10", "month", "2026-11"}, {"2026-11-10", "year", "2026"},
		{"2026-01-31", "quarter", "2026-Q1"}, {"2026-04-01", "quarter", "2026-Q2"}, {"2026-09-30", "quarter", "2026-Q3"}, {"2026-12-31", "quarter", "2026-Q4"},
		{"", "day", ""}, {"never", "month", ""},
	} {
		if got := period(r[0], r[1]); got != r[2] {
			t.Errorf("the %s of %s: %s, want %s", r[1], r[0], got, r[2])
		}
	}
}

// Shares add up to 100 and are rounded by largest remainder, the earlier row
// first when two remainders are equal.
func TestShare(t *testing.T) {
	for _, r := range []struct {
		counts []int
		want   string
	}{
		{[]int{1, 1, 1}, "33.4 33.3 33.3"}, {[]int{9, 4, 3, 1}, "52.9 23.5 17.7 5.9"}, {[]int{4, 2}, "66.7 33.3"}, {[]int{3, 2, 1}, "50.0 33.3 16.7"},
		{[]int{1}, "100.0"}, {[]int{1, 1, 1, 1, 1, 1}, "16.7 16.7 16.7 16.7 16.6 16.6"}, {[]int{2, 1, 1, 1, 1, 1}, "28.5 14.3 14.3 14.3 14.3 14.3"}, {nil, ""},
	} {
		var rows []totalsRow
		for _, n := range r.counts {
			rows = append(rows, totalsRow{Count: n})
		}
		share(rows)
		var got []string
		sum := 0
		for _, row := range rows {
			got = append(got, percent(row.Share))
			sum += row.Share
		}
		if strings.Join(got, " ") != r.want || (len(rows) > 0 && sum != 1000) {
			t.Errorf("%v: %v (sum %d), want %s", r.counts, got, sum, r.want)
		}
	}
}

// What find refuses before it reads the store.
func TestFindArguments(t *testing.T) {
	for _, r := range []struct {
		args []string
		want string
	}{
		{[]string{"--limit", "5"}, "find: unknown option --limit; it takes --date, --part, --kind, --topic, --state, --where, --by, --sum, --all-words, --json and --text"},
		{[]string{"-x"}, "find: unknown option -x; it takes --date, --part, --kind, --topic, --state, --where, --by, --sum, --all-words, --json and --text"},
		{[]string{"--kind"}, "find: --kind needs a value"},
		{[]string{"word", "--sum"}, "find: --sum needs a value"},
		{[]string{"--date", "2026-11", "--date", "2026-12"}, "find: give --date once; it takes one day, range, month, quarter or year"},
		{[]string{"--topic", "a", "--topic", "b"}, "find: give --topic once; it takes one node"},
		{[]string{"--state", "open", "--state", "done"}, "find: give --state once; it takes one state or one category"},
		{[]string{"--date", "soon"}, "find: --date 'soon' is not a day (2026-11-14), a range of days (2026-11-01..2026-11-15), a month (2026-11), a quarter (2026-Q4) or a year (2026)"},
		{[]string{"--part", "line"}, "find: --part 'line' is not record, page, entry or checkbox"},
		{[]string{"--part", "record", "--part", "checkbox"}, ""},
		{[]string{"--part", "page", "--part", "entry"}, ""},
		{[]string{"--part", "page", "--part", "checkbox", "--sum", "hour"}, "find: the totals never count a page together with its entries or checkboxes; give --part page without --part entry and --part checkbox, or leave --part page out"},
		{[]string{"--by", "kind", "--part", "entry", "--part", "page"}, "find: the totals never count a page together with its entries or checkboxes; give --part page without --part entry and --part checkbox, or leave --part page out"},
		{[]string{"--by", "kind", "--part", "entry", "--part", "checkbox"}, ""},
	} {
		if got := stopsWith(func() { parseFind(r.args) }); got != r.want {
			t.Errorf("%v:\n got %q\nwant %q", r.args, got, r.want)
		}
	}
	q := parseFind([]string{"Back", "UP", "--kind", "note", "--json", "--kind", "todo", "--by", "area", "--by", "area", "--text", "--part", "record", "Ｃafe\u0301", "--all-words"})
	words := []findWord{{arg: "Back", key: "back"}, {arg: "UP", key: "up"}, {arg: "Ｃafe\u0301", key: "ｃaf\u00e9"}}
	if !reflect.DeepEqual(q.words, words) || !reflect.DeepEqual(q.kinds, []string{"note", "todo"}) || !q.json || !q.text || !q.allWords || len(q.byArgs) != 1 {
		t.Errorf("%+v", q)
	}
}

// What find refuses once it knows the store, and what --by takes.
func TestFindAgainstTheStore(t *testing.T) {
	s := load(t, head3+"detail: true\ntree: {levels: [group, kind, detail]}\nfields:\n  hour: {type: number}\n  year: {type: number}\n  tag: {type: text, many: true}\nkinds:\n  day: {path: '{date}.md', id: date}\n"+
		"paths:\n  'records/': {kind: record}\n  'lists/': {kind: list}\n  'D/': {kind: day}\n")
	if len(s.Problems) != 0 {
		t.Fatalf("problems: %v", s.Problems)
	}
	for _, r := range []struct {
		args []string
		want string
	}{
		{[]string{"--kind", "memo"}, "find: --kind 'memo' is not a kind of this store; the kinds: decision, note, fix, topic, change, refile, day"},
		{[]string{"--state", "started"}, "find: --state 'started' is not a state of this store (todo, waiting, deferred, monitoring, done, dropped) or a category (open, closed-done, closed-cancelled)"},
		{[]string{"--by", "size"}, "find: --by 'size' is not topic, kind, state, page, day, week, month, quarter, year, also or detail, a level of the tree (group, kind, detail) or a declared field (hour, year, tag)"},
		{[]string{"--by", "field:group"}, "find: --by 'field:group' is not topic, kind, state, page, day, week, month, quarter, year, also or detail, a level of the tree (group, kind, detail) or a declared field (hour, year, tag)"},
		{[]string{"--by", "level:hour"}, "find: --by 'level:hour' is not topic, kind, state, page, day, week, month, quarter, year, also or detail, a level of the tree (group, kind, detail) or a declared field (hour, year, tag)"},
		{[]string{"--sum", "tag"}, "find: --sum 'tag' is not a number field; the number fields: hour, year"},
		{[]string{"--sum", "area"}, "find: --sum 'area' is not a number field; the number fields: hour, year"},
	} {
		if got := stopsWith(func() { parseFind(r.args).check(s) }); got != r.want {
			t.Errorf("%v:\n got %q\nwant %q", r.args, got, r.want)
		}
	}
	q := parseFind([]string{"--kind", "day", "--state", "closed-done", "--sum", "hour", "--by", "group", "--by", "kind", "--by", "level:kind", "--by", "detail", "--by", "year",
		"--by", "field:year", "--by", "tag", "--by", "week", "--by", "also", "--by", "state", "--by", "topic", "--by", "hour"})
	q.check(s)
	var got []string
	for _, k := range q.by {
		w := k.what
		if k.level > 0 {
			w += "." + s.Levels[k.level-1]
		}
		if k.field != nil {
			w += "." + k.field.Name
		}
		got = append(got, k.arg+"="+w)
	}
	want := []string{"group=level.group", "kind=kind", "level:kind=level.kind", "detail=detail", "year=period", "field:year=field.year", "tag=field.tag", "week=period",
		"also=also", "state=state", "topic=topic", "hour=field.hour"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("--by keys:\n got %v\nwant %v", got, want)
	}
	// One of --by's own words wins over a level or a field of that name, and
	// find says how the other is reached; the detail level named detail is the same thing.
	notes := []string{
		"find: --by kind is the kind; this store's level of that name is --by level:kind",
		"find: --by year is the year of each item's date; this store's field of that name is --by field:year",
	}
	if !reflect.DeepEqual(q.notes, notes) {
		t.Errorf("notes:\n got %q\nwant %q", q.notes, notes)
	}
	if len(q.sums) != 1 || q.sums[0].Name != "hour" {
		t.Errorf("sums %v", q.sums)
	}
	// Without detail, detail is not one of --by's words.
	plain := load(t, head3+folders3)
	if got := stopsWith(func() { parseFind([]string{"--by", "detail"}).check(plain) }); got != "find: --by 'detail' is not topic, kind, state, page, day, week, month, quarter, year or also, a level of the tree (area) or a declared field (none)" {
		t.Errorf("%q", got)
	}
	if got := stopsWith(func() { parseFind([]string{"--sum", "hour"}).check(plain) }); got != "find: --sum 'hour' is not a number field; this store declares none" {
		t.Errorf("%q", got)
	}
}

// findStore is a store for the tests of find's filters and totals: notes, a
// topic record, and two task pages (format 3's todos),
// one closed by its entry and one in a state the store does not have.
func findStore(t *testing.T) *Catalog {
	t.Helper()
	base := map[string]string{
		settingsFile: head3 + "detail: true\ntree: {levels: [group, domain, part]}\nfields:\n  hour: {type: number, pending: \"~\", kinds: [note]}\n" +
			"  customer: {type: list, kinds: [note, task]}\n  product: {type: list, many: true, pending: \"?\", kinds: [note]}\n" +
			"paths:\n  'records/': {kind: record}\n  'lists/': {kind: list}\n  'tasks/': {kind: task}\n",
		"lists/group.md":    "- hardware: H.\n  - sensor: S.\n    - imu: I.\n    - tof: T.\n  - power: P.\n- software: W.\n  - tool: L.\n",
		"lists/owner.md":    "- owner: O.\n",
		"lists/customer.md": "- acme: A.\n- globex: G.\n",
		"lists/product.md":  "- a1: One.\n- b2: Two.\n",
	}
	return catalogOf(t, base, map[string][3]string{
		a1: {"note", "topic: sensor\ndetail: [imu]\nhour: 0.25\ncustomer: acme\nproduct: [a1]\n", "Ported the IMU driver."},
		a2: {"note", "topic: sensor\ndetail: [imu, tof]\nalso: [tool]\nhour: \"~\"\ncustomer: acme\nproduct: [a1, b2]\n", "Compared both sensors."},
		a3: {"note", "topic: power\nhour: 0.5\ncustomer: globex\nproduct: \"?\"\n", "Measured the standby current."},
		a4: {"note", "topic: tool\nhour: v2\ncustomer: initech\nproduct: [a1, zz]\n", "Fixed the viewer."},
		a5: {"note", "topic: orbit\nalso: [sensor, moon]\ntest: yes\nhour: 100\n", "A test note under a topic the tree does not have."},
		b4: {"topic", "slug: viewer\nunder: tool\nalso: [hardware]\nnames: [LogView]\n", "The log viewer."},
		b5: {"note", "", "A note without a topic."},
	}, map[string]string{
		"tasks/2026-11-11 Review the export.md": "---\nid: " + b1 + "\ntopic: tool\nstate: done\nowner: [owner]\ncustomer: globex\n---\n# Review the export\n\n## Log\n- 2026-11-11 Reviewed.\n",
		"tasks/2026-11-11 A task.md":            "---\nid: " + b3 + "\ntopic: tool\nstate: started\n---\n# A task in a state the store does not have\n",
	})
}

// ids names items by the last two characters of their ids; an entry by its
// page's, followed by e.
func ids(items []*Item) string {
	var out []string
	for _, it := range items {
		if it.Part == "entry" {
			out = append(out, it.ParentID[len(it.ParentID)-2:]+"e")
			continue
		}
		out = append(out, it.ID[len(it.ID)-2:])
	}
	return strings.Join(out, " ")
}

// listed runs a query's filters over the store.
func listed(t *testing.T, c *Catalog, args ...string) []*Item {
	t.Helper()
	q := parseFind(args)
	q.check(c.S)
	q.prepareWhere(c)
	q.prepareWords(c)
	var node *TreeNode
	if q.topic != "" {
		if node = c.resolve(q.topic); node == nil {
			t.Fatalf("no node %s", q.topic)
		}
	}
	var out []*Item
	for _, it := range c.Items {
		if q.matches(it, node, c.S) && q.matchesWhere(it, c) {
			out = append(out, it)
		}
	}
	return out
}

func TestFindWhereTaskKeys(t *testing.T) {
	c := catalogOf(t, map[string]string{
		settingsFile:     head3 + folders3 + "  'tasks/': {kind: task}\n",
		"lists/owner.md": "- partner: Partner (was: spouse)\n",
	}, nil, map[string]string{
		"tasks/2026-11-10 Plan the work.md":  "---\nid: " + a1 + "\nowner: [partner]\nrecheck: 2026-11-11\nblocked_by: " + a2 + "\n---\n# Plan the work\n\n## Log\n- 2026-11-10 Planned the work\n",
		"tasks/2026-11-11 Start the work.md": "---\nid: " + a2 + "\n---\n# Start the work\n",
	})
	for _, row := range []struct {
		args []string
		want string
	}{
		{[]string{"--where", "owner=spouse", "--where", "recheck>=2026-11-11", "--where", "blocked_by=" + a2}, "a1"},
		{[]string{"--part", "entry", "--where", "owner=spouse"}, "a1e"},
		{[]string{"--part", "page", "--where", "blocked_by:none"}, "a2"},
	} {
		if got := ids(listed(t, c, row.args...)); got != row.want {
			t.Errorf("find %v: got %q, want %q", row.args, got, row.want)
		}
	}
}

func TestFindFilters(t *testing.T) {
	c := findStore(t)
	for _, r := range []struct {
		args string
		want string
	}{
		{"", "a1 a2 a3 a4 a5 b1 b1e b3 b4 b5"},
		{"--kind note", "a1 a2 a3 a4 a5 b5"},
		{"--kind topic", "b4"},
		{"--kind task --kind topic", "b1 b1e b3 b4"},
		{"--part entry", "b1e"},
		{"--date 2026-11-10", "a1 a2 a3 a4 a5"},
		{"--date 2026-11-11..2026-11-11 --kind task --part page", "b1 b3"},
		{"--date 2025", ""},
		// --topic: the node and what lies below it, also: and detail:
		{"--topic hardware", "a1 a2 a3 a5 b4"},
		{"--topic sensor", "a1 a2 a5"},
		{"--topic imu", "a1 a2"},
		{"--topic tof", "a2"},
		{"--topic tool", "a2 a4 b1 b1e b3 b4"},
		{"--topic software", "a2 a4 b1 b1e b3 b4"},
		{"--topic viewer", "b4"},
		// --state: task pages by their current state; their entries carry none
		{"--state closed-done", "b1"},
		{"--state done", "b1"},
		{"--state waiting", ""},
		{"--state open", ""},
		{"--state done --kind task", "b1"},
		{"--state closed-done --kind note", ""},
		// words: every one, in the text or in the values of the keys
		{"driver", "a1"},
		{"IMU", "a1 a2"},
		{"tof", "a2"},               // only in detail:
		{"TOOL", "a2 a4 b1 b1e b3"}, // in topic: and also:; a task's entry through its page
		{"sensor", "a1 a2 a5"},
		{"sensors both", "a2"},
		{"acme", "a1 a2"},
		{"globex review", "b1 b1e"}, // an entry carries its page's fields
		{"initech", "a4"},
		{"logview", "b4"},
		{"viewer", "a4 b4"},
		{"zz", "a4"},
		{"nothing-like-this", ""},
		{"note --kind task", ""},
	} {
		var args []string
		if r.args != "" {
			args = strings.Split(r.args, " ")
		}
		if got := ids(listed(t, c, args...)); got != r.want {
			t.Errorf("find %s:\n got %q\nwant %q", r.args, got, r.want)
		}
	}
}

func TestFindItemIDs(t *testing.T) {
	c := findStore(t)
	for _, row := range []struct {
		name string
		args []string
		want string
	}{
		{"records", []string{a2, strings.ToUpper(a1), a2}, "a1 a2"},
		{"page and entry", []string{b1 + "/2026-11-11/1", b1}, "b1 b1e"},
		{"mixed words", []string{a1, "imu"}, "a1"},
		{"all words", []string{"--all-words", a1, a2}, ""},
	} {
		t.Run(row.name, func(t *testing.T) {
			if got := ids(listed(t, c, row.args...)); got != row.want {
				t.Errorf("find %v: got %q, want %q", row.args, got, row.want)
			}
		})
	}
}

func TestFindLines(t *testing.T) {
	c := findStore(t)
	var got bytes.Buffer
	c.printFindText(&got, c.Items, nil, false)
	want := `2026-11-10  note   sensor      Ported the IMU driver.  20261110-090000-nas-00a1
2026-11-10  note   sensor      Compared both sensors.  20261110-090100-nas-00a2
2026-11-10  note   power       Measured the standby current.  20261110-090200-nas-00a3
2026-11-10  note   tool        Fixed the viewer.  20261110-090300-nas-00a4
2026-11-10  note   orbit       A test note under a topic the tree does not have.  [test]  20261110-090400-nas-00a5
2026-11-11  task   tool        Review the export  [done]  20261111-090000-nas-00b1
2026-11-11  entry  tool        Reviewed.  20261111-090000-nas-00b1/2026-11-11/1
2026-11-11  task   tool        A task in a state the store does not have  [started]  20261111-090200-nas-00b3
2026-11-11  topic  viewer      The log viewer.  20261111-090300-nas-00b4
2026-11-11  note   (no topic)  A note without a topic.  20261111-090400-nas-00b5
`
	if got.String() != want {
		t.Errorf("lines:\n got\n%s\nwant\n%s", got.String(), want)
	}
}

func TestFindEntryHead(t *testing.T) {
	c := findStore(t)
	for _, tc := range []struct{ start, line, want string }{
		{"- {date} {title}", "- 2026-11-11 Moved from 2026-11-11", "Moved from 2026-11-11"},
		{"- {date} to {date} {title}", "- 2026-11-11 to 2026-11-11 Worked on site", "to 2026-11-11 Worked on site"},
		{"- {date} to {date} {title}", "- 2026-11-11 to 2026-11-12—missing space", "to 2026-11-12—missing space"},
		{"### {time} {date} {title}", "### 12:30 2026-11-11 Measured the load", "12:30 Measured the load"},
		{"### {time} {title}", "### 09:00 Morning", "09:00 Morning"},
		{"- {date} {hour} {title}", "- 2026-11-11 0.5 Reviewed", "0.5 Reviewed"},
		{"### {date} {title}", "### 2026-11-11—missing space", "—missing space"},
		{"{date} {title}", "2026-11-11 1. Replace filter", "1. Replace filter"},
		{"{date} {title}", "2026-11-11 - Replace filter", "- Replace filter"},
		{"{date} {title}", "2026-11-11 # Replace filter", "# Replace filter"},
		{"{title} {date}", "1. Replace filter 2026-11-11", "1. Replace filter"},
		{"1. {date} {title}", "1. 2026-11-11 2. Replace filter", "2. Replace filter"},
	} {
		tmpl := c.template(tc.start)
		_, ok := tmpl.matchLine(tc.line)
		if !ok {
			if _, near := tmpl.startsLike(tc.line); !near {
				t.Fatalf("%q does not match %q", tc.line, tc.start)
			}
		}
		if got := findEntryHead(tc.line, tmpl, !ok); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.line, got, tc.want)
		}
	}
}

// findTermCase is an item of the terminal tests with the fields its row has.
type findTermCase struct {
	name   string
	item   *Item
	fields []string // date, kind and topic, then the title
	marks  string
	id     string
}

// numberedSettings has a serial field, so a task page is shown with its number.
func numberedSettings() *Settings {
	return &Settings{Fields: []*Field{{Name: "no", Type: "serial"}}}
}

func findTermCases() []findTermCase {
	const id24 = "20261110-090000-nas-00a1"
	const id38 = "20261110-090000-workstation-0a1b2c3d4e"
	return []findTermCase{
		{"ascii", &Item{Date: "2026-11-10", Part: "record", Kind: "note", ID: id24, Text: strings.Repeat("Ported the driver. ", 6)},
			[]string{"2026-11-10", "note", "(no topic)", strings.TrimSpace(strings.Repeat("Ported the driver. ", 6))}, "", id24},
		{"cjk long id", &Item{Date: "2026-11-10", Part: "record", Kind: "note", ID: id38, Test: true, Text: strings.Repeat("修正記錄的標題", 8)},
			[]string{"2026-11-10", "note", "(no topic)", strings.Repeat("修正記錄的標題", 8)}, "[test]", id38},
		{"todo", &Item{Date: "2026-11-11", Part: "page", Kind: "task", ID: "20261111-080000-nas-0006", Todo: true, State: "todo", Page: &PageFile{FM: &RecordFile{fields: map[string]*FieldValue{"no": {State: "value", One: "T-12"}}}}, Head: "Write the quarterly report for the whole group"},
			[]string{"2026-11-11", "task", "(no topic)", "T-12 Write the quarterly report for the whole group"}, "[todo]", "20261111-080000-nas-0006"},
		{"entry handle", &Item{Date: "2026-11-11", Part: "entry", Kind: "task", Path: "tasks/2026-11-11 A task.md", Pos: 3, Head: "Reviewed the export with the whole group today"},
			[]string{"2026-11-11", "entry", "(no topic)", "Reviewed the export with the whole group today"}, "", "tasks/2026-11-11 A task.md:3"},
		{"no title", &Item{Date: "2026-11-12", Part: "entry", Kind: "task", Path: "tasks/2026-11-12 B task.md", Pos: 5, Invalid: true},
			[]string{"2026-11-12", "entry", "(no topic)", ""}, "[invalid]", "tasks/2026-11-12 B task.md:5"},
	}
}

func TestFindTerminal(t *testing.T) {
	cases := findTermCases()
	c := &Catalog{S: numberedSettings()}
	old := streams
	t.Cleanup(func() { streams = old })
	render := func(l layout, items []*Item) []string {
		var out bytes.Buffer
		streams = []stream{{w: &out, l: l}}
		c.printFindText(&out, items, nil, false)
		return strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	}
	var all []*Item
	var rows [][]string
	for _, tc := range cases {
		all, rows = append(all, tc.item), append(rows, tc.fields)
	}
	for _, width := range []int{40, 80} {
		for _, bold := range []bool{false, true} {
			t.Run(fmt.Sprintf("mixed/width_%d/bold_%t", width, bold), func(t *testing.T) {
				out := strings.Join(render(layout{on: true, width: width, bold: bold}, all), "\n")
				for _, tc := range cases {
					if !strings.Contains(out, tc.id) {
						t.Errorf("the id %q is not whole in %q", tc.id, out)
					}
					if tc.marks != "" && !strings.Contains(out, tc.marks) {
						t.Errorf("the marks %q are not in %q", tc.marks, out)
					}
				}
				for _, line := range strings.Split(out, "\n") {
					if cutCells(line) > width-1 && !strings.HasPrefix(line, "    ") {
						t.Errorf("%q is %d cells, window %d", line, cutCells(line), width)
					}
				}
			})
		}
	}
	// One row at a time, at the width where its title keeps minTitleCells
	// and at one column less.
	for i, tc := range cases {
		p := columnsParts(rows[i : i+1])[0]
		if tc.fields[3] == "" {
			continue // nothing to cut: the row has no title
		}
		tail := joinGap(tc.marks, tc.id)
		lim := cutCells(p.prefix) + minTitleCells + 2 + cutCells(tail)
		for _, bold := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/switch/bold_%t", tc.name, bold), func(t *testing.T) {
				title, _ := cut(tc.fields[3], minTitleCells)
				got := render(layout{on: true, width: lim + 1, bold: bold}, all[i:i+1])
				if want := p.prefix + title + "  " + tail; len(got) != 1 || got[0] != want {
					t.Errorf("at the switch width: %q, want %q", got, want)
				}
				got = render(layout{on: true, width: lim, bold: bold}, all[i:i+1])
				head, _ := cut(strings.TrimRight(p.prefix+tc.fields[3], " "), lim-1)
				if want := []string{head, "    " + tail}; len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
					t.Errorf("one column less: %q, want %q", got, want)
				}
			})
		}
	}
}

// The heading, the row, the tail's own line and the text of an item come in
// that order, the text uncut.
func TestFindTerminalText(t *testing.T) {
	tc := findTermCases()[1] // the row with a test mark and a long id
	text := tc.item.Text + "\nA second line of the text, which stays whole even at a narrow width."
	item := *tc.item
	item.Text = text
	p := columnsParts([][]string{tc.fields})[0]
	tail := joinGap(tc.marks, tc.id)
	width := cutCells(p.prefix) + minTitleCells + 2 + cutCells(tail) // one column less than the room for the title
	head, _ := cut(strings.TrimRight(p.prefix+tc.fields[3], " "), width-1)
	c := &Catalog{S: numberedSettings()}
	old := streams
	t.Cleanup(func() { streams = old })
	for _, bold := range []bool{false, true} {
		t.Run(fmt.Sprintf("bold_%t", bold), func(t *testing.T) {
			var out bytes.Buffer
			streams = []stream{{w: &out, l: layout{on: true, width: width, bold: bold}}}
			c.printFindText(&out, []*Item{&item}, &Totals{Count: 1}, true)
			heading := "Totals"
			if bold {
				heading = "\x1b[1mTotals\x1b[0m"
			}
			want := []string{heading, "  counted: 1", "", head, "    " + tail}
			for line := range strings.SplitSeq(text, "\n") {
				want = append(want, "    "+line)
			}
			got := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
			if !slices.Equal(got, want) {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
}

// Off a terminal a row is what columns gave over the fields as they were
// before the id and the marks were kept apart: hand-made items, the items of
// the test store, and a number before the title.
func TestFindPlainRows(t *testing.T) {
	var items []*Item
	for _, tc := range findTermCases() {
		items = append(items, tc.item)
	}
	sets := map[string]*Catalog{"hand-made": {S: numberedSettings()}, "store": findStore(t)}
	for name, c := range sets {
		its := items
		if name == "store" {
			its = c.Items
		}
		var rows [][]string
		for _, it := range its {
			first, number := it.Head, ""
			if it.entryStart != nil {
				first = findEntryHead(first, it.entryStart, it.Invalid)
			}
			if it.Todo {
				number = numberOf(c.S, it.Page)
			}
			rows = append(rows, oldItemLine(it, first, number))
		}
		var out bytes.Buffer
		c.printFindText(&out, its, nil, false)
		if want := strings.Join(columns(rows), "\n") + "\n"; out.String() != want {
			t.Errorf("%s: plain find:\n%s\nwant\n%s", name, out.String(), want)
		}
	}
	// A number before the title, the title empty or not.
	for _, first := range []string{"A title", ""} {
		it := &Item{Date: "2026-11-10", Part: "page", Kind: "task", ID: "20261110-090000-nas-00a1", Todo: true, State: "todo"}
		old := oldItemLine(it, first, "7")
		fields, marks, id := itemLine(it, first, "7")
		p := columnsParts([][]string{fields})[0]
		got, _ := layout{}.fitRow(p, marks, id, "    ")
		if want := columns([][]string{old})[0]; len(got) != 1 || got[0] != want {
			t.Errorf("numbered %q: %q, want %q", first, got, want)
		}
	}
}

// oldItemLine is itemLine as it was before the marks and the id were kept apart:
// the free field holds the title, the marks and the id.
func oldItemLine(it *Item, first, number string) []string {
	date := it.Date
	if date == "" {
		date = "(no date)"
	}
	kind := it.Kind
	if it.Part == "entry" {
		kind = "entry"
	}
	topic := shownTopic(it)
	if topic == "" {
		topic = "(no topic)"
	}
	if it.Part == "record" {
		first, _, _ = strings.Cut(it.Text, "\n")
	}
	first = strings.TrimSpace(first)
	if r := []rune(first); len(r) > maxShown {
		first = string(r[:maxShown]) + "..."
	}
	var rest []string
	if title := strings.TrimSpace(number + " " + first); title != "" {
		rest = append(rest, title)
	}
	switch {
	case it.Invalid:
		rest = append(rest, "[invalid]")
	case (it.Todo || it.Part == "checkbox") && it.State != "":
		rest = append(rest, "["+it.State+"]")
	}
	if len(it.ReplacedBy) > 0 {
		rest = append(rest, "[replaced]")
	}
	if it.Test {
		rest = append(rest, "[test]")
	}
	rest = append(rest, shownID(it))
	return []string{escapeDisplayWithTabs(date), escapeDisplayWithTabs(kind), escapeDisplayWithTabs(topic), escapeDisplayWithTabs(strings.Join(rest, "  "))}
}

// Every item of the JSON carries every key, in one order, and the document
// is one a JSON reader takes.
func TestFindJSON(t *testing.T) {
	c := findStore(t)
	q := parseFind([]string{"--by", "group", "--by", "customer", "--by", "product", "--by", "detail", "--by", "state", "--sum", "hour"})
	q.check(c.S)
	var b bytes.Buffer
	printFindJSON(&b, c.Items, q.totals(c.Items), c.S, true, nil)
	var doc struct {
		Version int               `json:"version"`
		Items   []json.RawMessage `json:"items"`
		Totals  map[string]any    `json:"totals"`
	}
	if err := json.Unmarshal(b.Bytes(), &doc); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, b.String())
	}
	if doc.Version != 1 || len(doc.Items) != len(c.Items) {
		t.Fatalf("version %d, %d items", doc.Version, len(doc.Items))
	}
	if lines := strings.Count(b.String(), "\n"); lines != len(c.Items)+2 {
		t.Errorf("one line per item between the opening and the closing line: %d lines", lines)
	}
	for i, raw := range doc.Items {
		dec := json.NewDecoder(bytes.NewReader(raw))
		var keys []string
		depth := 0
		for {
			tok, err := dec.Token()
			if err != nil {
				break
			}
			switch v := tok.(type) {
			case json.Delim:
				if v == '{' || v == '[' {
					depth++
				} else {
					depth--
				}
			case string:
				if depth == 1 && len(keys) < len(itemKeys) && v == itemKeys[len(keys)] {
					keys = append(keys, v)
					var skip json.RawMessage
					if err := dec.Decode(&skip); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
		if !reflect.DeepEqual(keys, itemKeys) {
			t.Errorf("item %d: keys %v", i, keys)
		}
		// and the two keys a task's entry fills, null on every other item:
		// the one entry here is the closing one of a closed task
		var after, closing any
		if c.Items[i].Part == "entry" {
			after, closing = false, true
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil || len(m) != len(itemKeys)+2 || m["after_close"] != after || m["closing"] != closing {
			t.Errorf("item %d has %d keys, want %d, after_close %v and closing %v (%v)", i, len(m), len(itemKeys)+2, after, closing, err)
		}
		if m["text"] != c.Items[i].Text {
			t.Errorf("item %d: text %v", i, m["text"])
		}
	}
	// A task's entry is counted only with --part entry, never beside its page.
	want := `{"count":8,"without_topic":1,"unknown_topic":0,"test_left_out":1,` +
		`"groups":{"group":[{"value":"software","count":4,"share":57.1,"sums":{"hour":"0"},"sums_left_out":{"hour":{"pending":0,"invalid":1}}},{"value":"hardware","count":3,"share":42.9,"sums":{"hour":"0.75"},"sums_left_out":{"hour":{"pending":1,"invalid":0}}},{"value":null,"count":1,"share":null,"sums":{"hour":"0"}}],` +
		`"customer":[{"value":"acme","count":2,"share":50.0,"sums":{"hour":"0.25"},"sums_left_out":{"hour":{"pending":1,"invalid":0}}},{"value":"globex","count":2,"share":50.0,"sums":{"hour":"0.5"}},{"value":null,"count":3,"share":null,"sums":{"hour":"0"}}],` +
		`"state":[{"value":"done","count":1,"share":100.0,"sums":{"hour":"0"}},{"value":null,"count":6,"share":null,"sums":{"hour":"0.75"},"sums_left_out":{"hour":{"pending":1,"invalid":1}}}]},` +
		`"involved":{"group":[{"value":"hardware","count":1,"sums":{"hour":"0"}},{"value":"software","count":1,"sums":{"hour":"0"},"sums_left_out":{"hour":{"pending":1,"invalid":0}}}],"product":[{"value":"a1","count":2,"sums":{"hour":"0.25"},"sums_left_out":{"hour":{"pending":1,"invalid":0}}},{"value":"b2","count":1,"sums":{"hour":"0"},"sums_left_out":{"hour":{"pending":1,"invalid":0}}}],"detail":[{"value":"imu","count":2,"sums":{"hour":"0.25"},"sums_left_out":{"hour":{"pending":1,"invalid":0}}},{"value":"tof","count":1,"sums":{"hour":"0"},"sums_left_out":{"hour":{"pending":1,"invalid":0}}}]},` +
		`"sums":{"hour":{"sum":0.75,"pending":1,"invalid":1}},` +
		`"left_out":{"group":{"pending":0,"invalid":0},"customer":{"pending":0,"invalid":1},"product":{"pending":1,"invalid":1},"detail":{"pending":0,"invalid":0},"state":{"pending":0,"invalid":1}}}`
	if got := q.totals(c.Items).json(); got != want {
		t.Errorf("totals:\n got %s\nwant %s", got, want)
	}
	// without --text the key is there and null; without totals they are null;
	// with no kept sync stop, so is sync_stop
	b.Reset()
	printFindJSON(&b, c.Items[:1], nil, c.S, false, nil)
	if !strings.Contains(b.String(), `"text":null,"after_close":null,"closing":null}`) || !strings.HasSuffix(b.String(), "],\"totals\":null,\"sync_stop\":null}\n") {
		t.Errorf("%s", b.String())
	}
	b.Reset()
	printFindJSON(&b, nil, nil, c.S, false, nil)
	if b.String() != "{\"version\":1,\"items\":[\n],\"totals\":null,\"sync_stop\":null}\n" {
		t.Errorf("no items: %q", b.String())
	}
}

// The totals in text, with every kind of block.
func TestFindTotalsText(t *testing.T) {
	c := findStore(t)
	q := parseFind([]string{"--by", "group", "--by", "customer", "--by", "product", "--by", "month", "--by", "kind", "--sum", "hour"})
	q.check(c.S)
	var b bytes.Buffer
	q.totals(c.Items).printText(&b)
	want := `Totals
  counted: 8
  without a main topic: 1
  test records left out: 1
by group:
  software  4  57.1%  hour 0 (left out: 1 invalid)
  hardware  3  42.9%  hour 0.75 (left out: 1 pending)
  (none)    1         hour 0
involved, by group (one item may appear under several values; sums count such an item under each value):
  hardware  1  hour 0
  software  1  hour 0 (left out: 1 pending)
by customer:
  acme    2  50.0%  hour 0.25 (left out: 1 pending)
  globex  2  50.0%  hour 0.5
  (none)  3         hour 0
  left out: 1 invalid
involved, by product (one item may appear under several values; sums count such an item under each value):
  a1  2  hour 0.25 (left out: 1 pending)
  b2  1  hour 0 (left out: 1 pending)
  left out: 1 pending, 1 invalid
by month:
  2026-11  8  100.0%  hour 0.75 (left out: 1 pending, 1 invalid)
by kind:
  note   5  62.5%  hour 0.75 (left out: 1 pending, 1 invalid)
  task   2  25.0%  hour 0
  topic  1  12.5%  hour 0
sum of hour: 0.75 (left out: 1 pending, 1 invalid)
`
	if b.String() != want {
		t.Errorf("totals:\n got\n%s\nwant\n%s", b.String(), want)
	}
}

func TestSerialNumberKeepsTheSeriesCase(t *testing.T) {
	f := &Field{Series: []Series{{Prefix: "Tk"}, {Prefix: "q"}}}
	for word, want := range map[string]string{"tk12": "Tk12", "TK12": "Tk12", "q5": "q5", "Q5": "q5", "x5": "", "tk": "", "12": "", "tk1a": ""} {
		if got := serialNumber(f, word); got != want {
			t.Errorf("serialNumber(%q) = %q, want %q", word, got, want)
		}
	}
	both := &Field{Series: []Series{{Prefix: "T"}, {Prefix: "t"}}}
	if got := serialNumber(both, "t5"); got != "t5" {
		t.Errorf("with series T and t, t5 gave %q", got)
	}
	if serialNumber(nil, "tk12") != "" {
		t.Error("no serial field should give no number")
	}
}

// totalsRowsNarrow are the rows of a table with a long title, a title of wide
// characters, shares and sums.
func totalsRowsNarrow() []totalsRow {
	return []totalsRow{
		{Value: "P12", Title: "A very long title of a page that goes on and on past any narrow terminal", Count: 120, Share: 600, Sums: []*totalsSum{{Field: "hour", Sum: "1234.5"}}},
		{Value: "P13", Title: "寬字元的標題，一個很長很長的頁面標題用來測試截斷的行為", Count: 60, Share: 300, Sums: []*totalsSum{{Field: "hour", Sum: "88"}}},
		{Value: "P14", Title: "Short", Count: 20, Share: 100, Sums: []*totalsSum{{Field: "hour", Sum: "3"}}},
		{None: true, Count: 2, Sums: []*totalsSum{{Field: "hour", Sum: "0"}}},
	}
}

// On a terminal the totals shorten the name and keep the figures: every row's
// count, share and sum is whole; a name that is cut ends in "..."; where the
// name would keep less than minTitleCells, every row's figures go on a line
// of their own under the name.
func TestPrintRowsNarrow(t *testing.T) {
	rows := totalsRowsNarrow()
	old := streams
	t.Cleanup(func() { streams = old })
	figures := []string{"120  60.0%  hour 1234.5", "60  30.0%  hour 88", "20  10.0%  hour 3", "hour 0"}
	for _, width := range []int{100, 80, 60, 45, 30} {
		t.Run(fmt.Sprintf("width_%d", width), func(t *testing.T) {
			var b bytes.Buffer
			streams = []stream{{w: &b, l: layout{on: true, width: width}}}
			printRows(&b, rows, true)
			out := b.String()
			lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
			for i, f := range figures {
				if !strings.Contains(out, f) {
					t.Errorf("the figures %q of row %d are not whole in\n%s", f, i, out)
				}
			}
			stacked := strings.HasPrefix(lines[1], "    ")
			if stacked != (len(lines) == 2*len(rows)) {
				t.Errorf("the rows are not all laid out the same way:\n%s", out)
			}
			for _, line := range lines {
				if !strings.HasPrefix(line, "    ") && cutCells(line) > width-1 {
					t.Errorf("%q is %d cells, window %d", line, cutCells(line), width)
				}
			}
			if width == 60 || width == 45 {
				if stacked || !strings.Contains(lines[0], "...") || !strings.Contains(lines[1], "...") {
					t.Errorf("at %d columns the long names end in ... beside their figures:\n%s", width, out)
				}
				// the columns stay aligned: every count ends where the first one does
				end := func(line, count string) int {
					i := strings.Index(line, count+"  ")
					if i < 0 {
						return -1
					}
					return cells(line[:i]) + len(count)
				}
				for i, count := range []string{"120", "60", "20", "2"} {
					if got := end(lines[i], count); got != end(lines[0], "120") {
						t.Errorf("row %d: the count ends at cell %d, the first at %d:\n%s", i, got, end(lines[0], "120"), out)
					}
				}
			}
			if width == 30 {
				if !stacked {
					t.Errorf("at 30 columns the figures go under the names:\n%s", out)
				}
				if lines[1] != "    120  60.0%  hour 1234.5" || lines[3] != "     60  30.0%  hour 88" || lines[7] != "      2         hour 0" {
					t.Errorf("the figures lines at 30 columns:\n%s", out)
				}
			}
		})
	}
}

// Off a terminal the bytes are the plain layout: the whole names, one line a
// row.
func TestPrintRowsPlain(t *testing.T) {
	rows := totalsRowsNarrow()
	var b bytes.Buffer
	printRows(&b, rows, true)
	want := "  P12  " + rows[0].Title + "  120  60.0%  hour 1234.5\n"
	if !strings.HasPrefix(b.String(), want) || strings.Count(b.String(), "\n") != 4 || strings.Contains(b.String(), "...") {
		t.Errorf("plain totals:\n%s", b.String())
	}
	old := streams
	t.Cleanup(func() { streams = old })
	streams = []stream{{w: &b, l: layout{}}}
	var c bytes.Buffer
	printRows(&c, rows, true)
	if c.String() != b.String() {
		t.Errorf("a stream without a terminal differs from the plain layout")
	}
}

// A table whose names all fit whole stays on one line a row, even where the
// room for a name is under minTitleCells; one long name among them stacks the
// whole table.
func TestPrintRowsShortNamesStayOnOneLine(t *testing.T) {
	short := []totalsRow{
		{Value: "home", Count: 12, Share: 750},
		{Value: "work", Count: 4, Share: 250},
		{None: true, Count: 1},
	}
	old := streams
	t.Cleanup(func() { streams = old })
	var plain bytes.Buffer
	printRows(&plain, short, true)
	for _, width := range []int{30, 20} {
		var b bytes.Buffer
		streams = []stream{{w: &b, l: layout{on: true, width: width}}}
		printRows(&b, short, true)
		if b.String() != plain.String() {
			t.Errorf("at %d columns the short names changed:\n%s\nwant\n%s", width, b.String(), plain.String())
		}
	}
	long := append([]totalsRow{{Value: "P1", Title: "A name much longer than the room left at this width", Count: 3, Share: 100}}, short...)
	var b bytes.Buffer
	streams = []stream{{w: &b, l: layout{on: true, width: 20}}}
	printRows(&b, long, true)
	if lines := strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n"); len(lines) != 2*len(long) {
		t.Errorf("one long name should stack the whole table:\n%s", b.String())
	}
}

// The figures go under the names exactly where the room for a name drops
// under minTitleCells: a table with one long name keeps one line a row with
// 15 cells of room and stacks with 14.
func TestPrintRowsStackingLimit(t *testing.T) {
	rows := []totalsRow{{Value: "P1", Title: "A name much longer than any room here", Count: 3, Share: 1000}}
	old := streams
	t.Cleanup(func() { streams = old })
	tail := cells("  3  100.0%")
	for _, c := range []struct {
		room    int
		stacked bool
	}{{minTitleCells, false}, {minTitleCells - 1, true}} {
		var b bytes.Buffer
		streams = []stream{{w: &b, l: layout{on: true, width: c.room + 1 + 2 + tail}}}
		printRows(&b, rows, true)
		if lines := strings.Count(b.String(), "\n"); (lines == 2) != c.stacked {
			t.Errorf("room %d: %d lines, stacked %t:\n%s", c.room, lines, c.stacked, b.String())
		}
	}
}

// With sync off the refusal for a topic that is not in the tree ends its first
// sentence before the sentence about the remote not having been asked.
func TestFindUnknownTopicStopsBeforeTheSyncSentence(t *testing.T) {
	m := newUsageMachine(t)
	m.store("work", nil)
	if out, errOut, code := m.run("", nil, "sync", "off"); code != 0 {
		t.Fatalf("sync off gave %d:\n%s%s", code, out, errOut)
	}
	_, errOut, code := m.run("", nil, "find", "--topic", "nowhere")
	const want = "and topictree find --kind topic lists the open topics. Automatic sync is off for this store folder, so the remote was not asked; topictree sync takes in what it holds."
	if code != 1 || !strings.Contains(errOut, want) {
		t.Errorf("find gave %d:\n%s\nwant it to hold %q", code, errOut, want)
	}
}

// The full stop before the sync sentence is added only where nothing else
// ends the sentence: not after a suggestion, which has its own, and not when
// no sync sentence follows.
func TestFindUnknownTopicAddsNoStrayStop(t *testing.T) {
	m := newUsageMachine(t)
	m.store("work", nil)
	ask := func(name string) string {
		t.Helper()
		_, errOut, code := m.run("", nil, "find", "--topic", name)
		if code != 1 {
			t.Fatalf("find --topic %s gave %d: %s", name, code, errOut)
		}
		return errOut
	}
	if got := ask("nowhere"); !strings.HasSuffix(got, "lists the open topics\n") {
		t.Errorf("sync on, no suggestion: %q", got)
	}
	if got := ask("homes"); !strings.HasSuffix(got, "use it if it is the same thing.\n") {
		t.Errorf("sync on, a suggestion: %q", got)
	}
	if out, errOut, code := m.run("", nil, "sync", "off"); code != 0 {
		t.Fatalf("sync off gave %d:\n%s%s", code, out, errOut)
	}
	got := ask("homes")
	if !strings.Contains(got, "use it if it is the same thing. Automatic sync is off") || strings.Contains(got, "..") {
		t.Errorf("sync off, a suggestion: %q", got)
	}
}
