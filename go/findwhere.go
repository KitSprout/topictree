package main

import (
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strings"
)

var whereOperator = regexp.MustCompile(`^(?:!=|<=|>=|=|<|>|:)`)

type whereFilter struct {
	arg, op, value   string
	field            *Field
	taskKey          bool
	task             *whereFilter
	incompatible     bool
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

func (q *findQuery) whereIncludesKind(kind string) bool {
	return len(q.kinds) == 0 || contains(q.kinds, kind)
}

func (q *findQuery) whereIncludesPage() bool {
	return len(q.parts) == 0 || slices.ContainsFunc(q.parts, func(part string) bool { return part != "record" })
}

// whereIncludesField says whether a declared field applies to a selected kind.
// skipTask leaves out the task kind when it has its own key of that name.
func (q *findQuery) whereIncludesField(s *Settings, f *Field, skipTask bool) bool {
	includes := func(kind string) bool {
		return q.whereIncludesKind(kind) && (f.Kinds == nil || contains(f.Kinds, kind))
	}
	if len(q.parts) == 0 || contains(q.parts, "record") {
		for _, kind := range recordKinds3 {
			if includes(kind) {
				return true
			}
		}
	}
	if q.whereIncludesPage() {
		for _, k := range s.Kinds {
			if !(skipTask && k.Name == s.TodoKind) && includes(k.Name) {
				return true
			}
		}
	}
	return false
}

func taskWhereField(key string) *Field {
	f := &Field{Name: key}
	switch key {
	case "owner":
		f.Type, f.Many = "list", true
	case "recheck":
		f.Type = "date"
	case "blocked_by":
		f.Type = "link"
	}
	return f
}

func (q *findQuery) prepareWhere(c *Catalog) {
	if len(q.whereArgs) == 0 {
		return
	}
	s := c.S
	keys := whereKeys(s)
	splitKeys := append(append([]string{}, keys...), "state", s.TodoState)
	taskSelected := s.TodoKind != "" && q.whereIncludesKind(s.TodoKind) && q.whereIncludesPage()
	day, _ := today(s)
	for _, arg := range q.whereArgs {
		key, op, value := splitWhere(arg, splitKeys)
		field := s.Field(key)
		switch {
		case key == "" || (op == ":" && value != "none" && value != "pending"):
			die("find: --where '%s' needs a field comparison, <key>:none or <key>:pending", arg)
		case (key == "state" || key == s.TodoState) &&
			(field == nil || !q.whereIncludesField(s, field, key == s.TodoState)):
			die("find: --where '%s' names the state; use --state", arg)
		case !contains(keys, key):
			die("find: --where '%s' names an unknown field; the keys: %s", arg, joinList(keys))
		}
		w := whereFilter{arg: arg, op: op, value: value, field: field}
		if field == nil || (contains(todoPageKeys, key) && taskSelected) {
			task := w
			task.field, task.taskKey = taskWhereField(key), true
			if field == nil || !q.whereIncludesField(s, field, true) {
				w = task
			} else {
				w.task = &task
			}
		}
		err := w.prepare(c, day)
		if w.task == nil {
			if err != nil {
				die("%s", err)
			}
		} else {
			taskErr := w.task.prepare(c, day)
			if err != nil && taskErr != nil {
				die("%s (task field). Use --kind to narrow the query.", taskErr)
			}
			w.incompatible = err != nil
			w.task.incompatible = taskErr != nil
		}
		q.where = append(q.where, w)
	}
}

func (w *whereFilter) prepare(c *Catalog, day string) error {
	f := w.field
	switch {
	case w.op == ":":
		return nil
	case w.value == "":
		return fmt.Errorf("find: --where '%s' needs a value; use %s:none or %s:pending", w.arg, f.Name, f.Name)
	case f.Pending != nil && w.value == *f.Pending:
		return fmt.Errorf("find: --where '%s' uses the pending text; use %s:pending", w.arg, f.Name)
	case w.op != "=" && w.op != "!=" && f.Type != "date" && f.Type != "number":
		return fmt.Errorf("find: --where '%s' cannot order the %s field '%s'; use = or !=", w.arg, f.Type, f.Name)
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
			return fmt.Errorf("find: --where '%s': '%s' is not a value of %s", w.arg, w.value, lf.Path)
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
		return fmt.Errorf("find: --where '%s' needs a %s value for '%s'", w.arg, f.Type, f.Name)
	}
	return nil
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
	f := w
	if w.task != nil && it.Kind == c.S.TodoKind {
		f = w.task
	}
	if f.incompatible {
		return false
	}
	one, many, state := f.values(it, c, inherit)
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
	if !f.field.Many {
		return f.compare(one) != (w.op == "!=")
	}
	for _, v := range many {
		if f.compare(v) {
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
