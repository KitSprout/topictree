package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"topictree/internal/userconf"
)

func TestSplitCommandArgs(t *testing.T) {
	for _, tc := range []struct {
		name, short, store string
		args, child        []string
		problem            string
	}{
		{name: "separate store", args: []string{"--store", "home", "x"}, store: "home", child: []string{"x"}},
		{name: "attached store", args: []string{"--store=home", "x"}, store: "home", child: []string{"x"}},
		{name: "delimiter", args: []string{"--", "--store", "x"}, child: []string{"--store", "x"}},
		{name: "after child", args: []string{"x", "--store", "home", "--"}, child: []string{"x", "--store", "home", "--"}},
		{name: "matching short command", short: "home", args: []string{"--store=home", "--", "--store=work"}, store: "home", child: []string{"--store=work"}},
		{name: "short command conflict", short: "home", args: []string{"--store", "work"}, problem: "home"},
		{name: "explicit conflict", args: []string{"--store=home", "--store=work"}, problem: "only one store"},
		{name: "all", args: []string{"--store", "all"}, problem: "--store all"},
		{name: "missing store", args: []string{"--store", "--"}, problem: "needs a store"},
		{name: "empty store", args: []string{"--store="}, problem: "needs a store"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			keepCommandSelection(t)
			callStore.name, callStore.given = tc.short, tc.short != ""
			store, child, err := splitCommandArgs(tc.args)
			if tc.problem != "" {
				if err == nil || !strings.Contains(err.Error(), tc.problem) {
					t.Fatalf("error = %v, want %q", err, tc.problem)
				}
				return
			}
			if err != nil || store != tc.store || !reflect.DeepEqual(child, tc.child) {
				t.Fatalf("got (%q, %q, %v), want (%q, %q, nil)", store, child, err, tc.store, tc.child)
			}
		})
	}
}

func keepCommandSelection(t *testing.T) {
	t.Helper()
	previous, cache, printed := callStore, chosenCache, printStore
	callStore.name, callStore.given, chosenCache, printStore = "", false, nil, ""
	t.Cleanup(func() { callStore, chosenCache, printStore = previous, cache, printed })
}

func TestBuildLaunchPaths(t *testing.T) {
	store, local := t.TempDir(), t.TempDir()
	writeCommandTestFile(t, filepath.Join(store, "scripts", "test"), "store")
	writeCommandTestFile(t, filepath.Join(local, "scripts", "test"), "local")
	writeCommandTestFile(t, filepath.Join(store, "site", "nested", "page"), "page")
	child := []string{"with spaces", "", "a\nb", "-x"}
	c := userCommand{Word: "preview", Source: "repository", File: "settings/commands.yaml", Run: []string{"./scripts/test", "fixed"}, Cwd: "site/nested", Env: map[string]string{"Z": "last", "A": "first"}}
	l, err := buildLaunch(&c, child, store)
	if err != nil {
		t.Fatal(err)
	}
	if l.Program != filepath.Join(store, "scripts", "test") || l.Dir != filepath.Join(store, "site", "nested") || l.File != filepath.Join(store, c.File) {
		t.Fatalf("launch resolved against the wrong base: %+v", l)
	}
	if !reflect.DeepEqual(l.Argv, append(append([]string{}, c.Run...), child...)) || !reflect.DeepEqual(l.Env, []string{"A=first", "Z=last"}) {
		t.Fatalf("unexpected launch arguments or environment: %+v", l)
	}
	if s := l.describe(); !strings.Contains(s, `"with spaces" "" "a\nb" "-x"`) || !strings.Contains(s, `"A=first"`) {
		t.Fatalf("description lost argument boundaries or environment: %q", s)
	}
	t.Run("local base", func(t *testing.T) {
		c := c
		c.Source, c.File = "local", filepath.Join(local, "commands.yaml")
		l, err := buildLaunch(&c, nil, store)
		if err != nil || l.Program != filepath.Join(local, "scripts", "test") || l.Dir != filepath.Join(store, "site", "nested") {
			t.Fatalf("local launch = %+v, %v", l, err)
		}
	})
	for _, tc := range []struct{ name, program, cwd string }{
		{"program escapes", "../test", ""},
		{"program is folder", "./scripts", ""},
		{"cwd escapes", "./scripts/test", "../site"},
		{"cwd is absolute", "./scripts/test", store},
		{"cwd is missing", "./scripts/test", "missing"},
		{"cwd is file", "./scripts/test", "scripts/test"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := c
			c.Run, c.Cwd = []string{tc.program}, tc.cwd
			if _, err := buildLaunch(&c, nil, store); err == nil {
				t.Fatalf("accepted run %q with cwd %q", tc.program, tc.cwd)
			}
		})
	}
}

func TestLaunchAbsoluteProgramThroughSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires Unix executable paths")
	}
	store := t.TempDir()
	for path, script := range map[string]string{
		"target/run": "#!/bin/sh\nexit 0\n",
		"run":        "#!/bin/sh\nexit 42\n",
	} {
		path = filepath.Join(store, path)
		writeCommandTestFile(t, path, script)
		if err := os.Chmod(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(store, "target", "child"), 0o755); err != nil {
		t.Fatal(err)
	}
	needSymlink(t)
	if err := os.Symlink("target/child", filepath.Join(store, "link")); err != nil {
		t.Fatal(err)
	}
	program := store + "/link/../run"
	c := &userCommand{Source: "repository", Run: []string{program}}
	l, err := buildLaunch(c, nil, store)
	if err != nil {
		t.Fatal(err)
	}
	if code, err := startLaunch(l, 1, "", ""); code != 0 || err != nil {
		t.Errorf("launch of %q resolved to %q and returned (%d, %v), want exit 0", program, l.Program, code, err)
	}
}

func TestChildEnv(t *testing.T) {
	for _, v := range append([]string{"TOPICTREE_BY", "TOPICTREE_JOB"}, agentVars...) {
		t.Setenv(v, "")
	}
	for _, v := range []string{ownCommitVar, confirmedVar, pushCheckedVar, commitCheckedVar} {
		t.Setenv(v, "set")
	}
	t.Setenv("LABEL", "parent")
	t.Setenv("TOPICTREE_STORE", "primary")
	t.Setenv("TOPICTREE_DEPTH", "3")
	t.Setenv("CLAUDECODE", "1")
	t.Setenv("TOPICTREE_JOB", "daily")
	if !runByAgent() || commandProvenance() != "job:daily" {
		t.Fatal("job should identify the caller even in an agent shell")
	}
	t.Setenv("TOPICTREE_BY", "agent")
	if commandProvenance() != "agent" {
		t.Fatal("inherited provenance should take precedence")
	}
	t.Setenv("CLAUDECODE", "")
	t.Setenv("TOPICTREE_JOB", "")
	if !runByAgent() || !agentShell() {
		t.Fatal("inherited agent provenance should classify the caller")
	}

	dir := t.TempDir()
	l := launch{File: filepath.Join(dir, "commands.yaml"), Env: []string{"LABEL=child"}, Store: "home", StoreDir: dir, Word: "preview"}
	for _, v := range []string{"TOPICTREE_STORE", "TT_TEST_NOW", "CLAUDECODE", "CLAUDE_CODE_ENTRYPOINT", "CLAUDE_CODE_SESSION_ID", "AI_AGENT", "TOPICTREE_JOB"} {
		f := parseCommandFile("preview:\n  about: Preview\n  run: [preview]\n  env: {"+v+": set}\n", nil, "repository", "commands.yaml", "")
		if f.definitions["preview"].reason == "" {
			t.Errorf("accepted reserved override %s", v)
		}
	}
	got := map[string]string{}
	for _, entry := range childEnv(l, commandDepth()+1, commandProvenance(), "") {
		k, v, _ := strings.Cut(entry, "=")
		if _, ok := got[k]; ok {
			t.Fatalf("duplicate child environment variable %q", k)
		}
		got[k] = v
	}
	for _, v := range []string{ownCommitVar, confirmedVar, pushCheckedVar, commitCheckedVar} {
		if _, ok := got[v]; ok {
			t.Errorf("child inherited %s", v)
		}
	}
	for k, want := range map[string]string{
		"LABEL": "child", "TOPICTREE_STORE": "home", "TOPICTREE_STORE_DIR": dir,
		"TOPICTREE_COMMAND": "preview", "TOPICTREE_COMMAND_FILE": l.File,
		"TOPICTREE_DEPTH": "4", "TOPICTREE_BY": "agent",
	} {
		if got[k] != want {
			t.Errorf("%s = %q, want %q", k, got[k], want)
		}
	}
}

func TestRunInheritsNamedAndUnnamedStores(t *testing.T) {
	keepCommandSelection(t)
	t.Setenv(storeDirEnv, "")
	config := t.TempDir()
	t.Setenv("HOME", config)
	t.Setenv("XDG_CONFIG_HOME", config)
	t.Setenv("APPDATA", config)
	unnamed, main, secondary := t.TempDir(), t.TempDir(), t.TempDir()
	parent := t.TempDir()
	writeCommandTestFile(t, userconf.Path(), "store_dir="+unnamed+"\nstore.main="+main+"\nstore.secondary="+secondary+"\nprimary=main\n")
	for _, tc := range []struct{ depth, inherited, path, explicit, want string }{
		{"0", "secondary", parent, "", main},
		{"1", "secondary", parent, "", parent},
		{"1", "", unnamed, "", unnamed},
		{"1", "secondary", parent, "main", main},
	} {
		t.Setenv("TOPICTREE_DEPTH", tc.depth)
		t.Setenv("TOPICTREE_STORE", tc.inherited)
		t.Setenv("TOPICTREE_STORE_DIR", tc.path)
		callStore.name, callStore.given, chosenCache = tc.explicit, tc.explicit != "", nil
		if c := chooseStore(); c.dir != tc.want || c.err != "" {
			t.Errorf("depth %s, inherited %q, explicit %q: %+v, want %s", tc.depth, tc.inherited, tc.explicit, c, tc.want)
		}
	}
}

func TestAgentRefusesDirtyScript(t *testing.T) {
	store := t.TempDir()
	program := filepath.Join(store, "scripts", "preview")
	writeCommandTestFile(t, program, "script")
	c := &userCommand{Source: "repository", Run: []string{"./scripts/preview"}, Commit: commandTestCommit}
	previous := commandsGit
	t.Cleanup(func() { commandsGit = previous })
	for _, tc := range []struct {
		name, status string
		tracked      bool
		gitErr       error
	}{
		{name: "clean", tracked: true},
		{name: "unstaged", tracked: true, status: " M scripts/preview\n"},
		{name: "staged", tracked: true, status: "M  scripts/preview\n"},
		{name: "ignored untracked"},
		{name: "git failure", tracked: true, gitErr: errors.New("status failed")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			commandsGit = func(args ...string) (string, error) {
				if slices.Contains(args, "rev-parse") {
					return commandTestCommit + "\n", nil
				}
				if args[len(args)-1] != "scripts/preview" {
					t.Fatalf("Git was not limited to the script path: %q", args)
				}
				switch {
				case slices.Contains(args, "ls-tree"):
					if tc.tracked {
						return "100755 blob " + commandTestCommit + "\tscripts/preview\x00", nil
					}
					return "", nil
				case slices.Contains(args, "hash-object"):
					return commandTestCommit + "\n", nil
				default:
					return tc.status, tc.gitErr
				}
			}
			l := launch{StoreDir: store, Dir: store, Program: program}
			version, err := versionOf(c, l)
			if err == nil {
				err = checkAgentProgram(l, version.Files)
			}
			if (err == nil) != (tc.name == "clean") {
				t.Errorf("checking repository launch: %v", err)
			}
		})
	}
}

func TestAgentRefusesScriptEditsHiddenFromStatus(t *testing.T) {
	for _, flag := range []string{"skip-worktree", "assume-unchanged"} {
		t.Run(flag, func(t *testing.T) {
			store := eolTestRepo(t)
			const rel = "scripts/preview"
			program := filepath.Join(store, rel)
			writeCommandTestFile(t, program, "committed\n")
			gitIn(t, store, "add", "--", rel)
			gitIn(t, store, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-qm", "Add script")
			c := &userCommand{Source: "repository", Run: []string{"./" + rel}, Commit: gitIn(t, store, "rev-parse", "HEAD")}
			l := launch{StoreDir: store, Dir: store, Program: program}
			gitIn(t, store, "update-index", "--"+flag, "--", rel)
			version, err := versionOf(c, l)
			if err != nil {
				t.Fatal(err)
			}
			if err := checkAgentProgram(l, version.Files); err != nil {
				t.Fatalf("committed script: %v", err)
			}
			writeCommandTestFile(t, program, "edited\n")
			if status := gitIn(t, store, "status", "--porcelain", "--", rel); status != "" {
				t.Fatalf("Git reported the edit: %q", status)
			}
			if err := checkAgentProgram(l, version.Files); err == nil || !strings.Contains(err.Error(), "differs from HEAD") {
				t.Errorf("edited script: got %v, want a refusal for differing from HEAD", err)
			}
		})
	}
}

func TestProposalRunUsesRecordedPath(t *testing.T) {
	t.Setenv("PATH", "/confirmer/bin")
	dir := t.TempDir()
	pathOf := func(l launch) []string {
		var got []string
		for _, entry := range childEnv(l, 1, "job:daily", "") {
			if key, value, _ := strings.Cut(entry, "="); commandEnvKey(key) == "PATH" {
				got = append(got, value)
			}
		}
		return got
	}
	l := launch{StoreDir: dir, Dir: dir, Store: "home", Word: "preview", PathUsed: "/job/bin", NullStdin: true}
	if got := pathOf(l); !slices.Equal(got, []string{"/job/bin"}) {
		t.Errorf("proposal run PATH = %q, want the recorded /job/bin", got)
	}
	l.Env = []string{"PATH=/entry/bin"}
	if got := pathOf(l); !slices.Equal(got, []string{"/entry/bin"}) {
		t.Errorf("proposal run with an entry PATH = %q, want /entry/bin", got)
	}
	l.Env, l.PathUsed = nil, ""
	if got := pathOf(l); len(got) != 0 {
		t.Errorf("proposal recorded without PATH ran with %q", got)
	}
	l.NullStdin, l.PathUsed = false, "/job/bin"
	if got := pathOf(l); !slices.Equal(got, []string{"/confirmer/bin"}) {
		t.Errorf("direct run PATH = %q, want the caller's", got)
	}
}
