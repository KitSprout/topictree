package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"topictree/internal/userconf"
)

// The before-upgrade checks: work in progress in a store folder stops an
// upgrade, so that the new program starts from a settled state. They read
// files and git only, and never set the store folder up (which would refresh
// its copy of the program).

// storeBlock is one thing the checks found in a store; blocking when it stops
// the upgrade.
type storeBlock struct {
	name, dir, why string
	blocking       bool
}

// upgradeBlockers checks every store saved on this machine, by name. A config
// file that cannot be read names no store, so none can be checked: that is
// one blocking item without a store name. A missing file names none and
// blocks nothing.
func upgradeBlockers() []storeBlock {
	if _, err := userconf.LoadStrict(); err != nil {
		var pe *fs.PathError
		if errors.As(err, &pe) {
			err = pe.Err
		}
		return []storeBlock{{why: fmt.Sprintf("the config file %s cannot be read (%v), so the stores it names are not checked; mend it first", userconf.Path(), err), blocking: true}}
	}
	stores, _ := registry()
	var out []storeBlock
	for _, s := range stores {
		out = append(out, storeBlockers(s.name, s.dir)...)
	}
	return out
}

// storeBlockers checks one store: proposals waiting, commits not pushed, an
// interrupted write or sync, files committed but not written. A folder that
// is missing or no store folder is said, and does not stop the upgrade.
func storeBlockers(name, dir string) []storeBlock {
	var out []storeBlock
	add := func(blocking bool, format string, a ...any) {
		out = append(out, storeBlock{name: name, dir: dir, why: fmt.Sprintf(format, a...), blocking: blocking})
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		if err == nil {
			add(false, "its path is not a folder")
		} else if errors.Is(err, fs.ErrNotExist) {
			add(false, "its folder is missing")
		} else {
			add(false, "its folder cannot be read: %v", err)
		}
		return out
	}
	if !isStoreFolder(dir) {
		add(false, "its folder is not a store folder topictree init set up")
		return out
	}
	tt := filepath.Join(dir, ".git", "topictree")
	n := 0
	ents, err := os.ReadDir(filepath.Join(tt, "proposals"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		add(true, "proposals waiting: unknown (%v); make that folder readable, then topictree status --store %s lists them", err, name)
	}
	for _, e := range ents {
		if e.Type().IsRegular() && (reProposalID.MatchString(e.Name()) || reCommandProposalID.MatchString(e.Name())) {
			n++
		}
	}
	if n > 0 {
		add(true, "proposals waiting: %d (topictree status --store %s lists them)", n, name)
	}
	branch, _ := git("-C", dir, "config", "--local", "--get", "topictree.branch")
	if branch == "" {
		branch = "main"
	}
	ref := "refs/remotes/origin/" + branch
	switch count, err := git("-C", dir, "rev-list", "--count", ref+"..HEAD"); {
	case !gitOK("-C", dir, "rev-parse", "-q", "--verify", ref+"^{commit}"):
		add(false, "commits not pushed: unknown (no origin/%s)", branch)
	case err != nil:
		add(false, "commits not pushed: unknown (%v)", err)
	case strings.TrimSpace(count) != "0":
		add(true, "commits not pushed: %s (topictree sync --store %s pushes them)", strings.TrimSpace(count), name)
	}
	if exists(filepath.Join(tt, "journal")) {
		add(true, "an interrupted write (the next write in the store repairs it)")
	}
	if exists(filepath.Join(tt, "placing")) {
		add(true, "an interrupted sync (topictree sync --store %s finishes it)", name)
	}
	if exists(filepath.Join(tt, "unplaced")) {
		add(true, "files committed but not yet written in the store folder (the next write in the store tries again)")
	}
	return out
}

// reportUpgradeBlocks says what the checks found. Work in progress stops the
// upgrade, unless force; a confirmed proposal it stops stays. A rollback (to
// names a version older than this program) and an upgrade with --backup back
// the config file up first, so force does not help them where that file is why
// the checks could not be made.
func reportUpgradeBlocks(blocks []storeBlock, force, backup bool, proposal, to, again string) {
	var stops, notes []string
	unmade := false // the checks themselves could not be made: no store is named
	for _, b := range blocks {
		l := fmt.Sprintf("  store %s (%s): %s", b.name, b.dir, b.why)
		if b.name == "" {
			l = "  " + b.why
			unmade = unmade || b.blocking
		}
		if b.blocking {
			stops = append(stops, l)
		} else {
			notes = append(notes, l)
		}
	}
	noted := ""
	if len(notes) > 0 {
		noted = "\nNoted, not in the way:\n" + strings.Join(notes, "\n")
	}
	rollback := to != "" && versionLess(to, version)
	switch {
	case len(stops) > 0 && (!force || unmade && (rollback || backup)):
		next := "Settle it and run " + again + " again, or run " + again + " --force to go past the checks."
		if proposal != "" {
			next = "The proposal stays: settle it and confirm the proposal again, or drop it with topictree discard " + proposal + " and propose " + again + " --force."
		}
		if unmade && (rollback || backup) {
			what := "for a rollback"
			if !rollback {
				what = "with --backup"
			}
			next = "Settle it and run the command again; --force does not pass this " + what + ", which backs the config file up first."
			if proposal != "" {
				next = "The proposal stays: settle it and confirm the proposal again."
			}
		}
		head := "the before-upgrade checks found work in progress, so nothing is upgraded:"
		if unmade {
			head = "the before-upgrade checks could not be made, so nothing is upgraded:"
		}
		die("%s\n%s%s\n%s The program is unchanged.", head, strings.Join(stops, "\n"), noted, next)
	case len(stops) > 0:
		head := "The before-upgrade checks found work in progress; going on past it (--force):"
		if unmade {
			head = "The before-upgrade checks could not be made; going on past them (--force):"
		}
		say("%s\n%s%s", head, strings.Join(stops, "\n"), noted)
	case len(notes) > 0:
		say("The before-upgrade checks noted, not in the way:\n%s", strings.Join(notes, "\n"))
	}
}
