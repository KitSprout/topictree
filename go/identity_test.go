package main

import (
	"fmt"
	"strings"
	"testing"
	"topictree/internal/userconf"
)

// clearAgentRun leaves a test outside every agent run: no agent's shell, no
// job, no command run for one.
func clearAgentRun(t *testing.T) {
	t.Helper()
	for _, v := range append([]string{"TOPICTREE_JOB", commandByVar}, agentVars...) {
		t.Setenv(v, "")
	}
}

// An assistant's worktree commit carries the config folder's name, or
// assistant-<host> where it has none, at the domain kept for assistants;
// outside an agent run there is none.
func TestAssistantIdentity(t *testing.T) {
	isolateConfig(t)
	clearAgentRun(t)
	d := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", d)
	prev := st.host
	st.host = "nas"
	defer func() { st.host = prev }()

	if n, m, ok := assistantIdentity(); ok || n != "" || m != "" {
		t.Errorf("outside an agent run: %q %q %v", n, m, ok)
	}
	if env := assistantEnv(); env != nil {
		t.Errorf("outside an agent run, no environment: %v", env)
	}

	t.Setenv("CLAUDECODE", "1")
	if n, m, ok := assistantIdentity(); !ok || n != "assistant-nas" || m != "assistant-nas@assistant.topictree.invalid" {
		t.Errorf("a config folder without a name: %q %q %v", n, m, ok)
	}
	if _, _, err := userconf.Save(nameKey(d), "claude-mac"); err != nil {
		t.Fatal(err)
	}
	if n, m, ok := assistantIdentity(); !ok || n != "claude-mac" || m != "claude-mac@assistant.topictree.invalid" {
		t.Errorf("a named config folder: %q %q %v", n, m, ok)
	}
	got := strings.Join(assistantEnv(), "\n")
	want := strings.Join([]string{"GIT_AUTHOR_NAME=claude-mac", "GIT_AUTHOR_EMAIL=claude-mac@assistant.topictree.invalid",
		"GIT_COMMITTER_NAME=claude-mac", "GIT_COMMITTER_EMAIL=claude-mac@assistant.topictree.invalid",
		"GIT_CONFIG_COUNT=2", "GIT_CONFIG_KEY_0=user.name", "GIT_CONFIG_VALUE_0=claude-mac",
		"GIT_CONFIG_KEY_1=user.email", "GIT_CONFIG_VALUE_1=claude-mac@assistant.topictree.invalid",
		// a caller's own-commit and confirmed variables are emptied: an
		// assistant's commit never reads as TopicTree's own, nor as confirmed
		ownCommitVar + "=", confirmedVar + "="}, "\n")
	if got != want {
		t.Errorf("assistantEnv:\n%s\nwant\n%s", got, want)
	}

	// a job, or a command run for an agent, is an agent run too; the config
	// folder's name is a Claude Code session's alone
	clearAgentRun(t)
	t.Setenv("TOPICTREE_JOB", "nightly")
	if n, m, ok := assistantIdentity(); !ok || n != "assistant-nas" || m != "assistant-nas@assistant.topictree.invalid" {
		t.Errorf("a job: %q %q %v", n, m, ok)
	}
	clearAgentRun(t)
	t.Setenv(commandByVar, "agent")
	if _, _, ok := assistantIdentity(); !ok {
		t.Error("a command run for an agent")
	}
	// a host name that is no usable one (a hand-edited topictree.host) is
	// left out, so git never mangles the name
	for _, h := range []string{"", "my host", "a<b>", "Upper", "x\ny"} {
		st.host = h
		if n, m, _ := assistantIdentity(); n != "assistant" || m != "assistant@assistant.topictree.invalid" {
			t.Errorf("host %q: %q %q", h, n, m)
		}
	}
}

// The assistants' domain is never an owner's nor TopicTree's own, whatever a
// store's settings name.
func TestAssistantDomainReserved(t *testing.T) {
	const mail = "claude-mac@assistant.topictree.invalid"
	s := &Settings{Owners: []string{"owner@example.com", mail}, AuthorMail: mail}
	if inOwners(mail, []*Settings{s}) || inOwners("Claude-Mac@Assistant.TopicTree.invalid", []*Settings{s}) {
		t.Error("inOwners accepted the assistants' domain")
	}
	if !inOwners("owner@example.com", []*Settings{s}) {
		t.Error("an owner beside it is still one")
	}
	if ownIdentity(mail, s) || ownIdentity("x@ASSISTANT.topictree.invalid", nil) {
		t.Error("ownIdentity accepted the assistants' domain")
	}
	if !ownIdentity("claude-mac@topictree.invalid", nil) {
		t.Error("TopicTree's own domain is still its own")
	}
}

// A store's settings cannot name an assistant's e-mail as an owner or as
// TopicTree's author: check reports it, and the entry is not used.
func TestAssistantMailInSettings(t *testing.T) {
	s := load(t, "owners:\n  - owner@example.com\n  - claude-mac@assistant.topictree.invalid\nformat: 3\n")
	if got := fmt.Sprint(found(s.Problems)); got != "[3 assistant-mail]" {
		t.Errorf("owners: %s", got)
	}
	if fmt.Sprint(s.Owners) != "[owner@example.com]" || s.NoOwners {
		t.Errorf("owners counted: %v", s.Owners)
	}
	s = load(t, "owners: [Claude@Assistant.TopicTree.invalid]\nformat: 3\n")
	if got := fmt.Sprint(found(s.Problems)); got != "[1 assistant-mail 1 no-owners]" {
		t.Errorf("the only owner: %s", got)
	}
	s = load(t, head3+"author: {name: Bot, email: bot@assistant.topictree.invalid}\n")
	if got := fmt.Sprint(found(s.Problems)); got != "[4 assistant-mail]" {
		t.Errorf("author.email: %s", got)
	}
	if s.AuthorMail != "" || s.AuthorName != "Bot" {
		t.Errorf("author: %q %q", s.AuthorName, s.AuthorMail)
	}
	for _, p := range s.Problems {
		if strings.Contains(p.Msg+p.Fix, "%!") || !p.Stops {
			t.Errorf("wording or flag: %+v", p)
		}
	}
}
