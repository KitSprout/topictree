package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// storeIn writes a store's files into a new folder and enters it; the test's
// working folder is put back when the test ends.
func storeIn(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
	return dir
}

// found lists problems as "<path>:<line> <code>", the settings file's path left out.
func found(ps []Problem) []string {
	out := []string{}
	for _, p := range ps {
		at := fmt.Sprintf("%d %s", p.Line, p.Code)
		if p.Path != settingsFile {
			at = p.Path + ":" + at
		}
		out = append(out, at)
	}
	return out
}

const head = "owners: [owner@example.com]\ntimezone: Asia/Taipei\n"

// head3 is head with format 3's line: head alone
// names no format, which the reader takes for a format-2 file. folders3 is
// the paths entries of the records and lists folders, which a format-3 store
// writes to have them.
const (
	head3    = head + "format: 3\n"
	folders3 = "paths:\n  'records/': {kind: record}\n  'lists/': {kind: list}\n"
)

func load(t *testing.T, yaml string) *Settings {
	t.Helper()
	storeIn(t, map[string]string{settingsFile: yaml})
	return loadSettings()
}

// settings3 is what a format-3 store that writes only its owners, its zone and
// its records and lists folders reads: the format-3 sibling of
// defaultSettings, which is format 2's.
func settings3(t *testing.T) *Settings {
	t.Helper()
	s := load(t, head3+folders3)
	if len(s.Problems) != 0 {
		t.Fatalf("the test's settings have problems: %v", s.Problems)
	}
	return s
}

// The smallest format-3 file gives the defaults, without a folder that no
// paths entry gives.
func TestSettingsDefaults(t *testing.T) {
	s := load(t, head3)
	if len(s.Problems) != 0 {
		t.Fatalf("problems: %v", s.Problems)
	}
	want := defaultSettings()
	want.Lists, want.Records, want.Pages = "", "", ""
	want.Owners = []string{"owner@example.com"}
	want.Zone, want.ZoneNote = "Asia/Taipei", ""
	want.MailLines = map[int]bool{1: true} // the line of the owners' entries
	got := *s
	got.Loc, want.Loc = nil, nil
	if !reflect.DeepEqual(&got, want) {
		t.Errorf("the smallest file does not give the defaults:\n got %+v\nwant %+v", got, *want)
	}
	if s.NotFormat3 || s.Language != "en" || s.Lists != "" || s.Records != "" || s.Pages != "" || s.Tasks != "" || !reflect.DeepEqual(s.Levels, []string{"area"}) || s.Detail || s.Sync != "merge" {
		t.Errorf("defaults: %+v", s)
	}
	if !s.Refuse["secrets"] || s.Refuse["personal_data"] || s.Operations["delete"] != "ask" || s.Operations["rename"] != "ask" || s.Operations["move"] != "ask" {
		t.Errorf("refuse and operations defaults: %+v %+v", s.Refuse, s.Operations)
	}
	if s.Trailers != "" || s.Host != "" || s.TodoKind != "" {
		t.Errorf("trailers, host and the todo kind are not written: %q %q %q", s.Trailers, s.Host, s.TodoKind)
	}
	if got := fmt.Sprint(s.States); got != "[{todo open []} {waiting open [[owner blocked_by]]} {deferred open []} {monitoring open [[recheck]]} {done closed-done []} {dropped closed-cancelled []}]" {
		t.Errorf("default states: %s", got)
	}
}

// Every written value is kept; the file is an example store's settings with
// every other key added, in format 3: the folders as paths entries, the task
// kind's keys and its state field under kinds: task:.
func TestSettingsEveryKey(t *testing.T) {
	s := load(t, `owners:
  - owner@example.com
  - second@example.org
  - owner@example.com
format: 3
timezone: Europe/Berlin
language: zh-Hant
tree:
  levels: [group, domain, detail]
detail: true
fields:
  hour: {type: number, min: 0, max: 24, pending: "~", kinds: [task]}
  product: {type: list, many: true, required: true}
  note_text: {type: text, pending: ""}
  when: {type: time, kinds: [task, note]}
kinds:
  task:
    path: "{title}.md"
    template: "_meta/templates/task.md"
    topic: required
    entries:
      - upper: "## Work log"
        lower: "## Done"
        start: "### {date} {title} [{hour}h]"
      - start: "#### {time} {date} {title}"
    checkboxes: ["## Steps"]
    protected: ["## My Notes", "### Private"]
    state: status
  day:
    path: "{yyyy}/{mm}/{yyyy}-{mm}-{dd}.md"
    id: date
    topic: none
states:
  - todo: open
  - blocked: open
  - done: closed-done
  - void: closed-cancelled
paths:
  "records/": {kind: record}
  "_meta/lists/": {kind: list}
  "Tasks/": {kind: task}
  "Daily/": {kind: day}
  "topictree.yaml": {route: pr}
  "Private/": {kind: excluded}
  "Private/shared/": {write: frozen, route: main}
operations: {delete: pr, rename: refused, move: main}
refuse: {secrets: false, personal_data: false}
sync: rebase
author: {name: Store Bot, email: bot@example.com}
trailers: false
host: gitlab
`)
	if len(s.Problems) != 0 {
		t.Fatalf("problems: %v", s.Problems)
	}
	if s.NotFormat3 || s.NewerFormat != "" || s.FormatBad {
		t.Errorf("format: %+v", s)
	}
	if !reflect.DeepEqual(s.Owners, []string{"owner@example.com", "second@example.org"}) {
		t.Errorf("owners (each once): %v", s.Owners)
	}
	if s.Zone != "Europe/Berlin" || s.ZoneNote != "" || s.Loc == nil || s.Loc.String() != "Europe/Berlin" {
		t.Errorf("zone: %q %q %v", s.Zone, s.ZoneNote, s.Loc)
	}
	if s.Language != "zh-Hant" || s.Lists != "_meta/lists/" || s.Records != "records/" || s.Tasks != "Tasks/" || s.Pages != "" || !s.Detail || fmt.Sprint(s.Levels) != "[group domain detail]" {
		t.Errorf("language, folders, detail, levels: %+v", s)
	}
	hour, product, text := s.Field("hour"), s.Field("product"), s.Field("note_text")
	if hour == nil || hour.Type != "number" || hour.Min != "0" || hour.Max != "24" || hour.Pending == nil || *hour.Pending != "~" || fmt.Sprint(hour.Kinds) != "[task]" {
		t.Errorf("hour: %+v", hour)
	}
	if product == nil || product.Type != "list" || !product.Many || !product.Required || product.Kinds != nil || product.Pending != nil {
		t.Errorf("product: %+v", product)
	}
	if text == nil || text.Pending == nil || *text.Pending != "" {
		t.Errorf(`pending: "" is an empty pending text that was written: %+v`, text)
	}
	if got := strings.Join([]string{s.Fields[0].Name, s.Fields[1].Name, s.Fields[2].Name, s.Fields[3].Name}, " "); got != "hour product note_text when" {
		t.Errorf("fields keep the file's order: %s", got)
	}
	task, day := s.PageKind("task"), s.PageKind("day")
	if task == nil || !task.Builtin || task.Folder != "Tasks/" || task.Written != "{title}.md" || task.Path != "Tasks/{title}.md" || task.Template != "_meta/templates/task.md" || task.Topic != "required" || task.ID != "frontmatter" || task.State != "status" {
		t.Fatalf("task: %+v", task)
	}
	if fmt.Sprint(task.Entries) != "[{### {date} {title} [{hour}h] ## Work log ## Done} {#### {time} {date} {title}  }]" {
		t.Errorf("task entries: %v", task.Entries)
	}
	if fmt.Sprint(task.Checkboxes, task.Protected) != "[## Steps] [## My Notes ### Private]" {
		t.Errorf("task headings: %v %v", task.Checkboxes, task.Protected)
	}
	if day == nil || day.Folder != "Daily/" || day.Path != "Daily/{yyyy}/{mm}/{yyyy}-{mm}-{dd}.md" || day.ID != "date" || day.Topic != "none" {
		t.Errorf("day: %+v", day)
	}
	if s.TodoKind != "task" || s.TodoState != "status" {
		t.Errorf("the task kind and its state field: %q %q", s.TodoKind, s.TodoState)
	}
	if fmt.Sprint(s.States) != "[{todo open []} {blocked open []} {done closed-done []} {void closed-cancelled []}]" {
		t.Errorf("states keep their order: %v", s.States)
	}
	if fmt.Sprint(s.Paths) != "[{records/ record   false 39} {_meta/lists/ list   false 40} {Tasks/ task   false 41} {Daily/ day   false 42} {topictree.yaml  pr  false 43} {Private/ excluded   false 44} {Private/shared/  main frozen false 45}]" {
		t.Errorf("paths: %v", s.Paths)
	}
	if s.Operations["delete"] != "pr" || s.Operations["rename"] != "refused" || s.Operations["move"] != "main" {
		t.Errorf("operations: %v", s.Operations)
	}
	if s.Refuse["secrets"] || s.Refuse["personal_data"] || s.Sync != "rebase" || s.AuthorName != "Store Bot" || s.AuthorMail != "bot@example.com" || s.Trailers != "false" || s.Host != "gitlab" {
		t.Errorf("refuse, sync, author, trailers, host: %+v", s)
	}
}

// Values are read as the text written, never as YAML would type them.
func TestSettingsValuesAsWritten(t *testing.T) {
	s := load(t, head3+`fields:
  a: {type: text, pending: ~}
  b: {type: text, pending: null}
  c: {type: text, pending: 2026}
  d: {type: text, pending: no}
  e: {type: number, min: 007, max: 8.50}
  f: {type: text, pending: }
language:
detail: True
`)
	for name, want := range map[string]string{"a": "~", "b": "null", "c": "2026", "d": "no"} {
		if f := s.Field(name); f == nil || f.Pending == nil || *f.Pending != want {
			t.Errorf("pending of %s: want %q, got %+v", name, want, f)
		}
	}
	if e := s.Field("e"); e == nil || e.Min != "007" || e.Max != "8.50" {
		t.Errorf("numbers keep their written form: %+v", e)
	}
	if f := s.Field("f"); f == nil || f.Pending != nil {
		t.Errorf("a key with nothing after it counts as not written: %+v", f)
	}
	if s.Language != "en" {
		t.Errorf("language with nothing after it takes its default, got %q", s.Language)
	}
	if got := found(s.Problems); !reflect.DeepEqual(got, []string{"12 value"}) {
		t.Errorf("only True, which is not the text true, is a problem: %v", got)
	}
}

func TestSettingsTextIsNormalized(t *testing.T) {
	// A BOM, CRLF, a decomposed accent, and a CJK compatibility ideograph
	// (U+F900), which NFC turns into the unified one (U+8C48), in a kind's
	// folder (its paths entry) and in its file-name pattern.
	s := load(t, "\xEF\xBB\xBFowners: [owner@example.com]\r\ntimezone: Asia/Taipei\r\nformat: 3\r\nkinds:\r\n  cafe:\r\n    path: \"Cafe\xCC\x81 \xEF\xA4\x80 {title}.md\"\r\n"+
		"paths:\r\n  \"Cafe\xCC\x81s/\xEF\xA4\x80/\": {kind: cafe}\r\n")
	if len(s.Problems) != 0 {
		t.Fatalf("problems: %v", s.Problems)
	}
	if k := s.PageKind("cafe"); k == nil || k.Folder != "Caf\xC3\xA9s/\xE8\xB1\x88/" || k.Path != "Caf\xC3\xA9s/\xE8\xB1\x88/Caf\xC3\xA9 \xE8\xB1\x88 {title}.md" {
		t.Errorf("the folder and the path are not in NFC: %+v", k)
	}
}

func TestSettingsFileStates(t *testing.T) {
	t.Run("missing", func(t *testing.T) {
		storeIn(t, map[string]string{"README.md": "x"})
		if s := loadSettings(); !s.Missing || !s.NoOwners || s.NotPlain != "" || !reflect.DeepEqual(found(s.Problems), []string{"1 settings-missing"}) {
			t.Errorf("%+v", s)
		}
	})
	t.Run("a symbolic link is not read", func(t *testing.T) {
		dir := storeIn(t, map[string]string{"real.yaml": head3})
		if err := os.Symlink("real.yaml", filepath.Join(dir, settingsFile)); err != nil {
			t.Skip("no symbolic links here:", err)
		}
		if s := loadSettings(); !strings.Contains(s.NotPlain, "topictree.yaml is a symbolic link") || !s.NoOwners || len(s.Owners) != 0 ||
			!reflect.DeepEqual(found(s.Problems), []string{"1 settings-not-plain"}) {
			t.Errorf("%+v", s)
		}
	})
	t.Run("a folder in its place is not read", func(t *testing.T) {
		storeIn(t, map[string]string{settingsFile + "/x": "y"})
		if s := loadSettings(); !strings.Contains(s.NotPlain, "not a plain file") {
			t.Errorf("%+v", s)
		}
	})
	// The files that hold no key at all name no format either; the others are
	// format 3's.
	for name, text := range map[string]string{"empty": "", "only comments": "# nothing yet\n\n", "an empty document": "---\n", "no owners key": "format: 3\ntimezone: Asia/Taipei\n", "an empty list": "owners: []\nformat: 3\ntimezone: Asia/Taipei\n", "owners with nothing after it": "owners:\nformat: 3\n"} {
		t.Run(name, func(t *testing.T) {
			// A file without owners says so, for check: every command but check stops.
			if s := load(t, text); !s.NoOwners || s.Missing || s.Broken || !reflect.DeepEqual(found(s.Problems), []string{"1 no-owners"}) || !s.Problems[0].Stops {
				t.Errorf("%+v", s)
			}
		})
	}
	t.Run("broken YAML leaves every setting at its default", func(t *testing.T) {
		s := load(t, "owners: [owner@example.com]\nformat: 3\nlanguage: zh-Hant\n  detail: true\n")
		if !s.Broken || s.Language != "en" || len(s.Owners) != 0 || s.NoOwners {
			t.Errorf("%+v", s)
		}
		if got := found(s.Problems); !reflect.DeepEqual(got, []string{"1 yaml"}) || !s.Problems[0].Stops || !strings.Contains(s.Problems[0].Msg, "the parser says: line ") {
			t.Errorf("a syntax problem is the whole file's and carries the parser's words: %v %v", got, s.Problems)
		}
		if s.ZoneNote != "topictree.yaml cannot be read" {
			t.Errorf("the zone's note: %q", s.ZoneNote)
		}
	})
	t.Run("a newer format", func(t *testing.T) {
		for _, f := range []string{"4", "0004", "10", "99999999999999999999"} {
			if s := load(t, head+"format: "+f+"\n"); s.NewerFormat != f || len(s.Problems) != 0 || s.NotFormat3 {
				t.Errorf("format %s is newer: %q %v", f, s.NewerFormat, s.Problems)
			}
		}
		// an older format, or none, is not format 3: one problem, nothing more read
		for _, f := range []string{"0", "1", "2", "02", "'2'"} {
			s := load(t, head+"format: "+f+"\n")
			if s.NewerFormat != "" || !s.NotFormat3 || fmt.Sprint(found(s.Problems)) != "[3 format-not3]" || s.NoOwners || len(s.Owners) != 0 {
				t.Errorf("format %s is not format 3: %+v", f, s)
			}
		}
		if s := load(t, head); !s.NotFormat3 || fmt.Sprint(found(s.Problems)) != "[1 format-not3]" || !strings.Contains(s.Problems[0].Msg, "(no format key)") {
			t.Errorf("no format key is not format 3: %+v", s)
		}
		for _, f := range []string{"3", "03", "'3'"} {
			if s := load(t, head+"format: "+f+"\n"); s.NewerFormat != "" || s.NotFormat3 || len(s.Problems) != 0 {
				t.Errorf("format %s is this topictree's: %q %v", f, s.NewerFormat, s.Problems)
			}
		}
		// a format that is no single value is a problem of a file read as format 3's
		if s := load(t, head+"format: [3]\n"); s.NotFormat3 || !s.FormatBad || fmt.Sprint(found(s.Problems)) != "[3 shape]" {
			t.Errorf("format: [3]: %+v", s)
		}
	})
}

// One row per way the file can be wrong. Together the rows must produce
// every problem that topictree.yaml can have.
func TestSettingsProblems(t *testing.T) {
	rows := []struct {
		name, yaml string
		want       []string // "<line> <code>", in printing order
		check      func(t *testing.T, s *Settings)
	}{
		{"not a map", "- owners\n", []string{"1 top", "1 no-owners"}, nil},
		{"invalid commands pointer", head3 + "commands: .private/commands.yaml\n", []string{"4 commands-unreadable"},
			func(t *testing.T, s *Settings) {
				if s.CommandsPath() != "" {
					t.Errorf("invalid pointer should disable repository commands: %q", s.CommandsPath())
				}
			}},
		{"a second document", head3 + "---\nlanguage: de\n", []string{"4 documents"},
			func(t *testing.T, s *Settings) {
				if s.Language != "en" {
					t.Errorf("only the first document is read, got %q", s.Language)
				}
			}},
		{"anchor, alias, tag", head3 + "language: &l de\nsync: *l\ndetail: !!str false\n", []string{"4 anchor", "5 alias", "6 tag"},
			func(t *testing.T, s *Settings) {
				if s.Language != "de" || s.Sync != "merge" || s.Detail {
					t.Errorf("%+v", s)
				}
			}},
		{"duplicate keys", head3 + "language: de\nlanguage: fr\nrefuse:\n  secrets: false\n  secrets: true\n", []string{"5 duplicate", "8 duplicate"},
			func(t *testing.T, s *Settings) {
				if s.Language != "de" || s.Refuse["secrets"] {
					t.Errorf("the first is used: %+v", s)
				}
			}},
		{"refuse's own kinds and patterns", head3 + "refuse:\n  allow: [Mobile Number, shoe size]\n  add:\n    - label: door code\n      match: '門鎖\\s*\\d{6}'\n    - label: E-mail Address\n      match: 'x+@y'\n    - label: mobile number\n    - label: national ID number\n    - label: broken\n      match: '(abc'\n    - label: all\n      match: '.*'\n    - match: 'y'\n    - label: Door Code\n      match: 'abc'\n",
			[]string{"5 value", "11 refuse-both", "14 refuse-match", "16 refuse-match", "17 refuse-entry", "18 refuse-label"},
			func(t *testing.T, s *Settings) {
				if len(s.RefuseAllow) != 1 || s.RefuseAllow[0] != "mobile number" || len(s.RefuseAdd) != 2 || s.RefuseAdd[1].label != "e-mail address" {
					t.Errorf("one kind let through, one pattern and one override kept: %v %v", s.RefuseAllow, s.RefuseAdd)
				}
				if strings.Join(s.RefuseOn, ",") != "e-mail address,national ID number" {
					t.Errorf("turned on: %v", s.RefuseOn)
				}
				if !s.RefuseLines[7] || !s.RefuseLines[8] || s.RefuseLines[4] {
					t.Errorf("refuse.add's own lines: %v", s.RefuseLines)
				}
				if a := passes(s); a["e-mail address"] || a["national ID number"] || !a["mobile number"] || !a["phone number"] || a["API key"] {
					t.Errorf("what passes: %v", a)
				}
			}},
		// format 3
		{"format 3: format 2's keys", head + "format: 3\nlists: lists/\ntodo: {kind: task}\n", []string{"4 key-gone", "5 key-gone"},
			func(t *testing.T, s *Settings) {
				if s.NotFormat3 || s.Lists != "" || s.Records != "" || s.Pages != "" || s.TodoKind != "" {
					t.Errorf("no built-in folder without its paths line: %q %q %q %q", s.Lists, s.Records, s.Pages, s.TodoKind)
				}
			}},
		{"format 3: paths values", head + "format: 3\npaths:\n  'r/': {kind: records}\n  'o/': {kind: archive}\n  'm/': {kind: folder}\n  'w/': {write: draft}\n  'e/': {}\n  'R.md': {kind: page}\n  'topictree.yaml': {kind: excluded}\n  'x.md': {kind: excluded}\n",
			[]string{"5 path-kind-plural", "6 path-archive", "7 path-value", "8 path-value", "9 path-empty", "10 path-kind-file", "11 path-settings"},
			func(t *testing.T, s *Settings) {
				if !s.Unread("r/a.md") || !s.Unread("R.md") || !s.Unread("x.md") || s.Unread("topictree.yaml") {
					t.Errorf("an entry with a problem reads nothing under it; a single file may be excluded: %v", s.Paths)
				}
			}},
		{"format 3: a folder kind twice, a kind inside a kind", head + "format: 3\nkinds:\n  device: {path: '{title}.md'}\npaths:\n  'records/': {kind: record}\n  'lists/': {kind: list}\n  'old/records/': {kind: record}\n  'records/x/': {kind: excluded}\n  'tasks/': {kind: task}\n  'tasks/d/': {kind: device}\n  'tasks/e/': {kind: excluded}\n  'a/': {kind: asset}\n  'b/': {kind: asset}\n",
			[]string{"5 kind-no-folder-path", "9 path-kind-twice", "10 path-in-own", "12 path-in-kind"},
			func(t *testing.T, s *Settings) {
				if s.Records != "records/" || s.Tasks != "tasks/" || strings.Join(s.Assets, ",") != "a/,b/" || s.folderKind("tasks/e/x.md") != "excluded" {
					t.Errorf("folders: %q %q %v", s.Records, s.Tasks, s.Assets)
				}
			}},
		{"format 3: kinds inside kinds, through an excluded folder too", head + "format: 3\nkinds:\n  device: {path: '{title}.md'}\n  memo: {path: '{title}.md'}\npaths:\n  'tasks/': {kind: task}\n  'tasks/x/': {kind: excluded}\n  'tasks/x/y/': {kind: device}\n  '_a/': {kind: asset}\n  '_a/tmp/': {kind: excluded}\n  '_a/tmp/m/': {kind: memo}\n  '_a/b/': {kind: asset}\n  'lists/': {kind: list}\n  'pages/': {kind: page}\n  'pages/img/': {kind: asset}\n  'Private/': {kind: excluded}\n  'Private/m/': {kind: memo}\n",
			[]string{"5 kind-no-folder-path", "10 path-in-kind", "13 path-in-kind", "14 path-in-kind", "17 path-in-own"},
			func(t *testing.T, s *Settings) {
				if s.PageKind("memo") == nil || s.PageKind("memo").Folder != "Private/m/" || s.PageKind("device") != nil {
					t.Errorf("only a kind under an excluded folder outside every kind's folder reads again: %+v %+v", s.PageKind("memo"), s.PageKind("device"))
				}
			}},
		{"format 3: a hidden kind folder", head + "format: 3\nkind_key: type\nkinds:\n  secret: {path: '{title}.md'}\npaths:\n  '.secret/': {kind: secret}\n  '.cache/': {kind: excluded}\n  '.img/': {kind: asset}\n", []string{"6 kind-no-folder-path", "8 path-hidden"}, nil},
		{"format 3: the records folder set frozen, a subfolder of it append", head + "format: 3\npaths:\n  'records/': {kind: record, write: frozen}\n  'records/2026/': {write: append}\n  'lists/': {kind: list}\n", []string{"5 records-write", "6 records-write"}, nil},
		{"format 3: records and topic pages without a lists folder", head + "format: 3\npaths:\n  'records/': {kind: record}\n  'pages/': {kind: page}\n", []string{"5 folder-needs-lists", "6 folder-needs-lists"}, nil},
		{"format 3: kinds: task: written as one value", head + "format: 3\nkinds:\n  task: x\npaths:\n  'tasks/': {kind: task}\n", []string{"5 shape"},
			func(t *testing.T, s *Settings) {
				if s.TodoKind != "" || s.PageKind("task") != nil {
					t.Errorf("the task kind is left out, as the problem says: %q", s.TodoKind)
				}
			}},
		{"format 3: a field named state without a task folder", head + "format: 3\nfields:\n  state: {type: text}\n", []string{},
			func(t *testing.T, s *Settings) {
				if s.Field("state") == nil {
					t.Errorf("a store without a task folder keeps its own state field")
				}
			}},
		{"format 3: kind names", head + "format: 3\nkind_key: type\nkinds:\n  note: {}\n  record: {}\n  inbox: {}\n  jot: {kind_value: note}\n",
			[]string{"6 kind-reserved", "7 kind-folder-keys"},
			func(t *testing.T, s *Settings) {
				if len(s.Kinds) != 2 || s.Kinds[1].Value() != "note" {
					t.Errorf("a warned name is read, and kind_value may be a reserved word: %v", s.Kinds)
				}
				if fmt.Sprint(found(s.Warnings)) != "[8 kind-warned]" {
					t.Errorf("a warned name is a warning, not a problem: %v", s.Warnings)
				}
			}},
		{"format 3: patterns and folders", head + "format: 3\nkinds:\n  a: {path: '../x.md'}\n  b: {}\n  c: {path: 'c/{title}.md'}\n  d: {}\n  e: {path: '{yyyy}/{title}.md', id: date}\npaths:\n  'a/': {kind: a}\n  'b/': {kind: b}\n  'e/': {kind: e}\n",
			[]string{"5 kind-pattern", "6 kind-no-pattern", "7 kind-no-folder-path", "8 kind-no-folder-key", "9 kind-id-path"}, nil},
		{"format 3: a review date field that is no date", head + "format: 3\nfields:\n  next_review: {type: text}\n", []string{},
			func(t *testing.T, s *Settings) {
				if fmt.Sprint(found(s.Warnings)) != "[5 field-review-type]" || s.Field("next_review") == nil {
					t.Errorf("next_review of another type is read as it is, with a warning: %v", s.Warnings)
				}
			}},
		{"format 3: a date id on a kind without a folder", head + "format: 3\nkind_key: type\nkinds:\n  d: {id: date}\n", []string{"6 kind-id-no-folder"}, nil},
		{"format 3: the task kind's state field", head + "format: 3\nkinds:\n  task: {state: 'a b'}\n", []string{"5 task-state-name"}, nil},
		{"format 3: a task's entry line without its date", head + "format: 3\nkinds:\n  task:\n    entries:\n      - upper: '## Log'\n        start: '- {title}'\npaths:\n  'tasks/': {kind: task}\n", []string{"8 task-entry-date"},
			func(t *testing.T, s *Settings) {
				if s.TodoKind != "" {
					t.Errorf("the task kind is left out: %q", s.TodoKind)
				}
			}},
		{"format 3: a task's entry line without its title (the after-close mark's place)", head + "format: 3\nkinds:\n  task:\n    entries:\n      - upper: '## Log'\n        start: '- {date} [{hour}]'\nfields:\n  hour: {type: number, kinds: [task]}\npaths:\n  'tasks/': {kind: task}\n", []string{"8 task-entry-title"}, nil},
		{"format 3: a state field of TopicTree's own", head + "format: 3\nkinds:\n  task: {state: owner}\npaths:\n  'tasks/': {kind: task}\n", []string{"5 task-state-key"},
			func(t *testing.T, s *Settings) {
				if s.TodoKind != "" {
					t.Errorf("the task kind is left out: %q", s.TodoKind)
				}
			}},
		{"format 3: the task kind without a folder", head + "format: 3\nkinds:\n  task: {}\n", []string{"5 task-no-folder"}, nil},
		{"format 3: list fields", head + "format: 3\nfields:\n  a: {type: list, list: x}\n  b: {type: text, list: b.md}\n  c: {type: list, list: area.md}\n  d: {type: list}\n",
			[]string{"5 field-list-file", "6 field-list-type", "7 field-list-tree", "8 field-no-lists"}, nil},
		{"format 3: serial fields", head + "format: 3\nfields:\n  q: {type: serial}\n  r: {type: serial, series: {R: open}, many: true}\n  s: {type: text, series: {S: open}}\n  t: {type: serial, series: {'1x': open}}\n  u: {type: serial, series: {U: open, V: closed}}\n  w: {type: serial, series: {W: open}}\n",
			[]string{"5 field-no-series", "6 field-serial-key", "7 field-series-type", "8 field-series-name", "10 field-serial-twice"},
			func(t *testing.T, s *Settings) {
				if f := s.Field("u"); f == nil || fmt.Sprint(f.Series) != "[{U false} {V true}]" || seriesOf(f, "V12") == nil || seriesOf(f, "U") != nil || seriesOf(f, "U1a") != nil {
					t.Errorf("series: %+v", f)
				}
			}},
		{"unknown keys", head3 + "colour: red\ntree: {depth: 2}\nfields:\n  a: {type: text, unit: h}\nkinds:\n  k: {path: '{title}.md', folder: K}\n  task: {state: status, folder: T}\nrefuse: {keys: true}\nauthor: {mail: a@b.c}\noperations: {copy: ask}\npaths:\n  'K/': {kind: k}\n  'T/': {kind: task}\n",
			[]string{"4 unknown-key", "5 unknown-key", "7 unknown-key", "9 unknown-key", "10 unknown-key", "11 unknown-key", "12 unknown-key", "13 unknown-key"},
			func(t *testing.T, s *Settings) {
				if s.Field("a") == nil || s.PageKind("k") == nil || s.TodoState != "status" {
					t.Errorf("an unknown key is ignored and the rest is kept: %+v", s)
				}
			}},
		{"shapes", head3 + "language: [en]\nfields: [a, b]\nkinds: none\nstates: {todo: open}\ntree: area\npaths: [x]\nrefuse: yes\noperations: ask\nauthor: me\nabout: {a: b}\n",
			[]string{"4 shape", "5 shape", "6 shape", "7 shape", "8 shape", "9 shape", "10 shape", "11 shape", "12 shape", "13 shape"}, nil},
		{"owners as one value", "owners: owner@example.com\nformat: 3\n", []string{"1 shape", "1 no-owners"},
			func(t *testing.T, s *Settings) {
				if !s.NoOwners {
					t.Error("no owner is counted")
				}
			}},
		{"owner entries", "owners: [nobody, 'a b@example.com', ok@example.com, [x]]\nformat: 3\n", []string{"1 shape", "1 no-owners"}, nil},
		{"owner entries that are not addresses", "owners:\n  - nobody\n  - ok@example.com\n  - two words@example.com\nformat: 3\n", []string{"2 value", "4 value"},
			func(t *testing.T, s *Settings) {
				if fmt.Sprint(s.Owners) != "[ok@example.com]" || s.NoOwners {
					t.Errorf("%v", s.Owners)
				}
			}},
		{"an owner and an author at the assistants' domain", "owners:\n  - ok@example.com\n  - claude-mac@assistant.topictree.invalid\nformat: 3\nauthor: {email: bot@assistant.topictree.invalid}\n", []string{"3 assistant-mail", "5 assistant-mail"},
			func(t *testing.T, s *Settings) {
				if fmt.Sprint(s.Owners) != "[ok@example.com]" || s.AuthorMail != "" {
					t.Errorf("%v %q", s.Owners, s.AuthorMail)
				}
			}},
		{"format", head + "format: two\n", []string{"3 value"}, nil},
		{"format with a sign", head + "format: +2\n", []string{"3 value"}, nil},
		{"an older format", head + "format: 1\n", []string{"3 format-not3"},
			func(t *testing.T, s *Settings) {
				if !s.NotFormat3 || s.NewerFormat != "" {
					t.Errorf("%+v", s)
				}
			}},
		{"values with defaults", "owners: [owner@example.com]\ntimezone: Mars/Olympus\nlanguage: 'Chinese (Traditional)'\nformat: 3\ndetail: 1\nsync: pull\nhost: gitea\ntrailers: maybe\n",
			[]string{"2 value", "3 value", "5 value", "6 value", "7 value", "8 value"},
			func(t *testing.T, s *Settings) {
				if s.ZoneNote != "the one written is not known" || s.Language != "en" || s.Detail || s.Sync != "merge" || s.Host != "" || s.Trailers != "" {
					t.Errorf("each takes its default: %+v", s)
				}
			}},
		{"zone names that are not IANA names", "owners: [owner@example.com]\ntimezone: Local\nformat: 3\n", []string{"2 value"}, nil},
		{"lists folders", head3 + "paths:\n  'lists': {kind: list}\n", []string{"5 path-kind-file"}, nil},
		{"lists outside the store", head3 + "paths:\n  '../lists/': {kind: list}\n", []string{"5 path-form"}, nil},
		{"levels", head3 + "tree: {levels: []}\n", []string{"4 empty"}, nil},
		{"a level name", head3 + "tree: {levels: [area, Sub Area]}\n", []string{"4 value"},
			func(t *testing.T, s *Settings) {
				if fmt.Sprint(s.Levels) != "[area]" {
					t.Errorf("%v", s.Levels)
				}
			}},
		{"a level twice", head3 + "tree: {levels: [area, area]}\n", []string{"4 level-twice"}, nil},
		{"detail with one level", head3 + "detail: true\n", []string{"4 detail-tree"},
			func(t *testing.T, s *Settings) {
				if s.Detail {
					t.Error("detail stays off")
				}
			}},
		{"operations, refuse, author", head3 + "operations: {delete: never}\nrefuse: {secrets: off}\nauthor: {email: nobody}\n", []string{"4 value", "5 value", "6 value"},
			func(t *testing.T, s *Settings) {
				if s.Operations["delete"] != "ask" || !s.Refuse["secrets"] || s.AuthorMail != "" {
					t.Errorf("%+v", s)
				}
			}},

		{"state entries", head3 + "states:\n  - todo\n", []string{"5 state-entry"}, nil},
		{"a state entry with two values", head3 + "states:\n  - {todo: open, done: closed-done}\n", []string{"5 state-entry"}, nil},
		{"a state name", head3 + "states:\n  - In Progress: open\n  - done: closed-done\n", []string{"5 state-name"}, nil},
		{"a state category", head3 + "states:\n  - todo: open\n  - done: closed\n", []string{"6 state-category"},
			func(t *testing.T, s *Settings) {
				if len(s.States) != 6 {
					t.Errorf("the default states are used: %v", s.States)
				}
			}},
		{"a state twice", head3 + "states:\n  - todo: open\n  - todo: closed-done\n", []string{"6 state-twice"}, nil},
		{"no open state", head3 + "states:\n  - done: closed-done\n", []string{"4 state-missing"}, nil},
		{"no closed-done state", head3 + "states:\n  - todo: open\n  - void: closed-cancelled\n", []string{"4 state-missing"}, nil},
		{"a state needs an unknown field", head3 + "states:\n  - todo: {category: open, needs: [unknown]}\n  - done: closed-done\n", []string{"5 state-need-key"}, nil},

		{"a field without a type", head3 + "fields:\n  customer:\n  other: {}\n", []string{"5 field-no-type", "6 field-no-type"},
			func(t *testing.T, s *Settings) {
				c := s.Field("customer")
				if c == nil || c.Type != "text" || !c.NoType || s.Field("other") == nil {
					t.Errorf("read as text: %+v", c)
				}
				for _, p := range s.Problems {
					if p.Stops {
						t.Errorf("a missing type does not stop writing commands: %v", p)
					}
				}
			}},
		{"field names", head3 + "fields:\n  'two words': {type: text}\n  'a=b': {type: text}\n  'x{y}': {type: text}\n  'p,q': {type: text}\n  'k:v': {type: text}\n  under_score.dot: {type: text}\n  中文欄位: {type: text}\n",
			[]string{"5 field-name", "6 field-name", "7 field-name", "8 field-name", "9 field-name"},
			func(t *testing.T, s *Settings) {
				if s.Field("under_score.dot") == nil || s.Field("中文欄位") == nil || len(s.Fields) != 2 {
					t.Errorf("other names stay as the store writes them: %+v", s.Fields)
				}
			}},
		{"field values", head3 + "fields:\n  a: {type: datetime}\n  b: {type: text, many: 2}\n  c: {type: text, required: sometimes}\n  d: {type: number, min: 1e3}\n  e: {type: number, max: '1,000'}\n  f: text\n  g: {type: text, kinds: note}\n  h: {type: text, pending: [x]}\n",
			[]string{"5 value", "6 value", "7 value", "8 value", "9 value", "10 shape", "11 shape", "12 shape"},
			func(t *testing.T, s *Settings) {
				if len(s.Fields) != 0 {
					t.Errorf("a field with a bad value is left out: %+v", s.Fields)
				}
			}},
		{"a field's kinds", head3 + "fields:\n  a: {type: text, kinds: [note, task, project]}\n  b: {type: text, kinds: [device]}\nkinds:\n  device: {path: '{title}.md'}\npaths:\n  'D/': {kind: device}\n", []string{"5 field-kind"},
			func(t *testing.T, s *Settings) {
				if s.Field("a") != nil || s.Field("b") == nil {
					t.Errorf("a page kind declared further down may be named: %+v", s.Fields)
				}
			}},
		{"a field with TopicTree's key name", head3 + "fields:\n  related: {type: link, kinds: [note, topic]}\n  parent: {type: link, kinds: [note]}\n  id: {type: text}\n  kind: {type: text}\n  topic: {type: text}\n  owner: {type: text, kinds: [task]}\n",
			[]string{"5 field-own-key", "7 field-own-all", "10 field-own-key"},
			func(t *testing.T, s *Settings) {
				if s.Field("parent") == nil || s.Field("topic") == nil || s.Field("kind") == nil {
					t.Errorf("a field applies where its name is not TopicTree's key: %+v", s.Fields)
				}
			}},
		{"a store's related field on every kind", head3 + "fields:\n  related: {type: link, many: true}\n", nil,
			func(t *testing.T, s *Settings) {
				if s.Field("related") == nil {
					t.Error("related is the store's field on every kind but topic records")
				}
			}},
		{"min and max", head3 + "fields:\n  a: {type: text, min: 1}\n  b: {type: date, max: 9}\n  c: {type: number, min: 2, max: 1.5}\n  d: {type: number, min: -3, max: -3}\n", []string{"5 field-range", "6 field-range", "7 field-min-max"}, nil},
		{"the task kind's state field declared", head3 + "fields:\n  status: {type: list}\nkinds:\n  task: {state: status}\n" + folders3 + "  'tasks/': {kind: task}\n", []string{"5 field-state"},
			func(t *testing.T, s *Settings) {
				if s.TodoKind != "task" || s.TodoState != "status" || s.Field("status") != nil {
					t.Errorf("%+v", s)
				}
			}},
		{"a field named like a level of the tree", head3 + "tree: {levels: [group, part]}\nfields:\n  group: {type: list}\n  part: {type: number}\n  area: {type: text}\n" + folders3,
			[]string{"6 field-level", "7 field-level"},
			func(t *testing.T, s *Settings) {
				if s.Field("group") != nil || s.Field("part") != nil || s.Field("area") == nil || !s.LeftOut["group"] || !s.LeftOut["part"] {
					t.Errorf("a field named like a level is left out, whatever its type, and the level stays: %+v %v", s.Fields, s.LeftOut)
				}
				if fmt.Sprint(s.Levels) != "[group part]" {
					t.Errorf("levels: %v", s.Levels)
				}
			}},
		{"a field named like the one default level", head3 + "fields:\n  area: {type: list}\n" + folders3, []string{"5 field-level"}, nil},
		{"a list field that cannot name a file", head3 + "fields:\n  'a/b': {type: list}\n  'c/d': {type: text}\n", []string{"5 field-file"}, nil},

		{"kind names", head3 + "kinds:\n  note: {path: '{title}.md'}\n  refile: {path: '{title}.md'}\n  Big: {path: '{title}.md'}\n  two words: {path: '{title}.md'}\n", []string{"5 kind-reserved", "6 kind-reserved", "7 kind-name", "8 kind-name"}, nil},
		{"a kind without a path", head3 + "kinds:\n  a:\n  b: {topic: none}\n  c: {path: }\npaths:\n  'A/': {kind: a}\n  'B/': {kind: b}\n  'C/': {kind: c}\n", []string{"5 kind-no-pattern", "6 kind-no-pattern", "7 kind-no-pattern"}, nil},
		{"kind paths", head3 + "kinds:\n  a: {path: '/abs/{title}.md'}\n  b: {path: '../up/{title}.md'}\n  c: {path: '{name}.md'}\n  d: {path: '{title.md'}\n  e: {path: '}{title}.md'}\n  f: {path: '{title}.md', template: '../t.md'}\npaths:\n  'A/': {kind: a}\n  'B/': {kind: b}\n  'C/': {kind: c}\n  'D/': {kind: d}\n  'E/': {kind: e}\n  'F/': {kind: f}\n",
			[]string{"5 kind-pattern", "6 kind-pattern", "7 kind-placeholder", "8 kind-braces", "9 kind-braces", "10 kind-path"}, nil},
		{"kind values", head3 + "kinds:\n  a: {path: '{title}.md', id: path}\n  b: {path: '{title}.md', topic: yes}\n  c: {path: [C]}\n  d: {path: '{title}.md', entries: start}\n  e: {path: '{title}.md', checkboxes: '## Tasks'}\n  f: '{title}.md'\npaths:\n  'A/': {kind: a}\n  'B/': {kind: b}\n  'C/': {kind: c}\n  'D/': {kind: d}\n  'E/': {kind: e}\n  'F/': {kind: f}\n",
			[]string{"5 value", "6 value", "7 shape", "8 shape", "9 shape", "10 shape"},
			func(t *testing.T, s *Settings) {
				if len(s.Kinds) != 0 {
					t.Errorf("a kind with a bad value is left out: %+v", s.Kinds)
				}
			}},
		{"id: date needs a full date", head3 + "kinds:\n  a: {path: '{yyyy}/{mm}.md', id: date}\n  b: {path: '{title}.md', id: date}\n  c: {path: '{yyyy}/{mm}/{dd}.md', id: date}\n  d: {path: '{date}.md', id: date}\npaths:\n  'A/': {kind: a}\n  'B/': {kind: b}\n  'C/': {kind: c}\n  'D/': {kind: d}\n", []string{"5 kind-id-path", "6 kind-id-path"},
			func(t *testing.T, s *Settings) {
				if s.PageKind("c") == nil || s.PageKind("d") == nil {
					t.Errorf("{date}, or {yyyy}, {mm} and {dd}, is a full date: %+v", s.Kinds)
				}
			}},
		{"a kind's date field", head3 + "fields:\n  made: {type: date, kinds: [b]}\n  when: {type: text}\n  broken: {type: dat}\nkinds:\n  a: {path: '{title}.md', date: made}\n  b: {path: '{title}.md', date: made}\n  c: {path: '{title}.md', date: when}\n  d: {path: '{title}.md', date: nowhere}\n  e: {path: '{title}.md', date: broken}\npaths:\n  'A/': {kind: a}\n  'B/': {kind: b}\n  'C/': {kind: c}\n  'D/': {kind: d}\n  'E/': {kind: e}\n",
			[]string{"7 value", "9 kind-field-kinds", "11 kind-date-field", "12 kind-date-field", "13 kind-field-out"},
			func(t *testing.T, s *Settings) {
				if b := s.PageKind("b"); b == nil || b.DateField != "made" || len(s.Kinds) != 1 {
					t.Errorf("%+v", s.Kinds)
				}
			}},
		{"entry sections", head3 + "fields:\n  tags2: {type: list, many: true}\n  hour: {type: number, kinds: [b]}\n  bad: {type: nothing}\nkinds:\n  a:\n    path: '{title}.md'\n    entries:\n      - upper: '## Log'\n  b:\n    path: '{title}.md'\n    entries:\n      - start: '### {date} {title} [{hour}h]'\n      - start: '### {time} {title'\n  c:\n    path: '{title}.md'\n    entries:\n      - start: '### {tags2}'\n  d:\n    path: '{title}.md'\n    entries:\n      - start: '### {nothing}'\n  e:\n    path: '{title}.md'\n    entries:\n      - start: '### {hour}'\n  f:\n    path: '{title}.md'\n    entries:\n      - start: '### {bad}'\n  g:\n    path: '{title}.md'\n    entries:\n      - lower: '## {hour}'\n        start: '### {time}'\n" + folders3 + "  'A/': {kind: a}\n  'B/': {kind: b}\n  'C/': {kind: c}\n  'D/': {kind: d}\n  'E/': {kind: e}\n  'F/': {kind: f}\n  'G/': {kind: g}\n",
			[]string{"7 value", "12 kind-no-start", "17 kind-braces", "21 kind-line-many", "25 kind-line-field", "29 kind-field-kinds", "33 kind-field-out", "37 kind-field-kinds"},
			func(t *testing.T, s *Settings) {
				if len(s.Kinds) != 0 {
					t.Errorf("%+v", s.Kinds)
				}
			}},
		{"headings", head3 + "kinds:\n  a: {path: '{title}.md', checkboxes: ['Tasks']}\n  b: {path: '{title}.md', protected: ['##NoSpace']}\n  c: {path: '{title}.md', protected: ['####### seven']}\n  d: {path: '{title}.md', checkboxes: ['# One', '###### Six']}\npaths:\n  'A/': {kind: a}\n  'B/': {kind: b}\n  'C/': {kind: c}\n  'D/': {kind: d}\n", []string{"5 kind-heading", "6 kind-heading", "7 kind-heading"}, nil},
		// The kind key and the value that marks each kind's pages,
		// by default the kind's own name.
		{"a kind key and the kinds' values", head3 + "kind_key: type\nkinds:\n  device: {path: '{title}.md'}\n  ops-change: {path: '{date}.md', kind_value: change}\npaths:\n  'home/devices/': {kind: device}\n  'ops/': {kind: ops-change}\n", nil,
			func(t *testing.T, s *Settings) {
				if s.KindKey != "type" || s.PageKind("device").Value() != "device" || s.PageKind("ops-change").Value() != "change" {
					t.Errorf("%q %+v", s.KindKey, s.Kinds)
				}
			}},
		{"a kind key that is one of TopicTree's keys on a page", head3 + "kind_key: blocked_by\nkinds:\n  memo: {path: '{title}.md'}\npaths:\n  'M/': {kind: memo}\n", []string{"4 kind-key-own"},
			func(t *testing.T, s *Settings) {
				if s.KindKey != "" || s.PageKind("memo") == nil {
					t.Errorf("a page's kind comes from its folder until it is fixed: %q", s.KindKey)
				}
			}},
		{"a kind key that is no field name", head3 + "kind_key: 'page type'\n", []string{"4 kind-key-name"}, nil},
		{"a kind key that is a declared field", head3 + "kind_key: type\nfields:\n  type: {type: text}\n", []string{"4 kind-key-field"}, nil},
		{"a kind key that is the task kind's state field", head3 + "kind_key: status\nkinds:\n  task: {state: status}\npaths:\n  'tasks/': {kind: task}\n", []string{"4 kind-key-state"}, nil},
		{"a kind key that is a list", head3 + "kind_key: [type]\n", []string{"4 shape"}, nil},
		{"a kind's value without a kind key", head3 + "kinds:\n  memo: {path: '{title}.md', kind_value: note}\npaths:\n  'M/': {kind: memo}\n", []string{"5 kind-value-no-key"},
			func(t *testing.T, s *Settings) {
				if k := s.PageKind("memo"); k == nil || k.KindValue != "" {
					t.Errorf("the kind stays, its value is not read: %+v", k)
				}
			}},
		{"two kinds with one value, written or by default", head3 + "kind_key: type\nkinds:\n  memo: {path: '{title}.md'}\n  log: {path: '{date}.md', kind_value: memo}\n  a: {path: '{title}.md', kind_value: b}\n  b: {path: '{title}.md'}\n  c: {path: '{title}.md', kind_value: ''}\npaths:\n  'M/': {kind: memo}\n  'L/': {kind: log}\n  'A/': {kind: a}\n  'B/': {kind: b}\n  'C/': {kind: c}\n",
			[]string{"7 kind-value-twice", "9 kind-name-value", "10 empty"},
			func(t *testing.T, s *Settings) {
				if len(s.Kinds) != 3 || s.PageKind("log") != nil || s.PageKind("b") != nil || s.PageKind("c").Value() != "c" {
					t.Errorf("the later kind of the two is left out; an empty value is the kind's own name: %+v", s.Kinds)
				}
			}},
		{"the task kind's value taken by a kind", head3 + "kind_key: type\nkinds:\n  a: {path: '{title}.md', kind_value: task}\n  task: {state: status}\npaths:\n  'A/': {kind: a}\n  'tasks/': {kind: task}\n",
			[]string{"6 kind-value-twice"},
			func(t *testing.T, s *Settings) {
				if s.PageKind("a") != nil || s.TodoKind != "task" {
					t.Errorf("the task kind comes first, and the kind that takes its value is left out: %+v", s.Kinds)
				}
			}},
		// The pages read are Markdown files outside hidden folders: a kind that
		// points elsewhere would read nothing, silently.
		{"a kind's path that points at no page", head3 + "kinds:\n  a: {path: '{title}.markdown'}\n  b: {path: '.journal/{date}.md'}\n  c: {path: '.old/{title}.md'}\n  d: {path: '{title}'}\n  ok: {path: '{title}.md'}\npaths:\n  'A/': {kind: a}\n  'B/': {kind: b}\n  'Notes/': {kind: c}\n  'D/': {kind: d}\n  'N/': {kind: ok}\n",
			[]string{"5 kind-path-md", "6 kind-path-md", "7 kind-path-md", "8 kind-path-md"},
			func(t *testing.T, s *Settings) {
				if len(s.Kinds) != 1 || s.PageKind("ok") == nil {
					t.Errorf("%+v", s.Kinds)
				}
			}},

		{"paths", head3 + "paths:\n  'Drafts/*.md': {route: pr}\n  'a?b/': {kind: excluded}\n  '/etc/': {route: refused}\n  '../up/': {route: refused}\n  'Empty/': {}\n  'Null/':\n  'Old/': {kind: frozen}\n  'Rules/': {route: review}\n  'More/': {write: frozen, extra: 1}\n  'List/': [pr]\n",
			[]string{"5 path-wildcard", "6 path-wildcard", "7 path-form", "8 path-form", "9 path-empty", "10 path-empty", "11 path-value", "12 path-value", "13 unknown-key", "14 shape"},
			func(t *testing.T, s *Settings) {
				closed := 0
				for _, r := range s.Paths {
					if r.Closed {
						closed++
					}
				}
				if len(s.Paths) != 6 || closed != 5 || !s.Unread("Old/x.md") || !s.Unread("Empty/") || s.Unread("More/x.md") || s.Unread("Drafts/a.md") {
					t.Errorf("an entry that names a path and has a problem closes the path; one that names none is not applied: %+v", s.Paths)
				}
			}},

		// Odd shapes of YAML.
		{"a key that is a list or a map", head3 + "[x, y]: z\n? {a: b}\n: c\n", []string{"4 key-form", "5 key-form"}, nil},
		{"an anchor and a tag on the file's own map", "--- !!map &top\n" + head3, []string{"1 anchor", "1 tag"}, nil},
		{"a second document that is broken", head3 + "language: de\n---\n  bad: [\n", []string{"1 yaml"},
			func(t *testing.T, s *Settings) {
				if s.Broken || s.Language != "de" || s.NoOwners {
					t.Errorf("the first document is still read: %+v", s)
				}
			}},
		{"values over several lines or with control characters", head3 + "language: |\n  en\nfields:\n  \"a\\eb\": {type: text}\n  ok: {type: text, pending: \"x\\ny\"}\nkinds:\n  k: {path: \"{title}.md\", protected: [\"## A\\n## B\"]}\npaths:\n  'K/': {kind: k}\n",
			[]string{"4 control", "7 control", "8 control", "10 control"},
			func(t *testing.T, s *Settings) {
				if s.Language != "en" || len(s.Fields) != 0 || len(s.Kinds) != 0 {
					t.Errorf("%+v", s)
				}
				for _, p := range s.Problems {
					if strings.ContainsAny(p.Msg+p.Fix, "\n\x1b") {
						t.Errorf("a problem's line holds a control character: %q", p.Msg)
					}
				}
			}},
		{"a lists folder on TopicTree's own places", head3 + "paths:\n  'records/': {kind: record}\n  'records/lists/': {kind: list}\n", []string{"5 folder-needs-lists", "6 path-in-own"},
			func(t *testing.T, s *Settings) {
				if s.Lists != "" {
					t.Errorf("%q", s.Lists)
				}
			}},
		{"a lists folder in the git folder, or on a drive", head3 + "paths:\n  '.git/lists/': {kind: list}\n", []string{"5 path-form"}, nil},
		{"a path with a drive letter", head3 + "kinds:\n  k: {path: \"D:/K/{title}.md\"}\npaths:\n  \"C:/x/\": {kind: list}\n  'K/': {kind: k}\n", []string{"5 kind-pattern", "7 path-form"}, nil},
		{"a top level named owner", head3 + "tree: {levels: [owner, part]}\n", []string{"4 level-owner"},
			func(t *testing.T, s *Settings) {
				if !s.LevelsBad || fmt.Sprint(s.Levels) != "[area]" {
					t.Errorf("%+v", s)
				}
			}},
		{"detail with levels that have a problem", head3 + "tree: {levels: [Bad Name, part]}\ndetail: true\n", []string{"4 value"},
			func(t *testing.T, s *Settings) {
				if s.Detail || !s.LevelsBad {
					t.Errorf("only the levels are reported, and detail stays off: %+v", s)
				}
			}},
		{"a state named like a category", head3 + "states:\n  - open: open\n  - done: closed-done\n", []string{"5 state-word"}, nil},
		{"a field allowed on no kind", head3 + "fields:\n  a: {type: text, kinds: []}\n", []string{"5 empty"},
			func(t *testing.T, s *Settings) {
				if s.Field("a") != nil || !s.LeftOut["a"] {
					t.Errorf("%+v", s.Fields)
				}
			}},
		{"a pending text that is itself a value", head3 + "fields:\n  n: {type: number, pending: \"5\"}\n  d: {type: date, pending: 2026-01-31}\n  t: {type: time, pending: \"09:30\"}\n  ok1: {type: number, pending: \"~\"}\n  ok2: {type: text, pending: \"5\"}\n  ok3: {type: date, pending: 2026-02-31}\n  ok4: {type: time, pending: \"24:00\"}\n",
			[]string{"5 field-pending", "6 field-pending", "7 field-pending"},
			func(t *testing.T, s *Settings) {
				if len(s.Fields) != 4 {
					t.Errorf("a text that is no value of the type may mean pending: %+v", s.Fields)
				}
			}},
		{"a many-valued date field as a kind's date", head3 + "fields:\n  days: {type: date, many: true}\nkinds:\n  k: {path: '{title}.md', date: days}\npaths:\n  'K/': {kind: k}\n", []string{"7 kind-date-many"}, nil},
		{"a deeper entry opens the lists folder again", head3 + "paths:\n  'Private/': {kind: excluded}\n  'Private/lists/': {kind: list, route: pr}\n", nil,
			func(t *testing.T, s *Settings) {
				if s.Lists != "Private/lists/" || !s.Unread("Private/diary.md") || s.Unread("Private/lists/area.md") {
					t.Errorf("the deepest entry covering a path applies: %+v", s.Paths)
				}
			}},
	}
	// The broken file's case, the missing file's and the file that is no plain
	// file are in TestSettingsFileStates; the problems of a file's bytes and of
	// the topic pages are found once the whole store is read (TestFileRules,
	// TestFilesThatNeedNormalizing).
	produced := map[string]bool{"yaml": true, "settings-missing": true, "settings-not-plain": true,
		"normalize": true, "rule-leak": true, "rule-conflict": true, "rule-plain": true, "page-folder": true, "page-name": true, "page-title": true}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			s := load(t, r.yaml)
			got := found(s.Problems)
			want := r.want
			if want == nil {
				want = []string{}
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("problems:\n got %v\nwant %v\n%v", got, want, s.Problems)
			}
			for _, p := range s.Warnings {
				produced[p.Code] = true // a warning is no problem, and stops nothing
			}
			for _, p := range s.Problems {
				produced[p.Code] = true
				if strings.Contains(p.Msg+p.Fix, "%!") {
					t.Errorf("a wording is missing an argument: %v", p)
				}
				keepsWriting := p.Code == "field-no-type" || p.Code == "commands-unreadable"
				if p.Stops == keepsWriting {
					t.Errorf("unexpected write-blocking flag: %v", p)
				}
			}
			if r.check != nil {
				r.check(t, s)
			}
		})
	}
	var missing []string
	for code := range problemText {
		// A page's problems are TestPageProblems'.
		if code == "checkout-crlf" { // TestStoreProblems covers the checkout.
			continue
		}
		if strings.HasPrefix(code, "command-") { // TestCommands covers command entries.
			continue
		}
		if !strings.HasPrefix(code, "list-") && !strings.HasPrefix(code, "rec-") && !strings.HasPrefix(code, "page-") && !produced[code] {
			missing = append(missing, code)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("no row produces these problems: %v", missing)
	}
}

func TestStoreProblems(t *testing.T) {
	const code = "checkout-crlf"
	if _, ok := problemText[code]; !ok {
		t.Fatalf("no wording for %s", code)
	}
	p := newProblem("", 0, code)
	if !repairOnly[code] || p.Stops || p.Path != "" || !strings.HasPrefix(p.String(), code+": ") ||
		!strings.Contains(p.Fix, "git rm --cached -r -q . followed by git -c core.autocrlf=false -c core.eol=lf reset --hard -q") {
		t.Errorf("expected a store-level problem with the checkout repair, got %+v", p)
	}
}

func TestMachineZone(t *testing.T) {
	link := localtimeLink
	t.Cleanup(func() { localtimeLink = link })
	localtimeLink = func() (string, error) { return "/usr/share/zoneinfo/Asia/Taipei", nil }

	// TZ decides when it is set: the process's own clock follows it.
	for tz, want := range map[string]string{
		"Europe/Paris":                       "Europe/Paris",
		":Asia/Tokyo":                        "Asia/Tokyo",
		"":                                   "UTC",
		"Mars/Olympus":                       "",
		"/usr/share/zoneinfo/America/Denver": "",
	} {
		t.Setenv("TZ", tz)
		name, loc := machineZone()
		if name != want || loc == nil || (want != "" && loc.String() != want) {
			t.Errorf("TZ=%q: zone %q (%v), want %q", tz, name, loc, want)
		}
	}
	// Without TZ, the name the system's zone file links to.
	old, had := os.LookupEnv("TZ")
	os.Unsetenv("TZ")
	t.Cleanup(func() {
		if had {
			os.Setenv("TZ", old)
		}
	})
	if name, loc := machineZone(); name != "Asia/Taipei" || loc.String() != "Asia/Taipei" {
		t.Errorf("the zone file's link names the zone: %q %v", name, loc)
	}
	localtimeLink = func() (string, error) { return "", os.ErrNotExist }
	if name, _ := machineZone(); name != "" {
		t.Errorf("without TZ and without a link the name is not known: %q", name)
	}
	localtimeLink = func() (string, error) { return "/somewhere/else", nil }
	if name, _ := machineZone(); name != "" {
		t.Errorf("a link that names no zone leaves the name not known: %q", name)
	}

	storeIn(t, map[string]string{settingsFile: "owners: [owner@example.com]\nformat: 3\n"})
	t.Setenv("TZ", "America/New_York")
	if s := loadSettings(); s.Zone != "America/New_York" || s.ZoneNote != "topictree.yaml names none" {
		t.Errorf("without timezone the machine's zone is used and said so: %q %q", s.Zone, s.ZoneNote)
	}
}

// Text from a store's file is shown on one line, not overlong, and never when
// the refusal patterns match it.
func TestProblemsShowText(t *testing.T) {
	token := "ghp_" + strings.Repeat("A1b2", 8)
	s := load(t, head3+"language: "+token+"\nsync: "+strings.Repeat("x", 300)+"\nhost: \"two   spaces\"\n")
	if got := found(s.Problems); !reflect.DeepEqual(got, []string{"4 value", "5 value", "6 value"}) {
		t.Fatalf("%v", got)
	}
	if m := s.Problems[0].Msg; strings.Contains(m, token) || !strings.Contains(m, "(not shown: GitHub token)") {
		t.Errorf("a value that looks like a secret is named by its kind only: %s", m)
	}
	if m := s.Problems[1].Msg; strings.Contains(m, strings.Repeat("x", 201)) || !strings.Contains(m, strings.Repeat("x", 200)+"…") {
		t.Errorf("a long value is cut: %d characters", len(m))
	}
	if m := s.Problems[2].Msg; !strings.Contains(m, "'two spaces'") {
		t.Errorf("runs of spaces are shown as one: %s", m)
	}
	// An owner that is not an address is shown as written, though it holds one.
	s = load(t, "owners: ['Some One <someone@example.com>']\nformat: 3\n")
	if len(s.Problems) != 2 || !strings.Contains(s.Problems[0].Msg, "'Some One <someone@example.com>'") {
		t.Errorf("owners entries are shown as written: %v", s.Problems)
	}
	s = load(t, head3+"language: someone@example.com\n")
	if len(s.Problems) != 1 || strings.Contains(s.Problems[0].Msg, "someone@") {
		t.Errorf("elsewhere an address is not repeated: %v", s.Problems)
	}
}

func TestUnread(t *testing.T) {
	// format 3: a deeper entry reads its folder again by setting a kind
	s := load(t, head3+"paths:\n  'Private/': {kind: excluded}\n  'Private/shared/': {kind: asset, route: main}\n  'Secret.md': {kind: excluded}\n  'Old/': {write: frozen}\n  'Drafts/': {}\n")
	for path, want := range map[string]bool{
		"Private/":            true,
		"Private/diary.md":    true,
		"Private/a/b/c.md":    true,
		"Private/shared/":     false,
		"Private/shared/x.md": false,
		"Privateer/x.md":      false,
		"Secret.md":           true,
		"Secret.md.bak":       false,
		"Old/2020.md":         false,
		"Drafts/a.md":         true,
		"Notes/a.md":          false,
		"topictree.yaml":      false,
	} {
		if got := s.Unread(path); got != want {
			t.Errorf("Unread(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestHolders(t *testing.T) {
	for in, want := range map[string]string{
		"### {time} {title}":          "[time title] true",
		"plain":                       "[] true",
		"Daily/{yyyy}/{mm}/{date}.md": "[yyyy mm date] true",
		"{a":                          "[] false",
		"a}":                          "[] false",
		"{a{b}}":                      "[] false",
		"x {} y":                      "[] true", // one placeholder with an empty name
	} {
		names, ok := holders(in)
		if got := fmt.Sprint(names, ok); got != want {
			t.Errorf("holders(%q) = %s, want %s", in, got, want)
		}
	}
	if names, _ := holders("x {} y"); len(names) != 1 {
		t.Errorf("an empty pair of braces is a placeholder without a name: %q", names)
	}
}

// An alias used as the key `name` is no name and not store main: it is a bad
// name, like an alias used as its value.
func TestNameKeyAlias(t *testing.T) {
	s := load(t, head3+folders3+"x: &k name\n*k: work\n")
	if s.Name != "" || s.BadName != "*k" {
		t.Errorf("Name %q BadName %q", s.Name, s.BadName)
	}
}
