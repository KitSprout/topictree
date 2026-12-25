package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"topictree/internal/filelock"
	"topictree/internal/upgrade"
	"topictree/internal/userconf"
)

// topictree upgrade replaces this program with a release: it finds the
// version, reads the release's SHA256SUMS, downloads the file for this
// system and checks it against them, writes it whole beside the program,
// runs it to see that it is the version asked for, and only then moves it
// over the program file in one step. Nothing is changed before that step: a
// run cut short leaves the old program, and a staged file the next run
// removes. The network is used only when upgrade is run.
//
// A call from an assistant's shell or a job does not replace the program: it
// keeps an upgrade proposal (upgradeprop.go), which the user's confirm runs.

// Set only by the files built with the upgradetest tag: the program file
// replaced instead of this one, whether the finishing run is skipped, and
// the swap, which a test can make fail.
var (
	upgradeTargetHook   func() string
	upgradeNoFinishHook func() bool
	upgradeSwapHook     func(staged, target string) (aside string, err error)
)

const (
	upgradeUsage = "topictree upgrade [--check] [--version <X.Y.Z>] [--force] [--backup]"
	installerCmd = "curl -fsSL https://kitsprout.github.io/topictree/install.sh | sh"
	// stagedRunWait is how long the downloaded program has to say its version.
	stagedRunWait = 30 * time.Second
	// oldestRollback is the oldest version upgrade --version goes back to: the
	// config file and the skills were checked against 0.13 and later only.
	oldestRollback = "0.13.0"
	// sectionedFrom is the first version that reads the sectioned config file
	// and finishes an upgrade itself (upgrade --finish).
	sectionedFrom = "0.14.0"
)

func cmdUpgrade(args []string) int {
	if len(args) > 0 && args[0] == "--finish" {
		// the finishing run, which the upgrade that replaced the program
		// starts; not for people, and it never takes upgrade.lock, which
		// that upgrade holds. It is started as exactly "upgrade --finish":
		// a --store before it, which is taken out before this point, would
		// spell a call the permission entry for --finish does not match
		if len(args) != 1 || callStore.given {
			panic(exitErr{code: finishRefused, kind: kindUsage, msg: "--finish takes no other option. Nothing done."})
		}
		if commandDepth() > 0 {
			panic(exitErr{code: finishRefused, kind: kindRefused, msg: "upgrade --finish is unavailable inside a user-defined command. Nothing done."})
		}
		return cmdFinish()
	}
	var check, force, backup, explicit bool
	var want string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; a {
		case "--check":
			check = true
		case "--force":
			force = true
		case "--backup":
			backup = true
		case "--version":
			if i+1 >= len(args) || explicit {
				dieKind(kindUsage, "--version takes one version, X.Y.Z or vX.Y.Z; usage: %s", upgradeUsage)
			}
			i++
			v := strings.TrimPrefix(args[i], "v")
			if _, ok := parseVersion(v); !ok || !reUpgradeVersion.MatchString(v) {
				dieKind(kindUsage, "--version takes a version X.Y.Z or vX.Y.Z, not '%s'. Nothing written.", escapeDisplay(args[i]))
			}
			want, explicit = v, true
		default:
			dieKind(kindUsage, "unknown option '%s'; usage: %s", escapeDisplay(a), upgradeUsage)
		}
	}
	if check {
		if force || backup || explicit {
			dieKind(kindUsage, "--check takes no other option; usage: %s", upgradeUsage)
		}
		return upgradeCheck()
	}
	if explicit && versionLess(want, oldestRollback) {
		die("topictree %s is older than %s, the oldest version topictree upgrade goes back to. The installer installs any release: %s -s -- --version v%s. Nothing written.", want, oldestRollback, installerCmd, want)
	}
	if commandDepth() > 0 {
		die("upgrade is unavailable inside a user-defined command. Run it directly. Nothing written.")
	}
	unlock := lockUpgrade()
	defer unlock()
	if agentShell() || os.Getenv("TOPICTREE_JOB") != "" {
		return proposeUpgrade(want, explicit, force, backup)
	}
	return runUpgrade(want, "", explicit, force, backup)
}

func upgradeRelease() *upgrade.Release { return upgrade.New("topictree/" + version) }

// upgradeCheck is upgrade --check: it says whether a newer release is out,
// and writes nothing.
func upgradeCheck() int {
	rel := upgradeRelease()
	latest, err := rel.Latest(context.Background())
	if err != nil {
		die("cannot find the latest release at %s: %v. Nothing written.", rel.Base, err)
	}
	switch {
	case versionLess(version, latest):
		say("topictree %s is out (this is %s); topictree upgrade installs it", latest, version)
	case versionLess(latest, version):
		say("topictree %s is newer than the latest release, %s", version, latest)
	default:
		say("topictree %s is the latest", version)
	}
	return 0
}

// lockUpgrade takes upgrade.lock in the config folder, or refuses at once:
// one upgrade at a time on a machine, and a proposal is kept, confirmed and
// dropped under it.
func lockUpgrade() func() {
	d := userconf.Dir()
	if d == "" {
		die("the system names no user config folder (HOME, or on Windows %%AppData%%, is not set), where upgrade keeps its lock. Nothing written.")
	}
	lock := filepath.Join(d, "upgrade.lock")
	unlock, err := filelock.BesideWait(lock, 0)
	if errors.Is(err, filelock.ErrLocked) {
		die("another topictree upgrade is running on this machine (it holds %s); wait for it to end, then run this again. Nothing written.", lock)
	}
	if err != nil {
		die("cannot take the upgrade lock %s: %v. Nothing written.", lock, err)
	}
	return unlock
}

// upgradeCommand is the call as it was typed, without --force: a text that
// says to run it again names the version and the backup asked for.
func upgradeCommand(to string, explicit, backup bool) string {
	c := "topictree upgrade"
	if explicit {
		c += " --version " + to
	}
	if backup {
		c += " --backup"
	}
	return c
}

// proposeUpgrade keeps an assistant's or a job's upgrade as a proposal for
// the user to confirm. It checks what the run will check first, and reads the
// checksum the confirm holds the download to; the program file itself is not
// downloaded. Exit 1, as for a command proposal.
func proposeUpgrade(want string, explicit, force, backup bool) int {
	job := jobName()
	mustUpgradeTarget()
	reportUpgradeBlocks(upgradeBlockers(), force, backup, "", want, upgradeCommand(want, explicit, backup))
	ctx := context.Background()
	rel := upgradeRelease()
	to, ok := upgradeVersion(ctx, rel, want, explicit)
	if !ok {
		return 0
	}
	sum := releaseSum(ctx, rel, to, mustAsset())
	p := &upgradeProposal{From: version, To: to, SHA256: sum, Explicit: explicit, Backup: backup, Force: force, Session: sessionID(), Job: job}
	if err := saveUpgradeProposal(p); err != nil {
		die("cannot keep the upgrade proposal: %v. Nothing written.", err)
	}
	fmt.Fprintf(std.err, "topictree: proposed %s\n", p.ID)
	fmt.Fprintln(std.err, p.text())
	fmt.Fprintf(std.err, "topictree: confirming downloads topictree %s again and checks it against the checksum kept in the proposal.\n", to)
	fmt.Fprintln(std.err, p.confirmLine())
	return 1
}

// runUpgrade replaces the program at once, upgrade.lock held: to is the
// version asked for ("" for the latest), sum the checksum its file must have
// ("" for the release's own).
func runUpgrade(to, sum string, explicit, force, backup bool) int {
	return upgradeRun{to: to, sum: sum, explicit: explicit, force: force, backup: backup}.run()
}

// upgradeRun is one upgrade: what runUpgrade is given, and the proposal it
// runs for a confirm ("" for a person's call).
type upgradeRun struct {
	to, sum                 string
	explicit, force, backup bool
	proposal                string
}

// run upgrades in this order, changing nothing before the swap: the program
// file, files earlier runs left beside it, the before-upgrade checks, the
// version, the checksums, the download, the staged file and its version,
// the backup, for a rollback to 0.13.x the config file in its format, the
// swap; then the finish, or for a rollback the steps of one (finishRollback).
// Every refusal before the swap stops the call with the program unchanged;
// once the program is replaced, run returns.
func (u upgradeRun) run() int {
	target := mustUpgradeTarget()
	removeLeftovers(target)
	removeFinishToken("")
	reportUpgradeBlocks(upgradeBlockers(), u.force, u.backup, u.proposal, u.to, upgradeCommand(u.to, u.explicit, u.backup))
	ctx := context.Background()
	rel := upgradeRelease()
	to, ok := upgradeVersion(ctx, rel, u.to, u.explicit)
	if !ok {
		return 0
	}
	asset := mustAsset()
	sum := releaseSum(ctx, rel, to, asset)
	if u.sum != "" && sum != u.sum {
		// only a proposal pins a checksum
		dropUpgradeProposal(u.proposal)
		dieKind(kindDropped, "release v%s now gives %s the checksum %s, not %s, which proposal %s was made with: the release was published again or changed on the way. The proposal is dropped; the program is unchanged.", to, asset, sum, u.sum, u.proposal)
	}
	data, err := rel.Fetch(ctx, to, asset, sum)
	if err != nil {
		die("cannot download topictree %s: %v. The program is unchanged. Nothing written.", to, err)
	}
	staged, err := upgrade.Stage(target, data)
	if err != nil {
		die("cannot write the new program beside %s: %v. The program is unchanged. Nothing written.", target, err)
	}
	swapped := false
	defer func() {
		if !swapped {
			_ = os.Remove(staged)
		}
	}()
	src := stagedSource(staged, to, u.proposal)
	// A rollback always makes a backup first: it removes the skills a newer
	// topictree wrote, and for 0.13.x it rewrites the config file.
	rollback := versionLess(to, version)
	backupDir := ""
	if u.backup || rollback {
		backupDir = upgradeBackup()
	}
	oldConfig := ""
	var links []string
	if rollback && versionLess(to, sectionedFrom) {
		// read first: the 0.13 format can leave a short command out
		links = shortCmdWords()
		oldConfig = downgradeConfig(to)
	}
	aside, err := swapProgram(staged, target)
	if err != nil && !errors.Is(err, upgrade.ErrSwappedNotSynced) {
		program := "It is unchanged"
		if errors.Is(err, upgrade.ErrNotPutBack) {
			// Windows: the old program was moved aside and could not be put back
			program = fmt.Sprintf("%s is missing now: the old program is %s; rename it back to %s (in cmd or PowerShell: move \"%s\" \"%s\"), or run the installer in Git Bash: %s", target, aside, filepath.Base(target), aside, target, installerCmd)
		}
		if oldConfig != "" {
			rerr := userconf.UndoDowngrade(oldConfig)
			switch {
			case errors.Is(rerr, userconf.ErrRewritten):
				die("the program was not replaced: %v. %s; the config file was written again since, in the format this topictree reads, and is left as it is (%s holds the file from before the rollback).", err, program, oldConfig)
			case errors.Is(rerr, userconf.ErrBackupUnread):
				copyOf := "the rollback made no backup folder, so no copy of the config file from before the rollback is known"
				if backupDir != "" {
					copyOf = fmt.Sprintf("the backup folder %s holds the config file from before the rollback as %s", backupDir, filepath.Join(backupDir, filepath.Base(userconf.Path())))
				}
				die("the program was not replaced: %v. %s; the config file could not be put back (%v) and may be in the 0.13 format, which this topictree reads as well; %s: look at %s before copying that over it.", err, program, rerr, copyOf, userconf.Path())
			case rerr != nil:
				die("the program was not replaced: %v. %s; the config file could not be put back (%v) and may be in the 0.13 format, which this topictree reads as well; %s holds the file from before the rollback: look at %s before copying that over it.", err, program, rerr, oldConfig, userconf.Path())
			}
			die("the program was not replaced: %v. %s; the config file is as it was (%s holds a copy).", err, program, oldConfig)
		}
		die("the program was not replaced: %v. %s.", err, program)
	}
	swapped = true
	if u.proposal != "" {
		dropUpgradeProposal(u.proposal)
	}
	say("Replaced %s with topictree %s (it was topictree %s).", target, to, version)
	if err != nil {
		say("Note: %v. Should the machine stop before it is written, run topictree upgrade again.", err)
	}
	if aside != "" && !(rollback && versionLess(to, sectionedFrom)) {
		say("The old program was moved to %s.", aside)
	}
	if rollback {
		return finishRollback(rollbackRun{target: target, to: to, src: src, data: data, aside: aside, backup: backupDir, links: links})
	}
	return finishAfterSwap(target)
}

// mustUpgradeTarget is the program file upgrade replaces, or the refusal.
func mustUpgradeTarget() string {
	target, err := upgradeTarget()
	var other otherVersionBeside
	if errors.As(err, &other) {
		die("%v. Nothing written.", err)
	}
	if err != nil {
		die("%v. The installer puts a release in a folder you can write: %s. Nothing written.", err, installerCmd)
	}
	return target
}

// upgradeTarget is the program file upgrade replaces: this program's own
// file, its links resolved; for a short command that is a file of its own (a
// hard link on Windows), topictree beside it. A store folder's copy of
// the program, which its hooks run, and a file in a folder the user cannot
// write are refused.
func upgradeTarget() (string, error) {
	self := selfPath()
	if upgradeTargetHook != nil {
		if h := upgradeTargetHook(); h != "" {
			self = h
			if r, err := filepath.EvalSymlinks(h); err == nil {
				self = r
			}
		}
	}
	if self == "" {
		return "", errors.New("cannot tell where this program's file is")
	}
	target := self
	if base := filepath.Base(self); base != binaryName() && !(runtime.GOOS == "windows" && strings.EqualFold(base, binaryName())) {
		target = filepath.Join(filepath.Dir(self), binaryName())
		says, ok := topictreeProgram(target, self)
		if !ok {
			return "", fmt.Errorf("this program, %s, is not named %s, and no topictree lies beside it to replace", self, binaryName())
		}
		if says != "" && says != version {
			// a short command left on another program (a hard link on
			// Windows): what it would decide, rollback or not, backup and
			// skills, rests on this version, not the one it would replace
			return "", otherVersionBeside(fmt.Sprintf("this program, %s, is topictree %s, and %s beside it is topictree %s; run topictree upgrade itself", self, version, target, says))
		}
	}
	dir := filepath.Dir(target)
	if filepath.Base(dir) == "topictree" && filepath.Base(filepath.Dir(dir)) == ".git" {
		return "", fmt.Errorf("%s is a store folder's copy of topictree, which its hooks run; upgrade replaces the topictree you installed (the one on your PATH)", target)
	}
	if err := folderWritable(dir, filepath.Base(target)); err != nil {
		return "", fmt.Errorf("%s is not writable (%v), so %s cannot be replaced: it was installed by another user, or the folder is read-only", dir, err, filepath.Base(target))
	}
	return target, nil
}

// otherVersionBeside is upgradeTarget's refusal of a topictree beside a
// short command that says another version than this program.
type otherVersionBeside string

func (e otherVersionBeside) Error() string { return string(e) }

// topictreeProgram says whether p is a program file of topictree: this
// program itself (says is ""), or one that says it is topictree <says>.
func topictreeProgram(p, self string) (says string, ok bool) {
	fi, err := os.Stat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return "", false
	}
	if sf, err := os.Stat(self); err == nil && os.SameFile(fi, sf) {
		return "", true
	}
	out, err := runProgram(p, "version")
	if err != nil || !strings.HasPrefix(out, "topictree ") {
		return "", false
	}
	if f := strings.Fields(out); len(f) > 1 {
		says = f[1]
	}
	return says, true
}

// folderWritable says whether a file can be made in dir, by making one and
// removing it; it is named as a leftover, which the next upgrade removes
// should this one stop in between.
func folderWritable(dir, base string) error {
	f, err := os.CreateTemp(dir, "."+base+".new-probe-*")
	if err != nil {
		var pe *fs.PathError
		if errors.As(err, &pe) {
			return pe.Err
		}
		return err
	}
	name := f.Name()
	f.Close()
	return os.Remove(name)
}

// removeLeftovers removes the files an earlier upgrade or the installer left
// beside the program when it stopped before its swap.
func removeLeftovers(target string) {
	for _, l := range upgrade.Leftovers(target) {
		if err := os.Remove(l); err != nil && !errors.Is(err, fs.ErrNotExist) {
			say("Note: %s, left by an earlier upgrade, cannot be removed: %v", l, err)
		}
	}
}

// upgradeVersion is the version to install: the one asked for, else the
// latest release. ok is false when the latest is not newer than this
// topictree: that is said, and there is nothing to do.
func upgradeVersion(ctx context.Context, rel *upgrade.Release, want string, explicit bool) (to string, ok bool) {
	if want != "" {
		return want, true
	}
	latest, err := rel.Latest(ctx)
	if err != nil {
		die("cannot find the latest release at %s: %v. Nothing written.", rel.Base, err)
	}
	switch {
	case versionLess(latest, version):
		say("topictree %s is newer than the latest release, %s; nothing to upgrade.", version, latest)
		return "", false
	case !versionLess(version, latest):
		say("topictree %s is the latest; nothing to upgrade.", version)
		return "", false
	}
	return latest, true
}

// mustAsset is the release file for this system.
func mustAsset() string {
	asset, err := upgrade.AssetName(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		die("%v, so topictree upgrade has nothing to install. Nothing written.", err)
	}
	return asset
}

// releaseSum is the checksum release v<to>'s SHA256SUMS gives asset.
func releaseSum(ctx context.Context, rel *upgrade.Release, to, asset string) string {
	sums, err := rel.Sums(ctx, to)
	if errors.Is(err, upgrade.ErrNoRelease) {
		die("there is no release v%s at %s (or it has no SHA256SUMS). Nothing written.", to, rel.Base)
	}
	if err != nil {
		die("cannot read the checksums of release v%s: %v. Nothing written.", to, err)
	}
	sum, ok := sums[asset]
	if !ok {
		die("release v%s gives no checksum for %s, the file for this system. Nothing written.", to, asset)
	}
	return sum
}

// runProgram runs a program file with args and returns what it printed.
func runProgram(p string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), stagedRunWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, p, args...)
	cmd.Env = internalEnv(os.Environ())
	out, err := cmd.Output()
	return string(out), err
}

// versionPrefix is how topictree version's line starts for version v (main.go
// prints it); the staged program's line must start so.
func versionPrefix(v string) string { return "topictree " + v + " (source " }

// stagedSource runs the staged program's version and version --source: it
// must say it is topictree <to>. It returns the source sum it names. A program
// that says another version, its checksum the one asked for, is no transient
// failure: a proposal it was confirmed for is dropped.
func stagedSource(staged, to, proposal string) string {
	out, err := runProgram(staged, "version")
	if err != nil {
		die("the downloaded topictree %s does not run here (%v). The program is unchanged. Nothing written.", to, err)
	}
	line, _, _ := strings.Cut(strings.TrimSpace(out), "\n")
	if !strings.HasPrefix(line, versionPrefix(to)) {
		if proposal != "" {
			dropUpgradeProposal(proposal)
			dieKind(kindDropped, "the downloaded program says %q, not topictree %s: the release does not hold what it names. Proposal %s is dropped; the program is unchanged.", line, to, proposal)
		}
		die("the downloaded program says %q, not topictree %s: the release does not hold what it names. The program is unchanged. Nothing written.", line, to)
	}
	out, err = runProgram(staged, "version", "--source")
	src := strings.TrimSpace(out)
	if err != nil || src == "" || strings.ContainsAny(src, " \t\r\n") {
		die("the downloaded topictree %s does not name its source (%v, %q). The program is unchanged. Nothing written.", to, err, src)
	}
	return src
}

// upgradeBackup is upgrade --backup's backup, and a rollback's, before the
// swap; a failure stops the upgrade. It returns the folder that holds the
// files, "" when there were none.
func upgradeBackup() string {
	dir, same, err := makeUpgradeBackup()
	switch {
	case err != nil:
		die("could not back up: %v. The program is unchanged.", err)
	case dir == "":
		say("No backup needed: there are no TopicTree files on this machine to copy.")
	case same:
		say("The latest backup, %s, holds the same files; none made.", dir)
	default:
		say("Backed up this machine's TopicTree files to %s.", dir)
	}
	return dir
}

// finishTokenWait is how long a finishing run's token is good for.
const finishTokenWait = 10 * time.Minute

// finishTokenSkew is how far in the future a token file's time may lie: a
// file system's time stamps can round up past the clock's.
const finishTokenSkew = 2 * time.Second

// finishAfterSwap finishes an upgrade once the program file holds the new
// program: the new program does that, in a run of its own. Whatever goes
// wrong now is said with the steps to finish by hand, and the call ends with
// exit 1: the program is replaced either way.
func finishAfterSwap(target string) (code int) {
	if upgradeNoFinishHook != nil && upgradeNoFinishHook() {
		return 0
	}
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(exitErr)
			if ok && e.msg != "" {
				fmt.Fprintln(std.err, "topictree: "+e.msg)
			}
			say("%s", upgradeManualSteps())
			if !ok {
				panic(r)
			}
			code = 1
		}
	}()
	return finishByNewProgram(target)
}

// finishByNewProgram runs target upgrade --finish, which refreshes each store
// folder's copy of the program, Claude Code's skills and settings, and on
// Windows the short commands. The run is allowed by a token written in the
// config folder and passed on its standard input; this process holds no
// config lock while it runs. Its exit status is the call's. A run that
// cannot start, that refuses (exit finishRefused), that ends without taking
// the token (a program that knows no --finish), or that stops in a way it
// does not explain itself leaves the steps to finish by hand: only exit 1
// with the token taken is a run that said what is left to do.
func finishByNewProgram(target string) int {
	tok, err := writeFinishToken()
	if err != nil {
		say("Could not start the new program's finishing run: %v.", err)
		say("%s", upgradeManualSteps())
		return 1
	}
	defer removeFinishToken(tok)
	cmd := exec.Command(target, "upgrade", "--finish")
	cmd.Env = internalEnv(os.Environ())
	cmd.Stdin = strings.NewReader(tok + "\n")
	cmd.Stdout, cmd.Stderr = std.say, std.err
	err = cmd.Run()
	taken := !finishTokenIs(tok)
	var ee *exec.ExitError
	switch {
	case err == nil && taken:
		return 0
	case err != nil && !errors.As(err, &ee):
		say("Could not run the new program %s to finish the upgrade: %v.", target, err)
	case !taken:
		say("The new program %s did not finish the upgrade (%v).", target, finishStatus(err))
	case ee.ExitCode() == finishRefused:
		say("The new program %s refused to finish the upgrade (%v).", target, finishStatus(err))
	case ee.ExitCode() == 1:
		return 1 // it took the token and said what is left to do
	default:
		say("The new program %s stopped while it finished the upgrade (%v).", target, finishStatus(err))
	}
	say("%s", upgradeManualSteps())
	return 1
}

// finishStatus says how a finishing run ended.
func finishStatus(err error) string {
	if err == nil {
		return "exit status 0"
	}
	return err.Error()
}

// finishTokenPath is the file of the finishing run's token, "" where the
// machine has no config folder.
func finishTokenPath() string {
	d := userconf.Dir()
	if d == "" {
		return ""
	}
	return filepath.Join(d, finishTokenName)
}

// finishTokenName is the token file's name in the config folder.
const finishTokenName = "upgrade-token"

// finishRefused is the exit status of a finishing run that refuses: it did
// nothing and said nothing of what is left, so the upgrade that started it
// gives the steps to finish by hand.
const finishRefused = 4

// writeFinishToken writes a new random token, readable by the user alone,
// in place of any there, and returns it.
func writeFinishToken() (string, error) {
	p := finishTokenPath()
	if p == "" {
		return "", errors.New("the system names no user config folder")
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	tok := hex.EncodeToString(b)
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	_, werr := f.WriteString(tok + "\n")
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = os.Remove(p)
		return "", werr
	}
	return tok, nil
}

// readFinishToken is the token file's text and age, err when it is not a
// plain file that can be read.
func readFinishToken() (text string, age time.Duration, err error) {
	p := finishTokenPath()
	if p == "" {
		return "", 0, errors.New("the system names no user config folder")
	}
	fi, err := os.Lstat(p)
	if err != nil {
		return "", 0, err
	}
	if !fi.Mode().IsRegular() {
		return "", 0, fmt.Errorf("%s is not a plain file", p)
	}
	f, err := os.Open(p)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 256))
	if err != nil {
		return "", 0, err
	}
	return strings.TrimSpace(string(b)), time.Since(fi.ModTime()), nil
}

// finishTokenIs says whether the token file holds tok still.
func finishTokenIs(tok string) bool {
	text, _, err := readFinishToken()
	return err == nil && text == tok
}

// removeFinishToken removes the token file: the one holding tok, or any
// ("" for tok), as a leftover of an earlier upgrade.
func removeFinishToken(tok string) {
	p := finishTokenPath()
	if p == "" || (tok != "" && !finishTokenIs(tok)) {
		return
	}
	_ = os.Remove(p)
}

// cmdFinish is upgrade --finish: it runs only with the token on standard
// input that the token file holds, written in the last ten minutes, and takes
// the token, so that it serves one run. A run without it does nothing.
func cmdFinish() int {
	if why := takeFinishToken(); why != "" {
		panic(exitErr{code: finishRefused, kind: kindRefused, msg: fmt.Sprintf("upgrade --finish is run by topictree upgrade itself, once it has replaced the program; %s. Nothing done.", why)})
	}
	return finishUpgrade()
}

// takeFinishToken takes the token standard input gives, or says why not. The
// token file is judged first, so that a run with no usable token never waits
// on standard input; only then one line is read from it, whose end may be the
// end of the input (the caller sends the token and a newline).
func takeFinishToken() string {
	text, age, err := readFinishToken()
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "no upgrade is finishing"
	case err != nil:
		return fmt.Sprintf("its token cannot be read: %v", err)
	case age < -finishTokenSkew:
		removeFinishToken(text)
		return "the token left was written in the future by this machine's clock, and is removed"
	case age > finishTokenWait:
		removeFinishToken(text)
		return "the token left is older than ten minutes, and is removed"
	}
	given := ""
	if stdinNow() == stdinReads {
		line, _ := bufio.NewReaderSize(io.LimitReader(os.Stdin, 256), 256).ReadString('\n')
		given = strings.TrimSpace(line)
	}
	if given == "" || subtle.ConstantTimeCompare([]byte(given), []byte(text)) != 1 {
		return "standard input does not give the token"
	}
	if err := os.Remove(finishTokenPath()); err != nil {
		return fmt.Sprintf("the token cannot be taken: %v", err)
	}
	return ""
}

// finishUpgrade finishes an upgrade in the program it installed: every
// saved store folder gets this program for its hooks (the no-downgrade
// check of a store's own calls does not apply), Claude Code is set up as
// setup claude does where it holds TopicTree's setup already, and on Windows
// the short commands are renewed. Exit 1 when a store's copy, or Claude
// Code's setup, could not be written: each is named with what does it by
// hand. A stop on the way says the steps to finish by hand.
func finishUpgrade() (code int) {
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(exitErr)
			if !ok {
				panic(r) // the upgrade that started this run gives the steps
			}
			if e.msg != "" {
				fmt.Fprintln(std.err, "topictree: "+e.msg)
			}
			say("%s", upgradeManualSteps())
			code = 1
		}
	}()
	failed := finishStores()
	if !finishClaude() {
		failed = true
	}
	if windowsLinks {
		renewShortCommands()
	}
	if failed {
		return 1
	}
	say("The upgrade to topictree %s is finished.", version)
	return 0
}

// finishStores refreshes each saved store folder's copy of the program; it
// says whether one could not be.
func finishStores() (failed bool) {
	self, err := os.Executable()
	if err != nil {
		die("cannot tell where this program's file is: %v", err)
	}
	data, err := os.ReadFile(self)
	if err != nil {
		die("cannot read this program's file %s: %v", self, err)
	}
	// a config file that cannot be read is no list of stores: nothing would
	// be refreshed, and the run would say it finished
	if _, err := userconf.LoadStrict(); err != nil {
		die("cannot read %s: %v, so the store folders it names are not known", userconf.Path(), err)
	}
	stores, _ := registry()
	for _, s := range stores {
		if !isStoreFolder(s.dir) {
			say("Store %s: %s holds no store folder topictree init set up; nothing to refresh there.", s.name, s.dir)
			continue
		}
		if err := refreshBinaryAt(s.dir, data, binaryStamp()); err != nil {
			say("Store %s: could not give its hooks topictree %s (%v); %s does it.", s.name, version, err, initStoreLine(s))
			failed = true
			continue
		}
		say("Store %s: its hooks run topictree %s now.", s.name, version)
	}
	return failed
}

// initStoreLine is the init that sets a store's folder up again.
func initStoreLine(s storeEntry) string {
	host, _ := git("-C", s.dir, "config", "--local", "--get", "topictree.host")
	if !hostOK(host) {
		host = "<name>"
	}
	return "topictree init --store " + s.name + " --host " + host
}

// claudeLeft is said where the finishing run leaves Claude Code as it is.
const claudeLeft = "Claude Code is not set up for TopicTree on this machine, so it is left as it is; topictree setup claude sets it up."

// claudeHolds is what of TopicTree's setup Claude Code holds on this machine.
type claudeHolds int

const (
	claudeUnknown    claudeHolds = iota // not told: no folder, or the test could not be made
	claudeEntries                       // a permission entry setup claude writes
	claudeSkillsOnly                    // no such entry, but a skill topictree wrote
	claudeNeither                       // neither: Claude Code is left as it is
)

// claudeSetupState tells what of TopicTree's setup Claude Code's folder
// holds: one of the permission entries setup claude writes for every store,
// found in allow, ask or deny; else a skill topictree wrote (as
// removeWrittenSkills tells one); else neither. A settings file that cannot
// be read holds no entry.
func claudeSetupState() (s claudeHolds) {
	defer func() {
		if recover() != nil {
			s = claudeUnknown
		}
	}()
	d := claudeDir()
	if d == "" || !isDir(d) {
		return claudeUnknown
	}
	f := filepath.Join(d, "settings.json")
	var b []byte
	err := settingsNotFile(f) // a link to a pipe or a device is not opened: it would wait for ever
	if err == nil {
		b, err = os.ReadFile(f)
	}
	if err == nil {
		r := sharedRules()
		all := append(append(append([]string(nil), r.Allow...), r.Ask...), r.Deny...)
		if _, there, err := editPermissionEntries(b, permissionRules{all, all, all}, true); err == nil && len(there) > 0 {
			return claudeEntries
		}
	}
	if hasWrittenSkill(d) {
		return claudeSkillsOnly
	}
	return claudeNeither
}

// hasWrittenSkill says whether Claude Code's folder d holds a skill folder
// topictree wrote.
func hasWrittenSkill(d string) bool {
	root := filepath.Join(d, "skills")
	ents, _ := os.ReadDir(root)
	for _, e := range ents {
		if dir := filepath.Join(root, e.Name()); isDir(dir) && writtenByTopicTree(filepath.Join(dir, "VERSION")) {
			return true
		}
	}
	return false
}

// setupClaudeArgs is the setup claude that keeps what Claude Code holds:
// --skills where it holds the skills alone, none where it holds neither.
func setupClaudeArgs(s claudeHolds) []string {
	switch s {
	case claudeNeither:
		return nil
	case claudeSkillsOnly:
		return []string{"setup", "claude", "--skills"}
	}
	return []string{"setup", "claude"}
}

// setupClaudeLine is that setup claude as the user runs it, "" for none.
func setupClaudeLine(s claudeHolds) string {
	if a := setupClaudeArgs(s); a != nil {
		return "topictree " + strings.Join(a, " ")
	}
	return ""
}

// finishClaude is setup claude, where Claude Code's folder exists and holds
// TopicTree's permission entries, or setup claude --skills where it holds a
// skill topictree wrote alone; it says whether that went through.
func finishClaude() (ok bool) {
	d := claudeDir()
	if d == "" || !isDir(d) {
		if d == "" {
			d = "~/.claude"
		}
		say("Claude Code not found (%s does not exist); Claude Code skill setup skipped. Run topictree setup claude after installing it (and after topictree init on a new machine).", d)
		return true
	}
	if stores, _ := registry(); len(stores) == 0 && os.Getenv(storeDirEnv) == "" {
		say("No store is saved on this machine, so Claude Code is left as it is; run topictree setup claude after topictree init.")
		return true
	}
	state := claudeSetupState()
	defer func() {
		if r := recover(); r != nil {
			e, isExit := r.(exitErr)
			if !isExit {
				panic(r)
			}
			say("Claude Code: %s Run %s once that is mended.", e.msg, setupClaudeLine(state))
			ok = false
		}
	}()
	switch state {
	case claudeNeither:
		say("%s", claudeLeft)
	case claudeSkillsOnly:
		setupClaude("--skills")
	default:
		setupClaude("")
	}
	return true
}

// renewShortCommands renews tt and the stores' short commands that are
// left on the program the upgrade replaced; a missing one is init's to make.
func renewShortCommands() {
	for _, w := range shortCmdWords() {
		f := cmdFile(w)
		if _, err := os.Lstat(f); err != nil || (!isOurs(f) && !staleOurs(f)) {
			continue
		}
		what := "<command> … works in the primary store"
		for name, word := range storeCmdsOf() {
			if word == w {
				what = "<command> … works in store " + name
			}
		}
		makeCmd(w, what)
	}
}

// upgradeManualSteps says how to finish an upgrade by hand; setup claude is
// named as setupClaudeLine has it. It never stops the call: a config file
// that cannot be read gives the general step.
func upgradeManualSteps() string {
	lines := []string{"To finish the upgrade, run with the new program:"}
	if l := setupClaudeLine(claudeSetupState()); l != "" {
		lines = append(lines, "  "+l)
	}
	if _, err := userconf.LoadStrict(); err != nil {
		lines = append(lines, "  topictree init --store <name> --host <name>, for each store this machine saves")
	} else {
		saved, _ := registry()
		for _, s := range saved {
			if isStoreFolder(s.dir) {
				lines = append(lines, "  "+initStoreLine(s))
			}
		}
	}
	lines = append(lines, "Should the new program not run, the installer puts a release in place: "+installerCmd)
	return strings.Join(lines, "\n")
}

// swapProgram is upgrade.Swap, or under the upgradetest tag a swap made to
// fail.
func swapProgram(staged, target string) (string, error) {
	if upgradeSwapHook != nil {
		return upgradeSwapHook(staged, target)
	}
	return upgrade.Swap(staged, target)
}

// downgradeConfig writes the config file in the format of topictree <to>, a
// 0.13.x that finds no store in the sectioned one, before the swap. It
// returns the copy of the file as it was, "" when nothing was written (no
// file, or one in that format already). A failure stops the rollback with the
// program unchanged.
func downgradeConfig(to string) string {
	backup, dropped, err := userconf.Downgrade()
	if err != nil {
		if backup != "" {
			die("cannot write the config file in the format topictree %s reads: %v. The program is unchanged; %s holds the config file as it was.", to, err, backup)
		}
		die("cannot write the config file in the format topictree %s reads: %v. The program is unchanged.", to, err)
	}
	if backup == "" {
		return ""
	}
	say("Wrote the config file %s in the format topictree %s reads; the file as it was is kept as %s.", userconf.Path(), to, backup)
	if len(dropped) > 0 {
		say("Left out, as that format has no place for them: %s.", strings.Join(dropped, ", "))
	}
	return backup
}

// rollbackRun is what a rollback finishes with once the program is replaced:
// the program file, the version it holds now, that version's source sum, the
// bytes downloaded, the old program's aside (Windows), the backup folder and,
// for 0.13.x, the short-command words read before the config file was
// written in its format.
type rollbackRun struct {
	target, to, src, aside, backup string
	data                           []byte
	links                          []string
}

// finishRollback finishes a rollback in this, the newer, program. The skill
// folders topictree wrote go first: an older setup claude keeps a skill a
// newer topictree wrote. To a 0.14 version or later, the program installed
// then finishes as after an upgrade (upgrade --finish). To 0.13.x, which has
// no --finish, this program gives each store folder the downloaded program
// for its hooks, with the stamp read from it, and reads every stamp back;
// renews the short commands on Windows; and runs the installed program's
// setup claude as setupClaudeArgs has it. What Claude Code holds is told
// before the skills are removed; where it holds neither, none is removed.
// Where it held the skills alone, a rollback to 0.14 or later runs the
// installed program's setup claude --skills after its finishing run, which
// finds no skill then. Exit 1 when something is left to do; each is named.
func finishRollback(r rollbackRun) (code int) {
	state := claudeSetupState() // before the skills topictree wrote go
	if !versionLess(r.to, sectionedFrom) {
		if state != claudeNeither {
			removeWrittenSkills(r.backup, r.to)
		}
		code = finishAfterSwap(r.target)
		if state == claudeSkillsOnly && !(upgradeNoFinishHook != nil && upgradeNoFinishHook()) && !rollbackClaude(r.target, r.to, state) {
			code = 1
		}
		return code
	}
	defer func() {
		if rec := recover(); rec != nil {
			e, ok := rec.(exitErr)
			if ok && e.msg != "" {
				fmt.Fprintln(std.err, "topictree: "+e.msg)
			}
			say("%s", rollbackManualSteps(r.to, state))
			if !ok {
				panic(rec)
			}
			code = 1
		}
	}()
	failed := rollbackStores(r)
	if windowsLinks {
		rollbackLinks(r.target, r.to, r.links)
	}
	if r.aside != "" {
		say("The old program was moved to %s; topictree %s does not remove it, so delete it by hand once nothing runs it.", r.aside, r.to)
	}
	if state != claudeNeither {
		removeWrittenSkills(r.backup, r.to)
	}
	if !(upgradeNoFinishHook != nil && upgradeNoFinishHook()) && !rollbackClaude(r.target, r.to, state) {
		failed = true
	}
	if failed {
		return 1
	}
	say("The rollback to topictree %s is finished.", r.to)
	return 0
}

// rollbackStores gives every saved store folder the downloaded program for
// its hooks, stamped as that program names itself, then reads each stamp
// back: a call of this topictree that was running may have written its own
// copy since. It says whether a store is left on another version.
func rollbackStores(r rollbackRun) (failed bool) {
	stamp := r.to + " " + r.src + " " + runtime.GOOS + "/" + runtime.GOARCH
	if _, err := userconf.LoadStrict(); err != nil {
		die("cannot read %s: %v, so the store folders it names are not known", userconf.Path(), err)
	}
	stores, _ := registry()
	var done []storeEntry
	for _, s := range stores {
		if _, err := os.Stat(s.dir); errors.Is(err, fs.ErrNotExist) {
			say("Store %s: its folder %s is missing, so nothing there was given topictree %s; the config file still names it. Once the folder is back, %s does it; if the store is gone for good, take it off with topictree %s.", s.name, s.dir, r.to, rollbackInitLine(s, len(stores)), rollbackDeinit(s, len(stores)))
			continue
		}
		if !isStoreFolder(s.dir) {
			say("Store %s: %s holds no store folder topictree init set up; nothing to refresh there.", s.name, s.dir)
			continue
		}
		if err := refreshBinaryAt(s.dir, r.data, stamp); err != nil {
			say("Store %s: could not give its hooks topictree %s (%v); %s does it.", s.name, r.to, err, rollbackInitLine(s, len(stores)))
			failed = true
			continue
		}
		done = append(done, s)
	}
	for _, s := range done {
		b, _ := os.ReadFile(filepath.Join(s.dir, ".git", "topictree", "binary-version"))
		if f := strings.Fields(string(b)); len(f) == 0 || f[0] != r.to {
			now := "no stamp"
			if len(f) > 0 {
				now = "topictree " + f[0]
			}
			say("Store %s: its hooks run %s, not topictree %s (a call that was running wrote it back); %s gives them topictree %s.", s.name, now, r.to, rollbackInitLine(s, len(stores)), r.to)
			failed = true
			continue
		}
		say("Store %s: its hooks run topictree %s now.", s.name, r.to)
	}
	return failed
}

// rollbackInitLine is the init of topictree 0.13.x that sets a store's folder
// up again with that version, for a machine that saves stores stores. Store
// main has no name there when it is the only store, and --dir sets it up;
// every other store is named, as rollbackDeinit does: --dir is refused for
// store main beside another store, and for a store whose topictree.yaml now
// names it differently.
func rollbackInitLine(s storeEntry, stores int) string {
	host, _ := git("-C", s.dir, "config", "--local", "--get", "topictree.host")
	if !hostOK(host) {
		host = "<name>"
	}
	if s.name == "main" && stores == 1 {
		return "topictree init --dir " + shellWords([]string{s.dir}) + " --host " + host
	}
	return "topictree init --store " + s.name + " --host " + host
}

// rollbackDeinit is the deinit of topictree 0.13.x that takes a saved store
// off the machine: store main alone has no name there.
func rollbackDeinit(s storeEntry, stores int) string {
	if s.name == "main" && stores == 1 {
		return "deinit"
	}
	return "deinit --store " + s.name
}

// rollbackLinks renews, on Windows, the short commands of words (read before
// the config file was written in the 0.13 format, which can leave one out)
// that are hard links to the program the rollback replaced, so that they run
// target; a symbolic link leads to target's path and needs nothing.
func rollbackLinks(target, to string, words []string) {
	for _, w := range words {
		f := cmdFile(w)
		fi, err := os.Lstat(f)
		if err != nil || !fi.Mode().IsRegular() || samePathFile(f, target) || !isTopicTreeBinary(f) {
			continue
		}
		how, err := renewStaleLink(f, target)
		if err != nil {
			say("note: could not renew the command %s in %s (%v); topictree works without it.", w, filepath.Dir(f), err)
			continue
		}
		say("Renewed the command %s, %s to topictree %s in %s.", w, how, to, filepath.Dir(f))
	}
}

// removeWrittenSkills removes the skill folders in Claude Code's skills
// folder that topictree wrote (their VERSION names topictree), so that the
// older version's setup claude writes its own: it keeps a skill a newer
// topictree wrote. Only a folder the backup holds is removed; another is
// named and kept.
func removeWrittenSkills(backup, to string) {
	d := claudeDir()
	if d == "" {
		return
	}
	root := filepath.Join(d, "skills")
	ents, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, e := range ents {
		dir := filepath.Join(root, e.Name())
		fi, err := os.Lstat(dir)
		if err == nil && fi.Mode()&fs.ModeSymlink != 0 && isDir(dir) && writtenByTopicTree(filepath.Join(dir, "VERSION")) {
			dest, _ := os.Readlink(dir)
			say("Claude Code: left the skill %s, a link to %s, as it is: a rollback removes only skill folders, never what a link leads to. If topictree %s's setup claude keeps it, remove the link and run topictree setup claude again.", dir, dest, to)
			continue
		}
		if err != nil || !fi.IsDir() || !writtenByTopicTree(filepath.Join(dir, "VERSION")) {
			continue
		}
		kept := ""
		if backup != "" {
			kept = filepath.Join(backup, "skills", e.Name())
		}
		if kept == "" || !isDir(kept) {
			say("Claude Code: left the skill %s, which topictree wrote, as no backup holds it; if topictree %s's setup claude keeps it, move it aside and run topictree setup claude again.", dir, to)
			continue
		}
		if err := os.RemoveAll(dir); err != nil {
			say("Claude Code: could not remove the skill %s (%v); move it aside and run topictree setup claude again.", dir, err)
			continue
		}
		say("Claude Code: removed the skill %s, which topictree wrote, so that topictree %s writes its own (a copy is in %s).", dir, to, kept)
	}
}

// writtenByTopicTree says whether a skill's VERSION file, a plain file, names
// topictree as its writer.
func writtenByTopicTree(p string) bool {
	if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() {
		return false
	}
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 256))
	return err == nil && strings.HasPrefix(string(b), "topictree ")
}

// rollbackClaude runs the installed program's setup claude as setupClaudeArgs
// has it for state, what Claude Code held before the skills were removed,
// where Claude Code's folder exists and a store is saved; it says whether that
// went through.
func rollbackClaude(target, to string, state claudeHolds) bool {
	d := claudeDir()
	if d == "" || !isDir(d) {
		if d == "" {
			d = "~/.claude"
		}
		say("Claude Code not found (%s does not exist); Claude Code skill setup skipped. Run topictree setup claude after installing it.", d)
		return true
	}
	if stores, _ := registry(); len(stores) == 0 && os.Getenv(storeDirEnv) == "" {
		say("No store is saved on this machine, so Claude Code is left as it is; run topictree setup claude after topictree init.")
		return true
	}
	args := setupClaudeArgs(state)
	if args == nil {
		say("%s", claudeLeft)
		return true
	}
	cmd := exec.Command(target, args...)
	cmd.Env = internalEnv(os.Environ())
	cmd.Stdout, cmd.Stderr = std.say, std.err
	if err := cmd.Run(); err != nil {
		say("Claude Code: topictree %s's %s did not finish (%v); run %s once what it names is mended.", to, strings.Join(args, " "), err, setupClaudeLine(state))
		return false
	}
	return true
}

// rollbackManualSteps says how to finish a rollback to 0.13.x by hand;
// setup claude is named as setupClaudeLine has it for state, what Claude Code
// held before the skills were removed. It never stops the call.
func rollbackManualSteps(to string, state claudeHolds) string {
	lines := []string{"To finish the rollback, run with topictree " + to + ":"}
	if l := setupClaudeLine(state); l != "" {
		lines = append(lines, "  "+l)
	}
	if _, err := userconf.LoadStrict(); err != nil {
		lines = append(lines, "  for each store this machine saves: topictree init --store <name> --host <name>, or topictree init --dir <folder> --host <name> when store main is the only store")
	} else {
		saved, _ := registry()
		for _, s := range saved {
			if isStoreFolder(s.dir) {
				lines = append(lines, "  "+rollbackInitLine(s, len(saved)))
			}
		}
	}
	lines = append(lines, "Should topictree "+to+" not run, the installer puts that release in place: "+installerCmd+" -s -- --version v"+to)
	return strings.Join(lines, "\n")
}
