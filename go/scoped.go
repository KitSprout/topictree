package main

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The scoped check: the problems a change brings, found by reading the files
// the change can concern rather than the whole store. For a change from one
// tree to another, the affected set is the files whose problems can differ:
//
//   - the files the change adds, changes or removes;
//   - every file that holds an id one of them holds, on either side: a
//     duplicate keeps its id or loses it to another file, and a page that
//     loses its id loses its items' ids;
//   - for each of those files, the files that name an id it holds (a pointer,
//     a parent, a blocked_by), the files that hold a number it holds, and the
//     files it names, whose problems a refile or a test record changes;
//   - when a topic record is among them, every topic record, and the files
//     that write a name of the tree whose place in the tree changes;
//   - the files that the records among all of these name: a refile that
//     comes to apply, or no longer does, changes its target's problems.
//
// The problems of the affected set are compared before and after the change.
// Each side is read over the affected set and the files their problems depend
// on (scopeSide.closure): the settings and list files, every topic record,
// the holders of the ids and numbers the files hold or name, and the records
// that name them. The kept index says which files those are. The answer is
// the one comparing the whole store before and after gives (scoped_test.go).
//
// A change of topictree.yaml or of a list file is compared over the whole
// store: what such a change brings, no key scopes. A value added to the list
// file of a field or of the owners is the exception: it brings no problem but
// the list file's own (listAddIntroduced).

// scopeSide is one side of a change, a tree, with the index at it.
type scopeSide struct {
	from source
	s    *Settings
	ls   *Lists
	v    *ixView
	read map[string]*Store // the stores read over some files, by those files
}

// sideAt gives the side of a tree, nil when the scoped check cannot be made
// on it: its settings cannot be read, or no index stands for it.
func sideAt(from source) *scopeSide {
	if from == nil {
		return nil
	}
	var s *Settings
	var ls *Lists
	keep := unnormal
	unnormal = map[string][]string{}
	withSource(from, func() {
		s = loadSettings()
		if indexSettings(s) {
			ls, _ = loadLists(s)
		}
	})
	unnormal = keep
	if !indexSettings(s) {
		return nil
	}
	v := viewOf(from, s, ls)
	if v == nil {
		return nil
	}
	return &scopeSide{from: from, s: s, ls: ls, v: v, read: map[string]*Store{}}
}

// settingsChange says whether a change reaches topictree.yaml or a file of
// the lists folder, on either side's settings.
func settingsChange(changed []string, sides ...*Settings) bool {
	for _, p := range changed {
		if p == settingsFile {
			return true
		}
		for _, s := range sides {
			if s != nil && s.Lists != "" && inFolder(p, s.Lists) {
				return true
			}
		}
	}
	return false
}

// sidesOf gives the two sides of a change for the scoped check, nil when it
// cannot be made: the change reaches topictree.yaml or a list file, which is
// asked first since such a change would build the index again, or a side has
// no index.
func sidesOf(before, after source, changed []string) (b, a *scopeSide) {
	if settingsChange(changed, settingsAt(before), settingsAt(after)) {
		return nil, nil
	}
	if b, a = sideAt(before), sideAt(after); b == nil || a == nil {
		return nil, nil
	}
	return b, a
}

// filesUnder lists the files of a source under a folder, "" for none.
func filesUnder(from source, dir string) []string {
	dir = strings.TrimSuffix(dir, "/")
	if dir == "" {
		return nil
	}
	var out []string
	var walk func(d string)
	walk = func(d string) {
		ents, _ := from.entries(d)
		for _, e := range ents {
			p := d + "/" + e.name
			if e.kind == "dir" {
				walk(p)
			} else {
				out = append(out, p)
			}
		}
	}
	walk(dir)
	return out
}

// closure gives the files to read so that the given files' problems are the
// ones reading the whole store gives them.
func (sd *scopeSide) closure(core []string) map[string]bool {
	v := sd.v
	keep := map[string]bool{settingsFile: true}
	for _, p := range filesUnder(sd.from, sd.s.Lists) {
		keep[p] = true
	}
	// Whether a file keeps its own id: every file that holds it.
	ownID := func(p string) {
		if f := v.factsAt(p); f != nil && f.id != "" {
			for _, h := range v.values(ixKey("i", f.id)) {
				keep[h] = true
			}
		}
	}
	hold := func(key string) {
		for _, h := range v.values(key) {
			keep[h] = true
			ownID(h)
		}
	}
	// The topic tree: every topic record.
	for _, p := range valuePaths(v.values(ixKey("d", "topic"))) {
		keep[p] = true
		ownID(p)
	}
	for _, p := range core {
		keep[p] = true
		f := v.factsAt(p)
		if f == nil {
			continue
		}
		ownID(p)
		for _, e := range f.entries {
			letter, rest, _ := strings.Cut(e[0], "\x1f")
			switch letter {
			case "i", "n":
				hold(e[0])
			case "r":
				hold(ixKey("i", rest))
			}
		}
		// The records that name a record: a refile drops what it replaces
		// from the record's problems.
		if f.part == "record" && f.id != "" {
			for _, q := range v.values(ixKey("r", f.id)) {
				if g := v.factsAt(q); g != nil && g.part == "record" {
					keep[q] = true
					ownID(q)
				}
			}
		}
	}
	return keep
}

// narrowed is a source that holds only some files of another.
func narrowed(from source, keep map[string]bool) source {
	switch x := from.(type) {
	case *gitSource:
		g := newGitSource()
		var paths []string
		for p := range keep {
			if x.files[p] != nil {
				paths = append(paths, p)
			}
		}
		sort.Strings(paths)
		for _, p := range paths {
			b := x.files[p]
			g.add(p, b.mode, b.sha)
			if b.read {
				g.files[p].data, g.files[p].read = b.data, true
			}
		}
		return g
	case *overSource:
		o := &overSource{base: narrowed(x.base, keep), put: map[string][]byte{}, gone: x.gone, onDisk: x.onDisk}
		for p, b := range x.put {
			if keep[p] {
				o.put[p] = b
			}
		}
		return o
	}
	return nil
}

// named gives the files that hold the given ids, or a task's number given
// in place of its id.
func (sd *scopeSide) named(ids []string) []string {
	var out []string
	f := serialField(sd.s)
	for _, id := range ids {
		out = append(out, sd.v.values(ixKey("i", id))...)
		if f != nil {
			out = append(out, sd.v.values(ixKey("n", f.Name, id))...)
		}
	}
	return out
}

// scopeCore is what a store read over some files is exact for: those files.
type scopeCore struct {
	side *scopeSide
	core map[string]bool
}

// store reads the store over the given files and those their problems depend
// on: their problems, and what the lookups answer of them, are the whole
// store's.
func (sd *scopeSide) store(core []string) *Store {
	core = append([]string(nil), core...)
	sort.Strings(core)
	key := strings.Join(core, "\x00")
	if sto := sd.read[key]; sto != nil {
		return sto
	}
	n := narrowed(sd.from, sd.closure(core))
	sto := readStore(n)
	if sto.Cat != nil {
		sc := &scopeCore{side: sd, core: map[string]bool{}}
		for _, p := range core {
			sc.core[p] = true
		}
		sto.Cat.scope = sc
	}
	sd.read[key] = sto
	return sto
}

// catalogFor gives a catalog whose reading is exact for the given files: the
// one given when they are among the files it was read for, else one read for
// them.
func (sc *scopeCore) catalogFor(c *Catalog, paths []string) *Catalog {
	for _, p := range paths {
		if !sc.core[p] {
			if sto := sc.side.store(paths); sto.Cat != nil {
				return sto.Cat
			}
			return c
		}
	}
	return c
}

// affected gives the files whose problems a change from one side to the
// other can change, the changed files given.
func affected(b, a *scopeSide, changed []string) ([]string, bool) {
	set := map[string]bool{}
	sides := []*scopeSide{b, a}
	add := func(key string) []string {
		var got []string
		for _, sd := range sides {
			for _, h := range valuePaths(sd.v.values(key)) {
				set[h] = true
				got = append(got, h)
			}
		}
		return got
	}
	// The changed files, and every file that holds an id one of them holds:
	// which of them keeps it can change.
	moved := map[string]bool{}
	for _, p := range changed {
		set[p], moved[p] = true, true
	}
	for _, p := range changed {
		for _, sd := range sides {
			for _, e := range sd.v.factsAt(p).entryList() {
				if strings.HasPrefix(e[0], "i\x1f") {
					for _, h := range add(e[0]) {
						moved[h] = true
					}
				}
			}
		}
	}
	tree := false
	for p := range moved {
		for _, sd := range sides {
			f := sd.v.factsAt(p)
			if f == nil {
				continue
			}
			if f.part == "record" && f.kind == "topic" {
				tree = true
			}
			for _, e := range f.entries {
				letter, rest, _ := strings.Cut(e[0], "\x1f")
				switch letter {
				case "i":
					add(e[0])
					add(ixKey("r", rest))
				case "n":
					add(e[0])
				case "r":
					add(ixKey("i", rest))
				}
			}
		}
	}
	if tree && !treeMoved(b, a, set, add) {
		return nil, false
	}
	return refiled(b, a, set, add), true
}

// treeMoved adds what a change of the topic tree concerns: every topic record,
// and the files that write a name whose place in the tree changes. false
// when a side has no list file of the tree: no name is kept by its file.
func treeMoved(b, a *scopeSide, set map[string]bool, add func(string) []string) bool {
	if b.ls == nil || b.ls.Tree == nil || a.ls == nil || a.ls.Tree == nil {
		return false
	}
	for _, sd := range []*scopeSide{b, a} {
		for _, p := range valuePaths(sd.v.values(ixKey("d", "topic"))) {
			set[p] = true
		}
	}
	tb, ta := b.v.fold(b.s, b.ls), a.v.fold(a.s, a.ls)
	names := map[string]bool{}
	for _, t := range []*topicTree{tb, ta} {
		for n := range t.nodes {
			names[n] = true
		}
		for n := range t.alias {
			names[n] = true
		}
	}
	for n := range names {
		if nodeSign(tb.resolve(n)) != nodeSign(ta.resolve(n)) {
			add(ixKey("u", b.ls.Tree.Path, n))
			if a.ls.Tree.Path != b.ls.Tree.Path {
				add(ixKey("u", a.ls.Tree.Path, n))
			}
		}
	}
	return true
}

// refiled adds to a set the files that the records among it name: a refile
// that now applies, or no longer does, changes what its target's problems
// are. It gives the set, sorted.
func refiled(b, a *scopeSide, set map[string]bool, add func(string) []string) []string {
	var recs []string
	for p := range set {
		recs = append(recs, p)
	}
	for _, p := range recs {
		for _, sd := range []*scopeSide{b, a} {
			if f := sd.v.factsAt(p); f != nil && f.part == "record" {
				for _, e := range f.entries {
					if rest, ok := strings.CutPrefix(e[0], "r\x1f"); ok {
						add(ixKey("i", rest))
					}
				}
			}
		}
	}
	out := make([]string, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// nodeSign writes what a name's problems depend on of the node it finds: the
// node and every node above it, each with its level, closed or open, and
// retired or not.
func nodeSign(n *TreeNode) string {
	var b strings.Builder
	for i := 0; n != nil && i < 1000; i++ {
		n = canon(n)
		b.WriteString(n.Name + "\x1f" + strconv.Itoa(n.Depth) + strconv.FormatBool(n.Closed) + strconv.FormatBool(n.Retired) + "\x1e")
		n = n.Parent
	}
	return b.String()
}

// scopedProblems keeps the problems of the given files.
func scopedProblems(ps []Problem, paths []string) []Problem {
	in := map[string]bool{}
	for _, p := range paths {
		in[p] = true
	}
	var out []Problem
	for _, p := range ps {
		if in[p.Path] {
			out = append(out, p)
		}
	}
	return out
}

// scopedIntroduced gives the problems a change from one tree to another brings
// that the first did not hold, reading the files the change concerns. ok is
// false when the scoped check cannot be made: a side has no index, or the
// change reaches topictree.yaml or a list file, which the whole store's
// comparison checks.
func scopedIntroduced(b, a *scopeSide, changed []string) (bad []Problem, ok bool) {
	before, after, ok := scopedChangeProblems(b, a, changed)
	return introduced(before, after), ok
}

func scopedChangeProblems(b, a *scopeSide, changed []string) (before, after []Problem, ok bool) {
	if b == nil || a == nil || settingsChange(changed, b.s, a.s) {
		return nil, nil, false
	}
	set, ok := affected(b, a, changed)
	if !ok {
		return nil, nil, false
	}
	return scopedProblems(b.store(set).Problems, set), scopedProblems(a.store(set).Problems, set), true
}

// leftInChanged says which problems a write reports in the files it changes
// even when they were there before: a disallowed topic link on every write;
// a value an inline comment cuts short on a check-in of a hand edit alone,
// since any other write refuses only what its own change brings in.
func leftInChanged(code string, handEdit bool) bool {
	return code == pageTopicDisallowed || (handEdit && (code == valueCut || code == valueCommented))
}

// writeProblems gives the problems a write brings, and those leftInChanged
// names that are left in the changed files.
func writeProblems(before, after []Problem, changed []string, handEdit bool) []Problem {
	var previous []Problem
	for _, p := range before {
		if !leftInChanged(p.Code, handEdit) || !contains(changed, p.Path) {
			previous = append(previous, p)
		}
	}
	return introduced(previous, after)
}

func refuseWriteProblem(sto *Store, p Problem, handEdit bool) {
	line := p.plain()
	if p.Code == "rec-node" && p.Path != "" && sto != nil && sto.Cat != nil {
		// the topic the store has under a nearly equal name, before the advice
		if s := likelyName(sto.Cat.indexed().topicTree().nameIndex(), quoted(p.Msg), sto.Cat.takes(p.Key, p.rec != nil && p.rec.Kind == "topic")); s != "" {
			line = fmt.Sprintf("%s:%d: %s %s Otherwise: %s", p.Path, p.Line, p.Msg, s, storeCmds(p.Fix))
		}
	}
	if leftInChanged(p.Code, handEdit) {
		die("the change would leave a problem: %s Nothing written.", line)
	}
	die("the change would bring a problem: %s Nothing written.", line)
}

// changedBetween lists the files that differ between two of git's trees (a
// commit's, git's index); ok is false for other sources.
func changedBetween(before, after source) ([]string, bool) {
	b, okb := before.(*gitSource)
	a, oka := after.(*gitSource)
	if !okb || !oka {
		return nil, false
	}
	var out []string
	for p, x := range a.files {
		if y := b.files[p]; y == nil || y.sha != x.sha || y.mode != x.mode {
			out = append(out, p)
		}
	}
	for p := range b.files {
		if a.files[p] == nil {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out, true
}

// listsStore reads a store over topictree.yaml and the list files alone.
func listsStore(from source) *Store {
	keep := map[string]bool{settingsFile: true}
	for _, p := range filesUnder(from, settingsAt(from).Lists) {
		keep[p] = true
	}
	if n := narrowed(from, keep); n != nil {
		return readStore(n)
	}
	return loadStore(from)
}

// listAddIntroduced gives the problems a value added to the list file of a
// field or of the owners brings: those of the list file itself, which depend
// on that file and the settings alone. A value added leaves no value of
// another file unlisted, and the list file of a field gives no name of the
// tree.
func listAddIntroduced(before, after source, list string) []Problem {
	b, a := listsStore(before), listsStore(after)
	return introduced(scopedProblems(b.Problems, []string{list}), scopedProblems(a.Problems, []string{list}))
}

// citedFiles gives the files what some texts cite depends on: the holders of
// each id a line cites, and, through each record among them, the holders of
// the ids it names, followed on. A store read over these files (closure adds
// the records that name each) holds the replacements and amendments a
// citation's warnings follow, as the whole store does.
func (sd *scopeSide) citedFiles(texts []string) []string {
	seen := map[string]bool{}
	var out []string
	var walk func(id string)
	walk = func(id string) {
		if seen["\x00"+id] {
			return
		}
		seen["\x00"+id] = true
		for _, h := range sd.v.values(ixKey("i", id)) {
			if seen[h] {
				continue
			}
			seen[h] = true
			out = append(out, h)
			if f := sd.v.factsAt(h); f != nil && f.part == "record" {
				for _, e := range f.entries {
					if rest, ok := strings.CutPrefix(e[0], "r\x1f"); ok {
						walk(rest)
					}
				}
			}
		}
	}
	for _, t := range texts {
		for _, l := range strings.Split(t, "\n") {
			for _, id := range citedIDs(l) {
				walk(id)
			}
		}
	}
	sort.Strings(out)
	return out
}

// laid lists the files a source lays over its base: put or gone.
func laid(o *overSource) []string {
	var out []string
	for p := range o.put {
		out = append(out, p)
	}
	for p := range o.gone {
		if _, put := o.put[p]; !put {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// scopedAfter reads the store as a write leaves it, the write's files laid
// over the tree the side stands for: exact for those files, the given ones
// and what the texts cite. nil when the scoped check cannot be made on it.
func scopedAfter(over *overSource, more []string, texts []string) (*scopeSide, *Store) {
	a := sideAt(over)
	if a == nil {
		return nil, nil
	}
	core := append(laid(over), more...)
	return a, a.store(append(core, a.citedFiles(texts)...))
}

// treeAddIntroduced gives the problems a closed value added to the tree's
// list file brings, reading the files it concerns: topictree.yaml and the
// list files, every topic record, the files that write a name whose place in
// the tree changes (the new value's, and an open topic's under it), and the
// targets of the records among them. Nothing else of a file depends on the
// tree's list file: the index's facts hold the names a file writes as
// written, so the index stands for both sides. ok is false when it cannot be
// made: the tree's list file is also the list of a field or of the owners,
// whose values a file's facts hold as that list reads them.
func treeAddIntroduced(b *scopeSide, over source, list string) (bad []Problem, ok bool) {
	if b == nil || b.ls == nil || b.ls.Tree == nil || b.ls.Tree.Path != list || (b.ls.Owner != nil && b.ls.Owner.Path == list) {
		return nil, false
	}
	for _, lf := range b.ls.Fields {
		if lf != nil && lf.Path == list {
			return nil, false
		}
	}
	var s *Settings
	var ls *Lists
	keep := unnormal
	unnormal = map[string][]string{}
	withSource(over, func() {
		s = loadSettings()
		if indexSettings(s) {
			ls, _ = loadLists(s)
		}
	})
	unnormal = keep
	if !indexSettings(s) || ls == nil || ls.Tree == nil || ls.Tree.Path != list {
		return nil, false
	}
	v := viewOf(b.from, b.s, b.ls)
	if v == nil {
		return nil, false
	}
	a := &scopeSide{from: over, s: s, ls: ls, v: v, read: map[string]*Store{}}
	set := map[string]bool{settingsFile: true}
	for _, sd := range []*scopeSide{b, a} {
		for _, p := range filesUnder(sd.from, sd.s.Lists) {
			set[p] = true
		}
	}
	add := func(key string) []string {
		var got []string
		for _, sd := range []*scopeSide{b, a} {
			for _, h := range valuePaths(sd.v.values(key)) {
				set[h] = true
				got = append(got, h)
			}
		}
		return got
	}
	if !treeMoved(b, a, set, add) {
		return nil, false
	}
	paths := refiled(b, a, set, add)
	before := scopedProblems(b.store(paths).Problems, paths)
	after := scopedProblems(a.store(paths).Problems, paths)
	return introduced(before, after), true
}

// exactFor gives a store whose problems of the given files are the whole
// store's: the one given, when it was read whole or over those files, else
// one read over them from the same tree.
func exactFor(sto *Store, paths ...string) *Store {
	if sto.Cat == nil || sto.Cat.scope == nil {
		return sto
	}
	sc := sto.Cat.scope
	for _, p := range paths {
		if !sc.core[p] {
			return sc.side.store(paths)
		}
	}
	return sto
}

// afterFor reads the store as a write leaves it, its files laid over a tree:
// over those files and what they concern where the kept index stands, else
// whole.
func afterFor(over *overSource) *Store {
	if _, a := scopedAfter(over, nil, nil); a != nil {
		return a
	}
	return loadStore(over)
}

// recordCore gives the files a record write asks the store of, beside what
// every store read over some files holds (the settings, the lists, the
// topic records): the records the new one names and, followed on, those
// their standing rests on (a decision's replacements and amendments); the
// records among which the store's latest is; and the recent records of the
// new one's kind, which a repeated write is told by.
func (sd *scopeSide) recordCore(d *draft) []string {
	ids := namedBy(d)
	out := append(sd.named(ids), sd.citedFiles(ids)...)
	out = append(out, sd.latestFiles()...)
	now, _ := clock()
	loc := sd.s.Loc
	if loc == nil {
		loc = time.UTC
	}
	since := now.In(loc).Add(-25 * time.Hour).Format("2006-01-02T15:04:05")
	sd.v.piecewise(ixKey("d", d.Kind), false, since[:7], func(vals []string) bool {
		for _, v := range vals {
			if t, p, _ := strings.Cut(v, "\x1f"); t >= since {
				out = append(out, p)
			}
		}
		return true
	})
	return out
}

// namedBy gives the ids a new record names: the record it corrects, refiles,
// replaces or amends.
func namedBy(d *draft) []string {
	var ids []string
	for _, k := range []string{"ref", "replaces", "amends"} {
		if v := d.one[k]; v != "" {
			ids = append(ids, v)
		}
	}
	return ids
}

// latestFiles gives the record files among which the store's latest record
// is: of each kind, those of the latest time down to the first that keeps
// its id, and every record whose time is no local time, which is ordered by
// its id.
func (sd *scopeSide) latestFiles() []string {
	var out []string
	for _, k := range recordKinds3 {
		key := ixKey("d", k)
		best, found := "", false
		sd.v.piecewise(key, true, "", func(vals []string) bool {
			for i := len(vals) - 1; i >= 0; i-- {
				t, p, _ := strings.Cut(vals[i], "\x1f")
				if t == "" || (found && t != best) {
					return false
				}
				out = append(out, p)
				if f := sd.v.factsAt(p); f != nil && sd.v.keeper(f.id) == p {
					best, found = t, true
				}
			}
			return true
		})
		sd.v.piecewise(key, false, "", func(vals []string) bool {
			for _, v := range vals {
				t, p, _ := strings.Cut(v, "\x1f")
				if t != "" {
					return false
				}
				out = append(out, p)
			}
			return true
		})
	}
	return out
}

// indexStands says whether the kept index stands for a tree without being
// built again from every file: this process holds it at the tree's commit,
// or the kept one moves there without a change of topictree.yaml or a list
// file. Where it would be built again, a write that asks the store of
// nothing else reads it whole, as it did before it read some files only:
// what it then prints is what it printed (no line saying the index was
// built, unless a lookup asks for it).
func indexStands(from source) bool {
	if noIndex() {
		return false
	}
	for {
		o, ok := from.(*overSource)
		if !ok {
			break
		}
		from = o.base
	}
	g, ok := from.(*gitSource)
	if !ok {
		return false
	}
	rev := g.rev
	if g.staged {
		rev = "HEAD"
	}
	if rev == "" {
		return false
	}
	c := g.commit
	if c == "" || g.staged {
		var err error
		if c, err = git("rev-parse", "-q", "--verify", rev+"^{commit}"); err != nil || c == "" {
			return false
		}
	}
	if ixAt[c] != nil {
		return true
	}
	gd := commonGitDir()
	if gd == "" {
		return false
	}
	x, _ := openIxStore(filepath.Join(gd, "topictree", "index"))
	if x == nil {
		return false
	}
	if x.commit == c {
		return true
	}
	out, err := git("diff-tree", "-r", "-z", "--no-renames", x.commit, c)
	return err == nil && !touchesSettings(rawDiff(out), settingsAt(g))
}
