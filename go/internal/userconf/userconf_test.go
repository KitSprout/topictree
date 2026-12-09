package userconf

import (
	"os"
	"path/filepath"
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

func TestSetLineKeepsOtherLines(t *testing.T) {
	p := home(t)
	os.WriteFile(p, []byte("# c\na=1\nb=2\n"), 0o644)
	changed, old, err := Save("a", "3")
	if err != nil || !changed || old != "1" {
		t.Fatalf("changed %v old %q err %v", changed, old, err)
	}
	if b, _ := os.ReadFile(p); string(b) != "# c\na=3\nb=2\n" {
		t.Errorf("file %q", b)
	}
}

func TestSetLineRefusesUnreadableFile(t *testing.T) {
	p := home(t)
	os.Mkdir(p, 0o755)
	if _, _, err := Save("a", "1"); err == nil {
		t.Fatal("Save over an unreadable config succeeded")
	}
	if fi, err := os.Stat(p); err != nil || !fi.IsDir() {
		t.Errorf("the folder was replaced")
	}
}

func TestValueEnvWins(t *testing.T) {
	p := home(t)
	os.WriteFile(p, []byte("gh=y\n"), 0o644)
	t.Setenv("TOPICTREE_GH", "x")
	if v, name := Value("TOPICTREE_GH", "gh"); v != "x" || name != "TOPICTREE_GH" {
		t.Errorf("got %q from %q", v, name)
	}
	t.Setenv("TOPICTREE_GH", "")
	if v := Get("TOPICTREE_GH", "gh"); v != "y" {
		t.Errorf("file value %q", v)
	}
}

func TestRemoveDropsAllLinesOfKey(t *testing.T) {
	p := home(t)
	os.WriteFile(p, []byte("# keep\na=1\nb=2\na=3\n"), 0o644)
	if changed, err := Remove("a"); err != nil || !changed {
		t.Fatalf("changed %v err %v", changed, err)
	}
	if b, _ := os.ReadFile(p); string(b) != "# keep\nb=2\n" {
		t.Errorf("file %q", b)
	}
}

func TestNewFileGetsHeader(t *testing.T) {
	p := home(t)
	if _, _, err := Save("k", "v"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	want := "# TopicTree's settings for this user on this machine (topictree init --dir writes store_dir).\nk=v\n"
	if string(b) != want {
		t.Errorf("file %q", b)
	}
}
