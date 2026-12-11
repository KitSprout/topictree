package main

import (
	"context"
	"errors"
	"fmt"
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
// replaced instead of this one, and whether the finishing run is skipped.
var (
	upgradeTargetHook   func() string
	upgradeNoFinishHook func() bool
)

const (
	upgradeUsage = "topictree upgrade [--check] [--version <X.Y.Z>] [--force] [--backup]"
	installerCmd = "curl -fsSL https://kitsprout.github.io/topictree/install.sh | sh"
	// stagedRunWait is how long the downloaded program has to say its version.
	stagedRunWait = 30 * time.Second
)

func cmdUpgrade(args []string) int {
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

// proposeUpgrade keeps an assistant's or a job's upgrade as a proposal for
// the user to confirm. It checks what the run will check first, and reads the
// checksum the confirm holds the download to; the program file itself is not
// downloaded. Exit 1, as for a command proposal.
func proposeUpgrade(want string, explicit, force, backup bool) int {
	job := jobName()
	mustUpgradeTarget()
	reportUpgradeBlocks(upgradeBlockers(), force, "")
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
// the backup, the swap; then the finish. Every refusal before the swap stops
// the call with nothing changed; once the program is replaced, run returns.
func (u upgradeRun) run() int {
	target := mustUpgradeTarget()
	removeLeftovers(target)
	reportUpgradeBlocks(upgradeBlockers(), u.force, u.proposal)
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
		dieKind(kindDropped, "release v%s now gives %s the checksum %s, not %s, which proposal %s was made with: the release was published again or changed on the way. The proposal is dropped; the program is unchanged. Nothing written.", to, asset, sum, u.sum, u.proposal)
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
	stagedSource(staged, to)
	if u.backup {
		upgradeBackup()
	}
	// The steps of a rollback come here, before the swap.
	aside, err := upgrade.Swap(staged, target)
	if err != nil && !errors.Is(err, upgrade.ErrSwappedNotSynced) {
		die("the program was not replaced: %v. Nothing written.", err)
	}
	swapped = true
	if u.proposal != "" {
		dropUpgradeProposal(u.proposal)
	}
	say("Replaced %s with topictree %s (it was topictree %s).", target, to, version)
	if err != nil {
		say("Note: %v. Should the machine stop before it is written, run topictree upgrade again.", err)
	}
	if aside != "" {
		say("The old program was moved to %s.", aside)
	}
	return finishAfterSwap(target)
}

// mustUpgradeTarget is the program file upgrade replaces, or the refusal.
func mustUpgradeTarget() string {
	target, err := upgradeTarget()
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
		if !isTopictreeProgram(target, self) {
			return "", fmt.Errorf("this program, %s, is not named %s, and no topictree lies beside it to replace", self, binaryName())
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

// isTopictreeProgram says whether p is a program file of topictree: this
// program itself, or one that says it is topictree.
func isTopictreeProgram(p, self string) bool {
	fi, err := os.Stat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return false
	}
	if sf, err := os.Stat(self); err == nil && os.SameFile(fi, sf) {
		return true
	}
	out, err := runProgram(p, "version")
	return err == nil && strings.HasPrefix(out, "topictree ")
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
		if explicit && versionLess(want, version) {
			die("topictree %s is older than this topictree, %s: going back to an older version is not built into topictree upgrade yet. The installer installs any release: %s -s -- --version v%s. Nothing written.", want, version, installerCmd, want)
		}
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
	out, err := exec.CommandContext(ctx, p, args...).Output()
	return string(out), err
}

// stagedSource runs the staged program's version and version --source: it
// must say it is topictree <to>. It returns the source sum it names.
func stagedSource(staged, to string) string {
	out, err := runProgram(staged, "version")
	if err != nil {
		die("the downloaded topictree %s does not run here (%v). The program is unchanged. Nothing written.", to, err)
	}
	line, _, _ := strings.Cut(strings.TrimSpace(out), "\n")
	if !strings.HasPrefix(line, "topictree "+to+" (source ") {
		die("the downloaded program says %q, not topictree %s: the release does not hold what it names. The program is unchanged. Nothing written.", line, to)
	}
	out, err = runProgram(staged, "version", "--source")
	src := strings.TrimSpace(out)
	if err != nil || src == "" || strings.ContainsAny(src, " \t\r\n") {
		die("the downloaded topictree %s does not name its source (%v, %q). The program is unchanged. Nothing written.", to, err, src)
	}
	return src
}

// upgradeBackup is upgrade --backup's backup, before the swap; a failure
// stops the upgrade.
func upgradeBackup() {
	dir, same, err := makeUpgradeBackup()
	switch {
	case err != nil:
		die("could not back up: %v. The program is unchanged. Nothing written.", err)
	case dir == "":
		say("No backup needed: there are no TopicTree files on this machine to copy.")
	case same:
		say("The latest backup, %s, holds the same files; none made.", dir)
	default:
		say("Backed up this machine's TopicTree files to %s.", dir)
	}
}

// finishAfterSwap finishes an upgrade once the program file holds the new
// program. Whatever goes wrong now is said with the steps to finish by hand,
// and the call ends with exit 1: the program is replaced either way.
func finishAfterSwap(target string) (code int) {
	if upgradeNoFinishHook != nil && upgradeNoFinishHook() {
		return 0
	}
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(exitErr)
			if !ok {
				panic(r)
			}
			if e.msg != "" {
				fmt.Fprintln(std.err, "topictree: "+e.msg)
			}
			say("%s", upgradeManualSteps())
			code = 1
		}
	}()
	return finishByNewProgram(target)
}

// finishByNewProgram is where the new program finishes the upgrade: it
// refreshes each store folder's copy of the program and Claude Code's skills
// and settings. Until that run is built, the steps are printed for the
// user to run.
func finishByNewProgram(target string) int {
	say("%s", upgradeManualSteps())
	return 0
}

// upgradeManualSteps says how to finish an upgrade by hand.
func upgradeManualSteps() string {
	lines := []string{"To finish the upgrade, run with the new program:", "  topictree setup claude"}
	stores, _ := registry()
	for _, s := range stores {
		if !isStoreFolder(s.dir) {
			continue
		}
		host, _ := git("-C", s.dir, "config", "--local", "--get", "topictree.host")
		if host == "" {
			host = "<name>"
		}
		lines = append(lines, fmt.Sprintf("  topictree init --store %s --host %s", s.name, host))
	}
	lines = append(lines, "Should the new program not run, the installer puts a release in place: "+installerCmd)
	return strings.Join(lines, "\n")
}
