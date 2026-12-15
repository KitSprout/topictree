package main

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// escapeDisplay keeps printable text and makes terminal and bidirectional
// controls visible. The caller supplies line breaks for the output layout.
func escapeDisplay(s string) string {
	return escapeDisplayText(s, false)
}

// escapeDisplayWithTabs preserves tabs in store text that displays them.
func escapeDisplayWithTabs(s string) string {
	return escapeDisplayText(s, true)
}

func escapeDisplayText(s string, keepTabs bool) string {
	var b strings.Builder
	for len(s) > 0 {
		r, size := utf8.DecodeRuneInString(s)
		part := s[:size]
		control := unicode.IsControl(r) && (!keepTabs || r != '\t')
		if control || unicode.Is(unicode.Bidi_Control, r) || r == '\u2028' || r == '\u2029' || (r == utf8.RuneError && size == 1) {
			quoted := strconv.Quote(part)
			part = quoted[1 : len(quoted)-1]
		}
		b.WriteString(part)
		s = s[size:]
	}
	return b.String()
}

func displayCommandLine(b *strings.Builder, format string, args ...any) {
	b.WriteString(escapeDisplay(fmt.Sprintf(format, args...)))
	b.WriteByte('\n')
}

func commandDiscovery() (commandSet, string, error) {
	store := chooseStore()
	if store.err != "" {
		return commandSet{}, "", fmt.Errorf("%s", store.err)
	}
	if store.dir == "" {
		return commandSet{}, "", nil
	}
	if !filepath.IsAbs(store.dir) {
		return commandSet{}, "", fmt.Errorf("%s must be an absolute path (got %q)", store.from, store.dir)
	}
	agent := runByAgent()
	set, err := loadStoreCommands(filepath.Clean(store.dir), agent)
	if err != nil {
		return commandSet{}, "", fmt.Errorf("cannot read commands in %q: %w", store.dir, err)
	}
	version := "disk"
	if agent {
		version = "HEAD"
	}
	return set, version, nil
}

// writeListedVersion is the heading over a listing of repository commands, the
// same for commands, help and help <word>.
func writeListedVersion(b *strings.Builder, l layout, version string) {
	fmt.Fprintln(b, l.heading(fmt.Sprintf("Repository commands from %s, disk differences relative to HEAD", version)))
}

func (set commandSet) diskMark(word string) string {
	if diff := set.DiskDiff[word]; diff != "" {
		return "[disk: " + diff + "]"
	}
	return ""
}

func (set commandSet) markedWord(word string) string {
	if mark := set.diskMark(word); mark != "" {
		return word + " " + mark
	}
	return word
}

func (set commandSet) otherDiskWords(includeRefused bool) []string {
	var words []string
	for _, word := range slices.Sorted(maps.Keys(set.DiskDiff)) {
		if set.Cmds[word] == nil && (includeRefused || set.Refused[word] == "") {
			words = append(words, word)
		}
	}
	return words
}

func commandOS(c *userCommand) string {
	if len(c.OS) == 0 {
		return "all"
	}
	return strings.Join(c.OS, ", ")
}

func (set commandSet) commandRows(words []string, definitions map[string]*userCommand) []string {
	var rows [][]string
	for _, word := range words {
		c := definitions[word]
		if c == nil {
			rows = append(rows, []string{escapeDisplay(set.markedWord(word))})
			continue
		}
		var marks []string
		if c.Ask {
			marks = append(marks, "[ask]")
		}
		if len(c.OS) != 0 {
			marks = append(marks, "[os: "+commandOS(c)+"]")
		}
		if mark := set.diskMark(word); mark != "" {
			marks = append(marks, mark)
		}
		rows = append(rows, []string{escapeDisplay(word), escapeDisplay(c.About), strings.Join(marks, " "), escapeDisplay(c.File)})
	}
	return columns(rows)
}

func (set commandSet) commandDetails(b *strings.Builder, word string) bool {
	c := set.Cmds[word]
	if c == nil {
		c = set.Unavailable[word]
	}
	if c == nil {
		return false
	}
	if set.DiskDiff[word] != "" {
		displayCommandLine(b, "%s", set.markedWord(word))
	}
	b.WriteString(helpUserCommand(c))
	if reason := set.Refused[word]; reason != "" {
		displayCommandLine(b, "Unavailable: %s", reason)
	}
	return true
}

func (set commandSet) unreadableDiagnostics(b *strings.Builder) {
	for _, p := range set.Problems {
		if p.Code == "commands-unreadable" || p.Code == "command-local-in-store" {
			displayCommandLine(b, "  %s", p.plain())
		}
	}
}

func cmdCommands(args []string) {
	if len(args) > 1 {
		die("usage: topictree commands [<word>]")
	}
	set, version, err := commandDiscovery()
	if err != nil {
		say("%s", escapeDisplay(err.Error()))
		return
	}
	if version == "" {
		say("No store selected. No user-defined commands to list.")
		return
	}
	var b strings.Builder
	l := layoutOf(std.say)
	writeListedVersion(&b, l, version)
	if len(args) == 1 {
		word := args[0]
		if !set.commandDetails(&b, word) {
			switch {
			case set.Refused[word] != "":
				fmt.Fprintln(&b, l.mainLine("  "+escapeDisplay(set.markedWord(word))))
				displayCommandLine(&b, "    %s", set.Refused[word])
			case set.DiskDiff[word] != "":
				fmt.Fprintln(&b, l.mainLine("  "+escapeDisplay(set.markedWord(word))))
				b.WriteString("    unavailable in the active version\n")
			default:
				displayCommandLine(&b, "No user-defined command %q.", word)
			}
		}
		set.unreadableDiagnostics(&b)
	} else {
		if len(set.Cmds) == 0 {
			b.WriteString("  No user-defined commands are available.\n")
		}
		for _, line := range set.commandRows(slices.Sorted(maps.Keys(set.Cmds)), set.Cmds) {
			fmt.Fprintln(&b, l.mainLine("  "+line))
		}
		if len(set.Refused) != 0 {
			fmt.Fprintln(&b, "\n"+l.heading(fmt.Sprintf("Refused commands (%d)", len(set.Refused))))
			words := slices.Sorted(maps.Keys(set.Refused))
			for i, line := range set.commandRows(words, set.Unavailable) {
				fmt.Fprintln(&b, l.mainLine("  "+line))
				displayCommandLine(&b, "    %s", set.Refused[words[i]])
			}
		}
		if words := set.otherDiskWords(false); len(words) != 0 {
			fmt.Fprintln(&b, "\n"+l.heading(fmt.Sprintf("Other disk differences (%d)", len(words))))
			for _, word := range words {
				fmt.Fprintln(&b, l.mainLine("  "+escapeDisplay(set.markedWord(word))))
			}
		}
		if len(set.Problems) != 0 {
			fmt.Fprintln(&b, "\n"+l.heading(fmt.Sprintf("Problems (%d)", len(set.Problems))))
			for _, p := range set.Problems {
				displayCommandLine(&b, "  %s", p.plain())
			}
		}
	}
	say("%s", strings.TrimSuffix(b.String(), "\n"))
}

func helpCommandSummary() {
	l := layoutOf(std.say)
	say("\n%s", l.heading("Commands of this store"))
	set, version, err := commandDiscovery()
	if err != nil {
		say("  %s", escapeDisplay(err.Error()))
		return
	}
	if version == "" {
		say("  No store selected. No user-defined commands to list.")
		return
	}
	var b strings.Builder
	writeListedVersion(&b, l, version)
	if len(set.Cmds) == 0 {
		b.WriteString("  No user-defined commands are available.\n")
	}
	var rows [][]string
	for _, word := range slices.Sorted(maps.Keys(set.Cmds)) {
		rows = append(rows, []string{escapeDisplay(set.markedWord(word)), escapeDisplay(set.Cmds[word].About)})
	}
	for _, line := range helpRows(l, rows) {
		b.WriteString(line + "\n")
	}
	if words := set.otherDiskWords(true); len(words) != 0 {
		b.WriteString(l.heading("Other disk differences") + "\n")
		for _, word := range words {
			displayCommandLine(&b, "  %s", set.markedWord(word))
		}
	}
	set.unreadableDiagnostics(&b)
	say("%s", strings.TrimSuffix(b.String(), "\n"))
}

func showUserCommandHelp(word string) bool {
	set, version, err := commandDiscovery()
	if err != nil {
		die("%s", escapeDisplay(err.Error()))
	}
	var b strings.Builder
	found := set.commandDetails(&b, word)
	if !found && set.DiskDiff[word] != "" {
		displayCommandLine(&b, "  %s", set.markedWord(word))
	}
	set.unreadableDiagnostics(&b)
	if b.Len() != 0 {
		var heading strings.Builder
		writeListedVersion(&heading, layoutOf(std.say), version)
		say("%s%s", heading.String(), strings.TrimSuffix(b.String(), "\n"))
	}
	if !found && set.Refused[word] != "" {
		die("%s: %s", escapeDisplay(word), escapeDisplay(set.Refused[word]))
	}
	return found
}

func helpUserCommand(c *userCommand) string {
	var b strings.Builder
	store := printStore
	if callStore.given {
		store = callStore.name
	}
	invocation := func(line string) string {
		if store == "" {
			return line
		}
		return fmt.Sprintf("%s %s %s%s", c.Word, storeOpt, store, strings.TrimPrefix(line, c.Word))
	}
	usage := c.Usage
	if usage == "" {
		usage = c.Word + " [args…]"
	}
	l := layoutOf(std.say)
	w := helpWidth(l)
	// prose escapes a line, then wraps it on a terminal; hang is the indent of
	// the lines after the first.
	prose := func(text string, hang int) {
		b.WriteString(wrap(escapeDisplay(text), w, hang) + "\n")
	}
	b.WriteString(l.heading("Usage") + "\n")
	prose("  topictree "+invocation(usage), 4)
	b.WriteByte('\n')
	prose(c.About, 0)
	if c.Help != "" {
		b.WriteByte('\n')
		for line := range strings.SplitSeq(strings.TrimSuffix(c.Help, "\n"), "\n") {
			if line == "" {
				b.WriteByte('\n')
			} else {
				prose("  "+line, 2)
			}
		}
	}
	if len(c.Args) != 0 {
		b.WriteString("\n" + l.heading("Arguments") + "\n")
		var rows [][]string
		for _, arg := range c.Args {
			name := arg.Name
			if arg.Required {
				name += " (required)"
			}
			rows = append(rows, []string{escapeDisplay(name), escapeDisplay(arg.About)})
		}
		for _, line := range helpRows(l, rows) {
			b.WriteString(line + "\n")
		}
	}
	if len(c.Examples) != 0 {
		b.WriteString("\n" + l.heading("Examples") + "\n")
		var rows [][]string
		for _, example := range c.Examples {
			row := []string{escapeDisplay("topictree " + invocation(example.Run))}
			if example.About != "" {
				row = append(row, escapeDisplay(example.About))
			}
			rows = append(rows, row)
		}
		// Never wrapped: a command line broken in two cannot be run.
		for _, line := range columns(rows) {
			b.WriteString("  " + line + "\n")
		}
	}
	b.WriteByte('\n')
	prose(fmt.Sprintf("File: %s %s", c.Source, c.File), 0)
	// The defaults (no confirmation asked, every OS) are left out, as commands
	// leaves them out.
	if c.Ask {
		b.WriteString("Ask: true\n")
	}
	if len(c.OS) != 0 {
		prose("OS: "+commandOS(c), 0)
	}
	return b.String()
}
