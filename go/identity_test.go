package main

import (
	"fmt"
	"os"
	"path/filepath"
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
	if _, err := userconf.Update(func(f *userconf.File) error { f.Set("identity", nameKey(d), "claude-mac"); return nil }); err != nil {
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

// identityFile is a config model holding one [identity] line.
func identityFile(key, name string) *userconf.File {
	f, _ := userconf.Parse("")
	f.Set("identity", key, name)
	return f
}

func readConfig(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(userconf.Path())
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func writeConfig(t *testing.T, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(userconf.Path()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(userconf.Path(), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Saving a name in an old file converts it, keeps a backup and writes the
// folder under [identity] with no commit_name: line left.
func TestIdentityWritesSection(t *testing.T) {
	isolateConfig(t)
	d := realFolder(t.TempDir())
	writeConfig(t, "commit_name:"+d+"=old\n")
	old, same, backup, err := saveIdentity(d, "new")
	if err != nil || same || old != "old" || backup == "" {
		t.Fatalf("saveIdentity: %q %v %q %v", old, same, backup, err)
	}
	got := readConfig(t)
	if !strings.Contains(got, "[identity]\n"+d+" = new\n") || strings.Contains(got, "commit_name:") {
		t.Errorf("config:\n%s", got)
	}
	if b, err := os.ReadFile(backup); err != nil || string(b) != "commit_name:"+d+"=old\n" {
		t.Errorf("backup %q: %q %v", backup, b, err)
	}
	// again with the same name: nothing written, no second backup
	if _, same, backup, err := saveIdentity(d, "new"); err != nil || !same || backup != "" {
		t.Errorf("same: %v %q %v", same, backup, err)
	}
}

// --remove drops every spelling of the folder.
func TestIdentityRemoveEverySpelling(t *testing.T) {
	isolateConfig(t)
	r := realFolder(t.TempDir())
	dir := filepath.Join(r, "claude")
	_ = os.Mkdir(dir, 0o755)
	other := r + string(filepath.Separator) + "." + string(filepath.Separator) + "claude"
	writeConfig(t, "[identity]\n"+dir+" = a\n"+other+" = b\n/x/other = c\n")
	old, _, err := removeIdentity(dir)
	if err != nil || old != "a" {
		t.Fatalf("removeIdentity: %q %v", old, err)
	}
	got := readConfig(t)
	if strings.Contains(got, dir+" =") || strings.Contains(got, other+" =") || !strings.Contains(got, "/x/other = c") {
		t.Errorf("config:\n%s", got)
	}
}
