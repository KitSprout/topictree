package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A section of the config file that names no folder does not keep a short
// command: it is no store on this machine.
func TestDeinitDefaultWordIgnoresSectionWithoutFolder(t *testing.T) {
	m, _ := deinitMachine(t)
	cfg := filepath.Join(m.configDir(), "config")
	b, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, l := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(l) != "command = ttm" {
			kept = append(kept, l)
		}
	}
	text := strings.Join(kept, "\n") + "\n[store \"ghost\"]\ncommand = ttm\n"
	if err := os.WriteFile(cfg, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	out, errOut, code := m.run("", nil, "deinit", "--store", "main")
	if code != 0 {
		t.Fatalf("deinit gave %d:\n%s%s", code, out, errOut)
	}
	if !strings.Contains(out, "Removed the command ttm ") {
		t.Errorf("the command ttm stayed:\n%s", out)
	}
}
