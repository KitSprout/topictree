package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// init that meets a rewritten remote branch after it set the folder up says
// the folder's files are as they were, not that nothing changed.
func TestInitRewrittenBranchAfterWrites(t *testing.T) {
	m := newUsageMachine(t)
	m.store("main", nil)
	seed := filepath.Join(m.root, "remotes", "main.seed")
	bare := filepath.Join(m.root, "remotes", "main.git")
	m.git("-C", seed, "-c", "user.name=seed", "-c", "user.email=seed@example.invalid", "commit", "-q", "--amend", "--allow-empty", "-m", "rewritten")
	m.git("-C", seed, "push", "-q", "-f", bare, "dev")
	_, errOut, code := m.run("", nil, "init", "--store", "main", "--host", "nas")
	const want = "was rewritten since this store folder last saw it; topictree init does not reuse such a store folder. Move the folder aside and run topictree init into a new or empty folder. The folder's files are as they were."
	if code != 1 || !strings.Contains(errOut, want) || strings.Contains(errOut, "Nothing changed.") {
		t.Errorf("init gave %d:\n%s", code, errOut)
	}
}
