package main

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Page writes: a
// new page of a declared kind (add <kind>, add task), an entry appended to a
// page (entry, and update <task> --set state= with its text), an open
// checkbox appended to a checkbox section (checkbox), and
// the gate that keeps a kind's generated writes off until its declaration
// reads a page back. Each is a generated write: built on the
// store as HEAD holds it, committed on HEAD with nothing else, and it
// prints what it adds.

// ---- file names

// titleMax is the longest title that may name a file, in characters; the file
// name it gives must also fit a file system's 255 bytes.
const (
	pageTitleMax = 120
	nameMax      = 255
)

// unsafeTitle says why a title cannot be a file name, by Windows' and
// Obsidian's rules; "" when it can. Nothing is ever replaced: a page's
// file name is always its title.
func unsafeTitle(t string) string {
	if t == "" {
		return "it is empty"
	}
	if n := utf8.RuneCountInString(t); n > pageTitleMax {
		return fmt.Sprintf("the title is %d characters long, and a title that names a file holds at most %d", n, pageTitleMax)
	}
	if len(t)+len(".md") > nameMax {
		return fmt.Sprintf("its file name would be %d bytes long, and a file name holds at most %d", len(t)+len(".md"), nameMax)
	}
	for _, r := range t {
		if r < 0x20 || r == 0x7f {
			return "it holds a control character"
		}
	}
	for _, c := range []string{"<", ">", ":", `"`, "/", `\`, "|", "?", "*"} {
		if strings.Contains(t, c) {
			return "it holds '" + c + "'"
		}
	}
	for _, c := range []string{"#", "^", "%%", "[[", "]]"} {
		if strings.Contains(t, c) {
			return "it holds '" + c + "', which breaks Obsidian's links"
		}
	}
	switch {
	case strings.HasSuffix(t, " "):
		return "it ends with a space"
	case strings.HasSuffix(t, "."):
		return "it ends with a period"
	}
	stem, _, _ := strings.Cut(t, ".")
	low := strings.ToLower(strings.TrimSpace(stem))
	// COM and LPT followed by a superscript 1, 2 or 3 are reserved too
	super := (strings.HasPrefix(low, "com") || strings.HasPrefix(low, "lpt")) && contains([]string{"¹", "²", "³"}, low[3:])
	if reservedName(low) || super {
		return "it is a name Windows reserves for a device"
	}
	return ""
}

// ---- placeholders

// fillHolders replaces each {name} that vals holds; any other text in braces stays
// as written.
func fillHolders(t string, vals map[string]string) string {
	var b strings.Builder
	for {
		i := strings.IndexByte(t, '{')
		if i < 0 {
			break
		}
		j := strings.IndexByte(t[i:], '}')
		if j < 0 {
			break
		}
		name := t[i+1 : i+j]
		if v, ok := vals[name]; ok {
			b.WriteString(t[:i] + v)
		} else {
			b.WriteString(t[:i+j+1])
		}
		t = t[i+j+1:]
	}
	return b.String() + t
}

// reValueLine splits a frontmatter line into what comes before its value (a
// key and its colon, plain or quoted, or a list's dash, which may come before
// such a key) and the value with what follows it.
var reValueLine = regexp.MustCompile(`^(\s*(?:-\s+)?(?:[^\s#{"'-][^:{]*|"[^"{]*"|'[^'{]*'):\s+|\s*-\s+)(\S.*)$`)

// fillValue fills the placeholders of a template's frontmatter line so that
// the filled value reads back as the text given: a plain value is written as
// a page's values are, quoted when YAML would read it otherwise (a " #" in a
// title would start a comment, a ": " would start a map); a quoted value takes
// what is filled in escaped for its quotes. The template's own comment after
// the value stays as it is, and a plain value it follows is written quoted,
// empty or not, since YAML would read it as cut short or as empty. A line of
// another shape is filled as it stands.
func fillValue(l string, vals map[string]string) string {
	if fillHolders(l, vals) == l {
		return l
	}
	m := reValueLine.FindStringSubmatch(l)
	if m == nil {
		return fillHolders(l, vals)
	}
	pre, v := m[1], m[2]
	switch q := v[0]; {
	case q == '"' || q == '\'':
		end := closingQuote(v)
		if end < 0 {
			return fillHolders(l, vals)
		}
		esc := map[string]string{}
		for name, x := range vals {
			if q == '"' {
				x = strings.TrimSuffix(strings.TrimPrefix(yamlQuoted(x), `"`), `"`)
			} else {
				x = strings.ReplaceAll(x, "'", "''")
			}
			esc[name] = x
		}
		return pre + fillHolders(v[:end+1], esc) + v[end+1:]
	case strings.ContainsRune("[|>&*!%@`", rune(q)):
		return fillHolders(l, vals)
	case q == '{' && !holdsPlaceholderFirst(v, vals):
		return fillHolders(l, vals)
	}
	value, rest := v, ""
	for i := 1; i < len(v); i++ {
		if v[i] == '#' && (v[i-1] == ' ' || v[i-1] == '\t') {
			value, rest = v[:i], v[i:]
			break
		}
	}
	trimmed := strings.TrimRight(value, " \t")
	rest = value[len(trimmed):] + rest
	filled := fillHolders(trimmed, vals)
	switch {
	case strings.TrimSpace(rest) != "":
		// a plain value the comment follows reads as cut, and a comment
		// alone after the key as an empty value
		return pre + yamlQuoted(filled) + rest
	case filled == "":
		return strings.TrimRight(pre, " \t") + rest
	}
	return pre + pageScalar(filled) + rest
}

// holdsPlaceholderFirst says whether a value starts with a placeholder that
// is filled, not with a flow map.
func holdsPlaceholderFirst(v string, vals map[string]string) bool {
	j := strings.IndexByte(v, '}')
	if j < 0 {
		return false
	}
	_, ok := vals[v[1:j]]
	return ok
}

// closingQuote finds the quote that closes a quoted YAML value, -1 when none.
func closingQuote(v string) int {
	q := v[0]
	for i := 1; i < len(v); i++ {
		switch {
		case q == '"' && v[i] == '\\':
			i++
		case v[i] == q && q == '\'' && i+1 < len(v) && v[i+1] == '\'':
			i++
		case v[i] == q:
			return i
		}
	}
	return -1
}

// uses says whether a template holds the placeholder {name}.
func uses(t, name string) bool { return strings.Contains(t, "{"+name+"}") }

// today is the writer's local day in the store's zone, and the present minute.
func today(s *Settings) (date, hm string) {
	now, _ := clock()
	local := now.In(s.Loc)
	return local.Format("2006-01-02"), local.Format("15:04")
}

// ---- a new page

// pageInput is what a new page is made from.
type pageInput struct {
	title, date, text string
	topic             string
	also, detail      []string
	state             string
	owner             []string
	recheck, blocked  string
	parent            string              // format 3: a task's parent task, by its id
	one               map[string]string   // declared fields with one value
	many              map[string][]string // declared fields with several
	sample            bool                // the gate's page: nothing is checked against the store
}

// yamlList writes a key with several values as records write it.
func yamlList(b *strings.Builder, key string, vs []string) {
	b.WriteString(yamlScalar(key) + ":\n")
	for _, v := range vs {
		b.WriteString("  - " + yamlScalar(v) + "\n")
	}
}

// pagePath is the path a kind's pattern gives a page.
func pagePath(k *PageKind, date, title string, more ...map[string]string) string {
	vals := map[string]string{"title": title}
	for _, m := range more {
		for key, v := range m {
			vals[key] = v
		}
	}
	if len(date) == 10 {
		vals["date"], vals["yyyy"], vals["mm"], vals["dd"] = date, date[:4], date[5:7], date[8:]
	}
	return fillHolders(k.Path, vals)
}

// datedKind says whether a kind's pages take a date: in their path, or in
// their date field.
func datedKind(k *PageKind) bool {
	return k.DateField != "" || uses(k.Path, "date") || (uses(k.Path, "yyyy") && uses(k.Path, "mm") && uses(k.Path, "dd"))
}

// buildPage makes a new page's content: the kind's template with its
// placeholders filled, the text where the template holds {text}, else after
// it; without a template, "# <title>" and the text. TopicTree writes the
// frontmatter whatever the template holds: the id, the store's kind key, the
// date field, the placing keys, the todo role's keys and the fields given.
// It returns why the page cannot be made, "" when it can.
func buildPage(sto *Store, base source, k *PageKind, in pageInput, id string) (content, why string) {
	s := sto.Settings
	date := in.date
	_, hm := today(s)
	vals := map[string]string{"title": in.title, "time": hm}
	if len(date) == 10 {
		vals["date"], vals["yyyy"], vals["mm"], vals["dd"] = date, date[:4], date[5:7], date[8:]
	}
	for _, f := range pageFields(k, s) {
		if f.Many {
			continue
		}
		v := in.one[f.Name]
		if f.Name == k.DateField {
			v = date // the kind's date field holds the page's date
		}
		if v == "" && f.Pending != nil {
			v = *f.Pending
		}
		if f.Name != "title" && f.Name != "date" && f.Name != "time" && f.Name != "text" {
			vals[f.Name] = v
		}
	}
	body := ""
	var origin []int // for each line of the body, the template's line it is as written; 0 for none
	if k.Template != "" {
		if s.Unread(k.Template) {
			return "", fmt.Sprintf("the kind's template, %s, lies in a path TopicTree does not read", k.Template)
		}
		b, err := base.bytes(k.Template)
		if err != nil {
			return "", fmt.Sprintf("the kind's template, %s, is not in the store", k.Template)
		}
		if !textFile(b) {
			return "", fmt.Sprintf("the kind's template, %s, is not a text file", k.Template)
		}
		t := strings.TrimRight(normalizeText(b), "\n")
		lines := strings.Split(t, "\n")
		// the template's frontmatter: its lines up to the closing ---
		fmEnd := -1
		if _, at, closed, has := frontmatterLines(lines); has && closed {
			fmEnd = at - 1
		}
		placed := false
		var out []string
		for i := 0; i < len(lines); i++ {
			l := lines[i]
			if strings.TrimSpace(l) == "{text}" {
				placed = true
				if in.text != "" {
					for range strings.Split(in.text, "\n") {
						origin = append(origin, 0)
					}
					out = append(out, strings.Split(in.text, "\n")...)
					continue
				}
				// no text: the line goes, and one of the blank lines around it
				if len(out) > 0 && out[len(out)-1] == "" && i+1 < len(lines) && lines[i+1] == "" {
					i++
				}
				continue
			}
			was := l
			if i > 0 && i < fmEnd {
				l = fillValue(l, vals)
			} else {
				l = fillHolders(l, vals)
			}
			if uses(l, "text") {
				// the text goes in last, so that braces it holds stay as written
				placed = true
				l = strings.ReplaceAll(l, "{text}", in.text)
			}
			if l == was {
				origin = append(origin, i+1)
			} else {
				origin = append(origin, 0)
			}
			out = append(out, l)
		}
		body = strings.Join(out, "\n")
		if !placed && in.text != "" {
			body = strings.TrimRight(body, "\n") + "\n\n" + in.text
		}
	} else {
		if in.title != "" {
			body = "# " + in.title
		}
		if in.text != "" {
			if body != "" {
				body += "\n\n"
			}
			body += in.text
		}
		// A page made without a template starts with its kind's entry headings,
		// so that its first entry has its place.
		for _, e := range k.Entries {
			if e.Upper != "" {
				if body != "" {
					body += "\n\n"
				}
				body += e.Upper
			}
		}
	}
	// The frontmatter: TopicTree's keys first, then what the template's own
	// frontmatter holds besides them.
	var fm strings.Builder
	var mine []string
	put := func(key, v string) {
		if v == "" {
			return
		}
		mine = append(mine, key)
		// An id, a day and a number are written plain, as a person writes them in a
		// page (TopicTree reads a value as the text written, never as YAML types it).
		if reID.MatchString(v) || realDate(v) || reFieldNumber.MatchString(v) {
			fm.WriteString(yamlScalar(key) + ": " + v + "\n")
		} else {
			fm.WriteString(yamlScalar(key) + ": " + yamlScalar(v) + "\n")
		}
	}
	list := func(key string, vs []string) {
		if len(vs) == 0 {
			return
		}
		mine = append(mine, key)
		yamlList(&fm, key, vs)
	}
	if k.ID != "date" {
		put("id", id)
	}
	if s.KindKey != "" {
		put(s.KindKey, k.Value())
	}
	if k.DateField != "" {
		put(k.DateField, date)
	}
	put("topic", in.topic)
	list("also", in.also)
	list("detail", in.detail)
	if k.Name == s.TodoKind {
		put(s.TodoState, in.state)
		list("owner", in.owner)
		put("recheck", in.recheck)
		put("blocked_by", in.blocked)
		put("parent", in.parent)
	}
	for _, f := range pageFields(k, s) {
		if f.Name == k.DateField {
			continue
		}
		if f.Many {
			list(f.Name, in.many[f.Name])
		} else {
			put(f.Name, in.one[f.Name])
		}
	}
	lines := strings.Split(body, "\n")
	copied := map[int]int{} // a page's line that is a template's line as written, to that line
	if head, bodyAt, closed, has := frontmatterLines(lines); has && closed {
		skip := false
		for j, l := range head {
			top := l != "" && l[0] != ' ' && l[0] != '\t' && l[0] != '-' && l[0] != '#'
			if top {
				key, _, _ := strings.Cut(l, ":")
				skip = contains(mine, strings.Trim(strings.TrimSpace(key), `"'`))
			}
			if !skip {
				if j+1 < len(origin) && origin[j+1] > 0 {
					copied[strings.Count(fm.String(), "\n")+2] = origin[j+1]
				}
				fm.WriteString(l + "\n")
			}
		}
		lines = lines[bodyAt:]
	}
	if !in.sample {
		// A value the template's own line leaves cut is the template's to repair.
		for _, cut := range frontmatterCuts(strings.Split(strings.TrimSuffix(fm.String(), "\n"), "\n")) {
			if at := copied[cut.Line]; at > 0 {
				return "", fmt.Sprintf("%s:%d: %s, and a new page copies this line of the template as it stands: fix it in the template: %s", k.Template, at, cut.what(), cut.fix())
			}
		}
	}
	text := strings.TrimLeft(strings.Join(lines, "\n"), "\n")
	if fm.Len() > 0 {
		content = "---\n" + fm.String() + "---\n" + text
	} else {
		content = text
	}
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	return content, ""
}

// ---- entries and checkboxes

// parsedPage reads a page's content as it would stand in the store: the page
// of that path among the store's pages, nil when it is not read as one.
func parsedPage(base source, p, content string) *PageFile {
	if sto := readAsOf(base); sto != nil {
		return sto.pageAlone(base, p, content)
	}
	return loadStore(base).pageAlone(base, p, content)
}

// readAs gives, for a source a write builds its change on, the store it reads
// it as, where that is a store read over some files (scoped.go) rather than
// the whole store.
var readAs = map[source]*Store{}

// readAsOf gives the store readAs holds for a source; a source whose type
// cannot be a map key (the store folder's files) is never among them.
func readAsOf(base source) *Store {
	if base == nil || !reflect.TypeOf(base).Comparable() {
		return nil
	}
	return readAs[base]
}

// itemAt is the item of a page that starts at a line (from 1), of a part.
func itemAt(pg *PageFile, part string, line int) *Item {
	for _, it := range pg.items {
		if it.Part == part && it.Pos == line {
			return it
		}
	}
	return nil
}

// entryInput is what an entry is made from.
type entryInput struct {
	title, body string
	date, hm    string            // as given; "" for the default
	vals        map[string]string // the fields given with --set
	page        string            // the page's id, for a refusal that names update
}

// sectionOf picks the entry section a write goes to: the one --section
// names by its upper line, or the kind's only one.
func sectionOf(k *PageKind, heading string) (int, string) {
	if len(k.Entries) == 0 {
		return -1, fmt.Sprintf("the kind '%s' declares no entry section, so its pages take no entries", k.Name)
	}
	var names []string
	for _, e := range k.Entries {
		if e.Upper != "" {
			names = append(names, "'"+e.Upper+"'")
		}
	}
	if heading == "" {
		if len(k.Entries) == 1 {
			return 0, ""
		}
		return -1, fmt.Sprintf("the kind '%s' has several entry sections; name one with --section: %s", k.Name, orWords(names))
	}
	for i, e := range k.Entries {
		if e.Upper == heading {
			return i, ""
		}
	}
	if len(names) == 0 {
		return -1, fmt.Sprintf("the kind '%s' has one entry section, which no line starts: leave --section out", k.Name)
	}
	return -1, fmt.Sprintf("--section: '%s' starts no entry section of the kind '%s'; its entry sections start with %s", heading, k.Name, orWords(names))
}

// entryLine renders an entry's start line from its section's template.
func entryLine(sto *Store, k *PageKind, sec EntrySection, in entryInput, pageDate string) (line string, vals map[string]string, why string) {
	s := sto.Settings
	lt := sto.Cat.template(sec.Start)
	names, _ := holders(sec.Start)
	vals = map[string]string{}
	var fields []string
	for _, h := range names {
		if !contains(lineHolders, h) && !contains(fields, h) {
			fields = append(fields, h)
		}
	}
	for key := range in.vals {
		if !contains(fields, key) {
			holds := "none"
			if len(fields) > 0 {
				holds = strings.Join(fields, ", ")
			}
			return "", nil, fmt.Sprintf("--set %s: the entry's line, '%s', holds no {%s}; --set on an entry fills only the fields its line holds (%s), and on a task owner, recheck and blocked_by with --set state=. A page's own fields change with topictree update %s --set %s=<value>", key, sec.Start, key, holds, in.page, key)
		}
	}
	date, hm := today(s)
	for _, h := range names {
		switch h {
		case "title":
			vals[h] = in.title
		case "date":
			vals[h] = date
			if in.date != "" {
				vals[h] = in.date
			}
		case "time":
			vals[h] = hm
			if in.hm != "" {
				vals[h] = in.hm
			}
		default:
			f := s.Field(h)
			v, why := entryValue(sto, f, in.vals[h])
			if why != "" {
				return "", nil, why
			}
			if v == "" && lt.typ[h] != "" && (f == nil || f.Pending == nil) {
				return "", nil, fmt.Sprintf("the entry's line, '%s', holds {%s}, %s: give it with --set %s=<value>", sec.Start, h, aKind(lt.typ[h]), h)
			}
			vals[h] = v
		}
	}
	if in.date != "" && !contains(names, "date") {
		return "", nil, fmt.Sprintf("the entry's line, '%s', holds no {date}, so --date has nowhere to go", sec.Start)
	}
	if in.hm != "" && !contains(names, "time") {
		return "", nil, fmt.Sprintf("the entry's line, '%s', holds no {time}, so --time has nowhere to go", sec.Start)
	}
	line = strings.TrimRight(fillHolders(sec.Start, vals), " ")
	if _, ok := lt.matchLine(line); !ok {
		hint := "check the values given for its fields"
		if uses(sec.Start, "title") {
			hint = "change its title"
		}
		return "", nil, fmt.Sprintf("the entry's line as written, '%s', does not read back as an entry of the template '%s'; %s", line, sec.Start, hint)
	}
	return line, vals, ""
}

// entryValue checks a supplied line field and gives its spelling for writing.
func entryValue(sto *Store, f *Field, v string) (string, string) {
	if f == nil {
		return v, ""
	}
	if f.Pending != nil && (v == "" || v == *f.Pending) {
		return *f.Pending, ""
	}
	if v == "" {
		return "", ""
	}
	switch f.Type {
	case "number", "date", "time":
		if valueOfType(f.Type, v) == "" || (f.Type == "date" && !realDate(v)) {
			return "", fmt.Sprintf("--set %s: '%s' is not %s", f.Name, v, aKind(f.Type))
		}
	case "list":
		if lf := sto.Lists.Fields[f.Name]; lf != nil {
			lv := lf.Lookup(v)
			switch {
			case lv == nil:
				return "", fmt.Sprintf("--set %s: '%s' is not a value of %s", f.Name, v, lf.Path)
			case lv.Retired:
				return "", fmt.Sprintf("--set %s: '%s' is retired in %s: it takes no new entries", f.Name, lv.Name, lf.Path)
			}
			v = lv.Name
		}
	case "link":
		if !isLink(v) {
			return "", fmt.Sprintf("--set %s: '%s' is not a link", f.Name, v)
		}
	}
	return v, ""
}

// pageLines splits a page's content into its lines, without the empty one a
// final line break leaves.
func pageLines(content string) []string {
	return strings.Split(strings.TrimSuffix(content, "\n"), "\n")
}

// blank says whether a line holds only white space.
func blank(l string) bool { return strings.TrimSpace(l) == "" }

// withEntry gives a page's content with a new entry in a section: after the
// section's last entry, or at the section's end when it has none, never
// inside a protected section. It returns the line the entry starts at
// (from 1), or why it cannot be placed.
func withEntry(sto *Store, base source, pg *PageFile, si int, in entryInput) (content string, at int, shown string, why string) {
	k := pg.Kind
	sec := k.Entries[si]
	c := sto.Cat
	bm := mapBody(pg)
	n := len(pg.Lines)
	for n > 0 && pg.Lines[n-1] == "" {
		n-- // the empty line after the final line break is no line of the page
	}
	lo, hi := pg.Body, n
	if sec.Upper != "" {
		up := c.template(sec.Upper)
		lo = -1
		for i := pg.Body; i < n; i++ {
			if _, ok := up.matchLine(pg.Lines[i]); ok && !bm.code[i] {
				lo = i + 1
				break
			}
		}
		if lo < 0 {
			return "", 0, "", fmt.Sprintf("%s has no line '%s', which starts that entry section; add the line by hand and check the page in with topictree checkin %s", pg.Path, sec.Upper, shellWords([]string{pg.Path}))
		}
	}
	if sec.Lower != "" {
		low := c.template(sec.Lower)
		for i := lo; i < n; i++ {
			if _, ok := low.matchLine(pg.Lines[i]); ok && !bm.code[i] {
				hi = i
				break
			}
		}
	}
	if sec.Upper != "" {
		hi = sectionEnd(pg, bm, c.template(sec.Start), lo, hi)
	}
	// The section runs to where another section starts (stop); its first part
	// ends where a protected or a checkbox section begins (end).
	end, stop := -1, lo
	for stop < hi {
		l := pg.Lines[stop]
		if !bm.code[stop] {
			other := false
			for sj, o := range k.Entries {
				if sj != si && o.Upper != "" {
					if _, ok := c.template(o.Upper).matchLine(l); ok {
						other = true
					}
				}
			}
			if other {
				break
			}
			if bm.guarded[stop] && end < 0 {
				end = stop
			}
		}
		stop++
	}
	if end < 0 {
		end = stop
	}
	line, vals, why := entryLine(sto, k, sec, in, pg.Date)
	if why != "" {
		return "", 0, "", why
	}
	// The minute the clock gives is the minute of the confirmation where the
	// write is kept as a proposal: the confirm text names it, and does not write it.
	// So is the day: an entry whose line holds the date takes the day of the
	// write unless --date gives one, and a proposal confirmed on a later day
	// would otherwise never carry the text it was shown with.
	shown = line
	clockMinute, clockDay := in.hm == "" && uses(sec.Start, "time"), in.date == "" && uses(sec.Start, "date")
	if clockMinute || clockDay {
		v := map[string]string{}
		for key, x := range vals {
			v[key] = x
		}
		if clockMinute {
			v["time"] = "<the minute of the write>"
		}
		if clockDay {
			v["date"] = "<the day of the write>"
		}
		shown = strings.TrimRight(fillHolders(sec.Start, v), " ")
	}
	// A time-anchored entry's minute is its id: one per page.
	start := c.template(sec.Start)
	entries := c.findEntries(pg, bm)
	if k.ID == "date" && start.firstTyped == "time" {
		for _, e := range entries {
			if e.anchored && e.caps["time"] == vals["time"] {
				hint := "use another minute with --time <hh>:<mm>"
				if t, err := time.Parse("15:04", vals["time"]); err == nil && vals["time"] != "23:59" {
					hint = "use the next minute: --time " + t.Add(time.Minute).Format("15:04")
				}
				return "", 0, "", fmt.Sprintf("%s has an entry at %s already (%s#%s); %s", pg.ID, vals["time"], pg.ID, vals["time"], hint)
			}
		}
	}
	pos := end
	for pos > lo && blank(pg.Lines[pos-1]) {
		pos--
	}
	for _, e := range entries {
		if e.start >= lo && e.start < stop {
			pos = e.end // after the section's last entry, also one that stands after a protected section
		}
	}
	add := []string{line}
	if in.body != "" {
		add = append(add, strings.Split(in.body, "\n")...)
	}
	heading := strings.HasPrefix(line, "#")
	var out []string
	out = append(out, pg.Lines[:pos]...)
	if heading && pos > 0 && !blank(pg.Lines[pos-1]) {
		out = append(out, "")
	}
	at = len(out) + 1
	out = append(out, add...)
	if heading && pos < n && !blank(pg.Lines[pos]) {
		out = append(out, "")
	}
	out = append(out, pg.Lines[pos:n]...)
	content = strings.Join(out, "\n") + "\n"
	// The page is read back: the entry stands where it was written, whole.
	back := parsedPage(base, pg.Path, content)
	if back == nil {
		return "", 0, "", pg.Path + " would no longer be read as a page"
	}
	it := itemAt(back, "entry", at)
	under := "its section"
	if sec.Upper != "" {
		under = "'" + sec.Upper + "'"
	}
	if it == nil || it.Invalid {
		return "", 0, "", fmt.Sprintf("the entry written under %s is not read as an entry", under)
	}
	if want := strings.Join(add, "\n"); strings.TrimRight(it.Text, "\n") != strings.TrimRight(want, "\n") {
		return "", 0, "", fmt.Sprintf("the entry written under %s does not read back whole: a line of its text reads as another entry or as a section's boundary", under)
	}
	return content, at, shown, ""
}

// boxSection picks the checkbox section a write goes to.
func boxSection(k *PageKind, heading string) (string, string) {
	var names []string
	for _, h := range k.Checkboxes {
		names = append(names, "'"+h+"'")
	}
	switch {
	case len(k.Checkboxes) == 0:
		return "", fmt.Sprintf("the kind '%s' lists no checkbox section, so its pages take no checkboxes", k.Name)
	case heading == "" && len(k.Checkboxes) == 1:
		return k.Checkboxes[0], ""
	case heading == "":
		return "", fmt.Sprintf("the kind '%s' has several checkbox sections; name one with --section: %s", k.Name, orWords(names))
	case !contains(k.Checkboxes, heading):
		return "", fmt.Sprintf("--section: '%s' is no checkbox section of the kind '%s'; its checkbox sections are %s", heading, k.Name, orWords(names))
	}
	return heading, ""
}

// withBox gives a page's content with a new open checkbox at the end of a
// checkbox section, and the line it stands at (from 1).
func withBox(base source, pg *PageFile, heading, text string) (content string, at int, why string) {
	bm := mapBody(pg)
	n := len(pg.Lines)
	for n > 0 && pg.Lines[n-1] == "" {
		n--
	}
	head := -1
	for i := pg.Body; i < n; i++ {
		if bm.level[i] > 0 && strings.TrimRight(pg.Lines[i], " \t") == heading {
			head = i
			break
		}
	}
	if head < 0 {
		return "", 0, fmt.Sprintf("%s has no line '%s', the heading of that checkbox section; add the line by hand and check the page in with topictree checkin %s", pg.Path, heading, shellWords([]string{pg.Path}))
	}
	end := head + 1
	for end < n && (bm.level[end] == 0 || bm.level[end] > bm.level[head]) {
		end++
	}
	pos := end
	for pos > head+1 && blank(pg.Lines[pos-1]) {
		pos--
	}
	var out []string
	out = append(out, pg.Lines[:pos]...)
	if pos > head+1 && reListItem.FindString(pg.Lines[pos-1]) == "" {
		out = append(out, "") // after a paragraph, not after a list
	}
	at = len(out) + 1
	out = append(out, "- [ ] "+text)
	if pos < n && !blank(pg.Lines[pos]) {
		out = append(out, "")
	}
	out = append(out, pg.Lines[pos:n]...)
	content = strings.Join(out, "\n") + "\n"
	back := parsedPage(base, pg.Path, content)
	if back == nil {
		return "", 0, pg.Path + " would no longer be read as a page"
	}
	if it := itemAt(back, "checkbox", at); it == nil || it.Invalid {
		return "", 0, fmt.Sprintf("the checkbox written under '%s' is not read as a checkbox", heading)
	}
	return content, at, ""
}

// ---- the gate

// sampleValue is a value of a field's type, for the gate's page.
func sampleValue(sto *Store, f *Field) string {
	switch f.Type {
	case "date":
		return "2000-01-01"
	case "time":
		return "09:00"
	case "number":
		if f.Min != "" {
			return f.Min
		}
		return "1"
	case "list":
		if lf := sto.Lists.Fields[f.Name]; lf != nil {
			for _, v := range lf.Values {
				if !v.Retired {
					return v.Name
				}
			}
		}
		return "sample"
	case "link":
		return "[[sample]]"
	}
	return "sample"
}

// gateWhy says why a kind takes no generated writes, "" when it does. The
// gate is open when a page made from the kind's declaration, with sample
// values and an entry in each entry section, reads back with no invalid line,
// and when, where the kind has pages, one of them reads without an invalid
// line. It fails closed.
func gateWhy(sto *Store, base source, k *PageKind) string {
	const closed = "the kind '%s' takes no generated writes: %s"
	// A page that reads clean opens the gate, whichever it is: those read
	// already are asked first.
	for _, pg := range sto.Cat.Pages {
		if pg.Kind.Name == k.Name && readsClean(pg) {
			return ""
		}
	}
	pages := sto.Cat.indexed().ofKind(k.Name)
	clean := len(pages) == 0
	for _, pg := range pages {
		clean = clean || readsClean(pg)
	}
	if !clean {
		what := "none of its pages reads clean"
		if len(pages) == 1 {
			what += " (" + pages[0].Path + " holds a line read as invalid; topictree check lists it)"
		} else {
			what += " (each holds a line read as invalid; topictree check lists them)"
		}
		return fmt.Sprintf(closed, k.Name, what+". A kind's writes open once one of its pages reads without an invalid line")
	}
	if len(pages) > 0 {
		return "" // where a kind has a page, one that reads clean opens the gate
	}
	fix := ". Fix the kind in " + settingsFile + "; until then write its pages by hand and check them in with topictree checkin"
	s := sto.Settings
	in := pageInput{title: "topictree-gate-sample", date: "2000-01-01", sample: true, one: map[string]string{}, many: map[string][]string{}}
	if k.Topic == "required" {
		if vs := sto.Lists.Tree.Values; len(vs) > 0 {
			in.topic = vs[0].Name
		}
	}
	for _, f := range pageFields(k, s) {
		if f.Required && !f.Many && f.Name != k.DateField {
			in.one[f.Name] = sampleValue(sto, f)
		}
	}
	p := pagePath(k, in.date, in.title)
	if _, err := base.bytes(p); err == nil {
		return "" // a file stands where the sample would: the store's pages decide
	}
	content, why := buildPage(sto, base, k, in, "20000101-000000-sample-0000")
	if why != "" {
		return fmt.Sprintf(closed, k.Name, why+fix)
	}
	// A section whose first line the template lacks gets it: the gate reads the
	// declaration, not the template's completeness.
	for _, e := range k.Entries {
		if e.Upper == "" {
			continue
		}
		up := sto.Cat.template(e.Upper)
		found := false
		for _, l := range pageLines(content) {
			if _, ok := up.matchLine(l); ok {
				found = true
			}
		}
		if !found {
			content = strings.TrimRight(content, "\n") + "\n\n" + fillHolders(e.Upper, map[string]string{"title": "Sample", "date": "2000-01-01", "time": "09:00"}) + "\n"
		}
	}
	for i, e := range k.Entries {
		pg := sto.pageAlone(base, p, content)
		if pg == nil || pg.Kind.Name != k.Name {
			return fmt.Sprintf(closed, k.Name, "a page made from its declaration, at "+p+", is not read as a page of the kind"+fix)
		}
		ein := entryInput{title: "Sample entry", body: "Sample text.", date: "2000-01-01", hm: fmt.Sprintf("09:%02d", i), vals: map[string]string{}}
		names, _ := holders(e.Start)
		if !contains(names, "date") {
			ein.date = ""
		}
		if !contains(names, "time") {
			ein.hm = ""
		}
		for _, h := range names {
			if f := s.Field(h); f != nil && !contains(lineHolders, h) {
				ein.vals[h] = sampleValue(sto, f)
			}
		}
		next, _, _, why := withEntry(sto, base, pg, i, ein)
		if why != "" {
			return fmt.Sprintf(closed, k.Name, "a page made from its declaration does not read back as written ("+why+")"+fix)
		}
		content = next
	}
	pg := sto.pageAlone(base, p, content)
	if pg == nil || pg.Kind.Name != k.Name {
		return fmt.Sprintf(closed, k.Name, "a page made from its declaration, at "+p+", is not read as a page of the kind"+fix)
	}
	for _, it := range pg.items {
		if it.Invalid {
			return fmt.Sprintf(closed, k.Name, fmt.Sprintf("a page made from its declaration reads back with an invalid line (%s)", it.Head)+fix)
		}
	}
	return ""
}

// readsClean says whether a page reads with no invalid line.
func readsClean(pg *PageFile) bool {
	ok := !pg.broken
	for _, it := range pg.items {
		ok = ok && !it.Invalid
	}
	return ok
}

// noArchive refuses a generated write into a frozen or add-only folder:
// TopicTree's generated writes never go into such a file's body; a hand
// edit there is checked in with checkin, for the user's confirmation.
func noArchive(sto *Store, p string) {
	noBodyWrite3(sto.Settings, p)
}

// openGate refuses a generated write on a kind whose gate is closed.
func openGate(sto *Store, base source, k *PageKind) {
	if why := gateWhy(sto, base, k); why != "" {
		die("%s. Nothing written.", why)
	}
}

// ---- the commands

// kindNamed gives the page kind a command names.
func kindNamed(sto *Store, name string) *PageKind {
	s := sto.Settings
	if k := s.PageKind(name); k != nil {
		return k
	}
	if len(s.Kinds) == 0 {
		die("this store declares no page kinds (its %s has no kinds:), so there is no page to add; notes and decisions are records here. Nothing written.", settingsFile)
	}
	die("'%s' is not a page kind of this store; its page kinds are %s (topictree settings prints them).%s Nothing written.", name, andWords(kindNames(s.Kinds)), elsewhereNote("kind", name))
	return nil
}

// pageSets sorts the --set values of a page write into the page's keys.
// A value is written under its present name, and a retired one refused, as
// set and update do (the page-add path once lacked it).
func pageSets(sto *Store, k *PageKind, o *wopts, in *pageInput, cmd string, notes *[]string) {
	s := sto.Settings
	keys := map[string]*Field{}
	var names []string
	if k.Name == s.TodoKind {
		names = append(names, "owner", "recheck", "blocked_by")
	}
	for _, f := range pageFields(k, s) {
		if f.Name == k.DateField {
			continue // --date gives it
		}
		keys[f.Name] = f
		names = append(names, f.Name)
	}
	for _, a := range o.sets {
		f := keys[a.key]
		todoKey := k.Name == s.TodoKind && contains(todoPageKeys, a.key)
		if (todoKey && a.key == "owner") || manyListField(f) {
			rejectCommaSet(a.key, a.value)
		}
		switch {
		case a.value == "":
			die("--set %s= clears a key, and a new page has nothing to clear. Nothing written.", a.key)
		case a.key == k.DateField && k.DateField != "":
			die("--set %s: the kind's date field is given with --date <yyyy>-<mm>-<dd>. Nothing written.", a.key)
		case f != nil && f.Type == "serial":
			die("%s is the store's number field, which TopicTree gives and never changes. Nothing written.", a.key)
		case f == nil && !todoKey:
			takes := "it takes: " + strings.Join(names, ", ")
			if len(names) == 0 {
				takes = "it takes none on this kind"
			}
			die("--set %s: '%s' is not a key --set takes on a %s page; %s. Nothing written.", a.key, a.key, k.Name, takes)
		case a.key == "owner":
			in.owner = append(in.owner, presentName(sto, a.key, a.value, notes))
		case a.key == "recheck":
			in.recheck = a.value
		case a.key == "blocked_by":
			in.blocked = a.value
		case f.Many:
			in.many[a.key] = append(in.many[a.key], presentName(sto, a.key, a.value, notes))
		case in.one[a.key] != "":
			die("--set %s is given twice, and %s takes one value. Nothing written.", a.key, a.key)
		default:
			in.one[a.key] = presentName(sto, a.key, a.value, notes)
		}
	}
}

// earlier gives a node's current name where an earlier one was given.
func (sto *Store) currentName(key, v string, notes *[]string) string {
	n := sto.Cat.indexed().topicTree().resolve(v)
	if n == nil {
		return v
	}
	if n.Closed && n.Retired {
		die("%s: '%s' is retired in %s: it stays on the pages that hold it and takes no new ones. Nothing written.", key, n.Name, sto.Cat.L.Tree.Path)
	}
	if n.Name != v {
		*notes = append(*notes, fmt.Sprintf("note: '%s' is an earlier name of %s; the page names %s.", v, n.Name, n.Name))
	}
	return n.Name
}

// addPage is add <kind>, and add task (asTodo): a new page of the kind.
func addPage(kind string, o *wopts, text string, asTodo bool) {
	cmd, op := "topictree add "+kind, "add"
	var notes []string
	// The store is read over the parent named, if any: build asks it of
	// nothing else but through its lookups.
	ids := []string{}
	if v := strings.TrimSpace(o.val["--parent"]); asTodo && o.has["--parent"] && v != "" {
		ids = append(ids, v)
	}
	st.writeFiles(&fileJob{op: op, ids: ids, build: func(sto *Store, base source, j *fileJob) *fileChangeSet {
		s := sto.Settings
		var k *PageKind
		if asTodo {
			if s.TodoKind == "" {
				die("this store gives no task folder, so it holds no tasks: a paths line such as 'tasks/': {kind: task} gives it one (a change of %s, which the user confirms), or a checkbox in a page holds the todo (topictree checkbox <page id>). Nothing written.", settingsFile)
			}
			k = s.PageKind(s.TodoKind)
		} else {
			k = kindNamed(sto, kind)
			if k.Name == s.TodoKind {
				die("'%s' is this store's task kind: topictree add task writes its pages, and topictree update <task> --set state=<s> or topictree entry <task> their entries. Nothing written.", k.Name)
			}
			for _, a := range o.sets {
				if a.key != "state" {
					continue
				}
				declared := false
				for _, pf := range pageFields(k, s) {
					declared = declared || pf.Name == "state"
				}
				if !declared {
					die("--set state goes with a task: only the task kind's pages hold a state. Nothing written.")
				}
			}
			if k.Folder == "" {
				// a kind without a folder of its own gets no new pages
				die("the kind '%s' has no folder of its own, so topictree add does not make its pages: give it one with a paths entry such as '%s/': {kind: %s}, or write the page by hand and check it in with topictree checkin <path>. Nothing written.", k.Name, k.Name, k.Name)
			}
		}
		openGate(sto, base, k)
		in := pageInput{title: norm.NFC.String(strings.TrimSpace(o.val["--title"])), text: text, one: map[string]string{}, many: map[string][]string{}}
		needsTitle := uses(k.Path, "title")
		if k.Template != "" && !needsTitle {
			if b, err := base.bytes(k.Template); err == nil && uses(string(b), "title") {
				needsTitle = true
			}
		}
		// A task made without a template has its title as its # heading, which
		// tells it from an open task of its topic.
		titled := asTodo && k.Template == "" && !needsTitle
		needsTitle = needsTitle || titled
		switch {
		case in.title == "" && needsTitle:
			where := "the kind's path, " + k.Path + ", uses it"
			switch {
			case titled:
				where = "a task's title is its # heading"
			case !uses(k.Path, "title"):
				where = "the kind's template, " + k.Template + ", uses it"
			}
			die("%s needs --title '<text>': %s. Nothing written.", cmd, where)
		case strings.Contains(in.title, "\n"):
			die("--title takes one line. Nothing written.")
		case in.title != "" && !needsTitle && k.Template != "":
			die("--title has nowhere to go: neither the kind's path, %s, nor its template, %s, holds {title}. Leave it out. Nothing written.", k.Path, k.Template)
		case in.title != "" && uses(k.Path, "title"):
			if why := unsafeTitle(in.title); why != "" {
				if strings.HasPrefix(why, "the title is") || strings.HasPrefix(why, "its file name") {
					die("--title: %s. Choose another title: a page's file name is always its title. Nothing written.", why)
				}
				die("--title: '%s' cannot be a file name: %s. Choose another title: a page's file name is always its title. Nothing written.", in.title, why)
			}
		}
		if d := o.val["--date"]; d != "" {
			switch {
			case !realDate(d):
				die("--date takes a day written <yyyy>-<mm>-<dd>; got '%s'. Nothing written.", d)
			case !datedKind(k):
				die("--date has nowhere to go: the kind '%s' has no date field and no date in its path. Nothing written.", k.Name)
			}
			in.date = d
		} else {
			in.date, _ = today(s)
		}
		// The placing keys, by the kind's topic role.
		t := strings.TrimSpace(o.val["--topic"])
		switch {
		case k.Topic == "none" && (o.has["--topic"] || o.has["--also"] || o.has["--detail"]):
			die(topiclessKind+" --topic, --also and --detail do not go with it. Nothing written.", k.Name)
		case k.Topic == "required" && t == "":
			die("%s needs --topic <t>: %s page names its main topic, a node of the store's tree (topictree topic list prints it). Nothing written.", cmd, aKind(k.Name))
		case strings.Contains(t, ","):
			die("--topic takes one topic; name the others with --also <t>,<t>. Nothing written.")
		}
		if t != "" {
			in.topic = sto.currentName("topic", t, &notes)
		}
		for _, v := range once(splitList(o.val["--also"])) {
			in.also = append(in.also, sto.currentName("also", v, &notes))
		}
		for _, v := range once(splitList(o.val["--detail"])) {
			in.detail = append(in.detail, sto.currentName("detail", v, &notes))
		}
		if state := o.val["--state"]; state != "" {
			if stateCategory(s, state) == "" {
				var all []string
				for _, sv := range s.States {
					all = append(all, sv.Value)
				}
				die("--set state: '%s' is not a state of this store; its states are %s. Nothing written.", state, strings.Join(all, ", "))
			}
			in.state = state
		}
		pageSets(sto, k, o, &in, cmd, &notes)
		// A task: its state always written, a parent, a number,
		// and no second open task of its topic and title.
		number, numberField := "", (*Field)(nil)
		if asTodo {
			if in.state == "" {
				in.state = firstOpen(s)
			}
			if v := strings.TrimSpace(o.val["--parent"]); o.has["--parent"] {
				p := parentTask(sto, v, "--parent")
				if ps := p.stateOrFirst(s); isClosed(stateCategory(s, ps)) {
					die("the parent %s is closed (%s), and a new task does not go under a closed one: reopen it first (topictree update %s --set state=%s, with the text on stdin), or leave --parent out. Nothing written.", v, ps, v, firstOpen(s))
				}
				in.parent = p.ID
			}
		}
		// A kind the store's number field is allowed on takes the next number of
		// its series.
		if numberField = serialOf(s, k); numberField != nil {
			number = nextNumber(sto.Cat, numberField, pickSeries(numberField, o))
			in.one[numberField.Name] = number
		} else if o.has["--series"] {
			die("--series goes with a number field (type: serial), and this store declares none for the kind '%s'. Nothing written.", k.Name)
		}
		id, _, _ := sto.allocID(st.host)
		var numbered map[string]string
		if numberField != nil {
			numbered = map[string]string{numberField.Name: number}
			allocated.number = number
		}
		p := pagePath(k, in.date, in.title, numbered)
		if k.ID == "date" {
			if pg := sto.Cat.indexed().holders(k.Name + "-" + in.date).keeper(); pg != nil {
				die("the %s page of %s exists already: %s (%s); topictree entry %s adds to it. Nothing written.", k.Name, in.date, pg.Path, pg.ID, pg.ID)
			}
			id = k.Name + "-" + in.date
		}
		if _, err := base.bytes(p); err == nil {
			die("%s exists already; choose another title. Nothing written.", p)
		}
		for _, f := range base.allFiles() {
			if f != p && strings.EqualFold(f, p) {
				die("%s would differ from %s only in letter case, which is one file name on Windows; choose another title. Nothing written.", p, f)
			}
		}
		// a new file is written by the route in every mode
		content, why := buildPage(sto, base, k, in, id)
		if why != "" {
			die("%s. Nothing written.", why)
		}
		content = presentNames(sto, k, content, &notes) // a template's values too
		if len(k.Protected) > 0 && in.text != "" {
			// The text goes where the template holds {text}, else after the template's
			// own text; never into a protected section.
			bare := in
			bare.text = ""
			empty, _ := buildPage(sto, base, k, bare, id)
			with, without := sectionTexts(content, k.Protected), sectionTexts(empty, k.Protected)
			for _, h := range k.Protected {
				if with[h] != without[h] {
					die("the page's text would go into the protected section '%s': the kind's template, %s, holds no {text} line and ends in that section. Give the template a {text} line where a page's text belongs, or leave the text out. Nothing written.", h, k.Template)
				}
			}
		}
		pg := parsedPage(base, p, content)
		if pg == nil || pg.Kind.Name != k.Name {
			die("the new page, %s, would not be read as %s page: check the kind's path and template in %s. Nothing written.", p, aKind(k.Name), settingsFile)
		}
		// No second open task of a topic and title, the title as the page
		// holds it (its # heading, which a template may write)
		if asTodo {
			refuseMissingTaskNeeds(s, pg, in.state, true)
			if twin := openTwin(sto, in.topic, pg.Title); twin != nil {
				die("%s (%s) is an open task with this topic and title; a second is not added. Close that one first, or give this one a title of its own. Nothing written.", taskName(s, twin), twin.Path)
			}
			allocated.id = id // followed to the push: a repeat may arrive meanwhile
		}
		head := in.title
		if head == "" {
			head = pg.Title
		}
		title := j.op + " " + k.Name
		var topics []string
		if in.topic != "" {
			title += " " + in.topic
			topics = append(topics, in.topic)
		}
		topics = append(topics, in.also...)
		done := fmt.Sprintf("Added %s %s (%s)", k.Name, id, p)
		switch {
		case asTodo && number != "":
			head = number + " " + head
			done = fmt.Sprintf("Added task %s (%s, %s)", number, id, p)
		case asTodo:
			done = fmt.Sprintf("Added task %s (%s)", id, p)
		case number != "":
			done = fmt.Sprintf("Added %s %s (%s, %s)", k.Name, number, id, p)
		}
		if in.parent != "" {
			done += " under " + strings.TrimSpace(o.val["--parent"])
		}
		// The id is given when the page is written: a proposal's text names it, and
		// does not write it (what the confirmation's time decides is not in the text).
		// So is a number, which the store's numbers then decide.
		vary := map[string]string{}
		if k.ID != "date" {
			vary["id: "+id] = "id: <given when the page is written>"
		}
		if number != "" {
			vary[numberField.Name+": "+number] = numberField.Name + ": <given when the page is written>"
		}
		return &fileChangeSet{ops: []fileOp{{path: p, op: "add", new: []byte(content), vary: vary}}, title: title + ": " + summary(head),
			topics: topics, done: done, show: true, notes: notes}
	}})
}

// cmdAdd is topictree add <kind>.
func cmdAdd(args []string) {
	cmdAdd3(args) // format 2 is gone: format 3's add and entry
}

// norm0 trims the blank lines around an optional text.
func norm0(t string) string { return strings.Trim(t, "\n") }

// pageByID finds the page an id names, as HEAD holds the store.
func pageNamed(sto *Store, id string) *PageFile {
	if pg := sto.Cat.pageByID[id]; pg != nil {
		return pg
	}
	// A task is also named by its number, looked up exactly.
	switch ps := pagesNumbered(sto.Cat, id); {
	case len(ps) == 1:
		return ps[0]
	case len(ps) > 1:
		var ids []string
		for _, pg := range ps {
			ids = append(ids, pg.ID+" ("+pg.Path+")")
		}
		die("%s is the number of %d pages, %s: name the one meant by its id. Nothing written.", id, len(ps), andWords(ids))
	}
	if r := sto.Cat.ByID[id]; r != nil {
		die("%s is a record, not a page: an entry goes into a page of a declared kind. Nothing written.", id)
	}
	if serialField(sto.Settings) != nil {
		die("no page has the id %s, and no task the number %s; topictree find --part page lists the pages, and topictree add <kind> makes one.%s Nothing written.", id, id, elsewhereNote("id", id))
	}
	if len(sto.Settings.Kinds) == 0 {
		die("this store declares no page kinds, so no page has the id %s. Nothing written.", id)
	}
	die("no page has the id %s; topictree find --part page lists the pages, and topictree add <kind> makes one.%s Nothing written.", id, elsewhereNote("id", id))
	return nil
}

// splitEntryText splits an entry's text: its first line is the entry's title
// where the section's line holds {title}; the rest is its text.
func splitEntryText(sec EntrySection, text string) (title, body string) {
	if !uses(sec.Start, "title") {
		return "", text
	}
	title, body, _ = strings.Cut(text, "\n")
	return strings.TrimSpace(title), strings.Trim(body, "\n")
}

var entryOptions = []string{"--section '<heading>'", "--time <hh>:<mm>", "--date <yyyy>-<mm>-<dd>", "--set <key>=<value>"}

// addEntry is entry <page id>, and update <task> --set state=<s>: an entry
// appended to a section of the page, and for a task the state the entry sets,
// written into the page's state field in the same commit. A close clears
// each of owner and recheck when the command omits it and the state does not need it.
func addEntry(id string, o *wopts, text string) {
	// entry <id> on any page, update <task> --set state=<s>
	op := "entry"
	if o.has["--state"] {
		op = "update"
	}
	st.writeFiles(&fileJob{op: op, ids: []string{id}, build: func(sto *Store, base source, j *fileJob) *fileChangeSet {
		s := sto.Settings
		pg := pageNamed(sto, id)
		k := pg.Kind
		asTodo := k.Name == s.TodoKind
		declared := false
		for _, pf := range pageFields(k, s) {
			declared = declared || pf.Name == "state"
		}
		switch {
		case o.has["--state"] && !asTodo && declared && (strings.TrimSpace(text) != "" || o.has["--date"] || o.has["--time"] || o.has["--section"]):
			die("state is a field of %s page, which topictree update changes with no text, date, time or section: topictree update %s --set state=%s. Nothing written.", aKind(k.Name), id, o.val["--state"])
		case o.has["--state"] && !asTodo && declared:
			// the kind's own field named state, as the store now declares it
			changes := []keyChange{{key: "state", values: []string{o.val["--state"]}}}
			for _, a := range o.sets {
				changes = append(changes, keyChange{key: a.key, values: []string{a.value}})
			}
			keyed, why := rewriteKeys(base, pg.Path, pageText(pg), changes, "update")
			if why != "" {
				die("%s. Nothing written.", why)
			}
			var names []string
			for _, c := range changes {
				names = append(names, c.key)
			}
			old, _ := base.bytes(pg.Path)
			word, topics := pageTopic(pg)
			return &fileChangeSet{ops: []fileOp{{path: pg.Path, op: "change", old: old, new: []byte(keyed)}}, show: true, topics: topics,
				title: "update " + k.Name + word + ": " + strings.Join(names, ", "),
				done:  fmt.Sprintf("Changed %s on %s (%s)", strings.Join(names, ", "), id, pg.Path)}
		case o.has["--state"] && !asTodo:
			die("--set state goes with a task, and %s is %s page: only the task kind's pages hold a state. Nothing written.", id, aKind(k.Name))
		case asTodo && o.has["--state"] && strings.TrimSpace(text) == "":
			die("a task's state changes with a text that says why, which is written as its entry: give it on stdin. Nothing written.")
		case asTodo && !o.has["--state"] && hasSet(o, "state"):
			die("--set state goes with topictree update: a task's state changes with topictree update %s --set state=<s>, the text on stdin. Nothing written.", id)
		case o.has["--after-close"] && !asTodo:
			die("--after-close goes with a closed task, and %s is %s page. Nothing written.", id, aKind(k.Name))
		}
		outsideEntries(pg)
		// A task's state: the one --set state names, one of the store's values.
		// A closed task takes an entry only with a state, or as one
		// written after the close.
		state := ""
		var lateEntry, repair, restated bool // an entry after the close; a hand close's closing entry; the state the task has
		if asTodo {
			state = o.val["--state"]
			switch cat := stateCategory(s, state); {
			case state == "":
				it := sto.Cat.byID[pg.ID]
				shut := it != nil && isClosed(it.Category)
				switch {
				case shut && o.has["--after-close"]:
					lateEntry = true // never a state change
				case shut:
					die("%s is closed (%s), so an entry without a state would go unnoticed. To add it as written after the close: topictree entry %s --after-close; to reopen the task: topictree update %s --set state=%s, with the text on stdin. Nothing written.", id, it.State, id, id, firstOpen(s))
				case o.has["--after-close"]:
					die("--after-close goes with a closed task, and %s is open (%s): topictree entry %s adds its entry. Nothing written.", id, pg.stateOrFirst(s), id)
				}
			case cat == "":
				var all []string
				for _, sv := range s.States {
					all = append(all, sv.Value)
				}
				die("--set state: '%s' is not a state of this store (%s). Fix: write one of them; free text goes in the entry's text.\nNothing written.", state, joinList(all))
			}
		}
		if asTodo && state != "" && state == pg.stateOrFirst(s) {
			switch {
			case !isClosed(stateCategory(s, state)):
				restated = true // an ordinary entry
			case closedByHand(sto, pg):
				repair = true // the close left out its closing entry, which this writes
			default:
				// Asking for the closed value the task has writes nothing
				say("Already: %s is %s already, so the text was not added. To add it as an entry written after the close: topictree entry %s --after-close; to reopen the task: topictree update %s --set state=%s, with the text on stdin.", id, state, id, id, firstOpen(s))
				panic(exitErr{code: 0, msg: ""})
			}
		}
		openGate(sto, base, k)
		si, why := sectionOf(k, o.val["--section"])
		if why != "" {
			die("%s. Nothing written.", why)
		}
		sec := k.Entries[si]
		if op == "entry" && uses(sec.Start, "title") && strings.TrimSpace(text) == "" {
			const what = "entry (its first line is the entry's title, then its text)"
			if replay == nil && stdinNow() != stdinReads {
				die("pass the %s on stdin through a quoted heredoc: topictree ... <<'EOF' (text) EOF. Nothing written.", what)
			}
			die("the %s is empty. Nothing written.", what)
		}
		in := entryInput{date: o.val["--date"], hm: o.val["--time"], vals: map[string]string{}, page: id}
		in.title, in.body = splitEntryText(sec, text)
		if asTodo {
			// The mark of an entry written after the close is TopicTree's.
			if strings.HasPrefix(strings.TrimSpace(in.title), afterClose) {
				die("an entry's title that starts with '%s' is the mark of an entry written after a task's close: only topictree entry <task> --after-close writes it. Nothing written.", afterClose)
			}
			if lateEntry {
				if !uses(sec.Start, "title") {
					die("the entry line '%s' holds no {title}, so the mark of an entry written after the close has no place in it. Nothing written.", sec.Start)
				}
				in.title = afterClose + " " + in.title
			}
		}
		// A list line that ends in a mark is read as anchored: a title
		// does not bring its own.
		if reListItem.MatchString(sec.Start) {
			if _, mark := cutAnchor(" " + in.title); mark != "" {
				die("the entry's title ends in ' ^%s', which would be read as the entry's anchor: write the title without it; topictree anchor gives an entry its anchor. Nothing written.", mark)
			}
		}
		switch {
		case in.date != "" && !realDate(in.date):
			die("--date takes a day written <yyyy>-<mm>-<dd>; got '%s'. Nothing written.", in.date)
		case in.hm != "" && !clockTime(in.hm):
			die("--time takes a time of day written <hh>:<mm>, such as 09:05; got '%s'. Nothing written.", in.hm)
		}
		// With a state, a todo page's own keys go into its frontmatter;
		// every other --set fills the entry's line.
		var role []keyChange
		var notes []string
		roleCleared := map[string]bool{}
		for _, a := range o.sets {
			if state != "" && contains(todoPageKeys, a.key) {
				if a.key == "owner" {
					rejectCommaSet(a.key, a.value)
				}
				at := -1
				for i := range role {
					if role[i].key == a.key {
						at = i
					}
				}
				switch {
				case at < 0:
					role = append(role, keyChange{key: a.key, many: a.key == "owner"})
					at = len(role) - 1
				case a.key != "owner":
					die("--set %s is given twice, and it takes one value. Nothing written.", a.key)
				}
				// A name is written as the list has it now, and a retired one
				// is refused; a name given twice is one name.
				if v := a.value; v == "" {
					roleCleared[a.key] = true
				} else {
					if a.key == "owner" {
						v = presentName(sto, a.key, v, &notes)
					}
					if !contains(role[at].values, v) {
						role[at].values = append(role[at].values, v)
					}
				}
				if roleCleared[a.key] && len(role[at].values) > 0 {
					die("--set %s is both given a value and cleared; give it once. Nothing written.", a.key)
				}
				continue
			}
			if _, twice := in.vals[a.key]; twice {
				die("--set %s is given twice, and an entry's line holds it once. Nothing written.", a.key)
			}
			if state != "" && !uses(sec.Start, a.key) {
				for _, pf := range pageFields(k, s) {
					if pf.Name == a.key {
						die("--set %s is a field of the page, and with a state change --set takes the entry's own fields and owner, recheck and blocked_by: change %s with a second topictree update %s --set %s=%s. Nothing written.", a.key, a.key, id, a.key, a.value)
					}
				}
			}
			in.vals[a.key] = a.value
		}
		noArchive(sto, pg.Path)
		into, _ := headed(base, pg, sec.Upper) // the section's heading, added on its first entry
		content, at, shown, why := withEntry(sto, base, into, si, in)
		if why != "" {
			die("%s. Nothing written.", why)
		}
		// An entry equal to one the task holds (its date, its text
		// with runs of spaces as one, its fields) is written already, unless the
		// write changes the task's state.
		if asTodo && (state == "" || restated) {
			if back := parsedPage(base, pg.Path, content); back != nil {
				if nu := itemAt(back, "entry", at); nu != nil {
					for _, x := range pg.items {
						if x.Part != "entry" || x.key != nu.key {
							continue
						}
						// The keys a restated state brings are still written, with
						// no second entry.
						if len(role) > 0 {
							keyed, why := rewriteKeys(base, pg.Path, pageText(pg), role, "update")
							if why != "" {
								die("%s. Nothing written.", why)
							}
							if keyed != pageText(pg) {
								var names []string
								for _, r := range role {
									names = append(names, r.key)
								}
								old, _ := base.bytes(pg.Path)
								word, topics := pageTopic(pg)
								return &fileChangeSet{ops: []fileOp{{path: pg.Path, op: "change", old: old, new: []byte(keyed)}}, show: true, topics: topics, notes: notes,
									title: "update " + k.Name + word + ": " + strings.Join(names, ", "),
									done:  fmt.Sprintf("Changed %s on %s (%s); its entry stands already (%s)", strings.Join(names, ", "), id, pg.Path, x.ID)}
							}
						}
						say("Already: %s holds this entry (%s, %s); nothing written.", id, x.ID, pg.Path)
						panic(exitErr{code: 0, msg: ""})
					}
				}
			}
		}
		var cleared []string
		if state != "" {
			var changes []keyChange
			if pg.State != state {
				changes = append(changes, keyChange{key: s.TodoState, values: []string{state}})
			}
			changes = append(changes, role...)
			if state != pg.stateOrFirst(s) && isClosed(stateCategory(s, state)) {
				for _, key := range []string{"recheck", "owner"} {
					hv := pg.FM.Header[key]
					if hv == nil || hasSet(o, key) || s.stateNeedsKey(state, key) {
						continue
					}
					changes = append(changes, keyChange{key: key})
					value := hv.Text
					if len(hv.Items) > 0 {
						value = joinList(hv.Items)
					}
					cleared = append(cleared, strings.TrimSpace(key+" "+value))
				}
			}
			if len(changes) > 0 {
				was := strings.Count(content, "\n")
				if content, why = rewriteKeys(base, pg.Path, content, changes, "topictree update"); why != "" {
					die("%s. Nothing written.", why)
				}
				at += strings.Count(content, "\n") - was
			}
			// What the state needs, on the page's values as they then stand.
			if now := parsedPage(base, pg.Path, content); now != nil {
				refuseMissingTaskNeeds(s, now, state, false)
			}
			// Closing a page leaves its open checkboxes as they are, and says so.
			if isClosed(stateCategory(s, state)) {
				open := 0
				for _, x := range pg.items {
					if x.Part == "checkbox" && x.Category == "open" {
						open++
					}
				}
				switch {
				case open == 1:
					notes = append(notes, fmt.Sprintf("note: %s still holds 1 open checkbox, which closing the page leaves as it is.", pg.Path))
				case open > 1:
					notes = append(notes, fmt.Sprintf("note: %s still holds %d open checkboxes, which closing the page leaves as they are.", pg.Path, open))
				}
				// Closing a task with open tasks under it warns, and leaves them.
				if kids := openChildren(sto, pg); len(kids) > 0 {
					var names []string
					for _, x := range kids {
						n := numberOf(s, x)
						if n == "" {
							n = x.ID
						}
						names = append(names, n+" ("+x.Path+")")
					}
					word := "1 open task under it, which closing it leaves as it is"
					if len(kids) > 1 {
						word = fmt.Sprintf("%d open tasks under it, which closing it leaves as they are", len(kids))
					}
					notes = append(notes, fmt.Sprintf("warning: %s still has %s: %s.", id, word, strings.Join(names, ", ")))
				}
			}
		}
		// A closed task's closing entry is its last entry without the
		// mark, so a close's entry may not stand before another such entry.
		if asTodo && isClosed(stateCategory(s, state)) {
			if now := parsedPage(base, pg.Path, content); now != nil {
				if ce := closingEntry(s, now); ce != nil && ce.Pos != at {
					where := ""
					bm := mapBody(now)
					for i := ce.Pos - 1; i >= now.Body && where == ""; i-- {
						for _, e := range k.Entries {
							if e.Upper != "" && !bm.code[i] && strings.TrimRight(now.Lines[i], " \t") == e.Upper {
								where = e.Upper
							}
						}
					}
					die("the closing entry would stand before %s, and a closed task's closing entry is its last entry without the after-close mark: write the close into the section that holds that entry (--section '%s'). Nothing written.", ce.ID, where)
				}
			}
		}
		vary := map[string]string{}
		if line := pageLines(content)[at-1]; line != shown {
			vary[line] = shown
		}
		old, _ := base.bytes(pg.Path)
		back := parsedPage(base, pg.Path, content)
		eid := itemAt(back, "entry", at).ID
		head := in.title
		if head == "" {
			head = firstText(in.body)
		}
		var topics []string
		if pg.place != nil && pg.place.topic != nil {
			topics = append(topics, pg.place.topic.Name)
		}
		set := &fileChangeSet{ops: []fileOp{{path: pg.Path, op: "change", old: old, new: []byte(content), vary: vary}}, topics: topics, show: true, notes: notes}
		// update <kind> <topic> (<state>), close or drop, and entry: each title
		// keeps the topic and a task's number.
		lead, word := "", ""
		if n := numberOf(s, pg); n != "" {
			lead = n + " "
		}
		if len(topics) > 0 {
			word = " " + topics[0]
		}
		if state == "" {
			set.title = "entry " + k.Name + word + ": " + lead + summary(head)
			set.done = fmt.Sprintf("Added entry %s to %s (%s)", eid, id, pg.Path)
			return set
		}
		verb := "update " + k.Name + word + " (" + state + ")"
		switch stateCategory(s, state) {
		case "closed-done":
			verb = "close " + k.Name + word
		case "closed-cancelled":
			verb = "drop " + k.Name + word
		}
		set.title, set.body = verb+": "+lead+summary(pg.Title), text
		set.done = fmt.Sprintf("Recorded %s for %s as %s (%s)", state, id, eid, pg.Path)
		if repair {
			set.done += ": its closing entry, which the close by hand left out; nothing was cleared automatically"
		}
		if len(cleared) > 0 {
			set.done += fmt.Sprintf("; cleared: %s", strings.Join(cleared, ", "))
		}
		return set
	}})
}

// cmdEntry is topictree entry <page id>.
func cmdEntry(args []string) {
	cmdEntry3(args) // format 2 is gone: format 3's add and entry
}

// addBox is checkbox <page id>: an open checkbox appended to a checkbox
// section of the page.
func addBox(id, heading, text string) {
	const op = "checkbox"
	st.writeFiles(&fileJob{op: op, ids: []string{id}, build: func(sto *Store, base source, j *fileJob) *fileChangeSet {
		pg := pageNamed(sto, id)
		k := pg.Kind
		sec, why := boxSection(k, heading)
		if why != "" {
			die("%s. Nothing written.", why)
		}
		// A checkbox line that ends in a mark is read as anchored: a
		// text does not bring its own.
		if _, mark := cutAnchor(" " + text); mark != "" {
			die("the checkbox's text ends in ' ^%s', which would be read as the checkbox's anchor: write the text without it; topictree anchor gives a checkbox its anchor. Nothing written.", mark)
		}
		openGate(sto, base, k)
		noArchive(sto, pg.Path)
		outsideEntries(pg)
		into, _ := headed(base, pg, sec) // the section's heading, added on its first checkbox
		content, at, why := withBox(base, into, sec, text)
		if why != "" {
			die("%s. Nothing written.", why)
		}
		old, _ := base.bytes(pg.Path)
		back := parsedPage(base, pg.Path, content)
		added := itemAt(back, "checkbox", at)
		bid := added.ID
		title, topics := op+" "+k.Name, []string(nil)
		if pg.place != nil && pg.place.topic != nil {
			title += " " + pg.place.topic.Name
			topics = append(topics, pg.place.topic.Name)
		}
		// A second checkbox of one text: neither is changed by command while
		// both hold it.
		var notes []string
		for _, x := range pg.items {
			if x.Part == "checkbox" && x.Fingerprint == added.Fingerprint {
				notes = []string{fmt.Sprintf("note: %s already holds a checkbox with this text; while several hold it, each is changed by editing the file and topictree checkin, not by command.", pg.Path)}
				break
			}
		}
		return &fileChangeSet{ops: []fileOp{{path: pg.Path, op: "change", old: old, new: []byte(content)}}, title: title + ": " + summary(text),
			topics: topics, show: true, notes: notes, done: fmt.Sprintf("Added checkbox %s to %s (%s)", bid, id, pg.Path)}
	}})
}
