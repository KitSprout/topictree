//go:build upgradetest

package main

import (
	"os"
	"strings"
	"testing"
	"topictree/internal/userconf"
)

// aheadStore is a saved store whose branch holds a commit its remote lacks:
// work in progress that stops an upgrade.
func aheadStore(t *testing.T) {
	t.Helper()
	dir := blockerStore(t, "work")
	gitIn(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "two")
}

// The refusal prints the call as it was typed, so that what it says to run asks
// for the same version and keeps the backup, and --force goes past the checks
// of that call and not of another.
func TestUpgradeStopPrintsTheCallAsTyped(t *testing.T) {
	for _, tc := range []struct{ args, call string }{
		{"upgrade", "topictree upgrade"},
		{"upgrade --backup", "topictree upgrade --backup"},
		{"upgrade --version 0.14.1", "topictree upgrade --version 0.14.1"},
		{"upgrade --version 0.13.9", "topictree upgrade --version 0.13.9"},
		{"upgrade --version 0.13.9 --backup", "topictree upgrade --version 0.13.9 --backup"},
	} {
		t.Run(tc.args, func(t *testing.T) {
			b := newUpgradeBench(t, "0.14.0", "0.14.1", "0.14.1", "0.13.9")
			aheadStore(t)
			f := strings.Fields(tc.args)
			out, _, code, _ := upgradeCall(t, f[0], f[1:]...)
			want := "Settle it and run " + tc.call + " again, or run " + tc.call + " --force to go past the checks. The program is unchanged."
			if code != 1 || !strings.HasSuffix(out, "\n"+want) {
				t.Errorf("%s gave %d %q\nwant it to end with %q", tc.args, code, out, want)
			}
			b.unchanged(t)
		})
	}
}

// A proposal that the checks stop, when it is proposed and when it is
// confirmed, names the same call, with --force, for the person to propose again.
func TestUpgradeProposalStopPrintsTheCallAsTyped(t *testing.T) {
	for _, args := range [][]string{{"--version", "0.13.9"}, {"--version", "0.13.9", "--backup"}, {"--backup"}} {
		call := strings.Join(append([]string{"topictree", "upgrade"}, args...), " ")
		t.Run(call, func(t *testing.T) {
			b := newUpgradeBench(t, "0.14.0", "0.14.1", "0.14.1", "0.13.9")
			p := proposeAsAssistant(t, args...)
			aheadStore(t)
			out, _, code, _ := upgradeCall(t, "confirm", p.ID, p.text())
			want := "The proposal stays: settle it and confirm the proposal again, or drop it with topictree discard " + p.ID + " and propose " + call + " --force. The program is unchanged."
			if code != 1 || !strings.HasSuffix(out, "\n"+want) {
				t.Errorf("confirm gave %d %q\nwant it to end with %q", code, out, want)
			}
			if gone(t, upgradeFile(p)) {
				t.Error("the proposal was dropped")
			}
			b.unchanged(t)

			// the same stop at the time of proposing
			t.Setenv("CLAUDECODE", "1")
			out, _, code, _ = upgradeCall(t, "upgrade", args...)
			want = "Settle it and run " + call + " again, or run " + call + " --force to go past the checks. The program is unchanged."
			if code != 1 || !strings.HasSuffix(out, "\n"+want) {
				t.Errorf("propose gave %d %q\nwant it to end with %q", code, out, want)
			}
		})
	}
}

// A rollback with --force whose checks could not be made (the config file
// cannot be read, and a rollback backs it up) stops at the checks, as it does
// without --force, and asks the release host for nothing.
func TestForcedRollbackStopsAtAnUnreadableConfig(t *testing.T) {
	b := newUpgradeBench(t, "0.14.0", "0.14.1", "0.13.9")
	if err := os.Remove(userconf.Path()); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.MkdirAll(userconf.Path(), 0o755); err != nil {
		t.Fatal(err)
	}
	out, _, code, _ := upgradeCall(t, "upgrade", "--version", "0.13.9", "--force")
	if code != 1 || !strings.Contains(out, "could not be made, so nothing is upgraded") ||
		!strings.Contains(out, "--force does not pass this for a rollback") || strings.Contains(out, "going on past") {
		t.Errorf("gave %d %q", code, out)
	}
	if n := b.rel.asked(); n != 0 {
		t.Errorf("%d requests to the release host", n)
	}
	b.unchanged(t)
}

// unreadableConfig makes the config file a folder, which nothing can read or
// back up.
func unreadableConfig(t *testing.T) {
	t.Helper()
	if err := os.Remove(userconf.Path()); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.MkdirAll(userconf.Path(), 0o755); err != nil {
		t.Fatal(err)
	}
}

// An upgrade with --backup backs the config file up first, as a rollback does,
// so --force does not pass a config file that cannot be read for it either:
// the stop offers no --force, makes no request, and a proposal stays.
func TestUpgradeBackupStopsAtAnUnreadableConfig(t *testing.T) {
	const backupEnd = "Settle it and run the command again; --force does not pass this with --backup, which backs the config file up first. The program is unchanged."
	const rollbackEnd = "Settle it and run the command again; --force does not pass this for a rollback, which backs the config file up first. The program is unchanged."
	for _, tc := range []struct {
		name string
		args []string
		end  string
	}{
		{"upgrade", []string{"--backup"}, backupEnd},
		{"upgrade, forced", []string{"--backup", "--force"}, backupEnd},
		{"rollback", []string{"--version", "0.13.9", "--backup"}, rollbackEnd},
		{"rollback, forced", []string{"--version", "0.13.9", "--backup", "--force"}, rollbackEnd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newUpgradeBench(t, "0.14.0", "0.14.1", "0.14.1", "0.13.9")
			unreadableConfig(t)
			out, _, code, _ := upgradeCall(t, "upgrade", tc.args...)
			if code != 1 || !strings.HasSuffix(out, "\n"+tc.end) || strings.Contains(out, "going on past") || strings.Contains(out, "--backup --force") {
				t.Errorf("upgrade %v gave %d %q", tc.args, code, out)
			}
			if n := b.rel.asked(); n != 0 {
				t.Errorf("%d requests to the release host", n)
			}
			b.unchanged(t)
		})
	}
	t.Run("an assistant's proposal", func(t *testing.T) {
		b := newUpgradeBench(t, "0.14.0", "0.14.1", "0.14.1")
		unreadableConfig(t)
		t.Setenv("CLAUDECODE", "1")
		out, _, code, _ := upgradeCall(t, "upgrade", "--backup")
		if code != 1 || !strings.HasSuffix(out, "\n"+backupEnd) || waitingUpgrade() != nil {
			t.Errorf("gave %d %q", code, out)
		}
		b.unchanged(t)
	})
	t.Run("a confirmed proposal", func(t *testing.T) {
		b := newUpgradeBench(t, "0.14.0", "0.14.1", "0.14.1")
		p := proposeAsAssistant(t, "--backup")
		unreadableConfig(t)
		out, _, code, _ := upgradeCall(t, "confirm", p.ID, p.text())
		if code != 1 || !strings.HasSuffix(out, "\nThe proposal stays: settle it and confirm the proposal again. The program is unchanged.") {
			t.Errorf("confirm gave %d %q", code, out)
		}
		if gone(t, upgradeFile(p)) {
			t.Error("the proposal was dropped")
		}
		b.unchanged(t)
	})
}
