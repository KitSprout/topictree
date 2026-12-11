package main

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

// The pieces of the pull-request hosts: which remotes are GitHub's,
// a remote's URL as a message shows it, the lines GitLab would act on, the
// user's extra options, and the word a line takes in a gitlab store.

func TestGithubRepo(t *testing.T) {
	for _, c := range []struct{ url, repo string }{
		{"https://github.com/example/store.git", "example/store"},
		{"https://github.com/example/store", "example/store"},
		{"https://github.com/example/store/", "example/store"},
		{"https://GitHub.com/example/store.git", "example/store"},
		{"HTTPS://github.com/example/store.git", "example/store"},
		{"https://someone@github.com/example/store.git", ""}, // a user or a token in the URL: not taken
		{"https://someone:a-token@github.com/example/store.git", ""},
		{"git@github.com:example/store.git", "example/store"},
		{"git@GitHub.com:example/store", "example/store"},
		{"ssh://git@github.com/example/store.git", "example/store"},
		{"ssh://git@ssh.github.com:443/example/store.git", "example/store"},
		{"http://gitlab.example.com:8929/owner/store.git", ""},
		{"https://gitlab.com/group/sub/store.git", ""},
		{"https://github.example.com/example/store.git", ""}, // a GitHub Enterprise host is not github.com
		{"https://github.com.example.org/example/store.git", ""},
		{"https://example.org/github.com/example/store.git", ""},
		{"https://github.com/example/store/extra", ""},
		{"../remote.git", ""},
		{"", ""},
	} {
		if got := githubRepo(c.url); got != c.repo {
			t.Errorf("githubRepo(%q) = %q; want %q", c.url, got, c.repo)
		}
	}
}

func TestGithubHost(t *testing.T) {
	for _, c := range []struct {
		url string
		on  bool
	}{
		{"https://github.com/example/store.git", true},
		{"https://someone:a-token@GitHub.com/example/store.git", true},
		{"http://github.com/example/store", true},
		{"git@github.com:example/store.git", true},
		{"ssh://git@ssh.github.com:443/example/store.git", true},
		{"https://github.com/a/b/c", true},
		{"https://github.com", true},
		{"http://gitlab.example.com:8929/owner/store.git", false},
		{"https://github.example.com/example/store.git", false},
		{"https://github.com.example.org/example/store.git", false},
		{"https://example.org/github.com/example/store.git", false},
		{"https://someone@example.org/x@github.com/y", false},
		{"../remote.git", false},
		{"", false},
	} {
		if got := githubHost(c.url); got != c.on {
			t.Errorf("githubHost(%q) = %v; want %v", c.url, got, c.on)
		}
	}
}

func TestPlainURL(t *testing.T) {
	for _, c := range []struct{ url, shown string }{
		{"http://oauth2:a-token@gitlab.example.com:8929/owner/store.git", "http://gitlab.example.com:8929/owner/store.git"},
		{"https://someone@GitHub.com/example/store.git", "https://GitHub.com/example/store.git"},
		{"HTTPS://a:b@host/x", "HTTPS://host/x"},
		{"https://gitlab.com/group/store.git", "https://gitlab.com/group/store.git"},
		{"https://host/path@with/an-at", "https://host/path@with/an-at"},
		{"git@github.com:example/store.git", "git@github.com:example/store.git"}, // the ssh user is no secret
		{"ssh://git@host/x.git", "ssh://git@host/x.git"},
		{"../remote.git", "../remote.git"},
	} {
		if got := plainURL(c.url); got != c.shown {
			t.Errorf("plainURL(%q) = %q; want %q", c.url, got, c.shown)
		}
	}
}

func TestQuickAction(t *testing.T) {
	for _, c := range []struct {
		line string
		word string // the slash word GitLab would act on, "" for none
	}{
		{"/merge", "/merge"},
		{"/target_branch main", "/target_branch"},
		{"  /close", "/close"},
		{"\t/label ~bug", "/label"},
		{"/Draft", "/Draft"},
		{"/boot/pool is retired.", ""},
		{"/ a lone slash", ""},
		{"1/2 of the drives stay.", ""},
		{"see /merge below", ""},
		{"//merge", ""},
		{"/merge-it", ""}, // a dash is no part of a quick action's word
		{"", ""},
	} {
		got := ""
		if m := reQuickAction.FindStringSubmatch(c.line); m != nil {
			got = m[1]
		}
		if got != c.word {
			t.Errorf("a quick action in %q: %q; want %q", c.line, got, c.word)
		}
	}
}

func TestGlabCreateOptions(t *testing.T) {
	for _, c := range []struct {
		value string
		words []string
	}{
		{"", nil},
		{"   ", nil},
		{"--allow-write", []string{"--allow-write"}},
		{" --allow-write\t--label  topictree\n", []string{"--allow-write", "--label", "topictree"}},
		{`--label "two words"`, []string{"--label", `"two`, `words"`}}, // no quoting: split at blanks
	} {
		t.Setenv("TOPICTREE_GLAB_CREATE", c.value)
		if got := glabCreateOptions(); len(got) != len(c.words) || (len(got) > 0 && !reflect.DeepEqual(got, c.words)) {
			t.Errorf("glabCreateOptions with %q = %q; want %q", c.value, got, c.words)
		}
	}
}

func TestHostWords(t *testing.T) {
	defer func() { hostWords.known, hostWords.gitlab = false, false }()
	line := "Open the pull request for the pull-request branch %s."
	hostWords.known, hostWords.gitlab = true, false
	if got := hw(line); got != line {
		t.Errorf("in a github store hw gave %q", got)
	}
	hostWords.gitlab = true
	if got, want := hw(line), "Open the merge request for the merge-request branch %s."; got != want {
		t.Errorf("in a gitlab store hw gave %q; want %q", got, want)
	}
}

func TestGlabDropped(t *testing.T) {
	t.Setenv("TOPICTREE_GLAB", selfPath()) // an absolute path of a program that is there
	t.Setenv("TOPICTREE_GLAB_CONFIG", "/somewhere/glab")
	for _, kv := range []string{"GITLAB_REPO=someone/else", "GITLAB_GROUP=g", "GITLAB_HEAD_REPO=someone/fork", "GLAB_REMOTE_ALIAS=upstream", "GITLAB_HOST=h.example", "GITLAB_TOKEN=t", "GIT_DIR=/elsewhere"} {
		k, v, _ := cutOnce(kv, "=")
		t.Setenv(k, v)
	}
	_, env := glabCommand()
	has := map[string]bool{}
	for _, e := range env {
		has[e] = true
	}
	for _, e := range []string{"GITLAB_HOST=h.example", "GITLAB_TOKEN=t", "GLAB_NO_PROMPT=1", "NO_COLOR=1", "GLAB_PAGER=cat", "GLAB_CHECK_UPDATE=false", "GLAB_CONFIG_DIR=/somewhere/glab"} {
		if !has[e] {
			t.Errorf("the CLI's environment lacks %s", e)
		}
	}
	for _, e := range []string{"GITLAB_REPO=someone/else", "GITLAB_GROUP=g", "GITLAB_HEAD_REPO=someone/fork", "GLAB_REMOTE_ALIAS=upstream", "GIT_DIR=/elsewhere"} {
		if has[e] {
			t.Errorf("the CLI's environment holds %s", e)
		}
	}
}

// gh and glab run git themselves: each gets core.fsmonitor off through the
// environment, once, and no other GIT_CONFIG_* variable.
func TestHostToolEnvFsmonitorOff(t *testing.T) {
	t.Setenv("TOPICTREE_GH", selfPath())
	t.Setenv("TOPICTREE_GLAB", selfPath())
	t.Setenv("GIT_CONFIG_COUNT", "5")
	t.Setenv("GIT_CONFIG_KEY_0", "core.pager")
	t.Setenv("GIT_CONFIG_GLOBAL", "/elsewhere")
	for name, f := range map[string]func() (string, []string){"gh": ghCommand, "glab": glabCommand} {
		_, env := f()
		var got []string
		for _, e := range env {
			if strings.HasPrefix(e, "GIT_CONFIG") {
				got = append(got, e)
			}
		}
		want := []string{"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=core.fsmonitor", "GIT_CONFIG_VALUE_0=false"}
		if !slices.Equal(got, want) {
			t.Errorf("%s: GIT_CONFIG entries %q; want %q", name, got, want)
		}
	}
}

// cutOnce is strings.Cut, kept apart so that this file needs no more imports.
func cutOnce(s, sep string) (string, string, bool) {
	for i := 0; i+len(sep) <= len(s); i++ {
		if s[i:i+len(sep)] == sep {
			return s[:i], s[i+len(sep):], true
		}
	}
	return s, "", false
}

func TestGhNoteWanted(t *testing.T) {
	for _, c := range []struct {
		kind    string
		written bool
		url     string
		want    bool
	}{
		{"github", false, "/srv/repo.git", false},
		{"github", false, "git@github.com:o/r.git", true},
		{"github", true, "/srv/repo.git", true},
		{"gitlab", false, "git@github.com:o/r.git", false},
	} {
		if got := ghNoteWanted(c.kind, c.written, c.url); got != c.want {
			t.Errorf("ghNoteWanted(%q, %v, %q) = %v, want %v", c.kind, c.written, c.url, got, c.want)
		}
	}
}

// The pr settings are read from the config file's [pr] section.
func TestPrKeysFromSection(t *testing.T) {
	isolateConfig(t)
	t.Setenv("TOPICTREE_GLAB_CREATE", "")
	writeConfig(t, "[pr]\nglab_create = --draft --fill\n")
	if got := glabCreateOptions(); strings.Join(got, "|") != "--draft|--fill" {
		t.Errorf("glabCreateArgs = %v", got)
	}
}
