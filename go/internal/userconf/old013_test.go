package userconf

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// Frozen copies of what 0.13.x did with the config file's text: the store
// reader (registryOf), the key reader (Read) and the short-command reader
// (storeCmdsOf). Do not change them: they stand for the binary a downgrade
// returns to.

type storeEntry013 struct {
	name string // "" for store_dir
	dir  string
}

var reStoreName013 = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

func storeNameOK013(n string) bool {
	return len(n) <= 30 && reStoreName013.MatchString(n) && n != "all"
}

func registryOf013(ls []string) (stores []storeEntry013, primary string) {
	unnamed := ""
	for _, l := range ls {
		t := strings.TrimSpace(l)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		k, v, ok := strings.Cut(t, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch {
		case k == "store_dir" && v != "":
			unnamed = v
		case k == "primary":
			primary = v
		case strings.HasPrefix(k, "store.") && v != "" && storeNameOK013(strings.TrimPrefix(k, "store.")):
			stores = append(stores, storeEntry013{strings.TrimPrefix(k, "store."), v})
		}
	}
	sort.SliceStable(stores, func(i, j int) bool { return stores[i].name < stores[j].name })
	if unnamed != "" {
		same := false
		for _, s := range stores {
			if filepath.Clean(s.dir) == filepath.Clean(unnamed) {
				same = true
			}
		}
		if !same {
			stores = append([]storeEntry013{{"", unnamed}}, stores...)
		}
	}
	return stores, primary
}

func read013(text string) map[string]string {
	out := map[string]string{}
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		if k, v, ok := strings.Cut(l, "="); ok {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return out
}

var reCmdWord013 = regexp.MustCompile(`^[a-z][a-z0-9-]{0,19}$`)

func storeCmdsOf013(text string) map[string]string {
	out := map[string]string{}
	for k, v := range read013(text) {
		if strings.HasPrefix(k, "cmd.") && reCmdWord013.MatchString(v) {
			out[strings.TrimPrefix(k, "cmd.")] = v
		}
	}
	return out
}

func effectivePrimary013(stores []storeEntry013, primary string) string {
	if len(stores) == 1 {
		return stores[0].name
	}
	for _, s := range stores {
		if s.name != "" && s.name == primary {
			return primary
		}
	}
	return ""
}

// byName013 is the store 0.13.x's --store <name> finds: a store saved under
// that name, never the one without a name.
func byName013(stores []storeEntry013, name string) (storeEntry013, bool) {
	for _, s := range stores {
		if s.name != "" && s.name == name {
			return s, true
		}
	}
	return storeEntry013{}, false
}

func TestRenderOld(t *testing.T) {
	f := exampleFile()
	f.Set("identity", "/Users/you/.codex", "Bob")
	f.Set("unknown", "foo", "bar")
	text, dropped := f.RenderOld()

	stores, primary := registryOf013(strings.Split(text, "\n"))
	want := []storeEntry013{{"main", "/Users/you/topictree/main"}, {"work", "/Users/you/topictree/work"}}
	if !reflect.DeepEqual(stores, want) || primary != "work" {
		t.Errorf("0.13.x read stores %+v primary %q from:\n%s", stores, primary, text)
	}
	if got := storeCmdsOf013(text); !reflect.DeepEqual(got, map[string]string{"work": "tw"}) {
		t.Errorf("commands %v", got)
	}
	m := read013(text)
	if m["gh"] != "/opt/homebrew/bin/gh" || m["commit_name:/Users/you/.claude"] != "Your Name" ||
		m["commit_name:/Users/you/.codex"] != "Bob" || m["foo"] != "bar" {
		t.Errorf("keys %v", m)
	}
	if strings.Contains(text, "store_dir=") || strings.Contains(text, "[") || strings.Contains(text, "confirm") {
		t.Errorf("text:\n%s", text)
	}
	wantDropped := []string{`[store "main"] confirm_commands`, `[store "work"] confirm_commands`, "[log] usage"}
	if !reflect.DeepEqual(dropped, wantDropped) {
		t.Errorf("dropped %q", dropped)
	}
	// the old format converts back to the same settings
	g, old := Parse(text)
	if !old || storeByName(g, "work").Folder != "/Users/you/topictree/work" || g.Primary() != "work" {
		t.Errorf("back: %q", g.Pairs())
	}
}

// Downgrade writes the sectioned file in the format 0.13.x reads: its store
// reader finds the stores, the primary store and the short commands; what the
// old format cannot hold is listed, and the sectioned file is kept in backups.
func TestDowngradeWritesOldFormat(t *testing.T) {
	p := home(t)
	if b, d, err := Downgrade(); err != nil || b != "" || d != nil {
		t.Fatalf("no config file: %q %q %v", b, d, err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("a missing config file was written")
	}
	if err := os.WriteFile(p, []byte(exampleText), 0o644); err != nil {
		t.Fatal(err)
	}
	backup, dropped, err := Downgrade()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	text := string(b)
	stores, primary := registryOf013(strings.Split(text, "\n"))
	want := []storeEntry013{{"main", "/Users/you/topictree/main"}, {"work", "/Users/you/topictree/work"}}
	if !reflect.DeepEqual(stores, want) || primary != "work" {
		t.Errorf("0.13.x read stores %+v primary %q from:\n%s", stores, primary, text)
	}
	if got := storeCmdsOf013(text); !reflect.DeepEqual(got, map[string]string{"work": "tw"}) {
		t.Errorf("commands %v", got)
	}
	if m := read013(text); m["gh"] != "/opt/homebrew/bin/gh" || m["commit_name:/Users/you/.claude"] != "Your Name" {
		t.Errorf("keys %v", m)
	}
	wantDropped := []string{`[store "main"] confirm_commands`, `[store "work"] confirm_commands`, "[log] usage"}
	if !reflect.DeepEqual(dropped, wantDropped) {
		t.Errorf("dropped %q", dropped)
	}
	if backup != filepath.Join(filepath.Dir(p), "backups", "config-before-downgrade") {
		t.Errorf("backup %q", backup)
	}
	if kept, err := os.ReadFile(backup); err != nil || string(kept) != exampleText {
		t.Errorf("the backup holds %q %v", kept, err)
	}
	// a file in the old format already is left alone
	if b, d, err := Downgrade(); err != nil || b != "" || d != nil {
		t.Errorf("a second downgrade: %q %q %v", b, d, err)
	}
	if again, _ := os.ReadFile(p); string(again) != text {
		t.Error("a second downgrade changed the file")
	}
	// 0.14 reads the old file with the same stores and converts it again
	if _, err := Convert(); err != nil {
		t.Fatal(err)
	}
	g := Load()
	if storeByName(g, "work").Folder != "/Users/you/topictree/work" || storeByName(g, "main").Folder != "/Users/you/topictree/main" || g.Primary() != "work" {
		t.Errorf("converted again: %q", g.Pairs())
	}
	// a second downgrade keeps the first backup and makes the next one
	backup, _, err = Downgrade()
	if err != nil || filepath.Base(backup) != "config-before-downgrade-2" {
		t.Errorf("the next downgrade's backup %q %v", backup, err)
	}

	// store main as the only store, without a name, with a short command:
	// 0.13.x gives a store without a name no short command of its own, so
	// the command is left out and said, never written as cmd.=<word>
	alone := "[store \"main\"]\nfolder = /Users/you/topictree/main\ncommand = tm\n"
	if err := os.WriteFile(p, []byte(alone), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, dropped, err = Downgrade(); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(p)
	text = string(b)
	if strings.Contains(text, "cmd.") || len(storeCmdsOf013(text)) != 0 {
		t.Errorf("a short command written for store main without a name:\n%s", text)
	}
	if stores, _ := registryOf013(strings.Split(text, "\n")); !reflect.DeepEqual(stores, []storeEntry013{{"", "/Users/you/topictree/main"}}) {
		t.Errorf("store main alone: 0.13.x read %+v from:\n%s", stores, text)
	}
	if len(dropped) != 1 || !strings.Contains(dropped[0], `[store "main"] command tm`) || !strings.Contains(dropped[0], "no short command") {
		t.Errorf("the short command left out is not said: %q", dropped)
	}
}

// The header a conversion writes above the comments it carried over is the
// program's own line: a downgrade does not count it among the user's comment
// lines it drops.
func TestDowngradeCountsUsersCommentsOnly(t *testing.T) {
	p := home(t)
	if err := os.WriteFile(p, []byte("# mine\nstore_dir=/Users/you/topictree/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Convert(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); !strings.Contains(string(b), carriedHeader) {
		t.Fatalf("the conversion wrote no header:\n%s", b)
	}
	_, dropped, err := Downgrade()
	if err != nil {
		t.Fatal(err)
	}
	if n := len(dropped); n == 0 || dropped[n-1] != "1 comment line" {
		t.Errorf("dropped %q, want the one comment line of the user's", dropped)
	}
}

// UndoDowngrade says with ErrBackupUnread that the backup could not be read.
func TestUndoDowngradeBackupUnread(t *testing.T) {
	home(t)
	missing := filepath.Join(t.TempDir(), "no-such-backup")
	err := UndoDowngrade(missing)
	if !errors.Is(err, ErrBackupUnread) || !errors.Is(err, os.ErrNotExist) {
		t.Errorf("UndoDowngrade gave %v, want ErrBackupUnread wrapping the read error", err)
	}
}

// UndoDowngrade leaves a config file written again in the sectioned format
// since the downgrade as it is, and says so with ErrRewritten.
func TestUndoDowngradeLeavesRewrittenFile(t *testing.T) {
	p := home(t)
	if err := os.WriteFile(p, []byte(exampleText), 0o644); err != nil {
		t.Fatal(err)
	}
	backup, _, err := Downgrade()
	if err != nil {
		t.Fatal(err)
	}
	newer := "[store \"other\"]\nfolder = /Users/you/topictree/other\n"
	if err := os.WriteFile(p, []byte(newer), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := UndoDowngrade(backup); !errors.Is(err, ErrRewritten) {
		t.Errorf("UndoDowngrade gave %v, want ErrRewritten", err)
	}
	if b, _ := os.ReadFile(p); string(b) != newer {
		t.Errorf("the file written since was changed:\n%s", b)
	}
	// still in the 0.13 format: put back
	again, _, err := Downgrade()
	if err != nil {
		t.Fatal(err)
	}
	if err := UndoDowngrade(again); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != newer {
		t.Errorf("not put back:\n%s", b)
	}
}

// With two or more stores, store main is written under its name, so that
// 0.13.x selects it with --store main and primary = main names it; with store
// main alone, it is the one store without a name, as 0.13.x wrote it.
func TestRenderOldStoreMain(t *testing.T) {
	f, _ := Parse("")
	f.SetPrimary("main")
	f.PutStore(Store{Name: "main", Folder: "/Users/you/topictree/main", Command: "tm", ConfirmCommands: "on"})
	f.PutStore(Store{Name: "work", Folder: "/Users/you/topictree/work", Command: "tw", ConfirmCommands: "on"})
	text, _ := f.RenderOld()
	stores, primary := registryOf013(strings.Split(text, "\n"))
	if s, ok := byName013(stores, "main"); !ok || s.dir != "/Users/you/topictree/main" {
		t.Errorf("0.13.x --store main finds no store main in %+v:\n%s", stores, text)
	}
	if p := effectivePrimary013(stores, primary); p != "main" {
		t.Errorf("0.13.x's primary store is %q:\n%s", p, text)
	}
	if got := storeCmdsOf013(text); !reflect.DeepEqual(got, map[string]string{"main": "tm", "work": "tw"}) {
		t.Errorf("commands %v", got)
	}
	if strings.Contains(text, "store_dir=") || strings.Contains(text, "cmd.=") {
		t.Errorf("store main written without its name:\n%s", text)
	}
	g, _ := Parse(text)
	if storeByName(g, "main").Folder != "/Users/you/topictree/main" || storeByName(g, "main").Command != "tm" || g.Primary() != "main" || len(g.Stores()) != 2 {
		t.Errorf("back: %q", g.Pairs())
	}

	one, _ := Parse("")
	one.PutStore(Store{Name: "main", Folder: "/Users/you/topictree/main", ConfirmCommands: "on"})
	text, _ = one.RenderOld()
	if stores, _ := registryOf013(strings.Split(text, "\n")); !reflect.DeepEqual(stores, []storeEntry013{{"", "/Users/you/topictree/main"}}) || strings.Contains(text, "store.main") {
		t.Errorf("store main alone: 0.13.x read %+v from:\n%s", stores, text)
	}
}
