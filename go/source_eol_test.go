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

func TestCRLFKeptBatchOmitsExcludedFiles(t *testing.T) {
	dir := eolTestRepo(t)
	const private = "private[1].md"
	const public = "private1.md"
	settings := head3 + "paths:\n" +
		"  '" + private + "': {kind: excluded}\n" +
		"  'closed[1]/': {}\n" +
		"  archive/: {kind: excluded}\n" +
		"  archive/shared/: {kind: asset}\n"
	writeEOLTestFile(t, settingsFile, strings.ReplaceAll(settings, "\n", "\r\n"))
	const shared = "archive/shared/read.md"
	const hidden = "archive/hidden.md"
	for _, rel := range []string{private, public, shared, hidden, "closed[1]/hidden.md", "closed1/read.md"} {
		writeCommandTestFile(t, rel, "hello\r\n")
	}
	gitIn(t, dir, "add", ".")
	// The text attribute would convert CRLF to LF for untracked Markdown files.
	writeEOLTestFile(t, ".gitattributes", "*.md text\n")
	trace := filepath.Join(dir, ".git", "trace")
	t.Setenv("GIT_TRACE", trace)

	s := workSource()
	withSource(s, func() {
		if !loadSettings().Unread(private) {
			t.Fatalf("settings do not exclude %s", private)
		}
		if text, missing, notPlain := readPlain(public); text != "hello\n" || missing || notPlain != "" {
			t.Errorf("readPlain(%q) = (%q, %v, %q)", public, text, missing, notPlain)
		}
	})
	for _, rel := range []string{public, "closed1/read.md"} {
		if !s.crlfKept(rel) {
			t.Errorf("CRLF lost for tracked %s", rel)
		}
	}
	b, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	if calls := strings.Count(string(b), "git ls-files --eol"); calls != 1 {
		t.Errorf("%d line-ending checks for the settings and readable files, want 1", calls)
	}
	for line := range strings.SplitSeq(string(b), "\n") {
		if strings.Contains(line, "built-in: git ls-files --eol") && strings.Contains(line, "*.md") {
			for _, rel := range []string{private, "archive/", "closed[1]/"} {
				if !strings.Contains(line, ":(exclude,literal)"+rel) {
					t.Errorf("line-ending batch did not exclude %s literally: %s", rel, line)
				}
			}
			if strings.Contains(line, hidden) || strings.Contains(line, shared) {
				t.Errorf("line-ending batch lists an archive file: %s", line)
			}
			return
		}
	}
	t.Error("no batched git ls-files --eol call in the trace")
}

func eolGitCalls(t *testing.T, trace string) []string {
	t.Helper()
	b, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	var calls []string
	for line := range strings.SplitSeq(string(b), "\n") {
		if _, call, ok := strings.Cut(line, "built-in: git ls-files --eol "); ok {
			calls = append(calls, call)
		}
	}
	return calls
}

func TestCRLFKeptReopenedFolder(t *testing.T) {
	dir := eolTestRepo(t)
	const rel = "archive/shared/area.md"
	writeEOLTestFile(t, settingsFile, head3+"paths:\n  archive/: {kind: excluded}\n  archive/shared/: {kind: list}\n")
	writeCommandTestFile(t, rel, "# Area\r\n\r\n- read: A topic.\r\n")
	gitIn(t, dir, "add", ".")
	writeEOLTestFile(t, ".gitattributes", "*.md text\n")
	trace := filepath.Join(dir, ".git", "trace")
	t.Setenv("GIT_TRACE", trace)

	sto := loadStore(workSource())
	found := false
	for _, p := range sto.Problems {
		if p.Path == rel && p.Code == "normalize" && strings.Contains(p.plain(), "CRLF line endings") {
			found = true
		}
	}
	if !found {
		t.Errorf("no CRLF normalization problem for %s: %v", rel, sto.Problems)
	}
	if calls := eolGitCalls(t, trace); len(calls) != 2 || !strings.Contains(calls[0], "*.md") || !strings.HasSuffix(calls[1], "-- "+rel) {
		t.Errorf("want one batch and one index lookup for %s, got %q", rel, calls)
	}
}

func TestCRLFKeptBatchArgumentsStayBounded(t *testing.T) {
	dir := eolTestRepo(t)
	writeEOLTestFile(t, settingsFile, head3+"paths:\n  archive/: {kind: excluded}\n  archive/shared/: {kind: page}\n")
	writeEOLTestFile(t, "page.md", "# Read\r\n")
	writeCommandTestFile(t, "archive/hidden.md", "# Hidden\r\n")
	gitIn(t, dir, "add", ".")
	trace := filepath.Join(dir, ".git", "trace")
	t.Setenv("GIT_TRACE", trace)

	if !workSource().crlfKept("page.md") {
		t.Fatal("CRLF lost for page.md")
	}
	const extraFiles = 100
	for i := range extraFiles {
		rel := fmt.Sprintf("archive/%s-%03d.md", strings.Repeat("long-name-", 8), i)
		writeEOLTestFile(t, rel, "# Hidden\r\n")
	}
	gitIn(t, dir, "add", "archive/")
	if !workSource().crlfKept("page.md") {
		t.Fatal("CRLF lost for page.md after more excluded files were added")
	}
	calls := eolGitCalls(t, trace)
	if len(calls) != 2 {
		t.Fatalf("got %d line-ending lookups, want one batch per source", len(calls))
	}
	if calls[0] != calls[1] {
		t.Errorf("batch arguments changed after adding %d excluded files (trace lengths %d and %d)", extraFiles, len(calls[0]), len(calls[1]))
	}
}
