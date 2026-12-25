package main

import (
	"sort"
	"strings"
)

// The catalog is a store's records read together: the topic tree with its
// open topics, each topic's folded state, the refiles applied to their
// targets, each todo's current state, and the items find lists.

// TreeNode is a node of the store's topic tree: a closed value of the tree's
// list file, or an open topic.
type TreeNode struct {
	Name    string
	Parent  *TreeNode
	Closed  bool
	Depth   int         // a closed value's level, 1 at the top; 0 for an open topic
	Retired bool        // a closed value marked (retired)
	into    *TreeNode   // an open topic merged into another
	state   *TopicState // an open topic's folded state
}

// TopicState is an open topic as its records fold: each key comes from the
// latest record that writes it.
type TopicState struct {
	Node     *TreeNode
	UnderRaw string // under: as written, when it names no node
	Also     []string
	alsoAt   []*TreeNode
	Related  []string
	Names    []string
	nameAt   string // the order time of the record that gave the topic its name: its first, or a rename
	namedAt  string // the order time of the latest record that gave the topic its name or wrote names:
	From     []string
	Op       string
	Desc     string
	Fields   map[string]*FieldValue
	Records  []*RecordFile
	Last     *RecordFile
	merged   bool
	related  *RecordFile // the latest record that writes related
	underBy  *RecordFile // the record whose under: gives the topic its home
}

// placing is where an item is filed: its main topic, also and detail.
type placing struct {
	topicRaw string    // as written; "" when there is none
	topic    *TreeNode // nil when there is none or it is not in the tree
	also     []string
	alsoAt   []*TreeNode // the nodes among them
	alsoBad  bool        // one of them is not in the tree
	detail   []string
	detailAt []*TreeNode
	detBad   bool
}

// Item is one thing find lists: a record, a page, an entry or a checkbox.
type Item struct {
	Rec         *RecordFile // the record; a topic's latest record; nil for a page, an entry or a checkbox
	Page        *PageFile   // the page of a page, an entry or a checkbox
	Part        string      // record, page, entry or checkbox
	ID          string      // "" when it has none
	IDStable    bool
	Path        string
	Date        string
	ParentID    string // an entry's page; a checkbox's enclosing checkbox, else its page
	Fingerprint string
	Anchor      string // an entry's or a checkbox's anchor, "" when it carries none
	Head        string // the line find shows after the topic: a text's first line, a page's title, an entry's start line
	Invalid     bool   // a near-miss entry, a checkbox with another symbol
	Pos         int    // its line in its page; 0 for the page itself
	Depth       int    // a checkbox's nesting: 0 under the page
	Mark        string // a checkbox's symbol
	Todo        bool   // a task: a page of the task kind
	AfterClose  bool   // format 3: a task's entry written after its close, which carries the mark
	key         string // an entry's values: its date, title, text and fields, which tell whether the entry is written already
	parentBox   *Item  // a checkbox's enclosing checkbox
	Kind        string
	Topic       *TopicState // a topic item's folded state
	Place       *placing    // nil when the item is filed nowhere
	Reach       []*TreeNode // the nodes its also: reaches: its own, and those of the topics it is filed under
	Inherited   []string
	State       string // a task's current state
	Category    string // "" when the state is not one of the store's
	Owner       []string
	Recheck     string
	BlockedBy   string
	Fields      []*FieldValue
	Problems    []Problem
	Text        string
	Test        bool     // written only for testing; a topic, when every one of its records is
	ReplacedBy  []string // a decision: the decisions that put it out of force

	entryStart *lineTemplate // the template that matched an entry's start line
}

// Catalog is a store's records, read together.
type Catalog struct {
	S        *Settings
	L        *Lists
	Records  []*RecordFile // those that could be read, by time and id
	All      []*RecordFile // every file read under records/, those that are no record too
	ByID     map[string]*RecordFile
	Problems []Problem // every problem under records/ and in the pages, in printing order
	Items    []*Item
	Pages    []*PageFile // the pages of declared kinds, by path

	pageByID     map[string]*PageFile
	pagesHolding map[string][]*PageFile // by the id each page's frontmatter gives, in the order of paths
	dupAnchor    map[string]bool        // the ids of items that carry an anchor an earlier item of their page carries
	pageProblems []Problem              // of files where a kind points that are read as no page
	templates    map[string]*lineTemplate

	topicTree
	own map[string]*placing // what each record itself says
	cur map[string]*placing // decisions and notes, after their refiles

	unapplied  map[string]bool     // test records that would change a record that is not one: not applied
	replacedBy map[string][]string // a decision -> the decisions that replace it
	fixedBy    map[string][]string // a note -> its fixes
	byID       map[string]*Item    // each record's item; a topic's by each of its records

	from  source         // what the store was read from
	kept  lookups        // the lookups a write asks, once asked (indexed)
	scope *scopeCore     // a store read over some files: what it is exact for (scoped.go)
	at    map[string]int // each page's, record's and record item's place in Pages, Records and Items, for the index's lookups
}

// inForce says whether a decision holds: nothing replaces it, and the
// decision it amends, if any, holds too.
func (c *Catalog) inForce(r *RecordFile) bool {
	for i := 0; r != nil && i < 50; i++ {
		if r.Kind != "decision" || len(c.replacedBy[r.ID]) > 0 {
			return false
		}
		a := c.amended(r)
		if a == nil {
			return true
		}
		r = a
	}
	return false
}

// amended gives the decision a decision amends, when that pointer is applied.
func (c *Catalog) amended(r *RecordFile) *RecordFile {
	if r.one["amends"] == "" || r.one["replaces"] != "" || c.unapplied[r.ID] {
		return nil
	}
	return c.follows(r, "amends")
}

// replacers lists the decisions that put a decision out of force: those that
// replace it, or those that replace the decision it amends.
func (c *Catalog) replacers(r *RecordFile) []string {
	for i := 0; r != nil && i < 50; i++ {
		if ids := c.replacedBy[r.ID]; len(ids) > 0 {
			return ids
		}
		r = c.amended(r)
	}
	return nil
}

// isTest says whether what a record names is written only for testing: a
// record marked so, or a topic whose every record is.
func topicIsTest(t *TopicState) bool {
	for _, r := range t.Records {
		if !r.Test {
			return false
		}
	}
	return len(t.Records) > 0
}

// testTargets finds the test records that would change a record that is not
// one: a fix or a refile on it, a decision that
// replaces or amends it. Such a record is reported and not applied.
func (c *Catalog) testTargets() {
	for _, r := range c.Records {
		if !r.Test {
			continue
		}
		for _, key := range []string{"ref", "replaces", "amends"} {
			if _, ok := pointerKinds[r.Kind+"."+key]; !ok {
				continue
			}
			if to := c.ByID[r.one[key]]; to != nil && !to.Test {
				r.add(r.at("test"), "rec-test-target", fixed(to.ID))
				c.unapplied[r.ID] = true
				break
			}
		}
	}
}

// canon follows a merged topic to the topic it became.
func canon(n *TreeNode) *TreeNode {
	for i := 0; n != nil && n.into != nil && i < 1000; i++ {
		n = n.into
	}
	return n
}

// parentOf gives a node's parent in the tree as it stands.
func parentOf(n *TreeNode) *TreeNode { return canon(n.Parent) }

// depthOf gives a node's depth in the tree, 1 at the top level; 0 when its
// chain does not reach a closed value.
// belowDetail says whether a topic hung under a node would sit below the
// tree's detail level, where no record can name it: not as its topic, which
// stays above the detail level, nor as its detail, a child of its topic.
func (c *Catalog) belowDetail(n *TreeNode) bool {
	return c.S.Detail && depthOf(n) >= len(c.S.Levels)
}

func depthOf(n *TreeNode) int {
	d := 0
	for i := 0; n != nil && i < 1000; i++ {
		if n.Closed {
			return n.Depth + d
		}
		d++
		n = parentOf(n)
	}
	return 0
}

// under says whether a node is another node or lies below it.
func under(n, top *TreeNode) bool {
	for i := 0; n != nil && i < 1000; i++ {
		if n == top {
			return true
		}
		n = parentOf(n)
	}
	return false
}

// levelValue gives the closed value at a level (1 at the top) on a node's
// chain, or nil.
func levelValue(n *TreeNode, level int) *TreeNode {
	for i := 0; n != nil && i < 1000; i++ {
		if n.Closed && n.Depth == level {
			return n
		}
		n = parentOf(n)
	}
	return nil
}

// loadCatalog reads every record of the store in the folder the process is in.
func loadCatalog(s *Settings, ls *Lists) *Catalog {
	c := newCatalog(s, ls)
	files, ps := recordFiles(s)
	c.Problems = ps
	var all []*RecordFile
	for _, f := range files {
		r, ok := readRecordFile(f, s, ls)
		all = append(all, r)
		if !ok {
			continue
		}
		if first := c.ByID[r.ID]; first != nil {
			r.add(r.at("id"), "rec-id-twice", fixed(r.ID), fixed(first.Path))
			continue
		}
		c.ByID[r.ID] = r
		c.Records = append(c.Records, r)
	}
	// The latest record is the latest time, then the greater id, ids compared
	// as find lists them.
	sort.SliceStable(c.Records, func(i, j int) bool {
		a, b := c.Records[i], c.Records[j]
		if a.order != b.order {
			return a.order < b.order
		}
		return naturalLess(a.ID, b.ID)
	})
	c.testTargets()
	c.closedTree()
	c.openTopics()
	c.readPages()
	c.templateCuts()
	c.serialTwice() // a serial value is held once across pages and records
	c.parentCheck() // a task's parent names a task page
	c.placings()
	c.pointers()
	c.refiles()
	c.items()
	for _, r := range all {
		c.Problems = append(c.Problems, r.Problems...)
	}
	c.Problems = append(c.Problems, c.pageProblems...)
	for _, pg := range c.Pages {
		for _, it := range pg.items {
			c.Problems = append(c.Problems, it.Problems...)
		}
	}
	c.All = all
	sortProblems(c.Problems)
	return c
}

// newCatalog is a catalog of no file yet.
func newCatalog(s *Settings, ls *Lists) *Catalog {
	return &Catalog{S: s, L: ls, ByID: map[string]*RecordFile{}, topicTree: topicTree{nodes: map[string]*TreeNode{}, alias: map[string]*TreeNode{}, aliasHow: map[string]string{}},
		own: map[string]*placing{}, cur: map[string]*placing{}, unapplied: map[string]bool{},
		replacedBy: map[string][]string{}, fixedBy: map[string][]string{},
		byID: map[string]*Item{}, pageByID: map[string]*PageFile{}, dupAnchor: map[string]bool{}, templates: map[string]*lineTemplate{}}
}

// closedTree takes the tree's closed values from its list file.
func (c *Catalog) closedTree() {
	if c.L == nil || c.L.Tree == nil {
		return
	}
	by := map[*ListValue]*TreeNode{}
	for _, v := range c.L.Tree.Values {
		n := &TreeNode{Name: v.Name, Closed: true, Depth: v.Depth, Retired: v.Retired, Parent: by[v.Parent]}
		by[v], c.nodes[v.Name] = n, n
	}
	for _, v := range c.L.Tree.Values {
		for _, w := range v.Was {
			if c.nodes[w] == nil && c.alias[w] == nil {
				c.alias[w] = by[v]
			}
		}
	}
}

// names reads a list of node names: the nodes found, and each name as it is
// read (a node's current name, or the text as written). It reports a link
// and a name the tree does not have.
func (c *Catalog) names(r *RecordFile, key string) (names []string, at []*TreeNode, bad bool) {
	tree := c.lookups().topicTree()
	for i, raw := range r.lists[key] {
		line := r.listAt[key][i]
		switch n := tree.resolve(raw); {
		case strings.Contains(raw, "[["):
			r.add(line, "rec-link", fixed(key), raw)
			names, bad = append(names, raw), true
		case n == nil:
			r.add(line, "rec-node", fixed(key), raw)
			names, bad = append(names, raw), true
		default:
			names, at = append(names, n.Name), append(at, n)
		}
	}
	return names, at, bad
}

// openTopics folds the topic records into the open topics of the tree, the
// earliest record first: each name is read as the tree stood when the record
// was written, so a later rename or merge does not turn an old record wrong.
func (c *Catalog) openTopics() {
	open := map[string]*TopicState{} // by current name
	type late struct {
		t   *TopicState
		r   *RecordFile
		raw string
	}
	var pending []late // an under: that named nothing when its record was read
	for _, r := range c.Records {
		if r.Kind != "topic" {
			continue
		}
		slug := r.one["slug"]
		switch {
		case slug == "":
			continue
		case !reSlug.MatchString(slug):
			r.add(r.at("slug"), "rec-slug", slug)
			continue
		}
		if n := c.resolve(slug); n != nil && n.Closed {
			r.add(r.at("slug"), "rec-name-twice", fixed(slug), fixed(c.L.Tree.Path))
			continue
		}
		if r.Test {
			// A test record may not change a topic that is not a test topic.
			real := ""
			look := func(name string) {
				if n := c.resolve(name); n != nil && !n.Closed && n.state != nil && !topicIsTest(n.state) && real == "" {
					real = n.Name
				}
			}
			look(slug)
			if r.one["op"] != "" {
				for _, f := range r.lists["from"] {
					look(f)
				}
			}
			if real != "" {
				r.add(r.at("test"), "rec-test-target", fixed("the topic "+real))
				c.unapplied[r.ID] = true
				continue
			}
		}
		t, first := open[slug], false
		if r.one["op"] != "" {
			for i, f := range r.lists["from"] {
				var src *TopicState
				if n := c.resolve(f); n != nil && !n.Closed {
					src = n.state
				}
				switch {
				case src == nil:
					r.add(r.listAt["from"][i], "rec-from", f)
				case src == t:
				case t == nil: // the earlier topic takes the new name
					delete(open, src.Node.Name)
					delete(c.nodes, src.Node.Name)
					c.alias[src.Node.Name] = src.Node
					c.aliasHow[src.Node.Name] = "renamed to"
					// A name the topic had before is its own again, no earlier one.
					delete(c.alias, slug)
					delete(c.aliasHow, slug)
					src.Node.Name = slug
					src.nameAt = r.order
					src.namedAt = r.order
					open[slug], c.nodes[slug], t = src, src.Node, src
				default: // the earlier topic goes into this one
					// When this one hangs below the earlier topic, the node that
					// led to it takes the earlier topic's home.
					for n, i := t.Node, 0; n != nil && i < 1000; n, i = parentOf(n), i+1 {
						if parentOf(n) == src.Node {
							n.Parent = src.Node.Parent
							break
						}
					}
					delete(open, src.Node.Name)
					delete(c.nodes, src.Node.Name)
					c.alias[src.Node.Name] = t.Node
					c.aliasHow[src.Node.Name] = "merged into"
					src.Node.into, src.merged = t.Node, true
				}
			}
		}
		if t == nil {
			if n := c.resolve(slug); n != nil { // a name a topic had before
				t = n.state
			}
		}
		if t == nil {
			t = &TopicState{Node: &TreeNode{Name: slug}, Fields: map[string]*FieldValue{}}
			t.Node.state = t
			open[slug], c.nodes[slug] = t, t.Node
			t.nameAt = r.order
			t.namedAt = r.order
			c.topics = append(c.topics, t)
			first = true
		}
		earlier := t.Records
		t.Records, t.Last = append(t.Records, r), r
		// A value that this record replaces no longer counts as a problem of
		// the records before it.
		replaces := func(key string) {
			for _, y := range earlier {
				y.drop(key)
			}
		}
		// The keys, each from the latest record that writes it. A value that
		// cannot be used is reported and not applied.
		switch raw := r.one["under"]; {
		case raw == "":
			if first && !r.has("under") {
				r.add(1, "rec-missing", fixed("under"), fixed(keyHolds("topic", "under")))
			}
		case strings.Contains(raw, "[["):
			r.add(r.at("under"), "rec-link", fixed("under"), raw)
		default:
			switch n := c.resolve(raw); {
			case n == nil:
				pending = append(pending, late{t, r, raw})
				if t.Node.Parent == nil {
					t.UnderRaw = raw
				}
			case under(n, t.Node):
				r.add(r.at("under"), "rec-cycle", raw)
			case c.belowDetail(n):
				r.add(r.at("under"), "rec-under-level", raw)
			default:
				t.Node.Parent, t.UnderRaw = n, ""
				t.underBy = r
				replaces("under")
			}
		}
		if len(r.lists["also"]) > 0 {
			var also []string
			var at []*TreeNode
			for i, raw := range r.lists["also"] {
				line := r.listAt["also"][i]
				switch n := c.resolve(raw); {
				case strings.Contains(raw, "[["):
					r.add(line, "rec-link", fixed("also"), raw)
				case n == nil:
					r.add(line, "rec-node", fixed("also"), raw)
				case !n.Closed || n.Depth != 1:
					r.add(line, "rec-also-top", raw)
				default:
					also, at = append(also, n.Name), append(at, n)
				}
			}
			if len(also) > 0 {
				t.Also, t.alsoAt = also, at
				replaces("also")
			}
		} else if r.clears("also") {
			t.Also, t.alsoAt = nil, nil
			replaces("also")
		}
		if len(r.lists["related"]) > 0 {
			t.related = r
			replaces("related")
		} else if r.clears("related") {
			t.related = nil
			replaces("related")
		}
		if len(r.lists["names"]) > 0 {
			t.Names = r.lists["names"]
			t.namedAt = r.order
			replaces("names")
		} else if r.clears("names") {
			t.Names = nil
			t.namedAt = r.order
			replaces("names")
		}
		if len(r.lists["from"]) > 0 {
			t.From, t.Op = r.lists["from"], r.one["op"]
		}
		if r.Body != "" {
			t.Desc = r.summaryLine()
			replaces(textKey)
		} else if first {
			r.add(1, "rec-no-text")
		}
		for name, fv := range r.fields {
			if fv.State != "not_recorded" {
				t.Fields[name] = fv
				replaces(name)
			} else if r.clears(name) {
				delete(t.Fields, name)
				replaces(name)
			}
		}
	}
	// An under: that named nothing is tried once more with the tree as it
	// finally stands: where two machines' clocks disagree, a topic's record
	// can be older than the record of the topic it hangs under.
	seq := map[*RecordFile]int{}
	for i, r := range c.Records {
		seq[r] = i
	}
	for _, p := range pending {
		t := canon(p.t.Node).state
		// A later record that gave the topic its home replaced this value.
		replaced := t.underBy != nil && seq[t.underBy] > seq[p.r]
		switch n := c.resolve(p.raw); {
		case n == nil:
			if !replaced {
				p.r.add(p.r.at("under"), "rec-node", fixed("under"), p.raw)
			}
		case t.Node.Parent != nil: // a later record gave the topic its home
		case under(n, t.Node):
			p.r.add(p.r.at("under"), "rec-cycle", p.raw)
		case c.belowDetail(n):
			p.r.add(p.r.at("under"), "rec-under-level", p.raw)
		default:
			t.Node.Parent, t.UnderRaw, t.underBy = n, "", p.r
		}
	}
	for _, t := range c.topics {
		// related: is for search only, so its names are read as the tree
		// finally stands.
		if t.related != nil {
			t.Related, _, _ = c.names(t.related, "related")
		}
		if t.merged || t.Last == nil {
			continue
		}
		// What a topic needs is asked of the folded topic.
		for _, f := range fieldsOf("topic", c.S) {
			if fv := t.Fields[f.Name]; f.Required && (fv == nil || fv.State == "not_recorded") {
				t.Last.add(1, "rec-required", fixed(f.Name))
			}
		}
	}
}

// place reads where a record, or a page's frontmatter, files itself: its main
// topic and, where the kind has them, also and detail.
func (c *Catalog) place(r *RecordFile, alsoDetail bool) *placing {
	p := &placing{topicRaw: r.one["topic"]}
	switch raw := p.topicRaw; {
	case raw == "":
	case strings.Contains(raw, "[["):
		r.add(r.at("topic"), "rec-link", fixed("topic"), raw)
	default:
		p.topic = c.lookups().topicTree().resolve(raw)
		switch d := depthOf(p.topic); {
		case p.topic == nil:
			r.add(r.at("topic"), "rec-node", fixed("topic"), raw)
		case c.S.Detail && d >= len(c.S.Levels):
			r.add(r.at("topic"), "rec-topic-level", raw)
		}
	}
	if alsoDetail {
		p.also, p.alsoAt, p.alsoBad = c.names(r, "also")
		p.detail, p.detailAt, p.detBad = c.names(r, "detail")
		var kept []*TreeNode
		for _, n := range p.detailAt {
			if p.topic != nil && parentOf(n) != p.topic {
				p.detBad = true
				r.add(r.at("detail"), "rec-detail-child", fixed(n.Name), fixed(p.topic.Name))
				continue
			}
			kept = append(kept, n)
		}
		p.detailAt = kept
	}
	return p
}

// placings reads where each record that is not a topic record files itself.
func (c *Catalog) placings() {
	for _, r := range c.Records {
		switch r.Kind {
		case "topic", "fix":
			continue
		}
		p := c.place(r, r.Kind != "change")
		c.own[r.ID] = p
		if r.Kind != "refile" && r.Kind != "change" {
			copied := *p
			c.cur[r.ID] = &copied
		}
	}
}

// The kinds a pointer may name, and how a problem's line says so.
var pointerKinds = map[string]struct {
	kinds []string
	says  string
}{
	"fix.ref":           {[]string{"note"}, "a fix corrects a note"},
	"refile.ref":        {[]string{"decision", "note"}, "a refile corrects a decision or a note"},
	"decision.replaces": {[]string{"decision"}, "a decision replaces a decision"},
	"decision.amends":   {[]string{"decision"}, "a decision amends a decision"},
}

// pointers checks the keys that name another record. A pointer to a record
// of the wrong kind is not followed.
func (c *Catalog) pointers() {
	for _, r := range c.Records {
		for _, key := range []string{"ref", "replaces", "amends"} {
			id := r.one[key]
			rule, ok := pointerKinds[r.Kind+"."+key]
			if id == "" || !ok {
				continue
			}
			switch to := c.ByID[id]; {
			case to == nil:
				r.add(r.at(key), "rec-ref", fixed(key), fixed(id))
			case !contains(rule.kinds, to.Kind):
				r.add(r.at(key), "rec-ref-kind", fixed(key), fixed(id), fixed(to.Kind), fixed(rule.says))
			}
		}
	}
}

// follows gives the record a pointer names when it is of a kind the pointer
// may name.
func (c *Catalog) follows(r *RecordFile, key string) *RecordFile {
	to := c.ByID[r.one[key]]
	if to == nil || !contains(pointerKinds[r.Kind+"."+key].kinds, to.Kind) {
		return nil
	}
	return to
}

// refiles applies each refile to its target, the earliest first: it replaces
// the topic, also and detail only when given, and a change of topic clears
// the detail unless the refile gives one. A refile that names something the
// tree does not have is reported and not applied.
func (c *Catalog) refiles() {
	for _, r := range c.Records {
		if r.Kind != "refile" {
			continue
		}
		to, p := c.follows(r, "ref"), c.own[r.ID]
		if to == nil || p.topic == nil || p.alsoBad || p.detBad || c.unapplied[r.ID] {
			continue
		}
		cur := c.cur[to.ID]
		changed := cur.topic != p.topic
		cur.topicRaw, cur.topic = p.topicRaw, p.topic
		// What the refile replaces no longer counts as the record's problem.
		to.drop("topic")
		if len(p.also) > 0 {
			cur.also, cur.alsoAt, cur.alsoBad = p.also, p.alsoAt, false
			to.drop("also")
		} else if r.clears("also") {
			cur.also, cur.alsoAt, cur.alsoBad = nil, nil, false
			to.drop("also")
		}
		if len(p.detail) > 0 && c.S.Detail {
			cur.detail, cur.detailAt, cur.detBad = p.detail, p.detailAt, false
			to.drop("detail")
		} else if changed || r.clears("detail") {
			cur.detail, cur.detailAt, cur.detBad = nil, nil, false
			to.drop("detail")
		}
	}
}

// placingOf says where a record is filed now: its own place after refiles, or
// for a fix the place of the record it refers to.
func (c *Catalog) placingOf(r *RecordFile, hops int) *placing {
	switch r.Kind {
	case "decision", "note":
		return c.cur[r.ID]
	case "change", "refile":
		return c.own[r.ID]
	case "fix":
		if to := c.ByID[r.one["ref"]]; to != nil && hops < 8 {
			return c.placingOf(to, hops+1)
		}
	}
	return nil
}

// reach lists the nodes an item's also: reaches: the item's own, then those of
// its main topic and of every open topic above it, since a topic's also:
// holds for everything filed under the topic.
func reach(p *placing) []*TreeNode {
	if p == nil {
		return nil
	}
	out := append([]*TreeNode{}, p.alsoAt...)
	for n, i := canon(p.topic), 0; n != nil && i < 1000; n, i = parentOf(n), i+1 {
		if n.state == nil {
			continue
		}
		for _, a := range n.state.alsoAt {
			seen := false
			for _, o := range out {
				seen = seen || o == a
			}
			if !seen {
				out = append(out, a)
			}
		}
	}
	return out
}

// firstOpen is the state a task starts in when none is given: the first open one.
func firstOpen(s *Settings) string {
	for _, sv := range s.States {
		if sv.Category == "open" {
			return sv.Value
		}
	}
	return ""
}

// items builds what find lists: one item per record, one per open topic.
func (c *Catalog) items() {
	// Each record's fixes; each decision's replacements. A record that is
	// not applied counts in none.
	for _, r := range c.Records {
		if c.unapplied[r.ID] {
			continue
		}
		switch r.Kind {
		case "fix":
			if to := c.follows(r, "ref"); to != nil {
				c.fixedBy[to.ID] = append(c.fixedBy[to.ID], r.ID)
			}
		case "decision":
			// A decision that names both replaces nothing.
			if to := c.follows(r, "replaces"); to != nil && r.one["amends"] == "" {
				c.replacedBy[to.ID] = append(c.replacedBy[to.ID], r.ID)
			}
		}
	}
	for _, r := range c.Records {
		if r.Kind == "topic" {
			continue
		}
		it := &Item{Rec: r, Part: "record", ID: r.ID, IDStable: true, Path: r.Path, Date: r.Date, Kind: r.Kind,
			Place: c.placingOf(r, 0), Text: r.Body, Head: r.summaryLine(), Test: r.Test}
		c.byID[r.ID] = it
		for _, f := range fieldsOf(r.Kind, c.S) {
			it.Fields = append(it.Fields, r.fields[f.Name])
		}
		if r.Kind == "fix" && it.Place != nil {
			if it.Place.topicRaw != "" {
				it.Inherited = append(it.Inherited, "topic")
			}
			if len(it.Place.also) > 0 {
				it.Inherited = append(it.Inherited, "also")
			}
			if len(it.Place.detail) > 0 {
				it.Inherited = append(it.Inherited, "detail")
			}
		}
		c.Items = append(c.Items, it)
	}
	for _, t := range c.topics {
		if t.merged || t.Last == nil {
			continue
		}
		it := &Item{Rec: t.Last, Part: "record", ID: t.Last.ID, IDStable: true, Path: t.Last.Path, Date: t.Last.Date,
			Kind: "topic", Topic: t, Text: t.Desc, Head: t.Desc, Test: true,
			Place: &placing{topicRaw: t.Node.Name, topic: t.Node, also: t.Also, alsoAt: t.alsoAt}}
		for _, r := range t.Records {
			it.Test = it.Test && r.Test
			c.byID[r.ID] = it
		}
		for _, f := range fieldsOf("topic", c.S) {
			fv := t.Fields[f.Name]
			if fv == nil {
				fv = &FieldValue{Field: f, State: "not_recorded"}
			}
			it.Fields = append(it.Fields, fv)
		}
		c.Items = append(c.Items, it)
	}
	// An item's problems are its record's; a topic's are those of all its records.
	for _, it := range c.Items {
		it.Reach = reach(it.Place)
		if it.Kind == "decision" {
			it.ReplacedBy = c.replacers(it.Rec)
		}
		if it.Topic == nil {
			it.Problems = it.Rec.Problems
			continue
		}
		for _, r := range it.Topic.Records {
			it.Problems = append(it.Problems, r.Problems...)
		}
	}
	// Pages, their entries and their checkboxes; a page's problems are read by now.
	for _, pg := range c.Pages {
		for _, it := range pg.items {
			it.Reach = reach(it.Place)
			if it.Part == "page" {
				it.Problems = pg.FM.Problems
			}
			c.Items = append(c.Items, it)
		}
	}
	orderItems(c.Items)
}

// orderItems orders items as find lists them: by date, those without a date
// last; within one page and date in document order; otherwise by id. A page's
// entries and checkboxes go by their page's id (its path when it has none),
// so that they keep their document order.
func orderItems(items []*Item) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.Date != b.Date {
			if a.Date == "" || b.Date == "" {
				return b.Date == ""
			}
			return a.Date < b.Date
		}
		if ga, gb := a.group(), b.group(); ga != gb {
			return naturalLess(ga, gb)
		}
		return a.Pos < b.Pos
	})
}

// group is what an item is ordered by after its date: its id, or for a page
// and its items the page's id, else the page's path.
func (it *Item) group() string {
	if pg := it.Page; pg != nil {
		if pg.ID != "" {
			return pg.ID
		}
		return pg.Path
	}
	return it.ID
}

// idParts splits an id into its parts: runs of letters and digits, and the
// marks between them.
func idParts(s string) []string {
	var parts []string
	start := 0
	word := func(c byte) bool {
		return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
	}
	for i := 1; i <= len(s); i++ {
		if i == len(s) || word(s[i]) != word(s[i-1]) {
			parts = append(parts, s[start:i])
			start = i
		}
	}
	return parts
}

// naturalLess compares two ids part by part: two parts that are both numbers
// as numbers, so that /2 comes before /10; any other pair as text, so that a
// record id's hexadecimal end keeps its plain order.
func naturalLess(a, b string) bool {
	pa, pb := idParts(a), idParts(b)
	for i := 0; i < len(pa) && i < len(pb); i++ {
		x, y := pa[i], pb[i]
		if x == y {
			continue
		}
		if digitRun(x) == len(x) && digitRun(y) == len(y) {
			nx, ny := strings.TrimLeft(x, "0"), strings.TrimLeft(y, "0")
			if len(nx) != len(ny) {
				return len(nx) < len(ny)
			}
			if nx != ny {
				return nx < ny
			}
		}
		return x < y
	}
	return len(pa) < len(pb)
}

func digitRun(s string) int {
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	return n
}
