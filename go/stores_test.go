package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"topictree/internal/upgrade"
	"topictree/internal/userconf"
)

// refusalOf runs f and returns the message of the refusal it stopped with, ""
// when it returned.
func refusalOf(t *testing.T, f func()) (msg string) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(exitErr)
			if !ok {
				panic(r)
			}
			msg = e.msg
		}
	}()
	f()
	return ""
}

// storeFolderAt makes a folder isStoreFolder accepts.
func storeFolderAt(t *testing.T, dir string) string {
	t.Helper()
	for _, a := range [][]string{{"init", "-q", dir}, {"-C", dir, "config", "topictree.host", "nas"}} {
		if out, err := exec.Command("git", a...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
	return dir
}

// isolateLinks gives the test a folder of its own for the short commands'
// links and a PATH of that folder and git alone, so that a program on the
// machine's PATH with a short command's word (tm, ttw) does not decide what
// init plans. It returns the links folder.
func isolateLinks(t *testing.T) string {
	t.Helper()
	links := t.TempDir()
	t.Setenv("TT_TEST_LINK_DIR", links)
	g, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	if err := os.Symlink(g, filepath.Join(bin, filepath.Base(g))); err != nil {
		// git's own folder would bring its neighbours onto the PATH, and a
		// copy of git alone may not run (it can need files beside it)
		t.Skipf("no symbolic link to git can be made here (%v), so the PATH cannot be isolated", err)
	}
	t.Setenv("PATH", links+string(os.PathListSeparator)+bin)
	return links
}

// resetStoreChoice forgets the call's chosen store before and after a test.
func resetStoreChoice(t *testing.T) {
	reset := func() {
		chosenCache, printStore = nil, ""
		callStore.name, callStore.given = "", false
	}
	reset()
	t.Cleanup(reset)
}

// An old file's store_dir is store main.
func TestRegistryUnnamedIsMain(t *testing.T) {
	isolateConfig(t)
	writeConfig(t, "store_dir=/a\n")
	stores, primary := registry()
	if len(stores) != 1 || stores[0] != (storeEntry{"main", filepath.Clean("/a")}) || primary != "" {
		t.Errorf("registry() = %v, %q", stores, primary)
	}
	if storeName("") != "main" || storeName("work") != "work" {
		t.Errorf("storeName: %q %q", storeName(""), storeName("work"))
	}
}

func TestTopicListHas(t *testing.T) {
	const out = "storage  Pools and spare drives.  [area]\n" +
		"  nas-backup  Weekly snapshots.  [was: old-backup]\n" +
		"  disks       See boiler for maintenance.  [category]\n" +
		"media    The old library.  [area]  [retired]\n" +
		"spares\n\nPages edited but not checked in: boiler.md\n"
	for _, tc := range []struct {
		name string
		want bool
	}{
		{"storage", true},
		{"nas-backup", true},
		{"disks", true},
		{"media", true},
		{"spares", true},
		{"boiler", false},
		{"old-backup", false},
		{"retired", false},
		{"nas", false},
		{"Pages", false},
		{"", false},
	} {
		if got := topicListHas(out, tc.name); got != tc.want {
			t.Errorf("topicListHas(out, %q) = %t, want %t", tc.name, got, tc.want)
		}
	}
}

func TestStoresAllHeadings(t *testing.T) {
	home := isolateConfig(t)
	primary := filepath.Join(home, "a long folder name for the primary store")
	secondary := filepath.Join(home, "secondary store")
	writeConfig(t, fmt.Sprintf("primary = main\n\n[store \"main\"]\nfolder = %s\n\n[store \"work\"]\nfolder = %s\n", primary, secondary))
	putUsageFile(t, localCommandsFile(), "draft:\n  about: Missing an action.\n")
	t.Setenv(testProgramVar, "1")

	// Capture the parent's headings and local diagnosis. The nonexistent
	// store folders make the children refuse before they read a store.
	discard, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer discard.Close()
	oldOut, oldErr := os.Stdout, os.Stderr
	oldStreams, oldFacts := streams, facts
	defer func() {
		os.Stdout, os.Stderr = oldOut, oldErr
		streams, facts = oldStreams, oldFacts
	}()
	os.Stdout, os.Stderr = discard, discard

	for _, width := range []int{40, 80} {
		for _, bold := range []bool{false, true} {
			t.Run(fmt.Sprintf("width_%d/bold_%t", width, bold), func(t *testing.T) {
				out, _ := captureStd(t)
				streams = []stream{{w: out, l: layout{on: true, width: width, bold: bold}}}
				if code := runAll("check", nil); code != 1 {
					t.Fatalf("runAll returned %d, want 1", code)
				}
				var want strings.Builder
				for _, heading := range []string{"store main  [primary]  " + primary, "store work  " + secondary, "local commands"} {
					if bold {
						heading = "\x1b[1m" + heading + "\x1b[0m"
					}
					fmt.Fprint(&want, "\n", heading, "\n")
				}
				if got := out.String(); !strings.HasPrefix(got, want.String()) || !strings.HasSuffix(got, "1 problem in 1 file.\n") {
					t.Errorf("got %q, want headings %q followed by one local problem", got, want.String())
				}
			})
		}
	}
}

// Store main takes the refusals a named store gets: a named store beside it
// is added, a second unnamed store (or one named main) is refused, and --cmd
// and --primary work on it.
func TestPlanInitMainBesideNamed(t *testing.T) {
	isolateConfig(t)
	resetStoreChoice(t)
	isolateLinks(t)
	a := storeFolderAt(t, filepath.Join(t.TempDir(), "a"))
	writeConfig(t, "store_dir="+a+"\n")
	other := filepath.Join(t.TempDir(), "new")
	if msg := refusalOf(t, func() { planInit(other, true, "work", true, false, false, "", "") }); msg != "" {
		t.Errorf("a named store beside store main was refused: %s", msg)
	}
	want := "store main is saved on this machine at " + a + " already"
	for _, name := range []string{"", "main"} {
		msg := refusalOf(t, func() { planInit(other, true, name, true, false, false, "", "") })
		if !strings.Contains(msg, want) {
			t.Errorf("name %q beside store main: %q, want %q", name, msg, want)
		}
	}
	if msg := refusalOf(t, func() {
		p := planInit(a, true, "", true, true, false, "tm", "")
		if p.name != "main" || p.cmd != "tm" || !p.primary {
			t.Errorf("plan %+v", p)
		}
	}); msg != "" {
		t.Errorf("--cmd and --primary on store main: %s", msg)
	}
	if msg := refusalOf(t, func() { planInit(a, false, "", true, true, false, "", "") }); msg != "" {
		t.Errorf("--primary on saved store main without --dir: %s", msg)
	}
}

// save writes confirm_commands = on into a new store's section and keeps the
// value a section has.
func TestSaveWritesConfirmOn(t *testing.T) {
	isolateConfig(t)
	resetStoreChoice(t)
	isolateLinks(t)
	dir := filepath.Join(t.TempDir(), "work")
	stdoutOf(t, "", func() { initPlan{name: "work", withDir: true}.save(dir) })
	got := readConfig(t)
	if !strings.Contains(got, "[store \"work\"]\nfolder = "+dir+"\nconfirm_commands = on\n") {
		t.Errorf("new store:\n%s", got)
	}
	writeConfig(t, "[store \"work\"]\nfolder = "+dir+"\nconfirm_commands = off\n")
	stdoutOf(t, "", func() { initPlan{name: "work", withDir: true}.save(dir) })
	if got := readConfig(t); !strings.Contains(got, "confirm_commands = off") || strings.Contains(got, "confirm_commands = on") {
		t.Errorf("init again changed confirm_commands:\n%s", got)
	}
}

// deinit of the primary store removes its section and the primary line, and
// keeps the other store.
func TestDeinitDropsSection(t *testing.T) {
	isolateConfig(t)
	resetStoreChoice(t)
	t.Setenv("TT_TEST_LINK_DIR", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv(storeDirEnv, "")
	d := t.TempDir()
	writeConfig(t, "primary = work\n\n[store \"work\"]\nfolder = "+filepath.Join(d, "work")+"\nconfirm_commands = on\n\n[store \"home\"]\nfolder = "+filepath.Join(d, "home")+"\nconfirm_commands = on\n")
	callStore.name, callStore.given = "work", true
	out := stdoutOf(t, "", func() { cmdDeinit(nil) })
	got := readConfig(t)
	if strings.Contains(got, "work") || strings.Contains(got, "primary") || !strings.Contains(got, "[store \"home\"]\nfolder = "+filepath.Join(d, "home")+"\n") {
		t.Errorf("after deinit:\n%s\nsaid:\n%s", got, out)
	}
	if _, err := os.Stat(filepath.Join(d, "work")); err == nil {
		t.Error("deinit made the store folder")
	}
}

// deinit of a store whose config names no command removes its default short
// command's link when the link is topictree's and no other saved store uses
// that word; a file that is not topictree's, a word another store saved, and a
// word another store without a saved command also has by default stay.
func TestDeinitDefaultWordLink(t *testing.T) {
	for _, c := range []struct {
		name    string
		other   string // the rest of the config file, after the store main
		foreign bool   // ttm is another program's file
		gone    bool
	}{
		{"link removed", "", false, true},
		{"not topictree's", "", true, false},
		{"another store saved it", "\n[store \"work\"]\nfolder = /w\ncommand = ttm\n", false, false},
		{"another store's default word", "\n[store \"meta\"]\nfolder = /m\n", false, false},
		{"another store with its own saved word", "\n[store \"meta\"]\nfolder = /m\ncommand = ttx\n", false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			needSymlink(t)
			isolateConfig(t)
			resetStoreChoice(t)
			isolateLinks(t)
			t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
			t.Setenv(storeDirEnv, "")
			d := t.TempDir()
			writeConfig(t, "[store \"main\"]\nfolder = "+filepath.Join(d, "main")+"\n"+c.other)
			f := cmdFile("ttm")
			if c.foreign {
				if err := os.WriteFile(f, []byte("another program"), 0o755); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Symlink(selfPath(), f); err != nil {
				t.Fatal(err)
			}
			callStore.name, callStore.given = "main", true
			out := stdoutOf(t, "", func() { cmdDeinit(nil) })
			_, err := os.Lstat(f)
			if gone := err != nil; gone != c.gone {
				t.Errorf("link gone %v, want %v; said:\n%s", gone, c.gone, out)
			}
			if said := strings.Contains(out, "Removed the command ttm ("); said != c.gone {
				t.Errorf("said removed %v, want %v:\n%s", said, c.gone, out)
			}
		})
	}
}

// A conversion tells what the old file's reading found odd, once in the run.
func TestConversionWarnsOnce(t *testing.T) {
	isolateConfig(t)
	resetStoreChoice(t)
	was := configWarned
	configWarned = false
	t.Cleanup(func() { configWarned = was })
	writeConfig(t, "store_dir=/a\nfoo=bar\n")
	_, errOut := captureStd(t)
	convertConfig()
	registry()
	want := "topictree: unknown key foo; kept under [unknown]\n"
	if errOut.String() != want {
		t.Errorf("stderr %q, want %q", errOut.String(), want)
	}
}

// init refuses a store a hand-edited file gives two folders, and init on a
// folder the switch names (no --dir, not saved) is not refused for a short
// command it does not make.
func TestPlanInitTwoFoldersAndUnsavedFolder(t *testing.T) {
	isolateConfig(t)
	resetStoreChoice(t)
	isolateLinks(t)
	d := t.TempDir()
	writeConfig(t, "[store \"x\"]\nfolder = "+filepath.Join(d, "a")+"\n\n[store \"x\"]\nfolder = "+filepath.Join(d, "b")+"\n")
	msg := refusalOf(t, func() { planInit(filepath.Join(d, "a"), true, "x", true, false, false, "", "") })
	if !strings.Contains(msg, "two different folders") || !strings.Contains(msg, filepath.Join(d, "b")) {
		t.Errorf("two folders: %q", msg)
	}
	writeConfig(t, "")
	if err := os.WriteFile(cmdFile("ttm"), []byte("other\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if msg := refusalOf(t, func() { planInit(filepath.Join(d, "c"), false, "", true, false, false, "", "") }); msg != "" {
		t.Errorf("unsaved folder refused: %s", msg)
	}
}

// init refuses an empty value for an option that would otherwise read as
// not given: --name, --dir and --cmd.
func TestParseInitRefusesEmptyValues(t *testing.T) {
	for _, opt := range []string{"--name", "--dir", "--cmd"} {
		msg := refusalOf(t, func() { parseInit([]string{"--host", "nas", opt, ""}) })
		if !strings.HasPrefix(msg, opt+" needs a value; usage: topictree init") {
			t.Errorf("%s \"\": %q", opt, msg)
		}
	}
}

// On Windows a short command left on an older TopicTree is a hard link that
// is not ours: init plans and makes the command again over it, and status
// says that a rerun does.
func TestInitRenewsAStaleShortCommand(t *testing.T) {
	isolateConfig(t)
	resetStoreChoice(t)
	links := isolateLinks(t)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv(storeDirEnv, "")
	windowsLinks = true
	t.Cleanup(func() { windowsLinks = runtime.GOOS == "windows" })
	d := t.TempDir()
	a := storeFolderAt(t, filepath.Join(d, "a"))
	writeConfig(t, "[store \"main\"]\nfolder = "+a+"\nconfirm_commands = on\n")
	for _, w := range []string{"tt", "ttm"} {
		if err := os.WriteFile(cmdFile(w), []byte("xx "+upgrade.ProgramMarker+" old"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	var report statusReport
	shortCmdLines(&report, "nas")
	lines := report.lines[statusWaiting]
	if len(lines) != 1 || lines[0].group != groupSetUp || !strings.Contains(lines[0].text, "renews") {
		t.Errorf("status lines: %+v", lines)
	}
	resetStoreChoice(t)
	var p initPlan
	if msg := refusalOf(t, func() { p = planInit(a, false, "", true, false, false, "", "") }); msg != "" {
		t.Fatalf("refused: %s", msg)
	}
	if p.cmd != "ttm" || p.cmdNote != "" {
		t.Fatalf("plan %+v", p)
	}
	out := stdoutOf(t, "", func() { p.save(a) })
	self, err := os.Stat(selfPath())
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"tt", "ttm"} {
		fi, err := os.Stat(cmdFile(w))
		if err != nil || !os.SameFile(fi, self) {
			t.Errorf("%s was not renewed (%v); said:\n%s", w, err, out)
		}
	}
	if !strings.Contains(out, "Renewed the command ttm") {
		t.Errorf("said:\n%s", out)
	}
	if ents, _ := filepath.Glob(filepath.Join(links, "*.old*")); len(ents) != 0 {
		t.Errorf("left: %v", ents)
	}
}

// A file that is not a TopicTree stays taken even when links are renewed.
func TestStaleCommandNeedsTheMarker(t *testing.T) {
	isolateConfig(t)
	isolateLinks(t)
	windowsLinks = true
	t.Cleanup(func() { windowsLinks = runtime.GOOS == "windows" })
	if err := os.WriteFile(cmdFile("ttw"), []byte("another program"), 0o755); err != nil {
		t.Fatal(err)
	}
	if cmdTaken("ttw") == "" {
		t.Error("another program is not taken")
	}
}

// A .old left because Windows held it open goes at the next run.
func TestMakeCmdRemovesALeftOldFile(t *testing.T) {
	links := isolateLinks(t)
	windowsLinks = true
	t.Cleanup(func() { windowsLinks = runtime.GOOS == "windows" })
	f := cmdFile("ttw")
	if err := os.Link(selfPath(), f); err != nil {
		t.Skipf("no hard link here: %v", err)
	}
	if err := os.WriteFile(f+".old", []byte(upgrade.ProgramMarker), 0o755); err != nil {
		t.Fatal(err)
	}
	makeCmd("ttw", "x")
	if ents, _ := filepath.Glob(filepath.Join(links, "*.old*")); len(ents) != 0 {
		t.Errorf("left: %v", ents)
	}
}

// Off Windows a rerun of init leaves a user's .old file alone.
func TestMakeCmdKeepsOldFilesOffWindows(t *testing.T) {
	links := isolateLinks(t)
	f := cmdFile("ttw")
	if err := os.Link(selfPath(), f); err != nil {
		t.Skipf("no hard link here: %v", err)
	}
	windowsLinks = false
	t.Cleanup(func() { windowsLinks = runtime.GOOS == "windows" })
	if err := os.WriteFile(f+".old", []byte(upgrade.ProgramMarker), 0o755); err != nil {
		t.Fatal(err)
	}
	makeCmd("ttw", "x")
	if ents, _ := filepath.Glob(filepath.Join(links, "*.old*")); len(ents) != 1 {
		t.Errorf("files: %v", ents)
	}
}

// A PATH hit is the link itself when the two are the same file, however the
// path is spelled.
func TestSamePathFile(t *testing.T) {
	d := t.TempDir()
	a := filepath.Join(d, "a")
	if err := os.WriteFile(a, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// filepath.Join would clean the "." away: spell it out
	sep := string(os.PathSeparator)
	if !samePathFile(a, d+sep+"."+sep+"a") || samePathFile(a, filepath.Join(d, "missing")) || samePathFile(filepath.Join(d, "missing"), filepath.Join(d, "missing")) {
		t.Error("sameFile")
	}
	if runtime.GOOS == "windows" {
		// the file system ignores case: the spelling samePathFile exists for
		if !samePathFile(a, filepath.Join(strings.ToUpper(d), "A")) {
			t.Error("sameFile: a case-changed spelling")
		}
	}
}

// A folder that held no store before the run gets its section written fresh,
// also when it is the saved folder and --dir is not given; a store folder
// keeps its value.
func TestSaveResetsConfirmForFreshFolder(t *testing.T) {
	isolateConfig(t)
	resetStoreChoice(t)
	isolateLinks(t)
	x := filepath.Join(t.TempDir(), "x")
	cfg := "[store \"work\"]\nfolder = " + x + "\ncommand = ttw\nconfirm_commands = off\n"
	writeConfig(t, cfg)
	out := stdoutOf(t, "", func() { initPlan{name: "work", heldNoStore: true}.save(x) })
	got := readConfig(t)
	if !strings.Contains(got, "folder = "+x+"\ncommand = ttw\nconfirm_commands = on\n") {
		t.Errorf("config:\n%s", got)
	}
	if !strings.Contains(out, "confirm_commands is on again for the new folder (it was off).") {
		t.Errorf("said:\n%s", out)
	}
	writeConfig(t, cfg)
	out = stdoutOf(t, "", func() { initPlan{name: "work", heldNoStore: false}.save(x) })
	if got := readConfig(t); !strings.Contains(got, "confirm_commands = off") || strings.Contains(out, "on again") {
		t.Errorf("a store folder's value changed:\n%s\nsaid:\n%s", got, out)
	}
}

// resetConfirmAt sets on each section that saves the folder with another
// value and says the old one; a file with nothing to set is not written.
func TestResetConfirmAtSetsOnBeforeSetup(t *testing.T) {
	isolateConfig(t)
	resetStoreChoice(t)
	x := filepath.Join(t.TempDir(), "x")
	y := filepath.Join(t.TempDir(), "y")
	writeConfig(t, "[store \"main\"]\nfolder = "+y+"\nconfirm_commands = off\n\n[store \"work\"]\nfolder = "+x+"\n# mine\ncommand = ttw\nconfirm_commands = off\n")
	was, backup, err := resetConfirmAt(x)
	if err != nil || was != "off" || backup != "" {
		t.Fatalf("resetConfirmAt: %q, %q, %v", was, backup, err)
	}
	got := readConfig(t)
	if !strings.Contains(got, "folder = "+x+"\n# mine\ncommand = ttw\nconfirm_commands = on\n") ||
		!strings.Contains(got, "folder = "+y+"\nconfirm_commands = off\n") {
		t.Errorf("config:\n%s", got)
	}
	// set on already: save writes the section fresh and says the old value
	out := stdoutOf(t, "", func() { initPlan{name: "work", heldNoStore: true, confirmWas: was}.save(x) })
	if !strings.Contains(out, "confirm_commands is on again for the new folder (it was off).") {
		t.Errorf("said:\n%s", out)
	}
	before := readConfig(t)
	if was, _, err := resetConfirmAt(x); err != nil || was != "" || readConfig(t) != before {
		t.Errorf("a section on already: %q, %v\n%s", was, err, readConfig(t))
	}
}

// A section a hand wrote with no folder line is taken over, not refused with
// an empty folder.
func TestSaveTakesOverFolderlessSection(t *testing.T) {
	isolateConfig(t)
	resetStoreChoice(t)
	isolateLinks(t)
	y := filepath.Join(t.TempDir(), "y")
	writeConfig(t, "[store \"work\"]\ncommand = ttw\nconfirm_commands = off\n")
	out := stdoutOf(t, "", func() { initPlan{name: "work", withDir: true}.save(y) })
	got := readConfig(t)
	if strings.Count(got, "[store \"work\"]") != 1 || !strings.Contains(got, "folder = "+y+"\ncommand = ttw\nconfirm_commands = on\n") {
		t.Errorf("config:\n%s", got)
	}
	if !strings.Contains(out, "as store work, replacing a section with no folder line;") ||
		!strings.Contains(out, "(it was off).") || strings.Contains(out, "not saved") {
		t.Errorf("said:\n%s", out)
	}
}

// A store renamed by its topictree.yaml takes the place of a folderless
// section of the new name.
func TestRenameOntoFolderlessSection(t *testing.T) {
	isolateConfig(t)
	resetStoreChoice(t)
	isolateLinks(t)
	a := filepath.Join(t.TempDir(), "a")
	writeConfig(t, "[store \"main\"]\nfolder = "+a+"\nconfirm_commands = on\n\n[store \"work\"]\ncommand = ttw\nconfirm_commands = off\n")
	out := stdoutOf(t, "", func() { initPlan{name: "work", rename: "main", saved: true}.save(a) })
	got := readConfig(t)
	if strings.Count(got, "[store \"work\"]") != 1 || strings.Contains(got, "\"main\"") ||
		!strings.Contains(got, "folder = "+a+"\n") || !strings.Contains(got, "confirm_commands = on\n") || strings.Contains(got, "off") {
		t.Errorf("config:\n%s\nsaid:\n%s", got, out)
	}
	if !strings.Contains(out, "Renamed store main to store work") {
		t.Errorf("said:\n%s", out)
	}
}

// A section written fresh drops the comments that stood inside it; the ones
// elsewhere stay.
func TestResetDropsSectionComments(t *testing.T) {
	isolateConfig(t)
	resetStoreChoice(t)
	isolateLinks(t)
	x := filepath.Join(t.TempDir(), "x")
	writeConfig(t, "[store \"work\"]\nfolder = "+x+"\n# off for now\nconfirm_commands = off\n\n# keep me\n[pr]\ngh = gh\n")
	stdoutOf(t, "", func() { initPlan{name: "work", heldNoStore: true}.save(x) })
	got := readConfig(t)
	if strings.Contains(got, "off for now") || !strings.Contains(got, "# keep me\n[pr]") || !strings.Contains(got, "confirm_commands = on") {
		t.Errorf("config:\n%s", got)
	}
}

// The default placement holds no store folder before the run, even when the
// working folder is a store folder.
func TestHeldNoStoreDefaultPlacementInStoreFolder(t *testing.T) {
	a := storeFolderAt(t, filepath.Join(t.TempDir(), "a"))
	t.Chdir(a)
	if !heldNoStoreAt("", true) {
		t.Error("default placement from a store folder: held a store")
	}
	if heldNoStoreAt(a, false) {
		t.Error("a store folder held no store")
	}
	if !heldNoStoreAt(t.TempDir(), false) {
		t.Error("an empty folder held a store")
	}
}

// otherProgramOnPath puts a program called word first on the PATH and gives
// its path.
func otherProgramOnPath(t *testing.T, word string) string {
	t.Helper()
	d := t.TempDir()
	f := filepath.Join(d, filepath.Base(cmdFile(word)))
	if err := os.WriteFile(f, []byte("#!/bin/sh\necho another program\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", d+string(os.PathListSeparator)+os.Getenv("PATH"))
	return f
}

// A store that saved a short command keeps it when another program of that
// name comes first on the PATH, with the link made or missing: init makes no
// link and says so, where a word given with --cmd is refused.
func TestPlanCmdKeepsSavedWord(t *testing.T) {
	for _, linkMade := range []bool{false, true} {
		name := "link missing"
		if linkMade {
			name = "link made"
		}
		t.Run(name, func(t *testing.T) {
			needSymlink(t)
			isolateConfig(t)
			resetStoreChoice(t)
			isolateLinks(t)
			t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
			t.Setenv(storeDirEnv, "")
			a := storeFolderAt(t, filepath.Join(t.TempDir(), "a"))
			writeConfig(t, "[store \"main\"]\nfolder = "+a+"\ncommand = ttm\nconfirm_commands = on\n")
			if linkMade {
				if err := os.Symlink(selfPath(), cmdFile("ttm")); err != nil {
					t.Fatal(err)
				}
			}
			other := otherProgramOnPath(t, "ttm")
			resetStoreChoice(t)
			var p initPlan
			if msg := refusalOf(t, func() { p = planInit(a, false, "", true, false, false, "", "") }); msg != "" {
				t.Fatalf("refused: %s", msg)
			}
			want := "note: store main keeps its short command ttm, and " + other + " on the PATH is another program, so ttm runs that one; init makes no link (choose another with --cmd <word>)."
			if p.cmd != "" || p.cmdNote != want {
				t.Errorf("plan cmd %q, note %q; want note %q", p.cmd, p.cmdNote, want)
			}
			resetStoreChoice(t)
			if msg := refusalOf(t, func() { planInit(a, false, "", true, false, false, "ttm", "") }); !strings.Contains(msg, "--cmd ttm cannot be store main's command") {
				t.Errorf("--cmd ttm: %q", msg)
			}
		})
	}
}

// status says of a stale short command that another program hides on the PATH
// that init does not renew it, and what to do about it.
func TestStaleStatusShadowed(t *testing.T) {
	isolateConfig(t)
	resetStoreChoice(t)
	isolateLinks(t)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv(storeDirEnv, "")
	windowsLinks = true
	t.Cleanup(func() { windowsLinks = runtime.GOOS == "windows" })
	a := storeFolderAt(t, filepath.Join(t.TempDir(), "a"))
	writeConfig(t, "[store \"main\"]\nfolder = "+a+"\ncommand = ttm\nconfirm_commands = on\n")
	for _, w := range []string{"tt", "ttm"} {
		if err := os.WriteFile(cmdFile(w), []byte("xx "+upgrade.ProgramMarker+" old"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	tt := otherProgramOnPath(t, "tt")
	ttm := otherProgramOnPath(t, "ttm")
	var report statusReport
	shortCmdLines(&report, "nas")
	info, waiting := report.lines[statusInforming], report.lines[statusWaiting]
	if len(info) != 1 || !strings.Contains(info[0].text, "is a topictree of another version, and "+tt+" on the PATH is another program, so init does not renew it; topictree works without it") {
		t.Errorf("tt informing line: %+v", info)
	}
	if len(waiting) != 1 || waiting[0].group != groupSetUp || !strings.Contains(waiting[0].text, "is a topictree of another version, and "+ttm+" on the PATH is another program, so init does not renew it; choose another with topictree init --store main --cmd <word>") {
		t.Errorf("ttm setup line: %+v", waiting)
	}
}

// A store that saved a short command keeps it when a file that is not
// topictree lies where its link goes: init makes no link and says so.
func TestPlanCmdKeepsSavedWordOverAFile(t *testing.T) {
	isolateConfig(t)
	resetStoreChoice(t)
	isolateLinks(t)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv(storeDirEnv, "")
	a := storeFolderAt(t, filepath.Join(t.TempDir(), "a"))
	writeConfig(t, "[store \"main\"]\nfolder = "+a+"\ncommand = ttm\nconfirm_commands = on\n")
	if err := os.WriteFile(cmdFile("ttm"), []byte("my own script\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	var p initPlan
	if msg := refusalOf(t, func() { p = planInit(a, false, "", true, false, false, "", "") }); msg != "" {
		t.Fatalf("refused: %s", msg)
	}
	want := "note: store main keeps its short command ttm, and " + cmdFile("ttm") + " is there and is not topictree; init makes no link (choose another with --cmd <word>)."
	if p.cmd != "" || p.cmdNote != want {
		t.Errorf("plan cmd %q, note %q; want note %q", p.cmd, p.cmdNote, want)
	}
}

// A store that keeps its saved word without a link still gets tt made, or
// renewed, by that run of init.
func TestSaveMakesTtWhenTheWordIsKept(t *testing.T) {
	isolateConfig(t)
	resetStoreChoice(t)
	isolateLinks(t)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv(storeDirEnv, "")
	a := storeFolderAt(t, filepath.Join(t.TempDir(), "a"))
	writeConfig(t, "[store \"main\"]\nfolder = "+a+"\ncommand = ttm\nconfirm_commands = on\n")
	if err := os.WriteFile(cmdFile("ttm"), []byte("my own script\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	var p initPlan
	if msg := refusalOf(t, func() { p = planInit(a, false, "", true, false, false, "", "") }); msg != "" {
		t.Fatalf("refused: %s", msg)
	}
	out := stdoutOf(t, "", func() { p.save(a) })
	if !isOurs(cmdFile("tt")) {
		t.Errorf("tt was not made; said:\n%s", out)
	}
	if b, _ := os.ReadFile(cmdFile("ttm")); string(b) != "my own script\n" {
		t.Errorf("the user's file was changed: %q", b)
	}
	if !strings.Contains(out, "keeps its short command ttm") || !strings.Contains(out, "Made the command tt,") {
		t.Errorf("said:\n%s", out)
	}
}

// The version line and store_folder_from name the key that named the
// folder, not a section the file does not hold.
func TestStoreFromNamesTheOldKey(t *testing.T) {
	isolateConfig(t)
	cfg := userconf.Path()
	for _, tc := range []struct{ name, text, want string }{
		{"store_dir", "store_dir=/a\n", `store_dir in ` + cfg + `, read as [store "main"]`},
		{"store.x", "store.x=/a\n", `store.x in ` + cfg + `, read as [store "x"]`},
		{"store.main", "store.main=/a\n", `store.main in ` + cfg + `, read as [store "main"]`},
		{"section", "[store \"main\"]\nfolder = /a\n", `[store "main"] in ` + cfg},
		{"section and store_dir", "[store \"main\"]\nfolder = /a\n\nstore_dir=/b\n", `store_dir in ` + cfg + `, read as [store "main"]`},
		{"section and store_dir, the same folder", "[store \"main\"]\nfolder = /a\n\nstore_dir=/a\n", `[store "main"] in ` + cfg},
		{"primary", "store_dir=/a\nstore.x=/b\nprimary=x\n", `store.x in ` + cfg + `, read as [store "x"], the primary store`},
	} {
		writeConfig(t, tc.text)
		resetStoreChoice(t)
		if got := chooseStore().from; got != tc.want {
			t.Errorf("%s: from = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// A printed command keeps --store after its command word, or after the next
// word only when the help's forms take that word (a sub-command or a kind);
// any other word belongs to the sentence around the command.
func TestStoreCmdsLeavesTheSentenceItsWords(t *testing.T) {
	defer func(s string) { printStore = s }(printStore)
	printStore = "shop"
	for in, want := range map[string]string{
		"topictree sync pushes it.":                          "topictree sync --store shop pushes it.",
		"topictree check lists them.":                        "topictree check --store shop lists them.",
		"topictree add does not make its pages":              "topictree add --store shop does not make its pages",
		"topictree add recipe":                               "topictree add --store shop recipe",
		"topictree add incident --topic <t>":                 "topictree add --store shop incident --topic <t>",
		"topictree add note --topic <t>":                     "topictree add note --store shop --topic <t>",
		"topictree git status":                               "topictree git status --store shop",
		"topictree git -w w2 status":                         "topictree git --store shop -w w2 status",
		"topictree sync off":                                 "topictree sync off --store shop",
		"topictree topic update <a> --add-related <b>":       "topictree topic update --store shop <a> --add-related <b>",
		"topictree topic rename a b":                         "topictree topic rename --store shop a b",
		"topictree value add area x":                         "topictree value add --store shop area x",
		"run topictree sync, then topictree check file <p>.": "run topictree sync --store shop, then topictree check file --store shop <p>.",
		"topictree sync --store home pushes it":              "topictree sync --store home pushes it",
	} {
		if got := storeCmds(in); got != want {
			t.Errorf("%q\n got %q\nwant %q", in, got, want)
		}
	}
}

// Every text of the program that names a command goes through storeCmds when
// it is printed; none may take --store after a word the help gives its command
// no form for, which would print "topictree add does --store shop not ...".
func TestStoreCmdsPutsTheOptionAfterAWordOfTheHelpOnly(t *testing.T) {
	defer func(s string) { printStore = s }(printStore)
	printStore = "shop"
	words := map[string]map[string]bool{} // command -> every bare word its forms hold
	for _, e := range helpTable {
		for _, form := range e.Forms {
			f := strings.FieldsFunc(form, func(r rune) bool { return r == ' ' || r == '|' || r == '[' || r == ']' })
			if len(f) == 0 {
				continue
			}
			if words[f[0]] == nil {
				words[f[0]] = map[string]bool{}
			}
			for _, w := range f[1:] {
				words[f[0]][w] = true
			}
		}
	}
	placed := regexp.MustCompile(`topictree ([a-z][a-z-]*) ([a-z][a-z-]*) --store shop`)
	n := 0
	for _, src := range goSources(t) {
		file, err := parser.ParseFile(token.NewFileSet(), src, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			lit, ok := node.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			s, err := strconv.Unquote(lit.Value)
			if err != nil || !strings.Contains(s, "topictree ") {
				return true
			}
			for _, m := range placed.FindAllStringSubmatch(storeCmds(s), -1) {
				n++
				if !words[m[1]][m[2]] {
					t.Errorf("%s: --store lands after %q, which is no word of %q in the help:\n%s", src, m[2], m[1], storeCmds(s))
				}
			}
			return true
		})
	}
	if n == 0 {
		t.Error("no text of the program holds a sub-command to check")
	}
}
