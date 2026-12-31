package main

import (
	"topictree/internal/atomicfile"
	"topictree/internal/filelock"
	"topictree/internal/gitrun"

	"bufio"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// exitErr ends the command with a code; its message goes to stderr.
type exitErr struct {
	code int
	msg  string
	kind string // why it stopped, for the usage log; refusalKind fills it in
}

// The kinds of refusal a call can end with.
const (
	kindRefused = "refused"          // refused, nothing written
	kindUsage   = "usage"            // an unknown command or option
	kindLocked  = "locked"           // another session holds the store folder's lock
	kindPending = "pending"          // written here, push pending
	kindDropped = "proposal-dropped" // a kept proposal can no longer be made
)

// refusalKind is the kind set where the call stopped, else the kind its exit
// code means: pending for 3, refused for 1, none for 0.
func (e exitErr) refusalKind() string {
	switch {
	case e.kind != "":
		return e.kind
	case e.code == 3:
		return kindPending
	case e.code == 1:
		return kindRefused
	}
	return ""
}

func die(format string, a ...any) { dieKind("", format, a...) }

// dieKind is die with the refusal's kind.
func dieKind(kind, format string, a ...any) {
	panic(exitErr{code: 1, msg: fmt.Sprintf(storeCmds(format), a...), kind: kind})
}

// say prints a line to std.say: standard output, or standard error for a
// command whose standard output a program reads (find --json), so that what
// the store folder's refresh says (a note, an ALERT) never breaks that document.
func say(format string, a ...any) { fmt.Fprintf(std.say, storeCmds(format)+"\n", a...) }

// State is one call's view of the store folder.
type State struct {
	copy, gitDir, host, branch string
	folders                    *[2]string // the records and topic-pages folders (storeFolders), once read
	folders3                   bool       // the store folder's own topictree.yaml says format 3 (storeFolders)
	unlock                     func()
	pend                       string // why the push is pending
	outcome                    string // a stopped sync's outcome, in sync's fixed words
	problem                    string // what the check before the push stopped on
	stopCommit                 string // the title of the store folder's commit that brings it
	advice                     bool   // sync prints pend under its outcome
	rewritten                  bool
	syncStopped                bool            // the combination before a write stopped: the write stays unpushed
	emptyRemote                bool            // init on a remote that holds no branch at all: its first push makes the configured branch
	reapplied, pushed          int             // what the last sync re-applied and pushed
	pushedOnto                 string          // the remote ref value the last push went onto
	checked                    string          // the range the check before the push last passed
	keptRecord                 string          // a killed write's record this call left uncommitted, and said so
	journal                    string          // the journal file while a write is in progress
	forceHooks                 bool            // topictree init: install this version's binary even over a newer one
	confirmed                  string          // the proposal whose confirmed write this call commits
	proposalBase               string          // a repair: the file as it stood when it was proposed, kept with the proposal
	reading                    bool            // a reading command's refresh: nothing is pushed
	said3                      map[string]bool // the notes a format-3 read has said in this call, each once (reads3.go)
	explicitSync               bool            // topictree sync on a format-3 store: it pushes waiting pull-request branches whatever the switch
	newerFormat                string          // the fetched commit says a newer format: a write is refused
	prPushed                   []string        // the pull-request branches this call pushed, for sync's first line
	prFailed                   []string        // the pull-request branches whose push failed, with why
	finishedPlacing            bool            // this call finished a combination an interrupted call began
	ready                      bool            // setup has run in this call
	scratch                    bool            // the store folder is a batch's scratch worktree (batch.go): commits on its detached HEAD, nothing fetched or pushed
}

var st = &State{}

func (s *State) cleanup() {
	if s.unlock != nil {
		s.unlock()
		s.unlock = nil
	}
}

func (s *State) tt(name string) string { return filepath.Join(s.gitDir, "topictree", name) }

// readMetadataDir treats an absent metadata folder as empty. Check the file
// type first because a Windows directory scan can report a file as absent.
func readMetadataDir(path string) ([]os.DirEntry, error) {
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil, nil
	case err != nil:
		return nil, err
	case !info.IsDir():
		return nil, fmt.Errorf("%s is not a directory", path)
	}
	return os.ReadDir(path)
}

func (s *State) remoteRef() string { return "refs/remotes/origin/" + s.branch }

// pagesNote: every call lists pages edited but not checked in.
func (s *State) pagesNote(w io.Writer) {
	if note := s.pagesNoteLine(); note != "" {
		fmt.Fprintln(w, note)
	}
}

func (s *State) pagesNoteLine() string {
	note, _ := s.readPagesNote(nil)
	return note
}

// readPagesNote words the pages edited but not checked in, leaving out those
// in left (paths from the store folder).
func (s *State) readPagesNote(left map[string]bool) (string, error) {
	paths, pages, err := s.readPagesEdited()
	if err != nil {
		return "", err
	}
	var names []string
	for _, p := range paths {
		if left[p] {
			continue
		}
		names = append(names, strings.TrimSuffix(strings.TrimPrefix(p, pages), ".md"))
	}
	if len(names) == 0 {
		return "", nil
	}
	return fmt.Sprintf(storeCmds("Pages edited but not checked in: %s (an edit of yours is checked in with topictree checkin %s<topic>.md --why '<one line>'; one that is not yours is left, and the user told)."), escapeDisplayWithTabs(strings.Join(names, " ")), escapeDisplayWithTabs(quotedFolder(pages))), nil
}

// pagesEdited gives the pages edited but not checked in, as paths from the
// store folder, and the store's pages folder.
func (s *State) pagesEdited() (paths []string, pages string) {
	paths, pages, _ = s.readPagesEdited()
	return paths, pages
}

func (s *State) readPagesEdited() (paths []string, pages string, err error) {
	if s.gitDir == "" {
		return nil, "", nil
	}
	_, pages = s.storeFolders()
	if !s.folders3 {
		return nil, pages, nil // settings without format: 3: unusable, refused by every command
	}
	if pages == "" {
		return nil, pages, nil // a format-3 store that gives no topic-pages folder
	}
	out, err := git("-C", s.copy, "-c", "core.fsmonitor=false", "status", "--porcelain", "--no-renames", "--untracked-files=all", "-z", "--", strings.TrimSuffix(pages, "/"))
	if err != nil || out == "" {
		return nil, pages, err
	}
	for _, e := range strings.Split(out, "\x00") {
		if len(e) < 4 {
			continue
		}
		p := e[3:]
		if s.folders3 && !strings.HasSuffix(p, ".md") {
			continue // format 3: a file of the pages folder that is no page
		}
		paths = append(paths, p)
	}
	return paths, pages, nil
}

// storeDirEnv is the program's own switch that names the folder a call
// uses, for its child processes and the test suites; it is not for use (the
// guide's TT_ variables). The user's machine names its stores in the config
// file only.
const storeDirEnv = "TT_STORE_DIR"

// storeDirValue returns the store folder's path and where it came from: the
// switch, else the store the config file and --store choose (stores.go);
// "" when none can be chosen.
func storeDirValue() (string, string) {
	c := chooseStore()
	return c.dir, c.from
}

func copyPath() string {
	if ch := chooseStore(); ch.err != "" {
		die("%s", ch.err)
	}
	c, from := storeDirValue()
	if c == "" {
		die("the store folder's path is not set: run topictree init --dir <folder> --host <name> --remote <url> --branch <branch> once (it saves the path for later calls). Nothing written.")
	}
	if !filepath.IsAbs(c) {
		die("the store folder's path must be an absolute path (got '%s', from %s)", c, from)
	}
	return filepath.Clean(c)
}

// placementNote warns an agent's shell whose working directory is the store
// folder, lies inside it or contains it, compared by whole path components
// with symbolic links resolved: a session may change files in its working
// directories without asking, and the folder changes only through topictree.
// It blocks nothing.
func placementNote(copy string) {
	// git's hooks run in the store folder by design.
	if !agentShell() || startDir == "" || (len(call.args) > 0 && call.args[0] == "hook") {
		return
	}
	real := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			p = r
		}
		return filepath.Clean(p)
	}
	c, f := real(startDir), real(copy)
	inside := func(a, b string) bool { // a is b or lies inside it
		rel, err := filepath.Rel(b, a)
		return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
	}
	where := ""
	switch {
	case inside(c, f):
		where = "is the store folder or lies inside it"
	case inside(f, c):
		where = "contains the store folder"
	}
	if where != "" {
		fmt.Fprintf(std.err, "WARNING (TopicTree): this agent's working directory, %s, %s (%s). No session works there: the folder changes only through topictree, and a session may change files in its working directories without asking. Start sessions in another folder; the data repository's README, \"Where a machine's TopicTree folder goes\", says where the folder belongs.\n", c, where, f)
	}
}

func binaryName() string {
	if runtime.GOOS == "windows" {
		return "topictree.exe"
	}
	return "topictree"
}

// refreshBinary keeps a copy of this binary in .git/topictree: the program
// TopicTree's hook line runs. On an upgrade only it is refreshed; the hook
// files are written by topictree init alone and never rewritten, and
// core.hooksPath is never set.
func (s *State) refreshBinary() {
	if err := os.MkdirAll(filepath.Join(s.gitDir, "topictree"), 0o755); err != nil {
		die("cannot write in %s: %v", s.gitDir, err)
	}
	stamp := binaryStamp()
	stored, _ := os.ReadFile(s.tt("binary-version"))
	// No downgrade: a call from an older topictree (a session that started before
	// an update) leaves a newer version's binary alone. topictree init installs
	// its own version whatever is there: that is how a machine rolls back on
	// purpose.
	if f := strings.Fields(string(stored)); !s.forceHooks && len(f) > 0 && versionLess(version, f[0]) && exists(s.tt(binaryName())) {
		return
	}
	if strings.TrimSpace(string(stored)) != stamp || !exists(s.tt(binaryName())) {
		self, err := os.Executable()
		if err == nil {
			data, err2 := os.ReadFile(self)
			if err2 == nil && atomicfile.Write(s.tt(binaryName()), data, 0o755) == nil {
				_ = atomicfile.Write(s.tt("binary-version"), []byte(stamp+"\n"), 0o644)
			}
		}
	}
}

// refreshBinaryAt writes data as the program a store folder's hooks run, and
// stamp as its binary-version, each file whole or not at all and synced to
// disk, the program first, whatever version was there: an upgrade gives
// each store folder the program it installed.
func refreshBinaryAt(storeDir string, data []byte, stamp string) error {
	gd := filepath.Join(storeDir, ".git")
	if fi, err := os.Stat(gd); err != nil || !fi.IsDir() {
		return fmt.Errorf("%s has no .git folder", storeDir)
	}
	tt := filepath.Join(gd, "topictree")
	if err := os.MkdirAll(tt, 0o755); err != nil {
		return err
	}
	if err := atomicfile.WriteDurable(filepath.Join(tt, binaryName()), data, 0o755); err != nil {
		return err
	}
	return atomicfile.WriteDurable(filepath.Join(tt, "binary-version"), []byte(stamp+"\n"), 0o644)
}

// binaryStamp is the binary-version line of this program.
func binaryStamp() string {
	return version + " " + srcsum + " " + runtime.GOOS + "/" + runtime.GOARCH
}

func needGit() {
	if _, err := exec.LookPath("git"); err != nil {
		die("git is not installed; TopicTree needs git. Nothing written.")
	}
}

// setup: every call finds the store folder, refreshes the binary its hook line runs
// and reads its settings.
// Nothing is changed in a repository that topictree init has not set up.
func (s *State) setup() {
	if s.ready {
		return // set up already in this call: format 3's commands look at the store's format first
	}
	defer debugPhase("setup")()
	needGit()
	if s.copy == "" { // init sets it from --dir before the folder is set up
		s.copy = copyPath()
	}
	if fi, err := os.Stat(filepath.Join(s.copy, ".git")); err != nil || !fi.IsDir() {
		// A folder whose .git is a file is a worktree: only a batch's own
		// scratch worktree is taken, for the writes the batch runs there.
		if err != nil || !fi.Mode().IsRegular() || !batchScratch(s.copy) {
			die("no TopicTree store folder at %s; run: topictree init --host <name> --remote <url> --branch <branch>", s.copy)
		}
		s.scratch = true
	}
	if err := os.Chdir(s.copy); err != nil {
		die("cannot enter %s: %v", s.copy, err)
	}
	gd, err := git("rev-parse", "--absolute-git-dir")
	if err != nil {
		die("not a git repository: %s", s.copy)
	}
	if h, _ := git("config", "--local", "--get", "topictree.host"); h == "" {
		die("%s is not a TopicTree store folder (topictree init has not set it up); nothing was changed there. Check the store folder path (topictree status names where it comes from).", s.copy)
	}
	s.gitDir = gd
	if s.scratch {
		// the batch that runs the write has done the rest in the store folder;
		// the scratch keeps its own state (the lock, a write's marks)
		if err := os.MkdirAll(filepath.Join(gd, "topictree"), 0o755); err != nil {
			die("cannot write in %s: %v", gd, err)
		}
	} else {
		s.refreshBinary()
		placementNote(s.copy)
	}
	s.host, _ = git("config", "--local", "--get", "topictree.host")
	s.branch, _ = git("config", "--local", "--get", "topictree.branch")
	if s.branch == "" {
		s.branch = "main"
	}
	cur, err := git("symbolic-ref", "-q", "--short", "HEAD")
	if err != nil || cur == "" {
		cur = "(detached)"
	}
	if s.scratch {
		if cur != "(detached)" || !batchHolds(call.args) {
			die("%s is a batch's scratch worktree, which takes only the writes its batch runs there. Nothing written.", s.copy)
		}
	} else if cur != s.branch {
		die("this store folder is on '%s', but topictree works only on its configured branch '%s'. Other branch work belongs in a separate clone; to come back: git -C %s switch %s", cur, s.branch, shellWords([]string{s.copy}), s.branch)
	}
	s.ready = true
}

func (s *State) needHost() {
	if s.host == "" {
		die("this store folder has no host name; run: topictree init --host <name> --branch %s", s.branch)
	}
}

// lock takes the store folder's lock; wait says for how long to try.
func (s *State) lock(wait time.Duration) error {
	if s.unlock != nil {
		return nil // held already by this call (several page check-ins in one commit)
	}
	un, err := filelock.File(s.tt("lock"), wait)
	if err != nil {
		return err
	}
	s.unlock = un
	return nil
}

func (s *State) lockOrDie() {
	if s.unlock != nil {
		return
	}
	if err := s.lock(lockWait()); err != nil {
		if errors.Is(err, filelock.ErrLocked) {
			dieKind(kindLocked, "another session is writing to this store folder; try again in a minute. Nothing written.")
		}
		die("cannot take the store folder's lock: %v", err)
	}
	if n, err := strconv.Atoi(os.Getenv("TT_TEST_HOLD")); err == nil && n > 0 {
		// tests: hold the lock, saying so first in the file TT_TEST_HOLD_MARK names
		if mark := os.Getenv("TT_TEST_HOLD_MARK"); mark != "" {
			_ = os.WriteFile(mark, nil, 0o644)
		}
		time.Sleep(time.Duration(n) * time.Second)
	}
}

// lockWait is how long a write and sync wait for a held lock: 30 seconds, or
// what TOPICTREE_LOCK_WAIT says, a whole number of seconds from 0.
func lockWait() time.Duration {
	v, set := os.LookupEnv("TOPICTREE_LOCK_WAIT")
	if !set || v == "" {
		return 30 * time.Second
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 || strings.TrimSpace(v) != v || strings.HasPrefix(v, "+") {
		die("TOPICTREE_LOCK_WAIT takes a whole number of seconds, 0 or more; got '%s'. Nothing written.", v)
	}
	return time.Duration(n) * time.Second
}

// dieAt lets the tests stop a call abruptly at a named point (no cleanup of
// the store runs; the console's mode is put back, as run()'s return would).
func dieAt(point string) {
	if os.Getenv("TT_TEST_DIE") == point {
		consoleBack()
		os.Exit(137)
	}
}

// Journal: before placing a record, topictree writes what it is about to place,
// so a call killed midway is repaired by finishing exactly that write, and
// nothing else under records/ is ever committed on its behalf.
type journal struct {
	record, page, op string // op: "" (record only), "page", "page-removed", "move <from>"
	cmd              string // the operation that runs, for the commit message of a repair
	confirmed        string // the proposal whose confirmed write it is, so that a later call's commit says so too
	sum              string // the hash of the record as the write makes it, which tells a later edit; "" from a topictree that did not keep it
}

// writeJournal names the write in progress: its record, its page, and the
// operation.
func (s *State) writeJournal(j journal) {
	var b strings.Builder
	b.WriteString("record " + j.record + "\n")
	if j.page != "" {
		b.WriteString("page " + j.page + "\n")
	}
	if j.op != "" {
		b.WriteString("op " + j.op + "\n")
	}
	if j.cmd != "" { // an older topictree skips lines it does not know
		b.WriteString("cmd " + j.cmd + "\n")
	}
	if j.confirmed != "" {
		b.WriteString("confirmed " + j.confirmed + "\n")
	}
	if j.sum != "" {
		b.WriteString("sum " + j.sum + "\n")
	}
	if err := atomicfile.Write(s.tt("journal"), []byte(b.String()), 0o644); err != nil {
		die("cannot write the journal: %v", err)
	}
	s.journal = s.tt("journal")
}

func (s *State) clearJournal() { _ = os.Remove(s.tt("journal")); s.journal = "" }

func (s *State) readJournal() (journal, bool) {
	j, ok, _ := s.readStatusJournal()
	return j, ok
}

func (s *State) readStatusJournal() (journal, bool, error) {
	f, err := os.Open(s.tt("journal"))
	if err != nil {
		return journal{}, false, err
	}
	defer f.Close()
	var j journal
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, _ := strings.Cut(sc.Text(), " ")
		switch k {
		case "record":
			j.record = v
		case "page":
			j.page = v
		case "op":
			j.op = v
		case "cmd":
			j.cmd = v
		case "confirmed":
			j.confirmed = v
		case "sum":
			j.sum = v
		}
	}
	return j, j.record != "", sc.Err()
}

// moves: is it a topic rename or merge that takes a page along? Such a write
// is undone after an interruption, any other is finished.
func (j journal) moves() bool { return strings.HasPrefix(j.op, "move ") }

func recordSum(content []byte) string { return fmt.Sprintf("%x", sha256.Sum256(content)) }

func inHEAD(path string) bool { return gitOK("cat-file", "-e", "HEAD:"+path) }

// diskIsHEAD says whether the file on disk is what HEAD holds, by the hash git
// would give it on a commit (line-ending conversion included) against HEAD's
// blob; a file HEAD lacks, or a hash git cannot give, is not. Status alone does
// not tell: it can hide an edit to a path whose index entry carries the flag
// skip-worktree or assume-unchanged, and a move that then fails would put
// HEAD's version back over the edit. The bytes as they are count too: git leaves
// CRLF alone in a blob that holds it, under a text attribute, where status is
// clean and the hash with conversions differs; bytes equal to HEAD's cannot be
// lost.
func diskIsHEAD(path string) bool {
	in := headName(path)
	if in == "-" {
		return false
	}
	for _, args := range [][]string{{"hash-object", "--", path}, {"hash-object", "--no-filters", "--", path}} {
		if h, err := git(args...); err == nil && h == in {
			return true
		}
	}
	return false
}

// inIndex: does the index hold an entry at this path? A generated write's new
// file must be in neither HEAD, the index nor the working tree.
func inIndex(path string) bool {
	out, err := git("ls-files", "--stage", "--", path)
	return err == nil && out != ""
}

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

// Removing a leak from history is the user's decision.
const (
	leakProcedure = " See the Procedures section of the store's README. Tell the user."
	leakHistory   = "The history keeps the line: taking it out there is the user's decision." + leakProcedure
)

// standingLeak finds a leaked line in a file as a revision holds it, by the
// hashes kept of it: its line there, and whether it stands in a decision's
// Words; 0 when the file no longer holds it.
func standingLeak(rev, path string, hashes []string) (line int, words bool) {
	line, words, _ = readStandingLeak(rev, path, hashes)
	return line, words
}

func readStandingLeak(rev, path string, hashes []string) (line int, words bool, err error) {
	t, err := treeSource(rev)
	if err != nil {
		return 0, false, err
	}
	b, err := t.bytes(path)
	if os.IsNotExist(err) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	bad, _ := leakLines(path, string(b), settingsAt(t))
	for _, f := range bad {
		if contains(hashes, lineHash(f.text)) {
			return f.line, f.words, nil
		}
	}
	return 0, false, nil
}

// alertLeak says that a commit arriving from the remote brings a line that
// looks like a key, a password or personal data, and keeps it in the store folder's
// log of alerts. The commit is taken in all the same: the branch holds it
// already. The ALERT names the file, the line and the commit, and the step
// that takes the line out as the files stand at rev, the new head: a repair
// for a record, a checked-in edit (topictree checkin) for a page and any other
// file, a worktree for a list file; a decision's Words, a commit's message and a line already gone change
// only with the history. No other break of an arriving commit raises
// one.
func (s *State) alertLeak(l leak, rev string) {
	if b, err := os.ReadFile(s.tt("alerts")); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			if f := strings.Split(line, "\t"); len(f) >= 3 && f[1] == l.commit && f[2] == l.path {
				return // raised before in this store folder
			}
		}
	}
	who := fmt.Sprintf("commit %s (by %s), which arrived from the remote,", short(l.commit, 7), l.author)
	var text string
	line, words := 0, false
	if l.path != "" {
		line, words = standingLeak(rev, l.path, l.hashes)
		if line == 0 {
			// not where the commit left it: a later arriving commit may have moved the file
			added, _ := git("diff", "--name-only", "-z", "--no-renames", "--diff-filter=A", l.commit, rev)
			for _, p := range strings.Split(added, "\x00") {
				if p == "" {
					continue
				}
				if n, w := standingLeak(rev, p, l.hashes); n > 0 {
					l.path, line, words = p, n, w
					break
				}
			}
		}
	}
	switch {
	case l.path == "":
		text = fmt.Sprintf("the message of commit %s (by %s), which arrived from the remote, holds a line that looks like %s (line %d). A message changes only with the history: taking the line out is the user's decision.", short(l.commit, 7), l.author, aKind(l.kind), l.line) + leakProcedure
	case line == 0:
		text = fmt.Sprintf("%s brought a line that looks like %s to %s. The files no longer hold it, but the history does: taking it out there is the user's decision.", who, aKind(l.kind), l.path) + leakProcedure
	default:
		text = fmt.Sprintf("%s brings a line that looks like %s: %s line %d. ", who, aKind(l.kind), l.path, line)
		hs := headSettings()
		done := "topictree checkin"
		slug := strings.TrimSuffix(strings.TrimPrefix(l.path, hs.Pages), ".md")
		switch {
		case hs.inRecords(l.path) && words:
			text += "It stands in a decision's Words, which no repair changes: only taking it out of the history removes it, which is the user's decision." + leakProcedure
		case hs.inRecords(l.path):
			text += "Take the line out with topictree repair " + shellWords([]string{l.path}) + ", the whole corrected file on stdin (a proposal the user confirms). " + leakHistory
		case hs.Pages != "" && strings.HasPrefix(l.path, hs.Pages) && strings.HasSuffix(l.path, ".md") && slugOK(slug):
			text += "Take the line out by editing the page and checking it in: " + done + " " + shellWords([]string{l.path}) + " --why '<one line>'. " + leakHistory
		case !hs.listPath(l.path):
			text += "Take the line out by editing the file and checking it in: " + done + " " + shellWords([]string{l.path}) + " (by the path's route that is committed, kept as a proposal for the user, or put on a pull-request branch). " + leakHistory
		default:
			text += "Take the line out in a worktree (topictree worktree add <name>), for a pull request the user merges, or leave it to the user's own edit. " + leakHistory
		}
	}
	say("ALERT: %s", text)
	f, ferr := os.OpenFile(s.tt("alerts"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if ferr == nil {
		// this machine's local time, with its offset; the line itself is never kept, only its hash
		fmt.Fprintf(f, "%s\t%s\t%s\t%s\t%s\t%s\n", time.Now().Format(time.RFC3339), l.commit, l.path, l.kind, strings.Join(l.hashes, ","), text)
		f.Close()
	}
}

// leaksNote is what status shows of the leaks that arrived: only those whose
// line the files still hold at the store folder's head. The store folder's log of
// alerts stays as it is.
func (s *State) leaksNote(report *statusReport) {
	b, err := os.ReadFile(s.tt("alerts"))
	if err != nil {
		if !os.IsNotExist(err) {
			report.statusLine(statusWaiting, groupRepair, "leaks that arrived and are still in the files: unknown")
		}
		return
	}
	var lines []string
	unread := false
	seen := map[string]bool{}
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Split(l, "\t")
		if len(f) < 6 || f[2] == "" || f[4] == "" {
			continue // an earlier version's line, or a commit message's: logged, not counted
		}
		n, _, err := readStandingLeak("HEAD", f[2], strings.Split(f[4], ","))
		if err != nil {
			unread = true
			lines = append(lines, fmt.Sprintf("  %s: unknown", f[2]))
			continue
		}
		if key := f[2] + "\x00" + f[4]; n > 0 && !seen[key] {
			seen[key] = true
			lines = append(lines, fmt.Sprintf("  %s line %d: %s, brought by commit %s", f[2], n, aKind(f[3]), short(f[1], 7)))
		}
	}
	if unread {
		report.statusHeading(groupRepair, lines, "leaks that arrived and are still in the files: unknown")
	} else if len(lines) > 0 {
		report.statusHeading(groupRepair, lines, "leaks that arrived and are still in the files: %d (each one's ALERT named the step that takes the line out)", len(lines))
	}
}

// plainFile: a path in the store folder (relative to it) is absent or a plain file,
// with no symbolic link on the way. topictree never reads or writes through a
// link there: one that arrived from the remote (the ALERT names it) would
// otherwise let a page show, or a check-in write into, whatever it points to.
// It words what plainFileFacts finds.
func plainFile(p string) error { return plainFileErr(plainFileFacts(p)) }

// plainFileErr words what plainFileFacts found; nil when nothing is wrong.
func plainFileErr(kind, at string) error {
	switch kind {
	case "symlink":
		return fmt.Errorf("%s is a symbolic link; only plain files belong in TopicTree", at)
	case "not_a_file":
		return fmt.Errorf("%s is not a plain file; only plain files belong in TopicTree", at)
	case "not_a_folder":
		return fmt.Errorf("%s is not a folder", at)
	}
	return nil
}

// plainFileFacts says why a path in the store folder is not absent or a
// plain file reached without a symbolic link: kind "symlink" (the path, or
// a folder on the way, is a symbolic link), "not_a_file" (the path is
// something other than a plain file), "not_a_folder" (a component on the way
// is not a folder), "" when nothing is wrong; at is that component, with /.
func plainFileFacts(p string) (kind, at string) {
	parts := strings.Split(filepath.ToSlash(p), "/")
	for i := range parts {
		q := filepath.FromSlash(strings.Join(parts[:i+1], "/"))
		fi, err := os.Lstat(q)
		if err != nil {
			return "", "" // absent from here on
		}
		last := i == len(parts)-1
		switch {
		case fi.Mode()&os.ModeSymlink != 0:
			return "symlink", filepath.ToSlash(q)
		case last && !fi.Mode().IsRegular():
			return "not_a_file", filepath.ToSlash(q)
		case !last && !fi.IsDir():
			return "not_a_folder", filepath.ToSlash(q)
		}
	}
	return "", ""
}

// writeMessage puts a commit message in a file of the store folder's git folder, for
// git commit -F: no length limit on the command line, and no stdin needed.
func writeMessage(msg string) (string, error) {
	f := st.tt("commit-message")
	return f, atomicfile.Write(f, []byte(msg), 0o644)
}

// commitPaths commits exactly these paths, as the working tree holds them, on
// HEAD (git commit -- <paths>: HEAD plus these paths and nothing else, so another
// writer's staged change is never committed, and the index takes these paths;
// 8.8), under TopicTree's identity from the store's settings s, with its
// hooks run. --cleanup=whitespace keeps lines that start with "#", such as a
// decision's "## Words", whatever the machine's commit.cleanup says.
func commitPaths(s *Settings, msg string, paths ...string) error {
	f, err := writeMessage(msg)
	if err != nil {
		return err
	}
	defer os.Remove(f)
	args := append([]string{"commit", "-q", "--no-gpg-sign", "--cleanup=whitespace", "-F", f, "--"}, paths...)
	_, errOut, err := gitCmdEnv(0, nil, append(identEnv(s), ownEnv()...), args...)
	if err != nil {
		return fmt.Errorf("%s", gitrun.AllLines(errOut, refusalRoom))
	}
	return nil
}

// ownEnv is what TopicTree's own commit call tells its hook through the call's
// environment: that the commit is TopicTree's, and, for a confirmed write, the
// proposal the user confirmed. Nothing of it is written into the commit.
func ownEnv() []string {
	env := []string{ownCommitVar + "=1"}
	if st.confirmed != "" {
		env = append(env, confirmedVar+"="+st.confirmed)
	}
	return env
}

// commitOnHead commits HEAD with these files set to these blobs and nothing
// else, under TopicTree's identity, for a commit whose content the working
// tree does not hold (a normalization). A file whose blob is "" is
// removed. The tree is built in a temporary index
// from the HEAD that was read, the pre-commit and commit-msg hooks run on it as
// git commit runs them, and the branch moves only while it is still at that
// HEAD, so a commit another writer made meanwhile is never reverted; the
// real index then takes the same entries, and the working tree is not touched.
func commitOnHead(s *Settings, msg string, blobs map[string]string, modes ...map[string]string) error {
	// A file is committed as a plain file unless modes names another mode for
	// it: an executable file of the store's own keeps its mode.
	mode := func(p string) string {
		for _, m := range modes {
			if m[p] != "" {
				return m[p]
			}
		}
		return "100644"
	}
	if !gitrun.AtLeast(2, 36) {
		_, _, v := gitrun.Version()
		return fmt.Errorf("this commit needs git 2.36 or later; this machine's git is %s", v)
	}
	head, err := git("rev-parse", "HEAD")
	if err != nil {
		return err
	}
	if expectHead != "" && head != expectHead {
		return fmt.Errorf("the store folder's branch moved meanwhile (another writer committed); run the command again")
	}
	// Format 3: git's index lock is held from the check of what is staged to
	// the index's update, as git holds it, so that no other git stages a
	// change in between that the update would drop.
	held, err := holdIndex3(filepath.Join(st.gitDir, "index"))
	if err != nil {
		return err
	}
	defer held.release()
	if err := indexHolds3(head, blobs, mode, held.work); err != nil {
		return err
	}
	idx := st.tt("commit-index")
	_ = os.Remove(idx)
	defer os.Remove(idx)
	ident := identEnv(s) // read once: the hooks and the commit carry the same identity
	env := append(append([]string{"GIT_INDEX_FILE=" + idx}, ident...), ownEnv()...)
	run := func(args ...string) (string, error) {
		out, errOut, err := gitCmdEnv(0, nil, env, args...)
		if err != nil {
			return "", fmt.Errorf("%s", gitrun.AllLines(errOut+" "+gitrun.FirstLine("", err), refusalRoom))
		}
		return strings.TrimSpace(out), nil
	}
	var paths []string
	for p := range blobs {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	if err := held.prepare(paths, blobs, mode); err != nil {
		return err
	}
	if _, err := run("read-tree", head); err != nil {
		return err
	}
	for _, p := range paths {
		if blobs[p] == "" { // the file goes
			if _, err := run("update-index", "--force-remove", "--", p); err != nil {
				return err
			}
			continue
		}
		if _, err := run("update-index", "--add", "--cacheinfo", mode(p)+","+blobs[p]+","+p); err != nil {
			return err
		}
	}
	staged, err := run("write-tree") // what the write commits, as the hooks must leave it
	if err != nil {
		return err
	}
	if checkedFrom != "" && checkedFrom == head {
		env = append(env, commitCheckedVar+"="+head+":"+staged)
	}
	if _, err := run("hook", "run", "--ignore-missing", "pre-commit"); err != nil {
		return err
	}
	f, err := writeMessage(msg)
	if err != nil {
		return err
	}
	if _, err := run("hook", "run", "--ignore-missing", "prepare-commit-msg", "--", f, "message"); err != nil {
		_ = os.Remove(f)
		return err
	}
	if _, err := run("hook", "run", "--ignore-missing", "commit-msg", "--", f); err != nil {
		_ = os.Remove(f)
		return err
	}
	b, err := os.ReadFile(f) // as the commit-msg hook left it
	_ = os.Remove(f)
	if err != nil {
		return err
	}
	tree, err := run("write-tree")
	if err != nil {
		return err
	}
	if tree != staged {
		// a hook changed what the write commits: the user confirmed this
		// change, no other
		return fmt.Errorf("a hook changed what this write commits (it staged another version); nothing is committed")
	}
	c, err := commitTree(tree, []string{head}, string(b), ident)
	if err != nil {
		return err
	}
	title, _, _ := strings.Cut(string(b), "\n")
	if _, err := git("update-ref", "-m", "commit: "+title, st.headRef(), c, head); err != nil {
		return fmt.Errorf("the store folder's branch moved meanwhile (another writer committed); run the command again")
	}
	held.install(paths)
	_, _, _ = gitCmdEnv(0, nil, ident, "hook", "run", "--ignore-missing", "post-commit")
	return nil
}

// unstage puts these paths in the index back to HEAD (or out of it).
func unstage(paths ...string) {
	for _, p := range paths {
		if inHEAD(p) {
			_, _, _ = gitCmd(0, nil, "reset", "-q", "HEAD", "--", p)
		} else {
			_, _, _ = gitCmd(0, nil, "rm", "-q", "--cached", "--ignore-unmatch", "--", p)
		}
	}
}

// unstageWritten puts a path of an interrupted write back in the index as HEAD
// has it, a new file out of it; sum is the hash of what the write staged, ""
// when unknown or when it staged nothing there. It does so with the write's own
// version, with one that the file on disk holds too, and with one that git
// cannot read. Any other stays there, as its words may stand nowhere else: apart
// says so. An error is git's own, such as an index.lock left behind: nothing is
// known then.
func unstageWritten(path, sum string) (apart bool, err error) {
	at := ":(top,literal)" + path
	list, err := git("ls-files", "--stage", "-z", "--", at)
	if err != nil {
		return false, err
	}
	mode, blob, merging := "", "", false // the entry of this very path, not those of a folder in its place
	for _, l := range strings.Split(list, "\x00") {
		if facts, p, ok := strings.Cut(l, "\t"); ok && p == path && len(strings.Fields(facts)) == 3 {
			mode, blob = strings.Fields(facts)[0], strings.Fields(facts)[1]
			merging = merging || strings.Fields(facts)[2] != "0"
		}
	}
	head := headName(path) // "-" when HEAD has no such file
	if blob == "" && head == "-" {
		return false, nil
	}
	back := func() error {
		if head != "-" {
			_, err := git("reset", "-q", "HEAD", "--", at)
			return err
		}
		_, err := git("rm", "-q", "-f", "--cached", "--", at)
		return err
	}
	if merging || mode == "160000" {
		return true, nil // the sides of a merge, or a repository of its own in the file's place
	}
	if blob == "" || blob == head {
		return false, back() // the move took it out, or only its mode may differ
	}
	// An object that git cannot read (a power cut can leave one) holds no words
	// to keep, and would stop every later call.
	staged, _, unreadable := gitCmd(0, nil, "cat-file", "-p", blob)
	if unreadable == nil && staged != "" && (sum == "" || recordSum([]byte(staged)) != sum) {
		if fi, err := os.Lstat(path); err != nil || !fi.Mode().IsRegular() {
			return true, nil
		}
		if h, err := git("hash-object", "--", path); err != nil || h != blob {
			return true, nil
		}
	}
	return false, back()
}

// movedSum is the hash of the moved copy as a rename or merge makes it from the
// page in HEAD.
func movedSum(from, to string) string {
	orig, _, err := gitCmd(0, nil, "cat-file", "-p", "HEAD:"+from)
	if err != nil {
		return ""
	}
	want, _ := setPointer(orig, strings.TrimSuffix(filepath.Base(to), ".md"))
	return recordSum([]byte(want))
}

// stagedApart names what unstageWritten left in the index and how to take it out.
func stagedApart(path string) string {
	inStore, out := "git -C "+shellWords([]string{st.copy})+" ", "rm -f --cached"
	if inHEAD(path) {
		out = "restore --staged"
	}
	if list, err := git("ls-files", "--unmerged", "--", ":(top,literal)"+path); err == nil && list != "" {
		return "warning: the sides of a merge are staged for " + path + ". Tell the user: " + inStore + "ls-files --unmerged -- " + shellWords([]string{path}) + " lists them; " + inStore + out + " -- " + shellWords([]string{path}) + " takes them out of the index."
	}
	return "warning: a version of " + path + " that is not on disk is staged. Tell the user: " + inStore + "show " + shellWords([]string{":" + path}) + " shows it; " + inStore + out + " -- " + shellWords([]string{path}) + " takes it out of the index."
}

// recover repairs what an interrupted call left: a combination it was putting
// in place, and the write named in the journal. Records it
// did not place are never committed.
func (s *State) recover(forWrite bool) {
	if err := s.indexFollows(); err != nil {
		// The mark stays, so that the next call tries again.
		if forWrite {
			die("an interrupted write is committed, and git's index in the store folder could not take it: %s. Tell the user. Nothing written.", strings.TrimRight(err.Error(), "."))
		}
		say("note: an interrupted write is committed, and git's index in the store folder could not take it: %s. Tell the user.", strings.TrimRight(err.Error(), "."))
		return
	}
	s.placeFiles() // a file write killed between its commit and the working tree
	if why := s.finishPlacing(); why != "" {
		if forWrite {
			die("%s. Tell the user. Nothing written.", why)
		}
		say("note: %s. Tell the user.", why)
	}
	if exists(filepath.Join(s.gitDir, "MERGE_HEAD")) {
		if forWrite {
			die("a merge that topictree did not start is in progress in the store folder; tell the user (it must be finished or aborted by hand). Nothing written.")
		} else {
			say("note: a merge that topictree did not start is in progress in the store folder; showing it as it is. Tell the user.")
			return
		}
	}
	j, ok := s.readJournal()
	if !ok {
		return
	}
	// A repair that cannot finish keeps the journal, so the next call tries again.
	stuck := func(why string) {
		if forWrite {
			die("an interrupted write (%s) could not be repaired: %s. Tell the user. Nothing written.", j.record, why)
		}
		say("note: an interrupted write (%s) waits to be repaired: %s", j.record, why)
	}
	if _, gone := os.Lstat(j.record); inHEAD(j.record) || gone != nil {
		if inHEAD(j.record) {
			s.dropProposal(j.confirmed) // the confirmed write was committed: its proposal goes
		}
		if !inHEAD(j.record) {
			apart, err := s.unstageWrite(j)
			if err != nil {
				stuck(s.indexWhy(err))
				return
			}
			var pages []string
			if j.moves() {
				pages = s.undoMove(strings.TrimPrefix(j.op, "move "), j.page, true)
			}
			if apart {
				say("%s", stagedApart(j.record))
			}
			if j.moves() {
				sayUndid(pages)
			}
		}
		s.clearJournal()
		return
	}
	// The record is held against the store as the write held it: the rules, and
	// no problem that the store does not have without it.
	// Anything but a plain file in its place is not read (a pipe would wait for ever).
	var b []byte
	notPlain := plainFile(j.record)
	err := notPlain
	if err == nil {
		b, err = os.ReadFile(j.record)
	}
	asWritten := err == nil && j.sum != "" && recordSum(b) == j.sum
	var before, after *Store
	var rec *RecordFile
	if err == nil {
		// Held against HEAD with the page the write took, as the write was.
		var pages []string
		if j.op == "page" || j.op == "page-removed" {
			pages = []string{j.page}
		}
		base := headSource(pages...)
		before, after = loadStore(base), loadStore(overlay(base, j.record, b))
		err = ruleBreak(j.record, string(b), after.Settings)
	}
	if err == nil && after.Cat != nil {
		for _, x := range after.Cat.Records {
			if x.Path == j.record {
				rec = x
			}
		}
	}
	switch {
	case err != nil:
	case rec == nil:
		err = fmt.Errorf("it cannot be read as a record")
	case rec.Host != s.host:
		err = fmt.Errorf("its host is not this store folder's")
	default:
		if bad := introduced(before.Problems, after.Problems); len(bad) > 0 {
			err = fmt.Errorf("%s", bad[0].plain())
		}
	}
	if j.moves() {
		// An interrupted rename or merge is undone, not finished. Its record
		// goes only as the write made it: one edited since may hold words that
		// stand nowhere else.
		apart, uerr := s.unstageWrite(j)
		if uerr != nil {
			stuck(s.indexWhy(uerr))
			return
		}
		pages := s.undoMove(strings.TrimPrefix(j.op, "move "), j.page, true)
		why := ""
		switch {
		case notPlain != nil:
			why = "is not a plain file any more"
		case j.sum == "":
			why = "may have been edited since (an older topictree wrote it)"
		case !asWritten:
			why = "is not as that call wrote it"
		case apart:
			why = "has another version staged"
		}
		if why == "" {
			_ = os.Remove(j.record)
		} else {
			s.keptRecord = j.record
			say("warning: %s, the record of an interrupted topic rename or merge, %s, so it is left in place, not committed. Tell the user: run the rename or merge again, write anything that was added to the record with its own command, then delete the record's file.", j.record, why)
			if apart {
				say("%s", stagedApart(j.record))
			}
		}
		sayUndid(pages)
		s.clearJournal()
		return
	}
	apart, uerr := s.unstageWrite(j)
	if uerr != nil {
		stuck(s.indexWhy(uerr))
		return
	}
	if err == nil && apart {
		// Its commit would take the staged version's place: the user decides.
		s.keptRecord = j.record
		say("warning: %s, left by an interrupted call, has another version staged, which is not on disk, so it is not committed; the file stays as it is. Tell the user: write it again with its command, as it is to read, then delete the file.", j.record)
		say("%s", stagedApart(j.record))
		s.clearJournal()
		return
	}
	if err != nil {
		// Its words may stand nowhere else: the file stays, uncommitted.
		s.keptRecord = j.record
		say("warning: %s, left by an interrupted call, fails the checks, so it is not committed; the file stays with its text: %v. Tell the user: write it again with its command, then delete the file.", j.record, err)
		if apart {
			say("%s", stagedApart(j.record))
		}
		s.clearJournal()
		return
	}
	// The commit says which write it finishes: the message that write would have
	// made, with a line saying a later call finished it.
	const note = "Committed by a later topictree call; the call that wrote this record was interrupted."
	op := j.cmd
	if op == "" {
		op = opFor(rec, after.Cat)
	}
	msg := composeMessage(op, rec, after.Cat, note, before.replacedTopic(rec), true)
	paths := []string{j.record}
	if _, err := git("add", "--", j.record); err != nil {
		stuck(s.indexWhy(err))
		return
	}
	switch j.op {
	case "page":
		if plainFile(j.page) != nil {
			break // a link is never read or committed; the record goes alone
		}
		if pb, err := os.ReadFile(j.page); err == nil && ruleBreak(j.page, string(pb), after.Settings) == nil {
			if _, err := git("add", "--", j.page); err != nil {
				unstage(paths...)
				stuck(s.indexWhy(err))
				return
			}
			paths = append(paths, j.page)
		}
	case "page-removed":
		if !exists(j.page) && inHEAD(j.page) {
			_, _ = git("rm", "-q", "--cached", "--ignore-unmatch", "--", j.page)
			paths = append(paths, j.page)
		}
	}
	prev := s.confirmed
	if j.confirmed != "" {
		s.confirmed = j.confirmed // the user confirmed the write the interrupted call was making
	}
	err = commitPaths(after.Settings, msg, paths...)
	s.confirmed = prev
	if err != nil {
		unstage(paths...)
		stuck(s.indexWhy(err))
		return
	}
	s.clearJournal()
	s.dropProposal(j.confirmed)
	say("note: committed %s, left by an interrupted call", j.record)
}

// unstageWrite takes what the interrupted write of the journal staged out of the
// index, before any file is touched, so that a failure leaves all of it for the
// next call. apart: a version of the record that is not the write's stays staged.
func (s *State) unstageWrite(j journal) (apart bool, err error) {
	if j.moves() {
		from := strings.TrimPrefix(j.op, "move ")
		if _, err := unstageWritten(from, ""); err != nil {
			return false, err
		}
		if j.page != "" {
			if _, err := unstageWritten(j.page, movedSum(from, j.page)); err != nil {
				return false, err
			}
		}
	}
	return unstageWritten(j.record, j.sum)
}

// sayUndid says that a rename or merge was undone, and what stands before it
// runs again: it is refused, and a confirmed one dropped, over a staged page.
func sayUndid(pages []string) {
	first := ""
	if len(pages) > 0 {
		first = "take the staged version of " + strings.Join(pages, " and ") + " out of the index first, then "
	}
	say("note: undid a topic rename or merge left by an interrupted call; %srun it again", first)
}

// indexWhy words a change of the index that git refused; a lock left behind is
// named with the way on.
func (s *State) indexWhy(err error) string {
	if lock := filepath.Join(s.gitDir, "index.lock"); exists(lock) {
		return "git's index lock (" + lock + ") is present: another git command is running there, or one was killed: remove it once no git command runs there, then run topictree sync"
	}
	return strings.TrimRight(err.Error(), ".")
}

// undoMove puts a page back as it is in HEAD after an interrupted or refused
// rename or merge, and removes the moved copy. After an interruption (repair
// true) a moved copy that was edited since is kept and reported, not removed;
// apart are the pages of which a version stays staged.
func (s *State) undoMove(from, to string, repair bool) (apart []string) {
	if to == "" || from == "" {
		return nil
	}
	// What a person staged and has not on disk stays staged, and is named below.
	if !repair {
		unstage(from, to)
	} else {
		for _, p := range []struct{ path, sum string }{{from, ""}, {to, movedSum(from, to)}} {
			if a, _ := unstageWritten(p.path, p.sum); a {
				apart = append(apart, p.path)
			}
		}
	}
	var orig string
	if inHEAD(from) {
		if b, _, err := gitCmd(0, nil, "cat-file", "-p", "HEAD:"+from); err == nil {
			orig = b
		}
	}
	if _, gone := os.Lstat(to); gone == nil && !inHEAD(to) {
		why := ""
		notPlain := repair && plainFile(to) != nil
		if notPlain {
			// never read through a link; it stays for the user
			say("warning: %s is not a plain file any more after an interrupted rename or merge; it is left in place. Tell the user: before the rename or merge runs again, look at what it is and take it away.", to)
		} else if repair {
			cur, _ := os.ReadFile(to)
			want, _ := setPointer(orig, strings.TrimSuffix(filepath.Base(to), ".md"))
			switch {
			case string(cur) != want:
				why = "was edited"
			case slices.Contains(apart, to):
				why = "has another version staged"
			}
		}
		if why != "" {
			say("warning: %s, from an interrupted rename or merge, %s; it is left in place. Tell the user: before the rename or merge runs again, move what was added there into %s, check that in, and delete %s.", to, why, from, to)
		} else if !notPlain {
			_ = os.Remove(to)
		}
	}
	if orig != "" && plainFile(from) == nil && (!exists(from) || !repair) {
		_ = os.WriteFile(from, []byte(orig), 0o644)
	}
	if !repair {
		unstage(from)
	}
	for _, p := range apart {
		say("%s", stagedApart(p))
	}
	return apart
}

// foreignRecords lists record files in the working tree that no commit holds
// and no journal names: never committed by topictree, only reported.
func foreignRecords() []string {
	records, _ := readForeignRecords()
	return records
}

func readForeignRecords() ([]string, error) {
	records, _ := st.storeFolders()
	if records == "" {
		return nil, nil // a format-3 store that gives no records folder
	}
	out, err := git("ls-files", "--others", "--exclude-standard", "-z", "--", strings.TrimSuffix(records, "/"))
	var r []string
	for _, p := range strings.Split(out, "\x00") {
		if strings.HasSuffix(p, ".md") {
			r = append(r, p)
		}
	}
	return r, err
}

func (s *State) rewrittenMsg(w io.Writer) {
	fmt.Fprintf(w, "The remote branch '%s' was rewritten (its history no longer contains what this store folder last saw), probably to take something out of the history. topictree stops so that the old history is not merged back.\n", s.branch)
	if n := len(s.proposals()); n > 0 {
		fmt.Fprintf(w, "First: %s for the user's confirmation in this store folder and nowhere else, and the reset below loses them. Note each (%s lists them, %s shows one), to propose it again afterwards.\n",
			waitWord(n), storeCmds("topictree status"), storeCmds("topictree status <id>"))
	}
	// Every unpushed commit and every change not committed is listed, a
	// task, a page or an asset as much as a record.
	dir := shellWords([]string{s.copy})
	fmt.Fprintf(w, "Reset this store folder (ask the user first): 1) list what this store folder holds and the remote lacks: the files its unpushed commits changed (git -C %s log --name-status %s..HEAD) and the files changed and not committed (git -C %s status --short); 2) list its worktrees (%s) and note any work there that is not on the remote, then the user removes them (git -C %s worktree remove <path>: topictree's own commands stop on the rewritten remote; a branch made before the rewrite is not pushed again); 3) move the store folder aside; 4) run %s into the now empty folder: %s; 5) write again whatever of the listed work the new store folder lacks: a record or a task by its command, any other file by hand and %s, copying it from the moved-aside folder. %s refuses to reuse a store folder whose remote was rewritten. The moved-aside folder is the backup until the user says it can go.\n",
		dir, s.baseOr("<last seen remote commit>"), dir, storeCmds("topictree worktree list"), dir,
		storeCmds("topictree init"), fmt.Sprintf(storeCmds("topictree init --host %s --remote <url> --branch %s"), s.host, s.branch),
		storeCmds("topictree checkin"), storeCmds("topictree init"))
}

// basePath holds the last remote commit this store folder saw on its branch; a remote
// that no longer contains it was rewritten.
func (s *State) basePath() string { return s.tt("base-" + strings.ReplaceAll(s.branch, "/", "_")) }

func (s *State) baseOr(def string) string {
	if b, err := os.ReadFile(s.basePath()); err == nil && strings.TrimSpace(string(b)) != "" {
		return strings.TrimSpace(string(b))
	}
	return def
}

func hasRemote() bool { return gitOK("remote", "get-url", "origin") }

// versionLess tells whether version a ("0.4.0") is older than b. A version that
// does not parse counts as not older, so the call goes on as before.
func versionLess(a, b string) bool {
	pa, oka := parseVersion(a)
	pb, okb := parseVersion(b)
	if !oka || !okb {
		return false
	}
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			return pa[i] < pb[i]
		}
	}
	return false
}

func parseVersion(v string) ([3]int, bool) {
	var p [3]int
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return p, false
	}
	for i, s := range parts {
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 {
			return p, false
		}
		p[i] = n
	}
	return p, true
}

// waitWord words how many proposals wait.
func waitWord(n int) string {
	if n == 1 {
		return "1 proposal waits"
	}
	return fmt.Sprintf("%d proposals wait", n)
}

// quotedFolder is a folder name as a shell reads it before more is written
// against it (`<folder><name>.md`); a folder that needs no quotes, and none at
// all, stay as they are.
func quotedFolder(dir string) string {
	if dir == "" {
		return ""
	}
	return shellWords([]string{dir})
}
