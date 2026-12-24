package userconf

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
)

// home gives the test a config folder of its own and the config file's path.
func home(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	t.Setenv("HOME", d)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(d, ".config"))
	t.Setenv("AppData", filepath.Join(d, "AppData"))
	p := Path()
	if p == "" {
		t.Fatal("no config path")
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestUpdateRefusesUnreadableFile(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a file this user cannot read")
	}
	p := home(t)
	want := "# c\na=1\nb=2\n"
	os.WriteFile(p, []byte(want), 0o644)
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(p, 0o644)
	if _, err := Update(func(f *File) error { f.SetPrimary("x"); return nil }); err == nil {
		t.Error("Update over an unreadable config succeeded")
	}
	fi, err := os.Stat(p)
	if err != nil || fi.Mode().Perm() != 0 {
		t.Fatalf("the file was replaced: %v %v", fi, err)
	}
	os.Chmod(p, 0o644)
	if b, _ := os.ReadFile(p); string(b) != want {
		t.Errorf("file now %q", b)
	}
}

func TestValueEnvWins(t *testing.T) {
	p := home(t)
	os.WriteFile(p, []byte("gh=y\n"), 0o644)
	t.Setenv("TOPICTREE_GH", "x")
	if v, name := Value("TOPICTREE_GH", "pr", "gh"); v != "x" || name != "TOPICTREE_GH" {
		t.Errorf("got %q from %q", v, name)
	}
	t.Setenv("TOPICTREE_GH", "")
	if v := Get("TOPICTREE_GH", "pr", "gh"); v != "y" {
		t.Errorf("file value %q", v)
	}
}

const oldCfg = "# TopicTree's settings for this user on this machine (topictree init --dir writes store_dir).\nstore_dir=/Users/you/topictree/work\ncommit_name:/Users/you/.claude=Your Name\n"

func TestUpdateConvertsOnce(t *testing.T) {
	p := home(t)
	os.WriteFile(p, []byte(oldCfg), 0o644)
	setUsage := func(f *File) error { f.Set("log", "usage", "off"); return nil }
	backup, err := Update(setUsage)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(Dir(), "backups", "config-before-0.14.0")
	if backup != want {
		t.Fatalf("backup %q, want %q", backup, want)
	}
	if b, _ := os.ReadFile(backup); string(b) != oldCfg {
		t.Errorf("backup holds %q", b)
	}
	b, _ := os.ReadFile(p)
	if !strings.Contains(string(b), "[log]") || !strings.Contains(string(b), "usage = off") || !strings.Contains(string(b), `[store "main"]`) {
		t.Errorf("file not converted:\n%s", b)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(backup); fi.Mode().Perm() != 0o600 {
			t.Errorf("backup mode %v", fi.Mode().Perm())
		}
		if fi, _ := os.Stat(filepath.Dir(backup)); fi.Mode().Perm() != 0o700 {
			t.Errorf("backups mode %v", fi.Mode().Perm())
		}
	}
	if backup, err = Update(setUsage); err != nil || backup != "" {
		t.Fatalf("second update: %q %v", backup, err)
	}
	os.WriteFile(p, []byte("store_dir=/Users/you/topictree/other\n"), 0o644)
	backup, err = Update(setUsage)
	if err != nil || backup != want+"-2" {
		t.Fatalf("third: %q %v", backup, err)
	}
	if b, _ := os.ReadFile(want); string(b) != oldCfg {
		t.Errorf("first backup changed: %q", b)
	}
}

func TestUpdateFnErrorWritesNothing(t *testing.T) {
	p := home(t)
	os.WriteFile(p, []byte(oldCfg), 0o644)
	_, err := Update(func(f *File) error { f.Set("log", "usage", "off"); return fmt.Errorf("no") })
	if err == nil {
		t.Fatal("no error")
	}
	if b, _ := os.ReadFile(p); string(b) != oldCfg {
		t.Errorf("file changed: %q", b)
	}
	if _, err := os.Stat(filepath.Join(Dir(), "backups")); err == nil {
		t.Error("backups folder made")
	}
}

func TestUpdatePairMismatch(t *testing.T) {
	p := home(t)
	os.WriteFile(p, []byte(oldCfg), 0o644)
	renderHook = func(s string) string {
		var out []string
		for _, l := range strings.Split(s, "\n") {
			if !strings.HasPrefix(l, "usage") {
				out = append(out, l)
			}
		}
		return strings.Join(out, "\n")
	}
	defer func() { renderHook = nil }()
	_, err := Update(func(f *File) error { f.Set("log", "usage", "off"); return nil })
	if err == nil || !strings.Contains(err.Error(), "could not be converted safely") || !strings.Contains(err.Error(), "usage") {
		t.Fatalf("err %v", err)
	}
	if b, _ := os.ReadFile(p); string(b) != oldCfg {
		t.Errorf("file changed: %q", b)
	}
	if _, err := os.Stat(filepath.Join(Dir(), "backups", "config-before-0.14.0")); err == nil {
		t.Error("backup kept")
	}
}

func TestUpdateConcurrentConversion(t *testing.T) {
	home(t)
	os.WriteFile(Path(), []byte(oldCfg), 0o644)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := Update(func(f *File) error {
				f.Set("identity", fmt.Sprintf("/Users/you/.c%d", i), fmt.Sprintf("N%d", i))
				return nil
			})
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	f := Load()
	for i := 0; i < 8; i++ {
		if f.Get("identity", fmt.Sprintf("/Users/you/.c%d", i)) != fmt.Sprintf("N%d", i) {
			t.Errorf("key %d missing", i)
		}
	}
	ents, _ := os.ReadDir(filepath.Join(Dir(), "backups"))
	if len(ents) != 1 {
		t.Errorf("%d backups", len(ents))
	}
}

func TestUpdateMovesOldKeys(t *testing.T) {
	p := home(t)
	os.WriteFile(p, []byte("[log]\nusage = on\nstore.x=/p\n"), 0o644)
	if _, err := Update(func(f *File) error { return nil }); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	s := string(b)
	if !strings.Contains(s, `[store "x"]`) || !strings.Contains(s, "folder = /p") || strings.Contains(s, "store.x") {
		t.Errorf("file:\n%s", s)
	}
}

func TestUpdateLeavesUnchangedNewFileAlone(t *testing.T) {
	p := home(t)
	hand := "[log]\n  usage   =   on\n\n\n"
	os.WriteFile(p, []byte(hand), 0o644)
	if _, err := Update(func(f *File) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != hand {
		t.Errorf("rewritten: %q", b)
	}
}

func TestConversionProblem(t *testing.T) {
	p := home(t)
	if got := ConversionProblem(); got != "" {
		t.Errorf("missing: %q", got)
	}
	os.WriteFile(p, []byte("[log]\nusage = on\n"), 0o644)
	if got := ConversionProblem(); got != "" {
		t.Errorf("new: %q", got)
	}
	os.WriteFile(p, []byte(oldCfg), 0o644)
	if got := ConversionProblem(); got != "" {
		t.Errorf("old: %q", got)
	}
	renderHook = func(s string) string { return strings.Replace(s, "folder", "fo1der", 1) }
	defer func() { renderHook = nil }()
	if got := ConversionProblem(); got == "" || strings.Contains(got, "\n") {
		t.Errorf("broken: %q", got)
	}
}

func TestConvertNoopWhenNew(t *testing.T) {
	p := home(t)
	os.WriteFile(p, []byte(oldCfg), 0o644)
	if b, err := Convert(); err != nil || b == "" {
		t.Fatalf("first: %q %v", b, err)
	}
	if b, err := Convert(); err != nil || b != "" {
		t.Fatalf("second: %q %v", b, err)
	}
}

func TestValueFrom(t *testing.T) {
	p := home(t)
	os.WriteFile(p, []byte("[pr]\ngh = /bin/gh\n"), 0o644)
	t.Setenv("TOPICTREE_GH", "")
	v, from := Value("TOPICTREE_GH", "pr", "gh")
	if v != "/bin/gh" || from != "[pr] gh in "+p {
		t.Errorf("got %q from %q", v, from)
	}
	t.Setenv("TOPICTREE_GH", "/env/gh")
	if v, from := Value("TOPICTREE_GH", "pr", "gh"); v != "/env/gh" || from != "TOPICTREE_GH" {
		t.Errorf("env: %q from %q", v, from)
	}
}

func TestUpdateWriteFailureKeepsBackup(t *testing.T) {
	p := home(t)
	os.WriteFile(p, []byte(oldCfg), 0o644)
	writeHook = func(string, []byte, os.FileMode) error { return fmt.Errorf("sync failed") }
	defer func() { writeHook = nil }()
	backup, err := Update(func(f *File) error { f.Set("log", "usage", "off"); return nil })
	if err == nil {
		t.Fatal("no error")
	}
	b, rerr := os.ReadFile(filepath.Join(Dir(), "backups", "config-before-0.14.0"))
	if rerr != nil || string(b) != oldCfg {
		t.Fatalf("backup lost: %q %v", b, rerr)
	}
	if backup == "" {
		t.Error("backup path not returned with the error")
	}
}

func TestConversionProblemUnreadable(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a file this user cannot read")
	}
	p := home(t)
	os.WriteFile(p, []byte(oldCfg), 0o644)
	os.Chmod(p, 0)
	defer os.Chmod(p, 0o644)
	got := ConversionProblem()
	if !strings.Contains(got, "cannot be read") || !strings.Contains(got, p) || strings.Contains(got, "\n") {
		t.Errorf("got %q", got)
	}
}

// A config file that is a link to a file elsewhere stays a link: the target
// is written, in its own folder, and an old target's bytes are backed up.
func TestUpdateWritesThroughLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a symbolic link")
	}
	p := home(t)
	elsewhere := filepath.Join(t.TempDir(), "dotfiles")
	if err := os.MkdirAll(elsewhere, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(elsewhere, "topictree-config")
	os.WriteFile(target, []byte(oldCfg), 0o600)
	os.Chmod(target, 0o600)
	if err := os.Symlink(target, p); err != nil {
		t.Fatal(err)
	}
	backup, err := Update(func(f *File) error { f.Set("log", "usage", "off"); return nil })
	if err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(target); err != nil {
		t.Errorf("the target cannot be read: %v", err)
	} else if fi.Mode().Perm() != 0o600 {
		t.Errorf("the target's mode is %v, want 0600 kept", fi.Mode().Perm())
	}
	if fi, err := os.Lstat(p); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the config file is no longer a link: %v %v", fi, err)
	}
	b, _ := os.ReadFile(target)
	if !strings.Contains(string(b), "usage = off") || !strings.Contains(string(b), `[store "main"]`) {
		t.Errorf("target holds:\n%s", b)
	}
	if b, _ := os.ReadFile(backup); string(b) != oldCfg {
		t.Errorf("backup holds %q", b)
	}
	if ents, _ := os.ReadDir(filepath.Dir(p)); len(ents) != 3 { // config, config.lock, backups
		var names []string
		for _, e := range ents {
			names = append(names, e.Name())
		}
		t.Errorf("config folder holds %v", names)
	}
	if _, err := os.Stat(p + ".lock"); err != nil {
		t.Errorf("no lock beside the link: %v", err)
	}
}

// A config file that does not exist yet is written with mode 0644.
func TestUpdateNewFileMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("modes differ")
	}
	p := home(t)
	if _, err := Update(func(f *File) error { f.SetPrimary("x"); return nil }); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(p); err != nil {
		t.Errorf("the config file cannot be read: %v", err)
	} else if fi.Mode().Perm() != 0o644 {
		t.Errorf("mode %v, want 0644", fi.Mode().Perm())
	}
}

// A config file that is not a link keeps the mode it has: one of mode 0600
// is still 0600 after an Update.
func TestUpdateKeepsPlainFileMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("modes differ")
	}
	p := home(t)
	if err := os.WriteFile(p, []byte(oldCfg), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Update(func(f *File) error { f.SetPrimary("x"); return nil }); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(p); err != nil {
		t.Errorf("the config file cannot be read: %v", err)
	} else if fi.Mode()&os.ModeSymlink != 0 || fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want a plain file of 0600", fi.Mode())
	}
}

// A link to nothing is an error naming its target; nothing is written.
func TestUpdateDanglingLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a symbolic link")
	}
	p := home(t)
	target := filepath.Join(t.TempDir(), "gone")
	if err := os.Symlink(target, p); err != nil {
		t.Fatal(err)
	}
	_, err := Update(func(f *File) error { f.SetPrimary("x"); return nil })
	if err == nil || !strings.Contains(err.Error(), target) {
		t.Fatalf("err %v", err)
	}
	if _, err := os.Lstat(target); err == nil {
		t.Error("the target was written")
	}
	if fi, err := os.Lstat(p); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link was replaced: %v %v", fi, err)
	}
}

// Folders names every folder the file gives a store: both folder lines of a
// store refused for them, a store_dir kept beside a different store.main, and
// a section's folder a later old-style key overrides.
func TestFoldersNamesEveryStoreFolder(t *testing.T) {
	for name, c := range map[string]struct {
		text string
		want []string
	}{
		"two folder lines":            {"[store \"work\"]\nfolder = /p/a\nfolder = /p/b\n", []string{"/p/a", "/p/b"}},
		"store_dir beside store.main": {"store.main=/p/a\nstore_dir=/p/b\n", []string{"/p/a", "/p/b"}},
		"store_dir in [unknown]":      {"[store \"main\"]\nfolder = /p/a\n\n[unknown]\nstore_dir = /p/b\n", []string{"/p/a", "/p/b"}},
		"store_dir appended":          {"[store \"main\"]\nfolder = /p/a\nstore_dir=/p/b\n", []string{"/p/a", "/p/b"}},
		"store.x appended":            {"[store \"x\"]\nfolder = /p/a\n[log]\nstore.x=/p/b\n", []string{"/p/a", "/p/b"}},
		"one store":                   {"[store \"x\"]\nfolder = /p/a\n", []string{"/p/a"}},
	} {
		f, _ := Parse(c.text)
		got := f.Folders()
		sort.Strings(got)
		if strings.Join(got, " ") != strings.Join(c.want, " ") {
			t.Errorf("%s: Folders() = %q, want %q", name, got, c.want)
		}
	}
}

// A write that does not touch a store refused for two folder lines keeps
// both lines, so the refusal stays until the user keeps one.
func TestUpdateKeepsTwoFolderLines(t *testing.T) {
	p := home(t)
	os.WriteFile(p, []byte("[store \"work\"]\n# where\nfolder = /p/a\nfolder = /p/b\nfolder = /p/a\n"), 0o644)
	if _, err := Update(func(f *File) error { f.Set("log", "usage", "off"); return nil }); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	f, _ := Parse(string(b))
	if f.StoreErr("work") == "" || !strings.Contains(string(b), "# where\nfolder = /p/b\nfolder = /p/a\n") {
		t.Errorf("after the write:\n%s", b)
	}
	if s, _ := f.Store("work"); s.Folder != "/p/a" {
		t.Errorf("folder %q, want the last line's /p/a", s.Folder)
	}
}

// A hand-written header with = in it keeps its keys under [unknown] as
// "header".key; the file must read back to the same pairs, so that a write is
// not refused.
func TestUnknownHeaderWithEquals(t *testing.T) {
	p := home(t)
	text := "primary = work\n\n[store \"work\"]\nfolder = /Users/you/topictree/work\nconfirm_commands = on\n\n[a=b]\nk = v\n\n[say \"hi\"]\nj = w\n"
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Update(func(f *File) error { f.Set("log", "usage", "off"); return nil }); err != nil {
		t.Fatal(err)
	}
	f, _ := Parse(readFile(t, p))
	if v := f.Get(secUnknown, `"a\x3db".k`); v != "v" {
		t.Errorf("a=b value %q", v)
	}
	if v := f.Get(secUnknown, `"say \"hi\"".j`); v != "w" {
		t.Errorf("quoted header value %q", v)
	}
	before := readFile(t, p)
	if _, err := Update(func(f *File) error { f.Set("log", "usage", "off"); return nil }); err != nil {
		t.Fatal(err)
	}
	if after := readFile(t, p); after != before {
		t.Errorf("second Update changed the file:\n%s\n---\n%s", before, after)
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A key holding a quote and a value holding a quoted = are split at the first
// =, as before; a render and a reparse keep them.
func TestFirstEqualsSplitKept(t *testing.T) {
	cases := []struct{ name, text, section, key, val string }{
		{"identity", "[identity]\n/Users/x/a\"b/.claude = Kris \"K=W\"\n", "identity", "/Users/x/a\"b/.claude", "Kris \"K=W\""},
		{"old identity", "commit_name:/Users/x/a\"b/.claude=Kris \"K=W\"\n", "identity", "/Users/x/a\"b/.claude", "Kris \"K=W\""},
		{"old identity open quote", "commit_name:/Users/x/a\"b/.claude=Na\"me=x\n", "identity", "/Users/x/a\"b/.claude", "Na\"me=x"},
		{"store unknown key", "[store \"work\"]\nfolder = /Users/you/topictree/work\nx\"y = \"a=b\"\n", "unknown", "store \"work\".x\"y", "\"a=b\""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, _ := Parse(c.text)
			if v := f.Get(c.section, c.key); v != c.val {
				t.Fatalf("read %q, want %q (keys %q)", v, c.val, f.Keys(c.section))
			}
			f2, _ := Parse(f.Render())
			if v := f2.Get(c.section, c.key); v != c.val {
				t.Errorf("after render and reparse %q, want %q", v, c.val)
			}
		})
	}
}

// A file that is not there gets 0644; a file that is there keeps its mode; a
// Stat that fails for another reason is an error, so nothing is written over
// a file whose mode is not known.
func TestTargetMode(t *testing.T) {
	d := t.TempDir()
	if m, err := targetMode(filepath.Join(d, "none")); err != nil || m != 0o644 {
		t.Errorf("a missing file: %v %v", m, err)
	}
	if runtime.GOOS != "windows" {
		p := filepath.Join(d, "private")
		os.WriteFile(p, nil, 0o600)
		os.Chmod(p, 0o600)
		if m, err := targetMode(p); err != nil || m != 0o600 {
			t.Errorf("a private file: %v %v", m, err)
		}
	}
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder this user cannot look into")
	}
	locked := filepath.Join(d, "locked")
	os.Mkdir(locked, 0o755)
	p := filepath.Join(locked, "config")
	os.WriteFile(p, nil, 0o600)
	os.Chmod(locked, 0)
	defer os.Chmod(locked, 0o755)
	if m, err := targetMode(p); err == nil || !errors.Is(err, fs.ErrPermission) {
		t.Errorf("a file in a folder that cannot be looked into: %v %v", m, err)
	}
}

// A config file that is a link to a file in a folder that cannot be written:
// the error says where the link leads and keeps the system's own error, so
// that a refusal for permission can still be told.
func TestWriteThroughLinkFailureNamesTheTarget(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a symbolic link and a folder this user cannot write")
	}
	for _, c := range []struct {
		name string
		text string
		run  func(t *testing.T) error
	}{
		{"Update", oldCfg, func(t *testing.T) error {
			_, err := Update(func(f *File) error { f.Set("log", "usage", "off"); return nil })
			return err
		}},
		{"Downgrade", "[store \"main\"]\nfolder = /x\n", func(t *testing.T) error {
			_, _, err := Downgrade()
			return err
		}},
		{"UndoDowngrade", "store_dir=/x\n", func(t *testing.T) error {
			b := filepath.Join(t.TempDir(), "kept")
			os.WriteFile(b, []byte("[store \"main\"]\nfolder = /x\n"), 0o600)
			return UndoDowngrade(b)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := home(t)
			dir := filepath.Join(t.TempDir(), "dotfiles")
			os.Mkdir(dir, 0o755)
			target := filepath.Join(dir, "topictree-config")
			os.WriteFile(target, []byte(c.text), 0o644)
			if err := os.Symlink(target, p); err != nil {
				t.Skip("no symbolic link:", err)
			}
			os.Chmod(dir, 0o555)
			defer os.Chmod(dir, 0o755)
			err := c.run(t)
			if err == nil {
				t.Fatal("no error")
			}
			// the target as the program names it is the resolved one
			real, _ := filepath.EvalSymlinks(target)
			want := "the file is a link to " + real + ", and it could not be written there: "
			if !strings.HasPrefix(err.Error(), want) {
				t.Errorf("error %q, want it to start %q", err, want)
			}
			if !errors.Is(err, fs.ErrPermission) {
				t.Errorf("the cause is lost: %v", err)
			}
			if b, _ := os.ReadFile(target); string(b) != c.text {
				t.Errorf("the target was changed:\n%s", b)
			}
		})
	}
}

// The newest copy a rollback kept is the highest number, by value: -10 comes
// after -9; the bare name is the first; other names and folders are ignored.
func TestLatestDowngradeBackup(t *testing.T) {
	p := home(t)
	dir := filepath.Join(filepath.Dir(p), "backups")
	if got := LatestDowngradeBackup(); got != "" {
		t.Errorf("no backups folder: %q", got)
	}
	os.MkdirAll(dir, 0o700)
	put := func(name string) {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := LatestDowngradeBackup(); got != "" {
		t.Errorf("empty folder: %q", got)
	}
	put("config-before-0.14.0-3")
	put("config-before-downgrade-x")
	put("config-before-downgrade-1")
	put("config-before-downgrade-02")
	if got := LatestDowngradeBackup(); got != "" {
		t.Errorf("only other names: %q", got)
	}
	put("config-before-downgrade")
	if got, want := LatestDowngradeBackup(), filepath.Join(dir, "config-before-downgrade"); got != want {
		t.Errorf("the bare name: %q, want %q", got, want)
	}
	for _, n := range []string{"2", "9", "10"} {
		put("config-before-downgrade-" + n)
	}
	os.Mkdir(filepath.Join(dir, "config-before-downgrade-11"), 0o700)
	// a link is no copy the program kept
	if err := os.Symlink(filepath.Join(dir, "config-before-downgrade"), filepath.Join(dir, "config-before-downgrade-12")); err != nil {
		t.Log("no symbolic link; that row is skipped:", err)
	}
	if got, want := LatestDowngradeBackup(), filepath.Join(dir, "config-before-downgrade-10"); got != want {
		t.Errorf("after -9: %q, want %q", got, want)
	}
}

// A config path that is no link keeps its error as it is: a failed write is
// the cause itself, with no sentence about a link around it.
func TestWriteFailureOfPlainFileIsNotWrapped(t *testing.T) {
	cause := errors.New("disk said no")
	for _, c := range []struct {
		name string
		text string
		run  func(t *testing.T) error
	}{
		{"Update", oldCfg, func(t *testing.T) error {
			_, err := Update(func(f *File) error { f.Set("log", "usage", "off"); return nil })
			return err
		}},
		{"Downgrade", "[store \"main\"]\nfolder = /x\n", func(t *testing.T) error {
			_, _, err := Downgrade()
			return err
		}},
		{"UndoDowngrade", "store_dir=/x\n", func(t *testing.T) error {
			b := filepath.Join(t.TempDir(), "kept")
			os.WriteFile(b, []byte("[store \"main\"]\nfolder = /x\n"), 0o600)
			return UndoDowngrade(b)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := home(t)
			os.WriteFile(p, []byte(c.text), 0o644)
			writeHook = func(string, []byte, os.FileMode) error { return cause }
			defer func() { writeHook = nil }()
			err := c.run(t)
			if err != cause {
				t.Errorf("error %v, want the hook's own error unchanged", err)
			}
			if err != nil && strings.Contains(err.Error(), "is a link to") {
				t.Errorf("a plain file's error speaks of a link: %v", err)
			}
		})
	}
}
