package main

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// The scan remembered by content gives what a new scan gives, from memory and
// from the file another process reads.
func TestScanCacheSameAsScan(t *testing.T) {
	pass := map[string]bool{}
	words := map[string]bool{"e-mail address": true}
	decision := "---\nid: x\n---\nThe decision.\n\n## Words\n\n「寄到 vendor.person@example.com」\n\n## Premises\n\nNone.\n"
	texts := []string{
		"---\nid: x\n---\nAsk the vendor at vendor.person@example.com.\n",
		"---\nid: x\n---\nNothing to see.\n",
		decision,
	}
	p := filepath.Join(t.TempDir(), "scan-cache")
	c := &scanCache{ready: true, path: p, known: map[string]leakResult{}}
	for _, inside := range []map[string]bool{pass, words} {
		for _, text := range texts {
			n, k := firstLeak(text, pass, inside)
			for round := 0; round < 2; round++ {
				if r := c.leak(text, pass, inside); r.line != n || r.kind != k {
					t.Fatalf("round %d: cached %d %q, scanned %d %q", round, r.line, r.kind, n, k)
				}
			}
		}
	}
	// The decision's Words pass the e-mail address only with words inside.
	if n, _ := firstLeak(decision, pass, words); n != 0 {
		t.Fatalf("a passed kind in Words was reported at line %d", n)
	}
	if n, _ := firstLeak(decision, pass, pass); n != 8 {
		t.Fatalf("the Words line was reported at line %d, want 8", n)
	}
	c.flush()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	known := parseScanCache(b)
	if len(known) != 6 {
		t.Fatalf("the file holds %d results, want 6", len(known))
	}
	for key, r := range c.known {
		if known[key] != r {
			t.Fatalf("%s: the file says %v, memory %v", key, known[key], r)
		}
	}
}

// A line cut short, or one whose parts disagree, is passed over.
func TestScanCacheSkipsBrokenLines(t *testing.T) {
	good := "0123456789012345678901234567890123456789"
	known := parseScanCache([]byte(good + "\t0\t\n" +
		good[:39] + "\t0\t\n" + // a key cut short
		"1123456789012345678901234567890123456789\t0\tAWS access key\n" + // no line, a kind
		"2123456789012345678901234567890123456789\t3\t\n" + // a line, no kind
		"3123456789012345678901234567890123456789\tx\tAWS access key\n" +
		"5123456789012345678901234567890123456789\t3\tAWS access key\n" +
		"4123456789012345678901234567890123456789\t3\tAWS acc")) // a kind cut short
	if len(known) != 2 {
		t.Fatalf("read %d lines, want 2: %v", len(known), known)
	}
	if r := known[good]; r.line != 0 || r.kind != "" {
		t.Fatalf("the good line reads %v", r)
	}
}

// Another binary, or other kinds that pass, name another scan.
func TestScanKeyParts(t *testing.T) {
	a, b := map[string]bool{"e-mail address": true}, map[string]bool{}
	if scanKey("x", a, b) == scanKey("x", b, a) || scanKey("x", a, a) == scanKey("y", a, a) {
		t.Fatal("different scans share a key")
	}
	old, oldPs := srcsum, storePatterns
	defer func() { srcsum = old; setStorePatterns(oldPs) }()
	k := scanKey("x", a, b)
	srcsum = "other"
	if scanKey("x", a, b) == k {
		t.Fatal("another binary's scan shares a key")
	}
	// The store's own patterns are part of the key.
	k = scanKey("x", a, b)
	setStorePatterns([]pattern{{label: "door code", re: regexp.MustCompile(`門鎖\s*\d{6}`)}})
	if scanKey("x", a, b) == k {
		t.Fatal("a scan with the store's own patterns shares a key")
	}
	if n, kind := firstLeak("---\nid: x\n---\n門鎖 123456\n", a, a); n != 4 || kind != "door code" {
		t.Fatalf("the store's pattern gave %d %q, want 4 \"door code\"", n, kind)
	}
}
