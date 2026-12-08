package main

import (
	"crypto/sha256"
	"encoding/hex"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Pages of the kinds a store declares, read: which files are pages and of
// which kind, their keys, ids and dates, and the entries and checkboxes in
// them. TopicTree reads pages in phase 1 and never writes them.

// maxPageSize is the largest file read as a page; like a record, a page is a
// text, and the limit keeps one stray file from slowing every command.
const maxPageSize = 1 << 20

var (
	reListItem = regexp.MustCompile(`^([ \t]*)([-*+]|[0-9]{1,9}[.)])(?:[ \t]+(.*))?$`)
	reBox      = regexp.MustCompile(`^\[(.)\](?:[ \t]+(.*))?$`)
	reBlanks   = regexp.MustCompile(`[ \t]+`)
	reHeadLine = regexp.MustCompile(`^(#{1,6})(?:[ \t]|$)`)
	// An anchor: Obsidian's block mark at the end of an item's first line, a
	// blank, a caret and letters, digits and dashes.
	reAnchor   = regexp.MustCompile(`[ \t]+\^([A-Za-z0-9-]+)[ \t]*$`)
	reAnchorID = regexp.MustCompile(`^[A-Za-z0-9-]+$`)
	// An id that names an entry or a checkbox by its place: a locator, never
	// stored. An anchored id without a suffix is stable.
	reDerived = regexp.MustCompile(`^([0-9]{8}-[0-9]{6}-[a-z0-9-]+-[0-9a-f]{4}|[a-z0-9-]+-[0-9]{4}-[0-9]{2}-[0-9]{2})(/[0-9]{4}-[0-9]{2}-[0-9]{2}/[0-9]+|/[0-9]+|#[0-9]{2}:[0-9]{2}-[0-9]+|/x/[0-9a-f]{8}(-[0-9]+)?)$`)
)

// PageFile is one page of a page kind, as read from its file.
type PageFile struct {
	Path  string
	Kind  *PageKind
	FM    *RecordFile // the frontmatter, read with the record reader's forms; its problems are the page's own
	Lines []string    // the file's lines, normalized
	Body  int         // the index of the body's first line, after the frontmatter
	ID    string      // "" when it has none
	held  string      // the id its frontmatter gives, also when another file holds it first
	Date  string
	Title string // its first level-one heading, else its file's name

	hasHeading bool

	State, StateLine           string // the todo kind's state field, as written, and its line
	Owner                      []string
	Recheck, BlockedBy         string
	recheckAt, blockedAt, stAt int
	broken                     bool // the frontmatter cannot be read: what it lacks is not said
	onPath                     bool // it sits where its kind's pattern points
	pathDate, badDate          string
	place                      *placing
	items                      []*Item // the page's item, then its entries and checkboxes in document order
}

// ---- path patterns

// pathPattern is a page kind's path pattern, compiled: each placeholder holds
// one group.
type pathPattern struct {
	re    *regexp.Regexp
	names []string
}

// compilePattern compiles a path pattern the loader accepted: {yyyy} four
// digits, {mm} and {dd} two, {date} <yyyy>-<mm>-<dd>, {title} one segment.
func compilePattern(p string) *pathPattern {
	var b strings.Builder
	b.WriteString("^")
	var names []string
	rest := p
	for rest != "" {
		i := strings.IndexByte(rest, '{')
		j := strings.IndexByte(rest, '}')
		if i < 0 || j < i {
			b.WriteString(regexp.QuoteMeta(rest))
			break
		}
		b.WriteString(regexp.QuoteMeta(rest[:i]))
		name := rest[i+1 : j]
		switch name {
		case "yyyy":
			b.WriteString(`([0-9]{4})`)
		case "mm", "dd":
			b.WriteString(`([0-9]{2})`)
		case "date":
			b.WriteString(`([0-9]{4}-[0-9]{2}-[0-9]{2})`)
		default:
			b.WriteString(`([^/]+)`)
		}
		names = append(names, name)
		rest = rest[j+1:]
	}
	b.WriteString("$")
	return &pathPattern{re: regexp.MustCompile(b.String()), names: names}
}

// match says whether the pattern points at a path. date is the full date its
// placeholders hold, "" when they hold none (a year, or a year and a month, is
// no date); bad is such a date that names no day, which matches all the same.
// A placeholder that appears twice, and {yyyy}, {mm} or {dd} beside {date},
// must agree.
func (pp *pathPattern) match(rel string) (ok bool, date, bad string) {
	if pp == nil {
		return false, "", ""
	}
	m := pp.re.FindStringSubmatch(rel)
	if m == nil {
		return false, "", ""
	}
	got := map[string]string{}
	for i, name := range pp.names {
		if prev, seen := got[name]; seen && prev != m[i+1] {
			return false, "", ""
		}
		got[name] = m[i+1]
	}
	if d, ok := got["date"]; ok {
		for _, part := range []struct {
			name     string
			from, to int
		}{{"yyyy", 0, 4}, {"mm", 5, 7}, {"dd", 8, 10}} {
			if v, ok := got[part.name]; ok && v != d[part.from:part.to] {
				return false, "", ""
			}
		}
		date = d
	} else if y, mo, d := got["yyyy"], got["mm"], got["dd"]; y != "" && mo != "" && d != "" {
		date = y + "-" + mo + "-" + d
	}
	if date != "" && !realDate(date) {
		return true, "", date
	}
	return true, date, ""
}

// kindAt gives the page kind of the folder a path lies in, or nil: a page
// kind's folder decides.
func kindAt(rel string, s *Settings) *PageKind {
	if k := s.PageKind(s.folderKind(rel)); k != nil && k.Folder != "" {
		return k
	}
	return nil
}

// pageCandidate: a Markdown file that could be a page: in no hidden folder,
// not in records/, pages/ or the lists folder, and in no path that is not read.
func pageCandidate(rel string, s *Settings) bool {
	return strings.HasSuffix(rel, ".md") && s.ownPlace(rel) == "" && !s.Unread(rel) && !hiddenPath(rel) && !s.inAsset(rel)
}

// kindByValue gives the page kind a kind_key value names in a path outside
// every page kind's folder: the task kind's pages sit only in its folder,
// so its value names no kind there. nil when it names none.
func (s *Settings) kindByValue(v string) *PageKind {
	for _, k := range s.Kinds {
		if k.Value() == v && !k.Builtin {
			return k
		}
	}
	return nil
}

// datePageID: an id of the form a kind with id: date gives its pages,
// <kind>-<yyyy>-<mm>-<dd>.
func (s *Settings) datePageID(id string) bool {
	for _, k := range s.Kinds {
		if d, ok := strings.CutPrefix(id, k.Name+"-"); ok && k.ID == "date" && realDate(d) {
			return true
		}
	}
	return false
}

// cutAnchor takes the mark off the end of an item's first line: the line
// without it, and the anchor, "" when the line holds none.
func cutAnchor(l string) (string, string) {
	if m := reAnchor.FindStringSubmatchIndex(l); m != nil {
		return l[:m[0]], l[m[2]:m[3]]
	}
	return l, ""
}

// namesItem: a value in the form of an item's id that stays where it is: a
// record's, a page's, a time-anchored entry's without a suffix, or an
// anchored entry's or checkbox's.
func (s *Settings) namesItem(id string) bool {
	if page, a, anchored := strings.Cut(id, "#^"); anchored {
		return (reID.MatchString(page) || s.datePageID(page)) && reAnchorID.MatchString(a)
	}
	if page, hm, anchored := strings.Cut(id, "#"); anchored {
		return s.datePageID(page) && clockTime(hm)
	}
	return reID.MatchString(id) || s.datePageID(id)
}

// pageFields lists the declared fields that apply on a page kind: those
// allowed on it whose name is not a key TopicTree keeps on its pages.
func pageFields(k *PageKind, s *Settings) []*Field {
	var out []*Field
	for _, f := range s.Fields {
		switch {
		case f.Kinds != nil && !contains(f.Kinds, k.Name):
		case contains(pageKeys, f.Name):
		case k.Name == s.TodoKind && (contains(todoPageKeys, f.Name) || f.Name == s.TodoState):
		case k.Builtin && f.Name == "parent":
		// TopicTree's own link on task pages, as for the keys above
		case f.Name == s.KindKey:
		default:
			out = append(out, f)
		}
	}
	return out
}

// fingerprint is an item's own text, normalized (NFC, LF, runs of spaces and
// tabs as one space, trimmed), as the first 8 hex digits of its SHA-256.
func fingerprint(text string) string {
	t := strings.ReplaceAll(text, "\r\n", "\n")
	t = strings.ReplaceAll(t, "\r", "\n")
	t = norm.NFC.String(t)
	t = strings.TrimSpace(reBlanks.ReplaceAllString(t, " "))
	sum := sha256.Sum256([]byte(t))
	return hex.EncodeToString(sum[:])[:8]
}

// idDate gives the date a record-form id carries, "" when it is no day.
func idDate(id string) string {
	m := reID.FindStringSubmatch(id)
	if m == nil {
		return ""
	}
	d := m[1][:4] + "-" + m[1][4:6] + "-" + m[1][6:]
	if !realDate(d) {
		return ""
	}
	return d
}

// ---- reading the pages

// readPages finds the store's pages and reads each: its kind, keys, id and
// date, then, once every page's id is known, its entries and checkboxes.
func (c *Catalog) readPages() {
	s := c.S
	c.pageByID = map[string]*PageFile{}
	if len(s.Kinds) == 0 {
		return
	}
	var cands []string
	for _, rel := range src.allFiles() {
		if pageCandidate(rel, s) && (s.KindKey != "" || kindAt(rel, s) != nil) {
			cands = append(cands, rel)
		}
	}
	prefetchAll(src, cands)
	for _, rel := range cands {
		if pg := c.readPage(rel); pg != nil {
			c.Pages = append(c.Pages, pg)
		}
	}
	// Two pages with one id, or a page and a record: the later page, in the
	// order of paths, keeps none.
	c.pagesHolding = map[string][]*PageFile{}
	for _, pg := range c.Pages {
		if pg.ID == "" {
			continue
		}
		pg.held = pg.ID
		c.pagesHolding[pg.ID] = append(c.pagesHolding[pg.ID], pg)
		other := ""
		switch {
		case c.ByID[pg.ID] != nil:
			other = c.ByID[pg.ID].Path
		case c.pageByID[pg.ID] != nil:
			other = c.pageByID[pg.ID].Path
		default:
			c.pageByID[pg.ID] = pg
			continue
		}
		pg.FM.add(pg.FM.at("id"), "page-id-twice", fixed(pg.ID), fixed(other))
		pg.ID = ""
	}
	for _, pg := range c.Pages {
		pg.place = c.place(pg.FM, true)
		c.pageItems(pg)
	}
	// Once every page's items are known: a blocked_by may name any of them.
	for _, pg := range c.Pages {
		if pg.BlockedBy != "" {
			c.blockedCheck(pg.FM, pg.BlockedBy, pg.blockedAt)
		}
	}
}

// pageAlone reads one file as a page, its content laid over the source the
// store was read from: the page that reading the whole store again would
// give, nil when the file would not be read as a page. Only this file is
// read; what the page takes from the others (its id held first elsewhere, the
// topics it names, what its blocked_by and parent name, a serial value held
// twice) comes from the lookups of the store as read. It follows readPages
// and the steps of loadCatalog after it, for one page.
func (sto *Store) pageAlone(base source, p, content string) *PageFile {
	c0 := sto.Cat
	if c0 == nil {
		return nil
	}
	l := c0.indexed()
	was := l.pageAt(p)
	if b, err := base.bytes(p); err == nil && string(b) == content {
		return was // the file as the store holds it
	}
	s := c0.S
	if len(s.Kinds) == 0 || !pageCandidate(p, s) || (s.KindKey == "" && kindAt(p, s) == nil) {
		return nil
	}
	// The steps write what they find into the catalog: a copy takes it, and
	// the store as read is left as it is.
	c := *c0
	c.pageProblems, c.byID, c.dupAnchor = nil, map[string]*Item{}, map[string]bool{}
	var pg *PageFile
	keep := unnormal
	unnormal = map[string][]string{}
	withSource(overlay(base, p, []byte(content)), func() { pg = c.readPage(p) })
	unnormal = keep
	if pg == nil {
		return nil
	}
	// holding is the page that keeps an id among the pages with this one in
	// place of the file as it was: the first by path, none when a record
	// holds the id.
	holding := func(id string) *PageFile {
		if id == "" {
			return nil
		}
		h := l.holders(id)
		if h.record != nil {
			return nil
		}
		var first *PageFile
		if pg.held == id {
			first = pg
		}
		for _, x := range h.pages {
			if !samePage(x, was) && (first == nil || x.Path < first.Path) {
				first = x
			}
		}
		return first
	}
	if pg.ID != "" {
		pg.held = pg.ID
		other := ""
		if r := l.holders(pg.ID).record; r != nil {
			other = r.Path
		} else if h := holding(pg.ID); h != pg {
			other = h.Path
		}
		if other != "" {
			pg.FM.add(pg.FM.at("id"), "page-id-twice", fixed(pg.ID), fixed(other))
			pg.ID = ""
		}
	}
	pg.place = c.place(pg.FM, true)
	c.pageItems(pg)
	if b := pg.BlockedBy; b != "" {
		// What blocked_by names, among the other pages' items and this one's.
		// The items of the file as it was are gone.
		gone := was != nil && was.ID != "" && strings.HasPrefix(b, was.ID+"#")
		held := l.holders(b)
		own, dup := c.byID[b], c.dupAnchor[b] || (held.anchors && !gone)
		if x := held.item; own == nil && x != nil && (x.Page == nil || !samePage(x.Page, was)) {
			own = x
		}
		c.ByID, c.byID, c.dupAnchor, c.pageByID = map[string]*RecordFile{}, map[string]*Item{}, map[string]bool{}, map[string]*PageFile{}
		if held.record != nil {
			c.ByID[b] = held.record
		}
		if own != nil {
			c.byID[b] = own
		}
		if dup {
			c.dupAnchor[b] = true
		}
		if h := holding(b); h != nil {
			c.pageByID[b] = h
		}
		c.blockedCheck(pg.FM, b, pg.blockedAt)
	}
	c.serialAlone(l, pg, was)
	if v := parentOfPage(pg); v != "" && s.TodoKind != "" && pg.Kind.Name == s.TodoKind {
		if h := holding(v); h == nil || h.Kind.Name != s.TodoKind {
			pg.FM.add(pg.FM.at("parent"), "page-parent", v)
		}
	}
	for _, it := range pg.items {
		it.Reach = reach(it.Place)
		if it.Part == "page" {
			it.Problems = pg.FM.Problems
		}
	}
	return pg
}

// samePage says whether two pages are the page of one path: the lookups of a
// store read over some files may give a page read a second time.
func samePage(a, b *PageFile) bool {
	return a == b || (a != nil && b != nil && a.Path == b.Path)
}

// blockedCheck holds a blocked_by value to what it may name: an item that
// stays where it is (a record, a page, a time-anchored entry), or a link.
func (c *Catalog) blockedCheck(r *RecordFile, b string, line int) {
	switch {
	case c.S.namesItem(b):
		if c.ByID[b] != nil || c.pageByID[b] != nil || c.byID[b] != nil {
			return
		}
		if c.dupAnchor[b] { // an item that exists, named by its place among those of one anchor
			r.add(line, "rec-derived-anchor", fixed("blocked_by"), b)
			return
		}
		if len(c.S.Kinds) > 0 {
			r.add(line, "rec-ref-page", fixed("blocked_by"), fixed(b))
		} else {
			r.add(line, "rec-ref", fixed("blocked_by"), fixed(b))
		}
	case reDerived.MatchString(b):
		if strings.Contains(b, "#") { // a second entry at one minute: it takes no anchor
			r.add(line, "rec-derived-minute", fixed("blocked_by"), b)
		} else {
			r.add(line, "rec-derived", fixed("blocked_by"), b)
		}
	case !isLink(b):
		r.add(line, "rec-blocked", b)
	}
}

// templateCuts reports the values an inline comment cuts short in the
// frontmatter of each kind's template: a new page copies such a line as it
// stands.
func (c *Catalog) templateCuts() {
	seen := map[string]bool{}
	for _, k := range c.S.Kinds {
		t := k.Template
		if t == "" || seen[t] || c.S.Unread(t) {
			continue
		}
		seen[t] = true
		if slices.ContainsFunc(c.Pages, func(pg *PageFile) bool { return pg.Path == t }) {
			continue // a page as well: its own problems name it
		}
		b, err := src.bytes(t)
		if err != nil || !textFile(b) || len(b) > maxPageSize {
			continue
		}
		head, _, closed, has := frontmatterLines(strings.Split(normalizeText(b), "\n"))
		if !has || !closed {
			continue
		}
		for _, cut := range frontmatterCuts(head) {
			c.pageProblems = append(c.pageProblems, newProblem(t, cut.Line, valueCut, cut.Key))
		}
	}
}

// readPage reads one file that could be a page. It gives nil when the file
// is not a page; a problem that keeps a file where a kind points from being
// read is noted all the same.
func (c *Catalog) readPage(rel string) *PageFile {
	s := c.S
	at := kindAt(rel, s)
	if s.KindKey == "" && at == nil {
		return nil // no kind points here, and no key could name one
	}
	text, missing, notPlain, tooLarge := readPlainLimited(rel, maxPageSize)
	switch {
	case missing:
		return nil
	case notPlain != "":
		if at != nil {
			c.pageProblems = append(c.pageProblems, newProblem(rel, 1, "rule-plain", fixed(notPlain)))
		}
		return nil
	case tooLarge > 0:
		if at != nil {
			c.pageProblems = append(c.pageProblems, newProblem(rel, 1, "page-too-large", fixed(strconv.FormatInt(tooLarge, 10)), fixed(strconv.Itoa(maxPageSize))))
		}
		return nil
	}
	page := false
	defer func() {
		if !page { // a file of the store's own is not TopicTree's to normalize
			delete(unnormal, rel)
		}
	}()
	lines := strings.Split(text, "\n")
	r := &RecordFile{Path: rel, Header: map[string]*headerValue{}, one: map[string]string{},
		lists: map[string][]string{}, listAt: map[string][]int{}, fields: map[string]*FieldValue{}, page: true}
	head, body, closed, has := frontmatterLines(lines)
	broken, open := false, has && !closed
	switch {
	case open:
		broken = true
	case has:
		head = append([]string{}, head...)
		for i, l := range head {
			for _, ch := range lineBreakChars {
				if strings.Contains(l, ch) {
					r.add(i+2, "control", "the frontmatter", "the character is read as a blank")
					head[i] = strings.ReplaceAll(head[i], ch, " ")
				}
			}
		}
		broken = !r.header(strings.Join(head, "\n") + "\n")
	}
	// The kind: by the folder, or by the store's kind key outside every page
	// kind's folder. A frontmatter that cannot be read may still name the
	// kind on a line of its own.
	pk := at
	if key := s.KindKey; key != "" {
		// A page kind's folder decides, and a value that differs from it, or
		// none, is a format problem; elsewhere the value decides.
		hv := r.Header[key]
		value, plain := "", false
		switch {
		case hv != nil && hv.Shape == "a single value" && !hv.Empty:
			value, plain = hv.Text, true
		case broken:
			value, plain = keyLine(head, key)
		}
		switch {
		case pk != nil:
			switch {
			case plain && value == pk.Value():
			case plain:
				r.add(r.at(key), "page-folder-kind-other", fixed(key), value, fixed(aKind(pk.Name)), pk.Value())
			case hv != nil && !hv.Empty && hv.Shape != "a single value":
				r.add(hv.Line, "page-folder-kind-shape", fixed(key), fixed(hv.Shape), fixed(aKind(pk.Name)), pk.Value())
			case broken:
				r.add(1, "page-folder-kind-unread", fixed(key), fixed(aKind(pk.Name)), pk.Value())
			default:
				r.add(1, "page-folder-no-kind", fixed(key), fixed(aKind(pk.Name)), pk.Value())
			}
		case plain:
			if pk = s.kindByValue(value); pk == nil {
				if t := s.PageKind("task"); t != nil && t.Builtin && t.Value() == value {
					c.pageProblems = append(c.pageProblems, newProblem(rel, r.at(key), "page-task-outside", fixed(key), value, fixed(t.Folder)))
				}
				return nil // a value that names no kind here: the store's own file
			}
		default:
			return nil // no value outside a page kind's folder: the store's own file
		}
	}
	if pk == nil {
		return nil
	}
	page = true
	if s.KindKey != "" {
		r.readKey(s.KindKey)
	}
	pg := &PageFile{Path: rel, Kind: pk, FM: r, Lines: lines, Body: body, broken: broken}
	if open {
		r.add(1, "page-frontmatter-open")
	}
	pg.onPath, pg.pathDate, pg.badDate = pk.pattern.match(rel)
	c.pageKeys(pg)
	pg.Title = strings.TrimSuffix(path.Base(rel), ".md")
	var fc fence
	for _, l := range lines[body:] {
		var code bool
		if code, fc = fenceStep(l, fc); code {
			continue
		}
		if strings.HasPrefix(l, "# ") && strings.TrimSpace(l[2:]) != "" {
			pg.Title = strings.TrimSpace(l[2:])
			pg.hasHeading = true
			break
		}
	}
	return pg
}

// frontmatterLines finds a page's frontmatter: the lines between a first
// "---" line and the next one, and the index of the body's first line. A first
// "---" with no partner closes no frontmatter, and the whole file is the body;
// its lines up to the first blank one are given all the same, where a kind key
// may still be found.
func frontmatterLines(lines []string) (head []string, body int, closed, has bool) {
	if len(lines) == 0 || strings.TrimRight(lines[0], " \t") != "---" {
		return nil, 0, false, false
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimRight(lines[i], " \t") == "---" {
			return lines[1:i], i + 1, true, true
		}
	}
	end := 1
	for end < len(lines) && strings.TrimSpace(lines[end]) != "" {
		end++
	}
	return lines[1:end], 0, false, true
}

// keyLine finds a key written at the left margin as key: value, with one plain
// or quoted value, in a frontmatter the YAML reader could not read.
func keyLine(head []string, key string) (string, bool) {
	for _, l := range head {
		rest, ok := strings.CutPrefix(l, key+":")
		if !ok {
			continue
		}
		v := strings.TrimSpace(rest)
		quoted := strings.HasPrefix(v, `"`) || strings.HasPrefix(v, "'")
		if i := strings.Index(v, " #"); i >= 0 && !quoted {
			v = strings.TrimSpace(v[:i])
		}
		if len(v) >= 2 && quoted && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		}
		if v == "" || (!quoted && strings.ContainsAny(v[:1], "[{|>&*!")) {
			return "", false
		}
		return v, true
	}
	return "", false
}

// fence is an open code fence: its character and its length; zero when none.
type fence struct {
	ch byte
	n  int
}

// fenceStep reads one line against the fence open before it: whether the line
// is in a code block, its fences included, and the fence open after it. As
// CommonMark has them: up to three spaces, then three or more backticks or
// tildes, a backtick fence's info string holding no backtick; a closing fence
// is of the same character, at least as long, with only blanks after it.
func fenceStep(l string, open fence) (code bool, next fence) {
	ind := 0
	for ind < len(l) && ind < 4 && l[ind] == ' ' {
		ind++
	}
	if t := l[ind:]; ind <= 3 && len(t) >= 3 && (t[0] == '`' || t[0] == '~') {
		n := 0
		for n < len(t) && t[n] == t[0] {
			n++
		}
		rest := t[n:]
		switch {
		case n < 3:
		case open.n == 0 && !(t[0] == '`' && strings.ContainsRune(rest, '`')):
			return true, fence{t[0], n}
		case open.n > 0 && t[0] == open.ch && n >= open.n && strings.TrimSpace(rest) == "":
			return true, fence{}
		}
	}
	return open.n > 0, open
}

// pageKeys reads the keys TopicTree keeps on a page, the fields allowed on its
// kind, its id and its date.
func (c *Catalog) pageKeys(pg *PageFile) {
	s, r, pk := c.S, pg.FM, pg.Kind
	quiet := pg.broken
	// The keys the page reads: what keeps one from being read is said; any
	// other key is the store's own.
	var read []string
	if pk.ID != "date" {
		read = append(read, "id")
	}
	if pk.Topic != "none" {
		read = append(read, "topic", "also")
		if s.Detail {
			read = append(read, "detail")
		}
	}
	if pk.Name == s.TodoKind {
		read = append(read, s.TodoState, "owner", "recheck", "blocked_by", "parent") // parent: TopicTree's own key on task pages
	}
	for _, f := range pageFields(pk, s) {
		read = append(read, f.Name)
	}
	for _, key := range read {
		r.readKey(key)
	}
	if pk.ID == "date" {
		if r.has("id") {
			r.add(r.at("id"), "page-id-date", fixed(aKind(pk.Name)))
		}
	} else {
		switch hv := r.Header["id"]; {
		case hv == nil || hv.Empty:
			if !quiet && (hv == nil || !hv.Bad) {
				r.add(1, "page-no-id")
			}
		case hv.Shape != "a single value":
			r.single("id") // says what shape it is
		case !reID.MatchString(hv.Text):
			r.add(hv.Line, "page-id", hv.Text)
		default:
			pg.ID = hv.Text
		}
	}
	if pk.Topic == "none" {
		for _, key := range []string{"topic", "also", "detail"} {
			if hv := r.Header[key]; hv != nil {
				r.add(hv.Line, pageTopicDisallowed, fixed(pk.Name), fixed(key))
			}
		}
	} else {
		if v, _ := r.single("topic"); v != "" {
			r.one["topic"] = v
		}
		if pk.Topic == "required" && !r.has("topic") && !quiet {
			r.add(1, "page-no-topic", fixed(aKind(pk.Name)))
		}
		r.lists["also"], r.listAt["also"] = r.many("also")
		if s.Detail {
			r.lists["detail"], r.listAt["detail"] = r.many("detail")
		}
	}
	if pk.Name == s.TodoKind {
		if v, line := r.single(s.TodoState); v != "" {
			pg.State, pg.stAt = v, line
			if stateCategory(s, v) == "" {
				var all []string
				for _, sv := range s.States {
					all = append(all, sv.Value)
				}
				r.add(line, "page-state", fixed(s.TodoState), v, fixed(strings.Join(all, ", ")))
			}
		}
		owners, lines := r.many("owner")
		for i, o := range owners {
			if c.L != nil {
				if v := c.L.Owner.Lookup(o); v != nil {
					o = v.Name
				} else {
					r.add(lines[i], "rec-list-value", fixed("owner"), o, fixed(c.L.Owner.Path))
				}
			}
			pg.Owner = append(pg.Owner, o)
		}
		if v, line := r.single("recheck"); v != "" {
			pg.Recheck, pg.recheckAt = v, line
			if !realDate(v) {
				r.add(line, "rec-date", fixed("recheck"), v)
			}
		}
		pg.BlockedBy, pg.blockedAt = r.single("blocked_by")
		if v, _ := r.single("parent"); v != "" {
			r.one["parent"] = v
		}
	}
	for _, f := range pageFields(pk, s) {
		r.fields[f.Name] = r.fieldValue(f, c.L, !quiet)
	}
	// The date: the date field, else the path's date where the page sits on its
	// kind's pattern, else the date in its id; a date-derived id takes it.
	if f := pk.DateField; f != "" {
		if fv := r.fields[f]; fv != nil && fv.State == "value" {
			pg.Date = fv.One
			// Where the path holds a date as well, the two are the page's one date:
			// a difference is a problem, and the field still decides.
			if pg.onPath && pg.pathDate != "" && fv.One != pg.pathDate {
				r.add(fv.Line, "page-date-differs", fixed(f), fixed(fv.One), fixed(pg.pathDate))
			}
		}
	}
	if pg.Date == "" && pg.onPath {
		pg.Date = pg.pathDate
	}
	if pg.onPath && pg.badDate != "" {
		if pk.ID == "date" && pg.Date == "" {
			r.add(1, "page-path-date", fixed(pg.badDate))
		} else {
			r.add(1, "page-path-day", fixed(pg.badDate))
		}
	}
	switch {
	case pk.ID == "date" && pg.Date != "":
		pg.ID = pk.Name + "-" + pg.Date
	case pk.ID == "date" && !pg.onPath && pk.DateField != "":
		r.add(1, "page-no-date-id-field", fixed(aKind(pk.Name)), fixed(pk.DateField))
	case pk.ID == "date" && !pg.onPath:
		r.add(1, "page-no-date-id", fixed(aKind(pk.Name)))
	case pg.Date == "" && pg.ID != "":
		pg.Date = idDate(pg.ID)
	}
}

// ---- line templates

// lineTemplate is a line template of an entry section, compiled. Text
// placeholders ({title} and text fields) take as much as they can; typed ones
// (a date, a time, a number, a list value, a link) take only their type or the
// field's pending text. The last placeholder, when it is a text
// placeholder, may be empty, together with the space before it.
type lineTemplate struct {
	src         string
	full, lead  *regexp.Regexp
	holders     []string // the placeholder of each group of full
	leadHolders []string
	firstTyped  string            // the first typed placeholder; "" when there is none
	typ         map[string]string // a typed placeholder's type
	pending     map[string]*string
	list        map[string]*ListFile // a list field's file; nil when it has none, and any value of a list's form is taken
}

func (c *Catalog) template(t string) *lineTemplate {
	if lt, ok := c.templates[t]; ok {
		return lt
	}
	type token struct{ lit, name string }
	var toks []token
	rest := t
	for rest != "" {
		i := strings.IndexByte(rest, '{')
		j := strings.IndexByte(rest, '}')
		if i < 0 || j < i {
			toks = append(toks, token{lit: rest})
			break
		}
		if i > 0 {
			toks = append(toks, token{lit: rest[:i]})
		}
		toks = append(toks, token{name: rest[i+1 : j]})
		rest = rest[j+1:]
	}
	lt := &lineTemplate{src: t, typ: map[string]string{}, pending: map[string]*string{}, list: map[string]*ListFile{}}
	typed := func(name string) string {
		switch name {
		case "date", "time":
			return name
		case "title":
			return ""
		}
		f := c.S.Field(name)
		if f == nil || f.Type == "text" {
			return ""
		}
		lt.pending[name] = f.Pending
		if f.Type == "list" && c.L != nil {
			lt.list[name] = c.L.Fields[name]
		}
		return f.Type
	}
	group := func(name string) string {
		var re string
		switch lt.typ[name] {
		case "date":
			re = `[0-9]{4}-[0-9]{2}-[0-9]{2}`
		case "time":
			re = `[0-9]{2}:[0-9]{2}`
		case "number":
			re = `-?[0-9]+(?:\.[0-9]+)?`
		case "list":
			re = `[a-z0-9]+(?:-[a-z0-9]+)*`
		case "link":
			re = `\[\[[^\[\]]+\]\]|\[[^\]]*\]\([^\s)][^)]*\)|[A-Za-z][A-Za-z0-9+.-]+:\S+`
		default:
			return `(.+)`
		}
		if p := lt.pending[name]; p != nil {
			re += "|" + regexp.QuoteMeta(*p)
		}
		return "(" + re + ")"
	}
	lastText, firstText, lastHolder := -1, -1, -1
	for i, tk := range toks {
		if tk.lit != "" {
			continue
		}
		lastHolder = i
		if ty := typed(tk.name); ty != "" {
			lt.typ[tk.name] = ty
			if lt.firstTyped == "" {
				lt.firstTyped = tk.name
			}
		} else {
			lastText = i
			if firstText < 0 {
				firstText = i
			}
		}
	}
	// Only the last placeholder, when it is a text placeholder, may be empty.
	emptyOK := lastText >= 0 && lastText == lastHolder
	var full strings.Builder
	full.WriteString("^")
	for i, tk := range toks {
		switch {
		case tk.lit != "":
			lit := tk.lit
			if emptyOK && i+1 == lastText && strings.HasSuffix(lit, " ") {
				lit = strings.TrimSuffix(lit, " ")
			}
			full.WriteString(regexp.QuoteMeta(lit))
		case i == lastText && emptyOK:
			if i > 0 && toks[i-1].lit != "" && strings.HasSuffix(toks[i-1].lit, " ") {
				full.WriteString(`(?: (.*))?`)
			} else {
				full.WriteString(`(.*)`)
			}
			lt.holders = append(lt.holders, tk.name)
		default:
			full.WriteString(group(tk.name))
			lt.holders = append(lt.holders, tk.name)
		}
	}
	full.WriteString("$")
	lt.full = regexp.MustCompile(full.String())
	// The leading part: the literal text and typed placeholders up to the first
	// text placeholder, without its trailing space; only when it holds a typed
	// placeholder can a line be told to start like the template.
	end := len(toks)
	if firstText >= 0 {
		end = firstText
	}
	hasTyped := false
	var lead strings.Builder
	lead.WriteString("^")
	for i := 0; i < end; i++ {
		tk := toks[i]
		if tk.lit != "" {
			lit := tk.lit
			if i == end-1 {
				lit = strings.TrimRight(lit, " ")
			}
			lead.WriteString(regexp.QuoteMeta(lit))
			continue
		}
		hasTyped = true
		lead.WriteString(group(tk.name))
		lt.leadHolders = append(lt.leadHolders, tk.name)
	}
	if hasTyped && firstText >= 0 {
		lt.lead = regexp.MustCompile(lead.String())
	}
	c.templates[t] = lt
	return lt
}

// fits checks the typed values a match captured: a real day, a real time of
// day, a value of the field's list, a link, or the field's pending text.
func (lt *lineTemplate) fits(names, vals []string) (map[string]string, bool) {
	caps := map[string]string{}
	for i, name := range names {
		v := vals[i]
		if _, seen := caps[name]; !seen {
			caps[name] = v
		}
		if p := lt.pending[name]; p != nil && v == *p {
			continue
		}
		switch lt.typ[name] {
		case "date":
			if !realDate(v) {
				return nil, false
			}
		case "time":
			if !clockTime(v) {
				return nil, false
			}
		case "list":
			if lf := lt.list[name]; lf != nil && lf.Lookup(v) == nil {
				return nil, false
			}
		case "link":
			if !isLink(v) {
				return nil, false
			}
		}
	}
	return caps, true
}

// matchLine says whether a whole line matches the template, with what each
// placeholder holds.
func (lt *lineTemplate) matchLine(l string) (map[string]string, bool) {
	m := lt.full.FindStringSubmatch(l)
	if m == nil {
		return nil, false
	}
	return lt.fits(lt.holders, m[1:])
}

// startsLike says whether a line starts like the template: it matches the
// leading part.
func (lt *lineTemplate) startsLike(l string) (map[string]string, bool) {
	if lt.lead == nil {
		return nil, false
	}
	m := lt.lead.FindStringSubmatch(l)
	if m == nil {
		return nil, false
	}
	return lt.fits(lt.leadHolders, m[1:])
}

// clockTime: a time of day written <hh>:<mm>.
func clockTime(v string) bool {
	return len(v) == 5 && v[2] == ':' && v[:2] >= "00" && v[:2] <= "23" && v[3:] >= "00" && v[3:] <= "59" &&
		strings.Trim(v[:2]+v[3:], "0123456789") == ""
}

// ---- entries and checkboxes

// bodyMap is what a page's lines are, outside its frontmatter.
type bodyMap struct {
	code    []bool // in a code block, its fences included
	level   []int  // a heading's level; 0 for any other line
	guarded []bool // in a protected section or a checkbox section, its heading included
	boxes   []bool // in a checkbox section, its heading included
}

// mapBody marks a page's code blocks, headings and sections. A heading's
// section runs to the next heading of the same or a higher level; a listed
// heading is matched as the whole line.
func mapBody(pg *PageFile) *bodyMap {
	n := len(pg.Lines)
	bm := &bodyMap{code: make([]bool, n), level: make([]int, n), guarded: make([]bool, n), boxes: make([]bool, n)}
	var open fence
	for i := pg.Body; i < n; i++ {
		l := pg.Lines[i]
		if bm.code[i], open = fenceStep(l, open); bm.code[i] {
			continue
		}
		if m := reHeadLine.FindStringSubmatch(l); m != nil {
			bm.level[i] = len(m[1])
		}
	}
	mark := func(headings []string, into []bool) {
		for i := pg.Body; i < n; i++ {
			if bm.level[i] == 0 || !contains(headings, strings.TrimRight(pg.Lines[i], " \t")) {
				continue
			}
			into[i] = true
			for j := i + 1; j < n && (bm.level[j] == 0 || bm.level[j] > bm.level[i]); j++ {
				into[j] = true
			}
		}
	}
	mark(pg.Kind.Protected, bm.guarded)
	mark(pg.Kind.Checkboxes, bm.boxes)
	for i := range bm.boxes {
		bm.guarded[i] = bm.guarded[i] || bm.boxes[i]
	}
	return bm
}

// entry is one entry found in a page.
type entry struct {
	start, end int // its lines, end excluded
	caps       map[string]string
	invalid    bool
	anchored   bool
	tmpl       *lineTemplate
	anchor     string // the mark at the end of its start line, "" for none
	first      string // its start line without that mark
}

// findEntries finds the entries of every entry section of a page, in
// document order. An entry runs to the next entry start, a protected section,
// a checkbox section, its section's lower line, another section's upper line,
// or the end of the file.
func (c *Catalog) findEntries(pg *PageFile, bm *bodyMap) []*entry {
	pk := pg.Kind
	n := len(pg.Lines)
	taken := make([]bool, n)
	var all []*entry
	for si, sec := range pk.Entries {
		start := c.template(sec.Start)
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
				continue // the page has no such section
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
			hi = sectionEnd(pg, bm, start, lo, hi)
		}
		otherUpper := func(l string) bool {
			for sj, o := range pk.Entries {
				if sj != si && o.Upper != "" {
					if _, ok := c.template(o.Upper).matchLine(l); ok {
						return true
					}
				}
			}
			return false
		}
		anchored := pk.ID == "date" && start.firstTyped == "time"
		var cur *entry
		for i := lo; i < hi; i++ {
			l := pg.Lines[i]
			switch {
			case bm.code[i]:
				if cur != nil {
					cur.end = i + 1
				}
				continue
			case bm.guarded[i] || taken[i] || otherUpper(l):
				cur = nil
				continue
			}
			// A start line that is a list line may end in an anchor, which is
			// no part of what the template reads. A heading line is
			// read as written: a mark there is not an anchor until it is
			// built; so is any other line, where Obsidian's pages name
			// no place for a mark on the first line of a longer paragraph.
			bare, mark := l, ""
			if reListItem.MatchString(l) {
				bare, mark = cutAnchor(l)
			}
			if caps, ok := start.matchLine(bare); ok {
				cur = &entry{start: i, end: i + 1, caps: caps, anchored: anchored, tmpl: start, anchor: mark, first: bare}
			} else if caps, ok := start.startsLike(bare); ok {
				cur = &entry{start: i, end: i + 1, caps: caps, invalid: true, anchored: anchored, tmpl: start, anchor: mark, first: bare}
			} else {
				if cur != nil {
					cur.end = i + 1
					taken[i] = true
				}
				continue
			}
			taken[i] = true
			all = append(all, cur)
		}
	}
	for _, e := range all {
		for e.end > e.start+1 && strings.TrimSpace(pg.Lines[e.end-1]) == "" {
			e.end--
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].start < all[j].start })
	return all
}

// box is one checkbox found in a page.
type box struct {
	line, last int // its line, and its last continuation line
	indent     int
	symbol     string
	text       string
	anchor     string // the mark at the end of its line, "" for none
	parent     *box
	depth      int
	item       *Item
}

// indentWidth measures leading blanks, a tab as four columns.
func indentWidth(s string) int {
	w := 0
	for _, r := range s {
		switch r {
		case ' ':
			w++
		case '\t':
			w += 4
		default:
			return w
		}
	}
	return w
}

// findBoxes finds the checkboxes in a page's checkbox sections. A checkbox's
// parent is the checkbox it is nested under by indentation, else the page; an
// indented line right after it that is no list item continues its text.
func findBoxes(pg *PageFile, bm *bodyMap) []*box {
	type open struct {
		indent int
		b      *box
	}
	var out []*box
	var stack []open
	var last *box
	for i := pg.Body; i < len(pg.Lines); i++ {
		l := pg.Lines[i]
		if !bm.boxes[i] || bm.code[i] || bm.level[i] > 0 {
			stack, last = nil, nil
			continue
		}
		m := reListItem.FindStringSubmatch(l)
		if m == nil {
			if last != nil && strings.TrimSpace(l) != "" && indentWidth(l) > last.indent {
				last.text += "\n" + strings.TrimSpace(l)
				last.last = i
			} else {
				last = nil
			}
			continue
		}
		ind := indentWidth(m[1])
		for len(stack) > 0 && stack[len(stack)-1].indent >= ind {
			stack = stack[:len(stack)-1]
		}
		var parent *box
		for j := len(stack) - 1; j >= 0 && parent == nil; j-- {
			parent = stack[j].b
		}
		bx := reBox.FindStringSubmatch(m[3])
		if bx == nil {
			stack = append(stack, open{ind, nil})
			last = nil
			continue
		}
		own, mark := cutAnchor(" " + bx[2]) // the blank before a mark may be the one after the box
		b := &box{line: i, last: i, indent: ind, symbol: bx[1], text: strings.TrimSpace(own), anchor: mark, parent: parent}
		if parent != nil {
			b.depth = parent.depth + 1
		}
		stack = append(stack, open{ind, b})
		last = b
		out = append(out, b)
	}
	return out
}

// firstOf gives the first state value of a category, "" when there is none.
func firstOf(s *Settings, category string) string {
	for _, sv := range s.States {
		if sv.Category == category {
			return sv.Value
		}
	}
	return ""
}

// pageItems builds a page's item, then one per entry and one per checkbox.
func (c *Catalog) pageItems(pg *PageFile) {
	s, r, pk := c.S, pg.FM, pg.Kind
	bm := mapBody(pg)
	entries := c.findEntries(pg, bm)
	boxes := findBoxes(pg, bm)
	var fields []*FieldValue
	for _, f := range pageFields(pk, s) {
		fields = append(fields, r.fields[f.Name])
	}
	// What entries and checkboxes take from their page.
	var inherited []string
	if pg.place.topicRaw != "" {
		inherited = append(inherited, "topic")
	}
	if len(pg.place.also) > 0 {
		inherited = append(inherited, "also")
	}
	if len(pg.place.detail) > 0 {
		inherited = append(inherited, "detail")
	}
	// The page's own text: its body without its entries and checkboxes.
	mine := make([]bool, len(pg.Lines))
	for _, e := range entries {
		for i := e.start; i < e.end; i++ {
			mine[i] = true
		}
	}
	for _, b := range boxes {
		for i := b.line; i <= b.last; i++ {
			mine[i] = true
		}
	}
	var own []string
	for i := pg.Body; i < len(pg.Lines); i++ {
		if !mine[i] {
			own = append(own, pg.Lines[i])
		}
	}
	c.outsideLines(pg, bm, mine)
	it := &Item{Part: "page", Kind: pk.Name, ID: pg.ID, Path: pg.Path, Date: pg.Date, IDStable: pg.ID != "",
		Head: pg.Title, Text: trimBlankLines(own), Page: pg, Place: pg.place, Fields: fields, Problems: r.Problems}
	if pk.Name == s.TodoKind {
		it.Todo = true
		it.ParentID = r.one["parent"] // a task's parent task
		it.State = pg.State
		if it.State == "" {
			it.State = firstOpen(s)
		}
		it.Category = stateCategory(s, it.State)
		it.Owner, it.Recheck, it.BlockedBy = pg.Owner, pg.Recheck, pg.BlockedBy
		if missing := s.missingStateNeeds(it.State, pg); len(missing) > 0 {
			r.add(1, "page-needs", fixed(it.State), fixed(needsText(missing, needName)), fixed(needsText(missing, needFrontmatter)))
		}
		it.Problems = r.Problems
	}
	pg.items = append(pg.items, it)
	if pg.ID != "" {
		c.byID[pg.ID] = it
	}
	// Anchors, in document order: the first item of the page that carries one
	// takes it, and a later item that carries the same one takes a suffix.
	// A time-anchored entry is named by its time whatever it carries.
	var markAt []int
	markOf := map[int]string{}
	for _, e := range entries {
		if e.anchor != "" && !(e.anchored && e.caps["time"] != "") {
			markAt, markOf[e.start] = append(markAt, e.start), e.anchor
		}
	}
	for _, b := range boxes {
		if b.anchor != "" {
			markAt, markOf[b.line] = append(markAt, b.line), b.anchor
		}
	}
	sort.Ints(markAt)
	// What stands after "#^" in each marked item's id: its anchor for the
	// first item that carries it, else the anchor with a number. No two items
	// of a page get one id, also where an anchor written by hand has the form
	// of a numbered one (^m-2 beside a second ^m): the later item takes the
	// next number that is free, and is not stable.
	markID, markStable := map[int]string{}, map[int]bool{}
	idTaken, marksSeen := map[string]bool{}, map[string]int{}
	for _, at := range markAt {
		a := markOf[at]
		marksSeen[a]++
		id, stable := a, marksSeen[a] == 1 && !idTaken[a]
		if !stable {
			n := marksSeen[a]
			if n < 2 {
				n = 2
			}
			for idTaken[a+"-"+strconv.Itoa(n)] {
				n++
			}
			id = a + "-" + strconv.Itoa(n)
		}
		idTaken[id] = true
		markID[at], markStable[at] = id, stable
	}
	// Entries: ids by date or by minute, in document order, near-misses counted.
	perDate, perMinute := map[string]int{}, map[string]int{}
	for _, e := range entries {
		er := &RecordFile{Path: pg.Path, page: true}
		date := e.caps["date"]
		if date == "" {
			date = pg.Date
		}
		lines := append([]string{}, pg.Lines[e.start:e.end]...)
		if e.anchor != "" {
			lines[0] = e.first // an anchor is no part of the entry's text or of its fingerprint
		}
		text := strings.Join(lines, "\n")
		x := &Item{Part: "entry", Kind: pk.Name, Path: pg.Path, Date: date, ParentID: pg.ID, Fingerprint: fingerprint(text),
			Invalid: e.invalid, Head: lines[0], Text: text, Page: pg, Pos: e.start + 1, Place: pg.place, Anchor: e.anchor}
		if pk.Name == s.TodoKind && strings.HasPrefix(e.caps["title"], afterClose) {
			x.AfterClose = true // an entry written after the task's close
		}

		suffix, twice := 0, 0
		switch {
		case e.anchored && e.caps["time"] != "":
			hm := e.caps["time"]
			perMinute[hm]++
			x.ID, x.IDStable = pg.ID+"#"+hm, true
			if n := perMinute[hm]; n > 1 {
				suffix = n
				x.ID, x.IDStable = x.ID+"-"+strconv.Itoa(n), false
			}
		case e.anchor != "":
			perDate[date]++ // it keeps its place among its neighbours
			x.ID, x.IDStable = pg.ID+"#^"+markID[e.start], markStable[e.start]
			if !x.IDStable {
				twice = 2
			}
		case date != "":
			perDate[date]++
			x.ID = pg.ID + "/" + date + "/" + strconv.Itoa(perDate[date])
		default:
			perDate[""]++
			x.ID = pg.ID + "/" + strconv.Itoa(perDate[""])
		}
		if pg.ID == "" {
			x.ID, x.IDStable = "", false
		}
		if x.IDStable {
			c.byID[x.ID] = x // a time-anchored entry, which blocked_by may name
		}
		if e.invalid {
			er.add(e.start+1, "page-near-miss", lines[0], e.tmpl.src)
		} else if suffix > 0 && x.ID != "" {
			er.add(e.start+1, "page-minute-twice", fixed(e.caps["time"]), fixed(x.ID))
		} else if twice > 0 && x.ID != "" {
			er.add(e.start+1, "page-anchor-twice", fixed(e.anchor), fixed(x.ID))
			c.dupAnchor[x.ID] = true
		}
		// Its fields: those its start line holds, the others from its page.
		// {date}, {time} and {title} are the built-ins, never a field so named.
		// A near-miss's own fields cannot be read from its line: they are
		// invalid, so that totals leave them out as invalid.
		x.Inherited = append([]string{}, inherited...)
		for _, fv := range fields {
			name := fv.Field.Name
			own, ok := e.caps[name]
			switch {
			case contains(lineHolders, name) || !contains(e.tmpl.holders, name):
			case e.invalid:
				x.Fields = append(x.Fields, &FieldValue{Field: fv.Field, State: "invalid", RawOne: lines[0], Line: e.start + 1})
				continue
			case ok:
				x.Fields = append(x.Fields, entryField(er, fv.Field, own, e.start+1, c.L))
				continue
			}
			x.Fields = append(x.Fields, fv)
			if fv.State != "not_recorded" {
				x.Inherited = append(x.Inherited, fv.Field.Name)
			}
		}
		if pk.Name == s.TodoKind {
			// the values read, a list value by its present name
			values := map[string]string{}
			for k, v := range e.caps {
				values[k] = v
			}
			for _, fv := range x.Fields {
				if fv != nil && fv.State == "value" && contains(e.tmpl.holders, fv.Field.Name) {
					values[fv.Field.Name] = fv.One
					if fv.Field.Type == "number" {
						values[fv.Field.Name] = plainNumber(fv.One)
					}
				}
			}
			x.key = entryKey(date, values, lines[1:])
		}
		x.Problems = er.Problems
		pg.items = append(pg.items, x)
	}
	// Checkboxes: ids by fingerprint, the second identical text on numbered.
	seen := map[string]int{}
	for _, b := range boxes {
		br := &RecordFile{Path: pg.Path, page: true}
		fp := fingerprint(b.text)
		seen[fp]++
		head, _, _ := strings.Cut(b.text, "\n")
		x := &Item{Part: "checkbox", Kind: pk.Name, Path: pg.Path, Fingerprint: fp, Head: head, Text: b.text,
			Page: pg, Pos: b.line + 1, Depth: b.depth, Place: pg.place, Fields: fields, Mark: b.symbol, Anchor: b.anchor}
		if pg.ID != "" {
			x.ID = pg.ID + "/x/" + fp
			if n := seen[fp]; n > 1 {
				x.ID += "-" + strconv.Itoa(n)
			}
			if b.anchor != "" { // named by its anchor; it keeps its place in the count above
				x.ID, x.IDStable = pg.ID+"#^"+markID[b.line], markStable[b.line]
				if !x.IDStable {
					br.add(b.line+1, "page-anchor-twice", fixed(b.anchor), fixed(x.ID))
					c.dupAnchor[x.ID] = true
				}
			}
		}
		if x.IDStable {
			c.byID[x.ID] = x // an anchored checkbox, which blocked_by may name
		}
		x.ParentID = pg.ID
		if b.parent != nil && b.parent.item != nil {
			x.ParentID, x.parentBox = b.parent.item.ID, b.parent.item
		}
		switch b.symbol {
		case " ":
			x.Category = "open"
		case "x", "X":
			x.Category = "closed-done"
		case "-":
			x.Category = "closed-cancelled"
		default:
			x.Invalid = true
			br.add(b.line+1, "page-checkbox", b.symbol)
		}
		if x.Category != "" {
			x.State = firstOf(s, x.Category)
		}
		x.Inherited = append([]string{}, inherited...)
		for _, fv := range fields {
			if fv.State != "not_recorded" {
				x.Inherited = append(x.Inherited, fv.Field.Name)
			}
		}
		x.Problems = br.Problems
		b.item = x
		pg.items = append(pg.items, x)
	}
	sort.SliceStable(pg.items, func(i, j int) bool { return pg.items[i].Pos < pg.items[j].Pos })
}

// entryField reads a field's value from an entry's start line by its type.
func entryField(er *RecordFile, f *Field, v string, line int, ls *Lists) *FieldValue {
	fv := &FieldValue{Field: f, State: "not_recorded", Line: line}
	switch {
	case v == "":
		if f.Pending != nil && *f.Pending == "" {
			fv.State = "pending"
		}
		return fv
	case f.Pending != nil && v == *f.Pending:
		fv.State = "pending"
		return fv
	}
	read, ok := er.typed(f, v, line, ls)
	if !ok {
		fv.State, fv.RawOne = "invalid", v
		return fv
	}
	fv.State, fv.One = "value", read
	return fv
}

// trimBlankLines joins lines without the blank lines around them.
func trimBlankLines(ls []string) string {
	first, last := 0, len(ls)
	for first < last && strings.TrimSpace(ls[first]) == "" {
		first++
	}
	for last > first && strings.TrimSpace(ls[last-1]) == "" {
		last--
	}
	return strings.Join(ls[first:last], "\n")
}

// textFile: bytes that hold text, no NUL and valid UTF-8, which the rules on
// lines can be held to.
func textFile(b []byte) bool {
	return utf8.Valid(b) && !strings.ContainsRune(string(b), 0)
}

// hiddenPath: a path with a part that starts with a dot.
func hiddenPath(p string) bool {
	for _, seg := range strings.Split(p, "/") {
		if strings.HasPrefix(seg, ".") {
			return true
		}
	}
	return false
}

// kindNames gives the kinds' names, in their order.
func kindNames(ks []*PageKind) []string {
	var out []string
	for _, k := range ks {
		out = append(out, k.Name)
	}
	return out
}
