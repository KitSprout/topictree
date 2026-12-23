package main

import (
	"topictree/internal/filelock"

	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

const commandProposalEntry = "preview:\n  about: Preview the result\n  sh: echo run >> ran\n  ask: true\n"

func commandProposalStore(t *testing.T, entry string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses a POSIX shell and Unix file modes")
	}
	store := t.TempDir()
	writeCommandTestFile(t, filepath.Join(store, settingsFile), commandSettings)
	writeCommandTestFile(t, filepath.Join(store, defaultCommandsFile), entry)
	writeCommandTestFile(t, filepath.Join(store, ".git", "test-head"), entry)
	if err := os.Mkdir(filepath.Join(store, ".git", "topictree"), 0o755); err != nil {
		t.Fatal(err)
	}
	return store
}

// Each CLI call has its own state and lock, with a read-only HEAD fixture.
func TestCommandProposalProcess(t *testing.T) {
	store := os.Getenv("TT_COMMAND_PROPOSAL_TEST")
	if store == "" {
		return
	}
	t.Chdir(store)
	st = &State{ready: true, copy: store, gitDir: filepath.Join(store, ".git")}
	b, err := os.ReadFile(filepath.Join(store, ".git", "test-head"))
	if err != nil {
		t.Fatal(err)
	}
	stubCommandGit(t, map[string]string{defaultCommandsFile: string(b), settingsFile: commandSettings})
	readCommands := commandsGit
	commandsGit = func(args ...string) (string, error) {
		if path := args[len(args)-1]; strings.HasPrefix(path, "data-") {
			switch {
			case slices.Contains(args, "ls-tree"):
				return "100644 blob " + commandTestCommit + "\t" + path + "\x00", nil
			case slices.Contains(args, "status"):
				return "", nil
			case slices.Contains(args, "hash-object"):
				return commandTestCommit + "\n", nil
			}
		}
		if args[len(args)-1] == "script" {
			switch {
			case slices.Contains(args, "ls-tree"):
				return "100755 blob " + commandTestCommit + "\tscript\x00", nil
			case slices.Contains(args, "status"):
				return "", nil // the index can hide edits to the script
			case slices.Contains(args, "hash-object"):
				b, err := os.ReadFile(filepath.Join(store, "script"))
				if string(b) != "#!/bin/sh\necho run >> ran\n" {
					return strings.Repeat("f", 40) + "\n", err
				}
				return commandTestCommit + "\n", err
			}
		}
		return readCommands(args...)
	}
	t.Setenv(storeDirEnv, store)
	t.Setenv("PATH", "/bin:/usr/bin")
	if path := os.Getenv("TT_COMMAND_PROPOSAL_PATH"); path != "" {
		t.Setenv("PATH", path)
	}
	t.Setenv("TOPICTREE_JOB", os.Getenv("TT_COMMAND_PROPOSAL_JOB"))
	t.Setenv(commandDepthVar, os.Getenv("TT_COMMAND_PROPOSAL_DEPTH"))
	if session := os.Getenv("TT_COMMAND_PROPOSAL_SESSION"); session != "" {
		t.Setenv("CLAUDE_CODE_SESSION_ID", session)
		t.Setenv("CLAUDECODE", "1")
	}
	for i, arg := range os.Args {
		if arg == "--" {
			os.Exit(run(os.Args[i+1:]))
		}
	}
	t.Fatal("missing CLI arguments")
}

func commandProposalCall(t *testing.T, store, job, depth, input string, args ...string) *exec.Cmd {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Args[0], append([]string{"-test.run=^TestCommandProposalProcess$", "--"}, args...)...)
	cmd.Env = append(os.Environ(), "TT_COMMAND_PROPOSAL_TEST="+store, "TT_COMMAND_PROPOSAL_JOB="+job, "TT_COMMAND_PROPOSAL_DEPTH="+depth)
	cmd.Stdin = strings.NewReader(input)
	return cmd
}

func commandProposalResult(t *testing.T, cmd *exec.Cmd) (out, errOut string, code int) {
	t.Helper()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || cmd.Err != nil || cmd.ProcessState.ExitCode() < 0 {
			t.Fatalf("running %v: %v\n%s", cmd.Args, err, stderr.String())
		}
		code = exit.ExitCode()
	}
	return string(stdout), stderr.String(), code
}

func makeTestCommandProposal(t *testing.T, store string, args ...string) (id, description string) {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	if _, err := writer.WriteString("unread input"); err != nil {
		t.Fatal(err)
	}
	cmd := commandProposalCall(t, store, "preview-job", "2", "", append([]string{"preview"}, args...)...)
	cmd.Stdin = reader // stdin stays open throughout the proposal call
	out, errOut, code := commandProposalResult(t, cmd)
	first, rest, _ := strings.Cut(errOut, "\n")
	id, ok := strings.CutPrefix(first, "topictree: proposed ")
	if code != 1 || out != "" || !ok || !regexp.MustCompile(`^c[0-9a-f]{12}$`).MatchString(id) {
		t.Fatalf("expected a proposal, got exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	_, command, ok := strings.Cut(rest, "topictree confirm "+id+" ")
	if !ok {
		t.Fatalf("missing confirm command: %s", errOut)
	}
	quoted := strings.TrimSuffix(command, "\n")
	if len(quoted) < 2 || quoted[0] != '\'' || quoted[len(quoted)-1] != '\'' {
		t.Fatalf("description is not single quoted: %q", quoted)
	}
	return id, strings.ReplaceAll(quoted[1:len(quoted)-1], `'\''`, "'")
}

func runTestCommandProposal(t *testing.T, store string, args ...string) (string, string, int) {
	t.Helper()
	return commandProposalResult(t, commandProposalCall(t, store, "", "", "confirmation input", args...))
}

func assertCommandRuns(t *testing.T, store string, want int) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(store, "ran"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if got := strings.Count(string(b), "run\n"); got != want {
		t.Fatalf("child ran %d times, want %d", got, want)
	}
}

func TestCommandProposalReusesEqualRun(t *testing.T) {
	store := commandProposalStore(t, commandProposalEntry)
	first, text := makeTestCommandProposal(t, store)
	second, other := makeTestCommandProposal(t, store)
	if first != second || text != other {
		t.Fatalf("two identical invocations produced (%s, %q) and (%s, %q)", first, text, second, other)
	}
	assertCommandRuns(t, store, 0)
	if _, errOut, code := runTestCommandProposal(t, store, "confirm", first, text); code != 0 {
		t.Fatalf("confirming first proposal: exit %d, %s", code, errOut)
	}
	assertCommandRuns(t, store, 1)
	if _, errOut, code := runTestCommandProposal(t, store, "confirm", first, text); code != 1 || !strings.Contains(errOut, "no proposal "+first) {
		t.Fatalf("reusing first proposal: exit %d, %s", code, errOut)
	}
}

func TestCommandProposalDifferentArgumentsGetNewID(t *testing.T) {
	store := commandProposalStore(t, commandProposalEntry)
	first, text := makeTestCommandProposal(t, store, "first argument")
	second, other := makeTestCommandProposal(t, store, "second argument")
	if first == second || text == other {
		t.Fatalf("distinct invocations produced (%s, %q) and (%s, %q)", first, text, second, other)
	}
	if _, errOut, code := runTestCommandProposal(t, store, "confirm", first, text); code != 0 {
		t.Fatalf("confirming first proposal: exit %d, %s", code, errOut)
	}
	if out, errOut, code := runTestCommandProposal(t, store, "status", second); code != 0 || !strings.Contains(out, second) {
		t.Fatalf("second proposal should still wait: exit %d, %s%s", code, out, errOut)
	}
}

func TestConfirmPreservesProposingSession(t *testing.T) {
	const entry = `preview:
  about: Preview the result
  sh: printf '%s\n' "${CLAUDE_CODE_SESSION_ID-unset}"
  ask: true
`
	const proposer = "01234567-89ab-cdef-0123-456789abcdef"
	const confirmer = "fedcba98-7654-3210-fedc-ba9876543210"
	for _, tc := range []struct{ name, proposed, confirmed, want string }{
		{"plain terminal", proposer, "", proposer},
		{"different session", proposer, confirmer, proposer},
		{"proposal without session", "", confirmer, "unset"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := commandProposalStore(t, entry)
			t.Setenv("TT_COMMAND_PROPOSAL_SESSION", tc.proposed)
			id, description := makeTestCommandProposal(t, store)
			t.Setenv("TT_COMMAND_PROPOSAL_SESSION", tc.confirmed)
			out, errOut, code := runTestCommandProposal(t, store, "confirm", id, description)
			if code != 0 || errOut != "" || out != tc.want+"\n" {
				t.Fatalf("confirm exited %d with stdout %q, stderr %q; want session %q", code, out, errOut, tc.want)
			}
		})
	}
}

func TestConfirmCommandEntryChanged(t *testing.T) {
	t.Run("committed metadata changed", func(t *testing.T) {
		store := commandProposalStore(t, commandProposalEntry)
		id, text := makeTestCommandProposal(t, store)
		writeCommandTestFile(t, filepath.Join(store, ".git", "test-head"), strings.Replace(commandProposalEntry, "Preview the result", "New description", 1))
		if _, errOut, code := runTestCommandProposal(t, store, "confirm", id, text); code != 1 || !strings.Contains(errOut, "changed") || !strings.Contains(errOut, "topictree preview") {
			t.Fatalf("confirming changed entry: exit %d, %s", code, errOut)
		}
		assertCommandRuns(t, store, 0)
	})
	t.Run("disk-only edit", func(t *testing.T) {
		store := commandProposalStore(t, commandProposalEntry)
		id, text := makeTestCommandProposal(t, store)
		writeCommandTestFile(t, filepath.Join(store, defaultCommandsFile), strings.Replace(commandProposalEntry, "echo run >> ran", "exit 24", 1))
		if _, errOut, code := runTestCommandProposal(t, store, "confirm", id, text); code != 0 {
			t.Fatalf("confirming HEAD after a disk edit: exit %d, %s", code, errOut)
		}
		assertCommandRuns(t, store, 1)
	})
}

func raceTestCommandProposals(t *testing.T, againstConfirm bool) {
	t.Helper()
	store := commandProposalStore(t, commandProposalEntry)
	id, text := makeTestCommandProposal(t, store)
	args := [][]string{{"confirm", id, text}, {"discard", id}}
	if againstConfirm {
		args[1] = args[0]
	}
	type result struct {
		errOut string
		code   int
	}
	var commands []*exec.Cmd
	for _, args := range args {
		commands = append(commands, commandProposalCall(t, store, "", "", "", args...))
	}
	var stderr [2]bytes.Buffer
	for i, cmd := range commands {
		cmd.Stderr = &stderr[i]
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
	}
	var results [2]result
	for i, cmd := range commands {
		err := cmd.Wait()
		if err != nil && cmd.ProcessState == nil {
			t.Fatal(err)
		}
		results[i] = result{stderr[i].String(), cmd.ProcessState.ExitCode()}
	}
	winner := -1
	for i, r := range results {
		switch {
		case r.code == 0 && winner == -1:
			winner = i
		case r.code == 1 && strings.Contains(r.errOut, "no proposal "+id):
		default:
			t.Fatalf("expected one winner in the race: %+v", results)
		}
	}
	if winner < 0 {
		t.Fatalf("neither call won: %+v", results)
	}
	if winner == 0 || againstConfirm {
		assertCommandRuns(t, store, 1)
	} else {
		assertCommandRuns(t, store, 0)
	}
}

func TestConfirmDiscardRace(t *testing.T) { raceTestCommandProposals(t, false) }
func TestConfirmTwiceRace(t *testing.T)   { raceTestCommandProposals(t, true) }

func TestConfirmReleasesLockBeforeLaunch(t *testing.T) {
	entry := strings.Replace(commandProposalEntry, "echo run >> ran", "touch started; while [ ! -f finish ]; do sleep 0.05; done", 1)
	store := commandProposalStore(t, entry)
	id, text := makeTestCommandProposal(t, store)
	cmd := commandProposalCall(t, store, "", "", "", "confirm", id, text)
	finish := filepath.Join(store, "finish")
	t.Cleanup(func() { _ = os.WriteFile(finish, nil, 0o644) })
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	deadline := time.After(5 * time.Second)
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for !exists(filepath.Join(store, "started")) {
		select {
		case err := <-done:
			t.Fatalf("confirm exited before the child started: %v", err)
		case <-deadline:
			t.Fatal("child did not start")
		case <-tick.C:
		}
	}
	unlock, err := filelock.File(filepath.Join(store, ".git", "topictree", "lock"), 0)
	if err != nil {
		t.Fatalf("child started with the store lock held: %v", err)
	}
	unlock()
	writeCommandTestFile(t, finish, "")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestCommandProposalFileMode(t *testing.T) {
	skipOnWindows(t, "file mode bits 0600 do not exist on Windows")
	store := commandProposalStore(t, commandProposalEntry)
	id, _ := makeTestCommandProposal(t, store)
	fi, err := os.Stat(filepath.Join(store, ".git", "topictree", "proposals", id))
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got != 0o600 {
		t.Fatalf("proposal mode is %04o, want 0600", got)
	}
}

func TestCommandProposalTooLong(t *testing.T) {
	entry := strings.Replace(commandProposalEntry, "echo run >> ran", "echo run >> ran; true data-00", 1)
	store := commandProposalStore(t, entry)
	writeCommandTestFile(t, filepath.Join(store, "data-00"), "data")
	t.Setenv("TT_COMMAND_PROPOSAL_PATH", "/bin:/usr/bin:/"+strings.Repeat("p", 985))
	out, errOut, code := commandProposalResult(t, commandProposalCall(t, store, "preview-job", "", "", "preview", strings.Repeat("\u202e", 90)))
	if code != 1 || out != "" || !strings.Contains(errOut, "too long") || strings.Contains(errOut, "proposed ") {
		t.Fatalf("overlong escaped description: exit %d, %s%s", code, out, errOut)
	}
	assertCommandRuns(t, store, 0)
	if got := (&State{gitDir: filepath.Join(store, ".git")}).proposals(); len(got) != 0 {
		t.Fatalf("overlong description saved %d proposals", len(got))
	}
}

func TestProposalTextsAgree(t *testing.T) {
	const basePath = "/bin:/usr/bin"
	longPath := basePath + ":/" + strings.Repeat("p", 1000-len(basePath)-2)
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(longPath)))
	for _, tc := range []struct {
		name, path string
		fileCount  int
		withEnv    bool
	}{
		{"fits", basePath, 1, false},
		{"PATH compacted", longPath, 1, false},
		{"PATH and files compacted", longPath, 14, false},
		{"PATH compacted with env", longPath, 1, true},
		{"PATH compacted with env and multiple files", longPath, 2, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var paths []string
			for i := range tc.fileCount {
				paths = append(paths, fmt.Sprintf("data-%02d", i))
			}
			entry := strings.Replace(commandProposalEntry, "echo run >> ran", "echo run >> ran; true "+strings.Join(paths, " "), 1)
			if tc.withEnv {
				entry += "  env: {PREVIEW_MODE: summary}\n"
			}
			store := commandProposalStore(t, entry)
			for _, path := range paths {
				writeCommandTestFile(t, filepath.Join(store, path), "data")
			}
			t.Setenv("TT_COMMAND_PROPOSAL_PATH", tc.path)
			out, stderr, code := commandProposalResult(t, commandProposalCall(t, store, "test", "", "", "preview"))
			first, _, _ := strings.Cut(stderr, "\n")
			id, proposed := strings.CutPrefix(first, "topictree: proposed ")
			if code != 1 || out != "" || !proposed {
				t.Fatalf("proposal exited %d: %s%s", code, out, stderr)
			}
			_, shown, hasLaunch := strings.Cut(stderr, "\nstore ")
			text, command, hasConfirm := strings.Cut("store "+shown, "\ntopictree confirm ")
			text = strings.TrimSuffix(text, "\n"+commandConfirmCovers("preview", true))
			if !hasLaunch || !hasConfirm || "topictree confirm "+command != confirmLine(id, text)+"\n" {
				t.Fatalf("proposal and confirmation text differ: %s", stderr)
			}
			if strings.Count(text, "\n")+1 > textLines || len(escapeConfirmText(text)) > textBytes {
				t.Fatalf("confirmation exceeds the text limits: %q", text)
			}
			wantPath := "PATH " + fmt.Sprintf("%q", tc.path)
			if tc.path == longPath {
				wantPath = "PATH sha256:" + digest[:12] + ", 3 entries"
			}
			var fileDescriptions []string
			for _, path := range paths {
				fileDescriptions = append(fileDescriptions, path+" "+commandTestCommit[:12])
			}
			wantFiles := "files " + strings.Join(fileDescriptions, ", ")
			if tc.fileCount == 14 {
				p := (&State{gitDir: filepath.Join(store, ".git")}).loadCommandProposal(id)
				if p == nil {
					t.Fatalf("proposal %s was not saved", id)
				}
				v := commandVersion{Entry: p.Entry, Files: make(map[string]string)}
				for _, path := range paths {
					v.Files[path] = commandTestCommit
				}
				wantFiles = fmt.Sprintf("files %d, version %s", tc.fileCount, v.key()[:12])
			}
			if tc.path == longPath {
				wantPath += ", " + wantFiles + "; topictree status " + id + " shows everything"
				wantFiles = ""
			}
			lines := strings.Split(text, "\n")
			if tc.withEnv && (len(lines) != textLines || !slices.Contains(lines, `env "PREVIEW_MODE=summary"`)) {
				t.Errorf("expected %d lines including the env override, got %q", textLines, text)
			}
			for _, want := range []string{wantPath, wantFiles} {
				if want != "" && !slices.Contains(lines, want) {
					t.Errorf("missing %q in %q", want, text)
				}
			}
			status, stderr, code := runTestCommandProposal(t, store, "status", id)
			if code != 0 || !strings.Contains(status, confirmLine(id, text)+"\n") ||
				!strings.Contains(status, "\nPATH "+fmt.Sprintf("%q", tc.path)+"\n") {
				t.Fatalf("detailed status exited %d: %s%s", code, status, stderr)
			}
			for _, path := range paths {
				if !strings.Contains(status, "\n"+path+" "+commandTestCommit+"\n") {
					t.Errorf("detailed status omits the full blob for %s: %s", path, status)
				}
			}
			if tc.path == longPath {
				// A PATH lacking the proposal's entries is refused, naming them.
				t.Setenv("TT_COMMAND_PROPOSAL_PATH", "/nonexistent")
				if _, stderr, code := runTestCommandProposal(t, store, "confirm", id, text); code != 1 ||
					!strings.Contains(stderr, "not on this shell's PATH: \"/bin\", \"/usr/bin\", \"/p") {
					t.Fatalf("confirming from a PATH without the proposal's entries exited %d: %s", code, stderr)
				}
				assertCommandRuns(t, store, 0)
				// Every entry on the shell's PATH, in another order and with
				// more entries, confirms; the launch uses the proposal's PATH.
				entries := filepath.SplitList(longPath)
				slices.Reverse(entries)
				t.Setenv("TT_COMMAND_PROPOSAL_PATH", strings.Join(append(entries, "/extra/"), string(filepath.ListSeparator)))
			}
			if _, stderr, code := runTestCommandProposal(t, store, "confirm", id, text); code != 0 {
				t.Fatalf("confirm exited %d: %s", code, stderr)
			}
			assertCommandRuns(t, store, 1)
		})
	}
}

func TestClaimRecordFailureKeepsProposal(t *testing.T) {
	store := commandProposalStore(t, commandProposalEntry)
	id, text := makeTestCommandProposal(t, store)
	path := confirmedPath(store)
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	out, stderr, code := runTestCommandProposal(t, store, "confirm", id, text)
	if code != 1 || out != "" || !strings.Contains(stderr, path) {
		t.Fatalf("record failure exited %d: %s%s", code, out, stderr)
	}
	assertCommandRuns(t, store, 0)
	if _, stderr, code := runTestCommandProposal(t, store, "status", id); code != 0 {
		t.Fatalf("proposal was not kept: exit %d, %s", code, stderr)
	}
}

func TestConfirmGivesNullStdin(t *testing.T) {
	entry := strings.Replace(commandProposalEntry, "echo run >> ran", `'test -c /dev/fd/0 && ! read -r line && echo "$TOPICTREE_BY:$TOPICTREE_DEPTH:$TOPICTREE_JOB"'`, 1)
	store := commandProposalStore(t, entry)
	id, text := makeTestCommandProposal(t, store)
	out, errOut, code := runTestCommandProposal(t, store, "confirm", id, text)
	if code != 0 || out != "job:preview-job:3:preview-job\n" {
		t.Fatalf("expected null stdin and original provenance/depth: exit %d, %s%s", code, out, errOut)
	}
}

func TestConfirmRechecksScript(t *testing.T) {
	store := commandProposalStore(t, strings.Replace(commandProposalEntry, "sh: echo run >> ran", "run: [./script]", 1))
	script := filepath.Join(store, "script")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho run >> ran\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	id, text := makeTestCommandProposal(t, store)
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexit 7\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, errOut, code := runTestCommandProposal(t, store, "confirm", id, text); code != 1 || !strings.Contains(errOut, "differs from HEAD") {
		t.Fatalf("confirming dirty script: exit %d, %s", code, errOut)
	}
	assertCommandRuns(t, store, 0)
	if _, errOut, code := runTestCommandProposal(t, store, "discard", id); code != 0 {
		t.Fatalf("discarding rejected proposal: exit %d, %s", code, errOut)
	}
}

func TestConfirmConsumesLaunchFailure(t *testing.T) {
	store := commandProposalStore(t, commandProposalEntry)
	program := filepath.Join(t.TempDir(), "broken")
	if err := os.WriteFile(program, []byte("#!/missing-interpreter\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	entry := strings.Replace(commandProposalEntry, "sh: echo run >> ran", "run: ["+program+"]", 1)
	writeCommandTestFile(t, filepath.Join(store, ".git", "test-head"), entry)
	id, text := makeTestCommandProposal(t, store)
	if _, errOut, code := runTestCommandProposal(t, store, "confirm", id, text+"wrong"); code != 1 || !strings.Contains(errOut, "does not match") {
		t.Fatalf("confirming altered text: exit %d, %s", code, errOut)
	}
	if _, errOut, code := runTestCommandProposal(t, store, "confirm", id, text); code != 127 || !strings.Contains(errOut, "consumed, did not start") {
		t.Fatalf("confirming a broken program: exit %d, %s", code, errOut)
	}
	if _, errOut, code := runTestCommandProposal(t, store, "confirm", id, text); code != 1 || !strings.Contains(errOut, "no proposal "+id) {
		t.Fatalf("retrying the consumed proposal: exit %d, %s", code, errOut)
	}
}

func TestStatusNeverLaunches(t *testing.T) {
	store := commandProposalStore(t, commandProposalEntry)
	id, text := makeTestCommandProposal(t, store)
	writeCommandTestFile(t, filepath.Join(store, ".git", "test-head"), "")
	out, errOut, code := runTestCommandProposal(t, store, "status", id)
	if code != 0 || !strings.Contains(out, text) || !strings.Contains(out, "topictree confirm "+id) {
		t.Fatalf("status should show the saved launch: exit %d, %s%s", code, out, errOut)
	}
	assertCommandRuns(t, store, 0)
}

func TestMissingPathEntries(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses Unix paths")
	}
	dir, err := filepath.EvalSymlinks(t.TempDir()) // macOS: /var is a link
	if err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(dir, "real")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		recorded, current string
		want              []string
	}{
		{"/usr/bin:/bin", "/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin", nil},
		{"/bin:/usr/bin", "/usr/bin:/bin", nil},
		{"/usr/bin/:/bin/.", "/usr/bin:/bin", nil},
		{link, real, []string{link}},
		{"/usr/bin/../bin", "/usr/bin:/bin", []string{"/usr/bin/../bin"}},
		{"/usr/bin/../bin", "/usr/bin/../bin", nil},
		{real + "/", link, nil},
		{"/tmp/x:/usr/bin", "/usr/bin:/bin", []string{"/tmp/x"}},
		{"/a:/a:/usr/bin", "/usr/bin", []string{"/a"}},
		{".:/usr/bin", "/usr/bin", []string{"."}},
		{"::/usr/bin", "/usr/bin", []string{""}},
		{".:/usr/bin", ".:/usr/bin", nil},
		{"", "/usr/bin", nil},
	} {
		if got := missingPathEntries(tc.recorded, tc.current); !slices.Equal(got, tc.want) {
			t.Errorf("missingPathEntries(%q, %q) = %q, want %q", tc.recorded, tc.current, got, tc.want)
		}
	}
	// A system link owned by root, such as /bin -> usr/bin on merged-/usr
	// systems or /etc -> private/etc on macOS, still matches its target.
	for _, system := range []string{"/bin", "/etc", "/tmp"} {
		info, err := os.Lstat(system)
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			continue
		}
		target, err := filepath.EvalSymlinks(system)
		if err != nil {
			t.Fatal(err)
		}
		if got := missingPathEntries(system, target); got != nil {
			t.Errorf("root-owned link %s refused against its target %s: %q", system, target, got)
		}
		// A directory below a folder anyone can write is not trusted.
		if system == "/tmp" {
			if got := missingPathEntries("/tmp/x", target+"/x"); !slices.Equal(got, []string{"/tmp/x"}) {
				t.Errorf("/tmp/x matched through a world-writable folder: %q", got)
			}
		}
	}
}

func TestMissingPathTextControlCharacters(t *testing.T) {
	text := missingPathText("c0ffee", "store", []string{"/a\n\x1b[31mtopictree: forged"})
	if strings.ContainsAny(text, "\n\x1b") || strings.Contains(text, "run PATH=") {
		t.Errorf("a control character reached the message or its command: %q", text)
	}
	text = missingPathText("c0ffee", "store", []string{"/a\u202e/b"})
	if strings.ContainsRune(text, '\u202e') || strings.Contains(text, "run PATH=") {
		t.Errorf("a format character reached the message or its command: %q", text)
	}
}

func TestProposalSaysWhatConfirmCovers(t *testing.T) {
	for _, tc := range []struct{ name, entry, word, covers string }{
		{"without ask", strings.Replace(strings.Replace(commandProposalEntry, "preview:", "plain:", 1), "  ask: true\n", "", 1), "plain",
			"topictree: confirming approves this version of plain for any arguments, not only these; to have every assistant or job call proposed, give its definition ask: true."},
		{"with ask", commandProposalEntry, "preview",
			"topictree: confirming runs preview with these arguments only; ask: true in its definition proposes every assistant or job call."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := commandProposalStore(t, tc.entry)
			t.Setenv("TT_COMMAND_PROPOSAL_PATH", "/bin:/usr/bin")
			out, errOut, code := commandProposalResult(t, commandProposalCall(t, store, "preview-job", "", "", tc.word, "arg"))
			first, _, _ := strings.Cut(errOut, "\n")
			id, ok := strings.CutPrefix(first, "topictree: proposed ")
			if code != 1 || out != "" || !ok {
				t.Fatalf("expected a proposal, got exit %d, stdout %q, stderr %q", code, out, errOut)
			}
			_, shown, _ := strings.Cut(errOut, "\nstore ")
			text, rest, ok := strings.Cut("store "+shown, "\n"+tc.covers+"\n")
			if !ok {
				t.Fatalf("missing the line saying what a confirmation covers: %q", errOut)
			}
			// The line sits after the confirmation text and before the confirm line, outside the text.
			if want := confirmLine(id, text) + "\n"; rest != want {
				t.Fatalf("the confirm line should follow the covers line:\n got %q\nwant %q", rest, want)
			}
			if strings.Contains(text, "confirming") || strings.Count(text, "\n")+1 > textLines || len(escapeConfirmText(text)) > textBytes {
				t.Fatalf("confirmation text changed or exceeds its limits: %q", text)
			}
			p := (&State{gitDir: filepath.Join(store, ".git")}).loadCommandProposal(id)
			if p == nil {
				t.Fatalf("proposal %s was not saved", id)
			}
			if got := p.describe(false); got != text {
				t.Fatalf("describe changed:\n got %q\nwant %q", got, text)
			}
		})
	}
}

// A status shown later says what confirming covers when the proposal's own
// call would have said it: a repository command whose current definition is the
// one proposed, without ask: true.
func TestProposalStatusSaysWhatConfirmCovers(t *testing.T) {
	const plainEntry = "plain:\n  about: Plain\n  sh: echo run >> ran\n"
	covers := strings.TrimPrefix(commandConfirmCovers("plain", false), "topictree: ")
	propose := func(t *testing.T, store, word string) string {
		t.Helper()
		t.Setenv("TT_COMMAND_PROPOSAL_PATH", "/bin:/usr/bin")
		_, errOut, code := commandProposalResult(t, commandProposalCall(t, store, "preview-job", "", "", word, "arg"))
		first, _, _ := strings.Cut(errOut, "\n")
		id, ok := strings.CutPrefix(first, "topictree: proposed ")
		if code != 1 || !ok {
			t.Fatalf("expected a proposal, got exit %d, stderr %q", code, errOut)
		}
		return id
	}
	// The line stands between the proposal's own lines and the confirm line.
	status := func(t *testing.T, store, id string) string {
		t.Helper()
		out, errOut, code := runTestCommandProposal(t, store, "status", id)
		if code != 0 {
			t.Fatalf("status exited %d: %s%s", code, out, errOut)
		}
		return out
	}
	t.Run("without ask", func(t *testing.T) {
		store := commandProposalStore(t, plainEntry)
		id := propose(t, store, "plain")
		out := status(t, store, id)
		if got := strings.Count(out, covers+"\n"); got != 1 || !strings.Contains(out, "\n"+covers+"\ntopictree confirm "+id+" '") {
			t.Fatalf("the sentence should stand once, directly before the confirm line: %q", out)
		}
	})
	t.Run("with ask", func(t *testing.T) {
		store := commandProposalStore(t, commandProposalEntry)
		id := propose(t, store, "preview")
		if out := status(t, store, id); strings.Contains(out, "confirming") {
			t.Fatalf("ask: true should print no such line: %q", out)
		}
	})
	t.Run("definition changed", func(t *testing.T) {
		store := commandProposalStore(t, plainEntry)
		id := propose(t, store, "plain")
		changed := strings.Replace(plainEntry, "Plain", "Changed", 1)
		writeCommandTestFile(t, filepath.Join(store, defaultCommandsFile), changed)
		writeCommandTestFile(t, filepath.Join(store, ".git", "test-head"), changed)
		if out := status(t, store, id); strings.Contains(out, "confirming") || !strings.Contains(out, "topictree confirm "+id+" '") {
			t.Fatalf("a changed definition should print no such line: %q", out)
		}
	})
	t.Run("definitions unreadable", func(t *testing.T) {
		store := commandProposalStore(t, plainEntry)
		id := propose(t, store, "plain")
		writeCommandTestFile(t, filepath.Join(store, ".git", "test-head"), "plain: [\n")
		if out := status(t, store, id); strings.Contains(out, "confirming") || !strings.Contains(out, "topictree confirm "+id+" '") {
			t.Fatalf("unreadable definitions should print no such line: %q", out)
		}
	})
	t.Run("local command", func(t *testing.T) {
		// A local command has the same digest rule but no source of "repository".
		const mine = "mine:\n  about: Mine\n  sh: echo run\n"
		root := commandTestStore(t, map[string]string{defaultCommandsFile: plainEntry}, nil)
		t.Chdir(root)
		writeCommandTestFile(t, localCommandsFile(), mine)
		set := loadCommands(true)
		for word, want := range map[string]string{"plain": covers, "mine": ""} {
			c := set.Cmds[word]
			if c == nil {
				t.Fatalf("%s is not defined: %+v", word, set)
			}
			digest := commandEntryDigest(c)
			p := &commandProposal{Word: word, Entry: hex.EncodeToString(digest[:])}
			if got := statusConfirmCovers(p); got != want {
				t.Errorf("%s (%s): got %q, want %q", word, c.Source, got, want)
			}
		}
	})
	t.Run("old format", func(t *testing.T) {
		store := commandProposalStore(t, plainEntry)
		id := propose(t, store, "plain")
		s := &State{gitDir: filepath.Join(store, ".git")}
		p := s.loadCommandProposal(id)
		if p == nil {
			t.Fatalf("proposal %s was not saved", id)
		}
		p.Format = commandProposalFormat - 1
		if err := s.saveCommandProposal(p); err != nil {
			t.Fatal(err)
		}
		out := status(t, store, id)
		if strings.Contains(out, "confirming") || !strings.Contains(out, fmt.Sprintf(oldCommandProposal, id)) {
			t.Fatalf("an old-format proposal should print today's sentence only: %q", out)
		}
	})
}
