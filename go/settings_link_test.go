package main

import (
	"os"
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
}

func newLinkMachine(t *testing.T) *linkMachine {
	t.Helper()
	m := &linkMachine{usageMachine: newUsageMachine(t)}
	m.store("main", nil)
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

// sameFile says whether reading path opens the file at target.
func sameLinkedFile(t *testing.T, path, target string) {
	t.Helper()
	if _, err := os.ReadFile(path); err != nil {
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

// both runs setup and deinit and checks what a link in a linked folder has to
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
	dest := filepath.Join(m.root, "dotfiles", "shared", "settings.json")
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
	m.link(filepath.Join(m.dot, "linkdir")+string(filepath.Separator)+".."+string(filepath.Separator)+"x.json", m.settings)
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
