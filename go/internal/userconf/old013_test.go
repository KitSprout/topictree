package userconf

import (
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
