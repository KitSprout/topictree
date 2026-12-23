package main

import (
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
// writer whose value cannot be compared (a slice, or a struct holding one,
// even behind an interface) has no identity to match: plain.
func layoutOf(w io.Writer) layout {
	if w == nil || !reflect.ValueOf(w).Comparable() {
		return layout{}
	}
	for _, s := range streams {
		if s.w != nil && reflect.ValueOf(s.w).Comparable() && s.w == w {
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

func (l layout) mainLine(s string) string {
	line, _ := l.fitMainLine(s)
	return line
}

// fitMainLine fits a main line and reports whether it was cut. On a terminal
// it has one less cell than the terminal's width, with a minimum of one.
func (l layout) fitMainLine(s string) (line string, truncated bool) {
	if !l.on {
		return s, false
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

// cut fits a line in n cells by cutCells and reports whether it had to cut it.
// A cut line ends in "..." when there is room. A tab becomes one space.
// With no width (n 0 or less, as off a terminal) the line is left as it is.
func cut(s string, n int) (line string, truncated bool) {
	if n <= 0 {
		return s, false
	}
	s = strings.ReplaceAll(s, "\t", " ")
	if cutCells(s) <= n {
		return s, false
	}
	if n < 3 {
		return strings.Repeat(".", n), true
	}
	head, _ := fit(s, n-3)
	return strings.TrimRight(head, "\u200d") + "...", true // a joiner joins nothing before the dots
}

// wrap breaks text at its spaces into lines of at most cols cells by
// cutCells, each line after the first starting with indent spaces (a hanging
// indent, cut down to leave a line after the first at least two cells, and
// further on a line whose cluster needs more). A word longer than a line is
// broken where the line ends, never inside a cluster; a cluster wider than
// the whole line is broken between its characters, and a character wider than
// the line goes on a line of its own. Tabs become spaces, and the spaces at a
// break are dropped. With no width (cols 0 or less, as off a terminal) the
// text is left as it is.
func wrap(text string, cols, indent int) string {
	if cols <= 0 {
		return text
	}
	indent = min(max(indent, 0), max(cols-2, 0))
	next := cols - indent // the room on a line after the first
	var lines []string
	var taken []int                  // the cells each line takes
	line, used, fresh := "", 0, true // fresh: the line holds nothing yet
	flush := func() {
		lines, taken = append(lines, line), append(taken, used)
		line, used, fresh = "", 0, true
	}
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
			flush()
			room = next
		}
		if w == "" && len(lines) > 0 {
			continue
		}
		if n > room {
			// Broken where each line ends, every character read once; a
			// cluster wider than the whole line is taken a character at a
			// time, and one character wider than the line on its own line.
			start, wide := 0, 0 // wide: the end of a cluster taken a character at a time
			n = 0
			for i := 0; i < len(w); {
				var end, c int
				if i < wide {
					r, size := utf8.DecodeRuneInString(w[i:])
					end, c = i+size, runeCells(r, size, true)
				} else if end, c = cluster(w, i); c > cols {
					wide = end
					continue
				}
				if c > 0 && n+c > room && i > start {
					line, used = w[start:i], n
					flush()
					start, n, room = i, 0, next
				}
				n, i = n+c, end
			}
			w = w[start:]
		}
		line, used, fresh = w, n, false
	}
	if !fresh || len(lines) == 0 {
		lines, taken = append(lines, line), append(taken, used) // the last line, when it holds anything
	}
	var b strings.Builder
	for i, l := range lines {
		if i > 0 {
			b.WriteString("\n" + strings.Repeat(" ", min(indent, max(cols-taken[i], 0))))
		}
		b.WriteString(l)
	}
	return b.String()
}

// rowParts is a row split for fitting: prefix holds its fixed fields, each
// padded as columns pads it and followed by two spaces; free is the last
// field, left as it is.
type rowParts struct{ prefix, free string }

// columnsParts is columns without the join: the parts of each row.
func columnsParts(rows [][]string) []rowParts {
	var widths []int
	for _, r := range rows {
		for i := 0; i < len(r)-1; i++ {
			if i == len(widths) {
				widths = append(widths, 0)
			}
			widths[i] = max(widths[i], cells(r[i]))
		}
	}
	var out []rowParts
	for _, r := range rows {
		if len(r) <= 1 {
			out = append(out, rowParts{free: strings.Join(r, "")})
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
		out = append(out, rowParts{prefix: b.String(), free: r[len(r)-1]})
	}
	return out
}

// columns lays out rows whose last field is free: the fields before it are
// padded by cells to the widest in their column, two spaces apart (a row with
// fewer as if the missing ones were empty), and the free field follows two
// spaces after them, left as it is. No line ends in spaces, and a row holding
// only its free field prints it alone.
func columns(rows [][]string) []string {
	var out []string
	for _, p := range columnsParts(rows) {
		out = append(out, strings.TrimRight(p.prefix+p.free, " "))
	}
	return out
}

// minTitleCells is the least room a cut title gets, its three dots included.
const minTitleCells = 15

// joinGap joins the parts that are not empty, two spaces apart.
func joinGap(parts ...string) string {
	var kept []string
	for _, s := range parts {
		if s != "" {
			kept = append(kept, s)
		}
	}
	return strings.Join(kept, "  ")
}

// fitRow fits a row of prefix, free text, marks (each in brackets, two spaces
// apart) and id. Off a terminal it is the plain line. On a terminal a line that
// is too wide keeps its marks and its id: the free text is cut to the room left
// when that is at least minTitleCells, else the marks and id go on a line of
// their own after next (the indent of that line), the free text keeping the
// whole width. When the marks and id together would not fit on that line, the
// marks stay beside the free text if both fit whole, else they go above the id.
// Only a mark too wide for a line of its own, after next, is cut; an id wider
// than the window is printed whole and left to the terminal. The lines have no
// trailing newline; titleCut says the free text was cut, not a mark.
func (l layout) fitRow(p rowParts, marks, id, next string) (lines []string, titleCut bool) {
	plain := func(prefix, free, marks, id string) string {
		return strings.TrimRight(prefix+joinGap(free, marks, id), " ")
	}
	if !l.on {
		return []string{plain(p.prefix, p.free, marks, id)}, false
	}
	tabs := func(s string) string { return strings.ReplaceAll(s, "\t", " ") }
	prefix, free, marks, id, next := tabs(p.prefix), tabs(p.free), tabs(marks), tabs(id), tabs(next)
	lim := max(l.width-1, 1)
	line := plain(prefix, free, marks, id)
	if cutCells(line) <= lim {
		return []string{line}, false
	}
	tail := joinGap(marks, id)
	if tail == "" {
		line, cutDone := cut(line, lim)
		return []string{line}, cutDone
	}
	if free != "" {
		room := lim - cutCells(prefix) - 2 - cutCells(tail)
		if room >= minTitleCells {
			title, cutDone := cut(free, room)
			return []string{prefix + title + "  " + tail}, cutDone
		}
	}
	if cutCells(next+tail) <= lim || marks == "" {
		head := strings.TrimRight(prefix+free, " ")
		if head == "" {
			return []string{next + tail}, false
		}
		first, cutDone := cut(head, lim)
		return []string{first, next + tail}, cutDone
	}
	// The marks and id are too wide for one line: the marks stay beside the
	// title where both fit whole, else go above the id, as many to a line as fit.
	if line = plain(prefix, free, marks, ""); cutCells(line) <= lim {
		return []string{line, next + id}, false
	}
	line, titleCut = cut(strings.TrimRight(prefix+free, " "), lim)
	if line != "" {
		lines = append(lines, line)
	}
	line = ""
	for i, mark := range strings.Split(marks, "  [") {
		if i > 0 {
			mark = "[" + mark
		}
		if line != "" && cutCells(next+line+"  "+mark) > lim {
			lines, line = append(lines, l.mainLine(next+line)), ""
		}
		line = joinGap(line, mark)
	}
	lines = append(lines, l.mainLine(next+line))
	if id != "" {
		lines = append(lines, next+id)
	}
	return lines, titleCut
}
