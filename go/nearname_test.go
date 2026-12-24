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

// hitsText writes hits as node: spelling/kind/by/same, one hit a line.
func hitsText(hs []nameHit) string {
	kinds := map[nameKind]string{nameCurrent: "current", nameEarlier: "earlier", nameOther: "other"}
	var out []string
	for _, h := range hs {
		s := h.Node.Name + ":"
		for _, m := range h.Matches {
			same := "plural"
			if m.Same {
				same = "same"
			}
			s += fmt.Sprintf(" [%s %s by %s, %s]", m.Spelling, kinds[m.Kind], m.By, same)
		}
		out = append(out, s)
	}
	return strings.Join(out, "\n")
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
		{"hero", "heroes"}, {"buzz", "buzzes"}, {"brush", "brushes"}, {"church", "churches"},
		{"series", "serie"}, {"series", "sery"}, {"NAS", "nas"}, {"ceiling-light", "ceiling light"},
		{"ceiling_light", "Ceiling Light"}, {"x-1-2", "x-1-2"}, {"café", "CAFÉ"},
		{"x-1-2", "x 1 2"}, {"x-1-2", "x_1__2"}, {"x-1-2", "x-1--2"}, {"x-1-2", "x 1 - 2"}, {"x-1-a", "x-1-a"}, {"x-1-a", "x1a"}, {"x-a-1", "xa1"},
	}
	not := [][2]string{
		{"nas", "nas-1"}, {"wall-switch", "wall-switch-kitchen"}, {"plan", "planes"}, {"x-1-2", "x-12"},
		{"x-1--2", "x-12"}, {"x 1 - 2", "x12"},
		{"as", "a"}, {"x1s", "x1"}, {"serie", "sery"}, {"glass", "glas"}, {"-", "_"}, {"é", "és"}, {"cafés", "café"},
		{"hero", "heroe"}, {"pot", "potes"}, {"bus", "buss"},
	}
	for _, p := range alike {
		for _, q := range [][2]string{p, {p[1], p[0]}} {
			if h := keyTree(q[0]).nameIndex().near(q[1]); len(h) != 1 {
				t.Errorf("%q and %q should be alike: %v", q[0], q[1], h)
			}
		}
	}
	for _, p := range not {
		for _, q := range [][2]string{p, {p[1], p[0]}} {
			if spellKey(q[0]) == "" {
				continue
			}
			if h := keyTree(q[0]).nameIndex().near(q[1]); len(h) != 0 {
				t.Errorf("%q and %q should not be alike: %v", q[0], q[1], hitNames(h))
			}
		}
	}
	// A name that is empty once spaces and hyphens are gone asks and hits nothing.
	if h := keyTree("a", "-", "x").nameIndex().near("-", " ", "_-_", ""); len(h) != 0 {
		t.Errorf("an empty key hit %v", hitNames(h))
	}
}

// A hit holds every match, in the order the doc comment gives.
func TestNameHitMatches(t *testing.T) {
	tr := keyTree("switch", "lamp", "bulb", "port", "torch")
	tr.nodes["switch"].state = &TopicState{Names: []string{"wall switches", "Zeta", "light-switch"}}
	tr.alias["old-lamps"] = tr.nodes["lamp"]
	tr.nodes["lamp"].state = &TopicState{Names: []string{"lamps"}}
	tr.nodes["bulb"].state = &TopicState{Names: []string{"lamps"}}
	tr.nodes["torch"].state = &TopicState{Names: []string{"torch", "torches"}}
	tr.alias["globe"] = tr.nodes["port"]
	tr.nodes["port"].state = &TopicState{Names: []string{"globes", "Globes"}}
	ix := tr.nameIndex()
	for _, c := range []struct {
		ask  []string
		want string
	}{
		// the current name does not hide the name held, and the other way round
		{[]string{"lamps"}, "bulb: [lamps other by lamps, same]\nlamp: [lamp current by lamps, plural] [lamps other by lamps, same]"},
		{[]string{"lamp"}, "bulb: [lamps other by lamp, plural]\nlamp: [lamp current by lamp, same] [lamps other by lamp, plural]"},
		// no current name matches: an earlier name goes before a held one
		{[]string{"torches"}, "torch: [torch current by torches, plural] [torches other by torches, same] [torch other by torches, plural]"},
		{[]string{"globe"}, "port: [globe earlier by globe, same] [Globes other by globe, plural] [globes other by globe, plural]"},
		// the order asked comes first
		{[]string{"switches", "Wall-Switch"}, "switch: [switch current by switches, plural] [wall switches other by Wall-Switch, plural]"},
		{[]string{"Wall-Switch", "switches"}, "switch: [wall switches other by Wall-Switch, plural] [switch current by switches, plural]"},
		{[]string{"old lamp"}, "lamp: [old-lamps earlier by old lamp, plural]"},
		{[]string{"OLD-LAMPS"}, "lamp: [old-lamps earlier by OLD-LAMPS, same]"},
		{[]string{"ZETA", "zeta"}, "switch: [Zeta other by ZETA, same] [Zeta other by zeta, same]"},
		{[]string{"port"}, "port: [port current by port, same]"},
	} {
		if got := hitsText(ix.near(c.ask...)); got != c.want {
			t.Errorf("near(%q):\n%s\nwant\n%s", c.ask, got, c.want)
		}
	}
	// Match gives the first of a kind and a relation.
	h := ix.near("lamps")[1]
	if m, ok := h.Match(nameOther, true); !ok || m.Spelling != "lamps" {
		t.Errorf("Match(other, same): %+v", m)
	}
	if _, ok := h.Match(nameEarlier, true); ok {
		t.Error("Match found no earlier name and said it did")
	}
	// The hits are ordered by node name.
	if got := hitNames(ix.near("lamps", "light switch")); got != "bulb,lamp,switch" {
		t.Errorf("order: %s", got)
	}
}

// A store as the whole read, the narrowed read that writes use and the tree
// the index folds each give the same hits, whatever happened to a topic.
func TestNameIndexOfAStore(t *testing.T) {
	files := map[string]string{
		settingsFile:    head3 + folders3,
		"lists/area.md": "- storage: Disks.\n- media: Old. (was: tapes) (retired)\n- ports: Sockets. (was: jacks)\n",
	}
	const (
		a6 = "20261110-090500-nas-00a6"
		a7 = "20261110-090600-nas-00a7"
		b1 = "20261110-100000-nas-00b1"
		b2 = "20261110-100100-nas-00b2"
		b3 = "20261110-100200-nas-00b3"
		b4 = "20261110-100300-nas-00b4"
	)
	for id, r := range map[string][3]string{
		a1: {"topic", "slug: wall-switch\nunder: storage\nnames: [light switch]\n", "A switch."},
		a2: {"topic", "slug: plug\nunder: storage\n", "A plug."},
		a3: {"topic", "slug: outlet\nunder: storage\nnames: [mains]\n", "An outlet."},
		a4: {"topic", "slug: outlet\nfrom: [plug]\nop: merge\n", ""},
		a5: {"topic", "slug: socket\nunder: storage\n", "A socket."},
		a6: {"topic", "slug: socket\nfrom: [outlet]\nop: merge\nnames: [mains]\n", ""},
		a7: {"topic", "slug: sockets\nfrom: [socket]\nop: rename\n", ""},
		b1: {"topic", "slug: wall-switches\nunder: storage\ntest: yes\n", "Only a test."},
		b2: {"topic", "slug: plain\nunder: storage\n", "A topic."},
		b3: {"topic", "slug: plain-test\nunder: storage\ntest: yes\n", "A test topic."},
		b4: {"topic", "slug: plain-tests\nfrom: [plain-test]\nop: rename\ntest: yes\n", ""},
	} {
		files[recPath(id)] = recText(id, r[0], r[1], r[2])
	}
	storeIn(t, files)
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "store", "--no-verify"}} {
		gitIn(t, ".", args...)
	}
	head, err := git("rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	base, err := treeSource(head)
	if err != nil {
		t.Fatal(err)
	}
	side := sideAt(base)
	if side == nil || side.ls == nil {
		t.Skip("the store has no index")
	}
	whole := loadStore(base)
	trees := map[string]*topicTree{
		"read whole": &whole.Cat.topicTree,
		"narrowed":   &side.store(nil).Cat.topicTree,
		"folded":     side.v.fold(side.s, side.ls),
	}
	want := map[string]string{
		"wall switches": "wall-switch: [wall-switch current by wall switches, plural]",
		"Light-Switch":  "wall-switch: [light switch other by Light-Switch, same]",
		"plug":          "sockets: [plug earlier by plug, same]",
		"outlets":       "sockets: [outlet earlier by outlets, plural]",
		"socket":        "sockets: [sockets current by socket, plural] [socket earlier by socket, same]",
		"mains":         "sockets: [mains other by mains, same]",
		"port":          "ports: [ports current by port, plural]",
		"jack":          "ports: [jacks earlier by jack, plural]",
		"medias":        "",
		"media":         "",
		"tape":          "",
		"tapes":         "",
		"plain-tests":   "",
		"plain-test":    "",
		"plain":         "plain: [plain current by plain, same]",
	}
	for name, tr := range trees {
		ix := tr.nameIndex()
		for ask, w := range want {
			if got := hitsText(ix.near(ask)); got != w {
				t.Errorf("%s: near(%q):\n%s\nwant\n%s", name, ask, got, w)
			}
		}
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
