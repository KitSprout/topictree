//go:build darwin || linux

package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// socketPair gives both ends of a connected socket pair, as a program that
// starts TopicTree with a socket for its stdin holds them.
func socketPair(t *testing.T) (in, other *os.File) {
	t.Helper()
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	in, other = os.NewFile(uintptr(fds[0]), "in"), os.NewFile(uintptr(fds[1]), "other")
	t.Cleanup(func() { in.Close(); other.Close() })
	return in, other
}

// withStdin runs f with f's stdin and a short wait, and gives what it wrote on
// stderr.
func withStdin(t *testing.T, in *os.File, f func()) string {
	t.Helper()
	oldIn, oldErr, oldWait := os.Stdin, os.Stderr, stdinWait
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdin, os.Stderr, stdinWait = in, w, 100*time.Millisecond
	stdinSeen, silentNoted = nil, false
	defer func() {
		os.Stdin, os.Stderr, stdinWait = oldIn, oldErr, oldWait
		stdinSeen = nil
	}()
	f()
	w.Close()
	b, _ := io.ReadAll(r)
	r.Close()
	return string(b)
}

func TestStdinOfSocket(t *testing.T) {
	stdinWait = 100 * time.Millisecond
	defer func() { stdinWait = time.Second }()

	in, other := socketPair(t)
	if _, err := other.Write([]byte("text")); err != nil {
		t.Fatal(err)
	}
	if got := stdinOf(in); got != stdinReads {
		t.Errorf("a socket with text: %v, want stdinReads", got)
	}
	if !bodyOnStdin(in) {
		t.Error("a socket with text holds no body")
	}

	in, other = socketPair(t)
	other.Close()
	if got := stdinOf(in); got != stdinReads {
		t.Errorf("a socket at its end: %v, want stdinReads", got)
	}
	if bodyOnStdin(in) {
		t.Error("a socket at its end holds a body")
	}

	in, _ = socketPair(t)
	start := time.Now()
	if got := stdinOf(in); got != stdinSilent {
		t.Errorf("an open socket with nothing on it: %v, want stdinSilent", got)
	}
	if d := time.Since(start); d < stdinWait || d > stdinWait+time.Second {
		t.Errorf("the wait took %v, want about %v", d, stdinWait)
	}
	if bodyOnStdin(in) {
		t.Error("an open socket with nothing on it holds a body")
	}
}

func TestBodyOnStdin(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if bodyOnStdin(r) {
		t.Error("an empty pipe holds a body")
	}
	if stdinOf(r) != stdinReads {
		t.Error("a pipe is not read as before")
	}
	w.Write([]byte("body\n"))
	if !bodyOnStdin(r) {
		t.Error("a pipe with text holds no body")
	}
	w.Close()

	dir := t.TempDir()
	for name, text := range map[string]string{"empty": "", "full": "body\n"} {
		p := filepath.Join(dir, name)
		os.WriteFile(p, []byte(text), 0o644)
		f, _ := os.Open(p)
		if got := bodyOnStdin(f); got != (text != "") {
			t.Errorf("a %s file: body %v", name, got)
		}
		f.Close()
	}
	if f, err := os.Open(os.DevNull); err == nil {
		if bodyOnStdin(f) || stdinOf(f) != stdinNothing {
			t.Error("the null device is not 'nothing'")
		}
		f.Close()
	}
}

// An optional text (update, entry, add task) from an open socket with nothing
// on it: none, at once, with a note naming </dev/null.
func TestOptionalTextOpenSocket(t *testing.T) {
	in, _ := socketPair(t)
	var text string
	start := time.Now()
	note := withStdin(t, in, func() { text = optionalText() })
	if text != "" {
		t.Errorf("text %q", text)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %v", d)
	}
	if !strings.Contains(note, "</dev/null") || strings.Count(note, "\n") != 1 {
		t.Errorf("note %q", note)
	}
	in, other := socketPair(t)
	other.Write([]byte("Fixed.\n"))
	other.Close()
	if withStdin(t, in, func() { text = optionalText() }); text != "Fixed." {
		t.Errorf("a socket with text gave %q", text)
	}
}

// Required texts from an open socket with nothing on it refuse with the
// heredoc hint rather than wait.
func TestRequiredTextOpenSocket(t *testing.T) {
	for name, f := range map[string]func(){
		"readText":  func() { readText("note") },
		"wholeFile": func() { wholeFile() },
		"readBatch": func() { readBatch() },
		"scan":      func() { cmdScan(nil) },
	} {
		in, _ := socketPair(t)
		var msg string
		withStdin(t, in, func() { msg = stopsWith(f) })
		if !strings.Contains(msg, "stdin") {
			t.Errorf("%s: stopped with %q", name, msg)
		}
	}
}
