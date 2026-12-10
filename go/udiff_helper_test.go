package main

import (
	"fmt"
	"strings"
)

// diffOp is one line of a diff: ' ' kept, '-' only in want, '+' only in got.
type diffOp struct {
	kind byte
	text string
}

// unifiedDiff gives want and got's differences as unified diff hunks with
// context lines around each change, or "" when they are equal. The common
// start and end are trimmed first; a middle longer than 4,000 lines on either
// side is shown as removed then added, so memory stays bounded.
func unifiedDiff(want, got []string, context int) string {
	p := 0
	for p < len(want) && p < len(got) && want[p] == got[p] {
		p++
	}
	s := 0
	for s < len(want)-p && s < len(got)-p && want[len(want)-1-s] == got[len(got)-1-s] {
		s++
	}
	if p == len(want) && p == len(got) {
		return ""
	}
	var ops []diffOp
	for _, l := range want[:p] {
		ops = append(ops, diffOp{' ', l})
	}
	ops = append(ops, middleOps(want[p:len(want)-s], got[p:len(got)-s])...)
	for _, l := range want[len(want)-s:] {
		ops = append(ops, diffOp{' ', l})
	}
	var b strings.Builder
	for i := 0; i < len(ops); {
		if ops[i].kind == ' ' {
			i++
			continue
		}
		// a hunk: from this change to the last one within 2*context kept lines
		end := i
		for j := i; j < len(ops); j++ {
			if ops[j].kind != ' ' {
				end = j
			} else if j-end > 2*context {
				break
			}
		}
		lo, hi := max(0, i-context), min(len(ops), end+context+1)
		oldAt, newAt := 1, 1
		for _, o := range ops[:lo] {
			if o.kind != '+' {
				oldAt++
			}
			if o.kind != '-' {
				newAt++
			}
		}
		oldN, newN := 0, 0
		for _, o := range ops[lo:hi] {
			if o.kind != '+' {
				oldN++
			}
			if o.kind != '-' {
				newN++
			}
		}
		fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@\n", oldAt, oldN, newAt, newN)
		for _, o := range ops[lo:hi] {
			b.WriteByte(o.kind)
			b.WriteString(o.text)
			b.WriteByte('\n')
		}
		i = hi
	}
	return b.String()
}

// middleOps is the line-level edit between a and b: a longest common
// subsequence, or all of a removed then all of b added when either is long.
func middleOps(a, b []string) []diffOp {
	var ops []diffOp
	if len(a) > 4000 || len(b) > 4000 {
		for _, l := range a {
			ops = append(ops, diffOp{'-', l})
		}
		for _, l := range b {
			ops = append(ops, diffOp{'+', l})
		}
		return ops
	}
	// lcs[i][j] is the common length of a[i:] and b[j:]
	lcs := make([][]int32, len(a)+1)
	for i := range lcs {
		lcs[i] = make([]int32, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			ops = append(ops, diffOp{' ', a[i]})
			i++
			j++
		case j < len(b) && (i == len(a) || lcs[i][j+1] >= lcs[i+1][j]):
			ops = append(ops, diffOp{'+', b[j]})
			j++
		default:
			ops = append(ops, diffOp{'-', a[i]})
			i++
		}
	}
	return ops
}
