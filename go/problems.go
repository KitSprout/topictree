package main

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A Problem is one thing wrong in a store's file, in the form that names where
// it is and how to repair it: <path>:<line>: <what is wrong> Fix: <how>
type Problem struct {
	Path     string // from the store's top folder; empty for the store itself
	Line     int    // a problem of a whole file is at line 1
	Code     string // the problem's kind; problemText holds its wording
	Msg      string
	Fix      string
	WriteFix string      // how a writing command takes the repair, where Fix is worded for a stored file
	Stops    bool        // a settings problem: writing commands stop until it is fixed
	Key      string      // a record's problem: the key it is about; "" when it is the file's
	Name     string      // rec-node: the name the record gives that the tree lacks, as written
	rec      *RecordFile // the record it stands in, once that could be read
	recDir   string      // format 3: the store's records folder, "" for none; set with recSet by loadStore
	recSet   bool
}

// String is the line check prints: where the problem is, what is wrong, how
// to fix it, and for a stored record the route its repair takes.
func (p Problem) String() string {
	return p.plain() + p.route()
}

// plain is the problem's line without a route: a file that is not stored yet
// has none.
func (p Problem) plain() string {
	if p.Path == "" {
		return fmt.Sprintf("%s: %s Fix: %s", p.Code, p.Msg, storeCmds(p.Fix))
	}
	return fmt.Sprintf("%s:%d: %s Fix: %s", p.Path, p.Line, p.Msg, storeCmds(p.Fix))
}

// The routes of a record's repair. A problem caused by a change of the
// settings or of a list is repaired there, as its Fix says; a value that a
// later record replaces no longer counts; anything else needs a change of the
// file itself, which is a repair.
const (
	fileRoute  = " A change of the file itself is a repair: topictree repair <id or path>, with the whole corrected file on stdin, proposes it for the user's confirmation."
	listRoute  = " A list file is changed in a worktree (topictree worktree add <name>), for a pull request the user merges, or by the user's own edit."
	laterRoute = " A later record does it: topictree "
	textKey    = "(text)" // a record's text, where a problem names a key
)

// The keys a later record can replace, by the kind of record that holds them.
var (
	refiledKinds = []string{"decision", "note"}
	refiledKeys  = []string{"topic", "also", "detail"}
	topicKeys    = []string{"under", "also", "names", "related", textKey}
)

// The problems that are about one key whatever their arguments, and those
// whose first argument names the key.
var (
	problemKeys = map[string]string{
		"rec-topic-list": "topic", "rec-topic-level": "topic", "rec-detail-off": "detail", "rec-detail-child": "detail",
		"rec-also-top": "also", "rec-names": "names", "rec-cycle": "under", "rec-under-level": "under",
		"rec-blocked": "blocked_by", "rec-no-text": textKey, "rec-topic-lines": textKey,
	}
	keyedByArgument = []string{"rec-missing", "rec-shape", "rec-link", "rec-node", "rec-ref", "rec-ref-form", "rec-ref-kind",
		"rec-list-value", "rec-number", "rec-serial", "rec-serial-twice", "rec-range", "rec-date", "rec-clock", "rec-url", "rec-one", "rec-required",
		"rec-ref-page", "rec-derived", "rec-derived-minute", "rec-derived-anchor"}
)

// problemKey names the key a record's problem is about; "" when the problem
// is the file's own.
func problemKey(code string, args []any) string {
	if k, ok := problemKeys[code]; ok {
		return k
	}
	if !contains(keyedByArgument, code) || len(args) == 0 {
		return ""
	}
	k := ""
	switch v := args[0].(type) {
	case string:
		k = v
	case fixed:
		k = string(v)
	}
	return strings.TrimPrefix(k, "an entry of ")
}

// routeOf names the route by which a problem about a key of a record of a
// kind is repaired: refile or topic (a later record of that sort
// replaces the value), or file.
func routeOf(kind, key string) string {
	switch {
	case key == "":
	case contains(refiledKinds, kind) && contains(refiledKeys, key):
		return "refile"
	case kind == "topic" && (contains(topicKeys, key) || (!contains(recordKeys, key) && !contains(kindKeys[kind], key))):
		return "topic" // a store's field on a topic folds like the topic's own keys
	}
	return "file"
}

// repairRoute is the sentence that ends a stored record problem's Fix.
func repairRoute(kind, id, ref, slug, key string) string {
	switch routeOf(kind, key) {
	case "refile":
		if reID.MatchString(id) {
			return laterRoute + "refile " + id + "."
		}
	case "topic":
		if reSlug.MatchString(slug) {
			return laterRoute + "topic update " + slug + "."
		}
	}
	return fileRoute
}

// route gives a stored record problem's route; a problem of any other file
// has none.
func (p Problem) route() string {
	if strings.HasPrefix(p.Code, "list-") {
		return listRoute // a list file's problem: no command of this stage changes a line that is there
	}
	inRecords := strings.HasPrefix(p.Path, "records/")
	if p.recSet {
		// format 3: the records folder the settings give, its .md files alone
		// (a plain file there is the store's own)
		inRecords = inFolder(p.Path, p.recDir) && strings.HasSuffix(p.Path, ".md")
	}
	if !inRecords {
		return ""
	}
	if p.rec == nil || p.rec.ID == "" || routeOfProblem(p.Code, p.rec.Kind, p.Key) == "file" {
		return fileRoute
	}
	return repairRoute(p.rec.Kind, p.rec.ID, p.rec.one["ref"], p.rec.one["slug"], p.Key)
}

// routeOfProblem is routeOf for one problem. A detail: in a store that has
// detail turned off is the settings' to allow, and no later record clears it
// short of moving the record to another topic: its route is the file's.
func routeOfProblem(code, kind, key string) string {
	if code == "rec-detail-off" {
		return "file"
	}
	return routeOf(kind, key)
}

// nameForm says what a name is, where a problem's wording needs it: a list
// value, a topic, a page kind, a state or a tree level.
const nameForm = "lowercase letters and digits, with hyphens only between them"

// valueCut is a page's frontmatter value that an inline comment cuts short;
// valueCutFix is how it is repaired, and valueNullFix how it is when the
// value is an explicit null, which quoting would turn into text.
// valueCommented is one that a comment leaves empty (issue: #10); its fix
// names the line's own rewrite.
const (
	valueCut       = "page-value-cut"
	valueCutFix    = "quote the value, or move the comment to its own line"
	valueNullFix   = "move %s to a line of its own"
	valueCommented = "page-value-commented"
)

const (
	pageTopicDisallowed = "page-topic-none"
	topiclessKind       = "the kind '%[1]s' takes no topic (topic: none in topictree.yaml), so"
)

// problemText holds every problem's wording: what is wrong, then how to fix
// it. Both take the same arguments, by number. The surface listing prints this
// table, so a new problem or a changed wording shows in its diff.
var problemText = map[string][2]string{
	// the store folder
	"checkout-crlf": {"files in this store folder differ from Git's index only in line endings, as after a checkout with core.autocrlf=true.", "save any other uncommitted work first, including untracked files. Then run git rm --cached -r -q . followed by git -c core.autocrlf=false -c core.eol=lf reset --hard -q in the store folder."},
	// topictree.yaml as a file
	"settings-missing":   {"no such file; every store needs one, with owners.", "restore it; until then the commands that read or write records stop (check, status and sync still run)."},
	"settings-not-plain": {"not read: %[1]s.", "put a plain file in its place; until then the commands that read or write records stop (check, status and sync still run)."},
	"no-owners":          {"the file names no owners.", "add owners: with the e-mail commit identities of the people who commit to this store by hand; until then the commands that read or write records stop (check, status and sync still run)."},
	// user-defined commands
	"command-invalid":        {"command '%[1]s' is refused: %[2]s.", "correct the command entry."},
	"command-builtin-name":   {"command '%[1]s' is a built-in name.", "choose another command word."},
	"command-collision":      {"command '%[1]s' also appears in %[2]s; both entries are refused.", "rename or remove one entry."},
	"commands-unreadable":    {"commands could not be read: %[1]s.", "correct the setting or restore a readable, plain YAML commands file."},
	"command-local-in-store": {"the local commands file is inside a TopicTree store folder.", "keep the local commands file in a per-user config folder outside all store folders."},
	// any file of TopicTree's
	"normalize":     {"the file needs normalizing: %[1]s.", "save it without a byte order mark, with LF line endings, in NFC; until then TopicTree reads it as if it were."},
	"rule-leak":     {"the line looks like %[1]s.", "take it out: nothing that looks like a key, password or personal contact detail is kept in the store."},
	"rule-conflict": {"the line is a git conflict marker.", "resolve the conflict and take the marker out."},
	"rule-plain":    {"not read: %[1]s.", "put a plain file in its place."},
	"page-folder":   {"a folder under %[1]s; a topic's page is %[1]s<topic>.md.", "move its files out of %[1]s."},
	"page-name":     {"the file's name is not a topic's: a page is %[1]s<topic>.md.", "name it after its topic, or move it out of %[1]s."},
	"page-title":    {"a page starts with '# <title>'.", "add the title line."},
	// topictree.yaml as a YAML file
	"yaml":      {"not valid YAML; the parser says: %[1]s.", "correct the syntax (the parser's line can be a few lines early); until then every setting is at its default."},
	"top":       {"the file does not hold key: value settings.", "write owners: and the other keys at the left margin."},
	"documents": {"a second YAML document starts here.", "keep one document; only the first is read."},
	"anchor":    {"YAML anchor &%[1]s: anchors are not used in this file.", "remove it."},
	"alias":     {"YAML alias *%[1]s: aliases are not read in this file, so this entry is left out.", "write the value out."},
	"tag":       {"YAML tag %[1]s: explicit tags are not used in this file.", "remove it; values are read as written."},
	"duplicate": {"key '%[1]s' appears twice%[2]s.", "keep one; the first is used."},
	"key-form":  {"a key%[1]s is a list or a map, not a word.", "write each key as plain text; until then the entry is left out."},
	"control":   {"%[1]s holds a line break or another control character.", "write it on one line, in plain text; until then %[2]s."},
	// keys and values
	"unknown-key": {"unknown key '%[1]s'%[2]s.", "remove it, or use one of: %[3]s."},
	"shape":       {"%[1]s must be %[2]s, not %[3]s.", "%[4]s; until then %[5]s."},
	"value":       {"%[1]s: '%[2]s' is not %[3]s.", "write %[4]s; until then %[5]s."},
	"empty":       {"%[1]s is empty.", "write %[2]s; until then %[3]s."},
	// the domain TopicTree keeps for an assistant's worktree commits
	"assistant-mail": {"%[1]s: '%[2]s' is at assistant.topictree.invalid, the domain of an assistant's commits.", "write %[3]s; until then %[4]s."},
	// refuse.add, the store's own patterns
	"refuse-entry": {"an entry of refuse.add has no %[1]s.", "give each entry a label: and a match:; until then the entry is left out."},
	"refuse-label": {"refuse.add: the label '%[1]s' is %[2]s.", "choose another label; until then the entry is left out."},
	"refuse-both":  {"refuse.add names '%[1]s', which refuse.allow lets through.", "keep it in one of the two; until then the refuse.add entry is left out."},
	"refuse-match": {"refuse.add: the match of '%[1]s' is not usable: %[2]s.", "write a regular expression in Go's syntax (RE2) that needs at least one character, such as '門鎖\\s*\\d{6}'; until then the entry is left out."},
	"format-not3":  {"the file has no format: 3 (%[1]s); this TopicTree reads format 3 only.", "convert the store to format 3 outside TopicTree, then write format: 3; until then nothing in the store is read or written."},
	"level-twice":  {"tree.levels names '%[1]s' twice.", "name each level once; until then levels: [area] is used."},
	"level-owner":  {"tree.levels: the top level cannot be named owner, since %[1]s holds the owner values.", "rename the level; until then levels: [area] is used."},
	"detail-tree":  {"detail is on, but the tree has one level, so no topic could sit above the detail level.", "add a level to tree.levels, or turn detail off; until then detail is off."},
	// fields
	"field-no-type": {"field '%[1]s' has no type, so it is read as text.", "add a type."},
	"field-name":    {"field name '%[1]s' is empty or holds whitespace, a brace, =, a comma or a colon.", "rename it; until then the field is left out."},
	"field-file":    {"list field '%[1]s' cannot name a list file: its name holds a path separator.", "rename it; until then the field is left out."},
	"field-kind":    {"fields.%[1]s.kinds: '%[2]s' is not a kind of this store.", "name %[3]s; until then field '%[1]s' is left out."},
	"field-own-key": {"fields.%[1]s.kinds: on '%[2]s', %[1]s is TopicTree's own key.", "take that kind out of kinds; until then field '%[1]s' is left out."},
	"field-own-all": {"field '%[1]s' has the name of a key TopicTree uses on every kind.", "rename it; until then the field is left out."},
	"field-range":   {"fields.%[1]s.%[2]s is for number fields; the type is %[3]s.", "remove it, or make the type number; until then field '%[1]s' is left out."},
	"field-min-max": {"fields.%[1]s: min is greater than max.", "correct them; until then field '%[1]s' is left out."},
	"field-pending": {"fields.%[1]s.pending: '%[2]s' is itself a %[3]s, so it could not be told from a value.", "choose a pending text that is not a %[3]s, such as \"~\"; until then field '%[1]s' is left out."},
	"field-state":   {"field '%[1]s' is the %[2]s state field; its values come from states.", "remove the declaration; until then it is left out."},

	// fields, format 3
	"field-list-file":    {"fields.%[1]s.list: '%[2]s' is not the name of a list file: a name ending with .md, without a folder.", "write a file name in the lists folder, such as %[1]s.md; until then field '%[1]s' is left out."},
	"field-list-type":    {"fields.%[1]s.list is for list fields; the type is %[2]s.", "remove it, or make the type list; until then field '%[1]s' is left out."},
	"field-list-tree":    {"fields.%[1]s.list: '%[2]s' is the topic tree's list file.", "name a list file of the field's own; until then field '%[1]s' is left out."},
	"field-no-lists":     {"list field '%[1]s' needs the lists folder, and no paths entry gives one.", "add a paths entry such as 'lists/': {kind: list}; until then field '%[1]s' is left out."},
	"field-series-type":  {"fields.%[1]s.series is for serial fields; the type is %[2]s.", "remove it, or make the type serial; until then field '%[1]s' is left out."},
	"field-no-series":    {"serial field '%[1]s' names no series.", "add series: with the letters its values start with, such as series: {Q: open}; until then the field is left out."},
	"field-series-name":  {"fields.%[1]s.series: '%[2]s' is not one to eight letters.", "name a series by the letters its values start with, such as Q; until then field '%[1]s' is left out."},
	"field-serial-key":   {"fields.%[1]s.%[2]s does not apply to a serial field, which holds one value that TopicTree gives.", "remove it; until then field '%[1]s' is left out."},
	"field-serial-twice": {"field '%[1]s' is a second serial field; '%[2]s' is the store's.", "keep one serial field; until then field '%[1]s' is left out."},

	"field-level": {"field '%[1]s' has the name of a level of the tree, and one name can mean only one of them.", "rename the field or the level; until then the field is left out."},
	// page kinds

	// kinds, format 3
	"kind-reserved":       {"kind '%[1]s' has a name that format 3 keeps for itself: decision, note, fix, topic, change, refile, task, record, page, list, asset and excluded.", "rename it (kind_value may still be that word); until then the kind is left out."},
	"kind-folder-keys":    {"kinds: %[1]s: %[1]s is a built-in folder kind, which takes no kind keys.", "remove the entry; a folder gets this kind from a paths entry, such as '<folder>/': {kind: %[1]s}; until then the entry is not read."},
	"field-review-type":   {"field '%[1]s' is a page's review date only as a date field; its type is %[2]s.", "make its type date, or rename it; it is read as it is."},
	"kind-warned":         {"kind '%[1]s' has a name that may become a built-in kind later.", "rename it if you can; it is read as it is."},
	"kind-pattern":        {"kinds.%[1]s.path: '%[2]s' is not a file-name pattern inside the kind's folder.", "write it from the folder down, its parts with / between them: no / at either end, no empty part, no . or .., no backslash or colon; until then kind '%[1]s' is left out."},
	"kind-no-pattern":     {"kind '%[1]s' has the folder '%[2]s' and no path.", "add path: with the file-name pattern of its new pages inside that folder, such as {title}.md; until then the kind is left out."},
	"kind-no-folder-path": {"kinds.%[1]s.%[2]s: no paths entry gives the kind a folder, and a kind without a folder takes no %[2]s.", "give it a folder with a paths entry, such as '<folder>/': {kind: %[1]s}, or remove %[2]s: its pages are then found by kind_key, and add does not make them; until then kind '%[1]s' is left out."},
	"kind-no-folder-key":  {"kind '%[1]s' has no folder, and without kind_key its pages cannot be found.", "give it a folder with a paths entry, such as '<folder>/': {kind: %[1]s}, or add kind_key:; until then kind '%[1]s' is left out."},
	"kind-id-no-folder":   {"kinds.%[1]s: id: date on a kind without a folder needs a date field, since its pages may sit anywhere.", "add date: with a declared date field, or give the kind a folder and a path that holds a full date; until then kind '%[1]s' is left out."},
	"task-no-folder":      {"kinds: task: configures the task kind, and no paths entry gives it a folder.", "add a paths entry such as 'tasks/': {kind: task}, or remove kinds: task:; until then it is not read."},
	"task-state-name":     {"kinds.task.state: '%[1]s' is empty or holds whitespace, a brace, =, a comma or a colon.", "name the field that holds a task's state; until then the task kind is left out."},
	"task-state-key":      {"kinds.task.state: '%[1]s' is a key TopicTree itself keeps on a task page.", "name another field for the state; until then the task kind is left out."},
	"task-entry-title":    {"kinds.task.entries: the entry line '%[1]s' holds no {title}, and a task's entries need one: an entry written after the task's close carries its mark, (after close), at the start of its title.", "put {title} in the line; until then the task kind is left out."},
	"task-entry-date":     {"kinds.task.entries: the entry line '%[1]s' holds no {date}, and a task's entries need one: an entry is told from an equal one by its date.", "put {date} in the line; until then the task kind is left out."},

	"kind-name":        {"page kind name '%[1]s' is not " + nameForm + ".", "rename it; until then the kind is left out."},
	"kind-path":        {"kinds.%[1]s.%[2]s: '%[3]s' is not a path from the store's top folder.", "write its parts with / between them: no / at either end, no empty part, no . or .., no backslash or colon; until then kind '%[1]s' is left out."},
	"kind-placeholder": {"kinds.%[1]s.path: {%[2]s} is not a path placeholder.", "use %[3]s; until then kind '%[1]s' is left out."},
	"kind-braces":      {"kinds.%[1]s.%[2]s: a { or } without its partner.", "close each placeholder; until then kind '%[1]s' is left out."},
	"kind-id-path":     {"kinds.%[1]s: id: date needs a path that holds a full date.", "put {date}, or {yyyy}, {mm} and {dd}, in the path; until then kind '%[1]s' is left out."},
	"kind-date-field":  {"kinds.%[1]s.date: '%[2]s' is not a declared field of type date.", "declare it under fields with type: date; until then kind '%[1]s' is left out."},
	"kind-date-many":   {"kinds.%[1]s.date: '%[2]s' is a field with many values; a page has one date.", "name a date field with one value; until then kind '%[1]s' is left out."},
	"kind-no-start":    {"kinds.%[1]s.entries: an entry section has no start.", "add start: with the line template of an entry's first line; until then kind '%[1]s' is left out."},
	"kind-line-field":  {"kinds.%[1]s.entries: {%[2]s} is not a declared field.", "use {date}, {time}, {title} or a declared field; until then kind '%[1]s' is left out."},
	"kind-line-many":   {"kinds.%[1]s.entries: {%[2]s} is a field with many values; a line template takes one value.", "use a field with one value; until then kind '%[1]s' is left out."},
	"kind-field-kinds": {"kinds.%[1]s.%[2]s: field '%[3]s' is not allowed on this kind.", "add the kind to the field's kinds; until then kind '%[1]s' is left out."},
	"kind-field-out":   {"kinds.%[1]s uses field '%[2]s', which is left out.", "correct the field; until then kind '%[1]s' is left out."},
	"kind-heading":     {"kinds.%[1]s.%[2]s: '%[3]s' is not a heading line.", "write the heading as in the page, such as \"## Tasks\"; until then kind '%[1]s' is left out."},
	"kind-path-md":     {"kinds.%[1]s.path: '%[2]s' does not point at a Markdown file outside hidden folders, which is what a page is.", "end the pattern with .md, and keep it out of folders whose names start with a dot; until then kind '%[1]s' is left out."},
	// the kind key, and the value that marks each kind's pages
	"kind-key-name":     {"kind_key: '%[1]s' is empty or holds whitespace, a brace, =, a comma or a colon.", kindKeyFix},
	"kind-key-own":      {"kind_key: '%[1]s' is one of TopicTree's keys on a page.", kindKeyFix},
	"kind-key-state":    {"kind_key: '%[1]s' is the %[3]s state field.", kindKeyFix},
	"kind-key-field":    {"kind_key: '%[1]s' is a field the store declares.", kindKeyFix},
	"kind-value-no-key": {"kinds.%[1]s.kind_value: the store has no kind_key, so no value is read.", "add kind_key: with the frontmatter key that holds a page's kind, or remove kind_value."},
	"kind-value-twice":  {"kinds.%[1]s.kind_value: '%[2]s' is already the value of kind '%[3]s'.", "give each kind its own value; until then kind '%[1]s' is left out."},
	"kind-name-value":   {"kinds.%[1]s: its own name, the value that marks its pages, is already the value of kind '%[2]s'.", "give it a kind_value of its own; until then kind '%[1]s' is left out."},
	// states
	"state-entry":    {"states: an entry names one state and its category, with optional needs.", "write - todo: open or - deferred: {category: open, needs: [recheck]}; until then the default states are used."},
	"state-name":     {"states: '%[1]s' is not a state name of " + nameForm + ".", "rename it; until then the default states are used."},
	"state-word":     {"states: '%[1]s' is a category's name, so it cannot name a state.", "rename the state; until then the default states are used."},
	"state-category": {"states: '%[1]s' is not open, closed-done or closed-cancelled.", "write one of them; until then the default states are used."},
	"state-twice":    {"states names '%[1]s' twice.", "name each state once; until then the default states are used."},
	"state-missing":  {"states has no %[1]s value.", "add one; until then the default states are used."},
	"state-need-key": {"%[1]s: '%[2]s' is not a key on task pages.", "name owner, recheck, blocked_by or a declared field allowed on task pages; until then the default states are used."},
	// paths
	"path-form":     {"paths: '%[1]s' is not a folder ending with / or a file inside the store.", "write a path from the store's top folder; until then the entry is not applied."},
	"path-wildcard": {"paths: '%[1]s' holds a wildcard; an entry names a folder, ending with /, or one exact file.", "name the folder or the file; until then the entry is not applied."},
	"path-empty":    {"paths: '%[1]s' says %[2]s.", "%[3]s; %[4]s."},
	"path-value":    {"paths: '%[1]s' has %[2]s '%[3]s', which is not %[4]s.", "write one of them; %[5]s."},

	// paths, format 3
	"key-gone":           {"%[1]s: is a key of format 2, which format 3 does not read.", "%[2]s"},
	"path-archive":       {"paths: '%[1]s' has kind archive, which format 3 writes as write: frozen.", "write write: frozen in its place; " + untilClosed3 + "."},
	"path-kind-plural":   {"paths: '%[1]s' has kind '%[2]s'; the built-in folder kinds are named in the singular.", "write kind: %[3]s; " + untilClosed3 + "."},
	"path-kind-file":     {"paths: '%[1]s' gives the kind %[2]s to a single file; a kind is given to a folder.", "end the path with / to name a folder, or write kind: excluded to leave the one file out; until then the file is not read."},
	"path-settings":      {"paths: '%[1]s' gives a kind to topictree.yaml, which is TopicTree's own.", "remove its kind; until then the entry is not applied."},
	"path-in-own":        {"paths: '%[1]s' sets kind %[2]s inside '%[3]s', the %[4]s, where no entry sets a kind.", "remove its kind, or move the folder out; " + untilClosed3 + "."},
	"path-in-kind":       {"paths: '%[1]s' sets kind %[2]s inside '%[3]s', the %[4]s, where an entry may set only %[5]s.", "remove its kind, or write %[5]s; " + untilClosed3 + "."},
	"path-kind-twice":    {"paths: '%[1]s' gives the kind %[2]s a second folder; it has '%[3]s' already.", "keep one folder for the kind; " + untilClosed3 + "."},
	"path-hidden":        {"paths: '%[1]s' gives the kind %[2]s to a hidden folder, where TopicTree reads no record, page or list file.", "give the folder a name that does not start with a dot; " + untilClosed3 + "."},
	"records-write":      {"paths: '%[1]s' sets write: %[2]s in the records folder, %[3]s, which takes add-only (its default) or edit.", "write write: add-only or write: edit there, or take the write: key out."},
	"folder-needs-lists": {"paths: '%[1]s' is the %[2]s, and no paths entry gives the lists folder, which holds the topic tree its topics come from.", "add a paths entry such as 'lists/': {kind: list}."},
	// list files
	"list-not-plain":  {"not read: %[1]s.", "put a plain file here, in plain folders."},
	"list-line":       {"not a value line.", "write - <value>: <one-line definition>."},
	"list-value":      {"value '%[1]s' is not " + nameForm + ".", "rename it; until then the line is not read."},
	"list-no-def":     {"value '%[1]s' has no definition.", "write - %[1]s: <one-line definition>."},
	"list-twice":      {"value '%[1]s' is already at line %[2]d.", "keep one; the first is used."},
	"list-was-value":  {"'%[1]s' is an earlier name here and a current value at line %[2]d.", "take it out of was:, or rename the current value."},
	"list-was-twice":  {"'%[1]s' is an earlier name here and at line %[2]d.", "keep it under one value."},
	"list-was-name":   {"earlier name '%[1]s' is not " + nameForm + ".", "correct it; until then it is not read."},
	"list-order":      {"(retired) must come last, after (was: …).", "reorder the line's ending."},
	"list-indent":     {"this file indents with both tabs and spaces.", "use one of them."},
	"list-deep":       {"nested deeper than the tree's levels (%[1]s).", "move the value up, or add a level to tree.levels; until then the line is not read."},
	"list-under":      {"line %[1]d above it is not read, so this line is not read either.", "correct that line."},
	"list-undeclared": {"no declaration names this file.", "declare a list field with its name, or move the file out of the lists folder."},
	// records: the file
	"rec-not-plain":   {"not read: %[1]s.", "%[2]s."},
	"rec-too-large":   {"not read: the file holds %[1]s bytes, and a record holds at most %[2]s.", "a record is a short text; move the file out of records/."},
	"rec-path":        {"not a record: records are %[1]s<yyyy>-<mm>/<dd>/<id>.md.", "move the file out of %[1]s."},
	"rec-no-header":   {"a record starts with a header between two --- lines, and this file has none.", "restore the header; until then the file is not read."},
	"rec-open-header": {"the header is not closed by a --- line.", "close it; until then the file is not read."},
	"rec-yaml":        {"the header is not valid YAML; the parser says: %[1]s.", "correct the header; until then the file is not read."},
	"rec-header-form": {"the header does not hold key: value lines.", "write one key: value per line; until then the file is not read."},
	// records: what the record is
	"rec-no-kind":  {"the header has no kind.", "add kind: with the record's kind; until then the file is not read."},
	"rec-todo3":    {"kind: %[1]s records are not part of format 3; a task is a page in the task folder and a checkbox a line in a page.", "remove the record from the records folder by hand (a commit of the user's, or a worktree and a pull request), and write what it holds as a task if it is still wanted."},
	"rec-kind":     {"kind: '%[1]s' is not a record kind.", "write decision, note, fix, topic, change or refile; until then the file is not read."},
	"rec-no-id":    {"the header has no id.", "add id: with the file's name without .md; until then the file is not read."},
	"rec-id":       {"id: '%[1]s' is not a record id, <yyyymmdd>-<hhmmss>-<host>-<4 hex digits>.", "correct it; until then the file is not read."},
	"rec-id-file":  {"id: '%[1]s' is not the file's name.", "name the file after its id, <id>.md."},
	"rec-id-twice": {"id '%[1]s' is also the id of %[2]s.", "give this record its own id; until then the file is not read."},
	"rec-time":     {"time: '%[1]s' is not a local time, <yyyy>-<mm>-<dd>T<hh>:<mm>:<ss>.", "write the store's local time, with no Z and no offset."},
	"rec-id-time":  {"the id does not start with the record's time (it would start %[1]s).", "correct the time or the id."},
	"rec-folder":   {"the folder is not the one of the record's date.", "move the file to %[1]s."},
	"rec-host":     {"host: '%[1]s' is not a host name of " + nameForm + ".", "correct it."},
	"rec-id-host":  {"the id does not carry the record's host (%[1]s).", "correct the host or the id."},
	"rec-test":     {"test: may only be yes.", "write test: yes, or remove the key."},
	// records: keys and texts
	"rec-missing":      {"the header has no %[1]s.", "add %[1]s: with %[2]s."},
	"rec-unknown-key":  {"'%[1]s' is neither a key of a %[2]s record nor a field declared for it.", "remove it, or declare the field in topictree.yaml; besides id, time, kind, host, session, job and test, a %[2]s record's keys are: %[3]s."},
	"rec-shape":        {"%[1]s must be %[2]s, not %[3]s.", "%[4]s."},
	"rec-no-text":      {"the record has no text.", "write the text under the header."},
	"rec-no-statement": {"the decision has no text above its sections.", "write the decision itself before ## Words."},
	"rec-sections":     {"a decision's text ends with the sections ## Words, ## Premises and ## Overrides, each with text; this one lacks %[1]s.", "add them; Words holds the user's words exactly as typed."},
	"rec-both":         {"a decision either replaces or amends another, not both.", "keep one of the two keys."},
	"rec-allow":        {"allow: '%[1]s' is not a kind topictree refuses.", "name each kind as topictree's refusal named it, without its article."},
	"rec-page-name":    {"page: '%[1]s' is not the topic's page, a file named %[2]s.md.", "correct the page or the topic."},
	"rec-op":           {"op: '%[1]s' is not %[2]s.", "%[3]s."},
	"rec-from-op":      {"from and op go together: a rename or a merge names both.", "add the missing one, or remove the other."},
	"rec-clear":        {"clear: '%[1]s' cannot be cleared on a %[2]s record.", "name one of: %[3]s, or a field declared for the kind."},
	"rec-clear-set":    {"'%[1]s' is both written and cleared.", "keep one of the two."},
	"rec-topic-lines":  {"a topic's description is one line.", "keep one line; the detail belongs in the topic's page."},
	// records: topics and the tree
	"rec-topic-list":   {"topic holds one value, not a list.", "keep the main topic in topic: and put the others in also:."},
	"rec-link":         {"%[1]s: '%[2]s' is a link; this key holds plain names.", "write the name without the brackets."},
	"rec-node":         {"%[1]s: '%[2]s' is not in the store's tree.", "use a value of the tree (topictree topic list prints them) or an open topic (topictree find --kind topic lists them), or add it first: topictree topic add <slug> --under <node> makes an open topic, topictree value add <the tree's list file> <value> proposes a value of the tree."},
	"rec-from":         {"from: '%[1]s' is not a topic that records created.", "name the topic that was renamed or merged; until then it is not applied."},
	"rec-detail-off":   {"detail is not turned on in this store.", "remove detail:, or set detail: true in topictree.yaml."},
	"rec-detail-child": {"detail: '%[1]s' is not a child of the record's topic '%[2]s'.", "name the topic's own children, or correct the topic."},
	"rec-topic-level":  {"topic: '%[1]s' sits at the detail level or below it.", "name a node above the detail level in topic:; a value of the detail level goes in detail:."},
	"rec-under-level":  {"under: '%[1]s' sits at the detail level or below it, so a topic under it could not be named by any record.", "hang the topic under a node above the detail level."},
	"rec-also-top":     {"also: on a topic names top-level values only, and '%[1]s' is not one.", "name a value of the tree's top level."},
	"rec-names":        {"names: '%[1]s' holds characters outside ASCII.", "write other spellings in ASCII letters, digits and punctuation."},
	"rec-slug":         {"slug: '%[1]s' is not a topic name of " + nameForm + ".", "rename it; until then the record is not applied."},
	"rec-cycle":        {"under: '%[1]s' would put the topic under itself.", "name another home; until then this record's under is not applied."},
	"rec-name-twice":   {"'%[1]s' is the name, or an earlier name, of a value of the tree, in %[2]s.", "a name stands for one node: give the topic or the value another name; until then the record is not applied."},
	// records: pointers, states and values
	"rec-ref":            {"%[1]s: '%[2]s' names no record.", "correct the id."},
	"rec-ref-form":       {"%[1]s: '%[2]s' is not a record id.", "write the id of the record it names."},
	"rec-ref-kind":       {"%[1]s: '%[2]s' is a %[3]s record; %[4]s.", "name a record of that kind."},
	"rec-list-value":     {"%[1]s: '%[2]s' is not a value of %[3]s.", "use one of its values, or propose the new one with topictree value add %[4]s %[2]s."},
	"rec-number":         {"%[1]s: '%[2]s' is not a number.", "write digits, with an optional minus sign and decimal part."},
	"rec-serial":         {"%[1]s: '%[2]s' is not a value of the serial field: the letters of a series, %[3]s, then digits.", "write such a value, as in the store's other pages."},
	"rec-serial-twice":   {"%[1]s: %[2]s is also the value of %[3]s; a serial field's value belongs to one file.", "give one of the two another value of its series."},
	"rec-range":          {"%[1]s: %[2]s is outside the field's range (%[3]s).", "correct it, or change min and max in topictree.yaml."},
	"rec-date":           {"%[1]s: '%[2]s' is not a date, <yyyy>-<mm>-<dd>.", "correct it."},
	"rec-clock":          {"%[1]s: '%[2]s' is not a time, <hh>:<mm>.", "correct it."},
	"rec-url":            {"%[1]s: '%[2]s' is not a link: [[…]], […](…) or a URL.", "write a link, or make the field's type text."},
	"rec-one":            {"%[1]s takes one value, not a list.", "keep one value, or set many: true for the field in topictree.yaml."},
	"rec-required":       {"the required field %[1]s is missing or empty.", "add it."},
	"rec-blocked":        {"blocked_by: '%[1]s' is neither an item's id nor a link.", "write the id of the item that must finish, or a link to what is waited for; anything else goes in the text."},
	"rec-test-target":    {"test: yes on a record that changes %[1]s, which is not written for testing.", "a test record changes test records only: take it out, or write the change without test: yes; until then this record is not applied."},
	"rec-ref-page":       {"%[1]s: '%[2]s' names no record, page or entry.", "correct the id."},
	"rec-derived":        {"%[1]s: '%[2]s' is the id of an entry or a checkbox, which moves when its page changes.", "name the page or a record instead; a checkbox, or an entry whose start line is a list line, can be given an anchor first (topictree anchor %[2]s; an entry with --fingerprint) and is then named by the id that prints."},
	"rec-derived-anchor": {"%[1]s: '%[2]s' is the id of an item that carries an anchor an earlier item of its page carries too, which moves when its page changes.", "give that item a mark of its own in its page and name the id it then has, or name the page or a record instead."},
	"rec-derived-minute": {"%[1]s: '%[2]s' is the id of a second entry at one minute, which moves when its page changes.", "name the page or a record instead; the entry itself is repaired by giving it another minute."},
	"rec-more":           {"%[1]d more problems in this file are not shown.", "repair the ones above first; some of the others may go with them."},
	// pages: which files are pages, and of which kind
	"page-too-large":        {"not read: the file holds %[1]s bytes, and a page holds at most %[2]s.", "split the page into smaller ones; until then it is not read."},
	"page-frontmatter-open": {"the frontmatter is not closed by a --- line.", "close it; until then the page's keys are not read."},
	"page-yaml":             {"the frontmatter is not valid YAML; the parser says: %[1]s.", "correct it; until then the page's keys are not read."},
	"page-frontmatter-form": {"the frontmatter does not hold key: value lines.", "write one key: value per line; until then the page's keys are not read."},

	// pages, format 3: a folder's kind against the page's kind_key
	"page-folder-no-kind":     {"the page has no %[1]s:; it is read as %[2]s page, the kind of its folder.", "add %[1]s: %[3]s to its frontmatter, or leave the one file out with a paths entry of its own, kind: excluded."},
	"page-folder-kind-shape":  {"%[1]s: holds %[2]s, not one value; the page is read as %[3]s page, the kind of its folder.", "write one value: %[1]s: %[4]s."},
	"page-folder-kind-unread": {"the frontmatter cannot be read, so neither can its %[1]s:; the page is read as %[2]s page, the kind of its folder.", "correct the frontmatter, with %[1]s: %[3]s in it."},
	"page-folder-kind-other":  {"%[1]s: '%[2]s' is not the kind of the page's folder; the page is read as %[3]s page, the kind of its folder.", "write %[1]s: %[4]s, or move the file to a folder of its kind; a paths entry of its own, kind: excluded, leaves the one file out."},
	"page-entry-outside":      {"'%[1]s' is an entry of the section '%[2]s', and the page no longer holds that heading (renamed or removed), so the line stands outside its section.", "put the heading '%[2]s' back above the entries."},
	"page-entry-former":       {"'%[1]s' is an entry of the built-in section '%[2]s', and the task kind now declares its own entry sections, so the line stands outside them.", "move it under one of the kind's entry sections, in that section's line form."},
	"page-parent":             {"parent: '%[1]s' names no task page of this store.", "write the id of a task page, or remove parent:."},
	"page-task-outside":       {"%[1]s: '%[2]s' names the task kind, whose pages sit only in its folder %[3]s; the file is not read as a task.", "move it into %[3]s, or change its %[1]s:."},
	"page-serial-twice":       {"%[1]s: %[2]s is also the value of %[3]s; a serial field's value belongs to one file.", "give one of the two another value of its series."},

	// pages: ids and dates
	"page-no-id":            {"the page has no id.", "add id: with an id in TopicTree's form, <yyyymmdd>-<hhmmss>-<host>-<4 hex digits>."},
	"page-id":               {"id: '%[1]s' is not an id, <yyyymmdd>-<hhmmss>-<host>-<4 hex digits>.", "correct it."},
	"page-id-date":          {"id: is not read on %[1]s page, whose id comes from its date.", "remove the line."},
	"page-id-twice":         {"id '%[1]s' is also the id of %[2]s.", "give this page its own id."},
	"page-path-date":        {"the date in the path, %[1]s, is not a day, so the page has no date and no id.", "rename the file with a real date."},
	"page-path-day":         {"the date in the path, %[1]s, is not a day, so the page's date does not come from its path.", "rename the file with a real date."},
	"page-date-differs":     {"%[1]s: %[2]s differs from the date in the path, %[3]s; the page's date comes from %[1]s:.", "make them the same: correct %[1]s:, or rename the file."},
	"page-no-date-id":       {"%[1]s page takes its id from its date, and this one has none: it sits outside the kind's path, and the kind names no date field.", "move it to where the kind's path points."},
	"page-no-date-id-field": {"%[1]s page takes its id from its date, and this one has none: it sits outside the kind's path, and its date field %[2]s holds no date.", "fill in %[2]s, or move the page to where the kind's path points."},
	// pages: keys and values
	"page-no-topic":     {"the frontmatter has no topic, which %[1]s page needs.", "add topic: with a value of the tree (topictree topic list prints them) or an open topic (topictree find --kind topic lists them)."},
	pageTopicDisallowed: {topiclessKind + " %[2]s: does not go with it.", "remove %[2]s:, or change the kind's topic in topictree.yaml."},
	"page-detail-child": {"detail: '%[1]s' is not a child of the page's topic '%[2]s'.", "name the topic's own children, or correct the topic."},
	"page-state":        {"%[1]s: '%[2]s' is not a state of this store (%[3]s).", "write one of them."},
	"page-needs":        {"the task page is %[1]s and has no %[2]s.", "add %[3]s to its frontmatter."},
	// pages: entries and checkboxes
	"page-near-miss":    {"'%[1]s' starts like an entry of \"%[2]s\" but does not match it, so it starts an entry of its own, marked invalid.", "write it as the template has it, or change the line so that it no longer starts like one."},
	"page-minute-twice": {"a second entry at %[1]s on this page; its id %[2]s moves when an entry is added above it.", "give it another minute."},
	"page-anchor-twice": {"the anchor ^%[1]s, or the id it gives, belongs to an earlier item of this page, so this item's id, %[2]s, moves with the page.", "give this item a mark of its own, or take the mark off."},
	valueCut:            {"%[1]s's value stops at ' #' and the rest is a comment.", "%[2]s."},
	valueCommented:      {"%[1]s is empty: YAML reads '#' and the rest of the line as a comment.", "write it as %[2]s if %[3]s is the value, or move %[3]s to a line of its own."},
	"page-checkbox":     {"[%[1]s] is not a checkbox state: Obsidian shows it as complete, and topictree reads it as invalid.", "write [ ] (open), [x] (done) or [-] (dropped)."},
}

// kindKeyFix is how a kind_key that cannot be used is repaired.
const kindKeyFix = "name the frontmatter key that holds a page's kind, such as type; until then %[2]s."

// pageCodes are the codes a page's frontmatter takes where the record reader,
// which reads it, would name a record's header.
var pageCodes = map[string]string{"rec-yaml": "page-yaml", "rec-header-form": "page-frontmatter-form", "rec-detail-child": "page-detail-child"}

// repairOnly names problems that are reported without stopping writing
// commands. Problems of list files never stop them.
var repairOnly = map[string]bool{
	"checkout-crlf": true, "command-builtin-name": true, "command-collision": true,
	"command-invalid": true, "commands-unreadable": true, "field-no-type": true,
	"command-local-in-store": true,
	"normalize":              true, "rule-leak": true, "rule-conflict": true,
}

// writeFix holds, for the problems whose Fix is worded for a stored file, how
// a writing command takes the repair; it takes the problem's arguments.
var writeFix = map[string]string{
	"rec-cycle":       "name another home.",
	"rec-name-twice":  "a name stands for one node: choose another name for the topic.",
	"rec-required":    "give it: --set %[1]s=<value>.",
	"rec-detail-off":  "leave --detail out, or set detail: true in topictree.yaml.",
	"rec-test-target": "leave --test out, or name something written with --test.",
	"control":         "give it on one line, in plain text.",
}

// mailText is a value of owners or author.email, where an e-mail address is
// what the file is meant to hold and is shown as written.
type mailText string

// fixed is a piece of a problem's wording that the code itself made, shown as
// it is.
type fixed string

// maxShown is the longest text a problem's line repeats from a file.
const maxShown = 200

// shown gives text taken from a store's file as a problem's line may print it:
// on one line, not overlong, and never a text the refusal patterns match (a
// line about a leak names its kind, never the text).
func shown(v string, mail bool) string {
	v = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, v)), " ")
	if utf8.RuneCountInString(v) > maxShown {
		v = string([]rune(v)[:maxShown]) + "…"
	}
	var allowed map[string]bool
	if mail {
		allowed = map[string]bool{"e-mail address": true}
	}
	if kind := lineKind(v, allowed); kind != "" {
		return "(not shown: " + kind + ")"
	}
	return v
}

// newProblem builds a problem from its code and the arguments its wording
// takes. Every text among them is shown as shown gives it.
func newProblem(path string, line int, code string, args ...any) Problem {
	t, ok := problemText[code]
	if !ok {
		panic("topictree: no wording for problem " + code)
	}
	if line < 1 {
		line = 1
	}
	noName := false
	if code == "rec-list-value" {
		// The field and the value stand in the command the Fix prints: a value
		// that could not be added is given no command.
		noName = !slugOK(fmt.Sprint(args[1]))
		args = append(args, fixed(shellWords([]string{fmt.Sprint(args[0])})))
	}
	for i, a := range args {
		switch v := a.(type) {
		case string:
			args[i] = shown(v, false)
		case mailText:
			args[i] = shown(string(v), true)
		case fixed:
			args[i] = string(v)
		}
	}
	stops := path == settingsFile && !repairOnly[code]
	p := Problem{Path: path, Line: line, Code: code, Stops: stops, Msg: fill(t[0], args), Fix: fill(t[1], args)}
	if noName {
		p.Fix = "use one of its values; this one cannot be added as it stands: a value's name is " + valueNameForm + "."
	}
	if w, ok := writeFix[code]; ok {
		p.WriteFix = fill(w, args)
	}
	return p
}

// fill puts the arguments into a wording; one that takes none is used as it is.
func fill(t string, args []any) string {
	if !strings.Contains(t, "%[") {
		return t
	}
	return fmt.Sprintf(t, args...)
}

// sortProblems orders problems as they are printed: topictree.yaml first, then
// the other files by path; within a file by line, keeping the order found.
func sortProblems(ps []Problem) {
	rank := func(p string) int {
		if p == settingsFile {
			return 0
		}
		return 1
	}
	sort.SliceStable(ps, func(i, j int) bool {
		a, b := ps[i], ps[j]
		if ra, rb := rank(a.Path), rank(b.Path); ra != rb {
			return ra < rb
		}
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		return a.Line < b.Line
	})
}

// maxProblemsShown is how many problems of one file a reading command prints;
// the rest are counted in one more line, so that one odd file cannot bury the
// others.
const maxProblemsShown = 20

// shownProblems gives problems as a reading command prints them: at most
// maxProblemsShown of one file, then one line that counts the rest.
func shownProblems(ps []Problem) []Problem {
	var out []Problem
	seen := map[string]int{}
	rest := map[string]int{}
	last := map[string]int{} // a file's place in out where its last shown problem stands
	for _, p := range ps {
		if seen[p.Path] < maxProblemsShown {
			seen[p.Path]++
			out = append(out, p)
			last[p.Path] = len(out) - 1
			continue
		}
		rest[p.Path]++
	}
	if len(rest) == 0 {
		return out
	}
	var capped []Problem
	for i, p := range out {
		capped = append(capped, p)
		if n := rest[p.Path]; n > 0 && last[p.Path] == i {
			capped = append(capped, newProblem(p.Path, p.Line, "rec-more", n))
		}
	}
	return capped
}
