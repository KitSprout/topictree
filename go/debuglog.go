package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"topictree/internal/calllog"
)

// The debug log: TOPICTREE_DEBUG=1 for one call adds what that call did to
// logs/topictree-debug.log beside the config file; TOPICTREE_DEBUG=<absolute
// file> adds it to a file the user names, under guards. A line is
// <time> <pid> <call id> <kind> <rest>; the kinds are start, env, git, phase,
// index and end. The file is private: it holds the call's arguments, paths, page
// names, messages and the values of TopicTree's own variables. It is never
// summarised and never sent anywhere. The child runs of the call (git's hooks,
// a batch's writes, a user-defined command's own topictree calls) inherit the
// variable and write to the same file, each with its own pid and call id.

// debugVar turns the debug log on for one call.
const debugVar = "TOPICTREE_DEBUG"

// debugRefused starts the line a value of TOPICTREE_DEBUG that is not taken
// prints on stderr; a refused named file adds its reason after a colon.
const debugRefused = "topictree: TOPICTREE_DEBUG takes 1 or an absolute file path; no debug log is kept for this call"

// debugOn says whether this call keeps a debug log. debugStart sets it once,
// at the start of run(); nothing else reads the variable.
var debugOn bool

// debugState is the debug log's state for this call.
type debugState struct {
	mu    sync.Mutex
	file  string // the file written
	named bool   // the user named it: written with AppendNamed
	quiet bool   // a child run of TopicTree's own: it prints nothing
}

var debug debugState

// debugID is this process's call id, made once, the first time the log is on.
var debugID = sync.OnceValue(func() string {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return "00000000"
	}
	return hex.EncodeToString(b)
})

// debugStart reads TOPICTREE_DEBUG for this call, once, and when it is on
// writes the call's start and env lines. It resets what an earlier run() in
// the same process left. A named file is checked here, before anything is
// written to it: not from an assistant's shell or a job, an absolute path
// without a .. element (taken in its plain form), neither it nor a folder on
// the way (through links too) named .git, a folder that exists; the first
// write then takes the file only when it is new or TopicTree made it, and it
// is under the cap. A refusal prints one line,
// except in a child run of TopicTree's own, whose caller already said it.
func debugStart(args []string) {
	debugOn = false
	debug.file, debug.named = "", false
	v := os.Getenv(debugVar)
	if v == "" {
		return
	}
	debug.quiet = os.Getenv(internalVar) != ""
	if v == "1" {
		debug.file = debugFileDefault()
		if debug.file == "" {
			debug.say("%s: the system names no user config folder.", debugRefused)
			return
		}
	} else {
		if !filepath.IsAbs(v) {
			debug.say("%s.", debugRefused)
			return
		}
		if why := debugNamedRefusal(v); why != "" {
			debug.say("%s: %s.", debugRefused, why)
			return
		}
		debug.file, debug.named = filepath.Clean(v), true
	}
	debugOn = true
	if args == nil {
		args = []string{}
	}
	if !debugLine("start", version+" "+debugJSON(maskedArgs(args))) {
		return
	}
	if env := debugEnv(os.Environ()); env != "" {
		debugLine("env", env)
	}
}

// debugNamedRefusal is why a named debug file is not taken before anything
// is written to it, "" when these checks pass. The checks after the caller's
// look at the path in its plain form, the one written.
func debugNamedRefusal(p string) string {
	switch {
	case assistantShell():
		return "a named file is not taken in an assistant's shell; use TOPICTREE_DEBUG=1"
	case os.Getenv("TOPICTREE_JOB") != "":
		return "a named file is not taken in a job; use TOPICTREE_DEBUG=1"
	case slices.Contains(strings.FieldsFunc(p, func(r rune) bool { return r < 0x80 && os.IsPathSeparator(byte(r)) }), ".."):
		return "the path holds a .. element"
	case os.IsPathSeparator(p[len(p)-1]):
		return "the path ends in a path separator: it names a folder, not a file"
	}
	p = filepath.Clean(p)
	switch {
	case inGitFolder(p):
		return "the path is inside a folder named .git"
	case strings.EqualFold(filepath.Base(p), ".git"):
		return "the path is named .git"
	}
	dir := filepath.Dir(p)
	fi, err := os.Stat(dir)
	if err != nil || !fi.IsDir() {
		return "its folder " + dir + " does not exist (none is made)"
	}
	if real, err := filepath.EvalSymlinks(dir); err != nil || inGitFolder(filepath.Join(real, "x")) {
		return "its folder leads inside a folder named .git"
	}
	if fi, err := os.Lstat(p); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return "the path is a symbolic link"
	}
	return ""
}

// assistantShell says whether the call comes from an assistant's shell: the
// marks agentShell reads, and every mark chat treats as an assistant's
// (Codex's among them).
func assistantShell() bool {
	if agentShell() {
		return true
	}
	return slices.ContainsFunc(chatAssistantVars, func(v string) bool { return os.Getenv(v) != "" })
}

// inGitFolder says whether a folder on the way to a path is named .git, in
// any case: on a system whose names ignore case .GIT is the same folder.
func inGitFolder(p string) bool {
	return slices.ContainsFunc(strings.Split(filepath.ToSlash(filepath.Dir(p)), "/"), func(e string) bool {
		return strings.EqualFold(e, ".git")
	})
}

// debugEnv is the env line: every variable whose name starts with TT_ or
// TOPICTREE_, as NAME=value with URL credentials masked, sorted, as a JSON
// array; "" when none is set.
func debugEnv(environ []string) string {
	var vars []string
	for _, kv := range environ {
		k, _, _ := strings.Cut(kv, "=")
		if runtime.GOOS == "windows" {
			k = strings.ToUpper(k)
		}
		if strings.HasPrefix(k, "TT_") || strings.HasPrefix(k, "TOPICTREE_") {
			vars = append(vars, kv)
		}
	}
	if len(vars) == 0 {
		return ""
	}
	slices.Sort(vars)
	return debugJSON(maskedArgs(vars))
}

// debugJSON is a value as JSON on one line, with <, > and & as they are.
func debugJSON(v any) string {
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		return `""`
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// say prints a line on stderr unless the call is a child run of TopicTree's
// own.
func (d *debugState) say(format string, a ...any) {
	if !d.quiet {
		fmt.Fprintf(std.err, format+"\n", a...)
	}
}

// debugLine writes one line of a kind. The first write that fails says so on
// stderr once and turns the log off for the rest of the call; a named file
// that is not TopicTree's says why, and one that is full says so.
func debugLine(kind, rest string) bool {
	debug.mu.Lock()
	defer debug.mu.Unlock()
	if !debugOn {
		return false
	}
	line := time.Now().Format("2006-01-02T15:04:05.000Z07:00") + " " + strconv.Itoa(os.Getpid()) + " " + debugID() + " " + kind + " " + rest
	var err error
	if debug.named {
		err = calllog.AppendNamed(debug.file, []byte(line))
	} else {
		err = calllog.Append(debug.file, []byte(line))
	}
	if err == nil {
		return true
	}
	debugOn = false
	switch {
	case errors.Is(err, calllog.ErrNotOurs):
		debug.say("%s: %s is not a file topictree made (a link, a file with a second name, or one whose first line is not %q).", debugRefused, debug.file, calllog.NamedHeader)
	case errors.Is(err, calllog.ErrFull):
		debug.say("topictree: the debug log %s is full (1 MiB; a named file is never rotated); no more lines are written to it. Remove it or name another file.", debug.file)
	default:
		debug.say("topictree: the debug log %s cannot be written (%v); no more debug lines are written for this call.", debug.file, err)
	}
	return false
}

// debugGit writes a git line: git's arguments, how long it ran, its exit
// status and, when it failed, the first line of its stderr ("" when its
// stderr went to the terminal), its URL credentials masked, cut to 200 bytes.
func debugGit(args []string, d time.Duration, exit int, stderr string) {
	rest := fmt.Sprintf("%s ms=%d exit=%d", debugJSON(maskedArgs(args)), d.Milliseconds(), exit)
	if exit != 0 {
		first, _, _ := strings.Cut(strings.TrimLeft(stderr, "\r\n"), "\n")
		first = maskURLs(strings.TrimRight(first, "\r")) // masked before the cut, which could split a URL
		if len(first) > 200 {
			n := 200
			for n > 0 && !utf8.RuneStart(first[n]) {
				n--
			}
			first = first[:n]
		}
		rest += " stderr=" + debugJSON(first)
	}
	debugLine("git", rest)
}

// reURLCredentials is the user name, password or token written in a URL:
// what lies between scheme:// and the last @ before the host's end.
var reURLCredentials = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://)[^/\s?#]*@`)

// maskURLs replaces the user name, password or token of each scheme:// URL in
// s with ***, keeping the scheme, host and path. Only what the debug file
// holds is masked; git is given the text as it is.
func maskURLs(s string) string {
	if !strings.Contains(s, "://") {
		return s
	}
	return reURLCredentials.ReplaceAllString(s, "${1}***@")
}

// maskedArgs is a list of arguments with maskURLs applied to each.
func maskedArgs(args []string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = maskURLs(a)
	}
	return out
}

// debugNoop is the phase end of a call that keeps no debug log.
func debugNoop() {}

// debugPhase starts a phase of the call and gives the function that writes
// its line when the phase ends: defer debugPhase("setup")(). With the log
// off it reads no clock and allocates nothing.
func debugPhase(name string) func() {
	if !debugOn {
		return debugNoop
	}
	start := time.Now()
	return func() {
		debugLine("phase", fmt.Sprintf("%s ms=%d", name, time.Since(start).Milliseconds()))
	}
}

// debugEnd writes the call's end line: its exit status, the kind of how it
// ended and the message it ended with, its URL credentials masked. It has its own recover: the log never
// changes how a call ends.
func debugEnd(code int, kind, msg string) {
	if !debugOn {
		return
	}
	defer func() { _ = recover() }()
	debugLine("end", fmt.Sprintf("code=%d kind=%s msg=%s", code, debugJSON(kind), debugJSON(maskURLs(msg))))
}
