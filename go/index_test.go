package main

import (
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// The kept index, moved forward commit by commit through random changes of a
// store, holds what one built from every file holds, and its lookups give what
// the store as read gives; so do the lookups over files laid over a commit
// and over git's index.

// benchStore writes a store of tasks and records into a folder.
type benchStore struct {
	dir     string
	rnd     *rand.Rand
	tasks   []string // paths
	ids     []string // the tasks' ids, by path order of making
	records []string
	recIDs  []string
	next    int
	made    map[string]int // the kinds of topic record made: rename, merge, earlier (dated before the latest made)
	latest  string         // the latest topic record's time
}

const benchSettings = `format: 3
owners: [owner@example.com]
timezone: Asia/Taipei
fields:
  q: {type: serial, series: {Q: open, C: closed}, kinds: [task]}
  p3: {type: list, kinds: [task, note]}
kinds:
  task:
    checkboxes: ["## Steps"]
paths:
  'records/': {kind: record}
  'lists/': {kind: list}
  'tasks/': {kind: task}
`

func (b *benchStore) write(rel, text string) {
	p := filepath.Join(b.dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		panic(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		panic(err)
	}
}

func (b *benchStore) pick(xs []string) string {
	if len(xs) == 0 {
		return ""
	}
	return xs[b.rnd.Intn(len(xs))]
}

var benchTopics = []string{"topic-a", "topic-b", "topic-c", "topic-d", "renamed-a", "merged-b"}

func (b *benchStore) taskText(id string, n int) string {
	r := b.rnd
	state := []string{"todo", "todo", "waiting", "monitoring", "done", "dropped"}[r.Intn(6)]
	fm := fmt.Sprintf("id: %s\ntopic: %s\nstate: %s\n", id, b.pick(benchTopics), state)
	if state == "monitoring" {
		fm += "recheck: 2027-01-15\n"
	}
	if state == "waiting" || r.Intn(8) == 0 {
		by := b.pick(append(append([]string{}, b.recIDs...), b.ids...))
		if r.Intn(3) == 0 && len(b.ids) > 0 {
			by = b.pick(b.ids) + "#^" + []string{"hinge", "paint", "hinge-2"}[r.Intn(3)]
		}
		fm += "blocked_by: " + by + "\n"
	}
	if r.Intn(4) == 0 {
		fm += "owner: [" + []string{"ann", "bob", "nobody"}[r.Intn(3)] + "]\n"
	}
	if r.Intn(5) == 0 && len(b.ids) > 0 {
		fm += "parent: " + b.pick(b.ids) + "\n"
	}
	prefix := "Q"
	if state == "done" || state == "dropped" {
		prefix = "C"
	}
	if r.Intn(10) > 0 {
		fm += fmt.Sprintf("q: %s%d\n", prefix, 1+r.Intn(n+5))
	}
	fm += "p3: " + []string{"high", "mid", "low", "none"}[r.Intn(4)] + "\n"
	title := fmt.Sprintf("Task %d", r.Intn(n+3))
	body := "# " + title + "\n\nSome text.\n\n## Log\n- 2026-11-01 Opened\n"
	if r.Intn(4) == 0 && len(b.recIDs) > 0 {
		body += "- 2026-11-02 Per " + b.pick(b.recIDs) + "\n"
	}
	if r.Intn(3) == 0 {
		body += "\n## Steps\n- [ ] Buy hinges ^hinge\n- [x] Paint it ^paint\n"
		if r.Intn(2) == 0 {
			body += "- [ ] Buy more hinges ^hinge\n"
		}
	}
	return "---\n" + fm + "---\n" + body
}

func (b *benchStore) newID() string {
	b.next++
	return fmt.Sprintf("20261101-%06d-nas-%04x", 90000+b.next%60, b.next)
}

func (b *benchStore) addTask() {
	id := b.newID()
	rel := fmt.Sprintf("tasks/2026-11-01 Task %05d.md", b.next)
	b.write(rel, b.taskText(id, len(b.tasks)))
	b.tasks, b.ids = append(b.tasks, rel), append(b.ids, id)
}

func (b *benchStore) addRecord(day int) {
	b.next++
	r := b.rnd
	t := fmt.Sprintf("2026-11-%02dT%02d:%02d:%02d", day, 8+r.Intn(10), r.Intn(60), r.Intn(60))
	id := fmt.Sprintf("202611%02d-%s-mac-%04x", day, strings.ReplaceAll(t[11:], ":", ""), b.next)
	kind, extra, body := "note", "topic: "+b.pick(benchTopics)+"\np3: high\n", "A note."
	switch r.Intn(5) {
	case 0:
		kind, extra, body = "decision", "topic: "+b.pick(benchTopics)+"\n", "Decide.\n\n## Words\n\"do it\"\n\n## Premises\nNone.\n\n## Overrides\nNothing."
		if len(b.recIDs) > 0 && r.Intn(2) == 0 {
			extra += "replaces: " + b.pick(b.recIDs) + "\n"
		}
	case 1:
		if len(b.recIDs) > 0 {
			kind, extra, body = "fix", "ref: "+b.pick(b.recIDs)+"\n", "Fixed."
		}
	case 2:
		// a topic: made, moved, renamed or merged; also at a time earlier than
		// the records folded before it
		slug := b.pick(benchTopics)
		switch r.Intn(4) {
		case 0:
			kind, extra, body = "topic", "slug: "+slug+"\nunder: "+[]string{"house", "garden", b.pick(benchTopics)}[r.Intn(3)]+"\n", "A topic."
		case 1:
			kind, extra, body = "topic", "slug: "+slug+"\nfrom:\n  - "+b.pick(benchTopics)+"\nop: rename\n", "Renamed."
		case 2:
			kind, extra, body = "topic", "slug: "+slug+"\nfrom:\n  - "+b.pick(benchTopics)+"\nop: merge\n", "Merged."
		default:
			kind, extra, body = "topic", "slug: "+slug+"\nunder: house\nrelated:\n  - "+b.pick(benchTopics)+"\nnames:\n  - other-"+slug+"\n", "Described again."
		}
	}
	if kind == "topic" {
		if b.made == nil {
			b.made = map[string]int{}
		}
		switch {
		case strings.Contains(extra, "op: rename"):
			b.made["rename"]++
		case strings.Contains(extra, "op: merge"):
			b.made["merge"]++
		}
		if t < b.latest {
			b.made["earlier"]++
		} else {
			b.latest = t
		}
	}
	rel := fmt.Sprintf("records/2026-11/%02d/%s.md", day, id)
	b.write(rel, fmt.Sprintf("---\nid: %s\ntime: %s\nkind: %s\nhost: mac\n%s---\n%s\n", id, t, kind, extra, body))
	b.records, b.recIDs = append(b.records, rel), append(b.recIDs, id)
}

// change makes one random change.
func (b *benchStore) change() {
	r := b.rnd
	switch op := r.Intn(9); {
	case op <= 1 || len(b.tasks) < 5:
		b.addTask()
	case op == 2: // rewrite a task, its id kept
		i := r.Intn(len(b.tasks))
		b.write(b.tasks[i], b.taskText(b.ids[i], len(b.tasks)))
	case op == 3: // remove a task
		i := r.Intn(len(b.tasks))
		_ = os.Remove(filepath.Join(b.dir, b.tasks[i]))
		b.tasks, b.ids = append(b.tasks[:i:i], b.tasks[i+1:]...), append(b.ids[:i:i], b.ids[i+1:]...)
	case op == 4: // copy a task by hand: two pages give one id
		i := r.Intn(len(b.tasks))
		data, _ := os.ReadFile(filepath.Join(b.dir, b.tasks[i]))
		b.next++
		rel := fmt.Sprintf("tasks/2026-11-01 Copy %05d.md", b.next)
		b.write(rel, string(data))
		b.tasks, b.ids = append(b.tasks, rel), append(b.ids, b.ids[i])
	case op == 5: // move a task
		i := r.Intn(len(b.tasks))
		b.next++
		rel := fmt.Sprintf("tasks/2026-11-01 Moved %05d.md", b.next)
		if err := os.Rename(filepath.Join(b.dir, b.tasks[i]), filepath.Join(b.dir, rel)); err == nil {
			b.tasks[i] = rel
		}
	case op == 6: // a record, dated any day: earlier than the last too
		b.addRecord(1 + r.Intn(28))
		b.addRecord(1 + r.Intn(28))
	case op == 7 && len(b.records) > 0: // remove a record
		i := r.Intn(len(b.records))
		_ = os.Remove(filepath.Join(b.dir, b.records[i]))
		b.records, b.recIDs = append(b.records[:i:i], b.records[i+1:]...), append(b.recIDs[:i:i], b.recIDs[i+1:]...)
	case op == 8 && len(b.records) > 0: // a record's copy: one id held twice
		i := r.Intn(len(b.records))
		data, _ := os.ReadFile(filepath.Join(b.dir, b.records[i]))
		rel := "records/2026-11/28/" + filepath.Base(b.records[i])
		if rel != b.records[i] {
			b.write(rel, string(data))
			b.records, b.recIDs = append(b.records, rel), append(b.recIDs, b.recIDs[i])
		}
	default:
		b.addTask()
	}
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestManifestCountsBounded(t *testing.T) {
	valid := fmt.Sprintf("%s\nsource %s\ncommit %s\nshards %d\npieces %d\nsplit %d\n",
		indexFormat, srcsum, strings.Repeat("a", 40), indexShards, indexPieces, indexSplitAt)
	valid += strings.Repeat("m map\nf fact\n", indexShards)
	for _, count := range []struct {
		name  string
		valid int
		bound int
	}{
		{"shards", indexShards, indexShards},
		{"pieces", indexPieces, indexPieces},
		{"split", indexSplitAt, 1 << 20},
	} {
		t.Run(count.name, func(t *testing.T) {
			above := fmt.Sprint(count.bound + 1)
			for _, value := range []string{"0", "-1", above, "4294967296", "missing"} {
				t.Run(value, func(t *testing.T) {
					line := ""
					if value != "missing" {
						line = count.name + " " + value + "\n"
					}
					manifest := strings.Replace(valid, fmt.Sprintf("%s %d\n", count.name, count.valid), line, 1)
					if count.name == "shards" && value == above {
						// Keep the name counts consistent with the declared shard count.
						manifest += "m map\nf fact\n"
					}
					dir := t.TempDir()
					if err := os.WriteFile(filepath.Join(dir, "manifest"), []byte(manifest), 0o644); err != nil {
						t.Fatal(err)
					}
					x, reason := openIxStore(dir)
					if x != nil || reason != "it cannot be read" {
						t.Errorf("openIxStore: accepted = %t, reason = %q, want unreadable", x != nil, reason)
					}
				})
			}
		})
	}
}

func TestIndexMovesWithCommits(t *testing.T) {
	dir := t.TempDir()
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		dir = r
	}
	b := &benchStore{dir: dir, rnd: rand.New(rand.NewSource(584))}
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
	commit := func(msg string) {
		gitIn(t, dir, "add", "-A")
		gitIn(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "gc.auto=0", "commit", "-q", "--no-verify", "--allow-empty", "-m", msg)
	}
	gitIn(t, dir, "init", "-q", "-b", "dev")
	commit("store")
	t.Chdir(dir)
	if err := os.MkdirAll(filepath.Join(dir, ".git", "topictree"), 0o755); err != nil {
		t.Fatal(err)
	}
	prev := st
	st = &State{copy: dir, gitDir: filepath.Join(dir, ".git")}
	defer func() { st = prev }()

	// small enough that keys are split and joined as the files change
	defer func(n int) { indexSplitAt = n }(indexSplitAt)
	indexSplitAt = 12
	builds := ixBuilds
	asked, found := map[string]int{}, map[string]int{}
	for i := 0; i < sampled(25, 4); i++ {
		ixAt = map[string]*ixStore{} // as a new process finds it: the kept index on disk
		// The parent's index, held by this process while the next commit's
		// index is moved and kept: the shards it names are removed by that
		// save, and it must still answer.
		var parent *Store
		var parentLookups lookups
		if i > 0 {
			pt, err := treeSource(gitIn(t, dir, "rev-parse", "HEAD"))
			if err != nil {
				t.Fatal(err)
			}
			storesRead = nil // read anew: its index not asked yet
			parent = loadStore(pt)
			parentLookups = parent.Cat.indexed()
		}
		if i > 0 {
			for n := 1 + b.rnd.Intn(3); n > 0; n-- {
				b.change()
			}
			// a file no kind reads: every commit's tree is new, so the store is
			// read again and not taken from this process's earlier reads
			b.write("notes.txt", fmt.Sprint(i))
			commit(fmt.Sprintf("change %d", i))
		}
		head := gitIn(t, dir, "rev-parse", "HEAD")
		base, err := treeSource(head)
		if err != nil {
			t.Fatal(err)
		}
		sto := loadStore(base)
		l, ok := sto.Cat.indexed().(indexLookups)
		if !ok {
			t.Fatalf("commit %d: the index answers no lookups", i)
		}
		fresh, err := buildIndex("", head, sto.Settings, sto.Lists)
		if err != nil {
			t.Fatal(err)
		}
		if diff := compareIndexes(l.v.x, fresh); len(diff) > 0 {
			t.Fatalf("commit %d: the index moved forward differs from one built from every file: %s", i, strings.Join(first3(diff), "; "))
		}
		if kept, why := openIxStore(filepath.Join(dir, ".git", "topictree", "index")); kept == nil || kept.commit != head {
			t.Fatalf("commit %d: the index was not kept at HEAD (%s)", i, why)
		}
		compareLookups(t, fmt.Sprintf("commit %d", i), sto, l, asked, found)
		sameTreeNames(t, fmt.Sprintf("commit %d", i), sto, l, asked, found)
		if parent != nil {
			sameAnswers(t, fmt.Sprintf("commit %d's parent", i), parent, parentLookups)
		}

		// A file a write is about to change, laid over the commit.
		if i%4 == 1 && len(b.tasks) > 0 {
			p := b.pick(b.tasks)
			over := &overSource{base: base, put: map[string][]byte{p: []byte(b.taskText(b.newID(), len(b.tasks)))}, gone: map[string]bool{}}
			if q := b.pick(b.tasks); q != p {
				over.gone[q] = true
			}
			osto := loadStore(over)
			ol, ok := osto.Cat.indexed().(indexLookups)
			if !ok {
				t.Fatalf("commit %d: the index answers no lookups over a laid-over file", i)
			}
			// the loops read some files from the folder: it holds what is laid over
			// while they run
			for q := range over.gone {
				_ = os.Remove(filepath.Join(dir, q))
			}
			b.write(p, string(over.put[p]))
			compareLookups(t, fmt.Sprintf("commit %d, %s laid over", i, p), osto, ol, asked, found)
			sameTreeNames(t, fmt.Sprintf("commit %d, %s laid over", i, p), osto, ol, asked, found)
			gitIn(t, dir, "checkout", "-q", "--", ".")
		}
		// What a hand commit stages, as its hook reads it.
		if i%5 == 2 {
			b.change()
			gitIn(t, dir, "add", "-A")
			staged, err := indexSource()
			if err != nil {
				t.Fatal(err)
			}
			ssto := loadStore(staged)
			sl, ok := ssto.Cat.indexed().(indexLookups)
			if !ok {
				t.Fatalf("commit %d: the index answers no lookups over git's index", i)
			}
			compareLookups(t, fmt.Sprintf("commit %d, staged", i), ssto, sl, asked, found)
			sameTreeNames(t, fmt.Sprintf("commit %d, staged", i), ssto, sl, asked, found)
		}
	}
	// What check --full finds: an index that differs from a full read.
	head := gitIn(t, dir, "rev-parse", "HEAD")
	x := ixAt[head]
	x.add(ixKey("i", "20991231-000000-nas-dead"), "tasks/nowhere.md")
	if err := x.save(); err != nil {
		t.Fatal(err)
	}
	ixAt = map[string]*ixStore{}
	at, _ := treeSource(head)
	asto := loadStore(at)
	drift, ok := indexDrift(asto)
	if !ok || len(drift) != 1 || !strings.Contains(drift[0], "20991231-000000-nas-dead") {
		t.Errorf("drift %v %v", ok, drift)
	}
	if b.made["rename"] == 0 || b.made["merge"] == 0 || b.made["earlier"] == 0 {
		t.Errorf("the changes made no rename, merge or earlier topic record: %v", b.made)
	}
	if n := ixBuilds - builds; n != 1 {
		t.Errorf("the index was built from every file %d times; once was expected, then moved forward", n)
	}
	var none []string
	for _, name := range []string{"holders", "pageAt", "highest", "numbered", "children", "twins", "refsTo", "ofKind", "recent", "treeNames"} {
		if found[name] == 0 {
			none = append(none, name)
		}
	}
	sort.Strings(none)
	if len(none) > 0 {
		t.Errorf("never found anything: %v (asked %v)", none, asked)
	}
}

// sameAnswers holds lookups to those of the store as read, object for object.
func sameAnswers(t *testing.T, name string, sto *Store, l lookups) {
	t.Helper()
	c := sto.Cat
	r := c.lookups()
	k := keysOf(sto)
	for _, id := range k.ids {
		a, b := l.holders(id), r.holders(id)
		if a.record != b.record || paths(a.pages) != paths(b.pages) || a.item != b.item || a.anchors != b.anchors {
			t.Errorf("%s: holders %s differ", name, id)
		}
		if fmt.Sprint(l.refsTo(id)) != fmt.Sprint(r.refsTo(id)) {
			t.Errorf("%s: refsTo %s differs", name, id)
		}
		if paths(l.children(id)) != paths(r.children(id)) {
			t.Errorf("%s: children %s differ", name, id)
		}
	}
	for _, pg := range c.Pages {
		if l.pageAt(pg.Path) != pg {
			t.Errorf("%s: pageAt %s differs", name, pg.Path)
		}
	}
	if l.topicTree() != r.topicTree() {
		t.Errorf("%s: the topic tree is not the store's", name)
	}
}

func first3(xs []string) []string {
	if len(xs) > 3 {
		return xs[:3]
	}
	return xs
}

// A key held by more files than one entry holds is split into pieces, and
// joined again in its values; a piece left empty goes.
func TestIndexSplitsLargeKeys(t *testing.T) {
	x := newIxStore("")
	x.splitAt = 4
	for i := 0; i < 10; i++ {
		x.add("k\x1ftask", fmt.Sprintf("tasks/%02d.md", i))
	}
	if x.piecesOf("k\x1ftask") == nil {
		t.Fatal("not split")
	}
	if got := len(x.values("k\x1ftask")); got != 10 {
		t.Fatalf("%d values", got)
	}
	for i := 0; i < 10; i++ {
		x.drop("k\x1ftask", fmt.Sprintf("tasks/%02d.md", i))
	}
	if got := x.raw("k\x1ftask"); got != nil {
		t.Fatalf("left %q", got)
	}
	x.add("h\x1fq\x1eQ", fmt.Sprintf("%0*d\x1fa.md", numberWidth, 1500))
	x.add("h\x1fq\x1eQ", fmt.Sprintf("%0*d\x1fb.md", numberWidth, 7))
	if got := x.piecesOf("h\x1fq\x1eQ"); len(got) != 2 {
		t.Fatalf("pieces %q", got)
	}
}
