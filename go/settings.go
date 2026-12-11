package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // the zone database, so zone names are known on every machine
	"unicode"

	"go.yaml.in/yaml/v3"
	"golang.org/x/text/unicode/norm"
)

// A store's settings live in topictree.yaml, at the top folder of the store.
// Every key is read and checked here; each acts in the phase that brings its
// feature. Values are read as the text written, never as YAML would type them.

const (
	settingsFile = "topictree.yaml"
	newestFormat = 3 // the format this topictree reads, the newest it knows
)

// notFormat3Text is the one line every command and hook gives for a
// topictree.yaml without format: 3 that names no newer format: this TopicTree
// assumes format 3, and a store is converted outside it.
const notFormat3Text = settingsFile + " has no format: 3; this TopicTree reads format 3 only (a store is converted outside it)."

var (
	reLanguage    = regexp.MustCompile(`^[A-Za-z]{2,8}(-[A-Za-z0-9]{1,8})*$`)
	reFieldNumber = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`)
	reEmail       = regexp.MustCompile(`^[^\s@]+@[^\s@]+$`)
	reHeading     = regexp.MustCompile(`^#{1,6} \S`)
)

// The keys TopicTree itself defines on each record kind (recordKinds3).
var (
	recordKeys = []string{"id", "time", "kind", "host", "session", "job", "test", "clear"}
	kindKeys   = map[string][]string{
		"decision": {"topic", "also", "detail", "replaces", "amends", "allow"},
		"note":     {"topic", "also", "detail"},
		"fix":      {"ref"},
		"topic":    {"slug", "under", "also", "related", "names", "from", "op"},
		"change":   {"topic", "page", "op"},
		"refile":   {"ref", "topic", "also", "detail"},
	}
	pageKeys     = []string{"id", "topic", "also", "detail"}
	todoPageKeys = []string{"owner", "recheck", "blocked_by"}
)

// The keys of topictree.yaml, by place. The surface listing prints them.
var (
	topKeys      = []string{"owners", "format", "timezone", "language", "name", "rules", "commands", "skills", "skill", "reminders", "remove_records", "about", "lists", "tree", "detail", "fields", "kinds", "kind_key", "todo", "states", "paths", "operations", "default_route", "refuse", "sync", "author", "trailers", "host"}
	gone2TopKeys = []string{"lists", "todo"} // format 2's: read to name them (key-gone)
	treeKeys     = []string{"levels"}
	stateKeys    = []string{"category", "needs"}
	pageKindKeys = []string{"path", "kind_value", "template", "id", "date", "topic", "entries", "checkboxes", "protected"}
	entryKeys    = []string{"start", "upper", "lower"}
	opKeys       = []string{"delete", "rename", "move"}
	refuseKeys   = []string{"secrets", "personal_data", "allow", "add"}
	authorKeys   = []string{"name", "email"}
	reminderKeys = []string{"topic_page"}

	idSources   = []string{"frontmatter", "date"}
	topicRoles  = []string{"required", "optional", "none"}
	categories  = []string{"open", "closed-done", "closed-cancelled"}
	routes      = []string{"main", "ask", "pr", "refused"}
	syncModes   = []string{"merge", "rebase"}
	hostKinds   = []string{"github", "gitlab"}
	truthValues = []string{"true", "false"}
	pathHolders = []string{"yyyy", "mm", "dd", "date", "title"}
	lineHolders = []string{"date", "time", "title"}
)

// Field is a field a store declares.
type Field struct {
	Name     string
	Type     string // date, time, number, list, link or text
	NoType   bool   // no type written: read as text
	Many     bool
	Required bool
	Kinds    []string // the kinds it is allowed on; nil: every kind
	Pending  *string  // the field's one pending text; nil: none
	Min, Max string   // as written; "" when not written
	List     string   // format 3: the list file a list field reads, as written; "" for its own name's
	Series   []Series // format 3: a serial field's series, in the file's order
	Line     int
}

// Series is one series of a serial field: the letters its values start with,
// and whether it still takes new numbers.
type Series struct {
	Prefix string
	Closed bool
}

// ListFile names the list file a list field reads: the one list: names, else
// the file of its own name.
func (f *Field) ListFile() string {
	if f.List != "" {
		return f.List
	}
	return f.Name + ".md"
}

// EntrySection is one entry section of a page kind: line templates.
type EntrySection struct{ Start, Upper, Lower string }

// PageKind is a page kind a store declares.
type PageKind struct {
	Name       string
	Path       string // the path pattern from the store's top folder; in format 3 the folder and the pattern written
	Written    string // format 3: the pattern as written, relative to the kind's folder
	Folder     string // format 3: the folder a paths entry gives the kind, ending with /; "" when it has none
	Builtin    bool   // format 3: the built-in task kind
	KindValue  string // the value of the store's kind_key that marks its pages, as written; "" for its own name
	ValueLine  int
	Template   string
	ID         string // frontmatter or date
	DateField  string
	Topic      string // required, optional or none
	Entries    []EntrySection
	Checkboxes []string
	Protected  []string
	State      string // format 3, the task kind: the field that holds a page's state, as kinds: task: names it
	// DefaultEntries: format 3, the task kind: its entry section is the
	// built-in default, kinds: task: naming none
	DefaultEntries bool
	Line           int

	pattern *pathPattern // the path pattern, compiled
	idLine  int          // format 3: the line of id:, for the check made once the folder is known
}

// Value is the value of the store's kind_key that marks the kind's pages: the
// one written, else the kind's own name.
func (k *PageKind) Value() string {
	if k.KindValue != "" {
		return k.KindValue
	}
	return k.Name
}

// StateValue is one state with its category and the fields it requires.
// Each group in Needs requires at least one of its keys.
type StateValue struct {
	Value, Category string
	Needs           [][]string
}

// PathRule is one entry of paths: a folder (ending with /) or one exact file.
// Closed marks an entry that has a problem: until it is repaired nothing under
// it is read, since it may have been meant to exclude the path. Write is read
// in format 3 only; Line is the entry's key.
type PathRule struct {
	Path, Kind, Route string
	Write             string
	Closed            bool
	Line              int
}

// Settings is topictree.yaml as loaded, with every default filled in.
type Settings struct {
	Owners      []string
	Zone        string // the zone's name; "" when this machine's zone has no known name
	ZoneNote    string // why this machine's zone is used; "" when the file names the zone
	Loc         *time.Location
	Language    string
	Name        string   // the store's name, the same on every machine: what --store and the config file name it by
	BadName     string   // a name: written that is not a store's name, as written (init refuses it)
	Empty       bool     // the file is empty or holds only comments: no name is read from it
	Rules       string   // the file of the store's rules for assistants, a path in the store; "" for none
	Commands    string   // the store's commands file; "" when the setting cannot be used
	Removable   bool     // remove_records: true: repair <id> --remove may remove a valid record, as a proposal the user confirms
	About       []string // what the store is for and what stays out of it, a few lines that kinds prints
	Lists       string   // the lists folder, ending with /; "" in a format-3 store that gives none
	Records     string   // the records folder: records/ in format 2; in format 3 the folder kind: record gives, else ""
	Pages       string   // the topic pages' folder: pages/ in format 2; in format 3 the folder kind: page gives, else ""
	Tasks       string   // format 3: the task folder, kind: task; "" when the store gives none
	Assets      []string // format 3: the folders of kind asset
	Levels      []string
	Detail      bool
	Fields      []*Field    // in the file's order
	Kinds       []*PageKind // in the file's order
	KindKey     string      // the frontmatter key whose value gives a page's kind; "" when pages are found by path
	TodoKind    string      // the task kind: task, or "" when the store has none
	TodoState   string      // the task kind's state field
	States      []StateValue
	Paths       []PathRule
	Operations  map[string]string
	Default     string // default_route: the route of every path no paths entry covers; "" when not written
	Refuse      map[string]bool
	RefuseAllow []string     // refuse.allow: built-in kinds let through one by one
	RefuseAdd   []pattern    // refuse.add: the store's own patterns, refused like the built-in ones
	RefuseOn    []string     // built-in kinds refuse.add turns on, or overrides, whatever their group says
	RefuseLines map[int]bool // the lines of refuse.add's entries, which its own patterns do not check
	Sync        string       // merge or rebase
	SyncBad     bool         // the sync value written is not one of them: topictree sync runs in its safe form
	AuthorName  string
	AuthorMail  string
	Trailers    string // true, false or "" (not written)
	Host        string // github, gitlab or "" (not written)
	HostBad     bool   // host is written, with a value that is neither

	// What kept the file from being used as written.
	Missing     bool            // no topictree.yaml
	NotPlain    string          // why it is not read: a symbolic link, a folder or the like stands in its place
	Broken      bool            // not valid YAML: every setting is at its default
	NoOwners    bool            // it names no usable owner
	NewerFormat string          // a format newer than this topictree reads, as written
	NotFormat3  bool            // no format: 3 and no newer format: no format key, or an older format
	FormatBad   bool            // the format key holds no whole number
	LevelsBad   bool            // tree.levels has a problem, so which file holds the tree is not known
	LeftOut     map[string]bool // the fields declared and left out
	MailLines   map[int]bool    // the lines of owners' entries and of author.email, where an e-mail address is meant
	Problems    []Problem
	Warnings    []Problem // format 3: what is accepted with a warning, which no count holds

	Skills            string // the store folder that holds the assistant's skill files
	OwnSkill          bool   // skill: own installs a complete skill from that folder
	TopicPageReminder bool
}

func defaultStates() []StateValue {
	return []StateValue{
		{Value: "todo", Category: "open"},
		{Value: "waiting", Category: "open", Needs: defaultStateNeeds("waiting")},
		{Value: "deferred", Category: "open"},
		{Value: "monitoring", Category: "open", Needs: defaultStateNeeds("monitoring")},
		{Value: "done", Category: "closed-done"},
		{Value: "dropped", Category: "closed-cancelled"},
	}
}

func defaultStateNeeds(state string) [][]string {
	switch state {
	case "waiting":
		return [][]string{{"owner", "blocked_by"}}
	case "monitoring":
		return [][]string{{"recheck"}}
	}
	return nil
}

func defaultSettings() *Settings {
	s := &Settings{
		Language:          "en",
		Commands:          defaultCommandsFile,
		Skills:            "skills",
		TopicPageReminder: true,
		Lists:             "lists/",
		Records:           "records/",
		Pages:             "pages/",
		Levels:            []string{"area"},
		States:            defaultStates(),
		Operations:        map[string]string{"delete": "ask", "rename": "ask", "move": "ask"},
		Refuse:            map[string]bool{"secrets": true, "personal_data": false}, // personal data only where a store turns it on
		Sync:              "merge",
		LeftOut:           map[string]bool{},
		MailLines:         map[int]bool{},
		RefuseLines:       map[int]bool{},
	}
	s.Zone, s.Loc = machineZone()
	s.ZoneNote = "topictree.yaml names none"
	return s
}

// localtimeLink says where the system's zone file points. A test stands in
// for it.
var localtimeLink = func() (string, error) { return os.Readlink("/etc/localtime") }

// machineZone finds this machine's zone and its name. When TZ is set the
// process's own clock follows it, so the store's does too: an empty TZ is
// UTC, a zone name is that zone, and anything else leaves the name not known.
// Without TZ the name is the one the system's zone file links to.
func machineZone() (string, *time.Location) {
	if tz, set := os.LookupEnv("TZ"); set {
		name := strings.TrimPrefix(tz, ":")
		if name == "" {
			return "UTC", time.UTC
		}
		if loc, ok := zoneNamed(name); ok {
			return name, loc
		}
		return "", time.Local
	}
	if target, err := localtimeLink(); err == nil {
		if i := strings.LastIndex(target, "zoneinfo/"); i >= 0 {
			name := target[i+len("zoneinfo/"):]
			if loc, ok := zoneNamed(name); ok {
				return name, loc
			}
		}
	}
	return "", time.Local
}

// zoneNamed loads an IANA zone by its name.
func zoneNamed(name string) (*time.Location, bool) {
	if name == "" || name == "Local" || strings.HasPrefix(name, "/") || strings.Contains(name, "..") {
		return nil, false
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, false
	}
	return loc, true
}

// Field returns a declared field, or nil.
func (s *Settings) Field(name string) *Field {
	for _, f := range s.Fields {
		if f.Name == name {
			return f
		}
	}
	return nil
}

// PageKind returns a declared page kind, or nil.
func (s *Settings) PageKind(name string) *PageKind {
	for _, k := range s.Kinds {
		if k.Name == name {
			return k
		}
	}
	return nil
}

// Unread says whether a path of the store is never read: the deepest paths
// entry that covers it excludes it, or has a problem. A folder is given with
// its closing /.
func (s *Settings) Unread(path string) bool {
	best := s.pathRule(path)
	return best != nil && (best.Closed || best.Kind == "excluded")
}

// normalizeText gives a file's text as TopicTree reads it: no BOM, LF line
// endings, NFC.
func normalizeText(b []byte) string {
	t := strings.TrimPrefix(string(b), "\xEF\xBB\xBF")
	t = strings.ReplaceAll(t, "\r\n", "\n")
	t = strings.ReplaceAll(t, "\r", "\n")
	return norm.NFC.String(t)
}

func hasControl(s string) bool { return strings.IndexFunc(s, unicode.IsControl) >= 0 }

type loader struct {
	s        *Settings
	keyLine  int             // the line of the key whose value is being read
	declared map[string]bool // page kind names written under kinds:, right or not
	refuseAt map[string]int  // the label lines of refuse.add's entries that name a built-in kind
	serial   string          // format 3: the serial field declared, "" for none
	task     *PageKind       // format 3: the task kind's keys as kinds: task: writes them; nil when it is not written
	taskLine int             // the line of kinds: task:
	taskBad  bool            // kinds: task: has a problem, so the task kind is left out
	kindAt   map[string]int  // format 3: the line of each kind under kinds:
}

func (l *loader) add(line int, code string, args ...any) {
	l.s.Problems = append(l.s.Problems, newProblem(settingsFile, line, code, args...))
}

// loadSettings reads topictree.yaml in the folder the process is in.
func loadSettings() *Settings {
	s := defaultSettings()
	// A check uses the patterns of the settings it read last (patterns.go).
	defer func() { setStorePatterns(s.RefuseAdd) }()
	l := &loader{s: s, declared: map[string]bool{}, refuseAt: map[string]int{}, kindAt: map[string]int{}}
	text, missing, notPlain := readPlain(settingsFile)
	if kind, size := src.stat(settingsFile); notPlain == "" && kind == "file" && size > maxListSize {
		notPlain = settingsFile + " holds " + strconv.FormatInt(size, 10) + " bytes, and a settings file holds at most " + strconv.Itoa(maxListSize)
	}
	switch {
	case notPlain != "":
		s.NotPlain, s.NoOwners = notPlain, true
		l.add(1, "settings-not-plain", fixed(notPlain))
		return s
	case missing:
		s.Missing, s.NoOwners = true, true
		l.add(1, "settings-missing")
		return s
	}
	decodeSettings(s, text)
	return s
}

// decodeSettings reads the settings text without changing the reader's source
// or the patterns in effect for the rest of the store.
func decodeSettings(s *Settings, text string) {
	l := &loader{s: s, declared: map[string]bool{}, refuseAt: map[string]int{}, kindAt: map[string]int{}}
	dec := yaml.NewDecoder(strings.NewReader(text))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) { // nothing but comments or blank lines
			s.NoOwners, s.Empty = true, true
			l.add(1, "no-owners")
			return
		}
		// The parser's line is the start of what it was reading, and counted its
		// own way, so the problem is the whole file's and carries its words.
		s.Broken = true
		s.ZoneNote = "topictree.yaml cannot be read"
		l.add(1, "yaml", strings.TrimSpace(strings.TrimPrefix(err.Error(), "yaml:")))
		return
	}
	var second yaml.Node
	switch err := dec.Decode(&second); {
	case err == nil:
		l.add(second.Line, "documents")
	case !errors.Is(err, io.EOF):
		l.add(1, "yaml", strings.TrimSpace(strings.TrimPrefix(err.Error(), "yaml:")))
	}
	root := &doc
	if root.Kind == yaml.DocumentNode && len(root.Content) == 1 {
		root = root.Content[0]
	}
	switch {
	case root.Kind == yaml.MappingNode:
		l.forms(root)
		l.top(root)
	case root.Kind == yaml.ScalarNode && !written(root):
		// an empty document: as a file of comments alone, it names no owner
		s.NoOwners, s.Empty = true, true
		l.add(1, "no-owners")
	default:
		l.add(root.Line, "top")
	}
	if len(s.Owners) == 0 && !s.NoOwners && !s.NotFormat3 { // a file without format: 3 is not read further
		s.NoOwners = true
		l.add(1, "no-owners")
	}
	sortProblems(s.Problems)
}

// written says whether a value holds anything: a key with nothing after it
// counts as not written, and "" in quotes is an empty text that was written.
func written(n *yaml.Node) bool {
	if n.Kind != yaml.ScalarNode {
		return true
	}
	return n.Value != "" || n.Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle|yaml.LiteralStyle|yaml.FoldedStyle) != 0
}

func shapeOf(n *yaml.Node) string {
	switch n.Kind {
	case yaml.SequenceNode:
		return "a list"
	case yaml.MappingNode:
		return "a map"
	}
	return "a single value"
}

// aliasValue is the alias a map's first key of that name has as its value,
// nil when its value is not one.
func aliasValue(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if k := m.Content[i]; k.Kind == yaml.ScalarNode && k.Value == key {
			if v := m.Content[i+1]; v.Kind == yaml.AliasNode {
				return v
			}
			return nil
		}
	}
	return nil
}

// aliasKey is the first key of a map that is an alias for the plain key name
// given, nil when there is none.
func aliasKey(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if k := m.Content[i]; k.Kind == yaml.AliasNode && k.Alias != nil && k.Alias.Kind == yaml.ScalarNode && k.Alias.Value == key {
			return k
		}
	}
	return nil
}

// forms reports the YAML forms that are not used in this file. It returns
// false for an alias, which is not read.
func (l *loader) forms(n *yaml.Node) bool {
	if n.Kind == yaml.AliasNode {
		l.add(n.Line, "alias", n.Value)
		return false
	}
	if n.Anchor != "" {
		l.add(n.Line, "anchor", n.Anchor)
	}
	if n.Style&yaml.TaggedStyle != 0 {
		l.add(n.Line, "tag", n.Tag)
	}
	return true
}

// each walks a map's keys, the first of each name. It reports duplicates,
// unused YAML forms, keys that are not plain words and keys that are not among
// the valid ones (nil: any key). A key with nothing after it is passed on only
// when keepEmpty is set.
func (l *loader) each(m *yaml.Node, place string, valid []string, keepEmpty bool, f func(key string, k, v *yaml.Node)) {
	in := fixed("")
	if place != "" {
		in = fixed(" in " + shown(place, false))
	}
	seen := map[string]bool{}
	for i := 0; i+1 < len(m.Content); i += 2 {
		k, v := m.Content[i], m.Content[i+1]
		if !l.forms(k) {
			continue
		}
		if k.Kind != yaml.ScalarNode {
			l.add(k.Line, "key-form", in)
			continue
		}
		key := k.Value
		if hasControl(key) {
			l.add(k.Line, "control", "a key"+string(in), "the entry is left out")
			continue
		}
		if seen[key] {
			l.add(k.Line, "duplicate", key, in)
			continue
		}
		seen[key] = true
		if valid != nil && !contains(valid, key) {
			var offered []string // format 2's keys are read only to say so (key-gone), never offered
			for _, x := range valid {
				if !(place == "" && contains(gone2TopKeys, x)) {
					offered = append(offered, x)
				}
			}
			l.add(k.Line, "unknown-key", key, in, strings.Join(offered, ", "))
			continue
		}
		if !l.forms(v) {
			continue
		}
		if !written(v) && !keepEmpty {
			continue
		}
		prev := l.keyLine
		l.keyLine = k.Line
		f(key, k, v)
		l.keyLine = prev
	}
}

const (
	fixList  = "write a list: one - value per line, or [a, b]"
	fixMap   = "write its keys indented under it"
	fixText  = "write one value after the colon"
	fixEntry = "write each entry as one value"
)

// text reads a single value, on one line.
func (l *loader) text(v *yaml.Node, key, until string) (string, bool) {
	if v.Kind != yaml.ScalarNode {
		l.add(l.keyLine, "shape", key, "a single value", shapeOf(v), fixText, until)
		return "", false
	}
	if hasControl(v.Value) {
		l.add(v.Line, "control", key, until)
		return "", false
	}
	return v.Value, true
}

// list reads a list of single values; the YAML forms of each are checked.
func (l *loader) list(v *yaml.Node, key, until string) ([]*yaml.Node, bool) {
	if v.Kind != yaml.SequenceNode {
		l.add(l.keyLine, "shape", key, "a list", shapeOf(v), fixList, until)
		return nil, false
	}
	var out []*yaml.Node
	for _, item := range v.Content {
		if !l.forms(item) {
			continue
		}
		if item.Kind != yaml.ScalarNode {
			l.add(item.Line, "shape", "an entry of "+key, "a single value", shapeOf(item), fixEntry, until)
			return nil, false
		}
		if hasControl(item.Value) {
			l.add(item.Line, "control", "an entry of "+key, until)
			return nil, false
		}
		out = append(out, item)
	}
	return out, true
}

// mapping checks that a value is a map.
func (l *loader) mapping(v *yaml.Node, key, until string) bool {
	if v.Kind != yaml.MappingNode {
		l.add(l.keyLine, "shape", key, "a map", shapeOf(v), fixMap, until)
		return false
	}
	return true
}

// orWords joins the accepted words: "a or b", "a, b or c".
func orWords(ws []string) string {
	if len(ws) < 2 {
		return strings.Join(ws, "")
	}
	return strings.Join(ws[:len(ws)-1], ", ") + " or " + ws[len(ws)-1]
}

// choice reads one of a fixed set of words.
func (l *loader) choice(v *yaml.Node, key string, ws []string, until string) (string, bool) {
	t, ok := l.text(v, key, until)
	if !ok {
		return "", false
	}
	if !contains(ws, t) {
		how := "one of them"
		if len(ws) == 2 {
			how = orWords(ws)
		}
		l.add(v.Line, "value", key, t, orWords(ws), how, until)
		return "", false
	}
	return t, true
}

// top reads the file's keys, in an order that lets each use what it needs.
func (l *loader) top(root *yaml.Node) {
	s := l.s
	vals := map[string]*yaml.Node{}
	lines := map[string]int{}
	l.each(root, "", topKeys, false, func(key string, k, v *yaml.Node) { vals[key], lines[key] = v, k.Line })
	// get gives a key's value and notes its line for the problems of its shape.
	get := func(key string) *yaml.Node {
		l.keyLine = lines[key]
		return vals[key]
	}

	three := false
	v := get("format")
	if v != nil {
		three = l.format(v)
	}
	if !three && !s.FormatBad && s.NewerFormat == "" {
		// No format: 3: the file is not read further, and the store is not
		// used.
		s.NotFormat3 = true
		line, written := 1, "no format key"
		if v != nil {
			line, written = v.Line, "format: "+v.Value
		}
		l.add(line, "format-not3", written)
		return
	}
	// The rest is read as format 3's: format 3 itself, or a format that is
	// no whole number (a problem) or newer than this TopicTree's.
	if v := get("owners"); v != nil {
		if items, ok := l.list(v, "owners", "no owner is counted"); ok {
			for _, it := range items {
				s.MailLines[it.Line] = true
				if !reEmail.MatchString(it.Value) {
					l.add(it.Line, "value", "owners", mailText(it.Value), "an e-mail address", "the e-mail of a commit identity", "the entry is not counted")
					continue
				}
				if atAssistantDomain(it.Value) {
					l.add(it.Line, "assistant-mail", "owners", mailText(it.Value), "the e-mail of a person who commits to this store by hand", "the entry is not counted")
					continue
				}
				if !contains(s.Owners, it.Value) {
					s.Owners = append(s.Owners, it.Value)
				}
			}
		}
	}
	if v := get("timezone"); v != nil {
		if t, ok := l.text(v, "timezone", "this machine's zone is used"); ok {
			if loc, ok := zoneNamed(t); ok {
				s.Zone, s.Loc, s.ZoneNote = t, loc, ""
			} else {
				l.add(v.Line, "value", "timezone", t, "a known IANA zone name", "a zone such as Asia/Taipei", "this machine's zone is used")
				s.ZoneNote = "the one written is not known"
			}
		} else {
			s.ZoneNote = "the one written is not known"
		}
	}
	if v := get("language"); v != nil {
		if t, ok := l.text(v, "language", "en is used"); ok {
			if reLanguage.MatchString(t) {
				s.Language = t
			} else {
				l.add(v.Line, "value", "language", t, "a language tag", "a tag such as en or zh-Hant", "en is used")
			}
		}
	}
	if v := get("name"); v != nil {
		if t, ok := l.text(v, "name", "the store has no name"); !ok {
			s.BadName = shapeOf(v) // a list or a map
			if v.Kind == yaml.ScalarNode {
				s.BadName = strconv.Quote(v.Value) // control characters
			}
		} else {
			if storeNameOK(t) {
				s.Name = t
			} else {
				s.BadName = t
				if t == "" {
					s.BadName = `""` // an empty text in quotes
				}
				l.add(v.Line, "value", "name", t, "a store's name", "lowercase letters, digits and hyphens, starting with a letter, at most 30 long (not all), such as personal or home", "the store has no name")
			}
		}
	}
	if a := aliasValue(root, "name"); a != nil && s.BadName == "" && s.Name == "" {
		s.BadName = "*" + a.Value // an alias is not read: no name, and not store main
	}
	if a := aliasKey(root, "name"); a != nil && s.BadName == "" && s.Name == "" {
		s.BadName = "*" + a.Value // the same for an alias standing for the key name
	}
	if v := get("rules"); v != nil {
		if t, ok := l.text(v, "rules", "the store has no rules file"); ok {
			if rulesPathOK(t) {
				s.Rules = t
			} else {
				l.add(v.Line, "value", "rules", t, "a file's path in the store", "a path such as AGENTS.md: relative, without .. or a hidden part, not topictree.yaml", "the store has no rules file")
			}
		}
	}
	if v := get("skills"); v != nil {
		if t, ok := l.text(v, "skills", "skills/ is used"); ok {
			t = strings.TrimSuffix(t, "/")
			if insidePath(t) && !strings.EqualFold(strings.SplitN(t, "/", 2)[0], ".git") && t != settingsFile {
				s.Skills = t
			} else {
				l.add(v.Line, "value", "skills", t, "a folder's path in the store", "a relative path such as skills", "skills/ is used")
			}
		}
	}
	if v := get("skill"); v != nil {
		t, ok := l.choice(v, "skill", []string{"shared", "own"}, "the shared skill is used")
		s.OwnSkill = ok && t == "own"
	}
	if v := get("reminders"); v != nil && l.mapping(v, "reminders", "the topic-page reminder stays on") {
		l.each(v, "reminders", reminderKeys, false, func(key string, k, val *yaml.Node) {
			if t, ok := l.choice(val, "reminders."+key, truthValues, "the topic-page reminder stays on"); ok {
				s.TopicPageReminder = t == "true"
			}
		})
	}
	if v := get("remove_records"); v != nil {
		if t, ok := l.text(v, "remove_records", "no record is removed"); ok {
			switch t {
			case "true":
				s.Removable = true
			case "false":
			default:
				l.add(v.Line, "value", "remove_records", t, "true or false", "true, or false (the default)", "no record is removed")
			}
		}
	}
	if v := get("about"); v != nil {
		const until = "nothing is printed about the store"
		if items, ok := l.list(v, "about", until); ok {
			var lines []string
			good := true
			for _, it := range items {
				if it.Value == "" {
					continue
				}
				if r := []rune(it.Value); len(r) > aboutWidth {
					l.add(it.Line, "value", "an entry of about", string(r[:40])+"…", "at most 300 characters long", aboutTakes, until)
					good = false
				}
				lines = append(lines, it.Value)
			}
			if len(lines) > aboutLines {
				l.add(l.keyLine, "value", "about", strconv.Itoa(len(lines))+" lines", "at most 20 lines", aboutTakes, until)
				good = false
			}
			if good {
				s.About = lines
			}
		}
	}
	// The lists folder is a paths entry in format 3; its path is
	// known before the tree and the fields, which name files in it.
	s.Lists, s.Records, s.Pages = l.listsFolder3(vals["paths"]), "", ""
	if v := vals["lists"]; v != nil {
		l.add(lines["lists"], "key-gone", "lists", "give the lists folder a paths entry, such as 'lists/': {kind: list}; until then the key is not read.")
	}
	if v := get("tree"); v != nil {
		l.tree(v)
	}
	if v := get("detail"); v != nil {
		if t, ok := l.choice(v, "detail", truthValues, "false is used"); ok && t == "true" {
			switch {
			case len(s.Levels) >= 2:
				s.Detail = true
			case !s.LevelsBad: // with bad levels the tree's depth is not known
				l.add(v.Line, "detail-tree")
			}
		}
	}
	// Page kinds and fields name each other, so the kinds' names come first,
	// then the fields, then the kinds in full, then the folders.
	kindsNode := get("kinds")
	if kindsNode != nil && l.mapping(kindsNode, "kinds", "no page kind is declared") {
		l.kindNames(kindsNode)
	} else {
		kindsNode = nil
	}
	// The built-in task kind's state field is named under kinds: task:;
	// todo: is gone. A store without a task folder has no task kind,
	// and a field of that name is its own.
	taskState := ""
	if folderOf3(vals["paths"], "task") != "" {
		taskState = l.taskStateWord(kindsNode)
	}
	if v := get("fields"); v != nil && l.mapping(v, "fields", "no field is declared") {
		l.fields(v, taskState)
	}
	if kindsNode != nil {
		l.kinds(kindsNode)
	}
	kindKey := vals["kind_key"]
	if vals["todo"] != nil {
		l.add(lines["todo"], "key-gone", "todo", "write the task kind's keys under kinds: task:, its state field as state: <field>; until then the key is not read.")
	}
	if v := get("paths"); v != nil && l.mapping(v, "paths", "no entry is applied") {
		l.paths3(v)
	}
	l.folders3(kindKey != nil, taskState)
	l.commandsPath(root)
	l.kindValues(kindKey != nil)
	if kindKey != nil {
		l.keyLine = lines["kind_key"]
		l.kindKey(kindKey)
	}
	if v := get("states"); v != nil {
		l.states(v)
	}
	if v := get("operations"); v != nil && l.mapping(v, "operations", "ask is used for each") {
		l.each(v, "operations", opKeys, false, func(key string, k, val *yaml.Node) {
			if t, ok := l.choice(val, "operations."+key, routes, "ask is used"); ok {
				s.Operations[key] = t
			}
		})
	}
	if v := get("default_route"); v != nil {
		if t, ok := l.choice(v, "default_route", routes, "it counts as not written"); ok {
			s.Default = t
		}
	}
	if v := get("refuse"); v != nil && l.mapping(v, "refuse", "the defaults are used: keys and passwords refused, personal data let through") {
		l.each(v, "refuse", refuseKeys, false, func(key string, k, val *yaml.Node) {
			switch key {
			case "allow":
				l.refuseAllow(val)
			case "add":
				l.refuseAdd(val)
			default:
				if t, ok := l.choice(val, "refuse."+key, truthValues, strconv.FormatBool(defaultSettings().Refuse[key])+" is used"); ok {
					s.Refuse[key] = t == "true"
				}
			}
		})
		l.refuseBoth()
	}
	if v := get("sync"); v != nil {
		had := len(s.Problems)
		if t, ok := l.choice(v, "sync", syncModes, "topictree sync runs in its safe form, taking the remote in by fast-forward only"); ok {
			s.Sync = t
		} else if len(s.Problems) > had {
			s.SyncBad = true
		}
	}
	if v := get("author"); v != nil && l.mapping(v, "author", "TopicTree's own name and address are used") {
		l.each(v, "author", authorKeys, false, func(key string, k, val *yaml.Node) {
			t, ok := l.text(val, "author."+key, "TopicTree's own is used")
			if !ok {
				return
			}
			if key == "email" {
				s.MailLines[val.Line] = true
			}
			switch {
			case key == "name":
				s.AuthorName = t
			case reEmail.MatchString(t) && atAssistantDomain(t):
				l.add(val.Line, "assistant-mail", "author.email", mailText(t), "another e-mail address", "TopicTree's own is used")
			case reEmail.MatchString(t):
				s.AuthorMail = t
			default:
				l.add(val.Line, "value", "author.email", mailText(t), "an e-mail address", "an e-mail address", "TopicTree's own is used")
			}
		})
	}
	if v := get("trailers"); v != nil {
		if t, ok := l.choice(v, "trailers", truthValues, "it counts as not written"); ok {
			s.Trailers = t
		}
	}
	if v := get("host"); v != nil {
		if t, ok := l.choice(v, "host", hostKinds, "it counts as not written"); ok {
			s.Host = t
		} else {
			s.HostBad = true
		}
	}
}

// CommandsPath names the repository commands file when its setting is usable.
func (s *Settings) CommandsPath() string { return s.Commands }

func (l *loader) commandsPath(root *yaml.Node) {
	line := 1
	var pointer *yaml.Node
	fail := func(reason string) {
		l.s.Commands = ""
		l.add(line, "commands-unreadable", reason)
	}
	for i := 0; i < len(root.Content); i += 2 {
		key := root.Content[i]
		if key.Kind != yaml.ScalarNode || key.Value != "commands" {
			continue
		}
		line = key.Line
		if pointer != nil {
			fail("the commands setting appears twice")
			return
		}
		pointer = root.Content[i+1]
		if !commandNodeIs(key, yaml.ScalarNode, "!!str") || !commandNodeIs(pointer, yaml.ScalarNode, "!!str") ||
			!commandRelativePath(pointer.Value) || !rulesPathOK(pointer.Value) {
			fail("commands must name a visible, relative file path in the store")
			return
		}
		l.s.Commands = pointer.Value
	}
	p := l.s.Commands
	if l.s.Unread(p) || inFolder(p, l.s.Records) || l.s.Records != "" && p == strings.TrimSuffix(l.s.Records, "/") {
		fail("the commands file must be outside excluded paths and the records folder")
	}
}

// about holds a few lines, so that kinds stays short: at most
// aboutLines lines of at most aboutWidth characters, as aboutTakes says.
const (
	aboutLines = 20
	aboutWidth = 300
	aboutTakes = "at most 20 lines, each of at most 300 characters"
)

// insidePath: a path from the store's top folder that stays inside it, on
// every system a store may be cloned to, and out of the git folder.
func insidePath(p string) bool {
	if p == "" || strings.HasPrefix(p, "/") || strings.ContainsAny(p, `\:`) || hasControl(p) {
		return false
	}
	for i, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." || (i == 0 && seg == ".git") {
			return false
		}
	}
	return true
}

// ownPlace names the place of TopicTree's own that a path lies in: the records
// folder, the topic pages' folder, the lists folder or topictree.yaml; "" when
// it lies in none. In format 2 the first two are records/ and pages/.
func (s *Settings) ownPlace(p string) string {
	switch {
	case p == settingsFile:
		return settingsFile
	case inFolder(p, s.Records):
		return s.Records
	case inFolder(p, s.Pages):
		return s.Pages
	case inFolder(p, s.Lists):
		return "the lists folder"
	}
	return ""
}

// inFolder says whether a path lies in a folder given with its closing /; no
// path lies in a folder that is not there ("").
func inFolder(p, folder string) bool {
	return folder != "" && strings.HasPrefix(p, folder)
}

// format reads the format key and says whether it is format 3. A value that
// is no single whole number is a problem, and the file is read as format 3's
// (format: [3] is not taken for an older format).
func (l *loader) format(v *yaml.Node) bool {
	const until = "the file is read as format 3"
	t, ok := l.text(v, "format", until)
	if !ok {
		l.s.FormatBad = true
		return false
	}
	if t == "" || strings.Trim(t, "0123456789") != "" {
		l.s.FormatBad = true
		l.add(v.Line, "value", "format", t, "a whole number", "3", until)
		return false
	}
	// Compared as written, so a number of any length is read as what it is.
	digits, newest := strings.TrimLeft(t, "0"), strconv.Itoa(newestFormat)
	switch {
	case len(digits) > len(newest) || (len(digits) == len(newest) && digits > newest):
		l.s.NewerFormat = t
	case digits == newest:
		return true
	}
	return false
}

func (l *loader) tree(v *yaml.Node) {
	const until = "levels: [area] is used"
	problems := len(l.s.Problems)
	defer func() { l.s.LevelsBad = len(l.s.Problems) > problems }()
	if !l.mapping(v, "tree", until) {
		return
	}
	l.each(v, "tree", treeKeys, false, func(key string, k, val *yaml.Node) {
		items, ok := l.list(val, "tree.levels", until)
		if !ok {
			return
		}
		if len(items) == 0 {
			l.add(val.Line, "empty", "tree.levels", "at least one level, or leave tree out", until)
			return
		}
		var levels []string
		for _, it := range items {
			switch {
			case !reSlug.MatchString(it.Value):
				l.add(it.Line, "value", "tree.levels", it.Value, "a level name of "+nameForm, "such a name", until)
				return
			case contains(levels, it.Value):
				l.add(it.Line, "level-twice", it.Value)
				return
			case len(levels) == 0 && it.Value == "owner":
				l.add(it.Line, "level-owner", l.s.Lists+"owner.md")
				return
			}
			levels = append(levels, it.Value)
		}
		l.s.Levels = levels
	})
}

func (l *loader) states(v *yaml.Node) {
	const until = "the default states are used"
	if v.Kind != yaml.SequenceNode {
		l.add(l.keyLine, "shape", "states", "a list", shapeOf(v), "write one - value: category line per state", until)
		return
	}
	problemsBefore := len(l.s.Problems)
	task := &PageKind{Name: "task", Builtin: true}
	allowed := append([]string{}, todoPageKeys...)
	for _, f := range pageFields(task, l.s) {
		if l.s.TodoKind != "" || f.Name != taskState {
			allowed = append(allowed, f.Name)
		}
	}
	var out []StateValue
	seen := map[string]bool{}
	for _, item := range v.Content {
		if !l.forms(item) {
			return
		}
		if item.Kind != yaml.MappingNode || len(item.Content) != 2 {
			l.add(item.Line, "state-entry")
			return
		}
		k, decl := item.Content[0], item.Content[1]
		if !l.forms(k) || !l.forms(decl) || k.Kind != yaml.ScalarNode {
			l.add(item.Line, "state-entry")
			return
		}
		switch {
		case !reSlug.MatchString(k.Value):
			l.add(k.Line, "state-name", k.Value)
			return
		case contains(categories, k.Value):
			l.add(k.Line, "state-word", k.Value)
			return
		case seen[k.Value]:
			l.add(k.Line, "state-twice", k.Value)
			return
		}
		st := StateValue{Value: k.Value, Needs: defaultStateNeeds(k.Value)}
		category := decl
		switch decl.Kind {
		case yaml.ScalarNode:
		case yaml.MappingNode:
			category = nil
			place := "states." + k.Value
			l.each(decl, place, stateKeys, true, func(key string, _, val *yaml.Node) {
				switch key {
				case "category":
					category = val
				case "needs":
					st.Needs = l.stateNeeds(val, place+".needs", allowed, until)
				}
			})
		default:
			l.add(item.Line, "state-entry")
			return
		}
		switch {
		case category == nil || category.Kind != yaml.ScalarNode:
			l.add(decl.Line, "state-entry")
			return
		case !contains(categories, category.Value):
			l.add(category.Line, "state-category", category.Value)
			return
		}
		st.Category = category.Value
		seen[k.Value] = true
		out = append(out, st)
	}
	if len(l.s.Problems) != problemsBefore {
		return
	}
	for _, need := range []string{"open", "closed-done"} {
		found := false
		for _, st := range out {
			found = found || st.Category == need
		}
		if !found {
			l.add(l.keyLine, "state-missing", need)
			return
		}
	}
	l.s.States = out
}

func (l *loader) stateNeeds(v *yaml.Node, place string, allowed []string, until string) [][]string {
	if v.Kind != yaml.SequenceNode {
		l.add(v.Line, "shape", place, "a list", shapeOf(v), fixList, until)
		return nil
	}
	var needs [][]string
	entry := fmt.Sprintf("an entry of %s", place)
	for _, item := range v.Content {
		if !l.forms(item) {
			continue
		}
		alternatives := []*yaml.Node{item}
		if item.Kind == yaml.SequenceNode {
			alternatives = item.Content
			if len(alternatives) == 0 {
				l.add(item.Line, "empty", entry, "one or more alternative keys", until)
				continue
			}
		}
		var keys []string
		for _, node := range alternatives {
			if node != item && !l.forms(node) {
				continue
			}
			switch {
			case node.Kind != yaml.ScalarNode:
				l.add(node.Line, "shape", entry, "a key", shapeOf(node), "name a key or list its alternatives", until)
			case !contains(allowed, node.Value):
				l.add(node.Line, "state-need-key", fixed(place), node.Value)
			case !contains(keys, node.Value):
				keys = append(keys, node.Value)
			}
		}
		if len(keys) > 0 {
			needs = append(needs, keys)
		}
	}
	return needs
}

// kindNames notes the names written under kinds:, so that a field may name a
// page kind whatever else is wrong with that kind.
func (l *loader) kindNames(v *yaml.Node) {
	for i := 0; i+1 < len(v.Content); i += 2 {
		if k := v.Content[i]; k.Kind == yaml.ScalarNode {
			l.declared[k.Value] = true
		}
	}
}

// fieldNameOK: a name that line templates and --set can carry.
func fieldNameOK(name string) bool {
	return name != "" && !strings.ContainsAny(name, "{}=,:") &&
		strings.IndexFunc(name, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) < 0
}

// valueOfType names the type a text is a valid value of, among the types whose
// values have one form: number, date or time; "" for any other text.
func valueOfType(typ, v string) string {
	switch typ {
	case "number":
		if reFieldNumber.MatchString(v) {
			return "number"
		}
	case "date":
		if _, err := time.Parse("2006-01-02", v); err == nil && len(v) == 10 {
			return "date"
		}
	case "time":
		if _, err := time.Parse("15:04", v); err == nil && len(v) == 5 {
			return "time"
		}
	}
	return ""
}

// fields reads the declared fields; taskState is the task kind's state
// field, which may not be declared as a field on task pages.
func (l *loader) fields(v *yaml.Node, taskState string) {
	s := l.s
	l.each(v, "fields", nil, true, func(name string, k, decl *yaml.Node) {
		f := &Field{Name: name, Type: "text", Line: k.Line}
		out := "field '" + name + "' is left out"
		bad := false
		drop := func(code string, line int, args ...any) {
			l.add(line, code, args...)
			bad = true
		}
		if !fieldNameOK(name) {
			drop("field-name", k.Line, name)
		}
		typed := false
		keys, types, listLine, seriesLine := fieldKeys3, fieldTypes3, 0, 0
		if written(decl) && l.mapping(decl, "fields."+name, out) {
			l.each(decl, "fields."+name, keys, false, func(key string, kk, val *yaml.Node) {
				at := "fields." + name + "." + key
				switch key {
				case "list":
					t, ok := l.text(val, at, out)
					switch {
					case !ok:
						bad = true
					case !reListFile.MatchString(t):
						drop("field-list-file", val.Line, name, t)
					default:
						f.List, listLine = t, val.Line
					}
				case "series":
					if sr, ok := l.series(val, at, name, out); ok {
						f.Series, seriesLine = sr, val.Line
					} else {
						bad = true
					}
				case "type":
					if t, ok := l.choice(val, at, types, out); ok {
						f.Type, typed = t, true
					} else {
						bad, typed = true, true
					}
				case "many", "required":
					t, ok := l.choice(val, at, truthValues, out)
					if !ok {
						bad = true
					} else if key == "many" {
						f.Many = t == "true"
					} else {
						f.Required = t == "true"
					}
				case "kinds":
					items, ok := l.list(val, at, out)
					if !ok {
						bad = true
						return
					}
					if len(items) == 0 {
						drop("empty", val.Line, at, "the kinds it is allowed on, or leave kinds out for every kind", out)
						return
					}
					f.Kinds = []string{}
					for _, it := range items {
						if !contains(recordKinds3, it.Value) && it.Value != "task" && !l.declared[it.Value] {
							drop("field-kind", it.Line, name, it.Value, fixed("a record kind, task or a kind declared under kinds"))
							return
						}
						f.Kinds = append(f.Kinds, it.Value)
					}
				case "pending":
					if t, ok := l.text(val, at, out); ok {
						f.Pending = &t
					} else {
						bad = true
					}
				case "min", "max":
					t, ok := l.text(val, at, out)
					switch {
					case !ok:
						bad = true
					case !reFieldNumber.MatchString(t):
						drop("value", val.Line, at, t, "a number", "digits, with an optional minus sign and decimal part", out)
					case key == "min":
						f.Min = t
					default:
						f.Max = t
					}
				}
			})
		} else if written(decl) {
			bad = true
		}
		if bad {
			s.LeftOut[name] = true
			return
		}
		// The rules that look at the declaration as a whole.
		line := k.Line
		switch {
		case f.Type != "number" && (f.Min != "" || f.Max != ""):
			which := "min"
			if f.Min == "" {
				which = "max"
			}
			drop("field-range", line, name, which, f.Type)
		case f.Min != "" && f.Max != "" && numberLess(f.Max, f.Min):
			drop("field-min-max", line, name)
		case f.Pending != nil && valueOfType(f.Type, *f.Pending) != "":
			drop("field-pending", line, name, *f.Pending, f.Type)
		case f.List != "" && f.Type != "list":
			drop("field-list-type", listLine, name, f.Type)
		case f.List != "" && f.List == l.s.Levels[0]+".md":
			drop("field-list-tree", listLine, name, f.List)
		case f.Type == "list" && f.List == "" && strings.ContainsAny(name, `/\`):
			drop("field-file", line, name)
		case f.Series != nil && f.Type != "serial":
			drop("field-series-type", seriesLine, name, f.Type)
		case f.Type == "serial" && f.Series == nil:
			drop("field-no-series", line, name)
		case f.Type == "serial" && (f.Many || f.Pending != nil):
			which := "many"
			if !f.Many {
				which = "pending"
			}
			drop("field-serial-key", line, name, which)
		case f.Type == "serial" && l.serial != "":
			drop("field-serial-twice", line, name, l.serial)
		case f.Type == "list" && s.Lists == "":
			drop("field-no-lists", line, name)
		case contains(s.Levels, name):
			// find --by takes a level or a field, and a list field named like the
			// top level would also share the tree's file.
			drop("field-level", line, name)
		case name == taskState && (f.Kinds == nil || contains(f.Kinds, "task")):
			drop("field-state", line, name, fixed("task kind's"))
		default:
			if own := l.ownOn(f); own != "" {
				if f.Kinds == nil {
					drop("field-own-all", line, name)
				} else {
					drop("field-own-key", line, name, own)
				}
			}
		}
		if bad {
			s.LeftOut[name] = true
			return
		}
		if !typed {
			f.NoType = true
			l.add(line, "field-no-type", name)
		}
		if f.Type == "serial" {
			l.serial = name
		}
		if name == reviewField && f.Type != "date" {
			// read as a review date only as a date field: a warning, no problem
			s.Warnings = append(s.Warnings, newProblem(settingsFile, line, "field-review-type", name, f.Type))
		}
		s.Fields = append(s.Fields, f)
	})
}

// numberLess compares two numbers written in the form reFieldNumber accepts.
func numberLess(a, b string) bool {
	x, _ := strconv.ParseFloat(a, 64)
	y, _ := strconv.ParseFloat(b, 64)
	return x < y
}

// ownOn names a kind on which the field's name is TopicTree's own key and the
// field would apply: a kind its declaration names, or, for a field allowed on
// every kind, "every kind" when no kind is left for it.
func (l *loader) ownOn(f *Field) string {
	own := func(kind string) bool {
		if keys, ok := kindKeys[kind]; ok {
			return contains(recordKeys, f.Name) || contains(keys, f.Name)
		}
		if kind == "task" && f.Name == "parent" {
			return true // TopicTree's own link on task pages
		}
		return contains(pageKeys, f.Name) || (kind == "task" && contains(todoPageKeys, f.Name))
	}
	if f.Kinds != nil {
		for _, k := range f.Kinds {
			if own(k) {
				return k
			}
		}
		return ""
	}
	all := append(append([]string{}, recordKinds3...), "task", "a page kind") // any page kind: the keys every page carries
	for _, k := range all {
		if !own(k) {
			return ""
		}
	}
	return "every kind"
}

// holders lists the {names} in a template; ok is false when a brace has no partner.
func holders(t string) (names []string, ok bool) {
	for {
		i := strings.IndexAny(t, "{}")
		if i < 0 {
			return names, true
		}
		if t[i] == '}' {
			return names, false
		}
		j := strings.IndexAny(t[i+1:], "{}")
		if j < 0 || t[i+1+j] == '{' {
			return names, false
		}
		names = append(names, t[i+1:i+1+j])
		t = t[i+2+j:]
	}
}

func (l *loader) kinds(v *yaml.Node) {
	s := l.s
	l.each(v, "kinds", nil, true, func(name string, k, decl *yaml.Node) {
		pk := &PageKind{Name: name, ID: "frontmatter", Topic: "optional", Line: k.Line}
		out := "kind '" + name + "' is left out"
		bad := false
		drop := func(code string, line int, args ...any) {
			if !bad { // one problem per kind is enough to repair it
				l.add(line, code, args...)
			}
			bad = true
		}
		task := name == "task"
		switch {
		case contains(folderKinds3, name) && !task:
			drop("kind-folder-keys", k.Line, name)
			return
		case contains(reservedKinds3, name) && !task:
			drop("kind-reserved", k.Line, name)
			return
		case !reSlug.MatchString(name):
			drop("kind-name", k.Line, name)
			return
		}
		l.kindAt[name] = k.Line
		if contains(warnedKinds3, name) {
			// accepted with a warning, which is no problem
			s.Warnings = append(s.Warnings, newProblem(settingsFile, k.Line, "kind-warned", name))
		}
		if task {
			l.taskLine = k.Line
			pk.Builtin = true
			defer func() {
				l.task, l.taskBad = pk, bad
			}()
		}
		if !written(decl) {
			// a kind with no keys at all: one without a folder, or one whose
			// folder and pattern are checked once the paths are read
			if !task {
				s.Kinds = append(s.Kinds, pk)
			}
			return
		}
		if !l.mapping(decl, "kinds."+name, out) {
			bad = true // the kind is left out, as the problem says
			return
		}
		idLine := k.Line
		// template checks a line template's placeholders.
		template := func(t string, line int) {
			hs, ok := holders(t)
			if !ok {
				drop("kind-braces", line, name, "entries")
				return
			}
			for _, h := range hs {
				if contains(lineHolders, h) {
					continue
				}
				f := s.Field(h)
				switch {
				case f == nil && s.LeftOut[h]:
					drop("kind-field-out", line, name, h)
				case f == nil:
					drop("kind-line-field", line, name, h)
				case f.Many:
					drop("kind-line-many", line, name, h)
				case f.Kinds != nil && !contains(f.Kinds, name):
					drop("kind-field-kinds", line, name, "entries", h)
				}
			}
		}
		headings := func(val *yaml.Node, key string) []string {
			items, ok := l.list(val, "kinds."+name+"."+key, out)
			if !ok {
				bad = true
				return nil
			}
			var hs []string
			for _, it := range items {
				if !reHeading.MatchString(it.Value) {
					drop("kind-heading", it.Line, name, key, it.Value)
					return nil
				}
				hs = append(hs, it.Value)
			}
			return hs
		}
		valid := pageKindKeys
		if task {
			valid = taskKindKeys3
		}
		l.each(decl, "kinds."+name, valid, false, func(key string, kk, val *yaml.Node) {
			at := "kinds." + name + "." + key
			switch key {
			case "state":
				// the task kind's state field; its name was read before the
				// fields, and is checked here
				t, ok := l.text(val, at, out)
				switch {
				case !ok:
					bad = true
				case !fieldNameOK(t):
					drop("task-state-name", val.Line, t)
				case contains(pageKeys, t) || contains(todoPageKeys, t) || t == "parent":
					drop("task-state-key", val.Line, t)
				default:
					pk.State = t
				}
			case "path", "template":
				t, ok := l.text(val, at, out)
				if !ok {
					bad = true
					return
				}
				if key == "template" {
					if !insidePath(t) {
						drop("kind-path", val.Line, name, key, t)
					}
					pk.Template = t
					return
				}
				hs, balanced := holders(t)
				switch {
				case !balanced:
					drop("kind-braces", val.Line, name, key)
				case !insidePath(t):
					drop("kind-pattern", val.Line, name, t) // relative to the kind's folder
				case !strings.HasSuffix(t, ".md") || hiddenPath(t):
					drop("kind-path-md", val.Line, name, t) // the pages read are Markdown files outside hidden folders
				}
				for _, h := range hs {
					if contains(pathHolders, h) {
						continue
					}
					// format 3: a path may take the serial field's value, as written,
					// on a kind the field is allowed on
					if f := s.Field(h); f != nil && f.Type == "serial" && (f.Kinds == nil || contains(f.Kinds, name)) {
						continue
					}
					use := "{yyyy}, {mm}, {dd}, {date} or {title}"
					if l.serial != "" {
						use = "{yyyy}, {mm}, {dd}, {date}, {title} or {" + l.serial + "}, where field '" + l.serial + "' is allowed"
					}
					drop("kind-placeholder", val.Line, name, h, fixed(use))
				}
				pk.Path = t
			case "kind_value":
				t, ok := l.text(val, at, "the kind's own name is used")
				switch {
				case !ok:
				case t == "":
					l.add(val.Line, "empty", at, "the value of kind_key that marks the kind's pages, or leave kind_value out", "the kind's own name is used")
				default:
					pk.KindValue, pk.ValueLine = t, val.Line
				}
			case "id":
				if t, ok := l.choice(val, at, idSources, out); ok {
					pk.ID, idLine = t, val.Line
				} else {
					bad = true
				}
			case "topic":
				if t, ok := l.choice(val, at, topicRoles, out); ok {
					pk.Topic = t
				} else {
					bad = true
				}
			case "date":
				t, ok := l.text(val, at, out)
				if !ok {
					bad = true
					return
				}
				f := s.Field(t)
				switch {
				case f == nil && s.LeftOut[t]:
					drop("kind-field-out", val.Line, name, t)
				case f == nil || f.Type != "date":
					drop("kind-date-field", val.Line, name, t)
				case f.Many:
					drop("kind-date-many", val.Line, name, t)
				case f.Kinds != nil && !contains(f.Kinds, name):
					drop("kind-field-kinds", val.Line, name, "date", t)
				}
				pk.DateField = t
			case "entries":
				if val.Kind != yaml.SequenceNode {
					l.add(l.keyLine, "shape", at, "a list", shapeOf(val), "write one - start: line per entry section", out)
					bad = true
					return
				}
				for _, item := range val.Content {
					if !l.forms(item) || !l.mapping(item, "an entry of "+at, out) {
						bad = true
						return
					}
					var e EntrySection
					startLine := item.Line
					l.each(item, at, entryKeys, false, func(ek string, _, ev *yaml.Node) {
						t, ok := l.text(ev, at+"."+ek, out)
						if !ok {
							bad = true
							return
						}
						template(t, ev.Line)
						switch ek {
						case "start":
							e.Start, startLine = t, ev.Line
						case "upper":
							e.Upper = t
						default:
							e.Lower = t
						}
					})
					if e.Start == "" && !bad {
						drop("kind-no-start", item.Line, name)
					}
					// A task's entries are told apart by their date:
					// without one every entry takes the page's date, and an equal
					// entry written on another day would be "already".
					if task && e.Start != "" && !uses(e.Start, "date") {
						drop("task-entry-date", startLine, e.Start)
					}
					// The mark of an entry written after a task's close stands at the
					// start of its title.
					if task && e.Start != "" && uses(e.Start, "date") && !uses(e.Start, "title") {
						drop("task-entry-title", startLine, e.Start)
					}
					pk.Entries = append(pk.Entries, e)
				}
			case "checkboxes":
				pk.Checkboxes = headings(val, key)
			case "protected":
				pk.Protected = headings(val, key)
			}
		})
		// the folder, the pattern and the date id are checked once the paths
		// are read (folders3)
		pk.idLine = idLine
		if !bad && !task {
			s.Kinds = append(s.Kinds, pk)
		}
	})
}

// kindValues checks the values that mark each kind's pages. Without a
// kind_key no value is read; with one, two kinds may not share a value,
// written or by default, and the later of the two is left out.
func (l *loader) kindValues(keyWritten bool) {
	s := l.s
	if !keyWritten {
		for _, k := range s.Kinds {
			if k.KindValue != "" {
				l.add(k.ValueLine, "kind-value-no-key", k.Name)
				k.KindValue = ""
			}
		}
		return
	}
	var kept []*PageKind
	first := map[string]*PageKind{}
	for _, k := range s.Kinds {
		v := k.Value()
		if f := first[v]; f != nil {
			if k.KindValue != "" {
				l.add(k.ValueLine, "kind-value-twice", k.Name, v, f.Name)
			} else {
				l.add(k.Line, "kind-name-value", k.Name, f.Name)
			}
			continue
		}
		first[v] = k
		kept = append(kept, k)
	}
	s.Kinds = kept
}

// kindKey reads the frontmatter key whose value gives a page's kind. It may
// not be a key TopicTree keeps on a page, the task kind's state field or a
// declared field, since each of those holds something else.
func (l *loader) kindKey(v *yaml.Node) {
	s := l.s
	// what holds without a kind key: a page's kind comes from its folder
	until, which := fixed("a page's kind comes from its folder alone"), fixed("task kind's")
	t, ok := l.text(v, "kind_key", string(until))
	if !ok {
		return
	}
	switch {
	case !fieldNameOK(t):
		l.add(v.Line, "kind-key-name", t, until)
	case contains(pageKeys, t) || contains(todoPageKeys, t):
		l.add(v.Line, "kind-key-own", t, until)
	case s.TodoKind != "" && t == s.TodoState:
		l.add(v.Line, "kind-key-state", t, until, which)
	case s.Field(t) != nil || s.LeftOut[t]:
		l.add(v.Line, "kind-key-field", t, until)
	default:
		s.KindKey = t
	}
}
