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

// likelyStore is a store whose tree has a value that was renamed, topics with
// other names, a merge, a plural, a detail level, and a test topic.
func likelyStore() *Store {
	const (
		a6 = "20261110-090500-nas-00a6"
		a7 = "20261110-090600-nas-00a7"
	)
	files := map[string]string{
		settingsFile:    head3 + folders3,
		"lists/area.md": "- storage: Disks.\n- ports: Sockets. (was: jacks)\n",
	}
	return loadStore(mem(withRecords(files, map[string][3]string{
		a1: {"topic", "slug: wall-switch\nunder: storage\nnames: [light switch, lamp switch]\n", "A switch."},
		a2: {"topic", "slug: dimmer\nunder: storage\nnames: [lamp switch]\n", "A dimmer."},
		a3: {"topic", "slug: plug\nunder: storage\n", "A plug."},
		a4: {"topic", "slug: outlet\nunder: storage\n", "An outlet."},
		a5: {"topic", "slug: outlet\nfrom: [plug]\nop: merge\n", ""},
		a6: {"topic", "slug: cables\nunder: storage\nnames: [wire]\n", "Cables."},
		a7: {"topic", "slug: tests\nunder: storage\ntest: yes\n", "Only a test."},
	})))
}

func TestLikelyName(t *testing.T) {
	c := likelyStore().Cat
	ix := c.indexed().topicTree().nameIndex()
	for _, tc := range []struct {
		ask, want string
		ok        func(*TreeNode) bool
	}{
		{"light-switch", "It is another name of wall-switch: use that.", nil},
		{"Lamp Switch", "It is another name of dimmer and of wall-switch: use the one that fits.", nil},
		{"wall-switches", "The tree has wall-switch, nearly the same name: use it if it is the same thing.", nil},
		{"Wall switch", "The tree has wall-switch, nearly the same name: use it if it is the same thing.", nil},
		{"plugs", "The tree has outlet (\"plug\"), nearly the same name: use it if it is the same thing.", nil},
		{"jack", "The tree has ports (\"jacks\"), nearly the same name: use it if it is the same thing.", nil},
		{"wires", "The tree has cables (\"wire\"), nearly the same name: use it if it is the same thing.", nil},
		{"port", "The tree has ports, nearly the same name: use it if it is the same thing.", nil},
		{"Ports", "The tree has ports, nearly the same name: use it if it is the same thing.", nil},
		{"outlets", "The tree has outlet, nearly the same name: use it if it is the same thing.", nil},
		// a name held in names: is said, not the nearly equal ones
		{"lamp-switches", "The tree has dimmer (\"lamp switch\") and wall-switch (\"lamp switch\"), nearly the same names: use one of them if it is the same thing.", nil},
		// nothing: a stranger, a test topic, a node the key cannot take
		{"router", "", nil},
		{"test", "", nil},
		{"port", "", func(n *TreeNode) bool { return !n.Closed }},
		{"wall-switches", "", func(n *TreeNode) bool { return n.Closed }},
		{"", "", nil},
	} {
		if got := likelyName(ix, tc.ask, tc.ok); got != tc.want {
			t.Errorf("likelyName(%q):\n%s\nwant\n%s", tc.ask, got, tc.want)
		}
	}
	names := keyTree("a1", "a2", "a3")
	for _, n := range names.nodes {
		n.state = &TopicState{Node: n, Names: []string{"mark"}}
	}
	want := "It is another name of a1, of a2 and of a3: use the one that fits."
	if got := likelyName(names.nameIndex(), "Mark", nil); got != want {
		t.Errorf("three holders:\n%s\nwant\n%s", got, want)
	}
}

// A refusal of an unknown topic says which topic is likely meant, in a write
// before today's advice; what another store holds follows it without that
// advice; the index is built for a refusal only.
func TestRefusalNamesTheLikelyTopic(t *testing.T) {
	sto := likelyStore()
	rel := recPath(a1)
	node := func(key, v string) Problem {
		p := newProblem(rel, 1, "rec-node", fixed(key), v)
		p.Name, p.Key, p.rec = v, key, &RecordFile{Kind: "note"}
		return p
	}
	got := refusalLines(sto, []Problem{node("topic", "wall-switches"), node("topic", "router")}, rel)
	want := "topic: 'wall-switches' is not in the store's tree. The tree has wall-switch, nearly the same name: use it if it is the same thing. Otherwise: " +
		storeCmds(node("topic", "x").Fix) + "\n" +
		"topic: 'router' is not in the store's tree. Fix: " + storeCmds(node("topic", "x").Fix) + "\nNothing written."
	if got != want {
		t.Errorf("refusal:\n%s\nwant:\n%s", got, want)
	}
	// without a store, and for a problem that is no unknown topic, as before
	other := newProblem(rel, 1, "rec-required", fixed("room"))
	if a, b := refusalLines(nil, []Problem{node("topic", "wall-switches"), other}, rel), refusalLines(sto, []Problem{other}, rel); !strings.Contains(a, "Fix: ") || strings.Contains(a, "nearly") || strings.Contains(b, "nearly") {
		t.Errorf("no store, other problem:\n%s\n%s", a, b)
	}
}

func TestTakes(t *testing.T) {
	c := loadStore(mem(withRecords(map[string]string{
		settingsFile:     head3 + folders3 + "detail: true\ntree:\n  levels: [group, domain, part]\n",
		"lists/group.md": "- hardware: Boards.\n\t- sensor: Sensors.\n\t\t- imu: Inertial.\n- software: Tools.\n",
	}, map[string][3]string{
		a1: {"topic", "slug: board\nunder: sensor\n", "A board."},
		a2: {"topic", "slug: chip\nunder: board\n", "Below the detail level."},
	}))).Cat
	node := func(n string) *TreeNode { return c.resolve(n) }
	for _, tc := range []struct {
		key    string
		topic  bool
		node   string
		wanted bool
	}{
		{"topic", false, "hardware", true},
		{"topic", false, "sensor", true},
		{"topic", false, "imu", false},
		{"topic", false, "board", false},
		{"detail", false, "imu", true},
		{"detail", false, "sensor", false},
		{"detail", false, "board", false},
		{"also", true, "hardware", true},
		{"also", true, "sensor", false},
		{"also", true, "board", false},
		{"under", true, "sensor", true},
		{"under", true, "imu", false},
	} {
		n := node(tc.node)
		if n == nil {
			t.Fatalf("no node %s", tc.node)
		}
		if got := c.takes(tc.key, tc.topic, nil)(n); got != tc.wanted {
			t.Errorf("%s of a topic record %v takes %s: %v, want %v", tc.key, tc.topic, tc.node, got, tc.wanted)
		}
	}
	// a detail with the record's topic known is a child of that topic, open or closed
	for _, tc := range []struct {
		top, node string
		wanted    bool
	}{
		{"sensor", "imu", true},
		{"sensor", "board", true},
		{"sensor", "sensor", false},
		{"hardware", "sensor", true},
		{"hardware", "imu", false},
		{"software", "sensor", false},
	} {
		if got := c.takes("detail", false, node(tc.top))(node(tc.node)); got != tc.wanted {
			t.Errorf("detail of %s takes %s: %v, want %v", tc.top, tc.node, got, tc.wanted)
		}
	}
	if c.takes("also", false, nil) != nil || c.takes("related", true, nil) != nil {
		t.Error("also of another record and related take every node")
	}
}

// nearNotesStore is a store with a detail level and topics of every kind of
// name: other names, an earlier name, a topic with a related one.
func nearNotesStore() *Catalog {
	const (
		a6 = "20261110-090500-nas-00a6"
		a7 = "20261110-090600-nas-00a7"
		a8 = "20261110-090700-nas-00a8"
		a9 = "20261110-090800-nas-00a9"
	)
	return loadStore(mem(withRecords(map[string]string{
		settingsFile:     head3 + folders3 + "detail: true\ntree:\n  levels: [group, domain, part]\n",
		"lists/group.md": "- hardware: Boards.\n\t- sensor: Sensors.\n\t\t- imu: Inertial.\n\t\t- tof\n- software: Tools.\n",
	}, map[string][3]string{
		a1: {"topic", "slug: motor\nunder: hardware\nnames: [engine, \"drive unit\"]\n", "A motor."},
		a2: {"topic", "slug: gear\nunder: hardware\n", "A gear."},
		a3: {"topic", "slug: cog\nunder: hardware\n", "A cog."},
		a4: {"topic", "slug: fan\nunder: hardware\nrelated: [motors]\n", "A fan."},
		a5: {"topic", "slug: motors\nunder: hardware\n", "Motors."},
		a6: {"topic", "slug: pump\nunder: hardware\n", "<b>A pump</b>\x1b[31m."},
		a7: {"topic", "slug: cog\nfrom: [gear]\nop: merge\n", ""},
		a8: {"topic", "slug: fanz\nunder: hardware\ntest: yes\n", "Only a test."},
		a9: {"topic", "slug: gizmo\nunder: hardware\n", "Two stops.."},
	}))).Cat
}

func TestNearNotes(t *testing.T) {
	c := nearNotesStore()
	tree := c.indexed().topicTree()
	node := tree.resolve
	two := func(self, other string) string {
		return "If they are two things: topictree topic update " + self + " --add-related " + other + " </dev/null ends this note."
	}
	merge := func(self, other string) string {
		return " If they are one, ask the user, then: topictree topic merge " + self + " " + other + " </dev/null (only the user can have a merge undone)."
	}
	for _, tc := range []struct {
		name string
		ask  nearAsk
		want []string
	}{
		{"only one full stop of a description is left out", nearAsk{self: "gizmos", slug: true, asked: []string{"gizmos"}},
			[]string{"note: gizmos is nearly the same name as the topic gizmo (Two stops.). " + two("gizmos", "gizmo") + merge("gizmos", "gizmo")}},
		{"a topic written for testing is told nothing", nearAsk{self: "fanz", node: node("fanz"), asked: []string{"motors"}}, nil},
		{"a name near nothing", nearAsk{self: "motor-x", slug: true, asked: []string{"motor-x"}}, nil},
		{"a plural of a topic's name", nearAsk{self: "pumps", slug: true, asked: []string{"pumps"}},
			[]string{"note: pumps is nearly the same name as the topic pump (<b>A pump</b>\\x1b[31m). " + two("pumps", "pump") + merge("pumps", "pump")}},
		{"another spelling of its other name", nearAsk{self: "drive-unit", slug: true, asked: []string{"drive-unit"}},
			[]string{`note: drive-unit is nearly the same as motor's other name "drive unit" (A motor). ` + two("drive-unit", "motor") + merge("drive-unit", "motor")}},
		{"an earlier name", nearAsk{self: "gears", slug: true, asked: []string{"gears"}},
			[]string{`note: gears is nearly the same as cog's earlier name "gear" (A cog). ` + two("gears", "cog") + merge("gears", "cog")}},
		{"one of the new topic's other names, near a name", nearAsk{self: "tool", asked: []string{"engines"}},
			[]string{`note: tool's other name "engines" is nearly the same as motor's other name "engine" (A motor). ` + two("tool", "motor") + merge("tool", "motor")}},
		{"one of the new topic's other names, near a current name", nearAsk{self: "tool", asked: []string{"pump"}},
			[]string{"note: tool's other name \"pump\" is nearly the same name as the topic pump (<b>A pump</b>\\x1b[31m). " + two("tool", "pump") + merge("tool", "pump")}},
		{"several hits, in the order of the nodes", nearAsk{self: "tool", asked: []string{"gears", "motors"}},
			[]string{
				`note: tool's other name "gears" is nearly the same as cog's earlier name "gear" (A cog). ` + two("tool", "cog") + merge("tool", "cog"),
				`note: tool's other name "motors" is nearly the same name as the topic motor (A motor). ` + two("tool", "motor") + merge("tool", "motor"),
				`note: tool's other name "motors" is nearly the same name as the topic motors (Motors). ` + two("tool", "motors") + merge("tool", "motors"),
			}},
		// the topic itself, under any name it has or had, is not told
		{"the topic itself, by its own name", nearAsk{self: "motor", node: node("motor"), asked: []string{"motors", "engines"}},
			[]string{`note: motor's other name "motors" is nearly the same name as the topic motors (Motors). ` + two("motor", "motors") + merge("motor", "motors")}},
		{"the topic itself, by an earlier name", nearAsk{self: "cogs", node: node("cog"), slug: true, asked: []string{"cogs"}}, nil},
		// a related: in either topic ends it, and the one of this call too
		{"a related: of the call", nearAsk{self: "motorz", slug: true, asked: []string{"motors"}, related: []string{"motor", "motors"}}, nil},
		{"a related: of the call, by an earlier name", nearAsk{self: "gearz", slug: true, asked: []string{"gears"}, related: []string{"gear"}}, nil},
		{"a related: of the topic", nearAsk{self: "fan", node: node("fan"), asked: []string{"motor"}, related: []string{"motors"}}, []string{"note: fan's other name \"motor\" is nearly the same name as the topic motor (A motor). " + two("fan", "motor") + merge("fan", "motor")}},
		{"a related: of the other topic names it", nearAsk{self: "motors", node: node("motors"), asked: []string{"fan"}}, nil},
	} {
		got := c.nearNotes(tree, tc.ask)
		if strings.Join(got, "\n") != strings.Join(tc.want, "\n") {
			t.Errorf("%s:\n%s\nwant\n%s", tc.name, strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
		}
	}
	// A command that asks nothing builds no index.
	if got := c.nearNotes(nil, nearAsk{self: "motor"}); got != nil {
		t.Errorf("nothing asked: %v", got)
	}
}

// A value of the tree's list is told with the command that counts the topic
// under it, and at the detail level, where no topic hangs, with the refile
// that moves what was filed.
func TestNearNotesOfValues(t *testing.T) {
	c := nearNotesStore()
	tree := c.indexed().topicTree()
	for _, tc := range []struct {
		name string
		ask  nearAsk
		want []string
	}{
		{"two levels above the detail level", nearAsk{self: "hardwares", slug: true, asked: []string{"hardwares"}},
			[]string{"note: hardwares is nearly the same name as hardware (Boards), a value of the tree's list. If they are two things: topictree topic update hardwares --add-related hardware </dev/null ends this note. If they are one, file under hardware, and: topictree topic update hardwares --under hardware --add-related hardware </dev/null."}},
		{"just above the detail level", nearAsk{self: "sensors", slug: true, asked: []string{"sensors"}},
			[]string{"note: sensors is nearly the same name as sensor (Sensors), a value of the tree's list. If they are two things: topictree topic update sensors --add-related sensor </dev/null ends this note. If they are one, file with --topic sensor; move what was filed: topictree refile <id> --topic sensor <<'EOF' (why) EOF; then topictree topic update sensors --add-related sensor </dev/null ends this note."}},
		{"at the detail level", nearAsk{self: "imus", slug: true, asked: []string{"imus"}},
			[]string{"note: imus is nearly the same name as imu (Inertial), a value of the tree's list. If they are two things: topictree topic update imus --add-related imu </dev/null ends this note. If they are one, file with --topic sensor --detail imu; move what was filed: topictree refile <id> --topic sensor --detail imu <<'EOF' (why) EOF; then topictree topic update imus --add-related imu </dev/null ends this note."}},
		{"a value with no definition", nearAsk{self: "tofs", slug: true, asked: []string{"tofs"}},
			[]string{"note: tofs is nearly the same name as tof, a value of the tree's list. If they are two things: topictree topic update tofs --add-related tof </dev/null ends this note. If they are one, file with --topic sensor --detail tof; move what was filed: topictree refile <id> --topic sensor --detail tof <<'EOF' (why) EOF; then topictree topic update tofs --add-related tof </dev/null ends this note."}},
		{"one of the other names, near a value", nearAsk{self: "board", asked: []string{"softwares"}},
			[]string{"note: board's other name \"softwares\" is nearly the same name as software (Tools), a value of the tree's list. If they are two things: topictree topic update board --add-related software </dev/null ends this note. If they are one, file under software, and: topictree topic update board --under software --add-related software </dev/null."}},
		{"a related: to the value ends it", nearAsk{self: "imus", slug: true, asked: []string{"imus"}, related: []string{"imu"}}, nil},
	} {
		if got := c.nearNotes(tree, tc.ask); strings.Join(got, "\n") != strings.Join(tc.want, "\n") {
			t.Errorf("%s:\n%s\nwant\n%s", tc.name, strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
		}
	}
	// What counts a topic under a value, for the refusal of a merge into it.
	for v, want := range map[string]string{
		"hardware": "topictree topic update x --under hardware --add-related hardware </dev/null",
		"sensor":   "file with --topic sensor; move what was filed: topictree refile <id> --topic sensor <<'EOF' (why) EOF",
		"imu":      "file with --topic sensor --detail imu; move what was filed: topictree refile <id> --topic sensor --detail imu <<'EOF' (why) EOF",
	} {
		if got := c.countUnder(tree.resolve(v), "x"); got != want {
			t.Errorf("countUnder(%s) = %s, want %s", v, got, want)
		}
	}
	// A machine with several stores prints each command with its store.
	defer func(s string) { printStore = s }(printStore)
	printStore = "shop"
	got := c.nearNotes(tree, nearAsk{self: "imus", slug: true, asked: []string{"imus"}})
	if len(got) != 1 || strings.Count(got[0], "--store shop") != 3 || !strings.Contains(got[0], "topictree refile --store shop <id>") {
		t.Errorf("with several stores: %v", got)
	}
	if got := c.countUnder(tree.resolve("hardware"), "x"); !strings.Contains(got, "topic update --store shop x --under hardware") {
		t.Errorf("with several stores: %s", got)
	}
}

// A node whose own name has the same key comes before one that holds the name
// in names:.
func TestLikelyNameOwnNameFirst(t *testing.T) {
	tr := keyTree("light-switch", "wall-switch")
	w := tr.nodes["wall-switch"]
	w.state = &TopicState{Node: w, Names: []string{"light switch"}}
	want := "The tree has light-switch, nearly the same name: use it if it is the same thing."
	if got := likelyName(tr.nameIndex(), "Light Switch", nil); got != want {
		t.Errorf("own name first:\n%s\nwant\n%s", got, want)
	}
	if got := likelyName(keyTree("wall-switch").nameIndex(), "x", nil); got != "" {
		t.Errorf("nothing near: %q", got)
	}
}

// The name a refusal asks about is the one the record gives, whole: a name
// with an apostrophe is not cut at it.
func TestHintAsksTheWholeName(t *testing.T) {
	const (
		a6 = "20261110-090500-nas-00a6"
		a7 = "20261110-090600-nas-00a7"
		a8 = "20261110-090700-nas-00a8"
	)
	sto := loadStore(mem(withRecords(map[string]string{
		settingsFile:    head3 + folders3,
		"lists/area.md": "- home: The house.\n",
	}, map[string][3]string{
		a1: {"topic", "slug: kids\nunder: home\n", "Kids."},
		a2: {"topic", "slug: parents\nunder: home\nnames: [mom]\n", "Parents."},
		a3: {"note", "topic: kid's room\n", "A note."},
		a4: {"note", "topic: mom's car\n", "A note."},
		a5: {"note", "topic: kidz\n", "A note."},
		a6: {"topic", "slug: tools\nunder: home\n", "Tools."},
		a7: {"note", "topic: tool\n", "A note."},
		a8: {"note", "topic: tool's\n", "A note."},
	})))
	got := map[string]string{}
	for _, p := range sto.Problems {
		if p.Code == "rec-node" {
			got[p.Name] = sto.Cat.hintFor(p)
		}
	}
	want := map[string]string{
		"kid's room": "",
		"mom's car":  "",
		"kidz":       "",
		"tool":       "The tree has tools, nearly the same name: use it if it is the same thing.",
		"tool's":     "",
	}
	for name, w := range want {
		if g, ok := got[name]; !ok || g != w {
			t.Errorf("hint for %q: %q (found %v), want %q", name, g, ok, w)
		}
	}
}

// pairStore is a store whose records are given by minute: id -> kind, the
// header's other lines, the text; its list has the values ports and sockets
// (the second retired).
func pairStore(recs ...[3]string) *Catalog {
	m := map[string][3]string{}
	for i, r := range recs {
		m[fmt.Sprintf("20261110-%02d%02d00-nas-%04x", 9+i/50, i%50, i+1)] = r
	}
	return loadStore(mem(withRecords(map[string]string{
		settingsFile:    head3 + folders3,
		"lists/area.md": "- storage: Disks.\n- ports: Sockets.\n- jacks: Old. (retired)\n",
	}, m))).Cat
}

func topicRec(slug, extra, desc string) [3]string {
	return [3]string{"topic", "slug: " + slug + "\nunder: storage\n" + extra, desc}
}

func pairsText(c *Catalog) string {
	var out []string
	for _, p := range c.indexed().topicTree().openPairs() {
		out = append(out, p.text)
	}
	return strings.Join(out, "\n")
}

// The pairs are the open topics, and a topic and a value, whose names are
// nearly the same and that no related: tells apart, the newest first, each
// pair once, written with its a first.
func TestOpenPairs(t *testing.T) {
	c := pairStore(
		topicRec("lamp", "names: [ceiling light, big lights]\n", "A lamp."),          // 1
		topicRec("ceiling-light", "names: [big light]\n", "A light."),                // 2
		topicRec("wall-switch", "names: [light switch]\n", "A switch."),              // 3
		topicRec("wall-switches", "", "Switches."),                                   // 4
		topicRec("port", "", "A port."),                                              // 5: near the value ports
		topicRec("jack", "", "A jack."),                                              // 6: the value jacks is retired
		topicRec("plug", "related: [plugs]\n", "A plug."),                            // 7
		topicRec("plugs", "", "Plugs."),                                              // 8: told apart by plug
		topicRec("lamps", "test: yes\n", "Only a test."),                             // 9: a test topic
		topicRec("old-fan", "", "A fan."),                                            // 10
		topicRec("fan", "", "A fan."),                                                // 11
		[3]string{"topic", "slug: fan\nfrom: [old-fan]\nop: merge\n", ""},            // 12: a merge keeps no pair of its own
		topicRec("old-fans", "", "More fans."),                                       // 13: near the earlier name old-fan, so near fan
		[3]string{"topic", "slug: wall-switch\nnames: [light switch, lights]\n", ""}, // 14: wall-switch names again, now newer
	)
	got := pairsText(c)
	lines := strings.Split(got, "\n")
	has := func(s string) bool { return contains(lines, s) }
	for _, s := range []string{
		"wall-switches and wall-switch",
		`old-fans and fan ("old-fan")`,
		"port and ports",
		`ceiling-light and lamp ("ceiling light")`,
	} {
		if !has(s) {
			t.Errorf("missing %q in\n%s", s, got)
		}
	}
	for _, s := range lines {
		for _, bad := range []string{"jack", "plug", "lamps"} {
			if strings.Contains(s, bad) {
				t.Errorf("%q should not be a pair: %s", bad, s)
			}
		}
	}
	if len(lines) != 4 {
		t.Fatalf("pairs:\n%s", got)
	}
	// newest first: the later names: of wall-switch (record 14) put its pair first
	if lines[0] != "wall-switches and wall-switch" {
		t.Errorf("the pair whose topic was named last is first:\n%s", got)
	}
	if lines[1] != `old-fans and fan ("old-fan")` || lines[2] != "port and ports" || lines[3] != `ceiling-light and lamp ("ceiling light")` {
		t.Errorf("order:\n%s", got)
	}
}

// Of two topics, a is the one named last, so that merge a b puts the newer
// into the older; at one time, the first by name is a.
func TestOpenPairsNewerFirst(t *testing.T) {
	c := pairStore(topicRec("beam", "", "A beam."), topicRec("beams", "", "Beams."))
	if got := pairsText(c); got != "beams and beam" {
		t.Errorf("newer first: %q", got)
	}
	tr := c.indexed().topicTree()
	tr.nodes["beam"].state.nameAt = tr.nodes["beams"].state.nameAt
	if got := pairsText(c); got != "beam and beams" {
		t.Errorf("at one time the first by name: %q", got)
	}
}

// Both sides show the spelling that matched when it is not the name; an
// earlier name is a spelling; what would break the sentence is escaped.
func TestOpenPairsSpellings(t *testing.T) {
	c := pairStore(
		topicRec("lamp", "names: [\"a;bs\"]\n", "A lamp."),
		topicRec("ceiling-light", "names: [\"a;b\"]\n", "A light."),
		topicRec("old-bulb", "", "A bulb."),
		topicRec("bulb", "", "A bulb."),
		[3]string{"topic", "slug: bulb\nfrom: [old-bulb]\nop: merge\n", ""},
		topicRec("old-bulbs", "", "Bulbs."),
	)
	got := pairsText(c)
	for _, s := range []string{
		`ceiling-light ("a\;b") and lamp ("a\;bs")`,
		`old-bulbs and bulb ("old-bulb")`,
	} {
		if !strings.Contains(got, s) {
			t.Errorf("missing %q in\n%s", s, got)
		}
	}
}

// At most ten pairs are named, then how many more.
func TestPairsNote(t *testing.T) {
	var recs [][3]string
	for i := 0; i < 12; i++ {
		recs = append(recs, topicRec(fmt.Sprintf("thing-%c", 'a'+i), "", "A thing."), topicRec(fmt.Sprintf("thing-%cs", 'a'+i), "", "Things."))
	}
	c := pairStore(recs...)
	note := c.indexed().topicTree().pairsNote()
	if !strings.HasPrefix(note, "note: nearly the same names: thing-ls and thing-l; ") || strings.Count(note, " and thing-") != 10 || !strings.Contains(note, "; 2 more. File under the one that fits. When it is plain that two are two things: topictree topic update <a> --add-related <b> </dev/null ends the note on them. When they are one, ask the user, then: topictree topic merge <a> <b> </dev/null (only the user can have a merge undone).") || strings.Contains(note, "\n") {
		t.Errorf("note:\n%s", note)
	}
	if got := pairStore(topicRec("lamp", "", "A lamp.")).indexed().topicTree().pairsNote(); got != "" {
		t.Errorf("no pair, no line: %q", got)
	}
	defer func(s string) { printStore = s }(printStore)
	printStore = "shop"
	if note := c.indexed().topicTree().pairsNote(); !strings.Contains(note, "topictree topic update --store shop <a> --add-related <b> </dev/null") || !strings.Contains(note, "topictree topic merge --store shop <a> <b> </dev/null") {
		t.Errorf("with several stores:\n%s", note)
	}
}

// 3,000 topics, without a pair and with 60, in the time a list takes.
func TestPairsAreFast(t *testing.T) {
	tr := keyTree()
	for i := 0; i < 3000; i++ {
		name := fmt.Sprintf("topic-%d-name", i)
		n := &TreeNode{Name: name}
		n.state = &TopicState{Node: n, Last: &RecordFile{}, nameAt: fmt.Sprint(i), namedAt: fmt.Sprint(i)}
		tr.nodes[name] = n
		tr.topics = append(tr.topics, n.state)
	}
	start := time.Now()
	if ps := tr.openPairs(); len(ps) != 0 {
		t.Fatalf("pairs: %d", len(ps))
	}
	for i := 0; i < 60; i++ {
		name := fmt.Sprintf("topic-%d-names", i)
		n := &TreeNode{Name: name}
		n.state = &TopicState{Node: n, Last: &RecordFile{}, nameAt: fmt.Sprint(5000 + i), namedAt: fmt.Sprint(5000 + i)}
		tr.nodes[name] = n
		tr.topics = append(tr.topics, n.state)
	}
	if ps := tr.openPairs(); len(ps) != 60 {
		t.Fatalf("pairs: %d", len(ps))
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("3,060 topics took %v", d)
	}
}

// A later names: puts a pair first but does not turn it round: a is the
// topic whose name is newer, so that the printed merge puts the newer into the
// older, also after a names: on the older and a merge into it.
func TestOpenPairsLaterNamesKeepA(t *testing.T) {
	c := pairStore(
		topicRec("lamp", "", "A lamp."),
		topicRec("lamps", "", "Lamps."),
		topicRec("valve", "", "A valve."),
		topicRec("valves", "", "Valves."),
		[3]string{"topic", "slug: lamp\nnames: [glim]\n", ""},
		topicRec("old-valve", "", "Old."),
		[3]string{"topic", "slug: valve\nfrom: [old-valve]\nop: merge\nnames: [tap]\n", ""},
	)
	got := strings.Split(pairsText(c), "\n")
	if len(got) < 2 || got[0] != "valves and valve" {
		t.Errorf("a merge into an old topic does not make it a:\n%v", got)
	}
	if !contains(got, "lamps and lamp") {
		t.Errorf("a later names: turns the pair round:\n%v", got)
	}
	// the pair of the later names: stands before the pair of the merge
	if i, j := indexOf(got, "valves and valve"), indexOf(got, "lamps and lamp"); i < 0 || j < 0 || i > j {
		t.Errorf("order:\n%v", got)
	}
}

func indexOf(xs []string, s string) int {
	for i, x := range xs {
		if x == s {
			return i
		}
	}
	return -1
}

// A rename gives a topic its name anew, so it counts for which is a and for
// the order; so does clearing names:; the names a topic had before are asked.
func TestOpenPairsRenameAndClear(t *testing.T) {
	c := pairStore(
		topicRec("lampz", "", "A lamp."),
		topicRec("lamp", "", "A lamp."),
		topicRec("valve", "", "A valve."),
		topicRec("valves", "", "Valves."),
		[3]string{"topic", "slug: lamps\nfrom: [lampz]\nop: rename\n", ""},
		topicRec("fuse-box", "", "A box."),
		topicRec("fusebox", "", "A box."),
		[3]string{"topic", "slug: breaker\nfrom: [fusebox]\nop: rename\n", ""},
		topicRec("aaa", "names: [x]\n", "A."),
		topicRec("aaas", "", "As."),
		topicRec("bbb", "", "B."),
		topicRec("bbbs", "", "Bs."),
		[3]string{"topic", "slug: aaa\nclear: [names]\n", ""},
	)
	got := strings.Split(pairsText(c), "\n")
	for _, s := range []string{"lamps and lamp", `breaker ("fusebox") and fuse-box`} {
		if !contains(got, s) {
			t.Errorf("missing %q in\n%v", s, got)
		}
	}
	// the rename came after the pair of valves was named, so its pair stands first
	if i, j := indexOf(got, "lamps and lamp"), indexOf(got, "valves and valve"); i < 0 || j < 0 || i > j {
		t.Errorf("a rename counts for the order:\n%v", got)
	}
	if i, j := indexOf(got, "aaas and aaa"), indexOf(got, "bbbs and bbb"); i < 0 || j < 0 || i > j {
		t.Errorf("clearing names: counts for the order:\n%v", got)
	}
}
