package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"topictree/internal/atomicfile"
)

const skillUsage = "topictree skill list | skill copy <template> | skill diff <template> | skill rebase <template>"

func templateMarker(name string, b []byte) string {
	v, ok := strings.CutPrefix(skillFirstLine(b), "<!-- topictree template "+name+" ")
	if !ok {
		return ""
	}
	v, ok = strings.CutSuffix(v, " -->")
	if _, valid := parseVersion(v); !ok || !valid {
		return ""
	}
	return v
}

func templateBody(name string, b []byte) []byte {
	if templateMarker(name, b) == "" {
		return b
	}
	_, body, _ := bytes.Cut(b, []byte("\n"))
	return body
}

type templateCopy struct {
	name, path, basePath string
	shipped, copy, base  []byte
	version              string
	hasBase              bool
}

func (s skillStore) readTemplate(name string) (templateCopy, error) {
	t := templateCopy{
		name: name, path: s.Skills + "/" + name + ".md",
		basePath: s.Skills + "/base/" + name + ".md",
		shipped:  assistantText("templates", name+".md"),
	}
	var err error
	t.copy, err = readSkillFile(s.dir, t.path)
	if os.IsNotExist(err) {
		return t, nil
	}
	if err != nil {
		return t, err
	}
	t.version = templateMarker(name, t.copy)
	if t.version != "" && !versionLess(version, t.version) {
		t.base, err = readSkillFile(s.dir, t.basePath)
		if os.IsNotExist(err) {
			err = nil
		} else {
			t.hasBase = err == nil
		}
	}
	return t, err
}

func (t templateCopy) notice(opt string) string {
	switch {
	case t.copy == nil:
		return ""
	case t.version == "":
		return fmt.Sprintf("%s: no template marker: base unknown, no update notices; topictree skill rebase %s%s adds them.", t.path, t.name, opt)
	case versionLess(version, t.version):
		return fmt.Sprintf("%s: base %s is newer than this topictree; upgrade to see the diff.", t.path, t.version)
	case !t.hasBase:
		return fmt.Sprintf("%s: %s is missing: base unknown, no update notices; topictree skill rebase %s%s restores the base.", t.path, t.basePath, t.name, opt)
	}
	return ""
}

func (s skillStore) templateOpt(multi bool) string {
	if multi && s.name != "" {
		return " --store " + s.name
	}
	return ""
}

func (s skillStore) printTemplateUpdates(multi bool) {
	opt := s.templateOpt(multi)
	for _, n := range templates {
		t, err := s.readTemplate(n)
		switch {
		case err != nil:
			say("%s: could not read the template copy or its base: %v.", t.path, err)
		case t.notice(opt) != "":
			say("%s", t.notice(opt))
		case t.hasBase && !bytes.Equal(t.base, t.shipped):
			say("%s: the shipped template differs from base %s; topictree skill diff %s%s compares it with your copy.", t.path, t.version, n, opt)
			t.printBaseDiff()
		}
	}
}

func (t templateCopy) printBaseDiff() {
	if t.hasBase {
		printTemplateDiff(t.basePath, t.name, t.base, t.shipped)
	}
}

func printTemplateDiff(from, name string, old, current []byte) {
	say("--- %s", from)
	say("+++ shipped %s.md", name)
	if bytes.Equal(old, current) {
		say("(no differences)")
		return
	}
	lines := hunks(lineDiff(linesOf(old), linesOf(current)))
	if len(lines) == 0 {
		say("(line endings differ)")
	}
	for _, line := range lines {
		say("%s", line)
	}
}

func cmdSkill(args []string) {
	if len(args) != 1 && len(args) != 2 || len(args) == 1 && args[0] != "list" ||
		len(args) == 2 && args[0] != "copy" && args[0] != "diff" && args[0] != "rebase" {
		die("usage: %s", skillUsage)
	}
	if len(args) == 2 && !contains(templates, args[1]) {
		die("no skill template '%s'; topictree skill list lists the templates.", args[1])
	}
	st.setup()
	write := args[0] == "copy" || args[0] == "rebase"
	if write {
		st.lockOrDie()
	}
	cfg, err := skillStoreSettings(st.copy)
	if err != nil {
		die("could not read the store's skill settings: %v", err)
	}
	chosen := chooseStore()
	s := skillStore{storeEntry{chosen.name, st.copy}, cfg}
	if args[0] == "list" {
		for _, name := range templates {
			t, err := s.readTemplate(name)
			if err != nil {
				die("could not read %s: %v", t.path, err)
			}
			state := "shipped"
			if t.version != "" {
				state = "copied, base " + t.version
			} else if t.copy != nil {
				state = "copied, base unknown"
			}
			say("%s (%s): %s", name, state, skillWhen(t.shipped))
		}
		return
	}
	t, err := s.readTemplate(args[1])
	if err != nil {
		die("could not read %s: %v", t.path, err)
	}
	opt := s.templateOpt(chosen.multi)
	switch args[0] {
	case "copy":
		if t.copy != nil {
			die("%s already exists; no copy was written.", t.path)
		}
		if err := t.save(st.copy); err != nil {
			die("could not copy %s: %v", t.name, err)
		}
		say("Copied %s to %s and saved its base in %s.", t.name, t.path, t.basePath)
	case "diff", "rebase":
		if t.copy == nil {
			die("%s has no copy; run topictree skill copy %s.", t.name, t.name)
		}
		if notice := t.notice(opt); notice != "" {
			say("%s", notice)
		}
		if versionLess(version, t.version) {
			return
		}
		t.printBaseDiff()
		if args[0] == "diff" {
			printTemplateDiff(t.path, t.name, templateBody(t.name, t.copy), t.shipped)
			return
		}
		if err := t.save(st.copy); err != nil {
			die("could not rebase %s: %v", t.name, err)
		}
		say("Set the base of %s to %s.", t.path, version)
	}
	say("Run topictree checkin %s to check them in.", shellWords([]string{t.path, t.basePath}))
}

func (t templateCopy) save(root string) error {
	path, err := skillPath(root, t.path, false)
	if err != nil {
		return err
	}
	base, err := skillPath(root, t.basePath, false)
	if err != nil {
		return err
	}
	old, err := os.ReadFile(base)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(base), 0o755); err != nil {
		return err
	}
	if err := atomicfile.Write(base, t.shipped, 0o644); err != nil {
		return err
	}
	body := t.shipped
	if t.copy != nil {
		body = templateBody(t.name, t.copy)
	}
	marker := fmt.Sprintf("<!-- topictree template %s %s -->\n", t.name, version)
	if err := atomicfile.Write(path, append([]byte(marker), body...), 0o644); err != nil {
		var restore error
		if old == nil {
			restore = os.Remove(base)
		} else {
			restore = atomicfile.Write(base, old, 0o644)
		}
		if restore != nil {
			return fmt.Errorf("%w; could not restore %s: %v", err, t.basePath, restore)
		}
		return err
	}
	return nil
}
