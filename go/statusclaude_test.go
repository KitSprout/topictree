package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

var reClaudeLack = regexp.MustCompile(`(?m)^Claude Code lacks (\d+) of the denials and prompts TopicTree relies on; topictree setup claude adds them \(the user approves that command\)\.$`)

const claudeUnknownLine = "Claude Code's permission entries for TopicTree: unknown (topictree setup claude --check says why)\n"

const claudeConfigUnknownLine = "Claude Code's permission entries for TopicTree: unknown (TopicTree's config file cannot be read)\n"

// claudeStatusMachine is a usageMachine with store "work", a link topictree
// to the program first on PATH, and the full permission entries in place.
type claudeStatusMachine struct {
	*usageMachine
	env      []string
	settings string
}

func newClaudeStatusMachine(t *testing.T) *claudeStatusMachine {
	t.Helper()
	needSymlink(t)
	m := newUsageMachine(t)
	// Both names are linked before the store is made, and the link folder is
	// first on PATH for every call, so that no other topictree or tt on the
	// developer's PATH is found.
	for _, name := range []string{binaryName(), filepath.Base(cmdFile("tt"))} {
		if err := os.Symlink(m.prog, filepath.Join(m.root, "bin", name)); err != nil {
			t.Fatal(err)
		}
	}
	c := &claudeStatusMachine{usageMachine: m, settings: filepath.Join(m.root, "claude", "settings.json")}
	c.env = []string{"PATH=" + filepath.Join(m.root, "bin") + string(os.PathListSeparator) + os.Getenv("PATH")}
	m.env = append(m.env, c.env...)
	m.store("work", nil)
	if out, errOut, code := m.run("", c.env, "setup", "claude"); code != 0 {
		t.Fatalf("setup claude gave %d:\n%s%s", code, out, errOut)
	}
	return c
}

func (c *claudeStatusMachine) status(args ...string) (string, string, int) {
	c.t.Helper()
	return c.run("", c.env, append([]string{"status"}, args...)...)
}

// drop takes every entry of the list that holds sub out of the settings file.
func (c *claudeStatusMachine) drop(list string, subs ...string) {
	c.t.Helper()
	b, err := os.ReadFile(c.settings)
	if err != nil {
		c.t.Fatal(err)
	}
	var doc struct {
		Permissions map[string][]string `json:"permissions"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		c.t.Fatal(err)
	}
	var kept []string
	for _, e := range doc.Permissions[list] {
		hit := false
		for _, s := range subs {
			hit = hit || strings.Contains(e, s)
		}
		if !hit {
			kept = append(kept, e)
		}
	}
	if len(kept) == len(doc.Permissions[list]) {
		c.t.Fatalf("no entry of %s holds %q", list, subs)
	}
	doc.Permissions[list] = kept
	b, err = json.Marshal(doc)
	if err != nil {
		c.t.Fatal(err)
	}
	putUsageFile(c.t, c.settings, string(b))
}

func TestStatusClaudeOddFiles(t *testing.T) {
	c := newClaudeStatusMachine(t)
	full, err := os.ReadFile(c.settings)
	if err != nil {
		t.Fatal(err)
	}
	reset := func(t *testing.T) {
		t.Helper()
		os.Chmod(c.settings, 0o644)
		if err := os.RemoveAll(c.settings); err != nil {
			t.Fatal(err)
		}
	}
	unknown := func(t *testing.T) {
		t.Helper()
		out, errOut, code := c.status()
		if code != 0 || !strings.Contains(out, claudeUnknownLine) || strings.Contains(out, wantNothingWaits) {
			t.Errorf("status exit %d, want the unknown line and no Nothing waits:\n%s%s", code, out, errOut)
		}
		for _, p := range []string{c.settings, filepath.Join(c.root, "claude"), "settings.json"} {
			if strings.Contains(out+errOut, p) {
				t.Errorf("status names %q:\n%s%s", p, out, errOut)
			}
		}
	}
	noLine := func(t *testing.T) {
		t.Helper()
		out, errOut, code := c.status()
		if code != 0 || reClaudeLack.MatchString(out) || strings.Contains(out, "permission entries for TopicTree") {
			t.Errorf("status exit %d, want no line about Claude Code's entries:\n%s%s", code, out, errOut)
		}
	}
	t.Run("full file", func(t *testing.T) {
		out, errOut, code := c.status()
		if code != 0 || !strings.Contains(out, wantNothingWaits) {
			t.Errorf("status exit %d, want Nothing waits:\n%s%s", code, out, errOut)
		}
	})
	t.Run("mode 000", func(t *testing.T) {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("a mode-000 file can still be read here")
		}
		defer reset(t)
		reset(t)
		putUsageFile(t, c.settings, string(full))
		if err := os.Chmod(c.settings, 0); err != nil {
			t.Fatal(err)
		}
		unknown(t)
	})
	t.Run("not JSON", func(t *testing.T) {
		defer reset(t)
		reset(t)
		putUsageFile(t, c.settings, `{"permissions": {"allow": [`)
		unknown(t)
	})
	t.Run("permissions twice", func(t *testing.T) {
		defer reset(t)
		reset(t)
		putUsageFile(t, c.settings, `{"permissions": {"allow": ["Bash(topictree *)"]}, "permissions": {}}`)
		unknown(t)
	})
	t.Run("a folder", func(t *testing.T) {
		defer reset(t)
		reset(t)
		if err := os.Mkdir(c.settings, 0o755); err != nil {
			t.Fatal(err)
		}
		unknown(t)
	})
	t.Run("link to a full file", func(t *testing.T) {
		defer reset(t)
		reset(t)
		elsewhere := filepath.Join(c.root, "elsewhere.json")
		putUsageFile(t, elsewhere, string(full))
		if err := os.Symlink(elsewhere, c.settings); err != nil {
			t.Fatal(err)
		}
		noLine(t)
	})
	t.Run("link that leads nowhere", func(t *testing.T) {
		defer reset(t)
		reset(t)
		if err := os.Symlink(filepath.Join(c.root, "nowhere.json"), c.settings); err != nil {
			t.Fatal(err)
		}
		noLine(t)
	})
}

func TestStatusClaudeOneDenyMissing(t *testing.T) {
	c := newClaudeStatusMachine(t)
	base, errOut, code := c.status()
	if code != 0 || !strings.Contains(base, wantNothingWaits) || errOut != "" {
		t.Fatalf("status of the full file, exit %d, want Nothing waits:\n%s%s", code, base, errOut)
	}
	c.drop("deny", "/.git/**)")
	first, errOut, code := c.status()
	if code != 0 || errOut != "" {
		t.Fatalf("status exit %d:\n%s%s", code, first, errOut)
	}
	line := reClaudeLack.FindString(first)
	if line == "" || !strings.Contains(line, "lacks 1 of") {
		t.Fatalf("want the line with 1:\n%s", first)
	}
	var want []string
	for _, l := range strings.Split(strings.TrimSuffix(base, "\n"), "\n") {
		if !strings.HasPrefix(l, "Nothing waits:") {
			want = append(want, l)
		}
	}
	want = append(want, line)
	if got := strings.TrimSuffix(first, "\n"); got != strings.Join(want, "\n") {
		t.Errorf("the report is not the full file's report with the line added:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
	}
	if second, _, code := c.status(); code != 0 || second != first {
		t.Errorf("a second status, exit %d, differs:\n%s\nfrom\n%s", code, second, first)
	}
}

func TestStatusClaudeSeveralStores(t *testing.T) {
	c := newClaudeStatusMachine(t)
	other := c.store("other", nil)
	if out, errOut, code := c.run("", c.env, "setup", "claude"); code != 0 {
		t.Fatalf("setup claude gave %d:\n%s%s", code, out, errOut)
	}
	c.drop("ask", "topictree confirm")
	t.Run("all", func(t *testing.T) {
		out, errOut, code := c.status("--store", "all")
		if code != 0 {
			t.Fatalf("status --store all exit %d:\n%s%s", code, out, errOut)
		}
		blocks := strings.Split(out, "\n\n")
		if len(blocks) < 2 || len(reClaudeLack.FindAllString(out, -1)) != len(blocks) || strings.Contains(out, wantNothingWaits) {
			t.Errorf("want the line in each of %d blocks and no Nothing waits:\n%s%s", len(blocks), out, errOut)
		}
	})
	t.Run("all, a store folder gone", func(t *testing.T) {
		moved := other + ".moved"
		if err := os.Rename(other, moved); err != nil {
			t.Fatal(err)
		}
		defer os.Rename(moved, other)
		// stores are listed by name: "other" is the first block, "work" the second
		out, errOut, code := c.status("--store", "all")
		if n := strings.Count(out, "Claude Code lacks 1 of"); n != 2 || strings.Contains(out, wantNothingWaits) {
			t.Errorf("want the line twice, the block of the gone folder too, and no Nothing waits:\n%s%s", out, errOut)
		}
		if code != 1 || !strings.Contains(errOut, "no TopicTree store folder at") {
			t.Errorf("status --store all exit %d, want 1 and the refusal for the gone folder on standard error:\n%s%s", code, out, errOut)
		}
	})
}

func TestStatusClaudeNoPrimaryStore(t *testing.T) {
	c := newClaudeStatusMachine(t)
	c.store("other", nil)
	c.drop("ask", "topictree confirm")
	out, errOut, code := c.status()
	if code != 1 || !reClaudeLack.MatchString(out) || strings.Contains(out, wantNothingWaits) || !strings.Contains(errOut, "no primary store") {
		t.Errorf("status exit %d, want the line, then the refusal:\n%s%s", code, out, errOut)
	}
}

func TestStatusClaudeSecondProgramCopy(t *testing.T) {
	c := newClaudeStatusMachine(t)
	c.drop("deny", filepath.Base(c.prog), "bin/tt")
	c.drop("allow", "Bash(tt *)")
	c.drop("ask", "Bash(tt ")
	// another file named topictree comes first on PATH
	other := filepath.Join(c.root, "other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	putUsageFile(t, filepath.Join(other, binaryName()), "another program\n")
	if err := os.Chmod(filepath.Join(other, binaryName()), 0o755); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=" + other + string(os.PathListSeparator) + filepath.Join(c.root, "bin") + string(os.PathListSeparator) + os.Getenv("PATH")}
	out, errOut, code := c.run("", env, "status")
	if code != 0 || reClaudeLack.MatchString(out) {
		t.Errorf("status exit %d, want no line:\n%s%s", code, out, errOut)
	}
	// with the program itself found on PATH the same file lacks entries
	out, errOut, code = c.status()
	if code != 0 || !reClaudeLack.MatchString(out) {
		t.Errorf("status exit %d, want the line:\n%s%s", code, out, errOut)
	}
}

// statusJSONKeys runs status --json, with more arguments, and returns the document's members as written.
func (c *claudeStatusMachine) statusJSONKeys(args ...string) map[string]string {
	c.t.Helper()
	out, errOut, code := c.status(append([]string{"--json"}, args...)...)
	if code != 0 {
		c.t.Fatalf("status --json gave %d:\n%s%s", code, out, errOut)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		c.t.Fatalf("status --json is not JSON: %v\n%s", err, out)
	}
	m := map[string]string{}
	for k, v := range doc {
		m[k] = string(v)
	}
	return m
}

func TestStatusJSONClaudeEntriesMissing(t *testing.T) {
	c := newClaudeStatusMachine(t)
	full, err := os.ReadFile(c.settings)
	if err != nil {
		t.Fatal(err)
	}
	want := func(t *testing.T, value string) {
		t.Helper()
		if got := c.statusJSONKeys()["claude_entries_missing"]; got != value {
			t.Errorf("claude_entries_missing = %s, want %s", got, value)
		}
	}
	put := func(s string) {
		t.Helper()
		os.Chmod(c.settings, 0o644)
		if err := os.RemoveAll(c.settings); err != nil {
			t.Fatal(err)
		}
		putUsageFile(t, c.settings, s)
	}
	t.Run("full file", func(t *testing.T) { want(t, "0") })
	t.Run("the confirm ask taken out", func(t *testing.T) {
		defer put(string(full))
		c.drop("ask", "topictree confirm")
		want(t, "1")
		// the text line holds the number the key holds
		out, errOut, code := c.status()
		if m := reClaudeLack.FindStringSubmatch(out); code != 0 || m == nil || m[1] != "1" {
			t.Errorf("status exit %d, want the line with 1:\n%s%s", code, out, errOut)
		}
	})
	t.Run("mode 000", func(t *testing.T) {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("a mode-000 file can still be read here")
		}
		defer put(string(full))
		put(string(full))
		if err := os.Chmod(c.settings, 0); err != nil {
			t.Fatal(err)
		}
		want(t, "null")
	})
	t.Run("no saved store", func(t *testing.T) {
		cfg := filepath.Join(c.configDir(), "config")
		saved, err := os.ReadFile(cfg)
		if err != nil {
			t.Fatal(err)
		}
		defer os.WriteFile(cfg, saved, 0o600)
		var kept []string
		in := false
		for _, l := range strings.Split(string(saved), "\n") {
			if strings.HasPrefix(l, "[") {
				in = strings.HasPrefix(l, "[store")
			}
			if !in {
				kept = append(kept, l)
			}
		}
		if err := os.WriteFile(cfg, []byte(strings.Join(kept, "\n")), 0o600); err != nil {
			t.Fatal(err)
		}
		oldEnv := c.env
		defer func() { c.env = oldEnv }()
		c.env = append(append([]string(nil), c.env...), "TT_STORE_DIR="+filepath.Join(c.root, "stores", "work"))
		want(t, "null")
	})
	t.Run("no entry of TopicTree", func(t *testing.T) {
		defer put(string(full))
		put("{}")
		want(t, "null")
	})
	t.Run("not JSON", func(t *testing.T) {
		defer put(string(full))
		put(`{"permissions": {"allow": [`)
		want(t, "null")
	})
	t.Run("no Claude Code folder", func(t *testing.T) {
		defer put(string(full))
		if err := os.RemoveAll(filepath.Dir(c.settings)); err != nil {
			t.Fatal(err)
		}
		want(t, "null")
	})
	// last: a second store leaves no primary, so later rows would be refused
	t.Run("a second store saved after the setup", func(t *testing.T) {
		c.store("second", nil)
		keys := c.statusJSONKeys("--store", "work")
		n, err := strconv.Atoi(keys["claude_entries_missing"])
		if err != nil || n <= 1 {
			t.Fatalf("claude_entries_missing = %s, want a number above 1", keys["claude_entries_missing"])
		}
		out, errOut, code := c.status("--store", "work")
		if m := reClaudeLack.FindStringSubmatch(out); code != 0 || m == nil || m[1] != strconv.Itoa(n) {
			t.Errorf("status --store work exit %d, want the line with %d:\n%s%s", code, n, out, errOut)
		}
	})
}

func TestStatusJSONUpgradeProposal(t *testing.T) {
	c := newClaudeStatusMachine(t)
	dir := filepath.Join(c.configDir(), "proposals")
	const sum = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	body := "made 2026-11-27T09:30:00\nfrom 1.0.0\nto 1.0.1\nsha256 " + sum + "\n"
	want := func(t *testing.T, value string) {
		t.Helper()
		doc := c.statusJSONKeys()
		if got := doc["upgrade_proposal"]; got != value {
			t.Errorf("upgrade_proposal = %s, want %s", got, value)
		}
		if got := doc["proposals"]; got != "[]" {
			t.Errorf("proposals = %s, want []", got)
		}
	}
	t.Run("none", func(t *testing.T) { want(t, "null") })
	t.Run("a proposal waits that can still be made", func(t *testing.T) {
		putUsageFile(t, filepath.Join(dir, "u123456abcdef"), "made 2026-11-27T09:30:00\nfrom "+version+"\nto 99.0.0\nsha256 "+sum+"\n")
		defer os.RemoveAll(dir)
		want(t, `"u123456abcdef"`)
	})
	t.Run("a proposal waits, stale as it is", func(t *testing.T) {
		putUsageFile(t, filepath.Join(dir, "u123456abcdef"), body)
		defer os.RemoveAll(dir)
		want(t, `"u123456abcdef"`)
	})
	t.Run("an unreadable file beside a readable one", func(t *testing.T) {
		putUsageFile(t, filepath.Join(dir, "u123456abcdef"), body)
		putUsageFile(t, filepath.Join(dir, "u0000000000aa"), "nonsense\n")
		defer os.RemoveAll(dir)
		want(t, `"u123456abcdef"`)
	})
	t.Run("only an unreadable file", func(t *testing.T) {
		putUsageFile(t, filepath.Join(dir, "u0000000000aa"), "nonsense\n")
		defer os.RemoveAll(dir)
		want(t, "null")
	})
}

// A config file that cannot be read leaves the stores saved unknown, so the
// entries Claude Code lacks cannot be counted: status says unknown and does not
// say Nothing waits.
func TestStatusClaudeConfigUnreadable(t *testing.T) {
	c := newClaudeStatusMachine(t)
	c.drop("deny", "/.git/**)")
	cfg := filepath.Join(c.configDir(), "config")
	saved, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(cfg); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(cfg, 0o755); err != nil {
		t.Fatal(err)
	}
	defer func() {
		os.RemoveAll(cfg)
		os.WriteFile(cfg, saved, 0o600)
	}()
	env := append(append([]string(nil), c.env...), "TT_STORE_DIR="+filepath.Join(c.root, "stores", "work"))
	out, errOut, code := c.run("", env, "status")
	if !strings.Contains(out, claudeConfigUnknownLine) || strings.Contains(out, wantNothingWaits) {
		t.Errorf("status exit %d, want the unknown line and no Nothing waits:\n%s%s", code, out, errOut)
	}
}

// init does not blame Claude Code's settings.json for a config file it cannot
// read: what it prints is what it printed before the status judged that case.
func TestInitConfigUnreadableBlamesNoSettingsFile(t *testing.T) {
	c := newClaudeStatusMachine(t)
	cfg := filepath.Join(c.configDir(), "config")
	if err := os.Remove(cfg); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(cfg, 0o755); err != nil {
		t.Fatal(err)
	}
	out, errOut, _ := c.run("", c.env, "init", "--dir", filepath.Join(c.root, "stores", "work"), "--host", "nas")
	if strings.Contains(out+errOut, "settings.json") {
		t.Errorf("init names settings.json:\n%s%s", out, errOut)
	}
	t.Logf("init printed:\n%s%s", out, errOut)
}
