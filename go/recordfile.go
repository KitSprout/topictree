package main

import (
	"errors"
	"fmt"
	"io"
	"math/big"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// A record of format 2 is one Markdown file, records/<yyyy>-<mm>/<dd>/<id>.md:
// a YAML header between two "---" lines, then the text. Times, ids and folders
// are in the store's local time. Values are read as the text written. This
// file reads one record by itself; catalog.go reads them together.

var (
	reLocalTime    = regexp.MustCompile(`^([0-9]{4})-([0-9]{2})-([0-9]{2})T([0-9]{2}):([0-9]{2}):([0-9]{2})$`)
	reParserLine   = regexp.MustCompile(`^line [0-9]+: `)
	reWikilink     = regexp.MustCompile(`^\[\[[^\[\]]+\]\]$`)
	reMarkdownLink = regexp.MustCompile(`^\[[^\]]*\]\(\S.*\)$`)
	reURL          = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]+:\S+$`)
)

// maxRecordSize is the largest file read as a record. A record is a short
// text; the limit keeps one stray file from slowing every command.
const maxRecordSize = 1 << 20

// The characters YAML reads as line breaks besides LF: the next line, the
// line separator and the paragraph separator. In a header they would move
// every later line's number, so each is reported and read as a blank.
var lineBreakChars = []string{"\xc2\x85", "\xe2\x80\xa8", "\xe2\x80\xa9"}

// The keys of a record that hold one value, and those that hold a list. A
// list's key written with one value is a list of one.
var (
	singleKeys = []string{"topic", "replaces", "amends", "ref", "slug", "under", "op", "page"}
	listKeys   = []string{"also", "detail", "allow", "related", "names", "from", "clear"}
	// The keys every kind needs, and what each holds.
	requiredKeys = map[string][]string{
		"decision": {"topic"}, "note": {"topic"}, "fix": {"ref"},
		"topic": {"slug"}, "change": {"topic", "page"}, "refile": {"ref", "topic"},
	}
	// The kinds whose records may clear keys, and the keys each may clear
	// besides the fields declared for it.
	clearKeys = map[string][]string{
		"topic":  {"also", "related", "names"},
		"refile": {"also", "detail"},
	}
	decisionSections = []string{"Words", "Premises", "Overrides"}
	topicOps         = []string{"rename", "merge"}
)

// keyHolds says what a required key holds, for the line that asks for it.
func keyHolds(kind, key string) string {
	switch key {
	case "time":
		return "the local time the record was written"
	case "host":
		return "the name of the machine that wrote the record"
	case "topic":
		return "the record's main topic"
	case "slug":
		return "the topic's name"
	case "under":
		return "the topic's home, a value of the tree or another topic"
	case "page":
		return "the topic's page, pages/<topic>.md"
	}
	switch kind {
	case "fix":
		return "the id of the note it corrects"
	}
	return "the id of the decision or note it files again"
}

// headerValue is one key's value in a record's header, as written.
type headerValue struct {
	Line  int      // the key's line in the file
	Shape string   // "a single value", "a list" or "a map"
	Text  string   // a single value's text
	Items []string // a list's values that can be read
	Lines []int    // and their lines
	Raw   []string // every entry of a list as written, those that cannot be read too
	Flow  string   // a map as written, on one line
	Empty bool     // nothing is written after the key that can be read
	Bad   bool     // the value, or an entry of it, cannot be read
	later []func() // on a page: what keeps the value from being read, said once the page reads the key
}

// readKey says what keeps a page's key from being read, once the page reads
// that key; a key the page does not read is the store's own and may hold
// anything.
func (r *RecordFile) readKey(key string) {
	if hv := r.Header[key]; hv != nil {
		for _, f := range hv.later {
			f()
		}
		hv.later = nil
	}
}

// FieldValue is a declared field's value on one item: a value, pending, not
// recorded or invalid.
type FieldValue struct {
	Field   *Field
	State   string   // value, pending, not_recorded or invalid
	One     string   // the value of a field that takes one
	Many    []string // the values of a field that takes many
	RawOne  string   // an invalid value as written, of a field that takes one
	RawMany []string // and of a field that takes many
	Line    int
}

// RecordFile is one record as read from its file.
type RecordFile struct {
	Path     string
	ID, Kind string
	Time     string // as written; "" when it is not a local time
	Date     string
	Host     string
	Session  string
	Job      string // the job that wrote it (TOPICTREE_JOB), "" for none
	Test     bool
	Header   map[string]*headerValue
	Body     string // the text, without the blank lines around it
	BodyLine int    // the file's line of the text's first line
	Problems []Problem

	one    map[string]string   // the single keys that are written and usable
	lists  map[string][]string // the list keys
	listAt map[string][]int
	fields map[string]*FieldValue
	order  string     // the time the record is ordered by
	page   bool       // a page's frontmatter, read with the record reader's forms
	cuts   []cutValue // a page's values cut by an inline comment, at their file lines
	folder string     // the records folder it is read in, ending with /
}

// add notes a problem of the record, with the key it is about and the record
// it stands in, which say how it is repaired.
func (r *RecordFile) add(line int, code string, args ...any) {
	if alt, ok := pageCodes[code]; ok && r.page {
		code = alt
	}
	name := ""
	if code == "rec-node" && len(args) > 1 {
		name, _ = args[1].(string) // before newProblem words it
	}
	p := newProblem(r.Path, line, code, args...)
	p.Name = name
	p.Key, p.rec = problemKey(code, args), r
	r.Problems = append(r.Problems, p)
}

// drop takes the problems about one of the given keys off the record: a later
// record replaced the value.
func (r *RecordFile) drop(keys ...string) {
	var kept []Problem
	for _, p := range r.Problems {
		if p.Key == "" || !contains(keys, p.Key) {
			kept = append(kept, p)
		}
	}
	r.Problems = kept
}

// has says whether a key is written with anything after it that can be read.
func (r *RecordFile) has(key string) bool {
	hv := r.Header[key]
	return hv != nil && !hv.Empty
}

// at gives the line of a key, or 1 when it is not written.
func (r *RecordFile) at(key string) int {
	if hv := r.Header[key]; hv != nil {
		return hv.Line
	}
	return 1
}

// clears says whether the record clears a key.
func (r *RecordFile) clears(key string) bool { return contains(r.lists["clear"], key) }

// summaryLine is the first line of the record's text.
func (r *RecordFile) summaryLine() string {
	line, _, _ := strings.Cut(r.Body, "\n")
	return strings.TrimSpace(line)
}

// recordFiles lists the files under records/ that are read as records, in
// the order of their paths, and reports the others. Nothing is read through a
// symbolic link, and nothing under a path that the settings close.
func recordFiles(s *Settings) (files []string, ps []Problem) {
	notRead := func(path, why, fix string) {
		ps = append(ps, newProblem(path, 1, "rec-not-plain", fixed(why), fixed(fix)))
	}
	// The folder whose files count only where git holds them, for this walk
	// alone: a check of two sides reads each by its own settings.
	prev := recordsHeld
	recordsHeld = s.Records
	defer func() { recordsHeld = prev }()
	if s.Records == "" { // a format-3 store that gives no records folder reads none
		return nil, nil
	}
	dir := strings.TrimSuffix(s.Records, "/")
	switch kind, _ := src.stat(dir); kind {
	case "": // no records yet
		return nil, nil
	case "link":
		notRead(dir, dir+" is a symbolic link; only plain folders belong in TopicTree", "replace the link by a plain folder")
		return nil, ps
	case "dir":
	default:
		notRead(dir, dir+" is not a folder", s.Records+" is the folder of the records; move this file away")
		return nil, ps
	}
	var walk func(dir string)
	walk = func(dir string) {
		ents, err := src.entries(dir)
		if err != nil {
			notRead(dir, dir+" cannot be read", "check its permissions")
			return
		}
		for _, e := range ents {
			name := e.name
			if strings.HasPrefix(name, ".") {
				continue
			}
			rel := dir + "/" + name
			switch {
			case e.kind == "link":
				if !s.Unread(rel) && !s.Unread(rel+"/") {
					notRead(rel, rel+" is a symbolic link; only plain files belong in TopicTree", "replace the link by a plain file or folder")
				}
			case e.kind == "dir":
				if !s.Unread(rel + "/") {
					walk(rel)
				}
			case s.Unread(rel):
			case e.kind != "file":
				notRead(rel, rel+" is not a plain file; only plain files belong in TopicTree", "move it out of "+s.Records)
			case reRecTail.MatchString(strings.TrimPrefix(rel, s.Records)):
				files = append(files, rel)
			case !strings.HasSuffix(name, ".md"):
				// only .md files are a kind's files; another file in the
				// records folder is the store's own
			default:
				ps = append(ps, newProblem(rel, 1, "rec-path", fixed(s.Records)))
			}
		}
	}
	walk(dir)
	sort.Strings(files)
	prefetchAll(src, files)
	return files, ps
}

// parserWords gives a YAML parser's message without its line, which counts
// from the header's first line and is the start of what the parser was
// reading.
func parserWords(err error) string {
	return reParserLine.ReplaceAllString(strings.TrimPrefix(err.Error(), "yaml: "), "")
}

// flowText writes a small YAML value on one line, as a problem or the JSON's
// raw shows it; a large one is only named.
func flowText(n *yaml.Node) string {
	count := 0
	var small func(n *yaml.Node, depth int) bool
	small = func(n *yaml.Node, depth int) bool {
		count++
		if count > 64 || depth > 8 {
			return false
		}
		for _, c := range n.Content {
			if !small(c, depth+1) {
				return false
			}
		}
		return true
	}
	if !small(n, 0) {
		if n.Kind == yaml.SequenceNode {
			return "[…]"
		}
		return "{…}"
	}
	c := *n
	c.Style = yaml.FlowStyle
	b, err := yaml.Marshal(&c)
	if err != nil {
		return "{…}"
	}
	return strings.Join(strings.Fields(string(b)), " ")
}

// readRecordFile reads one record. ok is false when the file cannot be read
// as a record: it has no header, no kind or no id; its problems say why.
func readRecordFile(rel string, s *Settings, ls *Lists) (r *RecordFile, ok bool) {
	r = &RecordFile{Path: rel, Header: map[string]*headerValue{}, one: map[string]string{},
		lists: map[string][]string{}, listAt: map[string][]int{}, fields: map[string]*FieldValue{}, folder: s.Records}
	if kind, size := src.stat(rel); kind == "file" && size > maxRecordSize {
		r.add(1, "rec-too-large", fixed(strconv.FormatInt(size, 10)), fixed(strconv.Itoa(maxRecordSize)))
		return r, false
	}
	text, missing, notPlain := readPlain(rel)
	if notPlain != "" {
		r.add(1, "rec-not-plain", fixed(notPlain), fixed("replace it by a plain file"))
		return r, false
	}
	if missing {
		r.add(1, "rec-not-plain", fixed(rel+" cannot be read"), fixed("check its permissions"))
		return r, false
	}
	lines := strings.Split(text, "\n")
	if strings.TrimRight(lines[0], " \t") != "---" {
		r.add(1, "rec-no-header")
		return r, false
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimRight(lines[i], " \t") == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		r.add(1, "rec-open-header")
		return r, false
	}
	// The text: without the blank lines before and after it.
	first, last := end+1, len(lines)
	for first < last && strings.TrimSpace(lines[first]) == "" {
		first++
	}
	for last > first && strings.TrimSpace(lines[last-1]) == "" {
		last--
	}
	r.Body, r.BodyLine = strings.Join(lines[first:last], "\n"), first+1
	head := lines[1:end]
	for i, l := range head {
		for _, c := range lineBreakChars {
			if strings.Contains(l, c) {
				r.add(i+2, "control", "the header", "the character is read as a blank")
				head[i] = strings.ReplaceAll(head[i], c, " ")
			}
		}
	}
	if !r.header(strings.Join(head, "\n") + "\n") {
		return r, false
	}

	// What the record is: its kind and its id.
	kind, _ := r.single("kind")
	switch {
	case kind == "":
		r.add(1, "rec-no-kind")
		return r, false
	case kind == "todo" || kind == "progress":
		// Todo and progress records are not part of format 3, and no
		// record is read as format 2's; the store's conversion removes
		// them.
		r.add(r.at("kind"), "rec-todo3", kind)
		return r, false
	case !contains(recordKinds3, kind):
		r.add(r.at("kind"), "rec-kind", kind)
		return r, false
	}
	id, _ := r.single("id")
	m := reID.FindStringSubmatch(id)
	switch {
	case id == "":
		r.add(1, "rec-no-id")
		return r, false
	case m == nil:
		r.add(r.at("id"), "rec-id", id)
		return r, false
	}
	r.Kind, r.ID = kind, id
	if base := rel[strings.LastIndex(rel, "/")+1:]; base != id+".md" {
		r.add(r.at("id"), "rec-id-file", fixed(id))
	}
	r.identity(m)
	r.keys(s)
	r.texts()
	r.values(s, ls)
	r.clearing(s)
	return r, true
}

// cutValue is a plain value that a YAML comment cuts short: the top-level key
// it stands under and the line its comment is on, in the YAML text the node
// was read from. Empty: nothing stands before the comment, so YAML reads the
// value as empty (issue: #10); Lead is then what the line starts with, its
// own key and colon, or the dash of a list's entry. Null: the value is an
// explicit null (~ or null). Comment is the comment, for an empty or a null
// value, whose fix names it.
type cutValue struct {
	Key     string
	Line    int
	Empty   bool
	Null    bool
	Lead    string
	Comment string
}

// code is the problem a cut value is.
func (c cutValue) code() string {
	if c.Empty {
		return valueCommented
	}
	return valueCut
}

// args are the arguments of the problem's wording: what is cut, and how it
// is repaired.
func (c cutValue) args() []any {
	switch {
	case c.Empty && c.Lead == "-":
		return []any{fixed("an entry of " + shown(c.Key, false)), c.Lead + " " + yamlQuoted(c.Comment), c.Comment}
	case c.Empty:
		return []any{fixed(shown(c.Key, false) + "'s value"), c.Lead + " " + yamlQuoted(c.Comment), c.Comment}
	case c.Null:
		return []any{c.Key, fixed(fmt.Sprintf(valueNullFix, shown(c.Comment, false)))}
	}
	return []any{c.Key, fixed(valueCutFix)}
}

// problem is the cut value as a problem of the file at path.
func (c cutValue) problem(path string) Problem {
	return newProblem(path, c.Line, c.code(), c.args()...)
}

// what says what is wrong with a cut value, and fix how it is repaired,
// without a full stop.
func (c cutValue) what() string {
	return strings.TrimSuffix(c.problem("").Msg, ".")
}

func (c cutValue) fix() string {
	return strings.TrimSuffix(c.problem("").Fix, ".")
}

// reEmptyEntry is a list's entry with nothing before its comment, which it
// captures.
var reEmptyEntry = regexp.MustCompile(`^\s*-[ \t]+(#.*?)[ \t\r]*$`)

// inlineCommentCuts finds the plain values, of a key or a list's entry at any
// depth, that a comment follows on their line: a value written with " #" in
// it, which YAML ends there, looks exactly like one, and a value written as
// "#…" leaves nothing before the comment. A quoted value, a block and a #
// with no blank before it (a URL's fragment) are never cut, and ~ or null
// alone is never read as empty. lines is the text the node was read from:
// it places the comment of a value written over several lines, and tells an
// empty entry followed by a comment (which YAML gives to the next node) from
// one without.
func inlineCommentCuts(node *yaml.Node, lines []string) []cutValue {
	if node.Kind == yaml.DocumentNode && len(node.Content) == 1 {
		node = node.Content[0]
	}
	if node.Kind != yaml.MappingNode {
		return nil
	}
	empty := func(n *yaml.Node) bool {
		return n.Kind == yaml.ScalarNode && n.Style == 0 && n.Value == ""
	}
	var out []cutValue
	var walk func(key string, n *yaml.Node)
	pairs := func(top string, n *yaml.Node) {
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			key := top
			if key == "" {
				key = k.Value
			}
			if empty(v) && k.LineComment != "" && v.Line == k.Line && n.Style&yaml.FlowStyle == 0 {
				out = append(out, cutValue{Key: key, Line: k.Line, Empty: true, Lead: yamlScalar(k.Value) + ":", Comment: k.LineComment})
				continue
			}
			walk(key, v)
		}
	}
	walk = func(key string, n *yaml.Node) {
		switch n.Kind {
		case yaml.ScalarNode:
			if n.Style&^yaml.TaggedStyle == 0 && n.Value != "" && n.LineComment != "" {
				c := cutValue{Key: key, Line: commentLine(lines, n.Line, n.LineComment)}
				if n.ShortTag() == "!!null" {
					c.Null, c.Comment = true, n.LineComment
				}
				out = append(out, c)
			}
		case yaml.SequenceNode:
			for _, it := range n.Content {
				if empty(it) && n.Style&yaml.FlowStyle == 0 && it.Line >= 1 && it.Line <= len(lines) {
					if m := reEmptyEntry.FindStringSubmatch(lines[it.Line-1]); m != nil {
						out = append(out, cutValue{Key: key, Line: it.Line, Empty: true, Lead: "-", Comment: m[1]})
						continue
					}
				}
				walk(key, it)
			}
		case yaml.MappingNode:
			pairs(key, n)
		}
	}
	pairs("", node)
	return out
}

// commentLine is the line, from 1, that ends with a comment after a blank,
// from a value's first line on: the value's last line, where it is cut. A
// plain value holds no " #" before its end, so the first such line is it.
func commentLine(lines []string, from int, comment string) int {
	for i := from - 1; i >= 0 && i < len(lines); i++ {
		l := strings.TrimRight(lines[i], " \t")
		if strings.HasSuffix(l, " "+comment) || strings.HasSuffix(l, "\t"+comment) {
			return i + 1
		}
	}
	return from
}

// frontmatterCuts gives the values an inline comment cuts short in a
// frontmatter's lines, at the file's lines (the frontmatter starts on the
// second); none when the lines do not read as YAML.
func frontmatterCuts(head []string) []cutValue {
	var doc yaml.Node
	if yaml.Unmarshal([]byte(strings.Join(head, "\n")+"\n"), &doc) != nil {
		return nil
	}
	cuts := inlineCommentCuts(&doc, head)
	for i := range cuts {
		cuts[i].Line++
	}
	return cuts
}

// header reads the YAML header into r.Header. It returns false when the
// header cannot be read at all.
func (r *RecordFile) header(text string) bool {
	dec := yaml.NewDecoder(strings.NewReader(text))
	var doc yaml.Node
	switch err := dec.Decode(&doc); {
	case errors.Is(err, io.EOF): // an empty header
		return true
	case err != nil:
		r.add(1, "rec-yaml", parserWords(err))
		return false
	}
	var second yaml.Node
	if err := dec.Decode(&second); err == nil {
		r.add(second.Line+1, "documents")
	} else if !errors.Is(err, io.EOF) {
		r.add(1, "rec-yaml", parserWords(err))
		return false
	}
	root := &doc
	if root.Kind == yaml.DocumentNode && len(root.Content) == 1 {
		root = root.Content[0]
	}
	if root.Kind == yaml.ScalarNode && !written(root) {
		return true
	}
	if root.Kind != yaml.MappingNode {
		r.add(root.Line+1, "rec-header-form")
		return false
	}
	// The YAML forms that records do not use; an alias is not read.
	forms := func(n *yaml.Node) bool {
		if n.Kind == yaml.AliasNode {
			r.add(n.Line+1, "alias", n.Value)
			return false
		}
		if n.Anchor != "" {
			r.add(n.Line+1, "anchor", n.Anchor)
		}
		if n.Style&yaml.TaggedStyle != 0 {
			r.add(n.Line+1, "tag", n.Tag)
		}
		return true
	}
	forms(root)
	if r.page {
		for _, c := range inlineCommentCuts(root, strings.Split(text, "\n")) {
			c.Line++ // the header starts on the file's second line
			r.cuts = append(r.cuts, c)
			r.add(c.Line, c.code(), c.args()...)
		}
	}
	for i := 0; i+1 < len(root.Content); i += 2 {
		k, v := root.Content[i], root.Content[i+1]
		line := k.Line + 1
		if !forms(k) {
			continue
		}
		if k.Kind != yaml.ScalarNode {
			r.add(line, "key-form", fixed(""))
			continue
		}
		key := k.Value
		if hasControl(key) {
			r.add(line, "control", "a key", "the entry is left out")
			continue
		}
		if _, dup := r.Header[key]; dup {
			r.add(line, "duplicate", key, fixed(""))
			continue
		}
		hv := &headerValue{Line: line}
		r.Header[key] = hv
		if !forms(v) { // an alias: the entry is left out
			hv.Empty = true
			continue
		}
		// What keeps a value from being read is a record's problem at once, and
		// a page's only when the page reads the key.
		say := func(f func()) {
			if r.page {
				hv.later = append(hv.later, f)
			} else {
				f()
			}
		}
		switch v.Kind {
		case yaml.ScalarNode:
			hv.Shape, hv.Text, hv.Empty = "a single value", v.Value, v.Value == ""
			if hasControl(v.Value) {
				say(func() { r.add(line, "control", key, "the key is not read") })
				hv.Bad, hv.Empty = true, true
			}
		case yaml.SequenceNode:
			hv.Shape = "a list"
			for _, it := range v.Content {
				switch it := it; {
				case !forms(it):
					hv.Bad, hv.Raw = true, append(hv.Raw, "*"+it.Value)
				case it.Kind != yaml.ScalarNode:
					say(func() {
						r.add(it.Line+1, "rec-shape", "an entry of "+key, "a single value", fixed(shapeOf(it)), fixed("write each entry as one value"))
					})
					hv.Bad, hv.Raw = true, append(hv.Raw, flowText(it))
				case hasControl(it.Value):
					say(func() { r.add(it.Line+1, "control", "an entry of "+key, "the entry is not read") })
					hv.Bad, hv.Raw = true, append(hv.Raw, it.Value)
				case it.Value != "":
					hv.Items, hv.Lines = append(hv.Items, it.Value), append(hv.Lines, it.Line+1)
					hv.Raw = append(hv.Raw, it.Value)
				}
			}
			hv.Empty = len(hv.Items) == 0 && !hv.Bad
		default:
			hv.Shape, hv.Flow = "a map", flowText(v)
		}
	}
	return true
}

// single reads a key that holds one value: "" when it is not written or
// cannot be used.
func (r *RecordFile) single(key string) (string, int) {
	hv := r.Header[key]
	if hv == nil || hv.Empty {
		return "", 0
	}
	switch {
	case hv.Shape == "a single value":
		return hv.Text, hv.Line
	case key == "topic" && hv.Shape == "a list":
		r.add(hv.Line, "rec-topic-list")
	default:
		r.add(hv.Line, "rec-shape", fixed(key), "a single value", fixed(hv.Shape), fixed("write one value after the colon"))
	}
	return "", 0
}

// many reads a key that holds a list; one value written alone is a list of one.
func (r *RecordFile) many(key string) ([]string, []int) {
	hv := r.Header[key]
	if hv == nil || hv.Empty {
		return nil, nil
	}
	switch hv.Shape {
	case "a single value":
		return []string{hv.Text}, []int{hv.Line}
	case "a list":
		return hv.Items, hv.Lines
	}
	r.add(hv.Line, "rec-shape", fixed(key), "a list", fixed(hv.Shape), fixed("write one - value per line, or [a, b]"))
	return nil, nil
}

// identity checks what ties a record's id, time, folder and host together.
// m is the id, matched.
func (r *RecordFile) identity(m []string) {
	r.order = m[1][:4] + "-" + m[1][4:6] + "-" + m[1][6:] + "T" + m[2][:2] + ":" + m[2][2:4] + ":" + m[2][4:]
	if t, line := r.single("time"); t == "" {
		if !r.has("time") {
			r.add(1, "rec-missing", fixed("time"), fixed(keyHolds(r.Kind, "time")))
		}
	} else if tm := reLocalTime.FindStringSubmatch(t); tm == nil || !realTime(t) {
		r.add(line, "rec-time", t)
	} else {
		r.Time, r.Date, r.order = t, t[:10], t
		if digits := tm[1] + tm[2] + tm[3] + "-" + tm[4] + tm[5] + tm[6]; digits != m[1]+"-"+m[2] {
			r.add(line, "rec-id-time", fixed(digits))
		}
		if folder := r.folder + tm[1] + "-" + tm[2] + "/" + tm[3] + "/"; !strings.HasPrefix(r.Path, folder) {
			r.add(1, "rec-folder", fixed(folder))
		}
	}
	if h, line := r.single("host"); h == "" {
		if !r.has("host") {
			r.add(1, "rec-missing", fixed("host"), fixed(keyHolds(r.Kind, "host")))
		}
	} else if !reSlug.MatchString(h) {
		r.add(line, "rec-host", h)
	} else {
		r.Host = h
		if h != m[3] {
			r.add(line, "rec-id-host", fixed(h))
		}
	}
	r.Session, _ = r.single("session")
	r.Job, _ = r.single("job")
	if t, line := r.single("test"); t == "yes" {
		r.Test = true
	} else if line != 0 {
		r.add(line, "rec-test")
	}
}

// realTime: a local time that names a real day and a real time of day.
func realTime(t string) bool {
	_, err := time.Parse("2006-01-02T15:04:05", t)
	return err == nil
}

// realDate: a date written <yyyy>-<mm>-<dd> that names a real day.
func realDate(d string) bool {
	_, err := time.Parse("2006-01-02", d)
	return err == nil && len(d) == 10
}

// isLink: a wikilink, a Markdown link or a URL with a scheme.
func isLink(t string) bool {
	return reWikilink.MatchString(t) || reMarkdownLink.MatchString(t) || reURL.MatchString(t)
}

// recordKeysOf lists the keys TopicTree itself defines on a kind besides the
// ones every record carries, as a problem's line names them: detail only
// where the store turns it on, clear where the kind may clear.
func recordKeysOf(kind string, s *Settings) []string {
	var out []string
	for _, k := range kindKeys[kind] {
		if k != "detail" || s.Detail {
			out = append(out, k)
		}
	}
	if _, ok := clearKeys[kind]; ok {
		out = append(out, "clear")
	}
	return out
}

// fieldsOf lists the declared fields that apply on a record kind: those
// allowed on it whose name is not TopicTree's own key there.
func fieldsOf(kind string, s *Settings) []*Field {
	var out []*Field
	for _, f := range s.Fields {
		if f.Kinds != nil && !contains(f.Kinds, kind) {
			continue
		}
		if contains(recordKeys, f.Name) || contains(kindKeys[kind], f.Name) {
			continue
		}
		out = append(out, f)
	}
	return out
}

// keys reads TopicTree's own keys by their shape and reports the keys the
// kind does not carry and the required ones that are missing.
func (r *RecordFile) keys(s *Settings) {
	own := map[string]bool{}
	for _, k := range recordKeys {
		own[k] = true
	}
	for _, k := range kindKeys[r.Kind] {
		own[k] = true
	}
	if _, ok := clearKeys[r.Kind]; !ok {
		delete(own, "clear")
	}
	fields := map[string]bool{}
	for _, f := range fieldsOf(r.Kind, s) {
		fields[f.Name] = true
	}
	var unknown []string
	for key := range r.Header {
		if !own[key] && !fields[key] {
			unknown = append(unknown, key)
		}
	}
	sort.Slice(unknown, func(i, j int) bool { return r.Header[unknown[i]].Line < r.Header[unknown[j]].Line })
	for _, key := range unknown {
		r.add(r.Header[key].Line, "rec-unknown-key", key, fixed(r.Kind), fixed(strings.Join(recordKeysOf(r.Kind, s), ", ")))
	}
	if own["detail"] && r.has("detail") && !s.Detail {
		r.add(r.at("detail"), "rec-detail-off")
		own["detail"] = false
	}
	for _, key := range singleKeys {
		if own[key] {
			if v, _ := r.single(key); v != "" {
				r.one[key] = v
			}
		}
	}
	for _, key := range listKeys {
		if own[key] {
			r.lists[key], r.listAt[key] = r.many(key)
		}
	}
	for _, key := range requiredKeys[r.Kind] {
		if !r.has(key) {
			r.add(1, "rec-missing", fixed(key), fixed(keyHolds(r.Kind, key)))
		}
	}
}

// sectionsOf splits a decision's text: what stands before the first "## "
// heading, and each section's text by its name. A heading inside a code block
// is the block's own text.
func sectionsOf(body string) (stmt string, sections map[string]string) {
	sections = map[string]string{}
	name := ""
	var buf []string
	flush := func() {
		t := strings.TrimSpace(strings.Join(buf, "\n"))
		if name == "" {
			stmt = t
		} else if _, seen := sections[name]; !seen || t != "" {
			sections[name] = t
		}
		buf = nil
	}
	inCode := false
	for _, l := range strings.Split(body, "\n") {
		if t := strings.TrimLeft(l, " "); strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			inCode = !inCode
		} else if !inCode && strings.HasPrefix(l, "## ") {
			flush()
			name = strings.TrimSpace(l[3:])
			continue
		}
		buf = append(buf, l)
	}
	flush()
	return stmt, sections
}

// texts checks the record's text and the keys that go with it.
func (r *RecordFile) texts() {
	switch r.Kind {
	case "topic": // the description: catalog.go knows which record is a topic's first
		if strings.Contains(r.Body, "\n") {
			r.add(r.BodyLine, "rec-topic-lines")
		}
	case "decision":
		stmt, sections := sectionsOf(r.Body)
		switch {
		case r.Body == "":
			r.add(1, "rec-no-text")
		case stmt == "":
			r.add(r.BodyLine, "rec-no-statement")
		}
		var lacks []string
		for _, name := range decisionSections {
			if sections[name] == "" {
				lacks = append(lacks, "## "+name)
			}
		}
		if len(lacks) > 0 && r.Body != "" {
			r.add(r.BodyLine, "rec-sections", fixed(strings.Join(lacks, ", ")))
		}
		if r.one["replaces"] != "" && r.one["amends"] != "" {
			r.add(r.at("amends"), "rec-both")
		}
		for i, k := range r.lists["allow"] {
			if !refusedKind(k) {
				r.add(r.listAt["allow"][i], "rec-allow", k)
			}
		}
	default:
		if r.Body == "" {
			r.add(1, "rec-no-text")
		}
	}
	switch r.Kind {
	case "change":
		switch p, t := r.one["page"], r.one["topic"]; {
		case p == "" || t == "":
		case path.Base(p) != t+".md":
			// by the file's name, so that a renamed topic-pages folder does not
			// break the records
			r.add(r.at("page"), "rec-page-name", p, t)
		}
		if op := r.one["op"]; op != "" && op != "removed" {
			r.add(r.at("op"), "rec-op", op, "removed", fixed("write op: removed when the page is removed, or leave op out"))
			delete(r.one, "op")
		}
	case "topic":
		op, from := r.one["op"], r.lists["from"]
		if op != "" && !contains(topicOps, op) {
			r.add(r.at("op"), "rec-op", op, fixed(orWords(topicOps)), fixed("write op: rename or op: merge, with from: naming the earlier topic"))
			delete(r.one, "op")
			op = ""
		}
		switch {
		case op != "" && len(from) == 0:
			r.add(r.at("op"), "rec-from-op")
			delete(r.one, "op")
		case op == "" && len(from) > 0:
			r.add(r.at("from"), "rec-from-op")
			r.lists["from"], r.listAt["from"] = nil, nil
		}
		for i, n := range r.lists["names"] {
			if !asciiText(n) {
				r.add(r.listAt["names"][i], "rec-names", n)
			}
		}
	}
	// Pointers are record ids.
	for _, key := range []string{"ref", "replaces", "amends"} {
		if v := r.one[key]; v != "" && !reID.MatchString(v) {
			r.add(r.at(key), "rec-ref-form", fixed(key), v)
			delete(r.one, key)
		}
	}
}

// clearing checks clear: it names keys the kind may clear, and none that the
// record itself writes.
func (r *RecordFile) clearing(s *Settings) {
	all, ok := clearKeys[r.Kind]
	if !ok {
		return
	}
	var may []string
	for _, k := range all {
		if k != "detail" || s.Detail {
			may = append(may, k)
		}
	}
	var kept []string
	for i, key := range r.lists["clear"] {
		line := r.listAt["clear"][i]
		_, isField := r.fields[key]
		switch {
		case r.Header[key] != nil && (!r.Header[key].Empty || r.Header[key].Bad):
			r.add(line, "rec-clear-set", key)
		case !contains(may, key) && !isField:
			r.add(line, "rec-clear", key, fixed(r.Kind), fixed(strings.Join(may, ", ")))
		default:
			kept = append(kept, key)
		}
	}
	r.lists["clear"] = kept
}

// asciiText: printable ASCII only.
func asciiText(s string) bool {
	for _, c := range s {
		if c < 0x20 || c > 0x7e {
			return false
		}
	}
	return true
}

// values reads the declared fields' values, which are checked against the
// store's settings and lists.
func (r *RecordFile) values(s *Settings, ls *Lists) {
	for _, f := range fieldsOf(r.Kind, s) {
		// A topic's fields fold over its records, so what a topic needs is
		// checked on the folded topic, not on each of its records.
		r.fields[f.Name] = r.fieldValue(f, ls, r.Kind != "topic")
	}
}

// stateCategory gives the category of one of the store's state values, or "".
func stateCategory(s *Settings, state string) string {
	for _, sv := range s.States {
		if sv.Value == state {
			return sv.Category
		}
	}
	return ""
}

// fieldValue reads a declared field's value: a value, pending, not recorded
// or invalid. required says whether a missing required field is reported here.
func (r *RecordFile) fieldValue(f *Field, ls *Lists, required bool) *FieldValue {
	fv := &FieldValue{Field: f, State: "not_recorded"}
	hv := r.Header[f.Name]
	missing := func() *FieldValue {
		if f.Required && required {
			r.add(r.at(f.Name), "rec-required", fixed(f.Name))
		}
		return fv
	}
	if hv == nil {
		return missing()
	}
	fv.Line = hv.Line
	// An invalid value keeps what was written: one text for a field that
	// takes one value, a list for a field that takes many.
	invalid := func(texts []string, whole string) *FieldValue {
		fv.State = "invalid"
		if f.Many {
			fv.RawMany = texts
		} else {
			fv.RawOne = whole
		}
		return fv
	}
	var texts []string
	var lines []int
	isList := false
	switch {
	case hv.Shape == "a map":
		r.add(hv.Line, "rec-shape", fixed(f.Name), "a value", fixed(hv.Shape), fixed("write the field's value after the colon"))
		return invalid([]string{hv.Flow}, hv.Flow)
	case hv.Shape == "a list":
		isList = true
		texts, lines = hv.Items, hv.Lines
		if hv.Bad { // an entry that cannot be read: the problem is reported where it was found
			return invalid(hv.Raw, "["+strings.Join(hv.Raw, ", ")+"]")
		}
	case hv.Bad: // a value with a line break or another control character
		return invalid([]string{hv.Text}, hv.Text)
	case hv.Text != "":
		texts, lines = []string{hv.Text}, []int{hv.Line}
	}
	// An empty value is pending where that is the field's pending text;
	// otherwise the field counts as not written.
	if len(texts) == 0 {
		if f.Pending != nil && *f.Pending == "" && !isList && hv.Shape != "" {
			fv.State = "pending"
			return fv
		}
		return missing()
	}
	if f.Pending != nil && len(texts) == 1 && texts[0] == *f.Pending {
		fv.State = "pending"
		return fv
	}
	if isList && !f.Many {
		r.add(hv.Line, "rec-one", fixed(f.Name))
		return invalid(texts, "["+strings.Join(texts, ", ")+"]")
	}
	valid := true
	var read []string
	for i, t := range texts {
		v, ok := r.typed(f, t, lines[i], ls)
		valid = valid && ok
		read = append(read, v)
	}
	if !valid {
		return invalid(texts, texts[0])
	}
	fv.State = "value"
	if f.Many {
		fv.Many = read
	} else {
		fv.One = read[0]
	}
	return fv
}

// typed reads one value by the field's type; it reports a value the type
// does not take.
func (r *RecordFile) typed(f *Field, t string, line int, ls *Lists) (string, bool) {
	name := fixed(f.Name)
	switch f.Type {
	case "number":
		if !reFieldNumber.MatchString(t) {
			r.add(line, "rec-number", name, t)
			return "", false
		}
		if out := outOfRange(f, t); out != "" {
			r.add(line, "rec-range", name, fixed(plainNumber(t)), fixed(out))
			return "", false
		}
		return plainNumber(t), true
	case "date":
		if !realDate(t) {
			r.add(line, "rec-date", name, t)
			return "", false
		}
	case "time":
		if _, err := time.Parse("15:04", t); err != nil || len(t) != 5 {
			r.add(line, "rec-clock", name, t)
			return "", false
		}
	case "link":
		if !isLink(t) {
			r.add(line, "rec-url", name, t)
			return "", false
		}
	case "serial":
		if seriesOf(f, t) == nil {
			var ps []string
			for _, sr := range f.Series {
				ps = append(ps, sr.Prefix)
			}
			r.add(line, "rec-serial", name, t, fixed(orWords(ps)))
			return "", false
		}
	case "list":
		var lf *ListFile
		if ls != nil {
			lf = ls.Fields[f.Name]
		}
		if lf == nil {
			return t, true
		}
		v := lf.Lookup(t)
		if v == nil {
			r.add(line, "rec-list-value", name, t, fixed(lf.Path))
			return "", false
		}
		return v.Name, true
	}
	return t, true
}

// plainNumber writes a number in one form: no zeros before it but one, and
// none after its decimal part ends.
func plainNumber(t string) string {
	neg := strings.HasPrefix(t, "-")
	t = strings.TrimPrefix(t, "-")
	whole, frac, _ := strings.Cut(t, ".")
	whole = strings.TrimLeft(whole, "0")
	if whole == "" {
		whole = "0"
	}
	frac = strings.TrimRight(frac, "0")
	out := whole
	if frac != "" {
		out += "." + frac
	}
	if neg && out != "0" {
		out = "-" + out
	}
	return out
}

// outOfRange says which range a number field's value falls out of; "" when
// it is inside, or the field has no range.
func outOfRange(f *Field, t string) string {
	v, ok := new(big.Rat).SetString(t)
	if !ok {
		return ""
	}
	below := f.Min != "" && v.Cmp(ratOf(f.Min)) < 0
	above := f.Max != "" && v.Cmp(ratOf(f.Max)) > 0
	if !below && !above {
		return ""
	}
	switch {
	case f.Min != "" && f.Max != "":
		return plainNumber(f.Min) + " to " + plainNumber(f.Max)
	case f.Min != "":
		return plainNumber(f.Min) + " or more"
	}
	return plainNumber(f.Max) + " or less"
}

func ratOf(t string) *big.Rat {
	v, _ := new(big.Rat).SetString(t)
	if v == nil {
		return new(big.Rat)
	}
	return v
}
