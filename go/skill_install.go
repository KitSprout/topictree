package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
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
		return []string{"SKILL.md", "VERSION", "folder.md", "rules.md", "stops.md"}
	}
	if suffix, ok := strings.CutPrefix(name, sharedSkill+"-"); ok && storeNameOK(suffix) {
		return []string{"SKILL.md", "VERSION"}
	}
	return nil
}

func priorSkills(root string) map[string]skillSourceRecord {
	out := make(map[string]skillSourceRecord)
	if b, err := readSkillFile(root, sharedSkill+"/"+skillSources); err == nil {
		var recorded map[string]skillSourceRecord
		if json.Unmarshal(b, &recorded) == nil {
			for name, r := range recorded {
				if skillFolderName(name) {
					out[name] = r
				}
			}
		}
	}
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		n := e.Name()
		if n == sharedSkill || !e.IsDir() || !skillFolderName(n) {
			continue
		}
		if b, err := readSkillFile(root, n+"/"+skillSources); err == nil {
			var r skillSourceRecord
			if json.Unmarshal(b, &r) == nil && r.Store != "" && r.Sources != nil && inspectInstalledSkill(root, n).ours {
				out[n] = r
			}
		}
	}
	return out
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

func skillsDiffer(d string, plan skillLayout) bool {
	root, err := skillPath(d, "skills", true)
	if err != nil {
		return true
	}
	prior := priorSkills(root)
	for name, p := range plan.folders {
		if !sameSkill(root, p, prior[name]) {
			return true
		}
	}
	for name, known := range obsoleteSkills(root, prior, plan.folders) {
		if known && inspectInstalledSkill(root, name).exists {
			return true
		}
	}
	return false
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
	for _, name := range names {
		if name == sharedSkill || changes[name] == nil {
			continue
		}
		files := changes[name]
		files[skillSources] = skillSourcesText(next[name])
		if err := putSkill(root, name, files, plan.folders[name].files, prior[name].Files, check); err != nil {
			return err
		}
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
				say("Claude Code: left %s as it is: setup has no record of installing it; move it aside if it is no longer used.", dir)
			} else {
				said(protectedSkillMessages(root, name, state, plan.stores))
			}
			if record, ok := prior[name]; ok {
				next[name] = record
			}
			continue
		}
		if check {
			say("Claude Code: would remove the skill %s.", dir)
		} else if err := os.RemoveAll(dir); err != nil {
			return err
		} else {
			say("Claude Code: removed the skill %s.", dir)
		}
	}
	if files := changes[sharedSkill]; files != nil {
		files[skillSources] = skillSourcesText(next)
		if err := putSkill(root, sharedSkill, files, plan.folders[sharedSkill].files, prior[sharedSkill].Files, check); err != nil {
			return err
		}
	} else if !sharedProtected {
		path := filepath.Join(root, sharedSkill, skillSources)
		b := skillSourcesText(next)
		if old, err := readSkillFile(root, sharedSkill+"/"+skillSources); err != nil || string(old) != string(b) {
			if check {
				say("Claude Code: would update %s.", path)
			} else if err := writeAtomic(path, b, 0o644); err != nil {
				return err
			}
		}
	}
	if !check && !sharedProtected {
		for _, name := range names {
			if name != sharedSkill && !inspectInstalledSkill(root, name).protected() {
				path, err := skillPath(root, name+"/"+skillSources, false)
				if err == nil {
					_ = os.Remove(path)
				}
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

func putSkill(root, name string, files map[string][]byte, inputs map[string]skillInput, managed map[string]string, check bool) error {
	dir := filepath.Join(root, name)
	state := inspectInstalledSkill(root, name)
	if check {
		if state.exists {
			local, err := keepLocalSkillFiles(dir, "", dir, managed, state.legacyFiles(name), files)
			if err != nil {
				return err
			}
			if len(local) > 0 {
				say("Claude Code: would keep local files in %s:", dir)
				for _, rel := range local {
					say("  %s", rel)
				}
			}
		}
		say("Claude Code: would write the skill %s.", dir)
		return nil
	}
	if state.protected() {
		return fmt.Errorf("%s changed during setup; run topictree setup claude again", dir)
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(root, ".topictree-")
	if err != nil {
		return err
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
			return err
		}
		mode := os.FileMode(0o644)
		if inputs[path].executable {
			mode = 0o755
		}
		if err := os.WriteFile(target, b, mode); err != nil {
			return err
		}
	}
	backup := filepath.Join(tmp, "old")
	state = inspectInstalledSkill(root, name)
	if state.protected() {
		return fmt.Errorf("%s changed during setup; run topictree setup claude again", dir)
	}
	var local []string
	if state.exists {
		if err := os.Rename(dir, backup); err != nil {
			return err
		}
		local, err = keepLocalSkillFiles(backup, fresh, dir, managed, state.legacyFiles(name), files)
	}
	if err == nil {
		err = os.Rename(fresh, dir)
	}
	if err != nil {
		if state.exists {
			if restore := os.Rename(backup, dir); restore != nil {
				keep = true
				return fmt.Errorf("%w; the previous skill is in %s: %v", err, backup, restore)
			}
		}
		return err
	}
	say("Claude Code: wrote the skill %s.", dir)
	if len(local) > 0 {
		say("Claude Code: kept local files in %s:", dir)
		for _, rel := range local {
			say("  %s", rel)
		}
	}
	return nil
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
			die("could not add TopicTree's permission entries to %s: %v. Nothing was added.", f, err)
		}
	}
	plan, err := planSkills(stores)
	if err == nil {
		err = updateSkills(d, plan, check)
	}
	if err != nil {
		die("could not set up Claude Code's skills: %v", err)
	}
	switch {
	case check:
		if !hasRules(f, r) {
			say("Claude Code: would update permission entries in %s.", f)
		}
	case skillsOnly:
		if !hasRules(f, r) {
			say("Claude Code: permission entries would change in %s. Run topictree setup claude to update them.", f)
		}
	default:
		added, backup, err := mergeSettingsLocked(f, r)
		switch {
		case err != nil:
			die("could not add TopicTree's permission entries to %s: %v. The skill is written; nothing changed in that file.", f, err)
		case len(added) == 0:
			say("Claude Code: %s already holds TopicTree's permission entries; nothing changed there.", f)
		default:
			say("Claude Code: added to the permissions lists of %s:", f)
			for _, a := range added {
				say("  %s", a)
			}
			if backup != "" {
				say("The file as it was is kept in %s; to undo, remove these entries or copy that file back.", backup)
			} else {
				say("The file is new; to undo, delete it.")
			}
		}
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

// skillStatus compares source and installed hashes without rendering any skill.
func skillStatus(copy string) []string {
	d := claudeDir()
	hasClaude := d != "" && isDir(d)
	stores := skillStores(copy)
	var lines []string
	var plan skillLayout
	var err error
	if hasClaude {
		plan, err = planSkills(stores)
		if root, rootErr := skillPath(d, "skills", true); rootErr == nil {
			if state := inspectInstalledSkill(root, sharedSkill); state.pinned {
				lines = append(lines, protectedSkillMessages(root, sharedSkill, state, plan.stores)...)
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
			if err == nil && (t.version == "" || versionLess(version, t.version)) {
				if notice := t.notice(s.templateOpt(len(stores) > 1)); notice != "" {
					lines = append(lines, notice)
				}
			}
		}
	}
	if hasClaude && (err != nil || skillsDiffer(d, plan)) {
		lines = append(lines, "Claude Code: skills differ from the store files or this binary; run topictree setup claude.")
	}
	return lines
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
		if err := writeAtomic(path, skillSourcesText(prior), 0o644); err != nil {
			say("Claude Code: could not update %s: %v.", path, err)
		}
	}
}
