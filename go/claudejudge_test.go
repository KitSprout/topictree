package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// claudeFix is a private machine for judgeClaude: a config file with the
// store main (command ttm), links topictree, tt and ttm to this test's
// program, and nothing else on PATH.
type claudeFix struct {
	copy     string // the store folder
	claude   string // Claude Code's config folder
	settings string
	links    string
}

func newClaudeFix(t *testing.T) *claudeFix {
	t.Helper()
	needSymlink(t)
	isolateConfig(t)
	f := &claudeFix{copy: filepath.Join(t.TempDir(), "store"), claude: filepath.Join(t.TempDir(), "claude"), links: t.TempDir()}
	f.settings = filepath.Join(f.claude, "settings.json")
	t.Setenv("TT_TEST_LINK_DIR", f.links)
	t.Setenv("PATH", f.links)
	t.Setenv("CLAUDE_CONFIG_DIR", f.claude)
	writeConfig(t, "[store \"main\"]\nfolder = "+f.copy+"\ncommand = ttm\n")
	f.link(t, "topictree")
	f.link(t, "tt")
	f.link(t, "ttm")
	return f
}

// link makes a link to the test's program under a short command's word.
func (f *claudeFix) link(t *testing.T, name string) {
	t.Helper()
	if err := os.Symlink(selfPath(), cmdFile(name)); err != nil {
		t.Fatal(err)
	}
}

func (f *claudeFix) mkClaude(t *testing.T) {
	t.Helper()
	if err := os.MkdirAll(f.claude, 0o755); err != nil {
		t.Fatal(err)
	}
}

func (f *claudeFix) write(t *testing.T, text string) {
	t.Helper()
	f.mkClaude(t)
	if err := os.WriteFile(f.settings, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// full writes every entry of the machine's list through the merge.
func (f *claudeFix) full(t *testing.T) {
	t.Helper()
	f.only(t, machineRules(f.copy))
}

// only merges just these entries into the file.
func (f *claudeFix) only(t *testing.T, r permissionRules) {
	t.Helper()
	f.mkClaude(t)
	if _, _, err := mergeSettings(f.settings, r); err != nil {
		t.Fatal(err)
	}
}

// without rewrites the file with the given entries removed from every list.
func (f *claudeFix) without(t *testing.T, gone ...string) {
	t.Helper()
	b, err := os.ReadFile(f.settings)
	if err != nil {
		t.Fatal(err)
	}
	kvs, _, err := editPermissionEntries(b, permissionRules{gone, gone, gone}, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.settings, encodeObject(kvs), 0o644); err != nil {
		t.Fatal(err)
	}
}

// add puts an entry first in one of the file's lists, whatever its layout.
func (f *claudeFix) add(t *testing.T, list string, entry any) {
	t.Helper()
	b, err := os.ReadFile(f.settings)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]map[string][]any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	doc["permissions"][list] = append([]any{entry}, doc["permissions"][list]...)
	out, _ := json.Marshal(doc)
	f.write(t, string(out))
}

// pinTimes sets the modification time of Claude Code's folder and of the
// settings file, where each can carry one, to a fixed old time, and gives the
// paths with that time, so that a write shows afterwards.
func pinTimes(f *claudeFix) map[string]time.Time {
	old := time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)
	out := map[string]time.Time{}
	for _, p := range []string{f.claude, f.settings} {
		if os.Chtimes(p, old, old) == nil {
			out[p] = old
		}
	}
	return out
}

func claudeNames(d string) []string {
	var out []string
	_ = filepath.WalkDir(d, func(p string, e os.DirEntry, err error) error {
		if err == nil {
			rel, _ := filepath.Rel(d, p)
			out = append(out, rel)
		}
		return nil
	})
	return out
}

func TestJudgeClaude(t *testing.T) {
	type want struct {
		present, unknown, entry bool
		missing, counted        int
	}
	gitDeny := func(f *claudeFix) string { return "Edit(" + rulePath(f.copy) + "/.git/**)" }
	ownDenies := func() []string {
		return []string{"Edit(" + rulePath(programFile()) + ")", "Edit(" + rulePath(cmdFile("tt")) + ")", "Edit(" + rulePath(cmdFile("ttm")) + ")"}
	}
	rows := []struct {
		name  string
		setup func(t *testing.T, f *claudeFix)
		want  want
	}{
		{"no folder", func(t *testing.T, f *claudeFix) {}, want{}},
		{"folder, no file", func(t *testing.T, f *claudeFix) { f.mkClaude(t) }, want{present: true, missing: 41, counted: 34}},
		{"empty braces", func(t *testing.T, f *claudeFix) { f.write(t, "{}") }, want{present: true, missing: 41, counted: 34}},
		{"skills only", func(t *testing.T, f *claudeFix) {
			d := filepath.Join(f.claude, "skills", "topictree")
			_ = os.MkdirAll(d, 0o755)
			_ = os.WriteFile(filepath.Join(d, "VERSION"), []byte("0\n"), 0o644)
		}, want{present: true, missing: 41, counted: 34}},
		{"a lone ask sitting in allow", func(t *testing.T, f *claudeFix) {
			f.only(t, permissionRules{Allow: []string{"Bash(topictree confirm *)"}})
		}, want{true, false, true, 41, 34}},
		{"full file", func(t *testing.T, f *claudeFix) { f.full(t) }, want{present: true, entry: true}},
		{"the confirm ask gone", func(t *testing.T, f *claudeFix) {
			f.full(t)
			f.without(t, "Bash(topictree confirm *)")
		}, want{true, false, true, 1, 1}},
		{"the store git deny gone", func(t *testing.T, f *claudeFix) {
			f.full(t)
			f.without(t, gitDeny(f))
		}, want{true, false, true, 1, 1}},
		{"only the topictree allow", func(t *testing.T, f *claudeFix) {
			f.only(t, permissionRules{Allow: []string{"Bash(topictree *)"}})
		}, want{true, false, true, 40, 34}},
		{"deny entries only", func(t *testing.T, f *claudeFix) {
			f.only(t, permissionRules{Deny: machineRules(f.copy).Deny})
		}, want{true, false, true, 31, 24}},
		{"a short command gone, its link deny kept", func(t *testing.T, f *claudeFix) {
			f.full(t)
			f.without(t, append(append([]string{}, shortCmdEntries("ttm").Allow...), shortCmdEntries("ttm").Ask...)...)
		}, want{true, false, true, 8, 7}},
		{"a short command's asks gone", func(t *testing.T, f *claudeFix) {
			f.full(t)
			f.without(t, shortCmdEntries("ttm").Ask...)
		}, want{true, false, true, 7, 7}},
		{"entries written another way", func(t *testing.T, f *claudeFix) {
			f.full(t)
			f.without(t, "Bash(topictree confirm *)")
			f.add(t, "ask", "Bash(topictree confirm:*)")
			f.add(t, "allow", "Bash(ttx *)")
			f.add(t, "deny", "Edit(//x/ttx)")
		}, want{true, false, true, 1, 1}},
		{"ask moved into allow", func(t *testing.T, f *claudeFix) {
			f.full(t)
			f.without(t, "Bash(topictree confirm *)")
			f.add(t, "allow", "Bash(topictree confirm *)")
		}, want{true, false, true, 1, 1}},
		{"a second store saved after the file was written", func(t *testing.T, f *claudeFix) {
			f.full(t)
			writeConfig(t, "[store \"main\"]\nfolder = "+f.copy+"\ncommand = ttm\n\n[store \"home\"]\nfolder = "+filepath.Join(filepath.Dir(f.copy), "home")+"\ncommand = tth\n")
			f.link(t, "tth")
		}, want{true, false, true, 17, 12}},
		{"foreign topictree on PATH, full file", func(t *testing.T, f *claudeFix) {
			f.full(t)
			otherProgramOnPath(t, "topictree")
		}, want{present: true, entry: true}},
		{"foreign topictree on PATH, git deny gone", func(t *testing.T, f *claudeFix) {
			f.full(t)
			f.without(t, gitDeny(f))
			otherProgramOnPath(t, "topictree")
		}, want{true, false, true, 1, 1}},
		{"no topictree on PATH, only the allow", func(t *testing.T, f *claudeFix) {
			f.only(t, permissionRules{Allow: []string{"Bash(topictree *)"}})
			if err := os.Remove(filepath.Join(f.links, binaryName())); err != nil {
				t.Fatal(err)
			}
		}, want{true, false, true, 40, 17}},
		{"second copy of the program, foreign topictree on PATH", func(t *testing.T, f *claudeFix) {
			f.full(t)
			f.without(t, ownDenies()...)
			f.only(t, permissionRules{Deny: []string{"Edit(//elsewhere/topictree)", "Edit(//elsewhere/tt)", "Edit(//elsewhere/ttm)"}})
			otherProgramOnPath(t, "topictree")
		}, want{true, false, true, 3, 0}},
		{"second copy of the program, topictree on PATH is the running one", func(t *testing.T, f *claudeFix) {
			f.full(t)
			f.without(t, ownDenies()...)
			f.only(t, permissionRules{Deny: []string{"Edit(//elsewhere/topictree)", "Edit(//elsewhere/tt)", "Edit(//elsewhere/ttm)"}})
		}, want{true, false, true, 3, 3}},
		{"mode 000", func(t *testing.T, f *claudeFix) {
			skipOnWindows(t, "file modes")
			if os.Geteuid() == 0 {
				t.Skip("root reads a mode 000 file")
			}
			f.full(t)
			if err := os.Chmod(f.settings, 0); err != nil {
				t.Fatal(err)
			}
		}, want{present: true, unknown: true}},
		{"not JSON", func(t *testing.T, f *claudeFix) { f.write(t, `{"permissions": {"allow": [`) }, want{present: true, unknown: true}},
		{"permissions written twice", func(t *testing.T, f *claudeFix) { f.write(t, `{"permissions": {}, "permissions": {}}`) }, want{present: true, unknown: true}},
		{"a folder at the name", func(t *testing.T, f *claudeFix) {
			if err := os.MkdirAll(f.settings, 0o755); err != nil {
				t.Fatal(err)
			}
		}, want{present: true, unknown: true}},
		{"a link to a full file", func(t *testing.T, f *claudeFix) {
			f.full(t)
			real := filepath.Join(f.claude, "real.json")
			if err := os.Rename(f.settings, real); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(real, f.settings); err != nil {
				t.Skipf("a symbolic link cannot be made here: %v", err)
			}
		}, want{present: true, entry: true}},
		{"a dangling link", func(t *testing.T, f *claudeFix) {
			f.mkClaude(t)
			if err := os.Symlink(filepath.Join(f.claude, "nowhere.json"), f.settings); err != nil {
				t.Skipf("a symbolic link cannot be made here: %v", err)
			}
		}, want{present: true, missing: 41, counted: 34}},
		{"permissions a list", func(t *testing.T, f *claudeFix) { f.write(t, `{"permissions": []}`) }, want{present: true, unknown: true}},
		{"deny a string", func(t *testing.T, f *claudeFix) { f.write(t, `{"permissions": {"deny": "x"}}`) }, want{present: true, unknown: true}},
		{"numbers among the entries", func(t *testing.T, f *claudeFix) {
			f.full(t)
			f.add(t, "allow", 7)
			f.add(t, "allow", nil)
			f.add(t, "allow", map[string]int{"a": 1})
		}, want{present: true, entry: true}},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			f := newClaudeFix(t)
			r.setup(t, f)
			before := claudeNames(f.claude)
			pinned := pinTimes(f)
			j := judgeClaude(f.copy)
			got := want{j.present, j.unknown, j.anyEntry, j.missing, j.counted}
			if got != r.want {
				t.Errorf("judged %+v, want %+v", got, r.want)
			}
			if j.unknown {
				if j.why == nil {
					t.Error("unknown, and no reason")
				} else if s := j.why.Error(); strings.Contains(s, f.claude) || strings.Contains(s, "settings.json") {
					t.Errorf("the reason holds a path: %q", s)
				}
			}
			if j.present && j.file != f.settings {
				t.Errorf("file = %q, want %q", j.file, f.settings)
			}
			if after := claudeNames(f.claude); !slices.Equal(before, after) {
				t.Errorf("the Claude Code folder changed: %v, then %v", before, after)
			}
			for p, mt := range pinned {
				if fi, err := os.Stat(p); err == nil && !fi.ModTime().Equal(mt) {
					t.Errorf("%s was written: modification time %v, was set to %v", p, fi.ModTime(), mt)
				}
			}
			if wantJudged := r.want.present && r.want.entry && !r.want.unknown; j.judged() != wantJudged {
				t.Errorf("judged() = %v, want %v", j.judged(), wantJudged)
			}
		})
	}
}

// With no copy given the list is the saved stores' alone; with none saved
// nothing is judged and the file is not read.
func TestJudgeClaudeNoCopy(t *testing.T) {
	f := newClaudeFix(t)
	f.full(t)
	if j := judgeClaude(""); !j.present || j.unknown || !j.anyEntry || j.missing != 0 || j.counted != 0 {
		t.Errorf("full file, empty copy: %+v", j)
	}
	writeConfig(t, "")
	f.write(t, `{"permissions": []}`)
	if j := judgeClaude(""); !j.present || j.unknown || j.anyEntry || j.missing != 0 || j.file != "" {
		t.Errorf("no store, empty copy: %+v", j)
	}
}
