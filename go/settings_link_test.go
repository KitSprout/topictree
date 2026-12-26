package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A linked settings.json: the entries are written where the link leads, the
// link stays a link, and the backup stands beside the link.

const linkedSettings = "{\n  \"model\": \"mine\"\n}\n"

// linkMachine is a machine with one store and Claude Code's settings.json a
// link; real is the file the chain of links ends in.
type linkMachine struct {
	*usageMachine
	settings string // the link's path
	dot      string // a folder beside the config folder, holding the files
	storeDir string
}

func newLinkMachine(t *testing.T) *linkMachine {
	t.Helper()
	m := &linkMachine{usageMachine: newUsageMachine(t)}
	m.storeDir = m.store("main", nil)
	m.settings = filepath.Join(m.root, "claude", "settings.json")
	m.dot = filepath.Join(m.root, "dot")
	if err := os.MkdirAll(m.dot, 0o755); err != nil {
		t.Fatal(err)
	}
	return m
}

func (m *linkMachine) link(to, at string) {
	m.t.Helper()
	if err := os.Symlink(to, at); err != nil {
		m.t.Skip("no symbolic links here:", err)
	}
}

func (m *linkMachine) write(path, text string) {
	m.t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		m.t.Fatal(err)
	}
}

func (m *linkMachine) read(path string) string {
	m.t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		m.t.Fatal(err)
	}
	return string(b)
}

func (m *linkMachine) isLink(path string) bool {
	fi, err := os.Lstat(path)
	return err == nil && fi.Mode()&os.ModeSymlink != 0
}

func (m *linkMachine) backups() []string {
	b, _ := filepath.Glob(m.settings + ".topictree-backup-*")
	return b
}

func (m *linkMachine) run2(args ...string) (string, int) {
	m.t.Helper()
	out, errOut, code := m.run("", nil, args...)
	return out + errOut, code
}

func linkSentence(f, target string) string {
	return f + " is a link; the file changed is " + target + ".\n"
}

func TestLinkedSettingsRelative(t *testing.T) {
	m := newLinkMachine(t)
	real := filepath.Join(m.dot, "settings.json")
	m.write(real, linkedSettings)
	m.link(filepath.Join("..", "dot", "settings.json"), m.settings)

	out, code := m.run2("setup", "claude", "--check")
	if code != 0 || strings.Contains(out, "is a link") || m.read(real) != linkedSettings || len(m.backups()) != 0 {
		t.Fatalf("--check (exit %d) wrote or said something new:\n%s", code, out)
	}
	out, code = m.run2("setup", "claude")
	if code != 0 {
		t.Fatalf("setup claude: %d\n%s", code, out)
	}
	if !m.isLink(m.settings) {
		t.Error("the link is no link after setup")
	}
	got := m.read(real)
	if !strings.Contains(got, `"model": "mine"`) || !strings.Contains(got, "Bash(topictree *)") {
		t.Errorf("the linked file does not hold the entries and the user's setting:\n%s", got)
	}
	if b := m.backups(); len(b) != 1 || m.isLink(b[0]) || m.read(b[0]) != linkedSettings {
		t.Errorf("the backup beside the link: %v", b)
	}
	if !strings.Contains(out, linkSentence(m.settings, real)) {
		t.Errorf("no sentence naming the file changed:\n%s", out)
	}
	if out, code = m.run2("setup", "claude"); code != 0 || strings.Contains(out, "is a link") {
		t.Errorf("a run that changes nothing says %q (exit %d)", out, code)
	}

	out, code = m.run2("deinit", "--store", "main")
	if code != 0 {
		t.Fatalf("deinit: %d\n%s", code, out)
	}
	if !m.isLink(m.settings) {
		t.Error("the link is no link after deinit")
	}
	if left := m.read(real); strings.Contains(left, "topictree") || !strings.Contains(left, `"model": "mine"`) {
		t.Errorf("deinit through the link left:\n%s", left)
	}
	if !strings.Contains(out, linkSentence(m.settings, real)) {
		t.Errorf("deinit names no file changed:\n%s", out)
	}
}

func TestLinkedSettingsThroughTwoLinks(t *testing.T) {
	m := newLinkMachine(t)
	real := filepath.Join(m.dot, "real.json")
	m.write(real, linkedSettings)
	mid := filepath.Join(m.dot, "mid.json")
	m.link("real.json", mid)
	m.link(mid, m.settings)
	out, code := m.run2("setup", "claude")
	if code != 0 {
		t.Fatalf("setup claude: %d\n%s", code, out)
	}
	if !m.isLink(m.settings) || !m.isLink(mid) || m.isLink(real) {
		t.Error("a link in the chain was replaced")
	}
	if !strings.Contains(m.read(real), "Bash(topictree *)") || !strings.Contains(out, linkSentence(m.settings, real)) {
		t.Errorf("the end of the chain was not written:\n%s", out)
	}
}

// The last link leads nowhere, through a middle link: the file is made at the
// end of the chain; the middle link stays.
func TestLinkedSettingsMissingEnd(t *testing.T) {
	m := newLinkMachine(t)
	real := filepath.Join(m.dot, "new.json")
	mid := filepath.Join(m.dot, "mid.json")
	m.link("new.json", mid)
	m.link(mid, m.settings)
	out, code := m.run2("setup", "claude")
	if code != 0 {
		t.Fatalf("setup claude: %d\n%s", code, out)
	}
	if !m.isLink(m.settings) || !m.isLink(mid) || m.isLink(real) {
		t.Error("a link in the chain was replaced, or the end is a link")
	}
	if !strings.Contains(m.read(real), "Bash(topictree *)") || len(m.backups()) != 0 {
		t.Errorf("the new file or its backups: %v", m.backups())
	}
	if !strings.Contains(out, "The file is new; to undo, delete it.\n"+linkSentence(m.settings, real)) {
		t.Errorf("a new file is not told with its name:\n%s", out)
	}
}

func TestLinkedSettingsMissingFolder(t *testing.T) {
	m := newLinkMachine(t)
	gone := filepath.Join(m.root, "nowhere")
	dest := filepath.Join(gone, "settings.json")
	m.link(dest, m.settings)
	for _, args := range [][]string{{"setup", "claude", "--check"}, {"setup", "claude"}} {
		out, code := m.run2(args...)
		want := "it is a link to " + dest + ", whose folder is not there"
		lead := "could not add TopicTree's permission entries to "
		if len(args) == 3 {
			lead = "could not preview TopicTree's permission entries in "
		}
		if code != 1 || !strings.Contains(out, lead+m.settings+": "+want) {
			t.Errorf("%v (exit %d):\n%s", args, code, out)
		}
		if _, err := os.Stat(gone); err == nil {
			t.Errorf("%v made the folder", args)
		}
	}
}

func TestLinkedSettingsMissingFolderSkillsOnly(t *testing.T) {
	m := newLinkMachine(t)
	dest := filepath.Join(m.root, "nowhere", "settings.json")
	m.link(dest, m.settings)
	out, code := m.run2("setup", "claude", "--skills")
	want := "could not preview permission entries in " + m.settings + " (it is a link to " + dest + ", whose folder is not there)"
	if code != 0 || !strings.Contains(out, want) || strings.Contains(out, "would add") {
		t.Errorf("exit %d:\n%s", code, out)
	}
}

func TestLinkedSettingsLoopAndFolder(t *testing.T) {
	m := newLinkMachine(t)
	other := filepath.Join(m.dot, "other.json")
	m.link(other, m.settings)
	m.link(m.settings, other)
	_, rerr := os.ReadFile(m.settings)
	out, code := m.run2("setup", "claude")
	if rerr == nil || code != 1 || !strings.Contains(out, rerr.Error()) {
		t.Errorf("a loop (exit %d, read error %v):\n%s", code, rerr, out)
	}
	if err := os.Remove(m.settings); err != nil {
		t.Fatal(err)
	}
	os.Remove(other)
	folder := filepath.Join(m.dot, "folder")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	m.link(folder, m.settings)
	_, rerr = os.ReadFile(m.settings)
	out, code = m.run2("setup", "claude")
	if rerr == nil || code != 1 || !strings.Contains(out, rerr.Error()) {
		t.Errorf("a folder (exit %d, read error %v):\n%s", code, rerr, out)
	}
}

// A file at mode 0444 in a folder that can be written is replaced and keeps
// its mode; a folder that cannot be written fails with nothing changed.
func TestLinkedSettingsModes(t *testing.T) {
	skipOnWindows(t, "modes")
	m := newLinkMachine(t)
	real := filepath.Join(m.dot, "settings.json")
	m.write(real, linkedSettings)
	if err := os.Chmod(real, 0o444); err != nil {
		t.Fatal(err)
	}
	m.link(real, m.settings)
	out, code := m.run2("setup", "claude")
	if code != 0 {
		t.Fatalf("setup claude: %d\n%s", code, out)
	}
	if fi, err := os.Stat(real); err != nil || fi.Mode().Perm() != 0o444 || !strings.Contains(m.read(real), "Bash(topictree *)") {
		t.Errorf("the 0444 file: %v %v", fi, err)
	}

	if os.Geteuid() == 0 {
		t.Skip("root writes into any folder")
	}
	if err := os.Remove(m.settings); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(real, 0o644); err != nil {
		t.Fatal(err)
	}
	m.write(real, linkedSettings)
	m.link(real, m.settings)
	if err := os.Chmod(m.dot, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(m.dot, 0o755) })
	out, code = m.run2("setup", "claude")
	if code != 1 || !strings.Contains(out, m.dot) || m.read(real) != linkedSettings || !m.isLink(m.settings) {
		t.Errorf("a folder that cannot be written (exit %d):\n%s", code, out)
	}
}

func TestSettingsPlainFileSaysNothingOfLinks(t *testing.T) {
	m := newLinkMachine(t)
	m.write(m.settings, linkedSettings)
	out, code := m.run2("setup", "claude")
	if code != 0 || strings.Contains(out, "is a link") || !strings.Contains(m.read(m.settings), "Bash(topictree *)") {
		t.Errorf("a plain file (exit %d):\n%s", code, out)
	}
	if out, code = m.run2("deinit", "--store", "main"); code != 0 || strings.Contains(out, "is a link") {
		t.Errorf("deinit of a plain file (exit %d):\n%s", code, out)
	}
}

// sameLinkedFile checks that reading path opens the file at target.
func sameLinkedFile(t *testing.T, path, target string) {
	t.Helper()
	if _, err := os.ReadFile(path); err != nil {
		t.Errorf("%s cannot be read: %v", path, err)
		return
	}
	a, errA := os.Stat(path)
	b, errB := os.Stat(target)
	if errA != nil || errB != nil || !os.SameFile(a, b) {
		t.Errorf("reading %s does not open %s", path, target)
	}
}

// linkedConfig makes Claude Code's config folder a link to dotfiles/claude,
// holding a settings.json that is the link text given.
func (m *linkMachine) linkedConfig(text string) (settingsInDots string) {
	m.t.Helper()
	dots := filepath.Join(m.root, "dotfiles")
	if err := os.MkdirAll(filepath.Join(dots, "claude"), 0o755); err != nil {
		m.t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(m.root, "claude")); err != nil {
		m.t.Fatal(err)
	}
	m.link(filepath.Join("dotfiles", "claude"), filepath.Join(m.root, "claude"))
	settingsInDots = filepath.Join(dots, "claude", "settings.json")
	if text != "" {
		m.link(text, settingsInDots)
	}
	return settingsInDots
}

// bothWays runs setup and deinit and checks what a link in a linked folder has to
// keep: the link, the file changed, no other file.
func (m *linkMachine) bothWays(inDots, want string, others ...string) {
	t := m.t
	t.Helper()
	out, code := m.run2("setup", "claude")
	if code != 0 {
		t.Fatalf("setup claude: %d\n%s", code, out)
	}
	if !m.isLink(inDots) {
		t.Error("the link is no link after setup")
	}
	if !strings.Contains(m.read(want), "Bash(topictree *)") || !strings.Contains(out, linkSentence(m.settings, want)) {
		t.Errorf("%s was not written, or is not named:\n%s", want, out)
	}
	sameLinkedFile(t, m.settings, want)
	out, code = m.run2("deinit", "--store", "main")
	if code != 0 {
		t.Fatalf("deinit: %d\n%s", code, out)
	}
	if !m.isLink(inDots) || strings.Contains(m.read(want), "topictree") || !strings.Contains(out, linkSentence(m.settings, want)) {
		t.Errorf("deinit through the link:\n%s", out)
	}
	for _, o := range others {
		if _, err := os.Lstat(o); err == nil {
			t.Errorf("%s was made", o)
		}
	}
}

func TestLinkedSettingsInLinkedConfigFolder(t *testing.T) {
	for _, withTarget := range []bool{true, false} {
		m := newLinkMachine(t)
		inDots := m.linkedConfig(filepath.Join("..", "shared", "settings.json"))
		shared := filepath.Join(m.root, "dotfiles", "shared")
		if err := os.MkdirAll(shared, 0o755); err != nil {
			t.Fatal(err)
		}
		want := filepath.Join(shared, "settings.json")
		if withTarget {
			m.write(want, linkedSettings)
		}
		wrong := filepath.Join(m.root, "shared")
		m.bothWays(inDots, want, wrong, filepath.Join(m.root, "claude", "..", "shared"))
	}
}

func TestLinkedSettingsMissingFolderBehindLinkedFolder(t *testing.T) {
	m := newLinkMachine(t)
	m.linkedConfig(filepath.Join("..", "shared", "settings.json"))
	// The path as the system looks for it: the holder's real folder, then the text.
	sep := string(filepath.Separator)
	dest := filepath.Join(m.root, "dotfiles", "claude") + sep + ".." + sep + "shared" + sep + "settings.json"
	out, code := m.run2("setup", "claude")
	if code != 1 || !strings.Contains(out, "it is a link to "+dest+", whose folder is not there") {
		t.Errorf("exit %d:\n%s", code, out)
	}
}

func TestLinkedSettingsLinkTextThroughLinkedFolder(t *testing.T) {
	m := newLinkMachine(t)
	deep := filepath.Join(m.dot, "sub", "deep")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	m.link(filepath.Join("sub", "deep"), filepath.Join(m.dot, "linkdir"))
	want := filepath.Join(m.dot, "sub", "x.json")
	m.write(want, linkedSettings)
	// Join would clean the ".." away; the link text keeps it.
	text := filepath.Join(m.dot, "linkdir") + string(filepath.Separator) + ".." + string(filepath.Separator) + "x.json"
	m.link(text, m.settings)
	if got, err := os.Readlink(m.settings); err != nil || got != text {
		t.Skip("this system takes the .. out of a link text when the link is made")
	}
	wrong := filepath.Join(m.dot, "x.json")
	m.bothWays(m.settings, want, wrong)
}

func TestLinkedConfigFolderWithPlainSettings(t *testing.T) {
	m := newLinkMachine(t)
	inDots := m.linkedConfig("")
	m.write(inDots, linkedSettings)
	out, code := m.run2("setup", "claude")
	if code != 0 || strings.Contains(out, "is a link") || !strings.Contains(m.read(inDots), "Bash(topictree *)") || m.isLink(inDots) {
		t.Errorf("setup (exit %d):\n%s", code, out)
	}
	if out, code = m.run2("deinit", "--store", "main"); code != 0 || strings.Contains(out, "is a link") {
		t.Errorf("deinit (exit %d):\n%s", code, out)
	}
	if got, err := settingsTarget(m.settings); err != nil || got != m.settings {
		t.Errorf("a plain file gave %q, %v", got, err)
	}
}

// The errors reading the file gives are the errors setup gives, whatever a
// link is on the way.
func TestLinkedSettingsReadErrorsStay(t *testing.T) {
	skipOnWindows(t, "modes and folder links")
	if os.Geteuid() == 0 {
		t.Skip("root enters any folder")
	}
	sep := string(filepath.Separator)
	lacks := func(t *testing.T, label, out, want string) {
		t.Helper()
		if !strings.Contains(out, want) || strings.Contains(out, "whose folder is not there") || strings.Contains(out, "lstat") {
			t.Errorf("%s: want %q:\n%s", label, want, out)
		}
	}
	t.Run("a folder above the target cannot be entered", func(t *testing.T) {
		m := newLinkMachine(t)
		if err := os.MkdirAll(filepath.Join(m.dot, "p", "q"), 0o755); err != nil {
			t.Fatal(err)
		}
		m.link(filepath.Join(m.dot, "p", "q", "s.json"), m.settings)
		if err := os.Chmod(filepath.Join(m.dot, "p"), 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(filepath.Join(m.dot, "p"), 0o755) })
		for _, args := range [][]string{{"setup", "claude"}, {"setup", "claude", "--check"}} {
			out, code := m.run2(args...)
			if code != 1 {
				t.Errorf("%v: exit %d", args, code)
			}
			lacks(t, fmt.Sprint(args), out, "open "+m.settings+": permission denied")
		}
	})
	t.Run("a file where the link text has a folder", func(t *testing.T) {
		m := newLinkMachine(t)
		m.write(filepath.Join(m.dot, "file"), "x")
		m.link(filepath.Join(m.dot, "file", "s.json"), m.settings)
		out, code := m.run2("setup", "claude")
		lacks(t, "file", out, "open "+m.settings+": not a directory")
		if code != 1 {
			t.Errorf("exit %d", code)
		}
	})
	t.Run("a loop in the folder part", func(t *testing.T) {
		m := newLinkMachine(t)
		loop := filepath.Join(m.dot, "loop")
		m.link("loop", loop)
		m.link(loop+sep+"s.json", m.settings)
		_, rerr := os.ReadFile(m.settings)
		out, code := m.run2("setup", "claude")
		if rerr == nil || code != 1 {
			t.Fatalf("read error %v, exit %d", rerr, code)
		}
		lacks(t, "loop", out, rerr.Error())
	})
	t.Run("a link text ending in a slash", func(t *testing.T) {
		m := newLinkMachine(t)
		m.write(filepath.Join(m.dot, "file"), "x")
		m.link(filepath.Join(m.dot, "file")+sep, m.settings)
		_, rerr := os.ReadFile(m.settings)
		out, code := m.run2("setup", "claude")
		if rerr == nil || code != 1 {
			t.Fatalf("read error %v, exit %d", rerr, code)
		}
		lacks(t, "slash", out, rerr.Error())
	})
	t.Run("a plain file in a folder that cannot be entered", func(t *testing.T) {
		m := newLinkMachine(t)
		m.write(m.settings, linkedSettings)
		cfg := filepath.Dir(m.settings)
		if err := os.Chmod(cfg, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(cfg, 0o755) })
		out, code := m.run2("setup", "claude", "--check")
		if code != 1 {
			t.Errorf("exit %d:\n%s", code, out)
		}
		lacks(t, "plain", out, "open "+m.settings+": permission denied")
	})
}

// The refusal names the path as the system looks for it, its ".." left in.
func TestLinkedSettingsMissingFolderKeepsDotDot(t *testing.T) {
	m := newLinkMachine(t)
	if err := os.MkdirAll(filepath.Join(m.dot, "a", "b"), 0o755); err != nil {
		t.Fatal(err)
	}
	m.link(filepath.Join("a", "b"), filepath.Join(m.dot, "l"))
	sep := string(filepath.Separator)
	text := ".." + sep + "dot" + sep + "l" + sep + ".." + sep + "gone" + sep + "s.json"
	m.link(text, m.settings)
	out, code := m.run2("setup", "claude")
	want := "it is a link to " + filepath.Join(m.root, "claude") + sep + text + ", whose folder is not there"
	if code != 1 || !strings.Contains(out, want) || strings.Contains(out, filepath.Join(m.dot, "gone")) {
		t.Errorf("exit %d, want %q:\n%s", code, want, out)
	}
}

// A link to something that is no file (a device) is refused before anything
// is opened or written, by setup, --check, deinit and the judgement init and
// status make.
func TestLinkedSettingsToADevice(t *testing.T) {
	skipOnWindows(t, "devices")
	m := newLinkMachine(t)
	m.link(os.DevNull, m.settings)
	want := "it is a link to " + os.DevNull + ", which is not a file"
	out, code := m.run2("setup", "claude", "--skills")
	if code != 0 || !strings.Contains(out, "could not preview permission entries in "+m.settings+" ("+want+")") || strings.Contains(out, "would add") {
		t.Errorf("--skills (exit %d):\n%s", code, out)
	}
	for _, args := range [][]string{{"setup", "claude"}, {"setup", "claude", "--check"}, {"deinit", "--store", "main"}} {
		out, code := m.run2(args...)
		if !strings.Contains(out, want) || (args[0] == "setup" && code != 1) {
			t.Errorf("%v (exit %d):\n%s", args, code, out)
		}
	}
	if fi, err := os.Lstat(m.settings); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Error("the link is gone")
	}
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Dir(m.settings))
	if j := judgeClaude(m.storeDir); !j.unknown || j.why == nil || j.why.Error() != want {
		t.Errorf("judgeClaude: %+v", j)
	}
}

// init asks nobody, and says it cannot read the file, when setup would stop on
// a link whose folder is not there; status says unknown.
func TestInitAndStatusOnALinkToNowhere(t *testing.T) {
	t.Setenv("TT_TEST_NOW", "2026-11-27T01:30:00Z")
	for _, v := range agentVars {
		t.Setenv(v, "")
	}
	old := stdinTerminal
	stdinTerminal = func() bool { return true }
	defer func() { stdinTerminal = old }()
	store := testSkillStore(t)
	d := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", d)
	f := filepath.Join(d, "settings.json")
	if err := os.Symlink(filepath.Join(d, "nowhere", "s.json"), f); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	j := judgeClaude(store)
	if !j.unknown || j.why == nil || strings.Contains(j.why.Error(), d+string(filepath.Separator)+"settings.json") {
		t.Fatalf("judgeClaude: %+v", j)
	}
	out := stdoutOf(t, "y\n", func() { initClaude3(store) })
	if strings.Contains(out, "[y/N]") || !strings.Contains(out, fmt.Sprintf(claudeUnreadable, f, j.why)) {
		t.Errorf("init:\n%s", out)
	}
	if _, err := os.Lstat(filepath.Join(d, "skills")); err == nil {
		t.Error("something was set up")
	}
}

func TestStatusOnALinkToNowhere(t *testing.T) {
	c := newClaudeStatusMachine(t)
	if err := os.Remove(c.settings); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(c.root, "nowhere", "s.json"), c.settings); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	out, errOut, code := c.status()
	if code != 0 || !strings.Contains(out, claudeUnknownLine) {
		t.Errorf("status exit %d:\n%s%s", code, out, errOut)
	}
}

// A link text rooted without a drive leads to the drive of the folder that
// holds the link; a pure check that every system can make.
func TestWithVolume(t *testing.T) {
	sep := string(filepath.Separator)
	for _, c := range []struct{ to, vol, want string }{
		{"/Users/me/s.json", "C:", "C:/Users/me/s.json"},
		{sep + "Users" + sep + "s.json", "D:", "D:" + sep + "Users" + sep + "s.json"},
		{"/Users/me/s.json", "", "/Users/me/s.json"},
		{"rel/s.json", "C:", "rel/s.json"},
		{"", "C:", ""},
	} {
		if got := withVolume(c.to, c.vol); got != c.want {
			t.Errorf("withVolume(%q, %q) = %q, want %q", c.to, c.vol, got, c.want)
		}
	}
}

// When reading the path and the target could be two files, nothing is written.
func TestLinkedSettingsGuardsTheWrite(t *testing.T) {
	isolateConfig(t)
	d := t.TempDir()
	real := filepath.Join(d, "real.json")
	f := filepath.Join(d, "settings.json")
	if err := os.WriteFile(real, []byte(linkedSettings), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real.json", f); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	old := sameSettingsFile
	sameSettingsFile = func(a, b os.FileInfo) bool { return false }
	defer func() { sameSettingsFile = old }()
	_, backup, err := editSettingsLocked(f, rulesFor("/data/store"), false)
	want := "it is a link, and the file it leads to could not be told; nothing was written"
	if err == nil || err.Error() != want || backup != "" {
		t.Errorf("err %v, backup %q", err, backup)
	}
	if b, _ := os.ReadFile(real); string(b) != linkedSettings {
		t.Errorf("the file changed:\n%s", b)
	}
	if g, _ := filepath.Glob(f + ".topictree-backup-*"); len(g) != 0 {
		t.Errorf("a backup was made: %v", g)
	}
}

// A link into a folder that cannot be written fails after the backup would be
// made: no backup is left behind, however often it is tried, for setup and for
// deinit alike; a good write keeps its backup.
func TestLinkedSettingsFailedWriteLeavesNoBackup(t *testing.T) {
	skipNoModes(t)
	m := newLinkMachine(t)
	real := filepath.Join(m.dot, "settings.json")
	m.write(real, linkedSettings)
	m.link(filepath.Join("..", "dot", "settings.json"), m.settings)
	if err := os.Chmod(m.dot, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(m.dot, 0o755) })
	for i := 0; i < 3; i++ {
		if out, code := m.run2("setup", "claude"); code == 0 {
			t.Fatalf("setup claude went through a folder that cannot be written:\n%s", out)
		}
	}
	if b := m.backups(); len(b) != 0 {
		t.Errorf("setup claude left backups: %v", b)
	}
	if m.read(real) != linkedSettings {
		t.Errorf("the linked file changed:\n%s", m.read(real))
	}
	// the entries are there to take out: let one good write put them in
	if err := os.Chmod(m.dot, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, code := m.run2("setup", "claude"); code != 0 || len(m.backups()) != 1 || !strings.Contains(out, "The file as it was is kept in "+m.backups()[0]) {
		t.Fatalf("a good write (exit %d) keeps and names its backup, got %v:\n%s", code, m.backups(), out)
	}
	for _, b := range m.backups() {
		_ = os.Remove(b)
	}
	if err := os.Chmod(m.dot, 0o555); err != nil {
		t.Fatal(err)
	}
	out, code := m.run2("deinit", "--store", "main")
	if code != 0 || !strings.Contains(out, "could not take the store's permission entries out of") {
		t.Fatalf("deinit (exit %d) did not say the entries stay:\n%s", code, out)
	}
	if b := m.backups(); len(b) != 0 {
		t.Errorf("deinit left backups: %v", b)
	}
}

// appendOnly flags a folder so that files can be made in it and none renamed
// or removed, for the test only, and takes the flag off before the temporary
// folder is removed. It skips where the flag cannot be set.
func appendOnly(t *testing.T, dir string) {
	t.Helper()
	if _, err := exec.LookPath("chflags"); err != nil {
		t.Skip("no chflags here: a folder that takes files and gives none back cannot be made")
	}
	t.Cleanup(func() { _ = exec.Command("chflags", "nouappnd", dir).Run() })
	if out, err := exec.Command("chflags", "uappnd", dir).CombinedOutput(); err != nil {
		t.Skip("chflags uappnd cannot be set here:", err, string(out))
	}
}

// A failed write whose backup cannot be removed names the backup: it is the
// only copy of the file as it was that the message can point at.
func TestLinkedSettingsFailedWriteNamesABackupThatStays(t *testing.T) {
	skipNoModes(t)
	setup := func(t *testing.T) *linkMachine {
		m := newLinkMachine(t)
		real := filepath.Join(m.dot, "settings.json")
		m.write(real, linkedSettings)
		m.link(filepath.Join("..", "dot", "settings.json"), m.settings)
		return m
	}
	lock := func(t *testing.T, m *linkMachine) {
		t.Helper()
		t.Cleanup(func() { _ = os.Chmod(m.dot, 0o755) })
		if err := os.Chmod(m.dot, 0o555); err != nil {
			t.Fatal(err)
		}
		appendOnly(t, filepath.Dir(m.settings))
	}
	check := func(t *testing.T, m *linkMachine, out string, code int, what string) {
		t.Helper()
		b := m.backups()
		if code == 0 || len(b) != 1 {
			t.Fatalf("%s (exit %d) left %v:\n%s", what, code, b, out)
		}
		if !strings.Contains(out, "The file before is kept at "+b[0]) {
			t.Errorf("%s does not name the backup %s that stays:\n%s", what, b[0], out)
		}
	}
	t.Run("setup claude", func(t *testing.T) {
		m := setup(t)
		lock(t, m)
		out, code := m.run2("setup", "claude")
		check(t, m, out, code, "setup claude")
	})
	t.Run("deinit", func(t *testing.T) {
		m := setup(t)
		if out, code := m.run2("setup", "claude"); code != 0 {
			t.Fatalf("setup claude (exit %d):\n%s", code, out)
		}
		for _, b := range m.backups() {
			_ = os.Remove(b)
		}
		lock(t, m)
		out, code := m.run2("deinit", "--store", "main")
		if !strings.Contains(out, "could not take the store's permission entries out of") {
			t.Fatalf("deinit (exit %d) did not say the entries stay:\n%s", code, out)
		}
		b := m.backups()
		if len(b) != 1 || !strings.Contains(out, "The file before is kept at "+b[0]) {
			t.Errorf("deinit does not name the backup that stays, %v:\n%s", b, out)
		}
	})
}
