package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

const (
	sharedSkill          = "topictree"
	skillSources         = ".sources"
	skillSourceSeparator = " <- "
	splitSkillsAt        = "0.11.0"
	descriptionMax       = 1024
)

var templates = []string{"decisions", "notes-tasks", "topics", "topic-pages"}

func assistantText(area, name string) []byte {
	b, err := assistantFS.ReadFile("assistant/" + area + "/" + name)
	if err != nil {
		panic(err)
	}
	return b
}

func skillVersion() []byte { return []byte("topictree " + version + "\n") }

func skillHash(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

// skillPath checks every component under root before a skill reads or writes it.
func skillPath(root, rel string, dir bool) (string, error) {
	p := root
	parts := strings.Split(rel, "/")
	for i, part := range parts {
		p = filepath.Join(p, part)
		fi, err := os.Lstat(p)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		if i < len(parts)-1 || dir {
			if !fi.IsDir() {
				return "", fmt.Errorf("%s is not a plain folder", p)
			}
		} else if !fi.Mode().IsRegular() {
			return "", fmt.Errorf("%s is not a plain file", p)
		}
	}
	return p, nil
}

func readSkillFile(root, rel string) ([]byte, error) {
	p, err := skillPath(root, rel, false)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(p)
}

func skillStoreSettings(dir string) (*Settings, error) {
	b, err := readSkillFile(dir, settingsFile)
	if os.IsNotExist(err) {
		return defaultSettings(), nil
	}
	if err != nil {
		return nil, err
	}
	return settingsAt(overlay(noSource{}, settingsFile, b)), nil
}

// skillStores returns the configured stores. A store opened through the
// environment switch can also be set up on a machine with no saved store.
func skillStores(copy string) []storeEntry {
	stores, _ := registry()
	if len(stores) == 0 && copy != "" {
		stores = []storeEntry{{dir: copy}}
	}
	return stores
}

// Each folder records its store and its inputs and installed files by path
// and hash. While the shared folder is protected, individually installed
// skills keep their entries until the shared manifest can be written.
type skillSourceRecord struct {
	Store   string            `json:"store,omitempty"`
	Sources map[string]string `json:"sources"`
	Files   map[string]string `json:"files"`
}

type skillInput struct {
	path       string
	text       []byte
	executable bool
}

type skillPlan struct {
	name, store  string
	core, policy bool
	files        map[string]skillInput
	description  []skillInput
	manifest     skillSourceRecord
	replacedBy   string // the store's description.md that replaced the template description, as setup names it
	source       string // the store's skills folder its store parts come from; "" for none
}

type skillLayout struct {
	folders map[string]*skillPlan
	stores  []skillStore
}

type skillStore struct {
	storeEntry
	*Settings
}

func newSkillPlan(name, store string) *skillPlan {
	return &skillPlan{name: name, store: store, files: make(map[string]skillInput)}
}

func embeddedSkillInput(area, n string) skillInput {
	return skillInput{path: "assistant/" + area + "/" + n, text: assistantText(area, n)}
}

func (p *skillPlan) addCore() {
	p.core = true
	for _, n := range []string{"SKILL.md", "folder.md", "stops.md"} {
		p.files[n] = embeddedSkillInput("core", n)
	}
	p.description = append(p.description, embeddedSkillInput("core", "description.md"))
	// The rules list in the body has its own source.
	p.description = append(p.description, embeddedSkillInput("core", "rules.md"))
}

func planSkills(stores []storeEntry) (skillLayout, error) {
	layout := skillLayout{folders: make(map[string]*skillPlan)}
	shared := newSkillPlan(sharedSkill, "")
	layout.folders[sharedSkill] = shared
	if len(stores) > 1 {
		for _, s := range stores {
			if s.name == "" {
				return layout, fmt.Errorf("the store at %s needs a name before its skill can be installed beside other stores", s.dir)
			}
		}
	}
	for _, store := range stores {
		s, err := skillStoreSettings(store.dir)
		if err != nil {
			return layout, fmt.Errorf("could not read the skill settings of the store at %s: %w", store.dir, err)
		}
		layout.stores = append(layout.stores, skillStore{store, s})
		p := shared
		if len(stores) > 1 {
			p = newSkillPlan(sharedSkill+"-"+store.name, store.dir)
			layout.folders[p.name] = p
			if !s.OwnSkill && !shared.core {
				shared.addCore()
			}
		} else {
			p.store = store.dir
			if !s.OwnSkill {
				p.addCore()
			}
		}
	}
	for _, store := range layout.stores {
		p := shared
		if len(stores) > 1 {
			p = layout.folders[sharedSkill+"-"+store.name]
		}
		if err := store.addToLayout(layout.folders, p, len(stores) > 1); err != nil {
			return layout, err
		}
	}
	for _, p := range layout.folders {
		hashes := map[string]string{"VERSION": skillHash(skillVersion())}
		if p.source != "" {
			// the folder the body's source sentence names
			hashes["SOURCE"] = skillHash([]byte(p.source))
		}
		for n, f := range p.files {
			hashes[n+skillSourceSeparator+f.path] = skillHash(f.text)
		}
		for _, f := range p.description {
			hashes[f.path] = skillHash(f.text)
		}
		p.manifest = skillSourceRecord{Store: p.store, Sources: hashes}
	}
	return layout, nil
}

func (s skillStore) addToLayout(folders map[string]*skillPlan, p *skillPlan, multi bool) error {
	root, err := skillPath(s.dir, s.Skills, true)
	if err != nil {
		return err
	}
	if s.OwnSkill {
		return s.readWhole(p, root)
	}
	p.policy = true
	p.source = root
	for _, t := range templates {
		p.files[t+".md"] = embeddedSkillInput("templates", t+".md")
	}
	// A store's own description.md replaces the template description.
	own := false
	defer func() {
		switch {
		case !own:
			p.description = append(p.description, embeddedSkillInput("templates", "description.md"))
		case multi:
			p.replacedBy = s.name + "'s " + s.Skills + "/description.md"
		default:
			p.replacedBy = filepath.Join(s.dir, filepath.FromSlash(s.Skills), "description.md")
		}
	}()
	entries, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		n := e.Name()
		rel := s.Skills + "/" + n
		if rel == s.Rules || strings.HasPrefix(n, ".") {
			continue
		}
		if e.IsDir() {
			dir := filepath.Join(root, n)
			if _, err := os.Lstat(filepath.Join(dir, "SKILL.md")); os.IsNotExist(err) {
				continue
			} else if err != nil {
				return err
			}
			word := strings.ToLower(n)
			if word == "base" || word == sharedSkill || strings.HasPrefix(word, sharedSkill+"-") {
				return fmt.Errorf("%s is a reserved skill folder name", rel)
			}
			if multi {
				n = s.name + "-" + n
			}
			if !skillFolderName(n) {
				return fmt.Errorf("%s cannot be installed as a skill folder", rel)
			}
			for other := range folders {
				if strings.EqualFold(other, n) {
					return fmt.Errorf("%s would install a second skill named %s", rel, n)
				}
			}
			extra := newSkillPlan(n, s.dir)
			if err := s.readWhole(extra, dir); err != nil {
				return err
			}
			folders[n] = extra
			continue
		}
		switch strings.ToLower(n) {
		case "version", "description.md":
			if n != "description.md" {
				return fmt.Errorf("%s is a reserved installed skill file name", rel)
			}
		case "skill.md", "folder.md", "stops.md":
			return fmt.Errorf("%s is a reserved file name; use skill: own for a complete skill", rel)
		}
		if !insidePath(n) {
			return fmt.Errorf("%s cannot be installed as a policy file", rel)
		}
		for other := range p.files {
			if n != other && strings.EqualFold(n, other) {
				return fmt.Errorf("%s would install a second file named %s", rel, n)
			}
		}
		b, err := readSkillFile(root, n)
		if err != nil {
			return err
		}
		f := skillInput{path: filepath.Join(root, n), text: b}
		if n == "description.md" {
			p.description = append(p.description, f)
			own = true
		} else {
			p.files[n] = f
		}
	}
	return nil
}

// A complete skill carries its own description and instructions.
func (s skillStore) readWhole(p *skillPlan, root string) error {
	if _, err := readSkillFile(root, "SKILL.md"); err != nil {
		return err
	}
	return filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
		if err != nil || path == root {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if strings.EqualFold(rel, "VERSION") || strings.EqualFold(rel, skillSources) {
			return fmt.Errorf("%s is a reserved installed skill file name", path)
		}
		if path == filepath.Join(s.dir, filepath.FromSlash(s.Rules)) {
			return nil
		}
		if root == filepath.Join(s.dir, filepath.FromSlash(s.Skills)) && e.IsDir() && rel == "base" {
			return filepath.SkipDir
		}
		if e.IsDir() {
			return nil
		}
		if !e.Type().IsRegular() || !insidePath(rel) {
			return fmt.Errorf("%s cannot be installed as a skill file", path)
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		b, err := os.ReadFile(path)
		if err == nil {
			p.files[rel] = skillInput{path: path, text: b, executable: info.Mode()&0o111 != 0}
		}
		return err
	})
}

func skillFolderName(s string) bool {
	return !strings.Contains(s, "/") && !strings.HasPrefix(s, ".") && insidePath(s)
}

func skillFirstLine(b []byte) string {
	line, _, _ := strings.Cut(string(b), "\n")
	return strings.TrimSuffix(line, "\r")
}

func skillWhen(b []byte) string {
	line, ok := strings.CutPrefix(skillFirstLine(b), "when:")
	if !ok {
		return ""
	}
	return strings.TrimSpace(line)
}

func (p *skillPlan) assemble(multi bool) (map[string][]byte, error) {
	out := map[string][]byte{"VERSION": skillVersion()}
	for n, f := range p.files {
		out[n] = f.text
	}
	if !p.core && !p.policy {
		warnSkillDescription(p.name, out["SKILL.md"])
		return out, nil
	}

	// The description holds triggers only: a store's label among several,
	// the store's own description.md, the core's triggers, and the template
	// triggers for a store without its own text.
	var core, template, custom string
	for _, f := range p.description {
		switch f.path {
		case "assistant/core/description.md":
			core = strings.TrimSpace(skillFirstLine(f.text))
		case "assistant/core/rules.md":
		case "assistant/templates/description.md":
			template = strings.TrimSpace(string(f.text))
		default:
			custom = strings.Join(strings.Fields(string(f.text)), " ")
		}
	}
	var desc []string
	if multi && p.policy {
		desc = append(desc, "TopicTree store "+strings.TrimPrefix(p.name, sharedSkill+"-")+". Use before reading or writing it.")
	}
	for _, d := range []string{custom, core, template} {
		if d != "" {
			desc = append(desc, d)
		}
	}
	quoted, _ := json.Marshal(strings.Join(desc, " "))
	var rules strings.Builder
	for i, r := range assistantRules() {
		fmt.Fprintf(&rules, "%d. %s\n", i+1, r)
	}

	var situations strings.Builder
	if p.policy {
		situations.WriteString("## Situations\n\nRead each matching file before acting.\n\n| Situation | Read |\n| --- | --- |\n")
		for _, n := range slices.Sorted(maps.Keys(p.files)) {
			if n == "SKILL.md" || n == "folder.md" || n == "stops.md" {
				continue
			}
			body := out[n]
			template, isMarkdown := strings.CutSuffix(n, ".md")
			isTemplate := isMarkdown && contains(templates, template)
			if isTemplate {
				body = templateBody(template, body)
			}
			when := skillWhen(body)
			if when == "" && isTemplate {
				when = skillWhen(assistantText("templates", n))
			}
			if when == "" {
				return nil, fmt.Errorf("%s needs a when: line", p.files[n].path)
			}
			out[n] = body
			label := strings.NewReplacer("|", "\\|", "[", "\\[", "]", "\\]").Replace(n)
			fmt.Fprintf(&situations, "| %s | [%s](%s) |\n", strings.ReplaceAll(when, "|", "\\|"), label, url.PathEscape(n))
		}
		situations.WriteString("\n" + p.sourceSentence() + "\n")
	} else {
		situations.WriteString("Choose the store first using [folder.md](folder.md). Read its `topictree-<name>` skill and the files for the situation before acting.\n")
	}
	if p.core {
		out["SKILL.md"] = []byte(strings.NewReplacer(
			"{{name}}", p.name, "{{description}}", string(quoted),
			"{{rules}}", strings.TrimSuffix(rules.String(), "\n"),
			"{{situations}}", strings.TrimSuffix(situations.String(), "\n"),
		).Replace(string(out["SKILL.md"])))
	} else {
		name := strings.TrimPrefix(p.name, sharedSkill+"-")
		out["SKILL.md"] = []byte(fmt.Sprintf("---\nname: %s\ndescription: %s\n---\n\n# TopicTree store %s\n\nFollow the [TopicTree core skill](../topictree/SKILL.md). Use `--store %s` after the command word and run `topictree rules --store %s` before the session's first write.\n\n%s", p.name, quoted, name, name, name, situations.String()))
	}
	warnSkillDescription(p.name, out["SKILL.md"])
	return out, nil
}

// sourceSentence says once where the skill's store parts come from, naming
// the inputs setup installs from that folder.
func (p *skillPlan) sourceSentence() string {
	var inputs []string
	for n, f := range p.files {
		if !strings.HasPrefix(f.path, "assistant/") {
			inputs = append(inputs, "`"+n+"`")
		}
	}
	for _, f := range p.description {
		if !strings.HasPrefix(f.path, "assistant/") {
			inputs = append(inputs, "`description.md`")
		}
	}
	if len(inputs) == 0 {
		return "This skill's store parts would come from `" + p.source + "`, which holds none yet; add them there, check them in, then run `topictree setup claude`."
	}
	slices.Sort(inputs)
	return "This skill's store parts come from `" + p.source + "` (" + strings.Join(inputs, ", ") + "); edit them there, check them in, then run `topictree setup claude`."
}

// skillInstalls says whether setup claude installs the store path rel, a
// file in the store's skills folder, or did before rel changed: a file at its
// top, a folder's SKILL.md or a file of a folder there whose SKILL.md has
// says the store holds, or with skill: own any file; never the rules file,
// the base copies or, as setup skips them, the hidden files at the top of a
// skills folder whose skill TopicTree assembles.
func skillInstalls(set *Settings, rel string, has func(skillFile string) bool) bool {
	r, ok := strings.CutPrefix(rel, set.Skills+"/")
	if !ok || r == "" || rel == set.Rules {
		return false
	}
	parts := strings.Split(r, "/")
	switch {
	case len(parts) > 1 && parts[0] == "base":
		return false
	case set.OwnSkill:
		return true
	case strings.HasPrefix(parts[0], "."):
		return false
	case len(parts) == 1 || len(parts) == 2 && parts[1] == "SKILL.md":
		return true
	}
	return has(set.Skills + "/" + parts[0] + "/SKILL.md")
}

func warnSkillDescription(name string, b []byte) {
	lines := strings.SplitN(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n---", 3)
	if len(lines) < 2 || !strings.HasPrefix(lines[0], "---\n") {
		return
	}
	var data struct {
		Description string `yaml:"description"`
		WhenToUse   string `yaml:"when_to_use"`
	}
	if yaml.Unmarshal([]byte(strings.TrimPrefix(lines[0], "---\n")), &data) != nil {
		return
	}
	shown := shownLength(data.Description)
	if n := shown + shownLength(data.WhenToUse); n > descriptionMax {
		var beyond []string
		for _, t := range []string{cutText(data.Description, descriptionMax), cutText(data.WhenToUse, max(descriptionMax-shown, 0))} {
			if t != "" {
				beyond = append(beyond, t)
			}
		}
		say("Claude Code: %s's description is %d characters, above %d; text beyond the limit: %s", name, n, descriptionMax, strings.Join(beyond, " "))
	}
}

// descriptionEscapes give a description as Claude Code shows it: < and > escaped.
// & is left as typed.
var descriptionEscapes = strings.NewReplacer("<", "&lt;", ">", "&gt;")

// shownLength counts the characters of s as Claude Code shows them.
func shownLength(s string) int {
	return utf8.RuneCountInString(s) + 3*(strings.Count(s, "<")+strings.Count(s, ">"))
}

// cutText is the text of s beyond max shown characters, as shown: a
// character, or an escape, that does not fit whole is part of it.
func cutText(s string, max int) string {
	n := 0
	for i, r := range s {
		n += shownLength(string(r))
		if n > max {
			return descriptionEscapes.Replace(s[i:])
		}
	}
	return ""
}

// skillSettingsChanged reports whether a change of the settings moves what
// setup claude installs: the skills folder, skill: own, or the rules file.
func skillSettingsChanged(before, after *Settings) bool {
	if before == nil || after == nil {
		return false
	}
	return before.Skills != after.Skills || before.OwnSkill != after.OwnSkill || before.Rules != after.Rules
}
