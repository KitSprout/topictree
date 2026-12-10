package main

import (
	"strings"
	"testing"
)

// A change of several keys checks each key's lines for a comment cut against
// the file as it was: an earlier key that grew moves the later lines, and the
// cut a later key's line holds is not the cut of the key that now stands there.
func TestRewriteKeysSecondKeyAfterGrow(t *testing.T) {
	storeIn(t, map[string]string{
		settingsFile:    head3 + folders3 + "  'Memos/': {kind: memo}\nkinds:\n  memo:\n    path: '{title}.md'\n    topic: required\n",
		"lists/area.md": "- storage: Disks.\n- one: One.\n- two: Two.\n- three: Three.\n",
	})
	p := "Memos/a.md"
	content := "---\nid: 20261114-090000-nas-0002\ntopic: storage\nnote: old\nmark: plain\nmore: plain\nother: waiting on Issue #10 fix\n---\n# A\n"
	changes := []keyChange{
		{key: "topic", values: []string{"one", "two", "three"}, many: true},
		{key: "note", values: []string{"new"}},
	}
	got, why := rewriteKeys(diskSource{}, p, content, changes, "update")
	if why != "" {
		t.Fatalf("refused: %s", why)
	}
	for _, want := range []string{"note: new\n", "other: waiting on Issue #10 fix\n", "  - three\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("result lacks %q:\n%s", want, got)
		}
	}
}
