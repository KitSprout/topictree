package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"
)

// How a writing command writes its record: the options are read; under the
// lock, after the merge, the names given are settled against the store, the
// command's own rules are applied, and the record is tried on the store: the
// write is refused when the store would then hold a problem it does not hold
// now. Then the record is placed, committed alone with its page, and pushed.

// ---- options

// wopts is a writing command's options as given.
type wopts struct {
	val  map[string]string
	has  map[string]bool
	sets []setArg
	pos  []string
}

// setArg is one --set <key>=<value>; an empty value clears the key.
type setArg struct{ key, value string }

// andWords joins words: "a and b", "a, b and c".
func andWords(ws []string) string {
	if len(ws) < 2 {
		return strings.Join(ws, "")
	}
	return strings.Join(ws[:len(ws)-1], ", ") + " and " + ws[len(ws)-1]
}

// The options the writing commands take, as a refusal names them. One that is
// shown with a value takes one.
var (
	placeOptions    = []string{"--topic <t>", "--also <t>,…", "--detail <d>,…"}
	topicAddOptions = []string{"--under <node>", "--also <top-level>,…", "--related <t>,…", "--names <n>,…", "--set <key>=<value>", "--test"}
	topicOptions    = []string{"--under <node>", "--also <top-level>,…", "--related <t>,…", "--names <n>,…", "--add-related <t>,…", "--add-names <n>,…", "--set <key>=<value>", "--test"}
	commonWrite     = []string{"--set <key>=<value>", "--test"}
)

// parseWrite reads a writing command's arguments. takes lists the options it
// accepts, as shown; text says how the command gets its text, for the line
// that names the valid forms.
func parseWrite(cmd string, takes []string, text string, args []string) *wopts {
	o := &wopts{val: map[string]string{}, has: map[string]bool{}}
	valued := map[string]bool{}
	for _, t := range takes {
		name, _, withValue := strings.Cut(t, " ")
		valued[name] = withValue
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") || a == "-" {
			o.pos = append(o.pos, a)
			continue
		}
		withValue, known := valued[a]
		if !known {
			dieKind(kindUsage, "unknown option %s for %s; it takes %s%s. Nothing written.", a, cmd, andWords(takes), text)
		}
		if !withValue {
			o.has[a] = true
			continue
		}
		if i+1 >= len(args) {
			die("%s needs a value. Nothing written.", a)
		}
		i++
		if a == "--set" {
			k, v, ok := strings.Cut(args[i], "=")
			if !ok || k == "" {
				die("--set takes <key>=<value>, or <key>= to clear a key; got '%s'. Nothing written.", args[i])
			}
			o.sets = append(o.sets, setArg{k, v})
			continue
		}
		if o.has[a] {
			die("give %s once. Nothing written.", a)
		}
		o.has[a], o.val[a] = true, args[i]
	}
	return o
}

const textOnStdin = ", and its text on stdin"

// readNFC is readText in the form records are written: NFC.
func readNFC(what string) string {
	t := norm.NFC.String(readText(what))
	if replay == nil {
		call.text = t
	}
	return t
}

// place puts --topic, --also and --detail into a record.
func place(d *draft, o *wopts, cmd string) {
	t := o.val["--topic"]
	switch {
	case t == "":
		die("%s needs --topic <t>: the record's main topic, a node of the store's tree (topictree topic list prints it). Nothing written.", cmd)
	case strings.Contains(t, ","):
		die("--topic takes one topic; name the others with --also <t>,<t>. Nothing written.")
	}
	d.one["topic"] = strings.TrimSpace(t)
	listOption(d, o, "--also", "also")
	listOption(d, o, "--detail", "detail")
}

// listOption puts a comma list into a record, each value once; given empty,
// it clears the key (applySets refuses that where nothing can be cleared).
func listOption(d *draft, o *wopts, opt, key string) {
	if !o.has[opt] {
		return
	}
	if vs := splitList(o.val[opt]); len(vs) > 0 {
		d.many[key] = once(vs)
	} else {
		d.clear = append(d.clear, key)
	}
}

// once gives a list's values without repeats, in their order.
func once(vs []string) []string {
	var out []string
	for _, v := range vs {
		if !contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// ---- the store's part: --set, names, rules

func manyListField(f *Field) bool {
	return f != nil && f.Many && f.Type == "list"
}

// rejectCommaSet gives the repeated --set syntax for a list or tree field.
func rejectCommaSet(key, value string) {
	if !strings.Contains(value, ",") {
		return
	}
	var args []string
	for _, part := range splitList(value) {
		args = append(args, "--set", key+"="+part)
	}
	hint := fmt.Sprintf("--set %s=<value>", key)
	if len(args) > 0 {
		hint = shellWords(args)
	}
	die("give one --set per value: %s. Nothing written.", hint)
}

// setKeys lists the keys --set takes on a record kind: the fields declared
// for the kind.
func setKeys(kind string, s *Settings) []string {
	var keys []string
	for _, f := range fieldsOf(kind, s) {
		keys = append(keys, f.Name)
	}
	return keys
}

// applySets puts the --set values into a record. A key with many values takes
// one --set per value; a key with one value may be given once; <key>= clears.
func applySets(d *draft, o *wopts, s *Settings, fresh bool) {
	// An empty placing option clears its key, as --set <key>= does, and is
	// refused where there is nothing to clear.
	for _, k := range d.clear {
		switch {
		case fresh:
			die("--%s '' clears %s, and a new %s has nothing to clear. Nothing written.", k, k, d.Kind)
		case !contains(clearKeys[d.Kind], k):
			die("--%s '' would clear %s, which a %s cannot clear. Nothing written.", k, k, d.Kind)
		}
	}
	keys := setKeys(d.Kind, s)
	values := map[string][]string{}
	cleared := map[string]bool{}
	var order []string
	for _, a := range o.sets {
		if !contains(keys, a.key) {
			takes := "it takes: " + strings.Join(keys, ", ")
			if len(keys) == 0 {
				takes = "it takes none on a " + d.Kind + " in this store"
			}
			die("--set %s: '%s' is not a key --set takes on a %s; %s. Nothing written.", a.key, a.key, d.Kind, takes)
		}
		if manyListField(s.Field(a.key)) {
			rejectCommaSet(a.key, a.value)
		}
		if !contains(order, a.key) {
			order = append(order, a.key)
		}
		if a.value == "" {
			cleared[a.key] = true
		} else {
			values[a.key] = append(values[a.key], a.value)
		}
	}
	for _, k := range order {
		many := k == "owner"
		if f := s.Field(k); f != nil && k != "owner" {
			many = f.Many
		}
		switch {
		case cleared[k] && len(values[k]) > 0:
			die("--set %s is both given a value and cleared; keep one. Nothing written.", k)
		case cleared[k] && (fresh || clearKeys[d.Kind] == nil):
			die("--set %s= clears a key, and a new %s has nothing to clear. Nothing written.", k, d.Kind)
		case cleared[k]:
			d.clear = append(d.clear, k)
		case many:
			d.many[k] = once(values[k])
		case len(values[k]) > 1:
			die("--set %s is given twice, and %s takes one value. Nothing written.", k, k)
		default:
			d.one[k] = values[k][0]
		}
	}
}

// settle reads the names a record gives as the store reads them: an earlier
// name becomes the current one, with a line that says so, and a retired value
// is refused. A name the store does not have is left for the reader to report.
func (sto *Store) settle(d *draft) (notes []string) {
	c := sto.Cat
	was := func(given, now string) {
		notes = append(notes, fmt.Sprintf("note: '%s' is an earlier name of %s; the record names %s.", given, now, now))
	}
	node := func(key, v string) string {
		n := c.indexed().topicTree().resolve(v)
		if n == nil {
			return v
		}
		if n.Closed && n.Retired {
			die("%s: '%s' is retired in %s: it stays on the records that hold it and takes no new ones. Nothing written.", key, n.Name, c.L.Tree.Path)
		}
		if n.Name != v {
			was(v, n.Name)
		}
		return n.Name
	}
	for _, key := range []string{"topic", "under"} {
		if v := d.one[key]; v != "" {
			d.one[key] = node(key, v)
		}
	}
	for _, key := range []string{"also", "detail", "related"} {
		for i, v := range d.many[key] {
			d.many[key][i] = node(key, v)
		}
	}
	value := func(key string, lf *ListFile, v string) string {
		if lf == nil {
			return v
		}
		lv := lf.Lookup(v)
		if lv == nil {
			return v
		}
		if lv.Retired {
			die("%s: '%s' is retired in %s: it stays on the records that hold it and takes no new ones. Nothing written.", key, lv.Name, lf.Path)
		}
		if lv.Name != v {
			was(v, lv.Name)
		}
		return lv.Name
	}
	for i, v := range d.many["owner"] {
		d.many["owner"][i] = value("owner", sto.Lists.Owner, v)
	}
	for _, f := range fieldsOf(d.Kind, sto.Settings) {
		if f.Type != "list" {
			continue
		}
		lf := sto.Lists.Fields[f.Name]
		if v := d.one[f.Name]; v != "" {
			d.one[f.Name] = value(f.Name, lf, v)
		}
		for i, v := range d.many[f.Name] {
			d.many[f.Name][i] = value(f.Name, lf, v)
		}
	}
	return notes
}

// leakCheck holds the new record against the rules that need no format: no
// git conflict marker, and nothing that looks like a key, a password or
// personal data, except the kinds the user allowed in a decision's Words.
func (sto *Store) leakCheck(d *draft, content string) {
	defer debugPhase("scan")()
	pass := passes(sto.Settings)
	const may = "nothing that looks like a key, password or personal contact detail may be written. Nothing written."
	if n := conflictMarker(d.Body); n > 0 {
		die("line %d of the text is a git conflict marker. Nothing written.", n)
	}
	words := with(pass, d.many["allow"]...)
	inWords := false
	for i, line := range strings.Split(d.Body, "\n") {
		if strings.HasPrefix(line, "## ") {
			inWords = d.Kind == "decision" && strings.TrimSpace(line[3:]) == "Words"
		}
		allowed := pass
		if inWords {
			allowed = words
		}
		if k := lineKind(line, allowed); k != "" {
			if len(d.many["allow"]) > 0 {
				die("line %d of the text looks like %s; outside the Words section, or of a kind --allow does not name, %s", i+1, aKind(k), may)
			}
			die("line %d of the text looks like %s; %s", i+1, aKind(k), may)
		}
	}
	head, _, _ := strings.Cut(content, "\n---\n")
	for _, line := range strings.Split(head, "\n") {
		if k := lineKind(line, pass); k != "" {
			die("a value given on the command line looks like %s; %s", aKind(k), may)
		}
	}
}

// introduced lists the problems a store holds after a change that it did not
// hold before. A problem is the same one wherever its line has moved: a page is
// edited in place, and a line added above an old problem brings nothing new.
func introduced(before, after []Problem) []Problem {
	key := func(p Problem) string { return p.Path + "\x00" + p.Msg + "\x00" + p.Fix }
	had := map[string]int{}
	for _, p := range before {
		had[key(p)]++
	}
	var out []Problem
	for _, p := range after {
		if k := key(p); had[k] > 0 {
			had[k]--
		} else {
			out = append(out, p)
		}
	}
	return out
}

// refusalLines words the problems a write would bring: on the record being
// written, what is wrong and how the command takes the repair; on another
// file, the file and what would be wrong with it.
func refusalLines(sto *Store, ps []Problem, rel string) string {
	var lines []string
	for _, p := range ps {
		switch {
		case p.Path == rel:
			fix := p.Fix
			if p.WriteFix != "" {
				fix = p.WriteFix
			}
			// what another store of the machine holds goes there, never into
			// this store under a new topic
			what := map[string]string{"rec-node": "topic", "rec-ref": "id"}[p.Code]
			// the topic this store has under a nearly equal name is said
			// before what another store holds; sto is the store as the write
			// leaves it, and the index is built for a refusal only
			likely := ""
			if sto != nil && sto.Cat != nil {
				likely = sto.Cat.hintFor(p)
			}
			if likely != "" {
				likely = " " + likely
			}
			// the whole name where the problem carries it: the message quotes
			// it, and a name with an apostrophe would be cut there
			value := quoted(p.Msg)
			if p.Name != "" {
				value = p.Name
			}
			if note := elsewhereNote(what, value); what != "" && note != "" {
				lines = append(lines, p.Msg+likely+note)
				continue
			}
			if likely != "" {
				lines = append(lines, p.Msg+likely+" Otherwise: "+storeCmds(fix))
				continue
			}
			lines = append(lines, p.Msg+" Fix: "+storeCmds(fix))
		default:
			lines = append(lines, "it would bring a problem to "+p.Path+": "+p.Msg)
		}
	}
	return strings.Join(lines, "\n") + "\nNothing written."
}

// sameNodes says whether two lists name the same nodes of the tree.
func sameNodes(a, b []*TreeNode) bool {
	if len(a) != len(b) {
		return false
	}
	for _, x := range a {
		found := false
		for _, y := range b {
			found = found || x == y
		}
		if !found {
			return false
		}
	}
	return true
}

// duplicate finds a record that a new one repeats: the same kind, test mark
// and text; for a decision or a note the same topic and also; for a fix or a
// refile the same record; within the last 24 hours of the store's local
// time. A recurring event is not a duplicate.
func (sto *Store) duplicate(d *draft, tm string) *RecordFile {
	c := sto.Cat
	switch d.Kind {
	case "decision", "note", "fix", "refile":
	default:
		return nil
	}
	now, _ := clock()
	cutoff := now.In(sto.Settings.Loc).Add(-24 * time.Hour).Format("2006-01-02T15:04:05")
	body := normalize(d.Body)
	l := c.indexed()
	tree := l.topicTree()
	var also []*TreeNode
	for _, a := range d.many["also"] {
		also = append(also, tree.resolve(a))
	}
	for _, it := range l.recent(d.Kind, cutoff) {
		r := it.Rec
		if r.Test != d.Test || normalize(r.Body) != body {
			continue
		}
		switch d.Kind {
		case "fix", "refile":
			if r.one["ref"] != d.one["ref"] {
				continue
			}
		default:
			p := it.Place
			if p == nil || p.topic == nil || canon(p.topic) != tree.resolve(d.one["topic"]) || !sameNodes(p.alsoAt, also) {
				continue
			}
		}
		return r
	}
	return nil
}

// ---- the write

// writeJob is one record write; stage and undo handle a page that goes with it.
type writeJob struct {
	d     *draft
	o     *wopts // the options, for --set
	fresh bool   // the record makes a new item, which has nothing to clear
	op    string // the operation the command names, where the record alone does not tell: topic add, topic update
	paths []string
	allow []string // staged paths that may be there already (the page being checked in)
	jop   string   // journal op
	jpage string
	stage func() error
	undo  func()
	// rules runs under the lock, after the merge and once the names are
	// settled: the command's own rules, and what it decides from the latest
	// data (a page to move). It refuses by dying.
	rules func(sto *Store, j *writeJob)
	// changes gives what the write does to files besides its record (a page
	// checked in, removed or moved), for the routes; it runs once every check
	// has passed.
	changes func() []fileOp
}

// headSource is the store as HEAD holds it, with these paths as the working
// tree holds them (a page being checked in, absent when it was removed): what
// a write is checked against, since its commit holds HEAD and its own change
// only, whatever another writer has left uncommitted beside it.
func headSource(paths ...string) source {
	t, err := treeSource("HEAD")
	if err != nil {
		return workSource()
	}
	o := &overSource{base: t, put: map[string][]byte{}, gone: map[string]bool{}, onDisk: true}
	for _, p := range paths {
		if b, err := os.ReadFile(p); err == nil && plainFile(p) == nil {
			o.put[p] = b
		} else {
			o.gone[p] = true
		}
	}
	return o
}

// write checks, places and commits one record (and its page), under the lock.
// It returns the new record's id and path, and the lines to print before the
// command's own.
func (s *State) write(j *writeJob) (id, rel string, notes []string) {
	s.needHost()
	job := jobName()
	s.prepareWrite()
	base := headSource(j.paths...)
	// The store is read over the records the new one names and what their
	// standing depends on, the latest records and the recent ones of its
	// kind, where the kept index stands; else whole.
	var side *scopeSide
	if !settingsChange(j.paths, settingsAt(base)) && indexStands(base) {
		side = sideAt(base)
	}
	var sto *Store
	if side != nil {
		sto = side.store(side.recordCore(j.d))
	} else {
		sto = loadStore(base)
	}
	phase = "prepare"
	sto.mustWrite()
	if sto.Settings.Records == "" {
		noRecords3()
	}
	phase = "build"
	d := j.d
	if j.o != nil {
		d.Test = d.Test || j.o.has["--test"]
		applySets(d, j.o, sto.Settings, j.fresh)
	}
	notes = sto.settle(d)
	if j.rules != nil {
		j.rules(sto, j)
	}
	// The new record is the latest: where another machine wrote one in this
	// very second whose id sorts after the new one, the write waits for the
	// next second, so that a record never stands before one it rests on.
	var tm string
	for {
		id, tm, rel = sto.allocID(s.host)
		last := sto.Cat.Records
		if _, fixed := clock(); fixed || len(last) == 0 || last[len(last)-1].order != tm || naturalLess(last[len(last)-1].ID, id) {
			break
		}
		time.Sleep(time.Until(time.Now().Truncate(time.Second).Add(time.Second)))
	}
	passing(func() {
		if exists(rel) || inHEAD(rel) || inIndex(rel) {
			die("the record id %s is taken (two writes in one second); run the command again. Nothing written.", id)
		}
	})
	content := d.render(id, tm, s.host, writerSession(), job, sto.Settings)
	sto.leakCheck(d, content)
	// A record another machine dated after this machine's clock stands after
	// the new one: the new record is read before it, which may refuse the
	// write or leave it without effect. Either way the command says so.
	ahead := ""
	if last := sto.Cat.Records; len(last) > 0 && last[len(last)-1].order > tm {
		ahead = fmt.Sprintf("note: the store's latest record, %s, is dated %s, after this machine's clock (%s); records are read in the order of their times, so this one is read before it. Check the clocks.",
			last[len(last)-1].ID, last[len(last)-1].order, tm)
	}
	over := overlay(base, rel, []byte(content))
	var after *Store
	var bad []Problem
	scoped := false
	if side != nil {
		if a := sideAt(over); a != nil {
			// Read back with the records it names and what their place
			// rests on (a refile of the record a fix corrects).
			after = a.store(append([]string{rel}, a.citedFiles(namedBy(d))...))
			bad, scoped = scopedIntroduced(side, a, []string{rel})
		}
	}
	if !scoped {
		after = loadStore(over)
		bad = introduced(loadStore(base).Problems, after.Problems)
	}
	if len(bad) > 0 {
		if ahead != "" {
			fmt.Fprintln(std.err, "topictree: "+ahead)
		}
		die("%s", refusalLines(after, bad, rel))
	}
	if ahead != "" {
		notes = append(notes, ahead)
	}
	if dup := sto.duplicate(d, tm); dup != nil {
		same := "the same text on the same topic"
		if d.Kind == "fix" || d.Kind == "refile" {
			same = "the same text on the same record"
		}
		die("already recorded as %s (%s): %s, so this write looks repeated. Nothing written.", dup.ID, dup.Time, same)
	}
	rec := after.Cat.ByID[id]
	if rec == nil {
		die("the new record could not be read back. Nothing written.")
	}
	op := j.op
	if op == "" {
		op = opFor(rec, after.Cat)
	}
	msg := composeMessage(op, rec, after.Cat, "", sto.replacedTopic(rec), true)
	// A records folder that arrived as a symbolic link (the ALERT names it)
	// would take the record outside the store folder.
	passing(func() {
		if err := plainFile(rel); err != nil {
			die("%v. Nothing written.", err)
		}
	})
	// The routes: a refused or a pr route refuses, a change that needs the
	// user's confirmation is kept as a proposal, and nothing is placed.
	ops := []fileOp{{path: rel, op: "add", new: []byte(content), record: true, label: recordLabel(d), body: d.Body}}
	if j.changes != nil {
		ops = append(ops, j.changes()...)
	}
	for _, w := range linkCheck(base, ops, sto.Settings) {
		notes = append(notes, "warning: "+w)
		gateNotes = append(gateNotes, "warning: "+w)
	}
	s.gate(sto, ops, "")
	s.writeJournal(journal{record: rel, page: j.jpage, op: j.jop, cmd: op, confirmed: s.confirmed, sum: recordSum([]byte(content))})
	rollback := func(why string) {
		paths := append([]string{rel}, j.paths...)
		unstage(paths...)
		_ = os.Remove(rel)
		if j.undo != nil {
			j.undo()
		}
		s.clearJournal()
		die("%s; nothing written", why)
	}
	if err := os.MkdirAll(filepath.Dir(rel), 0o755); err != nil {
		rollback("cannot create " + filepath.Dir(rel))
	}
	if err := os.WriteFile(rel, []byte(content), 0o644); err != nil {
		rollback("cannot write " + rel)
	}
	dieAt("after-place")
	if j.stage != nil {
		if err := j.stage(); err != nil {
			rollback("cannot stage the page: " + err.Error())
		}
	}
	if _, err := git("add", "--", rel); err != nil {
		rollback("cannot stage " + rel + ": " + err.Error())
	}
	dieAt("after-add")
	if err := commitPaths(sto.Settings, msg, append([]string{rel}, j.paths...)...); err != nil {
		fmt.Fprintln(std.err, err.Error())
		rollback("the commit was refused")
	}
	dieAt("after-commit")
	s.settled() // the proposal goes before the journal does: a call killed here is finished by the next one
	s.clearJournal()
	return id, rel, notes
}

// replacedTopic is the topic a refile takes its record out of, as the store
// stands before the refile; "" for any other record.
func (sto *Store) replacedTopic(rec *RecordFile) string {
	if rec.Kind != "refile" {
		return ""
	}
	if it := sto.Cat.byID[rec.one["ref"]]; it != nil {
		return shownTopic(it)
	}
	return ""
}

// said prints the lines a write gathered before the command's own line.
func said(notes []string) {
	for _, n := range notes {
		say("%s", n)
	}
}

// pageReminder says that a topic the record names has a page.
func pageReminder(d *draft) {
	cfg := headSettings()
	pages := cfg.Pages
	if !cfg.TopicPageReminder || pages == "" {
		return
	}
	for _, t := range append([]string{d.one["topic"]}, d.many["also"]...) {
		if p := pages + t + ".md"; t != "" && slugOK(t) && exists(p) && plainFile(p) == nil {
			say("Reminder: %s exists; if this record changes what it says, edit it and run topictree checkin %s --why '<one line>'.", p, shellWords([]string{p}))
		}
	}
}

// jobName is the job this write is made by: what TOPICTREE_JOB says, or for a
// kept write run again the job that made it. A name that is not in the
// form of the store's other names refuses the write.
func jobName() string {
	if replay != nil {
		return replay.job
	}
	j := os.Getenv("TOPICTREE_JOB")
	if j != "" && !reSlug.MatchString(j) {
		die("TOPICTREE_JOB: '%s' is not a job's name: %s. Nothing written.", j, nameForm)
	}
	return j
}

// writerSession is the session a write is made by: this call's, or for a kept
// write run again the session that made it.
func writerSession() string {
	if replay != nil {
		return replay.session
	}
	return sessionID()
}

// recordLabel names a new record in a proposal's text: its kind and its keys,
// without what the time of the confirmation decides (the id, the time, the
// path) and what the store folder decides (the host, the session, the job).
func recordLabel(d *draft) string {
	parts := []string{"kind: " + d.Kind}
	if d.Test {
		parts = append(parts, "test: yes")
	}
	var keys []string
	for k := range d.one {
		keys = append(keys, k)
	}
	for k := range d.many {
		if _, both := d.one[k]; !both {
			keys = append(keys, k)
		}
	}
	// the kind's own keys in the order kindKeys lists them, then any other
	order := map[string]int{}
	for i, k := range kindKeys[d.Kind] {
		order[k] = i + 1
	}
	sort.SliceStable(keys, func(a, b int) bool {
		oa, ob := order[keys[a]], order[keys[b]]
		switch {
		case oa != 0 && ob != 0:
			return oa < ob
		case oa != ob:
			return oa != 0
		}
		return keys[a] < keys[b]
	})
	for _, k := range keys {
		switch {
		case len(d.many[k]) > 0:
			parts = append(parts, k+": "+strings.Join(d.many[k], ", "))
		case d.one[k] != "":
			parts = append(parts, k+": "+d.one[k])
		}
	}
	if len(d.clear) > 0 {
		parts = append(parts, "clear: "+strings.Join(d.clear, ", "))
	}
	return strings.Join(parts, ", ")
}
