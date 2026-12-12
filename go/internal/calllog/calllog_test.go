package calllog

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

func read(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// fill writes a file of exactly n bytes made of full lines of 'f'.
func fill(t *testing.T, p string, n int) []byte {
	t.Helper()
	var b bytes.Buffer
	for b.Len() < n {
		k := min(n-b.Len(), 100) - 1
		if k < 0 {
			k = 0
		}
		b.WriteString(strings.Repeat("f", k))
		b.WriteByte('\n')
	}
	if err := os.WriteFile(p, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestAppendCreatesPrivate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "logs")
	file := filepath.Join(dir, "usage.log")
	if err := Append(file, []byte("one")); err != nil {
		t.Fatal(err)
	}
	if err := Append(file, []byte("two")); err != nil {
		t.Fatal(err)
	}
	if got := string(read(t, file)); got != "one\ntwo\n" {
		t.Fatalf("file holds %q", got)
	}
	if runtime.GOOS == "windows" {
		return
	}
	if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("folder: %v %v, want 0700", fi.Mode(), err)
	}
	if fi, err := os.Stat(file); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("file: %v %v, want 0600", fi.Mode(), err)
	}
}

func TestAppendKeepsExistingMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no Unix modes on Windows")
	}
	file := filepath.Join(t.TempDir(), "usage.log")
	if err := os.WriteFile(file, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	os.Chmod(file, 0o644)
	if err := Append(file, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(file); fi.Mode().Perm() != 0o644 {
		t.Fatalf("mode %v, want 0644", fi.Mode())
	}
	if got := string(read(t, file)); got != "old\nnew\n" {
		t.Fatalf("file holds %q", got)
	}
}

func TestAppendRotatesAtCap(t *testing.T) {
	file := filepath.Join(t.TempDir(), "usage.log")
	full := fill(t, file, Cap)
	if err := os.WriteFile(file+".1", []byte("older\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Append(file, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if got := read(t, file+".1"); !bytes.Equal(got, full) {
		t.Fatalf(".1 holds %d bytes, want the full file of %d", len(got), len(full))
	}
	if got := string(read(t, file)); got != "new\n" {
		t.Fatalf("new file holds %q", got)
	}
	// under the cap: no rotation
	if err := Append(file, []byte("next")); err != nil {
		t.Fatal(err)
	}
	if got := string(read(t, file)); got != "new\nnext\n" {
		t.Fatalf("file holds %q", got)
	}
	if got := read(t, file+".1"); !bytes.Equal(got, full) {
		t.Fatal(".1 changed below the cap")
	}
}

func TestAppendRotationFailsStillAppends(t *testing.T) {
	file := filepath.Join(t.TempDir(), "usage.log")
	full := fill(t, file, Cap)
	old := rename
	t.Cleanup(func() { rename = old })
	rename = func(string, string) error { return errors.New("held open") }
	if err := Append(file, []byte("new")); err != nil {
		t.Fatalf("Append: %v", err)
	}
	want := append(append([]byte{}, full...), "new\n"...)
	if got := read(t, file); !bytes.Equal(got, want) {
		t.Fatalf("file holds %d bytes, want %d", len(got), len(want))
	}
	if _, err := os.Lstat(file + ".1"); !os.IsNotExist(err) {
		t.Fatalf(".1 exists: %v", err)
	}
}

func TestAppendCutsLongLine(t *testing.T) {
	file := filepath.Join(t.TempDir(), "usage.log")
	if err := Append(file, bytes.Repeat([]byte("a"), 20<<10)); err != nil {
		t.Fatal(err)
	}
	got := read(t, file)
	if len(got) != MaxLine+1 || got[len(got)-1] != '\n' {
		t.Fatalf("stored %d bytes, want %d and a newline", len(got), MaxLine+1)
	}
	line := got[:len(got)-1]
	if !bytes.HasSuffix(line, []byte("…")) || !utf8.Valid(line) {
		t.Fatalf("cut line ends %q, valid %v", line[len(line)-8:], utf8.Valid(line))
	}
	// a cut through a sequence of several bytes moves back to its start
	os.Remove(file)
	if err := Append(file, []byte(strings.Repeat("中", 7<<10))); err != nil {
		t.Fatal(err)
	}
	line = bytes.TrimSuffix(read(t, file), []byte("\n"))
	if len(line) > MaxLine || len(line) < MaxLine-3 || !bytes.HasSuffix(line, []byte("…")) || !utf8.Valid(line) {
		t.Fatalf("cut line of %d bytes, valid %v", len(line), utf8.Valid(line))
	}
	if bytes.Count(read(t, file), []byte("\n")) != 1 {
		t.Fatal("the cut line is not one line")
	}
}

func TestAppendRefusesLinks(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target")
	if err := os.WriteFile(target, []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	logs := filepath.Join(root, "logs")
	os.Mkdir(logs, 0o700)
	if err := os.Symlink(target, filepath.Join(logs, "usage.log")); err != nil {
		t.Skipf("links cannot be made here: %v", err)
	}
	if err := Append(filepath.Join(logs, "usage.log"), []byte("x")); err == nil {
		t.Fatal("a link at the file was written")
	}
	if got := string(read(t, target)); got != "mine\n" {
		t.Fatalf("target changed: %q", got)
	}

	// a link at the folder
	other := filepath.Join(root, "other")
	os.Mkdir(other, 0o700)
	linked := filepath.Join(root, "linked")
	if err := os.Symlink(other, linked); err != nil {
		t.Fatal(err)
	}
	if err := Append(filepath.Join(linked, "usage.log"), []byte("x")); err == nil {
		t.Fatal("a folder that is a link was written")
	}
	if ents, _ := os.ReadDir(other); len(ents) != 0 {
		t.Fatalf("the linked folder gained %d entries", len(ents))
	}

	// a folder at the file
	asDir := filepath.Join(logs, "dir.log")
	os.Mkdir(asDir, 0o700)
	if err := Append(asDir, []byte("x")); err == nil {
		t.Fatal("a folder at the file was accepted")
	}
}

// line300 is a line of 300 bytes that names its writer and number.
func line300(who string, i int) string {
	s := fmt.Sprintf("%s-%d-", who, i)
	return s + strings.Repeat("x", 300-len(s))
}

// appendMany appends 400 lines from each of n goroutines.
func appendMany(t testing.TB, file, who string, n int) {
	var wg sync.WaitGroup
	errs := make(chan error, n*400)
	for g := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 400 {
				if err := Append(file, []byte(line300(fmt.Sprintf("%s.%d", who, g), i))); err != nil {
					errs <- err
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}

// checkAll reads both files and finds every expected line exactly once.
func checkAll(t *testing.T, file string, want map[string]int) {
	t.Helper()
	got := map[string]int{}
	skipped, err := Lines(file, func(l []byte) { got[string(l)]++ })
	if err != nil || skipped != 0 {
		t.Fatalf("Lines: %d skipped, %v", skipped, err)
	}
	for l, n := range want {
		if got[l] != n {
			t.Errorf("line %.20q found %d times, want %d", l, got[l], n)
		}
	}
	for l := range got {
		if _, ok := want[l]; !ok {
			t.Errorf("unexpected line %.40q (%d bytes)", l, len(l))
		}
	}
	fi, err := os.Stat(file + ".1")
	if err != nil || fi.Size() < Cap {
		t.Fatalf(".1: %v, size below the cap", err)
	}
}

// seed fills a file just under the cap with numbered lines and returns them.
func seed(t *testing.T, file string) map[string]int {
	want := map[string]int{}
	var b bytes.Buffer
	for i := 0; b.Len() < Cap-1000; i++ {
		l := line300("seed", i)
		want[l]++
		b.WriteString(l + "\n")
	}
	if err := os.WriteFile(file, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return want
}

const childEnv = "CALLLOG_TEST_CHILD"

func TestAppendConcurrentRotation(t *testing.T) {
	t.Run("goroutines", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "usage.log")
		want := seed(t, file)
		appendMany(t, file, "g", 8)
		for g := range 8 {
			for i := range 400 {
				want[line300(fmt.Sprintf("g.%d", g), i)]++
			}
		}
		checkAll(t, file, want)
	})
	t.Run("processes", func(t *testing.T) {
		dir := t.TempDir()
		file := filepath.Join(dir, "usage.log")
		want := seed(t, file)
		start := filepath.Join(dir, "start")
		var cmds []*exec.Cmd
		for p := range 2 {
			c := exec.Command(os.Args[0], "-test.run=^TestAppendChildProcess$", "-test.count=1")
			c.Env = append(os.Environ(), childEnv+"="+strings.Join([]string{file, start, "p" + strconv.Itoa(p)}, string(os.PathListSeparator)))
			var out bytes.Buffer
			c.Stdout, c.Stderr = &out, &out
			if err := c.Start(); err != nil {
				t.Fatal(err)
			}
			cmds = append(cmds, c)
			t.Cleanup(func() {
				if t.Failed() {
					t.Logf("child %d: %s", p, out.String())
				}
			})
		}
		if err := os.WriteFile(start, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		for _, c := range cmds {
			if err := c.Wait(); err != nil {
				t.Fatalf("child: %v", err)
			}
		}
		for p := range 2 {
			for g := range 4 {
				for i := range 400 {
					want[line300(fmt.Sprintf("p%d.%d", p, g), i)]++
				}
			}
		}
		checkAll(t, file, want)
	})
}

// TestAppendChildProcess is the child of TestAppendConcurrentRotation: it
// runs only when that test starts it.
func TestAppendChildProcess(t *testing.T) {
	v := os.Getenv(childEnv)
	if v == "" {
		t.Skip("runs as a child of TestAppendConcurrentRotation")
	}
	parts := strings.Split(v, string(os.PathListSeparator))
	file, start, who := parts[0], parts[1], parts[2]
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		if _, err := os.Stat(start); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no start")
		}
	}
	appendMany(t, file, who, 4)
}

func TestAppendNamed(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "debug.log")
	if err := AppendNamed(file, []byte("one")); err != nil {
		t.Fatal(err)
	}
	if err := AppendNamed(file, []byte("two")); err != nil {
		t.Fatal(err)
	}
	if got := string(read(t, file)); got != NamedHeader+"\none\ntwo\n" {
		t.Fatalf("file holds %q", got)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(file); fi.Mode().Perm() != 0o600 {
			t.Fatalf("mode %v, want 0600", fi.Mode())
		}
	}

	// a file of the user's
	notes := filepath.Join(dir, "notes.md")
	os.WriteFile(notes, []byte("# notes\nkeep\n"), 0o644)
	if err := AppendNamed(notes, []byte("x")); !errors.Is(err, ErrNotOurs) {
		t.Fatalf("a file without the header: %v, want ErrNotOurs", err)
	}
	if got := string(read(t, notes)); got != "# notes\nkeep\n" {
		t.Fatalf("the user's file changed: %q", got)
	}
	// an existing empty file may be any file of the user's: it stays empty
	empty := filepath.Join(dir, "empty")
	os.WriteFile(empty, nil, 0o600)
	if err := AppendNamed(empty, []byte("x")); !errors.Is(err, ErrNotOurs) {
		t.Fatalf("an empty file: %v, want ErrNotOurs", err)
	}
	if got := read(t, empty); len(got) != 0 {
		t.Fatalf("the empty file was grown: %q", got)
	}

	// no folder is made
	if err := AppendNamed(filepath.Join(dir, "missing", "debug.log"), []byte("x")); err == nil {
		t.Fatal("a missing folder was accepted")
	}
	if _, err := os.Lstat(filepath.Join(dir, "missing")); !os.IsNotExist(err) {
		t.Fatalf("a folder was made: %v", err)
	}

	// at the cap: full, never rotated
	big := filepath.Join(dir, "big.log")
	var b bytes.Buffer
	b.WriteString(NamedHeader + "\n")
	for b.Len() < Cap {
		b.WriteString(strings.Repeat("f", 99) + "\n")
	}
	os.WriteFile(big, b.Bytes(), 0o600)
	if err := AppendNamed(big, []byte("x")); !errors.Is(err, ErrFull) {
		t.Fatalf("at the cap: %v, want ErrFull", err)
	}
	if got := read(t, big); !bytes.Equal(got, b.Bytes()) {
		t.Fatal("the full file changed")
	}
	if _, err := os.Lstat(big + ".1"); !os.IsNotExist(err) {
		t.Fatalf(".1 made: %v", err)
	}
	if _, err := os.Lstat(big + ".lock"); !os.IsNotExist(err) {
		t.Fatalf("lock file made: %v", err)
	}

	// a link, even to a file with the header
	link := filepath.Join(dir, "link.log")
	if err := os.Symlink(file, link); err != nil {
		t.Logf("links cannot be made here: %v", err)
		return
	}
	before := read(t, file)
	if err := AppendNamed(link, []byte("x")); err == nil {
		t.Fatal("a link was accepted")
	}
	if !bytes.Equal(read(t, file), before) {
		t.Fatal("the link's target changed")
	}
}

func TestLinesOrderAndSkips(t *testing.T) {
	file := filepath.Join(t.TempDir(), "usage.log")
	if n, err := Lines(file, func([]byte) { t.Fatal("a line from no file") }); n != 0 || err != nil {
		t.Fatalf("missing files: %d, %v", n, err)
	}
	os.WriteFile(file+".1", []byte("first\n"), 0o600)
	var b bytes.Buffer
	b.WriteString("good one\n")
	b.Write(bytes.Repeat([]byte("y"), 5<<20))
	b.WriteString("\ngood two\nlast without newline")
	os.WriteFile(file, b.Bytes(), 0o600)
	var got []string
	skipped, err := Lines(file, func(l []byte) { got = append(got, string(l)) })
	if err != nil {
		t.Fatal(err)
	}
	if skipped != 1 {
		t.Fatalf("skipped %d, want 1", skipped)
	}
	want := []string{"first", "good one", "good two", "last without newline"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("lines %q, want %q", got, want)
	}

	// a line of exactly MaxLine bytes is read
	os.Remove(file + ".1")
	os.WriteFile(file, append(bytes.Repeat([]byte("z"), MaxLine), '\n'), 0o600)
	got = nil
	if skipped, err := Lines(file, func(l []byte) { got = append(got, string(l)) }); skipped != 0 || err != nil || len(got) != 1 || len(got[0]) != MaxLine {
		t.Fatalf("a line of MaxLine: %d skipped, %v, %d lines", skipped, err, len(got))
	}
}

func TestClear(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "usage.log"), filepath.Join(dir, "debug.log")
	if err := Append(a, []byte("x")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{a + ".1", b, b + ".1"} {
		os.WriteFile(p, []byte("x\n"), 0o600)
	}
	if _, err := os.Lstat(a + ".lock"); err != nil {
		t.Fatalf("no lock file to clear: %v", err)
	}
	keep := filepath.Join(dir, "other")
	os.WriteFile(keep, nil, 0o600)
	removed, err := Clear(a, b)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{a, a + ".1", a + ".lock", b, b + ".1"}
	if strings.Join(removed, "|") != strings.Join(want, "|") {
		t.Fatalf("removed %q, want %q", removed, want)
	}
	ents, _ := os.ReadDir(dir)
	if len(ents) != 1 || ents[0].Name() != "other" {
		t.Fatalf("left %v", ents)
	}
	removed, err = Clear(a, b)
	if err != nil || len(removed) != 0 {
		t.Fatalf("second Clear: %q, %v", removed, err)
	}
}

// A writer that loses the create of a named file may find it empty for a
// moment, before the winner's header is there: it waits for the header and
// does not refuse the file.
func TestAppendNamedEmptyWhileCreated(t *testing.T) {
	file := filepath.Join(t.TempDir(), "debug.log")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		time.Sleep(5 * time.Millisecond)
		f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0)
		if err == nil {
			_, err = f.WriteString(NamedHeader + "\nfirst\n")
			f.Close()
		}
		done <- err
	}()
	if err := AppendNamed(file, []byte("second")); err != nil {
		t.Fatalf("the file being created was refused: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := string(read(t, file)); got != NamedHeader+"\nfirst\nsecond\n" {
		t.Fatalf("file holds %q", got)
	}
}

// A file with a second name (a hard link to another file) takes no line,
// in either entry point.
func TestAppendRefusesHardLink(t *testing.T) {
	dir := t.TempDir()
	for _, c := range []struct {
		name   string
		start  string
		append func(string, []byte) error
	}{
		{"default", "a line\n", Append},
		{"named", NamedHeader + "\na line\n", AppendNamed},
	} {
		other := filepath.Join(dir, c.name+"-hook")
		if err := os.WriteFile(other, []byte(c.start), 0o600); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, c.name+".log")
		if err := os.Link(other, file); err != nil {
			t.Skipf("hard links cannot be made here: %v", err)
		}
		if err := c.append(file, []byte("x")); err == nil {
			t.Errorf("%s: a hard-linked file was accepted", c.name)
		}
		if got := string(read(t, other)); got != c.start {
			t.Errorf("%s: the other name's file changed: %q", c.name, got)
		}
		for _, p := range []string{file + ".1", file + ".lock"} {
			if _, err := os.Lstat(p); err == nil && c.name == "named" {
				t.Errorf("%s: %s was made", c.name, p)
			}
		}
	}
}

// A carriage return or line feed inside a line becomes one space: one call
// writes one line.
func TestAppendKeepsOneLine(t *testing.T) {
	dir := t.TempDir()
	for _, c := range []struct {
		name   string
		head   string
		append func(string, []byte) error
	}{{"default", "", Append}, {"named", NamedHeader + "\n", AppendNamed}} {
		file := filepath.Join(dir, c.name+".log")
		if err := c.append(file, []byte("one\ntwo\r\nthree\rfour")); err != nil {
			t.Fatal(err)
		}
		if got := string(read(t, file)); got != c.head+"one two three four\n" {
			t.Errorf("%s: file holds %q", c.name, got)
		}
	}
}
