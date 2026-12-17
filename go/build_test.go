package main

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The source checksum that build.sh puts into the binaries covers go.sum and
// every vendored file, and build.sh stops when a source is not a plain file:
// a binary built from other vendored code must not carry the checksum of the
// source that is checked in.
func TestBuildChecksumCoversTheVendoredSource(t *testing.T) {
	skipOnWindows(t, "runs the POSIX build.sh, which releases run on Linux only")
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh here:", err)
	}
	// A copy of the sources that build.sh reads.
	dir := t.TempDir()
	copyFile := func(rel string) {
		b, err := os.ReadFile(rel)
		if err != nil {
			t.Fatal(err)
		}
		dst := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		n := e.Name()
		if !e.IsDir() && (strings.HasSuffix(n, ".go") || n == "go.mod" || n == "go.sum" || n == "patterns.txt" || n == "build.sh") {
			copyFile(n)
		}
	}
	for _, top := range []string{"vendor", "assistant", "internal"} {
		err = filepath.WalkDir(top, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				copyFile(p)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	sum := func() (string, error) {
		out, err := exec.Command("sh", filepath.Join(dir, "build.sh"), "--sum").CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	base, err := sum()
	if err != nil || len(base) != 64 {
		t.Fatalf("build.sh --sum on the store folder: %q %v", base, err)
	}
	here, err := exec.Command("sh", "build.sh", "--sum").CombinedOutput()
	if err != nil || strings.TrimSpace(string(here)) != base {
		t.Fatalf("the store folder's checksum %s is not the source's %s (%v)", base, strings.TrimSpace(string(here)), err)
	}
	vendored := filepath.Join(dir, "vendor", "golang.org", "x", "text", "unicode", "norm", "normalize.go")
	change := func(path, what string, f func()) {
		t.Helper()
		orig, err := os.ReadFile(path)
		existed := err == nil
		f()
		got, err := sum()
		if err != nil || got == base {
			t.Errorf("%s: the checksum did not change (%q, %v)", what, got, err)
		}
		if existed {
			os.WriteFile(path, orig, 0o644)
		} else {
			os.Remove(path)
		}
		if back, _ := sum(); back != base {
			t.Fatalf("%s: the store folder was not put back (%s)", what, back)
		}
	}
	change(vendored, "a changed vendored file", func() {
		f, _ := os.OpenFile(vendored, os.O_APPEND|os.O_WRONLY, 0o644)
		f.WriteString("\n// changed\n")
		f.Close()
	})
	gosum := filepath.Join(dir, "go.sum")
	change(gosum, "a changed go.sum", func() {
		f, _ := os.OpenFile(gosum, os.O_APPEND|os.O_WRONLY, 0o644)
		f.WriteString("example.org/x v0.0.1 h1:AAAA=\n")
		f.Close()
	})
	extra := filepath.Join(dir, "vendor", "go.yaml.in", "yaml", "v3", "zz_extra.go")
	change(extra, "a file added under vendor", func() {
		os.WriteFile(extra, []byte("package yaml\n"), 0o644)
	})
	source := filepath.Join(dir, "settings.go")
	change(source, "a changed source file", func() {
		f, _ := os.OpenFile(source, os.O_APPEND|os.O_WRONLY, 0o644)
		f.WriteString("\n// changed\n")
		f.Close()
	})
	inner := filepath.Join(dir, "internal", "filelock", "beside.go")
	change(inner, "a changed internal package source", func() {
		f, _ := os.OpenFile(inner, os.O_APPEND|os.O_WRONLY, 0o644)
		f.WriteString("\n// changed\n")
		f.Close()
	})
	skill := filepath.Join(dir, "assistant", "core", "SKILL.md")
	change(skill, "a changed assistant text", func() {
		f, _ := os.OpenFile(skill, os.O_APPEND|os.O_WRONLY, 0o644)
		f.WriteString("\nchanged\n")
		f.Close()
	})

	// A symbolic link among the vendored files would be compiled and not
	// counted: build.sh stops.
	outside := filepath.Join(t.TempDir(), "zz.go")
	os.WriteFile(outside, []byte("package yaml\n"), 0o644)
	if err := os.Symlink(outside, extra); err == nil {
		if out, err := sum(); err == nil || !strings.Contains(out, "not a plain file") {
			t.Errorf("a symbolic link under vendor: build.sh went on (%q, %v)", out, err)
		}
		os.Remove(extra)
		link := filepath.Join(dir, "zz_linked.go")
		os.Symlink(outside, link)
		if out, err := sum(); err == nil || !strings.Contains(out, "not a plain file") {
			t.Errorf("a symbolic link beside the sources: build.sh went on (%q, %v)", out, err)
		}
		os.Remove(link)
	}
	// Without go.sum or the vendor folder there is no checksum.
	os.Remove(gosum)
	if out, err := sum(); err == nil {
		t.Errorf("without go.sum: build.sh went on (%q)", out)
	}
}
