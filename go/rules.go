package main

import (
	"bufio"
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Claude Code's setup for TopicTree, done by the program after the user's
// yes: topictree setup claude, or init's question in a terminal.
// It writes the personal skill <Claude config folder>/skills/topictree from
// the text built into this binary (go/assistant), and merges a static set of
// entries into the permissions lists of the user's settings.json. Nothing else
// in that file changes; it is backed up first. An agent never edits these
// files by hand.

//go:embed assistant/SKILL.md assistant/stops.md assistant/folder.md assistant/rules.md
var assistantFS embed.FS

// assistantRules are the rules every store shares, for any agent:
// printed by topictree settings and written into the skill's description.
func assistantRules() []string {
	b, _ := assistantFS.ReadFile("assistant/rules.md")
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "- ") {
			out = append(out, strings.TrimSpace(l[2:]))
		}
	}
	return out
}

// skillFiles are the skill's files as they are written, SKILL.md with the
// shared rules in its description.
func skillFiles() map[string][]byte {
	files := map[string][]byte{}
	for _, n := range []string{"SKILL.md", "stops.md", "folder.md"} {
		b, _ := assistantFS.ReadFile("assistant/" + n)
		files[n] = b
	}
	var rules []string
	for i, r := range assistantRules() {
		rules = append(rules, fmt.Sprintf("(%d) %s", i+1, r))
	}
	desc := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace("Rules in every TopicTree store: " + strings.Join(rules, " "))
	files["SKILL.md"] = bytes.Replace(files["SKILL.md"], []byte("{{rules}}"), []byte(desc), 1)
	return files
}

// permissionRules are entries of Claude Code's permissions lists.
type permissionRules struct {
	Allow, Ask, Deny []string
}

// rulePath is a path in the form Claude Code matches rules against: "//" and
// the absolute path; a Windows path is first normalized to POSIX form, as the
// permissions documentation says ("C:\Users\alice" becomes "/c/Users/alice").
func rulePath(copy string) string {
	p := filepath.ToSlash(copy)
	if len(p) >= 3 && p[1] == ':' && (p[2] == '\\' || p[2] == '/') && isASCIILetter(p[0]) {
		p = "/" + strings.ToLower(p[:1]) + strings.ReplaceAll(p[2:], "\\", "/")
	}
	return "//" + strings.TrimPrefix(p, "/")
}

// rulesFor gives the entries for a store folder. They depend on its path
// alone, so a change of the store's settings needs no new setup; what a hand
// edit may not touch (records, list files, hidden files, excluded paths) is
// refused by topictree checkin and the commit check.
func rulesFor(copy string) permissionRules {
	p, k, wt := rulePath(copy), rulePath(copy+".key"), rulePath(copy+".worktrees")
	return permissionRules{
		Allow: []string{"Bash(topictree *)", "Read(" + p + "/**)", "Edit(" + p + "/**)", "Read(" + wt + "/**)", "Edit(" + wt + "/**)"},
		// topictree confirm always asks the user, in every mode that asks; so do
		// the commands that change Claude Code's settings, the saved store path
		// or commit identities: init, setup (claude and key), identity and
		// deinit.
		Ask: []string{"Bash(topictree confirm *)", "Bash(topictree init *)", "Bash(topictree setup *)", "Bash(topictree identity *)", "Bash(topictree deinit *)"},
		// The store folder's key is neither read nor edited by Claude's tools.
		Deny: []string{"Read(" + k + "/**)", "Edit(" + k + "/**)"},
	}
}

// claudeDir is Claude Code's config folder: CLAUDE_CONFIG_DIR, else ~/.claude;
// "" when neither can be named. A relative CLAUDE_CONFIG_DIR is read from the
// folder the call started in, not from the store folder a command moves into.
func claudeDir() string {
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		if !filepath.IsAbs(d) && startDir != "" {
			d = filepath.Join(startDir, d)
		}
		return d
	}
	h, err := os.UserHomeDir()
	if err != nil || h == "" {
		return ""
	}
	return filepath.Join(h, ".claude")
}

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

// stdinTerminal says whether standard input is a terminal a person types in:
// a character device that is not the null device. A variable, for a test.
var stdinTerminal = func() bool {
	fi, err := os.Stdin.Stat()
	if err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	if nf, err := os.Stat(os.DevNull); err == nil && os.SameFile(fi, nf) {
		return false
	}
	return true
}

// askClaude asks in the terminal whether to set up Claude Code too.
func askClaude(d string) bool {
	fmt.Fprintf(os.Stdout, "Set up Claude Code for TopicTree too: write the personal skill %s and add TopicTree's permission entries to %s (backed up first)? [y/N] ", filepath.Join(d, "skills", "topictree"), filepath.Join(d, "settings.json"))
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	a := strings.ToLower(strings.TrimSpace(line))
	return a == "y" || a == "yes"
}

// notSetUp is what format 3's init says when it leaves Claude Code as it is
// (never a silent skip).
const notSetUp = "Claude Code is not set up for TopicTree on this machine; topictree setup claude does it (the user approves that command)."

// initClaude3 is format 3's init on Claude Code: it sets
// it up only after the user's yes in a terminal; run by an agent (whatever its
// standard input is) or by a script it changes nothing there and says how to
// set it up, while Claude Code's config folder exists and lacks TopicTree's
// skill or its entries for this store folder.
func initClaude3(copy string) {
	d := claudeDir()
	if d == "" || !isDir(d) {
		return // no Claude Code on this machine
	}
	if skillWhole(filepath.Join(d, "skills", "topictree")) && hasRules(filepath.Join(d, "settings.json"), machineRules(copy)) && storeSkillsWhole(d) {
		return
	}
	if stdinTerminal() && !agentShell() && askClaude(d) {
		claudeSetup(d, copy, "topictree setup claude", machineRules(copy))
		return
	}
	say("%s", notSetUp)
}

// skillOurs says whether a skill folder is one topictree wrote: its VERSION
// file names topictree.
func skillOurs(dir string) bool {
	b, err := os.ReadFile(filepath.Join(dir, "VERSION"))
	return err == nil && strings.HasPrefix(string(b), "topictree ")
}

// skillWhole says whether TopicTree's skill is there as it writes it: its
// folder topictree's, and every file of it present.
func skillWhole(dir string) bool {
	if !skillOurs(dir) {
		return false
	}
	for n := range skillFiles() {
		if fi, err := os.Lstat(filepath.Join(dir, n)); err != nil || !fi.Mode().IsRegular() {
			return false
		}
	}
	return true
}

// hasRules says whether a settings file holds every entry of r.
func hasRules(path string, r permissionRules) bool {
	b, err := os.ReadFile(path)
	if err != nil || settingsShape(b) != nil {
		return false // a file the merge would refuse is not set up either
	}
	// read with the merge's own exact keys (a Permissions beside permissions is
	// not it)
	kvs, err := decodeObject(b)
	if err != nil {
		return false
	}
	pi := memberAt(kvs, "permissions")
	if pi < 0 {
		return false
	}
	perm, err := decodeObject(kvs[pi].Val)
	if err != nil {
		return false
	}
	for _, l := range []struct {
		name string
		want []string
	}{{"allow", r.Allow}, {"ask", r.Ask}, {"deny", r.Deny}} {
		have := map[string]bool{}
		if li := memberAt(perm, l.name); li >= 0 {
			var items []string
			_ = json.Unmarshal(perm[li].Val, &items)
			for _, h := range items {
				have[h] = true
			}
		}
		for _, w := range l.want {
			if !have[w] {
				return false
			}
		}
	}
	return true
}

// claudeSetup writes the personal skill and merges the entries r into the
// config folder's settings.json, saying what it did and how to undo it; again
// names the command that sets it up (for a skill folder left alone). A
// settings.json the merge cannot take is refused before the skill is written.
func claudeSetup(d, copy, again string, r permissionRules) {
	dir := filepath.Join(d, "skills", "topictree")
	f := filepath.Join(d, "settings.json")
	unlock, err := lockSettings(f)
	if err != nil {
		die("could not add TopicTree's permission entries to %s: %v. Nothing was added.", f, err)
	}
	defer unlock()
	if err := mergeable(f); err != nil {
		die("could not add TopicTree's permission entries to %s: %v. Nothing was added.", f, err)
	}
	// A skill a newer topictree wrote is kept, as the start-up refresh keeps
	// it: its rules follow that version.
	newer := ""
	if b, err := os.ReadFile(filepath.Join(dir, "VERSION")); err == nil {
		if f := strings.Fields(string(b)); len(f) >= 2 && f[0] == "topictree" && versionLess(version, f[1]) {
			newer = f[1]
		}
	}
	if newer != "" {
		say("Claude Code: kept the personal skill %s, which topictree %s wrote, newer than this topictree %s; a newer topictree writes it again.", dir, newer, version)
	} else {
		if err := writeSkill(dir, false, again); err != nil {
			die("could not write the skill %s: %v", dir, err)
		}
		say("Claude Code: wrote the personal skill %s (topictree %s); every session lists it, with the rules shared by every store.", dir, version)
	}
	writeStoreSkills(d)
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
	say("A new Claude Code session loads the skill.")
}

// writeSkill writes the skill's files into dir and its VERSION file last. A
// folder that topictree did not write (no VERSION file) is left alone; again
// names the command to run once it is moved aside.
func writeSkill(dir string, refresh bool, again string) error {
	if isDir(dir) && !skillOurs(dir) {
		return fmt.Errorf("the folder exists and topictree did not write it (it has no VERSION file naming topictree); move it aside and run %s again", again)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for n, b := range skillFiles() {
		if err := writeAtomic(filepath.Join(dir, n), b, 0o644); err != nil {
			return err
		}
	}
	return writeAtomic(filepath.Join(dir, "VERSION"), []byte("topictree "+version+"\n"), 0o644)
}

// refreshSkill rewrites the skill that topictree wrote when an older version
// wrote it, so that its rules follow the installed version; it never touches
// a newer one, nor a folder topictree did not write.
func refreshSkill() {
	d := claudeDir()
	if d == "" {
		return
	}
	dir := filepath.Join(d, "skills", "topictree")
	b, err := os.ReadFile(filepath.Join(dir, "VERSION"))
	if err != nil {
		return
	}
	f := strings.Fields(string(b))
	if len(f) < 2 || f[0] != "topictree" || !versionLess(f[1], version) {
		return
	}
	if err := writeSkill(dir, true, "topictree setup claude"); err != nil {
		fmt.Fprintf(os.Stderr, "note: could not refresh the skill %s to topictree %s: %v\n", dir, version, err)
		return
	}
	fmt.Fprintf(os.Stderr, "note: refreshed the skill %s from topictree %s to %s.\n", dir, f[1], version)
	// The permissions setup claude wrote for the older version may lack this
	// version's ask entries; only setup claude, which the user approves, adds
	// them, so the note says so.
	if js, err := os.ReadFile(filepath.Join(d, "settings.json")); err == nil && strings.Contains(string(js), `"Bash(topictree *)"`) {
		var lack []string
		for _, a := range rulesFor("").Ask {
			if !strings.Contains(string(js), strconv.Quote(a)) {
				lack = append(lack, a)
			}
		}
		if len(lack) > 0 {
			fmt.Fprintf(os.Stderr, "note: Claude Code's permissions lack this version's ask entries (%s), so those commands run without asking the user; topictree setup claude adds them. Tell the user.\n", strings.Join(lack, ", "))
		}
	}
}

// ---- the merge into settings.json

// jsonKV is one member of a JSON object, its value kept as written.
type jsonKV struct {
	Key string
	Val json.RawMessage
}

// decodeObject reads a JSON object's members in their order.
func decodeObject(b []byte) ([]jsonKV, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	t, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := t.(json.Delim); !ok || d != '{' {
		return nil, fmt.Errorf("not a JSON object")
	}
	var out []jsonKV
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, err
		}
		k, ok := t.(string)
		if !ok {
			return nil, fmt.Errorf("a key that is not a string")
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		out = append(out, jsonKV{k, v})
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("text after the object")
	}
	return out, nil
}

func encodeObject(kvs []jsonKV) []byte {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, kv := range kvs {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(jsonText(kv.Key))
		b.WriteByte(':')
		b.Write(kv.Val)
	}
	b.WriteByte('}')
	return b.Bytes()
}

func memberAt(kvs []jsonKV, key string) int {
	for i, kv := range kvs {
		if kv.Key == key {
			return i
		}
	}
	return -1
}

// newBackup writes b to base, or to base-2, base-3, … where a file (or a
// link) is there already, creating the file exclusively so that two calls
// never take one name.
func newBackup(base string, b []byte, mode os.FileMode) (string, error) {
	for n := 1; n < 1000; n++ {
		p := base
		if n > 1 {
			p = base + "-" + strconv.Itoa(n)
		}
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if os.IsExist(err) {
			continue
		} else if err != nil {
			return "", err
		}
		_, err = f.Write(b)
		if err == nil {
			err = f.Sync()
		}
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			_ = os.Remove(p) // no half a backup under its name
			return "", err
		}
		return p, nil
	}
	return "", fmt.Errorf("999 backups of %s are there already", base)
}

// mergeable says whether mergeSettings can take a settings file as it is: a
// missing or empty file, or one settingsShape accepts.
func mergeable(path string) error {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	return settingsShape(b)
}

// settingsShape checks a settings file before anything is written: a JSON
// object whose permissions, when there, is an object whose allow, ask and deny
// are lists, none of these written twice, since a reader that takes the last
// of two would not see the entries merged into the first;
// other members written twice are kept as they are.
func settingsShape(b []byte) error {
	if len(bytes.TrimSpace(b)) == 0 {
		return nil
	}
	kvs, err := decodeObject(b)
	if err != nil {
		return fmt.Errorf("it is not a JSON object (%v)", err)
	}
	if twice(kvs, "permissions") {
		return fmt.Errorf("it holds the member permissions twice")
	}
	pi := memberAt(kvs, "permissions")
	if pi < 0 {
		return nil
	}
	perm, err := decodeObject(kvs[pi].Val)
	if err != nil {
		return fmt.Errorf("its permissions is not a JSON object (%v)", err)
	}
	for _, l := range []string{"allow", "ask", "deny"} {
		if twice(perm, l) {
			return fmt.Errorf("its permissions holds the member %s twice", l)
		}
	}
	for _, l := range []string{"allow", "ask", "deny"} {
		if li := memberAt(perm, l); li >= 0 {
			var items []json.RawMessage
			if err := json.Unmarshal(perm[li].Val, &items); err != nil {
				return fmt.Errorf("its permissions.%s is not a list (%v)", l, err)
			}
		}
	}
	return nil
}

// twice says whether an object holds the member key more than once.
func twice(kvs []jsonKV, key string) bool {
	n := 0
	for _, kv := range kvs {
		if kv.Key == key {
			n++
		}
	}
	return n > 1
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

// lockSettings is one merge into a settings file at a time, whoever runs it:
// a lock file beside that file, which every caller that names the file finds,
// removed again when the merge is done.
func lockSettings(path string) (func(), error) {
	return lockBesideGone(path + ".topictree-lock")
}

// mergeSettingsLocked is mergeSettings under the lock lockSettings holds.
func mergeSettingsLocked(path string, r permissionRules) (added []string, backup string, err error) {
	return editSettingsLocked(path, r, false)
}

// editSettingsLocked adds the entries r to the lists, or, with drop, takes
// them out, under the lock; it returns what it added or took out
// ("allow: …"), and the backup of the file as it was. A file that is not
// there takes nothing out.
func editSettingsLocked(path string, r permissionRules, drop bool) (added []string, backup string, err error) {
	orig, rerr := os.ReadFile(path)
	if drop && os.IsNotExist(rerr) {
		return nil, "", nil
	}
	existed := rerr == nil
	if rerr != nil && !os.IsNotExist(rerr) {
		return nil, "", rerr
	}
	if existed {
		if err := settingsShape(orig); err != nil {
			return nil, "", err
		}
	}
	var kvs []jsonKV
	if existed && len(bytes.TrimSpace(orig)) > 0 {
		if kvs, err = decodeObject(orig); err != nil {
			return nil, "", fmt.Errorf("it is not a JSON object (%v)", err)
		}
	}
	pi := memberAt(kvs, "permissions")
	var perm []jsonKV
	if pi >= 0 {
		if perm, err = decodeObject(kvs[pi].Val); err != nil {
			return nil, "", fmt.Errorf("its permissions is not a JSON object (%v)", err)
		}
	}
	for _, l := range []struct {
		name string
		want []string
	}{{"allow", r.Allow}, {"ask", r.Ask}, {"deny", r.Deny}} {
		li := memberAt(perm, l.name)
		var items []json.RawMessage
		if li >= 0 {
			if err := json.Unmarshal(perm[li].Val, &items); err != nil {
				return nil, "", fmt.Errorf("its permissions.%s is not a list (%v)", l.name, err)
			}
		}
		have := map[string]bool{}
		for _, it := range items {
			var s string
			if json.Unmarshal(it, &s) == nil {
				have[s] = true
			}
		}
		n := len(added)
		if drop {
			gone := map[string]bool{}
			for _, w := range l.want {
				gone[w] = true
			}
			var kept []json.RawMessage
			for _, it := range items {
				var s string
				if json.Unmarshal(it, &s) == nil && gone[s] {
					added = append(added, l.name+": "+s)
					gone[s] = false // a second copy of an entry stays as written
					continue
				}
				kept = append(kept, it)
			}
			items = kept
		}
		for _, w := range l.want {
			if !drop && !have[w] {
				items = append(items, json.RawMessage(jsonText(w)))
				added = append(added, l.name+": "+w)
				have[w] = true
			}
		}
		if len(added) == n {
			continue
		}
		var b bytes.Buffer
		b.WriteByte('[')
		for i, it := range items {
			if i > 0 {
				b.WriteByte(',')
			}
			b.Write(it)
		}
		b.WriteByte(']')
		if li >= 0 {
			perm[li].Val = b.Bytes()
		} else {
			perm = append(perm, jsonKV{l.name, b.Bytes()})
		}
	}
	if len(added) == 0 {
		return nil, "", nil
	}
	if pi >= 0 {
		kvs[pi].Val = encodeObject(perm)
	} else {
		kvs = append(kvs, jsonKV{"permissions", encodeObject(perm)})
	}
	var out bytes.Buffer
	if err := json.Indent(&out, encodeObject(kvs), "", "  "); err != nil {
		return nil, "", err
	}
	out.WriteByte('\n')
	mode := os.FileMode(0o644)
	if existed {
		if fi, err := os.Stat(path); err == nil {
			mode = fi.Mode().Perm()
		}
		now, _ := clock()
		// A backup already there (a setup in the same second), or a link at its
		// name, is never replaced: the name is taken by creating the file.
		if backup, err = newBackup(path+".topictree-backup-"+now.Format("20060102-150405"), orig, mode); err != nil {
			return nil, "", fmt.Errorf("could not back it up (%v)", err)
		}
	} else if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, "", err
	}
	if err := writeAtomic(path, out.Bytes(), mode); err != nil {
		return nil, backup, err
	}
	return added, backup, nil
}

// jsonString quotes s as a JSON string, escaping only quote marks,
// backslashes and control characters (cmdcheck and sync print with it).
func jsonString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 0x20:
			fmt.Fprintf(&b, "\\u%04x", r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
