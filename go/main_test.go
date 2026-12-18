package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"topictree/internal/gitrun"
)

// TestMain gives the unit tests a HOME, config folders and Claude Code folder
// of their own: TopicTree's config file lies under them (macOS: under HOME),
// and a test once left files in the machine's own. git does not look above the temporary folder
// either, so a TMPDIR inside a repository does not lend the tests that
// repository (see TestSyncStopFile).
func TestMain(m *testing.M) {
	if os.Getenv(testProgramVar) != "" && (len(os.Args) < 2 || !strings.HasPrefix(os.Args[1], "-test.")) {
		os.Exit(runAsProgram(os.Args[1:]))
	}
	os.Exit(runIsolated(m))
}

// testRoot is the run's own temporary folder, removed when the run ends;
// origEnv is the environment the run started with, before TestMain gave it a
// HOME of its own (a child go build needs the machine's caches).
var (
	testRoot string
	origEnv  []string
)

func runIsolated(m *testing.M) int {
	origEnv = os.Environ()
	root, err := os.MkdirTemp("", "topictree-unit-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(root)
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	for k, sub := range map[string]string{
		"HOME":              "home",
		"XDG_CONFIG_HOME":   "home/.config",
		"APPDATA":           "appdata",
		"CLAUDE_CONFIG_DIR": "claude",
	} {
		p := filepath.Join(root, sub)
		if err := os.MkdirAll(p, 0o755); err != nil {
			panic(err)
		}
		os.Setenv(k, p)
	}
	if tmp, err := filepath.EvalSymlinks(os.TempDir()); err == nil {
		os.Setenv("GIT_CEILING_DIRECTORIES", tmp)
	}
	// every variable agentShell recognises, so that a run inside an agent's
	// shell tests what a run outside one does
	unset := append([]string{"TT_STORE_DIR", "CLAUDE_CODE_SESSION_ID", "CODEX_THREAD_ID", "TOPICTREE_JOB", "TOPICTREE_DEBUG", internalVar, commandByVar, commandDepthVar, commandStoreVar}, agentVars...)
	for _, k := range unset {
		os.Unsetenv(k)
	}
	copiesAt = filepath.Join(root, "copies")
	testRoot = root
	return m.Run()
}

// The release workflow reads the version from main.go with
// sed -n 's/^\tversion *= *"\([^"]*\)".*/\1/p'; the same expression must
// still find exactly the program's version.
func TestVersionLineReadable(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^\tversion *= *"([^"]*)"`).FindAllSubmatch(src, -1)
	if len(m) != 1 || string(m[0][1]) != version {
		t.Fatalf("the release workflow's expression finds %d lines, %q; want one, %q", len(m), m, version)
	}
}

// git sets repository variables for its own hooks, so a hook call keeps every
// one of gitrun.RepoEnv; any other call drops them before it does anything.
func TestHookKeepsRepoEnvOthersDropIt(t *testing.T) {
	isolateConfig(t)
	setAll := func() {
		for _, k := range gitrun.RepoEnv {
			t.Setenv(k, "/no/such/place")
		}
	}
	left := func() []string {
		var out []string
		for _, k := range gitrun.RepoEnv {
			if os.Getenv(k) != "" {
				out = append(out, k)
			}
		}
		return out
	}
	callOf := func(args ...string) {
		t.Helper()
		captureStd(t)
		oldCall, oldDir, oldEnv, oldRules := call, startDir, callerEnv, rulesCall
		defer func() { call, startDir, callerEnv, rulesCall = oldCall, oldDir, oldEnv, oldRules }()
		run(args) // the unknown hook word refuses; the variables are judged afterwards
	}
	setAll()
	callOf("hook", "no-such-hook")
	if got := left(); len(got) != len(gitrun.RepoEnv) {
		t.Errorf("a hook call kept only %v of %v", got, gitrun.RepoEnv)
	}
	setAll()
	callOf("version")
	if got := left(); len(got) != 0 {
		t.Errorf("a version call kept %v", got)
	}
}
