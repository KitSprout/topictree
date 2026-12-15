package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"topictree/internal/userconf"
)

func commandListStore(t *testing.T, disk, head string) {
	t.Helper()
	keepCommandSelection(t)
	root := commandTestStore(t, map[string]string{defaultCommandsFile: disk}, map[string]string{
		settingsFile: commandSettings, defaultCommandsFile: head,
	})
	t.Setenv(storeDirEnv, root)
	for _, name := range []string{"CLAUDECODE", "CLAUDE_CODE_ENTRYPOINT", "AI_AGENT", "TOPICTREE_JOB", commandByVar} {
		t.Setenv(name, "")
	}
	oldState := st
	st = &State{}
	t.Cleanup(func() { st = oldState })
}

func wantCommandOutput(t *testing.T, want, word string, args ...string) {
	t.Helper()
	if got := captureCommandOutput(t, word, args...); got != want {
		t.Fatalf("%s %v output:\n%s\nwant:\n%s", word, args, got, want)
	}
}

func captureCommandOutput(t *testing.T, word string, args ...string) string {
	t.Helper()
	return captureCommandLayout(t, layout{}, word, args...)
}

func captureCommandLayout(t *testing.T, l layout, word string, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	previous := std
	previousStreams := streams
	previousCall, previousDir, previousEnv, previousRules := call, startDir, callerEnv, rulesCall
	std.out, std.say = &out, &out
	streams = []stream{{w: &out, l: l}}
	defer func() {
		std = previous
		streams = previousStreams
		call, startDir, callerEnv, rulesCall = previousCall, previousDir, previousEnv, previousRules
	}()
	if code := run(append([]string{word}, args...)); code != 0 {
		t.Fatalf("%s %v exited %d; output:\n%s", word, args, code, out.String())
	}
	return out.String()
}

func TestCommandsListing(t *testing.T) {
	other := "windows"
	if runtime.GOOS == other {
		other = "linux"
	}
	contents := commandEntry("publish", "Build the pages") + "  ask: true\n" +
		commandEntry("platform", "Platform tool") + "  os: [" + other + "]\n" +
		commandEntry("commands", "Reserved")
	commandListStore(t, contents, strings.Replace(contents, "Build the pages", "Build the site", 1))
	local := localCommandsFile()
	writeCommandTestFile(t, local, commandEntry("inspect", "Inspect the pages"))
	wantCommandOutput(t, fmt.Sprintf(`Repository commands from disk, disk differences relative to HEAD
  inspect  Inspect the pages  %-21s  %s
  publish  Build the pages    [ask] [disk: changed]  commands.yaml

Refused commands (2)
  commands
    the word is a built-in command
  platform  Platform tool  [os: %s]  commands.yaml
    the command is not offered on %s

Problems (1)
  commands.yaml:9: command 'commands' is a built-in name. Fix: choose another command word.
`, "", local, other, runtime.GOOS), "commands")
}

func TestCommandsWideAbout(t *testing.T) {
	contents := commandEntry("first", "中文") + "  ask: true\n" +
		commandEntry("other", "Read") + "  ask: true\n"
	commandListStore(t, contents, contents)
	wantCommandOutput(t, `Repository commands from disk, disk differences relative to HEAD
  first  中文  [ask]  commands.yaml
  other  Read  [ask]  commands.yaml
`, "commands")
}

func TestCommandsTerminalLayout(t *testing.T) {
	about := strings.Repeat("中文 ", 16) + "pages"
	contents := commandEntry("publish", about) + "  ask: true\n" + commandEntry("commands", "Reserved")
	commandListStore(t, contents, contents)
	const heading = "Repository commands from disk, disk differences relative to HEAD"
	const diagnostic = "  commands.yaml:5: command 'commands' is a built-in name. Fix: choose another command word."
	for _, width := range []int{40, 80} {
		for _, bold := range []bool{false, true} {
			t.Run(fmt.Sprintf("width_%d/bold_%t", width, bold), func(t *testing.T) {
				got := captureCommandLayout(t, layout{on: true, width: width, bold: bold}, "commands")
				style := func(s string) string {
					if bold {
						return "\x1b[1m" + s + "\x1b[0m"
					}
					return s
				}
				row, _ := cut("  publish  "+about+"  [ask]  commands.yaml", width-1)
				want := strings.Join([]string{
					style(heading), row, "", style("Refused commands (1)"), "  commands",
					"    the word is a built-in command", "", style("Problems (1)"), diagnostic, "",
				}, "\n")
				if got != want {
					t.Errorf("commands output:\n%q\nwant:\n%q", got, want)
				}
			})
		}
	}
}

func TestHelpUserCommand(t *testing.T) {
	contents := commandEntry("publish", "Build the pages") + `  ask: true
  usage: publish [--dry-run] <target>
  help: |
    Copies pages to the target.
    Read the targets file first.
  args:
    - {name: target, about: destination, required: true}
    - {name: --dry-run, about: preview}
  examples:
    - {run: publish blog, about: publish the blog}
    - {run: publish --dry-run blog}
` + commandEntry("inspect", "Inspect pages")
	commandListStore(t, contents, contents)
	want := `Repository commands from disk, disk differences relative to HEAD
Usage
  topictree publish [--dry-run] <target>

Build the pages

  Copies pages to the target.
  Read the targets file first.

Arguments
  target (required)  destination
  --dry-run          preview

Examples
  topictree publish blog  publish the blog
  topictree publish --dry-run blog

File: repository commands.yaml
Ask: true
`
	wantCommandOutput(t, want, "help", "publish")
	wantCommandOutput(t, want, "commands", "publish")
	wantCommandOutput(t, `Repository commands from disk, disk differences relative to HEAD
Usage
  topictree inspect [args…]

Inspect pages

File: repository commands.yaml
`, "help", "inspect")

	// On a terminal: headings bold, prose wrapped at the window's width (at
	// most 100), rows in columns by cells, examples whole.
	for _, width := range []int{40, 80} {
		for _, bold := range []bool{false, true} {
			t.Run(fmt.Sprintf("width_%d/bold_%t", width, bold), func(t *testing.T) {
				got := captureCommandLayout(t, layout{on: true, width: width, bold: bold}, "help", "publish")
				for _, h := range []string{"Usage", "Arguments", "Examples"} {
					styled := h
					if bold {
						styled = "\x1b[1m" + h + "\x1b[0m"
					}
					if !strings.Contains(got, "\n"+styled+"\n") && !strings.HasPrefix(got, styled+"\n") {
						t.Errorf("no %q heading (bold %t) in:\n%s", h, bold, got)
					}
				}
				if strings.Contains(got, "—") || strings.Contains(got, "OS:") || strings.Contains(got, "Ask: false") {
					t.Errorf("dash or default line in:\n%s", got)
				}
				for _, line := range strings.Split(got, "\n") {
					plain := strings.NewReplacer("\x1b[1m", "", "\x1b[0m", "").Replace(line)
					if cells(plain) > width && !strings.HasPrefix(plain, "  topictree ") && !strings.HasPrefix(plain, "Repository commands from ") {
						t.Errorf("line of %d cells at width %d: %q", cells(plain), width, plain)
					}
				}
				if !strings.Contains(got, "  topictree publish blog") || !strings.Contains(got, "  topictree publish --dry-run blog\n") {
					t.Errorf("examples not whole in:\n%s", got)
				}
			})
		}
	}
}

func TestHelpUserCommandStore(t *testing.T) {
	contents := commandEntry("publish", "Publish pages here") + `  usage: publish <target>
  examples: [{run: publish -- blog}]
` + commandEntry("inspect", "Inspect pages here")
	for _, tc := range []struct {
		name, store string
		multi       bool
	}{
		{"explicit secondary", "secondary", true},
		{"implicit primary", "", true},
		{"explicit only store", "secondary", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			commandListStore(t, contents, contents)
			root := os.Getenv(storeDirEnv)
			t.Setenv(storeDirEnv, "")
			cfg := "store.secondary=" + root + "\n"
			if tc.multi {
				primary := t.TempDir()
				writeCommandTestFile(t, filepath.Join(primary, settingsFile), commandSettings)
				writeCommandTestFile(t, filepath.Join(primary, defaultCommandsFile), contents)
				cfg += "store.primary=" + primary + "\nprimary=primary\n"
			}
			writeCommandTestFile(t, userconf.Path(), cfg)
			var options []string
			wantStore := "primary"
			if tc.store != "" {
				options = []string{"--store", tc.store}
				wantStore = tc.store
			}
			for _, word := range []string{"help", "commands"} {
				for _, tc := range []struct{ entry, tail string }{
					{"publish", " <target>"},
					{"inspect", " [args…]"},
				} {
					chosenCache, printStore = nil, ""
					got := captureCommandOutput(t, word, append([]string{tc.entry}, options...)...)
					invocation := "topictree " + tc.entry + " --store " + wantStore
					if !strings.Contains(got, "Usage\n  "+invocation+tc.tail+"\n") {
						t.Errorf("%s %s has no qualified usage:\n%s", word, tc.entry, got)
					}
					if tc.entry == "publish" && !strings.Contains(got, "  "+invocation+" -- blog\n") {
						t.Errorf("%s %s has no qualified example:\n%s", word, tc.entry, got)
					}
				}
			}
		})
	}
}

func TestEscapeDisplay(t *testing.T) {
	const raw = "\x1b[31m\u009b31m\u202e\u2066\n\xff中文\ttext"
	const escaped = `\x1b[31m\u009b31m\u202e\u2066\n\xff中文`
	if got, want := escapeDisplay(raw), escaped+`\ttext`; got != want {
		t.Errorf("escapeDisplay = %q, want %q", got, want)
	}
	if got, want := escapeDisplayWithTabs(raw), escaped+"\ttext"; got != want {
		t.Errorf("escapeDisplayWithTabs = %q, want %q", got, want)
	}
	contents := `probe:
  about: "\e[31m \x9b31m \u202e \u2066 中文"
  usage: "probe \u202d[args]"
  help: "first\nsecond \t \r \a \u200f"
  args: [{name: "item\u2067", about: "target\e"}]
  examples: [{run: "probe \u2069", about: "label\u061c"}]
  sh: echo ok
"bad\u202e": {sh: echo ok}
`
	commandListStore(t, contents, contents)
	for _, call := range []struct {
		word string
		args []string
		want []string
	}{
		{"commands", nil, []string{`\x1b[31m \u009b31m \u202e \u2066 中文`, `bad\u202e`}},
		{"help", []string{"probe"}, []string{`\x1b[31m \u009b31m \u202e \u2066 中文`, "  first\n" + `  second \t \r \a \u200f`,
			`probe \u202d[args]`, `item\u2067  target\x1b`, `probe \u2069  label\u061c`}},
	} {
		got := captureCommandOutput(t, call.word, call.args...)
		if strings.ContainsAny(got, "\x1b\u009b\u202d\u202e\u2066\u2067\u2069\u200f\u061c\t\r\a") {
			t.Errorf("%s displays raw controls: %q", call.word, got)
		}
		for _, want := range call.want {
			if !strings.Contains(got, want) {
				t.Errorf("%s output %q lacks %q", call.word, got, want)
			}
		}
	}
}

func TestHelpWithBrokenCommandsFile(t *testing.T) {
	commandListStore(t, "broken: [\n", commandEntry("inspect", "Inspect from HEAD"))
	help := captureCommandOutput(t, "help")
	if !strings.HasPrefix(help, helpOverview()+"\nCommands of this store\n") {
		t.Fatal("help did not print the built-ins before the store summary")
	}
	for _, got := range []string{help, captureCommandOutput(t, "commands")} {
		if strings.Count(got, "commands.yaml:1: commands could not be read:") != 1 ||
			strings.Contains(got, "[disk:") || strings.Contains(got, "Inspect from HEAD") {
			t.Fatalf("unexpected output with a broken active commands file:\n%s", got)
		}
	}
	t.Setenv("AI_AGENT", "1")
	got := captureCommandOutput(t, "help", "inspect")
	if !strings.Contains(got, "Inspect from HEAD") || strings.Contains(got, "[disk:") ||
		strings.Count(got, "commands.yaml:1: commands could not be read:") != 1 {
		t.Fatalf("unexpected help with a broken disk file and an active HEAD entry:\n%s", got)
	}
}

func TestCommandsListingShowsActiveVersion(t *testing.T) {
	head := commandEntry("publish", "From HEAD") + commandEntry("retired", "Still in HEAD")
	disk := commandEntry("publish", "From disk") + commandEntry("draft", "New on disk")
	for _, tc := range []struct {
		version, about, live, liveMark, absent, otherMark string
	}{
		{"HEAD", "From HEAD", "retired", "removed", "draft", "new"},
		{"disk", "From disk", "draft", "new", "retired", "removed"},
	} {
		t.Run(tc.version, func(t *testing.T) {
			commandListStore(t, disk, head)
			if tc.version == "HEAD" {
				t.Setenv("TOPICTREE_JOB", "preview")
			}
			list := captureCommandOutput(t, "commands")
			for _, want := range []string{
				"Repository commands from " + tc.version,
				"Other disk differences (1)\n  " + tc.absent + " [disk: " + tc.otherMark + "]",
			} {
				if !strings.Contains(list, want) {
					t.Errorf("list %q lacks %q", list, want)
				}
			}
			for _, want := range []struct{ prefix, suffix string }{
				{"  publish  " + tc.about, "[disk: changed]  commands.yaml"},
				{"  " + tc.live + "  ", "[disk: " + tc.liveMark + "]"},
			} {
				_, rest, found := strings.Cut(list, "\n"+want.prefix)
				line, _, _ := strings.Cut(rest, "\n")
				if !found || !strings.Contains(line, want.suffix) {
					t.Errorf("list %q has no row starting with %q and containing %q", list, want.prefix, want.suffix)
				}
			}
			for _, args := range [][]string{{"help", "publish"}, {"commands", "publish"}, {"help"}} {
				got := captureCommandOutput(t, args[0], args[1:]...)
				if !strings.Contains(got, "Repository commands from "+tc.version) || !strings.Contains(got, tc.about) || !strings.Contains(got, "[disk: changed]") {
					t.Errorf("%v did not show the active entry and its mark:\n%s", args, got)
				}
			}
		})
	}
}
