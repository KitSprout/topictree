package main

import (
	"fmt"
	"io"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"time"
)

// find's totals: how many items were counted, a table of shares per --by key
// with one value per item, an involved table where an item may hold several,
// and a sum per --sum field. A value that is pending or invalid is counted
// apart, never among the items without a value.

// totalsRow is one row of a table: a value, how many items hold it, and for
// a table of shares its share, in tenths of a percent.
type totalsRow struct {
	Value string
	Title string
	Path  string // for a page whose kind has no title
	None  bool   // the row of the items without a value
	Count int
	Share int
	Sums  []*totalsSum
}

// totalsTable is the table of one --by key.
type totalsTable struct {
	Key              string
	Number           bool // the key is a number field: its values are numbers in the JSON
	Shares           bool // the table has shares: one value per item
	Involved         bool // the key has an involved table
	Rows             []totalsRow
	InvolvedRows     []totalsRow
	Pending, Invalid int
}

// totalsSum is the sum of one --sum field.
type totalsSum struct {
	Field            string
	Sum              string
	Pending, Invalid int
}

// Totals is what --by and --sum ask for.
type Totals struct {
	Count        int // the items counted, test records left out
	WithoutTopic int
	UnknownTopic int
	TestLeftOut  int
	Tables       []*totalsTable
	Sums         []*totalsSum
}

// period gives the period a date falls in: the day, the ISO 8601 week, the
// month, the quarter or the year.
func period(date, unit string) string {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return ""
	}
	switch unit {
	case "day":
		return date
	case "week":
		y, w := t.ISOWeek()
		return fmt.Sprintf("%04d-W%02d", y, w)
	case "month":
		return date[:7]
	case "quarter":
		return fmt.Sprintf("%s-Q%d", date[:4], (int(t.Month())+2)/3)
	}
	return date[:4]
}

// The states of an item's value under a --by key.
const (
	holdsValue = iota
	holdsNone
	holdsPending
	holdsInvalid
)

// fieldOf finds an item's value of a field; nil when the field does not
// apply on the item's kind.
func fieldOf(it *Item, f *Field) *FieldValue {
	for _, fv := range it.Fields {
		if fv.Field.Name == f.Name {
			return fv
		}
	}
	return nil
}

// one gives an item's one value under a key that has a table of shares.
func (q *findQuery) one(it *Item, k byKey) (string, int) {
	p := it.Place
	switch k.what {
	case "topic", "level":
		switch {
		case p == nil || p.topicRaw == "":
			return "", holdsNone
		case p.topic == nil:
			return "", holdsInvalid
		case k.what == "topic":
			return canon(p.topic).Name, holdsValue
		}
		if v := levelValue(canon(p.topic), k.level); v != nil {
			return v.Name, holdsValue
		}
		return "", holdsNone
	case "kind":
		return it.Kind, holdsValue
	case "page":
		if it.Page != nil {
			return it.Page.Path, holdsValue
		}
		return "", holdsNone
	case "state":
		st, ok := q.stateOf(it)
		switch {
		case !ok:
			return "", holdsNone
		case it.Category == "":
			return "", holdsInvalid
		}
		return st, holdsValue
	case "period":
		if v := period(it.Date, k.arg); v != "" {
			return v, holdsValue
		}
		return "", holdsNone
	case "field":
		fv := fieldOf(it, k.field)
		switch {
		case fv == nil || fv.State == "not_recorded":
			return "", holdsNone
		case fv.State == "pending":
			return "", holdsPending
		case fv.State == "invalid":
			return "", holdsInvalid
		}
		return fv.One, holdsValue
	}
	return "", holdsNone
}

// several gives the values an item is involved with under a key: the level's
// values its also: reaches, its also: or detail: values, or the values of a
// field that takes many.
func (q *findQuery) several(it *Item, k byKey) (values []string, state int) {
	add := func(v string) {
		if !contains(values, v) {
			values = append(values, v)
		}
	}
	p := it.Place
	switch k.what {
	case "level":
		for _, n := range it.Reach {
			if v := levelValue(n, k.level); v != nil {
				add(v.Name)
			}
		}
	case "also":
		if p != nil {
			for _, n := range p.alsoAt {
				add(n.Name)
			}
			if p.alsoBad {
				return values, holdsInvalid
			}
		}
	case "detail":
		if p != nil {
			for _, n := range p.detailAt {
				add(n.Name)
			}
			if p.detBad {
				return values, holdsInvalid
			}
		}
	case "field":
		fv := fieldOf(it, k.field)
		switch {
		case fv == nil:
		case fv.State == "pending":
			return nil, holdsPending
		case fv.State == "invalid":
			return nil, holdsInvalid
		default:
			for _, v := range fv.Many {
				add(v)
			}
		}
	}
	return values, holdsValue
}

// rowsOf totals each group. Periods are in order of time, anything else the
// largest count first and then by value.
func (q *findQuery) rowsOf(groups map[string][]*Item, k byKey) []totalsRow {
	var rows []totalsRow
	for v, items := range groups {
		r := totalsRow{Value: v, Count: len(items), Sums: sumFields(items, q.sums)}
		if k.what == "page" {
			pg := items[0].Page
			if pg.ID != "" {
				r.Value = pg.ID
			}
			if pg.hasHeading {
				r.Title = pg.Title
			} else if pg.ID != "" {
				r.Path = pg.Path
			}
		}
		rows = append(rows, r)
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if k.what != "period" && a.Count != b.Count {
			return a.Count > b.Count
		}
		return naturalLess(a.Value, b.Value)
	})
	return rows
}

// share gives each row its share in tenths of a percent, rounded by largest
// remainder so that they add up to 100.
func share(rows []totalsRow) {
	total := 0
	for _, r := range rows {
		total += r.Count
	}
	if total == 0 {
		return
	}
	left := 1000
	rest := make([]int, len(rows))
	for i := range rows {
		rows[i].Share = rows[i].Count * 1000 / total
		rest[i] = rows[i].Count * 1000 % total
		left -= rows[i].Share
	}
	for ; left > 0; left-- {
		best := 0
		for i := range rest {
			if rest[i] > rest[best] {
				best = i
			}
		}
		rows[best].Share++
		rest[best] = -1
	}
}

// totals counts the items listed, the test records left out: records and
// pages by default; with --part entry or --part checkbox, those instead,
// so that a page is never counted together with its entries or
// checkboxes; with --part record or page alone, the parts it names.
func (q *findQuery) totals(items []*Item) *Totals {
	t := &Totals{}
	parts := []string{"record", "page"}
	switch {
	case contains(q.parts, "entry") || contains(q.parts, "checkbox"):
		parts = nil
		for _, p := range q.parts {
			if p == "entry" || p == "checkbox" {
				parts = append(parts, p)
			}
		}
	case len(q.parts) > 0:
		parts = q.parts
	}
	var counted []*Item
	for _, it := range items {
		if it.Kind == "refile" || !contains(parts, it.Part) { // a refile is applied to its target; never an item of the totals
			continue
		}
		if it.Test {
			t.TestLeftOut++
			continue
		}
		counted = append(counted, it)
		switch p := it.Place; {
		case p == nil || p.topicRaw == "":
			t.WithoutTopic++
		case p.topic == nil:
			t.UnknownTopic++
		}
	}
	t.Count = len(counted)
	for _, k := range q.by {
		tb := &totalsTable{Key: k.arg, Number: k.what == "field" && k.field.Type == "number"}
		tb.Shares = !(k.what == "also" || k.what == "detail" || (k.what == "field" && k.field.Many))
		tb.Involved = !tb.Shares || k.what == "level"
		groups, involved := map[string][]*Item{}, map[string][]*Item{}
		var none []*Item
		for _, it := range counted {
			if tb.Shares {
				switch v, state := q.one(it, k); state {
				case holdsValue:
					groups[v] = append(groups[v], it)
				case holdsNone:
					none = append(none, it)
				case holdsPending:
					tb.Pending++
				case holdsInvalid:
					tb.Invalid++
				}
			}
			if tb.Involved {
				vs, state := q.several(it, k)
				for _, v := range vs {
					involved[v] = append(involved[v], it)
				}
				switch state {
				case holdsPending:
					tb.Pending++
				case holdsInvalid:
					tb.Invalid++
				}
			}
		}
		tb.Rows = q.rowsOf(groups, k)
		share(tb.Rows)
		if len(none) > 0 {
			tb.Rows = append(tb.Rows, totalsRow{None: true, Count: len(none), Sums: sumFields(none, q.sums)})
		}
		tb.InvolvedRows = q.rowsOf(involved, k)
		t.Tables = append(t.Tables, tb)
	}
	t.Sums = sumFields(counted, q.sums)
	return t
}

// sumFields sums the same fields for a row or for all counted items.
func sumFields(items []*Item, fields []*Field) []*totalsSum {
	var sums []*totalsSum
	for _, f := range fields {
		ts := &totalsSum{Field: f.Name}
		sum, scale := new(big.Rat), 0
		for _, it := range items {
			fv := fieldOf(it, f)
			switch {
			case fv == nil || contains(it.Inherited, f.Name): // never an inherited copy
			case fv.State == "pending":
				ts.Pending++
			case fv.State == "invalid":
				ts.Invalid++
			case fv.State == "value":
				vs := fv.Many
				if !f.Many {
					vs = []string{fv.One}
				}
				for _, v := range vs {
					sum.Add(sum, ratOf(v))
					if _, frac, ok := strings.Cut(v, "."); ok && len(frac) > scale {
						scale = len(frac)
					}
				}
			}
		}
		ts.Sum = plainNumber(sum.FloatString(scale))
		sums = append(sums, ts)
	}
	return sums
}

func percent(tenths int) string { return strconv.Itoa(tenths/10) + "." + strconv.Itoa(tenths%10) }

// leftOut says what a table or a sum left out: "1 pending, 1 invalid".
func leftOut(pending, invalid int) string {
	var parts []string
	if pending > 0 {
		parts = append(parts, strconv.Itoa(pending)+" pending")
	}
	if invalid > 0 {
		parts = append(parts, strconv.Itoa(invalid)+" invalid")
	}
	return strings.Join(parts, ", ")
}

// printRows prints a table's rows in columns: the value, the count, and the
// share where the row has one.
func printRows(w io.Writer, rows []totalsRow, shares bool) {
	l := layoutOf(w)
	wide, digits, marks := 0, 0, 0
	name := func(r totalsRow) string {
		if r.None {
			return "(none)"
		}
		if r.Title != "" {
			return escapeDisplayWithTabs(r.Value + "  " + r.Title)
		}
		if r.Path != "" {
			return escapeDisplayWithTabs(r.Value + "  " + r.Path)
		}
		return escapeDisplayWithTabs(r.Value)
	}
	for _, r := range rows {
		if n := len(strconv.Itoa(r.Count)); n > digits {
			digits = n
		}
		if n := len(percent(r.Share)) + 1; shares && !r.None && n > marks {
			marks = n
		}
	}
	// The figures of a row, from the two spaces before its count.
	tail := func(r totalsRow) string {
		t := fmt.Sprintf("  %*d", digits, r.Count)
		if shares && !r.None {
			t += fmt.Sprintf("  %*s", marks, percent(r.Share)+"%")
		}
		for i, s := range r.Sums {
			if i == 0 && shares && r.None {
				t += strings.Repeat(" ", marks+2)
			}
			t += "  " + escapeDisplayWithTabs(s.Field) + " " + s.text()
		}
		return t
	}
	// On a terminal the name keeps the room the widest figures leave it, cut
	// as any title is; where that is less than minTitleCells, every row's
	// figures go on a line of their own under its name, the whole width left
	// to the name.
	names := make([]string, len(rows))
	widest, room := 0, 0
	for _, r := range rows {
		widest = max(widest, cells(tail(r)))
	}
	if l.on {
		room = max(l.width-1, 1) - 2 - widest
	}
	stacked := false
	if l.on && room < minTitleCells {
		for _, r := range rows {
			stacked = stacked || cutCells(name(r)) > room // a table whose names all fit whole stays on one line a row
		}
	}
	for i, r := range rows {
		names[i] = name(r)
		if l.on && !stacked {
			names[i], _ = cut(names[i], room)
		}
		wide = max(wide, cells(names[i]))
	}
	for i, r := range rows {
		if stacked {
			fmt.Fprintln(w, l.mainLine("  "+names[i]))
			fmt.Fprintln(w, "  "+tail(r)) // a line wider than the terminal is left to it
			continue
		}
		fmt.Fprintln(w, "  "+names[i]+strings.Repeat(" ", wide-cells(names[i]))+tail(r))
	}
}

// printText prints the totals, one block per key.
func (t *Totals) printText(w io.Writer) {
	l := layoutOf(w)
	fmt.Fprintln(w, l.heading("Totals"))
	for _, total := range []struct {
		label string
		count int
	}{
		{"counted", t.Count},
		{"without a main topic", t.WithoutTopic},
		{"topic not in the tree", t.UnknownTopic},
		{"test records left out", t.TestLeftOut},
	} {
		if total.count > 0 {
			fmt.Fprintf(w, "  %s: %d\n", total.label, total.count)
		}
	}
	for _, tb := range t.Tables {
		out := leftOut(tb.Pending, tb.Invalid)
		if tb.Shares {
			fmt.Fprintln(w, l.heading("by "+escapeDisplayWithTabs(tb.Key)+":"))
			printRows(w, tb.Rows, true)
			if out != "" {
				fmt.Fprintln(w, "  left out: "+out)
			}
		}
		if tb.Involved && (len(tb.InvolvedRows) > 0 || !tb.Shares) {
			note := "one item may appear under several values"
			if len(t.Sums) > 0 {
				note += "; sums count such an item under each value"
			}
			fmt.Fprintln(w, l.heading("involved, by "+escapeDisplayWithTabs(tb.Key)+" ("+note+"):"))
			printRows(w, tb.InvolvedRows, false)
			if out != "" && !tb.Shares {
				fmt.Fprintln(w, "  left out: "+out)
			}
		}
	}
	for _, s := range t.Sums {
		fmt.Fprintln(w, "sum of "+s.Field+": "+s.text())
	}
}

func (s *totalsSum) text() string {
	if out := leftOut(s.Pending, s.Invalid); out != "" {
		return s.Sum + " (left out: " + out + ")"
	}
	return s.Sum
}

func (r totalsRow) json(value func(string) string, shares bool) string {
	v, sh := "null", "null"
	if !r.None {
		v, sh = value(r.Value), percent(r.Share)
	}
	row := fmt.Sprintf(`{"value":%s,"count":%d`, v, r.Count)
	if shares {
		row += `,"share":` + sh
	}
	if r.Title != "" {
		row += `,"title":` + jsonText(r.Title)
	}
	if r.Path != "" {
		row += `,"path":` + jsonText(r.Path)
	}
	var sums, left []string
	for _, s := range r.Sums {
		field := jsonText(s.Field)
		sums = append(sums, field+":"+jsonText(s.Sum))
		if s.Pending > 0 || s.Invalid > 0 {
			left = append(left, fmt.Sprintf(`%s:{"pending":%d,"invalid":%d}`, field, s.Pending, s.Invalid))
		}
	}
	if len(sums) > 0 {
		row += `,"sums":{` + strings.Join(sums, ",") + "}"
	}
	if len(left) > 0 {
		row += `,"sums_left_out":{` + strings.Join(left, ",") + "}"
	}
	return row + "}"
}

// json writes the totals as the JSON contract has them.
func (t *Totals) json() string {
	var groups, involved, sums, left []string
	for _, tb := range t.Tables {
		key := jsonText(tb.Key) + ":"
		value := jsonText
		if tb.Number {
			value = func(v string) string { return v }
		}
		if tb.Shares {
			var rows []string
			for _, r := range tb.Rows {
				rows = append(rows, r.json(value, true))
			}
			groups = append(groups, key+"["+strings.Join(rows, ",")+"]")
		}
		if tb.Involved {
			var rows []string
			for _, r := range tb.InvolvedRows {
				rows = append(rows, r.json(value, false))
			}
			involved = append(involved, key+"["+strings.Join(rows, ",")+"]")
		}
		left = append(left, fmt.Sprintf(`%s{"pending":%d,"invalid":%d}`, key, tb.Pending, tb.Invalid))
	}
	for _, s := range t.Sums {
		sums = append(sums, fmt.Sprintf(`%s:{"sum":%s,"pending":%d,"invalid":%d}`, jsonText(s.Field), s.Sum, s.Pending, s.Invalid))
	}
	obj := func(parts []string) string { return "{" + strings.Join(parts, ",") + "}" }
	return fmt.Sprintf(`{"count":%d,"without_topic":%d,"unknown_topic":%d,"test_left_out":%d,"groups":%s,"involved":%s,"sums":%s,"left_out":%s}`,
		t.Count, t.WithoutTopic, t.UnknownTopic, t.TestLeftOut, obj(groups), obj(involved), obj(sums), obj(left))
}
