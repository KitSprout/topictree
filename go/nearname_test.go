package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// keyTree is a tree of bare topics for the rule's tests.
func keyTree(names ...string) *topicTree {
	t := &topicTree{nodes: map[string]*TreeNode{}, alias: map[string]*TreeNode{}}
	for _, n := range names {
		t.nodes[n] = &TreeNode{Name: n}
	}
	return t
}

func hitNames(hs []nameHit) string {
	var out []string
	for _, h := range hs {
		out = append(out, h.Node.Name)
	}
	return strings.Join(out, ",")
}

func TestNameLikeness(t *testing.T) {
	alike := [][2]string{
		{"wall-switch", "wall-switches"}, {"wall-switch", "wallswitch"}, {"wallswitch", "wall-switches"},
		{"port", "ports"}, {"glass", "glasses"}, {"bus", "buses"}, {"gas", "gases"}, {"plane", "planes"},
		{"news", "new"}, {"box", "boxes"}, {"battery", "batteries"}, {"class", "classes"},
		{"series", "serie"}, {"series", "sery"}, {"NAS", "nas"}, {"ceiling-light", "ceiling light"},
		{"ceiling_light", "Ceiling Light"}, {"x-1-2", "x-1-2"}, {"café", "CAFÉ"},
	}
	not := [][2]string{
		{"nas", "nas-1"}, {"wall-switch", "wall-switch-kitchen"}, {"plan", "planes"}, {"x-1-2", "x-12"},
		{"as", "a"}, {"x1s", "x1"}, {"serie", "sery"}, {"glass", "glas"}, {"", "s"}, {"-", "_"}, {"é", "és"}, {"cafés", "café"},
	}
	for _, p := range alike {
		for _, q := range [][2]string{p, {p[1], p[0]}} {
			ix := keyTree(q[0]).nameIndex()
			if h := ix.near(q[1]); len(h) != 1 {
				t.Errorf("%q and %q should be alike: %v", q[0], q[1], h)
			}
		}
	}
	for _, p := range not {
		for _, q := range [][2]string{p, {p[1], p[0]}} {
			if q[0] == "" || spellKey(q[0]) == "" {
				continue
			}
			ix := keyTree(q[0]).nameIndex()
			if h := ix.near(q[1]); len(h) != 0 {
				t.Errorf("%q and %q should not be alike: %v", q[0], q[1], hitNames(h))
			}
		}
	}
	// A name that is empty once spaces and hyphens are gone asks and hits nothing.
	if h := keyTree("a", "-", "x").nameIndex().near("-", " ", "_-_", ""); len(h) != 0 {
		t.Errorf("an empty key hit %v", hitNames(h))
	}
}

func TestNameHitDetails(t *testing.T) {
	tr := keyTree("switch", "lamp", "port")
	tr.nodes["switch"].state = &TopicState{Names: []string{"wall switches", "Zeta", "light-switch"}}
	tr.alias["old-lamps"] = tr.nodes["lamp"]
	hs := tr.nameIndex().near("Wall-Switch", "switches", "lamps")
	if len(hs) != 2 || hs[0].Node.Name != "lamp" || hs[1].Node.Name != "switch" {
		t.Fatalf("hits: %v", hitNames(hs))
	}
	if h := hs[0]; h.Spelling != "old-lamps" || h.Kind != nameEarlier || h.By != "lamps" || h.Same {
		// "lamps" is the plural of "lamp", the node's current name: preferred
		if h.Spelling != "lamp" || h.Kind != nameCurrent || h.By != "lamps" || h.Same {
			t.Errorf("lamp hit: %+v", h)
		}
	}
	if h := hs[1]; h.Spelling != "switch" || h.Kind != nameCurrent || h.By != "switches" || h.Same {
		t.Errorf("switch hit: %+v", h)
	}
	// Only another name matches: the kind says which.
	hs = tr.nameIndex().near("Wall Switch")
	if len(hs) != 1 || hs[0].Kind != nameOther || hs[0].Spelling != "wall switches" || hs[0].Same {
		t.Errorf("other name: %+v", hs)
	}
	hs = tr.nameIndex().near("old lamp")
	if len(hs) != 1 || hs[0].Kind != nameEarlier || hs[0].Spelling != "old-lamps" || hs[0].Same {
		t.Errorf("earlier name: %+v", hs)
	}
	hs = tr.nameIndex().near("OLD-LAMPS")
	if len(hs) != 1 || !hs[0].Same || hs[0].By != "OLD-LAMPS" {
		t.Errorf("same key: %+v", hs)
	}
	// A topic asked with its own name hits itself.
	if hs = tr.nameIndex().near("port"); len(hs) != 1 || hs[0].Node.Name != "port" {
		t.Errorf("own name: %+v", hs)
	}
	// Two spellings of other kinds: the first by alphabet.
	tr.nodes["port"].state = &TopicState{Names: []string{"Harbour 2", "harbours", "Harbours"}}
	hs = tr.nameIndex().near("harbour")
	if len(hs) != 1 || hs[0].Spelling != "Harbours" {
		t.Errorf("first by alphabet: %+v", hs)
	}
}

func TestNameIndexOfAStore(t *testing.T) {
	base := map[string]string{
		settingsFile:    head3 + folders3,
		"lists/area.md": "- storage: Disks.\n- media: Old. (retired)\n- ports: Sockets.\n",
	}
	c := catalogOf(t, base, map[string][3]string{
		a1: {"topic", "slug: wall-switch\nunder: storage\nnames: [light switch]\n", "A switch."},
		a2: {"topic", "slug: socket\nunder: storage\n", "A socket."},
		a3: {"topic", "slug: sockets\nfrom: [socket]\nop: merge\n", ""},
		a4: {"topic", "slug: wall-switches\nunder: storage\ntest: yes\n", "Only a test."},
		a5: {"topic", "slug: sockets\nnames: [outlets]\nunder: storage\n", ""},
	}, nil)
	ix := c.topicTree.nameIndex()
	for ask, want := range map[string]string{
		"wall switches": "wall-switch", // the test topic wall-switches is in no hit
		"Light-Switch":  "wall-switch",
		"socket":        "sockets", // the merged topic's name leads to the topic it became
		"outlet":        "sockets",
		"port":          "ports",
		"medias":        "", // a retired value
		"media":         "",
	} {
		if got := hitNames(ix.near(ask)); got != want {
			t.Errorf("near(%q) = %q, want %q", ask, got, want)
		}
	}
	if h := ix.near("socket"); len(h) != 1 || h[0].Kind != nameCurrent && h[0].Kind != nameEarlier || h[0].Same != (h[0].Spelling == "socket") {
		t.Errorf("merged name: %+v", h)
	}
	// The topic written with --test is compared with nothing.
	if got := hitNames(ix.near("wall-switches", "wall-switch")); got != "wall-switch" {
		t.Errorf("test topic: %q", got)
	}
	// The tree the index folds from its topic records knows it the same way.
	if got := ix.near("wall-switches"); len(got) != 1 {
		t.Errorf("test topic hit: %v", got)
	}
}

func TestNameIndexIsFast(t *testing.T) {
	const n = 3000
	tr := keyTree()
	var names []string
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("topic-%d-name", i)
		names = append(names, name)
		tr.nodes[name] = &TreeNode{Name: name}
	}
	start := time.Now()
	ix := tr.nameIndex()
	for _, name := range names {
		if h := ix.near(name + "s"); len(h) != 1 || h[0].Node.Name != name {
			t.Fatalf("near(%s): %v", name, hitNames(h))
		}
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("3,000 asks took %v", d)
	}
}
