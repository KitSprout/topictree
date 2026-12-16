package main

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// skillFront reads the description and when_to_use of an assembled SKILL.md.
func skillFront(t *testing.T, b []byte) (description, whenToUse string) {
	t.Helper()
	parts := strings.SplitN(string(b), "\n---", 2)
	var data struct {
		Description string `yaml:"description"`
		WhenToUse   string `yaml:"when_to_use"`
	}
	if len(parts) < 2 || yaml.Unmarshal([]byte(strings.TrimPrefix(parts[0], "---\n")), &data) != nil {
		t.Fatalf("no front matter in %.200s", b)
	}
	return data.Description, data.WhenToUse
}

func writeSkillTestFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// assembleSkills assembles every planned folder, returning the files and
// the description.md each folder names as replacing the template description.
func assembleSkills(t *testing.T, stores []storeEntry) (map[string]map[string][]byte, map[string]string) {
	t.Helper()
	layout, err := planSkills(stores)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string][]byte{}
	replaced := map[string]string{}
	_ = stdoutOf(t, "", func() {
		for name, p := range layout.folders {
			files, err := p.assemble(len(stores) > 1)
			if err != nil {
				t.Error(err)
				continue
			}
			out[name] = files
			if p.replacedBy != "" {
				replaced[name] = p.replacedBy
			}
		}
	})
	return out, replaced
}

func coreTriggers() string {
	return strings.TrimSpace(skillFirstLine(assistantText("core", "description.md")))
}

func templateTriggers() string {
	return strings.TrimSpace(string(assistantText("templates", "description.md")))
}

// The description per skill mode: the store's own text first, the core's
// triggers, and the template triggers only for a store without its own text.
func TestDescriptionPerMode(t *testing.T) {
	store := testSkillStore(t)
	files, said := assembleSkills(t, []storeEntry{{dir: store}})
	d, _ := skillFront(t, files[sharedSkill]["SKILL.md"])
	if d != coreTriggers()+" "+templateTriggers() {
		t.Errorf("one store without description.md: %q", d)
	}
	if len(said) != 0 {
		t.Errorf("a store without description.md named a replaced template: %q", said)
	}

	writeSkillTestFile(t, filepath.Join(store, "skills", "description.md"), "Use when the user asks\nabout the  garden.\n")
	files, said = assembleSkills(t, []storeEntry{{dir: store}})
	d, _ = skillFront(t, files[sharedSkill]["SKILL.md"])
	if d != "Use when the user asks about the garden. "+coreTriggers() {
		t.Errorf("one store with description.md: %q", d)
	}
	if want := filepath.Join(store, "skills", "description.md"); said[sharedSkill] != want {
		t.Errorf("the replaced template is named by %q, want %q", said[sharedSkill], want)
	}

	other := testSkillStore(t)
	files, said = assembleSkills(t, []storeEntry{{name: "garden", dir: store}, {name: "home", dir: other}})
	if d, _ := skillFront(t, files[sharedSkill]["SKILL.md"]); d != coreTriggers() {
		t.Errorf("shared core of several stores: %q", d)
	}
	if d, _ := skillFront(t, files[sharedSkill+"-garden"]["SKILL.md"]); d != "TopicTree store garden. Use before reading or writing it. Use when the user asks about the garden." {
		t.Errorf("store with description.md among several: %q", d)
	}
	if d, _ := skillFront(t, files[sharedSkill+"-home"]["SKILL.md"]); d != "TopicTree store home. Use before reading or writing it. "+templateTriggers() {
		t.Errorf("store without description.md among several: %q", d)
	}
	if len(said) != 1 || said[sharedSkill+"-garden"] != "garden's skills/description.md" {
		t.Errorf("replaced templates among several stores: %q", said)
	}

	// A complete extension skill and a store's own skill are not assembled;
	// their when_to_use stays.
	ext := "---\nname: garden-water\ndescription: Waters the garden.\nwhen_to_use: When the soil is dry.\n---\n\nBody.\n"
	writeSkillTestFile(t, filepath.Join(store, "skills", "water", "SKILL.md"), ext)
	files, _ = assembleSkills(t, []storeEntry{{dir: store}})
	if got := string(files["water"]["SKILL.md"]); got != ext {
		t.Errorf("extension skill changed: %q", got)
	}
	own := testSkillStore(t)
	writeSkillTestFile(t, filepath.Join(own, settingsFile), "format: 3\nowners: [owner@example.invalid]\nskill: own\n")
	writeSkillTestFile(t, filepath.Join(own, "skills", "SKILL.md"), ext)
	files, _ = assembleSkills(t, []storeEntry{{dir: own}})
	if got := string(files[sharedSkill]["SKILL.md"]); got != ext {
		t.Errorf("own skill changed: %q", got)
	}
	if _, w := skillFront(t, files[sharedSkill]["SKILL.md"]); w != "When the soil is dry." {
		t.Errorf("when_to_use lost: %q", w)
	}
}

// TopicTree's own description text holds no angle brackets.
func TestDescriptionHasNoAngleBrackets(t *testing.T) {
	store := testSkillStore(t)
	for _, stores := range [][]storeEntry{{{dir: store}}, {{name: "a", dir: store}, {name: "b", dir: testSkillStore(t)}}} {
		files, _ := assembleSkills(t, stores)
		for name, f := range files {
			if d, _ := skillFront(t, f["SKILL.md"]); strings.ContainsAny(d, "<>") {
				t.Errorf("%s's description holds an angle bracket: %q", name, d)
			}
		}
	}
	for _, r := range assistantRules() {
		if strings.ContainsAny(r, "<>") {
			t.Errorf("a rule holds an angle bracket: %q", r)
		}
	}
}

// The warning counts < and > as the escapes Claude Code shows, and prints
// the text beyond the limit whole and escaped.
func TestDescriptionWarningCountsEscapes(t *testing.T) {
	if n := shownLength("a<b>é"); n != 11 {
		t.Errorf("shownLength = %d, want 11", n)
	}
	if got := cutText("abcdé字f", 5); got != "字f" {
		t.Errorf("cutText split a character: %q", got)
	}
	if got := cutText("ab<cd", 4); got != "&lt;cd" {
		t.Errorf("cutText split an escape: %q", got)
	}
	if got := cutText("abc", 5); got != "" {
		t.Errorf("cutText of a short text: %q", got)
	}

	// The first < ends at 1,024 and is shown whole.
	text := strings.Repeat("a", 1020) + "<<<"
	said := stdoutOf(t, "", func() {
		warnSkillDescription("topictree", []byte("---\nname: topictree\ndescription: \""+text+"\"\n---\n"))
	})
	want := "Claude Code: topictree's description is 1032 characters, above 1024; text beyond the limit: &lt;&lt;\n"
	if said != want {
		t.Errorf("warning = %q, want %q", said, want)
	}
	said = stdoutOf(t, "", func() {
		warnSkillDescription("topictree", []byte("---\nname: topictree\ndescription: \""+strings.Repeat("字", 1023)+"<\"\n---\n"))
	})
	if !strings.HasSuffix(said, "text beyond the limit: &lt;\n") || !strings.Contains(said, "is 1027 characters") {
		t.Errorf("multibyte warning = %q", said)
	}
	said = stdoutOf(t, "", func() {
		warnSkillDescription("x", []byte("---\nname: x\ndescription: \""+strings.Repeat("b", 1000)+"\"\nwhen_to_use: \""+strings.Repeat("c", 20)+"字字字字字字\"\n---\n"))
	})
	if !strings.HasSuffix(said, "is 1026 characters, above 1024; text beyond the limit: 字字\n") {
		t.Errorf("when_to_use warning = %q", said)
	}
	said = stdoutOf(t, "", func() {
		warnSkillDescription("x", []byte("---\nname: x\ndescription: \""+strings.Repeat("b", 1024)+"\"\n---\n"))
	})
	if said != "" {
		t.Errorf("a description at the limit warned: %q", said)
	}
}

// The shared rules are listed in the skill's body and by settings, not in
// its description.
func TestRulesInBodyOnly(t *testing.T) {
	rs := assistantRules()
	if len(rs) != 3 {
		t.Fatalf("%d shared rules, want 3", len(rs))
	}
	for _, stores := range [][]storeEntry{{{dir: testSkillStore(t)}}, {{name: "a", dir: testSkillStore(t)}, {name: "b", dir: testSkillStore(t)}}} {
		files, _ := assembleSkills(t, stores)
		s := string(files[sharedSkill]["SKILL.md"])
		d, _ := skillFront(t, files[sharedSkill]["SKILL.md"])
		if strings.Contains(s, "{{rules}}") {
			t.Errorf("{{rules}} left in the skill")
		}
		for i, r := range rs {
			if strings.Contains(d, r) || strings.Contains(d, "Rules in every") {
				t.Errorf("the description holds a rule: %q", d)
			}
			if !strings.Contains(s, "\n"+string(rune('1'+i))+". "+r+"\n") {
				t.Errorf("the body lacks rule %d: %s", i+1, r)
			}
		}
		for name, f := range files {
			if name != sharedSkill && strings.Contains(string(f["SKILL.md"]), rs[0]) {
				t.Errorf("%s repeats the rules", name)
			}
		}
	}
	var b strings.Builder
	printKinds(&b, storeOf(t, smallStore, nil))
	for _, r := range rs {
		if !strings.Contains(b.String(), "\n  "+r+"\n") {
			t.Errorf("settings lacks the rule %s", r)
		}
	}
}

// Rule 2's example line is recognised as a disclosure.
func TestDisclosureStillRecognised(t *testing.T) {
	rule := assistantRules()[1]
	_, line, ok := strings.Cut(rule, "one line, ")
	line, _, ok2 := strings.Cut(line, ", with Name replaced")
	if !ok || !ok2 {
		t.Fatalf("rule 2 has no example line: %q", rule)
	}
	line = strings.ReplaceAll(line, "(Name)", "(Claude Code)")
	for _, l := range strings.Split(line, " or 🤖") {
		if !strings.HasPrefix(l, "🤖") {
			l = "🤖" + l
		}
		if !hasDisclosure("Change.\n\n" + strings.TrimSpace(l)) {
			t.Errorf("not recognised: %q", l)
		}
	}
}

// The replaced template description is named in the report of a skill setup
// writes or would write, and not when the skill is unchanged.
func TestReplacedTemplateNamedWhenWritten(t *testing.T) {
	t.Setenv("TT_TEST_NOW", "2026-11-27T01:30:00Z")
	for _, v := range agentVars {
		t.Setenv(v, "")
	}
	d := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", d)
	store := testSkillStore(t)
	writeSkillTestFile(t, filepath.Join(store, "skills", "description.md"), "Use when the user asks about the garden.\n")
	file := filepath.Join(store, "skills", "description.md")
	setup := func(mode string) string {
		return stdoutOf(t, "", func() { claudeSetup(d, skillStores(store), machineRules(store), mode) })
	}
	if out := setup("--check"); !strings.Contains(out, "\n  the template description would be replaced by "+file+"; it says: "+templateTriggers()+"\n") {
		t.Errorf("check did not name the replaced template: %q", out)
	}
	if out := setup(""); !strings.Contains(out, "\n  the template description was replaced by "+file+"; it said: "+templateTriggers()+"\n") {
		t.Errorf("setup did not name the replaced template: %q", out)
	}
	for _, mode := range []string{"", "--check", "--skills"} {
		if out := setup(mode); strings.Contains(out, "template description") || !strings.Contains(out, "is unchanged") {
			t.Errorf("setup %s of an unchanged skill: %q", mode, out)
		}
	}
}

// A skill with store parts names, once, the folder they come from and the
// inputs setup installs from it; the shared core among several stores names
// no store, and a complete skill of the store's own is not assembled.
func TestSkillSourceSentence(t *testing.T) {
	store := testSkillStore(t)
	skills := filepath.Join(store, "skills")
	writeSkillTestFile(t, filepath.Join(skills, "description.md"), "Use when the user asks about the garden.\n")
	writeSkillTestFile(t, filepath.Join(skills, "boiler.md"), "when: The user asks about the boiler.\n\n# Boiler\n")
	writeSkillTestFile(t, filepath.Join(skills, "scripts", "run.sh"), "echo hi\n")
	writeSkillTestFile(t, filepath.Join(skills, "base", "topics.md"), "base\n")
	files, _ := assembleSkills(t, []storeEntry{{dir: store}})
	body := string(files[sharedSkill]["SKILL.md"])
	want := "This skill's store parts come from `" + skills + "` (`boiler.md`, `description.md`); edit them there, check them in, then run `topictree setup claude`."
	if strings.Count(body, "store parts") != 1 || !strings.Contains(body, want) {
		t.Errorf("one store: the body does not say once:\n%s\n%s", want, body)
	}

	other := testSkillStore(t)
	files, _ = assembleSkills(t, []storeEntry{{dir: store, name: "garden"}, {dir: other, name: "house"}})
	if strings.Contains(string(files[sharedSkill]["SKILL.md"]), "store parts") {
		t.Errorf("the shared core body names a store's parts")
	}
	if !strings.Contains(string(files[sharedSkill+"-garden"]["SKILL.md"]), want) {
		t.Errorf("the garden store's body lacks its source:\n%s", files[sharedSkill+"-garden"]["SKILL.md"])
	}
	none := "This skill's store parts would come from `" + filepath.Join(other, "skills") + "`, which holds none yet; add them there, check them in, then run `topictree setup claude`."
	if !strings.Contains(string(files[sharedSkill+"-house"]["SKILL.md"]), none) {
		t.Errorf("the house store's body lacks its source:\n%s", files[sharedSkill+"-house"]["SKILL.md"])
	}
}

// Which paths of a store setup claude installs from its skills folder, given
// which folders' SKILL.md the store holds.
func TestSkillInstallsPath(t *testing.T) {
	has := func(m string) bool { return m == "skills/extra/SKILL.md" || m == "skills/.x/SKILL.md" }
	set := &Settings{Skills: "skills", Rules: "skills/AGENTS.md"}
	for p, want := range map[string]bool{
		"skills/boiler.md":          true,
		"skills/description.md":     true,
		"skills/extra/SKILL.md":     true,
		"skills/extra/notes.md":     true,
		"skills/extra/.config":      true,
		"skills/extra/.d/x.md":      true,
		"skills/gone/SKILL.md":      true,
		"skills/gone/notes.md":      false,
		"skills/AGENTS.md":          false,
		"skills/.hidden":            false,
		"skills/.x/SKILL.md":        false,
		"skills/base/topics.md":     false,
		"skills/base/SKILL.md":      false,
		"skills/scripts/run.sh":     false,
		"skills/scripts/a/SKILL.md": false,
		"skillsx/boiler.md":         false,
		"pages/skills/boiler.md":    false,
		"topictree.yaml":            false,
	} {
		if got := skillInstalls(set, p, has); got != want {
			t.Errorf("%s: %v, want %v", p, got, want)
		}
	}
	own := &Settings{Skills: "skills", OwnSkill: true}
	for p, want := range map[string]bool{"skills/SKILL.md": true, "skills/scripts/run.sh": true, "skills/.hidden": true, "skills/scripts/.env": true, "skills/base/topics.md": false} {
		if got := skillInstalls(own, p, has); got != want {
			t.Errorf("skill: own, %s: %v, want %v", p, got, want)
		}
	}
}

// The folder the source sentence names is part of what the installed skill
// was made from: changing skills: alone, with no store parts, makes the
// installed skill stale.
func TestSkillManifestNamesTheSourceFolder(t *testing.T) {
	store := testSkillStore(t)
	manifest := func() map[string]string {
		layout, err := planSkills([]storeEntry{{dir: store}})
		if err != nil {
			t.Fatal(err)
		}
		return layout.folders[sharedSkill].manifest.Sources
	}
	before := manifest()
	writeSkillTestFile(t, filepath.Join(store, settingsFile), "format: 3\nowners: [owner@example.invalid]\nskills: assistant\n")
	if after := manifest(); maps.Equal(before, after) {
		t.Errorf("the manifest is the same after skills: changed: %v", after)
	}
}

func TestSkillSettingsChanged(t *testing.T) {
	base := func() *Settings { return &Settings{Skills: "skills", Rules: "rules.md"} }
	moved := base()
	moved.Skills = "assistant"
	own := base()
	own.OwnSkill = true
	rules := base()
	rules.Rules = "other.md"
	for _, c := range []struct {
		name          string
		before, after *Settings
		want          bool
	}{
		{"same", base(), base(), false},
		{"skills changed", base(), moved, true},
		{"skill own toggled", base(), own, true},
		{"rules changed", base(), rules, true},
		{"nil before", nil, base(), false},
		{"nil after", base(), nil, false},
	} {
		if got := skillSettingsChanged(c.before, c.after); got != c.want {
			t.Errorf("%s: skillSettingsChanged = %v, want %v", c.name, got, c.want)
		}
	}
}

// skillFileBudget: every core and template file of the skill loads on its own
// and stays under this many bytes.
const skillFileBudget = 12300

// checkSkillFileBudget returns an error naming the file (name, its path
// under assistant/) and its size when the file at path is not under the
// budget.
func checkSkillFileBudget(path, name string, budget int64) error {
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	if fi.Size() >= budget {
		return fmt.Errorf("skill file %s is %d bytes, not under the budget of %d bytes", name, fi.Size(), budget)
	}
	return nil
}

func TestSkillFileBudgets(t *testing.T) {
	t.Run("made-up file over the budget", func(t *testing.T) {
		dir := t.TempDir()
		over := filepath.Join(dir, "over.md")
		writeSkillTestFile(t, over, strings.Repeat("x", skillFileBudget))
		err := checkSkillFileBudget(over, "core/over.md", skillFileBudget)
		if err == nil {
			t.Fatalf("a %d-byte file core/over.md passed the budget of %d bytes", skillFileBudget, skillFileBudget)
		}
		if !strings.Contains(err.Error(), "core/over.md") || !strings.Contains(err.Error(), fmt.Sprintf("%d bytes", skillFileBudget)) {
			t.Errorf("the failure does not name the file and its size: %v", err)
		}
		t.Logf("the failure a file over the budget gets: %v", err)
		under := filepath.Join(dir, "under.md")
		writeSkillTestFile(t, under, strings.Repeat("x", skillFileBudget-1))
		if err := checkSkillFileBudget(under, "core/under.md", skillFileBudget); err != nil {
			t.Errorf("a file one byte under the budget fails: %v", err)
		}
	})
	var files []string
	for _, g := range []string{"core/*.md", "templates/*.md"} {
		m, err := filepath.Glob(filepath.Join("assistant", g))
		if err != nil {
			t.Fatal(err)
		}
		if len(m) == 0 {
			t.Errorf("no skill file matches assistant/%s", g)
		}
		files = append(files, m...)
	}
	for _, f := range files {
		name, err := filepath.Rel("assistant", f)
		if err != nil {
			t.Fatal(err)
		}
		name = filepath.ToSlash(name)
		t.Run(name, func(t *testing.T) {
			if err := checkSkillFileBudget(f, name, skillFileBudget); err != nil {
				t.Error(err)
			}
		})
	}
}
