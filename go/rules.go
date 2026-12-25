package main

import (
	"topictree/internal/atomicfile"
	"topictree/internal/filelock"
	"topictree/internal/userconf"

	"bufio"
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

//go:embed assistant/core/*.md assistant/templates/*.md
var assistantFS embed.FS

// assistantRules are the rules every store shares, for any agent:
// printed by topictree settings and listed in the skill's body.
func assistantRules() []string {
	b, _ := assistantFS.ReadFile("assistant/core/rules.md")
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "- ") {
			out = append(out, strings.TrimSpace(l[2:]))
		}
	}
	return out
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

// folderUsable says whether a store folder can name entries: an absolute path,
// or one written from the root as Go's tests do on Windows. A relative one
// would name the folder of whatever Claude Code runs in, so it gets none.
func folderUsable(p string) bool {
	return p != "" && (filepath.IsAbs(p) || strings.HasPrefix(filepath.ToSlash(p), "/"))
}

// rulesFor gives the entries for a store folder and the shared entries.
// A folder that is not usable gets no entries of its own: the program's entry
// and the shared ones are given always.
// A change of the store's settings needs no new setup. The checkin and
// commit checks enforce the store's editing rules.
func rulesFor(copy string) permissionRules {
	r := permissionRules{Allow: []string{"Bash(topictree *)"}}
	if folderUsable(copy) {
		p, k, wt := rulePath(copy), rulePath(copy+".key"), rulePath(copy+".worktrees")
		r.Allow = append(r.Allow, "Read("+p+"/**)", "Edit("+p+"/**)", "Read("+wt+"/**)", "Edit("+wt+"/**)")
		// The store folder's key is neither read nor edited by Claude's tools;
		// nor are the store's git folder (its configuration, hooks,
		// confirmations and scan results) and the .git file of each worktree.
		r.Deny = []string{"Read(" + k + "/**)", "Edit(" + k + "/**)", "Edit(" + p + "/.git/**)", "Edit(" + wt + "/*/.git)"}
	}
	s := sharedRules()
	r.Ask = append(r.Ask, s.Ask...)
	r.Deny = append(r.Deny, s.Deny...)
	return r
}

// sharedRules are the entries every store shares: they stay until the last
// store goes. topictree confirm always asks the user, in every mode that
// asks; so do the commands that change Claude Code's settings, the saved
// store path or commit identities: init, setup (claude and key), identity and
// deinit. Edits of the local commands file, of TopicTree's config file and of
// chat.yaml (whose run: names a program chat starts) ask too, and Claude
// Code's editing tools never edit the machine proposals folder in the config
// folder, the program file, or the links of tt and the stores' short
// commands. upgrade --finish asks as setup does, since it can run setup claude;
// its token file in the config folder is neither read nor edited by Claude
// Code's tools. Like the deny of the proposals folder, these entries cover
// Claude Code's own tools, not a shell command that writes the file.
func sharedRules() permissionRules {
	r := permissionRules{
		Ask: []string{"Bash(topictree confirm *)", "Bash(topictree init *)", "Bash(topictree setup *)", "Bash(topictree identity *)", "Bash(topictree deinit *)", "Bash(topictree upgrade --finish)", "Bash(topictree upgrade --finish *)"},
	}
	if file := localCommandsFile(); file != "" {
		if path, err := filepath.Abs(file); err == nil {
			r.Ask = append(r.Ask, "Edit("+rulePath(path)+")")
		}
	}
	if config := userconf.Path(); config != "" {
		if path, err := filepath.Abs(config); err == nil {
			r.Ask = append(r.Ask, "Edit("+rulePath(path)+")")
			if chat, err := chatConfigPath(); err == nil {
				if cp, err := filepath.Abs(chat); err == nil {
					r.Ask = append(r.Ask, "Edit("+rulePath(cp)+")")
				}
			}
			r.Deny = append(r.Deny, "Edit("+rulePath(filepath.Dir(path))+"/proposals/**)")
			tok := rulePath(filepath.Join(filepath.Dir(path), finishTokenName))
			r.Deny = append(r.Deny, "Read("+tok+")", "Edit("+tok+")")
		}
	}
	// The program file and the short commands' links: what runs as topictree
	if prog := programFile(); prog != "" {
		r.Deny = append(r.Deny, "Edit("+rulePath(prog)+")")
	}
	if linkDir() != "" {
		for _, w := range shortCmdWords() {
			// a file there that is not topictree (a user's own script under
			// a kept word) stays the user's to edit
			if _, err := os.Lstat(cmdFile(w)); err == nil && !isOurs(cmdFile(w)) && !isTopicTreeBinary(cmdFile(w)) {
				continue
			}
			if f, err := filepath.Abs(cmdFile(w)); err == nil {
				r.Deny = append(r.Deny, "Edit("+rulePath(f)+")")
			}
		}
	}
	return r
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
	fmt.Fprintf(std.out, "Set up Claude Code for TopicTree too: write the personal skill %s and add TopicTree's permission entries to %s (backed up first)? [y/N] ", filepath.Join(d, "skills", "topictree"), filepath.Join(d, "settings.json"))
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	a := strings.ToLower(strings.TrimSpace(line))
	return a == "y" || a == "yes"
}

// notSetUp is what format 3's init says when Claude Code holds nothing of
// TopicTree's: no permission entry and no skill it wrote (never a silent
// skip).
const notSetUp = "Claude Code is not set up for TopicTree on this machine; topictree setup claude does it (the user approves that command)."

// What init says, by what it found in Claude Code's folder: entries missing,
// only the skills differing, the settings file unreadable.
const (
	claudeLacksEntries = "Claude Code lacks %d of TopicTree's permission entries; topictree setup claude adds them (the user approves that command)."
	claudeSkillsDiffer = "TopicTree's skills in Claude Code differ from the store files or this program; topictree setup claude updates them (the user approves that command)."
	claudeUnreadable   = "Claude Code: could not read TopicTree's permission entries in %s (%v); once the user has mended it, topictree setup claude adds them (the user approves that command)."
)

// initClaude3 is format 3's init on Claude Code, while its config folder
// exists. It judges the settings file and takes the first state that holds: a
// file that cannot be read or judged (nobody is asked, as setup would stop on
// it); nothing set up; entries missing, with how many; only the skills
// differing. A person's terminal is asked before the last three, and a yes runs
// the setup; run by an agent (whatever its standard input is) or by a script,
// or after a no, it changes nothing and prints the sentence of the state found.
// When the skills differ, it then names, with setup's own message, each skill
// folder setup leaves as it is. When only such folders are left, it names them
// without a question; a folder a newer topictree wrote is not named at all.
func initClaude3(copy string) {
	d := claudeDir()
	if d == "" || !isDir(d) {
		return // no Claude Code on this machine
	}
	stores := skillStores(copy)
	j := judgeClaude(copy)
	var sentence string
	var plan skillLayout
	var kept []keptSkill // folders setup leaves as they are; a newer topictree's are not said
	switch {
	case j.unknown:
		// setup would stop on that file: nobody is asked
		say("%s", fmt.Sprintf(claudeUnreadable, j.file, j.why))
		return
	case !j.anyEntry && !hasWrittenSkill(d):
		sentence = notSetUp
	case j.missing > 0:
		sentence = fmt.Sprintf(claudeLacksEntries, j.missing)
	default:
		p, err := planSkills(stores)
		update := true
		if err == nil {
			plan = p
			var all []keptSkill
			update, all = skillsState(d, plan)
			for _, k := range all {
				if !k.newer() {
					kept = append(kept, k)
				}
			}
		}
		if !update {
			// setup would only leave them as they are: nobody is asked
			sayKeptSkills(d, plan, kept)
			return
		}
		sentence = claudeSkillsDiffer
	}
	if stdinTerminal() && !agentShell() && askClaude(d) {
		claudeSetup(d, stores, machineRules(copy), "")
		return
	}
	say("%s", sentence)
	sayKeptSkills(d, plan, kept)
}

func previewSettings(path string, r permissionRules) ([]string, error) {
	if err := settingsNotFile(path); err != nil {
		return nil, err
	}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		// a link may lead nowhere: setup would stop on it
		if _, err := settingsTarget(path); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	_, added, err := editPermissionEntries(b, r, false)
	return added, err
}

// claudeJudgement is what judgeClaude found in Claude Code's settings file.
type claudeJudgement struct {
	present  bool   // Claude Code's config folder exists
	unknown  bool   // the file could not be read or judged
	config   bool   // ... because TopicTree's own config file cannot be read
	why      error  // the reason, without a path; for init only
	file     string // the settings file's path; for init only
	anyEntry bool   // the file holds an entry of the list, in any of its lists
	missing  int    // every entry setup claude would add
	counted  int    // those among them that status counts
}

// judged says whether anything was judged: a Claude Code folder, a file that
// could be read, at least one TopicTree entry in it.
func (j claudeJudgement) judged() bool { return j.present && !j.unknown && j.anyEntry }

// judgeClaude reads Claude Code's settings.json and counts the permission
// entries of TopicTree's list that it lacks. The list is that of the stores
// saved and, when copy is not empty, of that store folder; with neither,
// nothing is judged. The entries that depend on who runs it (the program
// file's deny, the short commands' links and their asks) are counted only
// when topictree on PATH is this program; a missing allow never counts. It
// takes no lock, writes nothing and cannot stop the command.
func judgeClaude(copy string) (j claudeJudgement) {
	defer func() {
		if recover() != nil {
			j = claudeJudgement{present: true, unknown: true, why: errors.New("an unexpected failure"), file: j.file}
		}
	}()
	d := claudeDir()
	if d == "" || !isDir(d) {
		return j
	}
	j.present = true
	j.file = filepath.Join(d, "settings.json")
	if copy == "" {
		if _, err := userconf.LoadStrict(); err != nil {
			j.unknown, j.config, j.why = true, true, err // the stores saved cannot be told
			return j
		}
		stores, _ := registry()
		if len(stores) == 0 {
			j.file = ""
			return j
		}
		copy = stores[0].dir
	}
	var b []byte
	err := settingsNotFile(j.file)
	if err == nil {
		b, err = os.ReadFile(j.file)
	}
	if errors.Is(err, fs.ErrNotExist) {
		// a link may lead nowhere: setup would stop on it
		_, err = settingsTarget(j.file)
	}
	if err != nil {
		var pe *fs.PathError
		if errors.As(err, &pe) {
			err = pe.Err
		}
		j.unknown, j.why = true, err
		return j
	}
	r := machineRules(copy)
	_, added, err := editPermissionEntries(b, r, false)
	if err != nil {
		j.unknown, j.why = true, err
		return j
	}
	all := append(append(append([]string(nil), r.Allow...), r.Ask...), r.Deny...)
	_, there, err := editPermissionEntries(b, permissionRules{all, all, all}, true)
	if err != nil {
		j.unknown, j.why = true, err
		return j
	}
	j.anyEntry = len(there) > 0
	j.missing = len(added)
	byCaller := map[string]bool{}
	if path, err := exec.LookPath("topictree"); err != nil || !isOurs(path) {
		if prog := programFile(); prog != "" {
			byCaller["deny: Edit("+rulePath(prog)+")"] = true
		}
		for _, w := range shortCmdWords() {
			if f, err := filepath.Abs(cmdFile(w)); err == nil {
				byCaller["deny: Edit("+rulePath(f)+")"] = true
			}
			e := shortCmdEntries(w)
			for _, a := range e.Ask {
				byCaller["ask: "+a] = true
			}
		}
	}
	for _, a := range added {
		if !strings.HasPrefix(a, "allow: ") && !byCaller[a] {
			j.counted++
		}
	}
	return j
}

// claudeWaitingNote adds the line about Claude Code's permission entries to a
// status report: the entries are unknown when the settings file cannot be read
// or judged, and missing when the file holds TopicTree entries and lacks some
// the report counts. The judgement is over the saved stores, so a status that
// then refuses a store still prints it.
func claudeWaitingNote(report *statusReport) {
	j := judgeClaude("")
	switch {
	case j.present && j.unknown:
		if j.config {
			report.statusLine(statusWaiting, groupSetUp, "%s", "Claude Code's permission entries for TopicTree: unknown (TopicTree's config file cannot be read)")
			break
		}
		report.statusLine(statusWaiting, groupSetUp, "%s", "Claude Code's permission entries for TopicTree: unknown (topictree setup claude --check says why)")
	case j.judged() && j.counted > 0:
		report.statusLine(statusWaiting, groupSetUp, "%s", fmt.Sprintf("Claude Code lacks %d of the denials and prompts TopicTree relies on; topictree setup claude adds them (the user approves that command).", j.counted))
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
	if err := settingsNotFile(path); err != nil {
		return err
	}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		_, err = settingsTarget(path)
		return err
	} else if err != nil {
		return err
	}
	return settingsShape(b)
}

// sameSettingsFile is os.SameFile; a test replaces it.
var sameSettingsFile = os.SameFile

// maxLinkSteps bounds the links settingsTarget follows; more is a loop.
const maxLinkSteps = 40

// settingsTarget is the file a write to the settings file at path goes to: the
// path itself when it is no link, else the end of the whole chain of links
// (a relative link is taken from the folder of the link that holds it), so
// that every link stays a link. The end may be missing, when its folder is
// there. A loop of links gives the error that reading the file gives.
func settingsTarget(path string) (string, error) {
	cur := path
	for steps := 0; ; steps++ {
		fi, err := os.Lstat(cur)
		switch {
		case err != nil && os.IsNotExist(err):
			if cur == path {
				return path, nil
			}
			st, serr := os.Stat(filepath.Dir(cur))
			if serr != nil && !errors.Is(serr, fs.ErrNotExist) {
				return "", serr
			}
			if serr != nil || !st.IsDir() {
				return "", fmt.Errorf("it is a link to %s, whose folder is not there", cur)
			}
			return cur, nil
		case err != nil:
			return "", err
		case fi.Mode()&os.ModeSymlink == 0:
			return cur, nil
		}
		if steps >= maxLinkSteps {
			if _, rerr := os.ReadFile(path); rerr != nil {
				return "", rerr
			}
			return "", &fs.PathError{Op: "open", Path: path, Err: syscall.ELOOP}
		}
		to, err := os.Readlink(cur)
		if err != nil {
			return "", err
		}
		if cur, err = linkEnd(cur, to); err != nil {
			return "", err
		}
	}
}

// linkEnd is where the link at from, whose text is to, leads, worked out as
// the system does: the folder part of the text is resolved with the links on
// its way (a ".." after a linked folder goes to the folder's real parent), the
// folder holding the link counting too. A folder that is not there gives the
// error naming the target.
func linkEnd(from, to string) (string, error) {
	rel := !filepath.IsAbs(to)
	var real string
	if rel {
		held, _ := filepath.Split(from)
		if held == "" {
			held = "."
		}
		var err error
		if real, err = filepath.EvalSymlinks(held); err != nil {
			return "", err
		}
		// A text rooted without a drive (Windows) is the holder's drive's.
		to = withVolume(to, filepath.VolumeName(real))
		rel = !filepath.IsAbs(to)
	}
	folder, name := filepath.Split(to)
	if rel {
		folder = real + string(filepath.Separator) + folder
	}
	if name == "" || name == "." || name == ".." {
		return filepath.EvalSymlinks(folder + name)
	}
	if folder == "" {
		folder = "."
	}
	dir, err := filepath.EvalSymlinks(folder)
	if errors.Is(err, fs.ErrNotExist) {
		// The path as the system looks for it, its ".." not taken out by text.
		return "", fmt.Errorf("it is a link to %s, whose folder is not there", folder+name)
	} else if err != nil {
		return "", err
	}
	return filepath.Join(dir, name), nil
}

// withVolume puts the volume vol (a drive such as "C:", or "") in front of a
// link text that starts with a separator and has no volume of its own: on
// Windows such a text leads to the drive of the folder holding the link.
func withVolume(to, vol string) string {
	if vol == "" || to == "" || filepath.VolumeName(to) != "" || (to[0] != '/' && to[0] != filepath.Separator) {
		return to
	}
	return vol + to
}

// settingsNotFile refuses a settings file that is a link to something that is
// neither a regular file nor a folder (a device, a pipe): it is looked at, not
// opened, since reading a pipe waits for ever. A folder is left to the read,
// which gives its error.
func settingsNotFile(path string) error {
	if fi, err := os.Lstat(path); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		return nil
	}
	st, err := os.Stat(path)
	if err != nil || st.Mode().IsRegular() || st.IsDir() {
		return nil
	}
	t, err := settingsTarget(path)
	if err != nil {
		return err
	}
	return fmt.Errorf("it is a link to %s, which is not a file", t)
}

// linkedTo is the file a write to the settings file at path went to, when
// that is not the path itself, else "".
func linkedTo(path string) string {
	if t, err := settingsTarget(path); err == nil && t != path {
		return t
	}
	return ""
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

// lockSettings is one merge into a settings file at a time, whoever runs it:
// a lock file beside that file, which every caller that names the file finds,
// removed again when the merge is done.
func lockSettings(path string) (func(), error) {
	return filelock.BesideGone(path + ".topictree-lock")
}

// mergeSettingsLocked adds the entries a settings file lacks to its
// permissions lists, keeping every other member and the members' order; the
// caller holds the lock lockSettings takes. It returns the entries added
// ("allow: …") and the backup it made of the file as it was.
func mergeSettingsLocked(path string, r permissionRules) (added []string, backup string, err error) {
	return editSettingsLocked(path, r, false)
}

// editSettingsLocked adds the entries r to the lists, or, with drop, takes
// them out, under the lock; it returns what it added or took out
// ("allow: …"), and the backup of the file as it was. A file that is not
// there takes nothing out.
func editSettingsLocked(path string, r permissionRules, drop bool) (added []string, backup string, err error) {
	if err := settingsNotFile(path); err != nil {
		return nil, "", err
	}
	orig, rerr := os.ReadFile(path)
	if drop && os.IsNotExist(rerr) {
		return nil, "", nil
	}
	existed := rerr == nil
	if rerr != nil && !os.IsNotExist(rerr) {
		return nil, "", rerr
	}
	kvs, added, err := editPermissionEntries(orig, r, drop)
	if err != nil || len(added) == 0 {
		return nil, "", err
	}
	target, err := settingsTarget(path)
	if err != nil {
		return nil, "", err
	}
	if target != path {
		// What was read must be what is written over: the file reading the
		// path opens is the target.
		if st, serr := os.Stat(path); serr == nil {
			if tt, terr := os.Stat(target); terr != nil || !sameSettingsFile(st, tt) {
				return nil, "", errors.New("it is a link, and the file it leads to could not be told; nothing was written")
			}
		}
	}
	var out bytes.Buffer
	if err := json.Indent(&out, encodeObject(kvs), "", "  "); err != nil {
		return nil, "", err
	}
	out.WriteByte('\n')
	mode := os.FileMode(0o644)
	if existed {
		if fi, err := os.Stat(target); err == nil {
			mode = fi.Mode().Perm()
		}
		now, _ := clock()
		// A backup already there (a setup in the same second), or a link at its
		// name, is never replaced: the name is taken by creating the file.
		if backup, err = newBackup(path+".topictree-backup-"+now.Format("20060102-150405"), orig, mode); err != nil {
			return nil, "", fmt.Errorf("could not back it up (%v)", err)
		}
	} else if target == path {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, "", err
		}
	}
	// Write fails only before its rename, so the target is as it was when it
	// does: the backup of a file nothing changed is then removed, so that none
	// is left that no message names. One that cannot be removed is returned
	// with the error, for the caller to name.
	if err := atomicfile.Write(target, out.Bytes(), mode); err != nil {
		if backup != "" && os.Remove(backup) == nil {
			backup = ""
		}
		return nil, backup, err
	}
	return added, backup, nil
}

// editPermissionEntries computes the settings edit for both previews and writes.
func editPermissionEntries(orig []byte, r permissionRules, drop bool) (kvs []jsonKV, added []string, err error) {
	if err := settingsShape(orig); err != nil {
		return nil, nil, err
	}
	if len(bytes.TrimSpace(orig)) > 0 {
		if kvs, err = decodeObject(orig); err != nil {
			return nil, nil, fmt.Errorf("it is not a JSON object (%v)", err)
		}
	}
	pi := memberAt(kvs, "permissions")
	var perm []jsonKV
	if pi >= 0 {
		if perm, err = decodeObject(kvs[pi].Val); err != nil {
			return nil, nil, fmt.Errorf("its permissions is not a JSON object (%v)", err)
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
				return nil, nil, fmt.Errorf("its permissions.%s is not a list (%v)", l.name, err)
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
		return kvs, nil, nil
	}
	if pi >= 0 {
		kvs[pi].Val = encodeObject(perm)
	} else {
		kvs = append(kvs, jsonKV{"permissions", encodeObject(perm)})
	}
	return kvs, added, nil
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

// sayKeptSkills prints setup's own message for each skill folder it leaves as
// it is.
func sayKeptSkills(d string, plan skillLayout, kept []keptSkill) {
	root, err := skillPath(d, "skills", true)
	if err != nil {
		return
	}
	for _, k := range kept {
		said(protectedSkillMessages(root, k.name, k.state, plan.stores))
	}
}
