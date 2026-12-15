package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const wantNothingWaits = "Nothing waits: nothing to confirm, push, merge, take in, update, check in, tell the user of, resume, redo, repair or set up."

func TestStatusClassifierThroughCommand(t *testing.T) {
	m := newUsageMachine(t)
	dir := m.store("work", nil)
	// Use the folder directly so short commands and installed skills play no
	// part in the store-state cases.
	if err := os.Remove(filepath.Join(m.configDir(), "config")); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		out, errOut, code := m.run("", []string{"TT_STORE_DIR=" + dir, "CLAUDE_CONFIG_DIR=" + filepath.Join(m.root, "no-claude")}, "status")
		first, body, _ := strings.Cut(out, "\n")
		if code != 0 || !strings.HasPrefix(first, "topictree ") || body != want {
			t.Errorf("status exit %d, want header and %q:\n%s%s", code, want, out, errOut)
		}
	}
	check(wantNothingWaits + "\n")
	fetch := filepath.Join(dir, ".git", "topictree", "last-fetch")
	if err := os.Remove(fetch); err != nil {
		t.Fatal(err)
	}
	check(wantNothingWaits + "\nlast fetch: never\n")
	m.git("-C", dir, "remote", "remove", "origin")
	check(wantNothingWaits + "\nremote: none\n")
	putUsageFile(t, filepath.Join(dir, "Guides", "howto.md"), "# Changed\n")
	check("files not checked in: Guides/howto.md (yours: topictree checkin <path>…; another's: tell the user)\nremote: none\n")
}

func TestStatusClassifier(t *testing.T) {
	const header = "topictree 0.13.0 (source abc); store folder: /store"
	const side = "remote: none"
	const informing = "short command tt: tt runs /bin/tt from the PATH, another program, not the link in /links"
	for _, tt := range []struct {
		name  string
		lines []string
		want  string
	}{
		{"always", []string{header}, header + "\n" + wantNothingWaits + "\n"},
		{"waiting", []string{"commits not pushed: unknown"}, "commits not pushed: unknown\n"},
		{"side", []string{side}, side + "\n"},
		{"informing", []string{informing}, informing + "\n"},
		{"together", []string{informing, side, "commits not pushed: 1", header}, header + "\ncommits not pushed: 1\n" + side + "\n" + informing + "\n"},
		{"nothing waits with side and informing", []string{informing, side, header}, header + "\n" + wantNothingWaits + "\n" + side + "\n" + informing + "\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var r statusReport
			for _, line := range tt.lines {
				r.statusLine("%s", line)
			}
			var out strings.Builder
			r.print(&out)
			if got := out.String(); got != tt.want {
				t.Errorf("status report = %q, want %q", got, tt.want)
			}
		})
	}

	assertWaiting := func(line, word string) {
		t.Helper()
		if got, ok := classifyStatus(line); !ok || got.kind != statusWaiting || got.group != word {
			t.Errorf("classifyStatus(%q) = %+v, %t, want waiting for %q", line, got, ok, word)
		}
		words := strings.TrimSuffix(strings.TrimPrefix(nothingWaits, "Nothing waits: nothing to "), ".")
		words = strings.Replace(words, " or ", ", ", 1)
		found := false
		for _, candidate := range strings.Split(words, ", ") {
			if candidate == word {
				found = true
			}
		}
		if word == "" || !found {
			t.Errorf("no group %q in %q for %q", word, nothingWaits, line)
		}
		var r statusReport
		r.statusLine("%s", header)
		r.statusLine("%s", line)
		var out strings.Builder
		r.print(&out)
		if strings.Contains(out.String(), "Nothing waits:") {
			t.Errorf("Nothing waits printed beside %q", line)
		}
	}
	for _, entry := range statusClasses {
		if entry.kind == statusWaiting {
			assertWaiting(entry.prefix, entry.group)
		}
	}
	for _, tt := range []struct{ line, word string }{
		{"behind the remote since today: stopped, the remote's data is in format 9", "update"},
		{"staged changes topictree did not make: title is newer than this topictree; upgrade to see the diff.", "check in"},
		{"store main's topictree.yaml now names it home; topictree init renames it here", "set up"},
		{"short command tt: missing from /links; topictree init makes it again", "set up"},
		{"short command ttp: missing from /links; choose another word", "set up"},
		{"short command tt: made in /links, which is not on the PATH; add /links to PATH or use topictree", "set up"},
		{"short command tt: /links/tt is a link to another program; remove the link", "set up"},
		{"short command ttp: /links/ttp is another version; choose another with topictree init --cmd <word>", "set up"},
		{"skills/topics.md: no template marker: base unknown, no update notices; topictree skill rebase topics adds them.", "set up"},
		{"skills/topics.md: skills/base/topics.md is missing: base unknown, no update notices; topictree skill rebase topics restores the base.", "set up"},
	} {
		assertWaiting(tt.line, tt.word)
	}
	for _, line := range []string{
		informing,
		"short command tt: missing from /links; topictree works without it",
		"short command tt: /links/tt is another version, so init does not renew it; topictree works without it",
		"Claude Code: kept the skill /skills/topictree, which topictree 9.0.0 wrote, newer than this topictree 0.13.0",
		"skills/topics.md: base 9.0.0 is newer than this topictree; upgrade to see the diff.",
		"store policy/topics.md: base 9.0.0 is newer than this topictree; upgrade to see the diff.",
		"short command policy/topics.md: base 9.0.0 is newer than this topictree; upgrade to see the diff.",
	} {
		if got, ok := classifyStatus(line); !ok || got.kind != statusInforming {
			t.Errorf("classifyStatus(%q) = %+v, %t, want informing", line, got, ok)
		}
	}
}

func TestStatusBlessedCases(t *testing.T) {
	root := filepath.Join("..", "tests", "cases")
	dirs, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	scanned := 0
	for _, dir := range dirs {
		if !dir.IsDir() {
			continue
		}
		folder := filepath.Join(root, dir.Name())
		for _, name := range []string{"stdout", "before.out", "after.out"} {
			b, err := os.ReadFile(filepath.Join(folder, name))
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
			verdict := false
			for _, line := range lines {
				if strings.HasPrefix(line, "Nothing waits:") {
					verdict = true
					if line != nothingWaits {
						t.Errorf("%s/%s: unexpected verdict %q", dir.Name(), name, line)
					}
				}
			}
			if verdict {
				scanned++
				for _, line := range lines {
					if class, ok := classifyStatus(line); ok && class.kind == statusWaiting {
						t.Errorf("%s/%s: Nothing waits beside %q (%s)", dir.Name(), name, line, class.group)
					}
				}
			}
		}
	}
	if scanned == 0 {
		t.Fatal("no blessed Nothing waits verdicts found")
	}
}
