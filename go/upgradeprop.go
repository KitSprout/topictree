package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
	"topictree/internal/atomicfile"
	"topictree/internal/filelock"
	"topictree/internal/userconf"
	"unicode"
)

// Upgrade proposals. An upgrade that needs the user's confirmation (an
// assistant's or a job's) is kept on the machine, not in a store: in the
// proposals folder of TopicTree's config folder, so that confirm, discard and
// status <id> find it before they choose a store, on a machine with several
// stores and no primary or with none. One waits at a time: keeping one removes
// any other. It holds the versions and the checksum the release was checked
// against, never where to download it from: that is built into the program.
// Claude Code's editing tools are denied the folder (rules.go); a file that is
// a link, has a second name, is larger than a proposal or does not read as one
// whole is no proposal. One is kept, and confirmed and dropped, under
// upgrade.lock (upgrade.go), as an upgrade runs.

// upgradeProposal is a kept upgrade.
type upgradeProposal struct {
	ID, Made, From, To, SHA256, Session, Job string
	Explicit, Backup, Force                  bool // --version, --backup and --force were given
}

var (
	reUpgradeID      = regexp.MustCompile("^u[0-9a-f]{12}$")
	reUpgradeVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
	reUpgradeSum     = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// upgradeFromProposal runs a confirmed upgrade proposal once its text and
// versions are checked, with upgrade.lock held: it runs the before-upgrade
// checks again, downloads exactly the pinned version and checks it against
// the pinned checksum. A checksum the release no longer gives drops the
// proposal; a check that stops the upgrade keeps it; the program replaced,
// it is dropped. A test stands in for it.
var upgradeFromProposal = func(p *upgradeProposal) int {
	return upgradeRun{to: p.To, sum: p.SHA256, explicit: p.Explicit, force: p.Force, backup: p.Backup, proposal: p.ID}.run()
}

// upgradeProposalDir is the folder the upgrade proposal is kept in, "" when
// the machine has no config folder.
func upgradeProposalDir() string {
	d := userconf.Dir()
	if d == "" {
		return ""
	}
	return filepath.Join(d, "proposals")
}

// ownFolder says whether dir is a folder itself, not a link to one.
func ownFolder(dir string) error {
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return fmt.Errorf("%s is not a folder of its own (a link?); move it aside", dir)
	}
	return nil
}

// upgradeLine is one line of a proposal file; a value holds no line break.
func upgradeLine(b *strings.Builder, key, value string) error {
	if strings.ContainsAny(value, "\r\n") {
		return fmt.Errorf("the proposal's %s holds a line break", key)
	}
	b.WriteString(key + " " + value + "\n")
	return nil
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// saveUpgradeProposal keeps p, giving it an id and the time it was made
// when it has none, and removes every other upgrade proposal.
func saveUpgradeProposal(p *upgradeProposal) error {
	dir := upgradeProposalDir()
	if dir == "" {
		return errors.New("this machine has no config folder")
	}
	if p.Made == "" {
		p.Made = time.Now().Format(upgradeMadeLayout)
	}
	if err := upgradeProposalProblem(p); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	if err := ownFolder(dir); err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(dir, 0o700); err != nil {
			return err
		}
	}
	if p.ID == "" {
		var r [6]byte
		if _, err := rand.Read(r[:]); err != nil {
			return err
		}
		p.ID = "u" + hex.EncodeToString(r[:])
	}
	if !reUpgradeID.MatchString(p.ID) {
		return fmt.Errorf("%q is not an upgrade proposal's id", p.ID)
	}
	var b strings.Builder
	for _, kv := range [][2]string{
		{"made", p.Made}, {"from", p.From}, {"to", p.To}, {"sha256", p.SHA256},
		{"explicit", yesNo(p.Explicit)}, {"backup", yesNo(p.Backup)}, {"force", yesNo(p.Force)},
		{"session", p.Session}, {"job", p.Job},
	} {
		if kv[1] == "" {
			continue
		}
		if err := upgradeLine(&b, kv[0], kv[1]); err != nil {
			return err
		}
	}
	if err := atomicfile.Write(filepath.Join(dir, p.ID), []byte(b.String()), 0o600); err != nil {
		return err
	}
	facts.proposal = true
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if reUpgradeID.MatchString(e.Name()) && e.Name() != p.ID {
			if err := os.Remove(filepath.Join(dir, e.Name())); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}

// upgradeMadeLayout is how a proposal says when it was made: the machine's
// local time.
const upgradeMadeLayout = "2006-01-02T15:04:05"

// maxUpgradeProposal is the most a proposal file holds; a larger one is none.
const maxUpgradeProposal = 4096

// upgradeProposalProblem says why p cannot be a proposal, nil when it can:
// two versions X.Y.Z, a SHA-256 checksum, the time it was made, a job's name
// that is a name, a session without control characters.
func upgradeProposalProblem(p *upgradeProposal) error {
	if !reUpgradeVersion.MatchString(p.From) || !reUpgradeVersion.MatchString(p.To) || !reUpgradeSum.MatchString(p.SHA256) {
		return fmt.Errorf("an upgrade proposal needs two versions X.Y.Z and a SHA-256 checksum (got %q, %q, %q)", p.From, p.To, p.SHA256)
	}
	if _, ok := parseVersion(p.From); !ok {
		return fmt.Errorf("%q is not a version", p.From)
	}
	if _, ok := parseVersion(p.To); !ok {
		return fmt.Errorf("%q is not a version", p.To)
	}
	if _, err := time.ParseInLocation(upgradeMadeLayout, p.Made, time.Local); err != nil {
		return fmt.Errorf("an upgrade proposal's time %q is not in the form %s", p.Made, upgradeMadeLayout)
	}
	if p.Job != "" && !reSlug.MatchString(p.Job) {
		return fmt.Errorf("an upgrade proposal's job %q is not a job's name", p.Job)
	}
	if strings.ContainsFunc(p.Session, unicode.IsControl) {
		return fmt.Errorf("an upgrade proposal's session %q holds a control character", p.Session)
	}
	return nil
}

// loadUpgradeProposal reads the upgrade proposal id, nil when there is none
// or the file is not one: a link, a file with a second name, a folder that is
// a link, or a version, checksum or flag that does not read.
func loadUpgradeProposal(id string) *upgradeProposal {
	p, _ := readUpgradeProposal(id)
	return p
}

func readUpgradeProposal(id string) (*upgradeProposal, error) {
	dir := upgradeProposalDir()
	if dir == "" || !reUpgradeID.MatchString(id) {
		return nil, nil
	}
	if err := ownFolder(dir); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, id)
	named, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !named.Mode().IsRegular() || filelock.HardLinked(path, named) {
		return nil, fmt.Errorf("cannot read upgrade proposal %s as an independent regular file", id)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if opened, err := f.Stat(); err != nil || !os.SameFile(named, opened) {
		return nil, fmt.Errorf("cannot verify upgrade proposal %s after opening it", id)
	}
	// read whole or not at all: a file cut short could read as another
	// proposal ("to 0.14.10" as 0.14.1)
	data, err := io.ReadAll(io.LimitReader(f, maxUpgradeProposal+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxUpgradeProposal {
		return nil, fmt.Errorf("upgrade proposal %s exceeds the read limit", id)
	}
	return parseUpgradeProposal(id, data)
}

func parseUpgradeProposal(id string, data []byte) (*upgradeProposal, error) {
	invalid := fmt.Errorf("cannot read upgrade proposal %s", id)
	p := &upgradeProposal{ID: id}
	flags := map[string]*bool{"explicit": &p.Explicit, "backup": &p.Backup, "force": &p.Force}
	seen := map[string]bool{}
	for _, l := range strings.Split(string(data), "\n") {
		if l == "" {
			continue
		}
		k, v, _ := strings.Cut(l, " ")
		if seen[k] {
			return nil, invalid
		}
		seen[k] = true
		switch k {
		case "made":
			p.Made = v
		case "from":
			p.From = v
		case "to":
			p.To = v
		case "sha256":
			p.SHA256 = v
		case "session":
			p.Session = v
		case "job":
			p.Job = v
		case "explicit", "backup", "force":
			switch v {
			case "yes":
				*flags[k] = true
			case "no":
			default:
				return nil, invalid
			}
		default:
			return nil, invalid // a key no proposal holds
		}
	}
	if upgradeProposalProblem(p) != nil {
		return nil, invalid
	}
	return p, nil
}

// waitingUpgrade is the upgrade proposal waiting on this machine, nil when
// none does. Should two have been kept at once, the newer one.
func waitingUpgrade() *upgradeProposal {
	p, _ := readWaitingUpgrade()
	return p
}

func readWaitingUpgrade() (*upgradeProposal, error) {
	dir := upgradeProposalDir()
	if dir == "" {
		return nil, nil
	}
	if err := ownFolder(dir); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	ents, err := os.ReadDir(dir)
	var ps []*upgradeProposal
	for _, e := range ents {
		p, readErr := readUpgradeProposal(e.Name())
		if p != nil {
			ps = append(ps, p)
		}
		if err == nil && readErr != nil && !os.IsNotExist(readErr) {
			err = readErr
		}
	}
	if len(ps) == 0 {
		return nil, err
	}
	sort.Slice(ps, func(i, j int) bool {
		if ps[i].Made != ps[j].Made {
			return ps[i].Made > ps[j].Made
		}
		return ps[i].ID < ps[j].ID
	})
	return ps[0], err
}

// text is the proposal's confirmation text. A downgrade always makes a
// backup first, and says so.
func (p *upgradeProposal) text() string {
	t := "upgrade topictree from " + p.From + " to " + p.To
	down := versionLess(p.To, p.From)
	switch {
	case p.To == p.From:
		t = "reinstall topictree " + p.To
	case down:
		t = "downgrade topictree from " + p.From + " to " + p.To
	}
	if p.Backup || down {
		t += ", making a backup first"
	}
	if p.Force {
		t += ", past the before-upgrade checks"
	}
	return t
}

// confirmLine is the command that confirms the proposal. It names no store:
// the proposal is the machine's.
func (p *upgradeProposal) confirmLine() string {
	return "topictree confirm " + p.ID + " '" + escapeConfirmText(p.text()) + "'"
}

// stale says why the proposal can no longer be made by this program, "" when
// it can: it was made by another version, or it is for a version at or below
// this one and did not name its version, or its version is older than the
// oldest one upgrade goes back to (the file was edited after it was kept).
func (p *upgradeProposal) stale() string {
	if versionLess(p.To, oldestRollback) {
		return fmt.Sprintf("topictree %s is older than %s, the oldest version topictree upgrade goes back to.", p.To, oldestRollback)
	}
	if p.From != version {
		return fmt.Sprintf("it was made by topictree %s, and this is topictree %s.", p.From, version)
	}
	if !p.Explicit && !versionLess(version, p.To) {
		return fmt.Sprintf("topictree %s is at or past %s.", version, p.To)
	}
	return ""
}

// madeLine says when the proposal was made, and by which job: as status
// <id> says it, or within the line that lists it.
func (p *upgradeProposal) madeLine(listed bool) string {
	ago := agoAt(p.Made, time.Local, time.Now())
	l := "made " + p.Made + " (" + ago + ")"
	if listed {
		l = "made " + p.Made + ", " + ago
	}
	if p.Job != "" {
		l += ", by the job " + p.Job
	}
	return l
}

const noUpgradeProposal = "no upgrade proposal %s waits on this machine; topictree status lists the one that does. Nothing written."

func mustUpgradeProposal(id string) *upgradeProposal {
	p := loadUpgradeProposal(id)
	if p == nil {
		die(noUpgradeProposal, id)
	}
	return p
}

func dropUpgradeProposal(id string) {
	if dir := upgradeProposalDir(); dir != "" && reUpgradeID.MatchString(id) {
		_ = os.Remove(filepath.Join(dir, id))
	}
}

// confirmUpgrade is topictree confirm <u…> '<text>', under upgrade.lock: the
// text must be the proposal's, the proposal must have been made by this
// version, and its version must be newer than this one unless it was named;
// then the upgrade runs. A proposal that can no longer be made is dropped,
// saying why.
func confirmUpgrade(id, text string) int {
	unlock := lockUpgrade()
	defer unlock()
	p := mustUpgradeProposal(id)
	if text != p.text() {
		die("the text given is not this proposal's text, so nothing is confirmed. Show the user the upgrade (topictree status %s prints it) and run exactly:\n%s\nNothing written.", p.ID, p.confirmLine())
	}
	if why := p.stale(); why != "" {
		dropUpgradeProposal(p.ID)
		panic(exitErr{code: 1, msg: fmt.Sprintf("proposal %s can no longer be made: %s It is dropped; the program is unchanged.", p.ID, why), kind: kindDropped})
	}
	return upgradeFromProposal(p)
}

// discardUpgrade is topictree discard <u…>.
func discardUpgrade(id string) {
	p := mustUpgradeProposal(id)
	dropUpgradeProposal(p.ID)
	say("Discarded upgrade proposal %s (%s); nothing was changed.", p.ID, p.text())
}

// upgradeProposalStatus is topictree status <u…>: the proposal, with the
// command that confirms it. Read-only.
func upgradeProposalStatus(id string) {
	p := mustUpgradeProposal(id)
	say("upgrade proposal %s: %s", p.ID, p.text())
	say("%s", p.madeLine(false))
	say("It pins topictree %s with the checksum %s: confirming downloads that version again and checks it against this checksum.", p.To, p.SHA256)
	if why := p.stale(); why != "" {
		say("It can no longer be made: %s topictree confirm drops it when it is run; topictree discard %s drops it now.", why, p.ID)
		panic(exitErr{code: 1, msg: ""})
	}
	say("To confirm it, once the user agrees, run this command alone and exactly as it stands:")
	say("%s", p.confirmLine())
	say("To drop it: topictree discard %s", p.ID)
}

// upgradeWaitingNote shows the upgrade proposal before a store is selected.
func upgradeWaitingNote(report *statusReport) {
	p, err := readWaitingUpgrade()
	if err != nil {
		report.statusLine(statusWaiting, groupConfirm, "upgrade proposal waiting: unknown")
	}
	if p != nil {
		if why := p.stale(); why != "" {
			// The drop command is an argument, not part of the format: the
			// proposal is the machine's, so no --store belongs in it.
			report.statusLine(statusWaiting, groupConfirm, "upgrade proposal waiting: %s (%s, %s); it can no longer be made: %s %s drops it.", p.ID, p.text(), p.madeLine(true), why, "topictree discard "+p.ID)
			return
		}
		report.statusLine(statusWaiting, groupConfirm, "upgrade proposal waiting: %s (%s, %s); topictree status %s shows it", p.ID, p.text(), p.madeLine(true), p.ID)
	}
}
