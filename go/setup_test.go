package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"topictree/internal/userconf"
)

// stdoutOf runs f with standard output and standard input replaced: input is
// what f reads, and the output f printed is returned.
func stdoutOf(t *testing.T, input string, f func()) string {
	t.Helper()
	inR, inW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldIn, oldStd := os.Stdin, std
	os.Stdin, std.out, std.say = inR, outW, outW
	defer func() { os.Stdin, std = oldIn, oldStd }()
	go func() { _, _ = io.WriteString(inW, input); inW.Close() }()
	done := make(chan string)
	go func() { b, _ := io.ReadAll(outR); done <- string(b) }()
	f()
	outW.Close()
	return <-done
}

func testSkillStore(t *testing.T) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte("format: 3\nowners: [owner@example.invalid]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestRulesForLocalCommandsAsk(t *testing.T) {
	isolateConfig(t)
	path := localCommandsFile()
	if !filepath.IsAbs(path) {
		t.Fatalf("local commands path is relative: %q", path)
	}
	want := "Edit(" + rulePath(path) + ")"
	r := rulesFor(t.TempDir())
	if !slices.Contains(r.Ask, want) {
		t.Errorf("ask entries %q do not include %q", r.Ask, want)
	}
	for _, list := range [][]string{r.Allow, r.Ask, r.Deny} {
		if slices.Contains(list, "Write("+rulePath(path)+")") {
			t.Errorf("unexpected Write entry for %q in %q", path, list)
		}
	}
}

func TestSetupCheckNamesLocalCommandsEntry(t *testing.T) {
	store := testSkillStore(t)
	keepCommandSelection(t)
	t.Setenv(storeDirEnv, "")
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	if _, err := userconf.Update(func(f *userconf.File) error {
		f.PutStore(userconf.Store{Name: "main", Folder: store})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	want := "  ask: Edit(" + rulePath(localCommandsFile()) + ")\n"
	out := captureCommandOutput(t, "setup", "claude", "--check")
	if strings.Count(out, want) != 1 {
		t.Errorf("setup --check did not report %q once:\n%s", want, out)
	}
	for _, path := range []string{filepath.Join(dir, "settings.json"), localCommandsFile()} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("setup --check: expected %s to be absent, got %v", path, err)
		}
	}
}

func TestDeinitLastStoreRemovesLocalCommandsEntry(t *testing.T) {
	isolateConfig(t)
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	path := localCommandsFile()
	const commands = "inspect:\n  about: Inspect the pages\n  run: [inspect]\n"
	writeCommandTestFile(t, path, commands)
	f := filepath.Join(dir, "settings.json")
	rule := "Edit(" + rulePath(path) + ")"
	const customRule = "Bash(inspect *)"
	shared := permissionRules{Ask: []string{rule}}
	if _, _, err := mergeSettings(f, permissionRules{Ask: []string{rule, customRule}}); err != nil {
		t.Fatal(err)
	}
	stdoutOf(t, "", func() { deinitClaude(t.TempDir(), "first", "first", false) })
	if !hasRules(f, shared) {
		t.Error("deinit removed the shared rule while a store remains")
	}
	out := stdoutOf(t, "", func() { deinitClaude(t.TempDir(), "last", "last", true) })
	if hasRules(f, shared) || !strings.Contains(out, "  ask: "+rule+"\n") {
		t.Errorf("last deinit did not remove and report %q:\n%s", rule, out)
	}
	if !hasRules(f, permissionRules{Ask: []string{customRule}}) {
		t.Error("last deinit removed the unrelated ask rule")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != commands {
		t.Errorf("last deinit changed the local commands file: %q, %v", got, err)
	}
}

// fe06: format 3's init, in a terminal on a machine
// with Claude Code's config folder, asks [y/N]; y does what topictree setup
// claude does, and N changes nothing there and says how to set it up later
// (never a silent skip).
func TestInitClaude3AsksInATerminal(t *testing.T) {
	t.Setenv("TT_TEST_NOW", "2026-11-27T01:30:00Z")
	for _, v := range agentVars {
		t.Setenv(v, "") // the user's own terminal, whatever shell runs the tests
	}
	old := stdinTerminal
	stdinTerminal = func() bool { return true }
	defer func() { stdinTerminal = old }()
	store := testSkillStore(t)
	for _, c := range []struct {
		answer string
		set    bool
	}{{"y\n", true}, {"n\n", false}, {"\n", false}} {
		d := t.TempDir()
		t.Setenv("CLAUDE_CONFIG_DIR", d)
		out := stdoutOf(t, c.answer, func() { initClaude3(store) })
		_, err := os.Stat(filepath.Join(d, "settings.json"))
		switch {
		case c.set && (err != nil || !hasRules(filepath.Join(d, "settings.json"), rulesFor(store)) || !strings.Contains(out, "[y/N]")):
			t.Errorf("answer %q: the setup was not made (%v): %s", c.answer, err, out)
		case !c.set && (err == nil || !strings.Contains(out, notSetUp)):
			t.Errorf("answer %q: something was set up, or the line is missing: %s", c.answer, out)
		}
		// Once the entries are there, init asks nothing more.
		if c.set {
			if out := stdoutOf(t, "y\n", func() { initClaude3(store) }); out != "" {
				t.Errorf("a set-up folder was asked again: %q", out)
			}
		}
	}
}

// An agent's call is never asked, even with a terminal on standard input
// (run by an agent, init sets up only when the command names the setup); and a missing skill file with the entries complete is the skills differing.
func TestInitClaude3NeverAsksAnAgent(t *testing.T) {
	t.Setenv("TT_TEST_NOW", "2026-11-27T01:30:00Z")
	old := stdinTerminal
	stdinTerminal = func() bool { return true }
	defer func() { stdinTerminal = old }()
	d := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", d)
	for _, v := range agentVars {
		t.Setenv(v, "")
	}
	t.Setenv("CLAUDECODE", "1")
	store := testSkillStore(t)
	out := stdoutOf(t, "y\n", func() { initClaude3(store) })
	if strings.Contains(out, "[y/N]") || !strings.Contains(out, notSetUp) || exists(filepath.Join(d, "settings.json")) {
		t.Errorf("an agent's init asked or set up: %q", out)
	}
	t.Setenv("CLAUDECODE", "")
	_ = stdoutOf(t, "", func() { claudeSetup(d, skillStores(store), machineRules(store), "") })
	t.Setenv("CLAUDECODE", "1")
	if err := os.Remove(filepath.Join(d, "skills", "topictree", "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	if out := stdoutOf(t, "", func() { initClaude3(store) }); !strings.Contains(out, claudeSkillsDiffer) {
		t.Errorf("a skill without SKILL.md was taken as set up, or not as the skills differing: %q", out)
	}
}

// A relative CLAUDE_CONFIG_DIR is read from the folder the
// call started in, whatever folder a command has moved into since.
func TestClaudeDirRelative(t *testing.T) {
	old := startDir
	defer func() { startDir = old }()
	startDir = filepath.Join(string(filepath.Separator)+"work", "here")
	t.Setenv("CLAUDE_CONFIG_DIR", "claude")
	if d := claudeDir(); d != filepath.Join(startDir, "claude") {
		t.Errorf("claudeDir() = %s", d)
	}
}

// Calls that change the config file at once all keep their
// change (its lock).
func TestConfigConcurrent(t *testing.T) {
	isolateConfig(t)
	done := make(chan error)
	for i := 0; i < 24; i++ {
		go func(i int) {
			_, err := userconf.Update(func(f *userconf.File) error {
				f.Set("identity", "/k"+string(rune('a'+i)), "v")
				return nil
			})
			done <- err
		}(i)
	}
	for i := 0; i < 24; i++ {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if n := len(userconf.Load().Keys("identity")); n != 24 {
		t.Errorf("%d keys kept of 24", n)
	}
}

// A settings file holding a member twice is refused, and a
// backup is never replaced by the next one.
func TestMergeSettingsRefusesTwiceAndKeepsBackups(t *testing.T) {
	isolateConfig(t)
	t.Setenv("TT_TEST_NOW", "2026-11-27T01:30:00Z")
	d := t.TempDir()
	f := filepath.Join(d, "settings.json")
	r := rulesFor("/data/store")
	for _, bad := range []string{`{"permissions": {}, "permissions": {}}`, `{"permissions": {"ask": [], "ask": []}}`} {
		_ = os.WriteFile(f, []byte(bad), 0o644)
		if _, _, err := mergeSettings(f, r); err == nil || !strings.Contains(err.Error(), "twice") {
			t.Errorf("%s: %v", bad, err)
		}
		if b, _ := os.ReadFile(f); string(b) != bad {
			t.Errorf("%s was changed: %s", bad, b)
		}
	}
	// other members written twice are kept as they are
	_ = os.WriteFile(f, []byte(`{"model": "one", "model": "two"}`), 0o644)
	if _, _, err := mergeSettings(f, r); err != nil {
		t.Errorf("a member other than permissions written twice: %v", err)
	}
	var backups []string
	for _, body := range []string{`{"model": "one"}`, `{"model": "two"}`, `{"model": "three"}`} {
		_ = os.WriteFile(f, []byte(body), 0o644)
		_, b, err := mergeSettings(f, r)
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(b); string(got) != body {
			t.Errorf("backup %s holds %s, want %s", b, got, body)
		}
		backups = append(backups, b)
	}
	if backups[0] == backups[1] || backups[1] == backups[2] || !strings.HasSuffix(backups[2], "-4") { // the merge of the model written twice took the first name
		t.Errorf("backups: %v", backups)
	}
}

// As case fe41: TopicTree's own commits are told by the store's
// author.email and by the @topictree.invalid ending, in every store.
func TestOwnIdentityInEveryStore(t *testing.T) {
	withAuthor := &Settings{AuthorMail: "claude-ha@example.org"}
	for _, c := range []struct {
		mail string
		s    *Settings
		own  bool
	}{
		{"claude-ha@example.org", withAuthor, true},
		{"Claude-HA@Example.org", withAuthor, true},
		{"claude-mac@topictree.invalid", withAuthor, true},
		{"claude-ha@topictree.invalid", withAuthor, true},
		{"nas@TopicTree.invalid", nil, true},
		{"owner@example.com", withAuthor, false},
		{"agent@example.invalid", nil, false},
	} {
		if got := ownIdentity(c.mail, c.s); got != c.own {
			t.Errorf("ownIdentity(%s) = %v, want %v", c.mail, got, c.own)
		}
	}
}

// A config folder's name is used in a Claude Code session only (case
// fe34), and a hand-written bad name is not used at all.
func TestSessionName(t *testing.T) {
	isolateConfig(t)
	d := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", d)
	t.Setenv("CLAUDECODE", "")
	t.Setenv("CLAUDE_CODE_ENTRYPOINT", "")
	if _, err := userconf.Update(func(f *userconf.File) error { f.Set("identity", nameKey(d), "claude-mac"); return nil }); err != nil {
		t.Fatal(err)
	}
	if n := sessionName(); n != "" {
		t.Errorf("outside Claude Code: %q", n)
	}
	t.Setenv("CLAUDECODE", "1")
	if n := sessionName(); n != "claude-mac" {
		t.Errorf("in Claude Code: %q", n)
	}
	if _, err := userconf.Update(func(f *userconf.File) error { f.Set("identity", nameKey(d), "Claude Mac"); return nil }); err != nil {
		t.Fatal(err)
	}
	if n := sessionName(); n != "" {
		t.Errorf("a bad name was used: %q", n)
	}
}

// isolateConfig gives a test a config file of its own, on every system.
func isolateConfig(t *testing.T) string {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "Library", "Application Support"))
	t.Setenv("APPDATA", filepath.Join(home, "AppData"))
	return home
}

// The config file's lock never writes through a link, and
// a config file that cannot be read is never replaced.
func TestConfigLockAndUnreadableFile(t *testing.T) {
	isolateConfig(t)
	save := func() error {
		_, err := userconf.Update(func(f *userconf.File) error { f.Set("identity", "/k", "v"); return nil })
		return err
	}
	if _, err := userconf.Update(func(f *userconf.File) error {
		f.PutStore(userconf.Store{Name: "main", Folder: "/data/a"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f := userconf.Path()
	other := filepath.Join(filepath.Dir(f), "other")
	_ = os.WriteFile(other, []byte("keep this line\n"), 0o644)
	_ = os.Remove(f + ".lock")
	if err := os.Symlink(other, f+".lock"); err != nil {
		t.Skip("no symbolic links here")
	}
	if err := save(); err == nil {
		t.Error("a link at the lock's path was taken")
	}
	if b, _ := os.ReadFile(other); string(b) != "keep this line\n" {
		t.Errorf("the lock wrote through its link: %q", b)
	}
	_ = os.Remove(f + ".lock")
	if err := os.Link(other, f+".lock"); err == nil { // a hard link too
		if err := save(); err == nil {
			t.Error("a hard link at the lock's path was taken")
		}
		if b, _ := os.ReadFile(other); string(b) != "keep this line\n" {
			t.Errorf("the lock wrote through its hard link: %q", b)
		}
		_ = os.Remove(f + ".lock")
	}
	skipOnWindows(t, "a file is made unreadable with mode 000")
	if os.Geteuid() == 0 {
		t.Skip("root reads a file of mode 000")
	}
	_ = os.Chmod(f, 0)
	defer os.Chmod(f, 0o644)
	if err := save(); err == nil {
		t.Error("an unreadable config file was replaced")
	}
	_ = os.Chmod(f, 0o644)
	if s, _ := userconf.Load().Store("main"); s.Folder != "/data/a" {
		t.Error("the config file lost a key")
	}
}

// A name saved under another spelling of the same folder
// that holds no link is that folder's name; one saved through a link is not
// followed (the link may point elsewhere since); a folder that no longer
// exists has none.
func TestNameOfSameFolder(t *testing.T) {
	d := realFolder(t.TempDir())
	dir := filepath.Join(d, "claude")
	_ = os.Mkdir(dir, 0o755)
	other := d + string(filepath.Separator) + "." + string(filepath.Separator) + "claude"
	if ks, n := nameOf(dir, identityFile(other, "older")); n != "older" || len(ks) != 1 {
		t.Errorf("another spelling: %v %s", ks, n)
	}
	link := filepath.Join(d, "link")
	if err := os.Symlink(dir, link); err == nil {
		if ks, n := nameOf(dir, identityFile(link, "older")); n != "" || len(ks) != 0 {
			t.Errorf("a saved link was followed: %v %s", ks, n)
		}
	}
	gone := filepath.Join(d, "gone")
	if _, n := nameOf(gone, identityFile(gone, "x")); n != "" {
		t.Errorf("a missing folder kept its name %q", n)
	}
}

// Merges into one settings file at once each keep their
// entries, and each backup has a name of its own.
func TestMergeSettingsConcurrent(t *testing.T) {
	isolateConfig(t)
	t.Setenv("TT_TEST_NOW", "2026-11-27T01:30:00Z")
	f := filepath.Join(t.TempDir(), "settings.json")
	_ = os.WriteFile(f, []byte(`{"model": "opus"}`), 0o644)
	done := make(chan string)
	for i := 0; i < 12; i++ {
		go func(i int) {
			_, b, err := mergeSettings(f, rulesFor("/data/store"+strconv.Itoa(i)))
			if err != nil {
				t.Error(err)
			}
			done <- b
		}(i)
	}
	seen := map[string]bool{}
	for i := 0; i < 12; i++ {
		if b := <-done; b != "" && seen[b] {
			t.Errorf("two merges named the backup %s", b)
		} else {
			seen[b] = true
		}
	}
	got, _ := os.ReadFile(f)
	for i := 0; i < 12; i++ {
		if !strings.Contains(string(got), "Read(//data/store"+strconv.Itoa(i)+"/**)") {
			t.Errorf("the entries of store %d were lost", i)
		}
	}
}

func TestRulesDenyGitFolders(t *testing.T) {
	isolateConfig(t)
	for _, c := range []string{"/data/store", "/data/a \"quoted\" & folder"} {
		r := rulesFor(c)
		for _, want := range []string{"Edit(" + rulePath(c) + "/.git/**)", "Edit(" + rulePath(c+".worktrees") + "/*/.git)"} {
			if !slices.Contains(r.Deny, want) {
				t.Errorf("rulesFor(%q) does not deny %q: %v", c, want, r.Deny)
			}
		}
	}
}

func TestRulesConfigFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "xdg"))
	t.Setenv("APPDATA", filepath.Join(home, "AppData"))
	c := filepath.Dir(filepath.Dir(userconf.Path()))
	r := rulesFor("/data/store")
	if want := "Edit(" + rulePath(filepath.Join(c, "topictree", "config")) + ")"; !slices.Contains(r.Ask, want) {
		t.Errorf("no ask entry %q in %v", want, r.Ask)
	}
	if want := "Edit(" + rulePath(filepath.Join(c, "topictree")) + "/proposals/**)"; !slices.Contains(r.Deny, want) {
		t.Errorf("no deny entry %q in %v", want, r.Deny)
	}
}

// Where no config folder can be named, there is no config file to ask about
// and no proposals folder to deny; the Bash entries stay.
func TestSharedRulesWithoutConfigFolder(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("APPDATA", "")
	if userconf.Path() != "" {
		t.Skip("this system names a config folder without HOME")
	}
	r := sharedRules()
	for _, d := range r.Deny {
		if strings.Contains(d, "proposals") {
			t.Errorf("a proposals deny entry without a config folder: %v", r.Deny)
		}
	}
	for _, a := range r.Ask {
		if strings.HasPrefix(a, "Edit(") {
			t.Errorf("ask entry %q without a config folder", a)
		}
	}
	for _, want := range []string{"Bash(topictree confirm *)", "Bash(topictree deinit *)"} {
		if !slices.Contains(r.Ask, want) {
			t.Errorf("ask entries lack %q: %v", want, r.Ask)
		}
	}
}

// Claude Code's editing tools never edit the program file, nor the short
// commands' links: tt's and each store's, made or not.
func TestSharedRulesDenyProgramAndLinks(t *testing.T) {
	isolateConfig(t)
	links := t.TempDir()
	t.Setenv("TT_TEST_LINK_DIR", links)
	writeConfig(t, "[store \"home\"]\nfolder = /data/home\ncommand = tth\n\n[store \"work\"]\nfolder = /data/work\ncommand = ww\n")
	r := sharedRules()
	want := []string{"Edit(" + rulePath(selfPath()) + ")"}
	for _, w := range []string{"tt", "tth", "ww"} {
		want = append(want, "Edit("+rulePath(cmdFile(w))+")")
	}
	for _, w := range want {
		if !slices.Contains(r.Deny, w) {
			t.Errorf("no deny entry %q in %v", w, r.Deny)
		}
	}
	// in every store's entries, and once in the machine's
	for _, d := range []string{"/data/home", "/data/work"} {
		if one := rulesFor(d); !slices.Contains(one.Deny, want[0]) {
			t.Errorf("rulesFor(%s) lacks %q", d, want[0])
		}
	}
	// upgrade --finish asks, as setup does, for topictree and each short
	// command; its token file is neither read nor edited
	for _, a := range []string{"Bash(topictree upgrade --finish)", "Bash(topictree upgrade --finish *)", "Bash(topictree setup *)"} {
		if !slices.Contains(r.Ask, a) {
			t.Errorf("no ask entry %q in %v", a, r.Ask)
		}
	}
	for _, a := range []string{"Bash(tth upgrade --finish)", "Bash(tth upgrade --finish *)", "Bash(tth setup *)"} {
		if !slices.Contains(shortCmdEntries("tth").Ask, a) {
			t.Errorf("no ask entry %q for tth", a)
		}
	}
	tok := rulePath(filepath.Join(filepath.Dir(userconf.Path()), "upgrade-token"))
	for _, d := range []string{"Read(" + tok + ")", "Edit(" + tok + ")"} {
		if !slices.Contains(r.Deny, d) {
			t.Errorf("no deny entry %q in %v", d, r.Deny)
		}
	}
	// a user's own file under a saved word stays editable
	if err := os.WriteFile(cmdFile("ww"), []byte("#!/bin/sh\necho mine\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if d := sharedRules().Deny; slices.Contains(d, "Edit("+rulePath(cmdFile("ww"))+")") || !slices.Contains(d, "Edit("+rulePath(cmdFile("tth"))+")") {
		t.Errorf("deny entries with a user's file at ww: %v", d)
	}
	_ = os.Remove(cmdFile("ww"))
	m := machineRules("/data/home")
	for _, w := range want {
		if n := slices.Index(m.Deny, w); n < 0 || slices.Index(m.Deny[n+1:], w) >= 0 {
			t.Errorf("machine entries hold %q not once: %v", w, m.Deny)
		}
	}
	// a short command that is a file of its own beside topictree (a hard
	// link) is denied as itself; the program is topictree beside it
	bin := t.TempDir()
	prog := filepath.Join(bin, binaryName())
	if err := os.WriteFile(prog, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	short := filepath.Join(bin, filepath.Base(cmdFile("tt")))
	if err := os.Link(prog, short); err != nil {
		t.Skipf("no hard link here: %v", err)
	}
	if got := programFileOf(short); got != prog {
		t.Errorf("programFileOf(%s) = %s, want %s", short, got, prog)
	}
	if got := programFileOf(prog); got != prog {
		t.Errorf("programFileOf(%s) = %s", prog, got)
	}
	other := filepath.Join(bin, "topictree-linux-amd64")
	if err := os.WriteFile(other, []byte("y"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := programFileOf(other); got != other {
		t.Errorf("programFileOf(%s) = %s: another file of the folder", other, got)
	}
}

// deinit of a store that is not the last takes its short command's deny
// entry out with its other entries; tt's and the program's stay.
func TestDeinitTakesTheLinkDeny(t *testing.T) {
	isolateConfig(t)
	t.Setenv("TT_TEST_LINK_DIR", t.TempDir())
	cd := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cd)
	writeConfig(t, "[store \"home\"]\nfolder = /data/home\ncommand = tth\n\n[store \"work\"]\nfolder = /data/work\ncommand = ttw\n")
	f := filepath.Join(cd, "settings.json")
	if _, _, err := mergeSettings(f, machineRules("/data/home")); err != nil {
		t.Fatal(err)
	}
	stdoutOf(t, "", func() { deinitClaude("/data/work", "work", "ttw", false) })
	if hasRules(f, permissionRules{Deny: []string{"Edit(" + rulePath(cmdFile("ttw")) + ")"}}) {
		t.Error("store work's link deny stayed")
	}
	for _, keep := range []string{"Edit(" + rulePath(cmdFile("tt")) + ")", "Edit(" + rulePath(cmdFile("tth")) + ")", "Edit(" + rulePath(selfPath()) + ")"} {
		if !hasRules(f, permissionRules{Deny: []string{keep}}) {
			t.Errorf("%s was taken out", keep)
		}
	}
}

func TestDeinitKeepsSharedRules(t *testing.T) {
	isolateConfig(t)
	cd := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cd)
	f := filepath.Join(cd, "settings.json")
	one, two := "/data/one", "/data/two"
	for _, s := range []string{one, two} {
		if _, _, err := mergeSettings(f, rulesFor(s)); err != nil {
			t.Fatal(err)
		}
	}
	sh := sharedRules()
	if len(sh.Ask) == 0 || len(sh.Deny) == 0 {
		t.Fatalf("shared rules are empty: %v", sh)
	}
	stdoutOf(t, "", func() { deinitClaude(one, "one", "", false) })
	if !hasRules(f, sh) {
		t.Error("deinit removed shared rules while a store remains")
	}
	if hasRules(f, permissionRules{Deny: []string{"Edit(" + rulePath(one) + "/.git/**)"}}) {
		t.Error("the first store's git deny stayed")
	}
	if !hasRules(f, permissionRules{Deny: []string{"Edit(" + rulePath(two) + "/.git/**)"}}) {
		t.Error("the second store's git deny was removed")
	}
	stdoutOf(t, "", func() { deinitClaude(two, "two", "", true) })
	for _, a := range []string{"Bash(topictree upgrade --finish)", "Bash(topictree upgrade --finish *)"} {
		if !slices.Contains(sh.Ask, a) {
			t.Errorf("%s is no shared entry", a)
		}
	}
	if b, _ := os.ReadFile(f); strings.Contains(string(b), "upgrade --finish") || strings.Contains(string(b), "upgrade-token") {
		t.Errorf("the finish's entries stayed after the last deinit:\n%s", b)
	}
	for _, a := range append(append([]string{}, sh.Ask...), sh.Deny...) {
		if hasRules(f, permissionRules{Ask: []string{a}}) || hasRules(f, permissionRules{Deny: []string{a}}) {
			t.Errorf("shared entry %q stayed after the last deinit", a)
		}
	}
}

// A settings file with what 0.13.0 wrote gains exactly the new entries.
func TestMergeOld013Settings(t *testing.T) {
	isolateConfig(t)
	const s = "/data/store"
	p, k, wt := rulePath(s), rulePath(s+".key"), rulePath(s+".worktrees")
	old := permissionRules{
		Allow: []string{"Bash(topictree *)", "Read(" + p + "/**)", "Edit(" + p + "/**)", "Read(" + wt + "/**)", "Edit(" + wt + "/**)"},
		Ask:   []string{"Bash(topictree confirm *)", "Bash(topictree init *)", "Bash(topictree setup *)", "Bash(topictree identity *)", "Bash(topictree deinit *)", "Edit(" + rulePath(localCommandsFile()) + ")"},
		Deny:  []string{"Read(" + k + "/**)", "Edit(" + k + "/**)"},
	}
	f := filepath.Join(t.TempDir(), "settings.json")
	if _, _, err := mergeSettings(f, old); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(f)
	b = bytes.Replace(b, []byte("{"), []byte("{\"model\":\"custom\","), 1)
	_ = os.WriteFile(f, b, 0o644)
	added, _, err := mergeSettings(f, rulesFor(s))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"ask: Edit(" + rulePath(userconf.Path()) + ")",
		"ask: Edit(" + rulePath(filepath.Join(filepath.Dir(userconf.Path()), chatFile)) + ")",
		"deny: Edit(" + p + "/.git/**)",
		"deny: Edit(" + wt + "/*/.git)",
		"deny: Edit(" + rulePath(filepath.Dir(userconf.Path())) + "/proposals/**)",
		"deny: Edit(" + rulePath(selfPath()) + ")",
		"deny: Edit(" + rulePath(cmdFile(primaryCmd)) + ")",
		"ask: Bash(topictree upgrade --finish)",
		"ask: Bash(topictree upgrade --finish *)",
		"deny: Read(" + rulePath(filepath.Join(filepath.Dir(userconf.Path()), "upgrade-token")) + ")",
		"deny: Edit(" + rulePath(filepath.Join(filepath.Dir(userconf.Path()), "upgrade-token")) + ")",
	}
	slices.Sort(added)
	slices.Sort(want)
	if !slices.Equal(added, want) {
		t.Errorf("added %v, want %v", added, want)
	}
	if got, _ := os.ReadFile(f); !strings.Contains(string(got), `"model": "custom"`) && !strings.Contains(string(got), `"model":"custom"`) {
		t.Errorf("model changed: %s", got)
	}
}

// setup claude converts an old config file first and says so once.
func TestSetupClaudeConverts(t *testing.T) {
	isolateConfig(t)
	writeConfig(t, "store_dir=/data/a\n")
	out := stdoutOf(t, "", func() { convertConfig() })
	got := readConfig(t)
	if !strings.Contains(got, `[store "main"]`) {
		t.Errorf("not converted:\n%s", got)
	}
	if n := strings.Count(out, "Converted "+userconf.Path()+" to the sectioned format; the file before is kept at "); n != 1 {
		t.Errorf("conversion line printed %d times:\n%s", n, out)
	}
	if out := stdoutOf(t, "", func() { convertConfig() }); out != "" {
		t.Errorf("a second run said %q", out)
	}
}

// In a terminal, a no to the question leaves Claude Code as it is and prints
// the sentence of the state init found; a settings file setup would stop on is
// not asked about, and is named once.
func TestInitClaude3SaysWhatItFoundAfterANo(t *testing.T) {
	t.Setenv("TT_TEST_NOW", "2026-11-27T01:30:00Z")
	for _, v := range agentVars {
		t.Setenv(v, "")
	}
	old := stdinTerminal
	stdinTerminal = func() bool { return true }
	defer func() { stdinTerminal = old }()
	// a machine with several stores prints commands with --store <name>: none
	// of these sentences may
	oldStore := printStore
	printStore = "home"
	defer func() { printStore = oldStore }()
	store := testSkillStore(t)
	setUp := func(d string) {
		_ = stdoutOf(t, "", func() { claudeSetup(d, skillStores(store), machineRules(store), "") })
	}
	settings := func(d string) string { return filepath.Join(d, "settings.json") }
	for _, c := range []struct {
		name    string
		prepare func(d string) (want string) // the sentence expected
		asked   bool
	}{
		{"nothing set up", func(d string) string { return notSetUp }, true},
		{"one entry missing", func(d string) string {
			setUp(d)
			// an allow: init counts every missing entry, status only some
			(&claudeFix{settings: settings(d)}).without(t, "Bash(topictree *)")
			return fmt.Sprintf(claudeLacksEntries, 1)
		}, true},
		{"a skill folder and an empty settings file", func(d string) string {
			setUp(d)
			if err := os.WriteFile(settings(d), []byte("{}"), 0o600); err != nil {
				t.Fatal(err)
			}
			// every entry is missing: the "lacks" sentence, never the one for nothing
			n := judgeClaude(store).missing
			if n <= 1 {
				t.Fatalf("an empty file lacks %d entries", n)
			}
			return fmt.Sprintf(claudeLacksEntries, n)
		}, true},
		{"only the skills differ", func(d string) string {
			setUp(d)
			if err := os.Remove(filepath.Join(d, "skills", "topictree", "SKILL.md")); err != nil {
				t.Fatal(err)
			}
			return claudeSkillsDiffer
		}, true},
		{"a store whose skills cannot be planned, every entry there", func(d string) string {
			// skills/SKILL.md is a reserved name: the plan fails, so the skills
			// are not known to be the same
			if err := os.MkdirAll(filepath.Join(store, "skills"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(store, "skills", "SKILL.md"), []byte("x\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, _, err := mergeSettings(settings(d), machineRules(store)); err != nil {
				t.Fatal(err)
			}
			return claudeSkillsDiffer
		}, true},
		{"a settings file that is not JSON", func(d string) string {
			if err := os.WriteFile(settings(d), []byte(`{"permissions": {"allow": [`), 0o600); err != nil {
				t.Fatal(err)
			}
			return fmt.Sprintf(claudeUnreadable, settings(d), judgeClaude(store).why)
		}, false},
	} {
		d := t.TempDir()
		t.Setenv("CLAUDE_CONFIG_DIR", d)
		want := c.prepare(d)
		out := stdoutOf(t, "n\n", func() { initClaude3(store) })
		if strings.Contains(out, "[y/N]") != c.asked {
			t.Errorf("%s: asked = %v: %q", c.name, !c.asked, out)
		}
		if !strings.Contains(out, want) {
			t.Errorf("%s: want %q in %q", c.name, want, out)
		}
		if n := strings.Count(out, settings(d)); n != 1 {
			t.Errorf("%s: the file is named %d times: %q", c.name, n, out)
		}
		if strings.Contains(out, "--store") {
			t.Errorf("%s: a sentence carries --store: %q", c.name, out)
		}
	}
}

// A conversion after a rollback names the newest copy the rollback kept, once
// and with the whole path; without one it says nothing more.
func TestConversionNamesTheRollbacksCopy(t *testing.T) {
	isolateConfig(t)
	writeConfig(t, "store_dir=/data/a\n")
	dir := filepath.Join(userconf.Dir(), "backups")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"config-before-downgrade", "config-before-downgrade-9", "config-before-downgrade-10"} {
		if err := os.WriteFile(filepath.Join(dir, n), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	out := stdoutOf(t, "", func() { convertConfig() })
	want := "A rollback left settings out of that file; the file from before it is " + filepath.Join(dir, "config-before-downgrade-10") + ": copy back by hand what you want, for example [log] usage."
	if n := strings.Count(out, want); n != 1 || strings.Count(out, "A rollback left") != 1 {
		t.Errorf("the line was printed %d times, want once:\n%s", n, out)
	}
	if !strings.HasSuffix(strings.TrimSpace(out), want) {
		t.Errorf("the line does not come right after the conversion's:\n%s", out)
	}

	isolateConfig(t)
	writeConfig(t, "store_dir=/data/a\n")
	if out := stdoutOf(t, "", func() { convertConfig() }); strings.Contains(out, "A rollback") {
		t.Errorf("no rollback, but:\n%s", out)
	}
}

// A store's folder written by hand with a slash at its end gives the entries
// of the folder without it; a relative folder gives none of its own, and the
// shared entries and the program's stay.
func TestFolderLineHandWritten(t *testing.T) {
	isolateConfig(t)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	keepCommandSelection(t)
	t.Setenv(storeDirEnv, "")
	store := testSkillStore(t)
	lists := func(folder string) (permissionRules, string, []storeEntry) {
		t.Helper()
		writeConfig(t, "[store \"main\"]\nfolder = "+folder+"\n")
		stores, _ := registry()
		return machineRules(store), captureCommandOutput(t, "setup", "claude", "--check"), stores
	}
	clean, cleanOut, _ := lists(store)
	if !slices.Contains(clean.Allow, "Read("+rulePath(store)+"/**)") {
		t.Fatalf("the clean folder's entries lack its Read entry: %v", clean.Allow)
	}
	slash, slashOut, stores := lists(store + "/")
	if !reflect.DeepEqual(clean, slash) || cleanOut != slashOut {
		t.Errorf("a folder with a slash at its end differs from the one without:\n%v\n%v\n%s\n%s", clean, slash, cleanOut, slashOut)
	}
	if len(stores) != 1 || stores[0].dir != filepath.Clean(store) {
		t.Errorf("the registry holds %v, want the cleaned folder", stores)
	}
	if got := machineRules(store + "/"); !reflect.DeepEqual(got, clean) {
		t.Errorf("machineRules with a slash at the end of its argument differs:\n%v\n%v", got, clean)
	}

	// One store whose folder is relative, given as the argument as setup
	// claude does: the program's entry and the shared ones, then the short
	// commands', each once, and nothing of the folder.
	writeConfig(t, "[store \"main\"]\nfolder = main-store\n")
	shared := sharedRules()
	rel := machineRules("main-store")
	short := func(list []string) []string {
		for _, e := range list {
			if !strings.HasPrefix(e, "Bash(") || strings.HasPrefix(e, "Bash(topictree ") {
				t.Errorf("an entry that is neither the program's nor a short command's: %q", e)
			}
		}
		return list
	}
	if len(rel.Allow) == 0 || rel.Allow[0] != "Bash(topictree *)" {
		t.Errorf("a relative folder's Allow does not start with the program's entry: %v", rel.Allow)
	}
	short(rel.Allow[1:])
	if len(rel.Ask) < len(shared.Ask) || !slices.Equal(rel.Ask[:len(shared.Ask)], shared.Ask) {
		t.Errorf("a relative folder's Ask does not start with the shared asks:\n%v\n%v", rel.Ask, shared.Ask)
	} else {
		short(rel.Ask[len(shared.Ask):])
	}
	if !slices.Equal(rel.Deny, shared.Deny) {
		t.Errorf("a relative folder's Deny is not the shared denies:\n%v\n%v", rel.Deny, shared.Deny)
	}
	for _, l := range [][]string{rel.Allow, rel.Ask, rel.Deny} {
		seen := map[string]bool{}
		for _, e := range l {
			if seen[e] || strings.Contains(e, "main-store") {
				t.Errorf("an entry twice, or with the relative folder: %q", e)
			}
			seen[e] = true
		}
	}

	// two stores, the relative one first and given as the argument: the
	// other's entries are whole (the lists differ in order only)
	writeConfig(t, "[store \"main\"]\nfolder = main-store\n[store \"two\"]\nfolder = "+store+"/\n")
	both := machineRules("main-store")
	for name, pair := range map[string][2][]string{"Allow": {both.Allow, clean.Allow}, "Ask": {both.Ask, clean.Ask}, "Deny": {both.Deny, clean.Deny}} {
		a, b := slices.Sorted(slices.Values(pair[0])), slices.Sorted(slices.Values(pair[1]))
		if !slices.Equal(a, b) {
			t.Errorf("%s with a relative store first is not the other store's:\n%v\n%v", name, a, b)
		}
		for _, e := range a {
			if strings.Contains(e, "main-store") {
				t.Errorf("%s holds the relative folder: %q", name, e)
			}
		}
	}
}

// A folder line with a slash at its end, through the commands themselves:
// setup claude writes the file the clean line writes, and nothing is missing
// afterwards in status or init; the skills record names the store without the
// slash; deinit leaves none of TopicTree's entries.
func TestFolderLineSlashThroughCommands(t *testing.T) {
	m := newUsageMachine(t)
	dir := m.store("main", nil)
	settings := filepath.Join(m.root, "claude", "settings.json")
	cfg := filepath.Join(m.configDir(), "config")
	text, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(text), "folder = "+dir+"\n") {
		t.Fatalf("the config file has no folder line %q:\n%s", dir, text)
	}
	setup := func(label string) []byte {
		t.Helper()
		if out, errOut, code := m.run("", nil, "setup", "claude"); code != 0 {
			t.Fatalf("%s: setup claude gave %d:\n%s%s", label, code, out, errOut)
		}
		b, err := os.ReadFile(settings)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	clean := setup("clean")
	if err := os.Remove(settings); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(m.root, "claude", "skills")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte(strings.Replace(string(text), "folder = "+dir+"\n", "folder = "+dir+"/\n", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	slash := setup("slash")
	if !bytes.Equal(clean, slash) {
		t.Errorf("settings.json differs with a slash at the end of the folder line:\n%s\n%s", clean, slash)
	}
	if out, errOut, code := m.run("", nil, "setup", "claude", "--check"); code != 0 || strings.Contains(out+errOut, "would add") {
		t.Errorf("setup claude --check after setup: %d\n%s%s", code, out, errOut)
	}
	out, errOut, code := m.run("", nil, "status")
	if code != 0 || strings.Contains(strings.ToLower(out+errOut), "claude") {
		t.Errorf("status says something of Claude Code after setup (exit %d):\n%s%s", code, out, errOut)
	}
	out, errOut, code = m.run("", nil, "init", "--store", "main", "--host", "nas")
	if code != 0 || strings.Contains(out+errOut, "entries") || strings.Contains(out+errOut, "skills differ") || strings.Contains(out+errOut, "not set up") {
		t.Errorf("init says entries or skills are missing (exit %d):\n%s%s", code, out, errOut)
	}
	sources, err := os.ReadFile(filepath.Join(m.root, "claude", "skills", "topictree", skillSources))
	if err != nil {
		t.Fatal(err)
	}
	var recorded map[string]skillSourceRecord
	if err := json.Unmarshal(sources, &recorded); err != nil {
		t.Fatal(err)
	}
	named := false
	for _, r := range recorded {
		if r.Store == dir {
			named = true
		} else if r.Store != "" {
			t.Errorf("the skills record names %q, want %q", r.Store, dir)
		}
	}
	if !named {
		t.Errorf("the skills record does not name the store without the slash:\n%s", sources)
	}
	if out, errOut, code := m.run("", nil, "deinit", "--store", "main"); code != 0 {
		t.Fatalf("deinit gave %d:\n%s%s", code, out, errOut)
	}
	left, err := os.ReadFile(settings)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if strings.Contains(string(left), "topictree") || strings.Contains(string(left), rulePath(dir)) {
		t.Errorf("deinit left TopicTree's entries in settings.json:\n%s", left)
	}
}

// keptSkillState puts Claude Code's shared skill folder into one of the
// states in which setup claude leaves it as it is, after a normal setup.
type keptSkillState struct {
	name    string
	prepare func(t *testing.T, dir string) // dir is skills/topictree
	want    string                         // a part of setup's own message
	waiting bool                           // else it only informs
	newer   bool                           // a newer topictree's: init says nothing
}

func keptSkillStates() []keptSkillState {
	version := func(text string) func(t *testing.T, dir string) {
		return func(t *testing.T, dir string) {
			t.Helper()
			if err := os.WriteFile(filepath.Join(dir, "VERSION"), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	noSources := func(text string) func(t *testing.T, dir string) {
		return func(t *testing.T, dir string) {
			t.Helper()
			version(text)(t, dir)
			if err := os.Remove(filepath.Join(dir, skillSources)); err != nil {
				t.Fatal(err)
			}
		}
	}
	return []keptSkillState{
		{"another program, with .sources", version("other-tool 1.0\n"), "topictree did not write it", true, false},
		{"another program, without .sources", noSources("other-tool 1.0\n"), "the hand-pinned old skill", true, false},
		{"no VERSION file", func(t *testing.T, dir string) {
			t.Helper()
			if err := os.Remove(filepath.Join(dir, "VERSION")); err != nil {
				t.Fatal(err)
			}
		}, "topictree did not write it", true, false},
		{"a link", func(t *testing.T, dir string) {
			t.Helper()
			other := filepath.Join(filepath.Dir(dir), "elsewhere")
			if err := os.Rename(dir, other); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(other, dir); err != nil {
				t.Skipf("no links here: %v", err)
			}
		}, "topictree did not write it", true, false},
		{"a newer topictree's, with .sources", version("topictree 9.9.9\n"), "which topictree 9.9.9 wrote, newer than this topictree", false, true},
		{"a newer topictree's, without .sources", noSources("topictree 9.9.9\n"), "the hand-pinned old skill", true, false},
	}
}

// keptSkillMachine sets Claude Code up for a store, then returns the folder
// of the shared skill.
func keptSkillMachine(t *testing.T) (store, claude, skill string) {
	t.Helper()
	t.Setenv("TT_TEST_NOW", "2026-11-27T01:30:00Z")
	for _, v := range agentVars {
		t.Setenv(v, "")
	}
	store = testSkillStore(t)
	claude = t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	_ = stdoutOf(t, "", func() { claudeSetup(claude, skillStores(store), machineRules(store), "") })
	return store, claude, filepath.Join(claude, "skills", sharedSkill)
}

// A skill folder that setup leaves as it is is named by setup's own message,
// not by "differs": init prints it without a question, except for a newer
// topictree's, which init does not mention; and a run of setup leaves no
// other line.
func TestInitClaude3NamesTheSkillFoldersSetupKeeps(t *testing.T) {
	old := stdinTerminal
	stdinTerminal = func() bool { return true }
	defer func() { stdinTerminal = old }()
	for _, c := range keptSkillStates() {
		t.Run(c.name, func(t *testing.T) {
			store, claude, skill := keptSkillMachine(t)
			c.prepare(t, skill)
			out := stdoutOf(t, "n\n", func() { initClaude3(store) })
			if strings.Contains(out, "[y/N]") || strings.Contains(out, "differ") {
				t.Errorf("a kept folder was asked about or said to differ: %q", out)
			}
			if c.newer {
				if out != "" {
					t.Errorf("a newer topictree's folder was mentioned: %q", out)
				}
				return
			}
			if !strings.Contains(out, c.want) || strings.Count(out, skill) < 1 {
				t.Errorf("want setup's message %q naming %s, got %q", c.want, skill, out)
			}
			if c.want == "the hand-pinned old skill" && strings.Count(out, "the hand-pinned old skill") != 1 {
				t.Errorf("the hand-pinned folder is named more than once: %q", out)
			}
			if setup := stdoutOf(t, "", func() { claudeSetup(claude, skillStores(store), machineRules(store), "") }); !strings.Contains(setup, c.want) {
				t.Errorf("setup does not say %q: %q", c.want, setup)
			}
		})
	}
}

// A kept folder and one setup would write: the question and the sentence
// come first, then the kept folder's message; a newer topictree's stays
// unsaid.
func TestInitClaude3KeptAndUpdate(t *testing.T) {
	old := stdinTerminal
	stdinTerminal = func() bool { return true }
	defer func() { stdinTerminal = old }()
	for _, c := range keptSkillStates() {
		t.Run(c.name, func(t *testing.T) {
			store, claude, skill := keptSkillMachine(t)
			c.prepare(t, skill)
			// a skill of an older layout that setup would remove
			legacy := filepath.Join(claude, "skills", sharedSkill+"-work")
			if err := os.MkdirAll(legacy, 0o755); err != nil {
				t.Fatal(err)
			}
			for f, text := range map[string]string{"SKILL.md": "old\n", "VERSION": "topictree 0.10.0\n"} {
				if err := os.WriteFile(filepath.Join(legacy, f), []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			out := stdoutOf(t, "n\n", func() { initClaude3(store) })
			if !strings.Contains(out, "[y/N]") {
				t.Errorf("an update was not asked about: %q", out)
			}
			first := strings.Index(out, claudeSkillsDiffer)
			if first < 0 {
				t.Fatalf("the sentence for an update is missing: %q", out)
			}
			rest := out[first+len(claudeSkillsDiffer):]
			if got := strings.Contains(rest, c.want); got == c.newer {
				t.Errorf("message %q after the sentence = %v: %q", c.want, got, out)
			}
		})
	}
}

// status says the same as setup for a kept folder, as waiting or only
// informing; in the notices of --json too.
func TestStatusNamesTheSkillFoldersSetupKeeps(t *testing.T) {
	for _, c := range keptSkillStates() {
		t.Run(c.name, func(t *testing.T) {
			store, _, skill := keptSkillMachine(t)
			c.prepare(t, skill)
			var lines []string
			kinds := map[statusKind]int{}
			collectSkillStatus(store, true, func(kind statusKind, notices ...string) {
				lines = append(lines, notices...)
				kinds[kind]++
			})
			text := strings.Join(lines, "\n")
			if !strings.Contains(text, c.want) || strings.Contains(text, "skills differ") {
				t.Errorf("want %q and no 'skills differ', got %q", c.want, text)
			}
			if strings.Count(text, c.want) != 1 {
				t.Errorf("%q is said more than once: %q", c.want, text)
			}
			if (kinds[statusWaiting] > 0) != c.waiting || (kinds[statusInforming] > 0) == c.waiting {
				t.Errorf("kinds = %v, waiting = %v", kinds, c.waiting)
			}
			if got := strings.Join(skillStatus(store), "\n"); got != text {
				t.Errorf("--json notices = %q, want %q", got, text)
			}
		})
	}
}

// A kept folder and one to update give both lines, and a run of setup leaves
// no line but the kept folder's.
func TestStatusKeptAndUpdate(t *testing.T) {
	store, claude, skill := keptSkillMachine(t)
	if err := os.WriteFile(filepath.Join(skill, "VERSION"), []byte("other-tool 1.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(claude, "skills", sharedSkill+"-work")
	if err := os.MkdirAll(legacy, 0o755); err != nil {
		t.Fatal(err)
	}
	for f, text := range map[string]string{"SKILL.md": "old\n", "VERSION": "topictree 0.10.0\n"} {
		if err := os.WriteFile(filepath.Join(legacy, f), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	text := strings.Join(skillStatus(store), "\n")
	if !strings.Contains(text, "topictree did not write it") || !strings.Contains(text, "skills differ") {
		t.Errorf("want both lines: %q", text)
	}
	_ = stdoutOf(t, "", func() { claudeSetup(claude, skillStores(store), machineRules(store), "") })
	text = strings.Join(skillStatus(store), "\n")
	if !strings.Contains(text, "topictree did not write it") || strings.Contains(text, "skills differ") {
		t.Errorf("after setup only the kept folder's line is left: %q", text)
	}
}

// Only the folders setup would write count as an update: a newer topictree's
// skill with an edited store file is still no update.
func TestStatusNewerSkillIsNoUpdate(t *testing.T) {
	store, _, skill := keptSkillMachine(t)
	if err := os.WriteFile(filepath.Join(skill, "VERSION"), []byte("topictree 9.9.9\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(store, "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(store, "skills", "extra.md"), []byte("when: always\n\nNote.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if text := strings.Join(skillStatus(store), "\n"); strings.Contains(text, "skills differ") {
		t.Errorf("a newer topictree's folder was counted as an update: %q", text)
	}
}

// A person's own skill with a TopicTree-like name, which setup neither
// recorded nor recognizes, is nobody's business in status and init.
func TestOwnSkillBesideSetupIsLeftAlone(t *testing.T) {
	old := stdinTerminal
	stdinTerminal = func() bool { return true }
	defer func() { stdinTerminal = old }()
	store, claude, _ := keptSkillMachine(t)
	own := filepath.Join(claude, "skills", sharedSkill+"-tools")
	if err := os.MkdirAll(own, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(own, "SKILL.md"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := skillStatus(store); len(got) != 0 {
		t.Errorf("status said %q", got)
	}
	if out := stdoutOf(t, "n\n", func() { initClaude3(store) }); out != "" {
		t.Errorf("init said %q", out)
	}
	if out := stdoutOf(t, "", func() { claudeSetup(claude, skillStores(store), machineRules(store), "") }); !strings.Contains(out, own+" as it is") {
		t.Errorf("setup's own line for it changed: %q", out)
	}
}

// A recorded folder of a store that is no longer saved, now written by
// another program, is named as kept.
func TestRecordedSkillOfAnotherProgramIsKept(t *testing.T) {
	store, claude, skill := keptSkillMachine(t)
	rec := filepath.Join(claude, "skills", sharedSkill+"-gone")
	if err := os.MkdirAll(rec, 0o755); err != nil {
		t.Fatal(err)
	}
	own := map[string]skillSourceRecord{}
	if raw, err := os.ReadFile(filepath.Join(skill, skillSources)); err == nil {
		_ = json.Unmarshal(raw, &own)
	}
	own["topictree-gone"] = skillSourceRecord{Store: "gone", Sources: map[string]string{"a": "b"}, Files: map[string]string{"VERSION": "x"}}
	raw, _ := json.Marshal(own)
	for f, text := range map[string]string{"SKILL.md": "x\n", "VERSION": "topictree 0.15.0\n"} {
		if err := os.WriteFile(filepath.Join(rec, f), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(skill, skillSources), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rec, "VERSION"), []byte("other-tool 1.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if text := strings.Join(skillStatus(store), "\n"); !strings.Contains(text, rec) || !strings.Contains(text, "did not write it") || strings.Contains(text, "skills differ") {
		t.Errorf("the recorded folder is not named as kept: %q", text)
	}
}

// twoStoreSkillMachine sets Claude Code up for two saved stores and returns
// Claude Code's folder; the shared skill and one folder for each store are
// written.
func twoStoreSkillMachine(t *testing.T) (claude string) {
	t.Helper()
	t.Setenv("TT_TEST_NOW", "2026-11-27T01:30:00Z")
	for _, v := range agentVars {
		t.Setenv(v, "")
	}
	first := testSkillStore(t)
	second := t.TempDir()
	if err := os.WriteFile(filepath.Join(second, settingsFile), []byte("format: 3\nowners: [owner@example.invalid]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeConfig(t, "[store \"home\"]\nfolder = "+first+"\n[store \"work\"]\nfolder = "+second+"\n")
	claude = t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	if _, err := runSetupClaude(t, claude); err != nil {
		t.Fatalf("the first setup: %v", err)
	}
	for _, n := range []string{"topictree", "topictree-home", "topictree-work"} {
		if !isDir(filepath.Join(claude, "skills", n)) {
			t.Fatalf("setup did not write %s", n)
		}
	}
	return claude
}

// runSetupClaude runs setup claude in this process and returns what it said;
// err is what it stopped with.
func runSetupClaude(t *testing.T, claude string) (out string, err any) {
	t.Helper()
	out = stdoutOf(t, "", func() {
		defer func() { err = recover() }()
		claudeSetup(claude, skillStores(""), machineRules(""), "")
	})
	return out, err
}

// With two stores, a shared skill folder that setup leaves as it is (or one
// moved aside) does not make setup fail on TopicTree's own files in the
// folders of the stores: setup ends well, and then only the kept folder's
// line is left, or none when it was moved aside. A file a person edited
// still stops setup and is not touched.
func TestTwoStoresSharedSkillKeptOrMovedAside(t *testing.T) {
	for _, c := range []struct {
		name    string
		prepare func(t *testing.T, claude, skill string)
		line    bool // a line about the kept folder is left
	}{
		{"a link", func(t *testing.T, claude, skill string) {
			other := filepath.Join(claude, "elsewhere")
			if err := os.Rename(skill, other); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(other, skill); err != nil {
				t.Skipf("no links here: %v", err)
			}
		}, true},
		{"hand-pinned", func(t *testing.T, claude, skill string) {
			if err := os.WriteFile(filepath.Join(skill, "VERSION"), []byte("other-tool 1.0\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(filepath.Join(skill, skillSources)); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"moved aside", func(t *testing.T, claude, skill string) {
			if err := os.Rename(skill, skill+"-aside"); err != nil {
				t.Fatal(err)
			}
		}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			claude := twoStoreSkillMachine(t)
			skill := filepath.Join(claude, "skills", sharedSkill)
			c.prepare(t, claude, skill)
			if out, err := runSetupClaude(t, claude); err != nil {
				t.Fatalf("setup stopped: %v\n%s", err, out)
			}
			text := strings.Join(skillStatus(""), "\n")
			init := stdoutOf(t, "", func() { initClaude3("") })
			for _, got := range []string{text, init} {
				if strings.Contains(got, "differ") {
					t.Errorf("a line about differing skills is left: %q", got)
				}
				if has := strings.Contains(got, "Claude Code: left"); has != c.line {
					t.Errorf("kept folder's line present = %v, want %v: %q", has, c.line, got)
				}
			}
		})
	}
	t.Run("an edited file still stops setup", func(t *testing.T) {
		claude := twoStoreSkillMachine(t)
		skill := filepath.Join(claude, "skills", sharedSkill)
		if err := os.Rename(skill, skill+"-aside"); err != nil {
			t.Fatal(err)
		}
		edited := filepath.Join(claude, "skills", sharedSkill+"-home", "SKILL.md")
		if err := os.WriteFile(edited, []byte("my own words\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := runSetupClaude(t, claude); err == nil {
			t.Fatal("setup went over a file a person edited")
		}
		if b, _ := os.ReadFile(edited); string(b) != "my own words\n" {
			t.Errorf("the edited file was touched: %q", b)
		}
	})
}

// A file in a store's skill folder that setup would write byte for byte is
// written again, but only when it is a plain file that was read: a file that
// cannot be read, or a link to a file with the same bytes, is a person's, and
// stops setup with the usual message.
func TestTwoStoresEqualLookingFileThatIsNotPlainStopsSetup(t *testing.T) {
	for _, c := range []struct {
		name    string
		prepare func(t *testing.T, file string)
	}{
		{"a file that cannot be read", func(t *testing.T, file string) {
			if runtime.GOOS == "windows" || os.Geteuid() == 0 {
				t.Skip("a mode 000 file is read here")
			}
			if err := os.Chmod(file, 0o000); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.Chmod(file, 0o644) })
		}},
		{"a link to a file with the same bytes", func(t *testing.T, file string) {
			b, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			same := filepath.Join(filepath.Dir(filepath.Dir(file)), "same-bytes")
			if err := os.WriteFile(same, b, 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(same, file); err != nil {
				t.Skipf("no links here: %v", err)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			claude := twoStoreSkillMachine(t)
			skill := filepath.Join(claude, "skills", sharedSkill)
			if err := os.Rename(skill, skill+"-aside"); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(claude, "skills", sharedSkill+"-home", "SKILL.md")
			c.prepare(t, file)
			before, _ := os.Lstat(file)
			if out, err := runSetupClaude(t, claude); err == nil || !strings.Contains(fmt.Sprint(err), "would be overwritten") {
				t.Fatalf("setup = %v, want it stopped by the usual message\n%s", err, out)
			}
			after, lerr := os.Lstat(file)
			if lerr != nil || !os.SameFile(before, after) || before.Mode() != after.Mode() {
				t.Errorf("the file was replaced (%v)", lerr)
			}
		})
	}
}

// Where a store file was edited since the last setup, a folder that lost its
// record (the shared skill moved aside) still stops setup with the usual
// message: the installed file is an older text of TopicTree's, which cannot
// be told from a person's, and nothing is overwritten.
func TestTwoStoresEditedStoreFileAfterTheSharedSkillMovedAside(t *testing.T) {
	claude := twoStoreSkillMachine(t)
	stores := skillStores("")
	if err := os.MkdirAll(filepath.Join(stores[0].dir, "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stores[0].dir, "skills", "extra.md"), []byte("when: always\n\nNote.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	skill := filepath.Join(claude, "skills", sharedSkill)
	if err := os.Rename(skill, skill+"-aside"); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(filepath.Join(claude, "skills", sharedSkill+"-"+stores[0].name, "SKILL.md"))
	_, err := runSetupClaude(t, claude)
	if err == nil || !strings.Contains(fmt.Sprint(err), "would be overwritten") {
		t.Fatalf("setup = %v, want it stopped by the usual message", err)
	}
	if after, _ := os.ReadFile(filepath.Join(claude, "skills", sharedSkill+"-"+stores[0].name, "SKILL.md")); !bytes.Equal(before, after) {
		t.Error("the installed file was changed")
	}
}

// Skills that cannot be looked at (skills is a file, not a folder) count as
// differing, and nothing is kept.
func TestSkillsStateUnreadableFolderDiffers(t *testing.T) {
	store, claude, _ := keptSkillMachine(t)
	if err := os.RemoveAll(filepath.Join(claude, "skills")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(claude, "skills"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	plan, err := planSkills(skillStores(store))
	if err != nil {
		t.Fatal(err)
	}
	if update, kept := skillsState(claude, plan); !update || len(kept) != 0 {
		t.Errorf("update = %v, kept = %v; want an update and none kept", update, kept)
	}
}
