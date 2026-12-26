package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"
)

// find lists a store's items: every filter given must hold. It prints one
// line per item, or with --json one document; --by and --sum add the totals.

var (
	findValueOptions = []string{"--date", "--part", "--kind", "--topic", "--state", "--where", "--by", "--sum"}
	findFlags        = []string{"--all-words", "--json", "--text"} // and format 3's --test, which the hint leaves out so format 2's stays as it was
	findParts        = []string{"record", "page", "entry", "checkbox"}
	// --by's own words: what each groups by.
	byWords = []string{"topic", "kind", "state", "page", "day", "week", "month", "quarter", "year", "also", "detail"}
	periods = []string{"day", "week", "month", "quarter", "year"}

	reDay     = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)
	reMonth   = regexp.MustCompile(`^([0-9]{4})-([0-9]{2})$`)
	reQuarter = regexp.MustCompile(`^([0-9]{4})-Q([1-4])$`)
	reYear    = regexp.MustCompile(`^[0-9]{4}$`)
)

// byKey is one --by key: what its table groups by.
type byKey struct {
	arg   string // as given; its table's name
	what  string // topic, kind, state, page, period, also, detail, level or field
	level int    // a tree level, 1 at the top
	field *Field
}

type findWord struct {
	arg string // spelling to print in diagnostics
	key string // normalized for matching
}

// findQuery is what a find call asks for.
type findQuery struct {
	words     []findWord
	date      string
	from, to  string // the days --date covers, both included
	parts     []string
	kinds     []string
	topic     string
	state     string
	whereArgs []string
	where     []whereFilter
	byArgs    []string
	sumArgs   []string
	by        []byKey
	sums      []*Field
	notes     []string // what find says before its output
	json      bool
	text      bool
	allWords  bool
	test      bool              // find --test: the test records only (format 3's tests)
	selected  map[string]bool   // in an id query, the selected items' ids in lower case
	numbered  map[string]string // a word that is a task's number: the task's id, lower case
}

// parseFind reads find's arguments; it knows nothing of the store yet.
func parseFind(args []string) *findQuery {
	q := &findQuery{}
	once := func(opt, cur, takes string) {
		if cur != "" {
			die("find: give %s once; it takes %s", opt, takes)
		}
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if contains(findValueOptions, a) {
			if i+1 >= len(args) {
				die("find: %s needs a value", a)
			}
			i++
			v := args[i]
			switch a {
			case "--date":
				once(a, q.date, "one day, range, month, quarter or year")
				q.date = v
			case "--part":
				q.parts = append(q.parts, v)
			case "--kind":
				q.kinds = append(q.kinds, v)
			case "--topic":
				once(a, q.topic, "one node")
				q.topic = v
			case "--state":
				once(a, q.state, "one state or one category")
				q.state = v
			case "--where":
				q.whereArgs = append(q.whereArgs, v)
			case "--by":
				if !contains(q.byArgs, v) {
					q.byArgs = append(q.byArgs, v)
				}
			case "--sum":
				if !contains(q.sumArgs, v) {
					q.sumArgs = append(q.sumArgs, v)
				}
			}
			continue
		}
		switch {
		case a == "--json":
			q.json = true
		case a == "--text":
			q.text = true
		case a == "--all-words":
			q.allWords = true
		case a == "--test":
			q.test = true
		case strings.HasPrefix(a, "-"):
			all := append(append([]string{}, findValueOptions...), findFlags...)
			dieKind(kindUsage, "find: unknown option %s; it takes %s and %s", a, strings.Join(all[:len(all)-1], ", "), all[len(all)-1])
		default:
			q.words = append(q.words, findWord{arg: a, key: strings.ToLower(norm.NFC.String(a))})
		}
	}
	if q.date != "" {
		var ok bool
		if q.from, q.to, ok = dateRange(q.date); !ok {
			die("find: --date '%s' is not a day (2026-11-14), a range of days (2026-11-01..2026-11-15), a month (2026-11), a quarter (2026-Q4) or a year (2026)", q.date)
		}
	}
	for _, p := range q.parts {
		if !contains(findParts, p) {
			die("find: --part '%s' is not %s", p, orWords(findParts))
		}
	}
	if (len(q.byArgs) > 0 || len(q.sumArgs) > 0) && contains(q.parts, "page") && (contains(q.parts, "entry") || contains(q.parts, "checkbox")) {
		die("find: the totals never count a page together with its entries or checkboxes; give --part page without --part entry and --part checkbox, or leave --part page out")
	}
	return q
}

// dateRange reads --date: a day, <day>..<day>, a month, a quarter or a year.
func dateRange(v string) (from, to string, ok bool) {
	if a, b, isRange := strings.Cut(v, ".."); isRange {
		return a, b, reDay.MatchString(a) && reDay.MatchString(b) && realDate(a) && realDate(b) && a <= b
	}
	lastDay := func(year, month int) string {
		return time.Date(year, time.Month(month)+1, 0, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	}
	var y, m int
	switch {
	case reDay.MatchString(v):
		return v, v, realDate(v)
	case reMonth.MatchString(v):
		fmt.Sscanf(v, "%d-%d", &y, &m)
		return v + "-01", lastDay(y, m), m >= 1 && m <= 12
	case reQuarter.MatchString(v):
		fmt.Sscanf(v, "%d-Q%d", &y, &m)
		return fmt.Sprintf("%04d-%02d-01", y, 3*m-2), lastDay(y, 3*m), true
	case reYear.MatchString(v):
		return v + "-01-01", v + "-12-31", true
	}
	return "", "", false
}

// check holds the query against the store's settings: its kinds, states,
// levels and fields.
func (q *findQuery) check(s *Settings) {
	kinds := append([]string{}, recordKinds3...)
	for _, k := range s.Kinds {
		kinds = append(kinds, k.Name)
	}
	for _, k := range q.kinds {
		if !contains(kinds, k) {
			die("find: --kind '%s' is not a kind of this store; the kinds: %s", k, strings.Join(kinds, ", "))
		}
	}
	if q.state != "" && stateCategory(s, q.state) == "" && !contains(categories, q.state) {
		var states []string
		for _, sv := range s.States {
			states = append(states, sv.Value)
		}
		die("find: --state '%s' is not a state of this store (%s) or a category (%s)", q.state, strings.Join(states, ", "), strings.Join(categories, ", "))
	}
	for _, arg := range q.byArgs {
		q.by = append(q.by, q.byKeyOf(arg, s))
	}
	for _, arg := range q.sumArgs {
		f := s.Field(arg)
		if f == nil || f.Type != "number" {
			var numbers []string
			for _, x := range s.Fields {
				if x.Type == "number" {
					numbers = append(numbers, x.Name)
				}
			}
			if len(numbers) == 0 {
				die("find: --sum '%s' is not a number field; this store declares none", arg)
			}
			die("find: --sum '%s' is not a number field; the number fields: %s", arg, strings.Join(numbers, ", "))
		}
		q.sums = append(q.sums, f)
	}
}

// byMeaning says what one of --by's own words groups by.
func byMeaning(word string) string {
	switch {
	case contains(periods, word):
		return "the " + word + " of each item's date"
	case word == "also" || word == "detail":
		return "the " + word + ": values"
	case word == "topic":
		return "the main topic"
	}
	return "the " + word
}

// byKeyOf reads one --by key: one of --by's own words, else a level of the
// tree or a declared field of that name; level:<name> and field:<name> name
// one outright.
func (q *findQuery) byKeyOf(arg string, s *Settings) byKey {
	levelOf := func(name string) int {
		for i, l := range s.Levels {
			if l == name {
				return i + 1
			}
		}
		return 0
	}
	words := []string{}
	for _, w := range byWords {
		if w != "detail" || s.Detail {
			words = append(words, w)
		}
	}
	refuse := func() {
		var fields []string
		for _, f := range s.Fields {
			fields = append(fields, f.Name)
		}
		declared := "none"
		if len(fields) > 0 {
			declared = strings.Join(fields, ", ")
		}
		die("find: --by '%s' is not %s, a level of the tree (%s) or a declared field (%s)", arg, orWords(words), strings.Join(s.Levels, ", "), declared)
	}
	if name, ok := strings.CutPrefix(arg, "level:"); ok {
		if levelOf(name) == 0 {
			refuse()
		}
		return byKey{arg: arg, what: "level", level: levelOf(name)}
	}
	if name, ok := strings.CutPrefix(arg, "field:"); ok {
		if s.Field(name) == nil {
			refuse()
		}
		return byKey{arg: arg, what: "field", field: s.Field(name)}
	}
	if contains(words, arg) {
		// The word wins; a level or a field of that name is reached by its prefix.
		lastLevelIsDetail := arg == "detail" && s.Levels[len(s.Levels)-1] == "detail"
		switch {
		case levelOf(arg) > 0 && !lastLevelIsDetail:
			q.notes = append(q.notes, fmt.Sprintf("find: --by %s is %s; this store's level of that name is --by level:%s", arg, byMeaning(arg), arg))
		case s.Field(arg) != nil:
			q.notes = append(q.notes, fmt.Sprintf("find: --by %s is %s; this store's field of that name is --by field:%s", arg, byMeaning(arg), arg))
		}
		if contains(periods, arg) {
			return byKey{arg: arg, what: "period"}
		}
		return byKey{arg: arg, what: arg}
	}
	if l := levelOf(arg); l > 0 {
		return byKey{arg: arg, what: "level", level: l}
	}
	if f := s.Field(arg); f != nil {
		return byKey{arg: arg, what: "field", field: f}
	}
	refuse()
	return byKey{}
}

// stateOf gives the state an item is matched and grouped by: a task's or a
// checkbox's current state.
func (q *findQuery) stateOf(it *Item) (string, bool) {
	if it.Todo || it.Part == "checkbox" {
		return it.State, true
	}
	return "", false
}

// shownTopic is an item's main topic as it is printed: its current name, or
// the text written when the tree does not have it; "" when there is none.
func shownTopic(it *Item) string {
	switch {
	case it.Place == nil:
		return ""
	case it.Place.topic != nil:
		return canon(it.Place.topic).Name
	}
	return it.Place.topicRaw
}

// matches says whether an item passes every filter of the query.
func (q *findQuery) matches(it *Item, node *TreeNode, s *Settings) bool {
	if q.selected != nil && !q.selected[strings.ToLower(it.ID)] {
		return false
	}
	if q.test && !it.Test {
		return false
	}
	if it.Kind == "refile" && !contains(q.kinds, "refile") && !q.test { // find --test lists a test refile too
		return false
	}
	if len(q.parts) > 0 && !contains(q.parts, it.Part) {
		return false
	}
	if len(q.kinds) > 0 && !contains(q.kinds, it.Kind) {
		return false
	}
	if q.date != "" && (it.Date == "" || it.Date < q.from || it.Date > q.to) {
		return false
	}
	if node != nil {
		hit := false
		if p := it.Place; p != nil {
			hit = p.topic != nil && under(canon(p.topic), node)
			for _, n := range it.Reach {
				hit = hit || under(n, node)
			}
			for _, n := range p.detailAt {
				hit = hit || under(n, node)
			}
		}
		if !hit {
			return false
		}
	}
	if q.state != "" {
		st, ok := q.stateOf(it)
		if !ok || (st != q.state && it.Category != q.state) {
			return false
		}
	}
	if q.selected == nil && len(q.words) > 0 {
		hay := haystack(it)
		id := strings.ToLower(it.ID)
		for _, word := range q.words {
			w := word.key
			// A word the item's whole id is matches it; a part of an id
			// does not, or a host name or a date would match every item.
			found := id != "" && w == id
			for _, h := range hay {
				found = found || strings.Contains(h, w)
			}
			// A task's number also finds what names the task by its id,
			// such as a note whose field holds the id.
			if tid := q.numbered[w]; tid != "" && !found {
				found = id == tid || it.Todo && (strings.EqualFold(it.BlockedBy, tid) || strings.EqualFold(it.ParentID, tid))
				for _, h := range hay {
					found = found || strings.Contains(h, tid)
				}
			}
			if !found {
				return false
			}
		}
	}
	return true
}

// haystack lists what an item's words are looked for in: its text, the
// values of its topic, also and detail, its fields, and a topic's slug and
// names; all in lower case.
func haystack(it *Item) []string {
	hay := []string{it.Text}
	if t := shownTopic(it); t != "" {
		hay = append(hay, t)
	}
	if p := it.Place; p != nil {
		hay = append(append(hay, p.also...), p.detail...)
	}
	for _, fv := range it.Fields {
		if fv.One != "" {
			hay = append(hay, fv.One)
		}
		hay = append(append(hay, fv.Many...), fv.RawMany...)
		if fv.RawOne != "" {
			hay = append(hay, fv.RawOne)
		}
	}
	if it.Topic != nil {
		hay = append(append(hay, it.Topic.Node.Name), it.Topic.Names...)
	}
	for i, h := range hay {
		hay[i] = strings.ToLower(h)
	}
	return hay
}

// cmdFind lists the store's items that pass the filters given.
func cmdFind(args []string) {
	q := parseFind(args)
	if q.json {
		// standard output holds the one document
		defer std.sayInto(std.err)()
	}
	sto := openReadNamed(q.topic)
	s, c := sto.Settings, sto.Cat
	q.check(s)
	q.prepareWhere(c)
	q.prepareWords(c)
	var node *TreeNode
	if q.topic != "" {
		if node = c.resolve(q.topic); node == nil {
			stop := ""
			if s := likelyAfter(c, q.topic, nil); s != "" {
				stop = "." + s
			}
			asked := unknownName3()
			if stop == "" && asked != "" {
				stop = "." // the sync sentence follows
			}
			die("find: --topic '%s' is not in this store's tree; topictree settings prints the tree's values, and topictree find --kind topic lists the open topics%s%s", q.topic, stop, asked)
		}
	}
	for _, n := range q.notes {
		fmt.Fprintln(std.err, "topictree: "+n)
	}
	var items []*Item
	for _, it := range c.Items {
		if q.matches(it, node, s) && q.matchesWhere(it, c) {
			items = append(items, it)
		}
	}
	for _, f := range q.where {
		if out := leftOut(f.pending, f.invalid); out != "" {
			fmt.Fprintf(std.err, "topictree: find: --where %s left out: %s\n", f.arg, out)
		}
	}
	var totals *Totals
	if len(q.by) > 0 || len(q.sums) > 0 {
		totals = q.totals(items)
	}
	if q.json {
		printFindJSON(std.out, items, totals, s, q.text, q.whereArgs)
		return
	}
	c.printFindText(std.out, items, totals, q.text)
}

// prepareWords selects the named items or prepares the all-words matcher.
func (q *findQuery) prepareWords(c *Catalog) {
	mode, ids, missing, ambiguous := q.resolveIDs(c)
	if !mode {
		q.numberWords(c)
		return
	}
	q.selected = make(map[string]bool, len(ids))
	for _, id := range ids {
		q.selected[strings.ToLower(id)] = true
	}
	for _, word := range missing {
		q.notes = append(q.notes, fmt.Sprintf("find: %s names no item", word))
	}
	for _, word := range ambiguous {
		q.notes = append(q.notes, fmt.Sprintf("find: %s is ambiguous", word))
	}
}

// resolveIDs resolves whole item ids, earlier topic ids and task numbers.
// A missing or ambiguous name still counts as a name in an id query.
func (q *findQuery) resolveIDs(c *Catalog) (mode bool, ids, missing, ambiguous []string) {
	if q.allWords || len(q.words) == 0 {
		return false, nil, nil, nil
	}
	byWord := make(map[string]*Item, len(q.words))
	for _, word := range q.words {
		byWord[word.key] = c.byID[word.key]
	}
	for _, it := range c.Items {
		key := strings.ToLower(it.ID)
		if _, wanted := byWord[key]; wanted && key != "" {
			byWord[key] = it
		}
	}
	serial := serialField(c.S)
	for _, word := range q.words {
		if it := byWord[word.key]; it != nil {
			ids = append(ids, it.ID)
			continue
		}
		number := serialNumber(serial, word.key)
		switch {
		case number != "":
			pages := pagesNumbered(c, number)
			if len(pages) > 1 {
				ambiguous = append(ambiguous, word.arg)
				continue
			}
			if len(pages) == 1 && pages[0].ID != "" {
				ids = append(ids, pages[0].ID)
				continue
			}
		case c.S.namesItem(word.key), reDerived.MatchString(word.key):
		default:
			return false, nil, nil, nil
		}
		missing = append(missing, word.arg)
	}
	return true, ids, missing, ambiguous
}

// numberWords finds the words that are a task's number, as written or in
// upper case, and keeps the task's id for each.
func (q *findQuery) numberWords(c *Catalog) {
	serial := serialField(c.S)
	if serial == nil {
		return
	}
	for _, word := range q.words {
		w := word.key
		forms := []string{w, strings.ToUpper(w)}
		if n := serialNumber(serial, w); n != "" {
			forms = append(forms, n)
		}
		for _, v := range once(forms) {
			if pages := pagesNumbered(c, v); len(pages) == 1 && pages[0].ID != "" {
				if q.numbered == nil {
					q.numbered = map[string]string{}
				}
				q.numbered[w] = strings.ToLower(pages[0].ID)
				break
			}
		}
	}
}

// shownID is an item's id as a list shows it; a page without one shows its
// path, and its entries and checkboxes their path and line.
func shownID(it *Item) string {
	switch {
	case it.ID != "":
		return it.ID
	case it.Part == "page" || it.Pos == 0:
		return it.Path
	}
	return it.Path + ":" + strconv.Itoa(it.Pos)
}

// itemLine holds the fixed columns and the title of an item's row, apart
// from its marks and its id, which a row too wide for the terminal keeps.
func itemLine(it *Item, first, number string) (fields []string, marks, id string) {
	date := it.Date
	if date == "" {
		date = "(no date)"
	}
	kind := it.Kind
	if it.Part == "entry" {
		kind = "entry"
	}
	topic := shownTopic(it)
	if topic == "" {
		topic = "(no topic)"
	}
	if it.Part == "record" {
		first, _, _ = strings.Cut(it.Text, "\n")
	}
	first = strings.TrimSpace(first)
	if r := []rune(first); len(r) > maxShown {
		first = string(r[:maxShown]) + "..."
	}
	title := strings.TrimSpace(number + " " + first)
	var rest []string
	switch {
	case it.Invalid:
		rest = append(rest, "[invalid]")
	case (it.Todo || it.Part == "checkbox") && it.State != "":
		rest = append(rest, "["+it.State+"]")
	}
	if len(it.ReplacedBy) > 0 {
		rest = append(rest, "[replaced]")
	}
	if it.Test {
		rest = append(rest, "[test]")
	}
	fields = []string{escapeDisplayWithTabs(date), escapeDisplayWithTabs(kind), escapeDisplayWithTabs(topic), escapeDisplayWithTabs(title)}
	return fields, escapeDisplayWithTabs(strings.Join(rest, "  ")), escapeDisplayWithTabs(shownID(it))
}

// findEntryHead drops the original line's structural Markdown marker and the
// first date capture, which supplies the item's date.
func findEntryHead(line string, tmpl *lineTemplate, invalid bool) string {
	holders, pattern := tmpl.holders, tmpl.full
	if invalid {
		holders, pattern = tmpl.leadHolders, tmpl.lead
	}
	match := pattern.FindStringSubmatchIndex(line)
	if match == nil {
		return line
	}
	prefix := 0
	if m := reListItem.FindStringSubmatchIndex(line); m != nil {
		prefix = m[5] // end of the list marker
	} else if m := reHeadLine.FindStringSubmatchIndex(line); m != nil {
		prefix = m[3] // end of the heading marker
	}
	// A marker inside a placeholder is content, including in title-first templates.
	if len(match) > 2 && match[2] >= 0 && match[2] < prefix {
		prefix = 0
	}
	for i, name := range holders {
		if name == "date" {
			start, end := match[2*i+2], match[2*i+3]
			left, right := line[:start], line[end:]
			if strings.HasPrefix(right, " ") || strings.HasPrefix(right, "\t") {
				left = strings.TrimRight(left, " \t")
			}
			line = left + right
			break
		}
	}
	return strings.TrimSpace(line[prefix:])
}

func (c *Catalog) printFindText(w io.Writer, items []*Item, totals *Totals, withText bool) {
	l := layoutOf(w)
	if len(items) == 0 {
		fmt.Fprintln(w, "No items.")
		if totals != nil {
			fmt.Fprintln(w)
		}
	}
	if totals != nil {
		totals.printText(w)
		if len(items) > 0 {
			fmt.Fprintln(w)
		}
	}
	rows := make([][]string, 0, len(items))
	marks, ids := make([]string, 0, len(items)), make([]string, 0, len(items))
	for _, it := range items {
		first, number := it.Head, ""
		if it.entryStart != nil {
			first = findEntryHead(first, it.entryStart, it.Invalid)
		}
		if it.Todo {
			number = numberOf(c.S, it.Page)
		}
		fields, m, id := itemLine(it, first, number)
		rows, marks, ids = append(rows, fields), append(marks, m), append(ids, id)
	}
	for i, p := range columnsParts(rows) {
		lines, _ := l.fitRow(p, marks[i], ids[i], "    ")
		for _, line := range lines {
			fmt.Fprintln(w, line)
		}
		it := items[i]
		if withText && it.Text != "" {
			for _, l := range strings.Split(it.Text, "\n") {
				if l = strings.TrimRight(l, " \t"); l == "" {
					fmt.Fprintln(w)
				} else {
					fmt.Fprintln(w, "    "+escapeDisplayWithTabs(l))
				}
			}
		}
	}
}

// jsonText writes a text as a JSON string, the characters of HTML left as
// they are.
func jsonText(s string) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(s)
	return strings.TrimRight(b.String(), "\n")
}

// jsonOr writes a text, or null when there is none.
func jsonOr(s string) string {
	if s == "" {
		return "null"
	}
	return jsonText(s)
}

func jsonList(xs []string) string {
	parts := make([]string, len(xs))
	for i, x := range xs {
		parts[i] = jsonText(x)
	}
	return "[" + strings.Join(parts, ",") + "]"
}

// The keys of an item in find's JSON, in the order they are written. Every
// item carries every key; a value that does not apply or was not written is
// null.
var itemKeys = []string{"id", "id_stable", "part", "kind", "path", "parent_id", "fingerprint", "anchor", "time", "date",
	"topic", "also", "detail", "under", "related", "names", "slug", "from", "op",
	"state", "state_category", "owner", "recheck", "blocked_by", "ref", "replaces", "amends", "allow", "page",
	"replaced_by", "host", "session", "job", "test", "fields", "inherited", "problems", "text"}

// fieldJSON writes a field's value with its state.
func fieldJSON(fv *FieldValue) string {
	switch fv.State {
	case "value":
		switch {
		case fv.Field.Many:
			if fv.Field.Type == "number" {
				return `{"state":"value","value":[` + strings.Join(fv.Many, ",") + `]}`
			}
			return `{"state":"value","value":` + jsonList(fv.Many) + `}`
		case fv.Field.Type == "number":
			return `{"state":"value","value":` + fv.One + `}`
		}
		return `{"state":"value","value":` + jsonText(fv.One) + `}`
	case "invalid": // raw is one text on a field that takes one value, a list on one that takes many
		raw := jsonText(fv.RawOne)
		if fv.Field.Many {
			raw = jsonList(fv.RawMany)
		}
		return `{"state":"invalid","value":null,"raw":` + raw + `}`
	}
	return `{"state":"` + fv.State + `","value":null}`
}

// itemJSON writes one item with every key.
func itemJSON(it *Item, s *Settings, withText bool) string {
	v := map[string]string{}
	for _, k := range itemKeys {
		v[k] = "null"
	}
	v["id"], v["id_stable"], v["part"], v["kind"], v["path"] = jsonOr(it.ID), fmt.Sprint(it.IDStable && it.ID != ""), jsonText(it.Part), jsonText(it.Kind), jsonText(it.Path)
	v["date"] = jsonOr(it.Date)
	if it.Part != "record" {
		v["parent_id"], v["fingerprint"], v["anchor"] = jsonOr(it.ParentID), jsonOr(it.Fingerprint), jsonOr(it.Anchor)
		if it.Part == "checkbox" {
			v["state"], v["state_category"] = jsonOr(it.State), jsonOr(it.Category)
		}
	}
	itemKeysJSON(it, s, v)
	var fields []string
	for _, fv := range it.Fields {
		fields = append(fields, jsonText(fv.Field.Name)+":"+fieldJSON(fv))
	}
	v["fields"] = "{" + strings.Join(fields, ",") + "}"
	v["inherited"] = jsonList(it.Inherited)
	var problems []string
	for _, p := range shownProblems(it.Problems) {
		problems = append(problems, p.String())
	}
	v["problems"] = jsonList(problems)
	if withText {
		v["text"] = jsonText(it.Text)
	}
	parts := make([]string, len(itemKeys))
	for i, k := range itemKeys {
		parts[i] = `"` + k + `":` + v[k]
	}
	// A task's entry says whether it was written after the close and whether
	// it is the closing entry; null on other items.
	after, closing := "null", "null"
	if it.Part == "entry" && it.Page != nil && it.Page.Kind.Name == s.TodoKind {
		after, closing = fmt.Sprint(it.AfterClose), fmt.Sprint(closingEntry(s, it.Page) == it)
	}
	parts = append(parts, `"after_close":`+after, `"closing":`+closing)
	return "{" + strings.Join(parts, ",") + "}"
}

// itemKeysJSON writes the keys of an item's placing, a record's own keys and
// a task's state and the keys that go with it.
func itemKeysJSON(it *Item, s *Settings, v map[string]string) {
	if it.Todo {
		v["state"], v["state_category"] = jsonOr(it.State), jsonOr(it.Category)
		v["owner"] = jsonList(it.Owner)
		v["recheck"], v["blocked_by"] = jsonOr(it.Recheck), jsonOr(it.BlockedBy)
	}
	v["topic"] = jsonOr(shownTopic(it))
	v["also"] = "[]"
	if s.Detail {
		v["detail"] = "[]"
	}
	if p := it.Place; p != nil {
		v["also"] = jsonList(p.also)
		if s.Detail {
			v["detail"] = jsonList(p.detail)
		}
	}
	r := it.Rec
	if r == nil {
		return
	}
	v["time"] = jsonOr(r.Time)
	v["host"], v["session"], v["job"] = jsonOr(r.Host), jsonOr(r.Session), jsonOr(r.Job)
	v["test"] = fmt.Sprint(it.Test)
	if t := it.Topic; t != nil {
		switch {
		case t.Node.Parent != nil:
			v["under"] = jsonText(canon(t.Node.Parent).Name)
		case t.UnderRaw != "":
			v["under"] = jsonText(t.UnderRaw)
		}
		v["related"], v["names"], v["from"] = jsonList(t.Related), jsonList(t.Names), jsonList(t.From)
		v["slug"], v["op"] = jsonText(t.Node.Name), jsonOr(t.Op)
	} else {
		v["parent_id"] = jsonOr(r.one["parent"])
		v["ref"], v["replaces"], v["amends"] = jsonOr(r.one["ref"]), jsonOr(r.one["replaces"]), jsonOr(r.one["amends"])
		v["page"] = jsonOr(r.one["page"])
		if it.Kind == "change" {
			v["op"] = jsonOr(r.one["op"])
		}
		if r.has("allow") {
			v["allow"] = jsonList(r.lists["allow"])
		}
	}
	if it.Kind == "decision" {
		v["replaced_by"] = jsonList(it.ReplacedBy)
	}
}

// printFindJSON writes the contract: one document with version, items and
// totals, one item per line.
func printFindJSON(w io.Writer, items []*Item, totals *Totals, s *Settings, withText bool, where []string) {
	fmt.Fprintln(w, `{"version":1,"items":[`)
	for i, it := range items {
		end := ","
		if i == len(items)-1 {
			end = ""
		}
		fmt.Fprintln(w, itemJSON(it, s, withText)+end)
	}
	t := "null"
	if totals != nil {
		t = totals.json()
	}
	query := ""
	if len(where) > 0 {
		query = `,"query":{"where":` + jsonList(where) + `}`
	}
	fmt.Fprintln(w, `],"totals":`+t+`,"sync_stop":`+syncStopJSON()+query+`}`)
}

// serialNumber gives a word as the serial number it names, in its series'
// own letter case (prefixes may be lower case, and numbers compare exactly);
// "" when the word names none.
func serialNumber(f *Field, word string) string {
	if f == nil {
		return ""
	}
	i := strings.IndexFunc(word, func(r rune) bool { return r >= '0' && r <= '9' })
	if i <= 0 || strings.Trim(word[i:], "0123456789") != "" {
		return ""
	}
	for _, s := range f.Series { // a series written as the word is wins
		if s.Prefix == word[:i] {
			return word
		}
	}
	for _, s := range f.Series {
		if strings.EqualFold(s.Prefix, word[:i]) {
			return s.Prefix + word[i:]
		}
	}
	return ""
}
