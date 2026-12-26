package main

import (
	"fmt"
	"io"
	"strings"
)

// The record kinds: name, keys, then the command forms. %[1]s is ", detail"
// and %[2]s is " [--detail <d>,…]" in a store that turns detail on.
var recordKindText = [][]string{
	{"decision", "topic, also%[1]s; replaces or amends; allow",
		"topictree add decision --topic <t> [--also <t>,…]%[2]s [--replaces <id> | --amends <id>] [--allow '<kind>,…']",
		"text: the decision, then ## Words, ## Premises and ## Overrides"},
	{"note", "topic, also%[1]s",
		"topictree add note --topic <t> [--also <t>,…]%[2]s"},
	{"fix", "ref: a note",
		"topictree fix <id>"},
	{"topic", "slug, under; also, related, names; from and op on a rename or merge",
		"topictree topic add <slug> --under <node> [--also <top-level>,…] [--related <t>,…] [--names <n>,…]",
		"topictree topic update <slug> [--under <node>] [--also <top-level>,…] [--related <t>,…] [--names <n>,…] [--add-related <t>,…] [--add-names <n>,…]",
		"topictree topic rename|merge <from> <to>"},
	{"change", "topic, page; op: removed when the page is removed",
		"topictree checkin pages/<topic>.md --why '<one line>'"},
	{"refile", "ref: a decision or a note; topic, also%[1]s",
		"topictree refile <id> --topic <t> [--also <t>,…]%[2]s"},
}

// The decision rule for the default states, printed when a store has them.
var stateRule = []string{
	"Which state: someone on the owner list must answer or decide, or another item must finish -> waiting;",
	"an outside party, a result or an event -> monitoring; the user said not now -> deferred; otherwise -> todo.",
}

const stateRuleDeferred = `Dropped for a stated time ("not this year") is deferred, not dropped.`

func quoteAll(xs []string) string {
	var out []string
	for _, x := range xs {
		out = append(out, `"`+x+`"`)
	}
	return strings.Join(out, ", ")
}

// valueNames lists a list's values in the file's order, retired ones marked.
func valueNames(vs []*ListValue) string {
	var out []string
	for _, v := range vs {
		n := v.Name
		if v.Retired {
			n += " (retired)"
		}
		out = append(out, n)
	}
	return strings.Join(out, ", ")
}

// fileNote says where a list's values are kept and what state the file is in.
func fileNote(lf *ListFile) string {
	switch {
	case lf.NotRead == noListsFolder:
		return "no lists folder"
	case lf.NotRead != "":
		return lf.Path + " is not read"
	case lf.Missing:
		return lf.Path + " is missing"
	}
	return lf.Path
}

// listPhrase says what a list holds and where: "a, b (lists/x.md)".
func listPhrase(lf *ListFile) string {
	if len(lf.Values) == 0 {
		return "no values (" + fileNote(lf) + ")"
	}
	return valueNames(lf.Values) + " (" + fileNote(lf) + ")"
}

// kindRows gives a page kind's main line and its continuation lines.
func kindRows(st *Store, k *PageKind) [][]string {
	s := st.Settings
	line := fmt.Sprintf("folder %s, new pages %s; topic %s; id %s", k.Folder, k.Written, k.Topic, k.ID)
	if k.Folder == "" {
		line = fmt.Sprintf("no folder: its pages are found by %s: anywhere outside a kind's folder, and add does not make them; topic %s; id %s", s.KindKey, k.Topic, k.ID)
	}
	if k.Builtin {
		line += "; built in, state field " + k.State
	}
	if contains(warnedKinds3, k.Name) {
		line += "; a name that may become a built-in kind later (a warning)"
	}
	if k.ID == "date" {
		line += " (" + k.Name + "-<yyyy>-<mm>-<dd>)"
	}
	if k.DateField != "" {
		line += "; date field " + k.DateField
	}
	if s.KindKey != "" && k.Value() != k.Name {
		line += "; " + s.KindKey + ": " + k.Value()
	}
	rows := [][]string{{k.Name, line}}
	more := func(t string) { rows = append(rows, []string{"", t}) }
	if k.Template != "" {
		more("template: " + k.Template)
	}
	for _, e := range k.Entries {
		switch {
		case e.Upper != "" && e.Lower != "":
			more(fmt.Sprintf(`entries from "%s" to "%s": %s`, e.Upper, e.Lower, e.Start))
		case e.Upper != "" && k.DefaultEntries:
			more(fmt.Sprintf(`entries under "%s": %s (the built-in default)`, e.Upper, e.Start))
		case e.Upper != "":
			more(fmt.Sprintf(`entries under "%s": %s`, e.Upper, e.Start))
		case e.Lower != "":
			more(fmt.Sprintf(`entries up to "%s": %s`, e.Lower, e.Start))
		default:
			more("entries in the whole body: " + e.Start)
		}
	}
	if len(k.Entries) > 1 {
		var names []string
		for _, e := range k.Entries {
			if e.Upper != "" {
				names = append(names, "'"+e.Upper+"'")
			}
		}
		line := "entry names its section: --section " + orWords(names) // format 3's names
		if len(names) < len(k.Entries) {
			line += "; the section without a heading above it takes entries only by a hand edit, checked in with topictree checkin"
		}
		more(line)
	}
	if len(k.Checkboxes) > 0 {
		more("checkboxes under: " + quoteAll(k.Checkboxes))
	}
	if len(k.Checkboxes) > 1 {
		var names []string
		for _, h := range k.Checkboxes {
			names = append(names, "'"+h+"'")
		}
		more("checkbox names its section: --section " + orWords(names)) // format 3's name
	}
	if len(k.Protected) > 0 {
		more("protected: " + quoteAll(k.Protected))
	}
	if st.from != nil && st.Cat != nil && k.Folder != "" {
		// the gate: a kind whose generated writes are off says why; a
		// kind without a folder makes no pages at all
		if why := gateWhy(st, st.from, k); why != "" {
			more("writes off: " + strings.TrimPrefix(why, "the kind '"+k.Name+"' takes no generated writes: "))
		}
	}
	return rows
}

// fieldText says what a field holds: its type, bounds, list values or series,
// and the kinds it is allowed on.
func fieldText(st *Store, f *Field) string {
	t := f.Type
	switch {
	case f.NoType:
		t += " (no type written)"
	case f.Min != "" && f.Max != "":
		t += " " + f.Min + "–" + f.Max
	case f.Min != "":
		t += " ≥ " + f.Min
	case f.Max != "":
		t += " ≤ " + f.Max
	}
	if f.Many {
		t += ", many"
	}
	if f.Required {
		t += ", required"
	}
	if f.Pending != nil {
		t += `, pending "` + *f.Pending + `"`
	}
	if f.Type == "list" {
		t += ": " + listPhrase(st.Lists.Fields[f.Name])
	}
	if f.Type == "serial" {
		var sr []string
		for _, x := range f.Series {
			state := "open"
			if x.Closed {
				state = "closed"
			}
			sr = append(sr, x.Prefix+" ("+state+")")
		}
		t += ": unique, given by TopicTree; series " + strings.Join(sr, ", ")
	}
	if f.Kinds != nil {
		t += "; kinds: " + strings.Join(f.Kinds, ", ")
	}
	return t
}

func printKinds(w io.Writer, st *Store) {
	l := layoutOf(w)
	section := func(s string) { fmt.Fprintln(w, "\n"+l.heading(escapeDisplay(s))) }
	line := func(s string) { fmt.Fprintln(w, escapeDisplay(s)) }
	prose := func(s string) {
		s = "  " + escapeDisplay(s)
		if l.on {
			s = wrap(s, min(l.width, 100), 4)
		}
		fmt.Fprintln(w, s)
	}
	s := st.Settings
	zone := s.Zone
	if zone == "" {
		zone = "not known"
	}
	if s.ZoneNote != "" {
		zone += " (this machine's; " + s.ZoneNote + ")"
	}
	line(fmt.Sprintf("Store %s: format %d, time zone %s, prose %s", st.Root, newestFormat, zone, s.Language))
	// What the store is for and what stays out of it, in its own words.
	if len(s.About) > 0 {
		section("About this store (from its settings):")
		for _, text := range s.About {
			prose(text)
		}
	}
	// The rules every store shares, built into topictree.
	if rs := assistantRules(); len(rs) > 0 {
		section("Rules for assistants (every store):")
		for _, r := range rs {
			prose(r)
		}
	}
	var preferences []string
	if s.Skills != "skills" {
		preferences = append(preferences, "skills: "+s.Skills)
	}
	if s.OwnSkill {
		preferences = append(preferences, "skill: own")
	}
	if !s.TopicPageReminder {
		preferences = append(preferences, "reminders: {topic_page: false}")
	}
	if len(preferences) > 0 {
		fmt.Fprintln(w)
		for _, p := range preferences {
			line(p)
		}
	}
	// What the store refuses beyond the default, or lets through.
	if len(s.RefuseAllow) > 0 || len(s.RefuseAdd) > 0 || len(s.RefuseOn) > 0 || !s.Refuse["secrets"] || s.Refuse["personal_data"] {
		onOff := map[bool]string{true: "refused", false: "let through"}
		section("Refusals (from its settings):")
		text := "keys and passwords " + onOff[s.Refuse["secrets"]] + "; personal data " + onOff[s.Refuse["personal_data"]]
		if len(s.RefuseAllow) > 0 {
			text += "; let through: " + strings.Join(s.RefuseAllow, ", ")
		}
		var own, over, on []string
		for _, p := range s.RefuseAdd {
			if refusalKinds[p.label] {
				over = append(over, p.label)
			} else {
				own = append(own, p.label)
			}
		}
		for _, k := range s.RefuseOn {
			if !contains(over, k) {
				on = append(on, k)
			}
		}
		for _, part := range []struct {
			name  string
			kinds []string
		}{{"turned on", on}, {"overridden", over}, {"its own", own}} {
			if len(part.kinds) > 0 {
				text += "; " + part.name + ": " + strings.Join(part.kinds, ", ")
			}
		}
		prose(text + ".")
	}

	section("Record kinds (built in)")
	key, opt := "", ""
	if s.Detail {
		key, opt = ", detail", " [--detail <d>,…]"
	}
	var rows [][]string
	for _, k := range recordKindText {
		rows = append(rows, []string{k[0], fill(k[1], []any{key, opt})})
		for _, form := range k[2:] {
			if strings.Contains(form, "checkin pages/") {
				if s.Pages == "" {
					form = "(no topic-pages folder: a paths entry such as " + folderKindLine["page"] + " gives one)"
				}
				form = strings.ReplaceAll(form, "checkin pages/", "checkin "+quotedFolder(s.Pages))
			}
			rows = append(rows, []string{"", fill(form, []any{key, opt})})
		}
	}
	printSettingsRows(w, l, rows)
	if s.Records == "" {
		prose(fmt.Sprintf("This store gives no records folder, so it holds no records: a paths entry such as %s gives it one.", folderKindLine["record"]))
	}
	for _, n := range recordKindNotes3 {
		prose(n)
	}

	if len(s.Kinds) == 0 {
		section("Page kinds: none")
	} else {
		section("Page kinds")
		prose("(topictree add <kind>, entry <page id>, checkbox <page id>, update <id> [--topic <t>] [--set <key>=<value>]…, update <checkbox id> --set state=<s>; a hand edit is checked in with topictree checkin <path>)")
		if s.TodoKind != "" {
			prose(fmt.Sprintf("tasks are pages of the kind %s: topictree add task --title '<text>' (the page's text on stdin); a task's state changes with topictree update <task> --set state=<s>, its text on stdin, which is written as an entry; beside a state, --set owner=, recheck= and blocked_by= go into the page; an entry on a closed task: topictree entry <task> --after-close", s.TodoKind))
		}
		if s.KindKey != "" {
			prose(fmt.Sprintf("kind key: %[1]s: in a page kind's folder a page's %[1]s: must name that kind; elsewhere it names the page's kind, and a file without it is the store's own", s.KindKey))
		}
		var rows [][]string
		for _, k := range s.Kinds {
			rows = append(rows, kindRows(st, k)...)
		}
		printSettingsRows(w, l, rows)
	}

	if len(s.Fields) == 0 {
		section("Fields: none")
	} else {
		section("Fields")
		var rows [][]string
		for _, f := range s.Fields {
			rows = append(rows, []string{f.Name, fieldText(st, f)})
		}
		printSettingsRows(w, l, rows)
	}

	tree := st.Lists.Tree
	head := "Tree: " + strings.Join(s.Levels, " > ") + " (" + fileNote(tree) + ")"
	switch {
	case s.Lists == "":
		section("Tree: none")
		prose(fmt.Sprintf("the store gives no lists folder (a paths entry such as %s gives it one)", folderKindLine["list"]))
	case len(tree.Values) == 0:
		section(head + ": no values")
	case len(s.Levels) == 1:
		section(head)
		line("  " + valueNames(tree.Values))
	default:
		if s.Detail {
			head += "; the last level holds the detail values"
		}
		section(head)
		for _, v := range tree.Values {
			n := v.Name
			if v.Retired {
				n += " (retired)"
			}
			line(strings.Repeat("  ", v.Depth) + n)
		}
	}

	switch {
	case s.TodoKind == "" && s.Tasks != "":
		section("States")
		prose(fmt.Sprintf("(the task kind is left out, so %s holds no task pages until topictree.yaml is corrected: topictree check says why)", s.Tasks))
	case s.TodoKind == "":
		section("States")
		prose(fmt.Sprintf("(no task folder, so no task pages: a paths entry such as %s gives one; checkboxes are open, done or dropped)", folderKindLine["task"]))
	default:
		section(fmt.Sprintf("States (task pages in %s, state field %s)", s.Tasks, s.TodoState))
	}
	has := map[string]bool{}
	for _, sv := range s.States {
		has[sv.Value] = true
	}
	line("  " + strings.Join(stateGroups(s), "; "))
	if has["todo"] && has["waiting"] && has["monitoring"] && has["deferred"] {
		for _, rule := range stateRule {
			prose(rule)
		}
	}
	if has["deferred"] && has["dropped"] {
		prose(stateRuleDeferred)
	}
	var needs []string
	for _, sv := range s.States {
		what := "none"
		if len(sv.Needs) > 0 {
			what = needsText(sv.Needs, needName)
		}
		needs = append(needs, fmt.Sprintf("%s (%s)", sv.Value, what))
	}
	line("  Needs: " + strings.Join(needs, ", "))
	owner := st.Lists.Owner
	values := "no values"
	if len(owner.Values) > 0 {
		values = valueNames(owner.Values)
	}
	line(fmt.Sprintf("  Owner values (%s): %s", fileNote(owner), values))
	section("Folders")
	printFolders(w, l, s)
}

// printSettingsRows aligns named rows and their continuations. Only named
// rows are subject to terminal cutting.
func printSettingsRows(w io.Writer, l layout, rows [][]string) {
	for i, line := range settingsColumns(rows) {
		line = "  " + line
		if rows[i][0] != "" {
			line = l.mainLine(line)
		}
		fmt.Fprintln(w, line)
	}
}

func settingsColumns(rows [][]string) []string {
	for _, row := range rows {
		for i, field := range row {
			row[i] = escapeDisplay(field)
		}
	}
	return columns(rows)
}

// printKindHelp prints, for topictree help add <kind>, one kind as the store
// declares it: its lines from settings, the fields allowed on it and, for the
// task kind, its forms and states. It says false for a kind the store does
// not declare.
func printKindHelp(w io.Writer, l layout, st *Store, name string) bool {
	s := st.Settings
	var k *PageKind
	for _, x := range s.Kinds {
		if x.Name == name || (name == "task" && x.Name == s.TodoKind) {
			k = x
		}
	}
	if k == nil {
		return false
	}
	fmt.Fprintf(w, "This store's kind %s (topictree settings prints every kind):\n", k.Name)
	rows := kindRows(st, k)
	for _, row := range rows {
		for i, field := range row {
			row[i] = escapeDisplay(field)
		}
	}
	rows[0][0] += strings.Repeat(" ", max(0, 8-cells(rows[0][0]))) // the name column is at least 8 cells
	more := func(t string) { rows = append(rows, []string{"", escapeDisplay(t)}) }
	var fields []string
	for _, f := range s.Fields {
		if f.Kinds == nil || contains(f.Kinds, k.Name) {
			fields = append(fields, f.Name+": "+fieldText(st, f))
		}
	}
	if len(fields) > 0 {
		more("fields (--set <key>=<value>): " + strings.Join(fields, "; "))
	}
	if k.Name == s.TodoKind && s.TodoKind != "" {
		more("states (state field " + s.TodoState + "): " + strings.Join(stateGroups(s), "; "))
		more("a state: topictree update <task> --set state=<s>, its text on stdin; an entry without a state change: topictree entry <task>; on a closed task: topictree entry <task> --after-close")
	} else if len(k.Entries) > 0 {
		more("an entry: topictree entry <page id>, its text on stdin; a field: topictree update <page id> --set <key>=<value>")
	} else {
		more("a field: topictree update <page id> --set <key>=<value>")
	}
	if len(k.Checkboxes) > 0 {
		var states []string
		for _, c := range []string{"closed-done", "closed-cancelled", "open"} {
			if v := firstOf(s, c); v != "" {
				states = append(states, v)
			}
		}
		more("a checkbox: topictree checkbox <page id>, its one line on stdin; its state: topictree update <checkbox id> --set state=" + orWords(states))
	}
	for _, line := range helpRows(l, rows) {
		fmt.Fprintln(w, line)
	}
	return true
}

// stateGroups lists the states by category, one "category: a, b" entry for
// each category that has any, in the order of categories.
func stateGroups(s *Settings) []string {
	var groups []string
	for _, c := range categories {
		var vs []string
		for _, sv := range s.States {
			if sv.Category == c {
				vs = append(vs, sv.Value)
			}
		}
		if len(vs) > 0 {
			groups = append(groups, c+": "+strings.Join(vs, ", "))
		}
	}
	return groups
}
