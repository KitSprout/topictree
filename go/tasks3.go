package main

import (
	"fmt"
	"os"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"topictree/internal/atomicfile"
	"topictree/internal/gitrun"

	"golang.org/x/text/unicode/norm"
)

// Format 3's pages and tasks: add task, add <kind>, entry, update and
// checkbox write on a format-3 store through format 2's page writers, with
// format 3's rules.

// afterClose is the mark of an entry written after its task's close: the
// first words of the entry's title, so that every line form
// that holds {title} keeps reading it.
const afterClose = "(after close)"

// ---- add

// cmdAdd3 is topictree add <kind> on a format-3 store: add task for a task
// page, add <kind> for a page of a store kind.
func cmdAdd3(args []string) {
	const usage = "topictree add task --title '<text>' [--topic <t>] [--also <t>,…] [--detail <d>,…] [--parent <task>] [--date <yyyy>-<mm>-<dd>] [--series <letters>] [--set <key>=<value>]…, or topictree add <kind> [--title '<text>'] [--date <yyyy>-<mm>-<dd>] [--topic <t>] [--also <t>,…] [--detail <d>,…] [--set <key>=<value>]…; the page's text on stdin"
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		die("usage: %s. Nothing written.", usage)
	}
	kind := args[0]
	switch kind {
	case "note":
		noteCmd("topictree add note", args[1:])
		return
	case "decision":
		decideCmd("topictree add decision", args[1:])
		return
	case "todo":
		die("todo records are not part of format 3: a task is topictree add task, a checkbox topictree checkbox <page>. Nothing written.")
	case "progress":
		die("progress records are not part of format 3: a task's progress is an entry, topictree entry <task>, or a state change, topictree update <task> --set state=<s>. Nothing written.")
	}
	// The built-in folder kinds besides task are no add targets.
	switch kind {
	case "record":
		die("record is a built-in folder kind, and records are written by their own kinds: topictree add decision or topictree add note. Nothing written.")
	case "page":
		die("page is a built-in folder kind: a topic page is edited by hand and checked in with topictree checkin <path> --why '<why>'. Nothing written.")
	case "list":
		die("list is a built-in folder kind: a list file's values are added with topictree value add <list file> <value>. Nothing written.")
	case "asset":
		die("asset is a built-in folder kind: a plain file is placed in its folder by hand and checked in with topictree checkin <path>. Nothing written.")
	}
	takes := []string{"--title '<text>'", "--date <yyyy>-<mm>-<dd>", "--topic <t>", "--also <t>,…", "--detail <d>,…", "--set <key>=<value>", "--series <letters>"}
	if kind == "task" {
		takes = append(takes, "--parent <task>")
	}
	o := parseWrite("topictree add "+kind, takes, ", and the page's text on stdin", args[1:])
	noMore(o, 0, usage)
	s := headSettings()
	var rest []setArg
	for _, a := range o.sets {
		switch {
		case a.key == "state" && kind == "task":
			if o.has["--state"] {
				die("--set state is given twice, and a task holds one state. Nothing written.")
			}
			if a.value == "" {
				die("--set state= clears a key, and a new task has nothing to clear: give the state it starts in, or leave it out for %s. Nothing written.", firstOpen(s))
			}
			o.has["--state"], o.val["--state"] = true, a.value
		case kind == "task" && a.key == s.TodoState && s.TodoState != "state":
			die("--set %s: %s holds this store's task state, which is always given as --set state=<s>. Nothing written.", a.key, a.key)
		default:
			rest = append(rest, a)
		}
	}
	o.sets = rest
	text := norm0(optionalText())
	if kind == "task" {
		addPage("task", o, text, true)
		return
	}
	addPage(kind, o, text, false)
}

// ---- entry

// cmdEntry3 is topictree entry <page id> on a format-3 store: an entry on a
// page, a progress entry on a task without a state change, and with
// --after-close an entry on a closed task.
func cmdEntry3(args []string) {
	const usage = "topictree entry <page id> [--section '<heading>'] [--time <hh>:<mm>] [--date <yyyy>-<mm>-<dd>] [--set <key>=<value>]… [--after-close], with text on stdin when the entry line holds {title} (the first line is the title)"
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		die("usage: %s. Nothing written.", usage)
	}
	o := parseWrite("topictree entry", append(append([]string{}, entryOptions...), "--after-close"), ", and optional text on stdin for entries without a title", args[1:])
	noMore(o, 0, usage)
	addEntry(args[0], o, norm0(optionalText()))
}

// ownState says whether a page, as HEAD holds it, is not a task and its kind
// declares a field of its own named state: then --set state= is that field,
// not a task's state (state names the task kind's state field only on a
// task).
func ownState(id string) bool {
	t, err := treeSource("HEAD")
	if err != nil {
		return false
	}
	var sto *Store
	if side := sideAt(t); side != nil {
		sto = side.store(side.named([]string{id})) // the pages that hold the id
	} else {
		sto = loadStore(t)
	}
	if sto.Cat == nil {
		return false
	}
	pg := sto.Cat.pageByID[id]
	if pg == nil {
		if ps := pagesNumbered(sto.Cat, id); len(ps) == 1 {
			pg = ps[0]
		}
	}
	if pg == nil || pg.Kind.Name == sto.Settings.TodoKind {
		return false
	}
	for _, f := range pageFields(pg.Kind, sto.Settings) {
		if f.Name == "state" {
			return true
		}
	}
	return false
}

// hasSet says whether a --set names a key.
func hasSet(o *wopts, key string) bool {
	for _, a := range o.sets {
		if a.key == key {
			return true
		}
	}
	return false
}

// ---- update

const updateEntryUsage = "topictree update <entry id> --set <field>=<value> [--was <old value> | --was-pending]"

const updateUsage = "topictree update <id> [--topic <t>] [--also <t>,…] [--detail <d>,…] [--parent <task>] [--set <key>=<value>]…; a task's state: topictree update <task> --set state=<s> [--set owner=|recheck=|blocked_by=<value>] [--set <entry field>=<value>]… [--section '<heading>'] [--date <yyyy>-<mm>-<dd>] [--time <hh>:<mm>], with the text on stdin; a checkbox's state: topictree update <checkbox id> --set state=<s>; an entry's field: topictree update <entry id> --set <field>=<value> [--was <old value> | --was-pending]; a number taken on the remote: topictree update <task> --renumber"

// cmdUpdate changes a page's fields, a task's state with its entry, a
// checkbox's state, or an entry's field. It can also replace a clashing number.
func cmdUpdate(args []string) {
	st.setup()
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		die("usage: %s. Nothing written.", updateUsage)
	}
	id := args[0]
	takes := []string{"--topic <t>", "--also <t>,…", "--detail <d>,…", "--parent <task>", "--set <key>=<value>", "--section '<heading>'", "--date <yyyy>-<mm>-<dd>", "--time <hh>:<mm>", "--was <old value>", "--was-pending", "--renumber"}
	o := parseWrite("topictree update", takes, ", and a state change's text on stdin", args[1:])
	noMore(o, 0, updateUsage)
	if o.has["--renumber"] {
		if len(o.sets) > 0 || len(o.has) > 1 {
			die("--renumber goes alone: topictree update <task> --renumber. Nothing written.")
		}
		renumber(id)
		return
	}
	if id != pageOfItem(id) {
		updateItem(id, o)
		return
	}
	if o.has["--was"] || o.has["--was-pending"] {
		die("--was and --was-pending go with an entry's field: %s. Nothing written.", updateEntryUsage)
	}
	state, hasState := "", false
	var rest []setArg
	own := false // a store kind's own field named state
	for _, a := range o.sets {
		if a.key == "state" {
			own = ownState(id)
			break
		}
	}
	for _, a := range o.sets {
		if a.key != "state" || own {
			rest = append(rest, a)
			continue
		}
		if hasState {
			die("--set state is given twice, and a task holds one state. Nothing written.")
		}
		state, hasState = a.value, true
	}
	o.sets = rest
	if hasState {
		if state == "" {
			die("--set state= would clear the state, and a task always holds one: give the state it moves to. Nothing written.")
		}
		for _, x := range []string{"--topic", "--also", "--detail", "--parent"} {
			if o.has[x] {
				die("%s does not go with a state change, which writes the entry and the state: change it with a second topictree update %s %s <value>. Nothing written.", x, id, x)
			}
		}
		// the text is required on a task (checked once the remote is taken in,
		// where the page's kind is known)
		text := norm0(optionalText())
		o.val["--state"], o.has["--state"] = state, true
		addEntry(id, o, text)
		return
	}
	for _, x := range []string{"--section", "--date", "--time"} {
		if o.has[x] {
			die("%s goes with a state change (--set state=<s>), whose entry it places. Nothing written.", x)
		}
	}
	if strings.TrimSpace(optionalText()) != "" {
		die("a text goes with a state change (--set state=<s>); an entry without one is added with topictree entry %s. Nothing written.", id)
	}
	var keys []string
	given := map[string][]string{}
	cleared := map[string]bool{}
	add := func(k string, vs []string) {
		if !contains(keys, k) {
			keys = append(keys, k)
		}
		if len(vs) == 0 {
			cleared[k] = true
		}
		for _, v := range vs {
			if !contains(given[k], v) {
				given[k] = append(given[k], v)
			}
		}
	}
	for _, opt := range []string{"--topic", "--also", "--detail", "--parent"} {
		if o.has[opt] {
			v := strings.TrimSpace(o.val[opt])
			switch {
			case opt == "--topic" && strings.Contains(v, ","):
				die("--topic takes one topic; name the others with --also <t>,<t>. Nothing written.")
			case opt == "--topic" || opt == "--parent":
				if v == "" {
					add(opt[2:], nil)
				} else {
					add(opt[2:], []string{v})
				}
			default:
				add(opt[2:], once(splitList(v)))
			}
		}
	}
	for _, a := range o.sets {
		if strings.ContainsAny(a.value, "\n\r\t") {
			die("%s: a value holds no line break and no tab. Nothing written.", a.key)
		}
		if a.value == "" {
			add(a.key, nil)
		} else {
			add(a.key, []string{a.value})
		}
	}
	for _, k := range keys {
		if cleared[k] && len(given[k]) > 0 {
			die("%s is both given a value and cleared; give it once. Nothing written.", k)
		}
	}
	if len(keys) == 0 {
		die("usage: %s. Nothing written.", updateUsage)
	}
	setFields(id, keys, given, cleared)
}

// ---- checkbox

// cmdCheckbox is topictree checkbox <page id>: an open checkbox at the end of
// a checkbox section of the page.
func cmdCheckbox(args []string) {
	st.setup()
	const usage = "topictree checkbox <page id> [--section '<heading>'], with the checkbox's text, one line, on stdin"
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		die("usage: %s. Nothing written.", usage)
	}
	o := parseWrite("topictree checkbox", []string{"--section '<heading>'"}, ", and its one line on stdin", args[1:])
	noMore(o, 0, usage)
	text := readNFC("checkbox's text (one line)")
	oneLine(text, "checkbox's text")
	addBox(args[0], o.val["--section"], strings.TrimSpace(text))
}

// ---- the number field

// serialOf gives the number field a kind's pages take: the store's serial
// field where it is allowed on the kind; nil when there is none.
func serialOf(s *Settings, k *PageKind) *Field {
	for _, f := range s.Fields {
		if f.Type == "serial" && (f.Kinds == nil || contains(f.Kinds, k.Name)) {
			return f
		}
	}
	return nil
}

// serialField gives the store's serial field, nil when it declares none.
func serialField(s *Settings) *Field {
	for _, f := range s.Fields {
		if f.Type == "serial" {
			return f
		}
	}
	return nil
}

// numberOf gives a page's number, "" when it holds none.
func numberOf(s *Settings, pg *PageFile) string {
	f := serialField(s)
	if f == nil || pg.FM == nil {
		return ""
	}
	if fv := pg.FM.fields[f.Name]; fv != nil && fv.State == "value" {
		return fv.One
	}
	return ""
}

// pickSeries is the series a new task's number comes from: the one --series
// names, else the store's only open one.
func pickSeries(f *Field, o *wopts) *Series {
	var open []string
	for _, sr := range f.Series {
		if !sr.Closed {
			open = append(open, sr.Prefix)
		}
	}
	if v := o.val["--series"]; o.has["--series"] {
		for i := range f.Series {
			if f.Series[i].Prefix == v {
				if f.Series[i].Closed {
					die("--series %s: the series %s is closed and takes no new numbers; the open ones are %s. Nothing written.", v, v, strings.Join(open, ", "))
				}
				return &f.Series[i]
			}
		}
		die("--series %s: the number field %s has no series %s; its open series are %s. Nothing written.", v, f.Name, v, strings.Join(open, ", "))
	}
	switch len(open) {
	case 0:
		die("the number field %s has no open series, so no new task takes a number; open one in %s. Nothing written.", f.Name, settingsFile)
	case 1:
		for i := range f.Series {
			if f.Series[i].Prefix == open[0] {
				return &f.Series[i]
			}
		}
	}
	die("the number field %s has several open series (%s): name one with --series <letters>. Nothing written.", f.Name, strings.Join(open, ", "))
	return nil
}

// nextNumber is a series' highest number in the store plus one: over
// every page and record that holds a value of the field, closed tasks and old
// codes too.
func nextNumber(c *Catalog, f *Field, sr *Series) string {
	return sr.Prefix + strconv.Itoa(c.indexed().highest(f, sr)+1)
}

// pagesNumbered gives the pages that hold a number, as written.
func pagesNumbered(c *Catalog, v string) []*PageFile {
	return c.indexed().numbered(serialField(c.S), v).pages
}

// taskName is how a task is named in a line: its number and id, or its id.
func taskName(s *Settings, pg *PageFile) string {
	if n := numberOf(s, pg); n != "" {
		return n + ", " + pg.ID
	}
	return pg.ID
}

// ---- parent

// parentTask finds the task an option names by id or number: a task page.
func parentTask(sto *Store, v, opt string) *PageFile {
	pg := sto.Cat.pageByID[v]
	if pg == nil {
		if ps := pagesNumbered(sto.Cat, v); len(ps) == 1 {
			pg = ps[0]
		}
	}
	switch {
	case pg == nil:
		die("%s: no task has the id or number %s; topictree find --part page --kind task lists the tasks. Nothing written.", opt, v)
	case pg.Kind.Name != sto.Settings.TodoKind:
		die("%s names a task, and %s is %s page. Nothing written.", opt, v, aKind(pg.Kind.Name))
	}
	return pg
}

// parentOfPage gives the task a task page names as its parent, "" for none.
func parentOfPage(pg *PageFile) string {
	if pg.FM == nil {
		return ""
	}
	return pg.FM.one["parent"]
}

// parentCheck notes a task page whose parent names no task page.
func (c *Catalog) parentCheck() {
	if c.S.TodoKind == "" {
		return
	}
	for _, pg := range c.Pages {
		v := parentOfPage(pg)
		if v == "" || pg.Kind.Name != c.S.TodoKind {
			continue
		}
		if p := c.pageByID[v]; p == nil || p.Kind.Name != c.S.TodoKind {
			pg.FM.add(pg.FM.at("parent"), "page-parent", v)
		}
	}
}

// openChildren gives the open tasks under a task.
func openChildren(sto *Store, pg *PageFile) []*PageFile {
	var out []*PageFile
	for _, x := range sto.Cat.indexed().children(pg.ID) {
		if !isClosed(stateCategory(sto.Settings, x.stateOrFirst(sto.Settings))) {
			out = append(out, x)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// stateOrFirst is a task page's state: as written, else the first open
// state.
func (pg *PageFile) stateOrFirst(s *Settings) string {
	if pg.State != "" {
		return pg.State
	}
	return firstOpen(s)
}

// ---- repeats

// openTwin finds an open task with a new task's topic and title, compared
// without the spaces around them and without letter case.
func openTwin(sto *Store, topic, title string) *PageFile {
	if ts := sto.Cat.indexed().twins(topic, title); len(ts) > 0 {
		return ts[0]
	}
	return nil
}

// ---- an entry's values

// entryKey is what makes two entries one: the date, the title and
// the text with runs of spaces and tabs as one and letter case counted, and
// the values of the line's other placeholders (its fields, a time), whatever
// the line's form.
func entryKey(date string, caps map[string]string, body []string) string {
	norm1 := func(t string) string {
		t = strings.ReplaceAll(strings.ReplaceAll(t, "\r\n", "\n"), "\r", "\n")
		t = norm.NFC.String(t)
		var ls []string
		for _, l := range strings.Split(t, "\n") {
			ls = append(ls, strings.TrimSpace(reBlanks.ReplaceAllString(l, " ")))
		}
		return strings.Trim(strings.Join(ls, "\n"), "\n")
	}
	var others []string
	for k, v := range caps {
		if k != "date" && k != "title" {
			others = append(others, k+"="+norm1(v))
		}
	}
	sort.Strings(others)
	return date + "\x01" + norm1(caps["title"]) + "\x01" + norm1(strings.Join(body, "\n")) + "\x01" + strings.Join(others, "\x02")
}

// entryCounts counts a page's entries by their values.
func entryCounts(pg *PageFile) map[string]int {
	out := map[string]int{}
	for _, it := range pg.items {
		if it.Part == "entry" {
			out[it.key]++
		}
	}
	return out
}

// entryAdded says whether a page holds an entry, without the after-close
// mark, beyond those an earlier version of it held.
func entryAdded(was, is *PageFile) bool {
	plain := func(pg *PageFile) int {
		n := 0
		for _, it := range pg.items {
			if it.Part == "entry" && !it.Invalid && !it.AfterClose {
				n++
			}
		}
		return n
	}
	if plain(is) <= plain(was) {
		return false // an entry changed, or replaced, is no entry added
	}
	had := entryCounts(was)
	for _, it := range is.items {
		if it.Part != "entry" || it.Invalid {
			continue
		}
		if had[it.key] > 0 {
			had[it.key]--
			continue
		}
		if !it.AfterClose {
			return true
		}
	}
	return false
}

// ---- headings

// withHeading gives a page's lines with a section's heading added where it
// belongs: before the first heading that follows it in the kind's template
// and stands on the page, else at the page's end; never inside or after a
// protected section, so before the first one (MAC's note).
func withHeading(base source, pg *PageFile, heading string) []string {
	n := len(pg.Lines)
	for n > 0 && pg.Lines[n-1] == "" {
		n--
	}
	bm := mapBody(pg)
	at := n
	headAt := func(h string) int {
		for i := pg.Body; i < n; i++ {
			if bm.level[i] > 0 && !bm.code[i] && strings.TrimRight(pg.Lines[i], " \t") == h {
				return i
			}
		}
		return -1
	}
	if t := pg.Kind.Template; t != "" {
		if b, err := base.bytes(t); err == nil {
			var after []string
			seen := false
			for _, l := range strings.Split(normalizeText(b), "\n") {
				l = strings.TrimRight(l, " \t")
				switch {
				case l == heading:
					seen = true
				case seen && reHeadLine.MatchString(l):
					after = append(after, l)
				}
			}
			for _, h := range after {
				if i := headAt(h); i >= 0 && i < at {
					at = i
				}
			}
		}
	}
	for _, h := range pg.Kind.Protected {
		if i := headAt(h); i >= 0 && i < at {
			at = i
		}
	}
	var out []string
	out = append(out, pg.Lines[:at]...)
	for len(out) > pg.Body && blank(out[len(out)-1]) {
		out = out[:len(out)-1]
	}
	if len(out) > pg.Body {
		out = append(out, "")
	}
	out = append(out, heading)
	if at < n {
		out = append(out, "")
		out = append(out, pg.Lines[at:n]...)
	}
	return out
}

// hasHeading says whether a page holds a heading line, outside code.
func hasHeading(pg *PageFile, heading string) bool {
	bm := mapBody(pg)
	for i := pg.Body; i < len(pg.Lines); i++ {
		if bm.level[i] > 0 && !bm.code[i] && strings.TrimRight(pg.Lines[i], " \t") == heading {
			return true
		}
	}
	return false
}

// headed gives a page as it stands with a section's heading added when it
// lacks it, and whether the heading was added.
func headed(base source, pg *PageFile, heading string) (*PageFile, bool) {
	if heading == "" || hasHeading(pg, heading) {
		return pg, false
	}
	content := strings.Join(withHeading(base, pg, heading), "\n") + "\n"
	back := parsedPage(base, pg.Path, content)
	if back == nil {
		die("%s would no longer be read as a page with the heading '%s' added. Nothing written.", pg.Path, heading)
	}
	return back, true
}

// outsideEntries refuses a write on a page whose entry lines stand outside
// their section: the write would leave them so.
func outsideEntries(pg *PageFile) {
	for _, p := range pg.FM.Problems {
		switch p.Code {
		case "page-entry-outside":
			die("%s holds entry lines outside their section '%s' (topictree check lists them), and a write there would leave them so: put the heading back above them first. Nothing written.", pg.Path, missingUpper(pg))
		case "page-entry-former":
			die("%s holds entries of the built-in section '%s', outside the task kind's own entry sections (topictree check lists them), and a write there would leave them so: move them under the kind's sections first. Nothing written.", pg.Path, taskEntries.Upper)
		}
	}
}

// sectionEnd is where a format-3 entry section that starts with a heading
// ends: at the next heading of its level or above that is no entry of its
// own, as a Markdown section ends, or at hi. (Format 2's sections run on to
// the next declared one.)
func sectionEnd(pg *PageFile, bm *bodyMap, start *lineTemplate, lo, hi int) int {
	if lo <= 0 || lo > len(pg.Lines) {
		return hi
	}
	level := bm.level[lo-1]
	if level == 0 {
		return hi
	}
	for i := lo; i < hi; i++ {
		if bm.code[i] || bm.level[i] == 0 || bm.level[i] > level {
			continue
		}
		if _, ok := start.matchLine(pg.Lines[i]); ok {
			continue
		}
		return i
	}
	return hi
}

// outsideLines notes the entry lines that stand outside their section:
// where a page lacks the heading of an entry section its kind
// declares, a line of that section's own line form that no present section
// holds is told as one left outside it, after the heading was renamed or
// removed. With the heading present, such a line elsewhere is ordinary text.
// Checkbox lines are not told so: their form is every Markdown checklist's.
func (c *Catalog) outsideLines(pg *PageFile, bm *bodyMap, taken []bool) {
	secs := pg.Kind.Entries
	if pg.Kind.Builtin && !pg.Kind.DefaultEntries {
		// A store that later declares its own section turns the
		// entries of the built-in ## Log into lines outside their section
		own := false
		for _, e := range secs {
			own = own || e.Upper == taskEntries.Upper
		}
		if !own {
			c.formerLines(pg, bm, taken)
		}
	}
	for _, sec := range secs {
		if sec.Upper == "" {
			continue
		}
		up := c.template(sec.Upper)
		present := false
		for i := pg.Body; i < len(pg.Lines); i++ {
			if _, ok := up.matchLine(pg.Lines[i]); ok && !bm.code[i] {
				present = true
				break
			}
		}
		if present {
			continue
		}
		start := c.template(sec.Start)
		for i := pg.Body; i < len(pg.Lines); i++ {
			if taken[i] || bm.code[i] || bm.guarded[i] {
				continue
			}
			bare := pg.Lines[i]
			if reListItem.MatchString(bare) {
				bare, _ = cutAnchor(bare)
			}
			if _, ok := start.matchLine(bare); ok {
				pg.FM.add(i+1, "page-entry-outside", pg.Lines[i], fixed(sec.Upper))
			}
		}
	}
}

// formerLines notes the lines of the built-in default section on a task page
// whose kind now declares its own entry sections.
func (c *Catalog) formerLines(pg *PageFile, bm *bodyMap, taken []bool) {
	up, start := c.template(taskEntries.Upper), c.template(taskEntries.Start)
	in := false
	level := 0
	for i := pg.Body; i < len(pg.Lines); i++ {
		l := pg.Lines[i]
		if bm.code[i] {
			continue
		}
		if bm.level[i] > 0 {
			if _, ok := up.matchLine(l); ok {
				in, level = true, bm.level[i]
				continue
			}
			if in && bm.level[i] <= level {
				in = false
			}
		}
		if !in || taken[i] || bm.guarded[i] {
			continue
		}
		bare := l
		if reListItem.MatchString(bare) {
			bare, _ = cutAnchor(bare)
		}
		if _, ok := start.matchLine(bare); ok {
			pg.FM.add(i+1, "page-entry-former", l, fixed(taskEntries.Upper))
		}
	}
}

// ---- a close by hand

// closedByHand says whether a closed task's close left out its closing entry:
// the newest commit that changed it from an open state to a closed one,
// followed by its id through renames, added no entry, and no entry without the
// after-close mark was added since.
func closedByHand(sto *Store, pg *PageFile) bool {
	s := sto.Settings
	if s.Tasks == "" {
		return false
	}
	out, err := git("log", "--format=%H", "--no-renames", "HEAD", "--", strings.TrimSuffix(s.Tasks, "/"))
	if err != nil || out == "" {
		return false
	}
	for _, c := range strings.Fields(out) {
		after := pageByIDAt(c, pg.ID, s.Tasks)
		before := pageByIDAt(c+"^", pg.ID, s.Tasks)
		if after == nil || before == nil {
			continue
		}
		if !isClosed(stateCategory(s, after.stateOrFirst(s))) || isClosed(stateCategory(s, before.stateOrFirst(s))) {
			continue
		}
		return !entryAdded(before, after) && !entryAdded(after, pg)
	}
	return false
}

// pageByIDAt reads the page of an id as a commit holds it in a folder, nil
// when it holds none.
func pageByIDAt(rev, id, folder string) *PageFile {
	t, err := treeSource(rev)
	if err != nil {
		return nil
	}
	names, err := git("ls-tree", "-r", "--name-only", "-z", rev, "--", strings.TrimSuffix(folder, "/"))
	if err != nil {
		return nil
	}
	for _, p := range strings.Split(names, "\x00") {
		if p == "" || !strings.HasSuffix(p, ".md") {
			continue
		}
		b, err := t.bytes(p)
		if err != nil || !strings.Contains(string(b), id) {
			continue
		}
		if pg := parsedPage(t, p, string(b)); pg != nil && pg.ID == id {
			return pg
		}
	}
	return nil
}

// touches says whether a commit changed a page: it adds it, renames it or
// changes its content (was is its path in the parent, "" when absent).
func touches(cm, at, was string) bool {
	if was == "" || was != at {
		return true
	}
	a, _ := git("rev-parse", "-q", "--verify", cm+":"+at)
	b, _ := git("rev-parse", "-q", "--verify", cm+"^:"+was)
	return a != b
}

// pagePathAt is the path of the page of an id in a commit, looked for in the
// top folder of where the page is now; "" when the commit holds none.
func pagePathAt(rev, id, now string) string {
	folder, _, _ := strings.Cut(now, "/")
	if pg := pageByIDAt(rev, id, folder+"/"); pg != nil {
		return pg.Path
	}
	return ""
}

// markedAfterClose says whether an entry carries the after-close mark.
func markedAfterClose(it *Item) bool { return it.AfterClose }

// missingUpper gives the first entry section's heading a page lacks, "" when
// it lacks none.
func missingUpper(pg *PageFile) string {
	for _, e := range pg.Kind.Entries {
		if e.Upper != "" && !hasHeading(pg, e.Upper) {
			return e.Upper
		}
	}
	return ""
}

// closingEntry gives a closed task's closing entry: its last entry without the
// after-close mark; nil for an open task or one without.
func closingEntry(s *Settings, pg *PageFile) *Item {
	if pg.Kind.Name != s.TodoKind || !isClosed(stateCategory(s, pg.stateOrFirst(s))) {
		return nil
	}
	var last *Item
	for _, it := range pg.items {
		if it.Part == "entry" && !markedAfterClose(it) {
			last = it
		}
	}
	return last
}

var _ = fmt.Sprintf

// ---- a number taken on the remote, a repeated task

// numberClash is a page of this store folder that the remote's head lacks
// whose number a page or a record of the remote holds too, or (twin) a task
// of this store folder, not on the remote, that repeats an open task of the
// remote by its topic and title. pushed: the page was pushed before (another
// machine removed it and gave its number again).
type numberClash struct {
	value              string
	ours, oursPath     string // the store folder's page
	theirs, theirsPath string // the remote's page or record
	twin, pushed       bool
}

// usableSettings gives the topictree.yaml of a commit where its settings are
// format 3 and usable, else that of the newest commit before it, on its first
// parents, that changed the file and holds usable ones; nil for none.
func usableSettings(rev string) []byte {
	usable := func(c string) []byte {
		t, err := treeSource(c)
		if err != nil {
			return nil
		}
		b, err := t.bytes(settingsFile)
		if err != nil {
			return nil
		}
		if settingsTrouble(settingsAt(t)) != "" {
			return nil
		}
		return b
	}
	if b := usable(rev); b != nil {
		return b
	}
	line, _ := git("log", "--first-parent", "--format=%H", rev, "--", settingsFile)
	for _, c := range strings.Fields(line) {
		if b := usable(c); b != nil {
			return b
		}
	}
	return nil
}

// storeAt reads a commit as a store under the settings given (the store
// folder's newest usable ones), so that numbers are read where a commit of
// the remote broke topictree.yaml.
func storeAt(rev string, settings []byte) *Store {
	t, err := treeSource(rev)
	if err != nil {
		return nil
	}
	if settings == nil {
		return loadStore(t)
	}
	return loadStore(&overSource{base: t, put: map[string][]byte{settingsFile: settings}, gone: map[string]bool{}})
}

// numberHolders gives the pages and records of a store that hold a value of
// its number field, pages first: id and path.
func numberHolders(sto *Store, v string) [][2]string {
	var out [][2]string
	if sto == nil || sto.Cat == nil {
		return out
	}
	held := sto.Cat.indexed().numbered(serialField(sto.Settings), v)
	for _, pg := range held.pages {
		out = append(out, [2]string{pg.ID, pg.FM.Path})
	}
	for _, r := range held.records {
		out = append(out, [2]string{r.ID, r.Path})
	}
	return out
}

// numberOfID gives the number a store holds for an id, "" for none, and
// whether it holds the id.
func numberOfID(sto *Store, id string) (string, bool) {
	if sto == nil || sto.Cat == nil {
		return "", false
	}
	if pg := sto.Cat.pageByID[id]; pg != nil {
		return numberOf(sto.Settings, pg), true
	}
	if r := sto.Cat.ByID[id]; r != nil {
		if f := serialField(sto.Settings); f != nil {
			if fv := r.fields[f.Name]; fv != nil && fv.State == "value" {
				return fv.One, true
			}
		}
		return "", true
	}
	return "", false
}

// findClashes gives, in path order, the clashes between the store folder's
// head and the remote's: a number a page the remote lacks holds that a page
// or record of the remote holds as well, unless this folder's commits took
// it from that holder; and an open task the remote lacks that repeats an
// open task of the remote. It reads nothing more when the folder's commits
// not yet pushed add no line of the number field and no task.
func findClashes(remote string) []*numberClash {
	head, err := git("rev-parse", "HEAD")
	if err != nil {
		return nil
	}
	r, err := git("rev-parse", "-q", "--verify", remote)
	if err != nil || r == "" || r == head {
		return nil
	}
	settings := usableSettings(head)
	if settings == nil {
		return nil
	}
	set := settingsAt(&overSource{base: noSource{}, put: map[string][]byte{settingsFile: settings}, gone: map[string]bool{}})
	f := serialField(set)
	mb, _ := git("merge-base", r, head)
	if mb == "" {
		return nil
	}
	diff, _ := git("diff", "-U0", "--no-color", "--no-renames", mb, head)
	gate := false
	for _, l := range strings.Split(diff, "\n") {
		if (f != nil && strings.HasPrefix(l, "+"+f.Name+":")) || (set.Tasks != "" && strings.HasPrefix(l, "+++ b/"+set.Tasks)) {
			gate = true
			break
		}
	}
	if !gate {
		return nil
	}
	hs, rs, bs := storeAt(head, settings), storeAt(r, settings), storeAt(mb, settings)
	if hs == nil || rs == nil || hs.Cat == nil || rs.Cat == nil {
		return nil
	}
	// a holder of the remote whose number this folder's commits took away
	gone := func(id, n string) bool {
		inBase, was := numberOfID(bs, id)
		inHead, here := numberOfID(hs, id)
		return was && inBase == n && (!here || inHead != n)
	}
	rl := rs.Cat.indexed()
	pushed := func(id string) bool {
		first, _ := git("log", "--format=%H", "--reverse", "-G", `^id:[[:space:]]*['"]?`+regexp.QuoteMeta(id)+`['"]?[[:space:]]*$`, head)
		c := strings.Fields(first)
		return len(c) > 0 && gitOK("merge-base", "--is-ancestor", c[0], r)
	}
	var out []*numberClash
	for _, pg := range hs.Cat.Pages {
		if pg.ID == "" || rl.holders(pg.ID).keeper() != nil {
			continue
		}
		if n := numberOf(hs.Settings, pg); n != "" {
			for _, o := range numberHolders(rs, n) {
				if o[0] != pg.ID && !gone(o[0], n) {
					out = append(out, &numberClash{value: n, ours: pg.ID, oursPath: pg.Path, theirs: o[0], theirsPath: o[1], pushed: pushed(pg.ID)})
					break
				}
			}
		}
		if pg.Kind.Name != hs.Settings.TodoKind || isClosed(stateCategory(hs.Settings, pg.stateOrFirst(hs.Settings))) {
			continue
		}
		same := func(a, b string) bool { return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) }
		for _, o := range rl.twins(pageTopicName(pg), pg.Title) {
			if o.ID == pg.ID {
				continue
			}
			if now := hs.Cat.pageByID[o.ID]; now != nil && isClosed(stateCategory(hs.Settings, now.stateOrFirst(hs.Settings))) {
				continue // closed in this folder
			}
			// only the task this call added, against the store it was added to: a
			// repeat that arrived after the add; an earlier one add refused
			if pg.ID != allocated.id || allocated.base == "" {
				break
			}
			if bs := storeAt(allocated.base, settings); bs != nil && bs.Cat != nil {
				// a repeat that stood when the task was added was refused then
				if b := bs.Cat.pageByID[o.ID]; b != nil && same(pageTopicName(b), pageTopicName(pg)) && same(b.Title, pg.Title) && !isClosed(stateCategory(bs.Settings, b.stateOrFirst(bs.Settings))) {
					continue
				}
			}
			out = append(out, &numberClash{ours: pg.ID, oursPath: pg.Path, theirs: o.ID, theirsPath: o.Path, twin: true, pushed: pushed(pg.ID)})
			break
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].oursPath < out[j].oursPath })
	return out
}

// pageTopicName is a page's topic as written or read.
func pageTopicName(pg *PageFile) string {
	if pg.place != nil && pg.place.topic != nil {
		return pg.place.topic.Name
	}
	if pg.FM != nil {
		return pg.FM.one["topic"]
	}
	return ""
}

// findClash gives the first clash, nil when there is none.
func findClash(remote string) *numberClash {
	if cs := findClashes(remote); len(cs) > 0 {
		return cs[0]
	}
	return nil
}

// clashOf gives the number clash of one page, nil when it has none.
func clashOf(remote, id string) *numberClash {
	for _, c := range findClashes(remote) {
		if c.ours == id && !c.twin {
			return c
		}
	}
	return nil
}

// text is what a write that stops on a clash says.
func (c *numberClash) text(s *Settings) string {
	switch {
	case c.twin:
		closed := firstOf(s, "closed-cancelled")
		if closed == "" {
			closed = firstOf(s, "closed-done")
		}
		return fmt.Sprintf("%s (%s), which this store folder added and has not pushed, has the topic and title of the open task %s (%s) that the remote holds, and a second open task is not added. Close this store folder's one: topictree update %s --set state=%s, with a text that names %s",
			c.ours, c.oursPath, c.theirs, c.theirsPath, c.ours, closed, c.theirs)
	case c.pushed:
		return fmt.Sprintf("the number %s of %s (%s), which the remote held before, is now held on the remote by %s (%s): the remote gave the number again, and this store folder's task keeps it. Tell the user",
			c.value, c.ours, c.oursPath, c.theirs, c.theirsPath)
	}
	return fmt.Sprintf("the number %s of %s (%s), which this store folder added and has not pushed, is taken on the remote by %s (%s). Give this store folder's task another number: topictree update %s --renumber; then tell whoever saw %s for it",
		c.value, c.ours, c.oursPath, c.theirs, c.theirsPath, c.ours, c.value)
}

// allocated is the page this call gave a number and the commit that added
// it, for the push's check: a number the remote took while this call wrote is
// given anew, and a repeat of an open task that arrived meanwhile withdraws
// the write, since nobody has seen either yet.
var allocated struct{ id, number, commit, base string }

// renumbered is the number this call gave anew, for the lines it prints:
// the number and path first printed, and the present ones.
var renumbered struct{ from, to, fromPath, toPath string }

// nextFree gives the first number of a page's series after the highest the
// two stores hold that no page or record holds and whose file name, where the
// kind's path holds the number, no file of either side holds, letter case
// aside; and that file's path.
func nextFree(hs, rs *Store, c *numberClash, revs ...string) (string, string, error) {
	f := serialField(hs.Settings)
	pg := hs.Cat.pageByID[c.ours]
	if f == nil || pg == nil {
		return "", "", fmt.Errorf("the task %s is not read as a page", c.ours)
	}
	sr := seriesOf(f, c.value)
	if sr == nil {
		return "", "", fmt.Errorf("%s belongs to no series of %s", c.value, f.Name)
	}
	if sr.Closed {
		return "", "", fmt.Errorf("the series %s is closed now and takes no new numbers, so %s gets none by command: the user gives it another by hand in their own commit", sr.Prefix, c.ours)
	}
	taken := func(v string) bool { return len(numberHolders(hs, v)) > 0 || len(numberHolders(rs, v)) > 0 }
	high := hs.Cat.indexed().highest(f, sr)
	if rs.Cat != nil {
		high = max(high, rs.Cat.indexed().highest(f, sr))
	}
	from := c.oursPath
	// the path made again from the kind's pattern, the page's date and title
	// and the new number; where the page's own path is not what the pattern
	// makes of them, the file keeps its name
	date := pg.pathDate
	if date == "" {
		date = pg.Date
	}
	remade := func(v string) string { return pagePath(pg.Kind, date, pg.Title, map[string]string{f.Name: v}) }
	pathOf := func(v string) string {
		if !uses(pg.Kind.Path, f.Name) || remade(c.value) != from {
			return from
		}
		return remade(v)
	}
	var files []string
	for _, t := range revs {
		if out, err := git("ls-tree", "-r", "--name-only", "-z", t); err == nil {
			files = append(files, strings.Split(out, "\x00")...)
		}
	}
	occupied := func(p string) bool {
		for _, x := range files {
			if x != "" && strings.EqualFold(x, p) {
				return true
			}
		}
		return false
	}
	for n := high + 1; ; n++ {
		to := sr.Prefix + strconv.Itoa(n)
		if p := pathOf(to); !taken(to) && (p == from || !occupied(p)) {
			return to, p, nil
		}
	}
}

// withNumber gives a page's text with its number field's value changed, the
// way update writes a key, and checks that it reads back so.
func withNumber(base source, p, raw string, set *Settings, to string) (string, error) {
	f := serialField(set)
	if f == nil {
		return "", fmt.Errorf("the store declares no number field")
	}
	content, why := rewriteKeys(base, p, raw, []keyChange{{key: f.Name, values: []string{to}}}, "update")
	if why != "" {
		return "", fmt.Errorf("%s", why)
	}
	return content, nil
}

// editTree gives a tree with a page's file replaced: removed from one path,
// written at another with a mode; with content nil only removed.
func (s *State) editTree(tree, from, to string, content []byte, mode string) (string, error) {
	idx := s.tt("renumber-index")
	defer os.Remove(idx)
	env := []string{"GIT_INDEX_FILE=" + idx}
	steps := [][]string{{"read-tree", tree}, {"update-index", "--force-remove", "--", from}}
	if content != nil {
		steps = append(steps, []string{"update-index", "--add", "--cacheinfo", mode + "," + storeBlob(content) + "," + to})
	}
	for _, step := range steps {
		if _, errOut, err := gitCmdEnv(0, nil, env, step...); err != nil {
			return "", fmt.Errorf("%s", gitrun.FirstLine(errOut, err))
		}
	}
	out, errOut, err := gitCmdEnv(0, nil, env, "write-tree")
	if err != nil {
		return "", fmt.Errorf("%s", gitrun.FirstLine(errOut, err))
	}
	return strings.TrimSpace(out), nil
}

// modeOf is a file's mode in a tree, 100644 when it cannot be read.
func modeOf(rev, p string) string {
	if ls, err := git("ls-tree", rev, "--", p); err == nil {
		if m, _, ok := strings.Cut(ls, " "); ok && m != "" {
			return m
		}
	}
	return "100644"
}

// again writes a commit again with another tree, parents and title, keeping
// its author, its committer and their dates.
func again(c, tree string, parents []string, from, to string) (string, error) {
	msg, err := rawMessage(c)
	if err != nil {
		return "", err
	}
	if title, rest, ok := strings.Cut(msg, "\n"); ok && from != "" && strings.Contains(title, from+" ") {
		msg = strings.Replace(title, from+" ", to+" ", 1) + "\n" + rest
	}
	who, _ := git("log", "-1", "--format=%an%x00%ae%x00%ad%x00%cn%x00%ce%x00%cd", "--date=raw", c)
	w := strings.Split(who, "\x00")
	if len(w) < 6 {
		return "", fmt.Errorf("cannot read commit %s", short(c, 7))
	}
	return commitTree(tree, parents, msg, []string{"GIT_AUTHOR_NAME=" + w[0], "GIT_AUTHOR_EMAIL=" + w[1], "GIT_AUTHOR_DATE=" + w[2], "GIT_COMMITTER_NAME=" + w[3], "GIT_COMMITTER_EMAIL=" + w[4], "GIT_COMMITTER_DATE=" + w[5]})
}

// replaceOwn writes again the commit this call made, which added its new
// page, with the page numbered anew (to and toPath), or without it (to ""):
// the commit itself where it is the head, its copy where the combination
// re-applied it, or the commit and the merge this call's combination made on
// it. Nobody has seen either. The branch moves only from the head read
// first; the index and the files of the page follow, through the mark.
func (s *State) replaceOwn(fromPath, from, to, toPath string, content []byte) error {
	head, err := git("rev-parse", "HEAD")
	if err != nil {
		return err
	}
	own := allocated.commit
	parentsOf := func(c string) []string {
		pl, _ := git("rev-list", "--parents", "-n", "1", c)
		return strings.Fields(pl)[1:]
	}
	treeOf := func(c string) string { t, _ := git("rev-parse", c+"^{tree}"); return t }
	edit := func(c string) (string, error) {
		if content == nil {
			return s.editTree(treeOf(c), fromPath, "", nil, "")
		}
		return s.editTree(treeOf(c), fromPath, toPath, content, modeOf(c, fromPath))
	}
	var next, nextOwn string // the new head, and the commit in it that adds the page
	hp := parentsOf(head)
	switch {
	case head == own || (len(hp) == 1 && addsPath(head, fromPath) && sameChange(head, own)):
		// the commit at the head (re-applied there or not)
		if content == nil {
			next = hp[0]
			break
		}
		t, err := edit(head)
		if err != nil {
			return err
		}
		if next, err = again(head, t, hp, from, to); err != nil {
			return err
		}
		nextOwn = next
	case len(hp) == 2 && mergesOn(head, own, s.remoteRef()):
		// the merges this call's combinations made on it: the commit written
		// again, then one merge with the remote's head
		hp = []string{own, s.remoteRef()}
		if r, err := git("rev-parse", s.remoteRef()); err == nil {
			hp[1] = r
		}
		op := parentsOf(own)
		base := op[0]
		if content != nil {
			t, err := edit(own)
			if err != nil {
				return err
			}
			if base, err = again(own, t, op, from, to); err != nil {
				return err
			}
			nextOwn = base
		}
		if gitOK("merge-base", "--is-ancestor", base, hp[1]) {
			next = hp[1]
			break
		}
		tree, conflict, err := mergeTree(base, hp[1])
		if err != nil {
			return err
		}
		if len(conflict) > 0 {
			next = base // the combination is made again on the next attempt
			break
		}
		if next, err = again(head, tree, []string{base, hp[1]}, "", ""); err != nil {
			return err
		}
	default:
		return fmt.Errorf("the store folder's head is not the commit this call made")
	}
	var mark strings.Builder
	mark.WriteString("confirmed\t\n")
	paths := once([]string{fromPath, toPath})
	if toPath == "" {
		paths = []string{fromPath}
	}
	changed, _ := git("diff", "--name-only", "--no-renames", "-z", head, next)
	for _, p := range strings.Split(changed, "\x00") {
		if p != "" && !contains(paths, p) {
			paths = append(paths, p)
		}
	}
	for _, p := range paths {
		stood := "-"
		if b, err := git("rev-parse", "-q", "--verify", head+":"+p); err == nil && b != "" {
			stood = b
		}
		mark.WriteString(p + "\t" + stood + "\n")
	}
	if err := atomicfile.Write(s.tt("files"), []byte(mark.String()), 0o644); err != nil {
		return fmt.Errorf("cannot write in the store folder's git folder: %v", err)
	}
	if _, err := git("update-ref", "-m", "topictree: this call's own commit written again", s.headRef(), next, head); err != nil {
		_ = os.Remove(s.tt("files"))
		return fmt.Errorf("the store folder's branch moved meanwhile")
	}
	if _, err := git(append([]string{"reset", "-q", next, "--"}, paths...)...); err != nil {
		say("warning: the store folder's index could not follow (%v); git -C %s reset -q -- %s brings it to the commit. Tell the user.", err, shellWords([]string{s.copy}), shellWords(paths))
	}
	s.placeFiles()
	allocated.commit = nextOwn
	return nil
}

// mergesOn says whether a head stands on a commit through merges only, each
// with a parent of the remote's (what this call's combinations made).
func mergesOn(head, own, remote string) bool {
	c := head
	for n := 0; n < 10; n++ {
		if c == own {
			return n > 0
		}
		pl, _ := git("rev-list", "--parents", "-n", "1", c)
		ps := strings.Fields(pl)
		if len(ps) != 3 || !gitOK("merge-base", "--is-ancestor", ps[2], remote) {
			return false
		}
		c = ps[1]
	}
	return false
}

// addsPath says whether a commit adds a file.
func addsPath(c, p string) bool {
	out, _ := git("diff-tree", "--no-commit-id", "--name-status", "--no-renames", "-r", c+"^", c, "--", p)
	return strings.HasPrefix(strings.TrimSpace(out), "A")
}

// sameChange says whether a commit is a copy of another, as a combination
// re-applies it: one title, one author, and the same files changed.
func sameChange(a, b string) bool {
	of := func(c string) string {
		who, _ := git("log", "-1", "--format=%s%x00%ae", c)
		files, _ := git("diff-tree", "--no-commit-id", "--name-only", "--no-renames", "-r", c+"^", c)
		return who + "\x00" + files
	}
	x := of(a)
	return x != "\x00" && x == of(b)
}

// autoRenumber deals with what the remote's commits brought against this
// call's new page just before the push: a number taken is given anew; a
// repeated open task withdraws the write. It says whether the push may be
// tried again.
func (s *State) autoRenumber() bool {
	if allocated.id == "" || allocated.commit == "" {
		return false
	}
	var c *numberClash
	for _, x := range findClashes(s.remoteRef()) {
		if x.ours == allocated.id {
			c = x
			break
		}
	}
	if c == nil {
		return false
	}
	head, _ := git("rev-parse", "HEAD")
	settings := usableSettings(head)
	hs, rs := storeAt(head, settings), storeAt(s.remoteRef(), settings)
	if hs == nil || rs == nil || hs.Cat == nil || hs.Cat.pageByID[c.ours] == nil {
		return false
	}
	if c.twin {
		if err := s.replaceOwn(c.oursPath, "", "", "", nil); err != nil {
			return false
		}
		die("%s (%s), an open task of the remote, holds this topic and title since just before the push, and a second open task is not added: the write is withdrawn. Nothing written.", c.theirs, c.theirsPath)
	}
	to, toPath, err := nextFree(hs, rs, c, head, s.remoteRef())
	if err != nil {
		return false
	}
	if toPath != c.oursPath {
		// the renamed file goes by its own route: a proposal or a refusal is not
		// made here, so the push stops and --renumber goes by the write path
		if r, _ := hs.Settings.pathRoute(toPath, true); r != "main" {
			return false
		}
	}
	raw, _, err := gitCmd(0, nil, "cat-file", "-p", head+":"+c.oursPath)
	if err != nil {
		return false
	}
	t, _ := treeSource(head)
	var base source = t
	if settings != nil {
		base = &overSource{base: t, put: map[string][]byte{settingsFile: settings}, gone: map[string]bool{}}
	}
	content, err := withNumber(base, c.oursPath, raw, hs.Settings, to)
	if err != nil {
		return false
	}
	if err := s.replaceOwn(c.oursPath, c.value, to, toPath, []byte(content)); err != nil {
		return false
	}
	if renumbered.from == "" {
		renumbered.from, renumbered.fromPath = c.value, c.oursPath
	}
	renumbered.to, renumbered.toPath, allocated.number = to, toPath, to
	say("note: %s was taken on the remote just before the push; the task is %s instead.", c.value, to)
	return true
}

// renumber is topictree update <task> --renumber: the page this store folder
// added and has not pushed, whose number the remote took, gets the next free
// number of its series in a commit of its own on the head, so that the push
// goes through; whoever saw the old number is to be told. A store that
// re-applies its commits (sync: rebase) cannot pass a clash so: the commit
// that added the page still carries the number when it is re-applied. Where
// its unpushed commits hold a merge, it goes as in the other stores.
func renumber(id string) {
	s := st
	s.needHost()
	jobName()
	s.prepareWrite() // the lock, the repair of an interrupted call, the remote taken in
	rebase := false
	if mode, _ := syncMode(headSettings()); mode == "rebase" {
		// commits that hold a merge are not made again: the remote is merged
		merges, err := git("rev-list", "--merges", s.remoteRef()+"..HEAD")
		rebase = err != nil || merges == ""
	}
	ht, err := treeSource("HEAD")
	if err != nil {
		die("the store folder has no commit. Nothing written.")
	}
	pg := pageNamed(loadStore(ht), id)
	c := clashOf(s.remoteRef(), pg.ID)
	if c == nil {
		die("--renumber gives another number to a task this store folder added and has not pushed, whose number the remote took in the meantime; %s's number is no such clash. Nothing written.", id)
	}
	if c.pushed {
		die("%s was pushed before, so its number has been seen and it keeps it: %s. Nothing written.", id, c.text(headSettings()))
	}
	var to, toPath string
	if rebase {
		// A store that re-applies its commits checks each one before the push:
		// the unpushed commits are made again with the new number, from the
		// one that added the task on.
		to, toPath, err = s.renumberHistory(c)
	} else {
		to, toPath, err = s.renumberCommit(c)
	}
	if err != nil {
		die("%v. Nothing written.", err)
	}
	// the combination stopped on the clash: it is made again on the new number
	if !s.autoSyncOff() {
		s.syncStopped = !s.syncIn()
	}
	s.finish(fmt.Sprintf("Renumbered %s (%s) from %s to %s: %s was printed when the task was added, so tell whoever saw it that the task is %s now", c.ours, toPath, c.value, to, c.value, to))
}

// expectHead is the head a commit of renumber's must be made on: a commit
// made meanwhile stops it (commitOnHead).
var expectHead string

// renumberCommit gives the clashing page the next free number in a commit of
// its own on the store folder's head, its file renamed where the kind's path
// holds the number, never over a change git does not hold. It gives the new
// number and the page's path; an error says why nothing was changed.
func (s *State) renumberCommit(c *numberClash) (string, string, error) {
	head, err := git("rev-parse", "HEAD")
	if err != nil {
		return "", "", err
	}
	remote := s.remoteRef()
	settings := usableSettings(head)
	hs, rs := storeAt(head, settings), storeAt(remote, settings)
	if hs == nil || rs == nil || hs.Cat == nil || hs.Cat.pageByID[c.ours] == nil {
		return "", "", fmt.Errorf("the task %s is not read as a page", c.ours)
	}
	pg := hs.Cat.pageByID[c.ours]
	to, toPath, err := nextFree(hs, rs, c, head, remote)
	if err != nil {
		return "", "", err
	}
	fromPath := c.oursPath
	for _, p := range once([]string{fromPath, toPath}) {
		if out, _ := git("status", "--porcelain", "--untracked-files=all", "--", p); strings.TrimSpace(out) != "" {
			if why := st.waitsAdvice(p); why != "" {
				return "", "", fmt.Errorf("%s", why)
			}
			return "", "", fmt.Errorf("%s holds a change that is not committed, and topictree does not write over it: when the change is this session's own, check it in first (topictree checkin <path>, a topic page with --why); otherwise tell the user", p)
		}
	}
	raw, _, err := gitCmd(0, nil, "cat-file", "-p", head+":"+fromPath)
	if err != nil {
		return "", "", err
	}
	t, _ := treeSource(head)
	var base source = t
	if settings != nil {
		base = &overSource{base: t, put: map[string][]byte{settingsFile: settings}, gone: map[string]bool{}}
	}
	content, err := withNumber(base, fromPath, raw, hs.Settings, to)
	if err != nil {
		return "", "", err
	}
	blobs := map[string]string{toPath: storeBlob([]byte(content))}
	if toPath != fromPath {
		blobs[fromPath] = ""
	}
	word, topics := pageTopic(pg)
	title := "renumber " + pg.Kind.Name + word + ": " + c.value + " to " + to + " " + summary(pg.Title)
	var mark strings.Builder
	mark.WriteString("confirmed\t\n")
	for _, p := range once([]string{fromPath, toPath}) {
		stood := "-"
		if b, err := git("rev-parse", "-q", "--verify", head+":"+p); err == nil && b != "" {
			stood = b
		}
		mark.WriteString(p + "\t" + stood + "\n")
	}
	if err := atomicfile.Write(s.tt("files"), []byte(mark.String()), 0o644); err != nil {
		return "", "", fmt.Errorf("cannot write in the store folder's git folder: %v", err)
	}
	expectHead = head
	// a page is a plain file, as every write commits it (the plain-file rule)
	err = commitOnHead(hs.Settings, fileMessageBody(title, "", "update", nil, topics, hs.Settings), blobs)
	expectHead = ""
	if err != nil {
		_ = os.Remove(s.tt("files"))
		return "", "", fmt.Errorf("the commit was refused: %v", err)
	}
	s.placeFiles()
	o := fileOp{path: fromPath, op: "change", old: []byte(raw), new: []byte(content)}
	if toPath != fromPath {
		o.op, o.to = "rename", toPath
	}
	say("%s", (&built{ops: []fileOp{o}}).diff())
	return to, toPath, nil
}

// renumberHistory gives the clashing page the next free number in a store
// that re-applies its commits (sync: rebase): the store folder's unpushed
// commits, none of them a merge, are made again in order, each with the page
// carrying the new number (its file renamed where the kind's path holds the
// number), keeping their authors, dates and messages, as a re-apply does;
// nothing pushed changes. It gives the new number and the page's path; an
// error says why nothing was changed.
func (s *State) renumberHistory(c *numberClash) (string, string, error) {
	head, err := git("rev-parse", "HEAD")
	if err != nil {
		return "", "", err
	}
	remote := s.remoteRef()
	settings := usableSettings(head)
	hs, rs := storeAt(head, settings), storeAt(remote, settings)
	if hs == nil || rs == nil || hs.Cat == nil || hs.Cat.pageByID[c.ours] == nil {
		return "", "", fmt.Errorf("the task %s is not read as a page", c.ours)
	}
	to, toPath, err := nextFree(hs, rs, c, head, remote)
	if err != nil {
		return "", "", err
	}
	fromPath := c.oursPath
	for _, p := range once([]string{fromPath, toPath}) {
		if out, _ := git("status", "--porcelain", "--untracked-files=all", "--", p); strings.TrimSpace(out) != "" {
			if why := st.waitsAdvice(p); why != "" {
				return "", "", fmt.Errorf("%s", why)
			}
			return "", "", fmt.Errorf("%s holds a change that is not committed, and topictree does not write over it: when the change is this session's own, check it in first (topictree checkin <path>, a topic page with --why); otherwise tell the user", p)
		}
	}
	mb, err := git("merge-base", remote, head)
	if err != nil || mb == "" {
		return "", "", fmt.Errorf("this store folder's history and the remote's share no commit")
	}
	if m, _ := git("rev-list", "--merges", mb+".."+head); m != "" {
		return "", "", fmt.Errorf("this store folder's unpushed commits hold a merge, so they are not made again; the clash is the user's to handle")
	}
	list, err := git("rev-list", "--reverse", "--topo-order", mb+".."+head)
	if err != nil {
		return "", "", err
	}
	idx := s.tt("renumber-index")
	defer os.Remove(idx)
	run := func(args ...string) (string, error) {
		out, errOut, err := gitCmdEnv(0, nil, []string{"GIT_INDEX_FILE=" + idx}, args...)
		if err != nil {
			return "", fmt.Errorf("%s", gitrun.FirstLine(errOut, err))
		}
		return strings.TrimSpace(out), nil
	}
	env := committerEnv(hs.Settings)
	onto := mb
	var oldRaw, newContent string
	for _, cm := range strings.Fields(list) {
		tree, err := git("rev-parse", cm+"^{tree}")
		if err != nil {
			return "", "", err
		}
		// The page is found by its id in each commit: a later commit may have
		// renamed it.
		if at := pagePathAt(cm, c.ours, fromPath); at != "" {
			target := toPath
			if at != fromPath && toPath != fromPath {
				target = path.Join(path.Dir(at), strings.Replace(path.Base(at), c.value, to, 1))
			} else if toPath == fromPath {
				target = at
			}
			raw, _, err := gitCmd(0, nil, "cat-file", "-p", cm+":"+at)
			if err != nil {
				return "", "", err
			}
			t, err := treeSource(cm)
			if err != nil {
				return "", "", err
			}
			var base source = t
			if settings != nil {
				base = &overSource{base: t, put: map[string][]byte{settingsFile: settings}, gone: map[string]bool{}}
			}
			content, err := withNumber(base, at, raw, hs.Settings, to)
			if err != nil {
				return "", "", err
			}
			if target != at {
				if b, _ := git("rev-parse", "-q", "--verify", cm+":"+target); b != "" {
					return "", "", fmt.Errorf("%s is taken in commit %s", target, short(cm, 7))
				}
			}
			_ = os.Remove(idx)
			if _, err := run("read-tree", cm); err != nil {
				return "", "", err
			}
			if target != at {
				if _, err := run("update-index", "--force-remove", "--", at); err != nil {
					return "", "", err
				}
			}
			if _, err := run("update-index", "--add", "--cacheinfo", "100644,"+storeBlob([]byte(content))+","+target); err != nil {
				return "", "", err
			}
			if tree, err = run("write-tree"); err != nil {
				return "", "", err
			}
			oldRaw, newContent = raw, content
		}
		info, err := git("log", "-1", "--format=%an%x00%ae%x00%ad", "--date=raw", cm)
		f := strings.Split(info, "\x00")
		if err != nil || len(f) != 3 {
			return "", "", fmt.Errorf("cannot read the author of %s", short(cm, 7))
		}
		msg, err := rawMessage(cm)
		if err != nil {
			return "", "", err
		}
		if at := pagePathAt(cm, c.ours, fromPath); at != "" && touches(cm, at, pagePathAt(cm+"^", c.ours, fromPath)) {
			// a commit that added or changed the task names it by its number
			// in its title
			title, rest, _ := strings.Cut(msg, "\n")
			msg = strings.Replace(title, ": "+c.value+" ", ": "+to+" ", 1) + "\n" + rest
		}
		e := append(append([]string{}, env...), "GIT_AUTHOR_NAME="+f[0], "GIT_AUTHOR_EMAIL="+f[1], "GIT_AUTHOR_DATE="+f[2])
		if onto, err = commitTree(tree, []string{onto}, msg, e); err != nil {
			return "", "", err
		}
	}
	var mark strings.Builder
	mark.WriteString("confirmed\t\n")
	for _, p := range once([]string{fromPath, toPath}) {
		stood := "-"
		if b, err := git("rev-parse", "-q", "--verify", head+":"+p); err == nil && b != "" {
			stood = b
		}
		mark.WriteString(p + "\t" + stood + "\n")
	}
	if err := atomicfile.Write(s.tt("files"), []byte(mark.String()), 0o644); err != nil {
		return "", "", fmt.Errorf("cannot write in the store folder's git folder: %v", err)
	}
	if _, err := git("update-ref", "-m", "topictree: renumber "+c.ours, "HEAD", onto, head); err != nil {
		_ = os.Remove(s.tt("files"))
		return "", "", fmt.Errorf("the store folder's branch could not be moved: %v", err)
	}
	_, _ = git(append([]string{"reset", "-q", "--"}, once([]string{fromPath, toPath})...)...) // the index as the new head has them
	s.placeFiles()
	o := fileOp{path: fromPath, op: "change", old: []byte(oldRaw), new: []byte(newContent)}
	if toPath != fromPath {
		o.op, o.to = "rename", toPath
	}
	say("%s", (&built{ops: []fileOp{o}}).diff())
	return to, toPath, nil
}

// taskCloses lists the commits that changed a task from an open state to a
// closed one without adding an entry to it, oldest first. A commit's
// task pages are paired by their id, so a page renamed in the same
// commit is the same task; a task added closed, or one already closed, is not
// changed to closed.
func taskCloses(set *Settings) []handChange {
	if set.Tasks == "" {
		return nil
	}
	list, err := git("log", "--format=%H", "--reverse", "-m", "--no-renames", "HEAD", "--", strings.TrimSuffix(set.Tasks, "/"))
	if err != nil {
		die("cannot read the store folder's history: %v", err)
	}
	loc := set.Loc
	if loc == nil {
		loc = time.UTC
	}
	var out []handChange
	seen := map[string]bool{}
	for _, c := range strings.Fields(list) {
		if seen[c] {
			continue
		}
		seen[c] = true
		b, err := broughtBy(c)
		if err != nil || len(b.parents) == 0 {
			continue
		}
		info, _ := git("log", "-1", "--format=%ae%x00%at", c)
		author, at, _ := strings.Cut(info, "\x00")
		secs, _ := strconv.ParseInt(at, 10, 64)
		date := time.Unix(secs, 0).In(loc).Format("2006-01-02")
		for _, bc := range bareCloses(set, b.before, b.after, b.changes) {
			out = append(out, handChange{date: date, commit: c, author: author, path: bc.path, kind: "task", change: bc.was + " to " + bc.is, task: bc.name})
		}
	}
	return out
}
