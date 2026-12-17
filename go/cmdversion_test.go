package main

import (
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestEntryDigestIgnoresEmptyFields(t *testing.T) {
	c := userCommand{Word: "preview", About: "Preview", Run: []string{"preview"}}
	want := sha256.Sum256([]byte(`v2:{"Word":"preview","About":"Preview","Run":["preview"]}`))
	if got := commandEntryDigest(&c); got != want {
		t.Errorf("entry digest = %x, want %x", got, want)
	}
	c.Args, c.Examples, c.Env, c.OS = []cmdArg{}, []cmdExample{}, map[string]string{}, []string{}
	c.Commit = commandTestCommit
	if got := commandEntryDigest(&c); got != want {
		t.Errorf("empty fields or snapshot changed the entry digest: %x != %x", got, want)
	}
}

func TestEntryDigestChangesWithAbout(t *testing.T) {
	c := userCommand{Word: "preview", About: "Preview", Sh: "echo hello"}
	before := commandEntryDigest(&c)
	c.About = "Preview the result"
	if commandEntryDigest(&c) == before {
		t.Error("changing about left the entry digest unchanged")
	}
}

func TestCountedFilesRunAndSh(t *testing.T) {
	l := commandVersionFixture(t, "scripts/a.sh", "scripts/b.sh", "data.txt", "with space.txt", "$X", "hidden.md", "substitute")
	writeCommandTestFile(t, filepath.Join(l.StoreDir, "untracked"), "untracked\n")
	for _, tc := range []struct {
		name string
		run  []string
		sh   string
		want []string
	}{
		{name: "run", run: []string{"scripts/a.sh", "data.txt", "untracked", "data.txt"}, want: []string{"data.txt", "scripts/a.sh"}},
		{name: "sh", sh: "scripts/b.sh '$X' *.md $(substitute)", want: []string{"scripts/b.sh"}},
		{name: "quotes and operators", sh: `scripts/b.sh < "with space.txt"; scripts/b.sh`, want: []string{"scripts/b.sh", "with space.txt"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkCountedFiles(t, &userCommand{Source: "repository", Run: tc.run, Sh: tc.sh}, l, tc.want...)
		})
	}
}

func TestCountedFilesRelativeToCwd(t *testing.T) {
	l := commandVersionFixture(t, "x.sh", "sub/x.sh", "sub/data.txt", "scripts/preview")
	l.Dir = filepath.Join(l.StoreDir, "sub")
	checkCountedFiles(t, &userCommand{Source: "repository", Cwd: "sub", Sh: "x.sh ./x.sh ../../outside"}, l, "sub/x.sh")
	checkCountedFiles(t, &userCommand{Source: "repository", Cwd: "sub", Run: []string{"scripts/preview", "data.txt"}}, l, "scripts/preview", "sub/data.txt")
}

func TestCountedFilesPathInsideStore(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses Unix executable names and modes")
	}
	l := commandVersionFixture(t, "bin/preview")
	l.PathUsed = filepath.Join(l.StoreDir, "bin")
	makeCommandExecutable(t, filepath.Join(l.PathUsed, "preview"))
	checkCountedFiles(t, &userCommand{Source: "repository", Sh: "preview --fixed"}, l, "bin/preview")
	checkCountedFiles(t, &userCommand{Source: "repository", Run: []string{"preview"}}, l, "bin/preview")
}

func TestCountedFilesEntryPathOverride(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses Unix executable names and modes")
	}
	l := commandVersionFixture(t, "bin/preview", "other/preview")
	l.PathUsed = filepath.Join(l.StoreDir, "other")
	override := filepath.Join(l.StoreDir, "bin")
	for _, dir := range []string{l.PathUsed, override} {
		makeCommandExecutable(t, filepath.Join(dir, "preview"))
	}
	l.Env = []string{"PATH=" + override}
	checkCountedFiles(t, &userCommand{Source: "repository", Sh: "preview"}, l, "bin/preview")
	l.Env = []string{"PATH="}
	checkCountedFiles(t, &userCommand{Source: "repository", Sh: "preview"}, l)
}

func TestVersionKeyAndBlobs(t *testing.T) {
	l := commandVersionFixture(t, "a.txt", "z.txt")
	c := &userCommand{Source: "repository", Word: "preview", About: "Preview", Sh: "echo z.txt a.txt"}
	v, err := versionOf(c, l)
	if err != nil {
		t.Fatal(err)
	}
	digest := commandEntryDigest(c)
	if v.Entry != hex.EncodeToString(digest[:]) {
		t.Errorf("version entry = %q, want %x", v.Entry, digest)
	}
	want := map[string]string{"a.txt": commandFileTestBlob(0), "z.txt": commandFileTestBlob(1)}
	if !reflect.DeepEqual(v.Files, want) {
		t.Fatalf("version files = %v, want %v", v.Files, want)
	}
	if got, want := v.describe(), "a.txt "+want["a.txt"]+"\nz.txt "+want["z.txt"]; got != want {
		t.Errorf("version description = %q, want %q", got, want)
	}
	other := commandVersion{Entry: v.Entry, Files: map[string]string{"z.txt": want["z.txt"], "a.txt": want["a.txt"]}}
	if other.key() != v.key() {
		t.Error("version key changed with map order")
	}
	other.Files["z.txt"] = commandFileTestBlob(2)
	if other.key() == v.key() {
		t.Error("version key did not change with a blob")
	}
}

func TestCheckAgentProgramAllCounted(t *testing.T) {
	l := commandVersionFixture(t, "scripts/preview", "data.txt")
	l.Program = filepath.Join(l.StoreDir, "scripts", "preview")
	c := &userCommand{Source: "repository", Run: []string{"scripts/preview", "data.txt"}, Commit: commandTestCommit}
	v, err := versionOf(c, l)
	if err != nil {
		t.Fatal(err)
	}
	if err := checkAgentProgram(l, v.Files); err != nil {
		t.Fatalf("check of clean files: %v", err)
	}
	writeCommandTestFile(t, filepath.Join(l.StoreDir, "data.txt"), "edited\n")
	if err := checkAgentProgram(l, v.Files); err == nil || !strings.Contains(err.Error(), `"data.txt" differs from HEAD`) {
		t.Errorf("check after editing the second file = %v, want a refusal naming data.txt", err)
	}
}

func commandFileTestBlob(i int) string {
	return strings.Repeat(string("0123456789abcdef"[i]), 40)
}

func commandVersionFixture(t *testing.T, paths ...string) launch {
	t.Helper()
	store := t.TempDir()
	for _, path := range paths {
		writeCommandTestFile(t, filepath.Join(store, filepath.FromSlash(path)), "committed\n")
	}
	previous := commandsGit
	t.Cleanup(func() { commandsGit = previous })
	commandsGit = func(args ...string) (string, error) {
		if !slices.Equal(args[:2], []string{"-C", store}) {
			t.Fatalf("Git ran outside the explicit store: %q", args)
		}
		path := args[len(args)-1]
		index := slices.Index(paths, path)
		switch {
		case slices.Contains(args, "rev-parse"):
			return commandTestCommit + "\n", nil
		case slices.Contains(args, "ls-tree"):
			if index >= 0 {
				return "100644 blob " + commandFileTestBlob(index) + "\t" + path + "\x00", nil
			}
		case slices.Contains(args, "status") && index >= 0:
			return "", nil // the fixture also covers edits hidden from status
		case slices.Contains(args, "hash-object") && index >= 0:
			b, err := os.ReadFile(filepath.Join(store, filepath.FromSlash(path)))
			if string(b) == "committed\n" {
				return commandFileTestBlob(index) + "\n", err
			}
			return strings.Repeat("f", 40) + "\n", err
		default:
			t.Fatalf("unexpected Git read: %q", args)
		}
		return "", nil
	}
	return launch{StoreDir: store, Dir: store}
}

func makeCommandExecutable(t *testing.T, path string) {
	t.Helper()
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func checkCountedFiles(t *testing.T, c *userCommand, l launch, want ...string) {
	t.Helper()
	got, err := countedFiles(c, l)
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("countedFiles = %q, %v; want %q", got, err, want)
	}
}

func countedFiles(c *userCommand, l launch) ([]string, error) {
	files, err := countedCommandBlobs(c, l)
	return slices.Sorted(maps.Keys(files)), err
}
