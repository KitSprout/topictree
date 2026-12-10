package main

import (
	"topictree/internal/filelock"

	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The pattern samples are shared with the black-box suite.
func TestPatternSamples(t *testing.T) {
	f, err := os.Open("../tests/patterns-samples.txt")
	if err != nil {
		t.Skip("samples file not found (run from the repository):", err)
	}
	defer f.Close()
	n := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		want, text, ok := strings.Cut(sc.Text(), "\t")
		if !ok {
			continue
		}
		n++
		line, kind := secretLine(text)
		got := "pass"
		if line > 0 {
			got = "refuse"
		}
		if got != want {
			t.Errorf("want %s, got %s [%s]: %s", want, got, kind, text)
		}
	}
	if n < 60 {
		t.Fatalf("only %d samples", n)
	}
}

// The rules for a file of TopicTree's own that need no format: where a page
// goes and how it starts, no conflict marker. Any other path is the store's
// own file, which TopicTree neither checks nor refuses.
func TestRulesOnOwnPaths(t *testing.T) {
	s := load(t, head3+folders3+"  'pages/': {kind: page}\n")
	for p, c := range map[string]string{"pages/lan.md": "# LAN\n", "lists/area.md": "- storage: Disks.\n"} {
		if err := ruleBreak(p, c, s); err != nil {
			t.Errorf("%s refused: %v", p, err)
		}
	}
	for p, c := range map[string]string{"pages/lan.md": "no title\n", "pages/a/b.md": "# x\n", "pages/Aux.md": "# x\n",
		"pages/x.md": "# X\n<<<<<<< HEAD\n", "lists/area.md": "- a: b\n=======\n"} {
		if ruleBreak(p, c, s) == nil {
			t.Errorf("%s accepted", p)
		}
	}
	for p, own := range map[string]bool{"records/2026-11/11/x.md": true, "pages/lan.md": true, "lists/area.md": true, "topictree.yaml": true,
		"README.md": false, "docs/format.md": false, "src/x.go": false, "status/lan.md": false, "FORMAT": false, ".obsidian/app.json": false} {
		if got := ownPath(p, s, nil); got != own {
			t.Errorf("ownPath(%s) = %v, want %v", p, got, own)
		}
	}
	// The lists folder is where the settings put it.
	s = load(t, head3+"paths:\n  'records/': {kind: record}\n  'meta/lists/': {kind: list}\n")
	if !ownPath("meta/lists/area.md", s, nil) || ownPath("lists/area.md", s, nil) {
		t.Error("the lists folder does not follow the settings")
	}
}

func TestSetPointer(t *testing.T) {
	c, changed := setPointer("# LAN\n\n## What it is\n", "lan")
	if !changed || strings.Split(c, "\n")[1] != pointerHead+"lan"+pointerTail {
		t.Fatalf("pointer not added: %q", c)
	}
	if _, changed := setPointer(c, "lan"); changed {
		t.Error("pointer added twice")
	}
	c2, _ := setPointer(c, "wan")
	if strings.Count(c2, pointerHead) != 1 || !strings.Contains(c2, "now wan:") {
		t.Errorf("old pointer not replaced: %q", c2)
	}
}

func chdirTemp(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	old, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	return dir
}

// storeOf reads a whole store, as the commands do, from the base files and
// the records given (id -> kind, the header's other lines, the text).
func storeOf(t *testing.T, base map[string]string, records map[string][3]string) *Store {
	t.Helper()
	files := map[string]string{}
	for k, v := range base {
		files[k] = v
	}
	for id, r := range records {
		files[recPath(id)] = recText(id, r[0], r[1], r[2])
	}
	storeIn(t, files)
	return loadStore(diskSource{})
}

// A decision holds until another replaces it; one that amends a replaced
// decision is out of force with it, and names what replaced it.
func TestInForceAndReplacers(t *testing.T) {
	dec := func(extra string) [3]string {
		return [3]string{"decision", "topic: storage\n" + extra, "A decision." + sections}
	}
	sto := storeOf(t, smallStore, map[string][3]string{
		a1: dec(""),
		a2: dec("amends: " + a1 + "\n"),
		a3: dec("replaces: " + a1 + "\n"),
		a4: dec("amends: " + a3 + "\n"),
		a5: dec("replaces: " + a3 + "\namends: " + a1 + "\n"), // both: a problem, and it replaces nothing
		b1: dec("replaces: " + b2 + "\ntest: yes\n"),          // a test record does not replace a real one
		b2: dec(""),
	})
	c := sto.Cat
	for id, want := range map[string]bool{a1: false, a2: false, a3: true, a4: true, a5: true, b1: true, b2: true} {
		if got := c.inForce(c.ByID[id]); got != want {
			t.Errorf("inForce(%s) = %v, want %v", id[len(id)-2:], got, want)
		}
	}
	for id, want := range map[string]string{a1: a3, a2: a3, a3: "", b2: ""} {
		if got := strings.Join(c.replacers(c.ByID[id]), " "); got != want {
			t.Errorf("replacers(%s) = %q, want %q", id[len(id)-2:], got, want)
		}
	}
	if got := recFound(c.Problems); strings.Join(got, " ") != "00a5:8 rec-both 00b1:8 rec-test-target" {
		t.Errorf("problems: %v", got)
	}
}

func TestLock(t *testing.T) {
	p := filepath.Join(t.TempDir(), "lock")
	un, err := filelock.File(p, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := filelock.File(p, 300*time.Millisecond); err != filelock.ErrLocked {
		t.Errorf("a second lock was granted while the first is held: %v", err)
	}
	un()
	un2, err := filelock.File(p, time.Second)
	if err != nil {
		t.Fatalf("lock not free after release: %v", err)
	}
	un2()
}
