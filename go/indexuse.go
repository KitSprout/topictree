package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// The kept index moved to the tree a store is read from, and the lookups it
// answers.

// ixView is the index at the tree a store was read from: the kept index moved
// to a commit, and the files laid over that commit (git's index for a hook,
// a file a write is about to change).
type ixView struct {
	x     *ixStore
	over  map[string]*fileFacts // the files laid over: their facts, nil for none
	more  map[string][]string   // key -> values the files laid over bring
	gone  map[string]map[string]bool
	moved bool
}

func (v *ixView) factsAt(p string) *fileFacts {
	if f, ok := v.over[p]; ok {
		return f
	}
	return v.x.factsAt(p)
}

// lay puts a file's facts over the commit's.
func (v *ixView) lay(p string, f *fileFacts) {
	old := v.factsAt(p)
	for _, e := range old.entryList() {
		if v.gone[e[0]] == nil {
			v.gone[e[0]] = map[string]bool{}
		}
		v.gone[e[0]][e[1]] = true
		v.more[e[0]] = remove(v.more[e[0]], e[1])
	}
	for _, e := range f.entryList() {
		delete(v.gone[e[0]], e[1])
		v.more[e[0]] = insert(v.more[e[0]], e[1])
	}
	v.over[p] = f
}

// keep says whether a value of the commit's index stays at the view's tree.
func (v *ixView) keep(key, val string) bool { return !v.gone[key][val] }

// values gives every value of a key at the view's tree, in order.
func (v *ixView) values(key string) []string {
	var out []string
	for _, val := range v.x.values(key) {
		if v.keep(key, val) {
			out = append(out, val)
		}
	}
	for _, val := range v.more[key] {
		out = insert(out, val)
	}
	return out
}

// piecewise gives the values of an ordered key piece by piece, the pieces
// from the greatest down (down) or from a piece up; it stops when each
// returns false.
func (v *ixView) piecewise(key string, down bool, from string, each func(vals []string) bool) {
	have := map[string]bool{}
	for _, p := range v.x.piecesOf(key) {
		have[p] = true
	}
	for _, val := range v.more[key] {
		have[v.x.pieceOf(key, val)] = true
	}
	var ps []string
	for p := range have {
		if down || p >= from {
			ps = append(ps, p)
		}
	}
	sort.Strings(ps)
	if down {
		for i, j := 0, len(ps)-1; i < j; i, j = i+1, j-1 {
			ps[i], ps[j] = ps[j], ps[i]
		}
	}
	for _, p := range ps {
		var vals []string
		for _, val := range v.x.raw(pieceKey(key, p)) {
			if v.keep(key, val) {
				vals = append(vals, val)
			}
		}
		for _, val := range v.more[key] {
			if v.x.pieceOf(key, val) == p {
				vals = insert(vals, val)
			}
		}
		if !each(vals) {
			return
		}
	}
}

// ---- finding the index for a tree

// ixAt holds, for this process, the kept index moved to each commit asked
// about, by commit id.
var ixAt = map[string]*ixStore{}

// ixBuilds counts the indexes built from every file in this process.
var ixBuilds int

// ixNoted: the line that says the index was built is written once, to the
// debug log only.
var ixNoted bool

// noIndex: TT_NO_INDEX turns the kept index off; the lookups are answered
// from the store as read.
func noIndex() bool { return os.Getenv("TT_NO_INDEX") != "" }

// viewOf gives the index at the tree a store was read from, nil when the
// source is no tree of this folder's git (the working folder) or lays
// topictree.yaml or a list file over one.
func viewOf(from source, s *Settings, ls *Lists) *ixView {
	if noIndex() || !indexSettings(s) {
		return nil
	}
	switch g := from.(type) {
	case *gitSource:
		switch {
		case g.rev != "":
			if g.commit == "" {
				c, err := git("rev-parse", "-q", "--verify", g.rev+"^{commit}")
				if err != nil || c == "" {
					return nil
				}
				g.commit = c // the commit it was listed from
			}
			x := ixCommit(g.commit, s, ls)
			if x == nil {
				return nil
			}
			return &ixView{x: x, over: map[string]*fileFacts{}, more: map[string][]string{}, gone: map[string]map[string]bool{}}
		case g.staged:
			head, err := git("rev-parse", "-q", "--verify", "HEAD^{commit}")
			if err != nil || head == "" {
				return nil
			}
			out, err := git("diff-index", "--cached", "-r", "-z", "--no-renames", head)
			if err != nil {
				return nil
			}
			changed := rawDiff(out)
			if touchesSettings(changed, s) {
				return nil
			}
			x := ixCommit(head, s, ls)
			if x == nil {
				return nil
			}
			v := &ixView{x: x, over: map[string]*fileFacts{}, more: map[string][]string{}, gone: map[string]map[string]bool{}}
			fr := newFactsReader(s, ls)
			var paths []string
			for _, ch := range changed {
				paths = append(paths, ch.path)
			}
			g.prefetch(paths)
			for _, ch := range changed {
				var f *fileFacts
				if b := g.files[ch.path]; b != nil {
					f = fr.read(g, ch.path, b.mode, b.sha)
				}
				v.lay(ch.path, f)
			}
			return v
		}
	case *overSource:
		for p := range g.put {
			if p == settingsFile || (s.Lists != "" && inFolder(p, s.Lists)) {
				return nil
			}
		}
		for p := range g.gone {
			if p == settingsFile || (s.Lists != "" && inFolder(p, s.Lists)) {
				return nil
			}
		}
		v := viewOf(g.base, s, ls)
		if v == nil {
			return nil
		}
		fr := newFactsReader(s, ls)
		for p := range g.gone {
			v.lay(p, nil)
		}
		for p := range g.put {
			v.lay(p, fr.read(g, p, "100644", ""))
		}
		return v
	}
	return nil
}

// indexSettings says whether a store's settings can be read, so its files
// can.
func indexSettings(s *Settings) bool {
	return s != nil && !s.Broken && !s.Missing && s.NotPlain == "" && s.NewerFormat == "" && !s.NotFormat3
}

// touchesSettings says whether a change reaches topictree.yaml or a list file.
func touchesSettings(changed []rawChange, s *Settings) bool {
	for _, ch := range changed {
		if ch.path == settingsFile || (s.Lists != "" && inFolder(ch.path, s.Lists)) {
			return true
		}
	}
	return false
}

// rawChange is one file a diff names, with what it holds after.
type rawChange struct {
	path, mode, sha string // mode 000000 and no sha: the file is gone
}

// rawDiff reads git's raw diff output, -z.
func rawDiff(out string) []rawChange {
	var chs []rawChange
	f := strings.Split(out, "\x00")
	for i := 0; i+1 < len(f); i += 2 {
		meta := strings.Fields(strings.TrimPrefix(f[i], ":"))
		if len(meta) < 5 {
			break
		}
		ch := rawChange{path: f[i+1], mode: meta[1], sha: meta[3]}
		if strings.Trim(ch.sha, "0") == "" {
			ch.mode, ch.sha = "000000", ""
		}
		chs = append(chs, ch)
	}
	return chs
}

// ixCommit gives the kept index moved to a commit: read and moved from the
// commit it was kept at, or built again from every file. It is kept again when
// the commit is HEAD and the store folder's lock can be had.
func ixCommit(c string, s *Settings, ls *Lists) *ixStore {
	if x := ixAt[c]; x != nil {
		return x
	}
	gd := commonGitDir()
	if gd == "" {
		return nil
	}
	dir := filepath.Join(gd, "topictree", "index")
	x, why := openIxStore(dir)
	moved := false
	if x != nil && x.commit != c {
		out, err := git("diff-tree", "-r", "-z", "--no-renames", x.commit, c)
		switch changed := rawDiff(out); {
		case err != nil:
			x, why = nil, "the commit it was kept at is gone"
		case touchesSettings(changed, s):
			x, why = nil, settingsFile+" or a list file changed"
		default:
			moveTo(x, changed, s, ls)
			moved = true
		}
	}
	if x != nil && x.err != nil {
		x, why = nil, "it cannot be read"
	}
	if x == nil {
		var err error
		if x, err = buildIndex(dir, c, s, ls); err != nil {
			return nil
		}
		ixBuilds++
		facts.index = true
		moved = true
		if !ixNoted && st.gitDir != "" {
			ixNoted = true
			debugLine("index", fmt.Sprintf("the store's index was built from every file (%s)", why))
		}
	}
	x.commit = c
	if moved {
		keepIndex(x)
	}
	ixAt[c] = x
	return x
}

// buildIndexAtInit builds the store's index when the store folder is set
// up, so that a later call finds it; the setup reads every file anyway, so it
// says nothing of it.
func buildIndexAtInit() {
	head, err := git("rev-parse", "-q", "--verify", "HEAD^{commit}")
	if err != nil || head == "" || noIndex() {
		return
	}
	t, err := treeSource(head)
	if err != nil {
		return
	}
	at := loadStore(t)
	if !indexSettings(at.Settings) {
		return
	}
	noted := ixNoted
	ixNoted = true
	ixCommit(head, at.Settings, at.Lists)
	ixNoted = noted
}

// moveTo reads the files a diff names and puts their facts in the index.
func moveTo(x *ixStore, changed []rawChange, s *Settings, ls *Lists) {
	g := newGitSource()
	var paths []string
	for _, ch := range changed {
		if ch.sha != "" {
			g.add(ch.path, ch.mode, ch.sha)
			paths = append(paths, ch.path)
		}
	}
	g.prefetch(paths)
	fr := newFactsReader(s, ls)
	for _, ch := range changed {
		var f *fileFacts
		if ch.sha != "" {
			f = fr.read(g, ch.path, ch.mode, ch.sha)
		}
		x.put(ch.path, f)
	}
}

// buildIndex reads every file of a commit for its facts.
func buildIndex(dir, c string, s *Settings, ls *Lists) (*ixStore, error) {
	if dir != "" { // the index file is built again; "" is a comparison in memory
		defer debugPhase("index")()
	}
	t, err := treeSource(c)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, p := range t.allFiles() {
		if recordPath(p, t.files[p].mode, s) || pageReadPath(p, s) {
			paths = append(paths, p)
		}
	}
	prefetchAll(t, paths)
	fr := newFactsReader(s, ls)
	var facts []*fileFacts
	for _, p := range paths {
		if f := fr.read(t, p, t.files[p].mode, t.files[p].sha); f != nil {
			facts = append(facts, f)
		}
	}
	x := newIxStore(dir)
	x.commit = c
	x.fill(facts)
	return x, nil
}

// fill puts files' facts in an empty index at once.
func (x *ixStore) fill(facts []*fileFacts) {
	all := map[string][]string{}
	for _, f := range facts {
		x.facts[shardOf(f.path, x.shards)][f.path] = f
		for _, e := range f.entries {
			all[e[0]] = append(all[e[0]], e[1])
		}
	}
	for k, vs := range all {
		sort.Strings(vs)
		if !ordered(k) && len(vs) <= x.splitAt {
			x.maps[shardOf(k, x.shards)][k] = vs
			continue
		}
		byPiece := map[string][]string{}
		for _, v := range vs {
			p := x.pieceOf(k, v)
			byPiece[p] = append(byPiece[p], v)
		}
		mark := []string{splitMark}
		for p, pv := range byPiece {
			mark = append(mark, p)
			pk := pieceKey(k, p)
			x.maps[shardOf(pk, x.shards)][pk] = pv
		}
		sort.Strings(mark[1:])
		x.maps[shardOf(k, x.shards)][k] = mark
	}
	for i := 0; i < x.shards; i++ {
		x.dirty[i], x.fdirty[i] = true, true
	}
}

// keepIndex writes the index when it stands at HEAD and this call holds the
// store folder's lock, or can take it without waiting.
func keepIndex(x *ixStore) {
	if st.gitDir == "" || x.dir == "" {
		return
	}
	if head, _ := git("rev-parse", "-q", "--verify", "HEAD^{commit}"); head != x.commit {
		return
	}
	if st.unlock == nil {
		if err := st.lock(0); err != nil {
			return
		}
		defer func() {
			if st.unlock != nil {
				st.unlock()
				st.unlock = nil
			}
		}()
	}
	_ = x.save()
}

// ---- the lookups the index answers

// indexed gives the lookups a write asks: answered from the kept index when
// there is one for the tree the store was read from, else from the store as
// read. The index names the files; what they are is taken from the store as
// read, so an answer is the same as the store's (lookups_test.go,
// index_test.go).
func (c *Catalog) indexed() lookups {
	if c.kept != nil {
		return c.kept
	}
	c.kept = readLookups{c}
	if c.scope != nil {
		c.kept = indexLookups{read: readLookups{c}, v: c.scope.side.v, sc: c.scope}
		return c.kept
	}
	if v := viewOf(c.from, c.S, c.L); v != nil {
		c.kept = indexLookups{read: readLookups{c}, v: v}
	}
	return c.kept
}

// indexLookups answers the lookups from the index's files.
type indexLookups struct {
	read readLookups
	v    *ixView
	sc   *scopeCore // the store as read holds only some files: the others are read when asked
}

// on gives the lookups of the store as read, over the files a key's values
// name alone.
func (l indexLookups) on(paths []string) readLookups {
	c := l.read.c
	if l.sc != nil {
		c = l.sc.catalogFor(c, paths)
	}
	if c.at == nil {
		c.at = map[string]int{}
		for i, pg := range c.Pages {
			c.at["p\x00"+pg.Path] = i
		}
		for i, r := range c.Records {
			c.at["r\x00"+r.Path] = i
		}
		for i, it := range c.Items {
			if it.Part == "record" && it.Rec != nil && it.Topic == nil {
				c.at["i\x00"+it.Rec.Path] = i
			}
		}
	}
	var pi, ri, ii []int
	for _, p := range paths {
		if i, ok := c.at["p\x00"+p]; ok {
			pi = append(pi, i)
		}
		if i, ok := c.at["r\x00"+p]; ok {
			ri = append(ri, i)
		}
		if i, ok := c.at["i\x00"+p]; ok {
			ii = append(ii, i)
		}
	}
	sort.Ints(pi)
	sort.Ints(ri)
	sort.Ints(ii)
	sub := *c
	sub.Pages, sub.Records, sub.Items = nil, nil, nil
	for _, i := range pi {
		sub.Pages = append(sub.Pages, c.Pages[i])
	}
	for _, i := range ri {
		sub.Records = append(sub.Records, c.Records[i])
	}
	for _, i := range ii {
		sub.Items = append(sub.Items, c.Items[i])
	}
	return readLookups{&sub}
}

// valuePaths gives the paths of a key's values: the path itself, or what follows
// the value's leading part.
func valuePaths(vals []string) []string {
	out := make([]string, 0, len(vals))
	for _, v := range vals {
		if _, p, ok := strings.Cut(v, "\x1f"); ok {
			v = p
		}
		out = append(out, v)
	}
	return out
}

func (l indexLookups) holdersIx(id string) idHolders {
	var h idHolders
	ps := l.v.values(ixKey("i", id))
	if id == "" || len(ps) == 0 {
		return h
	}
	sub := l.on(ps)
	for _, r := range sub.c.Records {
		if r.ID == id {
			h.record = r
			break
		}
	}
	for _, pg := range sub.c.Pages {
		if pg.held == id {
			h.pages = append(h.pages, pg)
		}
	}
	// An item's id is that of a file the index names: the store as read
	// says which item has it.
	h.item, h.anchors = sub.c.byID[id], sub.c.dupAnchor[id]
	return h
}

func (l indexLookups) pageAtIx(p string) *PageFile {
	if f := l.v.factsAt(p); f == nil || f.part != "page" {
		return nil
	}
	return l.on([]string{p}).pageAt(p)
}

func (l indexLookups) highestIx(f *Field, sr *Series) int {
	if f == nil || sr == nil {
		return 0
	}
	high := 0
	l.v.piecewise(ixKey("h", f.Name, sr.Prefix), true, "", func(vals []string) bool {
		// the piece's files from the greatest number down: the first that the
		// store as read holds gives the highest
		for i := len(vals) - 1; i >= 0; i-- {
			if n := l.on(valuePaths(vals[i:i+1])).highest(f, sr); n > 0 {
				high = n
				return false
			}
		}
		return true
	})
	return high
}

func (l indexLookups) numberedIx(f *Field, v string) numberHeld {
	if f == nil || v == "" {
		return numberHeld{}
	}
	return l.on(l.v.values(ixKey("n", f.Name, v))).numbered(f, v)
}

func (l indexLookups) childrenIx(id string) []*PageFile {
	return l.on(l.v.values(ixKey("c", id))).children(id)
}

func (l indexLookups) twinsIx(topic, title string) []*PageFile {
	return l.on(l.v.values(ixKey("t", foldKey(title)))).twins(topic, title)
}

func (l indexLookups) refsToIx(id string) []fileRef {
	if id == "" {
		return nil
	}
	return l.on(l.v.values(ixKey("r", id))).refsTo(id)
}

func (l indexLookups) usersIx(list, value string) []fileRef {
	if l.read.c.L == nil || list == "" {
		return nil
	}
	return l.on(l.v.values(ixKey("u", list, value))).users(list, value)
}

// Each answer comes from the index; when a shard it names could not be read
// (another process's save may have removed it meanwhile), from the store as
// read.

func (l indexLookups) holders(id string) idHolders {
	out := l.holdersIx(id)
	if l.v.x.err != nil {
		return l.read.holders(id)
	}
	return out
}

func (l indexLookups) pageAt(p string) *PageFile {
	out := l.pageAtIx(p)
	if l.v.x.err != nil {
		return l.read.pageAt(p)
	}
	return out
}

func (l indexLookups) highest(f *Field, sr *Series) int {
	out := l.highestIx(f, sr)
	if l.v.x.err != nil {
		return l.read.highest(f, sr)
	}
	return out
}

func (l indexLookups) numbered(f *Field, v string) numberHeld {
	out := l.numberedIx(f, v)
	if l.v.x.err != nil {
		return l.read.numbered(f, v)
	}
	return out
}

func (l indexLookups) children(id string) []*PageFile {
	out := l.childrenIx(id)
	if l.v.x.err != nil {
		return l.read.children(id)
	}
	return out
}

func (l indexLookups) twins(topic, title string) []*PageFile {
	out := l.twinsIx(topic, title)
	if l.v.x.err != nil {
		return l.read.twins(topic, title)
	}
	return out
}

func (l indexLookups) refsTo(id string) []fileRef {
	out := l.refsToIx(id)
	if l.v.x.err != nil {
		return l.read.refsTo(id)
	}
	return out
}

func (l indexLookups) users(list, value string) []fileRef {
	out := l.usersIx(list, value)
	if l.v.x.err != nil {
		return l.read.users(list, value)
	}
	return out
}

func (l indexLookups) ofKind(kind string) []*PageFile {
	out := l.ofKindIx(kind)
	if l.v.x.err != nil {
		return l.read.ofKind(kind)
	}
	return out
}

func (l indexLookups) recent(kind, since string) []*Item {
	out := l.recentIx(kind, since)
	if l.v.x.err != nil {
		return l.read.recent(kind, since)
	}
	return out
}

// topicTree gives the store's own tree: its nodes are the ones every other
// answer and the store's items point at, which callers compare. The index
// folds the same tree from the topic records it keeps (ixView.fold);
// check --full and the tests hold the two equal.
func (l indexLookups) topicTree() *topicTree { return l.read.topicTree() }

func (l indexLookups) ofKindIx(kind string) []*PageFile {
	return l.on(l.v.values(ixKey("k", kind))).ofKind(kind)
}

func (l indexLookups) recentIx(kind, since string) []*Item {
	var ps []string
	from := since[:min(len(since), 7)]
	l.v.piecewise(ixKey("d", kind), false, from, func(vals []string) bool {
		for _, v := range vals {
			if t, p, _ := strings.Cut(v, "\x1f"); t >= since {
				ps = append(ps, p)
			}
		}
		return true
	})
	return l.on(ps).recent(kind, since)
}

// fold folds the topic records the index holds into the tree, as reading the
// store does (Catalog.openTopics), from their texts the index keeps: no file
// is read. The fold runs over every topic record, the earliest first, so a
// record dated earlier than the others takes its place in the order as it
// does in the store as read.
func (v *ixView) fold(s *Settings, ls *Lists) *topicTree {
	c := newCatalog(s, ls)
	put := map[string][]byte{}
	var recs []*RecordFile
	for _, p := range valuePaths(v.values(ixKey("d", "topic"))) {
		f := v.factsAt(p)
		if f == nil || !f.ok || f.text == "" || v.keeper(f.id) != p {
			continue
		}
		put[p] = []byte(f.text)
		recs = append(recs, nil)
		recs[len(recs)-1] = &RecordFile{Path: p}
	}
	from := &overSource{base: noSource{}, put: put, gone: map[string]bool{}}
	withSource(from, func() {
		for i, r := range recs {
			recs[i], _ = readRecordFile(r.Path, s, ls)
		}
	})
	sort.SliceStable(recs, func(i, j int) bool {
		a, b := recs[i], recs[j]
		if a.order != b.order {
			return a.order < b.order
		}
		return naturalLess(a.ID, b.ID)
	})
	c.Records = recs
	for _, r := range recs {
		c.ByID[r.ID] = r
	}
	c.closedTree()
	c.openTopics()
	return &c.topicTree
}

// keeper gives the record file that keeps an id: the first by path among
// the record files read as records that hold it.
func (v *ixView) keeper(id string) string {
	for _, p := range v.values(ixKey("i", id)) {
		if f := v.factsAt(p); f != nil && f.part == "record" && f.ok {
			return p
		}
	}
	return ""
}

// nodeText describes a node of the tree, and its topic's folded state, by
// name: two trees folded apart compare by it.
func nodeText(n *TreeNode) string {
	if n == nil {
		return "none"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s closed=%v depth=%d retired=%v", n.Name, n.Closed, n.Depth, n.Retired)
	for p, i := parentOf(n), 0; p != nil && i < 100; p, i = parentOf(p), i+1 {
		b.WriteString(" < " + p.Name)
	}
	if n.into != nil {
		b.WriteString(" into " + canon(n).Name)
	}
	if t := n.state; t != nil {
		fmt.Fprintf(&b, " under-raw=%q also=%q related=%q names=%q from=%q op=%q desc=%q merged=%v", t.UnderRaw, t.Also, t.Related, t.Names, t.From, t.Op, t.Desc, t.merged)
		var fs []string
		for k, fv := range t.Fields {
			if fv != nil {
				fs = append(fs, k+"="+fv.One+"/"+strings.Join(fv.Many, ",")+"/"+fv.State)
			}
		}
		sort.Strings(fs)
		fmt.Fprintf(&b, " fields=%q", fs)
		for _, r := range t.Records {
			b.WriteString(" rec " + r.Path)
		}
		if t.Last != nil {
			b.WriteString(" last " + t.Last.Path)
		}
	}
	return b.String()
}

// treeText describes a whole tree: its nodes, its earlier names and its
// open topics.
func treeText(t *topicTree) string {
	var lines []string
	for name, n := range t.nodes {
		lines = append(lines, "node "+name+": "+nodeText(n))
	}
	for name, n := range t.alias {
		lines = append(lines, "alias "+name+" ("+t.aliasHow[name]+"): "+nodeText(canon(n)))
	}
	sort.Strings(lines)
	for _, ts := range t.topics {
		lines = append(lines, "topic "+nodeText(ts.Node))
	}
	return strings.Join(lines, "\n")
}

// ---- the index against a full read

// indexDrift compares the kept index, moved to HEAD, with one built from
// every file of HEAD, and the topic tree it folds with the tree of HEAD as
// read: what differs.
func indexDrift(at *Store) (drift []string, ok bool) {
	head, err := git("rev-parse", "-q", "--verify", "HEAD^{commit}")
	if err != nil || head == "" || noIndex() || at.Cat == nil {
		return nil, false
	}
	s, ls := at.Settings, at.Lists
	x := ixCommit(head, s, ls)
	if x == nil {
		return nil, false
	}
	fresh, err := buildIndex("", head, s, ls)
	if err != nil {
		return nil, false
	}
	drift = compareIndexes(x, fresh)
	v := &ixView{x: x, over: map[string]*fileFacts{}, more: map[string][]string{}, gone: map[string]map[string]bool{}}
	if treeText(v.fold(s, ls)) != treeText(&at.Cat.topicTree) {
		drift = append(drift, "the topic tree")
	}
	return drift, true
}

// compareIndexes names what two indexes hold differently: a file's facts, a
// key's values.
func compareIndexes(a, b *ixStore) []string {
	var out []string
	fa, fb := map[string]*fileFacts{}, map[string]*fileFacts{}
	for _, f := range a.allFacts() {
		fa[f.path] = f
	}
	for _, f := range b.allFacts() {
		fb[f.path] = f
	}
	var ps []string
	for p := range fa {
		ps = append(ps, p)
	}
	for p := range fb {
		if fa[p] == nil {
			ps = append(ps, p)
		}
	}
	sort.Strings(ps)
	for _, p := range ps {
		if !factsSame(fa[p], fb[p]) || (fa[p] != nil && fb[p] != nil && fa[p].blob != fb[p].blob) {
			out = append(out, "the facts of "+p)
		}
	}
	ea, eb := a.entries(), b.entries()
	var ks []string
	for k := range ea {
		ks = append(ks, k)
	}
	for k := range eb {
		if _, ok := ea[k]; !ok {
			ks = append(ks, k)
		}
	}
	sort.Strings(ks)
	for _, k := range ks {
		if strings.Join(ea[k], "\n") != strings.Join(eb[k], "\n") {
			out = append(out, "the files of the key "+strconv.Quote(strings.ReplaceAll(strings.ReplaceAll(k, "\x1f", " "), "\x1e", " ")))
		}
	}
	return out
}
