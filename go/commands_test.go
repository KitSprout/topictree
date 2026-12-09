package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"topictree/internal/userconf"
)

const commandSettings = head3 + folders3

func commandEntry(word, about string) string {
	return fmt.Sprintf("%s:\n  about: %s\n  sh: echo ok\n", word, about)
}

func writeCommandTestFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Use a read-only Git fixture. Its tree is independent of the working files.
func commandTestStore(t *testing.T, disk, committed map[string]string) string {
	t.Helper()
	if disk[settingsFile] == "" {
		disk[settingsFile] = commandSettings
	}
	if committed == nil {
		committed = disk
	}
	root := storeIn(t, disk)
	config := t.TempDir()
	t.Setenv("HOME", config)
	t.Setenv("XDG_CONFIG_HOME", config)
	t.Setenv("APPDATA", config)
	stubCommandGit(t, committed)
	return root
}

const commandTestCommit = "0123456789abcdef0123456789abcdef01234567"

func stubCommandGit(t *testing.T, files map[string]string) {
	t.Helper()
	previous := commandsGit
	t.Cleanup(func() { commandsGit = previous })
	commandsGit = func(args ...string) (string, error) {
		if len(args) > 2 && args[0] == "-C" {
			args = args[2:]
		}
		if reflect.DeepEqual(args, []string{"rev-parse", "HEAD"}) {
			return commandTestCommit + "\n", nil
		}
		if len(args) == 7 && reflect.DeepEqual(args[:6], []string{"--literal-pathspecs", "ls-tree", "-z", "--full-tree", commandTestCommit, "--"}) {
			path := args[6]
			if _, ok := files[path]; ok {
				return "100644 blob " + commandTestCommit + "\t" + path + "\x00", nil
			}
			for file := range files {
				if strings.HasPrefix(file, path+"/") {
					return "040000 tree " + commandTestCommit + "\t" + path + "\x00", nil
				}
			}
			return "", nil
		}
		if len(args) >= 2 {
			file, committed := strings.CutPrefix(args[len(args)-1], commandTestCommit+":")
			if content, ok := files[file]; committed && ok {
				switch args[0] {
				case "cat-file":
					return strconv.Itoa(len(content)) + "\n", nil
				case "show":
					return content, nil
				}
			}
		}
		t.Fatalf("unexpected Git read %q", args)
		return "", nil
	}
}

func TestCommandsParseFullEntry(t *testing.T) {
	const text = `publish:
  about: Publish the HTML pages and sync them to the site folder.
  usage: publish [--dry-run] <target>
  help: |
    Builds the pages under site/ and copies them to the target folder.
    <target> is a folder name from site/targets.txt.
  args:
    - name: target
      about: the target folder's name
      required: true
    - name: --dry-run
      about: show what would be copied, copy nothing
  examples:
    - run: publish blog
      about: publish to the blog folder
    - run: publish --dry-run blog
  run: [./scripts/publish.sh]
  ask: true
  env:
    SITE_ROOT: site
  cwd: site
  os: [darwin, linux]
`
	root := commandTestStore(t, map[string]string{"commands.yaml": text}, nil)
	if err := os.Mkdir(filepath.Join(root, "site"), 0o755); err != nil {
		t.Fatal(err)
	}
	want := &userCommand{
		Word: "publish", About: "Publish the HTML pages and sync them to the site folder.",
		Usage:    "publish [--dry-run] <target>",
		Help:     "Builds the pages under site/ and copies them to the target folder.\n<target> is a folder name from site/targets.txt.\n",
		Args:     []cmdArg{{Name: "target", About: "the target folder's name", Required: true}, {Name: "--dry-run", About: "show what would be copied, copy nothing"}},
		Examples: []cmdExample{{Run: "publish blog", About: "publish to the blog folder"}, {Run: "publish --dry-run blog"}},
		Run:      []string{"./scripts/publish.sh"}, Ask: true, Env: map[string]string{"SITE_ROOT": "site"}, Cwd: "site",
		OS: []string{"darwin", "linux"}, Source: "repository", File: "commands.yaml",
	}
	if !contains(want.OS, runtime.GOOS) {
		got := parseCommandFile(text, nil, "repository", want.File, "")
		if entry := got.definitions["publish"]; entry == nil || !reflect.DeepEqual(entry.cmd, want) || len(got.problems) != 0 {
			t.Fatalf("publish definition = %+v, want %+v; problems: %v", entry, want, got.problems)
		}
		return
	}
	if got := loadCommands(false); !reflect.DeepEqual(got.Cmds["publish"], want) || len(got.Problems) != 0 || len(got.Refused) != 0 {
		t.Fatalf("publish = %+v, want %+v; set: %+v", got.Cmds["publish"], want, got)
	}
	want.Commit = commandTestCommit
	if got := loadCommands(true); !reflect.DeepEqual(got.Cmds["publish"], want) || len(got.Problems) != 0 {
		t.Fatalf("committed publish = %+v, want %+v; set: %+v", got.Cmds["publish"], want, got)
	}
}

func TestCommandsRefuseBadEntries(t *testing.T) {
	const about = "  about: Example\n"
	const sh = "  sh: echo ok\n"
	for _, tc := range []struct{ name, body, reason string }{
		{"misspelled ask", about + sh + "  aks: true\n", "aks"},
		{"duplicate key", about + sh + "  ask: true\n  ask: false\n", "duplicate"},
		{"entry type", "  - wrong\n", "map"},
		{"ask string", about + sh + "  ask: \"yes\"\n", "ask"},
		{"ask null", about + sh + "  ask:\n", "ask"},
		{"ask implicit string", about + sh + "  ask: yes\n", "ask"},
		{"both forms", about + sh + "  run: [echo]\n", "exactly one"},
		{"neither form", about, "exactly one"},
		{"empty run", about + "  run: []\n", "run"},
		{"empty program", about + "  run: ['']\n", "program"},
		{"run not strings", about + "  run: [echo, 1]\n", "run"},
		{"run type", about + "  run: echo\n", "run"},
		{"empty shell", about + "  sh: '  '\n", "sh"},
		{"wrong shell type", about + "  sh: [echo]\n", "sh"},
		{"missing about", sh, "about"},
		{"multiline about", sh + "  about: |\n    first\n    second\n", "about"},
		{"wrong about type", sh + "  about: true\n", "about"},
		{"usage word", about + sh + "  usage: examplex [args]\n", "usage"},
		{"help type", about + sh + "  help: [text]\n", "help"},
		{"args type", about + sh + "  args: {}\n", "args"},
		{"args unknown key", about + sh + "  args: [{name: target, about: destination, checked: true}]\n", "checked"},
		{"args missing about", about + sh + "  args: [{name: target}]\n", "about"},
		{"args required type", about + sh + "  args: [{name: target, about: destination, required: 'true'}]\n", "required"},
		{"examples duplicate key", about + sh + "  examples: [{run: example, run: example}]\n", "duplicate"},
		{"examples missing run", about + sh + "  examples: [{about: demonstration}]\n", "run"},
		{"examples wrong invocation", about + sh + "  examples: [{run: topictree example}]\n", "run"},
		{"bad env name", about + sh + "  env: {1NAME: value}\n", "env"},
		{"env case collision", about + sh + "  env: {SAME: one, same: two}\n", "duplicate"},
		{"env value type", about + sh + "  env: {SITE: 1}\n", "env"},
		{"env value NUL", about + sh + "  env: {SITE: \"a\\0b\"}\n", "env"},
		{"escape cwd", about + sh + "  cwd: ../outside\n", "cwd"},
		{"rooted cwd", about + sh + "  cwd: /outside\n", "cwd"},
		{"Windows cwd", about + sh + "  cwd: 'C:outside'\n", "cwd"},
		{"missing cwd", about + sh + "  cwd: missing\n", "cwd"},
		{"file cwd", about + sh + "  cwd: topictree.yaml\n", "cwd"},
		{"unknown os", about + sh + "  os: [plan9]\n", "os"},
		{"empty os", about + sh + "  os: []\n", "os"},
		{"duplicate os", about + sh + "  os: [linux, linux]\n", "os"},
		{"timeout deferred", about + sh + "  timeout: 1s\n", "timeout"},
		{"group deferred", about + sh + "  group: tools\n", "group"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			commandTestStore(t, map[string]string{"commands.yaml": "example:\n" + tc.body + commandEntry("other", "Works")}, nil)
			got := loadCommands(false)
			if got.Cmds["example"] != nil || got.Cmds["other"] == nil || !strings.Contains(got.Refused["example"], tc.reason) || !commandProblemsMatch(got, "command-invalid") {
				t.Fatalf("expected one invalid entry: %+v", got)
			}
		})
	}
	for _, name := range []string{"CLAUDECODE", "CLAUDE_CODE_ENTRYPOINT", "AI_AGENT", "TOPICTREE_JOB", "topictree_any", "tt_any"} {
		t.Run(name, func(t *testing.T) {
			commandTestStore(t, map[string]string{"commands.yaml": "example:\n" + about + sh + "  env: {" + name + ": value}\n"}, nil)
			got := loadCommands(false)
			if got.Cmds["example"] != nil || !strings.Contains(got.Refused["example"], "reserved") || !commandProblemsMatch(got, "command-invalid") {
				t.Fatalf("expected reserved environment name to be refused: %+v", got)
			}
		})
	}
}

func TestCommandsYAMLInvalidDisablesSource(t *testing.T) {
	for _, broken := range []string{"broken: [\n", "---\nother: {}\n", "- wrong root\n"} {
		t.Run(strings.TrimSpace(broken), func(t *testing.T) {
			commandTestStore(t, map[string]string{"commands.yaml": commandEntry("example", "Works") + broken}, nil)
			got := loadCommands(false)
			if len(got.Cmds) != 0 || len(got.DiskDiff) != 0 || !commandProblemsMatch(got, "commands-unreadable") {
				t.Fatalf("malformed YAML should disable the whole source: %+v", got)
			}
			dispatch("version", []string{"--source"})
		})
	}
}

func TestCommandsBuiltinName(t *testing.T) {
	if !isBuiltinWord("commands") {
		t.Fatal("commands must be reserved for the built-in listing")
	}
	var yaml strings.Builder
	for word := range commands {
		yaml.WriteString(commandEntry(strconv.Quote(word), "Reserved"))
	}
	commandTestStore(t, map[string]string{"commands.yaml": yaml.String()}, nil)
	got := loadCommands(false)
	if len(got.Cmds) != 0 || len(got.Refused) != len(commands) || len(got.Problems) != len(commands) {
		t.Fatalf("built-in names were not all refused: %+v", got)
	}
	for word := range commands {
		if !isBuiltinWord(word) || got.Refused[word] == "" {
			t.Errorf("%q is a built-in and must be refused", word)
		}
	}
	for _, p := range got.Problems {
		if p.Code != "command-builtin-name" {
			t.Errorf("unexpected problem: %+v", p)
		}
	}
	if isBuiltinWord("publish") || isBuiltinWord("--store") {
		t.Fatal("words outside dispatch should not be built-ins")
	}
}

func TestCommandsCollision(t *testing.T) {
	commandTestStore(t, map[string]string{"commands.yaml": commandEntry("example", "Repository")}, nil)
	local := localCommandsFile()
	if want := filepath.Join(filepath.Dir(userconf.Path()), "commands.yaml"); local != want {
		t.Fatalf("local commands path = %q, want %q", local, want)
	}
	writeCommandTestFile(t, local, commandEntry("example", "Local"))
	got := loadCommands(false)
	if len(got.Cmds) != 0 || !strings.Contains(got.Refused["example"], "collision") || !commandProblemsMatch(got, "command-collision", "command-collision") {
		t.Fatalf("expected collision: %+v", got)
	}
	if got.Problems[0].Path == got.Problems[1].Path {
		t.Fatalf("expected both locations: %+v", got.Problems)
	}
	other := "windows"
	if runtime.GOOS == other {
		other = "linux"
	}
	writeCommandTestFile(t, local, commandEntry("example", "Local")+"  os: ["+other+"]\n")
	got = loadCommands(false)
	if got.Unavailable["example"] != nil || !strings.Contains(got.Refused["example"], "collision") {
		t.Fatalf("a platform filter should not hide a collision: %+v", got)
	}
}

func TestCommandsAgentReadsHEAD(t *testing.T) {
	base := commandEntry("y", "Before") + commandEntry("z", "Removed")
	disk := commandEntry("x", "Added") + commandEntry("y", "After")
	commandTestStore(t, map[string]string{"commands.yaml": disk}, map[string]string{settingsFile: commandSettings, "commands.yaml": base})
	writeCommandTestFile(t, localCommandsFile(), commandEntry("local", "Local"))
	agent, user := loadCommands(true), loadCommands(false)
	if agent.Cmds["x"] != nil || agent.Cmds["y"] == nil || agent.Cmds["y"].About != "Before" || agent.Cmds["y"].Commit != commandTestCommit || agent.Cmds["z"] == nil {
		t.Fatalf("agent should use HEAD: %+v", agent)
	}
	if user.Cmds["x"] == nil || user.Cmds["y"] == nil || user.Cmds["y"].About != "After" || user.Cmds["y"].Commit != "" || user.Cmds["z"] != nil {
		t.Fatalf("user should use disk: %+v", user)
	}
	for _, set := range []commandSet{agent, user} {
		want := map[string]string{"x": "new", "y": "changed", "z": "removed"}
		if !reflect.DeepEqual(set.DiskDiff, want) || set.Cmds["local"] == nil || set.Cmds["local"].Source != "local" || set.Cmds["local"].File != localCommandsFile() || set.Cmds["local"].Commit != "" || len(set.Problems) != 0 {
			t.Fatalf("expected disk differences and local command: %+v", set)
		}
	}
}

func TestCommandsPointerSameCommit(t *testing.T) {
	commandTestStore(t, map[string]string{
		settingsFile:      commandSettings + "commands: config/new.yaml\n",
		"config/new.yaml": commandEntry("example", "Disk pointer"),
		"config/old.yaml": commandEntry("example", "Disk old file"),
	}, map[string]string{
		settingsFile:      commandSettings + "commands: config/old.yaml\n",
		"config/new.yaml": commandEntry("example", "HEAD wrong file"),
		"config/old.yaml": commandEntry("example", "HEAD pointer"),
	})
	agent, user := loadCommands(true), loadCommands(false)
	if c := agent.Cmds["example"]; c == nil || c.File != "config/old.yaml" || c.About != "HEAD pointer" || len(agent.Problems) != 0 {
		t.Fatalf("agent should use the committed pointer and file: %+v", agent)
	}
	if c := user.Cmds["example"]; c == nil || c.File != "config/new.yaml" || c.About != "Disk pointer" || len(user.Problems) != 0 {
		t.Fatalf("user should use the disk pointer and file: %+v", user)
	}
}

func TestCommandsGitFailureIsNotAbsence(t *testing.T) {
	for _, action := range []string{"rev-parse", "ls-tree", "cat-file", "show"} {
		t.Run(action, func(t *testing.T) {
			commandTestStore(t, map[string]string{"commands.yaml": commandEntry("example", "Repository")}, nil)
			read := commandsGit
			commandsGit = func(args ...string) (string, error) {
				last := args[len(args)-1]
				if args[0] == action && (action == "rev-parse" || last == commandTestCommit+":commands.yaml") ||
					args[0] == "--literal-pathspecs" && args[1] == action && last == "commands.yaml" {
					return "", errors.New("Git read failed")
				}
				return read(args...)
			}
			writeCommandTestFile(t, localCommandsFile(), commandEntry("example", "Local"))
			got := loadCommands(true)
			if len(got.Cmds) != 0 || len(got.DiskDiff) != 0 || !strings.Contains(got.Refused["example"], "collision") || !commandProblemsMatch(got, "commands-unreadable") {
				t.Fatalf("failed Git read must leave the collision unresolved: %+v", got)
			}
		})
	}
}

func TestBuiltinsDoNotReadCommands(t *testing.T) {
	previous := commandsDiskRead
	t.Cleanup(func() { commandsDiskRead = previous })
	commandTestStore(t, map[string]string{"commands.yaml/stub": ""}, nil)
	reads := 0
	commandsDiskRead = func(base, path string, limit int64) (string, error) {
		reads++
		return "", errors.New("unreadable")
	}
	commandsGit = func(args ...string) (string, error) {
		reads++
		return "", errors.New("unreadable")
	}
	dispatch("version", []string{"--source"})
	if reads != 0 {
		t.Fatalf("built-in attempted %d command file reads", reads)
	}
	if got := loadCommands(false); reads == 0 || len(got.Problems) == 0 {
		t.Fatalf("counting hook did not observe the loader: %d reads, %+v", reads, got)
	}
}

func TestCommandsSourceBoundsAndPointers(t *testing.T) {
	for _, tc := range []struct{ name, settings, path, content string }{
		{"large file", commandSettings, "commands.yaml", strings.Repeat("a", 256*1024+1)},
		{"folder", commandSettings, "commands.yaml/child", ""},
		{"null pointer", commandSettings + "commands:\n", "commands.yaml", commandEntry("example", "Default")},
		{"duplicate pointer", commandSettings + "commands: config/a.yaml\ncommands: config/b.yaml\n", "config/a.yaml", commandEntry("example", "First")},
		{"wrong pointer type", commandSettings + "commands: [config/a.yaml]\n", "commands.yaml", commandEntry("example", "Default")},
		{"hidden pointer", commandSettings + "commands: .config/a.yaml\n", ".config/a.yaml", commandEntry("example", "Hidden")},
		{"excluded pointer", commandSettings + "  'private/': {kind: excluded, route: main}\ncommands: private/a.yaml\n", "private/a.yaml", commandEntry("example", "Excluded")},
		{"records pointer", commandSettings + "commands: records/a.yaml\n", "records/a.yaml", commandEntry("example", "Record")},
		{"malformed settings", commandSettings + "commands: [\n", "commands.yaml", commandEntry("example", "Default")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			commandTestStore(t, map[string]string{settingsFile: tc.settings, tc.path: tc.content}, nil)
			for _, agent := range []bool{false, true} {
				got := loadCommands(agent)
				if len(got.Cmds) != 0 || len(got.DiskDiff) != 0 || !commandProblemsMatch(got, "commands-unreadable") || got.Problems[0].Stops {
					t.Fatalf("agent = %t: expected unusable commands source: %+v", agent, got)
				}
			}
		})
	}
}

func TestCommandsMissingFileAndOS(t *testing.T) {
	commandTestStore(t, map[string]string{}, nil)
	other := "windows"
	if runtime.GOOS == other {
		other = "linux"
	}
	writeCommandTestFile(t, localCommandsFile(), commandEntry("allowed", "Local")+commandEntry("elsewhere", "Local")+"  os: ["+other+"]\n")
	got := loadCommands(true)
	if got.Cmds["allowed"] == nil || got.Cmds["elsewhere"] != nil || !strings.Contains(got.Refused["elsewhere"], runtime.GOOS) || len(got.Problems) != 0 {
		t.Fatalf("expected a local command and a platform refusal: %+v", got)
	}
}

func commandProblemsMatch(set commandSet, codes ...string) bool {
	if len(set.Problems) != len(codes) {
		return false
	}
	for i, p := range set.Problems {
		if p.Code != codes[i] {
			return false
		}
	}
	return true
}

func TestCommandsRefuseLocalFileInStore(t *testing.T) {
	store := eolTestRepo(t)
	gitIn(t, store, "config", "--local", "topictree.host", t.Name())
	path := filepath.Join(store, "config", defaultCommandsFile)
	content := commandEntry("mine", "Run the local command.")
	writeCommandTestFile(t, path, content)

	file := parseCommandFile(content, nil, "local", path, "")
	if len(file.definitions) != 0 || file.refusal == "" || len(file.problems) != 1 {
		t.Fatalf("expected the local file to be refused: %+v", file)
	}
	problem := file.problems[0]
	if problem.Code != "command-local-in-store" || problem.Path != path || problem.Stops {
		t.Fatalf("expected a local file problem that leaves other writes available: %+v", problem)
	}
}

func TestCommandsRejectSymlinks(t *testing.T) {
	for _, target := range []string{"commands file", "commands folder", "working folder", "local file"} {
		t.Run(target, func(t *testing.T) {
			root := commandTestStore(t, map[string]string{}, nil)
			external := t.TempDir()
			writeCommandTestFile(t, filepath.Join(external, "entry.yaml"), commandEntry("example", "Symlink"))
			var from, to string
			wantProblem := "commands-unreadable"
			switch target {
			case "commands file":
				from, to = filepath.Join(external, "entry.yaml"), filepath.Join(root, "commands.yaml")
			case "commands folder":
				writeCommandTestFile(t, settingsFile, commandSettings+"commands: linked/entry.yaml\n")
				from, to = external, filepath.Join(root, "linked")
			case "working folder":
				writeCommandTestFile(t, "commands.yaml", commandEntry("example", "Symlink")+"  cwd: linked\n")
				from, to = external, filepath.Join(root, "linked")
				wantProblem = "command-invalid"
			case "local file":
				from, to = filepath.Join(external, "entry.yaml"), localCommandsFile()
				if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink(from, to); err != nil {
				t.Skipf("creating a symbolic link: %v", err)
			}
			got := loadCommands(false)
			if len(got.Cmds) != 0 || !commandProblemsMatch(got, wantProblem) {
				t.Fatalf("expected symbolic link to be refused: %+v", got)
			}
		})
	}
}

func TestCommandsDuplicateAndInvalidWords(t *testing.T) {
	commandTestStore(t, map[string]string{"commands.yaml": commandEntry("duplicate", "First") + commandEntry("duplicate", "Second") + commandEntry("UPPER", "Invalid") + commandEntry("valid", "Available")}, nil)
	got := loadCommands(false)
	if got.Cmds["duplicate"] != nil || got.Cmds["UPPER"] != nil || got.Cmds["valid"] == nil ||
		!strings.Contains(got.Refused["duplicate"], "duplicate") || got.Refused["UPPER"] == "" ||
		!commandProblemsMatch(got, "command-invalid", "command-invalid") {
		t.Fatalf("expected the duplicate and invalid word to be refused: %+v", got)
	}
}

func TestCommandsGitSymlinkIsNotAbsence(t *testing.T) {
	commandTestStore(t, map[string]string{settingsFile: commandSettings + "commands: linked/file.yaml\n"}, nil)
	read := commandsGit
	commandsGit = func(args ...string) (string, error) {
		if args[0] == "--literal-pathspecs" && args[len(args)-1] == "linked" {
			return "120000 blob " + commandTestCommit + "\tlinked\x00", nil
		}
		return read(args...)
	}
	writeCommandTestFile(t, localCommandsFile(), commandEntry("local", "Local"))
	got := loadCommands(true)
	if !commandProblemsMatch(got, "commands-unreadable") || got.Cmds["local"] != nil || !strings.Contains(got.Refused["local"], "collision") {
		t.Fatalf("expected a committed symlink to disable the repository source: %+v", got)
	}
}
