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
	"strconv"
	"strings"
	"time"
)

const (
	version     = "0.12.0"
	trailer     = "Written-by: topictree"
	pointerHead = "> Read this page through topictree now "
	pointerTail = ": the decisions in force shown there override it."
)

// srcsum is the SHA-256 of the source the binary was built from (set by build.sh).
var srcsum = "dev"

func main() {
	calledAs(os.Args[0]) // a store's short command names its store
	os.Exit(run(os.Args[1:]))
}

func run(args []string) (code int) {
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(exitErr)
			if !ok {
				panic(r)
			}
			if rulesCall && e.code != 0 {
				// The rules command reports why it could not read on standard output.
				fmt.Println("topictree: " + e.msg)
				e.code = 0
			} else if e.msg != "" {
				fmt.Fprintln(os.Stderr, "topictree: "+e.msg)
			}
			if e.code == 1 {
				st.pagesNote(os.Stderr)
			}
			code = e.code
		}
		st.cleanup()
	}()
	bare := len(args) == 0
	if bare {
		args = []string{"help"}
	}
	startDir, _ = os.Getwd()
	cmd, rest := args[0], args[1:]
	rulesCall = cmd == "rules"
	dropPathspecEnv()
	// git's own hooks keep the variables git sets for them; every other call
	// drops them.
	if cmd != "hook" {
		callerEnv = os.Environ()
		dropRepoEnv()
	}
	if cmd != "hook" && isBuiltinWord(cmd) {
		rest = takeStoreOpt(rest) // after the command word only: the word is always first
	}
	call.args = append([]string{cmd}, rest...)
	if isBuiltinWord(cmd) && callStore.name == "all" && os.Getenv(storeDirEnv) == "" {
		return runAll(cmd, rest)
	}
	code = dispatch(cmd, rest)
	if bare {
		return 1
	}
	return code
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
			say("topictree %s (source %s), %s", version, short(srcsum, 12), self)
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
	case "help", "--help", "-h":
		help(rest)
	default:
		if replay != nil {
			die("unknown command '%s'; see topictree help", cmd)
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

// helpText is what topictree help prints; %s is the version. Each entry
// starts "  topictree <form>"; its further lines start with six spaces or
// more. topictree help <words> prints the entries whose form starts with the
// words, and TestHelpComplete holds it to every command and option.
const helpText = `topictree %s. Text goes on stdin, best through a quoted heredoc, which keeps it as typed: topictree <command> ... <<'EOF' ... EOF. A text that is optional is read to the end of stdin: with none, give </dev/null. topictree help <command> prints one command; topictree help add <kind> also prints that kind as this store declares it.
  topictree now [<topic>]                 open tasks by state; with a topic: its decisions in force, its open tasks and its page
  topictree log <topic> [--all]           notes, fixes, page check-ins and task entries (the last 30)
  topictree topic list                    the store's tree: its closed values and the open topics under them
  topictree settings                      what the store declares: its kinds, fields, topic tree and states, and each folder's kind, write mode and route with the paths entry it comes from
  topictree find [<words>…] [--date <when>] [--part record|page|entry|checkbox]… [--kind <kind>]… [--topic <node>] [--state <state>] [--where <filter>]… [--by <key>]… [--sum <field>]… [--json] [--text] [--test]
                                          the store's records, pages, entries and checkboxes, filtered; a word matches an item's text, its values or its whole id; --by page groups by the containing page; --sum adds overall and per-group sums; --test: what was written only for testing
                                          every --where filter must match: use key=value, key!=value, key:none or key:pending; dates and numbers also take <, <=, > and >=, as in --where 'next_review<=today'
  topictree add note --topic <t> [--also <t>,…] [--detail <d>,…] [--set <key>=<value>]… [--test]   what was done and why
  topictree add decision --topic <t> [--also <t>,…] [--detail <d>,…] [--replaces <id> | --amends <id>] [--allow '<kind>,…'] [--set <key>=<value>]… [--test]
                                          the statement, then ## Words, ## Premises, ## Overrides (--allow only after the user saw the refused part of their words and said yes)
  topictree add task --title '<text>' [--date <yyyy>-<mm>-<dd>] [--topic <t>] [--also <t>,…] [--detail <d>,…] [--parent <task>] [--series <letters>] [--set state=<s>] [--set <key>=<value>]…
                                          a new task page, its text on stdin if any (read to its end: with none, give </dev/null); --set state= gives its starting state
  topictree add <kind> [--title '<text>'] [--date <yyyy>-<mm>-<dd>] [--topic <t>] [--also <t>,…] [--detail <d>,…] [--series <letters>] [--set <key>=<value>]…
                                          a new page of a kind the store declares, its text on stdin if any (read to its end: with none, give </dev/null); --title is needed where the kind's path or template holds {title}
  topictree entry <page id> [--section '<heading>'] [--time <hh>:<mm>] [--date <yyyy>-<mm>-<dd>] [--set <key>=<value>]… [--after-close]
                                          an entry, its text on stdin; when the entry line holds {title}, the first line is its title;
                                          for a line without {title}, stdin is optional body text (with none, give </dev/null); on a task, an entry that changes no state;
                                          --after-close: a late entry on a closed task, marked (after close); an entry equal to one the task holds is not written ("Already")
  topictree update <task> --set state=<s> [--set owner=|recheck=|blocked_by=<value>] [--set <key>=<value>]… [--section '<heading>'] [--date <yyyy>-<mm>-<dd>] [--time <hh>:<mm>]
                                          a task's state, with its text on stdin, written as an entry; asking a closed task for the state it has writes nothing ("Already")
  topictree update <checkbox id> --set state=<s>   a checkbox closed, dropped or reopened; it takes no text
  topictree update <entry id> --set <field>=<value> [--was <old value> | --was-pending]
                                          changes a field in the entry line; an unstable id requires --was or --was-pending
  topictree update <id> [--topic <t>] [--also <t>,…] [--detail <d>,…] [--parent <task>] [--set <key>=<value>]…   a page's fields; <key>= clears one; no text
  topictree update <task> --renumber      a task whose number another machine took meanwhile gets a new one; given alone
  topictree checkbox <page id> [--section '<heading>']   an open checkbox, its one line on stdin
  topictree checkin <path>… [--why '<one line>'] [--set <key>=<value>]… [--test]
                                          checks in what was edited by hand in the store folder (pages, topictree.yaml, list files, the commands file, the store's own files); a topic page needs --why, and --set and --test go to its change record
                                          (by the strictest route among the paths: committed and pushed, proposed, or "pr topictree/<id>": a branch for a pull request)
  topictree fix <note id> [--set <key>=<value>]… [--test]   the correction of a note, on stdin
  topictree refile <decision or note id> --topic <t> [--also <t>,…] [--detail <d>,…] [--set <key>=<value>]… [--test]   why it is filed there, on stdin
  topictree topic add <slug> --under <node> [--also <top-level>,…] [--related <t>,…] [--names <n>,…] [--set <key>=<value>]… [--test]   its one-line description on stdin
  topictree topic update <slug> [--under <node>] [--also …] [--related …] [--names …] [--set <key>=<value>]… [--test]   each option replaces only its own key; a new description on stdin if any (read to its end: with none, give </dev/null)
  topictree topic rename|merge <from> <to> [--set <key>=<value>]… [--test]   keeps the lineage and moves the topic's page; a new one-line description on stdin if any (read to its end: with none, give </dev/null)
  topictree value add <field or list file> <value>   a new value of a list, its one-line definition on stdin; the user confirms it
  topictree value add <tree's list file> <value> [--under <closed value>]   a new value of the tree, the same way
  topictree anchor <entry id or checkbox id> [--fingerprint <fingerprint>]   a mark at the end of the item's first line, which gives it an id that stays where it is; an entry named by its place needs its fingerprint (find --json)
  topictree repair <id or path> | repair <path> --remove   a record check lists, repaired in place: the whole corrected file on stdin; --remove for a file in the records folder that is no record,
                                          or for a record where the store's settings say remove_records: true
  topictree confirm <id> '<text>' | discard <id>   confirm or drop a proposed write or user-defined command; run the printed confirm command once the user agrees
  topictree resolve [--drop <n>]           after a sync stopped on a conflict: sets aside this store folder's unpushed commits that changed the conflicting file, pushes the rest, prints this store folder's versions to redo;
                                          --drop <n> drops what resolve set aside, once it is redone
  topictree check [--full]                 the store's problems, including checkout line endings and problems in repository and local commands files, each with its fix. --full, run by hand, also reads every file to find broken internal links and pages citing a replaced decision, and to compare the store's index with a full rebuild. It reports any difference and rebuilds the index.
                                          for assistants and jobs, also reports working-copy command definition errors, marked [working copy]
  topictree check -w|--worktree <worktree>   a branch checked as a whole against the configured branch
  topictree check file <repository path> <file on disk>   one file as it would stand in the store, including the repository commands file
  topictree check --staged [-w|--worktree <worktree>]   what is staged, held to the commit check, every problem listed
  topictree check changes [--date <when>] [--json]   the commits that changed a frozen text, or a record by hand
  topictree scan [--json]                  where a text on stdin meets the refusal patterns: line, start, end, label and kind, never the text
  topictree sync                           fetch, combine (topictree.yaml's sync: merge or rebase), check and push now; the first line names the outcome
  topictree sync off | sync on             this store folder's automatic sync: off keeps writes here (topictree sync pushes them) and reading commands off the network
  topictree batch [--dry-run]              several writes, one JSON line each on stdin: {"args": ["entry", "<page id>"], "text": "<its text>"}; add, entry, update, checkbox, fix, refile, topic and anchor, each run with its own checks and committed in a scratch worktree;
                                          when all pass, their commits land together and one push follows; a refused line, or a write that needs the user's confirmation, lands nothing; user-defined commands are refused; --dry-run lands nothing
  topictree status [--json] | status <proposal id>   the store folder: commits to push, write and command proposals, work set aside or not checked in, the repair count and Claude Code skill setup
  topictree version [--source]
  topictree commands [<word>]             list the selected store's user-defined commands, refusals and file problems, or show detailed help for one word; exits 0
                                          repository definitions come from HEAD for assistants and jobs, disk for the user; disk marks are relative to HEAD
                                          assistants and jobs propose repository command versions that have not been confirmed on this machine
  topictree help [<command>…]             this text and the store's user-defined commands, or the entries of one built-in; help add <kind> also prints that kind of this store
                                          topictree help <word> shows a user-defined command's help; the child's own --help goes to the child
                                          custom command usage and examples include --store when a store is named or several stores are saved
  topictree init [--dir <folder>] --host <name> [--remote <url>] [--branch <name>] [--owner <e-mail>]… [--timezone <zone>] [--primary] [--cmd <word>]
                                          sets up a store folder on this machine and saves its path; a new store needs --owner; a second store is saved beside the first by the name: of its topictree.yaml;
                                          a new clone uses core.autocrlf=false and core.eol=lf.
                                          --primary makes it the store a command that names none works in; a store with a name gets a short command, tt and its name's first letter (--cmd chooses another), and tt works in the primary or only store
  topictree deinit                         takes the store off this machine: refused while its store folder holds work the remote lacks; takes it out of the config file, removes its short command, skill and permission entries
                                          (with the last store, what the stores share too) and prints what is left to delete by hand
  topictree setup claude [--check | --skills]   assemble the Claude Code skills and set permissions for this machine's stores; --check shows changes, --skills writes skill files only
                                          adds an ask rule for edits to the local commands.yaml
  topictree setup key                     the store folder's GitHub key
  topictree skill list                    list the shipped policy templates and the store's copies and bases
  topictree skill copy <template>         copy a template and save its base in the store for checkin
  topictree skill diff <template>         compare the saved base and the store's copy with the shipped template
  topictree skill rebase <template>       accept the shipped base and update the copy's marker for checkin
  topictree rules                          the store's rules for assistants (the file rules: in topictree.yaml names) and its about lines, as of the store folder's commit; always exits 0
  topictree identity [<name> | --remove]   the commit name of the Claude Code config folder in use (<name>@topictree.invalid)
  topictree worktree add <name> | worktree list | worktree remove <name> [--force]   hand changes on a branch beside the store folder
  topictree git [-w|--worktree <worktree>] status|log|show|diff|branch|fetch|commit|push|pull|merge|help | git worktree list
                                          the only git in the store folder: commit takes -m|--message '<summary>' and -- <paths>; in the store folder push and pull run a sync, and merge works in a worktree
  topictree pr create <worktree or topictree/<id>> | pr list | pr view <number> | pr drop topictree/<id>   pull requests through gh, or merge requests through glab in a store whose host is gitlab; create takes the title, a blank line and the description on stdin; the user merges
  Reading commands (now, log, find, topic list, settings, check, check changes) fetch when the last fetch is more than a minute old, or at once for a topic not held yet, and take in what is a fast-forward; they never commit, push or delete.
  --store <name>, after the command word, names one of this machine's stores (status lists them); without it a command works in the primary store, or in the machine's only store.
  --store all runs a reading command (now, log, find, topic list, settings, check, status) in each store, one after another.
  With check --store all, errors in local command definitions are listed once. Errors in their cwd directories appear under the affected stores.
  User-defined commands take --store directly after the word. An optional -- ends TopicTree's options. The child receives the remaining arguments and its exit code passes through.
  If TopicTree cannot find or start the program, it returns 127. Invalid relative program paths and symlinks in those paths are refused with exit code 1.
  For assistants and jobs, tracked store files named in a repository command and programs it resolves inside the store must match HEAD.
  --set <key>=<value> sets a field the store declares; <key>= clears it; a task's state is always --set state=<s>, whatever the store calls its state field. --test marks a record written only for testing.
  TOPICTREE_JOB=<name> names the job a write is made by (job: in its record, Job: in its commit).
  TOPICTREE_LOCK_WAIT=<seconds> sets how long a write and sync wait for the store folder's lock (30). TOPICTREE_GH, TOPICTREE_GH_CONFIG, TOPICTREE_GLAB, TOPICTREE_GLAB_CONFIG and TOPICTREE_GLAB_CREATE set gh's and glab's paths, config folders and glab's extra mr create options.
  CLAUDE_CONFIG_DIR names the Claude Code config folder that setup claude, status and identity use (~/.claude when unset).
Exit 0: done and pushed; also after "Already: …", when the write would change nothing and nothing is written. 1: refused, or kept as a proposal or on a branch for a request: nothing written on the store's branch. 3: written here and not pushed (the next write, or topictree sync, pushes it), or a pull-request branch committed and not pushed (topictree sync pushes it); for setup key, the key waits to be added on GitHub.`

// help prints every command, or, given words, only the entries whose command
// starts with them (topictree help find, topictree help add task), between the
// first line and the exit codes: a reader that knows the command does not need
// the whole list. help add <kind> also prints that kind as the store
// declares it.
func help(words []string) {
	if len(words) == 0 {
		say(helpText, version)
		helpCommandSummary()
		return
	}
	lines := strings.Split(fmt.Sprintf(helpText, version), "\n")
	var kind string
	if len(words) == 2 && words[0] == "add" && words[1] != "note" && words[1] != "decision" && words[1] != "<kind>" {
		kind = words[1]
		if kind != "task" {
			words = []string{"add", "<kind>"}
		}
	}
	want := strings.Join(words, " ")
	out := helpEntries(lines, words)
	if len(out) == 0 {
		if len(words) == 1 && !isBuiltinWord(words[0]) && showUserCommandHelp(words[0]) {
			return
		}
		die("no command '%s' in topictree help; topictree help lists them all", escapeDisplay(want))
	}
	if kind != "" {
		out = append(out, helpKind(kind)...)
	}
	var exit []string
	for _, l := range lines {
		if strings.HasPrefix(l, "Exit ") {
			exit = append(exit, l)
		}
	}
	say("%s", strings.Join(append(append([]string{lines[0]}, out...), exit...), "\n"))
}

// helpEntries returns the entries of the help whose form starts with words,
// each with its further lines. An entry's " | " separates forms; in a form,
// a group in brackets is skipped and a word such as rename|merge matches
// either name.
func helpEntries(lines, words []string) []string {
	var out []string
	in := false
	for _, l := range lines[1:] {
		switch {
		case strings.HasPrefix(l, "  topictree "):
			in = false
			for _, form := range helpForms(strings.TrimPrefix(l, "  topictree ")) {
				if formStarts(form, words) {
					in = true
				}
			}
		case !strings.HasPrefix(l, "      "):
			in = false
		}
		if in {
			out = append(out, l)
		}
	}
	return out
}

// helpForms splits an entry's line into its forms: the text before the
// description (which follows three spaces or more), cut at each " | " that
// stands outside an option group in brackets.
func helpForms(line string) []string {
	if i := strings.Index(line, "   "); i >= 0 {
		line = line[:i]
	}
	var forms []string
	depth, start := 0, 0
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '[':
			depth++
		case ']':
			depth--
		case '|':
			if depth == 0 && i > 0 && line[i-1] == ' ' && i+1 < len(line) && line[i+1] == ' ' {
				forms = append(forms, strings.TrimSpace(line[start:i]))
				start = i + 1
			}
		}
	}
	return append(forms, strings.TrimSpace(line[start:]))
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
func helpKind(name string) []string {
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
	if !printKindHelp(&b, sto, name) {
		die("no kind '%s' in this store; topictree settings lists them", name)
	}
	return strings.Split(strings.TrimRight(b.String(), "\n"), "\n")
}

func stdinIsTerminal() bool {
	fi, err := os.Stdin.Stat()
	return err != nil || fi.Mode()&os.ModeCharDevice != 0
}

// readText reads the text from stdin, without CRs and surrounding blank lines.
func readText(what string) string {
	if replay != nil {
		return replay.text // a kept write run again reads the text it was given
	}
	if stdinIsTerminal() {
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
// what status and each sync show of what check lists.
func (sto *Store) repairList() {
	// What bare check finds: the store's problems and, in the store folder, a missing
	// hook line.
	ps := append(append([]Problem{}, sto.Problems...), st.hookProblems()...)
	n, files, _ := counts(ps)
	if n == 0 {
		return
	}
	say("repair list: %s in %s; topictree check lists them. The first:", countOf(n, "problem"), countOf(files, "file"))
	for i, p := range ps {
		if i == 3 {
			break
		}
		say("  %s", p)
	}
}

func cmdStatus(args []string) {
	switch {
	case len(args) == 1 && args[0] == "--json":
		statusJSON()
		return
	case len(args) == 1:
		proposalStatus(args[0])
		return
	case len(args) > 1:
		die("usage: topictree status [--json] | topictree status <proposal id>")
	}
	st.setup()
	host := st.host
	if host == "" {
		host = "not set"
	}
	_, from := storeDirValue()
	say("topictree %s (source %s); store folder: %s (from %s); host: %s; branch: %s", version, short(srcsum, 12), st.copy, from, host, st.branch)
	if l := storesLine(); l != "" {
		say("%s", l)
	}
	said(skillStatus(st.copy))
	if b, err := os.ReadFile(st.tt("binary-version")); err == nil {
		if f := strings.Fields(string(b)); len(f) > 0 && f[0] != version {
			say("the store folder's hooks run topictree %s, not this call's %s (a session started before an update or after a rollback keeps the newer one); topictree init installs this call's version", f[0], version)
		}
	}
	if hasRemote() {
		say("remote: origin is set")
	} else {
		say("remote: none")
	}
	if st.autoSyncOff() {
		say("automatic sync: off (writes stay in this store folder; topictree sync pushes them)")
	} else {
		say("automatic sync: on")
	}
	if b, err := os.ReadFile(st.tt("last-fetch")); err == nil {
		t, _ := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
		say("last fetch: %d s ago", time.Now().Unix()-t)
	} else {
		say("last fetch: never")
	}
	say("commits not pushed: %s", pendingCount(st.remoteRef()))
	x, ok := st.readStop()
	x, ok, seen := st.stopView3() // the kept stop, else the state derived from the refs
	if ok {
		// Why the store folder's last attempt to take in the remote, or to push, stopped.
		if x.state == "held back" {
			say("pushes held back since %s: %s", x.since, x.outcome)
		} else {
			say("behind the remote since %s: %s", x.since, x.outcome)
		}
		if seen.newer != "" && x.reason != "newer format" {
			say("%s: nothing of it is taken in until topictree is updated", newerRemote(seen.newer))
		} else if seen.waiting && x.reason != "waiting" {
			say("behind the remote: %s", waitingOutcome(seen.n)) // beside a kept stop
		}
	}
	if j, ok := st.readJournal(); ok {
		say("an interrupted write waits to be repaired by the next write: %s", j.record)
	}
	if exists(st.tt("placing")) {
		say("an interrupted sync waits to be finished by the next write or topictree sync")
	}
	if b, err := os.ReadFile(st.tt("unplaced")); err == nil {
		var ps []string
		for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			if p, _, _ := strings.Cut(l, "\t"); p != "" {
				ps = append(ps, p)
			}
		}
		say("files committed but not yet written in the store folder: %s (the next write tries again; while they wait, each reads as changed: do not check it in)", strings.Join(ps, ", "))
	}
	if f := foreignRecords(); len(f) > 0 {
		say("record files not written by topictree (never committed by it):\n  %s", strings.Join(f, "\n  "))
	}
	records, _ := st.storeFolders()
	if out, _ := git("-c", "core.fsmonitor=false", "status", "--porcelain", "--no-renames", "--untracked-files=all", "-z"); out != "" {
		var edited, refusedAt []string
		set := headSettings()
		for _, e := range strings.Split(out, "\x00") {
			if len(e) <= 3 || e[1] == ' ' || inFolder(e[3:], records) {
				continue
			}
			p := e[3:]
			// A path the store excludes or whose route is refused takes no
			// check-in: it is not offered one.
			if routable(set) && settingsTrouble(set) == "" {
				switch route, kind := set.pathRoute(p, false); {
				case kind == "excluded":
					continue
				case route == "refused":
					refusedAt = append(refusedAt, p)
					continue
				}
			}
			edited = append(edited, p)
		}
		if len(edited) > 0 {
			say("files changed in the store folder and not checked in: %s (topictree checkin <path>… checks in an edit of yours; one that is not yours is left, and the user told)", strings.Join(edited, ", "))
		}
		if len(refusedAt) > 0 {
			say("files changed in the store folder where the route is refused: %s (only the user changes them; tell the user)", strings.Join(refusedAt, ", "))
		}
	}
	if staged, _ := git("diff", "--cached", "--name-only"); staged != "" {
		say("staged changes topictree did not make: %s", strings.Join(strings.Fields(staged), ", "))
	}
	if exists(filepath.Join(st.gitDir, "index.lock")) {
		say("git's index lock (%s) is present: another git command is running, or one was killed; while it stays, every write fails. Tell the user.", filepath.Join(st.gitDir, "index.lock"))
	}
	st.leaksNote()
	st.proposalsNote()
	st.prNote()
	st.keptBranchesNote()
	st.asideNote()
	sto := loadStore(workSource())
	if why := sto.unusable(); why != "" {
		say("the store cannot be used: %s", why)
	}
	sto.repairList()
	if n := len(st.worktrees()); n > 0 {
		say("worktrees: %d (topictree worktree list)", n)
	}
	if exists(st.keyFile()) {
		if c, _ := git("config", "--local", "--get", "core.sshCommand"); c == st.sshCommand() {
			say("credential: the folder's key, %s", st.keyFile())
		} else {
			say("credential: the folder's key %s exists but is not in use yet (topictree setup key)", st.keyFile())
		}
	}
	st.pagesNote(os.Stdout)
}

func hostOK(h string) bool { return slugOK(h) && len(h) <= 30 }

// initOpts is what topictree init is given.
type initOpts struct {
	host, remote, branch, timezone, dir string
	owners                              []string
	primary                             bool   // --primary: the store becomes the machine's primary store
	cmd                                 string // --cmd: the store's short command
}

const initUsage = "topictree init [--dir <folder>] --host <lowercase name> [--remote <url>] [--branch <name>] [--owner <e-mail>]… [--timezone <zone>] [--primary] [--cmd <word>]"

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
			o.dir = val()
		case "--primary":
			o.primary = true
		case "--cmd":
			o.cmd = val()
		default:
			die("topictree init does not take %s; usage: %s", a, initUsage)
		}
	}
	return o
}

func cmdInit(args []string) {
	o := parseInit(args)
	needGit()
	st.forceHooks = true // init installs its own version: the way to roll back on purpose
	// --dir names the store folder and saves its path for later calls;
	// without it the path comes from the environment or the saved one.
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
		st.copy = copyPath()
	}
	if !hostOK(o.host) {
		die("usage: %s; the host name is lowercase letters, digits and hyphens, not a Windows-reserved name", initUsage)
	}
	for _, m := range o.owners {
		if !reEmail.MatchString(m) {
			die("--owner takes the e-mail of a commit identity; '%s' is not one. Nothing changed.", m)
		}
	}
	if o.timezone != "" {
		if _, ok := zoneNamed(o.timezone); !ok {
			die("--timezone takes an IANA zone name such as Asia/Taipei; '%s' is not one this topictree knows. Nothing changed.", o.timezone)
		}
	}
	br := o.branch
	fresh := false
	if fi, err := os.Stat(filepath.Join(st.copy, ".git")); err != nil || !fi.IsDir() {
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
				die("could not clone branch '%s' of the remote into %s: %s", br, st.copy, firstLine(errOut, err))
			}
			// git clone took back what it made; nothing else is removed here
			if _, errOut, err := gitCmd(time.Minute, nil, "init", "-q", "-b", br, st.copy); err != nil {
				die("could not make the store folder %s: %s", st.copy, firstLine(errOut, err))
			}
			if _, errOut, err := gitCmd(time.Minute, nil, "-C", st.copy, "remote", "add", "origin", o.remote); err != nil {
				die("could not name the remote in %s: %s", st.copy, firstLine(errOut, err))
			}
			st.emptyRemote = true
		}
		fresh = true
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
	plan := planInit(st.copy, o.dir != "", settings.Name, o.primary, fresh, o.cmd)
	// Every refusal comes before anything in the repository is changed. A
	// repository without topictree.yaml gets one, from --owner and the zone; one
	// that has it keeps it as it is.
	zone := o.timezone
	switch {
	case settings.Missing:
		where := "Nothing was changed."
		if fresh {
			where = "The clone is left there; run topictree init again with them."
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
		}
		die("the repository at %s has a %s, and topictree init changes nothing in it: a change of the settings is the user's own, confirmed edit. Leave --owner and --timezone out.%s", st.copy, settingsFile, where)
	}
	// No identity goes into the folder's config: TopicTree sets its own on each
	// commit, and the user's tools keep the user's.
	for _, kv := range [][2]string{{"topictree.host", o.host}, {"core.autocrlf", "false"}, {"core.eol", "lf"},
		{"core.quotepath", "false"}, {"commit.gpgsign", "false"}} {
		if _, err := git("config", "--local", kv[0], kv[1]); err != nil {
			die("cannot configure the store folder: %v", err)
		}
	}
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
				die("the remote branch '%s' was rewritten since this store folder last saw it; topictree init does not reuse such a store folder. Move the folder aside and run topictree init into a new or empty folder. Nothing changed.", st.branch)
			}
			if base == "" || fresh {
				_ = os.WriteFile(st.basePath(), []byte(r+"\n"), 0o644)
			}
			_ = os.WriteFile(st.tt("last-fetch"), []byte(strconv.FormatInt(time.Now().Unix(), 10)+"\n"), 0o644)
		}
	}
	say("TopicTree store folder %s: host %s, branch %s.", st.copy, st.host, st.branch)
	if o.dir != "" && plan.name == "" {
		if changed, old, err := saveConfig("store_dir", st.copy); err != nil {
			say("note: could not save the store folder's path in %s (%v); later calls cannot find the store folder.", configFile(), err)
		} else if changed && old != "" && filepath.Clean(old) != st.copy {
			// a re-run that replaces a saved path says so
			say("Saved the store folder's path in %s, replacing %s; later calls read it there.", configFile(), old)
		} else if changed {
			say("Saved the store folder's path in %s; later calls read it there.", configFile())
		}
	}
	plan.save(st.copy)
	st.installHooks()
	wrote := false
	if settings.Missing {
		wrote = writeSettings(o.owners, zone)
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
			panic(exitErr{3, ""})
		}
		say("A push without a prompt works.")
	}
}

// writeSettings writes a new topictree.yaml and commits it as topictree's own
// commit; the caller pushes.
func writeSettings(owners []string, zone string) (wrote bool) {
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
		fmt.Fprintln(os.Stderr, err.Error())
		undo("the commit was refused")
	}
	return true
}

// initGH says whether topictree pr can find gh: TOPICTREE_GH or the config
// file's gh (set by the user), else the PATH.
func initGH() {
	if kind, _ := storeHost(); kind == "gitlab" {
		initGlab()
		return
	}
	if p := cfg("TOPICTREE_GH", "gh"); p != "" {
		say("gh for topictree pr: %s (TOPICTREE_GH or gh in TopicTree's config file).", p)
	} else if p, err := exec.LookPath("gh"); err == nil {
		say("gh for topictree pr: %s (on the PATH).", p)
	} else {
		say("gh is not on the PATH: topictree pr needs it; the user can put it there or set TOPICTREE_GH (and TOPICTREE_GH_CONFIG), or the keys gh and gh_config in TopicTree's config file. Everything else works without it.")
	}
}

// initGlab says the same in a store whose host setting is gitlab: where glab,
// or the glab-compatible CLI the user set, is found, and the extra options the
// user set for its mr create.
func initGlab() {
	extra := "."
	if o := glabCreateOptions(); len(o) > 0 {
		extra = ", with these extra options for mr create (TOPICTREE_GLAB_CREATE or glab_create in TopicTree's config file): " + strings.Join(o, " ")
	}
	if p := cfg("TOPICTREE_GLAB", "glab"); p != "" {
		say("glab for topictree pr: %s (TOPICTREE_GLAB or glab in TopicTree's config file)%s", p, extra)
	} else if p, err := exec.LookPath("glab"); err == nil {
		say("glab for topictree pr: %s (on the PATH)%s", p, extra)
	} else {
		set := ""
		if o := glabCreateOptions(); len(o) > 0 {
			set = " TOPICTREE_GLAB_CREATE or glab_create holds: " + strings.Join(o, " ")
		}
		say("glab is not on the PATH: topictree pr needs it, or a glab-compatible command, in a store whose host setting is gitlab; the user can put it there or set TOPICTREE_GLAB (and TOPICTREE_GLAB_CONFIG, TOPICTREE_GLAB_CREATE), or the keys glab, glab_config and glab_create in TopicTree's config file. Everything else works without it.%s", set)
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
			fmt.Fprintln(os.Stderr, "topictree check: warning: "+w)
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
		die("unknown hook %s", args[0])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "topictree check: "+err.Error())
		panic(exitErr{1, ""})
	}
}
