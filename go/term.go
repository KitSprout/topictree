package main

import (
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"golang.org/x/term"
	"golang.org/x/text/width"
)

// layout is how a stream shows text: on a terminal (on), its width in cells
// (0 off a terminal, 80 when the terminal's cannot be read), and whether
// headings are bold. Off a terminal every renderer prints its plain text, the
// text cases, goldens and assistants see.
type layout struct {
	on    bool
	width int
	bold  bool
}

// stream is the layout read for a writer.
type stream struct {
	w io.Writer
	l layout
}

// streams are the layouts of standard output and standard error, read once
// per process at the start of run(); nil until then. A test sets it directly.
var streams []stream

// vtSwitch makes f's console show escape sequences where that needs a switch
// (Windows), turning it on only when turnOn is set; it says whether they are
// shown and returns what puts the console back. A variable, for a test.
var vtSwitch = consoleVT

// consoleBack puts standard output's console back as readLayouts found it. It
// does so once, however often it is called: as run() returns, and before an
// exit that skips that return (an interrupted write, a test's abrupt stop).
var consoleBack = func() {}

// layoutOf is the layout of the writer a renderer writes to: the one read for
// it, or the plain layout for any other writer (a buffer, io.Discard, a file
// a test made). say points at stderr under --json, so it gets stderr's. A
// writer whose type cannot be compared has no identity to match: plain.
func layoutOf(w io.Writer) layout {
	if w == nil || !reflect.TypeOf(w).Comparable() {
		return layout{}
	}
	for _, s := range streams {
		if s.w == w {
			return s.l
		}
	}
	return layout{}
}

// readLayouts reads the layouts of standard output and standard error, unless
// they are read already, and returns consoleBack. Escape sequences are turned
// on for standard output's console only.
func readLayouts() (restore func()) {
	if streams != nil {
		return consoleBack
	}
	streams = []stream{}
	consoleBack = func() {}
	for _, w := range []io.Writer{std.out, std.err} {
		l := layout{}
		if f, ok := w.(*os.File); ok {
			vt, back := vtSwitch(f, w == std.out)
			if w == std.out {
				consoleBack = sync.OnceFunc(back)
			}
			l = readLayout(f, vt)
		}
		streams = append(streams, stream{w, l})
	}
	return consoleBack
}

// consoleNotRestored notes in the debug log that the console's mode could not
// be put back. It prints nothing of its own, so the call's output and exit
// status stay as they are (a debug log that cannot be written says so, as for
// any line).
func consoleNotRestored(mode uint32, err error) {
	debugLine("console", fmt.Sprintf("restore mode=%#x err=%s", mode, debugJSON(err.Error())))
}

// readLayout is f's layout; vt says whether its console shows escape
// sequences.
func readLayout(f *os.File, vt bool) layout {
	fd := int(f.Fd())
	if !term.IsTerminal(fd) {
		return layout{}
	}
	cols, _, err := term.GetSize(fd)
	return terminalLayout(cols, err, vt)
}

// terminalLayout is a terminal's layout from its size as read, a reported
// width of 0 counting as one that cannot be read (80): bold unless NO_COLOR is
// set and not empty, TERM is dumb or the console shows no escape sequences
// (an empty or unset NO_COLOR leaves bold on).
func terminalLayout(cols int, err error, vt bool) layout {
	if err != nil || cols <= 0 {
		cols = 80
	}
	return layout{on: true, width: cols, bold: vt && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"}
}

// mainLine fits a main line to the terminal: cut at its width less one, so
// the line never reaches the last column, and at least one cell, so a
// one-column terminal still cuts. Off a terminal the line is left as it is.
func (l layout) mainLine(s string) string {
	if !l.on {
		return s
	}
	return cut(s, max(l.width-1, 1))
}

// heading is s in bold when the layout says so, else s.
func (l layout) heading(s string) string {
	if !l.bold {
		return s
	}
	return "\x1b[1m" + s + "\x1b[0m"
}

// cells is the number of terminal cells s takes: none for a combining mark
// or a zero-width character, two for an East Asian wide or fullwidth one, one
// for the rest, an invalid byte among them.
func cells(s string) int { return countCells(s, false) }

// cutCells is cells, but an East Asian Ambiguous character counts two, as a
// terminal set for East Asian text shows it: a line cut or wrapped by it fits
// either way.
func cutCells(s string) int { return countCells(s, true) }

func countCells(s string, ambiguous bool) int {
	n := 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		n += runeCells(r, size, ambiguous)
		i += size
	}
	return n
}

// runeCells is the cells of one decoded rune of size bytes; ambiguous counts
// an East Asian Ambiguous one as two.
func runeCells(r rune, size int, ambiguous bool) int {
	if r == utf8.RuneError && size == 1 {
		return 1 // an invalid byte
	}
	if unicode.In(r, unicode.Mn, unicode.Me) || zeroWidth(r) {
		return 0
	}
	switch width.LookupRune(r).Kind() {
	case width.EastAsianWide, width.EastAsianFullwidth:
		return 2
	case width.EastAsianAmbiguous:
		if ambiguous {
			return 2
		}
	}
	return 1
}

func zeroWidth(r rune) bool {
	return r >= 0x200b && r <= 0x200d || r == 0x2060 || r >= 0xfe00 && r <= 0xfe0f
}

// cluster is the character at s[i] with the marks (Mn, Me and the spacing Mc)
// and zero-width characters after it, which a cut or a wrap never separates
// from it: where it ends, and its cells by cutCells (a spacing mark keeps its
// cell).
func cluster(s string, i int) (end, c int) {
	r, size := utf8.DecodeRuneInString(s[i:])
	c, end = runeCells(r, size, true), i+size
	for end < len(s) {
		r, size = utf8.DecodeRuneInString(s[end:])
		if r == utf8.RuneError && size == 1 || !unicode.In(r, unicode.Mn, unicode.Me, unicode.Mc) && !zeroWidth(r) {
			break
		}
		c, end = c+runeCells(r, size, true), end+size
	}
	return end, c
}

// fit splits s after its longest start that takes at most n cells by
// cutCells, never inside a cluster.
func fit(s string, n int) (head, rest string) {
	used := 0
	for i := 0; i < len(s); {
		end, c := cluster(s, i)
		if c > 0 && used+c > n {
			return s[:i], s[i:]
		}
		used, i = used+c, end
	}
	return s, ""
}

// cut fits a line in n cells by cutCells, ending it in "..." when it is cut;
// a tab becomes one space. A main line is cut at the terminal's width less
// one. With no width (n 0 or less, as off a terminal) the line is left as it
// is.
func cut(s string, n int) string {
	if n <= 0 {
		return s
	}
	s = strings.ReplaceAll(s, "\t", " ")
	if cutCells(s) <= n {
		return s
	}
	if n < 3 {
		return strings.Repeat(".", n)
	}
	head, _ := fit(s, n-3)
	return strings.TrimRight(head, "\u200d") + "..." // a joiner joins nothing before the dots
}

// wrap breaks text at its spaces into lines of at most cols cells by
// cutCells, each line after the first starting with indent spaces (a hanging
// indent, cut down to leave a line after the first at least two cells, the
// room of a wide character); a word longer than a line is broken where the
// line ends, never inside a cluster, and a character wider than the line
// goes on a line of its own. Tabs become spaces, and the spaces at a break
// are dropped. With no width (cols 0 or less, as off a terminal) the text is
// left as it is.
func wrap(text string, cols, indent int) string {
	if cols <= 0 {
		return text
	}
	indent = min(max(indent, 0), max(cols-2, 0))
	next := cols - indent // the room on a line after the first
	var lines []string
	line, used, fresh := "", 0, true // fresh: the line holds nothing yet
	for _, w := range strings.Split(strings.ReplaceAll(text, "\t", " "), " ") {
		room := cols
		if len(lines) > 0 {
			room = next
		}
		n := cutCells(w)
		if !fresh {
			if used+1+n <= room {
				line, used = line+" "+w, used+1+n
				continue
			}
			lines = append(lines, line)
			line, used, fresh, room = "", 0, true, next
		}
		if w == "" && len(lines) > 0 {
			continue
		}
		if n > room {
			// Broken where each line ends, every character read once; one
			// wider than the line is taken on a line of its own.
			start := 0
			n = 0
			for i := 0; i < len(w); {
				end, c := cluster(w, i)
				if c > 0 && n+c > room && i > start {
					lines = append(lines, w[start:i])
					start, n, room = i, 0, next
				}
				n, i = n+c, end
			}
			w = w[start:]
		}
		line, used, fresh = w, n, false
	}
	if !fresh || len(lines) == 0 {
		lines = append(lines, line) // the last line, when it holds anything
	}
	return strings.Join(lines, "\n"+strings.Repeat(" ", indent))
}

// columns lays out rows whose last field is free: the fields before it are
// padded by cells to the widest in their column, two spaces apart (a row with
// fewer as if the missing ones were empty), and the free field follows two
// spaces after them, left as it is. A line has no trailing spaces, and a row
// holding only its free field prints it alone.
func columns(rows [][]string) []string {
	var widths []int
	for _, r := range rows {
		for i := 0; i < len(r)-1; i++ {
			if i == len(widths) {
				widths = append(widths, 0)
			}
			widths[i] = max(widths[i], cells(r[i]))
		}
	}
	var out []string
	for _, r := range rows {
		if len(r) <= 1 {
			out = append(out, strings.Join(r, ""))
			continue
		}
		var b strings.Builder
		for j, w := range widths {
			f := ""
			if j < len(r)-1 {
				f = r[j]
			}
			b.WriteString(f + strings.Repeat(" ", w-cells(f)) + "  ")
		}
		line := b.String() + r[len(r)-1]
		if r[len(r)-1] == "" {
			line = strings.TrimRight(line, " ")
		}
		out = append(out, line)
	}
	return out
}
