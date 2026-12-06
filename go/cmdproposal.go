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
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
)

// A command proposal keeps the exact launch and the identity of the entry
// that produced it. Claiming the proposal removes it before any child starts.
type commandProposal struct {
	ID          string
	Store, Word string
	Args        []string
	Launch      launch
	By          string
	Session     string // full Claude Code session ID for the store rules check
	Depth       int
	Made        string
	About       string
	EntryDigest [sha256.Size]byte
}

var reCommandProposalID = regexp.MustCompile(`^c[0-9a-f]{12}$`)

func commandEntryDigest(c *userCommand) [sha256.Size]byte {
	entry := *c
	entry.Commit = ""           // an unrelated commit leaves the entry the same
	b, _ := json.Marshal(entry) // the definition contains only JSON-compatible fields
	return sha256.Sum256(b)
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

func proposeCommand(c *userCommand, l launch, args []string) string {
	l.NullStdin = true
	text := l.describe()
	if strings.Count(text, "\n")+1 > textLines || len(escapeConfirmText(text)) > textBytes {
		die("%s: the launch description is too long to show in full for confirmation (%d lines or %d bytes maximum)", c.Word, textLines, textBytes)
	}
	st.setup()
	st.lockOrDie()
	defer st.cleanup()

	p := commandProposal{
		Store: l.Store, Word: c.Word, Args: args, Launch: l,
		By: commandProvenance(), Session: os.Getenv(claudeSessionVar), Depth: commandDepth(), Made: st.stamp(),
		About: c.About, EntryDigest: commandEntryDigest(c),
	}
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
	if err := st.saveCommandProposal(&p); err != nil {
		die("cannot keep the command proposal: %v", err)
	}

	fmt.Fprintf(os.Stderr, "topictree: proposed %s\n", p.ID)
	fmt.Fprintf(os.Stderr, "topictree: %s: %s\n", p.Word, strconv.QuoteToASCII(p.About))
	fmt.Fprintln(os.Stderr, text)
	fmt.Fprintln(os.Stderr, confirmLine(p.ID, text))
	return p.ID
}

func claimCommand(id, text string) *commandProposal {
	st.lockOrDie()
	defer st.cleanup()
	p := st.loadCommandProposal(id)
	if p == nil {
		noProposalHere(id)
	}
	if text != p.Launch.describe() {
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
	if c == nil || !c.Ask || commandEntryDigest(c) != p.EntryDigest {
		die("the entry for %s changed since command proposal %s. Ask the assistant to run %s again", p.Word, id, proposeAgain)
	}
	l, err := buildLaunch(c, p.Args, st.copy)
	if err != nil {
		die("cannot rebuild command proposal %s: %v. Ask the assistant to run %s again", id, err, proposeAgain)
	}
	l.Store, l.NullStdin = chooseStore().name, true
	if p.Store != l.Store || !reflect.DeepEqual(l, p.Launch) {
		die("the launch for %s changed since command proposal %s. Ask the assistant to run %s again", p.Word, id, proposeAgain)
	}
	if err := checkAgentProgram(c, l.StoreDir, l.Program); err != nil {
		die("%s: %v", p.Word, err)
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
	text := p.Launch.describe()
	say("%s", text)
	say("%s", confirmLine(id, text))
	say("To drop it: topictree discard %s", id)
}
