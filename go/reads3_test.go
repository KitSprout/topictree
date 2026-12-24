package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestStatusJSONKeys(t *testing.T) {
	const settings = head3 + folders3 + "  'private/': {kind: excluded}\n  'archive/': {route: refused}\n"
	const prID = "20261127-093000-nas-abcd"
	for _, populated := range []bool{false, true} {
		t.Run(map[bool]string{false: "defaults", true: "populated"}[populated], func(t *testing.T) {
			m := newUsageMachine(t)
			for _, kv := range m.env {
				key, value, _ := strings.Cut(kv, "=")
				switch key {
				case "HOME", "USERPROFILE", "XDG_CONFIG_HOME", "APPDATA", "CLAUDE_CONFIG_DIR":
					t.Setenv(key, value)
				}
			}
			dir := statusJSONStore(t, settings, map[string]string{settingsFile: settings})
			dir, err := filepath.EvalSymlinks(dir)
			if err != nil {
				t.Fatal(err)
			}
			st.copy, st.gitDir = dir, filepath.Join(dir, ".git")
			m.git("-C", dir, "init", "-q", "-b", "main")
			m.git("-C", dir, "add", settingsFile)
			m.git("-C", dir, "-c", "user.name=test", "-c", "user.email=test@example.invalid", "commit", "-qm", "settings")
			oldChoice, oldCall, oldFacts, oldPrint, oldUsage := chosenCache, callStore, facts, printStore, usage
			chosenCache, callStore.name, callStore.given, printStore, usage.read = nil, "", false, "", false
			t.Cleanup(func() {
				chosenCache, callStore, facts, printStore, usage = oldChoice, oldCall, oldFacts, oldPrint, oldUsage
			})
			t.Setenv(storeDirEnv, dir)
			t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(m.root, "absent"))

			type field struct {
				key   string
				value any
			}
			want := []field{
				{"version", 1}, {"branch", "main"}, {"automatic_sync", "on"}, {"seconds_since_fetch", nil},
				{"commits_not_pushed", 0}, {"not_taken_in", 0}, {"sync_stop", nil}, {"store_unusable", nil},
			}
			empty := []string{}
			more := []field{
				{"store_folder", dir}, {"store_folder_from", storeDirEnv}, {"host", nil}, {"store_name", ""},
				{"other_stores", empty}, {"remote", false}, {"confirm_commands", "on"}, {"usage_log", "off"},
				{"files_not_checked_in", empty}, {"proposals", empty}, {"pr_branches", empty}, {"worktrees", 0}, {"credential", nil},
				{"upgrade_proposal", nil}, {"claude_entries_missing", nil},
			}
			if populated {
				st.host = "nas"
				m.git("-C", dir, "config", "topictree.host", st.host)
				m.git("-C", dir, "remote", "add", "origin", filepath.Join(m.root, "remote.git"))
				m.git("-C", dir, "update-ref", "refs/remotes/origin/main", "HEAD")
				m.git("-C", dir, "worktree", "add", "-qb", "draft", filepath.Join(m.root, "draft"))
				m.git("-C", dir, "config", "core.sshCommand", st.sshCommand())
				putUsageFile(t, st.keyFile(), "fixture\n")
				putUsageFile(t, filepath.Join(dir, "draft note.md"), "# Draft\n")
				putUsageFile(t, filepath.Join(dir, "records", "record.md"), "# Record\n")
				putUsageFile(t, filepath.Join(dir, "private", "skip.md"), "# Excluded\n")
				putUsageFile(t, filepath.Join(dir, "archive", "skip.md"), "# Refused\n")
				putUsageFile(t, filepath.Join(st.proposalDir(), "p123abc"), "made 2026-11-27T09:30:00\narg \"checkin\"\n")
				putUsageFile(t, filepath.Join(st.prDir(), prID), "made 2026-11-27T09:30:00\npushed yes\n")
				cfg := filepath.Join(m.configDir(), "config")
				putUsageFile(t, cfg, fmt.Sprintf("primary = work\n[store \"work\"]\nfolder = %s\nconfirm_commands = off\n[store \"other\"]\nfolder = %s\n[log]\nusage = on\n", dir, filepath.Join(m.root, "other")))
				t.Setenv(storeDirEnv, "")
				t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(m.root, "claude"))
				want = append(want, field{"skill_notices", []string{"Claude Code: skills differ from the store files or this binary; run topictree setup claude."}})
				more = []field{
					{"store_folder", dir}, {"store_folder_from", `[store "work"] in ` + cfg + ", the primary store"}, {"host", "nas"}, {"store_name", "work"},
					{"other_stores", []string{"other"}}, {"remote", true}, {"confirm_commands", "off"}, {"usage_log", "on"},
					{"files_not_checked_in", []string{"draft note.md"}}, {"proposals", []string{"p123abc"}},
					{"pr_branches", []string{"topictree/" + prID}}, {"worktrees", 1}, {"credential", "in_use"},
					{"upgrade_proposal", nil}, {"claude_entries_missing", nil},
				}
			}
			want = append(want, more...)
			out, _ := captureStd(t)
			check := func() {
				t.Helper()
				out.Reset()
				statusJSON()
				d := json.NewDecoder(strings.NewReader(out.String()))
				if open, err := d.Token(); err != nil || open != json.Delim('{') {
					t.Fatalf("invalid status JSON: %v\n%s", err, out)
				}
				for _, f := range want {
					if key, err := d.Token(); err != nil || key != f.key {
						t.Fatalf("next key = %v (%v), want %q\n%s", key, err, f.key, out)
					}
					var got json.RawMessage
					expected, _ := json.Marshal(f.value)
					if err := d.Decode(&got); err != nil || string(got) != string(expected) {
						t.Errorf("%s = %s (%v), want %s", f.key, got, err, expected)
					}
				}
				if end, err := d.Token(); err != nil || end != json.Delim('}') {
					t.Fatalf("unexpected field %v (%v)\n%s", end, err, out)
				}
			}
			check()
			if populated {
				m.git("-C", dir, "config", "--unset", "core.sshCommand")
				for i := range want {
					if want[i].key == "credential" {
						want[i].value = "not_in_use"
					}
				}
				check()
			}
		})
	}
}

func TestStatusJSONUnusableCases(t *testing.T) {
	const (
		usable = head3 + folders3
		newer  = head + "format: 4\n" + folders3
		older  = head + "format: 2\n" + folders3

		newerMessage = "the data is in format 4, newer than this topictree understands (3); update topictree."
	)
	// These values were captured from status --json in 0.11.0. An empty
	// expectation stands for JSON null.
	for _, tc := range []struct {
		name, committed, working, want string
	}{
		{"usable", usable, usable, ""},
		{"missing", usable, "", "no topictree.yaml at the top of <store>. Every store needs one, with owners."},
		{"not plain", usable, "", "topictree.yaml is not a plain file; only plain files belong in TopicTree. It is not read."},
		{"newer at HEAD", newer, usable, newerMessage},
		{"newer in working file", usable, newer, newerMessage},
		{"not format 3", older, older, "topictree.yaml has no format: 3; this TopicTree reads format 3 only (a store is converted outside it)."},
		{"no owners", usable, "timezone: Asia/Taipei\nformat: 3\n" + folders3, "topictree.yaml names no owners. Fix: add owners: with the e-mail commit identities of the people who commit to this store by hand."},
		{"malformed YAML", usable, "format: [\n", ""},
		{"older HEAD and usable working file", older, usable, ""},
		{"different newer formats", newer, head + "format: 5\n" + folders3, newerMessage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string]string{}
			if tc.working != "" {
				files[settingsFile] = tc.working
			}
			dir := statusJSONStore(t, tc.committed, files)
			if tc.name == "not plain" {
				if err := os.Mkdir(settingsFile, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			want := "null"
			if tc.want != "" {
				b, err := json.Marshal(strings.ReplaceAll(tc.want, "<store>", dir))
				if err != nil {
					t.Fatal(err)
				}
				want = string(b)
			}
			if got := statusJSONUnusable(t, statusJSON); got != want {
				t.Errorf("store_unusable = %s, want %s", got, want)
			}
		})
	}
}

func TestStatusJSONReadsNoPages(t *testing.T) {
	skipOnWindows(t, "a folder is made unreadable with mode 000")
	const (
		settings = head3 + folders3 + "  'pages/': {kind: page}\n"
		page     = "pages/home.md"
	)
	statusJSONStore(t, settings, map[string]string{
		settingsFile:    settings,
		"lists/area.md": "- home: the home\n",
		page:            "# Home\n",
	})
	if err := os.Chmod("pages", 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod("pages", 0o755) })
	work := &statusCountingSource{source: diskSource{held: map[string]bool{page: true}}}
	if got := statusJSONUnusable(t, func() { statusJSONFrom(func() source { return work }) }); got != "null" {
		t.Errorf("store_unusable = %s, want null", got)
	}
	if len(work.accessed) == 0 {
		t.Fatal("status did not read the working settings")
	}
	for _, p := range work.accessed {
		if p != settingsFile {
			t.Errorf("status accessed %s, want only %s", p, settingsFile)
		}
	}
}

type statusCountingSource struct {
	source
	accessed []string
}

func (s *statusCountingSource) stat(rel string) (string, int64) {
	s.accessed = append(s.accessed, rel)
	return s.source.stat(rel)
}

func (s *statusCountingSource) entries(dir string) ([]srcEntry, error) {
	s.accessed = append(s.accessed, dir)
	if dir == "pages" {
		return nil, os.ErrPermission // The folder is unreadable even when tests run as root.
	}
	return s.source.entries(dir)
}

func (s *statusCountingSource) bytes(rel string) ([]byte, error) {
	s.accessed = append(s.accessed, rel)
	return s.source.bytes(rel)
}

func (s *statusCountingSource) allFiles() []string {
	s.accessed = append(s.accessed, "all files")
	return s.source.allFiles()
}

func statusJSONStore(t *testing.T, committed string, files map[string]string) string {
	t.Helper()
	dir := storeIn(t, files)
	// Supply HEAD's tree and an already set-up store without writing Git refs.
	headTree := newGitSource()
	headTree.add(settingsFile, "100644", "")
	blob := headTree.files[settingsFile]
	blob.data, blob.read = []byte(committed), true
	previousHead, hadHead := treesRead["HEAD"]
	prev := st
	treesRead["HEAD"] = headTree
	st = &State{ready: true, copy: dir, gitDir: filepath.Join(dir, ".git"), branch: "main"}
	t.Cleanup(func() {
		if hadHead {
			treesRead["HEAD"] = previousHead
		} else {
			delete(treesRead, "HEAD")
		}
		st = prev
	})
	return dir
}

func statusJSONUnusable(t *testing.T, run func()) string {
	t.Helper()
	out, err := os.Create(filepath.Join(t.TempDir(), "status.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	prev := std
	std.out = out
	defer func() { std = prev }()
	run()
	b, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		StoreUnusable json.RawMessage `json:"store_unusable"`
	}
	if err := json.Unmarshal(b, &result); err != nil {
		t.Fatalf("invalid status JSON: %v\n%s", err, b)
	}
	return string(result.StoreUnusable)
}

// As case fd32: a format-3 kind folder that cannot be read,
// or a folder under it, is told as the records folder is: a pages, task,
// lists, asset or store kind's folder. Root reads every folder, so the test
// skips there (the Linux suites run as root), as TestUnreadableFolder does.
func TestUnreadableKindFolders3(t *testing.T) {
	skipOnWindows(t, "a folder is made unreadable with mode 000")
	if os.Geteuid() == 0 {
		t.Skip("root reads every folder")
	}
	for _, dir := range []string{"topics", "tasks/2026", "lists", "devices", "reports"} {
		t.Run(dir, func(t *testing.T) {
			storeIn(t, map[string]string{
				settingsFile: head + "format: 3\nkinds:\n  device: {path: '{title}.md'}\n" +
					"paths:\n  'records/': {kind: record}\n  'topics/': {kind: page}\n  'lists/': {kind: list}\n" +
					"  'tasks/': {kind: task}\n  'devices/': {kind: device}\n  'reports/': {kind: asset}\n  'private/': {kind: excluded}\n",
				"lists/area.md":                  "- home: the home\n",
				"topics/home.md":                 "# Home\n",
				"tasks/2026/2026-11-20 Paint.md": "---\nid: 20261120-090000-nas-0101\ntopic: home\nstate: todo\n---\n# Paint\n",
				"devices/nas.md":                 "---\nid: 20261120-090000-nas-0102\ntopic: home\n---\n# nas\n",
				"reports/w47.md":                 "# Week 47\n",
				"private/x/y.md":                 "# Not read\n",
			})
			if err := os.Chmod(dir, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
			sto := loadStore(diskSource{})
			n := 0
			for _, p := range sto.Problems {
				if p.Code == "rec-not-plain" && p.Path == dir && strings.Contains(p.plain(), dir+" cannot be read") {
					n++
				}
			}
			if n != 1 {
				t.Errorf("%s: %v", dir, sto.Problems)
			}
		})
	}
	// An excluded folder is never read, so it is never told.
	t.Run("excluded", func(t *testing.T) {
		storeIn(t, map[string]string{
			settingsFile:     head + "format: 3\npaths:\n  'records/': {kind: record}\n  'lists/': {kind: list}\n  'private/': {kind: excluded}\n",
			"lists/area.md":  "- home: the home\n",
			"private/x/y.md": "# Not read\n",
		})
		if err := os.Chmod("private/x", 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod("private/x", 0o755) })
		for _, p := range loadStore(diskSource{}).Problems {
			if p.Code == "rec-not-plain" {
				t.Errorf("%v", p)
			}
		}
	})
}

// The check before the push (the
// pre-push hook's too) refuses to push a format-3 folder's commits onto a
// remote whose topictree.yaml says a newer format.
func TestBroughtCheckHoldsANewerRemoteFormat(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := chdirTemp(t)
	t.Setenv("HOME", dir)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	prev := *st
	defer func() { *st = prev }()
	st.copy, st.host, st.branch = dir, "nas", "dev"
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=hand", "GIT_AUTHOR_EMAIL=hand@example.invalid", "GIT_COMMITTER_NAME=hand", "GIT_COMMITTER_EMAIL=hand@example.invalid")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	settings := func(format string) {
		t.Helper()
		text := "format: " + format + "\nowners: [owner@example.com]\ntimezone: Asia/Taipei\npaths:\n  'records/': {kind: record}\n  'lists/': {kind: list}\n"
		if err := os.WriteFile(settingsFile, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll("lists", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile("lists/area.md", []byte("- home: the home\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		run("add", "-A")
		run("commit", "-q", "-m", "format "+format)
	}
	run("init", "-q", "-b", "dev")
	st.gitDir = run("rev-parse", "--absolute-git-dir")
	settings("4")
	newer := run("rev-parse", "HEAD")
	settings("3")
	mine := run("rev-parse", "HEAD")
	if err := broughtCheck(newer, mine); err == nil || !strings.Contains(err.Error(), "the remote's data is in format 4, newer than this topictree understands (3); update topictree") {
		t.Errorf("a format-3 folder's commits onto format 4: %v", err)
	}
	// settings without format: 3 after it are held the same (no format-2 case)
	settings("2")
	if err := broughtCheck(newer, run("rev-parse", "HEAD")); err == nil || !strings.Contains(err.Error(), "the remote's data is in format 4") {
		t.Errorf("commits that leave format: 3 out, onto format 4: %v", err)
	}
}

// status --json names the old key that gave the store's folder, and reads it
// as the section it stands for.
func TestStatusJSONOldFormatConfigNamesTheKey(t *testing.T) {
	m := newUsageMachine(t)
	dir := m.store("work", nil)
	cfg := filepath.Join(m.configDir(), "config")
	putUsageFile(t, cfg, "store_dir="+dir+"\n")
	out, errOut, code := m.run("", nil, "status", "--json")
	if code != 0 {
		t.Fatalf("status --json gave %d:\n%s%s", code, out, errOut)
	}
	var doc struct {
		From string `json:"store_folder_from"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("status --json is not JSON: %v\n%s", err, out)
	}
	if want := `store_dir in ` + cfg + `, read as [store "main"]`; doc.From != want {
		t.Errorf("store_folder_from = %q, want %q", doc.From, want)
	}
}
