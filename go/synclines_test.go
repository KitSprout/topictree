package main

import "testing"

func TestSyncOutcomeLine(t *testing.T) {
	cases := []struct {
		took, pushed, reapplied int
		what, want              string
	}{
		{0, 0, 0, "", "sync: nothing to push"},
		{2, 0, 0, "", "sync: nothing to push; took in 2 commits"},
		{0, 2, 0, "", "sync: pushed 2"},
		{1, 2, 0, "", "sync: pushed 2; took in 1 commit"},
		{1, 1, 1, "", "sync: re-applied 1, pushed 1; took in 1 commit"},
		{0, 0, 0, "the pull-request branch X", "sync: pushed the pull-request branch X"},
		{1, 0, 0, "the pull-request branch X", "sync: pushed the pull-request branch X; took in 1 commit"},
		{0, 2, 0, "the pull-request branch X", "sync: pushed 2, and the pull-request branch X"},
		{3, 2, 1, "the pull-request branch X", "sync: re-applied 1, pushed 2, and the pull-request branch X; took in 3 commits"},
	}
	for _, c := range cases {
		if got := syncOutcomeLine(c.took, c.pushed, c.reapplied, c.what); got != c.want {
			t.Errorf("syncOutcomeLine(%d,%d,%d,%q) = %q, want %q", c.took, c.pushed, c.reapplied, c.what, got, c.want)
		}
	}
}
