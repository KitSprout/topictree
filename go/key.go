package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"topictree/internal/atomicfile"
	"topictree/internal/gitrun"
)

// TopicTree's own credential on a machine: an SSH key beside the folder
// (<folder>.key/), outside any repository, added by hand on the data
// repository's GitHub page as a deploy key with write access. Only that
// repository's pushes use it, through the store folder's core.sshCommand, so the
// machine's other logins are not involved.

// githubHostKeys are GitHub's published SSH host keys, as GitHub's
// documentation ("GitHub's SSH key fingerprints") and its meta API gave them on
// 2026-11-12 (the two agreed; SHA256 fingerprints +DiY3wvvV6TuJJhbpZisF/zLDA0zPMSvHdkr4UvCOqU
// Ed25519, p2QAMXNIC1TJYWeIOttrVc98/R1BUFWu3/LiyKgUfQM ECDSA,
// uNiVztksCsDhcc0u9e8BujQXVUpKZIDTMczCvj3tD2s RSA). They are built in, so the
// first connection needs no trust on first use; if GitHub ever changes them,
// pushes fail with a host key error until topictree is updated.
const githubHostKeys = `github.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl
github.com ecdsa-sha2-nistp256 AAAAE2VjZHNhLXNoYTItbmlzdHAyNTYAAAAIbmlzdHAyNTYAAABBBEmKSENjQEezOmxkZMy7opKgwFB9nkt5YRrYMjNuG5N87uRgg6CLrbo5wAdT/y6v0mKV0U2w0WZ2YB/++Tpockg=
github.com ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABgQCj7ndNxQowgcQnjshcLrqPEiiphnt+VTTvDP6mHBL9j1aNUkY4Ue1gvwnGLVlOhGeYrnZaMgRK6+PKCUXaDbC7qtbW8gIkhL7aGCsOr/C56SJMy/BCZfxd1nWzAOxSDPgVsmerOBYfNqltV9/hWCqBywINIR+5dIg6JTJ72pcEpEjcYgXkE2YEFXV1JHnsKgbLWNlhScqb2UmyRkQyytRLtL+38TGxkxCflmO+5Z8CSSNY7GidjMIZ7Q4zMjA2n1nGrlTDkzwDCsw+wqFPGQA179cnfGWOWRVruj16z6XyvxvjJwbz0wQZ75XK5tKSb7FNyeIEs4TT4jk+S4dhPeAUC5y+bDYirYgM4GC7uEnztnZyaVWQ7B381AK4Qdrwt51ZqExKbQpTUNn+EjqoTwvqNj4kqx5QUCI0ThS/YkOxJCXmPUWZbhjpCg56i+2aB6CmK2JGhn57K5mj0MNdBXA4/WnwH6XoPWJzK5Nyu2zB3nAZp+S5hpQs+p1vN1/wsjk=
`

var (
	// The host is GitHub's in any case of its letters. An https URL with a
	// user or a token in it is not taken (githubHost still knows its host).
	reGitHubHTTPS = regexp.MustCompile(`^(?i:https)://(?i:github\.com)/([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+?)(?:\.git)?/?$`)
	reGitHubSCP   = regexp.MustCompile(`^git@(?i:github\.com):([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+?)(?:\.git)?/?$`)
	reGitHubSSH   = regexp.MustCompile(`^ssh://git@(?i:(?:ssh\.)?github\.com)(?::[0-9]+)?/([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+?)(?:\.git)?/?$`)
)

// reGitHubHost is a remote on github.com in any form, also one githubRepo
// does not take (a user or a token in an https URL, more path segments).
var reGitHubHost = regexp.MustCompile(`^(?i)(?:https?://(?:[^/@]*@)?|git@|ssh://(?:[^/@]*@)?)(?:ssh\.)?github\.com(?:[:/]|$)`)

// githubHost says whether a remote URL is on github.com, whatever its form:
// what the store's host setting is compared with.
func githubHost(url string) bool {
	return reGitHubHost.MatchString(strings.TrimSpace(url))
}

// githubRepo gives "owner/repo" for a GitHub remote URL, or "" for any other.
func githubRepo(url string) string {
	for _, re := range []*regexp.Regexp{reGitHubHTTPS, reGitHubSCP, reGitHubSSH} {
		if m := re.FindStringSubmatch(strings.TrimSpace(url)); m != nil {
			return m[1] + "/" + m[2]
		}
	}
	return ""
}

func (s *State) keyDir() string { return s.copy + ".key" }

func (s *State) keyFile() string { return filepath.Join(s.keyDir(), "id_ed25519") }

var statKeyDir = os.Stat

func (s *State) readTextStatusCredential() (string, error) {
	dir := s.keyDir()
	info, err := statKeyDir(dir)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	// Windows can report a nested path as absent when its parent is a file.
	if !info.IsDir() {
		return "", fmt.Errorf("%s is not a directory", dir)
	}
	return s.readStatusCredential()
}

// shQuote quotes a path for the shell that git runs core.sshCommand with.
func shQuote(p string) string {
	return "'" + strings.ReplaceAll(filepath.ToSlash(p), "'", `'\''`) + "'"
}

// sshPath is a path as ssh reads it. A key folder holding % or $ is refused
// (keyDirBad): ssh checks -i's path before it expands %-tokens and ${...}
// variables, so no escaping names the key there.
func sshPath(p string) string { return filepath.ToSlash(p) }

// keyDirBad: a key folder whose path ssh cannot take: a double quote (the
// known-hosts option is double-quoted), %, $, or a line break.
func keyDirBad(dir string) bool { return strings.ContainsAny(dir, "\"%$\n\r") }

// sshCommand is the store folder's core.sshCommand: only the folder's key, only
// GitHub's published host keys, never a prompt, and none of the user's own ssh
// configuration (-F /dev/null), whose IdentityFile lines would be offered too.
// The known-hosts path is double-quoted inside the option, since ssh reads
// that option as a list separated by spaces.
func (s *State) sshCommand() string {
	kh := sshPath(filepath.Join(s.keyDir(), "known_hosts"))
	return "ssh -F /dev/null -i " + shQuote(sshPath(s.keyFile())) + " -o IdentitiesOnly=yes -o " +
		shQuote(`UserKnownHostsFile="`+kh+`"`) + " -o StrictHostKeyChecking=yes -o BatchMode=yes"
}

// setupKey makes the folder's key (or reuses it), checks that GitHub accepts it
// for reading and writing, and only then points the store folder's remote and
// core.sshCommand at it. Until GitHub accepts it, the store folder keeps the
// credential it had: init prints the public key and where to add it, and ends
// with exit 3.
func (s *State) setupKey() {
	what, again := "topictree setup key", "topictree setup key"
	url, _ := git("config", "--get", "remote.origin.url") // as configured, before any insteadOf
	repo := githubRepo(url)
	if repo == "" {
		die("%s sets up a key for a GitHub remote; this store folder's remote is %s. A store on GitLab uses the git login its machine already has. Nothing changed.", what, plainURL(url))
	}
	if keyDirBad(s.keyDir()) {
		die("the key's folder %s holds a character ssh cannot take in a path (a double quote, %%, $, or a line break); move the store folder to a path without one. Nothing changed.", s.keyDir())
	}
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		die("%s needs ssh-keygen (OpenSSH), which is not installed here. Nothing changed.", what)
	}
	if _, err := exec.LookPath("ssh"); err != nil {
		die("%s needs ssh (OpenSSH), which is not installed here. Nothing changed.", what)
	}
	dir := s.keyDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		die("cannot create %s: %v", dir, err)
	}
	_ = os.Chmod(dir, 0o700)
	made := false
	if !exists(s.keyFile()) {
		cmd := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "topictree "+s.host, "-f", s.keyFile())
		if out, err := cmd.CombinedOutput(); err != nil {
			die("ssh-keygen could not make the key: %s", gitrun.AllLines(string(out)+" "+err.Error(), 300))
		}
		made = true
	}
	_ = os.Chmod(s.keyFile(), 0o600)
	if err := atomicfile.Write(filepath.Join(dir, "known_hosts"), []byte(githubHostKeys), 0o644); err != nil {
		die("cannot write %s: %v", filepath.Join(dir, "known_hosts"), err)
	}
	pub, err := os.ReadFile(s.keyFile() + ".pub")
	if err != nil {
		die("cannot read the public key %s.pub: %v", s.keyFile(), err)
	}
	sshURL := "git@github.com:" + repo + ".git"
	cmd := s.sshCommand()
	read := func() error {
		_, errOut, err := gitCmd(gitrun.NetTimeout(), nil, "-c", "core.sshCommand="+cmd, "ls-remote", "-q", sshURL, "refs/heads/"+s.branch)
		if err != nil {
			return fmt.Errorf("%s", gitrun.FirstLine(errOut, err))
		}
		return nil
	}
	if made {
		say("Made the folder's key: %s (private, mode 600; never print or copy it).", s.keyFile())
	} else {
		say("Reusing the folder's key: %s.", s.keyFile())
	}
	if err := read(); err != nil {
		say("GitHub does not accept the key yet (%v).", err)
		say("Add it once, by hand: open https://github.com/%s/settings/keys/new, title it \"topictree %s\", paste this public key, tick \"Allow write access\", and click \"Add key\":", repo, s.host)
		say("%s", strings.TrimSpace(string(pub)))
		say("Then run %s again. Until then this store folder keeps its current credential; nothing else changed.", again)
		panic(exitErr{code: 3, msg: ""})
	}
	// Write access: a dry run that has nothing to update still opens the
	// receive side, which GitHub refuses to a read-only key.
	src := s.remoteRef()
	if !gitOK("rev-parse", "-q", "--verify", src) {
		src = "HEAD"
	}
	if _, errOut, err := gitCmd(gitrun.NetTimeout(), nil, "-c", "core.sshCommand="+cmd, "push", "-q", "--dry-run", sshURL, src+":refs/heads/"+s.branch); err != nil {
		say("GitHub accepts the key for reading but a push with it fails (%s).", gitrun.FirstLine(errOut, err))
		say("If the key was added without write access: on https://github.com/%s/settings/keys delete it and add it again with \"Allow write access\" ticked, then run %s again. This store folder keeps its current credential until then.", repo, again)
		panic(exitErr{code: 3, msg: ""})
	}
	if url != sshURL {
		if _, err := git("remote", "set-url", "origin", sshURL); err != nil {
			die("cannot point the remote at %s: %v", sshURL, err)
		}
	}
	if _, err := git("config", "--local", "core.sshCommand", cmd); err != nil {
		die("cannot set the store folder's core.sshCommand: %v", err)
	}
	// The remote's address changed form; the next fetch reads the same history.
	_ = os.WriteFile(s.tt("last-fetch"), []byte("0\n"), 0o644)
	say("The store folder now pushes with the folder's key only (remote %s).", sshURL)
}
