package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
