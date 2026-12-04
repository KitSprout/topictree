package main

import (
	"regexp"
	"strings"
)

// The forms of the names TopicTree itself makes or checks: a topic's or a
// host's name, a record's id and a record's path.

var (
	reSlug    = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)
	reID      = regexp.MustCompile(`^([0-9]{8})-([0-9]{6})-([a-z0-9]([a-z0-9-]*[a-z0-9])?)-[0-9a-f]{4}$`)
	reRecTail = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}/[0-9]{2}/[^/]+\.md$`) // a record's path inside the records folder
)

// normalize strips CRs and trailing blank lines.
func normalize(s string) string {
	s = strings.ReplaceAll(s, "\r", "")
	return strings.TrimRight(s, " \t\n")
}

// aKind gives a kind of refused text with its article: "an e-mail address",
// "a mobile number".
func aKind(k string) string {
	if k != "" && strings.ContainsRune("aeiouAEIOU", rune(k[0])) {
		return "an " + k
	}
	return "a " + k
}

// splitList turns "a, b,c" into [a b c].
func splitList(s string) []string {
	var out []string
	for _, x := range strings.Split(s, ",") {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

func joinList(xs []string) string { return strings.Join(xs, ", ") }

// reservedName: names Windows cannot use for files.
func reservedName(s string) bool {
	switch s {
	case "con", "prn", "aux", "nul":
		return true
	}
	if len(s) == 4 && (strings.HasPrefix(s, "com") || strings.HasPrefix(s, "lpt")) && s[3] >= '1' && s[3] <= '9' {
		return true
	}
	return false
}

// slugOK: a name TopicTree makes a file or a folder of: a topic, a host, a
// worktree.
func slugOK(s string) bool { return len(s) <= 60 && reSlug.MatchString(s) && !reservedName(s) }

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// firstText is the first line of a text that holds anything, trimmed.
func firstText(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if strings.TrimSpace(l) != "" {
			return strings.TrimSpace(l)
		}
	}
	return ""
}

func indent(s, p string) string { return p + strings.ReplaceAll(s, "\n", "\n"+p) }

// day is the date of a time written <yyyy>-<mm>-<dd>T….
func day(t string) string {
	if len(t) >= 10 {
		return t[:10]
	}
	return t
}

// The record ids a text mentions: a page cites the decisions it rests on.
var reIDIn = regexp.MustCompile(`[0-9]{8}-[0-9]{6}-[a-z0-9](?:[a-z0-9-]*[a-z0-9])?-[0-9a-f]{4}`)

func idChar(b byte) bool { return (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '-' }

// citedIDs lists the record ids a line of text mentions.
func citedIDs(line string) []string {
	var out []string
	for _, m := range reIDIn.FindAllStringIndex(line, -1) {
		if (m[0] > 0 && idChar(line[m[0]-1])) || (m[1] < len(line) && idChar(line[m[1]])) {
			continue
		}
		out = append(out, line[m[0]:m[1]])
	}
	return out
}
