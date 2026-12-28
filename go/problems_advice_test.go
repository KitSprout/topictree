package main

import (
	"strings"
	"testing"
)

// A value a page holds stands in a printed command only as a name, which no
// shell reads as more than one word; for any other the rule is printed.
func TestListValueAdvice(t *testing.T) {
	for _, row := range []struct{ field, value, has, not string }{
		{"room", "attic", "topictree value add room attic.", valueNameForm},
		{"room", "83", "topictree value add room 83.", valueNameForm},
		{"room", "hall; touch PWNED", valueNameForm, "topictree value add"},
		{"room", "two words", valueNameForm, "topictree value add"},
		{"room", "$(id)", valueNameForm, "topictree value add"},
		{"room", "Attic", valueNameForm, "topictree value add"},
		{"room", "", valueNameForm, "topictree value add"},
		{"room", strings.Repeat("a", 61), valueNameForm, "topictree value add"},
		{"a;id", "attic", "topictree value add 'a;id' attic.", "add a;id"},
	} {
		p := newProblem("pages/x.md", 3, "rec-list-value", row.field, row.value, fixed("lists/room.md"))
		if !strings.Contains(p.Fix, row.has) || strings.Contains(p.Fix, row.not) {
			t.Errorf("%q, %q: Fix = %q", row.field, row.value, p.Fix)
		}
		if want := row.field + ": '" + row.value + "' is not a value of lists/room.md."; p.Msg != want {
			t.Errorf("Msg = %q, want %q", p.Msg, want)
		}
	}
}
