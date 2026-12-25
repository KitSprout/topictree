package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// The writing commands: decide, note, fix, refile and the topic verbs. Each reads its options and its
// text, builds the record and hands it to the write with its own rules.

// noMore refuses arguments a command does not take.
func noMore(o *wopts, n int, usage string) {
	if len(o.pos) != n {
		die("usage: %s. Nothing written.", usage)
	}
}

// isClosed says whether a state closes a todo.
func isClosed(category string) bool { return strings.HasPrefix(category, "closed") }

// decisionBreak says why a decision with these keys may not replace or amend
// the one it names, as the store stands without it; "" when it may. The
// writing command and the branch check, for a record written by hand, share
// it.
func decisionBreak(c *Catalog, one map[string]string, alsoNames []string) (why string, warns []string) {
	t := one["replaces"] + one["amends"]
	old := c.ByID[t]
	if t == "" || old == nil || old.Kind != "decision" {
		return "", nil // the reader says what is wrong with the pointer
	}
	if by := c.replacedBy[t]; len(by) > 0 {
		return fmt.Sprintf("decision %s was already replaced by %s; point to that one", t, strings.Join(by, " and ")), nil
	}
	if !c.inForce(old) {
		return fmt.Sprintf("decision %s is no longer in force: the decision it amends was replaced by %s", t, strings.Join(c.replacers(old), " and ")), nil
	}
	nodes := func(topic *TreeNode, also []*TreeNode) []*TreeNode {
		var out []*TreeNode
		if topic != nil {
			out = append(out, canon(topic))
		}
		return append(out, also...)
	}
	tree := c.indexed().topicTree()
	var also []*TreeNode
	for _, a := range alsoNames {
		if n := tree.resolve(a); n != nil {
			also = append(also, n)
		}
	}
	mine := nodes(tree.resolve(one["topic"]), also)
	theirs := nodes(nil, nil)
	if p := c.cur[t]; p != nil {
		theirs = nodes(p.topic, p.alsoAt)
	}
	shared := false
	var lost []string
	for _, n := range theirs {
		found := false
		for _, m := range mine {
			found = found || m == n
		}
		shared = shared || found
		if !found {
			lost = append(lost, n.Name)
		}
	}
	if !shared && len(theirs) > 0 {
		var names []string
		for _, n := range theirs {
			names = append(names, n.Name)
		}
		return fmt.Sprintf("decision %s is filed under %s, and this decision names none of them; a decision replaces or amends one on its own topics", t, joinList(names)), nil
	}
	if one["replaces"] != "" && len(lost) > 0 {
		// What the new decision still reaches through its topic's own also: is not lost.
		reached := reach(&placing{topic: tree.resolve(one["topic"]), alsoAt: also})
		var gone []string
		for _, name := range lost {
			kept := false
			for _, r := range reached {
				kept = kept || r.Name == name
			}
			if !kept {
				gone = append(gone, name)
			}
		}
		if len(gone) > 0 {
			warns = append(warns, fmt.Sprintf("%s also applied to %s; the new decision does not name them, so they lose it", t, joinList(gone)))
		}
	}
	return "", warns
}

// handBreak holds a record written by hand to what the writing commands ask
// of their own records about the record it points to; c is the store as it
// stood before the record. "" when nothing refuses it.
func handBreak(c *Catalog, r *RecordFile) string {
	if r.Kind != "decision" {
		return ""
	}
	why, _ := decisionBreak(c, r.one, r.lists["also"])
	return why
}

// noteCmd writes a note, under either name.
func noteCmd(cmd string, args []string) {
	o := parseWrite(cmd, append(append([]string{}, placeOptions...), commonWrite...), textOnStdin, args)
	noMore(o, 0, cmd+" --topic <t> [--also <t>,…] [--set <key>=<value>]… <<'EOF' (what was done and why) EOF")
	d := newDraft("note")
	place(d, o, cmd)
	st.setup()
	d.Body = readNFC("note (what was done and why)")
	id, rel, notes := st.write(&writeJob{d: d, o: o, fresh: true})
	said(notes)
	pageReminder(d)
	st.finish(fmt.Sprintf("Recorded note %s (%s)", id, rel))
}

func cmdFix(args []string) {
	st.setup()
	const cmd = "topictree fix"
	o := parseWrite(cmd, commonWrite, textOnStdin, args)
	noMore(o, 1, cmd+" <id of the note> <<'EOF' (the correction: a summary line, then more lines if needed) EOF")
	d := newDraft("fix")
	d.one["ref"] = o.pos[0]
	st.setup()
	d.Body = readNFC("fix (the correction: a summary line, then more lines if needed)")
	id, rel, notes := st.write(&writeJob{d: d, o: o, fresh: true})
	said(notes)
	st.finish(fmt.Sprintf("Recorded fix %s for %s (%s)", id, d.one["ref"], rel))
}

func cmdRefile(args []string) {
	st.setup()
	const cmd = "topictree refile"
	o := parseWrite(cmd, append(append([]string{}, placeOptions...), commonWrite...), textOnStdin, args)
	noMore(o, 1, cmd+" <id of the decision or note> --topic <t> [--also <t>,…] [--detail <d>,…] <<'EOF' (why: a summary line, then more lines if needed) EOF")
	if !o.has["--topic"] {
		die("topictree refile needs --topic <t>, the topic the record is filed under from now on; --also and --detail are given only to change them. Nothing written.")
	}
	d := newDraft("refile")
	d.one["ref"] = o.pos[0]
	place(d, o, cmd)
	st.setup()
	d.Body = readNFC("reason for the refile (a summary line, then more lines if needed)")
	id, rel, notes := st.write(&writeJob{d: d, o: o})
	said(notes)
	pageReminder(d)
	st.finish(fmt.Sprintf("Recorded refile %s for %s (%s)", id, d.one["ref"], rel))
}

// optionalText reads an optional text from stdin (empty when none).
func optionalText() string {
	if replay != nil {
		return replay.text
	}
	switch stdinNow() {
	case stdinNothing:
		return ""
	case stdinSilent:
		noteSilentStdin()
		return ""
	}
	b, _ := io.ReadAll(os.Stdin)
	call.text = norm.NFC.String(strings.Trim(normalize(string(b)), "\n"))
	return call.text
}

// noTopic says that a name is no open topic of the store.
func noTopic(sto *Store, name string, ok func(*TreeNode) bool) {
	die("no topic '%s'; topictree topic list prints the tree, and topictree topic add makes a topic.%s Nothing written.", name, likelyAfter(sto.Cat, name, ok))
}

// openTopic gives the open topic a name stands for; it refuses a name that is
// none, and a closed value, which the topic verbs do not change.
func openTopic(sto *Store, name string, not *TreeNode) *TreeNode {
	n := sto.Cat.indexed().topicTree().resolve(name)
	switch {
	case n == nil:
		fieldValue(sto, name)
		noTopic(sto, name, func(n *TreeNode) bool { return !n.Closed && n != not })
	case n.Closed:
		die("'%s' is a value of the tree's list, %s, not an open topic: its line changes by an edit of that file checked in with topictree checkin %s, which the user confirms, or in a worktree (topictree worktree add <name>), which the user's merge of the pull request confirms, or by the user's own edit. Nothing written.", n.Name, sto.Lists.Tree.Path, shellWords([]string{sto.Lists.Tree.Path}))
	}
	return n
}

// fieldValue refuses a name that is a value of a field list, which the topic
// verbs do not change: the value commands do.
func fieldValue(sto *Store, name string) {
	if sto.Lists == nil {
		return
	}
	for _, field := range listFields(sto) {
		lf := sto.Lists.Fields[field]
		if field == "owner" {
			lf = sto.Lists.Owner
		}
		if lf != nil && lf.Lookup(name) != nil {
			die("'%s' is a value of the field list %s (%s), not a topic: topictree value add %s <value> adds a value there, and any other change of that list is an edit of it checked in with topictree checkin %s, which the user confirms (several changes: one edit, one check-in), or made in a worktree (topictree worktree add <name>) or by the user's own edit. Nothing written.", name, field, lf.Path, field, shellWords([]string{lf.Path}))
		}
	}
}

// topicUpdateNothing refuses a topic update that gives nothing to change.
const topicUpdateNothing = "topictree topic update %s changes nothing as given: add --under, --also, --related, --names, --add-related, --add-names or --set, or a new one-line description on stdin. Nothing written."

// addTo gives a list after an --add-… option: the list the call gave whole
// (given, where whole says it gave one, even an empty one), or the topic's own
// where it gave none, then the values added, each once.
func addTo(own, given []string, whole bool, added []string) []string {
	base := own
	if whole {
		base = given
	}
	return once(append(append([]string{}, base...), added...))
}

func cmdTopic(args []string) {
	const usage = "topictree topic add <slug> --under <node> | topictree topic update <slug> [--under <node>] [--also <top-level>,…] [--related <t>,…] [--names <n>,…] [--add-related <t>,…] [--add-names <n>,…] | topictree topic rename|merge <from> <to>"
	if len(args) == 0 {
		die("usage: %s. Nothing written.", usage)
	}
	sub := args[0]
	if sub == "list" {
		cmdTopicList(args[1:]) // a read, under format 3's name
		return
	}
	cmd := "topictree topic " + sub
	st.setup()
	switch sub {
	case "retire":
		die("topictree topic retire is not built. A closed value is renamed, merged or retired, or its definition changed, "+byWorktree, "the tree's list file")
	case "add", "update":
		takes, form := topicAddOptions, " <slug> [--under <node>] [--also <top-level>,…] [--related <t>,…] [--names <n>,…] <<'EOF' (one-line description) EOF"
		if sub == "update" {
			takes, form = topicOptions, " <slug> [--under <node>] [--also <top-level>,…] [--related <t>,…] [--names <n>,…] [--add-related <t>,…] [--add-names <n>,…] <<'EOF' (one-line description) EOF"
		}
		o := parseWrite(cmd, takes, textOnStdin, args[1:])
		noMore(o, 1, cmd+form)
		slug := o.pos[0]
		if !slugOK(slug) {
			die("'%s' is not a topic name: lowercase letters, digits and hyphens, with hyphens only between them, at most 60 characters, not a name Windows reserves. Nothing written.", slug)
		}
		d := newDraft("topic")
		d.one["slug"] = slug
		if u := strings.TrimSpace(o.val["--under"]); u != "" {
			d.one["under"] = u
		}
		listOption(d, o, "--also", "also")
		listOption(d, o, "--related", "related")
		listOption(d, o, "--names", "names")
		// What --add-related and --add-names add stands after the list the call
		// gives, in the same key, so that the names are settled as the others
		// are; the rules below put the topic's own list in front where the call
		// gives none, under the lock. whole counts the values given.
		type grown struct {
			opt   string
			whole int
		}
		grows := map[string]grown{}
		for _, g := range [][3]string{{"--add-related", "--related", "related"}, {"--add-names", "--names", "names"}} {
			added := splitList(o.val[g[0]])
			if len(added) == 0 {
				continue
			}
			given := d.many[g[2]]
			grows[g[2]] = grown{g[1], len(given)}
			d.many[g[2]] = once(append(append([]string{}, given...), added...))
		}
		if sub == "add" {
			if d.one["under"] == "" {
				die("topictree topic add needs --under <node>: the topic's home, a value of the tree or another topic (topictree topic list prints the tree). Nothing written.")
			}
		}
		st.setup()
		if sub == "add" {
			d.Body = readNFC("topic description (one line)")
		} else {
			d.Body = optionalText()
		}
		oneLine(d.Body, "topic description")
		var more []string
		id, _, notes := st.write(&writeJob{d: d, o: o, fresh: sub == "add", op: cmd[len("topictree "):], rules: func(sto *Store, _ *writeJob) {
			n := sto.Cat.indexed().topicTree().resolve(slug)
			if sub == "add" {
				switch {
				case n == nil || n.Closed: // a new name; a closed value's name is the reader's to refuse
				case n.Name == slug:
					die("topic '%s' exists; topictree topic update %s changes it. Nothing written.", slug, slug)
				default:
					die("'%s' is an earlier name of the topic %s, and a name stays with the topic that had it; choose another name. Nothing written.", slug, n.Name)
				}
				if !o.has["--test"] {
					near := sto.Cat.nearNotes(sto.Cat.indexed().topicTree(), nearAsk{self: slug, slug: true, asked: append([]string{slug}, d.many["names"]...), related: d.many["related"]})
					more = append(more, near...)
					gateNotes = append(gateNotes, near...)
				}
				return
			}
			n = openTopic(sto, slug, nil)
			if n.Name != slug {
				more = append(more, fmt.Sprintf("note: '%s' is an earlier name of %s; the record names %s.", slug, n.Name, n.Name))
				d.one["slug"] = n.Name
			}
			if len(d.one) == 1 && len(d.many) == 0 && len(d.clear) == 0 && d.Body == "" {
				die(topicUpdateNothing, slug)
			}
			for key, g := range grows {
				all := d.many[key]
				var own []string
				if n.state != nil {
					own = n.state.Related
					if key == "names" {
						own = n.state.Names
					}
				}
				// A value of the topic's own list that the store's patterns refuse is
				// said to be the topic's, not the call's.
				for _, x := range own {
					if o.has[g.opt] {
						break // the list given replaces the topic's own
					}
					if k := lineKind("  - "+yamlScalar(x), passes(sto.Settings)); k != "" && !contains(all, x) {
						die("the topic's own list holds a value that looks like %s; give the whole list without it, with --related or --names. Nothing written.", aKind(k))
					}
				}
				d.many[key] = addTo(own, all[:g.whole], o.has[g.opt], all[g.whole:])
				var keep []string
				for _, c := range d.clear {
					if c != key {
						keep = append(keep, c)
					}
				}
				d.clear = keep
			}
			// Only the names the topic did not have are asked. A topic written for
			// testing is told nothing, with --test or without.
			var fresh, had, rel []string
			if n.state != nil {
				had, rel = n.state.Names, n.state.Related
			}
			for _, x := range d.many["names"] {
				if !contains(had, x) {
					fresh = append(fresh, x)
				}
			}
			if r, ok := d.many["related"]; ok {
				rel = r
			} else if contains(d.clear, "related") {
				rel = nil
			}
			near := sto.Cat.nearNotes(sto.Cat.indexed().topicTree(), nearAsk{self: n.Name, node: n, asked: fresh, related: rel})
			more = append(more, near...)
			gateNotes = append(gateNotes, near...)
		}})
		said(append(more, notes...))
		if sub == "add" {
			st.finish(fmt.Sprintf("Added topic %s (%s)", d.one["slug"], id))
		}
		st.finish(fmt.Sprintf("Updated topic %s (%s)", d.one["slug"], id))
	case "rename", "merge":
		o := parseWrite(cmd, []string{"--set <key>=<value>", "--test"}, ", and an optional one-line description on stdin", args[1:])
		noMore(o, 2, cmd+" <from> <to> [--set <key>=<value>]…, with an optional one-line description on stdin")
		from, to := o.pos[0], o.pos[1]
		if !slugOK(from) || !slugOK(to) {
			die("topic names are lowercase letters, digits and hyphens, with hyphens only between them, not names Windows reserves. Nothing written.")
		}
		d := newDraft("topic")
		d.one["slug"], d.one["op"] = to, sub
		d.many["from"] = []string{from}
		st.setup()
		d.Body = optionalText()
		oneLine(d.Body, "topic description")
		moved := false
		var cmdNotes []string
		j := &writeJob{d: d, o: o, op: "topic " + sub}
		// Decided under the lock after the merge, so a page that just arrived
		// from another machine is seen.
		j.rules = func(sto *Store, j *writeJob) {
			nf := openTopic(sto, from, sto.Cat.indexed().topicTree().resolve(to))
			from = nf.Name
			d.many["from"] = []string{from}
			nt := sto.Cat.indexed().topicTree().resolve(to)
			if sub == "rename" {
				switch {
				case nt == nil || nt.Closed: // a new name; a closed value's name is the reader's to refuse
				case nt == nf && nf.Name == to:
					die("'%s' is this topic's name already. Nothing written.", to)
				case nt == nf: // back to a name the topic had before: it stays with the topic that had it
				case nt.Name == to:
					die("topic '%s' exists; choose a new name, or put %s into it: topictree topic merge %s %s. Nothing written.", to, from, from, to)
				default:
					die("'%s' is an earlier name of the topic %s, and a name stays with the topic that had it; choose another name. Nothing written.", to, nt.Name)
				}
				var rel []string
				if nf.state != nil {
					rel = nf.state.Related
				}
				near := sto.Cat.nearNotes(sto.Cat.indexed().topicTree(), nearAsk{self: to, node: nf, slug: true, asked: []string{to}, related: rel})
				cmdNotes = append(cmdNotes, near...)
				gateNotes = append(gateNotes, near...)
			} else {
				if v := sto.Cat.indexed().topicTree().resolve(to); v != nil && v.Closed && !v.Retired {
					die("'%s' is a value of the tree's list, and a topic is not merged into a value. To count %s under it: %s. Nothing written.", v.Name, nf.Name, sto.Cat.countUnder(v, nf.Name))
				}
				nt = openTopic(sto, to, nf)
				if nt == nf {
					die("a topic cannot be merged into itself. Nothing written.")
				}
				to = nt.Name
				d.one["slug"] = to
				kept := mergeKeeps(sto.Cat.indexed().topicTree(), nt, nf, passes(sto.Settings))
				if len(kept.names) > 0 {
					d.many["names"] = kept.names
				}
				if len(kept.related) > 0 {
					d.many["related"] = kept.related
				}
				if kept.clearRelated {
					d.clear = append(d.clear, "related")
				}
				if kept.left {
					cmdNotes = append(cmdNotes, fmt.Sprintf("note: some of %s's other names or related topics are not kept: a new record cannot hold them, or cannot hold what %s has.", from, to))
				}
				if len(kept.also) > 0 {
					note := mergeAlsoNote(from, to, nt.state.Also, kept.also)
					cmdNotes = append(cmdNotes, note)
				}
				gateNotes = append(gateNotes, cmdNotes...)
			}
			if sto.Settings.Pages == "" {
				return // a format-3 store that gives no topic-pages folder
			}
			fromPage, toPage := sto.Settings.Pages+from+".md", sto.Settings.Pages+to+".md"
			for _, p := range []string{fromPage, toPage} {
				if err := plainFile(p); err != nil {
					die("%v. Nothing written.", err)
				}
			}
			if !exists(fromPage) {
				return
			}
			if out, err := git("status", "--porcelain", "--", fromPage); err != nil || out != "" || !diskIsHEAD(fromPage) {
				die("%s has changes not checked in; check it in first. Nothing written.", fromPage)
			}
			if exists(toPage) {
				die("%s and %s both exist: fold the first into the second, remove it and check that in with topictree checkin %s --why '<one line>', then %s again. Nothing written.", fromPage, toPage, shellWords([]string{fromPage}), sub)
			}
			moved = true
			j.paths = []string{fromPage, toPage}
			j.jop, j.jpage = "move "+fromPage, toPage
			j.stage = func() error {
				b, err := os.ReadFile(fromPage)
				if err != nil {
					return err
				}
				c, _ := setPointer(string(b), to)
				if err := os.WriteFile(toPage, []byte(c), 0o644); err != nil {
					return err
				}
				if err := os.Remove(fromPage); err != nil {
					return err
				}
				if _, err := git("add", "--", toPage); err != nil {
					return err
				}
				_, err = git("rm", "-q", "--cached", "--", fromPage)
				return err
			}
			j.undo = func() { st.undoMove(fromPage, toPage, false) }
			// The page that follows its topic is part of the topic's change, not
			// an operations change; its paths' routes still hold.
			j.changes = func() []fileOp {
				b, _ := os.ReadFile(fromPage)
				c, _ := setPointer(string(b), to)
				return []fileOp{{path: fromPage, to: toPage, op: "rename", old: b, new: []byte(c), free: true}}
			}
		}
		id, _, notes := st.write(j)
		said(append(cmdNotes, notes...))
		note := ""
		if moved {
			note = ", page moved"
		}
		if sub == "rename" {
			st.finish(fmt.Sprintf("Renamed topic %s to %s (%s)%s", from, to, id, note))
		}
		st.finish(fmt.Sprintf("Merged topic %s into %s (%s)%s", from, to, id, note))
	case "split":
		die("topictree topic split is gone: make the new topic with topictree topic add, then move records to it with topictree refile. Nothing written.")
	default:
		die("usage: %s. Nothing written.", usage)
	}
}

// decideCmd writes a decision, under either name.
func decideCmd(cmd string, args []string) {
	takes := append(append([]string{}, placeOptions...), "--replaces <id>", "--amends <id>", "--allow '<kind>,…'", "--set <key>=<value>", "--test")
	o := parseWrite(cmd, takes, textOnStdin, args)
	noMore(o, 0, cmd+" --topic <t> [--also <t>,…] [--replaces <id> | --amends <id>] <<'EOF' (the decision, then ## Words, ## Premises, ## Overrides) EOF")
	if o.has["--replaces"] && o.has["--amends"] {
		die("use --replaces or --amends, not both. Nothing written.")
	}
	d := newDraft("decision")
	place(d, o, cmd)
	d.one["replaces"], d.one["amends"] = o.val["--replaces"], o.val["--amends"]
	st.setup()
	if o.has["--allow"] {
		headSettings() // the store's own patterns are kinds --allow may name
		d.many["allow"] = allowKinds(o.val["--allow"])
	}
	d.Body = readNFC("decision (statement, then ## Words, ## Premises, ## Overrides)")
	var warns []string
	id, rel, notes := st.write(&writeJob{d: d, o: o, fresh: true, rules: func(sto *Store, _ *writeJob) {
		warns = decisionRules(sto, d)
	}})
	said(notes)
	for _, w := range warns {
		say("warning: %s", w)
	}
	if old := d.one["replaces"] + d.one["amends"]; old != "" {
		if c := pagesCiting(old); len(c) > 0 {
			say("Pages that cite %s: %s (update them if the new decision changes what they say).", old, strings.Join(c, " "))
		}
	}
	pageReminder(d)
	st.finish(fmt.Sprintf("Recorded decision %s (%s)", id, rel))
}

// decisionRules holds a decision that replaces or amends another against the
// store: the other must be in force and on a topic the new one names. It
// returns the warnings that do not refuse.
func decisionRules(sto *Store, d *draft) (warns []string) {
	why, warns := decisionBreak(sto.Cat, d.one, d.many["also"])
	if why != "" {
		die("%s. Nothing written.", why)
	}
	return warns
}

// pagesCiting lists the pages that mention a record's id: the topic pages,
// then the pages of every other kind.
func pagesCiting(id string) []string {
	var out []string
	if pages := headSettings().Pages; pages != "" { // HEAD's: pages/ in format 2; format 3's from paths
		ents, _ := os.ReadDir(strings.TrimSuffix(pages, "/"))
		for _, e := range ents {
			f := pages + e.Name()
			if e.IsDir() || !strings.HasSuffix(f, ".md") || plainFile(f) != nil {
				continue // never read through a link
			}
			if b, err := os.ReadFile(f); err == nil && strings.Contains(string(b), id) {
				out = append(out, f)
			}
		}
	}
	if sto := loadStore(workSource()); sto.Cat != nil {
		for _, pg := range sto.Cat.Pages {
			if !contains(out, pg.Path) && strings.Contains(pageText(pg), id) {
				out = append(out, pg.Path)
			}
		}
	}
	return out
}

// allowKinds reads --allow's value: each kind spelled as topictree reports it.
func allowKinds(v string) []string {
	var out []string
	for _, x := range splitList(v) {
		k := builtInKind(x)
		if k == "" {
			for _, p := range storePatterns {
				if strings.EqualFold(p.label, strings.TrimSpace(x)) {
					k = p.label
				}
			}
		}
		if k == "" {
			die("--allow: '%s' is not a kind topictree refuses (%s). Nothing written.", x, refusedKindList())
		}
		if !contains(out, k) {
			out = append(out, k)
		}
	}
	if len(out) == 0 {
		die("--allow needs the kinds, as topictree named them when it refused. Nothing written.")
	}
	return out
}

// mergeKept is what a merge changes in the topic that stays: the values its
// record writes (names and related whole, the key as it will stand), whether
// related is cleared, whether a value of the merged topic was left out, and
// the top-level values the merged topic had in also: that the other lacks.
type mergeKept struct {
	names, related, also []string
	clearRelated, left   bool
}

// mergeKeeps gathers what the merge of nf into nt adds to nt, so that the other
// names and the related topics of the merged topic are not lost. A key of nt
// is touched only when the merge changes it for a reason: the merged topic has
// a value that nt lacks, or related: names one of the two topics. names: is
// never cleared and leaves out only the name of nt; related: names neither
// topic. A value can be carried when a new record can hold it (names: ASCII,
// no link, no personal data or secret by the store's patterns, as pass lets
// through; related: a node of the tree); what cannot is left out, and where nt
// itself holds a value that cannot be carried the key is left as it is. left
// says that a value of nf, which nt lacks, was left out.
func mergeKeeps(tree *topicTree, nt, nf *TreeNode, pass map[string]bool) (k mergeKept) {
	if nt.state == nil || nf.state == nil {
		return k
	}
	// What a new record can hold as a line of a list: the store's patterns ask
	// the same of a name and of the name of a related topic.
	line := func(x string) bool {
		return !strings.Contains(x, "[[") && !strings.Contains(x, "](") && lineKind("  - "+yamlScalar(x), pass) == ""
	}
	carry := func(x string) bool { return asciiText(x) && line(x) }
	// names:
	have := nt.state.Names
	var add []string
	for _, x := range nf.state.Names {
		if x == nt.Name || contains(have, x) || contains(add, x) {
			continue
		}
		if carry(x) {
			add = append(add, x)
		} else {
			k.left = true
		}
	}
	if len(add) > 0 {
		clean := true
		for _, x := range have {
			clean = clean && carry(x)
		}
		if clean {
			for _, x := range once(append(append([]string{}, have...), add...)) {
				if x != nt.Name {
					k.names = append(k.names, x)
				}
			}
		} else {
			k.left = true
		}
	}
	// related:
	var stay, plus []string
	taken, clean := false, true
	for _, x := range nt.state.Related {
		switch n := tree.resolve(x); {
		case n == nil || !line(n.Name):
			clean = false
		case n == nt || n == nf:
			taken = true
		default:
			stay = append(stay, x)
		}
	}
	for _, x := range nf.state.Related {
		switch n := tree.resolve(x); {
		case n == nil:
			k.left = k.left || !contains(nt.state.Related, x)
		case n == nt || n == nf || contains(nt.state.Related, n.Name) || contains(plus, n.Name):
		case !line(n.Name):
			k.left = true
		default:
			plus = append(plus, n.Name)
		}
	}
	switch {
	case !clean:
		k.left = k.left || len(plus) > 0
	case len(plus) > 0 || taken:
		if rel := once(append(stay, plus...)); len(rel) == 0 {
			k.clearRelated = true
		} else {
			k.related = rel
		}
	}
	// also: the top level the topic that stays hangs under is not offered, nor
	// a retired value: a command that gives it is refused.
	top := levelValue(nt, 1)
	for _, a := range nf.state.Also {
		if n := tree.resolve(a); !contains(nt.state.Also, a) && (top == nil || top.Name != a) && (n == nil || !n.Retired) {
			k.also = append(k.also, a)
		}
	}
	return k
}

// mergeAlsoNote says which top-level values the merged topic had in also: that
// the topic it went into lacks, with the command that gives that topic them
// too (what it has, then these).
func mergeAlsoNote(from, to string, have, extra []string) string {
	all := strings.Join(append(append([]string{}, have...), extra...), ",")
	return fmt.Sprintf("note: %s also reached %s; if %s does: %s %s --also %s </dev/null.", from, strings.Join(extra, ", "), to,
		storeCmds("topictree topic update"), to, shellWords([]string{all}))
}
