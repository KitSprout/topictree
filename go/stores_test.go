package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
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
	if len(stores) != 1 || stores[0] != (storeEntry{"main", "/a"}) || primary != "" {
		t.Errorf("registry() = %v, %q", stores, primary)
	}
	if storeName("") != "main" || storeName("work") != "work" {
		t.Errorf("storeName: %q %q", storeName(""), storeName("work"))
	}
}

// Store main takes the refusals a named store gets: a named store beside it
// is added, a second unnamed store (or one named main) is refused, and --cmd
// and --primary work on it.
func TestPlanInitMainBesideNamed(t *testing.T) {
	isolateConfig(t)
	resetStoreChoice(t)
	t.Setenv("TT_TEST_LINK_DIR", t.TempDir())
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
	t.Setenv("TT_TEST_LINK_DIR", t.TempDir())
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
	links := t.TempDir()
	t.Setenv("TT_TEST_LINK_DIR", links)
	d := t.TempDir()
	writeConfig(t, "[store \"x\"]\nfolder = "+filepath.Join(d, "a")+"\n\n[store \"x\"]\nfolder = "+filepath.Join(d, "b")+"\n")
	msg := refusalOf(t, func() { planInit(filepath.Join(d, "a"), true, "x", true, false, false, "", "") })
	if !strings.Contains(msg, "two different folders") || !strings.Contains(msg, filepath.Join(d, "b")) {
		t.Errorf("two folders: %q", msg)
	}
	writeConfig(t, "")
	if err := os.WriteFile(filepath.Join(links, "ttm"), []byte("other\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if msg := refusalOf(t, func() { planInit(filepath.Join(d, "c"), false, "", true, false, false, "", "") }); msg != "" {
		t.Errorf("unsaved folder refused: %s", msg)
	}
}
