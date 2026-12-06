package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func eolTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	gitIn(t, dir, "init", "-q")
	gitIn(t, dir, "config", "core.autocrlf", "false")
	t.Chdir(dir)
	return dir
}

func writeEOLTestFile(t *testing.T, rel, text string) {
	t.Helper()
	if err := os.WriteFile(rel, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCRLFKeptBatch(t *testing.T) {
	dir := eolTestRepo(t)
	const attrs = "a.md text eol=crlf\n"
	const lf, crlf, mixed = "first\nsecond\n", "first\r\nsecond\r\n", "first\r\nsecond\n"
	writeEOLTestFile(t, ".gitattributes", attrs)
	writeEOLTestFile(t, "a.md", lf)
	writeEOLTestFile(t, "b.md", crlf)
	writeEOLTestFile(t, "c.md", mixed)
	gitIn(t, dir, "add", ".gitattributes", "a.md", "b.md", "c.md")
	gitIn(t, dir, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-qm", "Line endings")
	if err := os.Remove("a.md"); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "checkout", "--", "a.md")
	writeEOLTestFile(t, "d.md", crlf)

	s := workSource()
	if b, err := s.bytes("a.md"); err != nil || string(b) != crlf {
		t.Fatalf("checkout of a.md = %q, %v, want CRLF", b, err)
	}
	for _, test := range []struct {
		rel  string
		kept bool
	}{{"a.md", false}, {"b.md", true}, {"c.md", true}, {"d.md", true}} {
		if got := s.crlfKept(test.rel); got != test.kept {
			t.Errorf("crlfKept(%q) = %v, want %v", test.rel, got, test.kept)
		}
	}

	writeEOLTestFile(t, ".gitattributes", attrs+"b.md text\nd.md text\n")
	if s.crlfKept("d.md") {
		t.Error("CRLF kept for untracked d.md with a text attribute")
	}
	if o := overlay(s, "a.md", []byte(crlf)); !o.crlfKept("a.md") {
		t.Error("CRLF lost for bytes laid over an LF index entry")
	}
	o := overlay(s, "b.md", []byte(crlf))
	o.onDisk = true
	if o.crlfKept("b.md") {
		t.Error("CRLF kept for an on-disk overlay with a text attribute")
	}

	gitIn(t, dir, "add", "--renormalize", "b.md")
	if workSource().crlfKept("b.md") {
		t.Error("a new source kept CRLF for the renormalized index entry")
	}
}

func TestCRLFKeptExactPath(t *testing.T) {
	dir := eolTestRepo(t)
	writeEOLTestFile(t, "a1.md", "hello\n")
	writeEOLTestFile(t, "a[1].md", "hello\r\n")
	gitIn(t, dir, "add", ".")

	s := workSource()
	if s.crlfKept("a1.md") {
		t.Error("CRLF kept for the LF index entry a1.md")
	}
	if !s.crlfKept("a[1].md") {
		t.Error("CRLF lost for the CRLF index entry a[1].md")
	}
}

func TestCRLFKeptUnmerged(t *testing.T) {
	dir := eolTestRepo(t)
	var entries strings.Builder
	for i, text := range []string{"base\nsecond\n", "ours\nsecond\n", "theirs\r\nsecond\n"} {
		writeEOLTestFile(t, "conflict.md", text)
		sha := gitIn(t, dir, "hash-object", "-w", "conflict.md")
		fmt.Fprintf(&entries, "100644 %s %d\tconflict.md\n", sha, i+1)
	}
	if _, stderr, err := gitCmd(0, []byte(entries.String()), "update-index", "--index-info"); err != nil {
		t.Fatalf("make unmerged index entries: %v: %s", err, stderr)
	}
	if workSource().crlfKept("conflict.md") {
		t.Errorf("CRLF kept for an unmerged path whose first line-ending entry is LF:\n%s", gitIn(t, dir, "ls-files", "--eol", "--", "conflict.md"))
	}
}

func TestCRLFKeptOneGitCall(t *testing.T) {
	dir := eolTestRepo(t)
	var paths []string
	for i := range 100 {
		rel := fmt.Sprintf("page-%03d.md", i)
		writeEOLTestFile(t, rel, "hello\r\n")
		paths = append(paths, rel)
	}
	gitIn(t, dir, "add", ".")
	trace := filepath.Join(dir, ".git", "trace")
	t.Setenv("GIT_TRACE", trace)
	countCalls := func() int {
		b, err := os.ReadFile(trace)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Count(string(b), "built-in: git ls-files --eol")
	}

	s := workSource()
	if got := countCalls(); got != 0 {
		t.Errorf("%d line-ending checks before the first lookup, want 0", got)
	}
	for _, rel := range paths {
		if !s.crlfKept(rel) {
			t.Errorf("CRLF lost for %s", rel)
		}
	}
	if got := countCalls(); got != 1 {
		t.Errorf("%d line-ending checks for %d files, want 1", got, len(paths))
	}
}

func TestCRLFKeptBatchOmitsAttachments(t *testing.T) {
	dir := eolTestRepo(t)
	const attachment = "attachment.bin"
	textPaths := []string{"page.md", "settings.yaml", "settings.yml"}
	for _, rel := range append(textPaths, attachment) {
		writeEOLTestFile(t, rel, "hello\r\n")
	}
	gitIn(t, dir, "add", ".")
	writeEOLTestFile(t, ".gitattributes", attachment+" text\n")
	trace := filepath.Join(dir, ".git", "trace")
	t.Setenv("GIT_TRACE", trace)

	s := workSource()
	for _, rel := range textPaths {
		if !s.crlfKept(rel) {
			t.Errorf("CRLF lost for tracked %s", rel)
		}
	}
	if s.crlfKept(attachment) {
		t.Errorf("%s used its CRLF index entry instead of the text attribute", attachment)
	}
	b, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.SplitSeq(string(b), "\n") {
		if !strings.Contains(line, "built-in: git ls-files --eol") {
			continue
		}
		for _, pattern := range []string{"*.md", "*.yaml", "*.yml"} {
			if !strings.Contains(line, pattern) {
				t.Errorf("line-ending batch omits the %s pathspec: %s", pattern, line)
			}
		}
		return
	}
	t.Error("no git ls-files --eol call in the trace")
}
