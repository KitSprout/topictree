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
	} {
		got := cut(c.s, c.n)
		if got != c.want {
			t.Errorf("cut(%q, %d) = %q, want %q", c.s, c.n, got, c.want)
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
		free []string
		want []string
	}{
		{nil, nil, nil},
		{[][]string{{"D1", "todo"}, {"D12", "waiting"}}, []string{"first", "second"},
			[]string{"D1   todo     first", "D12  waiting  second"}},
		// Padded by cells: CJK and fullwidth take two, a combining mark none,
		// an Ambiguous character one.
		{[][]string{{"中文"}, {"ab"}, {"Ａ"}}, []string{"t", "u", "v"},
			[]string{"中文  t", "ab    u", "Ａ    v"}},
		{[][]string{{termCombined}, {"ab"}}, []string{"t", "u"},
			[]string{termCombined + "   t", "ab  u"}},
		{[][]string{{"—"}, {"ab"}}, []string{"t", "u"},
			[]string{"—   t", "ab  u"}},
		{[][]string{{termEmoji}, {termFamily}}, []string{"t", "u"},
			[]string{termEmoji + "      t", termFamily + "  u"}},
		// The free text is left as it is, however long; with none, the line
		// ends at its last field.
		{[][]string{{"a", "b"}, {"ccc", "d"}}, []string{"x\ty  z", ""},
			[]string{"a    b  x\ty  z", "ccc  d"}},
		// A row with fewer fields is padded as if the rest were empty.
		{[][]string{{"a", "bb"}, {"c"}}, []string{"t", "u"},
			[]string{"a  bb  t", "c      u"}},
		// Invalid UTF-8 counts 1 a byte.
		{[][]string{{"\xff\xff"}, {"a"}}, []string{"t", "u"},
			[]string{"\xff\xff  t", "a   u"}},
	} {
		got := columns(c.rows, c.free)
		if strings.Join(got, "\n") != strings.Join(c.want, "\n") || len(got) != len(c.want) {
			t.Errorf("columns(%q, %q) =\n%q, want\n%q", c.rows, c.free, got, c.want)
		}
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

// keepStreams puts the layouts and the console switch back after the test.
func keepStreams(t *testing.T) {
	t.Helper()
	was, wasSwitch := streams, vtSwitch
	t.Cleanup(func() { streams, vtSwitch = was, wasSwitch })
}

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
	for _, w := range []io.Writer{&bytes.Buffer{}, io.Discard, nil} {
		if got := layoutOf(w); got != (layout{}) {
			t.Errorf("%T: %+v, want the plain layout", w, got)
		}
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
