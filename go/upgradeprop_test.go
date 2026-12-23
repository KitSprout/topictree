package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"topictree/internal/userconf"
)

const testSum = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// upgradeMachine gives a test a machine of its own with no config file and
// no store, running topictree <running>, and a call state of its own.
func upgradeMachine(t *testing.T, running string) {
	t.Helper()
	isolateConfig(t)
	t.Setenv(storeDirEnv, "")
	t.Setenv(commandDepthVar, "")
	wasVersion, wasSt, wasCache, wasPrint, wasCall := version, st, chosenCache, printStore, callStore
	version, st, chosenCache, printStore = running, &State{}, nil, ""
	callStore.name, callStore.given = "", false
	t.Cleanup(func() {
		version, st, chosenCache, printStore, callStore = wasVersion, wasSt, wasCache, wasPrint, wasCall
	})
}

// stubUpgradeRun stands in for the run a confirmed upgrade proposal hands
// over to, and returns the proposals it was given.
func stubUpgradeRun(t *testing.T) *[]*upgradeProposal {
	t.Helper()
	var got []*upgradeProposal
	was := upgradeFromProposal
	upgradeFromProposal = func(p *upgradeProposal) int { got = append(got, p); return 0 }
	t.Cleanup(func() { upgradeFromProposal = was })
	return &got
}

func saveTestUpgrade(t *testing.T, p upgradeProposal) *upgradeProposal {
	t.Helper()
	if p.SHA256 == "" {
		p.SHA256 = testSum
	}
	if err := saveUpgradeProposal(&p); err != nil {
		t.Fatal(err)
	}
	return &p
}

func upgradeFile(p *upgradeProposal) string { return filepath.Join(upgradeProposalDir(), p.ID) }

func gone(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Lstat(path)
	return errors.Is(err, fs.ErrNotExist)
}

// dispatchCaptured runs one command as main does, with its output and exit code.
func dispatchCaptured(t *testing.T, cmd string, rest ...string) (string, int, string) {
	t.Helper()
	o, _ := captureStd(t)
	code, kind := 0, ""
	func() {
		defer func() {
			if r := recover(); r != nil {
				e, ok := r.(exitErr)
				if !ok {
					panic(r)
				}
				code, kind = e.code, e.kind
				o.WriteString(e.msg)
			}
		}()
		code = dispatch(cmd, rest)
	}()
	return o.String(), code, kind
}

func TestUpgradeProposalRoundTrip(t *testing.T) {
	upgradeMachine(t, "0.14.0")
	p := saveTestUpgrade(t, upgradeProposal{From: "0.14.0", To: "0.14.1", Session: "abcd1234", Job: "nightly", Backup: true})
	if !reUpgradeID.MatchString(p.ID) {
		t.Fatalf("id %q", p.ID)
	}
	if p.Made == "" {
		t.Error("made not filled in")
	}
	if filepath.Dir(upgradeFile(p)) != filepath.Join(userconf.Dir(), "proposals") {
		t.Errorf("kept at %s", upgradeFile(p))
	}
	got := loadUpgradeProposal(p.ID)
	if got == nil || *got != *p {
		t.Fatalf("loaded %+v, want %+v", got, p)
	}
	if !gone(t, userconf.Path()) {
		t.Error("keeping a proposal wrote the config file")
	}
	skipOnWindows(t, "file modes")
	if fi, _ := os.Stat(upgradeFile(p)); fi.Mode().Perm() != 0o600 {
		t.Errorf("file is %v", fi.Mode().Perm())
	}
	if fi, _ := os.Stat(upgradeProposalDir()); fi.Mode().Perm() != 0o700 {
		t.Errorf("folder is %v", fi.Mode().Perm())
	}
}

func TestUpgradeProposalOneAtATime(t *testing.T) {
	upgradeMachine(t, "0.14.0")
	a := saveTestUpgrade(t, upgradeProposal{From: "0.14.0", To: "0.14.1"})
	other := filepath.Join(upgradeProposalDir(), "notes")
	if err := os.WriteFile(other, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	b := saveTestUpgrade(t, upgradeProposal{From: "0.14.0", To: "0.14.2", Explicit: true})
	if a.ID == b.ID {
		t.Fatal("two proposals share an id")
	}
	if !gone(t, upgradeFile(a)) {
		t.Error("the earlier proposal stayed")
	}
	if w := waitingUpgrade(); w == nil || w.ID != b.ID {
		t.Errorf("waiting %+v, want %s", w, b.ID)
	}
	if gone(t, other) {
		t.Error("a file that is no upgrade proposal was removed")
	}
}

// Should two valid proposal files be present at once (saving keeps one, but
// a file can be put there), the one made last waits, whatever the order of
// their ids.
func TestUpgradeProposalNewestMadeWaits(t *testing.T) {
	upgradeMachine(t, "0.14.0")
	dir := upgradeProposalDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	body := func(made, to string) string {
		return "made " + made + "\nfrom 0.14.0\nto " + to + "\nsha256 " + testSum + "\nexplicit no\nbackup no\nforce no\n"
	}
	// the newer one has the id that sorts last, so an order by id would pick the older
	for id, b := range map[string]string{
		"uffffffffffff": body("2026-12-11T11:00:00", "0.14.2"),
		"u000000000001": body("2026-12-11T10:00:00", "0.14.1"),
	} {
		if err := os.WriteFile(filepath.Join(dir, id), []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if w := waitingUpgrade(); w == nil || w.ID != "uffffffffffff" || w.To != "0.14.2" {
		t.Errorf("waiting %+v, want uffffffffffff (made 11:00, to 0.14.2)", w)
	}
}

// A proposal file that is a link, or has a second name, is refused at confirm
// as no proposal, and never reaches the run.
func TestConfirmUpgradeRefusesLinkedProposal(t *testing.T) {
	needSymlink(t)
	for _, kind := range []string{"symbolic link", "second name"} {
		upgradeMachine(t, "0.14.0")
		got := stubUpgradeRun(t)
		p := saveTestUpgrade(t, upgradeProposal{From: "0.14.0", To: "0.14.1"})
		b, err := os.ReadFile(upgradeFile(p))
		if err != nil {
			t.Fatal(err)
		}
		elsewhere := filepath.Join(t.TempDir(), "elsewhere")
		if err := os.WriteFile(elsewhere, b, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(upgradeFile(p)); err != nil {
			t.Fatal(err)
		}
		if kind == "symbolic link" {
			err = os.Symlink(elsewhere, upgradeFile(p))
		} else {
			err = os.Link(elsewhere, upgradeFile(p))
		}
		if err != nil {
			t.Fatal(err)
		}
		out, code, _ := dispatchCaptured(t, "confirm", p.ID, p.text())
		if code != 1 || !strings.Contains(out, "no upgrade proposal "+p.ID+" waits on this machine") {
			t.Errorf("%s: confirm gave %d %q", kind, code, out)
		}
		if len(*got) != 0 {
			t.Errorf("%s: the run was reached with %+v", kind, *got)
		}
	}
}

// A proposal file changed behind TopicTree's back is no proposal.
func TestUpgradeProposalTampered(t *testing.T) {
	upgradeMachine(t, "0.14.0")
	got := stubUpgradeRun(t)
	good := "made 2026-12-11T10:00:00\nfrom 0.14.0\nto 0.14.1\nsha256 " + testSum + "\nexplicit no\nbackup no\nforce no\n"
	for name, body := range map[string]string{
		"good":            good,
		"bad version":     strings.Replace(good, "to 0.14.1", "to 0.14", 1),
		"v version":       strings.Replace(good, "to 0.14.1", "to v0.14.1", 1),
		"bad from":        strings.Replace(good, "from 0.14.0", "from latest", 1),
		"short checksum":  strings.Replace(good, testSum, testSum[:40], 1),
		"no checksum":     strings.Replace(good, "sha256 "+testSum+"\n", "", 1),
		"upper checksum":  strings.Replace(good, testSum, strings.ToUpper(testSum), 1),
		"bad flag":        strings.Replace(good, "explicit no", "explicit maybe", 1),
		"unknown key":     good + "mirror https://example.com/topictree\n",
		"bad made":        strings.Replace(good, "made 2026-12-11T10:00:00", "made yesterday", 1),
		"no made":         strings.Replace(good, "made 2026-12-11T10:00:00\n", "", 1),
		"bad job":         good + "job Nightly Run\n",
		"session control": good + "session ab\x1b[2Jcd\n",
		// a file past the size read is refused whole, not cut: cut at 4096
		// bytes, its "to 0.14.10" would read as 0.14.1
		"oversized": strings.Replace(good, "to 0.14.1\n", "", 1) +
			strings.Repeat("\n", 4096-len(strings.Replace(good, "to 0.14.1\n", "", 1))-len("to 0.14.1")) + "to 0.14.10\n",
	} {
		upgradeMachine(t, "0.14.0")
		dir := upgradeProposalDir()
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		id := "u0123456789ab"
		if err := os.WriteFile(filepath.Join(dir, id), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		p := loadUpgradeProposal(id)
		if (p != nil) != (name == "good") {
			t.Errorf("%s: loaded %+v", name, p)
		}
		if name == "good" {
			continue
		}
		if w := waitingUpgrade(); w != nil {
			t.Errorf("%s: waiting %+v", name, w)
		}
		out, code, _ := dispatchCaptured(t, "confirm", id, "upgrade topictree from 0.14.0 to 0.14.1")
		if code != 1 || !strings.Contains(out, "no upgrade proposal "+id) {
			t.Errorf("%s: confirm gave %d %q", name, code, out)
		}
	}
	if len(*got) != 0 {
		t.Fatalf("a tampered proposal reached the run: %+v", *got)
	}

	// links: the file, a file with a second name, the folder
	upgradeMachine(t, "0.14.0")
	p := saveTestUpgrade(t, upgradeProposal{From: "0.14.0", To: "0.14.1"})
	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	b, _ := os.ReadFile(upgradeFile(p))
	if err := os.WriteFile(elsewhere, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(upgradeFile(p)); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(elsewhere, upgradeFile(p)); err != nil {
		t.Fatal(err)
	}
	if q := loadUpgradeProposal(p.ID); q != nil {
		t.Errorf("a file with a second name loaded: %+v", q)
	}
	if err := os.Remove(upgradeFile(p)); err != nil {
		t.Fatal(err)
	}
	needSymlink(t)
	if err := os.Symlink(elsewhere, upgradeFile(p)); err != nil {
		t.Fatal(err)
	}
	if q := loadUpgradeProposal(p.ID); q != nil {
		t.Errorf("a link loaded: %+v", q)
	}
	if err := os.RemoveAll(upgradeProposalDir()); err != nil {
		t.Fatal(err)
	}
	real := t.TempDir()
	if err := os.WriteFile(filepath.Join(real, p.ID), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, upgradeProposalDir()); err != nil {
		t.Fatal(err)
	}
	if q := loadUpgradeProposal(p.ID); q != nil {
		t.Errorf("a proposal in a linked folder loaded: %+v", q)
	}
	if err := saveUpgradeProposal(&upgradeProposal{From: "0.14.0", To: "0.14.1", SHA256: testSum}); err == nil {
		t.Error("a proposal was kept through a linked folder")
	}
}

func TestUpgradeProposalText(t *testing.T) {
	for _, c := range []struct {
		p    upgradeProposal
		want string
	}{
		{upgradeProposal{From: "0.14.0", To: "0.14.1"}, "upgrade topictree from 0.14.0 to 0.14.1"},
		{upgradeProposal{From: "0.14.0", To: "0.13.2", Explicit: true}, "downgrade topictree from 0.14.0 to 0.13.2, making a backup first"},
		{upgradeProposal{From: "0.14.0", To: "0.14.10", Backup: true}, "upgrade topictree from 0.14.0 to 0.14.10, making a backup first"},
		{upgradeProposal{From: "0.14.0", To: "0.15.0", Force: true}, "upgrade topictree from 0.14.0 to 0.15.0, past the before-upgrade checks"},
		{upgradeProposal{From: "0.14.1", To: "0.14.0", Explicit: true, Backup: true, Force: true}, "downgrade topictree from 0.14.1 to 0.14.0, making a backup first, past the before-upgrade checks"},
		{upgradeProposal{From: "0.14.1", To: "0.14.1", Explicit: true}, "reinstall topictree 0.14.1"},
		{upgradeProposal{From: "0.14.1", To: "0.14.1", Explicit: true, Backup: true}, "reinstall topictree 0.14.1, making a backup first"},
	} {
		if got := c.p.text(); got != c.want {
			t.Errorf("%+v: %q, want %q", c.p, got, c.want)
		}
	}
}

func TestConfirmUpgradeTextMismatch(t *testing.T) {
	upgradeMachine(t, "0.14.0")
	got := stubUpgradeRun(t)
	p := saveTestUpgrade(t, upgradeProposal{From: "0.14.0", To: "0.14.1", Backup: true})
	out, code, _ := dispatchCaptured(t, "confirm", p.ID, "upgrade topictree from 0.14.0 to 0.14.1")
	if code != 1 || !strings.Contains(out, "nothing is confirmed") ||
		!strings.Contains(out, "topictree confirm "+p.ID+" 'upgrade topictree from 0.14.0 to 0.14.1, making a backup first'") {
		t.Errorf("confirm gave %d %q", code, out)
	}
	if gone(t, upgradeFile(p)) {
		t.Error("a mismatched text dropped the proposal")
	}
	if len(*got) != 0 {
		t.Error("a mismatched text reached the run")
	}
	if out, code, _ := dispatchCaptured(t, "confirm", p.ID); code != 1 || !strings.Contains(out, "takes a proposal's id and its text") {
		t.Errorf("confirm without a text gave %d %q", code, out)
	}
}

func TestConfirmUpgradeFromMoved(t *testing.T) {
	upgradeMachine(t, "0.14.1")
	got := stubUpgradeRun(t)
	p := saveTestUpgrade(t, upgradeProposal{From: "0.14.0", To: "0.14.2"})
	out, code, kind := dispatchCaptured(t, "confirm", p.ID, p.text())
	want := "proposal " + p.ID + " can no longer be made: it was made by topictree 0.14.0, and this is topictree 0.14.1. It is dropped; the program is unchanged."
	if code != 1 || out != want || kind != kindDropped {
		t.Errorf("confirm gave %d %q %q, want %q", code, out, kind, want)
	}
	if !gone(t, upgradeFile(p)) {
		t.Error("the proposal stayed")
	}
	if len(*got) != 0 {
		t.Error("it reached the run")
	}
}

// A proposal for a version at or below the running one is dropped, unless
// it named its version; one that can be made reaches the run, with no store
// and no config file on the machine.
func TestConfirmUpgradeStale(t *testing.T) {
	for _, c := range []struct {
		p     upgradeProposal
		stale bool
	}{
		{upgradeProposal{From: "0.14.1", To: "0.14.1"}, true},
		{upgradeProposal{From: "0.14.1", To: "0.14.0"}, true},
		{upgradeProposal{From: "0.14.1", To: "0.14.0", Explicit: true}, false},
		{upgradeProposal{From: "0.14.1", To: "0.14.1", Explicit: true}, false},
		{upgradeProposal{From: "0.14.1", To: "0.14.2"}, false},
	} {
		upgradeMachine(t, "0.14.1")
		got := stubUpgradeRun(t)
		p := saveTestUpgrade(t, c.p)
		out, code, kind := dispatchCaptured(t, "confirm", p.ID, p.text())
		if c.stale {
			want := "proposal " + p.ID + " can no longer be made: topictree 0.14.1 is at or past " + p.To + ". It is dropped; the program is unchanged."
			if code != 1 || out != want || kind != kindDropped {
				t.Errorf("%+v: confirm gave %d %q %q, want %q", c.p, code, out, kind, want)
			}
			if !gone(t, upgradeFile(p)) {
				t.Errorf("%+v: the proposal stayed", c.p)
			}
			if len(*got) != 0 {
				t.Errorf("%+v: it reached the run", c.p)
			}
			continue
		}
		if code != 0 || len(*got) != 1 || *(*got)[0] != *p {
			t.Errorf("%+v: confirm gave %d %q, run given %+v", c.p, code, out, *got)
		}
		if !gone(t, userconf.Path()) {
			t.Errorf("%+v: confirm wrote the config file", c.p)
		}
	}
}

// A proposal edited to name a version below the oldest one upgrade goes back
// to is refused at the confirm and dropped, as upgrade --version refuses it;
// status says it can no longer be made.
func TestConfirmUpgradeBelowFloor(t *testing.T) {
	upgradeMachine(t, "0.14.1")
	got := stubUpgradeRun(t)
	p := saveTestUpgrade(t, upgradeProposal{From: "0.14.1", To: "0.12.0", Explicit: true})
	if out, code, _ := dispatchCaptured(t, "status", p.ID); code != 1 || !strings.Contains(out, "can no longer be made: topictree 0.12.0 is older than 0.13.0") {
		t.Errorf("status gave %d %q", code, out)
	}
	out, code, kind := dispatchCaptured(t, "confirm", p.ID, p.text())
	want := "proposal " + p.ID + " can no longer be made: topictree 0.12.0 is older than 0.13.0, the oldest version topictree upgrade goes back to. It is dropped; the program is unchanged."
	if code != 1 || out != want || kind != kindDropped {
		t.Errorf("confirm gave %d %q %q, want %q", code, out, kind, want)
	}
	if !gone(t, upgradeFile(p)) {
		t.Error("the proposal stayed")
	}
	if len(*got) != 0 {
		t.Error("it reached the run")
	}
}

// What a proposal file could not hold is never kept: a job's name that is
// not a name, a session with control characters.
func TestUpgradeProposalSaveRefuses(t *testing.T) {
	upgradeMachine(t, "0.14.0")
	for _, p := range []upgradeProposal{
		{From: "0.14.0", To: "0.14.1", SHA256: testSum, Job: "Nightly Run"},
		{From: "0.14.0", To: "0.14.1", SHA256: testSum, Session: "ab\x1bcd"},
		{From: "0.14.0", To: "0.14.1", SHA256: testSum, Made: "yesterday"},
	} {
		if err := saveUpgradeProposal(&p); err == nil {
			t.Errorf("kept %+v", p)
		}
	}
	if w := waitingUpgrade(); w != nil {
		t.Errorf("waiting %+v", w)
	}
}

func TestDiscardUpgradeNoStore(t *testing.T) {
	upgradeMachine(t, "0.14.0")
	p := saveTestUpgrade(t, upgradeProposal{From: "0.14.0", To: "0.14.1"})
	out, code, _ := dispatchCaptured(t, "discard", p.ID)
	if code != 0 || out != "Discarded upgrade proposal "+p.ID+" (upgrade topictree from 0.14.0 to 0.14.1); nothing was changed.\n" {
		t.Errorf("discard gave %d %q", code, out)
	}
	if !gone(t, upgradeFile(p)) {
		t.Error("the proposal stayed")
	}
	if !gone(t, userconf.Path()) {
		t.Error("discard wrote the config file")
	}
	out, code, _ = dispatchCaptured(t, "discard", p.ID)
	if code != 1 || out != "no upgrade proposal "+p.ID+" waits on this machine; topictree status lists the one that does. Nothing written." {
		t.Errorf("discard again gave %d %q", code, out)
	}
}

func TestStatusListsUpgrade(t *testing.T) {
	upgradeMachine(t, "0.14.0")
	out, _, _ := dispatchCaptured(t, "status")
	if strings.Contains(out, "upgrade proposal") {
		t.Errorf("status with none waiting: %q", out)
	}
	p := saveTestUpgrade(t, upgradeProposal{From: "0.14.0", To: "0.14.1", Job: "nightly"})
	line := func(out string) string {
		first, _, _ := strings.Cut(out, "\n")
		return first
	}
	check := func(what, out string) {
		t.Helper()
		l := line(out)
		if !strings.HasPrefix(l, "upgrade proposal waiting: "+p.ID+" (upgrade topictree from 0.14.0 to 0.14.1, made "+p.Made+", ") ||
			!strings.HasSuffix(l, ", by the job nightly); topictree status "+p.ID+" shows it") {
			t.Errorf("%s: %q", what, out)
		}
	}
	// no store saved: the line comes before the refusal
	out, code, _ := dispatchCaptured(t, "status")
	check("no store", out)
	if code != 1 {
		t.Errorf("no store: exit %d", code)
	}
	// two stores, no primary
	if _, err := userconf.Update(func(f *userconf.File) error {
		f.PutStore(userconf.Store{Name: "a", Folder: filepath.Join(t.TempDir(), "a")})
		f.PutStore(userconf.Store{Name: "b", Folder: filepath.Join(t.TempDir(), "b")})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	st, chosenCache = &State{}, nil
	out, _, _ = dispatchCaptured(t, "status")
	check("two stores", out)

	// status <id>, still with no primary
	st, chosenCache = &State{}, nil
	out, code, _ = dispatchCaptured(t, "status", p.ID)
	for _, want := range []string{
		"upgrade proposal " + p.ID + ": upgrade topictree from 0.14.0 to 0.14.1\n",
		"made " + p.Made + " (",
		"by the job nightly",
		"checksum " + testSum,
		"topictree confirm " + p.ID + " 'upgrade topictree from 0.14.0 to 0.14.1'\n",
		"To drop it: topictree discard " + p.ID + "\n",
	} {
		if code != 0 || !strings.Contains(out, want) {
			t.Errorf("status <id> gave %d, lacks %q:\n%s", code, want, out)
		}
	}

	// one that can no longer be made says so, and stays
	version = "0.14.1"
	out, code, _ = dispatchCaptured(t, "status", p.ID)
	if code != 1 || !strings.Contains(out, "It can no longer be made: it was made by topictree 0.14.0, and this is topictree 0.14.1. topictree confirm drops it when it is run; topictree discard "+p.ID+" drops it now.") {
		t.Errorf("stale status <id> gave %d %q", code, out)
	}
	if gone(t, upgradeFile(p)) {
		t.Error("status dropped the proposal")
	}

	// plain status says so too, and names the command that drops it; the
	// line is the machine's, so no store is named, however many stores there
	// are or which one is chosen
	staleLine := func(p *upgradeProposal, why string) string {
		return "upgrade proposal waiting: " + p.ID + " (" + p.text() + ", " + p.madeLine(true) + "); it can no longer be made: " + why + " topictree discard " + p.ID + " drops it."
	}
	for _, store := range []string{"", "a"} {
		printStore = store
		st, chosenCache = &State{}, nil
		out, _, _ = dispatchCaptured(t, "status")
		want := staleLine(p, "it was made by topictree 0.14.0, and this is topictree 0.14.1.")
		if line(out) != want {
			t.Errorf("stale line (store %q): %q, want %q", store, line(out), want)
		}
	}
	printStore = ""

	// the other two reasons, each with a proposal that reaches it
	for _, row := range []struct {
		name, running string
		p             upgradeProposal
		why           string
	}{
		{"at or past", "0.14.1", upgradeProposal{From: "0.14.1", To: "0.14.1"}, "topictree 0.14.1 is at or past 0.14.1."},
		{"too old", "0.14.1", upgradeProposal{From: "0.14.1", To: "0.12.0", Explicit: true}, "topictree 0.12.0 is older than " + oldestRollback + ", the oldest version topictree upgrade goes back to."},
	} {
		if err := os.Remove(upgradeFile(p)); err != nil && !gone(t, upgradeFile(p)) {
			t.Fatal(err)
		}
		q := saveTestUpgrade(t, row.p)
		st, chosenCache = &State{}, nil
		out, _, _ = dispatchCaptured(t, "status")
		if line(out) != staleLine(q, row.why) {
			t.Errorf("%s: %q, want %q", row.name, line(out), staleLine(q, row.why))
		}
		if err := os.Remove(upgradeFile(q)); err != nil {
			t.Fatal(err)
		}
		p = q
	}
}

// The staged program's version line is checked against the start of what
// topictree version prints: the two are one format.
func TestVersionLineStartsAsStagedCheckWants(t *testing.T) {
	o, _ := captureStd(t)
	dispatch("version", nil)
	if !strings.HasPrefix(o.String(), versionPrefix(version)) || !strings.HasPrefix(versionPrefix("1.2.3"), "topictree 1.2.3 ") {
		t.Errorf("topictree version prints %q; the staged check wants %q", o.String(), versionPrefix(version))
	}
}
