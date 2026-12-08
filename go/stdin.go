package main

import (
	"fmt"
	"os"
	"time"
)

// stdinWait is how long a socket stdin is given to show its first bytes, or
// its end. A variable, for a test.
var stdinWait = time.Second

// stdinWill says what reading stdin would give.
type stdinWill int

const (
	stdinReads   stdinWill = iota // a pipe, a file, or a socket with text or at its end: read to the end, as before
	stdinNothing                  // a terminal or the null device: no text
	stdinSilent                   // a socket left open with nothing on it: reading would wait for ever
)

// stdinSeen is what stdin was found to be, once looked at in this call
// (stdinSeenFile is the stdin it was).
var (
	stdinSeen     *stdinWill
	stdinSeenFile *os.File
)

// stdinNow says what reading stdin would give. A socket (the stdin a
// program such as an assistant's shell may give) is waited on for up to
// stdinWait; pipes keep blocking, so a slow producer still works.
func stdinNow() stdinWill {
	if stdinSeen == nil || stdinSeenFile != os.Stdin {
		w := stdinOf(os.Stdin)
		stdinSeen, stdinSeenFile = &w, os.Stdin
	}
	return *stdinSeen
}

func stdinOf(f *os.File) stdinWill {
	fi, err := f.Stat()
	if err != nil || fi.Mode()&os.ModeCharDevice != 0 {
		return stdinNothing
	}
	if fi.Mode()&os.ModeSocket != 0 && !socketSpeaks(f, stdinWait) {
		return stdinSilent
	}
	return stdinReads
}

// socketSpeaks: does the socket show bytes, or its end, within the wait? It
// reads nothing.
func socketSpeaks(f *os.File, wait time.Duration) bool {
	end := time.Now().Add(wait)
	for {
		switch peekSocket(f) {
		case peekNothing:
		default: // text, its end, or a socket that cannot be peeked: read as before
			return true
		}
		if time.Now().After(end) {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
}

type peek int

const (
	peekUnknown peek = iota
	peekData
	peekEnd
	peekNothing
)

// bodyOnStdin: does stdin hold text put there for a command that does not
// read it? A file with bytes in it, or a pipe or socket with bytes readable at
// once; nothing is read or waited for. Windows has no such look into a pipe.
func bodyOnStdin(f *os.File) bool {
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	switch m := fi.Mode(); {
	case m.IsRegular():
		return fi.Size() > 0
	case m&(os.ModeNamedPipe|os.ModeSocket) != 0:
		return readableNow(f) > 0
	}
	return false
}

// silentNoted: the note on a silent stdin is printed once a call.
var silentNoted bool

// noteSilentStdin tells that an open stdin with nothing on it gave no text.
func noteSilentStdin() {
	if silentNoted {
		return
	}
	silentNoted = true
	fmt.Fprintf(os.Stderr, "topictree: note: stdin is open with nothing on it, so no text is read; pass </dev/null when there is no text, or the text through a quoted heredoc.\n")
}
