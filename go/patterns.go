package main

import (
	_ "embed"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// The refusal patterns are compiled into the binary, so the same checks run on
// every machine and in the store folder's git hooks.
//
//go:embed patterns.txt
var patternsText string

type pattern struct {
	label string
	re    *regexp.Regexp
	ctx   *regexp.Regexp // nil: the shape counts alone; else a word of this context must stand next to it
}

// Words that make an ambiguous number a phone or ID number when they stand
// next to it (within contextBefore characters before it or contextAfter after
// it): "手機 0912345678" is a phone number, "序號 0912345678" may be a serial.
var contextWords = map[string]*regexp.Regexp{
	"phone": regexp.MustCompile(`電話|电话|手機|手机|市話|市话|室話|室话|行動|行动|分機|分机|傳真|传真|聯絡|联络|聯繫|联系|撥打|拨打|打給|打给|致電|致电|(?i:\b(?:phone|telephone|tel|mobile|cell|cellphone|call|fax|contact|home|office)\b)`),
	"id":    regexp.MustCompile(`身分證|身份證|身分证|身份证|證號|证号|(?i:\b(?:national id|identity|id card|id no|id number)\b)`),
}

const (
	contextBefore = 20
	contextAfter  = 8
)

var patterns = mustPatterns(patternsText)

func mustPatterns(text string) []pattern {
	var ps []pattern
	for n, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) < 2 || len(f) > 3 || f[0] == "" || f[1] == "" {
			panic(fmt.Sprintf("patterns.txt line %d: want label<TAB>expression[<TAB>context]", n+1))
		}
		p := pattern{label: f[0], re: regexp.MustCompile(f[1])}
		if len(f) == 3 {
			if p.ctx = contextWords[f[2]]; p.ctx == nil {
				panic(fmt.Sprintf("patterns.txt line %d: unknown context %q", n+1, f[2]))
			}
		}
		ps = append(ps, p)
	}
	return ps
}

// The kinds topictree refuses, by the labels it reports: what a decision's
// allow: may name.
var refusalKinds = func() map[string]bool {
	k := map[string]bool{"labelled secret": true, "street address": true}
	for _, p := range patterns {
		k[p.label] = true
	}
	return k
}()

func refusalKindList() string {
	var ks []string
	for k := range refusalKinds {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return strings.Join(ks, ", ")
}

// near: does a word of the context stand next to the match at loc?
func near(line string, loc []int, ctx *regexp.Regexp) bool {
	before := []rune(line[:loc[0]])
	if len(before) > contextBefore {
		before = before[len(before)-contextBefore:]
	}
	after := []rune(line[loc[1]:])
	if len(after) > contextAfter {
		after = after[:contextAfter]
	}
	return ctx.MatchString(string(before)) || ctx.MatchString(string(after))
}

// noReply: is this e-mail address one whose part before @ is exactly noreply
// or no-reply, in any letter case? Such an address carries no person, so it is
// not personal data and passes every check; any other address counts.
func noReply(addr string) bool {
	local, _, _ := strings.Cut(addr, "@")
	local = strings.ToLower(local)
	return local == "noreply" || local == "no-reply"
}

// lineKind returns the first kind on the line that looks like a key, password
// or personal contact detail and is not in allowed; "" when there is none.
func lineKind(line string, allowed map[string]bool) string {
	for _, p := range patterns {
		if allowed[p.label] || storeOverrides[p.label] {
			continue
		}
		if p.label == "e-mail address" {
			for _, loc := range p.re.FindAllStringIndex(line, -1) {
				if !noReply(line[loc[0]:loc[1]]) {
					return p.label
				}
			}
			continue
		}
		if p.ctx == nil {
			if p.re.MatchString(line) {
				return p.label
			}
			continue
		}
		for _, loc := range p.re.FindAllStringIndex(line, -1) {
			if near(line, loc, p.ctx) {
				return p.label
			}
		}
	}
	if !allowed["labelled secret"] && !storeOverrides["labelled secret"] && labelledSecret(line) {
		return "labelled secret"
	}
	if !allowed["street address"] && !storeOverrides["street address"] && zhAddress(line) {
		return "street address"
	}
	return storeKind(line, allowed)
}

// secretLine returns the first line (1-based) and the kind of anything that
// looks like a key, password or personal contact detail; 0 when nothing does.
// It never returns the matched text.
func secretLine(text string) (int, string) {
	return secretLineAllowing(text, nil)
}

// secretLineAllowing is secretLine for a record, except that inside its
// "## Words" section the kinds in allowed pass: the user saw them there and
// said yes (a decision's allow: header). Everywhere else every kind
// counts.
func secretLineAllowing(text string, allowed map[string]bool) (int, string) {
	header := 0 // 0: no header seen; 1: inside the header; 2: after it
	inWords := false
	for i, line := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		switch {
		case i == 0 && line == "---":
			header = 1
		case header == 1 && line == "---":
			header = 2
		case header == 2 && strings.HasPrefix(line, "## "):
			inWords = strings.TrimSpace(line[3:]) == "Words"
		}
		var a map[string]bool
		if inWords {
			a = allowed
		}
		if k := lineKind(line, a); k != "" {
			return i + 1, k
		}
	}
	return 0, ""
}

// allowSet reads a decision's allow: header ("mobile number, e-mail address").
func allowSet(v string) map[string]bool {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	a := map[string]bool{}
	for _, k := range splitList(v) {
		a[k] = true
	}
	return a
}

// Labels after which a value may be a secret. English labels need a separator
// (":", "：", "=", "is", "is now", or a change: "set to", "changed to" ...);
// Chinese ones may also be followed by a change (改成, 設為 ...), a space or
// nothing. A label may be quoted, as a key in JSON or YAML is ("password": "...").
// The verb phrases come first: "is set to" must not stop at "is".
var (
	reLabelEN = regexp.MustCompile(`(?i)(^|[^a-z])(pass(?:word|wd|phrase)?|pwd|psk|secret|token|api[ _-]?key|access[ _-]?key|wi-?fi[ ]?key|pin[ ]?code|pin)["'”’]?[ \t]*(?:(?:(?:was|has been|have been|is|are|been|got|gets)[ \t]+)?(?:changed|set|updated|reset|switched)[ \t]+to[ \t]|is[ \t]+now[ \t]|:|：|=|is[ \t])[ \t]*`)
	reLabelZH = regexp.MustCompile(`(?:密碼|密码|口令|金鑰|密鑰|密钥|通行碼|通行码|PIN碼|PIN码|pin碼)["'”’」]?[ \t]*(?:(?:(?:(?:已經|已经|已|要|將|将|會|会)?(?:改成|改為|改为|設為|设为|設成|设成|設定為|设定为|設定成|设定成|換成|换成|變成|变成|更新為|更新为|更新成|改用))|是|為|为|：|:|=)[ \t]*){0,2}`)
	reDigits  = regexp.MustCompile(`^[0-9]{4,8}$`)
)

// bareLabel: a line that ends with a secret's label and its separator, so the
// value may be on the next line ("Wi-Fi password:" then the password).
func bareLabel(line string) bool {
	for _, m := range reLabelEN.FindAllStringIndex(line, -1) {
		if strings.TrimSpace(line[m[1]:]) == "" {
			return true
		}
	}
	for _, m := range reLabelZH.FindAllStringIndex(line, -1) {
		if rest := strings.TrimSpace(line[m[1]:]); rest == "" && m[1] > m[0] && strings.ContainsAny(line[m[0]:m[1]], ":：=是為为") {
			return true
		}
	}
	return false
}

// Words that follow a label without being a secret: where a password is kept,
// key types, and Wi-Fi security modes.
var notSecret = map[string]bool{
	"1password": true, "bitwarden": true, "keepass": true, "keepassxc": true, "lastpass": true,
	"keychain": true, "vault": true, "ed25519": true, "rsa": true, "ecdsa": true, "dsa": true,
	"aes": true, "aes-128": true, "aes-256": true, "sha256": true, "sha-256": true, "wpa2": true,
	"wpa3": true, "wpa2-psk": true, "wpa3-sae": true, "wpa2/wpa3": true, "ccmp": true, "tkip": true,
	"bcrypt": true, "argon2": true, "pbkdf2": true, "totp": true, "2fa": true, "mfa": true,
	"otp": true, "n/a": true, "none": true, "null": true, "unset": true,
}

// valueAfter returns the run of non-space characters at the start of s, without
// surrounding quotes or trailing punctuation, what follows it, and whether
// punctuation ended it ("hunter22," is a value even when words follow).
func valueAfter(s string) (string, string, bool) {
	end := strings.IndexAny(s, " \t")
	if end < 0 {
		end = len(s)
	}
	v, rest := s[:end], s[end:]
	v = strings.Trim(v, "\"'`“”‘’「」")
	t := strings.TrimRight(v, ".,;:!?。，；：！？)）")
	return t, rest, t != v
}

func asciiPrintable(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '!' || r > '~' {
			return false
		}
	}
	return true
}

func hasDigit(s string) bool { return strings.ContainsAny(s, "0123456789") }

// labelledSecret: a label followed by a value that looks like a secret. A PIN
// is four to eight digits (so "LED PIN = 13" passes); after an English label a
// value needs a digit and four characters, and is taken as prose when a word
// follows it ("Token: 30-day expiry"); after a Chinese label it is a run of
// four or more ASCII characters with a digit, so English prose after a Chinese
// label passes ("Wi-Fi 密碼 reset 後"), and so does a value without a digit
// ("密碼 hunter"; ambiguous shapes pass). Known non-secret words
// (1Password, ed25519, WPA2 ...) pass.
func labelledSecret(line string) bool {
	for _, m := range reLabelEN.FindAllStringSubmatchIndex(line, -1) {
		label := strings.ToLower(line[m[4]:m[5]])
		v, rest, ended := valueAfter(line[m[1]:])
		if v == "" || notSecret[strings.ToLower(v)] {
			continue
		}
		if strings.HasPrefix(label, "pin") {
			if reDigits.MatchString(v) {
				return true
			}
			continue
		}
		if !hasDigit(v) || len(v) < 4 {
			continue
		}
		if r := strings.TrimLeft(rest, " \t"); !ended && r != "" && len(rest) > len(r) && isASCIILetter(r[0]) {
			continue // a word follows: prose, not a value
		}
		return true
	}
	for _, m := range reLabelZH.FindAllStringIndex(line, -1) {
		v, _, _ := valueAfter(line[m[1]:])
		if len(v) >= 4 && asciiPrintable(v) && hasDigit(v) && !notSecret[strings.ToLower(v)] {
			return true
		}
	}
	return false
}

func isASCIILetter(b byte) bool { return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') }

// A Chinese street address: a road or street word directly followed by its
// section, lane or alley, and the number with 號. Technical words that end in
// 路 (迴路, 線路, 電路, 網路 ...) are not roads.
var reAddrZH = regexp.MustCompile(`(?:路|街|大道)(?:(?:[一二三四五六七八九十]+|[0-9０-９]+)段)?(?:[0-9０-９]+(?:巷|弄))*[0-9０-９]+(?:之[0-9０-９]+)? ?(?:號|号)`)

var notRoad = "迴回線线電电網网通管油氣气光水岔支歧鐵铁"

func zhAddress(line string) bool {
	for _, m := range reAddrZH.FindAllStringIndex(line, -1) {
		if strings.HasPrefix(line[m[0]:], "路") && m[0] > 0 {
			before := []rune(line[:m[0]])
			if strings.ContainsRune(notRoad, before[len(before)-1]) {
				continue
			}
		}
		return true
	}
	return false
}

// conflictMarker returns the first line that is a git conflict marker.
func conflictMarker(text string) int {
	for i, line := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		if line == "=======" || line == "<<<<<<<" || line == ">>>>>>>" ||
			strings.HasPrefix(line, "<<<<<<< ") || strings.HasPrefix(line, ">>>>>>> ") {
			return i + 1
		}
	}
	return 0
}

// hit is one place where a text meets the refusal patterns: its line (from
// 1), its start and end within the line (characters from 0, the end not
// included) and the pattern's label. It never holds the matched text.
type hit struct {
	line, start, end int
	label            string
}

// lineSpans gives each place on a line that a pattern not in allowed matches,
// as byte offsets, without the characters a pattern reads only to see where
// the match begins and ends.
func lineSpans(line string, allowed map[string]bool) (out []hit) {
	add := func(from, to int, label string) {
		if to > from {
			out = append(out, hit{start: from, end: to, label: label})
		}
	}
	for _, p := range patterns {
		if allowed[p.label] || storeOverrides[p.label] {
			continue
		}
		expr := p.re.String()
		lead, trail := strings.HasPrefix(expr, "(^|"), strings.HasSuffix(expr, "|$)")
		n := p.re.NumSubexp()
		// A pattern may read one character before and after its match to see
		// where it begins and ends; the next match may start at that very
		// character, so the search goes on from the end of the match itself.
		for pos := 0; pos <= len(line); {
			m := p.re.FindStringSubmatchIndex(line[pos:])
			if m == nil {
				break
			}
			for i := range m {
				if m[i] >= 0 {
					m[i] += pos
				}
			}
			from, to := m[0], m[1]
			if lead && n >= 1 && m[3] >= 0 {
				from = m[3]
			}
			if trail && n >= 1 && m[2*n] >= 0 {
				to = m[2*n]
			}
			next := to
			if next <= pos {
				next = pos + 1
			}
			for next < len(line) && !utf8.RuneStart(line[next]) {
				next++
			}
			pos = next
			if p.label == "e-mail address" && noReply(line[m[0]:m[1]]) {
				continue
			}
			if p.ctx != nil && !near(line, m[:2], p.ctx) {
				continue
			}
			add(from, to, p.label)
		}
	}
	if !allowed["labelled secret"] && !storeOverrides["labelled secret"] {
		for _, s := range labelledSecrets(line) {
			add(s[0], s[1], "labelled secret")
		}
	}
	if !allowed["street address"] && !storeOverrides["street address"] {
		for _, m := range reAddrZH.FindAllStringIndex(line, -1) {
			if strings.HasPrefix(line[m[0]:], "路") && m[0] > 0 {
				before := []rune(line[:m[0]])
				if strings.ContainsRune(notRoad, before[len(before)-1]) {
					continue
				}
			}
			add(m[0], m[1], "street address")
		}
	}
	return append(out, storeSpans(line, allowed)...)
}

// labelledSecrets gives the span of each value that follows a secret's label
// and looks like a secret, as labelledSecret reads them.
func labelledSecrets(line string) (out [][2]int) {
	span := func(from int, v string) {
		if i := strings.Index(line[from:], v); i >= 0 && v != "" {
			out = append(out, [2]int{from + i, from + i + len(v)})
		}
	}
	for _, m := range reLabelEN.FindAllStringSubmatchIndex(line, -1) {
		label := strings.ToLower(line[m[4]:m[5]])
		v, rest, ended := valueAfter(line[m[1]:])
		if v == "" || notSecret[strings.ToLower(v)] {
			continue
		}
		if strings.HasPrefix(label, "pin") {
			if reDigits.MatchString(v) {
				span(m[1], v)
			}
			continue
		}
		if !hasDigit(v) || len(v) < 4 {
			continue
		}
		if r := strings.TrimLeft(rest, " \t"); !ended && r != "" && len(rest) > len(r) && isASCIILetter(r[0]) {
			continue // a word follows: prose, not a value
		}
		span(m[1], v)
	}
	for _, m := range reLabelZH.FindAllStringIndex(line, -1) {
		v, _, _ := valueAfter(line[m[1]:])
		if len(v) >= 4 && asciiPrintable(v) && hasDigit(v) && !notSecret[strings.ToLower(v)] {
			span(m[1], v)
		}
	}
	return out
}

// scanText lists every place where a text meets the refusal patterns, in the
// text's order. A private key block is reported line by line, each
// whole line, through its END line or the text's end.
func scanText(text string, allowed map[string]bool) []hit {
	var out []hit
	inKey := false
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSuffix(line, "\r") // a line's ending; any other carriage return is a character of the line
		chars := func(b int) int { return utf8.RuneCountInString(line[:b]) }
		spans := lineSpans(line, allowed)
		for _, s := range spans {
			if s.label == "private key block" {
				inKey = true
			}
		}
		if inKey {
			if line != "" {
				out = append(out, hit{line: i + 1, start: 0, end: chars(len(line)), label: "private key block"})
			}
			if strings.Contains(line, "END") && strings.Contains(line, "PRIVATE KEY") {
				inKey = false
			}
			continue
		}
		sort.SliceStable(spans, func(a, b int) bool {
			if spans[a].start != spans[b].start {
				return spans[a].start < spans[b].start
			}
			return spans[a].label < spans[b].label
		})
		for _, s := range spans {
			out = append(out, hit{line: i + 1, start: chars(s.start), end: chars(s.end), label: s.label})
		}
	}
	return out
}
