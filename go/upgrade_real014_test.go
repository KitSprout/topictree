//go:build upgradetest

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The upgrade from, and the rollback to, a real 0.14.0 program: the program
// is built from the v0.14.0 tag with the upgradetest tag, and TT_TEST_014_BINARY
// names it. It runs the upgrade (it is the caller of upgrade --finish, with the
// protocol it has always used); the other side is a build of this source
// labelled 0.99.0.

// real014 is the real 0.14.0 program's bytes and path, or skips the test.
func real014(t *testing.T) (string, []byte) {
	t.Helper()
	path := os.Getenv("TT_TEST_014_BINARY")
	if path == "" {
		t.Skip("TT_TEST_014_BINARY names no 0.14.0 program")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(path, "version").Output()
	if err != nil || !strings.HasPrefix(string(out), "topictree 0.14.0 (source ") {
		t.Fatalf("%s is no 0.14.0 topictree: %v %q", path, err, out)
	}
	return path, data
}

// installReal puts the real 0.14.0 program at the machine's program file.
func (m *e2eMachine) installReal(data []byte) {
	m.t.Helper()
	if err := os.WriteFile(m.prog, data, 0o755); err != nil {
		m.t.Fatal(err)
	}
}

func TestE2EUpgradeReal014(t *testing.T) {
	_, data := real014(t)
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
		for _, want := range []string{"Replaced ", " with topictree 0.99.0 (it was topictree 0.14.0).", "The upgrade to topictree 0.99.0 is finished."} {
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

func TestE2ERollbackToReal014(t *testing.T) {
	_, data := real014(t)
	m := newE2E(t, "0.99.0", "0.99.0")
	m.rel.set("0.14.0", data)
	m.install("0.99.0")
	work, home := m.store("work"), m.store("home")
	if out, code := m.run(m.prog, nil, "setup", "claude"); code != 0 {
		t.Fatalf("setup claude gave %d:\n%s", code, out)
	}
	out, code := m.run(m.prog, nil, "upgrade", "--version", "0.14.0")
	if code != 0 {
		t.Fatalf("the rollback to 0.14.0 gave %d:\n%s", code, out)
	}
	if b, err := os.ReadFile(m.prog); err != nil || string(b) != string(data) {
		t.Errorf("the program file is not the real 0.14.0 program (%v)", err)
	}
	if exists(filepath.Join(m.configDir(), "upgrade-token")) {
		t.Error("the token file stayed")
	}
	for _, d := range []string{work, home} {
		if s := m.stamp(d); !strings.HasPrefix(s, "0.14.0 ") {
			t.Errorf("%s's hooks run %q; want topictree 0.14.0", d, s)
		}
	}
}
