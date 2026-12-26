//go:build upgradetest

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The upgrade from, and the rollback to, a real earlier program: the program
// is built with the upgradetest tag (a release build has no test hooks) and
// TT_TEST_PREV_BINARY names it; it is a release built from its tag, or this
// source labelled with an older version. It runs the upgrade (it is the
// caller of upgrade --finish, with the protocol it has always used); the
// other side is a build of this source labelled 0.99.0.

var prevVersionLine = regexp.MustCompile(`^topictree ([0-9]+)\.([0-9]+)\.([0-9]+) \(source `)

// realPrev is the earlier program's path, bytes and version, or skips the
// test. The version is the one the program names; a program that names none
// of the form <n>.<n>.<n>, or one not older than 0.99.0, fails the test.
func realPrev(t *testing.T) (string, []byte, string) {
	t.Helper()
	path := os.Getenv("TT_TEST_PREV_BINARY")
	if path == "" {
		t.Skip("TT_TEST_PREV_BINARY names no earlier program")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(path, "version").Output()
	if err != nil {
		t.Fatalf("%s: version failed: %v %q", path, err, out)
	}
	m := prevVersionLine.FindStringSubmatch(string(out))
	if m == nil {
		t.Fatalf("%s names no version of the form <n>.<n>.<n>: %q", path, out)
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	if major != 0 || minor >= 99 {
		t.Fatalf("%s is topictree %s.%s.%s, which is not older than 0.99.0", path, m[1], m[2], m[3])
	}
	return path, data, m[1] + "." + m[2] + "." + m[3]
}

// installReal puts the earlier program at the machine's program file.
func (m *e2eMachine) installReal(data []byte) {
	m.t.Helper()
	if err := os.WriteFile(m.prog, data, 0o755); err != nil {
		m.t.Fatal(err)
	}
}

func TestE2EUpgradeRealPrev(t *testing.T) {
	_, data, prev := realPrev(t)
	t.Run("upgrade", func(t *testing.T) {
		m := newE2E(t, "0.99.0", "0.99.0")
		m.installReal(data)
		work, home := m.store("work"), m.store("home")
		if out, code := m.run(m.prog, nil, "setup", "claude"); code != 0 {
			t.Fatalf("setup claude gave %d:\n%s", code, out)
		}
		out, code := m.run(m.prog, nil, "upgrade")
		if code != 0 {
			t.Fatalf("upgrade gave %d:\n%s", code, out)
		}
		for _, want := range []string{"Replaced ", " with topictree 0.99.0 (it was topictree " + prev + ").", "The upgrade to topictree 0.99.0 is finished."} {
			if !strings.Contains(out, want) {
				t.Errorf("upgrade did not say %q:\n%s", want, out)
			}
		}
		m.holds("0.99.0")
		if exists(filepath.Join(m.configDir(), "upgrade-token")) {
			t.Error("the token file stayed")
		}
		m.storesRun("0.99.0", work, home)
		if m.skillVersion() != "topictree 0.99.0\n" {
			t.Errorf("the skill is %q:\n%s", m.skillVersion(), out)
		}
		m.says(m.shortCmd("tt"), "0.99.0")
	})
	// a store whose program copy cannot be written is named by the finishing
	// run, which exits 1 and says what is left itself
	t.Run("one store cannot be written", func(t *testing.T) {
		m := newE2E(t, "0.99.0", "0.99.0")
		m.installReal(data)
		work, home := m.store("work"), m.store("home")
		copyAt := filepath.Join(work, ".git", "topictree", "topictree")
		if err := os.RemoveAll(copyAt); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(copyAt, 0o755); err != nil {
			t.Fatal(err)
		}
		out, code := m.run(m.prog, nil, "upgrade")
		if code != 1 {
			t.Fatalf("upgrade gave %d, want 1:\n%s", code, out)
		}
		if !strings.Contains(out, "Store work: could not give its hooks") {
			t.Errorf("the output has no line for store work:\n%s", out)
		}
		if strings.Contains(out, "To finish the upgrade, run with the new program:") {
			t.Errorf("a partial finish was given the steps of a refusal:\n%s", out)
		}
		m.storesRun("0.99.0", home)
		if exists(filepath.Join(m.configDir(), "upgrade-token")) {
			t.Error("the token file stayed")
		}
	})
}

func TestE2ERollbackToRealPrev(t *testing.T) {
	_, data, prev := realPrev(t)
	m := newE2E(t, "0.99.0", "0.99.0")
	m.rel.set(prev, data)
	m.install("0.99.0")
	work, home := m.store("work"), m.store("home")
	if out, code := m.run(m.prog, nil, "setup", "claude"); code != 0 {
		t.Fatalf("setup claude gave %d:\n%s", code, out)
	}
	out, code := m.run(m.prog, nil, "upgrade", "--version", prev)
	if code != 0 {
		t.Fatalf("the rollback to %s gave %d:\n%s", prev, code, out)
	}
	if b, err := os.ReadFile(m.prog); err != nil || string(b) != string(data) {
		t.Errorf("the program file is not the earlier program (%v)", err)
	}
	if exists(filepath.Join(m.configDir(), "upgrade-token")) {
		t.Error("the token file stayed")
	}
	for _, d := range []string{work, home} {
		if s := m.stamp(d); !strings.HasPrefix(s, prev+" ") {
			t.Errorf("%s's hooks run %q; want topictree %s", d, s, prev)
		}
	}
}
