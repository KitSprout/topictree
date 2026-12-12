package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"topictree/internal/calllog"
	"topictree/internal/gitrun"
	"topictree/internal/userconf"
)

// The usage log: with usage = on in the config file's [log] section, each
// call the user or an assistant makes adds one line to logs/usage.log
// beside the config file. A line holds fixed words, names and numbers only:
// never an argument's value, a path, a page name, a message or anything read
// from stdin. Nothing is ever sent anywhere.

// internalVar marks a topictree that TopicTree runs of itself (one per store
// for --store all, a refusal's look into the other stores, a batch's writes,
// an upgrade's finishing runs): such a call writes no usage line, since the
// call the user made writes its own.
const internalVar = "TOPICTREE_INTERNAL"

// internalEnv is env with internalVar set, for a child that is TopicTree
// itself.
func internalEnv(env []string) []string {
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if k, _, _ := strings.Cut(kv, "="); !gitrun.SameName(k, internalVar) {
			out = append(out, kv)
		}
	}
	return append(out, internalVar+"=1")
}

// callFacts are what one call did, for its usage line.
type callFacts struct {
	start      time.Time
	cmd, store string   // the command word or unknown; the store it resolved
	flags      []string // the option names it was given
	git        int      // the git processes it started
	index      bool     // it built the store's index file again
	proposal   bool     // it kept a proposal
	userExit   bool     // its exit status is a user-defined command's own
}

// facts are this call's; run resets them.
var facts callFacts

// factsMu guards facts.git, which the git observer counts.
var factsMu sync.Mutex

// maxFlags is how many option names a usage line keeps.
const maxFlags = 32

// resetFacts starts a call's facts: its start, its command word (help for a
// bare call, unknown for anything that is not a built-in word, until a
// user-defined command is found) and its option names.
func resetFacts(args []string) {
	start, _ := clock()
	facts = callFacts{start: start, cmd: "unknown", flags: []string{}}
	switch {
	case len(args) == 0:
		facts.cmd = "help"
	case isBuiltinWord(args[0]):
		facts.cmd = args[0]
		facts.flags = flagNames(args[0], args[1:])
	}
}

// usage is the usage switch as this call read it.
var usage struct {
	read   bool
	on     bool
	status string
}

// usageSwitch says whether the usage log is on, and the line status prints
// about it. Only usage = on in [log] turns it on; no section, no key, off
// and any other value leave it off. It is read once per call (run resets
// it) and kept for the call.
func usageSwitch() (on bool, status string) {
	if usage.read {
		return usage.on, usage.status
	}
	usage.read, usage.on, usage.status = true, false, "usage log: off"
	if userconf.Dir() == "" {
		return usage.on, usage.status
	}
	switch v := userconf.Load().Get("log", "usage"); v {
	case "on":
		usage.on, usage.status = true, "usage log: on ("+usageFile()+")"
	case "", "off":
	default:
		usage.status = fmt.Sprintf("usage log: off (usage = %s in [log] of %s is neither on nor off; read as off)", escapeDisplay(v), userconf.Path())
	}
	return usage.on, usage.status
}

// usageOffHint is the line init and a plain setup claude end with while the
// usage log is off; %s is the config file.
const usageOffHint = "usage log: off. To keep one on this machine, add usage = on under [log] in %s; topictree usage shows what it holds."

// sayUsageOff ends init and a plain setup claude: one line when the usage log
// is off and the system names a config file to put the switch in.
func sayUsageOff() {
	if os.Getenv(internalVar) != "" {
		return // a run TopicTree started of itself (a rollback's setup claude): its caller speaks
	}
	if on, _ := usageSwitch(); !on && userconf.Path() != "" {
		say(usageOffHint, userconf.Path())
	}
}

// usageFile is the usage log, "" when the system names no config folder.
func usageFile() string {
	if d := userconf.Dir(); d != "" {
		return filepath.Join(d, "logs", "usage.log")
	}
	return ""
}

// debugFileDefault is the debug log's default file, "" when the system
// names no config folder.
func debugFileDefault() string {
	if d := userconf.Dir(); d != "" {
		return filepath.Join(d, "logs", "topictree-debug.log")
	}
	return ""
}

// setGitObserver sets the git observer for this call when a log is kept (the
// usage log, for a call that writes a usage line, or the debug log), one
// observer for both, and clears it otherwise, so that no later code checks
// the switches again.
func setGitObserver() {
	gitrun.Observe = nil
	on, _ := usageSwitch()
	count := on && os.Getenv(internalVar) == ""
	if !count && !debugOn {
		return
	}
	gitrun.Observe = func(args []string, d time.Duration, exit int, stderr string) {
		if count {
			factsMu.Lock()
			facts.git++
			factsMu.Unlock()
		}
		if debugOn {
			debugGit(args, d, exit, stderr)
		}
	}
}

// observeGit tells the git observer, when it is set, of a git process this
// package ran itself, not through gitrun.Run.
func observeGit(args []string, start time.Time, err error, stderr string) {
	if gitrun.Observe == nil {
		return
	}
	exit := 0
	if err != nil {
		exit = -1
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			exit = ee.ExitCode()
		}
	}
	gitrun.Observe(args, time.Since(start), exit, stderr)
}

// noteStore records the store a call resolved: the saved store of that name
// and folder, else the saved store whose folder it is (under the switch's
// folder a typed name may name none), else main. A name typed after --store
// that names no saved store is never recorded.
func noteStore(c chosenStore, stores []storeEntry) {
	if c.err != "" || c.dir == "" {
		return
	}
	facts.store = "main"
	dir := filepath.Clean(c.dir)
	for _, s := range stores {
		if filepath.Clean(s.dir) != dir {
			continue
		}
		if s.name == c.name {
			facts.store = s.name
			return
		}
		if facts.store == "main" {
			facts.store = s.name
		}
	}
}

// optionNames are the option names helpTable gives a built-in command, a
// name such as -w|--worktree as each of its parts.
func optionNames(cmd string) map[string]bool {
	names := map[string]bool{}
	for _, e := range helpTable {
		for _, form := range e.Forms {
			if f := strings.Fields(form); len(f) == 0 || f[0] != cmd {
				continue
			}
			for _, o := range e.Options {
				for _, n := range strings.Split(o.Name, "|") {
					names[n] = true
				}
			}
			break
		}
	}
	return names
}

// flagNames are the option names among a built-in command's arguments,
// before a --: an argument that is one of the command's option names, the
// name of one given as <name>=<value>, and --store (its value skipped), in
// the order given, at most maxFlags; and -- itself when it is there. Any
// other argument is a value and left out, whatever it starts with. A word
// that is not a built-in command has none.
func flagNames(cmd string, rest []string) []string {
	out := []string{}
	if !isBuiltinWord(cmd) {
		return out
	}
	names := optionNames(cmd)
	store := cmd != "hook" // takeStoreOpt reads --store for every other built-in word
	for i := 0; i < len(rest) && len(out) < maxFlags; i++ {
		a := rest[i]
		switch {
		case a == "--":
			return append(out, a)
		case store && a == storeOpt:
			out = append(out, storeOpt)
			i++ // its value
		case store && strings.HasPrefix(a, storeOpt+"="):
			out = append(out, storeOpt)
		case names[a]:
			out = append(out, a)
		default:
			if n, _, ok := strings.Cut(a, "="); ok && names[n] {
				out = append(out, n)
			}
		}
	}
	return out
}

// callerKind is who made the call: git's hook, a job, an assistant's shell
// or the user.
func callerKind(cmd string) string {
	switch {
	case cmd == "hook":
		return "hook"
	case os.Getenv("TOPICTREE_JOB") != "":
		return "job"
	case assistantShell():
		return "assistant"
	}
	return "user"
}

var reSessionID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// usageSession is the assistant session's id (Claude Code's, else Codex's),
// "" when there is none or it is not a plain id of at most 64 characters.
func usageSession() string {
	id := os.Getenv(claudeSessionVar)
	if id == "" {
		id = os.Getenv("CODEX_THREAD_ID")
	}
	if !reSessionID.MatchString(id) {
		return ""
	}
	return id
}

// endKind is the kind of how a call ended: the recovered refusal's (also
// under rules, which exits 0 after one), "" for a user-defined command's
// own exit status, else the kind its exit status means.
func endKind(e *exitErr, code int, userExit bool) string {
	switch {
	case e != nil:
		return e.refusalKind()
	case userExit:
		return ""
	}
	return exitErr{code: code}.refusalKind()
}

// usageRecord is a usage line's keys, in their order.
type usageRecord struct {
	T        string   `json:"t"`
	V        string   `json:"v"`
	Cmd      string   `json:"cmd"`
	Flags    []string `json:"flags"`
	Store    string   `json:"store"`
	Caller   string   `json:"caller"`
	Session  string   `json:"session"`
	Depth    int      `json:"depth"`
	Code     int      `json:"code"`
	Ms       int64    `json:"ms"`
	Kind     string   `json:"kind"`
	Proposal bool     `json:"proposal"`
	Git      int      `json:"git"`
	Index    bool     `json:"index"`
}

// usageLine is a call's usage line, without its newline.
func usageLine(f callFacts, code int, kind string, now time.Time) []byte {
	flags := f.flags
	if flags == nil {
		flags = []string{}
	}
	ms := now.Sub(f.start).Milliseconds()
	if ms < 0 {
		ms = 0
	}
	b, err := json.Marshal(usageRecord{
		T: now.Format(time.RFC3339), V: version, Cmd: f.cmd, Flags: flags, Store: f.store,
		Caller: callerKind(f.cmd), Session: usageSession(), Depth: commandDepth(),
		Code: code, Ms: ms, Kind: kind, Proposal: f.proposal, Git: f.git, Index: f.index,
	})
	if err != nil {
		return nil
	}
	return b
}

// writeUsage adds this call's line to the usage log when the switch is on
// and the call is not TopicTree's own child. It works from what the call
// already holds, prints nothing, and skips a log it cannot write.
func writeUsage(code int, kind string) {
	defer func() { _ = recover() }()
	if on, _ := usageSwitch(); !on || os.Getenv(internalVar) != "" {
		return
	}
	file := usageFile()
	if file == "" {
		return
	}
	now, _ := clock()
	factsMu.Lock()
	f := facts
	factsMu.Unlock()
	if line := usageLine(f, code, kind, now); line != nil {
		_ = calllog.Append(file, line)
	}
}
