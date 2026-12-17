//go:build unix

package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestBuildLaunchRejectsSymlinks(t *testing.T) {
	store := t.TempDir()
	writeCommandTestFile(t, filepath.Join(store, "real", "preview"), "script")
	for link, target := range map[string]string{"alias": "real", "script-link": "real/preview"} {
		if err := os.Symlink(target, filepath.Join(store, link)); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []userCommand{
		{Run: []string{"./alias/preview"}},
		{Run: []string{"./alias/../real/preview"}},
		{Run: []string{"./script-link"}},
		{Run: []string{"./real/preview"}, Cwd: "alias"},
		{Run: []string{"./real/preview"}, Cwd: "alias/sub"},
	} {
		c.Source, c.File = "repository", "commands.yaml"
		if _, err := buildLaunch(&c, nil, store); err == nil {
			t.Errorf("accepted run %q with cwd %q", c.Run, c.Cwd)
		}
	}
}

func TestBuildLaunchUsesEntryPath(t *testing.T) {
	store, bin := t.TempDir(), t.TempDir()
	program := filepath.Join(bin, "preview")
	if err := os.WriteFile(program, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	c := &userCommand{Source: "repository", File: "commands.yaml", Run: []string{"preview"}, Env: map[string]string{"PATH": bin}}
	l, err := buildLaunch(c, nil, store)
	if err != nil || l.Program != program || l.PathUsed != bin {
		t.Fatalf("launch = %+v, %v", l, err)
	}
}

func TestRunRechecksCwd(t *testing.T) {
	store := t.TempDir()
	if err := os.Mkdir(filepath.Join(store, "site"), 0o755); err != nil {
		t.Fatal(err)
	}
	c := &userCommand{Source: "repository", File: "commands.yaml", Sh: "exit 99", Word: "preview", Cwd: "site"}
	l, err := buildLaunch(c, nil, store)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(l.Dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), l.Dir); err != nil {
		t.Fatal(err)
	}
	if code, err := startLaunch(l, 1, "", ""); code != 1 || err == nil || !strings.Contains(err.Error(), "cwd") {
		t.Fatalf("started in the replacement directory: %d, %v", code, err)
	}
}

func TestRunRelativeProgramExitCodes(t *testing.T) {
	keepCommandSelection(t)
	store := commandTestStore(t, map[string]string{
		defaultCommandsFile: `missing:
  about: An absent executable.
  run: [./absent]
missing-parent:
  about: An executable under an absent folder.
  run: [./absent/program]
escape:
  about: An invalid relative path.
  run: [../program]
linked:
  about: An executable path that is a symbolic link.
  run: [./linked-program]
linked-parent:
  about: An executable path through a symbolic link.
  run: [./linked-folder/program]
`,
	}, nil)
	t.Setenv(storeDirEnv, store)
	for _, link := range []string{"linked-program", "linked-folder"} {
		if err := os.Symlink("absent", filepath.Join(store, link)); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		word string
		code int
	}{
		{"missing", 127}, {"missing-parent", 127}, {"escape", 1}, {"linked", 1}, {"linked-parent", 1},
	} {
		t.Run(tc.word, func(t *testing.T) {
			if code := runUserCommand(tc.word, nil); code != tc.code {
				t.Fatalf("exit = %d, want %d", code, tc.code)
			}
		})
	}
}

func TestRunRechecksRelativeProgram(t *testing.T) {
	store := t.TempDir()
	program := filepath.Join(store, "program")
	writeCommandTestFile(t, program, "script")
	c := &userCommand{Source: "repository", File: defaultCommandsFile, Run: []string{"./program"}}
	l, err := buildLaunch(c, nil, store)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(program); err != nil {
		t.Fatal(err)
	}
	if code, err := startLaunch(l, 1, "", ""); code != 127 || err == nil {
		t.Errorf("launch after removal = %d, %v, want 127 and an error", code, err)
	}
	if err := os.Symlink("absent", program); err != nil {
		t.Fatal(err)
	}
	if code, err := startLaunch(l, 1, "", ""); code != 1 || err == nil {
		t.Errorf("launch through a replacement symlink = %d, %v, want 1 and an error", code, err)
	}
}

func TestRunAgentAskLeavesAProposal(t *testing.T) {
	keepCommandSelection(t)
	store := commandTestStore(t, map[string]string{
		"commands.yaml": "preview:\n  about: Preview the result\n  sh: exit 7\n  ask: true\n",
	}, nil)
	t.Setenv(storeDirEnv, store)
	if code := runUserCommand("preview", nil); code != 7 {
		t.Fatalf("direct call exited %d, want 7", code)
	}
	previous := st
	st = &State{ready: true, copy: store, gitDir: filepath.Join(store, ".git")}
	t.Cleanup(func() { st = previous })
	if err := os.MkdirAll(st.tt(""), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "/bin:/usr/bin")
	t.Setenv("CLAUDECODE", "1")
	if code := runUserCommand("preview", nil); code != 1 {
		t.Fatalf("agent call exited %d, want 1", code)
	}
	if got := st.proposals(); len(got) != 1 {
		t.Fatalf("agent call left %d proposals, want 1", len(got))
	}
}

func TestRunCommandProcess(t *testing.T) {
	store := os.Getenv("TT_RUN_COMMAND_PROCESS")
	if store == "" {
		return
	}
	t.Setenv(storeDirEnv, store)
	os.Exit(run([]string{"test-script"}))
}

func TestRunPlainChild(t *testing.T) {
	if os.Getenv("TT_RUN_PLAIN_CHILD") == "" {
		return
	}
	fmt.Println("ready")
	time.Sleep(8 * time.Second)
	os.Exit(99)
}

func startTestUserCommand(t *testing.T, script string) (*exec.Cmd, <-chan string, <-chan error) {
	t.Helper()
	store := t.TempDir()
	writeCommandTestFile(t, filepath.Join(store, settingsFile), commandSettings)
	writeCommandTestFile(t, filepath.Join(store, "commands.yaml"), "test-script:\n  about: Run the script\n  sh: |\n    "+strings.ReplaceAll(script, "\n", "\n    ")+"\n")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRunCommandProcess$")
	cmd.Env = append(os.Environ(), "TT_RUN_COMMAND_PROCESS="+store, "TMPDIR="+t.TempDir(),
		"TOPICTREE_DEPTH=", "TOPICTREE_BY=", "TOPICTREE_JOB=", "CLAUDECODE=", "CLAUDE_CODE_ENTRYPOINT=", "AI_AGENT=")
	cmd.Stderr = os.Stderr
	out, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { out.Close(); write.Close() })
	cmd.Stdout = write
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	write.Close()
	lines := make(chan string, 8)
	go func() {
		defer close(lines)
		scanner := bufio.NewScanner(out)
		for scanner.Scan() {
			lines <- scanner.Text()
		}
	}()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	return cmd, lines, done
}

func TestRunForwardsInterrupt(t *testing.T) {
	const waitForSignal = "\nprintf 'ready\\n'\ni=0; while [ \"$i\" -lt 40 ]; do sleep 0.1; i=$((i+1)); done"
	plain := "TT_RUN_PLAIN_CHILD=1 exec " + shellWords([]string{os.Args[0], "-test.run=^TestRunPlainChild$"})
	for _, tc := range []struct {
		name, script string
		signal       os.Signal
		exit         string
	}{
		{"trapped", `trap 'exit 7' INT` + waitForSignal, os.Interrupt, "exit status 7"},
		{"plain", plain, os.Interrupt, "exit status 130"},
		{"terminate", `trap 'exit 8' TERM` + waitForSignal, syscall.SIGTERM, "exit status 8"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd, lines, done := startTestUserCommand(t, tc.script)
			select {
			case line := <-lines:
				if line != "ready" {
					t.Fatalf("first line = %q", line)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("child did not start")
			}
			if err := cmd.Process.Signal(tc.signal); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-done:
				if fmt.Sprint(err) != tc.exit {
					t.Fatalf("exit = %v, want %s", err, tc.exit)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("runner did not exit after forwarding the signal")
			}
		})
	}
}

func TestRunStreamsOutput(t *testing.T) {
	_, lines, done := startTestUserCommand(t, "printf 'first\\n'\nsleep 1\nprintf 'second\\n'")
	select {
	case line := <-lines:
		if line != "first" {
			t.Fatalf("first line = %q", line)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("child did not write")
	}
	select {
	case err := <-done:
		t.Fatalf("runner was already done after the first line: %v", err)
	default:
	}
	select {
	case line := <-lines:
		if line != "second" {
			t.Fatalf("second line = %q", line)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("child did not finish writing")
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// confirm_commands = off in the store's section lets an assistant run an
// unconfirmed repository command; on, a bad value, ask: true and a folder
// init did not set up (no host) still leave a proposal.
func TestRunAgentConfirmSwitch(t *testing.T) {
	for _, tc := range []struct {
		name, value, ask string
		code, proposals  int
		job, noHost      bool
	}{
		{"off runs", "off", "", 7, 0, false, false},
		{"off runs for a job", "off", "", 7, 0, true, false},
		{"on proposes for a job", "on", "", 1, 1, true, false},
		{"on proposes", "on", "", 1, 1, false, false},
		{"bad value proposes", "OFF", "", 1, 1, false, false},
		{"no field proposes", "", "", 1, 1, false, false},
		{"off keeps ask", "off", "  ask: true\n", 1, 1, false, false},
		{"off without a host proposes", "off", "", 1, 1, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			keepCommandSelection(t)
			store := commandTestStore(t, map[string]string{
				"commands.yaml": "preview:\n  about: Preview the result\n  sh: exit 7\n" + tc.ask,
			}, nil)
			// off holds only for a folder init set up: topictree.host is set
			setup := [][]string{{"init", "-q"}, {"config", "--local", "topictree.host", "nas"}}
			if tc.noHost {
				setup = setup[:1] // a repository cloned there by hand
			}
			for _, a := range setup {
				if out, err := exec.Command("git", append([]string{"-C", store}, a...)...).CombinedOutput(); err != nil {
					t.Fatalf("git %v: %v\n%s", a, err, out)
				}
			}
			conf := "[store \"work\"]\nfolder = " + store + "\n"
			if tc.value != "" {
				conf += "confirm_commands = " + tc.value + "\n"
			}
			writeConfig(t, conf)
			t.Setenv(storeDirEnv, store)
			previous := st
			st = &State{ready: true, copy: store, gitDir: filepath.Join(store, ".git")}
			t.Cleanup(func() { st = previous })
			if err := os.MkdirAll(st.tt(""), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", "/bin:/usr/bin")
			if tc.job {
				t.Setenv("CLAUDECODE", "")
				t.Setenv("TOPICTREE_JOB", "preview")
			} else {
				t.Setenv("CLAUDECODE", "1")
			}
			if code := runUserCommand("preview", nil); code != tc.code {
				t.Fatalf("agent call exited %d, want %d", code, tc.code)
			}
			if got := st.proposals(); len(got) != tc.proposals {
				t.Fatalf("agent call left %d proposals, want %d", len(got), tc.proposals)
			}
		})
	}
}
