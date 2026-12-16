package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Format 3's settings: folders
// get their kinds from paths entries, with the keys kind, write and route,
// each inherited on its own from the deepest entry that writes it.
// The built-in folder kinds are task, record, page, list and asset;
// the task kind's own keys sit under kinds: task:. A format-2 file is
// read only far enough to name its format.

var (
	// The record kinds of format 3: todo and progress records leave.
	recordKinds3 = []string{"decision", "note", "fix", "topic", "change", "refile"}
	// The built-in folder kinds, named in the singular.
	folderKinds3 = []string{"task", "record", "page", "list", "asset"}
	// The names a store kind may not take; kinds: task:
	// configures the built-in task kind.
	reservedKinds3 = []string{"decision", "note", "fix", "topic", "change", "refile", "task", "record", "page", "list", "asset", "excluded"}
	// Kind names that may become built-in later: accepted, with a warning.
	warnedKinds3 = []string{"attachments", "inbox", "templates", "generated", "docs"}

	fieldKeys3    = []string{"type", "many", "kinds", "required", "pending", "min", "max", "list", "series"}
	fieldTypes3   = []string{"date", "time", "number", "list", "link", "text", "serial"}
	taskKindKeys3 = []string{"path", "kind_value", "template", "id", "date", "topic", "entries", "checkboxes", "protected", "state"}
	pathKeys3     = []string{"kind", "write", "route"}
	writeModes    = []string{"edit", "add-only", "frozen", "append"}

	// A list file's name, as list: names it: no folder, ending with .md.
	reListFile = regexp.MustCompile(`^[^/\\{}:]+\.md$`)
	// The letters a series' values start with.
	reSeriesPrefix = regexp.MustCompile(`^[A-Za-z]{1,8}$`)
)

// The built-in task kind's defaults, where kinds: task: does not say:
// its new pages are named <date> <title>.md in its folder, and its
// state field is state.
const (
	taskPath  = "{date} {title}.md"
	taskState = "state"
)

// taskEntries is the built-in task kind's entry section where kinds: task:
// names none.
var taskEntries = EntrySection{Upper: "## Log", Start: "- {date} {title}"}

// listsFolder3 finds the lists folder among the paths entries before they are
// read in full: the first entry that gives a folder kind: list. A wrong entry
// is reported when paths is read (paths3), and the folder is then dropped.
func (l *loader) listsFolder3(v *yaml.Node) string { return folderOf3(v, "list") }

// folderOf3 finds the first paths entry that gives a folder a kind, before
// the paths are read in full; "" when none does.
func folderOf3(v *yaml.Node, kind string) string {
	if v == nil || v.Kind != yaml.MappingNode {
		return ""
	}
	for i := 0; i+1 < len(v.Content); i += 2 {
		k, decl := v.Content[i], v.Content[i+1]
		if k.Kind != yaml.ScalarNode || decl.Kind != yaml.MappingNode || !strings.HasSuffix(k.Value, "/") || !insidePath(strings.TrimSuffix(k.Value, "/")) {
			continue
		}
		for j := 0; j+1 < len(decl.Content); j += 2 {
			if kk, kv := decl.Content[j], decl.Content[j+1]; kk.Kind == yaml.ScalarNode && kk.Value == "kind" && kv.Kind == yaml.ScalarNode && kv.Value == kind {
				return k.Value
			}
		}
	}
	return ""
}

// taskStateWord reads the task kind's state field before the fields are
// checked, since a field of that name holds the state.
func (l *loader) taskStateWord(kinds *yaml.Node) string {
	if kinds == nil {
		return taskState
	}
	for i := 0; i+1 < len(kinds.Content); i += 2 {
		k, decl := kinds.Content[i], kinds.Content[i+1]
		if k.Kind != yaml.ScalarNode || k.Value != "task" || decl.Kind != yaml.MappingNode {
			continue
		}
		for j := 0; j+1 < len(decl.Content); j += 2 {
			if kk, kv := decl.Content[j], decl.Content[j+1]; kk.Kind == yaml.ScalarNode && kk.Value == "state" && kv.Kind == yaml.ScalarNode && fieldNameOK(kv.Value) {
				return kv.Value
			}
		}
		break
	}
	return taskState
}

// series reads a serial field's series: a map from the letters its values
// start with to open or closed.
func (l *loader) series(v *yaml.Node, at, name, out string) ([]Series, bool) {
	if !l.mapping(v, at, out) {
		return nil, false
	}
	var sr []Series
	ok := true
	l.each(v, at, nil, true, func(prefix string, k, val *yaml.Node) {
		if !reSeriesPrefix.MatchString(prefix) {
			l.add(k.Line, "field-series-name", name, prefix)
			ok = false
			return
		}
		// A value is the series' letters and then digits only, so Q and QA
		// never meet: Q12 and QA12 split one way each.
		t, isWord := l.choice(val, at+"."+prefix, []string{"open", "closed"}, out)
		if !isWord {
			ok = false
			return
		}
		sr = append(sr, Series{Prefix: prefix, Closed: t == "closed"})
	})
	if ok && len(sr) == 0 {
		l.add(v.Line, "empty", at, "at least one series, such as Q: open", out)
		return nil, false
	}
	return sr, ok
}

// paths3 reads format 3's paths entries: a folder (ending with /) or one
// file, with kind, write and route. Their relations to each other (a folder
// kind given twice, a kind inside another kind's folder) are checked once all
// are read (folders3).
func (l *loader) paths3(v *yaml.Node) {
	s := l.s
	l.each(v, "paths", nil, true, func(p string, k, decl *yaml.Node) {
		const until = "nothing under it is read"
		switch {
		case strings.ContainsAny(p, "*?"):
			l.add(k.Line, "path-wildcard", p)
			return
		case !insidePath(strings.TrimSuffix(p, "/")):
			l.add(k.Line, "path-form", p)
			return
		}
		rule := PathRule{Path: p, Line: k.Line}
		closed := func() {
			rule.Closed = true
			s.Paths = append(s.Paths, rule)
		}
		if !written(decl) {
			l.add(k.Line, "path-empty", p, "no kind, write or route", "add kind:, write: or route:", fixed(untilClosed3))
			closed()
			return
		}
		if !l.mapping(decl, "paths: '"+p+"'", until) {
			closed()
			return
		}
		ok := true
		l.each(decl, "paths: '"+p+"'", pathKeys3, false, func(key string, kk, val *yaml.Node) {
			t, isText := l.text(val, "paths: '"+p+"': "+key, until)
			if !isText {
				ok = false
				return
			}
			switch key {
			case "kind":
				switch {
				case t == "excluded" || contains(folderKinds3, t) || s.PageKind(t) != nil || l.declared[t]:
					rule.Kind = t
				case t == "archive":
					l.add(val.Line, "path-archive", p)
					ok = false
				case contains(folderKinds3, strings.TrimSuffix(t, "s")):
					l.add(val.Line, "path-kind-plural", p, t, strings.TrimSuffix(t, "s"))
					ok = false
				default:
					l.add(val.Line, "path-value", p, key, t, "task, record, page, list, asset, excluded or a kind declared under kinds", fixed(untilClosed3))
					ok = false
				}
			case "write":
				if !contains(writeModes, t) {
					l.add(val.Line, "path-value", p, key, t, orWords(writeModes), fixed(untilClosed3))
					ok = false
				}
				rule.Write = t
			default:
				if !contains(routes, t) {
					l.add(val.Line, "path-value", p, key, t, orWords(routes), fixed(untilClosed3))
					ok = false
				}
				rule.Route = t
			}
		})
		switch {
		case !ok:
			closed()
		case rule.Kind == "" && rule.Write == "" && rule.Route == "":
			l.add(k.Line, "path-empty", p, "no kind, write or route", "add kind:, write: or route:", fixed(untilClosed3))
			closed()
		case p == settingsFile && rule.Kind != "":
			l.add(k.Line, "path-settings", p)
		case rule.Kind != "" && rule.Kind != "excluded" && !strings.HasSuffix(p, "/"):
			// a kind is a folder's; a single file is only excluded
			l.add(k.Line, "path-kind-file", p, rule.Kind)
			closed()
		case rule.Kind != "" && rule.Kind != "excluded" && rule.Kind != "asset" && hiddenPath(p):
			// nothing in a hidden folder is read as a record, a page or a list
			l.add(k.Line, "path-hidden", p, rule.Kind)
			closed()
		default:
			s.Paths = append(s.Paths, rule)
		}
	})
}

// folders3 checks the paths entries against each other and gives the kinds
// their folders: each built-in folder kind but asset, and each store kind, has
// at most one folder; inside the records, topic-pages and
// lists folders no entry sets a kind. Inside a page kind's folder an entry
// may set asset or excluded, and inside an asset folder only excluded.
// A store kind with a folder takes a
// file-name pattern inside it, one without a folder neither a pattern
// nor a template, and is found by kind_key. Then the task kind is made.
func (l *loader) folders3(keyWritten bool, state string) {
	s := l.s
	// Shallow entries first, so that an entry closed for where it sits does
	// not hold the entries under it.
	order := make([]int, len(s.Paths))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return len(s.Paths[order[a]].Path) < len(s.Paths[order[b]].Path) })
	for _, i := range order {
		r := &s.Paths[i]
		if r.Closed || r.Kind == "" {
			continue
		}
		// The kind of the folder the entry sits in, by the entries above it.
		if outer, at := s.kindAbove(r.Path); outer != "" && outer != "excluded" {
			switch {
			case outer == "record" || outer == "list" || outer == "page":
				l.add(r.Line, "path-in-own", r.Path, r.Kind, at, fixed(folderPhrase(outer)))
				r.Closed = true
			case r.Kind != "excluded" && (r.Kind != "asset" || outer == "asset"):
				allowed := "kind: excluded"
				if outer != "asset" {
					allowed = "kind: asset or kind: excluded"
				}
				l.add(r.Line, "path-in-kind", r.Path, r.Kind, at, fixed(folderPhrase(outer)), fixed(allowed))
				r.Closed = true
			}
		}
	}
	// A kind's second folder, in the file's order.
	first := map[string]string{} // a kind's folder: the entry that gave it first
	for i := range s.Paths {
		r := &s.Paths[i]
		if r.Closed || r.Kind == "" || r.Kind == "excluded" || r.Kind == "asset" {
			continue
		}
		if f, twice := first[r.Kind]; twice {
			l.add(r.Line, "path-kind-twice", r.Path, r.Kind, f)
			r.Closed = true
			continue
		}
		first[r.Kind] = r.Path
	}
	s.Records, s.Pages, s.Lists, s.Tasks = first["record"], first["page"], first["list"], first["task"]
	// The records folder takes add-only, its default, or edit; frozen
	// and append are an archive's and an append folder's, whose meaning for
	// records no decision gives.
	for _, r := range s.Paths {
		if !r.Closed && s.Records != "" && strings.HasPrefix(r.Path, s.Records) && (r.Write == "frozen" || r.Write == "append") {
			l.add(r.Line, "records-write", r.Path, r.Write, fixed(s.Records))
		}
	}
	// Records and topic pages take their topics from the tree, which is the
	// lists folder's: without that folder they cannot be written right.
	if s.Lists == "" {
		for _, r := range s.Paths {
			if !r.Closed && (r.Path == s.Records && r.Kind == "record" || r.Path == s.Pages && r.Kind == "page") {
				l.add(r.Line, "folder-needs-lists", r.Path, fixed(folderPhrase(r.Kind)))
			}
		}
	}
	for _, r := range s.Paths {
		if !r.Closed && r.Kind == "asset" {
			s.Assets = append(s.Assets, r.Path)
		}
	}
	sort.Strings(s.Assets)

	// The store kinds and their folders.
	var kept []*PageKind
	for _, k := range s.Kinds {
		k.Folder = first[k.Name]
		if l.kindFolder3(k, keyWritten) {
			kept = append(kept, k)
		}
	}
	s.Kinds = kept

	// The built-in task kind: its folder from paths, its keys from kinds: task:.
	switch {
	case l.task != nil && l.taskBad:
		// its problem is reported; the task kind is left out
	case l.task != nil && s.Tasks == "":
		l.add(l.taskLine, "task-no-folder")
	case s.Tasks != "":
		k := l.task
		if k == nil {
			k = &PageKind{Name: "task", Builtin: true, ID: "frontmatter", Topic: "optional"}
		}
		k.Folder = s.Tasks
		if k.Path == "" {
			k.Path = taskPath
		}
		if k.State == "" {
			k.State = state
		}
		if k.State == "" {
			k.State = taskState
		}
		if len(k.Entries) == 0 {
			k.Entries, k.DefaultEntries = []EntrySection{taskEntries}, true
		}
		if l.kindFolder3(k, keyWritten) {
			s.Kinds = append([]*PageKind{k}, s.Kinds...)
			s.TodoKind, s.TodoState = "task", k.State
		}
	}
}

// kindFolder3 checks one page kind against its folder, and compiles its
// pattern from the folder and the pattern written. It says whether the kind
// is kept.
func (l *loader) kindFolder3(k *PageKind, keyWritten bool) bool {
	line := k.Line
	if k.Builtin {
		line = l.taskLine
	}
	switch {
	case k.Folder == "" && (k.Path != "" || k.Template != ""):
		which := "path"
		if k.Path == "" {
			which = "template"
		}
		l.add(line, "kind-no-folder-path", k.Name, which)
		return false
	case k.Folder == "" && !keyWritten:
		l.add(line, "kind-no-folder-key", k.Name)
		return false
	case k.Folder == "":
		if k.ID == "date" && k.DateField == "" {
			// its pages are found by kind_key anywhere, so their date comes
			// from a date field
			l.add(k.idLine, "kind-id-no-folder", k.Name)
			return false
		}
		return true
	case k.Path == "":
		l.add(line, "kind-no-pattern", k.Name, k.Folder)
		return false
	}
	k.Written, k.Path = k.Path, k.Folder+k.Path
	if k.ID == "date" {
		hs, _ := holders(k.Path)
		if !contains(hs, "date") && !(contains(hs, "yyyy") && contains(hs, "mm") && contains(hs, "dd")) {
			idLine := k.idLine
			if idLine == 0 {
				idLine = line
			}
			l.add(idLine, "kind-id-path", k.Name)
			return false
		}
	}
	k.pattern = compilePattern(k.Path)
	return true
}

// kindAbove gives the kind of the folder a paths entry sits in, by the
// entries above it that set a kind other than excluded and have no problem,
// and the entry that gives that kind; "" when none does. An excluded folder
// inside a kind's folder does not end that folder: only one
// outside every kind's folder lets a deeper entry set any kind.
func (s *Settings) kindAbove(p string) (kind, at string) {
	best := -1
	for i, r := range s.Paths {
		if r.Path == p || r.Closed || r.Kind == "" || r.Kind == "excluded" || !strings.HasSuffix(r.Path, "/") || !strings.HasPrefix(p, r.Path) {
			continue
		}
		if best < 0 || len(r.Path) > len(s.Paths[best].Path) {
			best = i
		}
	}
	if best < 0 {
		return "", ""
	}
	return s.Paths[best].Kind, s.Paths[best].Path
}

// rules3 is what format 3's paths entries say of one path: each key from the
// deepest entry that writes it, and where it comes from ("" for a
// default). A closed entry stands for excluded, as far down as no deeper
// entry sets a kind. Write is taken from the entry that gives the kind and
// those under it. An asset can also take write from the entries above it,
// as far up as the containing kind's folder. With no write, the kind's
// default holds.
type rules3 struct {
	Kind, KindAt   string
	Write, WriteAt string
	Route, RouteAt string
	Closed         bool
	Path           string // the deepest entry that covers the path; "" when none does
}

func (s *Settings) rules3(p string) rules3 {
	var out rules3
	kindLen, writeLen, routeLen, deepest := -1, -1, -1, -1
	for _, r := range s.Paths {
		if r.Path != p && !(strings.HasSuffix(r.Path, "/") && strings.HasPrefix(p, r.Path)) {
			continue
		}
		n := len(r.Path)
		if n > deepest {
			deepest, out.Path = n, r.Path
		}
		if (r.Kind != "" || r.Closed) && n > kindLen {
			kindLen, out.Kind, out.KindAt, out.Closed = n, r.Kind, r.Path, r.Closed
		}
		if !r.Closed && r.Route != "" && n > routeLen {
			routeLen, out.Route, out.RouteAt = n, r.Route, r.Path
		}
	}
	if out.Kind == "asset" && !out.Closed {
		if kind, parent := s.kindAbove(out.KindAt); s.PageKind(kind) != nil {
			kindLen = len(parent)
		}
	}
	for _, r := range s.Paths {
		covers := r.Path == p || (strings.HasSuffix(r.Path, "/") && strings.HasPrefix(p, r.Path))
		if covers && !r.Closed && r.Write != "" && len(r.Path) >= kindLen && len(r.Path) > writeLen {
			writeLen, out.Write, out.WriteAt = len(r.Path), r.Write, r.Path
		}
	}
	if out.Closed {
		out.Kind = ""
	}
	if out.Write == "" {
		out.Write = "edit"
		if out.Kind == "record" {
			out.Write = "add-only" // the records folder's default
		}
	}
	return out
}

// rule gives the rules as one entry, the form format 2's readers take: nil
// when no entry covers the path.
func (r rules3) rule() *PathRule {
	if r.Path == "" {
		return nil
	}
	return &PathRule{Path: r.Path, Kind: r.Kind, Route: r.Route, Write: r.Write, Closed: r.Closed}
}

// folderKind gives the kind format 3's paths give the folder a path lies in:
// a built-in folder kind, a store kind, excluded, or "" for a path in no kind's
// folder; closed paths are excluded.
func (s *Settings) folderKind(p string) string {
	r := s.rules3(p)
	if r.Closed {
		return "excluded"
	}
	return r.Kind
}

// inAsset says whether a path lies in an asset folder.
func (s *Settings) inAsset(p string) bool {
	return s.folderKind(p) == "asset"
}

// seriesOf gives the series a serial field's value belongs to: its letters
// are a series' and the rest are digits; nil when it belongs to none.
func seriesOf(f *Field, v string) *Series {
	i := strings.IndexFunc(v, func(r rune) bool { return r >= '0' && r <= '9' })
	if i <= 0 || strings.Trim(v[i:], "0123456789") != "" {
		return nil
	}
	for k := range f.Series {
		if f.Series[k].Prefix == v[:i] {
			return &f.Series[k]
		}
	}
	return nil
}

// serialTwice notes a serial field's value that a second page holds: the
// value is held unique, so one that arrives twice, by a hand edit or
// a merge, is a format problem on the later page in the order of paths.
func (c *Catalog) serialTwice() {
	var f *Field
	for _, x := range c.S.Fields {
		if x.Type == "serial" {
			f = x
		}
	}
	if f == nil {
		return
	}
	// Every value counts, a record's too (unique across
	// every value); the later file in the order of paths has the problem.
	var holders []*RecordFile
	for _, pg := range c.Pages {
		holders = append(holders, pg.FM)
	}
	holders = append(holders, c.Records...)
	sort.SliceStable(holders, func(i, j int) bool { return holders[i].Path < holders[j].Path })
	first := map[string]string{}
	for _, r := range holders {
		fv := r.fields[f.Name]
		if fv == nil || fv.State != "value" || fv.One == "" {
			continue
		}
		if other, twice := first[fv.One]; twice {
			code := "rec-serial-twice"
			if r.page {
				code = "page-serial-twice"
			}
			r.add(fv.Line, code, fixed(f.Name), fv.One, fixed(other))
			continue
		}
		first[fv.One] = r.Path
	}
}

// serialAlone is serialTwice for one page read alone (pageAlone): the page
// in place of the file as it was among the pages and records that hold its
// value.
func (c *Catalog) serialAlone(l lookups, pg, was *PageFile) {
	var f *Field
	for _, x := range c.S.Fields {
		if x.Type == "serial" {
			f = x
		}
	}
	if f == nil {
		return
	}
	fv := pg.FM.fields[f.Name]
	if fv == nil || fv.State != "value" || fv.One == "" {
		return
	}
	first := ""
	hold := func(r *RecordFile) {
		if r.Path < pg.Path && (first == "" || r.Path < first) {
			first = r.Path
		}
	}
	held := l.numbered(f, fv.One)
	for _, x := range held.pages {
		if !samePage(x, was) {
			hold(x.FM)
		}
	}
	for _, r := range held.records {
		hold(r)
	}
	if first != "" {
		pg.FM.add(fv.Line, "page-serial-twice", fixed(f.Name), fv.One, fixed(first))
	}
}

// cmdSettings prints what a store holds, as kinds does, under format 3's name
// for it; in a format-3 store each folder's rules
// say the paths entry they come from.
func cmdSettings(args []string) {
	if len(args) > 0 {
		die("settings takes no arguments; see topictree help")
	}
	printKinds(std.out, openRead())
}

// What each built-in folder kind makes a folder, for settings.
var folderKindText = map[string]string{
	"task":   "task pages",
	"record": "records",
	"page":   "topic pages",
	"list":   "list files",
	"asset":  "the store's own files, never read as pages",
}

// The line a store adds to use a built-in folder kind it gives no folder.
var folderKindLine = map[string]string{
	"task":   "'tasks/': {kind: task}",
	"record": "'records/': {kind: record}",
	"page":   "'pages/': {kind: page}",
	"list":   "'lists/': {kind: list}",
}

// printFolders prints format 3's paths entries: for each, its kind, write
// mode and route, and the entry a value comes from when inherited. It then
// prints the built-in folder kinds the store does not use, with
// the line that would give each its folder.
func printFolders(w io.Writer, l layout, s *Settings) {
	from := func(at, here string) string {
		if at != "" && at != here {
			return " (from " + at + ")"
		}
		return ""
	}
	rows := [][]string{{"folder", "kind", "write", "route"}}
	var details []string
	for _, p := range s.Paths {
		r := s.rules3(p.Path)
		if p.Closed || r.Closed {
			rows = append(rows, []string{p.Path, "unknown", "unknown", "refused"})
			if p.Closed {
				details = append(details, "not applied: it has a problem (topictree check), so nothing under it is read")
			} else {
				details = append(details, "not read: it lies under "+r.KindAt+", which has a problem (topictree check)")
			}
			continue
		}
		route, why := s.pathRoute(p.Path, true)
		if p.Path == settingsFile {
			var detail string
			switch route {
			case "ask":
				detail = "TopicTree's own settings: every change is a proposal the user confirms, or the user's own commit"
			case "pr":
				detail = "TopicTree's own settings: a change goes by a pull request, or the user's own commit"
			default: // refused: the route is written so
				detail = "TopicTree's own settings: TopicTree refuses every change; only the user's own commit can change it"
			}
			if route != "ask" && r.Route == "" && s.Default != "" {
				route += " (default_route)"
			}
			rows = append(rows, []string{p.Path, "", "", route})
			details = append(details, detail)
			continue
		}
		kind, write := r.Kind+from(r.KindAt, p.Path), ""
		var notes []string
		switch {
		case r.Kind == "excluded":
			notes = append(notes, "topictree never reads it")
		case r.Kind == "" && s.KindKey != "":
			kind = "no kind"
			notes = append(notes, "a page here is read by its "+s.KindKey+":")
		case r.Kind == "":
			kind = "no kind"
			notes = append(notes, "the store's own files")
		case folderKindText[r.Kind] != "":
			notes = append(notes, folderKindText[r.Kind])
		default:
			notes = append(notes, "its pages")
		}
		if r.Kind != "excluded" {
			write = r.Write + from(r.WriteAt, p.Path)
			if r.Kind == "" && r.WriteAt == "" {
				write += " (the default)"
			}
		}
		switch {
		case why == "excluded":
			notes = append(notes, "(an excluded path names no route)")
		case why == "list":
			notes = append(notes, "a list file's change is a proposal the user confirms")
		case r.Route != "":
			route += from(r.RouteAt, p.Path)
		case s.Default != "":
			route += " (default_route)"
		}
		rows = append(rows, []string{p.Path, kind, write, route})
		details = append(details, strings.Join(notes, "; "))
	}
	if len(s.Paths) == 0 {
		fmt.Fprintln(w, "  none")
	} else {
		for i, row := range settingsColumns(rows) {
			fmt.Fprintln(w, l.mainLine("  "+row))
			if i > 0 {
				fmt.Fprintln(w, "    "+escapeDisplay(details[i-1]))
			}
		}
	}
	if s.Default != "" {
		fmt.Fprintf(w, "  any other path: route %s (default_route)\n", s.Default)
	}
	fmt.Fprintf(w, "  delete: %s; rename: %s; move: %s\n", s.Operations["delete"], s.Operations["rename"], s.Operations["move"])
	var unused []string
	for _, k := range []struct{ kind, folder string }{{"task", s.Tasks}, {"record", s.Records}, {"page", s.Pages}, {"list", s.Lists}} {
		if k.folder == "" {
			unused = append(unused, k.kind+" ("+folderKindLine[k.kind]+")")
		}
	}
	if len(unused) > 0 {
		fmt.Fprintf(w, "  Built-in kinds this store does not use, each with the paths line that would give it a folder: %s\n", strings.Join(unused, ", "))
	}
}

// assetNote lists the Markdown files in asset folders that carry a kind
// value: every file there is the store's own and is never read as a page,
// which check says so that such a file is not taken for a page. Not a
// problem: nothing is wrong in the file.
func assetNote(w io.Writer, s *Settings) {
	if s.KindKey == "" || len(s.Assets) == 0 { // asset folders are format 3's alone
		return
	}
	var found []string
	for _, p := range src.allFiles() {
		if !strings.HasSuffix(p, ".md") || hiddenPath(p) || !s.inAsset(p) {
			continue
		}
		if kind, size := src.stat(p); kind != "file" || size > maxPageSize {
			continue
		}
		b, err := src.bytes(p)
		if err != nil {
			continue
		}
		if v, plain := kindValueOf(p, normalizeText(b), s.KindKey); plain && v != "" {
			found = append(found, p)
		}
	}
	if len(found) > 0 {
		sort.Strings(found)
		fmt.Fprintf(w, "Markdown files in asset folders that carry %s:, not read as pages there: %s.\n", s.KindKey, joinList(found))
	}
}

// The notes under the record kinds (format 3 has no todo or progress
// records).
var (
	recordKindNotes3 = []string{
		"Text goes on stdin through a quoted heredoc; the first line of a fix or refile text is its summary.",
		"--set <key>=<value> sets the fields allowed on the kind; --set <key>= clears a key (written clear: [<key>]).",
		"--allow only after the user saw the refused part of their words and said yes. --test marks a record written only for testing.",
	}
)

// folderPhrase names a kind's folder in a problem's line.
func folderPhrase(kind string) string {
	switch kind {
	case "record":
		return "records folder"
	case "list":
		return "lists folder"
	case "page":
		return "topic-pages folder"
	case "task":
		return "task folder"
	case "asset":
		return "asset folder"
	}
	return "folder of the kind " + kind
}

// noListsFolder is why a list file is not read in a format-3 store that
// gives no lists folder.
const noListsFolder = "the store gives no lists folder"

// What an entry with a problem leaves unread: everything under it but what
// a deeper entry that sets a kind reads again.
const untilClosed3 = "until then nothing under it is read, but what a deeper entry gives a kind of its own"

// storeFolders gives the records and topic-pages folders of the store
// folder's own topictree.yaml, for the notes printed beside a command's own
// output (pages edited and not checked in, status's lists): the first paths
// entry of each kind, "" where the store gives none or its settings are no
// format 3. Read once per call, without the
// settings' checks, which the command's own reading makes.
func (s *State) storeFolders() (records, pages string) {
	if s.folders != nil {
		return s.folders[0], s.folders[1]
	}
	// no folder where the settings declare none: an unusable file gives no
	// fixed records or pages folder either
	s.folders = &[2]string{"", ""}
	b, err := os.ReadFile(filepath.Join(s.copy, settingsFile))
	if err != nil || len(b) > maxListSize {
		return s.folders[0], s.folders[1]
	}
	var doc yaml.Node
	if yaml.Unmarshal(b, &doc) != nil || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return s.folders[0], s.folders[1]
	}
	top := doc.Content[0]
	var format, paths *yaml.Node
	for i := 0; i+1 < len(top.Content); i += 2 {
		switch top.Content[i].Value {
		case "format":
			format = top.Content[i+1]
		case "paths":
			paths = top.Content[i+1]
		}
	}
	// read as format 3's unless the file is no format 3: no format key,
	// or an older whole number; a malformed or newer value too, as the loader
	// reads it
	if format != nil && !(format.Kind == yaml.ScalarNode && strings.Trim(format.Value, "0123456789") == "" && len(strings.TrimLeft(format.Value, "0")) <= 1 && strings.TrimLeft(format.Value, "0") < "3") {
		s.folders = &[2]string{folderOf3(paths, "record"), folderOf3(paths, "page")}
		s.folders3 = true
	}
	return s.folders[0], s.folders[1]
}
