package main

import (
	"strings"
	"testing"
)

const decID = "20261112-150000-nas-0a0b"

// A decision whose Words hold a phone number next to its context word.
func decisionWith(allow, stmt, said string) string {
	extra := "topic: storage\n"
	if allow != "" {
		extra += "allow: [" + allow + "]\n"
	}
	return recText(decID, "decision", extra, stmt+"\n\n## Words\n\n"+said+"\n\n## Premises\n\nnone\n\n## Overrides\n\nnothing\n")
}

// The kinds a decision's allow: names pass in its Words and nowhere else.
func TestAllowPassesOnlyInWords(t *testing.T) {
	s := settings3(t)
	s.Refuse["personal_data"] = true // a store that refuses personal data
	p := recPath(decID)
	said := "「小明的手機 0912345678 要記下來」"
	if err := ruleBreak(p, decisionWith("", "Keep the number.", said), s); err == nil {
		t.Error("without allow: a mobile number in Words passed")
	}
	if err := ruleBreak(p, decisionWith("mobile number", "Keep the number.", said), s); err != nil {
		t.Errorf("allow: mobile number, the number in Words: %v", err)
	}
	if err := ruleBreak(p, decisionWith("mobile number", "Call 手機 0912345678 first.", said), s); err == nil {
		t.Error("allow: the same kind in the statement passed")
	}
	if err := ruleBreak(p, decisionWith("mobile number", "Keep it.", said+"\n「寄到 someone@example.com」"), s); err == nil {
		t.Error("allow: mobile number let an e-mail address through in Words")
	}
	premises := strings.Replace(decisionWith("mobile number", "Keep it.", said), "none", "手機 0912345678", 1)
	if err := ruleBreak(p, premises, s); err == nil {
		t.Error("allow: the kind in Premises passed")
	}
	// A note's allow: is no key of a note, and lets nothing through.
	note := recText(decID, "note", "topic: storage\nallow: [mobile number]\n", "手機 0912345678")
	if err := ruleBreak(p, note, s); err == nil {
		t.Error("allow: on a note let a number through")
	}
}

// What the store's settings turn off is not refused (refuse); the e-mail
// pattern does not apply to owners and author.email in topictree.yaml.
func TestRefuseSettings(t *testing.T) {
	p := recPath(decID)
	phone := recText(decID, "note", "topic: storage\n", "手機 0912345678")
	token := recText(decID, "note", "topic: storage\n", "ghp_ABCDEFGHIJKLMNOPQRSTUV0123")
	s := settings3(t)
	if ruleBreak(p, phone, s) != nil || ruleBreak(p, token, s) == nil {
		t.Fatal("by default keys are refused and personal data passes")
	}
	s.Refuse["personal_data"] = true
	if ruleBreak(p, phone, s) == nil {
		t.Error("personal_data: true let a phone number through")
	}
	s.Refuse["personal_data"] = false
	if err := ruleBreak(p, phone, s); err != nil {
		t.Errorf("personal_data: false: %v", err)
	}
	if ruleBreak(p, token, s) == nil {
		t.Error("personal_data: false let a token through")
	}
	s.Refuse["personal_data"], s.Refuse["secrets"] = true, false
	if ruleBreak(p, phone, s) == nil {
		t.Error("secrets: false let a phone number through")
	}
	if err := ruleBreak(p, token, s); err != nil {
		t.Errorf("secrets: false: %v", err)
	}
	s = settings3(t)
	s.Refuse["personal_data"] = true // personal data is refused only where a store turns it on
	yaml := "owners:\n  - owner@example.com\nformat: 3\nauthor:\n  name: TopicTree\n  email: bot@example.com\n" + folders3
	if err := ruleBreak(settingsFile, yaml, s); err != nil {
		t.Errorf("the addresses of owners and author.email: %v", err)
	}
	if err := ruleBreak(settingsFile, yaml+"# write to someone@example.com\n", s); err == nil {
		t.Error("an e-mail address elsewhere in topictree.yaml passed")
	}
}

func TestContextWords(t *testing.T) {
	for line, want := range map[string]string{
		"UPS 序號 0912345678":                 "",
		"手機 0912345678":                     "mobile number",
		"0912345678（手機）":                    "mobile number",
		"telephone number: 0912 345 678":    "mobile number",
		"S/N A123456789":                    "",
		"身分證字號 A123456789":                  "national ID number",
		"料號 04-1234-5678":                   "",
		"電話 04-1234-5678":                   "landline number",
		"(02)2345-6789":                     "landline number",
		"+886 912 345 678":                  "international phone number",
		"序號 0912345678，手機 0987654321":       "mobile number",
		"the 密碼 field is empty":             "",
		"門鎖密碼改成 4821":                       "labelled secret",
		"the token is set to abcd12345":     "labelled secret",
		"password set to expire in 90 days": "",
	} {
		if got := lineKind(line, nil); got != want {
			t.Errorf("%q: got %q, want %q", line, got, want)
		}
	}
}

// The commit message of a decision with allow: leaves the allowed line out:
// messages carry no allow:, and every machine checks them.
func TestAllowedLineLeftOutOfMessage(t *testing.T) {
	body := "Keep Xiaoming's number.\n\n## Words\n\n「小明的手機 0912345678 要記下來」\n\n## Premises\n\nnone\n\n## Overrides\n\nnothing"
	base := map[string]string{}
	for k, v := range smallStore {
		base[k] = v
	}
	base[settingsFile] += "refuse:\n  personal_data: true\n" // personal data is refused only where a store turns it on
	sto := storeOf(t, base, map[string][3]string{decID: {"decision", "topic: storage\nallow: [mobile number]\n", body}})
	if len(sto.Problems) != 0 {
		t.Fatalf("the store has problems: %v", sto.Problems)
	}
	msg := messageOf(sto, decID)
	if strings.Contains(msg, "0912345678") || !strings.Contains(msg, "(a line of the user's words left out here") {
		t.Errorf("message:\n%s", msg)
	}
	if n, kind := secretLine(msg); n > 0 {
		t.Errorf("the message fails the message check at line %d (%s)", n, kind)
	}
	if !strings.Contains(msg, "Keep Xiaoming's number.") || !strings.Contains(msg, "## Premises") {
		t.Errorf("the rest of the body is missing:\n%s", msg)
	}
}

// --allow's kinds are written as topictree reports them, each once.
func TestAllowKindsCanonical(t *testing.T) {
	if got := strings.Join(allowKinds("Mobile Number, e-mail address, mobile number"), "|"); got != "mobile number|e-mail address" {
		t.Errorf("got %q", got)
	}
}

// secretLine returns the first line (1-based) and the kind of anything that
// looks like a key, password or personal contact detail; 0 when nothing does.
// It never returns the matched text.
func secretLine(text string) (int, string) {
	for i, line := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		if k := lineKind(line, nil); k != "" {
			return i + 1, k
		}
	}
	return 0, ""
}
