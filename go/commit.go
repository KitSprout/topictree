package main

import (
	"fmt"
	"os"
	"regexp"
	"strings"
)

// reOwnLine matches a line that reads as one of a message's own lines.
var reOwnLine = regexp.MustCompile(`^(Record|Op|Topic|Session|Job|Todo|Replaces|Amends|Parent|Corrects|Refiles|Written-by):`)

// Commit messages: the title names the operation and its object, the body is
// the record's whole text, and the last paragraph holds the operation's
// target, Record:, Op:, one Topic: line per topic, Session: and Written-by:
// topictree. Reading git log alone then shows what was done, on which topic,
// what it says and why.

const titleMax = 72

// noTrailers: the store's trailers: false leaves out every line TopicTree adds
// at the end of its commit messages, the target lines, Record:, Op:, Topic:,
// Session: and Written-by:.
func noTrailers(s *Settings) bool { return s != nil && s.Trailers == "false" }

// identity is the name and e-mail TopicTree's own commits carry, as author and
// committer: in a Claude Code session, the name its config folder gave
// TopicTree, with <name>@topictree.invalid; else the store's author
// setting, else TopicTree <host> with <host>@topictree.invalid.
// Nothing is read from git's config, so a machine without an identity of its
// own still commits.
func identity(s *Settings) (name, email string) {
	if n := sessionName(); n != "" {
		return n, n + "@topictree.invalid" // a config folder's name wins over author
	}
	name, email = "TopicTree "+st.host, st.host+"@topictree.invalid"
	if s != nil && s.AuthorName != "" {
		name = s.AuthorName
	}
	if s != nil && s.AuthorMail != "" {
		email = s.AuthorMail
	}
	return name, email
}

// identEnv is git's environment for a commit of TopicTree's own: its identity
// as author and committer, and as git's user.name and user.email for that call
// alone, so that a hook it runs reads the same identity from git's config; the
// store folder's own config never holds it.
func identEnv(s *Settings) []string { return authorEnv(identity(s)) }

// authorEnv is git's environment for a commit under this identity: author
// and committer, and git's user.name and user.email for that call alone.
func authorEnv(name, email string) []string {
	return []string{"GIT_AUTHOR_NAME=" + name, "GIT_AUTHOR_EMAIL=" + email,
		"GIT_COMMITTER_NAME=" + name, "GIT_COMMITTER_EMAIL=" + email,
		"GIT_CONFIG_COUNT=2", "GIT_CONFIG_KEY_0=user.name", "GIT_CONFIG_VALUE_0=" + name,
		"GIT_CONFIG_KEY_1=user.email", "GIT_CONFIG_VALUE_1=" + email}
}

// assistantDomain is the domain of an assistant's worktree commits. It is
// never an owner's nor TopicTree's own: inOwners and ownIdentity refuse it,
// and a store's owners or author.email naming it is a problem.
const assistantDomain = "assistant.topictree.invalid"

// atAssistantDomain says whether an e-mail is at assistantDomain.
func atAssistantDomain(mail string) bool {
	return strings.HasSuffix(strings.ToLower(mail), "@"+assistantDomain)
}

// assistantIdentity is the name and e-mail an assistant's worktree commit
// carries, as author and committer: in an agent run, the name the Claude
// config folder gave TopicTree, else assistant-<host>, with
// <name>@assistant.topictree.invalid. ok is false outside an agent run,
// where git's own identity is kept.
func assistantIdentity() (name, email string, ok bool) {
	if !runByAgent() {
		return "", "", false
	}
	name = sessionName()
	if name == "" {
		name = "assistant"
		if hostOK(st.host) { // a hand-edited host name with a space or <> would be mangled by git
			name += "-" + st.host
		}
	}
	return name, name + "@" + assistantDomain, true
}

// assistantEnv is git's environment for an assistant's worktree commit, as
// identEnv is for TopicTree's own, so that a hook reads the same identity.
// The own-commit and confirmed variables a caller may carry are emptied, so
// the commit never reads as TopicTree's own or as confirmed. Outside an
// agent run it is nil: git's own identity is kept.
func assistantEnv() []string {
	name, email, ok := assistantIdentity()
	if !ok {
		return nil
	}
	return append(authorEnv(name, email), ownCommitVar+"=", confirmedVar+"=")
}

// assistantSign is the option an assistant's worktree commit or merge takes
// so that git signs nothing: a signing key, or the committer's identity git
// looks one up by, is the user's, never the assistant's. Outside an agent
// run there is none, and git's own config decides.
func assistantSign() []string {
	if _, _, ok := assistantIdentity(); !ok {
		return nil
	}
	return []string{"--no-gpg-sign"}
}

// committerEnv is the environment of a commit that keeps another author: a
// re-applied commit takes TopicTree's identity as committer only.
func committerEnv(s *Settings) []string {
	name, email := identity(s)
	return []string{"GIT_COMMITTER_NAME=" + name, "GIT_COMMITTER_EMAIL=" + email,
		"GIT_CONFIG_COUNT=2", "GIT_CONFIG_KEY_0=user.name", "GIT_CONFIG_VALUE_0=" + name,
		"GIT_CONFIG_KEY_1=user.email", "GIT_CONFIG_VALUE_1=" + email}
}

const claudeSessionVar = "CLAUDE_CODE_SESSION_ID"

// sessionID is the first 8 characters of the Claude Code session id that runs
// this call, or "" outside a session.
func sessionID() string {
	s := strings.ToLower(os.Getenv(claudeSessionVar))
	if len(s) < 8 {
		return ""
	}
	s = s[:8]
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z') {
			return ""
		}
	}
	return s
}

// summary is the first non-empty line of a text, without a final period.
func summary(s string) string {
	l := firstText(s)
	if strings.HasSuffix(l, ".") && !strings.HasSuffix(l, "..") {
		l = strings.TrimSuffix(l, ".")
	}
	return l
}

// recordSummary is what a record says, in one line: a decision's statement,
// any other record's first line.
func recordSummary(r *RecordFile) string {
	if r.Kind == "decision" {
		stmt, _ := sectionsOf(r.Body)
		return summary(stmt)
	}
	return summary(r.Body)
}

// cutTitle keeps a title within 72 characters (runes): a longer one is cut to 71
// and ends with "…".
func cutTitle(t string) string {
	r := []rune(t)
	if len(r) <= titleMax {
		return t
	}
	return string(r[:titleMax-1]) + "…"
}

// opFor names the operation that wrote a record, as its commit's Op: says. A
// topic record is an update when an earlier record made the topic.
func opFor(r *RecordFile, c *Catalog) string {
	switch r.Kind {
	case "decision":
		return "decide"
	case "topic":
		if op := r.one["op"]; op != "" {
			return "topic " + op
		}
		if it := c.byID[r.ID]; it != nil && it.Topic != nil && len(it.Topic.Records) > 0 && it.Topic.Records[0] != r {
			return "topic update"
		}
		return "topic add"
	case "change":
		if r.one["op"] == "removed" {
			return "page remove"
		}
		return "page"
	}
	return r.Kind
}

// targetSummary is the first line of the record a pointer names, or "" when
// that record is not known.
func targetSummary(c *Catalog, id string) string {
	if x := c.ByID[id]; x != nil {
		return recordSummary(x)
	}
	return ""
}

// leakLine gives the first line of a commit message that looks like a key, a
// password or personal data of a kind the store refuses (its refuse:
// settings; a message carries no allow:), with that kind; 0 when none does.
func leakLine(text string, s *Settings) (int, string) {
	pass := passes(s)
	for i, l := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		if k := lineKind(l, pass); k != "" {
			return i + 1, k
		}
	}
	return 0, ""
}

// safeLine tells whether a line of a commit message passes the checks that the
// push gate and every machine run on messages, under the store's settings.
// Each line of a record passed them already, except what only a decision's
// allow: let through, but a title joins a topic and a text ("pin" and
// "1234 ..." make "note pin: 1234 ..."), and a merge lists titles written
// elsewhere.
func safeLine(l string, s *Settings) bool {
	n, _ := leakLine(l, s)
	return n == 0 && conflictMarker(l) == 0
}

// mainTopic is the topic a record's commit is about: its own, a progress or
// fix record's from the record it refers to, a topic record's own name.
func mainTopic(r *RecordFile, c *Catalog) string {
	if r.Kind == "topic" {
		return r.one["slug"]
	}
	if it := c.byID[r.ID]; it != nil {
		return shownTopic(it)
	}
	return ""
}

func commitTitle(op string, r *RecordFile, c *Catalog) string {
	main := mainTopic(r, c)
	if main == "" {
		main = "(no topic)"
	}
	var head, what string // the title is head, or head + ": " + what
	switch op {
	case "decide":
		// A replacement or an amendment says so; the id is in the body line.
		head, what = "decide "+main, recordSummary(r)
		if r.one["replaces"] != "" {
			head += " (replaces)"
		} else if r.one["amends"] != "" {
			head += " (amends)"
		}
	case "fix", "refile":
		head, what = op+" "+main, targetSummary(c, r.one["ref"])
	case "topic add", "topic update":
		head, what = op+" "+r.one["slug"], recordSummary(r)
	case "topic rename", "topic merge":
		head = op + " " + strings.Join(r.lists["from"], ", ") + " -> " + r.one["slug"]
	default: // note, page, page remove
		head, what = op+" "+main, recordSummary(r)
	}
	if what != "" {
		if t := cutTitle(head + ": " + what); safeLine(t, c.S) {
			return t
		}
	}
	// Without the text when the joined title would be refused; the text stays
	// in the body, where its lines passed the checks as the record's did.
	if t := cutTitle(head); safeLine(t, c.S) {
		return t
	}
	return op
}

// commitTopics lists the Topic: lines: the record's topic, then each also
// value; a progress or fix record's are those of the record it refers to; a
// rename or merge lists the old names, then the new one; a refile lists the
// topic it sets, its also values, then the topic it replaces.
func commitTopics(r *RecordFile, c *Catalog, replaced string) []string {
	var out []string
	add := func(t string) {
		if t != "" && !contains(out, t) {
			out = append(out, t)
		}
	}
	if r.Kind == "topic" {
		for _, f := range r.lists["from"] {
			add(f)
		}
		add(r.one["slug"])
		return out
	}
	if it := c.byID[r.ID]; it != nil {
		add(shownTopic(it))
		if it.Place != nil {
			for _, a := range it.Place.also {
				add(a)
			}
		}
	}
	add(replaced)
	return out
}

// composeMessage is the whole message of the commit that writes record r. c
// holds the record already. note, when given, is a paragraph placed after the
// record's text; replaced is the topic a refile takes its record out of; own
// says whether the commit is topictree's own, which only then carries its
// trailer.
func composeMessage(op string, r *RecordFile, c *Catalog, note, replaced string, own bool) string {
	var b strings.Builder
	b.WriteString(commitTitle(op, r, c) + "\n\n")
	if body := strings.TrimSpace(r.Body); body != "" {
		// A line that only the record's allow: lets through (the user's words)
		// stays out of the message: messages carry no allow:, and every
		// machine checks them.
		lines := strings.Split(body, "\n")
		for i, l := range lines {
			if !safeLine(l, c.S) {
				lines[i] = "(a line of the user's words left out here: it holds a detail the user allowed in the record only)"
			} else if reOwnLine.MatchString(l) {
				// A line that reads as one of the message's own lines would
				// be found by git log --grep='^Topic: …' or read as a trailer.
				lines[i] = "  " + l
			}
		}
		b.WriteString(strings.Join(lines, "\n") + "\n\n")
	}
	if note != "" {
		b.WriteString(note + "\n\n")
	}
	if noTrailers(c.S) {
		return strings.TrimRight(b.String(), "\n") + "\n"
	}
	target := func(key, id string) {
		if id == "" {
			return
		}
		l := strings.TrimRight(key+": "+id+" "+targetSummary(c, id), " ")
		if !safeLine(l, c.S) {
			l = key + ": " + id
		}
		b.WriteString(l + "\n")
	}
	switch op {
	case "decide":
		target("Replaces", r.one["replaces"])
		target("Amends", r.one["amends"])
	case "fix":
		target("Corrects", r.one["ref"])
	case "refile":
		target("Refiles", r.one["ref"])
	}
	b.WriteString("Record: " + r.Path + "\n")
	b.WriteString("Op: " + op + "\n")
	for _, t := range commitTopics(r, c, replaced) {
		b.WriteString("Topic: " + t + "\n")
	}
	if r.Session != "" {
		b.WriteString("Session: " + r.Session + "\n")
	}
	if r.Job != "" {
		b.WriteString("Job: " + r.Job + "\n")
	}
	if own {
		b.WriteString(trailer + "\n")
	}
	return b.String()
}

// plainMessage is the message of a commit of topictree's own that writes no
// record: init's commit of topictree.yaml, a commit that only normalizes a
// file. s is the store's settings, for trailers.
func plainMessage(title, op string, topics []string, s *Settings) string {
	if noTrailers(s) {
		return cutTitle(title) + "\n"
	}
	var b strings.Builder
	b.WriteString(cutTitle(title) + "\n\nOp: " + op + "\n")
	for _, t := range topics {
		b.WriteString("Topic: " + t + "\n")
	}
	if s := writerSession(); s != "" {
		b.WriteString("Session: " + s + "\n")
	}
	if j := os.Getenv("TOPICTREE_JOB"); replay == nil && j != "" && reSlug.MatchString(j) {
		b.WriteString("Job: " + j + "\n")
	} else if replay != nil && replay.job != "" {
		b.WriteString("Job: " + replay.job + "\n")
	}
	b.WriteString(trailer + "\n")
	return b.String()
}

// syncMessage is the message of the merge a sync makes when the store folder and the
// remote both moved: the title counts what came in, the body lists its titles.
func syncMessage(host, branch, remoteSHA string, s *Settings) string {
	n, _ := git("rev-list", "--count", "HEAD.."+remoteSHA)
	titles, _ := git("log", "--reverse", "--format=%s", "HEAD.."+remoteSHA)
	var list []string
	for _, l := range strings.Split(titles, "\n") {
		if l = strings.TrimSpace(l); l == "" {
			continue
		}
		// A commit from elsewhere that fails the checks is merged after an
		// ALERT; its title must not make this merge fail them too.
		if l = "- " + l; !safeLine(l, s) {
			l = "- (a title left out: it fails the pattern check)"
		}
		list = append(list, l)
	}
	if len(list) > 30 {
		list = append(list[:30], fmt.Sprintf("- … and %d more", len(list)-30))
	}
	count := n + " commits"
	if n == "1" {
		count = "1 commit"
	}
	var b strings.Builder
	b.WriteString(cutTitle("sync "+host+": merge "+count+" from origin/"+branch) + "\n\n")
	if len(list) > 0 {
		b.WriteString(strings.Join(list, "\n") + "\n\n")
	}
	if noTrailers(s) {
		return strings.TrimRight(b.String(), "\n") + "\n"
	}
	b.WriteString("Op: sync\n")
	if s := sessionID(); s != "" {
		b.WriteString("Session: " + s + "\n")
	}
	b.WriteString(trailer + "\n")
	return b.String()
}
