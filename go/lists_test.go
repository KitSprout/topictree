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

// shape prints a list's values as "name" lines, children indented, with
// "(retired)" and "was a,b" where they hold.
func shape(lf *ListFile) string {
	var b strings.Builder
	for _, v := range lf.Values {
		b.WriteString(strings.Repeat(" ", v.Depth-1) + v.Name)
		if len(v.Was) > 0 {
			b.WriteString(" was " + strings.Join(v.Was, ","))
		}
		if v.Retired {
			b.WriteString(" (retired)")
		}
		b.WriteString("\n")
	}
	return b.String()
}

func TestListFile(t *testing.T) {
	t.Run("two plain examples", func(t *testing.T) {
		storeIn(t, map[string]string{
			"lists/room.md": "# Room\n- bedroom: The main bedroom.\n- living-room: The living room. (was: lounge)\n",
			"lists/area.md": "# Area\n- storage: Disks, pools and backups.\n- network: Routers, switches, Wi-Fi and VPN.\n- media: The old music and video library. (retired)\n",
		})
		room, ps := readListFile("lists/room.md", nil)
		if len(ps) != 0 || shape(room) != "bedroom\nliving-room was lounge\n" {
			t.Errorf("room: %q %v", shape(room), ps)
		}
		if v := room.Lookup("lounge"); v == nil || v.Name != "living-room" || v.Def != "The living room." {
			t.Errorf("an earlier name is read as the current value: %+v", v)
		}
		area, ps := readListFile("lists/area.md", []string{"area"})
		if len(ps) != 0 || shape(area) != "storage\nnetwork\nmedia (retired)\n" {
			t.Errorf("area: %q %v", shape(area), ps)
		}
		if v := area.Lookup("media"); v == nil || !v.Retired || v.Def != "The old music and video library." || v.Line != 4 {
			t.Errorf("media: %+v", v)
		}
		if area.Lookup("nothing") != nil {
			t.Error("a name that is not there is found")
		}
	})
	t.Run("a missing file counts as empty", func(t *testing.T) {
		storeIn(t, map[string]string{"x": ""})
		lf, ps := readListFile("lists/room.md", nil)
		if !lf.Missing || len(lf.Values) != 0 || len(ps) != 0 {
			t.Errorf("%+v %v", lf, ps)
		}
	})
	t.Run("nesting, with tabs or with spaces", func(t *testing.T) {
		levels := []string{"group", "domain", "detail"}
		for name, text := range map[string]string{
			"tabs":        "- hw: Hardware.\n\t- sensor: Sensors.\n\t\t- imu: Inertial.\n\t\t- tof: Time of flight.\n\t- power: Power.\n- sw: Software.\n",
			"two spaces":  "- hw: Hardware.\n  - sensor: Sensors.\n    - imu: Inertial.\n    - tof: Time of flight.\n  - power: Power.\n- sw: Software.\n",
			"four spaces": "- hw: Hardware.\n    - sensor: Sensors.\n        - imu: Inertial.\n        - tof: Time of flight.\n    - power: Power.\n- sw: Software.\n",
			"uneven":      "- hw: Hardware.\n   - sensor: Sensors.\n         - imu: Inertial.\n         - tof: Time of flight.\n   - power: Power.\n- sw: Software.\n",
		} {
			storeIn(t, map[string]string{"lists/group.md": text})
			lf, ps := readListFile("lists/group.md", levels)
			if len(ps) != 0 || shape(lf) != "hw\n sensor\n  imu\n  tof\n power\nsw\n" {
				t.Errorf("%s: %q %v", name, shape(lf), ps)
			}
			if len(lf.Top) != 2 || len(lf.Top[0].Children) != 2 || lf.Values[2].Parent.Name != "sensor" {
				t.Errorf("%s: parents and children: %+v", name, lf.Top)
			}
		}
	})
	t.Run("the file's own text", func(t *testing.T) {
		storeIn(t, map[string]string{"lists/room.md": "---\ntags:\n  - meta\naliases:\n- rooms\n---\n# Room\n\nSome words, then a rule.\n\n---\n\n* star: not a value line\n1. one: neither\n\n```\n- code: skipped\n```\n~~~\n- tilde: skipped\n~~~\n\n- attic: Under the roof (dry). (was: loft, roof-space) (retired)\n- hall: Has a colon: inside.\n- yard: A (was: note) in the middle is text.\n"})
		lf, ps := readListFile("lists/room.md", nil)
		if len(ps) != 0 || shape(lf) != "attic was loft,roof-space (retired)\nhall\nyard\n" {
			t.Errorf("%q %v", shape(lf), ps)
		}
		if lf.Values[0].Def != "Under the roof (dry)." || lf.Values[1].Def != "Has a colon: inside." || lf.Values[2].Def != "A (was: note) in the middle is text." {
			t.Errorf("definitions: %q %q %q", lf.Values[0].Def, lf.Values[1].Def, lf.Values[2].Def)
		}
	})
	t.Run("CRLF, a BOM and decomposed text", func(t *testing.T) {
		storeIn(t, map[string]string{"lists/room.md": "\xEF\xBB\xBF- hall: Entre\xCC\x81e.\r\n- yard: Outside.\r\n"})
		lf, ps := readListFile("lists/room.md", nil)
		if len(ps) != 0 || shape(lf) != "hall\nyard\n" || lf.Values[0].Def != "Entr\xC3\xA9e." {
			t.Errorf("%q %q %v", shape(lf), lf.Values[0].Def, ps)
		}
	})
	t.Run("a symbolic link is not read", func(t *testing.T) {
		dir := storeIn(t, map[string]string{"elsewhere.md": "- hall: A hall.\n", "lists/x": ""})
		if err := os.Symlink("../elsewhere.md", filepath.Join(dir, "lists", "room.md")); err != nil {
			t.Skip("no symbolic links here:", err)
		}
		lf, ps := readListFile("lists/room.md", nil)
		if lf.Missing || !strings.Contains(lf.NotRead, "symbolic link") || len(lf.Values) != 0 || !reflect.DeepEqual(found(ps), []string{"lists/room.md:1 list-not-plain"}) || !strings.Contains(ps[0].Msg, "lists/room.md is a symbolic link") {
			t.Errorf("%+v %v", lf, ps)
		}
	})
}

// One row per way a list file can be wrong. Together with the undeclared
// file below, the rows must produce every problem a list file can have.
func TestListProblems(t *testing.T) {
	rows := []struct {
		name, text string
		levels     []string
		want       []string // "<line> <code>"
		shape      string
	}{
		{"not a value line", "-no space\n- two words\n-\n- [ ] a task\n- ok: Fine.\n", nil,
			[]string{"1 list-line", "2 list-line", "3 list-line", "4 list-line"}, "ok\n"},
		{"a value's form", "- Network: Capital.\n- wi_fi: Underscore.\n- -lead: A leading hyphen.\n- 客廳: Not ASCII.\n- a1: Fine.\n- 2: Fine.\n", nil,
			[]string{"1 list-value", "2 list-value", "3 list-value", "4 list-value"}, "a1\n2\n"},
		{"no definition", "- hall\n- yard:\n- attic: (retired)\n- shed: (was: hut)\n", nil,
			[]string{"1 list-no-def", "2 list-no-def", "3 list-no-def", "4 list-no-def"}, "hall\nyard\nattic (retired)\nshed was hut\n"},
		{"a value twice", "- hall: One.\n- yard: Two.\n- hall: Again.\n", nil,
			[]string{"3 list-twice"}, "hall\nyard\n"},
		{"an earlier name that is a current value", "- lounge: Still here.\n- living-room: New. (was: lounge)\n- den: Small. (was: study)\n- study: Declared after its use.\n", nil,
			[]string{"2 list-was-value", "3 list-was-value"}, "lounge\nliving-room was lounge\nden was study\nstudy\n"},
		{"an earlier name under two values", "- a: A. (was: old)\n- b: B. (was: old, older)\n", nil,
			[]string{"2 list-was-twice"}, "a was old\nb was older\n"},
		{"an earlier name's form", "- a: A. (was: Old Name, fine)\n", nil,
			[]string{"1 list-was-name"}, "a was fine\n"},
		{"the ending's order", "- a: A. (retired) (was: old)\n", nil,
			[]string{"1 list-order"}, "a was old (retired)\n"},
		{"tabs and spaces", "- a: A.\n\t- b: B.\n- c: C.\n  - d: D.\n", []string{"x", "y"},
			[]string{"4 list-indent"}, "a\n b\nc\n d\n"},
		{"tabs and spaces in one indentation", "- a: A.\n \t- b: B.\n", []string{"x", "y"},
			[]string{"2 list-indent"}, "a\n b\n"},
		{"deeper than the tree", "- a: A.\n  - b: B.\n    - c: C.\n      - d: D.\n  - e: E.\n", []string{"x", "y"},
			[]string{"3 list-deep", "4 list-under"}, "a\n b\n e\n"},
		{"one name under two parents of the tree", "- a: A.\n  - x: X.\n- b: B.\n  - x: Again.\n    - y: Under it.\n", []string{"g", "d", "e"},
			[]string{"4 list-twice", "5 list-under"}, "a\n x\nb\n"},
		{"under a line that is not read", "- Bad: B.\n  - child: C.\n    - grandchild: G.\n- ok: Fine.\n  - kid: K.\n", []string{"x", "y", "z"},
			[]string{"1 list-value", "2 list-under", "3 list-under"}, "ok\n kid\n"},
	}
	produced := map[string]bool{}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			storeIn(t, map[string]string{"lists/l.md": r.text})
			lf, ps := readListFile("lists/l.md", r.levels)
			sortProblems(ps)
			var got []string
			for _, p := range ps {
				got = append(got, fmt.Sprintf("%d %s", p.Line, p.Code))
				produced[p.Code] = true
				if p.Stops || p.Path != "lists/l.md" || strings.Contains(p.Msg+p.Fix, "%!") {
					t.Errorf("a list problem stops no writing command and names its file: %+v", p)
				}
			}
			if !reflect.DeepEqual(got, r.want) {
				t.Errorf("problems:\n got %v\nwant %v\n%v", got, r.want, ps)
			}
			if shape(lf) != r.shape {
				t.Errorf("values read:\n got %q\nwant %q", shape(lf), r.shape)
			}
		})
	}
	produced["list-not-plain"] = true  // TestListFile
	produced["list-undeclared"] = true // TestLoadLists
	var missing []string
	for code := range problemText {
		if strings.HasPrefix(code, "list-") && !produced[code] {
			missing = append(missing, code)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("no row produces these problems: %v", missing)
	}
}

func TestLoadLists(t *testing.T) {
	storeIn(t, map[string]string{
		settingsFile:            head3 + "tree: {levels: [group, domain]}\nfields:\n  room: {type: list}\n  product: {type: list, many: true}\n  free: {type: text}\npaths:\n  '_meta/lists/': {kind: list}\n",
		"_meta/lists/group.md":  "- hw: Hardware.\n  - sensor: Sensors.\n",
		"_meta/lists/room.md":   "- hall: A hall.\n",
		"_meta/lists/owner.md":  "- owner: The owner.\n",
		"_meta/lists/free.md":   "- x: A text field has no list.\n",
		"_meta/lists/notes.txt": "anything",
		"_meta/lists/.hidden":   "",
		"_meta/lists/sub/in.md": "- y: In a folder.\n",
		"lists/room.md":         "- other: Not the lists folder.\n",
	})
	s := loadSettings()
	ls, ps := loadLists(s)
	sortProblems(ps)
	if got := found(ps); !reflect.DeepEqual(got, []string{"_meta/lists/free.md:1 list-undeclared", "_meta/lists/notes.txt:1 list-undeclared"}) {
		t.Errorf("files no declaration names: %v", got)
	}
	if shape(ls.Tree) != "hw\n sensor\n" || ls.Tree.Path != "_meta/lists/group.md" {
		t.Errorf("tree: %q %s", shape(ls.Tree), ls.Tree.Path)
	}
	if shape(ls.Fields["room"]) != "hall\n" || !ls.Fields["product"].Missing || ls.Fields["free"] != nil {
		t.Errorf("field lists: %+v", ls.Fields)
	}
	if shape(ls.Owner) != "owner\n" {
		t.Errorf("owner: %q", shape(ls.Owner))
	}

	t.Run("no list files", func(t *testing.T) {
		storeIn(t, map[string]string{settingsFile: head3 + folders3})
		ls, ps := loadLists(loadSettings())
		if len(ps) != 0 || !ls.Tree.Missing || !ls.Owner.Missing || ls.Tree.Path != "lists/area.md" || ls.Owner.Path != "lists/owner.md" {
			t.Errorf("a declared list whose file is missing counts as empty, and nothing stops: %+v %v", ls, ps)
		}
	})
	t.Run("no lists folder", func(t *testing.T) {
		storeIn(t, map[string]string{settingsFile: head3})
		ls, ps := loadLists(loadSettings())
		if len(ps) != 0 || ls.Tree.NotRead != noListsFolder || ls.Owner.NotRead != noListsFolder || ls.Tree.Missing {
			t.Errorf("a store without a lists folder does not use lists, and nothing stops: %+v %v", ls, ps)
		}
	})
	t.Run("a store's own owner field shares the owner values", func(t *testing.T) {
		storeIn(t, map[string]string{settingsFile: head3 + folders3 + "fields:\n  owner: {type: list, kinds: [note]}\n", "lists/owner.md": "- lead: The lead.\n"})
		ls, ps := loadLists(loadSettings())
		if len(ps) != 0 || ls.Owner != ls.Fields["owner"] || shape(ls.Owner) != "lead\n" {
			t.Errorf("%+v %v", ls, ps)
		}
	})
}

// In a list that is not the tree, a nested value is a value like the others.
func TestListNestedOutsideTheTree(t *testing.T) {
	storeIn(t, map[string]string{"lists/room.md": "- upstairs: The upper floor.\n  - bedroom: The main bedroom.\n    - closet: Inside it.\n- garden: Outside.\n"})
	lf, ps := readListFile("lists/room.md", nil)
	if len(ps) != 0 || shape(lf) != "upstairs\n bedroom\n  closet\ngarden\n" {
		t.Errorf("%q %v", shape(lf), ps)
	}
}

// Which files are declared is not known when the settings could not be read
// or the tree's levels are wrong; then no file is called undeclared.
func TestUndeclaredFilesNeedSureSettings(t *testing.T) {
	files := map[string]string{
		"lists/group.md": "- hw: Hardware.\n",
		"lists/room.md":  "- hall: A hall.\n",
		"lists/extra.md": "- x: X.\n",
	}
	with := func(yaml string) []string {
		files[settingsFile] = yaml
		storeIn(t, files)
		_, ps := loadLists(loadSettings())
		sortProblems(ps)
		return found(ps)
	}
	if got := with(head3 + "tree: {levels: [group]}\nfields:\n  room: {type: list}\n" + folders3); !reflect.DeepEqual(got, []string{"lists/extra.md:1 list-undeclared"}) {
		t.Errorf("with settings that are right: %v", got)
	}
	if got := with("owners: [owner@example.com\n"); len(got) != 0 {
		t.Errorf("after a syntax error: %v", got)
	}
	if got := with(head3 + "tree: {levels: [Group]}\nfields:\n  room: {type: list}\n" + folders3); len(got) != 0 {
		t.Errorf("with levels that have a problem: %v", got)
	}
	if got := with(head3 + "tree: {levels: [group]}\nfields:\n  room: {type: lst}\n" + folders3); !reflect.DeepEqual(got, []string{"lists/extra.md:1 list-undeclared"}) {
		t.Errorf("a field that is left out still names its file: %v", got)
	}
	if got := with(head3 + "tree: {levels: [group]}\nfields:\n  room: {type: list}\n  other: {type: list, list: extra.md}\n" + folders3); len(got) != 0 {
		t.Errorf("a field's list: declares the file it names: %v", got)
	}
}
