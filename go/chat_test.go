package main

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"topictree/internal/gitrun"
	"topictree/internal/userconf"
)

// clearChatCallers takes away every variable that makes chat refuse to start,
// whatever shell runs the tests (an assistant's included).
func clearChatCallers(t *testing.T) {
	t.Helper()
	for _, v := range []string{"CLAUDECODE", "CLAUDE_CODE_ENTRYPOINT", "AI_AGENT", "CODEX_THREAD_ID", "TOPICTREE_JOB", commandDepthVar, commandByVar} {
		t.Setenv(v, "")
	}
}

func writeChatFile(t *testing.T, text string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "chat.yaml")
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestReadChatConfig(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	abs := filepath.Join(t.TempDir(), "talk")
	p := writeChatFile(t, "dir: "+abs+"\nrun: [claude, --model, opus]\n")
	dir, run, err := readChatConfig(p)
	if err != nil || dir != abs || !slices.Equal(run, []string{"claude", "--model", "opus"}) {
		t.Fatalf("valid file: %q %q %v", dir, run, err)
	}
	p = writeChatFile(t, "# where to talk\ndir: ~/talk   # the folder\nrun:\n  - codex\n")
	dir, run, err = readChatConfig(p)
	if err != nil || dir != filepath.Join(home, "talk") || !slices.Equal(run, []string{"codex"}) {
		t.Fatalf("~/ and a block list: %q %q %v", dir, run, err)
	}
	for _, tc := range []struct{ name, text, want string }{
		{"unknown key", "dir: " + abs + "\nrun: [claude]\nenv: {A: b}\n", ":3: unknown key env"},
		{"duplicate key", "dir: " + abs + "\nrun: [claude]\ndir: " + abs + "\n", ":3: dir is given twice"},
		{"empty run", "dir: " + abs + "\nrun: []\n", ":2: run must"},
		{"run not a list", "dir: " + abs + "\nrun: claude\n", ":2: run must"},
		{"no run", "dir: " + abs + "\n", "run is missing"},
		{"no dir", "run: [claude]\n", "dir is missing"},
		{"relative dir", "dir: talk\nrun: [claude]\n", ":1: dir must be an absolute path or start with ~/"},
		{"two documents", "dir: " + abs + "\nrun: [claude]\n---\ndir: " + abs + "\n", "one YAML document"},
		{"non-string run element", "dir: " + abs + "\nrun: [claude, [x]]\n", ":2: run must"},
		{"numeric run element", "dir: " + abs + "\nrun: [claude, 3]\n", ":2: run must"},
		{"empty run element", "dir: " + abs + "\nrun: [claude, '']\n", ":2: run must"},
		{"not a mapping", "- dir\n", ":1: chat.yaml must be a mapping"},
		{"bad yaml", "dir: [\n", "chat.yaml"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := writeChatFile(t, tc.text)
			_, _, err := readChatConfig(p)
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), p) {
				t.Fatalf("got %v, want the path and %q", err, tc.want)
			}
		})
	}
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		p := writeChatFile(t, "dir: "+abs+"\nrun: [claude]\n")
		if err := os.Chmod(p, 0); err != nil {
			t.Fatal(err)
		}
		if _, _, err := readChatConfig(p); err == nil || !strings.Contains(err.Error(), p) {
			t.Fatalf("unreadable file: %v", err)
		}
	}
}

func TestChatEnv(t *testing.T) {
	removed := []string{"TOPICTREE_DEPTH=1", "TOPICTREE_BY=agent", "TOPICTREE_COMMAND=x", "TOPICTREE_COMMAND_FILE=/f",
		"TOPICTREE_STORE=s", "TOPICTREE_STORE_DIR=/s", "TT_STORE_DIR=/s", "TOPICTREE_OWN_COMMIT=1", "TOPICTREE_CONFIRMED=1",
		"TOPICTREE_PUSH_CHECKED=a..b", "TOPICTREE_COMMIT_CHECKED=1", "_TOPICTREE_CHECK_LOCAL_COMMANDS=1",
		"TT_COMMAND_PROPOSAL_ID=c", "TT_COMMAND_PROPOSAL_TEXT=t", "TOPICTREE_INTERNAL=1",
		"TOPICTREE_DEBUG=1"}
	kept := []string{"TOPICTREE_LOCK_WAIT=5", "TOPICTREE_GH=gh", "TOPICTREE_GH_CONFIG=/g", "TOPICTREE_GLAB=glab",
		"TOPICTREE_GLAB_CREATE=1", "TOPICTREE_JOB_X=1", "PATH=/bin", "HOME=/h", "TOPICTREE_DEPTHS=1", "A=TOPICTREE_DEPTH=1"}
	got := chatEnv(append(append([]string{}, removed...), kept...))
	for _, kv := range removed {
		if slices.Contains(got, kv) {
			t.Errorf("%s is passed on", kv)
		}
	}
	for _, kv := range kept {
		if !slices.Contains(got, kv) {
			t.Errorf("%s is not passed on", kv)
		}
	}
}

func TestChatEnvDropsGitLocation(t *testing.T) {
	var in []string
	for _, n := range gitrun.LocationEnv {
		in = append(in, n+"=/x")
	}
	got := chatEnv(append(in, "GIT_SSH_COMMAND=ssh -i k", "HOME=/h"))
	want := []string{"GIT_SSH_COMMAND=ssh -i k", "HOME=/h"}
	if !slices.Equal(got, want) {
		t.Fatalf("chatEnv = %q, want %q", got, want)
	}
}

func TestChatRefusesStoreOverlap(t *testing.T) {
	root := t.TempDir()
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	store := filepath.Join(root, "store")
	other := filepath.Join(root, "other")
	for _, d := range []string{filepath.Join(store, "sub"), other} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	stores := []string{filepath.Join(root, "gone"), store}
	for _, tc := range []struct {
		name, dir string
		refused   bool
	}{
		{"equal", store, true},
		{"inside", filepath.Join(store, "sub"), true},
		{"containing", root, true},
		{"beside", other, false},
		{"a gone store beside", filepath.Join(root, "gone-not"), false},
	} {
		if got, refused := chatOverlap(tc.dir, stores); refused != tc.refused || (refused && got == "") {
			t.Errorf("%s: %q %v, want refused %v", tc.name, got, refused, tc.refused)
		}
	}
	if runtime.GOOS != "windows" {
		link := filepath.Join(root, "link")
		if err := os.Symlink(filepath.Join(store, "sub"), link); err != nil {
			t.Fatal(err)
		}
		if _, refused := chatOverlap(link, stores); !refused {
			t.Error("a link into the store folder is not refused")
		}
		outLink := filepath.Join(store, "out")
		if err := os.Symlink(other, outLink); err != nil {
			t.Fatal(err)
		}
		if _, refused := chatOverlap(outLink, stores); refused {
			t.Error("a link in the store folder to a folder outside it is refused")
		}
	}
}

func TestChatRefusal(t *testing.T) {
	clearChatCallers(t)
	if err := chatRefusal(); err != nil {
		t.Fatalf("plain shell: %v", err)
	}
	for _, v := range []string{"CLAUDECODE", "CLAUDE_CODE_ENTRYPOINT", "AI_AGENT", "CODEX_THREAD_ID"} {
		t.Run(v, func(t *testing.T) {
			clearChatCallers(t)
			t.Setenv(v, "1")
			if err := chatRefusal(); err == nil || !strings.Contains(err.Error(), v) {
				t.Fatalf("%s: %v", v, err)
			}
		})
	}
	for _, kv := range [][2]string{{commandDepthVar, "1"}, {"TOPICTREE_JOB", "nightly"}} {
		t.Run(kv[0], func(t *testing.T) {
			clearChatCallers(t)
			t.Setenv(kv[0], kv[1])
			if err := chatRefusal(); err == nil || !strings.Contains(err.Error(), kv[0]) {
				t.Fatalf("%s: %v", kv[0], err)
			}
		})
	}
}

func TestChatConfigDirUnavailable(t *testing.T) {
	clearChatCallers(t)
	for _, v := range []string{"HOME", "XDG_CONFIG_HOME", "APPDATA", "home"} {
		t.Setenv(v, "")
	}
	_, err := chatPlan("topictree", nil)
	if err == nil || !strings.Contains(err.Error(), "config folder") {
		t.Fatalf("got %v", err)
	}
}

// TestChatPlan follows chat from its config to what it would start, without
// starting anything.
func TestChatPlan(t *testing.T) {
	clearChatCallers(t)
	cfg := userconf.Path()
	if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(filepath.Join(filepath.Dir(cfg), "chat.yaml")); os.Remove(cfg) })
	chatYAML := filepath.Join(filepath.Dir(cfg), "chat.yaml")
	os.Remove(chatYAML)
	if _, err := chatPlan("topictree", nil); err == nil || !strings.Contains(err.Error(), chatYAML) || !strings.Contains(err.Error(), "run: [claude]") {
		t.Fatalf("no chat.yaml: %v", err)
	}
	talk := t.TempDir()
	if r, err := filepath.EvalSymlinks(talk); err == nil {
		talk = r
	}
	bin := t.TempDir()
	prog := filepath.Join(bin, "fake-assistant")
	if runtime.GOOS == "windows" {
		prog += ".exe"
	}
	if err := os.WriteFile(prog, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("TOPICTREE_DEPTHX", "kept")
	t.Setenv(commandStoreDirVar, "")
	t.Setenv(storeDirEnv, "")
	if err := os.WriteFile(chatYAML, []byte("dir: "+talk+"\nrun: [fake-assistant, --fixed]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := chatPlan("topictree", []string{"-c", "--store", "x", "--", "a prompt"})
	if err != nil {
		t.Fatal(err)
	}
	if s.dir != talk || s.program != prog || !slices.Equal(s.argv, []string{"fake-assistant", "--fixed", "-c", "--store", "x", "--", "a prompt"}) {
		t.Fatalf("plan: %+v", s)
	}
	if !slices.Contains(s.env, "PWD="+talk) || !slices.Contains(s.env, "TOPICTREE_DEPTHX=kept") {
		t.Fatalf("env: %q", s.env)
	}
	// a missing folder, a missing program
	if err := os.WriteFile(chatYAML, []byte("dir: "+filepath.Join(talk, "nope")+"\nrun: [fake-assistant]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := chatPlan("topictree", nil); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("missing folder: %v", err)
	}
	if err := os.WriteFile(chatYAML, []byte("dir: "+talk+"\nrun: [no-such-assistant]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := chatPlan("topictree", nil); err == nil || !strings.Contains(err.Error(), "no-such-assistant") {
		t.Fatalf("missing program: %v", err)
	}
	// a program named with a separator is taken against the folder
	if err := os.MkdirAll(filepath.Join(talk, "tools"), 0o755); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(talk, "tools", filepath.Base(prog))
	if err := os.WriteFile(local, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(chatYAML, []byte("dir: "+talk+"\nrun: [tools/"+filepath.Base(prog)+"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if s, err := chatPlan("topictree", nil); err != nil || s.program != local {
		t.Fatalf("relative program: %+v %v", s, err)
	}
	// ~/ at the start of the program is the home folder, as in dir
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	homeBin := filepath.Join(home, "chat-bin")
	if err := os.MkdirAll(homeBin, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(homeBin) })
	inHome := filepath.Join(homeBin, filepath.Base(prog))
	if err := os.WriteFile(inHome, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(chatYAML, []byte("dir: "+talk+"\nrun: [~/chat-bin/"+filepath.Base(prog)+", -c]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if s, err := chatPlan("topictree", []string{"x"}); err != nil || s.program != inHome || !slices.Equal(s.argv, []string{inHome, "-c", "x"}) {
		t.Fatalf("~/ program: %+v %v", s, err)
	}
	// a program item holding its arguments is named with a hint
	if err := os.WriteFile(chatYAML, []byte("dir: "+talk+"\nrun: [fake-assistant -c]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := chatPlan("topictree", nil); err == nil || !strings.Contains(err.Error(), "write each argument as its own list item") {
		t.Fatalf("program with a blank: %v", err)
	}
	// a program found only through . on PATH is named as such
	if runtime.GOOS != "windows" {
		t.Chdir(bin)
		t.Setenv("PATH", ".")
		if err := os.WriteFile(chatYAML, []byte("dir: "+talk+"\nrun: [fake-assistant]\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := chatPlan("topictree", nil); err == nil || !strings.Contains(err.Error(), "relative folder on PATH") {
			t.Fatalf("program through .: %v", err)
		}
		t.Setenv("PATH", bin)
	}
	// the store folder a variable names, and the config's stores, are refused
	if err := os.WriteFile(chatYAML, []byte("dir: "+talk+"\nrun: [fake-assistant]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(storeDirEnv, talk)
	if _, err := chatPlan("topictree", nil); err == nil || !strings.Contains(err.Error(), "store folder") {
		t.Fatalf("store override: %v", err)
	}
	t.Setenv(storeDirEnv, "")
	if err := os.WriteFile(cfg, []byte("store.work="+filepath.Join(talk, "work")+"\ncmd.work=ttw\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := chatPlan("ttw", nil); err == nil || !strings.Contains(err.Error(), "store folder") {
		t.Fatalf("a store inside: %v", err)
	}
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		if err := os.Chmod(cfg, 0); err != nil {
			t.Fatal(err)
		}
		_, err := chatPlan("ttw", nil)
		os.Chmod(cfg, 0o644)
		if err == nil || !strings.Contains(err.Error(), cfg) {
			t.Fatalf("unreadable config: %v", err)
		}
	}
}
