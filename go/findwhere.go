package main

import (
	"math/big"
	"regexp"
	"strings"
)

var whereOperator = regexp.MustCompile(`^(?:!=|<=|>=|=|<|>|:)`)

type whereFilter struct {
	arg, op, value   string
	field            *Field
	taskKey          bool
	number           *big.Rat
	pending, invalid int
}

func whereKeys(s *Settings) []string {
	var keys []string
	for _, f := range s.Fields {
		keys = append(keys, f.Name)
	}
	for _, k := range todoPageKeys {
		if !contains(keys, k) {
			keys = append(keys, k)
		}
	}
	return keys
}

// splitWhere prefers an operator after a known key. A field name can itself
// hold punctuation that also appears in an operator.
func splitWhere(arg string, keys []string) (key, op, value string) {
	for i := range arg {
		if !strings.ContainsRune("!<>=:", rune(arg[i])) {
			continue
		}
		operator := whereOperator.FindString(arg[i:])
		if operator == "" {
			continue
		}
		before, after := arg[:i], arg[i+len(operator):]
		if contains(keys, before) {
			return before, operator, after
		}
		if op == "" {
			key, op, value = before, operator, after
		}
	}
	return
}

func (q *findQuery) prepareWhere(c *Catalog) {
	if len(q.whereArgs) == 0 {
		return
	}
	s := c.S
	keys := whereKeys(s)
	splitKeys := append(append([]string{}, keys...), "state", s.TodoState)
	day, _ := today(s)
	for _, arg := range q.whereArgs {
		key, op, value := splitWhere(arg, splitKeys)
		switch {
		case key == "" || (op == ":" && value != "none" && value != "pending"):
			die("find: --where '%s' needs a field comparison, <key>:none or <key>:pending", arg)
		case key == "state" || key == s.TodoState:
			die("find: --where '%s' names the state; use --state", arg)
		case !contains(keys, key):
			die("find: --where '%s' names an unknown field; the keys: %s", arg, joinList(keys))
		}
		w := whereFilter{arg: arg, op: op, value: value, field: s.Field(key)}
		if w.field == nil || (contains(todoPageKeys, key) && len(q.kinds) == 1 && q.kinds[0] == s.TodoKind) {
			w.taskKey = true
			w.field = &Field{Name: key}
			switch key {
			case "owner":
				w.field.Type, w.field.Many = "list", true
			case "recheck":
				w.field.Type = "date"
			case "blocked_by":
				w.field.Type = "link"
			}
		}
		w.prepare(c, day)
		q.where = append(q.where, w)
	}
}

func (w *whereFilter) prepare(c *Catalog, day string) {
	f := w.field
	switch {
	case w.op == ":":
		return
	case w.value == "":
		die("find: --where '%s' needs a value; use %s:none or %s:pending", w.arg, f.Name, f.Name)
	case f.Pending != nil && w.value == *f.Pending:
		die("find: --where '%s' uses the pending text; use %s:pending", w.arg, f.Name)
	case w.op != "=" && w.op != "!=" && f.Type != "date" && f.Type != "number":
		die("find: --where '%s' cannot order the %s field '%s'; use = or !=", w.arg, f.Type, f.Name)
	}
	valid := true
	switch f.Type {
	case "list":
		lf := c.L.Fields[f.Name]
		if w.taskKey {
			lf = c.L.Owner
		}
		lv := lf.Lookup(w.value)
		if lv == nil {
			die("find: --where '%s': '%s' is not a value of %s", w.arg, w.value, lf.Path)
		}
		w.value = lv.Name
	case "number":
		// A comparison bound can fall outside the field's recording range.
		valid = reFieldNumber.MatchString(w.value)
		w.number = ratOf(w.value)
	case "date":
		if w.value == "today" {
			w.value = day
		}
		valid = realDate(w.value)
	case "link":
		valid = isLink(w.value) || (w.taskKey && c.S.namesItem(w.value))
	default:
		r := &RecordFile{}
		w.value, valid = r.typed(f, w.value, 0, c.L)
	}
	if !valid {
		die("find: --where '%s' needs a %s value for '%s'", w.arg, f.Type, f.Name)
	}
}

// values reads what an item holds under the filter's key. The built-in task
// keys are inherited by the task's entries and checkboxes.
func (w *whereFilter) values(it *Item, c *Catalog, inherit bool) (one string, many []string, state int) {
	key := w.field.Name
	if w.taskKey {
		if !it.Todo && inherit && it.Page != nil && it.Page.Kind.Name == c.S.TodoKind {
			it = it.Page.items[0]
		}
		if !it.Todo {
			return "", nil, holdsNone
		}
		if it.Page != nil {
			hv := it.Page.FM.Header[key]
			if hv != nil && (hv.Bad || hv.Shape == "a map" || (key != "owner" && hv.Shape == "a list")) {
				return "", nil, holdsInvalid
			}
		}
		switch key {
		case "owner":
			for _, owner := range it.Owner {
				if c.L.Owner.Lookup(owner) == nil {
					return "", nil, holdsInvalid
				}
			}
			if len(it.Owner) > 0 {
				return "", it.Owner, holdsValue
			}
		case "recheck":
			if it.Recheck != "" {
				if !realDate(it.Recheck) {
					return "", nil, holdsInvalid
				}
				return it.Recheck, nil, holdsValue
			}
		case "blocked_by":
			if v := it.BlockedBy; v != "" {
				r := &RecordFile{}
				c.blockedCheck(r, v, 0)
				if len(r.Problems) > 0 {
					return "", nil, holdsInvalid
				}
				return v, nil, holdsValue
			}
		}
		return "", nil, holdsNone
	}
	fv := fieldOf(it, w.field)
	switch {
	case fv == nil || fv.State == "not_recorded" || (!inherit && contains(it.Inherited, key)):
		return "", nil, holdsNone
	case fv.State == "pending":
		return "", nil, holdsPending
	case fv.State == "invalid":
		return "", nil, holdsInvalid
	}
	return fv.One, fv.Many, holdsValue
}

func (w *whereFilter) compare(value string) bool {
	order := strings.Compare(value, w.value)
	if w.number != nil {
		order = ratOf(value).Cmp(w.number)
	}
	switch w.op {
	case "<":
		return order < 0
	case "<=":
		return order <= 0
	case ">":
		return order > 0
	case ">=":
		return order >= 0
	}
	return order == 0
}

func (w *whereFilter) matches(it *Item, c *Catalog, inherit bool) bool {
	one, many, state := w.values(it, c, inherit)
	if w.op == ":" {
		return (w.value == "none" && state == holdsNone) || (w.value == "pending" && state == holdsPending)
	}
	switch state {
	case holdsNone:
		return false
	case holdsPending:
		w.pending++
		return false
	case holdsInvalid:
		w.invalid++
		return false
	}
	if !w.field.Many {
		return w.compare(one) != (w.op == "!=")
	}
	for _, v := range many {
		if w.compare(v) {
			return w.op != "!="
		}
	}
	return w.op == "!="
}

func (q *findQuery) matchesWhere(it *Item, c *Catalog) bool {
	if len(q.where) == 0 {
		return true
	}
	inherit := (it.Part == "entry" || it.Part == "checkbox") && contains(q.parts, it.Part)
	match := true
	for i := range q.where {
		// Every comparison counts the pending and invalid values it sees.
		if !q.where[i].matches(it, c, inherit) {
			match = false
		}
	}
	return match
}
