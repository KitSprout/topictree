// Command topictree reads and writes TopicTree, the user's shared store of
// decisions, notes, tasks and pages, in format 3. A store's settings are its
// topictree.yaml, whose paths entries give each folder its kind (records,
// topic pages, list files, task pages, the store's own page kinds), write mode
// and route; records are add-only Markdown files under the records folder, by
// the store's local date; a file edited by hand in the store folder is checked
// in with `topictree checkin <path>`. Every write: lock, fetch and combine
// by the store's sync mode, check against the store, place, commit only its own
// paths on HEAD under TopicTree's identity, the check before the push, push to
// the configured branch (with automatic sync off, the write stays in the store folder).
// Text always comes on stdin.
//
// Exit 0: done and pushed. 1: refused, nothing written. 3: written in this store folder,
// push pending (do not repeat the write; the next call retries).
package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
	"topictree/internal/atomicfile"
	"topictree/internal/gitrun"
	"topictree/internal/userconf"
)

const (
	trailer     = "Written-by: topictree"
	pointerHead = "> Read this page through topictree now "
	pointerTail = ": the decisions in force shown there override it."
)

var (
	version = "0.15.0"
	// srcsum is the SHA-256 of the source the binary was built from (set by build.sh).
	srcsum = "dev"
)

func main() {
	// chat comes before anything reads the call: it needs no store, takes no
	// lock and passes every later argument on unchanged.
	if len(os.Args) > 1 && os.Args[1] == "chat" {
		os.Exit(cmdChat(os.Args[0], os.Args[2:]))
	}
	calledAs(os.Args[0]) // a store's short command names its store
	os.Exit(run(os.Args[1:]))
}

func run(args []string) (code int) {
	debugStart(args) // TOPICTREE_DEBUG is read once per call, here, before anything else
	resetFacts(args)
	clearing := false  // a usage --clear carried out writes no line: the files it removed are not made again
	usage.read = false // the switch is read once per call, here
	setGitObserver()
	// The terminal's layouts are read once per process, here; the console's
	// mode is put back when the call ends, however it ends (this deferred call
	// runs after the recovery below).
	defer readLayouts()()
	defer func() {
		var stopped *exitErr
		msg := ""
		if r := recover(); r != nil {
			e, ok := r.(exitErr)
			if !ok {
				panic(r)
			}
			stopped = &exitErr{code: e.code, kind: e.kind} // as it stopped, before rules makes it 0
			msg = e.msg
			if rulesCall && e.code != 0 {
				// The rules command reports why it could not read on standard output.
				fmt.Fprintln(std.out, "topictree: "+e.msg)
				e.code = 0
			} else if e.msg != "" {
				fmt.Fprintln(std.err, "topictree: "+e.msg)
			}
			if e.code == 1 {
				st.pagesNote(std.err)
			}
			code = e.code
		}
		st.cleanup()
		kind := endKind(stopped, code, facts.userExit)
		if clearing && (stopped == nil || stopped.kind != kindRefused) {
			return // a clear carried out writes no line; a refused one goes on and is logged as any refusal
		}
		writeUsage(code, kind)
		debugEnd(code, kind, msg)
	}()
	bare := len(args) == 0
	if bare {
		args = []string{"help"}
	}
	startDir, _ = os.Getwd()
	cmd, rest := args[0], args[1:]
	rulesCall = cmd == "rules"
	gitrun.Unset(gitrun.PathspecEnv)
	gitrun.UnsetUnsafe()
	if p := userconf.ConversionProblem(); p != "" {
		fmt.Fprintf(std.err, "topictree: %s\n", p)
	}
	// git's own hooks keep the variables git sets for them; every other call
	// drops them.
	if cmd != "hook" {
		callerEnv = os.Environ()
		gitrun.Unset(gitrun.RepoEnv)
	}
	takesStore := cmd != "hook" && isBuiltinWord(cmd) // takeStoreOpt reads --store for these
	typedStore := takesStore && storeTyped(rest)      // a --store typed after the command word, before any --
	// The words that work on the whole machine take no --store: asked over
	// the words as typed, so that a --store given twice or without a name is
	// refused the same way.
	if typedStore && wholeMachineWord(cmd, rest) {
		call.args = append([]string{cmd}, rest...)
		die("--store is not taken by topictree %s: it works on the whole machine, not on one store; run it without --store. Nothing written.", cmd)
	}
	if takesStore {
		rest = takeStoreOpt(rest) // after the command word only: the word is always first
	}
	call.args = append([]string{cmd}, rest...)
	clearing = cmd == "usage" && len(rest) == 1 && rest[0] == "--clear"
	if isBuiltinWord(cmd) && callStore.name == "all" && os.Getenv(storeDirEnv) == "" {
		return runAll(cmd, rest)
	}
	code = dispatch(cmd, rest)
	if bare {
		return 1
	}
	return code
}

// wholeMachineWord tells the words that work on the whole machine, not on one
// store: they take no --store. upgrade --finish is left to its own refusal,
// wherever it stands as an option before a --.
func wholeMachineWord(cmd string, rest []string) bool {
	switch cmd {
	case "backup", "usage":
		return true
	case "upgrade":
		for i := 0; i < len(rest); i++ {
			switch rest[i] {
			case "--":
				return true
			case storeOpt:
				i++ // the word after --store is its value, whatever it reads
			case "--finish":
				return false
			}
		}
		return true
	}
	return false
}

// storeTyped says whether a --store (or --store=<name>) is typed among the
// words, before a -- that ends the options.
func storeTyped(rest []string) bool {
	for _, a := range rest {
		if a == "--" {
			return false
		}
		if a == storeOpt || strings.HasPrefix(a, storeOpt+"=") {
			return true
		}
	}
	return false
}

// dispatch runs one command. A kept write (a proposal) is run again through
// it, by confirm and by status <id>.
func dispatch(cmd string, rest []string) int {
	if (cmd == "confirm" || cmd == "discard") && commandDepth() > 0 {
		die("%s is unavailable inside a user-defined command. Run it directly", cmd)
	}
	if isBuiltinWord(cmd) && !setsUpItself(cmd, rest) {
		st.setup()
	}
	switch cmd {
	case "init":
		cmdInit(rest)
	case "setup":
		cmdSetup(rest)
	case "skill":
		cmdSkill(rest)
	case "identity":
		cmdIdentity(rest)
	case "fix":
		cmdFix(rest)
	case "refile":
		cmdRefile(rest)
	case "topic":
		cmdTopic(rest)
	case "now":
		cmdNow(rest)
	case "log":
		cmdLog(rest)
	case "settings":
		cmdSettings(rest)
	case "find":
		cmdFind(rest)
	case "checkin":
		cmdCheckin(rest)
	case "add":
		cmdAdd(rest)
	case "entry":
		cmdEntry(rest)
	case "update":
		cmdUpdate(rest)
	case "checkbox":
		cmdCheckbox(rest)
	case "anchor":
		cmdAnchor(rest)
	case "resolve":
		cmdResolve(rest)
	case "status":
		cmdStatus(rest)
	case "confirm":
		return cmdConfirm(rest)
	case "discard":
		cmdDiscard(rest)
	case "repair":
		cmdRepair(rest)
	case "value":
		cmdValue(rest)
	case "scan":
		cmdScan(rest)
	case "sync":
		cmdSync(rest)
	case "batch":
		cmdBatch(rest)
	case "commands":
		cmdCommands(rest)
	case "version", "--version":
		if len(rest) == 1 && rest[0] == "--source" {
			say("%s", srcsum)
		} else {
			self, _ := os.Executable()
			say("%s%s), %s", versionPrefix(version), short(srcsum, 12), self)
		}
	case "check":
		cmdCheck(rest)
	case "git":
		cmdGit(rest)
	case "worktree":
		cmdWorktree(rest)
	case "pr":
		cmdPR(rest)
	case "hook":
		cmdHook(rest)
	case "rules":
		cmdRules(rest)
	case "deinit":
		cmdDeinit(rest)
	case "backup":
		cmdBackup(rest)
	case "usage":
		cmdUsage(rest)
	case "upgrade":
		return cmdUpgrade(rest)
	case "help", "--help", "-h":
		help(rest)
	case "chat":
		die("chat is taken only as the first word of a call: topictree chat [<arguments>…]")
	default:
		if replay != nil {
			dieKind(kindUsage, "unknown command '%s'; see topictree help", cmd)
		}
		return runUserCommand(cmd, rest)
	}
	return 0
}

func short(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// help prints the overview or the detailed entries selected by the help words.
func help(words []string) {
	if len(words) == 0 {
		say("%s", strings.TrimSuffix(helpOverviewFor(layoutOf(std.say)), "\n"))
		helpCommandSummary()
		return
	}
	l := layoutOf(std.say)
	if len(words) == 1 && words[0] == helpOptionsWord {
		say("%s", strings.TrimSuffix(helpPage(l, []helpEntry{helpGeneral}, nil), "\n"))
		return
	}
	var kind string
	if len(words) == 2 && words[0] == "add" && words[1] != "note" && words[1] != "decision" && words[1] != "<kind>" {
		kind = words[1]
		if kind != "task" {
			words = []string{"add", "<kind>"}
		}
	}
	matches := helpEntries(words)
	if len(matches) == 0 {
		if len(words) == 1 && !isBuiltinWord(words[0]) && showUserCommandHelp(words[0]) {
			return
		}
		die("no command '%s' in topictree help; topictree help lists them all", escapeDisplay(strings.Join(words, " ")))
	}
	var after []string
	if kind != "" {
		after = helpKind(kind, l)
	}
	say("%s", strings.TrimSuffix(helpPage(l, matches, after), "\n"))
}

// formStarts says whether a help form starts with the words.
func formStarts(form string, words []string) bool {
	var toks []string
	depth := 0
	for _, t := range strings.Fields(form) {
		if depth > 0 || strings.HasPrefix(t, "[") {
			depth += strings.Count(t, "[") - strings.Count(t, "]")
			continue
		}
		toks = append(toks, t)
	}
	if len(toks) < len(words) {
		return false
	}
	for i, w := range words {
		ok := false
		for _, alt := range strings.Split(strings.TrimSuffix(toks[i], ","), "|") {
			if alt == w {
				ok = true
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

// helpKind is what help add <kind> prints after the entry: the kind as the
// store declares it, read from the store folder as it stands (help fetches
// nothing), or, with no store folder set, where a store's kinds are listed.
func helpKind(name string, l layout) []string {
	if c, _ := storeDirValue(); c == "" {
		return []string{"  A store's kinds: topictree settings, with its store folder set up (topictree init)."}
	}
	st.setup()
	sto := loadStore(workSource())
	sto.mustRead()
	if sto.Settings.Broken {
		// every setting is at its default: the store's kinds cannot be told
		die("%s is not valid YAML, so this store's kinds cannot be read; topictree check says what is wrong.", settingsFile)
	}
	var b strings.Builder
	if !printKindHelp(&b, l, sto, name) {
		die("no kind '%s' in this store; topictree settings lists them", name)
	}
	return strings.Split(strings.TrimRight(b.String(), "\n"), "\n")
}

// readText reads the text from stdin, without CRs and surrounding blank lines.
func readText(what string) string {
	if replay != nil {
		return replay.text // a kept write run again reads the text it was given
	}
	if stdinNow() != stdinReads {
		die("pass the %s on stdin through a quoted heredoc: topictree ... <<'EOF' (text) EOF. Nothing written.", what)
	}
	b, _ := io.ReadAll(os.Stdin)
	t := strings.Trim(normalize(string(b)), "\n")
	if strings.TrimSpace(t) == "" {
		die("the %s is empty. Nothing written.", what)
	}
	call.text = t
	return t
}

func oneLine(t, what string) {
	if strings.Contains(t, "\n") {
		die("the %s must be one line. Nothing written.", what)
	}
}

// setPointer makes the page's first line after its title the pointer line.
func setPointer(content, slug string) (string, bool) {
	ptr := pointerHead + slug + pointerTail
	lines := strings.Split(strings.ReplaceAll(content, "\r", ""), "\n")
	if len(lines) > 1 && lines[1] == ptr {
		return content, false
	}
	if len(lines) > 2 && lines[1] == "" && lines[2] == ptr {
		return content, false
	}
	out := []string{lines[0], ptr}
	rest := lines[1:]
	if len(rest) > 0 && strings.HasPrefix(rest[0], pointerHead) {
		rest = rest[1:]
	}
	out = append(out, rest...)
	return strings.Join(out, "\n"), true
}

// repairList prints the count of the store's problems and the first of them:
// what each sync and status show of what check lists.
func (sto *Store) repairList() {
	title, details := sto.repairNote()
	if title != "" {
		say("%s\n%s", title, strings.Join(details, "\n"))
	}
}

func (sto *Store) repairNote() (title string, details []string) {
	// What bare check finds: the store's problems and, in the store folder, a missing
	// hook line.
	ps := append(append([]Problem{}, sto.Problems...), st.hookProblems()...)
	n, files, _ := counts(ps)
	if n == 0 {
		return "", nil
	}
	title = fmt.Sprintf(storeCmds("repair list: %s in %s; topictree check lists them. The first:"), countOf(n, "problem"), countOf(files, "file"))
	for _, p := range ps[:min(len(ps), 3)] {
		details = append(details, fmt.Sprintf("  %s", p))
	}
	return title, details
}

type statusKind int

const (
	statusAlways statusKind = iota
	statusWaiting
	statusSide
	statusInforming
)

// statusGroup is the verb a waiting status line is classed under. It is a
// struct so that no string literal converts to it: every group is one of the
// variables below, listed in waitingGroups in the order nothingWaits names
// them, so a waiting line cannot sit under a word the verdict sentence does
// not cover. The zero value is the group of a line that does not wait.
type statusGroup struct{ word string }

var (
	groupConfirm  = statusGroup{"confirm"}
	groupPush     = statusGroup{"push"}
	groupMerge    = statusGroup{"merge"}
	groupTakeIn   = statusGroup{"take in"}
	groupUpdate   = statusGroup{"update"}
	groupCheckIn  = statusGroup{"check in"}
	groupTellUser = statusGroup{"tell the user of"}
	groupResume   = statusGroup{"resume"}
	groupRedo     = statusGroup{"redo"}
	groupRepair   = statusGroup{"repair"}
	groupSetUp    = statusGroup{"set up"}
)

var noGroup statusGroup

var waitingGroups = []statusGroup{groupConfirm, groupPush, groupMerge, groupTakeIn, groupUpdate, groupCheckIn, groupTellUser, groupResume, groupRedo, groupRepair, groupSetUp}

var nothingWaits = nothingWaitsSentence()

func nothingWaitsSentence() string {
	words := make([]string, len(waitingGroups))
	for i, g := range waitingGroups {
		words[i] = g.word
	}
	return "Nothing waits: nothing to " + strings.Join(words[:len(words)-1], ", ") + " or " + words[len(words)-1] + "."
}

type statusEntry struct {
	group   statusGroup // for waiting lines, one of waitingGroups
	text    string
	heading bool
	details []string
}

type statusReport struct {
	lines [statusInforming + 1][]statusEntry
}

func (r *statusReport) statusLine(kind statusKind, group statusGroup, format string, args ...any) {
	if text := fmt.Sprintf(storeCmds(format), args...); text != "" {
		r.lines[kind] = append(r.lines[kind], statusEntry{group: group, text: escapeDisplayWithTabs(text)})
	}
}

func (r *statusReport) statusHeading(group statusGroup, details []string, format string, args ...any) {
	r.statusLine(statusWaiting, group, format, args...)
	lines := r.lines[statusWaiting]
	entry := &lines[len(lines)-1]
	entry.heading, entry.details = true, details
}

func (r *statusReport) print(w io.Writer) {
	l := layoutOf(w)
	for kind, entries := range r.lines {
		// Before a store is selected, an upgrade, or Claude Code's permission
		// entries, can wait even when setup stops. In that case there is no
		// store verdict to print.
		if statusKind(kind) == statusWaiting && len(entries) == 0 && len(r.lines[statusAlways]) > 0 {
			fmt.Fprintln(w, nothingWaits)
		}
		for _, e := range entries {
			text := e.text
			if e.heading {
				text = l.heading(text)
			}
			fmt.Fprintln(w, text)
			for _, detail := range e.details {
				fmt.Fprintln(w, escapeDisplayWithTabs(detail))
			}
		}
	}
}

func statusMade(made string) string {
	if t, err := time.Parse("2006-01-02T15:04:05", made); err == nil {
		return "made " + t.Format("2006-01-02T15:04")
	}
	return "made unknown"
}

func statusRows(rows [][]string) []string {
	lines := columns(rows)
	for i := range lines {
		lines[i] = "  " + lines[i]
	}
	return lines
}

func (r *statusReport) skillNotices(copy string) {
	collectSkillStatus(copy, true, func(kind statusKind, lines ...string) {
		var group statusGroup
		if kind == statusWaiting {
			group = groupSetUp
		}
		for _, line := range lines {
			r.statusLine(kind, group, "%s", line)
		}
	})
}

func cmdStatus(args []string) {
	switch {
	case len(args) == 1 && args[0] == "--json":
		statusJSON()
		return
	case len(args) == 1 && reUpgradeID.MatchString(args[0]):
		upgradeProposalStatus(args[0]) // the machine's, before any store is chosen
		return
	case len(args) == 1:
		proposalStatus(args[0])
		return
	case len(args) > 1:
		die("usage: topictree status [--json] | topictree status <proposal id>")
	}
	if runtime.GOOS == "windows" {
		// the old program an upgrade moved aside, which Windows held open
		// while it ran
		removeOldAsides(programFile())
	}
	var report statusReport
	defer report.print(std.say)
	// The machine's upgrade proposal and the line on Claude Code's permission
	// entries are also shown if store setup stops.
	upgradeWaitingNote(&report)
	claudeWaitingNote(&report)
	st.setup()
	host := st.host
	if host == "" {
		host = "not set"
	}
	_, from := storeDirValue()
	report.statusLine(statusAlways, noGroup, "topictree %s (source %s); store folder: %s (from %s); host: %s; branch: %s", version, short(srcsum, 12), st.copy, from, host, st.branch)
	report.statusLine(statusAlways, noGroup, "%s", storesLine())
	if _, err := userconf.LoadStrict(); err != nil {
		report.statusLine(statusSide, noGroup, "repository commands: unknown")
		report.statusLine(statusSide, noGroup, "usage log: unknown")
	} else {
		_, confirmLine := confirmFor(chooseStore())
		if confirmLine != confirmOnLine {
			report.statusLine(statusSide, noGroup, "%s", confirmLine)
		}
		_, usageLine := usageSwitch()
		if usageLine != "usage log: off" {
			report.statusLine(statusSide, noGroup, "%s", usageLine)
		}
	}
	report.statusLine(statusWaiting, groupSetUp, "%s", renameLine(st.host))
	shortCmdLines(&report, st.host)
	report.skillNotices(st.copy)
	if b, err := os.ReadFile(st.tt("binary-version")); err == nil {
		if f := strings.Fields(string(b)); len(f) > 0 && f[0] != version {
			report.statusLine(statusWaiting, groupSetUp, "the store folder's hooks run topictree %s, not this call's %s (a session started before an update or after a rollback keeps the newer one); topictree init installs this call's version", f[0], version)
		}
	} else if !os.IsNotExist(err) {
		report.statusLine(statusWaiting, groupSetUp, "the store folder's hooks run topictree: unknown")
	}
	st.remoteStatus(&report)
	st.recoveryStatus(&report)
	if f, err := readForeignRecords(); err != nil {
		report.statusLine(statusWaiting, groupRepair, "record files not written by topictree: unknown")
	} else if len(f) > 0 {
		for i := range f {
			f[i] = "  " + f[i]
		}
		report.statusHeading(groupRepair, f, "record files not written by topictree (never committed by it):")
	}
	edited, refusedAt, err := st.statusFiles()
	proposed := st.proposedCheckIns()
	if err != nil {
		report.statusLine(statusWaiting, groupCheckIn, "files not checked in: unknown")
	} else {
		var offered []string
		for _, p := range edited {
			if !proposed[p] {
				offered = append(offered, p)
			}
		}
		if len(offered) > 0 {
			report.statusLine(statusWaiting, groupCheckIn, "files not checked in: %s (yours: topictree checkin <path>…; another's: tell the user)", strings.Join(offered, ", "))
		}
		if len(refusedAt) > 0 {
			report.statusLine(statusWaiting, groupTellUser, "files changed in the store folder where the route is refused: %s (only the user changes them; tell the user)", strings.Join(refusedAt, ", "))
		}
	}
	if staged, err := git("diff", "--cached", "--name-only", "-z"); err != nil {
		report.statusLine(statusWaiting, groupCheckIn, "staged changes: unknown")
	} else if staged != "" {
		report.statusLine(statusWaiting, groupCheckIn, "staged changes topictree did not make: %s", strings.ReplaceAll(strings.TrimSuffix(staged, "\x00"), "\x00", ", "))
	}
	lock := filepath.Join(st.gitDir, "index.lock")
	if _, err := os.Stat(lock); err == nil {
		report.statusLine(statusWaiting, groupRepair, "git's index lock (%s) is present: another git command is running, or one was killed; while it stays, every write fails. Tell the user.", lock)
	} else if !os.IsNotExist(err) {
		report.statusLine(statusWaiting, groupRepair, "git's index lock: unknown")
	}
	st.leaksNote(&report)
	st.proposalsNote(&report)
	branches, branchesErr := st.readPRBranches()
	st.prNote(&report, branches, branchesErr)
	worktrees, worktreesErr := st.readWorktrees(true)
	st.keptBranchesNote(&report, worktrees, worktreesErr, branches, branchesErr)
	st.asideNote(&report)
	sto := loadStore(workSource())
	if why := sto.unusable(); why != "" {
		report.statusLine(statusWaiting, groupRepair, "the store cannot be used: %s", why)
	}
	if title, details := sto.repairNote(); title != "" {
		report.statusHeading(groupRepair, details, "%s", title)
	}
	if worktreesErr != nil {
		report.statusLine(statusSide, noGroup, "worktrees: unknown")
	} else if n := len(worktrees); n > 0 {
		report.statusLine(statusSide, noGroup, "worktrees: %d (topictree worktree list)", n)
	}
	switch credential, err := st.readTextStatusCredential(); {
	case err != nil:
		report.statusLine(statusSide, noGroup, "credential: unknown")
	case credential == "in_use":
		report.statusLine(statusSide, noGroup, "credential: the folder's key, %s", st.keyFile())
	case credential == "not_in_use":
		report.statusLine(statusWaiting, groupSetUp, "credential: the folder's key %s exists but is not in use yet (topictree setup key)", st.keyFile())
	}
	if note, err := st.readPagesNote(proposed); err != nil {
		report.statusLine(statusWaiting, groupCheckIn, "Pages edited but not checked in: unknown")
	} else {
		report.statusLine(statusWaiting, groupCheckIn, "%s", note)
	}
}

func (s *State) remoteStatus(report *statusReport) {
	_, _, remoteErr := gitCmd(0, nil, "remote", "get-url", "origin")
	switch {
	case gitExited(remoteErr, 2):
		report.statusLine(statusSide, noGroup, "remote: none")
	case remoteErr != nil:
		report.statusLine(statusWaiting, groupPush, "remote: unknown")
	}
	if off, err := s.readAutoSync(); err != nil && !os.IsNotExist(err) {
		report.statusLine(statusSide, noGroup, "automatic sync: unknown")
	} else if off {
		report.statusLine(statusSide, noGroup, "automatic sync: off (writes stay in this store folder; topictree sync pushes them)")
	}
	if remoteErr == nil {
		age, err := s.fetchAge()
		switch {
		case os.IsNotExist(err):
			report.statusLine(statusSide, noGroup, "last fetch: never")
		case err != nil:
			report.statusLine(statusSide, noGroup, "last fetch: unknown")
		case age > int64((24*time.Hour)/time.Second):
			report.statusLine(statusSide, noGroup, "last fetch: %d s ago", age)
		}
		switch n := pendingCount(s.remoteRef()); n {
		case "0":
		case "?":
			report.statusLine(statusWaiting, groupPush, "commits not pushed: unknown")
		default:
			report.statusLine(statusWaiting, groupPush, "commits not pushed: %s", n)
		}
	}
	s.stopStatus(report)
}

func (s *State) fetchAge() (int64, error) {
	b, err := os.ReadFile(s.tt("last-fetch"))
	if err != nil {
		return 0, err
	}
	stamp, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	return time.Now().Unix() - stamp, err
}

func (s *State) stopStatus(report *statusReport) {
	x, ok, seen, err := s.readStopView3()
	if err != nil {
		report.statusLine(statusWaiting, groupTakeIn, "behind the remote: unknown")
	}
	if !ok {
		return
	}
	switch {
	case x.state == "held back":
		report.statusLine(statusWaiting, groupPush, "pushes held back since %s: %s", x.since, x.outcome)
	case x.reason == "newer format":
		report.statusLine(statusWaiting, groupUpdate, "behind the remote since %s: %s", x.since, x.outcome)
	default:
		report.statusLine(statusWaiting, groupTakeIn, "behind the remote since %s: %s", x.since, x.outcome)
	}
	if seen.newer != "" && x.reason != "newer format" {
		report.statusLine(statusWaiting, groupUpdate, "%s: nothing of it is taken in until topictree is updated", newerRemote(seen.newer))
	} else if seen.waiting && x.reason != "waiting" {
		report.statusLine(statusWaiting, groupTakeIn, "behind the remote: %s", waitingOutcome(seen.n))
	}
}

func (s *State) recoveryStatus(report *statusReport) {
	if j, ok, err := s.readStatusJournal(); err != nil && !os.IsNotExist(err) {
		report.statusLine(statusWaiting, groupResume, "an interrupted write waits to be repaired by the next write: unknown")
	} else if ok {
		report.statusLine(statusWaiting, groupResume, "an interrupted write waits to be repaired by the next write: %s", j.record)
	}
	if _, err := os.Stat(s.tt("placing")); err == nil {
		report.statusLine(statusWaiting, groupResume, "an interrupted sync waits to be finished by the next write or topictree sync")
	} else if !os.IsNotExist(err) {
		report.statusLine(statusWaiting, groupResume, "an interrupted sync: unknown")
	}
	if b, err := os.ReadFile(s.tt("unplaced")); err == nil {
		var ps []string
		for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			if p, _, _ := strings.Cut(l, "\t"); p != "" {
				ps = append(ps, p)
			}
		}
		report.statusLine(statusWaiting, groupResume, "files committed but not yet written in the store folder: %s (the next write tries again; while they wait, each reads as changed: do not check it in)", strings.Join(ps, ", "))
	} else if !os.IsNotExist(err) {
		report.statusLine(statusWaiting, groupResume, "files committed but not yet written in the store folder: unknown")
	}
}

// statusFiles reports the working-tree changes that can be checked in and
// the paths whose route is refused, using the routes committed at HEAD.
// It preserves rows Git returned alongside an error for status --json.
func (s *State) statusFiles() (edited, refused []string, err error) {
	records, _ := s.storeFolders()
	out, err := git("-c", "core.fsmonitor=false", "status", "--porcelain", "--no-renames", "--untracked-files=all", "-z")
	if out == "" {
		return nil, nil, err
	}
	set := headSettings()
	for _, e := range strings.Split(out, "\x00") {
		if len(e) <= 3 || e[1] == ' ' || inFolder(e[3:], records) {
			continue
		}
		p := e[3:]
		if routable(set) && settingsTrouble(set) == "" {
			switch route, kind := set.pathRoute(p, false); {
			case kind == "excluded":
				continue
			case route == "refused":
				refused = append(refused, p)
				continue
			}
		}
		edited = append(edited, p)
	}
	return edited, refused, err
}

// statusCredential reports whether Git uses the store folder's own key.
func (s *State) statusCredential() string {
	credential, _ := s.readStatusCredential()
	return credential
}

func (s *State) readStatusCredential() (string, error) {
	fi, err := os.Stat(s.keyFile())
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	c, _, err := gitCmd(0, nil, "config", "--local", "--get", "core.sshCommand")
	// Preserve the JSON value when the key path exists but cannot be used.
	credential := "not_in_use"
	if strings.TrimRight(c, "\n") == s.sshCommand() {
		credential = "in_use"
	}
	if !fi.Mode().IsRegular() {
		return credential, fmt.Errorf("the store key is not a regular file")
	}
	if gitExited(err, 1) {
		err = nil // no core.sshCommand is configured
	}
	return credential, err
}

// renameLine is what status says when the shown store is saved under a name
// its topictree.yaml no longer gives: init renames its section.
func renameLine(host string) string {
	c := chooseStore()
	if c.dir == "" || c.name == "" || !isSaved(c.name, c.dir) {
		return ""
	}
	s := loadSettings()
	if s.Missing || unreadName(s) || s.BadName != "" || storeName(s.Name) == c.name {
		return ""
	}
	if host == "" || !hostOK(host) {
		host = "<name>"
	}
	now := "now names it " + s.Name
	if s.Name == "" {
		now = "now gives it no name, which makes it store main"
	}
	return fmt.Sprintf("store %s's %s %s; topictree init --store %s --host %s renames it here (the folder stays where it is).", c.name, settingsFile, now, c.name, host)
}

func hostOK(h string) bool { return slugOK(h) && len(h) <= 30 }

// initOpts is what topictree init is given.
type initOpts struct {
	host, remote, branch, timezone, dir string
	owners                              []string
	primary                             bool   // --primary: the store becomes the machine's primary store
	cmd                                 string // --cmd: the store's short command
	name                                string // --name: a new store's name, written into its topictree.yaml
}

const initUsage = "topictree init [--dir <folder>] --host <lowercase name> [--remote <url>] [--branch <name>] [--name <store name>] [--owner <e-mail>]… [--timezone <zone>] [--primary] [--cmd <word>]"

func parseInit(args []string) initOpts {
	var o initOpts
	for i := 0; i < len(args); i++ {
		a := args[i]
		val := func() string {
			if i+1 >= len(args) {
				die("%s needs a value; usage: %s", a, initUsage)
			}
			i++
			return args[i]
		}
		switch a {
		case "--host":
			o.host = val()
		case "--remote":
			o.remote = val()
		case "--branch":
			o.branch = val()
		case "--timezone":
			o.timezone = val()
		case "--owner":
			o.owners = append(o.owners, val())
		case "--dir":
			o.dir = nonEmpty(a, val())
		case "--primary":
			o.primary = true
		case "--cmd":
			o.cmd = nonEmpty(a, val())
		case "--name":
			o.name = nonEmpty(a, val())
		default:
			die("topictree init does not take %s; usage: %s", a, initUsage)
		}
	}
	return o
}

// nonEmpty refuses an empty value for an init option that would otherwise
// read as not given.
func nonEmpty(opt, v string) string {
	if v == "" {
		die("%s needs a value; usage: %s", opt, initUsage)
	}
	return v
}

func cmdInit(args []string) {
	o := parseInit(args)
	needGit()
	st.forceHooks = true // init installs its own version: the way to roll back on purpose
	// --dir names the store folder and saves its path for later calls;
	// without it the path comes from the environment or the saved one, and
	// a --remote no saved store has is cloned into the default parent.
	deflt := false
	if o.name != "" && !storeNameOK(o.name) {
		die("--name takes a store's name: lowercase letters, digits and hyphens, starting with a letter, at most 30 long (not all), such as personal or home; '%s' is not one. Nothing changed.", o.name)
	}
	if o.dir != "" {
		if !filepath.IsAbs(o.dir) {
			die("--dir takes an absolute path (got '%s'). Nothing changed.", o.dir)
		}
		if c, name := storeDirValue(); c != "" && name == storeDirEnv && filepath.Clean(c) != filepath.Clean(o.dir) {
			die("%s is set (%s) and overrides a saved path, so --dir %s would not be used by later calls; unset %s or leave --dir out. Nothing changed.", name, c, o.dir, name)
		}
		st.copy = filepath.Clean(o.dir)
		printStore = "" // the folder may be no saved store yet; save says which it is
	} else {
		st.copy, deflt = initPlacement(o.remote)
	}
	if !hostOK(o.host) {
		die("usage: %s; the host name is lowercase letters, digits and hyphens, not a Windows-reserved name", initUsage)
	}
	for _, m := range o.owners {
		if !reEmail.MatchString(m) {
			die("--owner takes the e-mail of a commit identity; '%s' is not one. Nothing changed.", m)
		}
		if atAssistantDomain(m) {
			die("--owner takes the e-mail of a person who commits to this store by hand; '%s' is at assistant.topictree.invalid, the domain of an assistant's commits. Nothing changed.", m)
		}
	}
	if o.timezone != "" {
		if _, ok := zoneNamed(o.timezone); !ok {
			die("--timezone takes an IANA zone name such as Asia/Taipei; '%s' is not one this topictree knows. Nothing changed.", o.timezone)
		}
	}
	br := o.branch
	fresh := false
	heldNoStore := heldNoStoreAt(st.copy, deflt) // before any clone or setup
	// The default placement clones into a temporary folder in the parent and
	// renames it to the store's name once it is read; until then every
	// refusal removes the temporary folder.
	parent, temp, into := "", "", ""
	defer func() {
		if temp != "" {
			_ = os.Chdir(parent)
			_ = os.RemoveAll(temp)
		}
	}()
	if deflt {
		var err error
		if parent, err = defaultStoreParent(); err != nil {
			die("the home folder, where a new store's folder goes, is not known (%v); choose the store folder with --dir <folder>. Nothing changed.", err)
		}
		if err := os.MkdirAll(parent, 0o755); err != nil {
			die("cannot make %s for the store folder: %v; choose another with --dir <folder>. Nothing changed.", parent, err)
		}
		if exists(filepath.Join(parent, ".git")) {
			die("%s, where a new store's folder goes, is itself a git repository (an older store's folder, say), and a store is not put inside another repository; choose the store folder with --dir <folder>. Nothing changed.", parent)
		}
		stores, _ := registry()
		for _, s := range stores {
			if filepath.Clean(s.dir) == filepath.Clean(parent) {
				die("%s, where a new store's folder goes, is store %s's folder; choose the store folder with --dir <folder>. Nothing changed.", parent, s.name)
			}
		}
		if temp, err = initTempDir(parent); err != nil {
			die("cannot make a temporary folder in %s for the clone: %v. Nothing changed.", parent, err)
		}
		st.copy = temp
		into = "a temporary folder in " + parent
	}
	if fi, err := os.Stat(filepath.Join(st.copy, ".git")); err != nil || !fi.IsDir() {
		if into == "" {
			into = st.copy
		}
		if o.remote == "" {
			die("no store folder at %s; add --remote <url> to clone one", st.copy)
		}
		if ents, err := os.ReadDir(st.copy); err == nil && len(ents) > 0 {
			die("%s exists and is not empty; choose an empty or new folder", st.copy)
		}
		if br == "" {
			br = "main"
		}
		if _, errOut, err := gitCmd(10*time.Minute, nil, "clone", "-c", "core.autocrlf=false", "-c", "core.eol=lf", "-q", "-b", br, o.remote, st.copy); err != nil {
			// A remote that holds no branch at all takes the store's first
			// commit, the settings init writes.
			heads, _, lerr := gitCmd(time.Minute, nil, "ls-remote", "--heads", "--", o.remote)
			if lerr != nil || strings.TrimSpace(heads) != "" {
				die("could not clone branch '%s' of the remote into %s: %s", br, into, gitrun.FirstLine(errOut, err))
			}
			// git clone took back what it made; nothing else is removed here
			if _, errOut, err := gitCmd(time.Minute, nil, "init", "-q", "-b", br, st.copy); err != nil {
				if deflt {
					die("could not make the store folder in %s: %s", into, gitrun.FirstLine(errOut, err))
				}
				die("could not make the store folder %s: %s", st.copy, gitrun.FirstLine(errOut, err))
			}
			if _, errOut, err := gitCmd(time.Minute, nil, "-C", st.copy, "remote", "add", "origin", o.remote); err != nil {
				die("could not name the remote in %s: %s", into, gitrun.FirstLine(errOut, err))
			}
			st.emptyRemote = true
		}
		fresh = true
	}
	if deflt {
		st.copy = placeClone(parent, temp, o.name)
		temp = ""
	}
	if err := os.Chdir(st.copy); err != nil {
		die("cannot enter %s: %v", st.copy, err)
	}
	// A clone that is there already and that topictree init did not set up is
	// taken as this machine's store folder only when its remote is named: a mistyped
	// copy path must not turn another project's clone into a store and push
	// to that project. A repository without a remote pushes nowhere.
	if !fresh && o.remote == "" {
		h, _ := git("config", "--local", "--get", "topictree.host")
		if origin, _ := git("remote", "get-url", "origin"); h == "" && origin != "" {
			die("%s holds a clone that topictree init did not set up (its remote is %s). To make it this machine's store folder, name that remote: --remote <url>. Nothing changed.", st.copy, origin)
		}
	}
	if !fresh && o.remote != "" {
		if cur, _ := git("remote", "get-url", "origin"); cur != o.remote {
			die("this store folder's remote is %s; topictree init does not change it (got --remote %s). Nothing changed.", cur, o.remote)
		}
	}
	if old, _ := git("config", "--local", "--get", "topictree.host"); old != "" && old != o.host {
		die("this store folder is already host '%s'; a store folder keeps its host name", old)
	}
	cur, _ := git("symbolic-ref", "-q", "--short", "HEAD")
	if br == "" {
		// An existing copy keeps its branch unless --branch says otherwise.
		if cfg, _ := git("config", "--local", "--get", "topictree.branch"); cfg != "" {
			br = cfg
		} else {
			br = cur
		}
	}
	if cur != br {
		if out, _ := git("status", "--porcelain"); out != "" {
			die("the store folder has uncommitted changes; check them in before switching to '%s'. Nothing changed.", br)
		}
		if n := pendingCount("refs/remotes/origin/" + cur); n != "0" && n != "?" {
			die("%s commit(s) on '%s' are not pushed yet; run topictree sync first. Nothing changed.", n, cur)
		}
		if _, err := gitNet("fetch", "-q", "origin", "+refs/heads/"+br+":refs/remotes/origin/"+br); err != nil {
			die("the branch '%s' cannot be fetched from the remote: %v. Nothing changed.", br, err)
		}
		gd, _ := git("rev-parse", "--absolute-git-dir")
		if b, err := os.ReadFile(filepath.Join(gd, "topictree", "base-"+strings.ReplaceAll(br, "/", "_"))); err == nil {
			if base := strings.TrimSpace(string(b)); base != "" && !gitOK("merge-base", "--is-ancestor", base, "refs/remotes/origin/"+br) {
				die("the remote branch '%s' was rewritten since this store folder last saw it; topictree init does not reuse such a store folder. Move the folder aside and run topictree init into a new or empty folder. Nothing changed.", br)
			}
		}
		// The checkout below sets the local branch to the remote's: commits of
		// its own that the remote lacks would be left off it, after the rewritten branch's refusal, which says more.
		if gitOK("rev-parse", "-q", "--verify", "refs/heads/"+br) {
			if n, _ := git("rev-list", "--count", "refs/remotes/origin/"+br+"..refs/heads/"+br); n != "" && n != "0" {
				die("the local branch '%s' holds %s commit(s) the remote's '%s' does not; push or move them before topictree init switches to it. Nothing changed.", br, n, br)
			}
		}
	}
	// The settings init goes by are the ones of the branch it leaves the folder
	// on: the fetched branch when it switches, else the folder's HEAD (as every
	// other command reads the format), a fresh clone's checkout, or what the
	// folder holds when it has no commit yet.
	settings := loadSettings()
	if cur != br {
		if t, err := treeSource("refs/remotes/origin/" + br); err == nil {
			settings = settingsAt(t)
		}
	} else if !fresh {
		if t, err := treeSource("HEAD"); err == nil {
			settings = settingsAt(t)
		}
	}
	// What the config file is to hold for this store folder: a second store is
	// added beside the first by its name, never in its place.
	left := " Nothing changed."
	if fresh {
		left = " The clone is left there."
	}
	refuseNames(settings, o.name, left, unreadRefused(deflt, st.copy))
	name := settings.Name
	if settings.Missing {
		name = o.name // the topictree.yaml init writes gives it
	}
	cmdLeft := "" // a refused --cmd after the default placement's rename: the clone is reused with --dir
	if deflt {
		cmdLeft = " The clone is left there; run topictree init again, adding --dir " + shellWords([]string{st.copy}) + "."
	}
	plan := planInit(st.copy, o.dir != "" || deflt, name, !unreadName(settings), o.primary, fresh, o.cmd, cmdLeft)
	plan.heldNoStore = heldNoStore
	// Every refusal comes before anything in the repository is changed. A
	// repository without topictree.yaml gets one, from --owner and the zone; one
	// that has it keeps it as it is.
	zone := o.timezone
	switch {
	case settings.Missing:
		where := "Nothing was changed."
		if fresh {
			where = "The clone is left there; run topictree init again with them."
			if deflt {
				where = "The clone is left there; run topictree init again with them, adding --dir " + shellWords([]string{st.copy}) + "."
			}
		}
		if len(o.owners) == 0 {
			die("the repository at %s has no %s, and topictree init writes one: add --owner <e-mail> for each person who commits to this store by hand, and --timezone <zone> unless this machine's zone is the store's. %s", st.copy, settingsFile, where)
		}
		if zone == "" {
			if zone, _ = machineZone(); zone == "" {
				why := "no TZ, and the system's zone file names none"
				if tz := os.Getenv("TZ"); tz != "" {
					why = "TZ is set to '" + tz + "', which names no zone topictree knows"
				}
				die("this machine's time zone has no name topictree can read (%s); add --timezone <zone>, such as Asia/Taipei. %s", why, where)
			}
		}
	case len(o.owners) > 0 || o.timezone != "":
		where := "" // a clone this call made is said, as above
		if fresh {
			where = " The clone is left there; run topictree init again without them."
			if deflt {
				where = " The clone is left there; run topictree init again without them, adding --dir " + shellWords([]string{st.copy}) + "."
			}
		}
		die("the repository at %s has a %s, and topictree init changes nothing in it: a change of the settings is the user's own, confirmed edit. Leave --owner and --timezone out.%s", st.copy, settingsFile, where)
	}
	// The folder held no store folder: a confirm_commands value saved for it
	// was given for an earlier folder. It is set on before topictree.host
	// below makes this one a folder init set up, so that a run stopped before
	// plan.save cannot leave it honoured.
	if heldNoStore {
		was, backup, err := resetConfirmAt(st.copy)
		if err != nil {
			die("cannot set confirm_commands = on for %s in %s: %v.%s%s", st.copy, userconf.Path(), err, keptBackup(backup), left)
		}
		saidConverted(backup)
		plan.confirmWas = was
	}
	// No identity goes into the folder's config: TopicTree sets its own on each
	// commit, and the user's tools keep the user's.
	for _, kv := range [][2]string{{"topictree.host", o.host}, {"core.autocrlf", "false"}, {"core.eol", "lf"},
		{"core.quotepath", "false"}, {"commit.gpgsign", "false"}} {
		if _, err := git("config", "--local", kv[0], kv[1]); err != nil {
			die("cannot configure the store folder: %v", err)
		}
	}
	dieAt("init-after-host")
	if cur != br {
		if _, err := git("checkout", "-q", "-B", br, "refs/remotes/origin/"+br); err != nil {
			die("cannot switch the store folder to '%s': %v", br, err)
		}
	}
	if _, err := git("config", "--local", "topictree.branch", br); err != nil {
		die("cannot configure the store folder: %v", err)
	}
	st.setup()
	if hasRemote() && !st.emptyRemote {
		st.emptyRemote = st.remoteNeverHeld() // init run again on a remote still without a branch
	}
	if hasRemote() && !st.emptyRemote { // a remote without a branch has nothing to fetch yet
		start := time.Now()
		if _, err := gitNet("fetch", "-q", "origin", "+refs/heads/"+st.branch+":"+st.remoteRef()); err != nil {
			say("note: could not fetch now (%v); the remote is checked again at the next write", err)
		} else if r, err := git("rev-parse", st.remoteRef()); err == nil {
			st.sawRemote(r, start) // for the reads (reads3.go)
			base := st.baseOr("")
			if !fresh && base != "" && !gitOK("merge-base", "--is-ancestor", base, r) {
				die("the remote branch '%s' was rewritten since this store folder last saw it; topictree init does not reuse such a store folder. Move the folder aside and run topictree init into a new or empty folder. The folder's files are as they were.", st.branch)
			}
			if base == "" || fresh {
				_ = os.WriteFile(st.basePath(), []byte(r+"\n"), 0o644)
			}
			_ = os.WriteFile(st.tt("last-fetch"), []byte(strconv.FormatInt(time.Now().Unix(), 10)+"\n"), 0o644)
		}
	}
	say("TopicTree store folder %s: host %s, branch %s.", st.copy, st.host, st.branch)
	plan.save(st.copy)
	st.installHooks()
	wrote := false
	if settings.Missing {
		wrote = writeSettings(o.owners, zone, o.name)
	}
	sto := loadStore(workSource())
	if why := sto.unusable(); why != "" {
		say("note: the store cannot be used yet: %s topictree check shows what is wrong.", why)
	} else if n, files, _ := counts(sto.Problems); n > 0 {
		say("note: the store has %s in %s; topictree check lists them.", countOf(n, "format problem"), countOf(files, "file"))
	}
	initClaude3(st.copy)
	initGH()
	if wrote {
		// The new topictree.yaml is pushed like any write.
		defer func() { // finish ends the call with a panic; the line still ends init's output
			if r := recover(); r != nil {
				if e, ok := r.(exitErr); ok && (e.code == 0 || e.code == 3) {
					sayUsageOff()
				}
				panic(r)
			}
		}()
		st.finish(fmt.Sprintf("Wrote %s (owners %s; time zone %s)", settingsFile, joinList(o.owners), zone))
	}
	buildIndexAtInit()
	if hasRemote() {
		// The check pushes the commit the remote already has, so it tests the
		// credential alone: a copy that is behind the remote would be refused
		// as not a fast-forward, which says nothing about the credential.
		src := "HEAD"
		if gitOK("rev-parse", "-q", "--verify", st.remoteRef()) {
			src = st.remoteRef()
		}
		if _, err := gitNet("push", "-q", "--dry-run", "origin", src+":refs/heads/"+st.branch); err != nil {
			say("WARNING: a push from this store folder does not work without a prompt: %v. If that is a credential problem, set a credential git can use non-interactively in this store folder's own configuration; until then records stay in this store folder (exit 3).", err)
			sayUsageOff()
			panic(exitErr{code: 3, msg: ""})
		}
		say("A push without a prompt works.")
	}
	sayUsageOff()
}

// placeClone renames init's temporary clone in parent to the store's name,
// as its topictree.yaml gives it (or --name, for a store without one), and
// returns the store folder; a name that cannot be used, or a folder of that
// name that is there already, is refused, the temporary clone left for the
// caller to remove.
func placeClone(parent, temp, given string) string {
	if err := os.Chdir(temp); err != nil {
		die("cannot enter %s: %v. Nothing changed.", temp, err)
	}
	settings := loadSettings()
	refuseNames(settings, given, " Nothing changed.", true)
	name := settings.Name
	if settings.Missing {
		name = given
	}
	final := filepath.Join(parent, storeName(name))
	// a store this machine has saved is set up again where it is, not cloned
	// a second time (its remote may be written another way)
	stores, _ := registry()
	for _, s := range stores {
		if s.name == storeName(name) && isStoreFolder(s.dir) {
			die("store %s is saved on this machine at %s already; to set it up there again, run topictree init --store %s --host <name>, or name another place with --dir <folder>. Nothing changed.", s.name, s.dir, s.name)
		}
	}
	if err := os.Chdir(parent); err != nil {
		die("cannot enter %s: %v. Nothing changed.", parent, err)
	}
	if _, err := os.Lstat(final); err == nil {
		die("%s is there already, and topictree init does not put a store over it; to use that folder, or another, name it with --dir <folder>. Nothing changed.", final)
	}
	if err := atomicfile.Rename(temp, final); err != nil {
		die("cannot rename the clone to %s: %v. Nothing changed.", final, err)
	}
	return final
}

// unreadSettings names why topictree.yaml cannot be read, as check names it.
func unreadSettings(s *Settings) string {
	for _, p := range s.Problems {
		if p.Code == "yaml" || p.Code == "settings-not-plain" || p.Code == "top" || p.Code == "format-not3" {
			return fmt.Sprintf("%s:%d: %s", p.Path, p.Line, p.Msg)
		}
	}
	if s.Empty {
		return settingsFile + ":1: the file holds no settings (it is empty or holds only comments)."
	}
	return settingsFile + " is not valid YAML."
}

// unreadName says whether topictree.yaml's name could not be read: the file
// is not valid YAML, not a plain file, holds no key: value mapping at its
// top (a list or a lone value), is empty or holds only comments, or has no
// format: 3 (it is not read further).
func unreadName(s *Settings) bool {
	if s.Broken || s.NotPlain != "" || s.NotFormat3 || s.Empty {
		return true
	}
	for _, p := range s.Problems {
		if p.Code == "top" {
			return true
		}
	}
	return false
}

// unreadRefused says whether init refuses a topictree.yaml whose name it
// cannot read for the store folder dir: where the name decides something,
// in the default placement (the folder is named by it) or for a folder
// saved already (its section would be renamed). A store not saved yet in a
// folder the user named is set up under the name it falls back to, so that
// check and done can repair the file.
func unreadRefused(deflt bool, dir string) bool {
	if deflt {
		return true
	}
	stores, _ := registry()
	for _, s := range stores {
		if filepath.Clean(s.dir) == filepath.Clean(dir) {
			return true
		}
	}
	return false
}

// refuseNames refuses a topictree.yaml whose name cannot be read when
// refuseUnread says the name matters, or when --name is to be compared with
// it; a name: in topictree.yaml that is not a store's name; and a --name
// that is not the name an existing topictree.yaml gives.
func refuseNames(s *Settings, given, left string, refuseUnread bool) {
	if unreadName(s) {
		if refuseUnread || given != "" {
			fix := "Correct it in the repository, then run topictree init again."
			if s.NotFormat3 && !s.Broken && s.NotPlain == "" {
				fix = "Convert the store to format 3 outside TopicTree, then write format: 3 and run topictree init again."
			}
			die("the repository's %s cannot be read, so topictree init cannot tell the store's name: %s %s%s", settingsFile, unreadSettings(s), fix, left)
		}
		return
	}
	if s.BadName != "" {
		die("the repository's %s gives name: %s, which is not a store's name: lowercase letters, digits and hyphens, starting with a letter, at most 30 long (not all), such as personal or home; correct it in the repository, then run topictree init again.%s", settingsFile, s.BadName, left)
	}
	if given == "" || s.Missing || given == storeName(s.Name) {
		return
	}
	now := "names it " + s.Name
	if s.Name == "" {
		now = "gives it no name, which makes it store main"
	}
	die("--name %s names a new store, and the repository's %s %s; leave --name out.%s", given, settingsFile, now, left)
}

// writeSettings writes a new topictree.yaml and commits it as topictree's own
// commit; the caller pushes.
func writeSettings(owners []string, zone, name string) (wrote bool) {
	st.needHost()
	// As any write: under the lock, after taking in what the remote holds, so
	// that a topictree.yaml another machine wrote meanwhile is kept.
	st.prepareWrite()
	if !loadSettings().Missing {
		say("note: %s arrived from the remote meanwhile; topictree init leaves it as it is, and the --owner and --timezone given are not used.", settingsFile)
		return false
	}
	// A new store is format 3, with the starting paths lines the owner
	// deletes if unwanted: lines only, no folders.
	var b strings.Builder
	b.WriteString("format: 3\nowners:\n")
	for _, m := range owners {
		b.WriteString("  - " + yamlScalar(m) + "\n")
	}
	b.WriteString("timezone: " + yamlScalar(zone) + "\n")
	if name != "" {
		b.WriteString("name: " + name + "\n")
	}
	b.WriteString("paths:\n  'records/': {kind: record}\n  'pages/': {kind: page}\n  'lists/': {kind: list}\n  'tasks/': {kind: task}\n")
	if err := plainFile(settingsFile); err != nil {
		die("%v. Nothing written.", err)
	}
	if err := os.WriteFile(settingsFile, []byte(b.String()), 0o644); err != nil {
		die("cannot write %s: %v", settingsFile, err)
	}
	undo := func(why string) {
		unstage(settingsFile)
		_ = os.Remove(settingsFile)
		die("%s; %s was not written", why, settingsFile)
	}
	if _, err := git("add", "--", settingsFile); err != nil {
		undo("cannot stage " + settingsFile + ": " + err.Error())
	}
	set := loadSettings()
	if err := commitPaths(set, plainMessage("init "+st.host+": "+settingsFile, "init", nil, set), settingsFile); err != nil {
		fmt.Fprintln(std.err, err.Error())
		undo("the commit was refused")
	}
	return true
}

// ghNoteWanted says whether init mentions gh: the store's host is github and
// either topictree.yaml writes it or the remote is on github.com.
func ghNoteWanted(kind string, written bool, url string) bool {
	return kind == "github" && (written || githubHost(url))
}

// initGH says whether topictree pr can find gh: TOPICTREE_GH or the config
// file's gh (set by the user), else the PATH.
func initGH() {
	kind, written := storeHost()
	if kind == "gitlab" {
		initGlab()
		return
	}
	url, _ := git("config", "--get", "remote.origin.url")
	if !ghNoteWanted(kind, written, url) {
		return
	}
	if p, from := userconf.Value("TOPICTREE_GH", "pr", "gh"); p != "" {
		say("gh for topictree pr: %s (%s).", p, from)
	} else if p, err := exec.LookPath("gh"); err == nil {
		say("gh for topictree pr: %s (on the PATH).", p)
	} else {
		say("gh is not on the PATH: topictree pr needs it; the user can put it there or set TOPICTREE_GH (and TOPICTREE_GH_CONFIG), or [pr] gh and gh_config in TopicTree's config file (%s). Everything else works without it.", userconf.Path())
	}
}

// initGlab says the same in a store whose host setting is gitlab: where glab,
// or the glab-compatible CLI the user set, is found, and the extra options the
// user set for its mr create.
func initGlab() {
	extra := "."
	if o := glabCreateOptions(); len(o) > 0 {
		_, from := userconf.Value("TOPICTREE_GLAB_CREATE", "pr", "glab_create")
		extra = ", with these extra options for mr create (" + from + "): " + strings.Join(o, " ")
	}
	if p, from := userconf.Value("TOPICTREE_GLAB", "pr", "glab"); p != "" {
		say("glab for topictree pr: %s (%s)%s", p, from, extra)
	} else if p, err := exec.LookPath("glab"); err == nil {
		say("glab for topictree pr: %s (on the PATH)%s", p, extra)
	} else {
		set := ""
		if o := glabCreateOptions(); len(o) > 0 {
			_, from := userconf.Value("TOPICTREE_GLAB_CREATE", "pr", "glab_create")
			set = " " + from + " holds: " + strings.Join(o, " ")
		}
		say("glab is not on the PATH: topictree pr needs it, or a glab-compatible command, in a store whose host setting is gitlab; the user can put it there or set TOPICTREE_GLAB (and TOPICTREE_GLAB_CONFIG, TOPICTREE_GLAB_CREATE), or [pr] glab, glab_config and glab_create in TopicTree's config file (%s). Everything else works without it.%s", userconf.Path(), set)
	}
}

func cmdHook(args []string) {
	warnPrefix = "topictree check"
	if len(args) == 0 {
		die("usage: topictree hook pre-commit|pre-push")
	}
	var err error
	switch args[0] {
	case "pre-commit":
		res, e := stagedCheck()
		if e != nil {
			err = e
			break
		}
		for _, w := range res.warnings {
			fmt.Fprintln(std.err, "topictree check: warning: "+w)
		}
		if len(res.problems) > 0 {
			err = fmt.Errorf("%s", first(res.problems, stagedWhere()))
		}
	case "pre-push":
		url := ""
		if len(args) >= 3 {
			url = args[2] // git gives the hook the remote's name and URL
		}
		err = prePushCheck(os.Stdin, url)
	default:
		dieKind(kindUsage, "unknown hook %s", args[0])
	}
	if err != nil {
		fmt.Fprintln(std.err, "topictree check: "+err.Error())
		panic(exitErr{code: 1, msg: ""})
	}
}
