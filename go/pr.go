package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"topictree/internal/atomicfile"
	"topictree/internal/gitrun"
	"topictree/internal/userconf"
)

// topictree pr create | list | view: requests into the configured branch,
// always on the folder's own repository: pull requests through GitHub's gh, or
// merge requests through glab or a glab-compatible CLI in a store whose host
// setting is gitlab. topictree never merges a request: the user does.

// cliLimit is how long topictree waits for the host's CLI: pr create runs it
// under the store folder's lock, so a CLI that cannot reach its host must not hold
// every other write.
const cliLimit = 120 * time.Second

// ghCommand finds gh and the environment to run it with. Where gh is, and its
// config folder, come from TOPICTREE_GH and TOPICTREE_GH_CONFIG, else gh and
// gh_config in the [pr] section of TopicTree's config file, which the user sets, else gh on
// the PATH: no topictree option chooses the program topictree runs.
func ghCommand() (string, []string) {
	p, from := userconf.Value("TOPICTREE_GH", "pr", "gh")
	if p != "" {
		if fi, err := os.Stat(p); err != nil || fi.IsDir() || !filepath.IsAbs(p) {
			die("%s (%s) is not the absolute path of a program; the user sets TOPICTREE_GH in the shell, or [pr] gh in TopicTree's config file", from, p)
		}
	} else {
		lp, err := exec.LookPath("gh")
		if err != nil {
			die("topictree pr needs GitHub's gh command, which is not on the PATH; the user can put it there, or set TOPICTREE_GH to its path (and TOPICTREE_GH_CONFIG to gh's config folder), or [pr] gh and gh_config in TopicTree's config file (%s)", userconf.Path())
		}
		p = lp
	}
	env := append(hostToolEnv(cleanEnv()), "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "NO_COLOR=1", "GH_PAGER=cat")
	if c := userconf.Get("TOPICTREE_GH_CONFIG", "pr", "gh_config"); c != "" {
		env = append(env, "GH_CONFIG_DIR="+c)
	}
	return p, env
}

// hostSettings are the settings that say which host the store is on: those of
// the folder's configured branch as this store folder holds it, also when the process
// stands in a worktree, whose own branch may say something else; the store folder's
// HEAD where that branch is not there.
func hostSettings() *Settings {
	if st.branch != "" {
		if t, err := treeSource("refs/heads/" + st.branch); err == nil {
			return settingsAt(t)
		}
	}
	return headSettings()
}

// storeHost is the kind of host the store's settings name, and whether
// topictree.yaml writes the key: a store that writes none counts as github.
// An edit that is not checked in does not count.
func storeHost() (kind string, written bool) {
	if h := hostSettings().Host; h != "" {
		return h, true
	}
	return "github", false
}

// plainURL is a remote's URL as a message may show it: an http(s) URL's user
// and password, where a token often stands, are left out.
func plainURL(url string) string {
	return rePlainURL.ReplaceAllString(url, "$1")
}

var rePlainURL = regexp.MustCompile(`^(?i)(https?://)[^/@]*@`)

// hostToolEnv adds to the environment of gh and glab, which run git
// themselves, what keeps a core.fsmonitor program of the store from running.
func hostToolEnv(base []string) []string {
	return append(base, "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=core.fsmonitor", "GIT_CONFIG_VALUE_0=false")
}

// glabDropped are the session's variables that are not passed on to the GitLab
// CLI: each names another project or another remote than the store folder's own, and
// the CLI is named no project. The variables that name a host or hold a login
// pass, as gh's do: credentials stay with the CLI, and by GitLab's
// pages a host that matches no remote is an error, not another project.
var glabDropped = []string{"GITLAB_REPO=", "GITLAB_GROUP=", "GITLAB_HEAD_REPO=", "GLAB_REMOTE_ALIAS="}

// glabCommand finds glab, or the glab-compatible CLI the user set, and the
// environment to run it with, as ghCommand does for gh: TOPICTREE_GLAB and
// TOPICTREE_GLAB_CONFIG, else glab and glab_config in the [pr] section of
// TopicTree's config file, else glab on the PATH.
func glabCommand() (string, []string) {
	p, from := userconf.Value("TOPICTREE_GLAB", "pr", "glab")
	if p != "" {
		if fi, err := os.Stat(p); err != nil || fi.IsDir() || !filepath.IsAbs(p) {
			die("%s (%s) is not the absolute path of a program; the user sets TOPICTREE_GLAB in the shell, or [pr] glab in TopicTree's config file", from, p)
		}
	} else {
		lp, err := exec.LookPath("glab")
		if err != nil {
			die("topictree pr needs glab, or a glab-compatible command, in a store whose host setting is gitlab, and none is on the PATH; the user can put it there, or set TOPICTREE_GLAB to its path (and TOPICTREE_GLAB_CONFIG to its config folder), or [pr] glab and glab_config in TopicTree's config file (%s)", userconf.Path())
		}
		p = lp
	}
	var env []string
next:
	for _, e := range hostToolEnv(cleanEnv()) {
		for _, d := range glabDropped {
			if strings.HasPrefix(e, d) {
				continue next
			}
		}
		env = append(env, e)
	}
	env = append(env, "GLAB_NO_PROMPT=1", "NO_COLOR=1", "GLAB_PAGER=cat", "GLAB_CHECK_UPDATE=false")
	if c := userconf.Get("TOPICTREE_GLAB_CONFIG", "pr", "glab_config"); c != "" {
		env = append(env, "GLAB_CONFIG_DIR="+c)
	}
	return p, env
}

// glabCreateOptions are the extra options for the CLI's mr create that the
// user set in TOPICTREE_GLAB_CREATE or the config file's [pr] glab_create, split at blanks and passed on as they are.
func glabCreateOptions() []string {
	return strings.Fields(userconf.Get("TOPICTREE_GLAB_CREATE", "pr", "glab_create"))
}

// hostTool is the program topictree pr runs for the store's host: gh in a
// GitHub store, glab or a glab-compatible CLI in a store whose host setting
// is gitlab.
type hostTool struct {
	gitlab bool
	repo   string // gh's --repo, github.com/<owner>/<repo>; the GitLab CLI is named none
}

// prTool is the tool for this store. Where the store's host setting and the
// copy's remote disagree, pr stops here and names both; no other command
// looks for it.
func prTool() *hostTool {
	url, _ := git("-C", st.copy, "config", "--get", "remote.origin.url") // as configured, before any insteadOf
	if url == "" {
		die("topictree pr stops: this store folder's remote origin has no URL, so there is no repository to open a request on; topictree init --host %s --remote <url> sets it.", st.host)
	}
	shown := plainURL(url)
	r := githubRepo(url)
	onGH := githubHost(url)
	kind, written := storeHost()
	switch {
	case kind == "github" && r == "" && onGH:
		die("topictree pr stops: this store folder's remote '%s' is on github.com, but not in a form topictree pr takes: https://github.com/<owner>/<repo>, git@github.com:<owner>/<repo> or ssh://git@github.com/<owner>/<repo>, an https URL with no user or token in it.", shown)
	case kind == "github" && r == "" && !written && hostSettings().HostBad:
		die("topictree pr stops: the store's host setting is neither github nor gitlab (topictree check names the value), which counts as github, but this store folder's remote is '%s', which is not on github.com. A store on GitLab writes host: gitlab in topictree.yaml.", shown)
	case kind == "github" && r == "" && !written:
		die("topictree pr stops: the store's host setting is not written, which counts as github, but this store folder's remote is '%s', which is not on github.com. A store on GitLab writes host: gitlab in topictree.yaml; where another machine wrote it already, topictree sync brings it in.", shown)
	case kind == "github" && r == "":
		die("topictree pr stops: the store's host setting is github, but this store folder's remote is '%s', which is not on github.com. A store on GitLab writes host: gitlab in topictree.yaml.", shown)
	case kind == "gitlab" && onGH:
		die("topictree pr stops: the store's host setting is gitlab, but this store folder's remote is '%s', which is on github.com. A store on GitHub writes host: github in topictree.yaml, or leaves the key out.", shown)
	case kind == "gitlab":
		gitlabOneRemote()
		return &hostTool{gitlab: true}
	}
	return &hostTool{repo: "github.com/" + r}
}

// gitlabOneRemote stops pr where the GitLab CLI could take another project
// than the store's: it is named no project and reads the store folder's remotes
// itself, by rules of its own (another remote's name may come first), so the
// copy must leave it one choice. gh is named its repository and needs none of
// this.
func gitlabOneRemote() {
	names, _ := git("-C", st.copy, "remote")
	var others []string
	for _, n := range strings.Fields(names) {
		if n != "origin" {
			others = append(others, n)
		}
	}
	if len(others) > 0 {
		die("topictree pr stops: this store folder has a remote besides origin (%s), and the GitLab CLI reads the project from the store folder's remotes by rules of its own, so the request could land on another project than the store's. Take it out (git -C %s remote remove <name>), or open the request by hand.", strings.Join(others, ", "), shellWords([]string{st.copy}))
	}
	if p, _ := git("-C", st.copy, "config", "--get", "remote.origin.pushurl"); p != "" {
		die("topictree pr stops: this store folder's remote origin has a push URL of its own, so the branch is pushed to one place and the GitLab CLI, which reads the remote's URL, would open the request on another. Take the push URL out (git -C %s config --unset remote.origin.pushurl), or open the request by hand.", shellWords([]string{st.copy}))
	}
}

// reQuickAction is a line GitLab acts on when it stands in a request's
// description: a slash and a word at the line's start.
var reQuickAction = regexp.MustCompile(`^[ \t]*(/[A-Za-z_]+)([ \t]|$)`)

// quickAction stops pr create in a gitlab store before anything is pushed
// where the description holds a line that GitLab would act on (a quick action
// can change the branch a request goes into, or merge it): the request must be
// what topictree says it opened, and only the user merges.
func (h *hostTool) quickAction(body string) {
	if !h.gitlab {
		return
	}
	for i, l := range strings.Split(body, "\n") {
		if m := reQuickAction.FindStringSubmatch(strings.TrimRight(l, "\r")); m != nil {
			die("line %d of the description starts with %s: GitLab acts on a line that starts with a slash and a word as a quick action when the merge request is opened, which can change the branch it goes into or merge it. Put the line another way (text before the slash is enough). Nothing done.", i+1, m[1])
		}
	}
}

// command finds the tool's program, and stops where it is not there.
func (h *hostTool) command() (string, []string) {
	if h.gitlab {
		return glabCommand()
	}
	return ghCommand()
}

// run runs the tool from the folder, where only topictree writes, never from
// a worktree.
func (h *hostTool) run(args ...string) (string, error) {
	return h.call(true, args...)
}

// output is run for what a program reads: the tool's standard output alone,
// without what it says on its standard error.
func (h *hostTool) output(args ...string) (string, error) {
	return h.call(false, args...)
}

func (h *hostTool) call(both bool, args ...string) (string, error) {
	p, env := h.command()
	ctx, cancel := context.WithTimeout(context.Background(), cliLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, p, args...)
	cmd.Env = env
	cmd.Dir = st.copy
	var out []byte
	var err error
	if both {
		out, err = cmd.CombinedOutput()
	} else {
		out, err = cmd.Output()
	}
	if err != nil {
		name := "gh"
		if h.gitlab {
			name = filepath.Base(p)
		}
		what := gitrun.AllLines(string(out)+" "+err.Error(), 400)
		if ctx.Err() == context.DeadlineExceeded {
			what = fmt.Sprintf("no answer within %d seconds (is its host reachable from here?)", int(cliLimit/time.Second))
		}
		return string(out), fmt.Errorf("%s %s: %s", name, args[0]+" "+args[1], what)
	}
	return string(out), nil
}

// list lists the open requests into a branch.
func (h *hostTool) list(branch string) (string, error) {
	if h.gitlab {
		return h.run("mr", "list", "--target-branch", branch)
	}
	return h.run("pr", "list", "--repo", h.repo, "--base", branch)
}

// create opens a request of head into base, its description read from a file.
// The branch is pushed before this is called, so the GitLab CLI is not asked
// to push; only options that glab and a glab-compatible CLI both take are
// passed. The user's own extra options come first and topictree's
// after them, so that a branch, a title or a description repeated there does
// not replace topictree's; the title goes in one word with its option, so
// that a title that starts with a dash is not read as an option.
func (h *hostTool) create(base, head, title, file string) (string, error) {
	if h.gitlab {
		args := append([]string{"mr", "create"}, glabCreateOptions()...)
		return h.run(append(args, "--source-branch", head, "--target-branch", base, "--title="+title, "--description-file", file, "--yes")...)
	}
	return h.run("pr", "create", "--repo", h.repo, "--base", base, "--head", head, "--title", title, "--body-file", file)
}

// view gives the tool's own text for a request.
func (h *hostTool) view(n string) (string, error) {
	if h.gitlab {
		return h.run("mr", "view", n)
	}
	return h.run("pr", "view", n, "--repo", h.repo)
}

// into is the branch a request goes into, as the tool says: gh's
// baseRefName, the GitLab API's target_branch in the CLI's JSON. It is ""
// when the tool does not say.
func (h *hostTool) into(n string) string {
	if h.gitlab {
		out, err := h.output("mr", "view", n, "-F", "json")
		if err != nil {
			return ""
		}
		var v struct {
			Target string `json:"target_branch"`
		}
		if json.Unmarshal([]byte(out), &v) != nil {
			return ""
		}
		return strings.TrimSpace(v.Target)
	}
	b, err := h.output("pr", "view", n, "--repo", h.repo, "--json", "baseRefName", "--jq", ".baseRefName")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(b)
}

// headRef is the ref under which the host serves a request's commits.
func (h *hostTool) headRef(n string) string {
	if h.gitlab {
		return "refs/merge-requests/" + n + "/head"
	}
	return "refs/pull/" + n + "/head"
}

// hostWords caches whether the store's host setting is gitlab, for hw.
var hostWords struct{ known, gitlab bool }

// hw gives a line about a request or its branch the word of the store's host:
// in a store whose host setting is gitlab it says "merge request" where a
// GitHub store's line says "pull request". Only the line's own text is
// changed, never what is put into it.
func hw(format string) string {
	if !hostWords.known {
		kind, _ := storeHost()
		hostWords.known, hostWords.gitlab = true, kind == "gitlab"
	}
	if !hostWords.gitlab {
		return format
	}
	return strings.NewReplacer("pull request", "merge request", "pull-request", "merge-request").Replace(format)
}

func sayH(format string, args ...any) { say(hw(format), args...) }

func dieH(format string, args ...any) { die(hw(format), args...) }

func cmdPR(args []string) {
	if len(args) == 0 {
		die("usage: topictree pr create <worktree or topictree/<id>> | list | view <number> | drop topictree/<id>")
	}
	switch args[0] {
	case "create":
		if len(args) != 2 {
			die("usage: topictree pr create <worktree or topictree/<id>>, with the title and description on stdin")
		}
		if strings.HasPrefix(args[1], prPrefix) {
			prCreateBranch(args[1]) // the branch of a pr write
			return
		}
		prCreate(args[1])
	case "drop":
		if len(args) != 2 || !strings.HasPrefix(args[1], prPrefix) {
			die("usage: topictree pr drop topictree/<id>")
		}
		prDrop(args[1])
	case "list":
		if len(args) != 1 {
			die("usage: topictree pr list")
		}
		st.setup()
		out, err := prTool().list(st.branch)
		if err != nil {
			die("%v", err)
		}
		if strings.TrimSpace(out) == "" {
			sayH("No open pull requests into %s.", st.branch)
			return
		}
		fmt.Fprint(std.out, out)
	case "view":
		if len(args) != 2 || !reNumber.MatchString(args[1]) {
			die("usage: topictree pr view <number>")
		}
		// The number as the host writes it: 007 is request 7, also in the
		// ref its commits are fetched from.
		n := strings.TrimLeft(args[1], "0")
		if n == "" {
			die("usage: topictree pr view <number>")
		}
		prView(n)
	default:
		die("usage: topictree pr create <worktree or topictree/<id>> | list | view <number> | drop topictree/<id>")
	}
}

// hasDisclosure: does the description end with the data README's line for
// AI-written contributions?
func hasDisclosure(body string) bool {
	for _, l := range strings.Split(body, "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "🤖 Written by an AI assistant (") || strings.HasPrefix(l, "🤖 Written with an AI assistant (") {
			return true
		}
	}
	return false
}

func prCreate(name string) {
	st.setup()
	st.needHost()
	w := st.resolveWorktree(name)
	if !w.linked {
		die("topictree pr create proposes a worktree's branch; name one (topictree worktree list)")
	}
	branchSettings3(w.branch) // the branch's settings may not stop writing commands
	text := readText(hw("pull request: its title on the first line, then a blank line and its description"))
	title, body, _ := strings.Cut(text, "\n")
	title, body = strings.TrimSpace(title), strings.TrimSpace(body)
	if title == "" {
		dieH("the first line, the pull request's title, is empty. Nothing done.")
	}
	if err := messageCheck(hw("(pull request)"), title+"\n"+body); err != nil {
		die("%v; leave the value out. Nothing done.", err)
	}
	h := prTool()
	h.command() // the tool is found before anything is pushed
	h.quickAction(body)
	if w.branch == "" {
		die("worktree %s is not on a branch", w.name)
	}
	st.lockOrDie()
	st.fetchOrDie()
	w.enter()
	if out, _ := git("status", "--porcelain"); out != "" {
		die("worktree %s has changes not committed; commit them first (topictree git -w %s commit). Nothing done.", w.name, w.name)
	}
	target := st.target()
	tip, _ := git("rev-parse", "refs/heads/"+w.branch)
	if gitOK("merge-base", "--is-ancestor", tip, target) {
		die("nothing to propose: %s holds nothing that %s lacks", w.branch, st.branch)
	}
	base, err := git("merge-base", tip, target)
	if err != nil {
		die("%s and %s have no common history", w.branch, st.branch)
	}
	if err := rangeCheck(base, tip, false); err != nil {
		die("a commit of %s fails TopicTree's checks: %v. Nothing done.", w.branch, err)
	}
	if err := pairCheck(base, tip); err != nil {
		die("%v. Nothing done.", err)
	}
	errs, warns := treeCheck(base, target, tip)
	for _, x := range warns {
		say("warning: %s", x)
	}
	if len(errs) > 0 {
		die("the change fails TopicTree's whole-tree check:\n  %s\nNothing done.", strings.Join(errs, "\n  "))
	}
	if r, err := git("rev-parse", "-q", "--verify", "refs/remotes/origin/"+w.branch); err != nil || r != tip {
		if err := pushOutput("-q", "-u", "origin", "refs/heads/"+w.branch+":refs/heads/"+w.branch); err != nil {
			die("the push of %s was refused: %v. Nothing done.", w.branch, err)
		}
	}
	if named := mergeConfirms(base, tip); len(named) > 0 {
		sayMergeConfirms(named, st.branch)
		body = hw("Merging this pull request confirms these changes, each of which needs the user's confirmation (listed by topictree):\n- ") + strings.Join(named, "\n- ") + "\n\n" + body
	}
	if left := listLeft(warns); len(left) > 0 { // the pages and values the list edit leaves unlisted
		body = hw("Merging this pull request leaves these values unlisted, where the pages hold them as before (its list files' changes):\n- ") + strings.Join(left, "\n- ") + "\n\n" + body
	}
	if !hasDisclosure(body) {
		say("note: the description has no disclosure line; an assistant ends it with one line, 🤖 Written by an AI assistant (Name). or 🤖 Written with an AI assistant (Name)., with Name replaced by the assistant product's own name, such as Claude Code.")
	}
	f := gitPath("topictree-pr-body")
	if err := atomicfile.Write(f, []byte(body+"\n"), 0o644); err != nil {
		die("cannot write the description: %v", err)
	}
	defer os.Remove(f)
	out, err := h.create(st.branch, w.branch, title, f)
	if err != nil {
		die("%v. The branch is pushed; nothing else was done.", err)
	}
	say("%s", strings.TrimSpace(out))
	// A merge commit on both hosts: each commit stays, and "merged" can
	// be told by ancestry.
	sayH("Opened a pull request of %s into %s. The user reviews and merges it with a merge commit; topictree never merges. After the merge: topictree worktree remove %s.", w.branch, st.branch, w.name)
}

// prView shows a pull request, then topictree's checks of its branch: an
// advisory verdict for the user before the merge.
func prView(n string) {
	st.setup()
	h := prTool()
	out, err := h.view(n)
	if err != nil {
		die("%v", err)
	}
	fmt.Fprint(std.out, strings.TrimRight(out, "\n")+"\n")
	// The branch the request goes into, as the tool says; the configured branch
	// when it does not say, and then the verdict below says so.
	into := st.branch
	if b := h.into(n); b != "" && validRev(b) {
		into = b
	} else {
		sayH("\nnote: the host's command did not say which branch this pull request goes into; the checks below take it to be %s, the branch this machine writes to.", st.branch)
	}
	st.lockOrDie()
	// The configured branch as this store folder last saw it, read before the fetch
	// moves it: a pull request that carries history a rewrite took out of the
	// branch is found against it. A rewrite stops writes (topictree sync says
	// what to do), but not this advisory verdict.
	seen := st.baseOr("")
	st.rewritten = false
	if !st.fetchAll() {
		if !st.rewritten {
			die("%s. Nothing done.", st.pend)
		}
		say("note: %s was rewritten on the remote since this store folder last saw it; topictree sync says what to do before the next write.", st.branch)
	}
	ref := "refs/topictree/pr-" + n
	if _, err := gitNet("fetch", "-q", "--no-tags", "origin", "+"+h.headRef(n)+":"+ref); err != nil {
		if h.gitlab && strings.Contains(err.Error(), "couldn't find remote ref") {
			say("\ntopictree's checks: not run, the merge request's commits cannot be fetched (%v). The remote holds no such ref: there is no request of that number, or GitLab has deleted the ref, which its documentation says it does 14 days after a merge request is merged or closed.", err)
			return
		}
		sayH("\ntopictree's checks: not run, the pull request's commits cannot be fetched (%v).", err)
		return
	}
	defer func() { _, _ = git("update-ref", "-d", ref) }()
	tip, _ := git("rev-parse", ref)
	target := "refs/remotes/origin/" + into
	if !gitOK("rev-parse", "-q", "--verify", target) {
		sayH("\ntopictree's checks: not run, the branch the pull request goes into (%s) is not on the remote.", into)
		return
	}
	if into != st.branch {
		sayH("\nnote: this pull request goes into %s, not %s, the branch this machine writes to.", into, st.branch)
	}
	base, err := git("merge-base", tip, target)
	if err != nil {
		say("\ntopictree's checks (advisory): FAIL: the branch has no history in common with %s.", into)
		return
	}
	var problems []string
	if into == st.branch {
		if err := removedHistory(seen, tip, target); err != nil {
			problems = append(problems, err.Error())
		}
	}
	if err := rangeCheck(base, tip, false); err != nil {
		problems = append(problems, err.Error())
	}
	if err := pairCheck(base, tip); err != nil {
		problems = append(problems, err.Error())
	}
	errs, warns := treeCheck(base, target, tip)
	problems = append(problems, errs...)
	n2, _ := git("rev-list", "--count", base+".."+tip)
	if named := mergeConfirms(base, tip); len(named) > 0 {
		say("")
		sayMergeConfirms(named, into)
	}
	if len(problems) == 0 {
		say("\ntopictree's checks (advisory, for the user before the merge): pass. %s commit(s) checked against %s.", n2, into)
	} else {
		say("\ntopictree's checks (advisory, for the user before the merge): FAIL\n  %s", strings.Join(problems, "\n  "))
	}
	for _, x := range warns {
		say("  warning: %s", x)
	}
}
