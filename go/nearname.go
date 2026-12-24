package main

import (
	"sort"
	"strings"
)

// spellKey is a name without what two spellings of it differ in: letter case,
// spaces, underscores and hyphens, but for a hyphen between two digits.
func spellKey(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	digit := func(i int) bool { return i >= 0 && i < len(s) && s[i] >= '0' && s[i] <= '9' }
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '-' || s[i] == ' ' || s[i] == '_' {
			if digit(i-1) && digit(i+1) {
				b.WriteByte('-')
			}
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

// nameHit is a node that has a name nearly the same as one asked for.
type nameHit struct {
	Node     *TreeNode
	Spelling string   // the node's name that matched: the current name if it did, else the first by alphabet
	Kind     nameKind // which kind of name Spelling is
	By       string   // the name asked for that matched it
	Same     bool     // the two have the same key; false: they differ by a plural ending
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
// is in it by none of its names, and a topic written with --test by none.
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
// asked, one hit for each node, by node name. A node that is asked with its
// own name hits itself: whether that counts is for the caller to say.
func (ix *nameIndex) near(names ...string) []nameHit {
	best := map[*TreeNode]nameHit{}
	rank := map[*TreeNode]int{}
	for i, by := range names {
		k := spellKey(by)
		if k == "" {
			continue
		}
		see := func(es []nameEntry, same bool) {
			for _, e := range es {
				h := nameHit{e.node, e.spelling, e.kind, by, same}
				old, seen := best[e.node]
				if seen && !(h.Kind < old.Kind || h.Kind == old.Kind && (h.Spelling < old.Spelling ||
					h.Spelling == old.Spelling && (i < rank[e.node] || i == rank[e.node] && same && !old.Same))) {
					continue
				}
				best[e.node], rank[e.node] = h, i
			}
		}
		see(ix.key[k], true)
		see(ix.stem[k], false)
		for _, s := range singulars(k) {
			see(ix.key[s], false)
		}
	}
	out := make([]nameHit, 0, len(best))
	for _, h := range best {
		out = append(out, h)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Node.Name < out[j].Node.Name })
	return out
}
