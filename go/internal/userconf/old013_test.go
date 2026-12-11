package userconf

import (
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

func TestRenderOld(t *testing.T) {
	f := exampleFile()
	f.Set("identity", "/Users/you/.codex", "Bob")
	f.Set("unknown", "foo", "bar")
	text, dropped := f.RenderOld()

	stores, primary := registryOf013(strings.Split(text, "\n"))
	want := []storeEntry013{{"", "/Users/you/topictree/main"}, {"work", "/Users/you/topictree/work"}}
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
	if strings.Contains(text, "store.main") || strings.Contains(text, "[") || strings.Contains(text, "confirm") {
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
	want := []storeEntry013{{"", "/Users/you/topictree/main"}, {"work", "/Users/you/topictree/work"}}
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
}
