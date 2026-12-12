package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"topictree/internal/upgrade"
)

const testMarker = "xx topictree init does not take %s; usage: yy"

func TestIsTopicTreeBinary(t *testing.T) {
	d := t.TempDir()
	with := filepath.Join(d, "with")
	without := filepath.Join(d, "without")
	if err := os.WriteFile(with, []byte("\x00\x01"+testMarker+"\x02"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(without, []byte("some other program"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !isTopicTreeBinary(with) {
		t.Error("a file holding the marker is a topictree binary")
	}
	if isTopicTreeBinary(without) {
		t.Error("a file without the marker is not")
	}
	if isTopicTreeBinary(filepath.Join(d, "missing")) {
		t.Error("a missing file is not")
	}
	if runtime.GOOS != "windows" {
		ln := filepath.Join(d, "ln")
		if err := os.Symlink(with, ln); err != nil {
			t.Fatal(err)
		}
		if isTopicTreeBinary(ln) {
			t.Error("a symbolic link is not a regular file")
		}
	}
	if isTopicTreeBinary(d) {
		t.Error("a folder is not")
	}
}

func TestRenewStaleLink(t *testing.T) {
	d := t.TempDir()
	self := filepath.Join(d, "self")
	if err := os.WriteFile(self, []byte(testMarker+" new"), 0o755); err != nil {
		t.Fatal(err)
	}
	links := filepath.Join(d, "links")
	if err := os.Mkdir(links, 0o755); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(links, "tt")
	if err := os.WriteFile(f, []byte(testMarker+" old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := renewStaleLink(f, self); err != nil {
		t.Fatal(err)
	}
	a, err1 := os.Stat(f)
	b, err2 := os.Stat(self)
	if err1 != nil || err2 != nil || !os.SameFile(a, b) {
		t.Errorf("f is not the same file as self: %v %v", err1, err2)
	}
	if _, err := os.Lstat(f + ".old"); err == nil {
		t.Error("an .old file is left")
	}
}

func TestRenewStaleLinkRestoresTheOriginalOnFailure(t *testing.T) {
	d := t.TempDir()
	self := filepath.Join(d, "self")
	if err := os.WriteFile(self, []byte(testMarker+" new"), 0o755); err != nil {
		t.Fatal(err)
	}
	// self on another volume or a missing self makes the link fail
	missing := filepath.Join(d, "missing")
	links := filepath.Join(d, "links")
	if err := os.Mkdir(links, 0o755); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(links, "tt")
	old := testMarker + " old"
	if err := os.WriteFile(f, []byte(old), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := renewStaleLink(f, missing); err == nil {
		t.Fatal("linking a missing file did not fail")
	}
	got, err := os.ReadFile(f)
	if err != nil || string(got) != old {
		t.Errorf("the original is not back: %q %v", got, err)
	}
	if _, err := os.Lstat(f + ".old"); err == nil {
		t.Error("an .old file is left")
	}
}

func TestRenewStaleLinkKeepsAnUsersOldFile(t *testing.T) {
	d := t.TempDir()
	self := filepath.Join(d, "self")
	if err := os.WriteFile(self, []byte(testMarker+" new"), 0o755); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(d, "tt")
	if err := os.WriteFile(f, []byte(testMarker+" old"), 0o755); err != nil {
		t.Fatal(err)
	}
	mine := f + ".old"
	if err := os.WriteFile(mine, []byte("my own notes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := renewStaleLink(f, self); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(mine); err != nil || string(b) != "my own notes" {
		t.Errorf("the user's .old file: %q %v", b, err)
	}
	if ents, _ := filepath.Glob(f + ".old*"); len(ents) != 1 {
		t.Errorf("files left: %v", ents)
	}
	a, _ := os.Stat(f)
	b, _ := os.Stat(self)
	if !os.SameFile(a, b) {
		t.Error("f is not self")
	}
}

func TestRenewStaleLinkReplacesAnEarlierTopicTreeOldFile(t *testing.T) {
	d := t.TempDir()
	self := filepath.Join(d, "self")
	if err := os.WriteFile(self, []byte(testMarker+" new"), 0o755); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(d, "tt")
	if err := os.WriteFile(f, []byte(testMarker+" old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f+".old", []byte(testMarker+" older"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := renewStaleLink(f, self); err != nil {
		t.Fatal(err)
	}
	if ents, _ := filepath.Glob(f + ".old*"); len(ents) != 0 {
		t.Errorf("files left: %v", ents)
	}
}

func TestRemoveOldAsides(t *testing.T) {
	d := t.TempDir()
	f := filepath.Join(d, "tt")
	if err := os.WriteFile(f+".old", []byte(testMarker), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f+".old-2", []byte("mine"), 0o755); err != nil {
		t.Fatal(err)
	}
	if left := removeOldAsides(f); left {
		t.Error("reported one left")
	}
	if _, err := os.Lstat(f + ".old"); err == nil {
		t.Error(".old with the marker is left")
	}
	if _, err := os.Lstat(f + ".old-2"); err != nil {
		t.Error("a user's file was removed")
	}
}

// The cleanup reaches every name the upgrade swap puts the old program under,
// the last one too.
func TestRemoveOldAsidesReachesSwapNames(t *testing.T) {
	f := filepath.Join(t.TempDir(), "topictree.exe")
	names := upgrade.AsideNames(f)
	if !reflect.DeepEqual(asideNames(f), names) {
		t.Errorf("asideNames %q, the swap's %q", asideNames(f), names)
	}
	last := names[len(names)-1]
	if err := os.WriteFile(last, []byte(testMarker), 0o755); err != nil {
		t.Fatal(err)
	}
	if left := removeOldAsides(f); left || exists(last) {
		t.Errorf("%s left (%v)", last, left)
	}
}

// A file over the size cap is not read: it is not taken for a topictree.
func TestIsTopicTreeBinarySizeCap(t *testing.T) {
	f := filepath.Join(t.TempDir(), "big")
	if err := os.WriteFile(f, []byte(testMarker), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(f, 64<<20); err != nil {
		t.Fatal(err)
	}
	if !isTopicTreeBinary(f) {
		t.Error("a file at the cap is read")
	}
	if err := os.Truncate(f, 64<<20+1); err != nil {
		t.Fatal(err)
	}
	if isTopicTreeBinary(f) {
		t.Error("a file over the cap is not a topictree binary")
	}
}

// A file that grew after it was measured is not read past the limit.
func TestMarkerWithinLimit(t *testing.T) {
	text := []byte(binaryMarker)
	if !markerWithin(bytes.NewReader(text), 100) {
		t.Error("marker inside the limit not found")
	}
	over := append(bytes.Repeat([]byte("x"), 100), text...)
	if markerWithin(bytes.NewReader(over), 100) {
		t.Error("a stream over the limit was accepted")
	}
	if markerWithin(bytes.NewReader([]byte("nothing")), 100) {
		t.Error("no marker, yet found")
	}
}

// Renewing a short command makes a symbolic link where one can be made (on
// Windows, with Developer Mode), and a hard link where it cannot.
func TestRenewTriesSymlinkFirst(t *testing.T) {
	windowsLinks = true
	t.Cleanup(func() { windowsLinks = runtime.GOOS == "windows" })
	stale := func(t *testing.T) (f, self string) {
		d := t.TempDir()
		self = filepath.Join(d, "self")
		if err := os.WriteFile(self, []byte(testMarker+" new"), 0o755); err != nil {
			t.Fatal(err)
		}
		f = filepath.Join(d, "tt")
		if err := os.WriteFile(f, []byte(testMarker+" old"), 0o755); err != nil {
			t.Fatal(err)
		}
		return f, self
	}
	t.Run("symbolic link", func(t *testing.T) {
		needSymlink(t)
		f, self := stale(t)
		how, err := renewStaleLink(f, self)
		if err != nil {
			t.Fatal(err)
		}
		fi, err := os.Lstat(f)
		if err != nil || fi.Mode()&os.ModeSymlink == 0 || how != "a link" {
			t.Errorf("not a symbolic link (%q): %v %v", how, fi, err)
		}
		if to, _ := os.Readlink(f); to != self {
			t.Errorf("the link leads to %q", to)
		}
	})
	t.Run("hard link", func(t *testing.T) {
		was := makeSymlink
		makeSymlink = func(string, string) error { return &os.LinkError{Op: "symlink", Err: os.ErrPermission} }
		t.Cleanup(func() { makeSymlink = was })
		f, self := stale(t)
		how, err := renewStaleLink(f, self)
		if err != nil {
			t.Skipf("no hard link here: %v", err)
		}
		fi, err := os.Lstat(f)
		sf, _ := os.Stat(self)
		if err != nil || fi.Mode()&os.ModeSymlink != 0 || !os.SameFile(fi, sf) || !strings.HasPrefix(how, "a hard link") {
			t.Errorf("not a hard link to self (%q): %v %v", how, fi, err)
		}
	})
}
