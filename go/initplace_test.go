package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// cloneWithOrigin makes a store folder whose remote origin is url.
func cloneWithOrigin(t *testing.T, dir, url string) string {
	t.Helper()
	storeFolderAt(t, dir)
	if out, err := exec.Command("git", "-C", dir, "remote", "add", "origin", url).CombinedOutput(); err != nil {
		t.Fatalf("git remote add: %v\n%s", err, out)
	}
	return dir
}

// init without --dir acts on a saved store when no --remote is given or the
// remote is a saved store's; only a remote no saved store has takes the
// default folder.
func TestInitPlacement(t *testing.T) {
	isolateConfig(t)
	resetStoreChoice(t)
	t.Setenv(storeDirEnv, "")
	os.Unsetenv(storeDirEnv)
	d := t.TempDir()
	a := cloneWithOrigin(t, filepath.Join(d, "a"), "https://example.invalid/a.git")
	writeConfig(t, "[store \"work\"]\nfolder = "+a+"\nconfirm_commands = on\n")
	if dir, deflt := initPlacement(""); dir != a || deflt {
		t.Errorf("no --remote, one store: %q %v, want %q", dir, deflt, a)
	}
	resetStoreChoice(t)
	if dir, deflt := initPlacement("https://example.invalid/a.git"); dir != a || deflt {
		t.Errorf("the saved store's remote: %q %v, want %q", dir, deflt, a)
	}
	resetStoreChoice(t)
	if dir, deflt := initPlacement("https://example.invalid/new.git"); dir != "" || !deflt {
		t.Errorf("a new remote: %q %v, want the default folder", dir, deflt)
	}
	// with two stores and no primary, the remote chooses its store
	resetStoreChoice(t)
	b := cloneWithOrigin(t, filepath.Join(d, "b"), "https://example.invalid/b.git")
	writeConfig(t, "[store \"work\"]\nfolder = "+a+"\n\n[store \"home\"]\nfolder = "+b+"\n")
	if dir, deflt := initPlacement("https://example.invalid/b.git"); dir != b || deflt {
		t.Errorf("the second store's remote: %q %v, want %q", dir, deflt, b)
	}
}

// The default parent is the home folder's topictree folder.
func TestDefaultStoreParent(t *testing.T) {
	home := isolateConfig(t)
	got, err := defaultStoreParent()
	if err != nil || got != filepath.Join(home, "topictree") {
		t.Errorf("defaultStoreParent() = %q, %v", got, err)
	}
}

// A temporary clone folder left by a killed init is removed once it is an
// hour old; a younger one may belong to an init still running.
func TestInitTempDirStale(t *testing.T) {
	parent := t.TempDir()
	old := filepath.Join(parent, ".topictree-init-old")
	young := filepath.Join(parent, ".topictree-init-young")
	other := filepath.Join(parent, "work")
	for _, p := range []string{old, young, other} {
		if err := os.MkdirAll(filepath.Join(p, "sub"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chtimes(old, time.Now().Add(-2*time.Hour), time.Now().Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(young, time.Now().Add(-10*time.Minute), time.Now().Add(-10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(other, time.Now().Add(-2*time.Hour), time.Now().Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	// a prefixed link to a folder elsewhere is neither followed nor removed
	// (checked only where a link can be made)
	target := t.TempDir()
	link := filepath.Join(parent, ".topictree-init-link")
	var linkErr error
	if err := os.WriteFile(filepath.Join(target, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if linkErr = os.Symlink(target, link); linkErr == nil {
		if err := os.Chtimes(target, time.Now().Add(-2*time.Hour), time.Now().Add(-2*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	tmp, err := initTempDir(parent)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("a prefixed link", func(t *testing.T) {
		if linkErr != nil {
			t.Skipf("a symbolic link cannot be made here: %v", linkErr)
		}
		if b, err := os.ReadFile(filepath.Join(target, "keep.txt")); err != nil || string(b) != "keep\n" {
			t.Errorf("the link's target was changed: %q %v", b, err)
		}
		if _, err := os.Lstat(link); err != nil {
			t.Errorf("the link was removed: %v", err)
		}
	})
	if fi, err := os.Stat(tmp); err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o755) {
		t.Errorf("temporary folder mode: %v %v", fi.Mode(), err)
	}
	if filepath.Dir(tmp) != parent || !strings.HasPrefix(filepath.Base(tmp), ".topictree-init-") {
		t.Errorf("temporary folder %q", tmp)
	}
	if ents, err := os.ReadDir(tmp); err != nil || len(ents) != 0 {
		t.Errorf("temporary folder not made empty: %v %v", ents, err)
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("the two-hour-old temporary folder was kept")
	}
	for _, p := range []string{young, other} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s was removed", p)
		}
	}
}

// A name: that fails validation is kept as written, the store's name left
// empty.
func TestBadNameKept(t *testing.T) {
	storeIn(t, map[string]string{"topictree.yaml": "format: 3\nowners:\n  - a@example.invalid\ntimezone: Asia/Taipei\nname: Bad_Name\n"})
	s := loadSettings()
	if s.Name != "" || s.BadName != "Bad_Name" {
		t.Errorf("Name %q BadName %q", s.Name, s.BadName)
	}
	storeIn(t, map[string]string{"topictree.yaml": "format: 3\nowners:\n  - a@example.invalid\ntimezone: Asia/Taipei\nname: work\n"})
	if s := loadSettings(); s.Name != "work" || s.BadName != "" {
		t.Errorf("Name %q BadName %q", s.Name, s.BadName)
	}
}

// A store saved under one name whose topictree.yaml now names it another is
// renamed by init: the folder, confirm_commands and the primary line follow,
// the short command is made for the new name and the old one's link removed.
func TestPlanInitRenames(t *testing.T) {
	for _, withDir := range []bool{false, true} {
		isolateConfig(t)
		resetStoreChoice(t)
		links := isolateLinks(t)
		d := t.TempDir()
		a := storeFolderAt(t, filepath.Join(d, "a"))
		b := storeFolderAt(t, filepath.Join(d, "b"))
		writeConfig(t, "primary = main\n\n[store \"main\"]\nfolder = "+a+"\ncommand = ttm\nconfirm_commands = off\n\n[store \"work\"]\nfolder = "+b+"\n")
		// the old short command: a hard link on Windows, a link elsewhere
		if runtime.GOOS == "windows" {
			if err := os.Link(selfPath(), cmdFile("ttm")); err != nil {
				t.Fatal(err)
			}
		} else if err := os.Symlink(selfPath(), filepath.Join(links, "ttm")); err != nil {
			t.Fatal(err)
		}
		var p initPlan
		if msg := refusalOf(t, func() { p = planInit(a, withDir, "home", true, false, false, "", "") }); msg != "" {
			t.Fatalf("withDir %v: refused: %s", withDir, msg)
		}
		if p.rename != "main" || p.name != "home" || p.cmd != "tth" || p.oldCmd != "ttm" {
			t.Errorf("withDir %v: plan %+v", withDir, p)
		}
		out := stdoutOf(t, "", func() { p.save(a) })
		got := readConfig(t)
		if !strings.Contains(got, "primary = home\n") || strings.Contains(got, "\"main\"") ||
			!strings.Contains(got, "[store \"home\"]\nfolder = "+a+"\ncommand = tth\nconfirm_commands = off\n") {
			t.Errorf("withDir %v: config after the rename:\n%s", withDir, got)
		}
		if !strings.Contains(out, "Renamed store main to store home") {
			t.Errorf("withDir %v: said:\n%s", withDir, out)
		}
		if _, err := os.Lstat(cmdFile("ttm")); err == nil {
			t.Errorf("withDir %v: ttm left", withDir)
		}
		if !isOurs(cmdFile("tth")) {
			t.Errorf("withDir %v: tth not made", withDir)
		}
		// a new name another store holds is refused
		resetStoreChoice(t)
		msg := refusalOf(t, func() { planInit(a, withDir, "work", true, false, false, "", "") })
		if !strings.Contains(msg, "store work is saved on this machine at "+b) {
			t.Errorf("withDir %v: rename onto store work: %q", withDir, msg)
		}
	}
}

// A rename whose new name another init saved meanwhile writes nothing and
// says so.
func TestSaveRenameTaken(t *testing.T) {
	isolateConfig(t)
	resetStoreChoice(t)
	isolateLinks(t)
	d := t.TempDir()
	a, b := filepath.Join(d, "a"), filepath.Join(d, "b")
	text := "[store \"main\"]\nfolder = " + a + "\nconfirm_commands = on\n\n[store \"home\"]\nfolder = " + b + "\nconfirm_commands = on\n"
	writeConfig(t, text)
	out := stdoutOf(t, "", func() { initPlan{name: "home", rename: "main"}.save(a) })
	if got := readConfig(t); got != text {
		t.Errorf("config changed:\n%s", got)
	}
	if !strings.Contains(out, "store main was not renamed to store home: store home is saved in") {
		t.Errorf("said:\n%s", out)
	}
}

// A rename with --primary of the store that was the primary says it is the
// primary store, not that it took its own place.
func TestRenamePrimarySaysOnce(t *testing.T) {
	isolateConfig(t)
	resetStoreChoice(t)
	isolateLinks(t)
	d := t.TempDir()
	a := storeFolderAt(t, filepath.Join(d, "a"))
	b := storeFolderAt(t, filepath.Join(d, "b"))
	writeConfig(t, "primary = main\n\n[store \"main\"]\nfolder = "+a+"\n\n[store \"work\"]\nfolder = "+b+"\n")
	var p initPlan
	if msg := refusalOf(t, func() { p = planInit(a, false, "home", true, true, false, "", "") }); msg != "" {
		t.Fatal(msg)
	}
	out := stdoutOf(t, "", func() { p.save(a) })
	if strings.Contains(out, "in place of") || !strings.Contains(out, "Store home is this machine's primary store") {
		t.Errorf("said:\n%s", out)
	}
}

// The default placement does not clone a second time a store this machine
// has saved: the clone is refused before its rename.
func TestPlaceCloneRefusesSavedStore(t *testing.T) {
	isolateConfig(t)
	resetStoreChoice(t)
	d := t.TempDir()
	saved := storeFolderAt(t, filepath.Join(d, "saved"))
	writeConfig(t, "[store \"work\"]\nfolder = "+saved+"\n")
	parent := filepath.Join(d, "topictree")
	temp := filepath.Join(parent, ".topictree-init-x")
	if err := os.MkdirAll(temp, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(temp, "topictree.yaml"), []byte("format: 3\nowners:\n  - a@example.invalid\ntimezone: Asia/Taipei\nname: work\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(d)
	msg := refusalOf(t, func() { placeClone(parent, temp, "") })
	if !strings.Contains(msg, "store work is saved on this machine at "+saved+" already") || !strings.Contains(msg, "topictree init --store work --host <name>") {
		t.Errorf("refusal %q", msg)
	}
	if _, err := os.Stat(filepath.Join(parent, "work")); err == nil {
		t.Error("the clone was renamed")
	}
}

// A topictree.yaml that cannot be read gives no name: the default placement
// refuses the clone, naming the problem, rather than placing it as store
// main.
func TestPlaceCloneRefusesUnreadableSettings(t *testing.T) {
	for _, tc := range []struct{ kind, want string }{
		{"broken", "topictree.yaml:1: not valid YAML"},
		{"folder", "topictree.yaml:1: not read:"},
		{"list", "topictree.yaml:1: the file does not hold key: value settings."},
		{"format2", "topictree.yaml:1: the file has no format: 3 (format: 2)"},
	} {
		isolateConfig(t)
		resetStoreChoice(t)
		d := t.TempDir()
		parent := filepath.Join(d, "topictree")
		temp := filepath.Join(parent, ".topictree-init-x")
		if err := os.MkdirAll(temp, 0o755); err != nil {
			t.Fatal(err)
		}
		var err error
		switch tc.kind {
		case "broken":
			err = os.WriteFile(filepath.Join(temp, "topictree.yaml"), []byte("format: 3\nowners: [a@example.invalid\nname: work\n"), 0o644)
		case "list":
			err = os.WriteFile(filepath.Join(temp, "topictree.yaml"), []byte("- format: 3\n- name: work\n"), 0o644)
		case "format2":
			err = os.WriteFile(filepath.Join(temp, "topictree.yaml"), []byte("format: 2\nowners: [a@example.invalid]\nname: work\n"), 0o644)
		default:
			err = os.Mkdir(filepath.Join(temp, "topictree.yaml"), 0o755)
		}
		if err != nil {
			t.Fatal(err)
		}
		t.Chdir(d)
		msg := refusalOf(t, func() { placeClone(parent, temp, "") })
		if !strings.Contains(msg, "the repository's topictree.yaml cannot be read, so topictree init cannot tell the store's name: "+tc.want) || !strings.HasSuffix(msg, " Nothing changed.") {
			t.Errorf("%s: refusal %q", tc.kind, msg)
		}
		if _, err := os.Stat(filepath.Join(parent, "main")); err == nil {
			t.Errorf("%s: the clone was renamed to main", tc.kind)
		}
	}
}

// planInit never renames a saved store when the name in its topictree.yaml
// could not be read.
func TestPlanInitNoRenameWithoutName(t *testing.T) {
	isolateConfig(t)
	resetStoreChoice(t)
	isolateLinks(t)
	d := t.TempDir()
	a := storeFolderAt(t, filepath.Join(d, "a"))
	writeConfig(t, "[store \"work\"]\nfolder = "+a+"\ncommand = ttw\n")
	var p initPlan
	if msg := refusalOf(t, func() { p = planInit(a, false, "", false, false, false, "", "") }); msg != "" {
		t.Fatalf("refused: %s", msg)
	}
	if p.rename != "" {
		t.Errorf("plan %+v", p)
	}
}

// init refuses a topictree.yaml whose name it cannot read (not valid YAML, no
// key: value mapping at its top, empty or comments only, or no format: 3)
// only where the name matters: the
// folder is a saved store's, a default placement needs the name for the
// folder, or --name is to be compared with it. A store not saved yet in a
// folder the user named is set up as it was, for check and done to repair.
func TestRefuseNamesUnreadable(t *testing.T) {
	isolateConfig(t)
	resetStoreChoice(t)
	isolateLinks(t)
	d := t.TempDir()
	saved := storeFolderAt(t, filepath.Join(d, "saved"))
	unsaved := storeFolderAt(t, filepath.Join(d, "unsaved"))
	writeConfig(t, "[store \"work\"]\nfolder = "+saved+"\ncommand = ttw\n")
	for _, tc := range []struct {
		kind, text string
	}{
		{"broken", "format: 3\nowners: [a@example.invalid\nname: work\n"},
		{"list", "- format: 3\n- name: work\n"},
		{"scalar", "just words\n"},
		{"no-format", "owners: [a@example.invalid]\nname: work\n"},
		{"format2", "format: 2\nowners: [a@example.invalid]\nname: work\n"},
		{"empty", ""},
		{"comments", "# settings to come\n\n"},
	} {
		for _, c := range []struct {
			dir     string
			deflt   bool
			given   string
			refused bool
		}{
			{saved, false, "", true},
			{unsaved, true, "", true},
			{unsaved, false, "work", true},
			{unsaved, false, "", false},
		} {
			if err := os.WriteFile(filepath.Join(c.dir, "topictree.yaml"), []byte(tc.text), 0o644); err != nil {
				t.Fatal(err)
			}
			t.Chdir(c.dir)
			s := loadSettings()
			if !unreadName(s) {
				t.Errorf("%s: unreadName false", tc.kind)
			}
			msg := refusalOf(t, func() { refuseNames(s, c.given, " Nothing changed.", unreadRefused(c.deflt, c.dir)) })
			if got := msg != ""; got != c.refused {
				t.Errorf("%s in %s (default %v, --name %q): refused %v: %q", tc.kind, filepath.Base(c.dir), c.deflt, c.given, got, msg)
			}
			if c.refused && !strings.Contains(msg, "cannot be read, so topictree init cannot tell the store's name: topictree.yaml:") {
				t.Errorf("%s: refusal %q", tc.kind, msg)
			}
			// a store without format: 3 is converted outside TopicTree, not corrected
			if notThree := tc.kind == "no-format" || tc.kind == "format2"; c.refused && notThree != strings.Contains(msg, "Convert the store to format 3 outside TopicTree, then write format: 3 and run topictree init again.") {
				t.Errorf("%s: refusal %q", tc.kind, msg)
			}
		}
	}
}

// status says nothing of a rename when the shown store's topictree.yaml holds
// no key: value mapping, nothing but comments, or no format: 3: its name was
// not read.
func TestRenameLineNameUnread(t *testing.T) {
	for _, text := range []string{"- format: 3\n- name: work\n", "# settings to come\n", "owners: [a@example.invalid]\nname: other\n"} {
		renameLineUnread(t, text)
	}
}

func renameLineUnread(t *testing.T, text string) {
	isolateConfig(t)
	resetStoreChoice(t)
	d := t.TempDir()
	a := storeFolderAt(t, filepath.Join(d, "a"))
	writeConfig(t, "[store \"work\"]\nfolder = "+a+"\ncommand = ttw\n")
	if err := os.WriteFile(filepath.Join(a, "topictree.yaml"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(storeDirEnv, a)
	t.Chdir(a)
	if line := renameLine("nas"); line != "" {
		t.Errorf("%q: renameLine: %q", text, line)
	}
}

// A saved store with no saved command whose default word is taken gets no
// command, with a note, and init goes on; a --cmd that is taken, and a new
// store's taken default word, are still refused.
func TestPlanCmdDefaultTaken(t *testing.T) {
	isolateConfig(t)
	resetStoreChoice(t)
	isolateLinks(t)
	d := t.TempDir()
	a := storeFolderAt(t, filepath.Join(d, "a"))
	writeConfig(t, "[store \"main\"]\nfolder = "+a+"\nconfirm_commands = on\n")
	if err := os.WriteFile(cmdFile("ttm"), []byte("another program\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	var p initPlan
	if msg := refusalOf(t, func() { p = planInit(a, false, "", true, false, false, "", "") }); msg != "" {
		t.Fatalf("refused: %s", msg)
	}
	if p.cmd != "" {
		t.Errorf("plan %+v", p)
	}
	out := stdoutOf(t, "", func() { p.save(a) })
	want := "note: store main's short command would be ttm, and " + cmdFile("ttm") + " is there and is not topictree; init makes none (choose one with --cmd <word>)."
	if !strings.Contains(out, want) {
		t.Errorf("said:\n%s", out)
	}
	if b, _ := os.ReadFile(cmdFile("ttm")); string(b) != "another program\n" {
		t.Errorf("ttm changed: %q", b)
	}
	resetStoreChoice(t)
	msg := refusalOf(t, func() { planInit(a, false, "", true, false, false, "ttm", "") })
	if !strings.Contains(msg, "--cmd ttm cannot be store main's command") {
		t.Errorf("--cmd ttm: %q", msg)
	}
	// a store not saved yet is still refused: it is set up again with --cmd
	resetStoreChoice(t)
	b := storeFolderAt(t, filepath.Join(d, "b"))
	msg = refusalOf(t, func() { planInit(b, true, "mine", true, false, false, "", "") })
	if !strings.Contains(msg, "store mine's short command would be ttm") || !strings.Contains(msg, "choose another with --cmd <word>") {
		t.Errorf("new store: %q", msg)
	}
}

// A taken --cmd refused after the default placement's rename says how to
// reuse the clone.
func TestPlanCmdLeftHint(t *testing.T) {
	isolateConfig(t)
	resetStoreChoice(t)
	isolateLinks(t)
	d := t.TempDir()
	a := storeFolderAt(t, filepath.Join(d, "work"))
	hint := " The clone is left there; run topictree init again, adding --dir " + a + "."
	msg := refusalOf(t, func() { planInit(a, true, "work", true, false, true, "tt", hint) })
	if !strings.HasPrefix(msg, "--cmd tt cannot be store work's command") || !strings.HasSuffix(msg, hint) {
		t.Errorf("refusal %q", msg)
	}
}

// save takes over a gone store's section only while it still holds the folder
// planInit found gone: a store of that name another init saved meanwhile at
// another folder is kept, and nothing is written.
func TestSaveReplacedTakenMeanwhile(t *testing.T) {
	for _, rename := range []string{"", "main"} {
		isolateConfig(t)
		resetStoreChoice(t)
		isolateLinks(t)
		d := t.TempDir()
		a, b, gone := filepath.Join(d, "a"), filepath.Join(d, "b"), filepath.Join(d, "gone")
		text := "[store \"home\"]\nfolder = " + b + "\nconfirm_commands = on\n"
		if rename != "" {
			text = "[store \"main\"]\nfolder = " + a + "\nconfirm_commands = on\n\n" + text
		}
		writeConfig(t, text)
		out := stdoutOf(t, "", func() { initPlan{name: "home", withDir: true, rename: rename, replaced: gone}.save(a) })
		if got := readConfig(t); got != text {
			t.Errorf("rename %q: config changed:\n%s", rename, got)
		}
		if !strings.Contains(out, "store home is saved in") || !strings.Contains(out, "nothing was written there") {
			t.Errorf("rename %q: said:\n%s", rename, out)
		}
	}
}

// init taking over a gone store's section writes confirm_commands = on for
// the new folder, which may be another repository, and says so when the old
// section had another value; its short command is kept.
func TestSaveReplacedConfirmsAgain(t *testing.T) {
	for _, tc := range []struct{ old, note string }{
		{"confirm_commands = off\n", "confirm_commands is on again for the new folder (it was off)"},
		{"confirm_commands = maybe\n", "confirm_commands is on again for the new folder (it was maybe)"},
		{"confirm_commands = on\n", ""},
		{"", ""},
	} {
		isolateConfig(t)
		resetStoreChoice(t)
		isolateLinks(t)
		d := t.TempDir()
		a, gone := filepath.Join(d, "a"), filepath.Join(d, "gone")
		writeConfig(t, "[store \"home\"]\nfolder = "+gone+"\ncommand = tth\n"+tc.old)
		out := stdoutOf(t, "", func() { initPlan{name: "home", withDir: true, replaced: gone}.save(a) })
		want := "[store \"home\"]\nfolder = " + a + "\ncommand = tth\nconfirm_commands = on\n"
		if got := readConfig(t); !strings.HasSuffix(got, want) {
			t.Errorf("old %q: config:\n%s\nwant it to end with:\n%s", tc.old, got, want)
		}
		if tc.note != "" && !strings.Contains(out, tc.note) || tc.note == "" && strings.Contains(out, "on again") {
			t.Errorf("old %q: said:\n%s", tc.old, out)
		}
	}
}
