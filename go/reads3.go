package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"topictree/internal/atomicfile"
	"topictree/internal/gitrun"
)

// Format 3's reads. A reading command takes the remote in only by
// fast-forward, and only while the store folder holds no commits of its own
// waiting to be pushed: it never merges, re-applies commits or otherwise
// writes history, and it sweeps no pull-request branch. While the folder's
// own commits wait, a read shows the folder as it is with one note, kept for
// status and find --json as the signal that says why (reason "waiting"). It
// fetches into a ref of its own without the store folder's lock, and takes
// the lock only to move the folder forward; its freshness window is 60 s; a
// read naming a topic the store does not hold fetches once more inside the
// window. The fetched commit's format is read before anything is taken in: a
// newer format holds everything back.

// staleRead3 is format 3's freshness window, in seconds.
const staleRead3 = 60

// fetchRef is the ref a read fetches the configured branch into: its own, so
// that the writes' origin/<branch> moves only under the store folder's lock.
func (s *State) fetchRef() string { return "refs/topictree/fetch/" + s.branch }

// isAncestor: is a an ancestor of b (or b itself)?
func isAncestor(a, b string) bool { return gitOK("merge-base", "--is-ancestor", a, b) }

// countRange is how many commits b holds that a does not.
func countRange(a, b string) int {
	n, _ := readRangeCount(a, b)
	return n
}

func readRangeCount(a, b string) (int, error) {
	n, err := git("rev-list", "--count", a+".."+b)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(n))
}

// lastRemote is the remote as this store folder last saw it: the commit its
// last fetch or push found there, which every fetch of the configured branch
// (a read's, a write's, sync's, resolve's, a worktree command's, init's) and
// every push keeps in fetchRef (sawRemote); none while the last fetch found
// no branch there; origin/<branch> only where no
// fetch has kept one yet.
func (s *State) lastRemote() string {
	r, _ := s.readLastRemote()
	return r
}

func (s *State) readLastRemote() (string, error) {
	_, err := os.Stat(s.tt("remote-missing"))
	if err == nil {
		return "", nil
	}
	if os.IsNotExist(err) {
		err = nil
	}
	f, fetchErr := optionalRef(s.fetchRef())
	if f != "" {
		return f, errors.Join(err, fetchErr)
	}
	r, remoteErr := optionalRef(s.remoteRef())
	return r, errors.Join(err, fetchErr, remoteErr)
}

func optionalRef(ref string) (string, error) {
	out, stderr, err := gitCmd(0, nil, "rev-parse", "-q", "--verify", ref)
	if gitExited(err, 1) && stderr == "" {
		err = nil
	}
	return strings.TrimRight(out, "\n"), err
}

// sawRemote keeps what a fetch that began at start, or a push, found the
// configured branch at ("" when the remote has no such branch), and when that
// fetch began: a read that began earlier then changes nothing (staleSince).
// The ref update is tried again while another git holds its lock.
func (s *State) sawRemote(r string, start time.Time) {
	if r == "" {
		_ = atomicfile.Write(s.tt("remote-missing"), []byte("\n"), 0o644)
		_, _ = git("update-ref", "-d", s.fetchRef())
	} else {
		_ = os.Remove(s.tt("remote-missing"))
		for i := 0; i < 20; i++ {
			if _, err := git("update-ref", s.fetchRef(), r); err == nil {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	s.markSeen(start)
}

// markSeen keeps the start of the latest fetch or push whose result is kept,
// never moving it back.
func (s *State) markSeen(start time.Time) {
	if prev, ok := s.lastSeen(); ok && !start.After(prev) {
		return
	}
	_ = atomicfile.Write(s.tt("remote-seen"), []byte(strconv.FormatInt(start.UnixNano(), 10)+"\n"), 0o644)
}

func (s *State) lastSeen() (time.Time, bool) {
	b, err := os.ReadFile(s.tt("remote-seen"))
	if err != nil {
		return time.Time{}, false
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	if err != nil {
		return time.Time{}, false
	}
	return time.Unix(0, n), true
}

// staleSince says whether a fetch or push that began after t has been kept:
// what a read that began at t saw may then be older than what the store
// folder knows, and it changes nothing on it. A read that waited long before its fetch may
// so leave a newer commit to the next read; it never acts on an older one.
func (s *State) staleSince(t time.Time) bool {
	seen, ok := s.lastSeen()
	return ok && seen.After(t)
}

// waitingOutcome is the kept stop's words while the folder's own commits wait
// (status prints them after "behind the remote since <time>: ").
func waitingOutcome(n int) string {
	it := "it"
	if n != 1 {
		it = "them"
	}
	return countOf(n, "commit") + " on the remote not taken in, because this store folder's own commits wait to be pushed; topictree sync, or the next write, takes " + it + " in"
}

// waitingNote is the read's note while the folder's own commits wait.
func waitingNote(n, own int) string {
	c, it := "1 commit on the remote is", "it"
	if n != 1 {
		c, it = strconv.Itoa(n)+" commits on the remote are", "them"
	}
	return fmt.Sprintf("note: %s not taken in, because this store folder's own commits (%d) wait to be pushed; %s, or the next write, takes %s in.", c, own, storeCmds("topictree sync"), it)
}

// newerRemote is what a read, a write and sync say when the fetched commit's
// topictree.yaml says a format newer than this topictree reads.
func newerRemote(f string) string {
	return fmt.Sprintf("the remote's data is in format %s, newer than this topictree understands (%d)", f, newestFormat)
}

// readStop3 keeps a read's stop, under the store folder's lock, never over
// the stop of a write or sync that a read cannot end: one held back (only a
// check that passes or a push ends that) or a conflict (resolve's
// way in).
func (s *State) readStop3(reason stopReason, outcome string) {
	if x, ok := s.readStop(); ok && (x.state == "held back" || x.reason == "conflict") {
		return
	}
	s.outcome = outcome
	s.recordStop(reason)
}

// keepLocked runs f under the store folder's lock, taken for that only (2 s),
// or not at all while another session holds it: what a read keeps is
// decided where no writer can change the store folder meanwhile.
func (s *State) keepLocked(f func()) {
	if s.unlock != nil {
		f()
		return
	}
	if err := s.lock(2 * time.Second); err != nil {
		return
	}
	defer s.cleanup()
	f()
}

// seen3 is where a format-3 store folder stands against the remote as last
// fetched, derived from the refs each time, so that no read keeps it where a
// writer could find it stale: the fetched
// commit's newer format, or the remote's commits not taken in while
// the folder's own wait.
type seen3 struct {
	newer        string // the fetched commit's format, when newer than this topictree reads
	n, own       int    // the remote's commits HEAD lacks; the folder's own the remote lacks
	waiting      bool   // both: the folder's own commits wait and the remote moved
	remote, head string // the two commits compared
}

func (s *State) seen3() seen3 {
	v, _ := s.readSeen3()
	return v
}

func (s *State) readSeen3() (seen3, error) {
	head, headErr := optionalRef("HEAD")
	remote, remoteErr := s.readLastRemote()
	v, err := readSeen3At(remote, head)
	return v, errors.Join(headErr, remoteErr, err)
}

// seen3At is seen3 for two given commits: what a read validates is what it
// places.
func seen3At(r, head string) seen3 {
	v, _ := readSeen3At(r, head)
	return v
}

func readSeen3At(r, head string) (seen3, error) {
	var v seen3
	if r == "" || head == "" {
		return v, nil
	}
	v.remote, v.head = r, head
	var err error
	if v.n, err = readRangeCount(head, r); v.n == 0 || err != nil {
		return v, err
	}
	t, settingsErr := treeSource(r)
	if settingsErr == nil {
		if f := settingsAt(t).NewerFormat; f != "" {
			v.newer = f
			return v, nil
		}
		// The settings loader treats a missing or unreadable file as defaults.
		if t.files[settingsFile] != nil {
			_, settingsErr = t.bytes(settingsFile)
		}
	}
	v.own, err = readRangeCount(r, head)
	v.waiting = v.own > 0
	return v, errors.Join(settingsErr, err)
}

// seenSince is when a read first saw that state, kept beside the HEAD it saw
// it at: the state goes on while the remote moves further; a
// write moves HEAD, and the time is then seen anew.
func (s *State) seenSince(what string, v seen3) string {
	if b, err := os.ReadFile(s.tt("read-seen")); err == nil {
		if f := strings.Fields(string(b)); len(f) == 3 && f[0] == what && f[1] == v.head {
			return f[2]
		}
	}
	return ""
}

func (s *State) noteSeen(what string, v seen3) {
	if s.seenSince(what, v) != "" || v.head == "" {
		return
	}
	_ = atomicfile.Write(s.tt("read-seen"), []byte(what+" "+v.head+" "+s.stamp()+"\n"), 0o644)
}

// fetchStamp is the last fetch's time, in the store's time zone, for a state
// no read has seen yet.
func (s *State) fetchStamp() string {
	if b, err := os.ReadFile(s.tt("last-fetch")); err == nil {
		if t, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64); err == nil {
			loc := time.UTC
			if set := headSettings(); set != nil && set.Loc != nil {
				loc = set.Loc
			}
			return time.Unix(t, 0).In(loc).Format("2006-01-02T15:04:05")
		}
	}
	return s.stamp()
}

// stopView3 is the stop status and find --json show for a format-3 store
// folder: the kept stop of its last write or sync, else the state derived from
// the refs (a newer remote format, the remote's commits not taken in), and the
// derived state beside it.
func (s *State) stopView3() (syncStop, bool, seen3) {
	x, ok, v, _ := s.readStopView3()
	return x, ok, v
}

func (s *State) readStopView3() (syncStop, bool, seen3, error) {
	v, seenErr := s.readSeen3()
	kept, ok, stopErr := s.readSavedStop()
	err := errors.Join(seenErr, stopErr)
	if ok {
		return kept, true, v, err
	}
	since := func(what string) string {
		if t := s.seenSince(what, v); t != "" {
			return t
		}
		return s.fetchStamp()
	}
	switch {
	case v.newer != "":
		return syncStop{since: since("newer"), state: "behind", reason: string(reasonNewerFormat), outcome: "stopped, " + newerRemote(v.newer) + "; update topictree"}, true, v, err
	case v.waiting:
		return syncStop{since: since("waiting"), state: "behind", reason: string(reasonWaiting), outcome: waitingOutcome(v.n)}, true, v, err
	}
	return syncStop{}, false, v, err
}

// notes3 is what every format-3 read says of the store folder's state, fetching or
// not, each note once per call: held back; a write or combination an
// interrupted call left, which the next write or sync finishes; a newer
// remote format; the remote's commits not taken in, or a
// conflict that resolve takes them in by.
func (s *State) notes3() {
	once := func(format string, a ...any) {
		l := fmt.Sprintf(format, a...)
		if s.said3 == nil {
			s.said3 = map[string]bool{}
		}
		if !s.said3[l] {
			s.said3[l] = true
			say("%s", l)
		}
	}
	x, kept := s.readStop()
	if kept && x.state == "held back" {
		once("note: nothing is pushed from this store folder since %s: %s. Tell the user.", x.since, x.outcome) // as heldNote
	}
	if j, ok := s.readJournal(); ok && !inHEAD(j.record) && exists(j.record) {
		if j.moves() {
			once("note: an interrupted topic rename or merge (%s) waits; the next write or %s undoes it.", j.record, storeCmds("topictree sync"))
		} else {
			once("note: an interrupted write (%s) waits; the next write commits it.", j.record)
		}
	}
	if exists(s.tt("files")) {
		once("note: an interrupted write waits; the next write finishes it, or leaves the files as they are when it was not committed.")
	}
	if exists(s.tt("unplaced")) {
		once("note: files committed but not yet written in the store folder wait; the next write tries again (%s names them).", storeCmds("topictree status"))
	}
	if exists(s.tt("placing")) {
		once("note: an interrupted combination with the remote waits; the next write or %s finishes it.", storeCmds("topictree sync"))
	}
	v := s.seen3()
	switch {
	case v.newer != "":
		once("note: %s; nothing of it is taken in until topictree is updated. Tell the user.", newerRemote(v.newer))
	case kept && x.reason == "conflict" && v.n > 0:
		once("note: %s not taken in: this store folder's last sync stopped on a conflict in %s; %s sets aside what conflicts and takes the remote in.",
			countOf(v.n, "commit on the remote"), strings.TrimPrefix(x.outcome, "stopped, conflict in "), storeCmds("topictree resolve"))
	case v.waiting:
		once("%s", waitingNote(v.n, v.own))
	}
}

// stale3 says whether a format-3 read's last fetch is older than the window.
func (s *State) stale3() bool {
	stale := int64(staleRead3)
	if n, err := strconv.ParseInt(os.Getenv("TT_STALE"), 10, 64); err == nil && n >= 0 {
		stale = n
	}
	var last int64
	if b, err := os.ReadFile(s.tt("last-fetch")); err == nil {
		last, _ = strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	}
	return time.Now().Unix()-last >= stale
}

// refresh3 is a format-3 read's refresh: a fetch when the window has passed,
// or with force inside it too, then, fetching or not, what was fetched
// is taken in when that is a fast-forward. It says
// whether it asked the remote.
func (s *State) refresh3(force bool) bool {
	if s.autoSyncOff() {
		s.notes3()
		return false
	}
	s.reading = true
	asked := force || s.stale3()
	t0 := time.Now()
	r := s.lastRemote()
	if asked {
		// No lock, and only the read's own ref: no tags, and not the
		// configured refspec's origin/<branch>, which moves only under the
		// lock.
		args := []string{"fetch", "-q", "--no-tags", "--refmap="}
		if gitrun.AtLeast(2, 29) {
			args = append(args, "--no-write-fetch-head") // FETCH_HEAD stays a write's, which may be fetching meanwhile
		}
		t0 = time.Now()
		if _, err := gitNet(append(args, "origin", "+refs/heads/"+s.branch+":"+s.fetchRef())...); err != nil {
			w := "cannot reach the remote: " + err.Error()
			out := "stopped, the remote cannot be reached: " + err.Error()
			reason := reasonUnreachable
			if strings.Contains(err.Error(), "couldn't find remote ref") {
				w = "the branch '" + s.branch + "' does not exist on the remote"
				out = "stopped, " + w
				reason = reasonOther
				s.keepLocked(func() {
					if !s.staleSince(t0) {
						s.sawRemote("", t0) // nothing there to take in
					}
				})
			}
			s.keepLocked(func() {
				if !s.staleSince(t0) { // a fetch that went through since says otherwise
					s.readStop3(reason, out)
				}
			})
			say("note: showing this store folder without the latest from the remote; %s", w)
			s.notes3()
			return true
		}
		_ = os.WriteFile(s.tt("last-fetch"), []byte(strconv.FormatInt(time.Now().Unix(), 10)+"\n"), 0o644)
		// what this read fetched is the remote as it is now, whatever an older
		// fetch kept: a rewind shows there
		r, _ = git("rev-parse", "-q", "--verify", s.fetchRef())
		if !s.staleSince(t0) {
			_ = os.Remove(s.tt("remote-missing"))
			s.markSeen(t0)
		}
	}
	if r == "" {
		s.notes3()
		return asked
	}
	if base := s.baseOr(""); base != "" && !isAncestor(base, r) {
		// A rewritten remote, unless a later fetch or push has seen more than
		// this read did: decided and kept under the lock.
		if asked {
			s.keepLocked(func() {
				if !s.staleSince(t0) {
					s.rewrittenMsg(std.say)
					say("Showing this store folder as it is.")
					s.readStop3(reasonRewritten, "stopped, the remote branch was rewritten")
				}
			})
		}
		return asked
	}
	if x, ok := s.readStop(); ok && x.reason == "rewritten" {
		s.notes3()
		return asked // nothing is taken in until the user resets the store folder (a rewritten remote)
	}
	head, _ := git("rev-parse", "HEAD")
	v := seen3At(r, head)
	switch {
	case v.newer != "":
		s.noteSeen("newer", v)
	case v.waiting:
		s.noteSeen("waiting", v) // nothing combined, nothing kept but when it was first seen
	case v.n == 0:
		_ = os.Remove(s.tt("read-seen")) // the state ended: a later one is seen anew
		if x, ok := s.readStop(); ok && (x.reason == "unreachable" || x.reason == "uncommitted" || x.reason == "newer format") {
			// the folder holds the remote's head: a stop a read may end, ends
			s.keepLocked(func() {
				if !s.staleSince(t0) {
					if r := s.lastRemote(); r != "" && isAncestor(r, "HEAD") && seen3At(r, head).newer == "" {
						s.clearStop(true)
					}
				}
			})
		}
	default:
		s.forward3(t0)
	}
	s.notes3()
	return asked
}

// forward3 is a format-3 read's fast-forward, under the store folder's lock
// for that step only (2 s). A write or combination an interrupted call
// left is the next write's or sync's: the read
// then leaves the folder as it is. The remote head is remembered first, as
// syncIn remembers it, so that a call interrupted while placing leaves it seen
// and a later rewind of the remote is still noticed.
func (s *State) forward3(t0 time.Time) {
	if exists(s.tt("placing")) || exists(s.tt("files")) {
		return // notes3 says it waits
	}
	if j, ok := s.readJournal(); ok && !inHEAD(j.record) && exists(j.record) {
		return
	}
	head, _ := git("rev-parse", "HEAD")
	if err := s.lock(2 * time.Second); err != nil {
		say("note: another session is writing; showing this store folder as it is, %s not taken in yet.", countOf(countRange(head, s.lastRemote()), "commit on the remote"))
		return
	}
	defer s.cleanup()
	if exists(filepath.Join(s.gitDir, "MERGE_HEAD")) {
		say("note: a merge is in progress in the store folder; showing it as it is. Tell the user.")
		return
	}
	if s.staleSince(t0) || exists(s.tt("placing")) || exists(s.tt("files")) {
		return // a write or sync has moved on since this read looked
	}
	// Under the lock, the refs again, once: the commit validated is the commit
	// placed, whatever another read fetches meanwhile.
	r := s.lastRemote()
	head, _ = git("rev-parse", "HEAD")
	if v := seen3At(r, head); r == "" || v.newer != "" || v.n == 0 || v.own > 0 {
		return
	}
	if base := s.baseOr(""); base != "" && !isAncestor(base, r) {
		return
	}
	if err := s.writeBase(r); err != nil {
		// without it a later rewind of the remote would not be seen
		say("note: showing this store folder without the latest from the remote; the store folder's git folder cannot be written (%v). Tell the user.", err)
		return
	}
	if !s.putInPlace(head, r) {
		say("note: showing this store folder without the latest from the remote; %s", s.pend)
		return
	}
	if cur, _ := git("rev-parse", "-q", "--verify", s.remoteRef()); cur == "" || isAncestor(cur, r) {
		_, _ = git("update-ref", s.remoteRef(), r)
	}
	for _, l := range arrivingLeaks(head, r) {
		s.alertLeak(l, "HEAD")
	}
	s.clearStop(true)
}

// refetchFor3: a format-3 read that names a topic the store does
// not hold asks the remote once more, inside the window, and says whether the
// store folder's HEAD moved (the read then reads the store again).
func refetchFor3() bool {
	if !hasRemote() || st.autoSyncOff() {
		return false
	}
	before, _ := git("rev-parse", "HEAD")
	st.refresh3(true)
	after, _ := git("rev-parse", "HEAD")
	return before != after
}

// unknownName3 is the sentence a format-3 refusal of an unknown name adds when
// the remote was not asked.
func unknownName3() string {
	st.setup()
	if hasRemote() && st.autoSyncOff() {
		return " Automatic sync is off for this store folder, so the remote was not asked; " + storeCmds("topictree sync") + " takes in what it holds."
	}
	return ""
}

// statusJSON is topictree status --json: the store folder's state as one
// document, version 1, which later versions only add keys to.
func statusJSON() {
	statusJSONFrom(workSource)
}

func statusJSONFrom(workingSource func() source) {
	st.setup()
	auto := "on"
	if st.autoSyncOff() {
		auto = "off"
	}
	since := "null"
	if age, err := st.fetchAge(); err == nil {
		since = strconv.FormatInt(age, 10)
	}
	pending, _ := strconv.Atoi(pendingCount(st.remoteRef()))
	// HEAD's format first, whatever a draft in the folder says.
	s := headSettings()
	if s.NewerFormat == "" {
		s = settingsAt(workingSource())
	}
	unusable := "null"
	if why := unusableSettings(s, st.copy); why != "" {
		unusable = jsonString(why)
	}
	fmt.Fprintf(std.out, `{"version":1,"branch":%s,"automatic_sync":%s,"seconds_since_fetch":%s,"commits_not_pushed":%d,"not_taken_in":%d,"sync_stop":%s,"store_unusable":%s`,
		jsonString(st.branch), jsonString(auto), since, pending, st.seen3().n, syncStopJSON(), unusable)
	if notices := skillStatus(st.copy); len(notices) > 0 {
		b, _ := json.Marshal(notices)
		fmt.Fprintf(std.out, `,"skill_notices":%s`, b)
	}
	statusJSONDetails()
}

func statusJSONDetails() {
	c := chooseStore()
	others, _ := otherStores(c)
	edited, _, _ := st.statusFiles()
	ps := st.proposals()
	bs := st.prBranches()
	confirm, _ := confirmFor(c)
	logUsage, _ := usageSwitch()
	details := struct {
		StoreFolder          string   `json:"store_folder"`
		StoreFolderFrom      string   `json:"store_folder_from"`
		Host                 *string  `json:"host"`
		StoreName            string   `json:"store_name"`
		OtherStores          []string `json:"other_stores"`
		Remote               bool     `json:"remote"`
		ConfirmCommands      string   `json:"confirm_commands"`
		UsageLog             string   `json:"usage_log"`
		FilesNotCheckedIn    []string `json:"files_not_checked_in"`
		Proposals            []string `json:"proposals"`
		PRBranches           []string `json:"pr_branches"`
		Worktrees            int      `json:"worktrees"`
		Credential           *string  `json:"credential"`
		UpgradeProposal      *string  `json:"upgrade_proposal"`
		ClaudeEntriesMissing *int     `json:"claude_entries_missing"`
	}{
		StoreFolder:       st.copy,
		StoreFolderFrom:   c.from,
		StoreName:         c.name,
		OtherStores:       make([]string, len(others)),
		Remote:            hasRemote(),
		ConfirmCommands:   "on",
		UsageLog:          "off",
		FilesNotCheckedIn: edited,
		Proposals:         make([]string, len(ps)),
		PRBranches:        make([]string, len(bs)),
		Worktrees:         len(st.worktrees()),
	}
	if st.host != "" {
		details.Host = &st.host
	}
	if credential := st.statusCredential(); credential != "" {
		details.Credential = &credential
	}
	if p := waitingUpgrade(); p != nil {
		details.UpgradeProposal = &p.ID
	}
	if j := judgeClaude(""); j.judged() {
		details.ClaudeEntriesMissing = &j.counted
	}
	if !confirm {
		details.ConfirmCommands = "off"
	}
	if logUsage {
		details.UsageLog = "on"
	}
	if edited == nil {
		details.FilesNotCheckedIn = []string{}
	}
	for i, s := range others {
		details.OtherStores[i] = s.name
	}
	for i, p := range ps {
		details.Proposals[i] = p.id
	}
	for i, b := range bs {
		details.PRBranches[i] = prPrefix + b.id
	}
	b, _ := json.Marshal(details)
	// Append the fields in struct order, reusing the closing brace.
	fmt.Fprintf(std.out, ",%s\n", b[1:])
}

// openReadNamed is openRead for a read that names a topic: a name the store
// does not hold asks the remote once more, inside the window too, and the
// store is read again when that moved the folder.
func openReadNamed(name string) *Store {
	sto := openRead()
	if name == "" || sto.Cat == nil || sto.Cat.resolve(name) != nil {
		return sto
	}
	if refetchFor3() {
		sto = loadStore(workSource())
		sto.mustRead()
	}
	return sto
}

// unreadFolders3 tells a format-3 kind folder that cannot be read (a pages,
// lists, task, asset or store kind's folder, and any folder under it), as the
// records walk tells its own (the Mac-portable suites' note, #29): otherwise
// its files leave every read with nothing said.
func unreadFolders3(s *Settings) []Problem {
	var ps []Problem
	seen := map[string]bool{}
	var walk func(dir string)
	walk = func(dir string) {
		if seen[dir] || s.Unread(dir+"/") {
			return
		}
		seen[dir] = true
		ents, err := src.entries(dir)
		if err != nil {
			ps = append(ps, newProblem(dir, 1, "rec-not-plain", fixed(dir+" cannot be read"), fixed("check its permissions")))
			return
		}
		for _, e := range ents {
			if e.kind == "dir" && !strings.HasPrefix(e.name, ".") {
				walk(dir + "/" + e.name)
			}
		}
	}
	for _, r := range s.Paths {
		if r.Closed || r.Kind == "" || r.Kind == "excluded" || r.Kind == "record" || !strings.HasSuffix(r.Path, "/") {
			continue
		}
		dir := strings.TrimSuffix(r.Path, "/")
		if kind, _ := src.stat(dir); kind == "dir" {
			walk(dir)
		}
	}
	return ps
}

// restoreRemoteRef sets origin/<branch> back to what it held before a fetch
// that is not taken in: no later call builds on what was held back.
func (s *State) restoreRemoteRef(before string) error {
	if before != "" {
		_, err := git("update-ref", s.remoteRef(), before)
		return err
	}
	_, err := git("update-ref", "-d", s.remoteRef())
	return err
}

// writeBase remembers the remote head, by a rename, so that a file left
// read-only is replaced as well.
func (s *State) writeBase(r string) error {
	return atomicfile.Write(s.basePath(), []byte(r+"\n"), 0o644)
}
