package main

import (
	"fmt"
	"os"
	"path/filepath"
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
		"2026-11-11  note    20261111-120000-nas-d001\n",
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

	for _, tc := range []struct{ width, repeats int }{{40, 3}, {80, 11}} {
		for _, bold := range []bool{false, true} {
			t.Run(fmt.Sprintf("width_%d/bold_%t", tc.width, bold), func(t *testing.T) {
				got := run(t, layout{on: true, width: tc.width, bold: bold})
				first, _, _ := strings.Cut(got, "\n")
				if want := prefix + strings.Repeat(sample, tc.repeats) + "..."; first != want {
					t.Errorf("first main line = %q, want %q", first, want)
				}
				var details []string
				for line := range strings.SplitSeq(got, "\n") {
					if strings.HasPrefix(line, "    ") {
						details = append(details, line)
					} else if cutCells(line) >= tc.width {
						t.Errorf("main line exceeds %d cells: %q", tc.width-1, line)
					}
				}
				if strings.Join(details, "\n") != strings.Join(plainDetails, "\n") || strings.Contains(got, "\x1b") {
					t.Errorf("terminal log changed detail lines or added escapes: %q", got)
				}
			})
		}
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
