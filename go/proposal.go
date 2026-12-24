package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/gob"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"topictree/internal/atomicfile"
)

// Proposals. A write of
// TopicTree's own whose change needs the user's confirmation writes nothing
// into the store: once its change is built and checked, it is kept as a
// proposal in the store folder's git folder, never pushed, and the command that
// confirms it is printed: topictree confirm <id> '<text>', whose text is
// TopicTree's own text of the change, so that the user's permission prompt
// shows what is committed (on a phone the prompt shows the command and
// nothing else). A proposal keeps the command that made it, with its options
// and its text, not the changed files: confirm and status <id> run that
// command again on the store as it is then, and the text the
// confirm call carries must be, word for word, the text of that result.
// A user-defined command keeps a typed launch record in the same folder.

// proposal is a kept write.
type proposal struct {
	id      string
	made    string   // when it was made, in the store's local time
	job     string   // the job that made it (TOPICTREE_JOB), kept for its commit
	session string   // the session that made it
	store   string   // the store it was made in, by its name ("" for a store without one)
	args    []string // the command, as topictree was given it
	text    string   // the text the command read
	paths   []string // what it would change, as it was when made (status lists it)
	base    string   // repair: the file as it stood, by git's name for its content; "-" for none
}

// What a call of topictree is doing with proposals: "" for an ordinary call,
// which keeps a write that needs the confirmation; confirm, which commits a
// kept one; dry, which builds a kept one again and writes nothing.
var (
	mode   string
	replay *proposal // the kept write being run again
	given  string    // confirm: the text the call carries
	phase  string    // of a kept write being run again: prepare, build, gate, commit
)

// call is the command this process runs, kept when its write becomes a
// proposal: its arguments, and the text it read.
var call struct {
	args []string
	text string
}

// gateNotes are the notes of the write that is at the gate: a write that is
// kept as a proposal prints them with it.
var gateNotes []string

var reProposalID = regexp.MustCompile(`^p[0-9a-f]{6,64}$`)

func (s *State) proposalDir() string { return s.tt("proposals") }

// proposalID names a kept write by its command and text, so that the same
// command proposed again is the same proposal.
func (s *State) proposalID(args []string, text string) string {
	h := sha256.New()
	for _, a := range args {
		io.WriteString(h, a+"\x00")
	}
	io.WriteString(h, "\x00"+text)
	sum := hex.EncodeToString(h.Sum(nil))
	for n := 6; n < len(sum); n += 2 {
		id := "p" + sum[:n]
		old := s.loadProposal(id)
		if old == nil || (old.text == text && strings.Join(old.args, "\x00") == strings.Join(args, "\x00")) {
			return id
		}
	}
	return "p" + sum
}

func (s *State) loadProposal(id string) *proposal {
	if !reProposalID.MatchString(id) {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(s.proposalDir(), id))
	if err != nil {
		return nil
	}
	return parseProposal(id, b)
}

func parseProposal(id string, b []byte) *proposal {
	p := &proposal{id: id}
	for _, l := range strings.Split(string(b), "\n") {
		k, v, _ := strings.Cut(l, " ")
		switch k {
		case "made":
			p.made = v
		case "job":
			p.job = v
		case "session":
			p.session = v
		case "store":
			p.store = v
		case "base":
			p.base = v
		case "path":
			p.paths = append(p.paths, v)
		case "arg":
			if a, err := strconv.Unquote(v); err == nil {
				p.args = append(p.args, a)
			}
		case "text":
			if t, err := strconv.Unquote(v); err == nil {
				p.text = t
			}
		}
	}
	if len(p.args) == 0 {
		return nil
	}
	return p
}

func (s *State) saveProposal(p *proposal) {
	var b strings.Builder
	b.WriteString("made " + p.made + "\n")
	if p.job != "" {
		b.WriteString("job " + p.job + "\n")
	}
	if p.session != "" {
		b.WriteString("session " + p.session + "\n")
	}
	if p.store != "" {
		b.WriteString("store " + p.store + "\n")
	}
	if p.base != "" {
		b.WriteString("base " + p.base + "\n")
	}
	for _, x := range p.paths {
		b.WriteString("path " + x + "\n")
	}
	for _, a := range p.args {
		b.WriteString("arg " + strconv.Quote(a) + "\n")
	}
	b.WriteString("text " + strconv.Quote(p.text) + "\n")
	if err := s.saveProposalFile(p.id, []byte(b.String()), 0o644); err != nil {
		die("cannot keep the proposal: %v. Nothing written.", err)
	}
}

func (s *State) saveCommandProposal(p *commandProposal) error {
	var b bytes.Buffer
	// Gob keeps argv strings byte for byte, including non-UTF-8 input.
	if err := gob.NewEncoder(&b).Encode(p); err != nil {
		return err
	}
	return s.saveProposalFile(p.ID, b.Bytes(), 0o600)
}

func (s *State) saveProposalFile(id string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(s.proposalDir(), 0o755); err != nil {
		return err
	}
	if err := atomicfile.Write(filepath.Join(s.proposalDir(), id), data, mode); err != nil {
		return err
	}
	facts.proposal = true
	return nil
}

func (s *State) dropProposal(id string) {
	if reProposalID.MatchString(id) {
		_ = os.Remove(filepath.Join(s.proposalDir(), id))
	}
}

type proposalSummary struct {
	id, made, job string
	paths, args   []string
	reason        string
	kept          []keptFile // a check-in: the files it holds (path and base only), from the store folder
}

// proposals lists the kept proposals of this store folder, oldest first.
func (s *State) proposals() []proposalSummary {
	ps, _ := s.readProposals()
	return ps
}

func (s *State) readProposals() ([]proposalSummary, error) {
	if s.gitDir == "" {
		return nil, nil
	}
	ents, err := readMetadataDir(s.proposalDir())
	var out []proposalSummary
	for _, e := range ents {
		id := e.Name()
		record := reProposalID.MatchString(id)
		if !record && !reCommandProposalID.MatchString(id) {
			continue
		}
		path := filepath.Join(s.proposalDir(), id)
		b, readErr := os.ReadFile(path)
		if readErr != nil {
			if err == nil {
				err = readErr
			}
			continue
		}
		if record {
			if p := parseProposal(id, b); p != nil {
				sum := proposalSummary{id: p.id, made: p.made, job: p.job, paths: p.paths, args: p.args}
				if p.args[0] == "checkin" {
					for _, k := range decodeKept(p.text) {
						sum.kept = append(sum.kept, keptFile{path: k.path, base: k.base})
					}
				}
				out = append(out, sum)
				continue
			}
		} else if p := parseCommandProposal(id, b); p != nil {
			out = append(out, proposalSummary{
				id: p.ID, made: p.Made, paths: []string{"command"}, args: []string{"topictree", p.Word}, reason: p.reasonText(),
			})
			continue
		}
		if err == nil {
			err = fmt.Errorf("cannot read proposal %s", id)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].made != out[j].made {
			return out[i].made < out[j].made
		}
		return out[i].id < out[j].id
	})
	return out, err
}

// shellWords joins a command's arguments as a line shows them.
func shellWords(args []string) string {
	var out []string
	for _, a := range args {
		if a != "" && strings.IndexFunc(a, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./=:,@+", r) || r > 127)
		}) < 0 {
			out = append(out, a)
		} else {
			out = append(out, "'"+strings.ReplaceAll(a, "'", `'\''`)+"'")
		}
	}
	return strings.Join(out, " ")
}

// ago words how long ago a local time was, as status shows a proposal's age.
func (s *State) ago(made string) string {
	loc := time.UTC
	if set := headSettings(); set != nil && set.Loc != nil {
		loc = set.Loc
	}
	now, _ := clock()
	return agoAt(made, loc, now)
}

// agoAt words how long before now a time written in loc was.
func agoAt(made string, loc *time.Location, now time.Time) string {
	t, err := time.ParseInLocation("2006-01-02T15:04:05", made, loc)
	if err != nil {
		return "at a time not known"
	}
	d := now.Sub(t)
	unit := func(n int, word string) string {
		if n == 1 {
			return "1 " + word + " ago"
		}
		return fmt.Sprintf("%d %ss ago", n, word)
	}
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return unit(int(d/time.Minute), "minute")
	case d < 48*time.Hour:
		return unit(int(d/time.Hour), "hour")
	}
	return unit(int(d/(24*time.Hour)), "day")
}

// ---- the text of a change

// edit is one line of a line-by-line comparison: kept, removed or added.
type edit struct {
	sign byte // ' ', '-' or '+'
	text string
	at   int // its line in the new file, from 1 (for a removed line, the line that takes its place)
}

// linesOf splits a file's text into its lines, a final line break not making
// an empty last line.
func linesOf(b []byte) []string {
	if len(b) == 0 {
		return nil
	}
	t := normalizeText(b)
	t = strings.TrimSuffix(t, "\n")
	return strings.Split(t, "\n")
}

// lineDiff compares two files line by line: the common start and end are kept,
// and the lines between are matched by their longest common run of lines; two
// middles too long to match are a removal and an addition.
func lineDiff(a, b []string) []edit {
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pre++
	}
	suf := 0
	for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf] == b[len(b)-1-suf] {
		suf++
	}
	var out []edit
	for i := 0; i < pre; i++ {
		out = append(out, edit{' ', a[i], i + 1})
	}
	am, bm := a[pre:len(a)-suf], b[pre:len(b)-suf]
	at := pre + 1
	if len(am)*len(bm) > 4_000_000 {
		for _, l := range am {
			out = append(out, edit{'-', l, at})
		}
		for _, l := range bm {
			out = append(out, edit{'+', l, at})
			at++
		}
	} else {
		// lcs[i][j]: the longest common run of am[i:] and bm[j:]
		lcs := make([][]int, len(am)+1)
		for i := range lcs {
			lcs[i] = make([]int, len(bm)+1)
		}
		for i := len(am) - 1; i >= 0; i-- {
			for j := len(bm) - 1; j >= 0; j-- {
				switch {
				case am[i] == bm[j]:
					lcs[i][j] = lcs[i+1][j+1] + 1
				case lcs[i+1][j] >= lcs[i][j+1]:
					lcs[i][j] = lcs[i+1][j]
				default:
					lcs[i][j] = lcs[i][j+1]
				}
			}
		}
		i, j := 0, 0
		for i < len(am) || j < len(bm) {
			switch {
			case i < len(am) && j < len(bm) && am[i] == bm[j]:
				out = append(out, edit{' ', am[i], at})
				i, j, at = i+1, j+1, at+1
			case i < len(am) && (j == len(bm) || lcs[i+1][j] >= lcs[i][j+1]):
				out = append(out, edit{'-', am[i], at})
				i++
			default:
				out = append(out, edit{'+', bm[j], at})
				j, at = j+1, at+1
			}
		}
	}
	for i := 0; i < suf; i++ {
		out = append(out, edit{' ', b[len(b)-suf+i], at})
		at++
	}
	return out
}

// hunks prints a comparison's changed lines with one line around each run.
func hunks(eds []edit) []string {
	var out []string
	shown := -1 // the last edit printed
	for i := 0; i < len(eds); i++ {
		if eds[i].sign == ' ' {
			continue
		}
		start := i
		for i < len(eds) && eds[i].sign != ' ' {
			i++
		}
		// the run is eds[start:i]
		if start-1 > shown+1 || shown < 0 {
			out = append(out, fmt.Sprintf("@@ line %d", eds[start].at))
		}
		if start-1 > shown {
			out = append(out, " "+eds[start-1].text)
		}
		for _, e := range eds[start:i] {
			// a line that looks like a key, a password or personal data is
			// named by its kind, never printed: a change that takes such a
			// line out would otherwise put it into the caller's transcript
			if k := lineKind(e.text, nil); k != "" {
				out = append(out, string(e.sign)+"(a line that looks like "+aKind(k)+": not shown)")
				continue
			}
			out = append(out, string(e.sign)+e.text)
		}
		shown = i - 1
		if i < len(eds) {
			out = append(out, " "+eds[i].text)
			shown = i
		}
	}
	return out
}

// plural words a count of lines.
func lineCount(n int) string {
	if n == 1 {
		return "1 line"
	}
	return fmt.Sprintf("%d lines", n)
}

// built is a write's change, built and checked, as the routes and the user
// look at it.
type built struct {
	id  string
	ops []fileOp
	why string // what makes it need the user's confirmation
}

// diff is the whole change: each file with its lines.
func (b *built) diff() string {
	var out []string
	for _, o := range b.ops {
		switch o.op {
		case "add":
			what := "new file"
			if o.record {
				what = "new record"
			}
			if !textFile(o.new) {
				out = append(out, fmt.Sprintf("%s (%s, not a text file: %d bytes)", o.path, what, len(o.new)))
				continue
			}
			out = append(out, o.path+" ("+what+")"+o.execNote())
			for _, l := range linesOf(o.new) {
				out = append(out, "+"+l)
			}
		case "delete":
			if !textFile(o.old) {
				out = append(out, fmt.Sprintf("%s (removed, not a text file: %d bytes)", o.path, len(o.old)))
				continue
			}
			out = append(out, o.path+" (removed)")
			for _, l := range linesOf(o.old) {
				out = append(out, "-"+l)
			}
		default:
			head := o.path
			if o.to != "" {
				head += " -> " + o.to + map[string]string{"rename": " (renamed)", "move": " (moved)"}[o.op]
			}
			if !textFile(o.old) || !textFile(o.new) {
				out = append(out, fmt.Sprintf("%s (not a text file: %d bytes, was %d)", head, len(o.new), len(o.old)))
				continue
			}
			head += normalizedNote(o) + o.execNote()
			out = append(out, head)
			out = append(out, hunks(lineDiff(linesOf(o.old), linesOf(o.new)))...)
		}
	}
	return strings.Join(out, "\n")
}

// The room a proposal's text has in the confirm command: what the user's
// phone showed in full when it was tested.
const (
	textLines = 7
	textBytes = 500
)

// shownLine is a line of a change as the confirm command carries it: a line
// that looks like a key, a password or personal data is named by its kind and
// never shown, and control characters are replaced. A line is never cut: a
// change too long for the command is summarized, its lines counted, so the
// text never shows part of a line as if it were the whole.
func shownLine(sign byte, l string) string {
	if k := lineKind(l, nil); k != "" {
		return string(sign) + "(a line that looks like " + aKind(k) + ": not shown)"
	}
	l = strings.Map(func(r rune) rune {
		switch {
		case r != '\t' && (r < 0x20 || r == 0x7f):
			return '?'
		case r >= 0x80 && r <= 0x9f, r == 0x200b, r == 0x200e, r == 0x200f, r >= 0x2028 && r <= 0x202e, r >= 0x2066 && r <= 0x2069, r == 0xfeff:
			// characters that are not seen, or that change the order a
			// line is shown in: the prompt must read as what is committed
			return '?'
		}
		return r
	}, l)
	return string(sign) + l
}

// text is the change as the confirm command carries it: the change itself
// when it is short, else a summary: each file with its counts, then the first
// changed lines that fit. Nothing in it depends on when the confirmation is
// given: a new record is shown by its kind, its keys and its text, without
// its id, its time and its path.
func (b *built) text() string {
	type part struct {
		head, counted string
		lines         []string
	}
	var parts []part
	for _, o := range b.ops {
		var p part
		switch {
		case o.op == "add" && o.record:
			p.head = "new record (" + o.label + ")"
			for _, l := range strings.Split(o.body, "\n") {
				p.lines = append(p.lines, shownLine('+', l))
			}
			p.counted = "new record (" + o.label + "; " + lineCount(len(p.lines)) + ")"
		case !textFile(o.old) || !textFile(o.new):
			p.head = fmt.Sprintf("%s (%s, not a text file: %d bytes)", o.show(), map[string]string{"add": "new file", "delete": "removed", "change": "changed", "rename": "renamed", "move": "moved"}[o.op], len(o.new))
			p.counted = p.head
		case o.op == "add":
			p.head = o.path + " (new file)" + o.execNote()
			for _, l := range linesOf(o.new) {
				p.lines = append(p.lines, shownLine('+', o.shows(l)))
			}
			p.counted = o.path + " (new file, " + lineCount(len(p.lines)) + ")" + o.execNote()
		case o.op == "delete":
			p.head = o.path + " (removed, " + lineCount(len(linesOf(o.old))) + ")"
			p.counted = p.head
		default:
			add, del := 0, 0
			for _, e := range lineDiff(linesOf(o.old), linesOf(o.new)) {
				switch e.sign {
				case '+':
					add++
				case '-':
					del++
				default:
					continue
				}
				if e.sign == '+' {
					p.lines = append(p.lines, shownLine(e.sign, o.shows(e.text)))
				} else {
					p.lines = append(p.lines, shownLine(e.sign, e.text))
				}
			}
			p.head = o.path
			moved := ""
			if o.to != "" {
				moved = map[string]string{"rename": "renamed", "move": "moved"}[o.op]
				p.head += " -> " + o.to + " (" + moved + ")"
			}
			switch {
			case add+del == 0:
				p.counted = p.head
			case moved != "":
				p.counted = fmt.Sprintf("%s -> %s (%s, +%d -%d lines)", o.path, o.to, moved, add, del)
			default:
				p.counted = fmt.Sprintf("%s (+%d -%d lines)", o.path, add, del)
			}
			p.head, p.counted = p.head+normalizedNote(o)+o.execNote(), p.counted+normalizedNote(o)+o.execNote()
		}
		parts = append(parts, p)
	}
	var whole []string
	for _, p := range parts {
		whole = append(whole, p.head)
		whole = append(whole, p.lines...)
	}
	if t := strings.Join(whole, "\n"); len(whole) <= textLines && len(t) <= textBytes {
		return t
	}
	var heads, lines []string
	for _, p := range parts {
		heads = append(heads, p.counted)
		lines = append(lines, p.lines...)
	}
	if len(heads) > textLines-2 {
		more := len(heads) - (textLines - 3)
		heads = append(heads[:textLines-3], fmt.Sprintf("(and %d more files)", more))
	}
	show := textLines - len(heads) - 1
	if show > len(lines) {
		show = len(lines)
	}
	if show < 0 {
		show = 0
	}
	for {
		out := append(append([]string{}, heads...), lines[:show]...)
		if rest := len(lines) - show; rest > 0 {
			more := fmt.Sprintf("%d more changed lines", rest)
			if rest == 1 {
				more = "1 more changed line"
			}
			out = append(out, "("+more+"; topictree status "+b.id+" shows the whole change)")
		}
		if t := strings.Join(out, "\n"); len(t) <= textBytes || show == 0 {
			return t
		}
		show--
	}
}

// confirmLine is the command that confirms a proposal, ready to run: its
// id, then the change's text in single quotes, the form the user's phone was
// shown to print in full.
func confirmLine(id, text string) string {
	opt := ""
	if printStore != "" {
		opt = storeOpt + " " + printStore + " "
	}
	return "topictree confirm " + id + " " + opt + "'" + escapeConfirmText(text) + "'"
}

func escapeConfirmText(text string) string { return strings.ReplaceAll(text, "'", `'\''`) }

// builtSignal carries a change out of a kept write that is only built again.
type builtSignal struct{ b *built }

// gate is where a write of TopicTree's own meets the routes, once its change
// is built and checked and before anything is placed. One order holds for
// every write (the debate's R4): a refused route refuses; a pr route refuses
// in this stage, naming the worktree; otherwise a change that needs
// the user's confirmation is kept as a proposal, and a confirmed one is
// committed when the text the call carries is the change's text as it stands.
// must says that the write needs the confirmation whatever its paths' routes
// (a repair in place), with the words for why.
func (s *State) gate(sto *Store, ops []fileOp, must string) {
	s.gateBy(&routing{sides: []*Settings{sto.Settings}, own: func(string) bool { return true }}, ops, must)
}

// gateBy is gate with the routes read as rt says: a check-in reads them from
// the settings on both sides of its change, and leaves the store's own files
// unrouted where nothing routes them.
func (s *State) gateBy(rt *routing, ops []fileOp, must string) {
	h := rt.strictest(ops)
	b := &built{ops: ops}
	switch {
	case h != nil && h.class != "ask":
		die("%s", h.writeRefusal())
	case must != "":
		b.why = must
	case h != nil:
		b.why = h.why()
	}
	if replay != nil {
		b.id = replay.id
	} else {
		b.id = s.proposalID(call.args, call.text)
	}
	switch mode {
	case "dry":
		panic(builtSignal{b})
	case "confirm":
		phase = "gate"
		if text := b.text(); given != text {
			die("the text given is not this proposal's text as it stands now, so nothing is confirmed. Show the user the change as it stands (topictree status %s prints it) and run exactly:\n%s\nNothing written.", b.id, confirmLine(b.id, text))
		}
		s.confirmed = b.id
		phase = "commit"
		return
	}
	if b.why == "" {
		return
	}
	if s.scratch {
		// a batch lands only what goes straight in
		die("this write needs the user's confirmation (%s), and a batch holds only writes that go straight in: run it alone, as its own command. Nothing written.", b.why)
	}
	p := &proposal{id: b.id, made: s.stamp(), job: jobName(), session: sessionID(), store: chooseStore().name, args: call.args, text: call.text, base: s.proposalBase}
	if old := s.loadProposal(b.id); old != nil {
		p.made, p.job, p.session = old.made, old.job, old.session // proposed again: the same proposal
	}
	for _, o := range ops {
		switch {
		case o.record:
			p.paths = append(p.paths, "a new record")
		case o.to != "":
			p.paths = append(p.paths, o.path, o.to)
		default:
			p.paths = append(p.paths, o.path)
		}
	}
	s.saveProposal(p)
	say("proposed %s", b.id)
	say("Nothing is written yet: this change needs the user's confirmation (%s).", b.why)
	said(gateNotes) // what the write warns of is said before the user confirms it, not only after
	say("%s", b.diff())
	say("Show the user this change and ask them. When they agree, run this command alone and exactly as it stands (the permission prompt shows them its text; topictree builds the change again on the store as it is then, and names a newer command if the change differs by then):")
	say("%s", confirmLine(b.id, b.text()))
	say("If they decline: topictree discard %s. With nobody present, leave it waiting: topictree status lists the proposals of this store folder.", b.id)
	panic(exitErr{code: 1, msg: ""})
}

// settled ends a confirmed write once its commit is made: the proposal goes,
// and the first line names the outcome.
func (s *State) settled() {
	if mode == "confirm" && replay != nil {
		s.dropProposal(replay.id)
		say("confirmed %s", replay.id)
	}
}

// buildNow builds a kept write again on the store as it is, and writes
// nothing: its change, or why it can no longer be made.
// dead says whether the refusal means that the proposal can no longer be made
// (the value exists already, the todo is closed, the record it names is
// gone), or only that it cannot be built just now (a settings problem, a file
// that holds an uncommitted change): the second kind passes, and the proposal
// stays.
func buildNow(p *proposal) (b *built, why string, dead bool) {
	prevMode, prevReplay, prevPhase := mode, replay, phase
	restoreSay := std.sayInto(io.Discard)
	mode, replay, phase = "dry", p, "build"
	defer func() {
		at := phase
		mode, replay, phase = prevMode, prevReplay, prevPhase
		restoreSay()
		switch r := recover().(type) {
		case nil:
			if b == nil && why == "" {
				why, dead = "its command no longer makes a change.", true
			}
		case builtSignal:
			b = r.b
		case exitErr:
			why = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(r.msg), "Nothing written."))
			if why == "" {
				why = "its command is refused now."
			}
			dead = at == "build"
		default:
			panic(r)
		}
	}()
	dispatch(p.args[0], p.args[1:])
	return nil, "", false
}

// passing runs a check whose refusal says nothing of whether a kept write can
// still be made: a state of the store folder that may pass.
func passing(check func()) {
	was := phase
	phase = "prepare"
	check()
	phase = was
}

const noProposal = "no proposal %s waits in this store folder; topictree status lists those that do. Nothing written."

// noProposalHere refuses a proposal id this store folder does not hold,
// naming the store of this machine that holds it, if one does.
func noProposalHere(id string) {
	if reProposalID.MatchString(id) || reCommandProposalID.MatchString(id) {
		stores, _ := registry()
		here := chooseStore()
		for _, s := range stores {
			if filepath.Clean(s.dir) == filepath.Clean(here.dir) {
				continue
			}
			if fi, err := os.Stat(filepath.Join(s.dir, ".git", "topictree", "proposals", id)); err == nil && fi.Mode().IsRegular() {
				die("no proposal %s waits in this store (%s): it waits in store %s; run the command with --store %s (topictree status %s --store %s prints it again). Nothing written.", id, here.name, s.name, s.name, id, s.name)
			}
		}
	}
	die(noProposal, id)
}

// cmdConfirm is topictree confirm <id> '<text>': it runs the kept write again
// and commits it when the text is the change's text as it stands now. A
// write proposal that can no longer be made is dropped, saying why. A kept
// user-defined command is claimed before it runs.
func cmdConfirm(args []string) int {
	if len(args) != 2 {
		die("topictree confirm takes a proposal's id and its text: run the command exactly as topictree printed it (topictree status <id> prints it again). Nothing written.")
	}
	if reUpgradeID.MatchString(args[0]) {
		return confirmUpgrade(args[0], args[1]) // the machine's, before any store is chosen
	}
	st.setup()
	if reCommandProposalID.MatchString(args[0]) {
		return confirmCommand(args[0], args[1])
	}
	p := st.loadProposal(args[0])
	if p == nil {
		noProposalHere(args[0])
	}
	mode, replay, given, phase = "confirm", p, args[1], "build"
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(exitErr); ok && e.code == 1 && phase == "build" {
				st.dropProposal(p.id)
				why := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(e.msg), "Nothing written."))
				panic(exitErr{code: 1, msg: fmt.Sprintf("proposal %s can no longer be made: %s It is dropped. Nothing written.", p.id, why), kind: kindDropped})
			}
			panic(r)
		}
	}()
	return dispatch(p.args[0], p.args[1:])
}

// cmdDiscard is topictree discard <id>. It writes nothing into the store, so
// it takes no confirmation.
func cmdDiscard(args []string) {
	if len(args) != 1 {
		die("usage: topictree discard <proposal id> (topictree status lists the proposals). Nothing written.")
	}
	if reUpgradeID.MatchString(args[0]) {
		discardUpgrade(args[0]) // the machine's, before any store is chosen
		return
	}
	st.setup()
	if reCommandProposalID.MatchString(args[0]) {
		discardCommand(args[0])
		return
	}
	p := st.loadProposal(args[0])
	if p == nil {
		noProposalHere(args[0])
	}
	st.lockOrDie()
	st.dropProposal(p.id)
	say("Discarded proposal %s (%s); nothing was written.", p.id, shellWords(p.args))
}

// madeLine says when a proposal was made, and by which job.
func (s *State) madeLine(p *proposal) string {
	l := fmt.Sprintf("made %s (%s)", p.made, s.ago(p.made))
	if p.job != "" {
		l += ", by the job " + p.job
	}
	return l
}

// proposalStatus is topictree status <id>: one proposal as it stands now, with
// the command that confirms it. Read-only.
func proposalStatus(id string) {
	st.setup()
	if reCommandProposalID.MatchString(id) {
		commandProposalStatus(id)
		return
	}
	p := st.loadProposal(id)
	if p == nil {
		noProposalHere(id)
	}
	say("proposal %s: topictree %s", p.id, shellWords(p.args))
	say("%s", st.madeLine(p))
	b, why, dead := buildNow(p)
	switch {
	case b == nil && dead:
		say("It can no longer be made: %s topictree confirm drops it when it is run; topictree discard %s drops it now.", why, p.id)
		panic(exitErr{code: 1, msg: ""})
	case b == nil:
		say("It cannot be built just now: %s The proposal stays, and can be confirmed once that is put right.", why)
		panic(exitErr{code: 1, msg: ""})
	}
	say("The change as it stands now:")
	say("%s", b.diff())
	say("To confirm it, once the user agrees, run this command alone and exactly as it stands:")
	say("%s", confirmLine(p.id, b.text()))
	say("To drop it: topictree discard %s", p.id)
}

// proposalsNote lists the proposals waiting, as status shows them.
func (s *State) proposalsNote(report *statusReport) {
	const label = "proposals waiting for the user's confirmation"
	const what = " (topictree status <id> shows one, with the command that confirms it)"
	ps, err := s.readProposals()
	if len(ps) == 0 {
		if err != nil {
			report.statusLine(statusWaiting, groupConfirm, label+": unknown")
		}
		return
	}
	rows := make([][]string, 0, len(ps))
	for _, p := range ps {
		made := statusMade(p.made)
		if p.job != "" {
			made += ", by the job " + escapeDisplay(p.job)
		}
		if p.reason != "" {
			made += ", " + escapeDisplay(p.reason)
		}
		rows = append(rows, []string{p.id, escapeDisplay(strings.Join(once(p.paths), ", ")), escapeDisplay(shellWords(p.args)), made})
	}
	if err != nil {
		report.statusHeading(groupConfirm, statusRows(rows), label+": unknown"+what)
		return
	}
	report.statusHeading(groupConfirm, statusRows(rows), label+": %d"+what, len(ps))
}

// normalizedNote says, beside a changed file's name, that the write also
// normalizes it (line endings, a byte order mark, NFC), in a commit of its
// own before the change: the lines shown are the change of its content.
func normalizedNote(o fileOp) string {
	if o.old != nil && textFile(o.old) && normalizeText(o.old) != string(o.old) {
		return " (the file is also normalized: line endings, a byte order mark or NFC)"
	}
	return ""
}

// proposedCheckIns gives the files, by path from the store folder, that a
// waiting check-in proposal holds, while it can still be confirmed as far as
// those files go: confirm refuses the whole proposal when any of its files
// differs at HEAD from what the proposal kept, and such a proposal offers
// nothing. What cannot be read hides nothing.
func (s *State) proposedCheckIns() map[string]bool {
	held := map[string]bool{}
	ps, _ := s.readProposals()
proposals:
	for _, p := range ps {
		for _, k := range p.kept {
			if headName(k.path) != k.base {
				continue proposals
			}
		}
		for _, k := range p.kept {
			held[k.path] = true
		}
	}
	return held
}
