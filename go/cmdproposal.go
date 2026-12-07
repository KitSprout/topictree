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

	fmt.Fprintf(os.Stderr, "topictree: proposed %s\n", p.ID)
	fmt.Fprintf(os.Stderr, "topictree: %s: %s\n", p.Word, strconv.QuoteToASCII(p.About))
	fmt.Fprintf(os.Stderr, "topictree: %s\n", p.reasonText())
	fmt.Fprintln(os.Stderr, text)
	fmt.Fprintln(os.Stderr, confirmLine(p.ID, text))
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
	l, err := buildLaunch(c, p.Args, st.copy)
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
		fmt.Fprintf(os.Stderr, "topictree: command proposal %s consumed, did not start: %v\n", id, err)
		return 127
	}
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
		say("%s", confirmLine(id, p.describe(false)))
	}
	say("To drop it: topictree discard %s", id)
}
