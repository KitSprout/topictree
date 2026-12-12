package main

import (
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The scoped check gives the problems that comparing the whole store before
// and after a change gives: on every example store, for changes of its pages
// and records, and through random changes of a larger store commit by commit.

// problemLinesOf writes problems one line each, sorted.
func problemLinesOf(ps []Problem) []string {
	var out []string
	for _, p := range ps {
		out = append(out, fmt.Sprintf("%s:%d %s | %s", p.Path, p.Line, p.Msg, p.Fix))
	}
	sort.Strings(out)
	return out
}

// scopedAgainstWhole holds the scoped check of a change to the comparison of
// the whole store before and after it. It says whether the scoped check could
// be made.
func scopedAgainstWhole(t *testing.T, label string, before, after source, changed []string) bool {
	t.Helper()
	b, a := sideAt(before), sideAt(after)
	got, ok := scopedIntroduced(b, a, changed)
	if !ok {
		return false
	}
	want := introduced(loadStore(before).Problems, loadStore(after).Problems)
	g, w := problemLinesOf(got), problemLinesOf(want)
	if strings.Join(g, "\n") != strings.Join(w, "\n") {
		set, _ := affected(b, a, changed)
		t.Errorf("%s: changed %v\nscoped:\n  %s\nwhole store:\n  %s\naffected: %v", label, changed, strings.Join(g, "\n  "), strings.Join(w, "\n  "), first12(set))
	}
	return true
}

func first12(xs []string) []string {
	if len(xs) > 12 {
		return append(xs[:12:12], fmt.Sprintf("… %d more", len(xs)-12))
	}
	return xs
}

// scopeChange is one change laid over a tree.
type scopeChange struct {
	name string
	put  map[string]string
	gone []string
	pre  map[string]string // files a commit holds before the change, where a test commits them
}

func (ch scopeChange) over(base source) (*overSource, []string) {
	o := &overSource{base: base, put: map[string][]byte{}, gone: map[string]bool{}}
	var changed []string
	for p, text := range ch.put {
		o.put[p] = []byte(text)
		changed = append(changed, p)
	}
	for _, p := range ch.gone {
		o.gone[p] = true
		changed = append(changed, p)
	}
	sort.Strings(changed)
	return o, changed
}

var reAnchorEnd = regexp.MustCompile(` \^[A-Za-z0-9-]+$`)

// withoutAnchors drops the anchors a page's lines end in: its items' ids go.
func withoutAnchors(text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		lines[i] = reAnchorEnd.ReplaceAllString(l, "")
	}
	return strings.Join(lines, "\n")
}

// withFrontValue sets a frontmatter key, in place of the line it has.
func withFrontValue(text, key, value string) string {
	return withKey(withoutKey(text, key), key+": "+value)
}

// spread picks at most n of a list, from its start and its end.
func spread[T any](xs []T, n int) []T {
	if len(xs) <= n {
		return xs
	}
	return append(append([]T{}, xs[:n/2]...), xs[len(xs)-(n-n/2):]...)
}

// fixtureChanges makes the changes tried on an example store.
func fixtureChanges(sto *Store, base source) []scopeChange {
	c := sto.Cat
	s := sto.Settings
	var out []scopeChange
	text := func(p string) string {
		b, _ := base.bytes(p)
		return string(b)
	}
	var ids, items, serials []string
	for _, r := range c.Records {
		ids = append(ids, r.ID)
	}
	for _, pg := range c.Pages {
		if pg.held != "" {
			ids = append(ids, pg.held)
		}
		for _, it := range pg.items {
			if it.IDStable && it.Part != "page" {
				items = append(items, it.ID)
			}
		}
		if f := serialField(s); f != nil {
			if fv := pg.FM.fields[f.Name]; fv != nil && fv.One != "" {
				serials = append(serials, f.Name+": "+fv.One)
			}
		}
	}
	ids, items, serials = spread(ids, 6), spread(items, 4), spread(serials, 3)
	for _, pg := range spread(c.Pages, 6) {
		p, t := pg.Path, text(pg.Path)
		dir := path.Dir(p)
		out = append(out,
			scopeChange{name: "page copied before", put: map[string]string{dir + "/0000 copy.md": t}},
			scopeChange{name: "page copied after", put: map[string]string{dir + "/zzzz copy.md": t}},
			scopeChange{name: "page removed", gone: []string{p}},
			scopeChange{name: "page moved", put: map[string]string{dir + "/zzzz moved.md": t}, gone: []string{p}},
			scopeChange{name: "page moved first", put: map[string]string{dir + "/0000 moved.md": t}, gone: []string{p}},
			scopeChange{name: "page without id", put: map[string]string{p: withoutKey(t, "id")}},
			scopeChange{name: "page without anchors", put: map[string]string{p: withoutAnchors(t)}},
			scopeChange{name: "page with a line", put: map[string]string{p: strings.TrimRight(t, "\n") + "\n\nOne more line.\n"}},
			scopeChange{name: "page closed", put: map[string]string{p: withFrontValue(t, "state", "done")}},
			scopeChange{name: "page without parent", put: map[string]string{p: withoutKey(t, "parent")}},
			scopeChange{name: "page without blocked_by", put: map[string]string{p: withoutKey(t, "blocked_by")}},
		)
		for _, it := range spread(pg.items, 2) {
			if it.Part != "page" && it.Pos >= 1 && it.Pos <= len(pg.Lines) && !strings.Contains(it.ID, "#^") {
				lines := append([]string{}, pg.Lines...)
				lines[it.Pos-1] = strings.TrimRight(lines[it.Pos-1], " \t") + " ^zz9" + strconv.Itoa(it.Pos)
				out = append(out, scopeChange{name: "item anchored", put: map[string]string{p: strings.Join(lines, "\n")}})
			}
		}
		for i, id := range ids {
			out = append(out,
				scopeChange{name: fmt.Sprintf("page given id %d", i), put: map[string]string{p: withFrontValue(t, "id", id)}},
				scopeChange{name: fmt.Sprintf("page reparented %d", i), put: map[string]string{p: withFrontValue(t, "parent", id)}},
				scopeChange{name: fmt.Sprintf("page blocked %d", i), put: map[string]string{p: withFrontValue(t, "blocked_by", id)}},
			)
		}
		for i, id := range items {
			out = append(out, scopeChange{name: fmt.Sprintf("page blocked by item %d", i), put: map[string]string{p: withFrontValue(t, "blocked_by", id)}})
		}
		for i, sv := range serials {
			name, v, _ := strings.Cut(sv, ": ")
			out = append(out, scopeChange{name: fmt.Sprintf("page serial %d", i), put: map[string]string{p: withFrontValue(t, name, v)}})
		}
	}
	if s.Records == "" {
		return out
	}
	n := 0
	newRecord := func(kind, extra, body string) (string, string) {
		n++
		id := fmt.Sprintf("20261203-1%05d-tst-%04x", n, n)
		rel := s.Records + "2026-12/03/" + id + ".md"
		return rel, fmt.Sprintf("---\nid: %s\ntime: 2026-12-03T1%01d:%02d:%02d\nkind: %s\nhost: tst\n%s---\n%s\n", id, n/3600%10, n/60%60, n%60, kind, extra, body)
	}
	var topics []string
	for _, t := range c.topics {
		if !t.merged {
			topics = append(topics, t.Node.Name)
		}
	}
	for _, r := range spread(c.All, 8) {
		p, t := r.Path, text(r.Path)
		first := s.Records + "0000-00/00/" + path.Base(p)
		last := s.Records + "9999-12/31/" + path.Base(p)
		out = append(out,
			scopeChange{name: "record copied before", put: map[string]string{first: t}},
			scopeChange{name: "record copied after", put: map[string]string{last: t}},
			scopeChange{name: "record removed", gone: []string{p}},
			scopeChange{name: "record moved", put: map[string]string{last: t}, gone: []string{p}},
			scopeChange{name: "record marked test", put: map[string]string{p: strings.Replace(t, "\nkind:", "\ntest: yes\nkind:", 1)}},
			scopeChange{name: "record without topic", put: map[string]string{p: withoutKey(t, "topic")}},
		)
		if r.ID == "" {
			continue
		}
		topic := "nowhere"
		if len(topics) > 0 {
			topic = topics[0]
		}
		for _, k := range []struct{ name, kind, extra, body string }{
			{"replaced", "decision", "topic: " + topic + "\nreplaces: " + r.ID + "\n", "Decide again.\n\n## Words\n\"again\"\n\n## Premises\nNone.\n\n## Overrides\nNothing."},
			{"amended", "decision", "topic: " + topic + "\namends: " + r.ID + "\n", "Decide more.\n\n## Words\n\"more\"\n\n## Premises\nNone.\n\n## Overrides\nNothing."},
			{"replaced by a test", "decision", "test: yes\ntopic: " + topic + "\nreplaces: " + r.ID + "\n", "Try.\n\n## Words\n\"try\"\n\n## Premises\nNone.\n\n## Overrides\nNothing."},
			{"refiled", "refile", "ref: " + r.ID + "\ntopic: " + topic + "\n", "Refiled."},
			{"refiled nowhere", "refile", "ref: " + r.ID + "\ntopic: no-such-topic\n", "Refiled."},
			{"fixed", "fix", "ref: " + r.ID + "\n", "Fixed."},
		} {
			rel, body := newRecord(k.kind, k.extra, k.body)
			out = append(out, scopeChange{name: "record " + k.name, put: map[string]string{rel: body}})
		}
	}
	for i, tp := range spread(topics, 3) {
		to := "renamed-" + tp
		rel, body := newRecord("topic", "slug: "+to+"\nfrom:\n  - "+tp+"\nop: rename\n", "Renamed.")
		out = append(out, scopeChange{name: fmt.Sprintf("topic renamed %d", i), put: map[string]string{rel: body}})
		if len(topics) > 1 {
			into := topics[(i+1)%len(topics)]
			rel, body := newRecord("topic", "slug: "+into+"\nfrom:\n  - "+tp+"\nop: merge\n", "Merged.")
			out = append(out, scopeChange{name: fmt.Sprintf("topic merged %d", i), put: map[string]string{rel: body}})
			rel, body = newRecord("topic", "slug: "+tp+"\nunder: "+into+"\n", "Moved.")
			out = append(out, scopeChange{name: fmt.Sprintf("topic moved %d", i), put: map[string]string{rel: body}})
		}
	}
	if s.Lists != "" {
		rel, body := newRecord("topic", "slug: brand-new\nunder: "+strings.Join(append(topics, "house")[:1], "")+"\n", "New.")
		out = append(out, scopeChange{name: "topic added", put: map[string]string{rel: body}})
	}
	return out
}

// The scoped check on every example store, for changes of its pages and
// records: copies, removals and moves, ids and anchors dropped, a close, a
// parent, a blocked_by and a serial value changed, decisions replaced and
// amended, refiles and fixes, topics renamed, merged, moved and added.
func TestScopedIsTheWholeComparison(t *testing.T) {
	stores := sampledStores(t)
	if len(stores) < 10 {
		t.Fatalf("only %d example stores found", len(stores))
	}
	checked, skipped, found := 0, 0, 0
	vs := newVariants(1, 1, 4)
	for _, d := range stores {
		vs.store()
		_, base := copyAt(t, d)
		sto := loadStore(base)
		if sto.Cat == nil || sideAt(base) == nil {
			skipped++
			continue
		}
		// A sample of the changes on each store; over the stores every kind
		// of change is tried many times. The default sample tries each kind
		// on the first store that offers it and on every fourth after.
		chs := fixtureChanges(sto, base)
		rnd := rand.New(rand.NewSource(storeSeed(d)))
		rnd.Shuffle(len(chs), func(i, j int) { chs[i], chs[j] = chs[j], chs[i] })
		if fullTests {
			chs = chs[:min(len(chs), 30)]
		}
		for _, ch := range chs {
			if !vs.take(ch.name) {
				continue
			}
			over, changed := ch.over(base)
			if scopedAgainstWhole(t, d+", "+ch.name, base, over, changed) {
				checked++
				if len(introduced(sto.Problems, loadStore(over).Problems)) > 0 {
					found++
				}
			}
		}
	}
	if checked < sampled(1500, 80) || found < sampled(400, 40) {
		t.Errorf("only %d changes checked, %d bringing a problem", checked, found)
	}
	t.Logf("%d stores (%d without an index); %d changes checked, %d bringing a problem; kinds %v", len(stores), skipped, checked, found, vs.tried)
}

// scopedChange makes one random change, the bench store's or one of these:
// a task closed or reparented, a serial value taken from another task, a
// task's anchors dropped, a decision amended.
func (b *benchStore) scopedChange() {
	r := b.rnd
	if len(b.tasks) < 5 || r.Intn(3) > 0 {
		b.change()
		return
	}
	i := r.Intn(len(b.tasks))
	data, err := os.ReadFile(filepath.Join(b.dir, b.tasks[i]))
	if err != nil {
		return
	}
	t := string(data)
	switch r.Intn(5) {
	case 0:
		t = withFrontValue(t, "state", "done")
	case 1:
		t = withFrontValue(t, "parent", b.pick(b.ids))
	case 2:
		other, _ := os.ReadFile(filepath.Join(b.dir, b.pick(b.tasks)))
		for _, l := range strings.Split(string(other), "\n") {
			if strings.HasPrefix(l, "q: ") {
				t = withFrontValue(t, "q", strings.TrimPrefix(l, "q: "))
			}
		}
	case 3:
		t = withoutAnchors(t)
	default:
		if len(b.recIDs) > 0 {
			b.next++
			id := fmt.Sprintf("20261129-120000-mac-%04x", b.next)
			b.write("records/2026-11/29/"+id+".md", fmt.Sprintf("---\nid: %s\ntime: 2026-11-29T12:00:00\nkind: decision\nhost: mac\ntopic: topic-a\namends: %s\n---\nMore.\n\n## Words\n\"more\"\n\n## Premises\nNone.\n\n## Overrides\nNothing.\n", id, b.pick(b.recIDs)))
			b.records, b.recIDs = append(b.records, "records/2026-11/29/"+id+".md"), append(b.recIDs, id)
		}
		return
	}
	b.write(b.tasks[i], t)
}

// changeAgainstWhole holds the problems a hook's or a push's check finds in
// a change, read scoped, to those it finds reading the whole store.
func changeAgainstWhole(t *testing.T, label string, before, after source) {
	t.Helper()
	scoped := &change{before: before, after: after}
	whole := &change{before: before, after: after, whole: true}
	g, w := problemLinesOf(scoped.formatBreakProblems(nil)), problemLinesOf(whole.formatBreakProblems(nil))
	if scoped.scope() == nil {
		t.Errorf("%s: the check was not scoped", label)
	}
	if strings.Join(g, "\n") != strings.Join(w, "\n") {
		t.Errorf("%s:\nscoped:\n  %s\nwhole store:\n  %s", label, strings.Join(g, "\n  "), strings.Join(w, "\n  "))
	}
}

// judgedAgainstWhole holds what a commit's check finds of each changed file
// (a task closed without an entry among it), read scoped, to what it finds
// reading the whole store: for an agent's commit and for the user's.
func judgedAgainstWhole(t *testing.T, label string, before, after source, changes []nameStatus, holds ...hold) (found string) {
	t.Helper()
	if len(holds) == 0 {
		holds = []hold{{branch: "dev"}, {branch: "dev", user: true}}
	}
	for _, hd := range holds {
		scoped := &change{before: before, after: after}
		whole := &change{before: before, after: after, whole: true}
		g, w := scoped.judge(changes, hd), whole.judge(changes, hd)
		if scoped.scope() == nil {
			t.Errorf("%s: the check was not scoped", label)
		}
		lines := func(j *judged) string {
			return strings.Join(j.problems, "\n") + "\n--\n" + strings.Join(j.warnings, "\n") + "\n--\n" + strings.Join(j.named, "\n")
		}
		if lines(g) != lines(w) {
			t.Errorf("%s (the user's: %v):\nscoped:\n%s\nwhole store:\n%s", label, hd.user, lines(g), lines(w))
		}
		found += lines(w)
	}
	return found
}

// rawChanges lists what git says differs, as a commit's check reads it: of
// what is staged against HEAD for "", else of the second commit against the
// first.
func rawChanges(t *testing.T, dir, from, to string) []nameStatus {
	t.Helper()
	args := []string{"diff", "--cached", "--raw", "--no-abbrev", "--no-renames", "-z"}
	if to != "" {
		args = []string{"diff-tree", "-r", "--raw", "--no-abbrev", "--no-renames", "-z", from, to}
	}
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return parseRawZ(string(out))
}

// resync takes the bench store's lists of files from its folder again, after
// a change was undone.
func (b *benchStore) resync() {
	var tasks, ids, records, recIDs []string
	for i, p := range b.tasks {
		if _, err := os.Stat(filepath.Join(b.dir, p)); err == nil {
			tasks, ids = append(tasks, p), append(ids, b.ids[i])
		}
	}
	for i, p := range b.records {
		if _, err := os.Stat(filepath.Join(b.dir, p)); err == nil {
			records, recIDs = append(records, p), append(recIDs, b.recIDs[i])
		}
	}
	b.tasks, b.ids, b.records, b.recIDs = tasks, ids, records, recIDs
}

// The scoped check through random changes of a store, commit by commit,
// each commit's tree against the one before.
func TestScopedThroughRandomChanges(t *testing.T) {
	dir := t.TempDir()
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		dir = r
	}
	b := &benchStore{dir: dir, rnd: rand.New(rand.NewSource(593))}
	b.write("topictree.yaml", benchSettings)
	b.write("lists/area.md", "# Area\n\n- house: the house\n- garden: the garden\n")
	b.write("lists/owner.md", "# Owner\n\n- ann: Ann\n- bob: Bob\n")
	b.write("lists/p3.md", "# P3\n\n- high: high\n- mid: mid\n- low: low\n")
	for i := 0; i < 30; i++ {
		b.addRecord(1 + i%20)
	}
	for i := 0; i < 80; i++ {
		b.addTask()
	}
	commit := func(msg string) string {
		gitIn(t, dir, "add", "-A")
		gitIn(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "gc.auto=0", "commit", "-q", "--no-verify", "--allow-empty", "-m", msg)
		return gitIn(t, dir, "rev-parse", "HEAD")
	}
	gitIn(t, dir, "init", "-q", "-b", "dev")
	prevC := commit("store")
	t.Chdir(dir)
	if err := os.MkdirAll(filepath.Join(dir, ".git", "topictree"), 0o755); err != nil {
		t.Fatal(err)
	}
	prev := st
	st = &State{copy: dir, gitDir: filepath.Join(dir, ".git")}
	defer func() { st = prev }()
	checked, found := 0, 0
	for i := 0; i < sampled(60, 6); i++ {
		for n := 1 + b.rnd.Intn(3); n > 0; n-- {
			b.scopedChange()
		}
		c := commit(fmt.Sprintf("change %d", i))
		before, err := treeSource(prevC)
		if err != nil {
			t.Fatal(err)
		}
		after, err := treeSource(c)
		if err != nil {
			t.Fatal(err)
		}
		changed, err := treeChanges(prevC, c)
		if err != nil {
			t.Fatal(err)
		}
		if !scopedAgainstWhole(t, fmt.Sprintf("commit %d", i), before, after, changed) {
			t.Fatalf("commit %d: the scoped check could not be made", i)
		}
		checked++
		if len(introduced(loadStore(before).Problems, loadStore(after).Problems)) > 0 {
			found++
		}
		changeAgainstWhole(t, fmt.Sprintf("commit %d, the push's check", i), before, after)
		judgedAgainstWhole(t, fmt.Sprintf("commit %d, judged", i), before, after, rawChanges(t, dir, prevC, c))
		// What a hand commit stages, as its hook reads it.
		if i%3 == 1 {
			b.scopedChange()
			gitIn(t, dir, "add", "-A")
			staged, err := indexSource()
			if err != nil {
				t.Fatal(err)
			}
			changed, _ := changedBetween(after, staged)
			if !scopedAgainstWhole(t, fmt.Sprintf("commit %d, staged", i), after, staged, changed) {
				t.Fatalf("commit %d: the scoped check could not be made on what is staged", i)
			}
			changeAgainstWhole(t, fmt.Sprintf("commit %d, the hook's check", i), after, staged)
			judgedAgainstWhole(t, fmt.Sprintf("commit %d, staged, judged", i), after, staged, rawChanges(t, dir, "", ""))
			gitIn(t, dir, "reset", "-q", "--hard")
			gitIn(t, dir, "clean", "-q", "-fd")
			b.resync()
		}
		prevC = c
	}
	if found < sampled(10, 3) {
		t.Errorf("only %d of %d commits bring a problem", found, checked)
	}
	if b.made["rename"] == 0 || b.made["merge"] == 0 || b.made["earlier"] == 0 {
		t.Errorf("the changes made no rename, merge or earlier topic record: %v", b.made)
	}
}

// A value added to the list file of a field or of the owners, on every
// example store: the list file's own problems are the only ones it brings.
func TestScopedListAddIsTheWholeComparison(t *testing.T) {
	checked := 0
	for _, d := range sampledStores(t) {
		_, base := copyAt(t, d)
		side := sideAt(base)
		if side == nil || side.ls == nil {
			continue
		}
		files := []*ListFile{side.ls.Owner}
		var names []string
		for n := range side.ls.Fields {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			files = append(files, side.ls.Fields[n])
		}
		for _, lf := range files {
			if lf == nil || lf.Missing || lf.NotRead != "" || (side.ls.Tree != nil && side.ls.Tree.Path == lf.Path) {
				continue
			}
			for _, name := range []string{"zz-new", "high", "a"} {
				if lf.Lookup(name) != nil {
					continue
				}
				op := withValue(lf, base, nil, name, "A value.")
				over := overlay(base, op.path, op.new)
				got := listAddIntroduced(base, over, lf.Path)
				want := introduced(loadStore(base).Problems, loadStore(over).Problems)
				if g, w := problemLinesOf(got), problemLinesOf(want); strings.Join(g, "\n") != strings.Join(w, "\n") {
					t.Errorf("%s, %s given %s:\nscoped:\n  %s\nwhole store:\n  %s", d, lf.Path, name, strings.Join(g, "\n  "), strings.Join(w, "\n  "))
				}
				checked++
			}
		}
	}
	if checked < sampled(50, 30) {
		t.Errorf("only %d values added", checked)
	}
	t.Logf("%d values added", checked)
}

// stageChange writes a change into a store folder and stages it.
func stageChange(t *testing.T, dir string, ch scopeChange) {
	t.Helper()
	for p, text := range ch.put {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, p), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range ch.gone {
		if err := os.Remove(filepath.Join(dir, p)); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, dir, "add", "-A")
}

// closeChanges makes the changes that close a task by hand: alone, with a
// copy before it by path that takes its id, after a page that holds its id
// already, and as a copy that loses its id to the task.
func closeChanges(sto *Store, base source, n int) []scopeChange {
	s := sto.Settings
	closed := stateNames(s, true)
	if s.Tasks == "" || s.TodoKind == "" || s.TodoState == "" || len(closed) == 0 {
		return nil
	}
	var out []scopeChange
	var tasks []*PageFile
	for _, pg := range sto.Cat.Pages {
		if pg.Kind.Name == s.TodoKind && pg.ID != "" && strings.HasPrefix(pg.Path, s.Tasks) && !isClosed(stateCategory(s, pg.stateOrFirst(s))) {
			tasks = append(tasks, pg)
		}
	}
	for i, pg := range spread(tasks, n) {
		b, _ := base.bytes(pg.Path)
		t := withFrontValue(string(b), s.TodoState, closed[0])
		dir := path.Dir(pg.Path)
		out = append(out,
			scopeChange{name: "task closed", put: map[string]string{pg.Path: t}},
			scopeChange{name: "task closed, a copy before it", put: map[string]string{pg.Path: t, dir + "/0000 copy.md": t}},
			scopeChange{name: "task closed, a copy after it", put: map[string]string{pg.Path: t, dir + "/zzzz copy.md": t}},
			scopeChange{name: "task closed and moved", put: map[string]string{dir + "/zzzz moved.md": t}, gone: []string{pg.Path}},
		)
		if other := tasks[(i+1)%len(tasks)]; other != pg {
			out = append(out, scopeChange{name: "task closed under another's id", put: map[string]string{pg.Path: withFrontValue(t, "id", other.ID)}})
		}
	}
	return out
}

// copyCloses makes the close of a task's copy that the store's last commit
// already holds: after the task by path, the copy loses the task's id to it,
// so closing it closes no task.
func copyCloses(sto *Store, base source) []scopeChange {
	for _, ch := range closeChanges(sto, base, 1) {
		if ch.name != "task closed" {
			continue
		}
		for p, t := range ch.put {
			b, _ := base.bytes(p)
			cp := path.Dir(p) + "/zzzz copy.md"
			return []scopeChange{{name: "a copy its task's id keeps closed", pre: map[string]string{cp: string(b)}, put: map[string]string{cp: t}}}
		}
	}
	return nil
}

// The checks of each changed file of a hand commit, a task closed without an
// entry among them, read scoped, are those read over the whole store: on every
// example store, for tasks closed by hand and for a sample of other changes.
func TestScopedJudgingIsTheWholeOne(t *testing.T) {
	checked, closes := 0, 0
	vs := newVariants(1, 1, 0)
	closeKinds := []string{"task closed", "task closed, a copy before it", "task closed, a copy after it", "task closed and moved", "task closed under another's id", "a copy its task's id keeps closed"}
	for k, d := range sampledStores(t) {
		vs.store()
		// A store none of whose changes is tried is not set up.
		if !vs.wants(closeKinds...) && k%sampled(4, 6) != 0 {
			continue
		}
		dir, base := copyAt(t, d)
		sto := loadStore(base)
		if sto.Cat == nil || sideAt(base) == nil {
			continue
		}
		chs := fixtureChanges(sto, base)
		rnd := rand.New(rand.NewSource(storeSeed(d)))
		rnd.Shuffle(len(chs), func(i, j int) { chs[i], chs[j] = chs[j], chs[i] })
		// Two of the ways to close a task by hand on each store, in turn,
		// and on every fourth store another change; a copy closed that its
		// task's id keeps on each store. The default sample tries each way
		// on the first store that offers it, and another change on every
		// sixth store.
		var picked []scopeChange
		cl := closeChanges(sto, base, 1)
		switch {
		case fullTests && len(cl) > 0:
			picked = append(picked, cl[k%len(cl)], cl[(k+2)%len(cl)])
		case !fullTests:
			for _, ch := range cl {
				if vs.take(ch.name) {
					picked = append(picked, ch)
				}
			}
		}
		for _, ch := range copyCloses(sto, base) {
			if vs.take(ch.name) {
				picked = append(picked, ch)
			}
		}
		if k%sampled(4, 6) == 0 {
			for _, ch := range chs {
				if vs.take(ch.name) {
					picked = append(picked, ch)
					break
				}
			}
		}
		chs = picked
		for i, ch := range chs {
			before := base
			if ch.pre != nil {
				stageChange(t, dir, scopeChange{put: ch.pre})
				gitIn(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--no-verify", "-m", "before")
				var err error
				if before, err = treeSource("HEAD"); err != nil {
					t.Fatal(err)
				}
			}
			stageChange(t, dir, ch)
			staged, err := indexSource()
			if err != nil {
				t.Fatal(err)
			}
			changes := rawChanges(t, dir, "", "")
			// The user's commit, every third change: what is refused and
			// what is warned of differ, the files read do not.
			holds := []hold{{branch: "dev"}}
			if i%3 == 0 {
				holds = append(holds, hold{branch: "dev", user: true})
			}
			if sideAt(staged) != nil {
				if strings.Contains(judgedAgainstWhole(t, d+", "+ch.name, before, staged, changes, holds...), "the task is closed") {
					closes++
				}
				checked++
			}
			gitIn(t, dir, "reset", "-q", "--hard", copiedHeads[d])
			gitIn(t, dir, "clean", "-q", "-fd")
		}
	}
	if checked < sampled(100, 6) || closes < sampled(20, 3) {
		t.Errorf("only %d changes judged, %d closing a task by hand", checked, closes)
	}
	t.Logf("%d changes judged, %d closing a task by hand; kinds %v", checked, closes, vs.tried)
}

// checkinAgainstWhole holds what a check-in reads of the store it leaves, read
// scoped, to what it reads of the whole store: the citations' warnings of
// each page it lays, the pages it lays that have no id, the tasks it closes
// without an entry, and the problems it brings.
func checkinAgainstWhole(t *testing.T, label string, base source, ch scopeChange) bool {
	t.Helper()
	side := sideAt(base)
	over, changed := ch.over(base)
	var texts []string
	for _, p := range changed {
		b, _ := base.bytes(p)
		texts = append(texts, ch.put[p], normalizeText(b))
	}
	a, got := scopedAfter(over, nil, texts)
	if side == nil || a == nil {
		return false
	}
	want := loadStore(over)
	read := func(sto *Store) string {
		var out []string
		for _, p := range changed {
			b, _ := base.bytes(p)
			if text, put := ch.put[p]; put {
				out = append(out, sto.Cat.pageWarnings(p, text, normalizeText(b))...)
				out = append(out, sto.Cat.replacedCitations(p, text)...)
			} else {
				out = append(out, sto.Cat.pageWarnings(p, "", normalizeText(b))...)
			}
		}
		for _, pg := range sto.Cat.Pages {
			if _, put := ch.put[pg.Path]; put {
				hv := pg.FM.Header["id"]
				out = append(out, fmt.Sprintf("page %s: kind %s, id given %v, broken %v", pg.Path, pg.Kind.ID, hv != nil && !hv.Empty, pg.broken))
			}
		}
		return strings.Join(out, "\n")
	}
	if g, w := read(got), read(want); g != w {
		t.Errorf("%s: what the check-in reads:\nscoped:\n%s\nwhole store:\n%s", label, g, w)
	}
	var ns []nameStatus
	for _, p := range changed {
		st := "M"
		if _, err := base.bytes(p); err != nil {
			st = "A"
		} else if _, put := ch.put[p]; !put {
			st = "D"
		}
		ns = append(ns, nameStatus{status: st, path: p})
	}
	set := settingsAt(base)
	g := bareClosesIn(set, base, over, ns, side.store(changed), a.store(changed))
	w := bareCloses(set, base, over, ns)
	if fmt.Sprint(g) != fmt.Sprint(w) {
		t.Errorf("%s: tasks closed without an entry:\nscoped: %v\nwhole store: %v", label, g, w)
	}
	gb, wb := problemLinesOf(checkinProblems(side, base, over)), problemLinesOf(writeProblems(loadStore(base).Problems, want.Problems, changed, true))
	if strings.Join(gb, "\n") != strings.Join(wb, "\n") {
		t.Errorf("%s: the problems it brings:\nscoped:\n  %s\nwhole store:\n  %s", label, strings.Join(gb, "\n  "), strings.Join(wb, "\n  "))
	}
	return true
}

// citeChanges makes changes of a page that cites records: decisions, a
// decision replaced, one that amends, an id no file holds; with a decision
// written in the same change that amends or replaces a cited one, and with
// the citations taken out again.
func citeChanges(sto *Store, base source, page, other string, cited, replaced []string) []scopeChange {
	s := sto.Settings
	b, _ := base.bytes(page)
	text := string(b)
	without := strings.Replace(text, "\nCited: "+strings.Join(cited, ", ")+"\n", "\n", 1)
	ob, _ := base.bytes(other)
	otherText := string(ob)
	out := []scopeChange{
		{name: "citations taken out", put: map[string]string{page: without}},
		{name: "a line added", put: map[string]string{page: text + "\nOne more line.\n"}},
		{name: "page removed", gone: []string{page}},
	}
	if s.Records == "" {
		return out
	}
	n := 0
	rec := func(kind, extra string) (string, string, string) {
		n++
		id := fmt.Sprintf("20261203-2%05d-tst-%04x", n, n)
		rel := s.Records + "2026-12/03/" + id + ".md"
		return id, rel, fmt.Sprintf("---\nid: %s\ntime: 2026-12-03T2%01d:%02d:%02d\nkind: %s\nhost: tst\n%s---\nAgain.\n\n## Words\n\"again\"\n\n## Premises\nNone.\n\n## Overrides\nNothing.\n", id, n/3600%4, n/60%60, n%60, kind, extra)
	}
	topic := ""
	for _, r := range sto.Cat.Records {
		if r.Kind == "decision" && r.one["topic"] != "" {
			topic = r.one["topic"]
			break
		}
	}
	// Each id cited: a decision that amends it cited too, and one that
	// replaces it; the decisions of a chain no page cites, every way.
	for i, id := range append(append([]string{}, cited...), replaced...) {
		if strings.HasPrefix(id, "20991231") {
			continue
		}
		aid, arel, abody := rec("decision", "topic: "+topic+"\namends: "+id+"\n")
		_, rrel, rbody := rec("decision", "topic: "+topic+"\nreplaces: "+id+"\n")
		out = append(out,
			scopeChange{name: fmt.Sprintf("cites one that amends %d", i), put: map[string]string{page: text + "\nAlso " + aid + ".\n", arel: abody}},
			scopeChange{name: fmt.Sprintf("a cited one replaced %d", i), put: map[string]string{page: text + "\nOne more line.\n", rrel: rbody}},
		)
		if i < len(cited) {
			continue
		}
		out = append(out,
			scopeChange{name: fmt.Sprintf("another page cites one that amends %d", i), put: map[string]string{other: otherText + "\nAlso " + aid + ".\n", arel: abody}},
			scopeChange{name: fmt.Sprintf("another page cites it alone %d", i), put: map[string]string{other: otherText + "\nAlso " + id + ".\n"}},
			scopeChange{name: fmt.Sprintf("a cited one replaced, citations out %d", i), put: map[string]string{page: without, rrel: rbody}},
		)
	}
	return out
}

// What a check-in reads of the store it leaves, read scoped, is what it reads
// of the whole store, on every example store: a page citing decisions in and
// out of force, through amendments and replacements already in the store or
// written in the same change, and the changes the scoped check is tried on.
func TestScopedCheckinIsTheWholeOne(t *testing.T) {
	checked, warned := 0, 0
	vs := newVariants(1, 1, 0)
	for _, d := range sampledStores(t) {
		vs.store()
		dir, base := copyAt(t, d)
		var err error
		sto := loadStore(base)
		if sto.Cat == nil || sideAt(base) == nil {
			continue
		}
		// The store is set up where a kind of change it offers is tried.
		kinds := []string{"citations taken out", "a line added", "page removed"}
		for _, ch := range closeChanges(sto, base, 1) {
			kinds = append(kinds, ch.name)
		}
		if !vs.wants(kinds...) {
			continue
		}
		c := sto.Cat
		// The ids a page cites: decisions replaced, amending, in force, a
		// record of another kind, and an id no file holds.
		var replaced, amending, plain, other []string
		for _, r := range c.Records {
			switch {
			case r.Kind != "decision":
				other = append(other, r.ID)
			case len(c.replacedBy[r.ID]) > 0:
				replaced = append(replaced, r.ID)
			case r.one["amends"] != "":
				amending = append(amending, r.ID)
			default:
				plain = append(plain, r.ID)
			}
		}
		cited := append(append(append(append(spread(replaced, 2), spread(amending, 2)...), spread(plain, 2)...), spread(other, 1)...), "20991231-000000-tst-0000")
		var pages []*PageFile
		for _, pg := range c.Pages {
			if !pg.broken {
				pages = append(pages, pg)
			}
		}
		if len(pages) == 0 {
			continue
		}
		// One page cites them in the store's last commit, where a decision
		// no page cites is replaced.
		page, second := pages[0].Path, pages[len(pages)-1].Path
		b, _ := base.bytes(page)
		put := map[string]string{}
		var uncited []string
		if rs := sto.Settings.Records; rs != "" {
			dec := chainDecisions(c, rs, put)
			cited = append(cited, dec["b"], dec["d"], dec["f"])
			uncited = []string{dec["a"], dec["c"], dec["e"], dec["f"]}
		}
		put[page] = strings.TrimRight(string(b), "\n") + "\n\nCited: " + strings.Join(cited, ", ") + "\n"
		stageChange(t, dir, scopeChange{put: put})
		gitIn(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--no-verify", "-m", "cites")
		base, err = treeSource("HEAD")
		if err != nil {
			t.Fatal(err)
		}
		sto = loadStore(base)
		chs := citeChanges(sto, base, page, second, cited, uncited)
		more := fixtureChanges(sto, base)
		rnd := rand.New(rand.NewSource(storeSeed(d)))
		rnd.Shuffle(len(more), func(i, j int) { more[i], more[j] = more[j], more[i] })
		chs = append(append(chs, closeChanges(sto, base, 1)...), more[:min(len(more), 3)]...)
		for _, ch := range chs {
			if !vs.take(ch.name) {
				continue
			}
			if checkinAgainstWhole(t, d+", "+ch.name, base, ch) {
				checked++
				over, _ := ch.over(base)
				if b, err := base.bytes(page); err == nil && len(loadStore(over).Cat.pageWarnings(page, ch.put[page], normalizeText(b))) > 0 {
					warned++
				}
			}
		}
	}
	if checked < sampled(300, 40) || warned < sampled(100, 30) {
		t.Errorf("only %d check-ins tried, %d warned of a citation", checked, warned)
	}
	t.Logf("%d check-ins tried, %d warned of a citation; kinds %v", checked, warned, vs.tried)
}

// A closed value added to the tree's list file, on every example store: at
// the top and under closed values, with a new name and with names files
// already write that the tree does not have.
func TestScopedTreeAddIsTheWholeComparison(t *testing.T) {
	checked, found, differs := 0, 0, 0
	vs := newVariants(2, 2, 0)
	for _, d := range sampledStores(t) {
		vs.store()
		dir, base := copyAt(t, d)
		var err error
		side := sideAt(base)
		if side == nil || side.ls == nil || side.ls.Tree == nil || side.ls.Tree.NotRead != "" {
			continue
		}
		// The kinds of value this store offers, before it is set up: names
		// its files write that the tree does not have are among them only
		// where it has such names.
		kinds := []string{"a new name at the top"}
		if len(side.s.Levels) >= 2 {
			kinds = append(kinds, "a new name under a value")
		}
		if len(unknownNames(side)) > 0 {
			kinds = append(kinds, "a name files write at the top")
			if len(side.s.Levels) >= 2 {
				kinds = append(kinds, "a name files write under a value")
			}
		}
		if !vs.wants(kinds...) {
			continue
		}
		// Records that write the new name, before it is in the tree: as a
		// topic, an also, a detail, an open topic's place, and a refile's.
		if rs := side.s.Records; rs != "" {
			target := ""
			for _, r := range loadStore(base).Cat.Records {
				if r.Kind == "decision" || r.Kind == "note" {
					target = r.ID
				}
			}
			put := map[string]string{}
			for i, extra := range []string{
				"kind: note\ntopic: zz-new\n",
				"kind: note\ntopic: zz-open\n",
				"kind: note\ntopic: zz-new\nalso:\n  - zz-new\n",
				"kind: note\ntopic: zz-new\ndetail:\n  - zz-new\n",
				"kind: topic\nslug: zz-open\nunder: zz-new\n",
				"kind: refile\nref: " + target + "\ntopic: zz-new\n",
			} {
				id := fmt.Sprintf("20261203-23%04d-tst-%04x", i, i)
				put[rs+"2026-12/03/"+id+".md"] = fmt.Sprintf("---\nid: %s\ntime: 2026-12-03T23:%02d:%02d\n%shost: tst\n---\nWritten.\n", id, i/60, i%60, extra)
			}
			stageChange(t, dir, scopeChange{put: put})
			gitIn(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--no-verify", "-m", "names")
			if base, err = treeSource("HEAD"); err != nil {
				t.Fatal(err)
			}
			if side = sideAt(base); side == nil {
				continue
			}
		}
		lf := side.ls.Tree
		// The names to add: a new one, and those files write that the tree
		// does not have.
		names := spread(append([]string{"zz-new"}, unknownNames(side)...), 5)
		parents := []*ListValue{nil}
		for _, v := range lf.Values {
			if !v.Retired && v.Depth < len(side.s.Levels) {
				parents = append(parents, v)
			}
		}
		parents = spread(parents, 3)
		for _, name := range names {
			for _, parent := range parents {
				if parent != nil && len(side.s.Levels) < 2 {
					continue
				}
				kind := map[bool]string{true: "a new name", false: "a name files write"}[name == "zz-new"] + map[bool]string{true: " at the top", false: " under a value"}[parent == nil]
				if !vs.take(kind) {
					continue
				}
				op := withValue(lf, base, parent, name, "A value.")
				over := overlay(base, op.path, op.new)
				got, ok := treeAddIntroduced(side, over, lf.Path)
				if !ok {
					continue
				}
				want := introduced(loadStore(base).Problems, loadStore(over).Problems)
				if strings.Join(problemLinesOf(loadStore(base).Problems), "\n") != strings.Join(problemLinesOf(loadStore(over).Problems), "\n") {
					differs++
				}
				under := ""
				if parent != nil {
					under = " under " + parent.Name
				}
				if g, w := problemLinesOf(got), problemLinesOf(want); strings.Join(g, "\n") != strings.Join(w, "\n") {
					t.Errorf("%s, %s added%s:\nscoped:\n  %s\nwhole store:\n  %s", d, name, under, strings.Join(g, "\n  "), strings.Join(w, "\n  "))
				}
				checked++
				if len(want) > 0 {
					found++
				}
			}
		}
	}
	if checked < sampled(120, 6) || differs < sampled(80, 5) || found < sampled(4, 1) {
		t.Errorf("only %d values added, %d changing the store's problems, %d bringing one", checked, differs, found)
	}
	t.Logf("%d values added, %d changing the store's problems, %d bringing one; kinds %v", checked, differs, found, vs.tried)
}

// unknownNames gives the names a side's files write in the tree's list file
// that the tree does not have, but for the one the test adds, sorted.
func unknownNames(side *scopeSide) []string {
	tree := side.store(nil).Cat.indexed().topicTree()
	seen := map[string]bool{"zz-new": true}
	var names []string
	for _, f := range side.v.x.allFacts() {
		for _, e := range f.entries {
			n, ok := strings.CutPrefix(e[0], ixKey("u", side.ls.Tree.Path, ""))
			if ok && slugOK(n) && tree.resolve(n) == nil && !seen[n] {
				seen[n] = true
				names = append(names, n)
			}
		}
	}
	sort.Strings(names)
	return names
}

// What anchor, add and repair ask of a store read over the files they name is
// what they ask of the whole store, on every example store: who holds an id
// (a record, a page, an item's page), the item an id names, the problems of
// a record named by its id or its path, and those of a record as a repair
// leaves it.
func TestScopedWriteReadsAreTheWhole(t *testing.T) {
	checked := 0
	for _, d := range sampledStores(t) {
		_, base := copyAt(t, d)
		side := sideAt(base)
		whole := loadStore(base)
		if side == nil || whole.Cat == nil {
			continue
		}
		c := whole.Cat
		var ids []string
		for _, r := range spread(c.Records, 4) {
			ids = append(ids, r.ID)
		}
		for _, pg := range spread(c.Pages, 4) {
			if pg.held != "" {
				ids = append(ids, pg.held)
			}
			for _, it := range spread(pg.items, 3) {
				ids = append(ids, it.ID)
			}
		}
		ids = append(ids, "20991231-000000-tst-0000", "task-2000-01-01")
		for _, id := range ids {
			sto := side.store(side.named([]string{pageOfItem(id)}))
			h := sto.Cat.indexed().holders(id)
			wantRec, wantPage := c.ByID[id] != nil, c.pageByID[id]
			gotPage := h.keeper()
			if (h.record != nil) != wantRec || (gotPage == nil) != (wantPage == nil) || (gotPage != nil && gotPage.Path != wantPage.Path) {
				t.Errorf("%s, %s: held by record %v, page %v; the whole store: %v, %v", d, id, h.record != nil, gotPage, wantRec, wantPage)
			}
			gp, gi := itemNamed(sto, id)
			wp, wi := itemNamed(whole, id)
			if fmt.Sprint(gp == nil, gi == nil) != fmt.Sprint(wp == nil, wi == nil) || (gp != nil && gp.Path != wp.Path) || (gi != nil && gi.ID != wi.ID) {
				t.Errorf("%s, %s: the item named differs from the whole store's", d, id)
			}
			checked++
		}
		var bad []string
		for _, p := range whole.Problems {
			if side.s.inRecords(p.Path) && !contains(bad, p.Path) {
				bad = append(bad, p.Path)
			}
		}
		for _, r := range spread(c.Records, 3) {
			bad = append(bad, r.Path)
		}
		for _, p := range spread(bad, 6) {
			by := []*Store{exactFor(side.store([]string{p}), p), exactFor(side.store(nil), p)}
			if r := c.ByID[strings.TrimSuffix(path.Base(p), ".md")]; r != nil {
				by = append(by, exactFor(side.store(side.named([]string{r.ID})), p))
			}
			want := problemLinesOf(problemsAt(whole, p))
			for _, sto := range by {
				if g := problemLinesOf(problemsAt(sto, p)); strings.Join(g, "\n") != strings.Join(want, "\n") {
					t.Errorf("%s, %s: problems\nscoped:\n  %s\nwhole store:\n  %s", d, p, strings.Join(g, "\n  "), strings.Join(want, "\n  "))
				}
			}
			b, _ := base.bytes(p)
			for _, dest := range []string{p, side.s.Records + "9999-12/31/" + path.Base(p)} {
				o := &overSource{base: base, put: map[string][]byte{dest: []byte(normalizeText(b) + "\nMore.\n")}, gone: map[string]bool{}}
				if dest != p {
					o.gone[p] = true
				}
				g, w := problemLinesOf(problemsAt(afterFor(o), dest)), problemLinesOf(problemsAt(loadStore(o), dest))
				if strings.Join(g, "\n") != strings.Join(w, "\n") {
					t.Errorf("%s, %s repaired at %s:\nscoped:\n  %s\nwhole store:\n  %s", d, p, dest, strings.Join(g, "\n  "), strings.Join(w, "\n  "))
				}
			}
			checked++
		}
	}
	if checked < sampled(900, 120) {
		t.Errorf("only %d reads compared", checked)
	}
	t.Logf("%d reads compared", checked)
}

// chainDecisions puts decisions into a change: a replaced, b replaces it; c,
// and d amends it; e, f amends it, and g replaces e, so that f is no longer
// in force; h, the latest, alone. It gives their ids by letter.
func chainDecisions(c *Catalog, rs string, put map[string]string) map[string]string {
	topic := ""
	for _, r := range c.Records {
		if p := c.cur[r.ID]; p != nil && p.topic != nil {
			topic = "topic: " + p.topic.Name + "\n"
			break
		}
	}
	dec := map[string]string{}
	for i, k := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		dec[k] = fmt.Sprintf("20261202-12000%d-tst-000%d", i, i)
	}
	for i, k := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		extra := map[string]string{"b": "replaces: " + dec["a"] + "\n", "d": "amends: " + dec["c"] + "\n", "f": "amends: " + dec["e"] + "\n", "g": "replaces: " + dec["e"] + "\n"}[k]
		put[rs+"2026-12/02/"+dec[k]+".md"] = fmt.Sprintf("---\nid: %s\ntime: 2026-12-02T12:00:0%d\nkind: decision\nhost: tst\n%s%s---\nDecided.\n\n## Words\n\"so\"\n\n## Premises\nNone.\n\n## Overrides\nNothing.\n", dec[k], i, topic, extra)
	}
	return dec
}

// What a record write asks of a store read over the files it concerns is what
// it asks of the whole store, on every example store: the latest record, a
// write that repeats a recent one, whether a decision may replace or amend
// the one it names (one replaced, one no longer in force), the topic a
// refile takes its record out of, the new record read back with its
// commit's message, and the problems it brings.
func TestScopedRecordWriteIsTheWhole(t *testing.T) {
	checked, refused, repeated := 0, 0, 0
	vs := newVariants(1, 2, 0)
	for _, d := range sampledStores(t) {
		vs.store()
		dir, base := copyAt(t, d)
		var err error
		sto := loadStore(base)
		rs := sto.Settings.Records
		if sto.Cat == nil || rs == "" || sideAt(base) == nil {
			continue
		}
		// The kinds of write this store offers, before it is set up.
		kinds := []string{"replaces a", "amends b", "amends d", "amends f", "replaces f", "replaces g", "repeats", "fix of", "refile of", "topic added"}
		if rs := sto.Cat.Records; len(rs) > 0 && rs[0].Kind == "topic" {
			kinds = append(kinds, "topic update")
		}
		for _, r := range sto.Cat.Records {
			if r.Kind == "refile" && r.one["ref"] != "" {
				kinds = append(kinds, "fix of refiled")
				for _, x := range sto.Cat.Records {
					if x.Kind == "fix" && x.one["ref"] == r.one["ref"] {
						kinds = append(kinds, "fix of a fix of refiled")
					}
				}
			}
		}
		if !vs.wants(kinds...) {
			continue
		}
		put := map[string]string{}
		dec := chainDecisions(sto.Cat, rs, put)
		stageChange(t, dir, scopeChange{put: put})
		gitIn(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--no-verify", "-m", "decisions")
		if base, err = treeSource("HEAD"); err != nil {
			t.Fatal(err)
		}
		side := sideAt(base)
		whole := loadStore(base)
		if side == nil || whole.Cat == nil {
			continue
		}
		c, s := whole.Cat, whole.Settings
		loc := s.Loc
		if loc == nil {
			loc = time.UTC
		}
		topic := ""
		for _, n := range c.indexed().topicTree().nodes {
			if n.state != nil && !n.Closed {
				topic = n.Name
				break
			}
		}
		type try struct {
			name string
			d    *draft
			at   string // the time of the record it repeats: the clock stands an hour after it
			kind string // the name without the record it names, for the sample
		}
		var tries []try
		mk := func(kind string, one map[string]string, body string) *draft {
			x := newDraft(kind)
			for k, v := range one {
				x.one[k] = v
			}
			x.Body = body
			return x
		}
		words := "Again.\n\n## Words\n\"again\"\n\n## Premises\nNone.\n\n## Overrides\nNothing."
		for _, k := range []string{"replaces a", "amends b", "amends d", "amends f", "replaces f", "replaces g"} {
			key, letter, _ := strings.Cut(k, " ")
			tries = append(tries, try{k, mk("decision", map[string]string{"topic": topic, key: dec[letter]}, words), "", k})
		}
		for _, r := range spread(c.Records, 3) {
			switch r.Kind {
			case "decision", "note":
				tries = append(tries,
					try{"repeats " + r.ID, mk(r.Kind, map[string]string{"topic": r.one["topic"]}, r.Body), r.Time, "repeats"},
					try{"fix of " + r.ID, mk("fix", map[string]string{"ref": r.ID}, "Fixed."), "", "fix of"},
					try{"refile of " + r.ID, mk("refile", map[string]string{"ref": r.ID, "topic": topic}, "Moved."), "", "refile of"})
			case "topic":
				tries = append(tries, try{"topic update " + r.one["slug"], mk("topic", map[string]string{"slug": r.one["slug"]}, "Updated."), "", "topic update"})
			}
		}
		tries = append(tries, try{"topic added", mk("topic", map[string]string{"slug": "zz-added", "under": topic}, "Added."), "", "topic added"})
		// A fix of a record a refile moved, and of a fix of it: the fix is
		// filed where its record is.
		for _, r := range c.Records {
			if r.Kind == "refile" && r.one["ref"] != "" {
				tries = append(tries, try{"fix of refiled " + r.one["ref"], mk("fix", map[string]string{"ref": r.one["ref"]}, "Fixed."), "", "fix of refiled"})
				for _, x := range c.Records {
					if x.Kind == "fix" && x.one["ref"] == r.one["ref"] {
						tries = append(tries, try{"fix of a fix of refiled " + r.one["ref"], mk("fix", map[string]string{"ref": x.ID}, "Fixed again."), "", "fix of a fix of refiled"})
					}
				}
			}
		}
		for i, tr := range tries {
			if !vs.take(tr.kind) {
				continue
			}
			now := "2026-12-05T12:00:00" // the decisions above are no recent records
			if tr.at != "" {
				now = tr.at
			}
			at, err := time.ParseInLocation("2006-01-02T15:04:05", now, loc)
			if err != nil {
				continue
			}
			t.Setenv("TT_TEST_NOW", at.Add(time.Hour).Format(time.RFC3339))
			scoped := side.store(side.recordCore(tr.d))
			label := d + ", " + tr.name
			read := func(sto *Store) string {
				var out []string
				if rs := sto.Cat.Records; len(rs) > 0 {
					out = append(out, "latest "+rs[len(rs)-1].ID+" "+rs[len(rs)-1].order)
				}
				if dup := sto.duplicate(tr.d, ""); dup != nil {
					out = append(out, "repeats "+dup.ID)
				}
				if tr.d.Kind == "decision" {
					why, warns := decisionBreak(sto.Cat, tr.d.one, tr.d.many["also"])
					out = append(out, "break "+why, "warns "+strings.Join(warns, "; "))
				}
				return strings.Join(out, "\n")
			}
			g, w := read(scoped), read(whole)
			if g != w {
				t.Errorf("%s: before the write:\nscoped:\n%s\nwhole store:\n%s", label, g, w)
			}
			if strings.Contains(w, "break decision") {
				refused++
			}
			if strings.Contains(w, "repeats ") {
				repeated++
			}
			id := fmt.Sprintf("20261203-1300%02d-tst-%04x", i%60, i)
			tm := fmt.Sprintf("2026-12-03T13:00:%02d", i%60)
			rel := rs + "2026-12/03/" + id + ".md"
			over := overlay(base, rel, []byte(tr.d.render(id, tm, "tst", "", "", s)))
			a := sideAt(over)
			if a == nil {
				t.Fatalf("%s: no index after the write", label)
			}
			after := func(before, sto *Store) string {
				rec := sto.Cat.ByID[id]
				if rec == nil {
					return "not read back"
				}
				op := opFor(rec, sto.Cat)
				return op + "\n" + composeMessage(op, rec, sto.Cat, "", before.replacedTopic(rec), true)
			}
			if g, w := after(scoped, a.store(append([]string{rel}, a.citedFiles(namedBy(tr.d))...))), after(whole, loadStore(over)); g != w {
				t.Errorf("%s: the record read back:\nscoped:\n%s\nwhole store:\n%s", label, g, w)
			}
			bad, ok := scopedIntroduced(side, a, []string{rel})
			if gb, wb := problemLinesOf(bad), problemLinesOf(introduced(whole.Problems, loadStore(over).Problems)); !ok || strings.Join(gb, "\n") != strings.Join(wb, "\n") {
				t.Errorf("%s: the problems it brings:\nscoped:\n  %s\nwhole store:\n  %s", label, strings.Join(gb, "\n  "), strings.Join(wb, "\n  "))
			}
			checked++
		}
	}
	if checked < sampled(800, 16) || refused < sampled(200, 8) || repeated < sampled(20, 2) {
		t.Errorf("only %d record writes tried, %d refused, %d repeating one", checked, refused, repeated)
	}
	t.Logf("%d record writes tried, %d refused, %d repeating one; kinds %v", checked, refused, repeated, vs.tried)
}

// stateNames lists the store's states of the categories given.
func stateNames(s *Settings, closed bool) []string {
	var out []string
	for _, sv := range s.States {
		if isClosed(sv.Category) == closed {
			out = append(out, sv.Value)
		}
	}
	return out
}

// treeChanges lists the files that differ between two commits.
func treeChanges(from, to string) ([]string, error) {
	out, err := git("diff-tree", "-r", "-z", "--no-renames", "--name-only", from, to)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, p := range strings.Split(out, "\x00") {
		if p != "" {
			paths = append(paths, p)
		}
	}
	return paths, nil
}
