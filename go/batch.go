package main

import (
	"topictree/internal/atomicfile"
	"topictree/internal/filelock"
	"topictree/internal/gitrun"

	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The batch write: several of TopicTree's own writes, one JSON line each on
// stdin, run one after another in a scratch worktree of the store folder,
// each as its own command with its own checks and its own commit there, and
// none pushed. When every write passes, the store folder's branch moves to
// the scratch's head under the store folder's lock (a fast-forward that keeps
// each write's commit) and one push follows; a write that is refused lands
// nothing. --dry-run runs the same and lands nothing.

// batchWrite is one line of a batch: the command's arguments and its text.
type batchWrite struct {
	line int
	args []string
	text string
}

// batchHolds says whether a batch takes this command: TopicTree's own writes
// that go straight in or become a proposal. The allowlist excludes
// user-defined commands, check-in, confirm, sync, resolve and setup.
func batchHolds(args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "add", "entry", "update", "checkbox", "fix", "refile", "anchor":
		return true
	case "topic":
		return len(args) > 1 && (args[1] == "add" || args[1] == "update" || args[1] == "rename" || args[1] == "merge")
	}
	return false
}

const batchHeld = "add, entry, update, checkbox, fix, refile, topic add|update|rename|merge and anchor"

// batchScratch says whether a folder is a batch's scratch worktree: a linked
// worktree of a store folder that lies in that folder's git folder, under
// topictree/batch/.
func batchScratch(dir string) bool {
	common, err := git("-C", dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil || common == "" || strings.HasPrefix(common, "--") {
		return false
	}
	return realPath(filepath.Dir(dir)) == realPath(filepath.Join(filepath.FromSlash(common), "topictree", "batch"))
}

// headRef is the ref a write's commit moves: the configured branch, or in a
// batch's scratch worktree its detached HEAD.
func (s *State) headRef() string {
	if s.scratch {
		return "HEAD"
	}
	return "refs/heads/" + s.branch
}

// readBatch reads the writes from stdin: one JSON object per line, its
// "args" the command's arguments and its "text" what the command reads on
// stdin; blank lines are skipped. Any line that is not such a write refuses
// the batch before anything runs.
func readBatch() []batchWrite {
	if stdinNow() != stdinReads {
		die("pass the writes on stdin, one JSON line each, such as {\"args\": [\"entry\", \"<page id>\"], \"text\": \"<its text>\"}. Nothing written.")
	}
	b, _ := io.ReadAll(os.Stdin)
	var ws []batchWrite
	for i, l := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
		if strings.TrimSpace(l) == "" {
			continue
		}
		n := i + 1
		var w struct {
			Args *[]string `json:"args"`
			Text *string   `json:"text"`
		}
		dec := json.NewDecoder(strings.NewReader(l))
		dec.DisallowUnknownFields()
		err := dec.Decode(&w)
		if err == nil {
			if _, e := dec.Token(); e != io.EOF {
				err = errors.New("more follows the object on the line")
			}
		}
		if err != nil {
			die("batch: line %d is not valid JSON for a write (%s): each line is one object, {\"args\": [<the command and its arguments>], \"text\": <its text, if any>}. Nothing written.", n, strings.TrimPrefix(err.Error(), "json: "))
		}
		if w.Args == nil || len(*w.Args) == 0 {
			die("batch: line %d names no command: \"args\" holds the command and its arguments, such as [\"entry\", \"<page id>\"]. Nothing written.", n)
		}
		if !batchHolds(*w.Args) {
			die("batch: line %d runs topictree %s, which a batch does not hold: a batch holds %s. Nothing written.", n, shellWords(*w.Args), batchHeld)
		}
		if storeOptIn(*w.Args) {
			die("batch: line %d gives --store; a batch writes in one store, so --store goes to topictree batch itself. Nothing written.", n)
		}
		x := batchWrite{line: n, args: *w.Args}
		if w.Text != nil {
			x.text = *w.Text
		}
		ws = append(ws, x)
	}
	if len(ws) == 0 {
		die("batch: no writes on stdin: one JSON line each, such as {\"args\": [\"entry\", \"<page id>\"], \"text\": \"<its text>\"}. Nothing written.")
	}
	return ws
}

// batchDir is where the scratch worktrees lie: in the store folder's git
// folder, which no session edits and git status does not show.
func (s *State) batchDir() string { return s.tt("batch") }

// sweepScratches removes the scratch worktrees no running batch holds: what
// a batch that was killed left.
func (s *State) sweepScratches() {
	ents, err := os.ReadDir(s.batchDir())
	if err != nil {
		return
	}
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(s.batchDir(), e.Name())
		un, err := filelock.FileGone(dir+".lock", 0)
		if err != nil {
			continue // a batch at work holds it
		}
		dropScratch(dir)
		un()
	}
}

// dropScratch removes a scratch worktree and git's record of it.
func dropScratch(dir string) {
	if _, err := git("worktree", "remove", "--force", "--force", dir); err != nil {
		_ = os.RemoveAll(dir)
		_, _ = git("worktree", "prune")
	}
}

// cmdBatch is topictree batch [--dry-run].
func cmdBatch(args []string) {
	dry := false
	for _, a := range args {
		if a != "--dry-run" || dry {
			die("usage: topictree batch [--dry-run], the writes on stdin, one JSON line each")
		}
		dry = true
	}
	ws := readBatch()
	st.needHost()
	if !gitrun.AtLeast(2, 36) {
		_, _, v := gitrun.Version()
		die("a batch needs git 2.36 or later; this machine's git is %s. Nothing written.", v)
	}
	if !dry {
		// The batch starts from the store folder as a write would: the lock,
		// the repair of an interrupted call, what the remote holds taken in.
		st.prepareWrite()
	}
	start, err := git("rev-parse", "HEAD")
	if err != nil {
		die("the store folder has no commit yet. Nothing written.")
	}
	st.cleanup() // the lock is taken again to land the writes
	if err := os.MkdirAll(st.batchDir(), 0o755); err != nil {
		die("cannot write in the store folder's git folder: %v. Nothing written.", err)
	}
	st.sweepScratches()
	name := fmt.Sprintf("%d-%x", os.Getpid(), time.Now().UnixNano()&0xffffff)
	dir := filepath.Join(st.batchDir(), name)
	un, err := filelock.FileGone(dir+".lock", 0)
	if err != nil {
		die("cannot take the lock of the batch's scratch worktree: %v. Nothing written.", err)
	}
	defer un()
	if _, errOut, err := gitCmd(0, nil, "worktree", "add", "--detach", "--no-checkout", "-q", dir, start); err != nil {
		die("cannot make the batch's scratch worktree: %s. Nothing written.", gitrun.FirstLine(errOut, err))
	}
	defer dropScratch(dir)
	if _, errOut, err := gitCmd(0, nil, "-C", dir, "reset", "-q", "--hard"); err != nil {
		die("cannot fill the batch's scratch worktree: %s. Nothing written.", gitrun.FirstLine(errOut, err))
	}
	self, err := os.Executable()
	if err != nil {
		die("cannot find this topictree's own program: %v. Nothing written.", err)
	}
	for _, w := range ws {
		say("line %d, topictree %s:", w.line, shellWords(w.args))
		out, errOut, code := runInScratch(self, dir, w)
		io.WriteString(std.out, out)
		if code == 0 {
			io.WriteString(std.err, errOut) // what the write warned of
		} else {
			why := strings.TrimSpace(errOut)
			lines := strings.Split(why, "\n")
			for i, l := range lines {
				lines[i] = strings.TrimPrefix(l, "topictree: ")
			}
			why = strings.Join(lines, "\n")
			if code != 1 {
				why = strings.TrimSpace(why + fmt.Sprintf("\n(it ended with exit %d)", code))
			}
			die("batch: line %d (topictree %s) was refused, and no write of the batch is written: %s", w.line, shellWords(w.args), why)
		}
	}
	head, err := git("-C", dir, "rev-parse", "HEAD")
	if err != nil {
		die("cannot read the batch's scratch worktree: %v. Nothing written.", err)
	}
	n := countRange(start, head)
	writes := countOf(len(ws), "write")
	if dry {
		if n == 0 {
			say("batch --dry-run: %s, none of which changes anything; nothing is written.", writes)
			return
		}
		say("batch --dry-run: %s would land as %s; nothing is written. The files the batch changes:", writes, countOf(n, "commit"))
		if out, err := git("diff", "--name-status", "--no-renames", start, head); err == nil {
			for _, l := range strings.Split(out, "\n") {
				if s, p, ok := strings.Cut(l, "\t"); ok {
					say("  %s %s", s, p)
				}
			}
		}
		return
	}
	if n == 0 {
		say("batch: %s, none of which changes anything; nothing is written.", writes)
		return
	}
	st.land(start, head)
	st.finish(fmt.Sprintf("batch: %s landed as %s", writes, countOf(n, "commit")))
}

// storeOptIn says whether a write's arguments give --store, before a --
// that ends the options.
func storeOptIn(args []string) bool {
	for _, a := range args[1:] {
		if a == "--" {
			return false
		}
		if a == storeOpt || strings.HasPrefix(a, storeOpt+"=") {
			return true
		}
	}
	return false
}

// runInScratch runs one write as its own topictree call in the scratch
// worktree, its text on stdin, and gives what it printed and its exit status.
func runInScratch(self, dir string, w batchWrite) (string, string, int) {
	args := w.args
	if name := chooseStore().name; name != "" {
		// the scratch is the store's: what the write prints names the store
		args = append([]string{args[0], storeOpt, name}, args[1:]...)
	}
	cmd := exec.Command(self, args...)
	env := []string{storeDirEnv + "=" + dir}
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, storeDirEnv+"=") {
			env = append(env, kv)
		}
	}
	cmd.Env = internalEnv(env)
	if startDir != "" {
		cmd.Dir = startDir
	}
	cmd.Stdin = strings.NewReader(w.text)
	var o, e bytes.Buffer
	cmd.Stdout, cmd.Stderr = &o, &e
	err := cmd.Run()
	code := 0
	if err != nil {
		var x *exec.ExitError
		if !errors.As(err, &x) {
			return o.String(), "it could not be run: " + err.Error(), 1
		}
		code = x.ExitCode()
	}
	return o.String(), e.String(), code
}

// land moves the store folder's branch from start to the scratch's head
// under the lock: the branch still at start, the files the writes change
// holding no uncommitted change, the index taking them, the branch moved in
// one compare-and-swap, then the files placed as a write places its own
// (the mark lets a later call finish placing them).
func (s *State) land(start, head string) {
	s.lockOrDie()
	s.recover(true)
	if now, _ := git("rev-parse", "HEAD"); now != start {
		die("batch: the store folder's branch moved while the batch ran (another write was made), so no write of the batch is written; run the batch again.")
	}
	out, err := git("diff-tree", "-r", "-z", "--no-renames", "--no-commit-id", start, head)
	if err != nil {
		die("batch: cannot read what the writes change: %v. Nothing written.", err)
	}
	blobs, modes := map[string]string{}, map[string]string{}
	f := strings.Split(out, "\x00")
	for i := 0; i+1 < len(f); i += 2 {
		meta := strings.Fields(strings.TrimPrefix(f[i], ":"))
		if len(meta) < 5 {
			continue
		}
		p := f[i+1]
		if meta[4] == "D" {
			blobs[p] = ""
		} else {
			blobs[p], modes[p] = meta[3], meta[1]
		}
	}
	var paths []string
	for p := range blobs {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		if err := plainFile(p); err != nil {
			die("batch: %v. No write of the batch is written.", err)
		}
		if ch, _ := git("status", "--porcelain", "--untracked-files=all", "--", p); strings.TrimSpace(ch) != "" {
			if why := s.waitsAdvice(p); why != "" {
				die("batch: %s. No write of the batch is written.", why)
			}
			die("batch: %s holds a change that is not committed, and the batch would write over it: check it in first (topictree checkin %s), then run the batch again. No write of the batch is written.", p, shellWords([]string{p}))
		}
	}
	mode := func(p string) string {
		if modes[p] != "" {
			return modes[p]
		}
		return "100644"
	}
	held, err := holdIndex3(filepath.Join(s.gitDir, "index"))
	if err != nil {
		die("batch: %v. No write of the batch is written.", err)
	}
	defer held.release()
	if err := indexHolds3(start, blobs, mode, held.work); err != nil {
		die("batch: %v. No write of the batch is written.", err)
	}
	if err := held.prepare(paths, blobs, mode); err != nil {
		die("batch: %v. No write of the batch is written.", err)
	}
	var mark strings.Builder
	mark.WriteString("confirmed\t\n")
	for _, p := range paths {
		stood := "-"
		if b, err := git("rev-parse", "-q", "--verify", start+":"+p); err == nil && b != "" {
			stood = b
		}
		mark.WriteString(p + "\t" + stood + "\n")
	}
	if err := atomicfile.Write(s.tt("files"), []byte(mark.String()), 0o644); err != nil {
		die("batch: cannot write in the store folder's git folder: %v. No write of the batch is written.", err)
	}
	if _, err := git("update-ref", "-m", "topictree batch: "+strconv.Itoa(countRange(start, head))+" commits", s.headRef(), head, start); err != nil {
		_ = os.Remove(s.tt("files"))
		die("batch: the store folder's branch moved meanwhile (another writer committed), so no write of the batch is written; run the batch again.")
	}
	held.install(paths)
	s.placeFiles()
}
