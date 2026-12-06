package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStoreCheckCommandProblems(t *testing.T) {
	const invalid = "draft:\n  about: A command without an action.\n"
	valid := commandEntry("publish", "Publish the pages")
	badAsk := valid + "  aks: true\n"
	for _, tc := range []struct {
		name, disk, head, local, job string
		want                         []string
	}{
		{"user reads disk", valid + invalid, valid, valid, "", []string{
			":1: command 'publish' also appears in commands.yaml; both entries are refused.",
			"commands.yaml:1: command 'publish' also appears in ",
			"commands.yaml:4: command 'draft' is refused: write exactly one of run and sh.",
			"3 problems in 2 files.",
		}},
		{"job reads HEAD", valid + invalid, commandEntry("version", "Reserved"), valid, "preview", []string{
			"commands.yaml:1: command 'version' is a built-in name. Fix: choose another command word.",
			"commands.yaml:4: [working copy] command 'draft' is refused: write exactly one of run and sh.",
			"2 problems in 1 file.",
		}},
		{"job detects an invalid edit to a valid command", badAsk, valid, "", "preview", []string{
			`commands.yaml:1: [working copy] command 'publish' is refused: unknown key "aks".`,
			"1 problem in 1 file.",
		}},
		{"job counts a shared definition problem once", invalid + badAsk, invalid + valid, "", "preview", []string{
			"commands.yaml:1: command 'draft' is refused: write exactly one of run and sh.",
			`commands.yaml:3: [working copy] command 'publish' is refused: unknown key "aks".`,
			"2 problems in 1 file.",
		}},
		{"job counts a moved definition problem once", "\n" + invalid + badAsk, invalid + valid, "", "preview", []string{
			"commands.yaml:1: command 'draft' is refused: write exactly one of run and sh.",
			`commands.yaml:4: [working copy] command 'publish' is refused: unknown key "aks".`,
			"2 problems in 1 file.",
		}},
		{"job marks an unreadable draft", "broken: [\n", valid, "", "preview", []string{
			"commands.yaml:1: [working copy] commands could not be read: yaml:",
			"1 problem in 1 file.",
		}},
		{"unreadable local file", "", "", "broken: [\n", "", []string{
			":1: commands could not be read: yaml:",
			"1 problem in 1 file.",
		}},
		{"no commands files", "", "", "", "", nil},
		{"invalid commands setting once", "", "", "", "", []string{
			"topictree.yaml:7: commands could not be read:",
			"1 problem in 1 file.",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings := commandSettings
			if tc.name == "invalid commands setting once" {
				settings += "commands: .private/commands.yaml\n"
			}
			disk := map[string]string{settingsFile: settings, "lists/area.md": "", "lists/owner.md": ""}
			head := map[string]string{settingsFile: settings}
			if tc.disk != "" {
				disk[defaultCommandsFile] = tc.disk
			}
			if tc.head != "" {
				head[defaultCommandsFile] = tc.head
			}
			commandTestStore(t, disk, head)
			if tc.local != "" {
				writeCommandTestFile(t, localCommandsFile(), tc.local)
			}
			for _, name := range []string{"CLAUDECODE", "CLAUDE_CODE_ENTRYPOINT", "AI_AGENT", commandByVar} {
				t.Setenv(name, "")
			}
			t.Setenv("TOPICTREE_JOB", tc.job)
			oldState := st
			oldCall, oldDir, oldEnv, oldRules := call, startDir, callerEnv, rulesCall
			st = &State{ready: true}
			t.Cleanup(func() {
				st = oldState
				call, startDir, callerEnv, rulesCall = oldCall, oldDir, oldEnv, oldRules
			})

			out, err := os.Create(filepath.Join(t.TempDir(), "stdout"))
			if err != nil {
				t.Fatal(err)
			}
			defer out.Close()
			prev := os.Stdout
			os.Stdout = out
			defer func() { os.Stdout = prev }()
			code := run([]string{"check"})
			b, err := os.ReadFile(out.Name())
			if err != nil {
				t.Fatal(err)
			}
			got := string(b)
			if tc.want == nil {
				if code != 0 || got != "No problems.\n" {
					t.Fatalf("check exited %d with %q; want 0 and no problems", code, got)
				}
				return
			}
			if code != 1 || strings.Count(got, "\n") != len(tc.want) {
				t.Errorf("check exited %d with %q; want 1 and %d lines", code, got, len(tc.want))
			}
			for _, want := range tc.want {
				if !strings.Contains(got, want) {
					t.Errorf("check output %q lacks %q", got, want)
				}
			}
		})
	}
}
