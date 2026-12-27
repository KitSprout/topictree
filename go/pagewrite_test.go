package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The parts of page writes, done and the pr branch that need no
// repository; the cases under tests/cases hold the commands themselves.

// A title that cannot be a file name is refused, by Windows' and
// Obsidian's rules; nothing is replaced.
func TestUnsafeTitle(t *testing.T) {
	for _, ok := range []string{"router", "Buy a spare disk", "報表 2026", "a.b", "v1.2 notes", "con-trol", "console"} {
		if why := unsafeTitle(ok); why != "" {
			t.Errorf("unsafeTitle(%q) = %q, want none", ok, why)
		}
	}
	for title, part := range map[string]string{
		"":             "empty",
		"a:b":          "':'",
		"a/b":          "'/'",
		`a\b`:          `'\'`,
		"what?":        "'?'",
		"a|b":          "'|'",
		"a<b":          "'<'",
		`say "hi"`:     `'"'`,
		"star*":        "'*'",
		"tab\there":    "control character",
		"C# notes":     "'#'",
		"a^b":          "'^'",
		"100%% sure":   "'%%'",
		"the [[link":   "'[['",
		"a ]] b":       "']]'",
		"ends ":        "ends with a space",
		"ends.":        "ends with a period",
		"CON":          "reserves",
		"nul":          "reserves",
		"com1":         "reserves",
		"LPT9.txt":     "reserves",
		"aux.tar.gz":   "reserves",
		"prn":          "reserves",
		"COM¹":         "reserves",
		"lpt³.txt":     "reserves",
		"con .backup":  "reserves",
		"lpt1.":        "ends with a period",
		"q\x7fdel":     "control character",
		"line\nbreak":  "control character",
		"null\x00byte": "control character",
	} {
		if why := unsafeTitle(title); !strings.Contains(why, part) {
			t.Errorf("unsafeTitle(%q) = %q, want it to name %s", title, why, part)
		}
	}
	if why := unsafeTitle(strings.Repeat("a", 120)); why != "" {
		t.Errorf("a title of 120 characters is refused: %s", why)
	}
	if why := unsafeTitle(strings.Repeat("a", 121)); !strings.Contains(why, "121 characters") {
		t.Errorf("a title of 121 characters: %q", why)
	}
	// 120 characters of three bytes each do not fit a file name's 255 bytes
	if why := unsafeTitle(strings.Repeat("報", 100)); !strings.Contains(why, "bytes") {
		t.Errorf("a title of 300 bytes: %q", why)
	}
}

// A template takes TopicTree's own placeholders; anything else in
// braces stays as written.
func TestFillHolders(t *testing.T) {
	vals := map[string]string{"title": "UPS", "date": "2026-11-16", "empty": ""}
	for in, want := range map[string]string{
		"# {title}":                 "# UPS",
		"{date} {title} {date}":     "2026-11-16 UPS 2026-11-16",
		"{{title}} stays":           "{{title}} stays",
		"{unknown} and {title}":     "{unknown} and UPS",
		"no holders":                "no holders",
		"an open { brace":           "an open { brace",
		"a {empty}value":            "a value",
		"{date:YYYY} is Obsidian's": "{date:YYYY} is Obsidian's",
	} {
		if got := fillHolders(in, vals); got != want {
			t.Errorf("fillHolders(%q) = %q, want %q", in, got, want)
		}
	}
}

// A check-in's proposal keeps the files as they were given, whatever
// bytes they hold.
func TestKeptFilesRoundTrip(t *testing.T) {
	in := []keptFile{
		{path: "Devices/nas.md", base: "0123abc", has: true, data: []byte("# NAS\n\nline \"quoted\"\r\n\ttab\n")},
		{path: "pic 1.png", base: "-", has: true, data: []byte{0, 1, 2, 255, '\n', 'p', ' ', 'x'}},
		{path: "gone.md", base: "feedbee", has: false},
		{path: "empty.md", base: "-", has: true, data: []byte{}},
	}
	out := decodeKept(encodeKept(in))
	if len(out) != len(in) {
		t.Fatalf("%d files read back, want %d", len(out), len(in))
	}
	for i := range in {
		if out[i].path != in[i].path || out[i].base != in[i].base || out[i].has != in[i].has || string(out[i].data) != string(in[i].data) {
			t.Errorf("file %d read back as %+v, want %+v", i, out[i], in[i])
		}
	}
	if encodeKept(in) != encodeKept(out) {
		t.Errorf("the text of a kept check-in is not stable")
	}
}

func TestNextID(t *testing.T) {
	for in, want := range map[string]string{
		"20261116-093000-nas-0000":     "20261116-093000-nas-0001",
		"20261116-093000-nas-00ff":     "20261116-093000-nas-0100",
		"20261116-093000-my-host-7fff": "20261116-093000-my-host-8000",
	} {
		if got := nextID(in); got != want {
			t.Errorf("nextID(%s) = %s, want %s", in, got, want)
		}
	}
}

// A page without frontmatter gets one for its id; one with frontmatter gets
// the id as its first key.
func TestWithID(t *testing.T) {
	const id = "20261116-093000-nas-0000"
	if got, want := withID("# Switch\n", id), "---\nid: "+id+"\n---\n# Switch\n"; got != want {
		t.Errorf("withID on a page without frontmatter = %q, want %q", got, want)
	}
	if got, want := withID("---\ntopic: network\n---\n# Switch\n", id), "---\nid: "+id+"\ntopic: network\n---\n# Switch\n"; got != want {
		t.Errorf("withID on a page with frontmatter = %q, want %q", got, want)
	}
	// a first "---" with no partner closes no frontmatter: the whole file is the body
	if got := withID("---\nnot closed\n", id); !strings.HasPrefix(got, "---\nid: "+id+"\n---\n---\nnot closed") {
		t.Errorf("withID on an open frontmatter = %q", got)
	}
}

func TestTopicSlug(t *testing.T) {
	for p, want := range map[string]string{"pages/ups.md": "ups", "pages/nas-backup.md": "nas-backup"} {
		if got, ok := topicSlug(p); !ok || got != want {
			t.Errorf("topicSlug(%s) = %s, %v", p, got, ok)
		}
	}
	for _, p := range []string{"pages/sub/ups.md", "pages/ups.txt", "Pages/ups.md", "pages/UPS.md", "pages/.md", "ups.md", "pages/con.md"} {
		if _, ok := topicSlug(p); ok {
			t.Errorf("topicSlug(%s) says it is a topic page", p)
		}
	}
}

// The text of a successful write is bounded: a long change is counted, not
// printed whole.
func TestShownChangeIsBounded(t *testing.T) {
	var long strings.Builder
	for i := 0; i < 200; i++ {
		long.WriteString("line\n")
	}
	got := shownChange([]fileOp{{path: "big.md", op: "add", new: []byte(long.String())}})
	if n := len(strings.Split(got, "\n")); n != 81 {
		t.Errorf("%d lines shown, want 80 and a count", n)
	}
	if !strings.Contains(got, "(and 121 more lines; topictree git show HEAD shows the whole commit)") {
		t.Errorf("the count is missing: %s", got[len(got)-100:])
	}
	// a file that holds no text is named, never printed
	bin := shownChange([]fileOp{{path: "pic.png", op: "add", new: []byte{0, 1, 2}}})
	if bin != "pic.png (new file, not a text file: 3 bytes)" {
		t.Errorf("a file that is not text is shown as %q", bin)
	}
}

func TestDoneLine(t *testing.T) {
	a := &doneFile{path: "Devices/nas.md", new: []byte("x")}
	b := &doneFile{path: "pages/ups.md", new: []byte("x"), record: "r", recID: "ID1"}
	c := &doneFile{path: "README.md"}
	for want, files := range map[string][]*doneFile{
		"Checked in pages/ups.md with change record ID1":                                    {b},
		"Checked in Devices/nas.md":                                                         {a},
		"Checked in Devices/nas.md and pages/ups.md (change record ID1)":                    {a, b},
		"Removed README.md":                                                                 {c},
		"Checked in Devices/nas.md and pages/ups.md (change record ID1); removed README.md": {a, b, c},
	} {
		if got := doneLine(files); got != want {
			t.Errorf("doneLine = %q, want %q", got, want)
		}
	}
}

// What the time of the confirmation decides is named in a proposal's
// text, not written: a new page's id, the minute the clock gives an entry.
// The change printed for the reader shows the value of that build.
func TestConfirmTextNamesWhatVaries(t *testing.T) {
	page := "---\nid: 20261116-093000-nas-0000\n---\n# Router restart\n"
	op := fileOp{path: "Guides/Router restart.md", op: "add", new: []byte(page),
		vary: map[string]string{"id: 20261116-093000-nas-0000": "id: <given when the page is written>"}}
	b := &built{id: "p000000", ops: []fileOp{op}}
	if got := b.text(); strings.Contains(got, "20261116") || !strings.Contains(got, "+id: <given when the page is written>") {
		t.Errorf("the confirm text writes the id: %q", got)
	}
	if got := b.diff(); !strings.Contains(got, "+id: 20261116-093000-nas-0000") {
		t.Errorf("the printed change does not show the id of this build: %q", got)
	}
	later := op
	later.new = []byte(strings.ReplaceAll(page, "093000-nas-0000", "093310-nas-4b18"))
	later.vary = map[string]string{"id: 20261116-093310-nas-4b18": "id: <given when the page is written>"}
	if b.text() != (&built{id: "p000000", ops: []fileOp{later}}).text() {
		t.Errorf("two builds of one proposal, minutes apart, carry different confirm texts")
	}
	entry := fileOp{path: "Daily/d.md", op: "change", old: []byte("# d\n"), new: []byte("# d\n\n### 09:30 Pool\n"),
		vary: map[string]string{"### 09:30 Pool": "### <the minute of the write> Pool"}}
	if got := (&built{id: "p000000", ops: []fileOp{entry}}).text(); strings.Contains(got, "09:30") {
		t.Errorf("the confirm text writes the minute the clock gave: %q", got)
	}
}

// An executable file of the store's own says so beside its name, in the
// printed change and in the confirm text.
func TestExecutableFileIsNamed(t *testing.T) {
	op := fileOp{path: "tools/report.sh", op: "add", new: []byte("#!/bin/sh\n"), exec: true}
	b := &built{id: "p000000", ops: []fileOp{op}}
	for _, got := range []string{b.diff(), b.text()} {
		if !strings.Contains(got, "(an executable file)") {
			t.Errorf("an executable file is not named: %q", got)
		}
	}
}

// A file that cannot be read is no removal; only a
// file that does not exist is checked in as one. Root reads every file, so
// the test skips there (the Linux suites run as root).
func TestReadKeptUnreadable(t *testing.T) {
	skipOnWindows(t, "a file is made unreadable with mode 000")
	if os.Geteuid() == 0 {
		t.Skip("root reads every file")
	}
	storeIn(t, map[string]string{
		settingsFile:        head + "format: 3\n",
		"notes/locked.md":   "# Locked\n",
		"shut/inside.md":    "# Inside\n",
		"notes/readable.md": "# Readable\n",
	})
	for _, p := range []string{"notes/locked.md", "shut"} {
		if err := os.Chmod(p, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(p, 0o755) })
	}
	for _, p := range []string{"notes/locked.md", "shut/inside.md"} {
		msg := stopsWith(func() { readKept([]string{p}) })
		if !strings.Contains(msg, p+" cannot be read") || !strings.HasSuffix(msg, "Nothing written.") {
			t.Errorf("readKept(%s) stopped with %q, want that it cannot be read", p, msg)
		}
	}
	if k := readKept([]string{"notes/gone.md", "notes/readable.md"}); k[0].has || !k[1].has {
		t.Errorf("readKept gave %+v, want the absent file absent and the readable one read", k)
	}
}

// A committed file that cannot be put in the store
// folder is told, and the caller keeps the mark for a later write. Root
// writes every folder, so the test skips there.
func TestPlaceCheckedInTellsAFailure(t *testing.T) {
	skipOnWindows(t, "a folder is made unwritable with mode bits")
	if os.Geteuid() == 0 {
		t.Skip("root writes every folder")
	}
	storeIn(t, map[string]string{
		settingsFile:          head + "format: 3\n",
		"devices/Handmade.md": "# Handmade\n",
		"notes/free.md":       "# Free\n",
	})
	if err := os.Chmod("devices", 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod("devices", 0o755) })
	given := []byte("# Handmade\n")
	files := []*doneFile{
		{path: "devices/Handmade.md", given: given, new: []byte("---\nid: 20261202-113000-a-0000\n---\n# Handmade\n")},
		{path: "notes/free.md", given: []byte("# Free\n"), new: []byte("# Free\n\nMore.\n")},
	}
	notes, failed := placeCheckedIn(files, nil)
	if !failed || len(notes) != 1 || !strings.Contains(notes[0], "devices/Handmade.md could not be written in the store folder") {
		t.Errorf("placeCheckedIn gave %q, %v; want one warning for devices/Handmade.md and failed", notes, failed)
	}
	if b, _ := os.ReadFile("notes/free.md"); string(b) != "# Free\n\nMore.\n" {
		t.Errorf("notes/free.md holds %q, want the committed version", b)
	}
}

// A later write's placing of a committed
// file that still cannot be written keeps the mark, so that it tries again.
// Root writes every folder, so the test skips there.
func TestPlaceFilesKeepsTheMarkOnAFailure(t *testing.T) {
	skipOnWindows(t, "a folder is made unwritable with mode bits")
	if os.Geteuid() == 0 {
		t.Skip("root writes every folder")
	}
	dir := storeIn(t, map[string]string{"devices/nas.md": "# NAS\n\nNew line.\n"})
	run := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid"}, args...)...).Output()
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-q")
	run("add", "-A")
	run("commit", "-q", "-m", "committed")
	if err := os.WriteFile("devices/nas.md", []byte("# NAS\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stood := run("hash-object", "devices/nas.md")
	was := st
	t.Cleanup(func() { st = was })
	st = &State{copy: dir, gitDir: filepath.Join(dir, ".git")}
	if err := os.MkdirAll(st.tt(""), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(st.tt("files"), []byte("confirmed\t\ndevices/nas.md\t"+stood+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod("devices", 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod("devices", 0o755) })
	st.placeFiles()
	if b, err := os.ReadFile(st.tt("unplaced")); err != nil || !strings.HasPrefix(string(b), "devices/nas.md\t") {
		t.Errorf("devices/nas.md could not be written, and the unplaced mark holds %q (%v)", b, err)
	}
	// A write of the file is told that it waits, not to check it in.
	if why := st.waitsAdvice("devices/nas.md"); !strings.Contains(why, "does not hold yet") {
		t.Errorf("waitsAdvice of a file that waits gave %q", why)
	}
	if why := st.waitsAdvice("devices/other.md"); why != "" {
		t.Errorf("waitsAdvice of another file gave %q", why)
	}
	// A later write's own mark does not replace it.
	if err := os.WriteFile(st.tt("files"), []byte("confirmed\t\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st.placeFiles()
	if _, err := os.Stat(st.tt("unplaced")); err != nil {
		t.Errorf("a later write's mark dropped the unplaced file")
	}
	_ = os.Chmod("devices", 0o755)
	st.placeFiles()
	if b, _ := os.ReadFile("devices/nas.md"); string(b) != "# NAS\n\nNew line.\n" {
		t.Errorf("devices/nas.md holds %q after the retry, want the committed version", b)
	}
	if _, err := os.Stat(st.tt("unplaced")); err == nil {
		t.Errorf("the unplaced mark stayed after the retry put the file in place")
	}
}

// topicSlug says whether a path is a topic page, pages/<topic>.md.
func topicSlug(p string) (string, bool) { return topicSlugIn(p, "pages/") }
