package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"topictree/internal/userconf"
)

func TestCutTitleAndSummary(t *testing.T) {
	s72 := strings.Repeat("a", 72)
	if cutTitle(s72) != s72 {
		t.Error("a 72-character title was cut")
	}
	got := cutTitle(s72 + "b")
	if r := []rune(got); len(r) != 72 || !strings.HasSuffix(got, "…") {
		t.Errorf("a 73-character title: %q (%d runes)", got, len(r))
	}
	zh := strings.Repeat("字", 80)
	if r := []rune(cutTitle(zh)); len(r) != 72 {
		t.Errorf("titles are cut by characters, not bytes: %d runes", len(r))
	}
	for in, want := range map[string]string{
		"Done.":                  "Done",
		"Wait...":                "Wait...",
		"\n\nFirst line.\nNext.": "First line",
		"No period":              "No period",
	} {
		if g := summary(in); g != want {
			t.Errorf("summary(%q) = %q, want %q", in, g, want)
		}
	}
}

func TestSessionID(t *testing.T) {
	for in, want := range map[string]string{
		"6162771A-42d6-48f1-9673-dc5b15158e19": "6162771a",
		"short":                                "",
		"ab$d1234xyz":                          "",
		"":                                     "",
	} {
		t.Setenv("CLAUDE_CODE_SESSION_ID", in)
		if g := sessionID(); g != want {
			t.Errorf("sessionID(%q) = %q, want %q", in, g, want)
		}
	}
}

func TestVersionLess(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"0.3.0", "0.4.0", true}, {"0.4.0", "0.3.0", false}, {"0.4.0", "0.4.0", false}, {"0.9.0", "0.10.0", true}, {"dev", "0.4.0", false}, {"0.4.0", "x", false}} {
		if g := versionLess(c.a, c.b); g != c.want {
			t.Errorf("versionLess(%s, %s) = %v", c.a, c.b, g)
		}
	}
}

// Permission entries include the store paths and the shared rules.
func TestRulesFor(t *testing.T) {
	isolateConfig(t)
	r := rulesFor("/boot/topictree")
	got := strings.Join(r.Allow, " ") + " | " + strings.Join(r.Ask, " ") + " | " + strings.Join(r.Deny, " ")
	want := "Bash(topictree *) Read(//boot/topictree/**) Edit(//boot/topictree/**) Read(//boot/topictree.worktrees/**) Edit(//boot/topictree.worktrees/**)" +
		" | Bash(topictree confirm *) Bash(topictree init *) Bash(topictree setup *) Bash(topictree identity *) Bash(topictree deinit *) Bash(topictree upgrade --finish) Bash(topictree upgrade --finish *) Edit(" + rulePath(localCommandsFile()) + ") Edit(" + rulePath(userconf.Path()) + ") Edit(" + rulePath(filepath.Join(filepath.Dir(userconf.Path()), chatFile)) + ")" +
		" | Read(//boot/topictree.key/**) Edit(//boot/topictree.key/**) Edit(//boot/topictree/.git/**) Edit(//boot/topictree.worktrees/*/.git) Edit(" + rulePath(filepath.Dir(userconf.Path())) + "/proposals/**)" +
		" Read(" + rulePath(filepath.Join(filepath.Dir(userconf.Path()), "upgrade-token")) + ") Edit(" + rulePath(filepath.Join(filepath.Dir(userconf.Path()), "upgrade-token")) + ")" +
		" Edit(" + rulePath(selfPath()) + ") Edit(" + rulePath(cmdFile(primaryCmd)) + ")"
	if got != want {
		t.Errorf("rules:\n%s\nwant:\n%s", got, want)
	}
	for in, want := range map[string]string{
		`C:\Users\alice\tt`: "//c/Users/alice/tt",
		"C:/Users/alice/tt": "//c/Users/alice/tt",
		"/boot/topictree":   "//boot/topictree",
	} {
		if g := rulePath(in); g != want {
			t.Errorf("rulePath(%q) = %q, want %q", in, g, want)
		}
	}
}

// The merge adds only what is missing, keeps every other member and the
// members' order, backs the file up, and refuses a file that is not an object.
func TestMergeSettings(t *testing.T) {
	isolateConfig(t)
	t.Setenv("TT_TEST_NOW", "2026-11-24T15:00:00Z")
	dir := t.TempDir()
	f := dir + "/settings.json"
	r := rulesFor("/data/a \"quoted\" & folder")
	orig := "{\n  \"model\": \"opus\",\n  \"permissions\": {\n    \"allow\": [\"Bash(git status)\", \"Bash(topictree *)\", 7],\n    \"defaultMode\": \"auto\"\n  },\n  \"env\": {\"A\": \"<b>\"}\n}\n"
	if err := os.WriteFile(f, []byte(orig), 0o600); err != nil {
		t.Fatal(err)
	}
	added, backup, err := mergeSettings(f, r)
	if err != nil {
		t.Fatal(err)
	}
	if len(added) != 23 { // Bash(topictree *) was there already
		t.Errorf("added %d entries, want 23: %v", len(added), added)
	}
	if b, _ := os.ReadFile(backup); string(b) != orig || !strings.HasSuffix(backup, ".topictree-backup-20261124-150000") {
		t.Errorf("backup %s holds %q", backup, b)
	}
	b, _ := os.ReadFile(f)
	var v struct {
		Model       string
		Permissions struct {
			Allow       []any
			Ask, Deny   []string
			DefaultMode string
		}
		Env map[string]string
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, b)
	}
	if v.Model != "opus" || v.Permissions.DefaultMode != "auto" || v.Env["A"] != "<b>" || len(v.Permissions.Allow) != 7 || v.Permissions.Allow[2] != float64(7) {
		t.Errorf("other members changed: %s", b)
	}
	if strings.Index(string(b), `"model"`) > strings.Index(string(b), `"permissions"`) || strings.Index(string(b), `"permissions"`) > strings.Index(string(b), `"env"`) {
		t.Errorf("the members' order changed: %s", b)
	}
	if fi, _ := os.Stat(f); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want 0600", fi.Mode().Perm())
	}
	if added, backup, err := mergeSettings(f, r); err != nil || len(added) != 0 || backup != "" {
		t.Errorf("a second merge: %v %q %v", added, backup, err)
	}
	nf := dir + "/new/settings.json"
	if added, backup, err := mergeSettings(nf, r); err != nil || len(added) != 24 || backup != "" {
		t.Errorf("a new file: %v %q %v", added, backup, err)
	}
	for _, bad := range []string{"[1]", "{\"permissions\": []}", "{\"permissions\": {\"allow\": \"x\"}}", "{} x"} {
		_ = os.WriteFile(f, []byte(bad), 0o644)
		if _, _, err := mergeSettings(f, r); err == nil {
			t.Errorf("%q merged", bad)
		}
		if b, _ := os.ReadFile(f); string(b) != bad {
			t.Errorf("%q changed to %q", bad, b)
		}
	}
}

// The skill lists the shared rules in its body, and a folder topictree did
// not write is left alone.
func TestSkillFiles(t *testing.T) {
	rs := assistantRules()
	if len(rs) != 3 {
		t.Fatalf("%d shared rules, want 3", len(rs))
	}
	store := testSkillStore(t)
	layout, err := planSkills(skillStores(store))
	if err != nil {
		t.Fatal(err)
	}
	files, err := layout.folders[sharedSkill].assemble(false)
	if err != nil {
		t.Fatal(err)
	}
	s := string(files["SKILL.md"])
	if strings.Contains(s, "{{rules}}") || !strings.Contains(s, "\n1. "+rs[0]+"\n") {
		t.Errorf("the body lacks the rules: %.400s", s)
	}
	for _, r := range rs {
		if strings.Contains(r, `"`) {
			t.Errorf("a rule holds a double quote mark: %s", r)
		}
	}
	root := t.TempDir()
	if _, err := putSkill(root, layout.folders[sharedSkill], files, skillSourceRecord{}, false); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, sharedSkill, "VERSION")); string(b) != "topictree "+version+"\n" {
		t.Errorf("VERSION holds %q", b)
	}
	if err := os.Mkdir(filepath.Join(root, "unowned"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := putSkill(root, newSkillPlan("unowned", ""), files, skillSourceRecord{}, false); err == nil {
		t.Errorf("a folder without VERSION was written over")
	}
}

// messageOf composes the message of the commit that would write a record of
// the store.
func messageOf(sto *Store, id string) string {
	r := sto.Cat.ByID[id]
	return composeMessage(opFor(r, sto.Cat), r, sto.Cat, "", "", true)
}

// What the cases under tests/cases do not show of a commit's
// message: a title that would fail the pattern check goes without its text; a
// long title is cut; a record written outside a session has no Session: line.
func TestCommitMessages(t *testing.T) {
	long := strings.Repeat("A long note. ", 10)
	sto := storeOf(t, smallStore, map[string][3]string{
		a1: {"topic", "slug: pin\nunder: storage\n", "The lock's PIN pad."},
		a2: {"note", "topic: pin\n", "1234 was the old code."},
		a3: {"note", "topic: storage\nsession: 0f1e2d3c\n", long},
		a4: {"fix", "ref: " + a2 + "\n", "It was 4321."},
		a5: {"topic", "slug: pin\nnames: [PIN]\n", ""},
	})
	if len(sto.Problems) != 0 {
		t.Fatalf("the test's store has problems: %v", sto.Problems)
	}
	title := func(id string) string {
		head, _, _ := strings.Cut(messageOf(sto, id), "\n")
		return head
	}
	// "note pin: 1234 ..." reads as a PIN; the text stays in the body.
	if got := title(a2); got != "note pin" {
		t.Errorf("a title that fails the pattern check: %q", got)
	}
	if msg := messageOf(sto, a2); !strings.Contains(msg, "\n1234 was the old code.\n") || strings.Contains(msg, "Session:") {
		t.Errorf("the note's message:\n%s", msg)
	}
	if got := title(a3); len([]rune(got)) != 72 || !strings.HasSuffix(got, "…") || !strings.HasPrefix(got, "note storage: A long note.") {
		t.Errorf("a long title: %q", got)
	}
	if msg := messageOf(sto, a3); !strings.Contains(msg, "\nSession: 0f1e2d3c\n"+trailer+"\n") {
		t.Errorf("the session line:\n%s", msg)
	}
	// The fix's own title would read as a PIN too; its target line does not.
	if msg := messageOf(sto, a4); !strings.HasPrefix(msg, "fix pin\n\nIt was 4321.\n\nCorrects: "+a2+" 1234 was the old code\nRecord: ") {
		t.Errorf("the fix's message:\n%s", msg)
	}
	for id, want := range map[string]string{a1: "topic add pin: The lock's PIN pad", a5: "topic update pin"} {
		if got := title(id); got != want {
			t.Errorf("title of %s: %q, want %q", id[len(id)-2:], got, want)
		}
	}
	// A hand commit carries the same message without topictree's trailer.
	r := sto.Cat.ByID[a2]
	if msg := composeMessage("note", r, sto.Cat, "", "", false); strings.Contains(msg, trailer) || !strings.Contains(msg, "Op: note\nTopic: pin\n") {
		t.Errorf("a hand commit's message:\n%s", msg)
	}
}

// mergeSettings adds the entries a settings file lacks to its permissions
// lists, keeping every other member and the members' order. It returns the
// entries added ("allow: …") and the backup it made of the file as it was.
func mergeSettings(path string, r permissionRules) (added []string, backup string, err error) {
	unlock, err := lockSettings(path)
	if err != nil {
		return nil, "", err
	}
	defer unlock()
	return mergeSettingsLocked(path, r)
}

// hasRules says whether a settings file holds every entry of r.
func hasRules(path string, r permissionRules) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	_, added, err := editPermissionEntries(b, r, false)
	return err == nil && len(added) == 0
}
