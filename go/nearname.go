package main

import (
	"fmt"
	"sort"
	"strings"
)

// spellKey is a name without what two spellings of it differ in: letter case
// and any run of spaces, underscores and hyphens, but for such a run between
// two digits, which stays as one hyphen.
func spellKey(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	digit := func(i int) bool { return i >= 0 && i < len(s) && s[i] >= '0' && s[i] <= '9' }
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '-' || s[i] == ' ' || s[i] == '_' {
			j := i
			for j < len(s) && (s[j] == '-' || s[j] == ' ' || s[j] == '_') {
				j++
			}
			if digit(i-1) && digit(j) {
				b.WriteByte('-')
			}
			i = j - 1
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// singulars gives the keys a key may be the plural of: an ending taken off,
// with at least two characters left, the last of them a letter.
func singulars(k string) (out []string) {
	stem := func(end, put string, after ...string) {
		if !strings.HasSuffix(k, end) {
			return
		}
		s := strings.TrimSuffix(k, end)
		if len(s) < 2 || s[len(s)-1] < 'a' || s[len(s)-1] > 'z' {
			return
		}
		ok := len(after) == 0
		for _, a := range after {
			ok = ok || strings.HasSuffix(s, a)
		}
		if ok {
			out = append(out, s+put)
		}
	}
	if !strings.HasSuffix(k, "ss") {
		stem("s", "")
	}
	stem("es", "", "s", "x", "z", "ch", "sh", "o")
	stem("ies", "y")
	return out
}

// nameKind says which of a topic's names matched, in the order a spelling is
// preferred in.
type nameKind int

const (
	nameCurrent nameKind = iota // the node's own name
	nameEarlier                 // a name it had before, or the name of a topic merged into it
	nameOther                   // one of its names: values
)

// nameMatch is one name of a node that is nearly the same as a name asked.
type nameMatch struct {
	Spelling string   // the node's name that matched
	Kind     nameKind // which kind of name Spelling is
	By       string   // the name asked for that it answers
	Same     bool     // the two have the same key; false: they differ by a plural ending
}

// nameHit is a node with every match it has with the names asked, so that no
// caller has to look again. Matches are ordered by the name asked (in the
// order asked), then kind (current, earlier, other), then the same key before
// a plural ending, then the spelling by alphabet; each pair of a name asked
// and a spelling is there once. A caller that wants one match takes the
// first; one that wants a kind of match asks Match.
type nameHit struct {
	Node    *TreeNode
	Matches []nameMatch
}

// Match gives the first match of a kind that has the same key (same) or
// differs by a plural ending (!same).
func (h nameHit) Match(kind nameKind, same bool) (nameMatch, bool) {
	for _, m := range h.Matches {
		if m.Kind == kind && m.Same == same {
			return m, true
		}
	}
	return nameMatch{}, false
}

// nameEntry is one name of a node, as the index keeps it.
type nameEntry struct {
	node     *TreeNode
	spelling string
	kind     nameKind
}

// nameIndex holds every name of every node of a tree by its key, and by the
// keys it may be the plural of, so that a whole tree is compared in one pass
// and a name is asked in a time that does not grow with the tree.
type nameIndex struct {
	key, stem map[string][]nameEntry
}

// nameIndex builds the index of the tree: its open topics and the values of
// its closed list, by their names, their earlier names (a merged topic's name
// leads to the topic it became) and the names: of the topic. A retired value
// is in it by none of its names, and a topic written with --test by none. The
// names: of a topic that an older program merged away stay in no hit: only the
// surviving topic's own names: count, and no search finds the others.
func (t *topicTree) nameIndex() *nameIndex {
	ix := &nameIndex{key: map[string][]nameEntry{}, stem: map[string][]nameEntry{}}
	put := func(n *TreeNode, spelling string, kind nameKind) {
		n = canon(n)
		if n == nil || n.Retired || n.state != nil && topicIsTest(n.state) {
			return
		}
		k := spellKey(spelling)
		if k == "" {
			return
		}
		e := nameEntry{n, spelling, kind}
		ix.key[k] = append(ix.key[k], e)
		for _, s := range singulars(k) {
			ix.stem[s] = append(ix.stem[s], e)
		}
	}
	for name, n := range t.nodes {
		put(n, name, nameCurrent)
		if n.state != nil {
			for _, x := range n.state.Names {
				put(n, x, nameOther)
			}
		}
	}
	for name, n := range t.alias {
		put(n, name, nameEarlier)
	}
	return ix
}

// near gives the nodes that have a name nearly the same as one of the names
// asked, each with all its matches, by node name. A node that is asked with its
// own name hits itself: whether that counts is for the caller to say.
func (ix *nameIndex) near(names ...string) []nameHit {
	type found struct {
		m  nameMatch
		at int // the place of By among the names asked
	}
	by := map[*TreeNode][]found{}
	for i, name := range names {
		k := spellKey(name)
		if k == "" {
			continue
		}
		see := func(es []nameEntry, same bool) {
			for _, e := range es {
				by[e.node] = append(by[e.node], found{nameMatch{e.spelling, e.kind, name, same}, i})
			}
		}
		see(ix.key[k], true)
		see(ix.stem[k], false)
		for _, s := range singulars(k) {
			see(ix.key[s], false)
		}
	}
	out := make([]nameHit, 0, len(by))
	for n, fs := range by {
		sort.SliceStable(fs, func(i, j int) bool {
			a, b := fs[i], fs[j]
			switch {
			case a.at != b.at:
				return a.at < b.at
			case a.m.Kind != b.m.Kind:
				return a.m.Kind < b.m.Kind
			case a.m.Same != b.m.Same:
				return a.m.Same
			}
			return a.m.Spelling < b.m.Spelling
		})
		h := nameHit{Node: n}
		for i, f := range fs {
			if i > 0 && f.at == fs[i-1].at && f.m.Spelling == fs[i-1].m.Spelling {
				continue
			}
			h.Matches = append(h.Matches, f.m)
		}
		out = append(out, h)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Node.Name < out[j].Node.Name })
	return out
}

// takes says which nodes a key of a record may name, so that a refusal points
// only at one the key would take: a record's topic and an under lie above the
// detail level, a detail is a child of the record's topic (top, when that is
// known; else a value of the detail level), the also of a topic record is a
// top-level value.
func (c *Catalog) takes(key string, topicRecord bool, top *TreeNode) func(*TreeNode) bool {
	switch key {
	case "topic", "under":
		return func(n *TreeNode) bool { return !c.belowDetail(n) }
	case "detail":
		if top != nil {
			return func(n *TreeNode) bool { return parentOf(n) == top }
		}
		return func(n *TreeNode) bool { return c.S.Detail && n.Closed && n.Depth == len(c.S.Levels) }
	case "also":
		if topicRecord {
			return func(n *TreeNode) bool { return n.Closed && n.Depth == 1 }
		}
	}
	return nil
}

// hintFor is the sentence for a problem of an unknown name in a record, asked
// of the tree as the write leaves it, or "": the name is the one the record
// gives, and the nodes are those the key takes, but for the topic the record
// is about, which is never named to itself.
func (c *Catalog) hintFor(p Problem) string {
	if p.Code != "rec-node" || p.Name == "" || p.rec == nil {
		return ""
	}
	tr := c.indexed().topicTree()
	topicRec := p.rec.Kind == "topic"
	var self, top *TreeNode
	if topicRec {
		self = tr.resolve(p.rec.one["slug"])
	}
	if p.Key == "detail" {
		top = tr.resolve(p.rec.one["topic"])
	}
	base := c.takes(p.Key, topicRec, top)
	// a topic that is not in the tree, with details that are: only a topic those
	// details are children of
	var details []*TreeNode
	if p.Key == "topic" {
		for _, raw := range p.rec.lists["detail"] {
			if d := tr.resolve(raw); d != nil {
				details = append(details, d)
			}
		}
	}
	ok := func(n *TreeNode) bool {
		if self != nil && (p.Key == "related" && n == self || p.Key == "under" && under(n, self)) {
			return false
		}
		for _, d := range details {
			if parentOf(d) != n {
				return false
			}
		}
		return base == nil || base(n)
	}
	return likelyName(tr.nameIndex(), p.Name, ok)
}

// likelyName gives, for a name the tree does not have, the sentence that says
// which node it may stand for, or "" when none does. ok, when it is not nil,
// keeps the nodes the command could use. Only the first kind of match is
// said: the nodes whose own name has the same key (told as nearly the same
// name), else the nodes that hold the name in names:, else the nodes whose
// name is nearly the same.
func likelyName(ix *nameIndex, name string, ok func(*TreeNode) bool) string {
	var hits []nameHit
	for _, h := range ix.near(name) {
		if ok == nil || ok(h.Node) {
			hits = append(hits, h)
		}
	}
	// a node whose own name has the same key comes before one that holds the
	// name in names:
	var same []nameHit
	for _, h := range hits {
		if _, found := h.Match(nameCurrent, true); found {
			same = append(same, h)
		}
	}
	if len(same) > 0 {
		hits = same
	}
	var of []string
	for _, h := range hits {
		if _, found := h.Match(nameOther, true); found && len(same) == 0 {
			of = append(of, "of "+h.Node.Name)
		}
	}
	switch {
	case len(of) == 1:
		return "It is another name " + of[0] + ": use that."
	case len(of) > 1:
		return "It is another name " + andWords(of) + ": use the one that fits."
	}
	var near []string
	for _, h := range hits {
		s := h.Node.Name
		if m := h.Matches[0]; m.Spelling != s {
			s += ` ("` + m.Spelling + `")`
		}
		near = append(near, s)
	}
	switch {
	case len(near) == 1:
		return "The tree has " + near[0] + ", nearly the same name: use it if it is the same thing."
	case len(near) > 1:
		return "The tree has " + andWords(near) + ", nearly the same names: use one of them if it is the same thing."
	}
	return ""
}

// likelyAfter is likelyName for a store's tree with its leading space, for a
// sentence that follows another; "" when there is nothing to say.
func likelyAfter(c *Catalog, name string, ok func(*TreeNode) bool) string {
	if s := likelyName(c.indexed().topicTree().nameIndex(), name, ok); s != "" {
		return " " + s
	}
	return ""
}

// nearAsk is what a command asks of the tree: the names of a topic that are
// new, and the topic's related list as it will stand.
type nearAsk struct {
	self    string    // the topic's name: the new one for a topic that is made or renamed
	node    *TreeNode // the topic, nil for one that does not exist yet
	slug    bool      // self is asked too, the first of asked
	asked   []string  // the names to compare, the slug first where slug is set
	related []string  // the topic's related: after the command
}

// joins says whether a related: of either topic names the other.
func (t *topicTree) joins(a nearAsk, other *TreeNode) bool {
	for _, x := range a.related {
		if t.resolve(x) == other {
			return true
		}
	}
	if other.state != nil {
		for _, x := range other.state.Related {
			if n := t.resolve(x); x == a.self || n != nil && n == a.node {
				return true
			}
		}
	}
	return false
}

// nearNotes says, for each node that has a name nearly the same as one asked,
// that it has, and the commands that settle it: two things (a related: between
// them), or one (a merge, or the value to file under). The topic itself, under
// any name it has or had, and a node a related: joins with it are not told. A
// command that asks nothing builds no index.
func (c *Catalog) nearNotes(tree *topicTree, a nearAsk) (out []string) {
	if len(a.asked) == 0 {
		return nil
	}
	self := canon(a.node)
	if self != nil && self.state != nil && topicIsTest(self.state) {
		return nil // a topic written for testing is told nothing
	}
	for _, h := range tree.nameIndex().near(a.asked...) {
		n := h.Node
		if n == self || tree.joins(a, n) {
			continue
		}
		m := h.Matches[0]
		subject := a.self
		if !(a.slug && m.By == a.self) {
			subject += `'s other name "` + escapeDisplay(m.By) + `"`
		}
		desc := ""
		if d := strings.TrimSuffix(c.described(n), "."); d != "" {
			desc = " (" + escapeDisplay(d) + ")"
		}
		var first string
		switch m.Kind {
		case nameCurrent:
			first = subject + " is nearly the same name as "
			if n.Closed {
				first += escapeDisplay(n.Name)
			} else {
				first += "the topic " + n.Name
			}
		case nameEarlier:
			first = subject + " is nearly the same as " + escapeDisplay(n.Name) + `'s earlier name "` + escapeDisplay(m.Spelling) + `"`
		default:
			first = subject + " is nearly the same as " + escapeDisplay(n.Name) + `'s other name "` + escapeDisplay(m.Spelling) + `"`
		}
		first += desc
		if n.Closed {
			first += ", a value of the tree's list"
		}
		two := storeCmds("topictree topic update " + a.self + " --add-related " + shellWords([]string{n.Name}) + " </dev/null")
		var rest string
		switch {
		case !n.Closed:
			rest = " If they are one, ask the user, then: " + storeCmds("topictree topic merge "+a.self+" "+n.Name+" </dev/null") + " (only the user can have a merge undone)."
		case c.fileBy(n):
			rest = " If they are one, " + c.countUnder(n, a.self) + "; then " + two + " ends this note."
		default:
			rest = " If they are one, file under " + shellWords([]string{n.Name}) + ", and: " + c.countUnder(n, a.self) + "."
		}
		out = append(out, "note: "+first+". If they are two things: "+two+" ends this note."+rest)
	}
	return out
}

// atDetail says whether a node is a value of the tree's detail level.
func (c *Catalog) atDetail(n *TreeNode) bool {
	return n.Closed && c.S.Detail && n.Depth == len(c.S.Levels)
}

// fileBy says whether a topic is counted under a value by filing, not by
// hanging it there: a value of the detail level takes no topic under it, and a
// topic hung under the value just above it would sit at the detail level,
// where no record can name it as its topic.
func (c *Catalog) fileBy(n *TreeNode) bool {
	return n.Closed && c.S.Detail && n.Depth+1 >= len(c.S.Levels)
}

// countUnder gives the command that counts a topic under a value of the tree's
// list: the topic hung under it, or where that cannot be, what is filed gets
// the value as its detail under the value's parent (a value of the detail
// level), or the value as its topic (the value above that level).
func (c *Catalog) countUnder(v *TreeNode, topic string) string {
	val := shellWords([]string{v.Name})
	switch {
	case !c.fileBy(v):
		return storeCmds("topictree topic update " + topic + " --under " + val + " --add-related " + val + " </dev/null")
	case !c.atDetail(v):
		return "file with --topic " + val + "; move what was filed: " +
			storeCmds("topictree refile <id> --topic "+val+" <<'EOF' (why) EOF")
	}
	parent := ""
	if v.Parent != nil {
		parent = shellWords([]string{v.Parent.Name})
	}
	return "file with --topic " + parent + " --detail " + val + "; move what was filed: " +
		storeCmds("topictree refile <id> --topic "+parent+" --detail "+val+" <<'EOF' (why) EOF")
}

// namePair is two nodes that have nearly the same names and that no related:
// tells apart. a is an open topic, the one whose name is newer (its first
// record, or a rename) where both are open topics, so that topic merge a b
// puts the newer into the older; b is the other topic, or a value of the
// tree's list.
type namePair struct {
	a, b *TreeNode
	at   string // the latest time either topic was named, or had names: written
	text string // the pair as the note writes it
}

// pairName writes a name for the note, with what would break the note's
// sentence escaped.
func pairName(s string) string {
	return strings.ReplaceAll(escapeDisplay(s), ";", `\;`)
}

// openPairs gives the pairs of open topics, and of an open topic and a value,
// whose names are nearly the same and that no related: of either joins: the
// newest first, by the latest record that gave either its name or wrote its
// names:, then by name. A value has no time. Each pair is once, found from its
// a; a pair is written by its first match: the current names when they match,
// else the spelling that matched, behind the name, on each side that it
// differs from.
func (t *topicTree) openPairs() []namePair {
	was := map[*TreeNode][]string{}
	for name, n := range t.alias {
		if n = canon(n); n != nil {
			was[n] = append(was[n], name)
		}
	}
	live := func(n *TreeNode) bool {
		return n != nil && !n.Closed && n.state != nil && !n.state.merged && n.state.Last != nil && !topicIsTest(n.state)
	}
	ix := t.nameIndex()
	var out []namePair
	for _, s := range t.topics {
		x := s.Node
		if !live(x) || canon(x) != x {
			continue
		}
		earlier := append([]string(nil), was[x]...)
		sort.Strings(earlier)
		asked := append(append([]string{x.Name}, s.Names...), earlier...)
		ask := nearAsk{self: x.Name, node: x, related: s.Related}
		for _, h := range ix.near(asked...) {
			y := h.Node
			if y == x || t.joins(ask, y) {
				continue
			}
			if live(y) && (y.state.nameAt > s.nameAt || y.state.nameAt == s.nameAt && y.Name < x.Name) {
				continue // the pair is found from the newer, or the earlier by name
			}
			p := namePair{a: x, b: y, at: s.namedAt}
			if live(y) && y.state.namedAt > p.at {
				p.at = y.state.namedAt
			}
			m := h.Matches[0]
			p.text = pairName(x.Name)
			if m.By != x.Name {
				p.text += ` ("` + pairName(m.By) + `")`
			}
			p.text += " and " + pairName(y.Name)
			if m.Spelling != y.Name {
				p.text += ` ("` + pairName(m.Spelling) + `")`
			}
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		p, q := out[i], out[j]
		switch {
		case p.at != q.at:
			return p.at > q.at
		case p.a.Name != q.a.Name:
			return p.a.Name < q.a.Name
		}
		return p.b.Name < q.b.Name
	})
	return out
}

// maxPairs is how many pairs the note on a list names.
const maxPairs = 10

// pairsNote is the line that ends a topic list: the pairs of names that are
// nearly the same, at most maxPairs, and how a pair is settled. It is "" when
// there is no pair.
func (t *topicTree) pairsNote() string {
	ps := t.openPairs()
	if len(ps) == 0 {
		return ""
	}
	var s []string
	for i, p := range ps {
		if i == maxPairs {
			s = append(s, fmt.Sprintf("%d more", len(ps)-maxPairs))
			break
		}
		s = append(s, p.text)
	}
	return "note: nearly the same names: " + strings.Join(s, "; ") + ". File under the one that fits. When it is plain that two are two things: " +
		storeCmds("topictree topic update <a> --add-related <b> </dev/null") + " ends the note on them. When they are one, ask the user, then: " +
		storeCmds("topictree topic merge <a> <b> </dev/null") + " (only the user can have a merge undone)."
}
