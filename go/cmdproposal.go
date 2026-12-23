package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/gob"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// A command proposal keeps the exact launch and the identity of the entry
// that produced it. Claiming the proposal removes it before any child starts.
type commandProposal struct {
	Format      int
	ID          string
	Store, Word string
	Reason      string
	Args        []string
	Launch      launch
	By          string
	Session     string // full Claude Code session ID for the store rules check
	Depth       int
	Made        string
	About       string
	Entry       string
	Files       map[string]string
	VersionKey  string
}

const commandProposalFormat = 2

var reCommandProposalID = regexp.MustCompile(`^c[0-9a-f]{12}$`)

func commandEntryDigest(c *userCommand) [sha256.Size]byte {
	b, _ := json.Marshal(c) // only entry fields and its source, without the snapshot commit
	return sha256.Sum256(append([]byte("v2:"), b...))
}

func (s *State) loadCommandProposal(id string) *commandProposal {
	if !reCommandProposalID.MatchString(id) {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(s.proposalDir(), id))
	if err != nil {
		return nil
	}
	return parseCommandProposal(id, b)
}

func parseCommandProposal(id string, b []byte) *commandProposal {
	var p commandProposal
	if err := gob.NewDecoder(bytes.NewReader(b)).Decode(&p); err != nil || p.ID != id || !reCmdWord.MatchString(p.Word) {
		return nil
	}
	return &p
}

func (p *commandProposal) version() commandVersion {
	return commandVersion{Entry: p.Entry, Files: p.Files}
}

func (p *commandProposal) reasonText() string {
	switch p.Reason {
	case "unconfirmed":
		return "not yet confirmed on this machine"
	case "changed":
		return "changed since it was confirmed on this machine"
	case "ask":
		return "asks for confirmation"
	}
	return ""
}

// describe renders the full details or the text copied into confirm. An empty
// result means the confirmation text cannot fit within its limits.
func (p *commandProposal) describe(detail bool) string {
	v := p.version()
	launchText := p.Launch.describe()
	if detail {
		if files := v.describe(); files != "" {
			return launchText + "\nfiles\n" + files
		}
		return launchText
	}
	withFiles := func(launchText, files string) string {
		if files != "" {
			return launchText + "\nfiles " + files
		}
		return launchText
	}
	fits := func(text string) bool {
		return strings.Count(text, "\n")+1 <= textLines && len(escapeConfirmText(text)) <= textBytes
	}
	files := v.describeFiles(12, ", ")
	if text := withFiles(launchText, files); fits(text) {
		return text
	}

	path := p.Launch.PathUsed
	digest := sha256.Sum256([]byte(path))
	pathText := fmt.Sprintf("sha256:%x, %d entries", digest[:6], len(filepath.SplitList(path)))
	note := "; topictree status " + p.ID + " shows everything"
	compact := func(files string) string {
		path := pathText
		if files != "" {
			path += ", files " + files
		}
		return p.Launch.describeWithPath(path + note)
	}
	if text := compact(files); fits(text) {
		return text
	}
	if len(v.Files) != 0 {
		files = fmt.Sprintf("%d, version %s", len(v.Files), short(p.VersionKey, 12))
		if text := compact(files); fits(text) {
			return text
		}
	}
	return ""
}

// equalCommandProposal is called with the lock held across lookup and save.
func (s *State) equalCommandProposal(p *commandProposal) *commandProposal {
	entries, err := os.ReadDir(s.proposalDir())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		die("cannot read pending command proposals: %v", err)
	}
	for _, entry := range entries {
		other := s.loadCommandProposal(entry.Name())
		if other != nil && other.Format == p.Format && other.Store == p.Store && other.Word == p.Word &&
			slices.Equal(other.Args, p.Args) && reflect.DeepEqual(other.Launch, p.Launch) &&
			other.VersionKey == p.VersionKey && other.Entry == p.Entry && maps.Equal(other.Files, p.Files) {
			return other
		}
	}
	return nil
}

func proposeCommand(c *userCommand, l launch, args []string, v commandVersion, reason string) {
	l.NullStdin = true
	st.setup()
	st.lockOrDie()
	defer st.cleanup()

	p := &commandProposal{
		Format: commandProposalFormat, Store: l.Store, Word: c.Word, Args: args, Launch: l, Reason: reason,
		By: commandProvenance(), Session: os.Getenv(claudeSessionVar), Depth: commandDepth(), Made: st.stamp(),
		About: c.About, Entry: v.Entry, Files: v.Files, VersionKey: v.key(),
	}
	existing := st.equalCommandProposal(p)
	if existing != nil {
		p = existing
	} else {
		for {
			var random [6]byte
			rand.Read(random[:])
			p.ID = "c" + hex.EncodeToString(random[:])
			_, err := os.Lstat(filepath.Join(st.proposalDir(), p.ID))
			if errors.Is(err, os.ErrNotExist) {
				break
			}
			if err != nil {
				die("cannot keep the command proposal: %v", err)
			}
		}
	}
	text := p.describe(false)
	if text == "" {
		die("%s: the launch description is too long to show for confirmation (%d lines or %d bytes maximum)", c.Word, textLines, textBytes)
	}
	if existing == nil {
		if err := st.saveCommandProposal(p); err != nil {
			die("cannot keep the command proposal: %v", err)
		}
	}

	fmt.Fprintf(std.err, "topictree: proposed %s\n", p.ID)
	fmt.Fprintf(std.err, "topictree: %s: %s\n", p.Word, strconv.QuoteToASCII(p.About))
	fmt.Fprintf(std.err, "topictree: %s\n", p.reasonText())
	fmt.Fprintln(std.err, text)
	if c.Source == "repository" { // confirming a local command records nothing
		fmt.Fprintln(std.err, commandConfirmCovers(p.Word, c.Ask))
	}
	fmt.Fprintln(std.err, confirmLine(p.ID, text))
}

// commandConfirmCovers says what confirming a repository command covers, in two
// texts: with and without ask: true in its definition. It is
// printed outside the confirmation text, which keeps its line and byte limits.
func commandConfirmCovers(word string, ask bool) string {
	if ask {
		return "topictree: confirming runs " + word + " with these arguments only; ask: true in its definition proposes every assistant or job call."
	}
	return "topictree: confirming approves this version of " + word + " for any arguments, not only these; to have every assistant or job call proposed, give its definition ask: true."
}

const oldCommandProposal = "command proposal %s uses an old format; ask the assistant to run it again"

func claimCommand(id, text string) *commandProposal {
	st.lockOrDie()
	defer st.cleanup()
	p := st.loadCommandProposal(id)
	if p == nil {
		noProposalHere(id)
	}
	if p.Format != commandProposalFormat {
		die(oldCommandProposal, id)
	}
	if expected := p.describe(false); expected == "" || text != expected {
		die("the text given does not match command proposal %s. Run topictree status %s to see the confirmation command", id, id)
	}
	proposeAgain := fmt.Sprintf("topictree %s", p.Word)
	if p.Store != "" {
		proposeAgain = fmt.Sprintf("%s --store %s", proposeAgain, p.Store)
	}
	if len(p.Args) != 0 {
		proposeAgain = fmt.Sprintf("%s -- %s", proposeAgain, shellWords(p.Args))
	}

	set := loadCommands(true)
	c := set.Cmds[p.Word]
	if c == nil {
		die("the entry for %s changed since command proposal %s. Ask the assistant to run %s again", p.Word, id, proposeAgain)
	}
	l, err := buildLaunchWithPath(c, p.Args, st.copy, p.Launch.PathUsed)
	if err != nil {
		die("cannot rebuild command proposal %s: %v. Ask the assistant to run %s again", id, err, proposeAgain)
	}
	l.Store, l.NullStdin = chooseStore().name, true
	v, err := versionOf(c, l)
	if err != nil {
		die("%s: %v", p.Word, err)
	}
	if v.Entry != p.Entry {
		die("the entry for %s changed since command proposal %s. Ask the assistant to run %s again", p.Word, id, proposeAgain)
	}
	if p.Store != l.Store || !reflect.DeepEqual(l, p.Launch) {
		die("the launch for %s changed since command proposal %s. Ask the assistant to run %s again", p.Word, id, proposeAgain)
	}
	if !maps.Equal(v.Files, p.Files) || v.key() != p.VersionKey {
		die("the files for %s changed since command proposal %s. Ask the assistant to run %s again", p.Word, id, proposeAgain)
	}
	if !launchSetsPath(l) {
		if extra := missingPathEntries(l.PathUsed, os.Getenv("PATH")); len(extra) != 0 {
			die("%s", missingPathText(id, text, extra))
		}
	}
	if err := checkAgentProgram(l, v.Files); err != nil {
		die("%s: %v", p.Word, err)
	}
	if c.Source == "repository" {
		if err := confirmedAdd(l.StoreDir, p.Word, v); err != nil {
			die("cannot record command confirmation: %v", err)
		}
	}
	removeCommandProposal(id)
	return p
}

func confirmCommand(id, text string) int {
	p := claimCommand(id, text)
	code, err := startLaunch(p.Launch, p.Depth+1, p.By, p.Session)
	if err != nil {
		fmt.Fprintf(std.err, "topictree: command proposal %s consumed, did not start: %v\n", id, err)
		return 127
	}
	facts.userExit = true
	return code
}

func removeCommandProposal(id string) {
	if err := os.Remove(filepath.Join(st.proposalDir(), id)); err != nil {
		die("cannot remove command proposal %s: %v", id, err)
	}
}

func discardCommand(id string) {
	st.lockOrDie()
	defer st.cleanup()
	p := st.loadCommandProposal(id)
	if p == nil {
		noProposalHere(id)
	}
	removeCommandProposal(id)
	say("Discarded command proposal %s (%s).", id, p.Word)
}

func commandProposalStatus(id string) {
	p := st.loadCommandProposal(id)
	if p == nil {
		noProposalHere(id)
	}
	say("command proposal %s: %s", id, p.Word)
	say("made %s (%s), by %s", p.Made, st.ago(p.Made), strconv.QuoteToASCII(p.By))
	say("%s", strconv.QuoteToASCII(p.About))
	if reason := p.reasonText(); reason != "" {
		say("%s", reason)
	}
	say("%s", p.describe(true))
	if p.Format != commandProposalFormat {
		say(oldCommandProposal, id)
	} else {
		if covers := statusConfirmCovers(p); covers != "" {
			say("%s", covers)
		}
		say("%s", confirmLine(id, p.describe(false)))
	}
	say("To drop it: topictree discard %s", id)
}

// launchSetsPath tells whether the entry's env sets PATH for the launch.
func launchSetsPath(l launch) bool {
	return slices.ContainsFunc(l.Env, func(e string) bool {
		key, _, _ := strings.Cut(e, "=")
		return commandEnvKey(key) == "PATH"
	})
}

func missingPathText(id, text string, extra []string) string {
	var named []string
	for _, dir := range extra {
		if dir == "" {
			named = append(named, `"" (the current folder)`)
		} else {
			named = append(named, strconv.Quote(dir))
		}
	}
	msg := fmt.Sprintf("command proposal %s was made with PATH entries that are not on this shell's PATH: %s. Check them", id, strings.Join(named, ", "))
	if runtime.GOOS == "windows" || slices.ContainsFunc(extra, func(dir string) bool {
		return strings.ContainsFunc(dir, func(r rune) bool { return !strconv.IsPrint(r) })
	}) {
		return msg + "; to confirm with them, add them to PATH and run the confirm command again"
	}
	return fmt.Sprintf("%s; to confirm with them, run PATH=\"$PATH\":%s %s", msg,
		shellWords([]string{strings.Join(extra, string(filepath.ListSeparator))}), confirmLine(id, text))
}

// missingPathEntries lists the entries of the proposal's PATH that the
// confirming shell's PATH lacks. A confirmation runs with the proposal's PATH,
// so only directories already on the user's own PATH pass unasked; the order
// is not compared. The user's entries count as written and as resolved. A
// recorded entry counts as written, or resolved only through links the user
// cannot change (trustedPathTarget), since the child runs with its text.
func missingPathEntries(recorded, current string) []string {
	have := make(map[string]bool)
	for _, dir := range filepath.SplitList(current) {
		have[pathEntryKey(dir)] = true
		have["exact:"+dir] = true
		if filepath.IsAbs(dir) {
			if resolved, err := filepath.EvalSymlinks(dir); err == nil {
				have[pathEntryKey(resolved)] = true
			}
		}
	}
	var extra []string
	seen := make(map[string]bool)
	for _, dir := range filepath.SplitList(recorded) {
		key := pathEntryKey(dir)
		dotDot := slices.Contains(strings.Split(filepath.ToSlash(dir), "/"), "..")
		if dotDot {
			key = "exact:" + dir // the kernel follows a link before "..": no cleaning
		}
		if have[key] || seen[key] {
			continue
		}
		if filepath.IsAbs(dir) && !dotDot {
			if target, ok := trustedPathTarget(dir); ok && have[pathEntryKey(target)] {
				continue
			}
		}
		seen[key] = true
		extra = append(extra, dir)
	}
	return extra
}

func pathEntryKey(dir string) string {
	if !filepath.IsAbs(dir) {
		return "relative:" + dir // an empty or relative entry matches only itself
	}
	dir = filepath.Clean(dir)
	if runtime.GOOS == "windows" {
		dir = strings.ToLower(dir)
	}
	return dir
}

// statusConfirmCovers gives the sentence a proposed call prints about what
// confirming covers, for a status shown later. The current definition is
// trusted only while its entry digest equals the proposal's; otherwise, for a
// local command, or when the definitions cannot be read, it gives "".
func statusConfirmCovers(p *commandProposal) string {
	c := loadCommands(true).Cmds[p.Word]
	if c == nil || c.Source != "repository" || c.Ask {
		return ""
	}
	if digest := commandEntryDigest(c); hex.EncodeToString(digest[:]) != p.Entry {
		return ""
	}
	return strings.TrimPrefix(commandConfirmCovers(p.Word, false), "topictree: ")
}
