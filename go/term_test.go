package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
)

// The texts the width tests share.
const (
	termCombined = "e\u0301"                             // e and a combining acute accent
	termAmbig    = "—…·“"                                // East Asian Ambiguous: one cell, two when cutting
	termEmoji    = "😀"                                   // wide
	termFamily   = "👨\u200d👩\u200d👧"                     // a ZWJ sequence: three wide emoji joined
	termZero     = "a\u200bb\u200cc\u200dd\u2060e\ufe0f" // the zero-width characters
	termSpacing  = "\u0915\u093e"                        // Devanagari ka and the vowel sign aa, a spacing mark (Mc)
)

func TestTermCells(t *testing.T) {
	for _, c := range []struct {
		s          string
		cells, cut int
	}{
		{"", 0, 0},
		{"abc", 3, 3},
		{"中文", 4, 4},
		{"ＡＢ", 4, 4}, // fullwidth
		{termCombined, 1, 1},
		{termCombined + termCombined, 2, 2},
		{"\u20dd", 0, 0}, // an enclosing mark (Me)
		{termAmbig, 4, 8},
		{termEmoji, 2, 2},
		{termFamily, 6, 6},
		{termZero, 5, 5},
		{termSpacing, 2, 2}, // a spacing mark keeps its cell
		{"a\tb", 3, 3},
		{"a\xffb", 3, 3},     // an invalid byte counts 1
		{"\xe4\xb8", 2, 2},   // a cut-off CJK character: two invalid bytes
		{"\ufffd", 1, 2},     // the replacement character itself is Ambiguous
		{"x中—e\u0301", 5, 6}, // mixed
	} {
		if got := cells(c.s); got != c.cells {
			t.Errorf("cells(%q) = %d, want %d", c.s, got, c.cells)
		}
		if got := cutCells(c.s); got != c.cut {
			t.Errorf("cutCells(%q) = %d, want %d", c.s, got, c.cut)
		}
	}
}

func TestTermCut(t *testing.T) {
	long := strings.Repeat("abcdefghij", 10) // 100 cells
	for _, c := range []struct {
		s    string
		n    int
		want string
	}{
		// No width (not a terminal): the line as it is, tabs too.
		{"a\tb", 0, "a\tb"},
		{long, -1, long},
		// ASCII at the widths 1, 2, 3, 20 and 80.
		{"hello", 1, "."},
		{"hello", 2, ".."},
		{"hello", 3, "..."},
		{"hi", 1, "."},
		{"hi", 2, "hi"},
		{"abc", 3, "abc"},
		{"hello world", 8, "hello..."},
		{long, 20, "abcdefghijabcdefg..."},
		{long, 80, long[:77] + "..."},
		{long[:80], 80, long[:80]},
		// CJK and fullwidth: never half a character.
		{"一二三四五六七八九十一二", 20, "一二三四五六七八..."},
		{"一二三四五六七八九十", 20, "一二三四五六七八九十"},
		{"a中中", 4, "a..."},
		{"中文", 3, "..."},
		{"中", 2, "中"},
		{"中文", 2, ".."},
		{"ＡＢＣ", 5, "Ａ..."},
		// A combining mark stays with its letter.
		{strings.Repeat(termCombined, 5), 4, termCombined + "..."},
		{strings.Repeat(termCombined, 5), 5, strings.Repeat(termCombined, 5)},
		{"abc" + termCombined + "fgh", 7, "abc" + termCombined + "fgh"},
		{"abc" + termCombined + "fgh", 6, "abc..."},
		// Ambiguous counts 2 when cutting, so a line of them is cut early.
		{"——————————", 20, "——————————"},
		{"———————————", 20, "————————..."},
		{"a—b", 3, "..."},
		{"a…", 3, "a…"},
		// Emoji and a ZWJ sequence: a cut never ends in a joiner.
		{termEmoji + termEmoji + termEmoji, 5, termEmoji + "..."},
		{termFamily + " family", 6, "👨..."},
		{termFamily, 6, termFamily},
		// A tab on a cut line becomes one space.
		{"a\tb", 80, "a b"},
		{"a\tbcdef", 5, "a ..."},
		// Invalid UTF-8 counts 1 a byte and is kept as it is.
		{"ab\xffcd", 4, "a..."},
		{"\xff\xff\xff\xff\xff", 4, "\xff..."},
		{"\xff\xff\xff", 3, "\xff\xff\xff"},
		// A spacing mark keeps its cell and stays with its letter: the cut
		// comes before the letter when the two do not fit.
		{termSpacing + "xyz", 5, termSpacing + "xyz"},
		{termSpacing + "xyz", 4, "..."},
		{"ab" + termSpacing + "xyz", 5, "ab..."},
		{termSpacing + termSpacing + "xyz", 6, termSpacing + "..."},
	} {
		got, truncated := cut(c.s, c.n)
		if got != c.want {
			t.Errorf("cut(%q, %d) = %q, want %q", c.s, c.n, got, c.want)
		}
		if wantTruncated := c.n > 0 && cutCells(c.s) > c.n; truncated != wantTruncated {
			t.Errorf("cut(%q, %d) truncated = %t, want %t", c.s, c.n, truncated, wantTruncated)
		}
		if c.n > 0 && cutCells(got) > c.n {
			t.Errorf("cut(%q, %d) = %q takes %d cells", c.s, c.n, got, cutCells(got))
		}
	}
}

func TestTermWrap(t *testing.T) {
	for _, c := range []struct {
		text          string
		width, indent int
		want          string
	}{
		// No width (not a terminal): the text as it is.
		{"one two three four", 0, 2, "one two three four"},
		{"a\tb", 0, 0, "a\tb"},
		// A hanging indent.
		{"one two three four", 9, 2, "one two\n  three\n  four"},
		{"one two three four", 80, 4, "one two three four"},
		{"Decisions in force: D1 the first, D2 the second, D3 the third", 20, 4,
			"Decisions in force:\n    D1 the first, D2\n    the second, D3\n    the third"},
		// A word longer than a line is broken at its edge.
		{"abcdefghij", 4, 0, "abcd\nefgh\nij"},
		{"ab abcdefgh", 4, 1, "ab\n abc\n def\n gh"},
		// The widths 1, 2 and 3.
		{"abc", 1, 0, "a\nb\nc"},
		{"ab cd", 2, 0, "ab\ncd"},
		{"ab cd", 3, 0, "ab\ncd"},
		{"a b c", 3, 0, "a b\nc"},
		// CJK and fullwidth: never half a character; a character wider than
		// the line still goes on a line of its own.
		{"一二三四五", 4, 0, "一二\n三四\n五"},
		{"一二三四五", 3, 0, "一\n二\n三\n四\n五"},
		{"一二", 1, 0, "一\n二"},
		{"ＡＢＣ", 4, 2, "ＡＢ\n  Ｃ"},
		// A combining mark stays with its letter.
		{strings.Repeat(termCombined, 3), 2, 0, termCombined + termCombined + "\n" + termCombined},
		// Ambiguous counts 2.
		{"—— ——", 4, 0, "——\n——"},
		{termAmbig, 80, 0, termAmbig},
		// Emoji and a ZWJ sequence.
		{termEmoji + termEmoji + termEmoji, 4, 1, termEmoji + termEmoji + "\n " + termEmoji},
		{termFamily + " ok", 6, 0, termFamily + "\nok"},
		// Tabs become spaces; the spaces at a break are dropped.
		{"a\tb", 80, 0, "a b"},
		{"aaa  bbb", 3, 0, "aaa\nbbb"},
		{"a  b", 80, 0, "a  b"},
		// Invalid UTF-8 counts 1 a byte.
		{"\xff\xff \xff", 2, 0, "\xff\xff\n\xff"},
		// A spacing mark stays with its letter.
		{termSpacing + termSpacing + termSpacing, 3, 0, termSpacing + "\n" + termSpacing + "\n" + termSpacing},
		// The indent leaves a line after the first two cells at least.
		{"a b", 2, 2, "a\nb"},
		{"a b", 1, 3, "a\nb"},
		{"a 中", 3, 2, "a\n 中"},
		{"ab 中", 4, 2, "ab\n  中"},
		{"a b", 3, -1, "a b"},
		// No empty last line; nothing in, nothing out.
		{"abc ", 3, 0, "abc"},
		{"abc ", 10, 0, "abc "},
		{"", 5, 2, ""},
		// A cluster wider than a line after the first but not than the whole
		// line takes less indent; one wider than the whole line is broken
		// between its characters.
		{"a " + termSpacing + "\u093e", 3, 1, "a\n" + termSpacing + "\u093e"},
		{"a " + termSpacing, 3, 2, "a\n " + termSpacing},
		{termSpacing + "\u093e\u093e", 3, 0, termSpacing + "\u093e\n\u093e"},
		{"x " + termSpacing + "\u093e\u093e", 3, 1, "x\n " + termSpacing + "\n \u093e\u093e"},
		{"x " + termSpacing + "\u093e\u093e\u093e\u093e", 4, 1, "x\n " + termSpacing + "\u093e\n \u093e\u093e\u093e"},
	} {
		got := wrap(c.text, c.width, c.indent)
		if got != c.want {
			t.Errorf("wrap(%q, %d, %d) = %q, want %q", c.text, c.width, c.indent, got, c.want)
			continue
		}
		if c.width <= 1 {
			continue
		}
		for _, l := range strings.Split(got, "\n") {
			if cutCells(l) > c.width {
				t.Errorf("wrap(%q, %d, %d): the line %q takes %d cells", c.text, c.width, c.indent, l, cutCells(l))
			}
		}
	}
}

func TestTermColumns(t *testing.T) {
	for _, c := range []struct {
		rows [][]string
		want []string
	}{
		{nil, nil},
		{[][]string{{"D1", "todo", "first"}, {"D12", "waiting", "second"}},
			[]string{"D1   todo     first", "D12  waiting  second"}},
		// Padded by cells: CJK and fullwidth take two, a combining mark none,
		// an Ambiguous character one.
		{[][]string{{"中文", "t"}, {"ab", "u"}, {"Ａ", "v"}},
			[]string{"中文  t", "ab    u", "Ａ    v"}},
		{[][]string{{termCombined, "t"}, {"ab", "u"}},
			[]string{termCombined + "   t", "ab  u"}},
		{[][]string{{termSpacing, "t"}, {"abc", "u"}},
			[]string{termSpacing + "   t", "abc  u"}},
		{[][]string{{"—", "t"}, {"ab", "u"}},
			[]string{"—   t", "ab  u"}},
		{[][]string{{termEmoji, "t"}, {termFamily, "u"}},
			[]string{termEmoji + "      t", termFamily + "  u"}},
		// The free field is left as it is, however long; an empty one leaves
		// no trailing spaces.
		{[][]string{{"a", "b", "x\ty  z "}, {"ccc", "d", ""}},
			[]string{"a    b  x\ty  z", "ccc  d"}},
		// A row with fewer fixed fields is padded as if the rest were empty; a
		// row holding only its free field prints it alone.
		{[][]string{{"a", "bb", "t"}, {"c", "u"}, {"only free  "}, {}},
			[]string{"a  bb  t", "c      u", "only free", ""}},
		// Invalid UTF-8 counts 1 a byte.
		{[][]string{{"\xff\xff", "t"}, {"a", "u"}},
			[]string{"\xff\xff  t", "a   u"}},
	} {
		got := columns(c.rows)
		if strings.Join(got, "\n") != strings.Join(c.want, "\n") || len(got) != len(c.want) {
			t.Errorf("columns(%q) =\n%q, want\n%q", c.rows, got, c.want)
		}
	}
}

// A main line is cut at the terminal's width less one, and at one cell at
// least; off a terminal it is left as it is.
func TestTermMainLine(t *testing.T) {
	long := strings.Repeat("abcdefghij", 10)
	for _, c := range []struct {
		l    layout
		s    string
		want string
	}{
		{layout{}, long, long},
		{layout{}, "a\tb", "a\tb"},
		{layout{on: true, width: 1}, "hello", "."},
		{layout{on: true, width: 2}, "hello", "."},
		{layout{on: true, width: 3}, "hello", ".."},
		{layout{on: true, width: 80}, long, long[:76] + "..."},
		{layout{on: true, width: 80}, long[:79], long[:79]},
		{layout{on: true, width: 80}, "a\tb", "a b"},
	} {
		if got := c.l.mainLine(c.s); got != c.want {
			t.Errorf("%+v.mainLine(%q) = %q, want %q", c.l, c.s, got, c.want)
		}
	}
}

// A long unbroken field is wrapped reading each character once: a hundred
// thousand characters at a width of ten take no time.
func TestTermWrapLongField(t *testing.T) {
	w := strings.Repeat("a", 100000)
	lines := strings.Split(wrap(w, 10, 0), "\n")
	if len(lines) != 10000 || lines[0] != "aaaaaaaaaa" || lines[9999] != "aaaaaaaaaa" {
		t.Errorf("%d lines, the first %q", len(lines), lines[0])
	}
}

func TestTermHeading(t *testing.T) {
	for _, c := range []struct {
		l    layout
		s    string
		want string
	}{
		{layout{}, "Decisions", "Decisions"},
		{layout{on: true, width: 80}, "Decisions", "Decisions"},
		{layout{on: true, width: 80, bold: true}, "Decisions", "\x1b[1mDecisions\x1b[0m"},
		{layout{on: true, width: 20, bold: true}, "決定 " + termCombined, "\x1b[1m決定 " + termCombined + "\x1b[0m"},
	} {
		if got := c.l.heading(c.s); got != c.want {
			t.Errorf("%+v.heading(%q) = %q, want %q", c.l, c.s, got, c.want)
		}
	}
}

// The layout of a terminal: its width, 80 when it cannot be read, and bold
// only when NO_COLOR is empty or unset, TERM is not dumb and the console
// shows escape sequences.
func TestTermLayoutRules(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("NO_COLOR", "")
	if got, want := terminalLayout(120, nil, true), (layout{on: true, width: 120, bold: true}); got != want {
		t.Errorf("NO_COLOR empty: %+v, want %+v", got, want)
	}
	os.Unsetenv("NO_COLOR") // t.Setenv puts it back
	if got, want := terminalLayout(120, nil, true), (layout{on: true, width: 120, bold: true}); got != want {
		t.Errorf("NO_COLOR unset: %+v, want %+v", got, want)
	}
	if got, want := terminalLayout(120, nil, false), (layout{on: true, width: 120}); got != want {
		t.Errorf("no escape sequences: %+v, want %+v", got, want)
	}
	for _, v := range []string{"1", "0", "false"} {
		t.Setenv("NO_COLOR", v)
		if got, want := terminalLayout(100, nil, true), (layout{on: true, width: 100}); got != want {
			t.Errorf("NO_COLOR=%s: %+v, want %+v", v, got, want)
		}
	}
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "dumb")
	if got, want := terminalLayout(100, nil, true), (layout{on: true, width: 100}); got != want {
		t.Errorf("TERM=dumb: %+v, want %+v", got, want)
	}
	t.Setenv("TERM", "")
	if got, want := terminalLayout(100, nil, true), (layout{on: true, width: 100, bold: true}); got != want {
		t.Errorf("TERM empty: %+v, want %+v", got, want)
	}
	for _, c := range []struct {
		cols int
		err  error
	}{{0, errors.New("not a console")}, {120, errors.New("not a console")}, {0, nil}, {-1, nil}} {
		if got := terminalLayout(c.cols, c.err, true); got.width != 80 || !got.on {
			t.Errorf("size %d, %v: %+v, want the width 80", c.cols, c.err, got)
		}
	}
}

// A regular file and a pipe are not terminals: their layout is the plain one.
func TestTermFileAndPipeArePlain(t *testing.T) {
	t.Setenv("TERM", "xterm")
	t.Setenv("NO_COLOR", "")
	f, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	for _, x := range []*os.File{f, r, w} {
		if got := readLayout(x, true); got != (layout{}) {
			t.Errorf("%s: %+v, want the plain layout", x.Name(), got)
		}
	}
}

// keepStreams puts the layouts, the console switch and its restore back after
// the test.
func keepStreams(t *testing.T) {
	t.Helper()
	was, wasSwitch, wasBack := streams, vtSwitch, consoleBack
	t.Cleanup(func() { streams, vtSwitch, consoleBack = was, wasSwitch, wasBack })
}

// sliceWriter is a writer whose type cannot be compared.
type sliceWriter []byte

func (sliceWriter) Write(p []byte) (int, error) { return len(p), nil }

// holderWriter is a writer whose type can be compared but whose value cannot
// when its field holds a slice.
type holderWriter struct{ v any }

func (holderWriter) Write(p []byte) (int, error) { return len(p), nil }

// A writer gets the layout read for it; any other writer, the plain one. say
// under --json writes to stderr and gets stderr's layout.
func TestTermLayoutOfWriter(t *testing.T) {
	keepStreams(t)
	out, errOut := captureStd(t)
	outL := layout{on: true, width: 100, bold: true}
	errL := layout{on: true, width: 60}
	streams = []stream{{out, outL}, {errOut, errL}}
	if got := layoutOf(std.out); got != outL {
		t.Errorf("stdout: %+v", got)
	}
	if got := layoutOf(std.err); got != errL {
		t.Errorf("stderr: %+v", got)
	}
	if got := layoutOf(std.say); got != outL {
		t.Errorf("say: %+v", got)
	}
	restore := std.sayInto(std.err) // as --json does
	if got := layoutOf(std.say); got != errL {
		t.Errorf("say under --json: %+v, want stderr's", got)
	}
	restore()
	for _, w := range []io.Writer{&bytes.Buffer{}, io.Discard, nil, sliceWriter{}} {
		if got := layoutOf(w); got != (layout{}) {
			t.Errorf("%T: %+v, want the plain layout", w, got)
		}
	}
	// A writer that cannot be compared is never matched, even against one
	// of its own type: the plain layout, and no panic.
	streams = append(streams, stream{sliceWriter{}, outL})
	if got := layoutOf(sliceWriter{}); got != (layout{}) {
		t.Errorf("a writer that cannot be compared: %+v", got)
	}
	// Nor is a writer whose value holds a slice behind an interface, whether
	// it is asked about or was read.
	streams = append(streams, stream{holderWriter{[]byte("x")}, outL}, stream{holderWriter{1}, errL})
	for _, w := range []io.Writer{holderWriter{[]byte("x")}, holderWriter{[]byte("y")}} {
		if got := layoutOf(w); got != (layout{}) {
			t.Errorf("a writer holding a slice: %+v", got)
		}
	}
	if got := layoutOf(holderWriter{1}); got != errL {
		t.Errorf("a writer holding a number: %+v, want its layout", got)
	}
}

// The console is put back once, however often its restore is called: by
// run()'s return and by an exit that skips it.
func TestTermConsoleBackOnce(t *testing.T) {
	keepStreams(t)
	captureStd(t)
	f, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	std.out, std.say = f, f
	restored := 0
	vtSwitch = func(_ *os.File, turnOn bool) (bool, func()) {
		if !turnOn {
			return false, func() {}
		}
		return true, func() { restored++ }
	}
	streams = nil
	back := readLayouts()
	back()
	consoleBack()
	back()
	readLayouts()() // read already: the same restore
	if restored != 1 {
		t.Errorf("restored %d times, want once", restored)
	}
}

// The layouts are read once per process: what is read (or what a test set)
// stays. Writers that are not files get the plain layout.
func TestTermLayoutsReadOnce(t *testing.T) {
	keepStreams(t)
	captureStd(t)
	set := []stream{{std.out, layout{on: true, width: 33, bold: true}}}
	streams = set
	readLayouts()()
	if len(streams) != 1 || streams[0] != set[0] {
		t.Errorf("a second read replaced the layouts: %+v", streams)
	}
	streams = nil
	readLayouts()()
	if streams == nil || layoutOf(std.out) != (layout{}) || layoutOf(std.err) != (layout{}) {
		t.Errorf("buffers: %+v", streams)
	}
}

// run() reads the layouts, and the console's mode is put back when it
// returns, whether the command finished or stopped.
func TestTermRunReadsLayoutsAndRestoresConsole(t *testing.T) {
	keepStreams(t)
	_, errOut := captureStd(t)
	isolateConfig(t)
	f, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	std.out, std.say = f, f
	switched, restored := 0, 0
	vtSwitch = func(g *os.File, turnOn bool) (bool, func()) {
		if g != f || !turnOn {
			return false, func() {}
		}
		switched++
		return true, func() { restored++ }
	}
	streams = nil
	if code := run([]string{"version"}); code != 0 {
		t.Fatalf("version: exit %d, %s", code, errOut)
	}
	if streams == nil || layoutOf(f) != (layout{}) {
		t.Errorf("run() did not read the layouts, or a file got a terminal's: %+v", streams)
	}
	if switched != 1 || restored != 1 {
		t.Errorf("after a command that finished: switched %d, restored %d", switched, restored)
	}
	consoleBack()
	if restored != 1 {
		t.Errorf("an exit after run() returned restored again: %d", restored)
	}
	run([]string{"version"})
	if switched != 1 || restored != 1 {
		t.Errorf("a second run read the layouts again: switched %d, restored %d", switched, restored)
	}
	streams = nil
	if code := run([]string{"usage", "--no-such-option"}); code != 1 {
		t.Fatalf("a refused call: exit %d, %s", code, errOut)
	}
	if switched != 2 || restored != 2 {
		t.Errorf("after a command that stopped: switched %d, restored %d", switched, restored)
	}
}

// columnsParts joined is columns, for every row shape columns takes.
func TestTermColumnsParts(t *testing.T) {
	rows := [][]string{{"D1", "todo", "first"}, {"D12", "waiting", "second  "}, {"c", "u"}, {"only free  "}, {}, {"a", "b", ""}}
	parts := columnsParts(rows)
	want := columns(rows)
	if len(parts) != len(want) {
		t.Fatalf("columnsParts gave %d rows, columns %d", len(parts), len(want))
	}
	for i, p := range parts {
		if got := strings.TrimRight(p.prefix+p.free, " "); got != want[i] {
			t.Errorf("row %d: parts join to %q, columns gave %q", i, got, want[i])
		}
	}
	if parts[0].prefix != "D1   todo     " || parts[0].free != "first" {
		t.Errorf("row 0 parts = %q", parts[0])
	}
	if parts[3].prefix != "" || parts[3].free != "only free  " {
		t.Errorf("row 3 parts = %q", parts[3])
	}
}

// termOn is the terminal layout whose line limit (width less one) is lim.
func termOn(lim int) layout { return layout{on: true, width: lim + 1} }

func termMax(lines []string) int {
	m := 0
	for _, s := range lines {
		m = max(m, cutCells(s))
	}
	return m
}

func TestTermFitRowOffTerminal(t *testing.T) {
	p := rowParts{prefix: "home  decision  ", free: "a\ttitle " + strings.Repeat("x", 200)}
	got, cutDone := layout{}.fitRow(p, "[todo]", "id-1", "    ")
	want := strings.TrimRight(p.prefix+p.free, " ") + "  [todo]  id-1"
	if len(got) != 1 || got[0] != want || cutDone {
		t.Errorf("off a terminal = %q %v, want %q", got, cutDone, want)
	}
	// Each empty part leaves no gap and no trailing space.
	for _, c := range []struct{ free, marks, id, want string }{
		{"t", "", "id", "p  t  id"},
		{"t", "[m]", "", "p  t  [m]"},
		{"", "[m]", "id", "p  [m]  id"},
		{"", "", "id", "p  id"},
		{"t", "", "", "p  t"},
		{"", "", "", "p"},
	} {
		got, _ := layout{}.fitRow(rowParts{prefix: "p  ", free: c.free}, c.marks, c.id, "  ")
		if len(got) != 1 || got[0] != c.want {
			t.Errorf("fitRow(%q,%q,%q) = %q, want %q", c.free, c.marks, c.id, got, c.want)
		}
	}
	// A padded prefix keeps its padding before the marks when the free text is
	// empty, and the free text keeps its own trailing spaces.
	for _, c := range []struct{ prefix, free, marks, id, want string }{
		{"p     ", "", "[m]", "id", "p     [m]  id"},
		{"p     ", "", "", "id", "p     id"},
		{"p     ", "t ", "[m]", "id", "p     t   [m]  id"},
	} {
		got, _ := layout{}.fitRow(rowParts{prefix: c.prefix, free: c.free}, c.marks, c.id, "  ")
		if len(got) != 1 || got[0] != c.want {
			t.Errorf("fitRow(%q,%q,%q,%q) = %q, want %q", c.prefix, c.free, c.marks, c.id, got, c.want)
		}
	}
	// The plain line is what columns gives for the same fields.
	rows := [][]string{{"home", "decision", "title"}, {"x", "y", "z"}}
	for i, p := range columnsParts(rows) {
		got, _ := layout{}.fitRow(p, "", "", "")
		if got[0] != columns(rows)[i] {
			t.Errorf("row %d: %q, columns %q", i, got[0], columns(rows)[i])
		}
	}
}

func TestTermFitRowFits(t *testing.T) {
	p := rowParts{prefix: "home  ", free: "title"}
	plain := "home  title  [todo]  id-1"
	lim := cutCells(plain)
	got, cutDone := termOn(lim).fitRow(p, "[todo]", "id-1", "    ")
	if len(got) != 1 || got[0] != plain || cutDone {
		t.Errorf("exact fit = %q %v", got, cutDone)
	}
	// One cell less: the free text is 5 cells and the room is too small for
	// a cut title, so the tail goes below.
	got, cutDone = termOn(lim-1).fitRow(p, "[todo]", "id-1", "    ")
	if len(got) != 2 || got[0] != "home  title" || got[1] != "    [todo]  id-1" || cutDone {
		t.Errorf("one cell short = %q %v", got, cutDone)
	}
	// An empty tail is cut as fitMainLine cuts.
	long := rowParts{prefix: "home  ", free: strings.Repeat("a", 50)}
	lim = cutCells(long.prefix+long.free) / 2
	got, cutDone = termOn(lim).fitRow(long, "", "", "    ")
	wantLine, wantCut := termOn(lim).fitMainLine("home  " + strings.Repeat("a", 50))
	if len(got) != 1 || got[0] != wantLine || cutDone != wantCut || !cutDone {
		t.Errorf("empty tail = %q %v, want %q %v", got, cutDone, wantLine, wantCut)
	}
}

func TestTermFitRowCutTitle(t *testing.T) {
	prefix, marks, id := "home  ", "[todo]", "20261122-080000-nas-0006"
	tail := marks + "  " + id
	for _, c := range []struct{ name, free string }{
		{"ascii", strings.Repeat("abcde ", 20)},
		{"cjk", strings.Repeat("標題文字", 20)},
		{"combining", strings.Repeat("e"+termCombined, 40)},
		{"ambiguous", strings.Repeat("—", 60)},
	} {
		for _, room := range []int{minTitleCells, minTitleCells + 1, minTitleCells + 7} {
			lim := cutCells(prefix) + room + 2 + cutCells(tail)
			got, cutDone := termOn(lim).fitRow(rowParts{prefix: prefix, free: c.free}, marks, id, "    ")
			if len(got) != 1 || !cutDone {
				t.Fatalf("%s room %d: %q %v, want one cut line", c.name, room, got, cutDone)
			}
			if !strings.HasSuffix(got[0], "...  "+tail) || !strings.HasPrefix(got[0], prefix) {
				t.Errorf("%s room %d: %q lacks the dots or the tail", c.name, room, got[0])
			}
			if cutCells(got[0]) > lim || cutCells(got[0]) < lim-1 {
				t.Errorf("%s room %d: %d cells, limit %d", c.name, room, cutCells(got[0]), lim)
			}
			want, _ := cut(c.free, room)
			if got[0] != prefix+want+"  "+tail {
				t.Errorf("%s room %d: %q, want the title cut as cut does", c.name, room, got[0])
			}
		}
	}
}

// An Ambiguous character counts 2 wherever fitRow measures: the plain line,
// the room of the title and the line the tail has to itself.
func TestTermFitRowAmbiguous(t *testing.T) {
	prefix, marks, id, next := "home  ", "[todo —]", "id-1", "    "
	tail := marks + "  " + id
	if cutCells(marks) != cells(marks)+1 {
		t.Fatalf("%q has no Ambiguous character", marks)
	}
	// The plain line.
	p := rowParts{prefix: prefix, free: "title"}
	lim := cutCells(prefix + "title  " + tail)
	if got, _ := termOn(lim).fitRow(p, marks, id, next); len(got) != 1 {
		t.Errorf("plain line at its limit = %q", got)
	}
	if got, _ := termOn(lim-1).fitRow(p, marks, id, next); len(got) != 2 {
		t.Errorf("plain line one cell short = %q", got)
	}
	// The room of the title.
	long := rowParts{prefix: prefix, free: strings.Repeat("abcde ", 20)}
	lim = cutCells(prefix) + minTitleCells + 2 + cutCells(tail)
	if got, _ := termOn(lim).fitRow(long, marks, id, next); len(got) != 1 {
		t.Errorf("room == minTitleCells = %q", got)
	}
	if got, _ := termOn(lim-1).fitRow(long, marks, id, next); len(got) != 2 {
		t.Errorf("room == minTitleCells-1 = %q", got)
	}
	// The tail's own line.
	lim = cutCells(next + tail)
	if got, _ := termOn(lim).fitRow(p, marks, id, next); len(got) != 2 || got[1] != next+tail {
		t.Errorf("tail on its own line = %q", got)
	}
	if got, _ := termOn(lim-1).fitRow(p, marks, id, next); got[len(got)-1] == next+tail {
		t.Errorf("tail one cell too wide for its own line = %q", got)
	}
}

func TestTermFitRowBoundary(t *testing.T) {
	prefix, marks, id := "home  ", "[todo]", "id-123456789"
	free := strings.Repeat("abcdefgh ", 20)
	tail := marks + "  " + id
	p := rowParts{prefix: prefix, free: free}
	lim := cutCells(prefix) + minTitleCells + 2 + cutCells(tail)
	got, cutDone := termOn(lim).fitRow(p, marks, id, "    ")
	if len(got) != 1 || !cutDone || cutCells(got[0]) > lim {
		t.Errorf("room == minTitleCells: %q %v", got, cutDone)
	}
	got, cutDone = termOn(lim-1).fitRow(p, marks, id, "    ")
	if len(got) != 2 || !cutDone || got[1] != "    "+tail {
		t.Fatalf("room == minTitleCells-1: %q %v", got, cutDone)
	}
	first, _ := cut(strings.TrimRight(prefix+free, " "), lim-1)
	if got[0] != first || termMax(got) > lim-1 {
		t.Errorf("first line %q, want %q", got[0], first)
	}
	// A title that fits whole above the tail is not cut.
	short := rowParts{prefix: prefix, free: "ab"}
	got, cutDone = termOn(cutCells("    "+tail)).fitRow(short, marks, id, "    ")
	if len(got) != 2 || cutDone || got[0] != "home  ab" {
		t.Errorf("short title = %q %v", got, cutDone)
	}
}

func TestTermFitRowEmptyParts(t *testing.T) {
	// Empty free and a tail wider than the line: the marks join the text,
	// and the id stays whole on its own line.
	id0 := "20261122-080000-nas-0006"
	next0 := "    "
	own := cutCells(next0 + "[todo]  " + id0) // the least limit at which the tail has its own line
	lim := own - 1
	got, cutDone := termOn(lim).fitRow(rowParts{prefix: "home  decision  "}, "[todo]", id0, next0)
	if len(got) < 1 || !strings.HasSuffix(got[len(got)-1], id0) {
		t.Fatalf("empty free: id not whole: %q", got)
	}
	for _, line := range got {
		if cutCells(line) > lim && line != next0+id0 {
			t.Errorf("line %q is wider than the window", line)
		}
	}
	// Empty free and a tail that fits below: the prefix, then the tail.
	got, cutDone = termOn(own).fitRow(rowParts{prefix: "home  decision  "}, "[todo]", id0, next0)
	if cutDone || len(got) != 2 || got[0] != "home  decision" || got[1] != next0+"[todo]  "+id0 {
		t.Errorf("empty free, tail below = %q %v", got, cutDone)
	}
	// Empty free and a padded prefix on a line too wide: the tail goes below
	// when it fits, and the line above keeps no padding.
	pad := rowParts{prefix: "2026-11-11  note    "}
	tailPad := "[session abc]  " + id0
	plainPad := cutCells(pad.prefix + tailPad)
	got, cutDone = termOn(plainPad).fitRow(pad, "[session abc]", id0, next0)
	if cutDone || len(got) != 1 || got[0] != pad.prefix+tailPad {
		t.Errorf("padded prefix, exact fit = %q %v", got, cutDone)
	}
	got, cutDone = termOn(plainPad-1).fitRow(pad, "[session abc]", id0, next0)
	if cutDone || len(got) != 2 || got[0] != "2026-11-11  note" || got[1] != next0+tailPad {
		t.Errorf("padded prefix, one column less = %q %v", got, cutDone)
	}
	// Empty marks: the tail is the id.
	id := id0
	row := rowParts{prefix: "home  ", free: strings.Repeat("w", 50)}
	got, _ = termOn(cutCells("  "+id)).fitRow(row, "", id, "  ")
	if len(got) != 2 || got[1] != "  "+id {
		t.Errorf("empty marks = %q", got)
	}
	// Empty marks and id: as fitMainLine.
	l := termOn(cutCells(row.prefix+row.free) / 2)
	got, cutDone = l.fitRow(row, "", "", "  ")
	wl, wc := l.fitMainLine(row.prefix + row.free)
	if len(got) != 1 || got[0] != wl || cutDone != wc {
		t.Errorf("empty tail = %q %v, want %q %v", got, cutDone, wl, wc)
	}
	// Empty marks, id and free: the prefix alone.
	got, _ = l.fitRow(rowParts{prefix: "home  "}, "", "", "  ")
	if len(got) != 1 || got[0] != "home" {
		t.Errorf("prefix only = %q", got)
	}
}

func TestTermFitRowMarksTooWide(t *testing.T) {
	prefix := "home  "
	free := strings.Repeat("title ", 10)
	marks := "[review 2026-11-15, due, replaced, closed]"
	id := "20261122-080000-nas-0006"
	next := "    "
	lim := cutCells(next+marks+"  "+id) - 1 // marks and id do not fit on a line of their own
	got, cutDone := termOn(lim).fitRow(rowParts{prefix: prefix, free: free}, marks, id, next)
	if termMax(got) > lim {
		t.Errorf("a line is wider than %d: %q", lim, got)
	}
	if !strings.HasSuffix(got[len(got)-1], id) {
		t.Errorf("the id is not whole at the end: %q", got)
	}
	if !cutDone {
		t.Errorf("the title and marks were cut but titleCut is false: %q", got)
	}
	// A short title: the marks show in the cut text, after the title.
	const room = 20 // the room the text gets once only the id is kept
	lim2 := cutCells(prefix) + 2 + cutCells(id) + room
	if lim2 >= cutCells(next+marks+"  "+id) {
		t.Fatalf("the limit %d would let the marks have their own line", lim2)
	}
	got, cutDone = termOn(lim2).fitRow(rowParts{prefix: prefix, free: "t"}, marks, id, next)
	text, _ := cut("t  "+marks, room)
	if len(got) != 1 || got[0] != prefix+text+"  "+id || cutDone || !strings.Contains(got[0], "[rev") {
		t.Errorf("marks not in the cut text: %q %v, want %q and the title whole", got, cutDone, prefix+text+"  "+id)
	}
	// Wide enough for the id and some of the marks: still no cut id.
	for w := cutCells(next+id) + 1; w <= lim+1; w++ {
		got, _ := termOn(w).fitRow(rowParts{prefix: prefix, free: free}, marks, id, next)
		if !strings.HasSuffix(got[len(got)-1], id) {
			t.Errorf("width %d: id not whole: %q", w, got)
		}
		for _, s := range got {
			if cutCells(s) > w && s != next+id { // w is the limit here
				t.Errorf("width %d: %q too wide", w, s)
			}
		}
	}
}

// TestTermFitRowMarksJoinTitleCut: when the marks join the text that may be
// cut, titleCut says whether the title itself was cut, not the marks.
func TestTermFitRowMarksJoinTitleCut(t *testing.T) {
	prefix := "home  "
	marks := "[newer than the page]"
	id := "20261122-080000-nas-0006"
	next := "    "
	own := cutCells(next + marks + "  " + id) // the marks and id need this limit on a line of their own
	// The limit that leaves the text n cells once only the id is kept.
	withRoom := func(n int) int { return cutCells(prefix) + 2 + cutCells(id) + n }
	for _, tc := range []struct {
		name  string
		title string
		lim   int
		cut   bool
	}{
		{"whole, on the line", "Short title", withRoom(cutCells("Short title") + 7), false},
		{"cut, on the line", strings.TrimSpace(strings.Repeat("title ", 6)), withRoom(minTitleCells + 2), true},
		// Under minTitleCells the text goes on a line with the prefix alone.
		{"whole, second line", "Short", cutCells(prefix+"Short  "+marks) - 6, false},
		{"cut, second line", strings.TrimSpace(strings.Repeat("title ", 8)), withRoom(minTitleCells - 2), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lim := tc.lim
			if lim >= own || lim-cutCells(prefix)-2-cutCells(marks+"  "+id) >= minTitleCells {
				t.Fatalf("test setup: limit %d does not make the marks join the text", lim)
			}
			avail := lim - cutCells(prefix) - 2 - cutCells(id) // the cells the text gets, before its cut
			if avail < minTitleCells {
				avail = lim - cutCells(prefix)
			}
			if tc.cut != (cutCells(tc.title) > avail-3) {
				t.Fatalf("test setup: title of %d cells, %d cells for the text", cutCells(tc.title), avail)
			}
			got, titleCut := termOn(lim).fitRow(rowParts{prefix: prefix, free: tc.title}, marks, id, next)
			if titleCut != tc.cut {
				t.Errorf("titleCut = %v, want %v: %q", titleCut, tc.cut, got)
			}
			if !strings.HasSuffix(got[len(got)-1], id) {
				t.Errorf("the id is not whole at the end: %q", got)
			}
			if tc.cut != !strings.HasPrefix(got[0], prefix+tc.title+"  ") {
				t.Errorf("the lines do not agree with titleCut %v: %q", tc.cut, got)
			}
		})
	}
}

func TestTermFitRowIdWiderThanWindow(t *testing.T) {
	id := strings.Repeat("i", 40)
	lim := cutCells(id) - 1
	got, _ := termOn(lim).fitRow(rowParts{prefix: "home  ", free: "a title that is long enough"}, "[todo]", id, "    ")
	if len(got) < 1 || !strings.HasSuffix(got[len(got)-1], id) {
		t.Fatalf("id cut: %q", got)
	}
	for _, s := range got[:len(got)-1] {
		if cutCells(s) > lim {
			t.Errorf("%q is wider than the limit", s)
		}
	}
	// No marks, nothing else: the id on its own line.
	got, _ = termOn(lim).fitRow(rowParts{}, "", id, "    ")
	if len(got) != 1 || got[0] != "    "+id {
		t.Errorf("id alone = %q", got)
	}
}

func TestTermFitRowTinyWidths(t *testing.T) {
	p := rowParts{prefix: "home  ", free: "a title"}
	for _, id := range []string{"", "i", "id-1"} {
		for _, marks := range []string{"", "[todo]"} {
			for w := 1; w <= 3; w++ {
				got, _ := layout{on: true, width: w}.fitRow(p, marks, id, "  ")
				lim := max(w-1, 1)
				plain, _ := layout{}.fitRow(p, marks, id, "  ")
				for i, s := range got {
					if s == plain[0] {
						t.Errorf("width %d: the uncut line was returned", w)
					}
					// Only the last line, when it holds the id, may be wider.
					last := i == len(got)-1 && id != "" && strings.HasSuffix(s, id)
					if cutCells(s) > lim && !last {
						t.Errorf("width %d marks %q id %q: %q wider than %d", w, marks, id, s, lim)
					}
				}
				if id != "" && !strings.HasSuffix(got[len(got)-1], id) {
					t.Errorf("width %d: id not whole: %q", w, got)
				}
			}
		}
	}
	for w := 1; w <= 3; w++ {
		got, _ := layout{on: true, width: w}.fitRow(p, "", "", "  ")
		want, _ := cut("home  a title", max(w-1, 1))
		if len(got) != 1 || got[0] != want {
			t.Errorf("width %d: %q, want %q", w, got, want)
		}
	}
}

func TestTermFitRowTabs(t *testing.T) {
	want := "a b  ti tle  [to do]  i d"
	l := termOn(cutCells(want))
	got, _ := l.fitRow(rowParts{prefix: "a\tb  ", free: "ti\ttle"}, "[to\tdo]", "i\td", "\t")
	if len(got) != 1 || got[0] != want {
		t.Errorf("tabs on a terminal = %q, want %q", got, want)
	}
	got, _ = termOn(cutCells(want)-1).fitRow(rowParts{prefix: "a\tb  ", free: "ti\ttle"}, "[to\tdo]", "i\td", "\t")
	if len(got) != 2 || got[1] != " [to do]  i d" {
		t.Errorf("tabs, two lines = %q", got)
	}
	for _, s := range got {
		if strings.Contains(s, "\t") {
			t.Errorf("a tab is left in %q", s)
		}
	}
	// Off a terminal tabs are left.
	got, _ = layout{}.fitRow(rowParts{free: "a\tb"}, "", "i\td", "")
	if got[0] != "a\tb  i\td" {
		t.Errorf("off a terminal = %q", got)
	}
}
