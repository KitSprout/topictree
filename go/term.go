package main

import (
	"io"
	"os"
	"strings"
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

// layoutOf is the layout of the writer a renderer writes to: the one read for
// it, or the plain layout for any other writer (a buffer, io.Discard, a file
// a test made). say points at stderr under --json, so it gets stderr's.
func layoutOf(w io.Writer) layout {
	for _, s := range streams {
		if s.w == w {
			return s.l
		}
	}
	return layout{}
}

// readLayouts reads the layouts of standard output and standard error, unless
// they are read already, and returns what puts the console back as it was.
// Escape sequences are turned on for standard output's console only.
func readLayouts() (restore func()) {
	restore = func() {}
	if streams != nil {
		return restore
	}
	streams = []stream{}
	for _, w := range []io.Writer{std.out, std.err} {
		l := layout{}
		if f, ok := w.(*os.File); ok {
			vt, back := vtSwitch(f, w == std.out)
			if w == std.out {
				restore = back
			}
			l = readLayout(f, vt)
		}
		streams = append(streams, stream{w, l})
	}
	return restore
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

// terminalLayout is a terminal's layout from its size as read: bold unless
// NO_COLOR is set to anything, TERM is dumb or the console shows no escape
// sequences.
func terminalLayout(cols int, err error, vt bool) layout {
	if err != nil || cols <= 0 {
		cols = 80
	}
	return layout{on: true, width: cols, bold: vt && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"}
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
	if unicode.In(r, unicode.Mn, unicode.Me) || r >= 0x200b && r <= 0x200d || r == 0x2060 || r >= 0xfe00 && r <= 0xfe0f {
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

// fit splits s after its longest start that takes at most n cells by
// cutCells; the marks and zero-width characters after the last character
// taken stay with it.
func fit(s string, n int) (head, rest string) {
	used := 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		c := runeCells(r, size, true)
		if c > 0 && used+c > n {
			return s[:i], s[i:]
		}
		used += c
		i += size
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
// indent); a word longer than a line is broken where the line ends, and a
// character wider than the line goes on a line of its own. Tabs become
// spaces, and the spaces at a break are dropped. With no width (cols 0 or
// less, as off a terminal) the text is left as it is.
func wrap(text string, cols, indent int) string {
	if cols <= 0 {
		return text
	}
	next := max(cols-indent, 1) // the room on a line after the first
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
		for n > room {
			head, rest := fit(w, room)
			if head == "" {
				head, rest = fit(w, 2) // one character, wider than the line
			}
			if rest == "" {
				break
			}
			lines = append(lines, head)
			w, n, room = rest, cutCells(rest), next
		}
		line, used, fresh = w, n, false
	}
	lines = append(lines, line)
	return strings.Join(lines, "\n"+strings.Repeat(" ", indent))
}

// columns lays out rows of fixed fields, each padded by cells to the widest
// in its column, two spaces apart, and then the row's free text from free,
// left as it is; a row without free text ends at its last field.
func columns(rows [][]string, free []string) []string {
	var widths []int
	for _, r := range rows {
		for i, f := range r {
			if i == len(widths) {
				widths = append(widths, 0)
			}
			widths[i] = max(widths[i], cells(f))
		}
	}
	var out []string
	for i, r := range rows {
		var b strings.Builder
		for j, w := range widths {
			f := ""
			if j < len(r) {
				f = r[j]
			}
			if j > 0 {
				b.WriteString("  ")
			}
			b.WriteString(f + strings.Repeat(" ", w-cells(f)))
		}
		line := b.String()
		if i < len(free) && free[i] != "" {
			line += "  " + free[i]
		} else {
			line = strings.TrimRight(line, " ")
		}
		out = append(out, line)
	}
	return out
}
