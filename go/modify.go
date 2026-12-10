package main

import (
	"fmt"
	"maps"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
	"golang.org/x/text/unicode/norm"
)

// Modifications: TopicTree's own changes
// of content that is already there. A todo page's state, written with its
// entry (in pagewrite.go, addEntry); a checkbox closed, reopened or corrected;
// a page's frontmatter or an entry's line field; anchor, which gives an entry
// or a checkbox an id that stays where it is. Each is a generated write built on
// the store as HEAD holds it, checked, held by its page's route and its kind's
// gate, and committed on HEAD.

// ---- a frontmatter key rewritten in place

// keyChange is one key of a page's frontmatter with the values it is to hold;
// no value clears the key. A key that takes several values is written as a
// list, one value a line, as records write it.
type keyChange struct {
	key    string
	values []string
	many   bool
}

// continuation says whether a frontmatter line belongs to the key above it:
// an indented line, or a list's entry written at the left margin.
func continuation(l string) bool {
	if l == "" {
		return false
	}
	if l[0] == ' ' || l[0] == '\t' {
		return strings.TrimSpace(l) != ""
	}
	return l == "-" || strings.HasPrefix(l, "- ")
}

// keyExtent finds a key written at the left margin of a frontmatter, plain or
// in quotes (as keyLines writes a key YAML would read as another type): its
// lines, from and up to, and how many times the key stands there.
func keyExtent(head []string, key string) (from, to, n int) {
	from = -1
	forms := []string{key + ":", `"` + key + `":`, "'" + key + "':"}
	for i, l := range head {
		rest, ok := "", false
		for _, f := range forms {
			if rest, ok = strings.CutPrefix(l, f); ok {
				break
			}
		}
		if !ok || (rest != "" && rest[0] != ' ' && rest[0] != '\t') {
			continue
		}
		n++
		if from < 0 {
			from, to = i, i+1
			for to < len(head) && continuation(head[to]) {
				to++
			}
		}
	}
	return from, to, n
}

// pageScalar writes one value of a page's frontmatter as a new page's are
// written: an id, a day and a number plain, as a person writes them in a page
// (TopicTree reads a value as the text written, never as YAML types it).
func pageScalar(v string) string {
	if reID.MatchString(v) || realDate(v) || reFieldNumber.MatchString(v) {
		return v
	}
	return yamlScalar(v)
}

// commented checks the key's lines with YAML's scalar and comment rules.
// If the lines cannot be read in isolation, rewriting them is unsafe.
func commented(lines []string) bool {
	text := strings.Join(lines, "\n") + "\n"
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		return true
	}
	if doc.Kind == 0 {
		return strings.HasPrefix(strings.TrimSpace(text), "#")
	}
	var hasComment func(*yaml.Node) bool
	hasComment = func(n *yaml.Node) bool {
		if n.HeadComment != "" || n.LineComment != "" || n.FootComment != "" {
			return true
		}
		for _, child := range n.Content {
			if hasComment(child) {
				return true
			}
		}
		return false
	}
	return hasComment(&doc)
}

// keyLines writes a key with its values; no line for a key that is cleared.
func keyLines(c keyChange) []string {
	switch {
	case len(c.values) == 0:
		return nil
	case c.many:
		out := []string{yamlScalar(c.key) + ":"}
		for _, v := range c.values {
			out = append(out, "  - "+pageScalar(v))
		}
		return out
	}
	return []string{yamlScalar(c.key) + ": " + pageScalar(c.values[0])}
}

func sameWords(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// holds says whether a key, as read, holds exactly the values given.
func holds(hv *headerValue, values []string, many bool) bool {
	switch {
	case len(values) == 0:
		return hv == nil || hv.Empty
	case hv == nil || hv.Bad:
		return false
	case many:
		return hv.Shape == "a list" && sameWords(hv.Items, values)
	}
	return hv.Shape == "a single value" && hv.Text == values[0]
}

// rewriteKeys rewrites keys of a page's frontmatter and changes no other line:
// a key's own lines are replaced, a key the frontmatter does not hold is added
// at its end, and a page without frontmatter gets one. It refuses when a key's
// lines cannot be found without doubt (frontmatter that does not read, a key
// written twice), and when the result does not read back as written with every
// other key as it was. who names the command, for the refusal.
func rewriteKeys(base source, p, content string, changes []keyChange, who string) (string, string) {
	doubt := fmt.Sprintf("the frontmatter of %s cannot be changed without doubt (it does not read, or the key is written twice or in quotes, or its lines hold a comment or go on after a blank line), so %s changes nothing in it: change the file itself and check it in with topictree checkin %s", p, who, shellWords([]string{p}))
	before := parsedPage(base, p, content)
	if before == nil || before.broken {
		return "", doubt
	}
	lines := strings.Split(content, "\n")
	head, body, closed, has := frontmatterLines(lines)
	switch {
	case has && !closed:
		return "", doubt
	case !has:
		var add []string
		for _, c := range changes {
			add = append(add, keyLines(c)...)
		}
		if len(add) == 0 {
			return content, ""
		}
		lines = append(append(append([]string{"---"}, add...), "---"), lines...)
	default:
		head = append([]string{}, head...)
		// A cut's line is a line of the file as it was: the key's lines are
		// looked up in that copy, while head moves as keys are rewritten.
		orig := append([]string{}, head...)
		for _, c := range changes {
			from, to, n := keyExtent(head, c.key)
			hv := before.FM.Header[c.key]
			if of, ot, on := keyExtent(orig, c.key); on == 1 {
				// A value a comment cuts short or leaves empty: its line is named.
				for _, cut := range before.FM.cuts {
					if cut.Line >= of+2 && cut.Line <= ot+1 { // head[0] is the file's second line
						return "", fmt.Sprintf("%s:%d: %s, so %s changes nothing in it: %s, and check it in with topictree checkin %s", p, cut.Line, cut.what(), who, cut.fix(), shellWords([]string{p}))
					}
				}
			}
			switch {
			case n > 1 || (n == 0) != (hv == nil):
				return "", doubt
			case n == 1 && commented(head[from:to]):
				return "", doubt // a comment would go with the key's lines: the file's own text is not dropped
			case n == 0:
				head = append(head, keyLines(c)...)
			default:
				rest := append([]string{}, head[to:]...)
				head = append(append(head[:from:from], keyLines(c)...), rest...)
			}
		}
		out := append([]string{lines[0]}, head...)
		out = append(out, lines[body-1])
		lines = append(out, lines[body:]...)
	}
	out := strings.Join(lines, "\n")
	after := parsedPage(base, p, out)
	if after == nil || after.broken {
		return "", doubt
	}
	changed := map[string]bool{}
	for _, c := range changes {
		changed[c.key] = true
		if !holds(after.FM.Header[c.key], c.values, c.many) {
			return "", doubt
		}
	}
	for k, a := range before.FM.Header {
		b := after.FM.Header[k]
		if changed[k] {
			continue
		}
		if b == nil || a.Shape != b.Shape || a.Text != b.Text || a.Flow != b.Flow || a.Empty != b.Empty || !sameWords(a.Items, b.Items) {
			return "", doubt
		}
	}
	for k := range after.FM.Header {
		if !changed[k] && before.FM.Header[k] == nil {
			return "", doubt
		}
	}
	return out, ""
}

// pageText is a page's content exactly as its lines stand: a modification
// changes its own lines and leaves the file's end as it is, blank lines at the
// end and a missing last line break included.
func pageText(pg *PageFile) string {
	return strings.Join(pg.Lines, "\n")
}

// ---- which item an id names

// itemNamed finds the entry or the checkbox an id names: its page, and the
// item, nil when the page holds none of that id.
func itemNamed(sto *Store, id string) (*PageFile, *Item) {
	pg := sto.Cat.pageByID[pageOfItem(id)]
	if pg == nil {
		return nil, nil
	}
	for _, it := range pg.items {
		if it.Part != "page" && it.ID == id {
			return pg, it
		}
	}
	return pg, nil
}

// pageOfItem gives the id of the page an item's id starts with.
func pageOfItem(id string) string {
	if i := strings.IndexAny(id, "#/"); i >= 0 {
		return id[:i]
	}
	return id
}

// presentName gives a value under the name it has now, for a key whose
// values come from the tree or from a list file: an earlier name is written
// as the present one, with a note; a retired value is refused, staying only
// where it already stands. Any other value is returned as it is,
// for the store's checks to judge.
func presentName(sto *Store, key, v string, notes *[]string) string {
	var lf *ListFile
	switch {
	case key == "topic" || key == "also" || key == "detail":
		return sto.currentName(key, v, notes)
	case key == "owner":
		lf = sto.Lists.Owner
	default:
		if f := sto.Settings.Field(key); f != nil && f.Type == "list" {
			lf = sto.Lists.Fields[key]
		}
	}
	if lf == nil {
		return v
	}
	lv := lf.Lookup(v)
	switch {
	case lv == nil:
		return v
	case lv.Retired:
		die("%s: '%s' is retired in %s: it stays on the pages that hold it and takes no new ones. Nothing written.", key, lv.Name, lf.Path)
	case lv.Name != v:
		*notes = append(*notes, fmt.Sprintf("note: '%s' is an earlier name of %s; the page names %s.", v, lv.Name, lv.Name))
	}
	return lv.Name
}

// boxRef says whether an id has the form of a checkbox's or an anchored item's.
func boxRef(id string) bool {
	return strings.Contains(id, "/x/") || strings.Contains(id, "#^")
}

// noItem refuses an id that names no entry or checkbox of its page.
func noItem(pg *PageFile, id string) {
	if strings.Contains(id, "/x/") {
		die("no checkbox of %s has the id %s; an id holds its text's fingerprint, so a checkbox whose text was changed, or that was anchored since (an anchored one is named by its anchor), has another id: topictree find --part checkbox lists them. Nothing written.", pg.Path, id)
	}
	die("no entry or checkbox of %s has the id %s; topictree find --part entry and --part checkbox list them. Nothing written.", pg.Path, id)
}

// oneText refuses a change by command of a checkbox whose text several
// checkboxes of its page hold: the fingerprint in their ids cannot tell them
// apart, and a checkbox of that text added or removed elsewhere moves the
// rest. A checkbox named by its anchor is past this.
func oneText(pg *PageFile, it *Item) {
	if it.Anchor != "" && it.IDStable {
		return
	}
	n := 0
	for _, x := range pg.items {
		if x.Part == "checkbox" && x.Fingerprint == it.Fingerprint {
			n++
		}
	}
	if n > 1 {
		die("%d checkboxes of %s hold the text '%s', and their ids cannot tell them apart for a change. Edit the line in the file (tick the box, or put a mark of its own at the line's end: a blank, a caret and a name of letters, digits and dashes) and check the page in with topictree checkin %s. Nothing written.",
			n, pg.Path, it.Head, shellWords([]string{pg.Path}))
	}
}

// pageTopic gives a page's topic for its commit: the title's word and the
// Topic: lines.
func pageTopic(pg *PageFile) (string, []string) {
	if pg.place != nil && pg.place.topic != nil {
		return " " + pg.place.topic.Name, []string{pg.place.topic.Name}
	}
	return "", nil
}

// ---- updates of entries and checkboxes

// updateItem resolves an entry or checkbox id on the same base used to write
// the change. An anchor can name either kind of item.
func updateItem(id string, o *wopts) {
	text := strings.TrimSpace(optionalText())
	st.writeFiles(&fileJob{op: "update", ids: []string{pageOfItem(id)}, build: func(sto *Store, base source, j *fileJob) *fileChangeSet {
		pg, it := itemNamed(sto, id)
		switch {
		case pg == nil && boxRef(id):
			die("no page has the id that %s starts with; topictree find --part checkbox lists the checkboxes. Nothing written.", id)
		case pg == nil:
			die("no page has the id that %s starts with; topictree find --part entry lists the entries. Nothing written.", id)
		case it == nil:
			noItem(pg, id)
		case it.Part == "checkbox":
			return changeBox(sto, base, pg, it, o, text)
		}
		return changeEntry(sto, base, pg, it, o, text)
	}})
}

// changeEntry builds a change of a single field on the entry's first line.
func changeEntry(sto *Store, base source, pg *PageFile, it *Item, o *wopts, text string) *fileChangeSet {
	for opt := range o.has {
		if opt != "--was" && opt != "--was-pending" {
			die("usage: %s. Nothing written.", updateEntryUsage)
		}
	}
	if len(o.sets) != 1 || (o.has["--was"] && o.has["--was-pending"]) {
		die("usage: %s. Nothing written.", updateEntryUsage)
	}
	if text != "" {
		die("an entry field update takes its value from --set and takes no text on stdin. Nothing written.")
	}
	if it.Invalid {
		die("the line of entry %s does not match its template: correct it by hand and check it in with topictree checkin %s. Nothing written.", it.ID, shellWords([]string{pg.Path}))
	}
	at := it.Pos - 1
	var e *entry
	for _, found := range sto.Cat.findEntries(pg, mapBody(pg)) {
		if found.start == at {
			e = found
			break
		}
	}
	if e == nil {
		die("cannot read the line of entry %s. Nothing written.", it.ID)
	}
	a := o.sets[0]
	f := sto.Settings.Field(a.key)
	current, found := e.caps[a.key]
	if !found || f == nil || contains(lineHolders, a.key) {
		die("--set %s: topictree update changes only a field placeholder of the entry line; its template is %q. Nothing written.", a.key, e.tmpl.src)
	}
	guard, expected := "", ""
	switch {
	case o.has["--was"]:
		guard, expected = "--was", norm.NFC.String(o.val["--was"])
	case o.has["--was-pending"]:
		if f.Pending == nil {
			die("--was-pending: the field %s has no pending text. Nothing written.", a.key)
		}
		guard, expected = "--was-pending", *f.Pending
	case !it.IDStable:
		die("entry %s has an unstable id; give --was <old value> or --was-pending. Nothing written.", it.ID)
	}
	if guard != "" && current != expected {
		die("entry %s holds %s=%q, but %s expected %q. Nothing written.", it.ID, a.key, current, guard, expected)
	}
	outsideEntries(pg)
	openGate(sto, base, pg.Kind)
	noArchive(sto, pg.Path)
	if hasControl(a.value) {
		die("--set %s: an entry field holds no control characters. Nothing written.", a.key)
	}
	value, why := entryValue(sto, f, norm.NFC.String(a.value))
	if why != "" {
		die("%s. Nothing written.", why)
	}
	before := pg.Lines[at]
	bare := replaceEntryField(e, a.key, value)
	e.caps[a.key] = value
	if caps, ok := e.tmpl.matchLine(bare); !ok || !maps.Equal(caps, e.caps) {
		die("--set %s: the changed line would not read back with the requested field value. Its template is %q. Nothing written.", a.key, e.tmpl.src)
	}
	after := bare + before[len(e.first):]
	if before == after {
		say("Already: entry %s holds %s=%q; nothing written.", it.ID, a.key, value)
		panic(exitErr{code: 0, msg: ""})
	}
	lines := append([]string{}, pg.Lines...)
	lines[at] = after
	content := strings.Join(lines, "\n")
	back := parsedPage(base, pg.Path, content)
	if back == nil || back.broken {
		die("%s would no longer be read as a page. Nothing written.", pg.Path)
	}
	if nu := itemAt(back, "entry", it.Pos); nu == nil || nu.Invalid || nu.ID != it.ID ||
		nu.Head != bare || nu.Text != bare+it.Text[len(it.Head):] || nu.AfterClose != it.AfterClose {
		die("the changed line would no longer be read as the same entry. Nothing written.")
	}
	word, topics := pageTopic(pg)
	old, _ := base.bytes(pg.Path)
	return &fileChangeSet{
		ops:    []fileOp{{path: pg.Path, op: "change", old: old, new: []byte(content)}},
		title:  fmt.Sprintf("update entry %s%s: %s", pg.Kind.Name, word, a.key),
		body:   fmt.Sprintf("Before: %s\nAfter: %s", before, after),
		topics: topics,
		done:   fmt.Sprintf("Changed %s on entry %s (%s)", a.key, it.ID, pg.Path),
		show:   true,
	}
}

// replaceEntryField copies the line with only its field captures replaced.
// The last text placeholder can be absent along with the space before it.
func replaceEntryField(e *entry, key, value string) string {
	match := e.tmpl.full.FindStringSubmatchIndex(e.first)
	var line strings.Builder
	end := 0
	for i, name := range e.tmpl.holders {
		if name != key {
			continue
		}
		lo, hi := match[2*i+2], match[2*i+3]
		if lo < 0 {
			if value == "" {
				continue
			}
			marker := "{" + key + "}"
			suffix := e.tmpl.src[strings.LastIndex(e.tmpl.src, marker)+len(marker):]
			lo = len(e.first) - len(suffix)
			line.WriteString(e.first[end:lo])
			line.WriteByte(' ')
			end = lo
			hi = lo
		}
		line.WriteString(e.first[end:lo] + value)
		end = hi
	}
	line.WriteString(e.first[end:])
	return line.String()
}

// boxSymbol is the symbol a category is written with.
func boxSymbol(category string) string {
	switch category {
	case "closed-done":
		return "x"
	case "closed-cancelled":
		return "-"
	}
	return " "
}

// changeBox builds an update of a checkbox's symbol.
func changeBox(sto *Store, base source, pg *PageFile, it *Item, o *wopts, text string) *fileChangeSet {
	id, s := it.ID, sto.Settings
	for _, x := range []string{"--topic", "--also", "--detail", "--parent", "--section", "--date", "--time", "--was", "--was-pending"} {
		if o.has[x] {
			die("%s does not go with a checkbox: a checkbox holds its own text and nothing else. Nothing written.", x)
		}
	}
	state, hasState := "", false
	for _, a := range o.sets {
		if a.key == "state" {
			if hasState {
				die("--set state is given twice, and a task holds one state. Nothing written.")
			}
			state, hasState = a.value, true
		}
	}
	switch {
	case !hasState:
		die("a checkbox changes only its state: topictree update %s --set state=<s>. Nothing written.", id)
	case state == "":
		die("--set state= would clear the state, and a checkbox always shows one: give the state it moves to. Nothing written.")
	case len(o.sets) > 1:
		die("--set does not go with a checkbox: a checkbox holds its own text and nothing else. Nothing written.")
	case text != "":
		die("a checkbox holds its own text and nothing else, so a command on a checkbox takes no text on stdin. Nothing written.")
	case it.Invalid:
		die("checkbox %s holds a symbol topictree does not read ('[%s]'): correct the line in the file and check it in with topictree checkin %s. Nothing written.", id, it.Mark, shellWords([]string{pg.Path}))
	case it.Anchor != "" && !it.IDStable:
		// Its id is its place among the items that carry that anchor.
		die("%s carries an anchor that an earlier item of its page carries too, so its id moves with the page: give it a mark of its own by editing the line in the file, and check the page in with topictree checkin %s. Nothing written.", id, shellWords([]string{pg.Path}))
	}
	want := stateCategory(s, state) // the category to write
	switch {
	case want == "":
		var all []string
		for _, sv := range s.States {
			all = append(all, sv.Value)
		}
		die("state: '%s' is not a state of this store (%s). Fix: write one of them.\nNothing written.", state, joinList(all))
	}
	// a checkbox shows its category only: the first value of one
	if first := firstOf(s, want); state != first {
		takes := firstOf(s, "open")
		if isClosed(want) {
			takes = joinWords(firstOf(s, "closed-done"), firstOf(s, "closed-cancelled"))
		}
		die("a checkbox shows only whether it is open, done or dropped, so --set state takes %s there, not '%s'; a step that needs a richer state is a task of its own (topictree add task). Nothing written.", takes, state)
	}
	if it.Category == want {
		die("checkbox %s is %s already. Nothing written.", id, firstOf(s, want))
	}
	oneText(pg, it)
	outsideEntries(pg)
	openGate(sto, base, pg.Kind)
	noArchive(sto, pg.Path)
	lines := append([]string{}, pg.Lines...)
	at := it.Pos - 1
	m := reListItem.FindStringSubmatchIndex(lines[at])
	if m == nil || m[6] < 0 || len(lines[at]) < m[6]+3 || lines[at][m[6]] != '[' || lines[at][m[6]+2] != ']' {
		die("the line of checkbox %s is not read as a checkbox. Nothing written.", id)
	}
	lines[at] = lines[at][:m[6]+1] + boxSymbol(want) + lines[at][m[6]+2:]
	content := strings.Join(lines, "\n")
	back := parsedPage(base, pg.Path, content)
	if back == nil {
		die("%s would no longer be read as a page. Nothing written.", pg.Path)
	}
	if nu := itemAt(back, "checkbox", it.Pos); nu == nil || nu.Category != want || nu.Fingerprint != it.Fingerprint {
		die("the checkbox would not read back as written. Nothing written.")
	}
	set := &fileChangeSet{show: true}
	// The items under it that are still open stay as they are.
	if isClosed(want) {
		open := 0
		for _, x := range pg.items {
			for up := x.parentBox; up != nil; up = up.parentBox {
				if up == it && x.Category == "open" {
					open++
				}
			}
		}
		switch {
		case open == 1:
			set.notes = append(set.notes, "note: 1 item under it is still open, and stays as it is.")
		case open > 1:
			set.notes = append(set.notes, fmt.Sprintf("note: %d items under it are still open, and stay as they are.", open))
		}
	}
	word, topics := pageTopic(pg)
	old, _ := base.bytes(pg.Path)
	set.ops = []fileOp{{path: pg.Path, op: "change", old: old, new: []byte(content)}}
	set.topics = topics
	// update checkbox <kind> <topic> (<state>): its text
	set.title = "update checkbox " + pg.Kind.Name + word + " (" + firstOf(s, want) + "): " + summary(it.Head)
	switch want {
	case "closed-done", "closed-cancelled":
		set.done = fmt.Sprintf("Closed checkbox %s as %s (%s)", it.ID, firstOf(s, want), pg.Path)
	default:
		set.done = fmt.Sprintf("Reopened checkbox %s (%s)", it.ID, pg.Path)
	}
	return set
}

// joinWords joins the words that are there with "or".
func joinWords(ws ...string) string {
	var out []string
	for _, w := range ws {
		if w != "" {
			out = append(out, w)
		}
	}
	return strings.Join(out, " or ")
}

// ---- update of a page's fields

// setFields writes values of a page's frontmatter and no other line: update
// (where parent is a task's own key and the number field never changes).
func setFields(id string, keys []string, given map[string][]string, cleared map[string]bool) {
	const op = "update"
	// The pages it names: the page and the parent given.
	ids := []string{id}
	if len(given["parent"]) > 0 {
		ids = append(ids, given["parent"][0])
	}
	st.writeFiles(&fileJob{op: op, ids: ids, build: func(sto *Store, base source, j *fileJob) *fileChangeSet {
		s := sto.Settings
		if r := sto.Cat.ByID[id]; r != nil {
			die("%s is a record, and topictree update changes pages: a record is corrected with topictree fix or refiled with topictree refile. Nothing written.", id)
		}
		pg := sto.Cat.pageByID[id]
		if pg == nil && s.Pages != "" {
			if _, err := base.bytes(s.Pages + id + ".md"); err == nil {
				die("%s names a topic page, and topictree update does not change topic pages: edit it by hand and check it in with topictree checkin %s --why '<why>'. Nothing written.", id, shellWords([]string{s.Pages + id + ".md"}))
			}
		}
		if pg == nil {
			pg = pageNamed(sto, id)
		}
		k := pg.Kind
		todo := k.Name == s.TodoKind
		outsideEntries(pg) // a write would leave the lines outside their section
		if m, folder := s.mode3(pg.Path); m == "add-only" {
			noAddOnly3(s, pg.Path, folder) // the frontmatter too
		}
		// What set takes on this page: the placing keys the kind reads, a todo
		// page's own keys, and the declared fields allowed on the kind.
		var takes []string
		many := map[string]bool{"also": true, "detail": true, "owner": true}
		if k.Topic != "none" {
			takes = append(takes, "topic")
		}
		takes = append(takes, "also")
		if s.Detail {
			takes = append(takes, "detail")
		}
		if todo {
			takes = append(append(takes, todoPageKeys...), "parent")
		}
		for _, f := range pageFields(k, s) {
			takes = append(takes, f.Name)
			many[f.Name] = f.Many
		}
		dated := k.ID == "date"
		for _, h := range k.pattern.names {
			if h == "date" || h == "yyyy" || h == "mm" || h == "dd" {
				dated = true
			}
		}
		var changes []keyChange
		var changed, notes []string
		for _, key := range keys {
			switch {
			case key == "id":
				die("id names the page, and set does not change it. Nothing written.")
			case s.KindKey != "" && key == s.KindKey:
				die("%s says which kind the page is, and set does not change it. Nothing written.", key)
			case todo && key == s.TodoState:
				die("--set %s: %s holds this store's task state, which is always given as --set state=<s>, with the text on stdin. Nothing written.", key, key)
			case s.Field(key) != nil && s.Field(key).Type == "serial":
				die("%s is the store's number field, which TopicTree gives and never changes. Nothing written.", key)
			case key == k.DateField && key != "" && dated:
				die("%s holds the date of %s page, and the page's id and path are built from that date: to change it, edit the file, move it where the kind's path points and check both in with topictree checkin. Nothing written.", key, aKind(k.Name))
			case !contains(takes, key):
				die("%s is not a key topictree update changes on %s page; it takes %s there. Nothing written.", key, aKind(k.Name), andWords(takes))
			case !many[key] && len(given[key]) > 1:
				die("%s takes one value, and it is given %d. Nothing written.", key, len(given[key]))
			case key == "topic" && cleared[key] && k.Topic == "required":
				die("%s page needs its topic (the kind's topic is required), so set does not clear it. Nothing written.", aKind(k.Name))
			}
			// A value is written under its present name, and a retired one is
			// refused, as every writing command does.
			for i, v := range given[key] {
				if key == "also" || key == "detail" || (todo && key == "owner") || manyListField(s.Field(key)) {
					rejectCommaSet(key, v)
				}
				given[key][i] = presentName(sto, key, v, &notes)
			}
			// A task's parent: a task page, written by its id, never itself or
			// one of its own tasks.
			if key == "parent" && todo && len(given[key]) > 0 {
				p := parentTask(sto, given[key][0], "--parent")
				if ps := p.stateOrFirst(s); isClosed(stateCategory(s, ps)) {
					die("the parent %s is closed (%s), and a task does not go under a closed one: reopen it first (topictree update %s --set state=%s, with the text on stdin). Nothing written.", given[key][0], ps, given[key][0], firstOpen(s))
				}
				for up, n := p, 0; up != nil && n < 1000; up, n = sto.Cat.indexed().holders(parentOfPage(up)).keeper(), n+1 {
					if samePage(up, pg) {
						die("--parent %s would put %s under its own task %s (%s is under %s). Nothing written.", given[key][0], id, given[key][0], given[key][0], id)
					}
				}
				given[key][0] = p.ID
			}
			hv := pg.FM.Header[key]
			if (cleared[key] && hv != nil) || (!cleared[key] && !holds(hv, given[key], many[key])) {
				changes = append(changes, keyChange{key: key, values: given[key], many: many[key]})
				changed = append(changed, key)
			}
		}
		if len(changes) == 0 {
			die("%s holds these values already: nothing to change. Nothing written.", id)
		}
		openGate(sto, base, k)
		content, why := rewriteKeys(base, pg.Path, pageText(pg), changes, op)
		if why != "" {
			die("%s. Nothing written.", why)
		}
		// The page's topic in the commit: the one it has after the change,
		// then the one it had.
		word, topics := pageTopic(pg)
		if back := parsedPage(base, pg.Path, content); back != nil {
			if w, ts := pageTopic(back); len(ts) > 0 && (len(topics) == 0 || ts[0] != topics[0]) {
				word, topics = w, append(ts, topics...)
			}
		}
		old, _ := base.bytes(pg.Path)
		return &fileChangeSet{ops: []fileOp{{path: pg.Path, op: "change", old: old, new: []byte(content)}}, show: true, topics: topics, notes: notes,
			title: op + " " + k.Name + word + ": " + strings.Join(changed, ", "),
			done:  fmt.Sprintf("Changed %s on %s (%s)", strings.Join(changed, ", "), id, pg.Path)}
	}})
}

// ---- anchor

const anchorUsage = "usage: topictree anchor <entry id or checkbox id> [--fingerprint <the entry's fingerprint>]"

// newAnchor picks an item's anchor: the first six digits of its fingerprint,
// so that the same item gets the same anchor when the write is run again;
// more digits, then a number, where the page holds that anchor already.
func newAnchor(pg *PageFile, fp string) string {
	taken := map[string]bool{}
	for _, x := range pg.items {
		if x.Anchor != "" {
			taken[x.Anchor] = true
		}
	}
	for n := 6; n <= len(fp); n++ {
		if !taken[fp[:n]] {
			return fp[:n]
		}
	}
	for n := 2; ; n++ {
		if a := fmt.Sprintf("%s-%d", fp, n); !taken[a] {
			return a
		}
	}
}

// daysEntries lists the entries of an entry's day in its page, for a refusal.
func daysEntries(pg *PageFile, it *Item) string {
	var b strings.Builder
	day := it.Date
	if day == "" {
		b.WriteString("The page's entries:")
	} else {
		b.WriteString("The page's entries of " + day + ":")
	}
	for _, x := range pg.items {
		if x.Part == "entry" && x.Date == it.Date {
			b.WriteString("\n  " + x.ID + " " + x.Fingerprint + " " + x.Head)
		}
	}
	return b.String()
}

// storedPlaces lists where the store still names an item by an earlier id,
// each with the command that corrects it.
func storedPlaces(sto *Store, old, nu string) []string {
	var out []string
	by := shellWords([]string{"blocked_by=" + nu})
	// A todo's blocked_by as it stands now: a value that a later progress
	// record replaced or cleared is no place any more.
	var todos []*Item
	for _, ref := range sto.Cat.indexed().refsTo(old) {
		if ref.key != "blocked_by" || ref.page == nil {
			continue
		}
		for _, it := range ref.page.items {
			if it.Todo && it.ID != "" && it.BlockedBy == old {
				todos = append(todos, it)
			}
		}
	}
	sort.Slice(todos, func(i, j int) bool { return todos[i].Path < todos[j].Path })
	for _, it := range todos {
		if it.Part == "page" {
			out = append(out, fmt.Sprintf("  %s: blocked_by. Correct it with: topictree update %s --set %s", it.Path, it.ID, by))
		} else {
			out = append(out, fmt.Sprintf("  task %s: blocked_by. Correct it with: topictree update %s --set %s", it.ID, it.ID, by))
		}
	}
	return out
}

// cmdAnchor is topictree anchor <entry id or checkbox id>: a mark written at
// the end of the item's first line, which gives it an id that stays where it
// is; that one line changes and nothing else.
func cmdAnchor(args []string) {
	st.setup()
	var id, fp string
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--fingerprint" && i+1 < len(args):
			i++
			fp = args[i]
		case strings.HasPrefix(args[i], "--") || id != "":
			die("%s", anchorUsage)
		default:
			id = args[i]
		}
	}
	if id == "" {
		die("%s", anchorUsage)
	}
	st.setup()
	st.writeFiles(&fileJob{op: "anchor", ids: []string{pageOfItem(id)}, build: func(sto *Store, base source, j *fileJob) *fileChangeSet {
		held := sto.Cat.indexed().holders(id)
		if held.record != nil {
			die("%s names a record, whose id stays where it is; anchor takes the id of an entry or of a checkbox. Nothing written.", id)
		}
		if held.keeper() != nil {
			die("%s names a page, whose id stays where it is; anchor takes the id of an entry or of a checkbox. Nothing written.", id)
		}
		pg, it := itemNamed(sto, id)
		switch {
		case pg == nil:
			die("no page has the id that %s starts with; topictree find --part entry and --part checkbox list what anchor takes. Nothing written.", id)
		case it == nil:
			noItem(pg, id)
		case strings.Contains(it.ID, "#^") && it.IDStable:
			die("%s has its anchor already. Nothing written.", id)
		case strings.Contains(it.ID, "#^"):
			die("%s carries an anchor that an earlier item of its page carries too: give it a mark of its own by editing the line in the file, and check the page in with topictree checkin %s. Nothing written.", id, shellWords([]string{pg.Path}))
		case it.IDStable:
			die("%s names an entry by its time, an id that stays where it is: it takes no anchor. Nothing written.", id)
		case strings.Contains(it.ID, "#"):
			die("%s is a second entry at one minute: give it another minute by editing the file, and check the page in with topictree checkin %s; it then has an id that stays where it is. Nothing written.", id, shellWords([]string{pg.Path}))
		case it.Invalid:
			die("%s is not read as written (topictree check says why): correct the line first. Nothing written.", id)
		}
		line := pg.Lines[it.Pos-1]
		if it.Part == "entry" {
			if reHeadLine.MatchString(line) {
				die("%s starts with a heading line, and an anchor on a heading line is not written yet: where such a mark may stand is tried in Obsidian first. Nothing written.", id)
			}
			if !reListItem.MatchString(line) {
				die("%s starts with a line that is neither a list line nor a heading, and an anchor is written only at the end of a list line: Obsidian's pages name no place for a mark on the first line of a longer paragraph. Nothing written.", id)
			}
			// A derived entry's id is its place among the day's entries: the
			// call says which entry is meant by its fingerprint.
			switch {
			case fp == "":
				die("%s names an entry by its place among the day's entries, which moves when the page changes: say which entry is meant with --fingerprint <its fingerprint>, as topictree find --json gives it. %s\nNothing written.", id, daysEntries(pg, it))
			case fp != it.Fingerprint:
				die("%s does not have the fingerprint %s: the page has changed since the entry was read, or another entry was meant. %s\nRead the entry again and give the fingerprint it has now. Nothing written.", id, fp, daysEntries(pg, it))
			}
		} else {
			if fp != "" && fp != it.Fingerprint {
				die("%s does not have the fingerprint %s. Nothing written.", id, fp)
			}
			oneText(pg, it)
		}
		openGate(sto, base, pg.Kind)
		noArchive(sto, pg.Path)
		anchor := newAnchor(pg, it.Fingerprint)
		lines := append([]string{}, pg.Lines...)
		lines[it.Pos-1] = strings.TrimRight(lines[it.Pos-1], " \t") + " ^" + anchor
		content := strings.Join(lines, "\n")
		nu := pg.ID + "#^" + anchor
		back := parsedPage(base, pg.Path, content)
		if back == nil {
			die("%s would no longer be read as a page. Nothing written.", pg.Path)
		}
		if x := itemAt(back, it.Part, it.Pos); x == nil || x.ID != nu || x.Fingerprint != it.Fingerprint {
			die("the anchor would not read back as written. Nothing written.")
		}
		word, topics := pageTopic(pg)
		head := it.Head
		if it.Part == "entry" {
			if t := strings.TrimSpace(strings.TrimLeft(firstText(it.Text), "#-*+ \t")); t != "" {
				head = t
			}
		}
		done := fmt.Sprintf("Anchored %s as %s (%s)", it.ID, nu, pg.Path)
		if places := storedPlaces(sto, it.ID, nu); len(places) > 0 {
			lead := fmt.Sprintf("%d places still name it by its earlier id, which names nothing now:", len(places))
			if len(places) == 1 {
				lead = "1 place still names it by its earlier id, which names nothing now:"
			}
			done = lead + "\n" + strings.Join(places, "\n") + "\n" + done
		}
		old, _ := base.bytes(pg.Path)
		return &fileChangeSet{ops: []fileOp{{path: pg.Path, op: "change", old: old, new: []byte(content)}}, show: true, topics: topics,
			title: "anchor " + pg.Kind.Name + word + ": " + summary(head), done: done}
	}})
}
