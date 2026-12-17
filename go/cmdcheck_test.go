package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileCheckCommandSize(t *testing.T) {
	const wantTooLarge = "commands.yaml:1: commands could not be read: \"commands.yaml\" exceeds 262144 bytes. Fix: correct the setting or restore a readable, plain YAML commands file.\n1 problem in 1 file.\n"
	for _, tc := range []struct {
		name string
		size int
		code int
		want string
	}{
		{"at the limit", maxCommandsSize, 0, "No problems.\n"},
		{"above the limit", maxCommandsSize + 1, 1, wantTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			commandTestStore(t, map[string]string{}, nil)
			text := commandEntry("preview", "Preview the pages")
			draft := filepath.Join(t.TempDir(), "draft.yaml")
			writeCommandTestFile(t, draft, text+"#"+strings.Repeat(" ", tc.size-len(text)-1))

			code, got := runCheckTest(t, "file", defaultCommandsFile, draft)
			if code != tc.code || got != tc.want {
				t.Fatalf("check file exited %d with %q; want %d with %q", code, got, tc.code, tc.want)
			}
		})
	}
}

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
			code, got := runCheckTest(t)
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

func runCheckTest(t *testing.T, args ...string) (int, string) {
	t.Helper()
	oldState := st
	oldCall, oldDir, oldEnv, oldRules := call, startDir, callerEnv, rulesCall
	st = &State{ready: true}
	defer func() {
		st = oldState
		call, startDir, callerEnv, rulesCall = oldCall, oldDir, oldEnv, oldRules
	}()

	out, err := os.Create(filepath.Join(t.TempDir(), "stdout"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	prev := std
	std.out = out
	defer func() { std = prev }()
	code := run(append([]string{"check"}, args...))
	b, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	return code, string(b)
}

func TestPrintProblemsClosing(t *testing.T) {
	one := Problem{Path: "a.md", Line: 1, Msg: "m"}
	stop := Problem{Path: "topictree.yaml", Line: 1, Msg: "s", Stops: true}
	for _, tc := range []struct {
		name    string
		lines   []string
		ps      []Problem
		missing []string
		want    string
		n       int
		more    bool
	}{
		{"clean", nil, nil, nil, "No problems.\n", 0, false},
		{"clean with a missing list", nil, nil, []string{"lists/a.md"}, "No problems.\nnote: missing list files, each read as an empty list: lists/a.md.\n", 0, false},
		{"problem before the count, note before the problem lines", []string{"L"}, []Problem{one}, []string{"lists/a.md"}, "note: missing list files, each read as an empty list: lists/a.md.\nL\n1 problem in 1 file.\n", 1, false},
		{"settings stop writing: one closing line", []string{"L"}, []Problem{stop, one}, nil, "L\n2 problems in 2 files; writing commands stop until topictree.yaml is fixed.\n", 2, false},
		{"bare count", []string{"L"}, []Problem{{Msg: "s"}}, nil, "L\n1 problem.\n", 1, false},
		{"bare count with a stop", []string{"L"}, []Problem{{Msg: "s", Stops: true}}, nil, "L\n1 problem; writing commands stop until topictree.yaml is fixed.\n", 1, false},
		{"for the store and in files", []string{"L"}, []Problem{{Msg: "s"}, one}, nil, "L\n1 problem for the store and 1 problem in 1 file.\n", 2, false},
		{"for the store and in files with a stop", []string{"L"}, []Problem{{Msg: "s"}, stop}, nil, "L\n1 problem for the store and 1 problem in 1 file; writing commands stop until topictree.yaml is fixed.\n", 2, false},
		{"in files, no stop", []string{"L"}, []Problem{one, one}, nil, "L\n2 problems in 1 file.\n", 2, false},
		{"note together with a stop", []string{"L"}, []Problem{stop, one}, []string{"lists/a.md"}, "note: missing list files, each read as an empty list: lists/a.md.\nL\n2 problems in 2 files; writing commands stop until topictree.yaml is fixed.\n", 2, false},
		{"clean, findings follow: no verdict", nil, nil, nil, "", 0, true},
		{"clean with a missing list, findings follow: the note stays", nil, nil, []string{"lists/a.md"}, "note: missing list files, each read as an empty list: lists/a.md.\n", 0, true},
		{"a problem, findings follow: the count stays", []string{"L"}, []Problem{one}, nil, "L\n1 problem in 1 file.\n", 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var b strings.Builder
			n := printProblems(&b, tc.lines, tc.ps, tc.missing, tc.more)
			if n != tc.n || b.String() != tc.want {
				t.Fatalf("got %d, %q; want %d, %q", n, b.String(), tc.n, tc.want)
			}
		})
	}
}
