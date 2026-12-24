package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"topictree/internal/atomicfile"
)

type installedSkill struct {
	exists, ours, pinned, noSources bool
	version                         string
}

func inspectInstalledSkill(root, name string) installedSkill {
	dir := filepath.Join(root, name)
	if _, err := os.Lstat(dir); os.IsNotExist(err) {
		return installedSkill{}
	}
	s := installedSkill{exists: true}
	b, err := readSkillFile(root, name+"/VERSION")
	if err != nil {
		return s
	}
	fields := strings.Fields(string(b))
	if len(fields) >= 2 && strings.HasPrefix(string(b), "topictree ") {
		s.ours, s.version = true, fields[1]
	}
	_, err = os.Lstat(filepath.Join(dir, skillSources))
	s.noSources = os.IsNotExist(err)
	s.pinned = name == sharedSkill && s.noSources && (!s.ours || versionLess(version, s.version))
	return s
}

func (s installedSkill) protected() bool {
	return s.exists && (!s.ours || s.pinned || versionLess(version, s.version))
}

// Legacy skills name their writer in VERSION and have no file inventory.
func (s installedSkill) legacyFiles(name string) []string {
	if !s.noSources || !s.ours || !versionLess(s.version, splitSkillsAt) {
		return nil
	}
	if name == sharedSkill {
		return []string{"SKILL.md", "VERSION", "folder.md", "stops.md"}
	}
	if suffix, ok := strings.CutPrefix(name, sharedSkill+"-"); ok && storeNameOK(suffix) {
		return []string{"SKILL.md", "VERSION"}
	}
	return nil
}

func priorSkills(root string) map[string]skillSourceRecord {
	out, _ := priorSkillsChecked(root)
	return out
}

// priorSkillsChecked is priorSkills that also reports the first file it could
// not read for a reason other than being absent; what it did read is returned
// either way.
func priorSkillsChecked(root string) (map[string]skillSourceRecord, error) {
	out := make(map[string]skillSourceRecord)
	var first error
	note := func(err error) {
		if err != nil && !errors.Is(err, fs.ErrNotExist) && first == nil {
			first = err
		}
	}
	b, err := readSkillFile(root, sharedSkill+"/"+skillSources)
	note(err)
	if err == nil {
		var recorded map[string]skillSourceRecord
		jerr := json.Unmarshal(b, &recorded)
		if jerr == nil && recorded == nil {
			jerr = errors.New("it holds no object") // JSON null
		}
		if jerr != nil {
			note(fmt.Errorf("%s is not a valid skill record: %w", filepath.Join(root, sharedSkill, skillSources), jerr))
		} else {
			for name, r := range recorded {
				if skillFolderName(name) {
					out[name] = r
				}
			}
		}
	}
	// A link or special file at a folder's own record counts as absent, as
	// setup treats it; only a real read error is reported.
	plain := func(rel string) bool {
		fi, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rel)))
		return err != nil || fi.Mode().IsRegular()
	}
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		n := e.Name()
		if n == sharedSkill || !e.IsDir() || !skillFolderName(n) {
			continue
		}
		if !plain(n + "/" + skillSources) {
			continue
		}
		b, err := readSkillFile(root, n+"/"+skillSources)
		note(err)
		if err == nil {
			var r skillSourceRecord
			if json.Unmarshal(b, &r) == nil && r.Store != "" && r.Sources != nil {
				if plain(n + "/VERSION") {
					_, verr := readSkillFile(root, n+"/VERSION")
					note(verr)
				}
				if inspectInstalledSkill(root, n).ours {
					out[n] = r
				}
			}
		}
	}
	return out, first
}

func sameSkill(root string, p *skillPlan, current skillSourceRecord) bool {
	if current.Store != p.manifest.Store || !maps.Equal(current.Sources, p.manifest.Sources) || len(current.Files) == 0 {
		return false
	}
	if current.Files["VERSION"] == "" || (p.core || p.policy) && current.Files["SKILL.md"] == "" {
		return false
	}
	for rel := range p.files {
		if current.Files[rel] == "" {
			return false
		}
	}
	for rel, hash := range current.Files {
		if !insidePath(rel) {
			return false
		}
		file, err := skillPath(root, p.name+"/"+rel, false)
		if err != nil {
			return false
		}
		info, err := os.Lstat(file)
		if err != nil || !info.Mode().IsRegular() || p.files[rel].executable != (info.Mode()&0o111 != 0) {
			return false
		}
		b, err := os.ReadFile(file)
		if err != nil || hash != skillHash(b) {
			return false
		}
	}
	return true
}

// keptSkill is a skill folder that setup leaves as it is.
type keptSkill struct {
	name  string
	state installedSkill
}

// newer says that a newer topictree wrote the folder, which only informs.
func (k keptSkill) newer() bool {
	return protectedSkillStatusKind(k.state) == statusInforming
}

// skillsState says what setup would do with Claude Code's skills: whether it
// would write or remove a folder (update), and which folders it leaves as they
// are (kept, in the order setup names them). A folder setup leaves as it is
// never counts as an update.
func skillsState(d string, plan skillLayout) (update bool, kept []keptSkill) {
	root, err := skillPath(d, "skills", true)
	if err != nil {
		return true, nil
	}
	prior := priorSkills(root)
	for _, name := range slices.Sorted(maps.Keys(plan.folders)) {
		if state := inspectInstalledSkill(root, name); state.protected() {
			kept = append(kept, keptSkill{name, state})
		} else if !sameSkill(root, plan.folders[name], prior[name]) {
			update = true
		}
	}
	old := obsoleteSkills(root, prior, plan.folders)
	for _, name := range slices.Sorted(maps.Keys(old)) {
		state := inspectInstalledSkill(root, name)
		// A folder setup neither recorded nor recognizes is nobody's business here.
		switch {
		case !state.exists || !old[name]:
		case state.protected():
			kept = append(kept, keptSkill{name, state})
		default:
			update = true
		}
	}
	return update, kept
}

// Older TopicTree releases wrote a two-file skill for each named store,
// including a machine's only named store.
func legacyStoreSkill(root, name string, state installedSkill) bool {
	if !state.ours || !versionLess(state.version, splitSkillsAt) {
		return false
	}
	entries, err := os.ReadDir(filepath.Join(root, name))
	return err == nil && len(entries) == 2 &&
		entries[0].Name() == "SKILL.md" && entries[0].Type().IsRegular() &&
		entries[1].Name() == "VERSION" && entries[1].Type().IsRegular()
}

// The bool says whether the folder was recorded by setup, or is a recognized
// skill from before the recorded layout.
func obsoleteSkills(root string, prior map[string]skillSourceRecord, want map[string]*skillPlan) map[string]bool {
	old := make(map[string]bool)
	for name := range prior {
		if want[name] == nil {
			old[name] = true
		}
	}
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		name := e.Name()
		if suffix, ok := strings.CutPrefix(name, sharedSkill+"-"); ok && storeNameOK(suffix) && want[name] == nil {
			old[name] = old[name] || legacyStoreSkill(root, name, inspectInstalledSkill(root, name))
		}
	}
	return old
}

func protectedSkillMessages(root, name string, s installedSkill, stores []skillStore) []string {
	dir := filepath.Join(root, name)
	switch {
	case s.pinned:
		lines := []string{fmt.Sprintf("Claude Code: left the hand-pinned old skill %s as it is.", dir)}
		for _, store := range stores {
			if store.OwnSkill || store.hasPolicy() {
				continue
			}
			label := "Run"
			opt := store.templateOpt(len(stores) > 1)
			if opt != "" {
				label = "For store " + store.name + ", run"
			}
			lines = append(lines,
				fmt.Sprintf("  %s topictree skill copy <template>%s once for each template you changed, then bring your edits into those copies.", label, opt),
				fmt.Sprintf("  Move your other policy files into %s/ with a when: line, or set skill: own in %s for a complete skill.", store.Skills, settingsFile))
		}
		return append(lines, fmt.Sprintf("  Move %s aside and run topictree setup claude again.", dir))
	case !s.ours:
		return []string{fmt.Sprintf("Claude Code: left %s as it is: topictree did not write it; move it aside and run topictree setup claude again if TopicTree should install there.", dir)}
	default:
		return []string{fmt.Sprintf("Claude Code: kept the skill %s, which topictree %s wrote, newer than this topictree %s; a newer topictree writes it again.", dir, s.version, version)}
	}
}

func (s skillStore) hasPolicy() bool {
	root, err := skillPath(s.dir, s.Skills, true)
	if err != nil {
		return false
	}
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		name := e.Name()
		if !e.Type().IsRegular() || strings.HasPrefix(name, ".") || s.Skills+"/"+name == s.Rules {
			continue
		}
		if name == "description.md" || contains(templates, strings.TrimSuffix(name, ".md")) && strings.HasSuffix(name, ".md") {
			return true
		}
		if b, err := readSkillFile(root, name); err == nil && skillWhen(b) != "" {
			return true
		}
	}
	return false
}

// updateSkills builds the desired files before touching any installed folder.
func updateSkills(d string, plan skillLayout, check bool) error {
	root, err := skillPath(d, "skills", true)
	if err != nil {
		return err
	}
	prior := priorSkills(root)
	next := make(map[string]skillSourceRecord)
	changes := make(map[string]map[string][]byte)
	names := slices.Sorted(maps.Keys(plan.folders))
	for _, name := range names {
		p := plan.folders[name]
		state := inspectInstalledSkill(root, name)
		if state.protected() {
			said(protectedSkillMessages(root, name, state, plan.stores))
			if old, ok := prior[name]; ok {
				next[name] = old
			}
			continue
		}
		files, err := p.assemble(len(plan.stores) > 1)
		if err != nil {
			return err
		}
		if sameSkill(root, p, prior[name]) {
			next[name] = prior[name]
			continue
		}
		record := p.manifest
		record.Files = make(map[string]string)
		for path, b := range files {
			record.Files[path] = skillHash(b)
		}
		next[name] = record
		changes[name] = files
	}

	// Each replacement carries its record until the shared manifest is written.
	// If setup stops partway through, the next call can still find that record.
	sharedProtected := inspectInstalledSkill(root, sharedSkill).protected()
	reports := make(map[string]*skillUpdate)
	var messages []func()
	defer func() {
		for _, print := range messages {
			print()
		}
	}()
	report := func(name string, update *skillUpdate) {
		reports[name] = update
		messages = append(messages, func() { update.print(check) })
	}
	for _, name := range names {
		if name == sharedSkill {
			continue
		}
		files := changes[name]
		if files == nil {
			if !inspectInstalledSkill(root, name).protected() {
				report(name, newSkillUpdate(filepath.Join(root, name)))
			}
			continue
		}
		files[skillSources] = skillSourcesText(next[name])
		update, err := putSkill(root, plan.folders[name], files, prior[name], check)
		if err != nil {
			return err
		}
		update.replacedBy = plan.folders[name].replacedBy
		report(name, update)
	}
	old := obsoleteSkills(root, prior, plan.folders)
	for _, name := range slices.Sorted(maps.Keys(old)) {
		state := inspectInstalledSkill(root, name)
		if !state.exists {
			continue
		}
		dir := filepath.Join(root, name)
		if state.protected() || !old[name] {
			if state.ours && !state.protected() {
				messages = append(messages, func() {
					say("Claude Code: left %s as it is: setup has no record of installing it; move it aside if it is no longer used.", dir)
				})
			} else {
				lines := protectedSkillMessages(root, name, state, plan.stores)
				messages = append(messages, func() { said(lines) })
			}
			if record, ok := prior[name]; ok {
				next[name] = record
			}
			continue
		}
		if !check {
			if err := os.RemoveAll(dir); err != nil {
				return err
			}
		}
		reason := "no longer in the skill layout for the configured stores"
		if len(plan.stores) == 1 && strings.HasPrefix(name, sharedSkill+"-") {
			reason = "setup now uses the single-store skill layout"
		}
		messages = append(messages, func() {
			if check {
				say("Claude Code: would remove the skill %s (%s).", dir, reason)
			} else {
				say("Claude Code: removed the skill %s (%s).", dir, reason)
			}
		})
	}
	if files := changes[sharedSkill]; files != nil {
		files[skillSources] = skillSourcesText(next)
		update, err := putSkill(root, plan.folders[sharedSkill], files, prior[sharedSkill], check)
		if err != nil {
			return err
		}
		update.replacedBy = plan.folders[sharedSkill].replacedBy
		report(sharedSkill, update)
	} else if !sharedProtected {
		update := newSkillUpdate(filepath.Join(root, sharedSkill))
		file := filepath.Join(update.dir, skillSources)
		b := skillSourcesText(next)
		if old, err := readSkillFile(root, sharedSkill+"/"+skillSources); err != nil || string(old) != string(b) {
			if !check {
				if err := atomicfile.Write(file, b, 0o644); err != nil {
					return err
				}
			}
			action := "changed"
			if os.IsNotExist(err) {
				action = "added"
			}
			update.files[skillSources] = skillFileChange{action: action}
		}
		report(sharedSkill, update)
	}
	if !sharedProtected {
		for _, name := range names {
			update := reports[name]
			if name == sharedSkill || update == nil || inspectInstalledSkill(root, name).protected() {
				continue
			}
			hadSources := update.hadSources || changes[name] == nil && skillFileInfo(update.dir, skillSources) != nil
			if !check || changes[name] == nil {
				file, err := skillPath(root, name+"/"+skillSources, false)
				if err != nil || !check && os.Remove(file) != nil {
					continue
				}
			}
			// Once the shared manifest is in place, show the net change to
			// each folder's record. A new temporary record leaves no file.
			delete(update.files, skillSources)
			if hadSources {
				update.files[skillSources] = skillFileChange{action: "removed"}
			}
		}
	}
	return nil
}

func skillSourcesText(v any) []byte {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		panic(err)
	}
	return append(b, '\n')
}

func skillFileParents[V any](files map[string]V) map[string]bool {
	dirs := make(map[string]bool)
	for rel := range files {
		for parent := path.Dir(rel); parent != "." && parent != "/"; parent = path.Dir(parent) {
			dirs[parent] = true
		}
	}
	return dirs
}

// keepLocalSkillFiles carries local files into the staged skill without
// following links. The old folder stays intact until the replacement succeeds.
// An empty fresh path checks for collisions and lists local files without writing.
func keepLocalSkillFiles(from, fresh, installed string, managed map[string]string, legacy []string, incoming map[string][]byte) ([]string, error) {
	managedDirs := skillFileParents(managed)
	incomingDirs := skillFileParents(incoming)
	type folderMode struct {
		path string
		mode os.FileMode
	}
	var folders []folderMode
	var local []string
	err := filepath.WalkDir(from, func(file string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, file)
		if err != nil {
			return err
		}
		target := filepath.Join(fresh, rel)
		rel = filepath.ToSlash(rel)
		original := filepath.Join(installed, filepath.FromSlash(rel))
		conflict := func() error {
			return fmt.Errorf("local skill file %s would be overwritten. Move it aside and run topictree setup claude again", original)
		}
		if !entry.IsDir() {
			if _, ok := managed[rel]; ok || entry.Type().IsRegular() && (rel == "VERSION" || rel == skillSources || contains(legacy, rel)) {
				return nil
			}
			// What setup would write, byte for byte, is no person's file: it is
			// written again, so nothing is lost.
			if want, ok := incoming[rel]; ok && entry.Type().IsRegular() {
				if have, err := os.ReadFile(file); err == nil && bytes.Equal(have, want) {
					return nil
				}
			}
			if incomingDirs[rel] {
				return conflict()
			}
		}
		if !entry.IsDir() || !managedDirs[rel] {
			for target := rel; target != "."; target = path.Dir(target) {
				if _, incomingFile := incoming[target]; incomingFile {
					return conflict()
				}
			}
		}
		if entry.IsDir() {
			if fresh == "" {
				return nil
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			folders = append(folders, folderMode{target, info.Mode()})
			if !managedDirs[rel] {
				if err := os.MkdirAll(target, 0o755); err != nil {
					if os.IsExist(err) {
						return conflict()
					}
					return fmt.Errorf("could not preserve local skill folder %s: %w", original, err)
				}
			}
			return nil
		}
		local = append(local, rel)
		if fresh == "" {
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("could not preserve local skill file %s: %w", original, err)
		}
		if entry.Type()&os.ModeSymlink != 0 {
			link, readErr := os.Readlink(file)
			if readErr != nil {
				return readErr
			}
			err = os.Symlink(link, target)
		} else {
			err = os.Link(file, target)
		}
		if os.IsExist(err) {
			return conflict()
		}
		if err != nil {
			return fmt.Errorf("could not preserve local skill file %s: %w", original, err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, folder := range slices.Backward(folders) {
		info, err := os.Lstat(folder.path)
		if err == nil && info.IsDir() {
			err = os.Chmod(folder.path, folder.mode)
		}
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
	}
	return local, nil
}

type skillFileChange struct {
	action, source string
}

type skillUpdate struct {
	dir, version          string
	replacedBy            string // the store's description.md that replaced the template description
	newFolder, hadSources bool
	files                 map[string]skillFileChange
}

func newSkillUpdate(dir string) *skillUpdate {
	return &skillUpdate{dir: dir, files: make(map[string]skillFileChange)}
}

func (u *skillUpdate) print(check bool) {
	if len(u.files) == 0 {
		say("Claude Code: the skill %s is unchanged.", u.dir)
		return
	}
	note := ""
	if u.newFolder {
		note = " (new)"
	} else if u.version != "" && u.version != version {
		note = fmt.Sprintf(" (topictree %s -> %s)", u.version, version)
	}
	switch {
	case check && u.newFolder:
		say("Claude Code: would install the skill %s%s:", u.dir, note)
	case check:
		say("Claude Code: would update the skill %s%s:", u.dir, note)
	case u.newFolder:
		say("Claude Code: installed the skill %s%s:", u.dir, note)
	default:
		say("Claude Code: updated the skill %s%s:", u.dir, note)
	}
	names := slices.Sorted(maps.Keys(u.files))
	for _, action := range []struct{ done, preview string }{
		{"added", "would add"}, {"changed", "would change"}, {"removed", "would remove"}, {"kept", "would keep"},
	} {
		for _, name := range names {
			f := u.files[name]
			if f.action != action.done {
				continue
			}
			if check {
				say("  %-12s  %s%s", action.preview, name, f.source)
			} else {
				say("  %-7s  %s%s", action.done, name, f.source)
			}
		}
	}
	// Named only when the skill is written, so an unchanged skill stays quiet.
	if u.replacedBy != "" {
		template := strings.TrimSpace(string(assistantText("templates", "description.md")))
		if check {
			say("  the template description would be replaced by %s; it says: %s", u.replacedBy, template)
		} else {
			say("  the template description was replaced by %s; it said: %s", u.replacedBy, template)
		}
	}
}

func skillFileSource(input, store string) string {
	if name, ok := strings.CutPrefix(input, "assistant/templates/"); ok {
		return fmt.Sprintf(" (template %s)", strings.TrimSuffix(name, ".md"))
	}
	if store != "" && filepath.IsAbs(input) {
		if rel, err := filepath.Rel(store, input); err == nil && insidePath(filepath.ToSlash(rel)) {
			return fmt.Sprintf(" (store %s)", filepath.ToSlash(rel))
		}
	}
	return ""
}

// skillFileInfo checks the parents and inspects the file without following links.
func skillFileInfo(dir, rel string) os.FileInfo {
	parent, err := skillPath(dir, path.Dir(rel), true)
	if err != nil {
		return nil
	}
	info, _ := os.Lstat(filepath.Join(parent, path.Base(rel)))
	if info != nil && !info.IsDir() {
		return info
	}
	return nil
}

func describeSkillUpdate(dir, previous string, state installedSkill, p *skillPlan, files map[string][]byte, old skillSourceRecord, local []string) *skillUpdate {
	u := newSkillUpdate(dir)
	u.newFolder, u.version = !state.exists, state.version
	u.hadSources = state.exists && skillFileInfo(previous, skillSources) != nil
	for rel, b := range files {
		input := p.files[rel]
		action := "added"
		if info := skillFileInfo(previous, rel); info != nil {
			if info.Mode().IsRegular() && input.executable == (info.Mode()&0o111 != 0) {
				if prior, err := readSkillFile(previous, rel); err == nil && bytes.Equal(prior, b) {
					continue
				}
			}
			action = "changed"
		}
		u.files[rel] = skillFileChange{action, skillFileSource(input.path, p.store)}
	}
	oldSources := make(map[string]string)
	for key := range old.Sources {
		if rel, input, ok := strings.Cut(key, skillSourceSeparator); ok {
			oldSources[rel] = skillFileSource(input, old.Store)
		}
	}
	removed := func(rel string) {
		if _, stillInstalled := files[rel]; !stillInstalled && insidePath(rel) && skillFileInfo(previous, rel) != nil {
			u.files[rel] = skillFileChange{"removed", oldSources[rel]}
		}
	}
	for rel := range old.Files {
		removed(rel)
	}
	for _, rel := range state.legacyFiles(p.name) {
		removed(rel)
	}
	for _, rel := range local {
		u.files[rel] = skillFileChange{"kept", " (not TopicTree's)"}
	}
	return u
}

func putSkill(root string, p *skillPlan, files map[string][]byte, old skillSourceRecord, check bool) (*skillUpdate, error) {
	name, managed := p.name, old.Files
	dir := filepath.Join(root, name)
	state := inspectInstalledSkill(root, name)
	var local []string
	if check {
		if state.exists {
			var err error
			local, err = keepLocalSkillFiles(dir, "", dir, managed, state.legacyFiles(name), files)
			if err != nil {
				return nil, err
			}
		}
		return describeSkillUpdate(dir, dir, state, p, files, old, local), nil
	}
	if state.protected() {
		return nil, fmt.Errorf("%s changed during setup; run topictree setup claude again", dir)
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp(root, ".topictree-")
	if err != nil {
		return nil, err
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(tmp)
		}
	}()
	fresh := filepath.Join(tmp, "new")
	for path, b := range files {
		target := filepath.Join(fresh, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return nil, err
		}
		mode := os.FileMode(0o644)
		if p.files[path].executable {
			mode = 0o755
		}
		if err := os.WriteFile(target, b, mode); err != nil {
			return nil, err
		}
	}
	backup := filepath.Join(tmp, "old")
	state = inspectInstalledSkill(root, name)
	if state.protected() {
		return nil, fmt.Errorf("%s changed during setup; run topictree setup claude again", dir)
	}
	if state.exists {
		if err := os.Rename(dir, backup); err != nil {
			return nil, err
		}
		local, err = keepLocalSkillFiles(backup, fresh, dir, managed, state.legacyFiles(name), files)
	}
	if err == nil {
		err = atomicfile.Rename(fresh, dir)
	}
	if err != nil {
		if state.exists {
			if restore := atomicfile.Rename(backup, dir); restore != nil {
				keep = true
				return nil, fmt.Errorf("%w; the previous skill is in %s: %v", err, backup, restore)
			}
		}
		return nil, err
	}
	return describeSkillUpdate(dir, backup, state, p, files, old, local), nil
}

func claudeSetup(d string, stores []storeEntry, r permissionRules, mode string) {
	// Setup is machine-wide even when init or an explicit option named a store.
	scope := printStore
	printStore = ""
	defer func() { printStore = scope }()
	f := filepath.Join(d, "settings.json")
	check, skillsOnly := mode == "--check", mode == "--skills"
	if !check {
		unlock, err := lockSettings(f)
		if err != nil {
			die("could not lock Claude Code's setup at %s: %v. Nothing was added.", f, err)
		}
		defer unlock()
	}
	if !skillsOnly {
		if err := mergeable(f); err != nil {
			// Nothing is written; when the skills cannot be set up either, one
			// message gives both reasons (planSkills writes nothing).
			if _, skillsErr := planSkills(stores); skillsErr != nil {
				dieSkillsAndEntries(skillsErr, f, err, "")
			}
			if check {
				die("could not preview TopicTree's permission entries in %s: %v. Nothing changed.", f, err)
			}
			die("could not add TopicTree's permission entries to %s: %v. Nothing was added.", f, err)
		}
	}
	plan, skillsErr := planSkills(stores)
	if skillsErr == nil {
		skillsErr = updateSkills(d, plan, check)
	}
	if skillsErr != nil && skillsOnly {
		die("could not set up Claude Code's skills: %v", skillsErr)
	}
	// The permission entries do not wait for the skills: a skill file that
	// cannot be used does not keep the denials out.
	if check || skillsOnly {
		added, err := previewSettings(f, r)
		switch {
		case err != nil && check:
			if skillsErr != nil {
				dieSkillsAndEntries(skillsErr, f, err, "")
			}
			die("could not preview TopicTree's permission entries in %s: %v. Nothing changed.", f, err)
		case err != nil:
			say("Claude Code: could not preview permission entries in %s (%v). Run topictree setup claude to update those permissions.", f, err)
		case len(added) == 0:
			say("Claude Code: %s already holds TopicTree's permission entries; nothing changed there.", f)
		default:
			say("Claude Code: would add to the permissions lists of %s:", f)
			printPermissionEntries(added)
			if skillsOnly {
				say("Run topictree setup claude to update those permissions.")
			}
		}
	} else {
		added, backup, err := mergeSettingsLocked(f, r)
		switch {
		case err != nil && skillsErr != nil:
			dieSkillsAndEntries(skillsErr, f, err, backup)
		case err != nil:
			die("could not add TopicTree's permission entries to %s: %v. The skill is written; nothing changed in that file.%s", f, err, keptBackup(backup))
		case len(added) == 0:
			say("Claude Code: %s already holds TopicTree's permission entries; nothing changed there.", f)
		default:
			say("Claude Code: added to the permissions lists of %s:", f)
			printPermissionEntries(added)
			if backup != "" {
				say("The file as it was is kept in %s; to undo, remove these entries or copy that file back.", backup)
			} else {
				say("The file is new; to undo, delete it.")
			}
			if t := linkedTo(f); t != "" {
				say("%s is a link; the file changed is %s.", f, t)
			}
		}
	}
	if skillsErr != nil {
		if check {
			die("could not set up Claude Code's skills: %v", skillsErr)
		}
		die("could not set up Claude Code's skills: %v. The permission entries are in place.", skillsErr)
	}
	for _, s := range plan.stores {
		if !s.OwnSkill {
			s.printTemplateUpdates(len(stores) > 1)
		}
	}
	if !check {
		say("A new Claude Code session loads the skill.")
	}
}

// dieSkillsAndEntries ends setup when the skills and the permission entries
// both failed.
func dieSkillsAndEntries(skillsErr error, f string, err error, backup string) {
	die("could not set up Claude Code's skills: %v. Nor could TopicTree's permission entries be added to %s: %v.%s", skillsErr, f, err, keptBackup(backup))
}

func printPermissionEntries(entries []string) {
	for _, entry := range entries {
		say("  %s", entry)
	}
}

// skillStatus supplies the JSON notices in their original order.
func skillStatus(copy string) []string {
	var lines []string
	collectSkillStatus(copy, false, func(_ statusKind, notices ...string) {
		lines = append(lines, notices...)
	})
	return lines
}

// collectSkillStatus compares source and installed hashes without rendering any skill.
func collectSkillStatus(copy string, includeUnread bool, add func(statusKind, ...string)) {
	d := claudeDir()
	hasClaude := d != "" && isDir(d)
	stores := skillStores(copy)
	var plan skillLayout
	var err error
	if hasClaude {
		plan, err = planSkills(stores)
		if root, rootErr := skillPath(d, "skills", true); rootErr == nil {
			if state := inspectInstalledSkill(root, sharedSkill); state.pinned {
				add(protectedSkillStatusKind(state), protectedSkillMessages(root, sharedSkill, state, plan.stores)...)
			}
		}
	} else {
		for _, store := range stores {
			if cfg, err := skillStoreSettings(store.dir); err == nil {
				plan.stores = append(plan.stores, skillStore{store, cfg})
			}
		}
	}
	for _, s := range plan.stores {
		if s.OwnSkill {
			continue
		}
		for _, name := range templates {
			t, err := s.readTemplate(name)
			if err != nil {
				if includeUnread {
					add(statusWaiting, t.path+": unknown")
				}
			} else if t.version == "" || versionLess(version, t.version) {
				if notice := t.notice(s.templateOpt(len(stores) > 1)); notice != "" {
					add(templateStatusKind(t), notice)
				}
			}
		}
	}
	if !hasClaude {
		return
	}
	update, kept := true, []keptSkill(nil)
	if err == nil {
		update, kept = skillsState(d, plan)
	}
	// The hand-pinned shared skill was named before the templates.
	if root, rootErr := skillPath(d, "skills", true); rootErr == nil {
		for _, k := range kept {
			if k.name != sharedSkill || !k.state.pinned {
				add(protectedSkillStatusKind(k.state), protectedSkillMessages(root, k.name, k.state, plan.stores)...)
			}
		}
	}
	if update {
		add(statusWaiting, "Claude Code: skills differ from the store files or this binary; run topictree setup claude.")
	}
}

// Protected skills that were pinned or put there by someone else need setup.
func protectedSkillStatusKind(s installedSkill) statusKind {
	if s.pinned || !s.ours {
		return statusWaiting
	}
	return statusInforming
}

// An absent marker or missing base needs a rebase. A newer base only informs.
func templateStatusKind(t templateCopy) statusKind {
	if t.version != "" && versionLess(version, t.version) {
		return statusInforming
	}
	return statusWaiting
}

// removeStoreSkills runs under Claude Code's setup lock, which also protects
// the inventory shared by setup and deinit.
func removeStoreSkills(d, store, storeName string, last bool) {
	root, err := skillPath(d, "skills", true)
	if err != nil {
		return
	}
	prior := priorSkills(root)
	names := make(map[string]bool)
	for n, r := range prior {
		if n != sharedSkill && filepath.Clean(r.Store) == filepath.Clean(store) {
			names[n] = true
		}
	}
	if storeName != "" {
		n := sharedSkill + "-" + storeName
		if state := inspectInstalledSkill(root, n); legacyStoreSkill(root, n, state) {
			names[n] = true
		}
	}
	if last {
		names[sharedSkill] = true
	}
	changed := false
	for _, n := range slices.Sorted(maps.Keys(names)) {
		state := inspectInstalledSkill(root, n)
		if !state.exists || state.protected() {
			continue
		}
		dir := filepath.Join(root, n)
		if err := os.RemoveAll(dir); err != nil {
			say("Claude Code: could not remove the skill %s: %v.", dir, err)
			continue
		}
		delete(prior, n)
		changed = true
		if n == sharedSkill {
			say("Claude Code: removed the skill %s (no store is left on this machine; topictree setup claude writes it again).", dir)
		} else {
			say("Claude Code: removed the skill %s.", dir)
		}
	}
	shared := inspectInstalledSkill(root, sharedSkill)
	if changed && shared.exists && !shared.protected() && prior[sharedSkill].Files != nil {
		path := filepath.Join(root, sharedSkill, skillSources)
		if err := atomicfile.Write(path, skillSourcesText(prior), 0o644); err != nil {
			say("Claude Code: could not update %s: %v.", path, err)
		}
	}
}
