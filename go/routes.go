package main

import (
	"fmt"
	"os"
	"sort"
	"strings"
)

// Routes, and who a commit is from.
//
// A path's route comes from the deepest paths entry that covers it, else from
// the store's default_route; a TopicTree path that neither covers goes to
// main, and the store's own files are then not routed at all. A change of
// topictree.yaml, the commands file or a list file is asked unless its route
// is stricter; an excluded path is refused unless its entry names a route; a delete, a rename
// and a move also take the route in operations; the body of a file in an
// archive folder is frozen. The strictest applies: refused, then pr, then
// ask, then main.
//
// The user's own commits pass all of it. An agent's commit, TopicTree's own
// included, is held: main passes; what needs the user's confirmation is made
// through topictree as a proposal, and passes on a worktree's branch, where
// the user's merge of the pull request confirms it; pr and refused refuse.

var routeRank = map[string]int{"": 0, "main": 1, "ask": 2, "pr": 3, "refused": 4}

// pathRule is the paths entries that cover a path, or nil: each key comes
// from the deepest entry that writes it, and the rule given is those
// keys together (rules3).
func (s *Settings) pathRule(p string) *PathRule {
	return s.rules3(p).rule()
}

// archived says whether a path lies in an archive folder: a folder set
// write: frozen.
func (s *Settings) archived(p string) bool {
	m, _ := s.mode3(p)
	return m == "frozen"
}

// listPath says whether a path is a file of the lists folder.
func (s *Settings) listPath(p string) bool { return inFolder(p, s.Lists) }

// pathRoute gives a path's route by one side's settings and what gives it:
// "route" (an entry or the default), "excluded", or one of the built-in asks.
// own says that the path is one of TopicTree's.
func (s *Settings) pathRoute(p string, own bool) (route, kind string) {
	r := s.pathRule(p)
	switch {
	case r != nil && (r.Closed || (r.Kind == "excluded" && r.Route == "")):
		return "refused", "excluded"
	case r != nil && r.Route != "":
		route = r.Route
	case s.Default != "":
		route = s.Default
	case own || r != nil:
		route = "main"
	}
	kind = "route"
	if routeRank[route] < routeRank["ask"] {
		switch {
		case p == settingsFile:
			return "ask", "settings"
		case s.Rules != "" && p == s.Rules:
			return "ask", "rules"
		case p == s.CommandsPath():
			return "ask", "commands"
		case s.listPath(p):
			return "ask", "list"
		}
	}
	return route, kind
}

// fileOp is one file's part in a change, as the routes look at it. A command
// of TopicTree's states its own operation; for a hand commit a rename or a
// move is a deleted and an added path with the same normalized content.
type fileOp struct {
	path     string
	to       string // where a renamed or moved file goes
	op       string // add, change, delete, rename or move
	old, new []byte // the file before and after; nil where it is absent
	free     bool   // operations does not hold it
	record   bool   // a record this write makes
	label    string // a new record: its kind and keys, as a proposal's text names it
	body     string // a new record: its text
	exec     bool   // the file is committed as an executable file
	// vary maps a line the write makes to the line a proposal's text shows in its
	// place: what the time of the confirmation decides (a new page's id, the
	// minute the clock gives an entry) is named there, not written.
	vary map[string]string
}

// shows is a new line as a proposal's text shows it.
func (o fileOp) shows(l string) string {
	if v, ok := o.vary[l]; ok {
		return v
	}
	return l
}

// execNote says, beside a file's name, that it is committed as an executable
// file.
func (o fileOp) execNote() string {
	if o.exec && o.new != nil {
		return " (an executable file)"
	}
	return ""
}

// show is how a change's line names the file.
func (o fileOp) show() string {
	if o.to != "" {
		return o.path + " -> " + o.to
	}
	return o.path
}

// held is why a file's change does not go straight to the configured branch.
type held struct {
	op    fileOp
	class string // ask, pr or refused
	kind  string // route, excluded, settings, rules, commands, list, operations, archive, archive-delete, append or append-delete
	at    string // the path whose route decides
	f3    bool   // the settings that hold it are format 3's, which say frozen for archive
}

var opWord = map[string]string{"delete": "deleting", "rename": "renaming", "move": "moving"}

// reason says what holds the change, as a refusal's sentence begins.
func (h *held) reason() string {
	switch h.kind {
	case "excluded":
		return "the path is excluded in " + settingsFile + ", and an excluded path is refused unless its entry names a route"
	case "settings":
		return "a change of the settings needs the user's confirmation"
	case "rules":
		return "a change of the store's rules for assistants needs the user's confirmation"
	case "commands":
		return "a change of the store's commands file needs the user's confirmation"
	case "list":
		return "a change of a list file needs the user's confirmation"
	case "operations":
		return opWord[h.op.op] + " a file takes the route of operations." + h.op.op + ", " + h.class
	case "archive", "archive-delete":
		folder := "an archive folder"
		if h.f3 {
			folder = "a frozen folder (write: frozen)"
		}
		if h.kind == "archive-delete" {
			return "the file lies in " + folder + ", where a file's body is frozen, and deleting it takes its body away"
		}
		return "the file lies in " + folder + ", where a file's body is frozen, and this change touches its body"
	case "append":
		return "the file lies in an append folder (write: append), where a file's body only grows at its end, and this change touches earlier text"
	case "append-delete":
		return "the file lies in an append folder (write: append), where a file's body only grows at its end, and deleting it takes its body away"
	}
	if h.op.to != "" {
		return "the route of " + h.at + " is " + h.class
	}
	return "the route of this path is " + h.class
}

// why is the same in a proposal's words: what makes it need a confirmation.
func (h *held) why() string {
	switch h.kind {
	case "settings":
		return h.op.path + " is the store's settings"
	case "rules":
		return h.op.path + " holds the store's rules for assistants"
	case "commands":
		return h.op.path + " holds the store's commands"
	case "list":
		return h.op.path + " is a list file"
	case "operations":
		if h.op.to != "" {
			return opWord[h.op.op] + " " + h.op.path + " to " + h.op.to + " takes the route of operations." + h.op.op + ", " + h.class
		}
		return opWord[h.op.op] + " " + h.op.path + " takes the route of operations." + h.op.op + ", " + h.class
	case "archive":
		return "the change touches the frozen body of " + h.op.path
	case "archive-delete":
		if h.f3 {
			return "deleting " + h.op.path + " takes a frozen body away"
		}
		return "deleting " + h.op.path + " takes an archived body away"
	case "append":
		return "the change touches earlier text of " + h.op.path + ", in an append folder (write: append)"
	case "append-delete":
		return "deleting " + h.op.path + " takes away the body of a file in an append folder (write: append)"
	}
	return "the route of " + h.at + " is " + h.class
}

// short names the change in the list a branch's check prints.
func (h *held) short() string {
	switch h.kind {
	case "settings":
		return h.op.show() + ": the settings"
	case "rules":
		return h.op.show() + ": the store's rules"
	case "commands":
		return h.op.show() + ": the store's commands file"
	case "list":
		return h.op.show() + ": a list file"
	case "operations":
		done := map[string]string{"delete": "deleted", "rename": "renamed", "move": "moved"}[h.op.op]
		return h.op.show() + ": " + done + " (operations." + h.op.op + ": " + h.class + ")"
	case "archive", "archive-delete":
		if h.f3 {
			return h.op.show() + ": the body of a frozen file"
		}
		return h.op.show() + ": the body of an archived file"
	case "append", "append-delete":
		return h.op.show() + ": earlier text of a file in an append folder"
	}
	return h.op.show() + ": route " + h.class
}

const worktreeWay = "make the change in a worktree (topictree worktree add <name>), where the user's merge of the pull request confirms it"

// commitRefusal is why an agent's plain commit of the change is refused on
// the configured branch, with the way that does take it.
func (h *held) commitRefusal(branch string) string {
	lead := h.op.show() + ": " + h.reason()
	switch h.class {
	case "refused":
		if h.kind == "operations" {
			return lead + ": only the user makes such a change"
		}
		return lead + ": only the user changes it"
	case "pr":
		what := "a change there"
		if h.kind == "operations" {
			what = "such a change"
		}
		return lead + ": " + what + " goes through a pull request; make it in a worktree (topictree worktree add <name>, then topictree pr create <name>)"
	}
	plain := "a plain commit on " + branch + " carries no confirmation of the user's"
	if h.f3 { // format 3: checkin keeps such a change for the user's confirmation
		paths := []string{h.op.path}
		if h.op.to != "" {
			paths = append(paths, h.op.to) // a rename or a move: both paths
		}
		switch h.kind {
		case "archive", "archive-delete", "append", "append-delete":
			return lead + "; " + plainCommit3(branch, paths...)
		default: // a settings or list file's change, an ask route, operations
			return lead + ", and " + plainCommit3(branch, paths...)
		}
	}
	switch h.kind {
	case "settings":
		return lead + ", and a plain commit on " + branch + " carries none; " + worktreeWay
	case "list":
		return lead + ", and a plain commit on " + branch + " carries none; topictree value add <list file> <value> proposes a new value, the tree's list among them, and any other change is made in a worktree (topictree worktree add <name>), where the user's merge of the pull request confirms it"
	case "archive", "archive-delete":
		return lead + "; " + plain + "; " + worktreeWay
	}
	return lead + ", and " + plain + "; " + worktreeWay
}

// writeRefusal is why a write of TopicTree's own is refused: a refused route,
// and a pr route for every write but topictree checkin, which takes a branch of
// its own there.
func (h *held) writeRefusal() string {
	lead := h.op.show() + ": " + h.reason()
	if h.class == "refused" {
		if h.kind == "operations" {
			return lead + ": only the user makes such a change. Nothing written."
		}
		return lead + ": only the user changes it. Nothing written."
	}
	return lead + ", and only topictree checkin makes a pull-request branch of its own: make the change in a worktree (topictree worktree add <name>) and open the pull request with topictree pr create <name>. Nothing written."
}

// routing holds what a change's routes are read from: the settings on both
// sides of it, the stricter of which applies (a commit that changes
// topictree.yaml is held by what stood before it and by what it writes), and
// which paths are TopicTree's.
type routing struct {
	sides []*Settings
	own   func(p string) bool
}

// usable says whether routes can be read from settings at all.
func routable(s *Settings) bool {
	return s != nil && !s.Missing && s.NotPlain == "" && !s.Broken && s.NewerFormat == "" && !s.NotFormat3
}

// holds says what holds one file's change, or nil when it goes straight to
// the configured branch (a main route, or no route at all).
func (rt *routing) holds(o fileOp) *held {
	var best *held
	take := func(h held) {
		if routeRank[h.class] >= routeRank["ask"] && (best == nil || routeRank[h.class] > routeRank[best.class]) {
			h.op = o
			best = &h
		}
	}
	paths := []string{o.path}
	if o.to != "" {
		paths = append(paths, o.to)
	}
	for _, p := range paths {
		for _, s := range rt.sides {
			route, kind := s.pathRoute(p, rt.own(p))
			take(held{class: route, kind: kind, at: p, f3: true})
		}
	}
	for _, s := range rt.sides {
		f3 := true
		if s.appended(o.path) {
			switch {
			case o.op == "delete":
				take(held{class: "ask", kind: "append-delete", at: o.path, f3: f3})
			case o.op == "change" && !appendsOnly(o.path, o.old, o.new):
				take(held{class: "ask", kind: "append", at: o.path, f3: f3})
			}
		}
		if !s.archived(o.path) {
			continue
		}
		switch {
		case o.op == "delete":
			take(held{class: "ask", kind: "archive-delete", at: o.path, f3: f3})
		case o.op == "change" && archiveBody(o.path, o.old) != archiveBody(o.path, o.new):
			take(held{class: "ask", kind: "archive", at: o.path, f3: f3})
		}
	}
	if (o.op == "delete" || o.op == "rename" || o.op == "move") && !o.free {
		for _, s := range rt.sides {
			take(held{class: s.Operations[o.op], kind: "operations", at: o.path, f3: true})
		}
	}
	return best
}

// strictest gives the change that decides a write of several files: refused,
// then pr, then ask; nil when every file goes straight in.
func (rt *routing) strictest(ops []fileOp) *held {
	var best *held
	for _, o := range ops {
		if h := rt.holds(o); h != nil && (best == nil || routeRank[h.class] > routeRank[best.class]) {
			best = h
		}
	}
	return best
}

// archiveBody is the frozen part of a file in an archive folder: what
// follows its frontmatter, or the whole of a file without frontmatter or one
// that is not Markdown; normalized, so that normalizing changes no body.
func archiveBody(path string, b []byte) string {
	if b == nil {
		return ""
	}
	if !textFile(b) {
		return string(b)
	}
	text := normalizeText(b)
	if !strings.HasSuffix(path, ".md") {
		return text
	}
	lines := strings.Split(text, "\n")
	if _, body, closed, has := frontmatterLines(lines); has && closed {
		return strings.Join(lines[body:], "\n")
	}
	return text
}

// pageKindsOf gives the page kinds a file belongs to by one side's settings:
// its folder's kind, else, where the store has a kind key, the kind
// its key names.
func pageKindsOf(p string, s *Settings, b []byte) []*PageKind {
	if len(s.Kinds) == 0 || !pageCandidate(p, s) {
		return nil
	}
	if k := kindAt(p, s); k != nil {
		return []*PageKind{k}
	}
	if s.KindKey == "" || b == nil || len(b) > maxPageSize {
		return nil
	}
	if v, plain := kindValueOf(p, normalizeText(b), s.KindKey); plain {
		if k := s.kindByValue(v); k != nil {
			return []*PageKind{k}
		}
	}
	return nil
}

// sectionTexts gives the text under each heading line named: from the heading
// to the next heading of the same or a higher level, code blocks not read as
// headings. A heading that stands several times gives its sections joined.
func sectionTexts(text string, headings []string) map[string]string {
	out := map[string]string{}
	level := func(l string) int {
		n := 0
		for n < len(l) && l[n] == '#' {
			n++
		}
		if n == 0 || n > 6 || n >= len(l) || l[n] != ' ' {
			return 0
		}
		return n
	}
	var open fence
	cur, curLevel := "", 0
	for _, l := range strings.Split(text, "\n") {
		code, next := fenceStep(l, open)
		open = next
		if !code {
			if n := level(l); n > 0 {
				t := strings.TrimRight(l, " \t")
				switch {
				case contains(headings, t):
					cur, curLevel = t, n
					out[cur] += "\x00"
					continue
				case cur != "" && n <= curLevel:
					cur = ""
				}
			}
		}
		if cur != "" {
			out[cur] += l + "\n"
		}
	}
	return out
}

// protectedChange names the protected section a change of a page touches, or
// "" when it touches none. A new file changes no section; the headings are
// those of the file's kinds on either side.
func (rt *routing) protectedChange(o fileOp) string {
	if o.op != "change" || o.old == nil || o.new == nil {
		return ""
	}
	var headings []string
	for i, s := range rt.sides {
		b := o.old
		if i > 0 {
			b = o.new
		}
		for _, k := range pageKindsOf(o.path, s, b) {
			for _, h := range k.Protected {
				if !contains(headings, h) {
					headings = append(headings, h)
				}
			}
		}
	}
	if len(headings) == 0 {
		return ""
	}
	sort.Strings(headings)
	before := sectionTexts(normalizeText(o.old), headings)
	after := sectionTexts(normalizeText(o.new), headings)
	for _, h := range headings {
		if before[h] != after[h] {
			return h
		}
	}
	return ""
}

// ---- who a commit is from

// agentVars are the variables an agent's shell carries.
var agentVars = []string{"CLAUDECODE", "CLAUDE_CODE_ENTRYPOINT", "AI_AGENT"}

// agentShell recognizes an agent's shell and an inherited agent identity.
func agentShell() bool {
	if os.Getenv(commandByVar) == "agent" {
		return true
	}
	for _, v := range agentVars {
		if os.Getenv(v) != "" {
			return true
		}
	}
	return false
}

// The variables TopicTree's own commit call carries for its hook: that the
// commit is TopicTree's, and that the user confirmed the write.
// Neither is a security boundary.
const (
	ownCommitVar = "TOPICTREE_OWN_COMMIT"
	confirmedVar = "TOPICTREE_CONFIRMED"
)

// pushCheckedVar is what TopicTree's own push tells its pre-push hook: the
// range <remote head>..<head> its check before the push passed, which
// the hook then does not check a second time. No security boundary
// either: a push made by hand carries none, and its range is checked.
const pushCheckedVar = "TOPICTREE_PUSH_CHECKED"

// commitCheckedVar is what a write tells the pre-commit hook of its own
// commit: <HEAD>:<the tree staged>, a change whose problems the write
// compared already, which the hook then does not compare a second time. No security boundary either: the check before the push
// compares what the commits bring to the remote.
const commitCheckedVar = "TOPICTREE_COMMIT_CHECKED"

// checkedFrom is the HEAD a write read and checked its change against; its
// commit on that HEAD tells the hook so (commitCheckedVar).
var checkedFrom string

// inOwners says whether an e-mail is one of the owners on every side given;
// an e-mail at the assistants' domain never is.
func inOwners(mail string, sides []*Settings) bool {
	if mail == "" || len(sides) == 0 || atAssistantDomain(mail) {
		return false
	}
	for _, s := range sides {
		found := false
		for _, o := range s.Owners {
			found = found || strings.EqualFold(o, mail)
		}
		if !found {
			return false
		}
	}
	return true
}

// mailOf reads the e-mail out of an identity line, "Name <mail> date".
func mailOf(ident string) string {
	i := strings.Index(ident, "<")
	j := strings.Index(ident, ">")
	if i < 0 || j < i {
		return ""
	}
	return ident[i+1 : j]
}

// whoLine is what check --staged says of whose commit it checked.
func whoLine(user, shell bool, mail string) string {
	switch {
	case shell:
		return "Checked as an agent's commit: this shell is an agent's."
	case user:
		return fmt.Sprintf("Checked as the user's commit: the author, %s, is in owners, and this shell is not an agent's.", mail)
	case mail == "":
		return "Checked as an agent's commit: git names no author here."
	}
	return fmt.Sprintf("Checked as an agent's commit: the author, %s, is not in owners.", mail)
}

// pairOps turns a commit's changed files into the operations the routes look
// at: a deleted and an added path with the same normalized content are a
// rename (in one folder) or a move; anything else is an add, a change or a
// delete. Content is read only where a delete could pair with an add.
func pairOps(changes []nameStatus, before, after source) []fileOp {
	var ops []fileOp
	var dels, adds []nameStatus
	for _, e := range changes {
		switch e.status {
		case "D":
			dels = append(dels, e)
		case "A":
			adds = append(adds, e)
		}
	}
	paired := map[string]string{} // deleted path -> added path
	used := map[string]bool{}
	if len(dels) > 0 && len(adds) > 0 {
		norm := func(from source, p string) (string, bool) {
			b, err := from.bytes(p)
			if err != nil {
				return "", false
			}
			if !textFile(b) {
				return string(b), true
			}
			return normalizeText(b), true
		}
		for _, d := range dels {
			old, ok := norm(before, d.path)
			if !ok {
				continue
			}
			for _, a := range adds {
				if used[a.path] {
					continue
				}
				if cur, ok := norm(after, a.path); ok && cur == old {
					paired[d.path], used[a.path] = a.path, true
					break
				}
			}
		}
	}
	read := func(from source, p string) []byte {
		b, err := from.bytes(p)
		if err != nil {
			return nil
		}
		return b
	}
	for _, e := range changes {
		switch {
		case e.status == "D" && paired[e.path] != "":
			to := paired[e.path]
			op := "move"
			if dirOf(e.path) == dirOf(to) {
				op = "rename"
			}
			ops = append(ops, fileOp{path: e.path, to: to, op: op, old: read(before, e.path), new: read(after, to)})
		case e.status == "D":
			ops = append(ops, fileOp{path: e.path, op: "delete", old: read(before, e.path)})
		case e.status == "A" && used[e.path]:
		case e.status == "A":
			ops = append(ops, fileOp{path: e.path, op: "add", new: read(after, e.path)})
		default:
			ops = append(ops, fileOp{path: e.path, op: "change", old: read(before, e.path), new: read(after, e.path)})
		}
	}
	return ops
}

func dirOf(p string) string {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[:i]
	}
	return ""
}

// protectedTexts gives the text a file holds under the protected headings of
// its kinds, on either side's settings; nil when it holds none.
func (rt *routing) protectedTexts(p string, b []byte) map[string]string {
	if b == nil {
		return nil
	}
	var headings []string
	for _, s := range rt.sides {
		for _, k := range pageKindsOf(p, s, b) {
			for _, h := range k.Protected {
				if !contains(headings, h) {
					headings = append(headings, h)
				}
			}
		}
	}
	if len(headings) == 0 {
		return nil
	}
	out := map[string]string{}
	for h, t := range sectionTexts(normalizeText(b), headings) {
		if strings.TrimSpace(strings.ReplaceAll(t, "\x00", "")) != "" {
			out[h] = t
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// protectedReplaced finds the added files that take a deleted file's place
// with another text in a protected section: a page renamed or moved and
// changed in one step, or deleted and added again, which a file-by-file
// comparison reads as a deletion and a new file. A change that deletes no
// such page adds new pages freely. It maps each such added path to the
// heading.
func (rt *routing) protectedReplaced(ops []fileOp) map[string]string {
	var gone []map[string]string
	for _, o := range ops {
		if o.op == "delete" {
			if m := rt.protectedTexts(o.path, o.old); m != nil {
				gone = append(gone, m)
			}
		}
	}
	out := map[string]string{}
	if len(gone) == 0 {
		return out
	}
	same := func(a, b map[string]string) bool {
		if len(a) != len(b) {
			return false
		}
		for h, t := range a {
			if b[h] != t {
				return false
			}
		}
		return true
	}
	for _, o := range ops {
		if o.op != "add" {
			continue
		}
		m := rt.protectedTexts(o.path, o.new)
		if m == nil {
			continue
		}
		kept := false
		for _, g := range gone {
			kept = kept || same(g, m)
		}
		if !kept {
			var hs []string
			for h := range m {
				hs = append(hs, h)
			}
			sort.Strings(hs)
			out[o.path] = hs[0]
		}
	}
	return out
}

// confirms says what makes a file's change need the user's confirmation,
// whatever stricter route also holds it: what a branch's check names for the
// user's merge. nil when nothing does.
func (rt *routing) confirms(o fileOp) *held {
	var best *held
	take := func(h held) {
		if h.class == "ask" && best == nil {
			h.op = o
			best = &h
		}
	}
	for _, s := range rt.sides {
		f3 := true
		if s.appended(o.path) {
			switch {
			case o.op == "delete":
				take(held{class: "ask", kind: "append-delete", at: o.path, f3: f3})
			case o.op == "change" && !appendsOnly(o.path, o.old, o.new):
				take(held{class: "ask", kind: "append", at: o.path, f3: f3})
			}
		}
		if !s.archived(o.path) {
			continue
		}
		switch {
		case o.op == "delete":
			take(held{class: "ask", kind: "archive-delete", at: o.path, f3: f3})
		case o.op == "change" && archiveBody(o.path, o.old) != archiveBody(o.path, o.new):
			take(held{class: "ask", kind: "archive", at: o.path, f3: f3})
		}
	}
	paths := []string{o.path}
	if o.to != "" {
		paths = append(paths, o.to)
	}
	for _, p := range paths {
		for _, s := range rt.sides {
			route, kind := s.pathRoute(p, rt.own(p))
			take(held{class: route, kind: kind, at: p, f3: true})
		}
	}
	if (o.op == "delete" || o.op == "rename" || o.op == "move") && !o.free {
		for _, s := range rt.sides {
			take(held{class: s.Operations[o.op], kind: "operations", at: o.path, f3: true})
		}
	}
	return best
}
