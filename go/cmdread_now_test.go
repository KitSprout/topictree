package main

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNowNestedEqualsBefore(t *testing.T) {
	goldens, err := filepath.Abs("testdata/now-golden")
	if err != nil {
		t.Fatal(err)
	}
	for _, store := range []struct{ name, topic string }{
		{"tasks3", "home"},
		{"todos", "house"},
		{"generated", "home"},
	} {
		t.Run(store.name, func(t *testing.T) {
			var dir string
			if store.name == "generated" {
				dir = storeIn(t, nowNestedFiles())
			} else {
				dir = t.TempDir()
				if err := copyTree(filepath.Join("..", "tests", "stores", store.name), dir); err != nil {
					t.Fatal(err)
				}
				t.Chdir(dir)
			}
			t.Setenv("TT_TEST_NOW", "2026-11-27T01:30:00Z")
			t.Setenv("GIT_DIR", filepath.Join(dir, "absent.git"))
			for _, mode := range []struct {
				name string
				args []string
			}{
				{"now", nil},
				{"topic", []string{store.topic}},
			} {
				t.Run(mode.name, func(t *testing.T) {
					got := nowStdout(t, dir, mode.args)
					if store.name == "generated" {
						if !bytes.Contains(got, []byte("(3000)")) {
							t.Fatal("the generated group is missing tasks")
						}
						if mode.name == "topic" && !bytes.Contains(got, []byte("  amended by "+nowTaskID(3001)+", "+nowTaskID(3003)+"\n")) {
							t.Fatal("the generated topic is missing the ordered amendments")
						}
					}
					checkNowGolden(t, filepath.Join(goldens, store.name+"-"+mode.name+".txt.gz"), got)
				})
			}
		})
	}
}

func nowTaskID(n int) string { return fmt.Sprintf("20261120-090000-0-%04x", n) }

func nowNestedFiles() map[string]string {
	files := map[string]string{
		settingsFile:     head3 + folders3 + "  'tasks/': {kind: task}\n",
		"lists/area.md":  "- home: The home.\n- garden: The garden.\n",
		"lists/owner.md": smallStore["lists/owner.md"],
	}
	for n := range 3000 {
		root := n / 1000 * 1000
		var parent string
		switch n - root {
		case 0:
		case 70:
			parent = nowTaskID(n) // self parent
		case 71:
			parent = nowTaskID(4000) // missing parent
		case 72:
			parent = nowTaskID(n + 1)
		case 73:
			parent = nowTaskID(n - 1) // closes the two-task cycle
		default:
			if n-root < 70 || n-root == 74 {
				parent = nowTaskID(n - 1)
			} else {
				parent = nowTaskID(root)
			}
		}
		fields := "topic: home\nstate: waiting\nowner: owner\n"
		if parent != "" {
			fields += "parent: " + parent + "\n"
		}
		title := fmt.Sprintf("Task %04d", n)
		files["tasks/2026-11-20 "+title+".md"] = "---\nid: " + nowTaskID(n) + "\n" + fields + "---\n# " + title + "\n"
	}
	for n, decision := range []struct{ topic, extra, text string }{
		{"home", "", "Set the schedule."},
		{"garden", "amends: " + nowTaskID(3000), "Set the garden schedule."},
		{"home", "amends: " + nowTaskID(3000), "Set the weekday schedule."},
		{"home", "amends: " + nowTaskID(3000), "Set the weekend schedule."},
		{"home", "replaces: " + nowTaskID(3002), "Keep weekdays open."},
	} {
		id := nowTaskID(3000 + n)
		files[recPath(id)] = recText(id, "decision", "topic: "+decision.topic+"\n"+decision.extra, decision.text+sections)
	}
	return files
}

// Run the command against an isolated store folder without setting up a remote.
func nowStdout(t *testing.T, dir string, args []string) []byte {
	t.Helper()
	out, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	oldState, oldStdout, oldSayTo := st, os.Stdout, sayTo
	defer func() { st, os.Stdout, sayTo = oldState, oldStdout, oldSayTo }()
	st, os.Stdout, sayTo = &State{copy: dir, ready: true}, out, out
	cmdNow(args)
	got, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// The goldens hold the full stdout of the 0.11.0 renderer, compressed so the
// large group can be compared byte for byte without a large text fixture.
func checkNowGolden(t *testing.T, path string, got []byte) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	zip, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer zip.Close()
	want, err := io.ReadAll(zip)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		i := 0
		for i < min(len(got), len(want)) && got[i] == want[i] {
			i++
		}
		t.Fatalf("stdout differs at byte %d\n got: %q\nwant: %q", i, got[i:min(i+100, len(got))], want[i:min(i+100, len(want))])
	}
}

func TestNowNestedLinear(t *testing.T) {
	items := make([]*Item, 20000)
	for i := range items {
		items[i] = &Item{ID: nowTaskID(i), Part: "page", Todo: true, State: "waiting", Category: "open", Head: "Task"}
		if i%4 != 0 {
			items[i].ParentID = items[i-i%4].ID
		}
	}
	sto := &Store{
		Settings: defaultSettings(),
		Cat:      &Catalog{Items: items, L: &Lists{Owner: &ListFile{}}},
	}
	var out strings.Builder
	start := time.Now()
	sto.openTodos(&out)
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Errorf("rendering %d tasks in one waiting group took %v, want under 3s", len(items), elapsed)
	}
	if n := strings.Count(out.String(), "- "); n != len(items) {
		t.Errorf("rendered %d tasks, want %d", n, len(items))
	}
}
