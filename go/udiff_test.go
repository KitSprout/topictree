package main

import (
	"strings"
	"testing"
	"time"
)

func TestUnifiedDiffShowsEveryChange(t *testing.T) {
	want := strings.Fields("a b c d e f g h i j")
	got := strings.Fields("a b C d e f g h j")
	d := unifiedDiff(want, got, 1)
	for _, s := range []string{"\n-c\n", "\n+C\n", "\n-i\n"} {
		if !strings.Contains("\n"+d, s) {
			t.Errorf("diff lacks %q:\n%s", strings.TrimSpace(s), d)
		}
	}
	if n := strings.Count(d, "@@ -"); n != 2 {
		t.Errorf("want 2 hunks, got %d:\n%s", n, d)
	}
	if strings.Contains("\n"+d, "\n f\n") {
		t.Errorf("line f is outside context 1:\n%s", d)
	}
}

func TestUnifiedDiffEqualIsEmpty(t *testing.T) {
	if d := unifiedDiff([]string{"a", "b"}, []string{"a", "b"}, 3); d != "" {
		t.Errorf("want empty, got %q", d)
	}
}

func TestUnifiedDiffLarge(t *testing.T) {
	want := make([]string, 13000)
	for i := range want {
		want[i] = "line " + strings.Repeat("x", i%7)
	}
	got := append([]string{}, want...)
	got[6500] = "changed"
	start := time.Now()
	d := unifiedDiff(want, got, 3)
	if time.Since(start) > time.Second {
		t.Errorf("took %s", time.Since(start))
	}
	if n := strings.Count(d, "@@ -"); n != 1 {
		t.Errorf("want 1 hunk, got %d", n)
	}
}
