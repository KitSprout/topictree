package main

import (
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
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
		"topictree topic update <slug> [--under <node>] [--also <top-level>,…] [--related <t>,…] [--names <n>,…]",
		"topictree topic rename|merge <from> <to>"},
	{"change", "topic, page; op: removed when the page is removed",
		"topictree checkin pages/<topic>.md --why '<one line>'"},
	{"refile", "ref: a decision or a note; topic, also%[1]s",
		"topictree refile <id> --topic <t> [--also <t>,…]%[2]s"},
}

// The decision rule for the default states, printed when a store has them.
var stateRule = []string{
	"Which state: someone on the owner list must answer or decide, or another item must finish → waiting;",
	"an outside party, a result or an event → monitoring; the user said not now → deferred; otherwise → todo.",
}

const stateRuleDeferred = `Dropped for a stated time ("not this year") is deferred, not dropped.`

// column gives the width of a block's first column: wide enough for every
// name, and at least as wide as the built-in kinds' column.
func column(names []string) int {
	w := 8
	for _, n := range names {
		if c := utf8.RuneCountInString(n); c > w {
			w = c
		}
	}
	return w + 2
}

func pad(name string, width int) string {
	return name + strings.Repeat(" ", width-utf8.RuneCountInString(name))
}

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

// printKind prints one page kind's lines: its folder, id, template, entry
// and checkbox sections, and whether its generated writes are off.
func printKind(w io.Writer, st *Store, k *PageKind, col int) {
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
	fmt.Fprintf(w, "  %s%s\n", pad(k.Name, col), line)
	more := func(t string) { fmt.Fprintf(w, "  %s%s\n", pad("", col), t) }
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
	s := st.Settings
	zone := s.Zone
	if zone == "" {
		zone = "not known"
	}
	if s.ZoneNote != "" {
		zone += " (this machine's; " + s.ZoneNote + ")"
	}
	fmt.Fprintf(w, "Store %s: format %d, time zone %s, prose %s\n", st.Root, newestFormat, zone, s.Language)
	// The rules every store shares, built into topictree.
	if rs := assistantRules(); len(rs) > 0 {
		fmt.Fprintln(w, "Rules for assistants (every store):")
		for _, r := range rs {
			fmt.Fprintln(w, "  - "+r)
		}
	}
	skill := "shared"
	if s.OwnSkill {
		skill = "own"
	}
	fmt.Fprintf(w, "skills: %s\nskill: %s\nreminders: {topic_page: %t}\n", s.Skills, skill, s.TopicPageReminder)
	// What the store is for and what stays out of it, in its own words.
	if len(s.About) > 0 {
		fmt.Fprintln(w, "About this store (from its settings):")
		for _, l := range s.About {
			fmt.Fprintln(w, "  "+l)
		}
	}
	// What the store refuses beyond the default, or lets through.
	if len(s.RefuseAllow) > 0 || len(s.RefuseAdd) > 0 || len(s.RefuseOn) > 0 || !s.Refuse["secrets"] || s.Refuse["personal_data"] {
		onOff := map[bool]string{true: "refused", false: "let through"}
		line := "Refusals (from its settings): keys and passwords " + onOff[s.Refuse["secrets"]] + "; personal data " + onOff[s.Refuse["personal_data"]]
		if len(s.RefuseAllow) > 0 {
			line += "; let through: " + strings.Join(s.RefuseAllow, ", ")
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
				line += "; " + part.name + ": " + strings.Join(part.kinds, ", ")
			}
		}
		fmt.Fprintln(w, line+".")
	}
	fmt.Fprintln(w)

	fmt.Fprintln(w, "Record kinds (built in)")
	key, opt := "", ""
	if s.Detail {
		key, opt = ", detail", " [--detail <d>,…]"
	}
	col := column(recordKinds3)
	for _, k := range recordKindText {
		fmt.Fprintf(w, "  %s%s\n", pad(k[0], col), fill(k[1], []any{key, opt}))
		for _, form := range k[2:] {
			if strings.Contains(form, "checkin pages/") {
				if s.Pages == "" {
					form = "(no topic-pages folder: a paths entry such as " + folderKindLine["page"] + " gives one)"
				}
				form = strings.ReplaceAll(form, "checkin pages/", "checkin "+s.Pages)
			}
			fmt.Fprintf(w, "  %s%s\n", pad("", col), fill(form, []any{key, opt}))
		}
	}
	if s.Records == "" {
		fmt.Fprintf(w, "  This store gives no records folder, so it holds no records: a paths entry such as %s gives it one.\n", folderKindLine["record"])
	}
	for _, n := range recordKindNotes3 {
		fmt.Fprintln(w, "  "+n)
	}

	if len(s.Kinds) == 0 {
		fmt.Fprintln(w, "Page kinds: none")
	} else {
		fmt.Fprintln(w, "Page kinds (topictree add <kind>, entry <page id>, checkbox <page id>, update <id> [--topic <t>] [--set <key>=<value>]…, update <checkbox id> --set state=<s>; a hand edit is checked in with topictree checkin <path>)")
		if s.TodoKind != "" {
			fmt.Fprintf(w, "  tasks are pages of the kind %s: topictree add task --title '<text>' (the page's text on stdin); a task's state changes with topictree update <task> --set state=<s>, its text on stdin, which is written as an entry; beside a state, --set owner=, recheck= and blocked_by= go into the page; an entry on a closed task: topictree entry <task> --after-close\n", s.TodoKind)
		}
		if s.KindKey != "" {
			fmt.Fprintf(w, "  kind key: %[1]s: in a page kind's folder a page's %[1]s: must name that kind; elsewhere it names the page's kind, and a file without it is the store's own\n", s.KindKey)
		}
		var names []string
		for _, k := range s.Kinds {
			names = append(names, k.Name)
		}
		col := column(names)
		for _, k := range s.Kinds {
			printKind(w, st, k, col)
		}
	}

	if len(s.Fields) == 0 {
		fmt.Fprintln(w, "Fields: none")
	} else {
		fmt.Fprintln(w, "Fields")
		var names []string
		for _, f := range s.Fields {
			names = append(names, f.Name)
		}
		col := column(names)
		for _, f := range s.Fields {
			fmt.Fprintf(w, "  %s%s\n", pad(f.Name, col), fieldText(st, f))
		}
	}

	tree := st.Lists.Tree
	head := "Tree: " + strings.Join(s.Levels, " > ") + " (" + fileNote(tree) + ")"
	switch {
	case s.Lists == "":
		fmt.Fprintf(w, "Tree: none: the store gives no lists folder (a paths entry such as %s gives it one)\n", folderKindLine["list"])
	case len(tree.Values) == 0:
		fmt.Fprintln(w, head+": no values")
	case len(s.Levels) == 1:
		fmt.Fprintln(w, head+": "+valueNames(tree.Values))
	default:
		if s.Detail {
			head += "; the last level holds the detail values"
		}
		fmt.Fprintln(w, head)
		for _, v := range tree.Values {
			n := v.Name
			if v.Retired {
				n += " (retired)"
			}
			fmt.Fprintln(w, strings.Repeat("  ", v.Depth)+n)
		}
	}

	switch {
	case s.TodoKind == "" && s.Tasks != "":
		fmt.Fprintf(w, "States (the task kind is left out, so %s holds no task pages until topictree.yaml is corrected: topictree check says why)\n", s.Tasks)
	case s.TodoKind == "":
		fmt.Fprintf(w, "States (no task folder, so no task pages: a paths entry such as %s gives one; checkboxes are open, done or dropped)\n", folderKindLine["task"])
	default:
		fmt.Fprintf(w, "States (task pages in %s, state field %s)\n", s.Tasks, s.TodoState)
	}
	var groups []string
	has := map[string]bool{}
	for _, c := range categories {
		var vs []string
		for _, sv := range s.States {
			has[sv.Value] = true
			if sv.Category == c {
				vs = append(vs, sv.Value)
			}
		}
		if len(vs) > 0 {
			groups = append(groups, c+": "+strings.Join(vs, ", "))
		}
	}
	fmt.Fprintln(w, "  "+strings.Join(groups, " · "))
	if has["todo"] && has["waiting"] && has["monitoring"] && has["deferred"] {
		for _, l := range stateRule {
			fmt.Fprintln(w, "  "+l)
		}
	}
	if has["deferred"] && has["dropped"] {
		fmt.Fprintln(w, "  "+stateRuleDeferred)
	}
	var needs []string
	for _, sv := range s.States {
		what := "none"
		if len(sv.Needs) > 0 {
			what = needsText(sv.Needs, needName)
		}
		needs = append(needs, fmt.Sprintf("%s (%s)", sv.Value, what))
	}
	fmt.Fprintf(w, "  Needs: %s\n", strings.Join(needs, " · "))
	owner := st.Lists.Owner
	values := "no values"
	if len(owner.Values) > 0 {
		values = valueNames(owner.Values)
	}
	fmt.Fprintf(w, "  Owner values (%s): %s\n", fileNote(owner), values)
	printFolders(w, s)
}

// printKindHelp prints, for topictree help add <kind>, one kind as the store
// declares it: its lines from settings, the fields allowed on it and, for the
// task kind, its forms and states. It says false for a kind the store does
// not declare.
func printKindHelp(w io.Writer, st *Store, name string) bool {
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
	col := column([]string{k.Name})
	printKind(w, st, k, col)
	more := func(t string) { fmt.Fprintf(w, "  %s%s\n", pad("", col), t) }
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
		more("states (state field " + s.TodoState + "): " + strings.Join(groups, " · "))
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
	return true
}
