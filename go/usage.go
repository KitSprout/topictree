package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"topictree/internal/calllog"
	"topictree/internal/userconf"
)

const usageUsage = "usage: topictree usage [--no-names] | topictree usage --clear"

// The words a usage line's caller and kind can hold; anything else in a
// line (a hand-edited one) is shown as "other", so a forwarded summary never
// carries a free text from the file.
var (
	usageCallers = map[string]bool{"user": true, "assistant": true, "job": true, "hook": true}
	usageKinds   = map[string]bool{"": true, kindRefused: true, kindUsage: true, kindLocked: true, kindPending: true, kindDropped: true}
)

const (
	usageShownSessions = 10 // sessions the summary lists, newest first
	usageShownRows     = 30 // rows of the commands and stores lists
	usageLabelMax      = 64 // bytes of a name the summary keeps
	usageNumberMax     = 1 << 40
)

// usageCommand is one command's row.
type usageCommand struct {
	Name    string
	Calls   int
	Median  int64 // the lower middle of an even count
	Slowest int64
	AvgGit  float64
}

// usageCount is a count under a label: a refusal kind and caller, a
// caller's non-zero exits (Caller empty), or a store.
type usageCount struct {
	Label  string
	Caller string
	N      int
}

// usageSessionRow is one assistant session's row.
type usageSessionRow struct {
	ID        string
	Calls     int
	Proposals int
	Refusals  int
	Repeats   int // a refusal that repeats the one before it (same command and kind)
	Help      int
}

// usageSummary is what the usage log holds, in numbers.
type usageSummary struct {
	Calls       int
	First, Last time.Time // zero when no line has a time
	Skipped     int       // lines that are not usage lines
	Commands    []usageCommand
	Refusals    []usageCount
	Exits       []usageCount
	Stores      []usageCount
	Sessions    []usageSessionRow
}

// usageIn is the part of a usage line the summary reads. A key of the wrong
// type makes the line unreadable; a missing key is its zero value, except
// cmd, which a line must have.
type usageIn struct {
	T        string  `json:"t"`
	Cmd      *string `json:"cmd"`
	Store    string  `json:"store"`
	Caller   string  `json:"caller"`
	Session  string  `json:"session"`
	Code     int     `json:"code"`
	Ms       int64   `json:"ms"`
	Kind     string  `json:"kind"`
	Proposal bool    `json:"proposal"`
	Git      int64   `json:"git"`
}

// labeler gives a name a label by order of first appearance.
type labeler struct {
	prefix string
	seen   map[string]string
}

func (l *labeler) label(name string) string {
	if l.seen == nil {
		l.seen = map[string]string{}
	}
	if s, ok := l.seen[name]; ok {
		return s
	}
	s := fmt.Sprintf("%s-%d", l.prefix, len(l.seen)+1)
	l.seen[name] = s
	return s
}

// clipName keeps at most usageLabelMax bytes of a name.
func clipName(s string) string {
	if len(s) <= usageLabelMax {
		return s
	}
	n := usageLabelMax
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}

func clampNumber(n int64) int64 { return min(max(n, 0), usageNumberMax) }

// summarise reads usage lines and counts them. A line that is not a JSON
// object with a cmd string, or is over the length a usage line has, is
// skipped and counted. With noNames, store names, user-defined command words
// and session ids become store-1, command-1 and session-1 by order of first
// appearance; built-in words, unknown, all and the empty store stay.
func summarise(lines [][]byte, noNames bool) usageSummary {
	type cmdAcc struct {
		ms  []int64
		git int64
	}
	type sessAcc struct {
		usageSessionRow
		last        int
		prevCmd     string
		prevKind    string
		prevRefusal bool
	}
	var (
		s        usageSummary
		cmds     = map[string]*cmdAcc{}
		stores   = map[string]int{}
		refusals = map[[2]string]int{}
		exits    = map[string]int{}
		sessions = map[string]*sessAcc{}
		cmdLab   = labeler{prefix: "command"}
		storeLab = labeler{prefix: "store"}
		sessLab  = labeler{prefix: "session"}
	)
	for i, line := range lines {
		var in usageIn
		if len(line) > calllog.MaxLine || json.Unmarshal(line, &in) != nil || in.Cmd == nil {
			s.Skipped++
			continue
		}
		s.Calls++
		if t, err := time.Parse(time.RFC3339, in.T); err == nil {
			if s.First.IsZero() || t.Before(s.First) {
				s.First = t
			}
			if s.Last.IsZero() || t.After(s.Last) {
				s.Last = t
			}
		}
		cmd, store := clipName(*in.Cmd), clipName(in.Store)
		if noNames {
			if !isBuiltinWord(cmd) && cmd != "unknown" {
				cmd = cmdLab.label(cmd)
			}
			if store != "" && store != "all" {
				store = storeLab.label(store)
			}
		}
		caller := in.Caller
		if !usageCallers[caller] {
			caller = "other"
		}
		kind := in.Kind
		if !usageKinds[kind] {
			kind = "other"
		}
		a := cmds[cmd]
		if a == nil {
			a = &cmdAcc{}
			cmds[cmd] = a
		}
		a.ms = append(a.ms, clampNumber(in.Ms))
		a.git += clampNumber(in.Git)
		if store != "" {
			stores[store]++
		}
		refusal := kind != "" && kind != kindPending && cmd != "help"
		if refusal {
			refusals[[2]string{kind, caller}]++
		}
		if in.Code != 0 && cmd != "help" {
			exits[caller]++
		}
		if !reSessionID.MatchString(in.Session) {
			continue
		}
		id := in.Session
		if noNames {
			id = sessLab.label(id)
		}
		ss := sessions[id]
		if ss == nil {
			ss = &sessAcc{usageSessionRow: usageSessionRow{ID: id}}
			sessions[id] = ss
		}
		ss.last = i
		ss.Calls++
		if in.Proposal {
			ss.Proposals++
		}
		if cmd == "help" {
			ss.Help++
		}
		if refusal {
			ss.Refusals++
			if ss.prevRefusal && ss.prevCmd == cmd && ss.prevKind == kind {
				ss.Repeats++
			}
		}
		ss.prevCmd, ss.prevKind, ss.prevRefusal = cmd, kind, refusal
	}
	for name, a := range cmds {
		slices.Sort(a.ms)
		s.Commands = append(s.Commands, usageCommand{
			Name: name, Calls: len(a.ms), Median: a.ms[(len(a.ms)-1)/2], Slowest: a.ms[len(a.ms)-1],
			AvgGit: float64(a.git) / float64(len(a.ms)),
		})
	}
	slices.SortFunc(s.Commands, func(x, y usageCommand) int {
		if x.Calls != y.Calls {
			return y.Calls - x.Calls
		}
		return strings.Compare(x.Name, y.Name)
	})
	for k, n := range refusals {
		s.Refusals = append(s.Refusals, usageCount{Label: k[0], Caller: k[1], N: n})
	}
	for k, n := range exits {
		s.Exits = append(s.Exits, usageCount{Label: k, N: n})
	}
	for k, n := range stores {
		s.Stores = append(s.Stores, usageCount{Label: k, N: n})
	}
	for _, rows := range [][]usageCount{s.Refusals, s.Exits, s.Stores} {
		slices.SortFunc(rows, func(x, y usageCount) int {
			if x.N != y.N {
				return y.N - x.N
			}
			return strings.Compare(x.Label+" "+x.Caller, y.Label+" "+y.Caller)
		})
	}
	var recent []*sessAcc
	for _, ss := range sessions {
		recent = append(recent, ss)
	}
	slices.SortFunc(recent, func(x, y *sessAcc) int { return y.last - x.last })
	for _, ss := range recent[:min(len(recent), usageShownSessions)] {
		s.Sessions = append(s.Sessions, ss.usageSessionRow)
	}
	return s
}

// plural is "1 call", "2 calls".
func plural(n int, one string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", one)
	}
	return fmt.Sprintf("%d %ss", n, one)
}

// text is the summary as plain text: headings on their own line, numbers to
// the right of their labels.
func (s usageSummary) text() string {
	var b strings.Builder
	head := plural(s.Calls, "call")
	if !s.First.IsZero() {
		head += ", " + s.First.Format(time.RFC3339) + " to " + s.Last.Format(time.RFC3339)
	}
	b.WriteString(head + "\n")
	if s.Skipped > 0 {
		fmt.Fprintf(&b, "%s skipped: not usage lines.\n", plural(s.Skipped, "line"))
	}
	table := func(title string, header []string, rows [][]string) {
		if len(rows) == 0 {
			return
		}
		rows = append([][]string{header}, rows...)
		w := make([]int, len(header))
		for _, r := range rows {
			for i, c := range r {
				w[i] = max(w[i], utf8.RuneCountInString(c))
			}
		}
		b.WriteString("\n" + title + "\n")
		for _, r := range rows {
			var line strings.Builder
			for i, c := range r {
				pad := strings.Repeat(" ", w[i]-utf8.RuneCountInString(c))
				if i == 0 {
					line.WriteString("  " + c + pad)
				} else {
					line.WriteString("  " + pad + c)
				}
			}
			b.WriteString(line.String() + "\n")
		}
	}
	more := func(n int, what string) {
		if n > usageShownRows {
			fmt.Fprintf(&b, "  and %d more %s\n", n-usageShownRows, what)
		}
	}
	var rows [][]string
	for _, c := range s.Commands[:min(len(s.Commands), usageShownRows)] {
		rows = append(rows, []string{escapeDisplay(c.Name), fmt.Sprint(c.Calls), fmt.Sprint(c.Median), fmt.Sprint(c.Slowest), fmt.Sprintf("%.1f", c.AvgGit)})
	}
	table("Commands", []string{"command", "calls", "median ms", "slowest ms", "avg git"}, rows)
	more(len(s.Commands), "commands")
	rows = nil
	for _, r := range s.Refusals {
		rows = append(rows, []string{escapeDisplay(r.Label), escapeDisplay(r.Caller), fmt.Sprint(r.N)})
	}
	table("Refusals by kind and caller", []string{"kind", "caller", "calls"}, rows)
	rows = nil
	for _, r := range s.Exits {
		rows = append(rows, []string{escapeDisplay(r.Label), fmt.Sprint(r.N)})
	}
	table("Non-zero exits by caller", []string{"caller", "calls"}, rows)
	rows = nil
	for _, r := range s.Stores[:min(len(s.Stores), usageShownRows)] {
		rows = append(rows, []string{escapeDisplay(r.Label), fmt.Sprint(r.N)})
	}
	table("Calls by store", []string{"store", "calls"}, rows)
	more(len(s.Stores), "stores")
	rows = nil
	for _, r := range s.Sessions {
		rows = append(rows, []string{escapeDisplay(r.ID), fmt.Sprint(r.Calls), fmt.Sprint(r.Proposals), fmt.Sprint(r.Refusals), fmt.Sprint(r.Repeats), fmt.Sprint(r.Help)})
	}
	table(fmt.Sprintf("Sessions, newest first (at most %d)", usageShownSessions), []string{"session", "calls", "proposals", "refusals", "repeated", "help"}, rows)
	b.WriteString("\nA call that is killed leaves no line, so it is not counted here.\n")
	return b.String()
}

// loadUsage reads the usage log and its rotation into a summary.
func loadUsage(file string, noNames bool) (usageSummary, error) {
	var lines [][]byte
	skipped, err := calllog.Lines(file, func(l []byte) { lines = append(lines, append([]byte(nil), l...)) })
	if err != nil {
		return usageSummary{}, err
	}
	s := summarise(lines, noNames)
	s.Skipped += skipped
	return s, nil
}

// cmdUsage prints a summary of the usage log, or removes the log files.
func cmdUsage(args []string) {
	noNames := false
	switch {
	case len(args) == 0:
	case len(args) == 1 && args[0] == "--no-names":
		noNames = true
	case len(args) == 1 && args[0] == "--clear":
		usageClear()
		return
	default:
		dieKind(kindUsage, "%s", usageUsage)
	}
	on, _ := usageSwitch()
	state := "off"
	if on {
		state = "on"
	}
	file := usageFile()
	if file == "" {
		die("the system names no user config folder (HOME, or on Windows %%AppData%%, is not set), so there is no usage log.")
	}
	s, err := loadUsage(file, noNames)
	if err != nil {
		die("the usage log cannot be read: %v", err)
	}
	if s.Calls == 0 && s.Skipped == 0 {
		if on {
			fmt.Fprintln(std.out, "usage log: on, and no call was recorded yet.")
		} else {
			where := userconf.Path()
			if noNames {
				where = "<the config file>" // the path names the home folder
			}
			fmt.Fprintf(std.out, usageOffHint+"\n", where)
		}
		return
	}
	fmt.Fprintf(std.out, "usage log: %s\n%s", state, s.text())
}

// usageClear removes the usage log, the default debug log, their rotations
// and lock files. A person's command: an assistant's shell and a job are
// refused, so that clearing stays behind the assistant's own permission
// prompt for removing files. A file TOPICTREE_DEBUG names is never removed.
func usageClear() {
	if assistantShell() || os.Getenv("TOPICTREE_JOB") != "" {
		dieKind(kindRefused, "topictree usage --clear is for the user to run; it is refused in an assistant's shell and in a job. Nothing removed.")
	}
	usageF, debugF := usageFile(), debugFileDefault()
	if usageF == "" {
		die("the system names no user config folder (HOME, or on Windows %%AppData%%, is not set), so there is no usage log. Nothing removed.")
	}
	var files []string
	named := os.Getenv("TOPICTREE_DEBUG")
	for _, f := range []string{usageF, debugF} {
		if named != "" && filepath.IsAbs(named) && filepath.Clean(named) == f {
			continue
		}
		files = append(files, f)
	}
	removed, err := calllog.Clear(files...)
	if len(removed) == 0 && err == nil {
		fmt.Fprintf(std.out, "Nothing to remove: no log file is kept in %s.\n", filepath.Dir(usageF))
		return
	}
	if len(removed) > 0 {
		fmt.Fprintln(std.out, "Removed:")
		for _, p := range removed {
			fmt.Fprintf(std.out, "  %s\n", p)
		}
	}
	if err != nil {
		die("some log files could not be removed: %v", err)
	}
}
