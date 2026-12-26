package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestTopicListAndNowEscapeStoreText(t *testing.T) {
	const raw = "first\x1b[31m\u202e\tsecond"
	const escaped = "first\\x1b[31m\\u202e\tsecond"
	dir := storeIn(t, map[string]string{
		settingsFile:    head3 + folders3 + "  'pages/': {kind: page}\n",
		"lists/area.md": "- home: " + raw + "\n",
		"pages/home.md": "# Home\n\n" + raw + "\nleft\tright\n",
	})
	nowGoldenEnv(t, dir)
	out, errOut := captureStd(t)
	oldState := st
	t.Cleanup(func() { st = oldState })
	st = &State{copy: dir, ready: true}
	if stop := stopsWith(func() { cmdTopicList(nil) }); stop != "" {
		t.Fatalf("topic list stopped: %s (%s)", stop, errOut)
	}
	got := nowGoldenCapture(t, dir, []string{"home"})
	for _, tc := range []struct{ name, output, want string }{
		{"topic list", out.String(), "home  " + escaped + "  [area]\n"},
		{"now topic line", got.stdout, "home  " + escaped + "  [area]\n"},
		{"now page text", got.stdout, "\n" + escaped + "\nleft\tright\n"},
	} {
		if !strings.Contains(tc.output, tc.want) || strings.ContainsAny(tc.output, "\x1b\u202e") {
			t.Errorf("%s: want %q without raw controls, got %q", tc.name, tc.want, tc.output)
		}
	}
}

func TestTopicListTerminal(t *testing.T) {
	const sample = "修q\u0301—"
	desc := strings.Repeat(sample, 18)
	dir := t.TempDir()
	if err := copyTree(filepath.Join("..", "tests", "stores", "home"), dir); err != nil {
		t.Fatal(err)
	}
	for path, edit := range map[string][2]string{
		"topictree.yaml": {"format: 3\n", "format: 3\ntree:\n  levels: [area, category]\n"},
		"lists/area.md": {
			"Disks, pools and backups.",
			desc + "\n  - backup-disks: Spare disks.",
		},
	} {
		path = filepath.Join(dir, path)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), edit[0]) {
			t.Fatalf("fixture %s is missing %q", path, edit[0])
		}
		if err := os.WriteFile(path, []byte(strings.Replace(string(data), edit[0], edit[1], 1)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
	nowGoldenEnv(t, dir)
	out, errOut := captureStd(t)
	oldState, oldStreams := st, streams
	t.Cleanup(func() { st, streams = oldState, oldStreams })
	run := func(t *testing.T, l layout) string {
		t.Helper()
		st = &State{copy: dir, ready: true}
		streams = []stream{{w: out, l: l}}
		out.Reset()
		errOut.Reset()
		if stop := stopsWith(func() { cmdTopicList(nil) }); stop != "" || errOut.Len() != 0 {
			t.Fatalf("topic list stop = %q, stderr = %q", stop, errOut)
		}
		return out.String()
	}

	plain := run(t, layout{})
	wantStart := "storage  " + desc + "  [area]\n" +
		"  nas-backup    Nightly backups of the NAS.  [also: network]  [names: NAS backup]\n" +
		"  backup-disks  Spare disks.  [category]\n" +
		"network  Routers, switches, Wi-Fi and VPN.  [area]\n" +
		"  wifi-mesh  Wi-Fi mesh coverage at home.  [was: wifi]\n" +
		"power    The UPS and the wiring.  [area]  [was: electric]\n" +
		"  ups  The UPS and its shutdown rules.\n" +
		"media    The old music and video library.  [area]  [retired]\n"
	if !strings.HasPrefix(plain, wantStart) {
		t.Errorf("plain topic list = %q, want prefix %q", plain, wantStart)
	}
	if strings.Contains(plain, "\x1b") {
		t.Errorf("plain topic list used terminal escapes: %q", plain)
	}

	for _, tc := range []struct{ width, repeats int }{{40, 5}, {80, 13}} {
		for _, bold := range []bool{false, true} {
			t.Run(fmt.Sprintf("width_%d/bold_%t", tc.width, bold), func(t *testing.T) {
				got := run(t, layout{on: true, width: tc.width, bold: bold})
				first, _, _ := strings.Cut(got, "\n")
				if want := "storage  " + strings.Repeat(sample, tc.repeats) + "修..."; first != want {
					t.Errorf("first main line = %q, want %q", first, want)
				}
				for line := range strings.SplitSeq(got, "\n") {
					if cutCells(line) >= tc.width || strings.Contains(line, "\x1b") {
						t.Errorf("row exceeds %d cells or uses terminal escapes: %q", tc.width-1, line)
					}
				}
			})
		}
	}
}

func TestLogTerminal(t *testing.T) {
	const sample = "修q\u0301—"
	const prefix = "2026-11-11  entry   "
	const entryID = "20261110-110000-nas-c001/2026-11-11/1"
	const fixText = "The job pauses, it does not stop."
	const session = "0a1b2c3d-4e5f-6071-8293-a4b5c6d7e8f9"
	const noteID = "20261111-120000-nas-d001"
	fixDetail := "    " + fixText + "\n    " + strings.Repeat(sample, 30) + "\n"
	title := strings.Repeat(sample, 15)
	dir := t.TempDir()
	if err := copyTree(filepath.Join("..", "tests", "stores", "home"), dir); err != nil {
		t.Fatal(err)
	}
	for path, edit := range map[string][2]string{
		"tasks/2026-11-10 Choose the pool for the nightly backup.md": {
			"# Choose the pool for the nightly backup", "# " + title,
		},
		"records/2026-11/12/20261112-140000-nas-d004.md": {fixText, fixText + "\n" + strings.Repeat(sample, 30)},
		"records/2026-11/13/20261113-150000-nas-e001.md": {"page: pages/nas-backup.md", "page: pages/nas-backup.md\nop: removed"},
		"records/2026-11/11/20261111-120000-nas-d001.md": {"room: lounge", "room: lounge\nsession: " + session},
	} {
		path = filepath.Join(dir, path)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), edit[0]) {
			t.Fatalf("fixture %s is missing %q", path, edit[0])
		}
		if err := os.WriteFile(path, []byte(strings.Replace(string(data), edit[0], edit[1], 1)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
	nowGoldenEnv(t, dir)
	out, errOut := captureStd(t)
	oldState, oldStreams := st, streams
	t.Cleanup(func() { st, streams = oldState, oldStreams })
	run := func(t *testing.T, l layout) string {
		t.Helper()
		st = &State{copy: dir, ready: true}
		streams = []stream{{w: out, l: l}}
		out.Reset()
		errOut.Reset()
		if stop := stopsWith(func() { cmdLog([]string{"nas-backup"}) }); stop != "" {
			t.Fatalf("log stopped: %s (%s)", stop, errOut)
		}
		return out.String()
	}
	plain := run(t, layout{})
	for _, want := range []string{
		prefix + title + "  " + entryID + "\n",
		"    task 20261110-110000-nas-c001\n",
		"    Asked which pool the backup should use.\n",
		"2026-11-11  note    [session " + session + "]  " + noteID + "\n",
		"    corrected by 20261112-140000-nas-d004\n",
		"  [its closing entry]  20261110-110000-nas-c001/2026-11-12/1\n",
		"2026-11-12  fix     20261112-140000-nas-d004\n",
		"    fixes 20261111-120000-nas-d001\n",
		fixDetail,
		"2026-11-13  change  pages/nas-backup.md  [removed]  20261113-150000-nas-e001\n",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("plain log missing %q", want)
		}
	}
	if strings.Contains(plain, "\x1b") {
		t.Errorf("plain log used terminal escapes: %q", plain)
	}
	var plainDetails []string
	for line := range strings.SplitSeq(plain, "\n") {
		if strings.HasPrefix(line, "    ") {
			plainDetails = append(plainDetails, line)
		}
	}

	// Every id and its marks stay on a terminal; the detail lines are as in the
	// plain output.
	check := func(t *testing.T, got string, width int) {
		t.Helper()
		lines := strings.Split(got, "\n")
		for _, d := range plainDetails {
			if !slices.Contains(lines, d) {
				t.Errorf("terminal log lacks the detail line %q: %q", d, got)
			}
		}
		for _, id := range []string{entryID, noteID, "20261112-140000-nas-d004", "20261113-150000-nas-e001"} {
			if !strings.Contains(got, id) {
				t.Errorf("the id %q is not whole in %q", id, got)
			}
		}
		if strings.Contains(got, "\x1b") {
			t.Errorf("terminal log added escapes: %q", got)
		}
		// The marks stay where they fit on a line of their own.
		for _, mark := range []string{"[its closing entry]", "[removed]", "[session " + session + "]"} {
			if cutCells("    "+mark) <= width-1 && !strings.Contains(got, mark) {
				t.Errorf("the mark %q is not in %q", mark, got)
			}
		}
		for _, line := range lines {
			if cutCells(line) > width-1 && !strings.HasPrefix(line, "    ") {
				t.Errorf("main line exceeds %d cells: %q", width-1, line)
			}
		}
	}
	for _, width := range []int{40, 80} {
		for _, bold := range []bool{false, true} {
			t.Run(fmt.Sprintf("width_%d/bold_%t", width, bold), func(t *testing.T) {
				check(t, run(t, layout{on: true, width: width, bold: bold}), width)
			})
		}
	}
	// The entry row at the width where its title keeps minTitleCells, and at
	// one column less.
	lim := cutCells(prefix) + minTitleCells + 2 + cutCells(entryID)
	for _, bold := range []bool{false, true} {
		t.Run(fmt.Sprintf("entry/switch/bold_%t", bold), func(t *testing.T) {
			cutTitle, _ := cut(title, minTitleCells)
			got := run(t, layout{on: true, width: lim + 1, bold: bold})
			if want := prefix + cutTitle + "  " + entryID + "\n"; !strings.HasPrefix(got, want) {
				t.Errorf("at the switch width: %q, want it to start with %q", got, want)
			}
			got = run(t, layout{on: true, width: lim, bold: bold})
			head, _ := cut(prefix+title, lim-1)
			if want := head + "\n    " + entryID + "\n"; !strings.HasPrefix(got, want) {
				t.Errorf("one column less: %q, want it to start with %q", got, want)
			}
		})
	}
	// The note row has no title: a session mark and its id go below the date
	// and kind when they do not fit beside them.
	t.Run("note without title", func(t *testing.T) {
		noteTail := "[session " + session + "]  " + noteID
		w := cutCells("2026-11-11  note    " + noteTail) // plain width
		got := run(t, layout{on: true, width: w + 1})
		if want := "2026-11-11  note    " + noteTail + "\n"; !strings.Contains(got, want) {
			t.Errorf("exact fit: %q lacks %q", got, want)
		}
		got = run(t, layout{on: true, width: w})
		if want := "2026-11-11  note\n    " + noteTail + "\n"; !strings.Contains(got, want) {
			t.Errorf("one column less: %q lacks %q", got, want)
		}
	})
}

// Off a terminal a change record whose page is empty or missing keeps the
// gap the empty title used to leave before its marks and id.
func TestLogPlainChangeWithoutPage(t *testing.T) {
	const id = "20261113-150000-nas-e001"
	const session = "0a1b2c3d-4e5f-6071-8293-a4b5c6d7e8f9"
	pageLine := "page: pages/nas-backup.md"
	for _, tc := range []struct {
		name  string
		page  string // replaces the page line
		extra string // further front matter lines
		marks []string
	}{
		{"missing", "", "", nil},
		{"empty", "page: ''", "", nil},
		{"removed", "", "op: removed\n", []string{"[removed]"}},
		{"test", "", "test: yes\n", []string{"[test]"}},
		{"session", "page: ''", "session: " + session + "\n", []string{"[session " + session + "]"}},
		{"job", "", "job: nightly\n", []string{"[job nightly]"}},
		{"all", "page: ''", "op: removed\ntest: yes\nsession: " + session + "\njob: nightly\n",
			[]string{"[removed]", "[test]", "[session " + session + "]", "[job nightly]"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := copyTree(filepath.Join("..", "tests", "stores", "home"), dir); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "records/2026-11/13/"+id+".md")
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			edit := tc.extra
			if tc.page != "" {
				edit = tc.page + "\n" + edit
			}
			text := strings.Replace(string(data), pageLine+"\n", edit, 1)
			if text == string(data) {
				t.Fatalf("fixture lacks %q", pageLine)
			}
			if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
			t.Chdir(dir)
			nowGoldenEnv(t, dir)
			out, _ := captureStd(t)
			oldState, oldStreams := st, streams
			t.Cleanup(func() { st, streams = oldState, oldStreams })
			st = &State{copy: dir, ready: true}
			streams = []stream{{w: out, l: layout{}}}
			if stop := stopsWith(func() { cmdLog([]string{"nas-backup"}) }); stop != "" {
				t.Fatalf("log stopped: %s", stop)
			}
			// The old free field: the (empty) page, the marks, the id.
			free := strings.Join(append(append([]string{""}, tc.marks...), id), "  ")
			want := "2026-11-13  change  " + free
			if !slices.Contains(strings.Split(out.String(), "\n"), want) {
				t.Errorf("plain log lacks the line %q:\n%s", want, out)
			}
		})
	}
}

func TestLogAndFindEntryWithTwoDates(t *testing.T) {
	const taskID = "20261110-110000-nas-c001"
	const date = "2026-11-11"
	const entryID = taskID + "/" + date + "/1"
	const detail = "to 2026-11-12 Worked on site."
	dir := storeIn(t, map[string]string{
		settingsFile: head3 + folders3 + `  'tasks/': {kind: task}
kinds:
  task:
    entries:
      - upper: '## Log'
        start: '- {date} to {date} {title}'
`,
		"lists/area.md": "- site: Site work.\n",
		"tasks/2026-11-10 Site work.md": `---
id: ` + taskID + `
topic: site
---
# Site work

## Log
- ` + date + " " + detail + "\n",
	})
	nowGoldenEnv(t, dir)

	for _, tc := range []struct {
		name string
		run  func()
		want string
	}{
		{"log", func() { cmdLog([]string{"site"}) },
			date + "  entry  Site work  " + entryID + "\n    " + detail + "\n    task " + taskID + "\n"},
		{"find", func() { cmdFind([]string{"--kind", "task", "--part", "entry", "--topic", "site"}) },
			date + "  entry  site  " + detail + "  " + entryID + "\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, errOut := captureStd(t)
			oldState := st
			t.Cleanup(func() { st = oldState })
			st = &State{copy: dir, ready: true}
			if stop := stopsWith(tc.run); stop != "" || errOut.Len() != 0 {
				t.Fatalf("%s stop = %q, stderr = %q", tc.name, stop, errOut)
			}
			if got := out.String(); got != tc.want {
				t.Errorf("%s output:\n got %q\nwant %q", tc.name, got, tc.want)
			}
		})
	}
}

func TestLogMarksTaskEntryReachedByAlso(t *testing.T) {
	dir := t.TempDir()
	if err := copyTree(filepath.Join("..", "tests", "stores", "home"), dir); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "tasks/2026-11-10 Choose the pool for the nightly backup.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(data), "topic: nas-backup\n", "topic: nas-backup\nalso: [wifi]\n", 1)
	if text == string(data) {
		t.Fatal("fixture lacks the topic line")
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	nowGoldenEnv(t, dir)
	out, _ := captureStd(t)
	oldState, oldStreams := st, streams
	t.Cleanup(func() { st, streams = oldState, oldStreams })
	st = &State{copy: dir, ready: true}
	streams = []stream{{w: out, l: layout{}}}
	if stop := stopsWith(func() { cmdLog([]string{"wifi"}) }); stop != "" {
		t.Fatalf("log stopped: %s", stop)
	}
	var entry string
	for _, l := range strings.Split(out.String(), "\n") {
		if strings.Contains(l, "  entry  ") {
			entry = l
			break
		}
	}
	if !strings.Contains(entry, "  [also: nas-backup]  20261110-110000-nas-c001/") {
		t.Errorf("the task entry's row lacks its mark; log wifi:\n%s", out)
	}
}
