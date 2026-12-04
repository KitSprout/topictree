package main

import (
	"strings"
	"testing"
)

// A page's kind is read alike by the hook and the reader where its
// frontmatter holds a line-break character (U+2028), which both read as a
// blank (fc39).
func TestKindValueReadsLineBreaksAsBlanks(t *testing.T) {
	text := "---\nid: 20261127-080000-nas-0011\ntype: dev\u2028ice\ntopic: home\n---\n# odd\n"
	if v, plain := kindValueOf("devices/odd.md", text, "type"); v != "dev ice" || !plain {
		t.Errorf("kindValueOf = %q, %v; want %q, true, as readPage reads it", v, plain, "dev ice")
	}
}

// Each walk of the records reads by its own settings' records folder, and
// leaves the folder the next walk starts from as it was, so a check of two
// sides with different records folders reads each by its own (fc38).
func TestRecordsHeldPerWalk(t *testing.T) {
	storeIn(t, map[string]string{settingsFile: head3 + folders3, recPath(a1): recText(a1, "note", "topic: storage", "A note."),
		"log/2026-11/10/" + a2 + ".md": recText(a2, "note", "topic: storage", "Another note.")})
	held := map[string]bool{recPath(a1): true, "log/2026-11/10/" + a2 + ".md": true}
	sA := loadSettings()
	sB := *sA
	sB.Records = "log/"
	before := recordsHeld
	withSource(diskSource{held: held}, func() {
		a, _ := recordFiles(sA)
		a2nd, _ := recordFiles(sA)
		b, _ := recordFiles(&sB)
		if strings.Join(a, " ") != recPath(a1) || strings.Join(b, " ") != "log/2026-11/10/"+a2+".md" || strings.Join(a2nd, " ") != recPath(a1) {
			t.Errorf("records/: %v, log/: %v, records/ again: %v", a, b, a2nd)
		}
	})
	if recordsHeld != before {
		t.Errorf("recordsHeld after the walks: %q, want %q", recordsHeld, before)
	}
}

// A record's change that touches a fixed key and a decision's Words is told
// by its Words first, so that no repair's or restore's leniency lets the words
// change.
func TestRecordEditTellsWordsFirst(t *testing.T) {
	s := &Settings{}
	old := "---\nid: 20261121-090000-nas-0002\ntime: 2026-11-21T09:00:00\nkind: decision\nhost: nas\ntopic: home\n---\nA decision.\n\n## Words\n「原話」\n"
	now := strings.Replace(strings.Replace(old, "09:00:00\n", "10:00:00\n", 1), "「原話」", "「新話」", 1)
	if why := recordEdit("records/2026-11/21/20261121-090000-nas-0002.md", []byte(old), []byte(now), s); !strings.Contains(why, "## Words") {
		t.Errorf("recordEdit = %q, want the Words told", why)
	}
}
