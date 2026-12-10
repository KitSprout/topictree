package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"topictree/internal/atomicfile"
	"topictree/internal/userconf"
)

// Several stores on one machine. TopicTree's config file names each store
// folder by the store's own name, the name: of its topictree.yaml
// (store.<name>=<folder>), and, with two or more stores, the primary store
// (primary=<name>), which a call uses when it names none; until one is set, a
// call that names no store is refused. store_dir=<folder> is a store without
// a name: the one store of a machine, as every machine had before names. A
// call names a store with --store <name> after its command word, so that an
// option never stands before the word a permission entry matches.

// storeEntry is one store the config file names.
type storeEntry struct {
	name string // "" for store_dir
	dir  string
}

// storeOpt is the option that names a store.
const storeOpt = "--store"

// callStore is the store the call named with --store.
var callStore struct {
	name  string
	given bool
}

// registry reads the stores the config file names, the unnamed one first and
// the others by name, and the primary store's name as written.
func registry() (stores []storeEntry, primary string) {
	ls, err := userconf.Lines()
	if err != nil || userconf.Path() == "" {
		return nil, ""
	}
	return registryOf(ls)
}

// registryOf reads the stores named by the config file's lines.
func registryOf(ls []string) (stores []storeEntry, primary string) {
	unnamed := ""
	for _, l := range ls {
		t := strings.TrimSpace(l)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		k, v, ok := strings.Cut(t, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch {
		case k == "store_dir" && v != "":
			unnamed = v
		case k == "primary":
			primary = v
		case strings.HasPrefix(k, "store.") && v != "" && storeNameOK(strings.TrimPrefix(k, "store.")):
			stores = append(stores, storeEntry{strings.TrimPrefix(k, "store."), v})
		}
	}
	sort.SliceStable(stores, func(i, j int) bool { return stores[i].name < stores[j].name })
	if unnamed != "" {
		same := false
		for _, s := range stores {
			if filepath.Clean(s.dir) == filepath.Clean(unnamed) {
				same = true
			}
		}
		if !same {
			stores = append([]storeEntry{{"", unnamed}}, stores...)
		}
	}
	return stores, primary
}

// storeNameOK says whether a word can be a store's name: lowercase letters,
// digits and hyphens, starting with a letter, at most 30 long; all names
// every store at once.
func storeNameOK(n string) bool {
	return len(n) <= 30 && reStoreName.MatchString(n) && n != "all"
}

var reStoreName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// takeStoreOpt takes --store <name> (or --store=<name>) out of a command's
// arguments, before a -- that ends the options.
func takeStoreOpt(rest []string) []string {
	var out []string
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		if a == "--" {
			return append(out, rest[i:]...)
		}
		v, isStore := "", false
		switch {
		case a == storeOpt:
			if i+1 >= len(rest) {
				die("--store needs a store's name (topictree status lists this machine's stores). Nothing written.")
			}
			i++
			v, isStore = rest[i], true
		case strings.HasPrefix(a, storeOpt+"="):
			v, isStore = strings.TrimPrefix(a, storeOpt+"="), true
		}
		if !isStore {
			out = append(out, a)
			continue
		}
		if callStore.given && callStore.name != v {
			die("--store is given twice (%s and %s); a call works in one store. Nothing written.", callStore.name, v)
		}
		callStore.name, callStore.given = v, true
	}
	return out
}

// chosenStore is the store a call works in, as the config file and --store
// choose it.
type chosenStore struct {
	dir, from string // the folder, and where its path came from
	name      string // the store's name, "" for a store without one
	primary   bool   // the machine's primary store (or its one store)
	multi     bool   // the machine has two or more stores
	err       string // why no store can be chosen
}

var chosenCache *chosenStore

// printStore is the name printed commands carry: set once the call's store
// is chosen, and only on a machine with two or more stores.
var printStore string

// effectivePrimary is the primary store's name: its one store's, or the
// primary= line's while it names a store of the config file.
func effectivePrimary(stores []storeEntry, primary string) string {
	if len(stores) == 1 {
		return stores[0].name
	}
	for _, s := range stores {
		if s.name != "" && s.name == primary {
			return primary
		}
	}
	return ""
}

// chooseStore chooses the call's store: the switch's folder, the store
// --store names, the parent command's store, the machine's one store, or its
// primary store.
func chooseStore() chosenStore {
	if chosenCache != nil {
		return *chosenCache
	}
	stores, primary := registry()
	prim := effectivePrimary(stores, primary)
	c := chosenStore{multi: len(stores) >= 2}
	defer func() {
		chosenCache = &c
		if c.multi && c.name != "" && c.err == "" {
			printStore = c.name
		}
	}()
	if d := os.Getenv(storeDirEnv); d != "" {
		c.dir, c.from = d, storeDirEnv
		if callStore.given {
			c.name = callStore.name
		} else {
			for _, s := range stores {
				if filepath.Clean(s.dir) == filepath.Clean(d) {
					c.name = s.name
				}
			}
		}
		c.primary = c.name != "" && c.name == prim
		return c
	}
	if d := os.Getenv(commandStoreDirVar); !callStore.given && d != "" && commandDepth() >= 1 {
		c.dir, c.from, c.name = d, commandStoreDirVar, os.Getenv(commandStoreVar)
		c.primary = c.name != "" && c.name == prim
		return c
	}
	if callStore.given {
		if callStore.name == "all" {
			c.err = "--store all is taken by the reading commands (now, log, find, topic list, settings, check, status); a write names one store. Nothing written."
			return c
		}
		for _, s := range stores {
			if s.name != "" && s.name == callStore.name {
				c.dir, c.from, c.name = s.dir, "store."+s.name+" in "+userconf.Path(), s.name
				c.primary = s.name == prim
				return c
			}
		}
		switch {
		case len(stores) == 0:
			c.err = fmt.Sprintf("--store %s names no store: no store is saved on this machine; topictree init --dir <folder> --host <name> --remote <url> --branch <branch> sets one up. Nothing written.", callStore.name)
		case len(stores) == 1 && stores[0].name == "":
			c.err = fmt.Sprintf("--store %s names no store: this machine has one store, %s, and its topictree.yaml gives it no name; leave --store out. Nothing written.", callStore.name, stores[0].dir)
		default:
			c.err = fmt.Sprintf("--store %s names no store on this machine; its stores: %s. Nothing written.", callStore.name, storeList(stores, prim))
		}
		return c
	}
	switch {
	case len(stores) == 0:
		return c // copyPath says how to set one up
	case len(stores) == 1:
		s := stores[0]
		c.dir, c.name, c.primary = s.dir, s.name, true
		c.from = "store_dir in " + userconf.Path()
		if s.name != "" {
			c.from = "store." + s.name + " in " + userconf.Path()
		}
		return c
	}
	for _, s := range stores {
		if s.name != "" && s.name == prim {
			c.dir, c.name, c.primary = s.dir, s.name, true
			c.from = "store." + s.name + " in " + userconf.Path() + ", the primary store"
			return c
		}
	}
	c.err = fmt.Sprintf("this machine has %d stores (%s) and no primary store, so a command that names none is refused: add --store <name> after the command word (topictree settings --store <name> says what a store is for), or make one the primary: topictree init --store <name> --host <its host name> --primary. Nothing written.", len(stores), storeList(stores, ""))
	return c
}

// storeList names the stores with their folders, the primary marked.
func storeList(stores []storeEntry, prim string) string {
	var out []string
	for _, s := range stores {
		n := s.name
		if n == "" {
			n = "(no name)"
		}
		if s.name != "" && s.name == prim {
			n += " (primary)"
		}
		out = append(out, n+" at "+s.dir)
	}
	return strings.Join(out, ", ")
}

// storeWhere is what a write's closing sentence adds on a machine with two or
// more stores: the store it went to.
func storeWhere() string {
	c := chooseStore()
	if !c.multi || c.name == "" {
		return ""
	}
	if c.primary {
		return " in " + c.name + " (primary)"
	}
	return " in " + c.name
}

// storeCommands are the commands a printed command carries --store for; the
// others work on the machine, not on one store.
var storeCommands = map[string]bool{
	"fix": true, "refile": true, "topic": true, "now": true, "log": true, "settings": true, "find": true,
	"checkin": true, "add": true, "entry": true, "update": true, "checkbox": true, "anchor": true,
	"resolve": true, "status": true, "confirm": true, "discard": true, "repair": true, "value": true,
	"sync": true, "check": true, "git": true, "worktree": true, "pr": true, "setup": true, "rules": true,
	"deinit": true, "skill": true, "commands": true,
}

// subWords are the commands whose next word, a sub-command or a kind, a
// printed command keeps before --store.
var subWords = map[string]bool{"add": true, "topic": true, "value": true, "sync": true, "pr": true, "worktree": true, "setup": true, "check": true, "git": true, "skill": true}

var rePrinted = regexp.MustCompile("(^|[\\s'\"`(])topictree ([a-z][a-z-]*)( [a-z][a-z-]*)?")

// storeCmds adds --store <name> to each command a text of TopicTree's own
// prints (a format, never what it is filled with), on a machine with two or
// more stores, so that a command copied from the output works in the same
// store; a command that names a store already keeps it.
func storeCmds(format string) string {
	if printStore == "" || !strings.Contains(format, "topictree ") {
		return format
	}
	var b strings.Builder
	last := 0
	for _, m := range rePrinted.FindAllStringSubmatchIndex(format, -1) {
		cmd := format[m[4]:m[5]]
		next := ""
		if m[6] >= 0 {
			next = format[m[6]:m[7]]
		}
		rest := format[m[1]:]
		if j := strings.IndexAny(rest, ";)\n"); j >= 0 {
			rest = rest[:j]
		}
		label := strings.HasPrefix(format[m[1]:], ":") // "gh for topictree pr:" names a command, it is none
		if !storeCommands[cmd] || label || strings.Contains(rest, storeOpt) || strings.Contains(next, storeOpt) {
			continue
		}
		at := m[5] // after the command word
		if subWords[cmd] && next != "" {
			at = m[7] // after its sub-command or kind
		}
		b.WriteString(format[last:at])
		b.WriteString(" " + storeOpt + " " + printStore)
		last = at
	}
	b.WriteString(format[last:])
	return b.String()
}

// isStoreFolder says whether a folder still holds a store folder topictree
// init set up.
func isStoreFolder(dir string) bool {
	if fi, err := os.Stat(filepath.Join(dir, ".git")); err != nil || !fi.IsDir() {
		return false
	}
	h, _ := git("-C", dir, "config", "--local", "--get", "topictree.host")
	return h != ""
}

// initPlan is what init keeps in the config file for the store folder it
// sets up, decided before anything changes.
type initPlan struct {
	name     string // the store's name, from its topictree.yaml; "" for none
	withDir  bool   // init --dir: the folder's path is saved
	primary  bool   // init --primary
	drop     []string
	replaced string // the folder of a store that is gone, whose line the new one replaces
	cmd      string // the store's short command
	oldCmd   string // the short command it had, when --cmd gives another
}

// planInit decides how init registers the store folder dir, whose
// topictree.yaml gives name, and refuses what would put a registered store
// out of the config file: a second store is added by its name beside the
// first, and a name or a folder is registered once.
func planInit(dir string, withDir bool, name string, primary, fresh bool, cmdWord string) initPlan {
	p := initPlan{name: name, withDir: withDir, primary: primary}
	left := " Nothing changed."
	if fresh {
		left = " The clone is left there."
	}
	p.planCmd(cmdWord, left)
	if primary && name == "" {
		die("--primary makes a store with a name the primary store, and %s gives this one none; its owner adds name: <name> to it (topictree checkin %s, which the user confirms).%s", settingsFile, settingsFile, left)
	}
	stores, _ := registry()
	if !withDir {
		if primary {
			found := false
			for _, s := range stores {
				if s.name == name && filepath.Clean(s.dir) == filepath.Clean(dir) {
					found = true
				}
			}
			if !found {
				die("--primary makes a store this machine has saved the primary store, and store %s is not saved here; run topictree init --dir %s --host <name> --primary.%s", name, dir, left)
			}
		}
		return p
	}
	for _, s := range stores {
		if filepath.Clean(s.dir) != filepath.Clean(dir) {
			continue
		}
		switch {
		case s.name == name:
			return p // init run again on a saved store
		case s.name == "":
			p.drop = append(p.drop, "store_dir") // the store has a name now
		default:
			die("%s is saved on this machine as store %s, and its %s now names it %s; take it off first (topictree deinit --store %s), then run topictree init --dir again.%s", dir, s.name, settingsFile, orNone(name), s.name, left)
		}
	}
	var others []storeEntry
	for _, s := range stores {
		if filepath.Clean(s.dir) != filepath.Clean(dir) {
			others = append(others, s)
		}
	}
	for _, s := range others {
		gone := !isStoreFolder(s.dir)
		switch {
		case name == "" && gone && s.name == "":
			// the one store's folder is gone: the new folder takes its place (said)
		case name == "":
			die("this machine has the store %s, and a second store needs a name: the %s at %s gives none. Its owner adds name: <name> to it (topictree checkin %s, which the user confirms), then run topictree init --dir again. To move this machine's store to another folder, take it off first: topictree deinit.%s", storeList(others, ""), settingsFile, dir, settingsFile, left)
		case s.name == name && gone:
			p.drop, p.replaced = append(p.drop, "store."+name), s.dir
		case s.name == name:
			die("store %s is saved on this machine at %s already, and a machine holds a store once; to use %s instead, take the other off first: topictree deinit --store %s.%s", name, s.dir, dir, name, left)
		case s.name == "" && gone:
			p.drop, p.replaced = append(p.drop, "store_dir"), s.dir
		case s.name == "":
			die("this machine's store at %s has no name, so a second store cannot be added beside it: its owner adds name: <name> to that store's %s (topictree checkin %s, which the user confirms), and topictree init --dir %s saves it by that name; then run this init again.%s", s.dir, settingsFile, settingsFile, s.dir, left)
		}
	}
	return p
}

// planCmd chooses the store's short command: --cmd's word, the one it has,
// or tt and its name's first letter; a word another store or program has is
// refused.
func (p *initPlan) planCmd(word, left string) {
	if p.name == "" {
		if word != "" {
			die("--cmd gives a store with a name its short command, and %s gives this one none; its owner adds name: <name> to it (topictree checkin %s, which the user confirms).%s", settingsFile, settingsFile, left)
		}
		return
	}
	had := storeCmdsOf()[p.name]
	given := word != ""
	if !given {
		word = had
	}
	if word == "" {
		word = primaryCmd + p.name[:1]
	}
	if why := cmdTaken(word, p.name); why != "" {
		if given {
			die("--cmd %s cannot be store %s's command: %s.%s", word, p.name, why, left)
		}
		die("store %s's short command would be %s, and %s: choose another with --cmd <word>.%s", p.name, word, why, left)
	}
	p.cmd = word
	if had != "" && had != word {
		p.oldCmd = had
	}
}

func orNone(name string) string {
	if name == "" {
		return "nothing"
	}
	return name
}

// save writes the plan into the config file and says what it saved; the
// call's store is then the folder init set up.
func (p initPlan) save(dir string) {
	if p.withDir && p.name != "" {
		err := userconf.With(func() error {
			for _, k := range p.drop {
				if _, err := userconf.DropLine(k); err != nil {
					return err
				}
			}
			_, _, err := userconf.SetLine("store."+p.name, dir)
			return err
		})
		switch {
		case err != nil:
			say("note: could not save the store folder's path in %s (%v); later calls cannot find store %s.", userconf.Path(), err, p.name)
		case p.replaced != "":
			say("Saved the store folder's path in %s as store %s, replacing %s, which holds no store folder; later calls read it there.", userconf.Path(), p.name, p.replaced)
		default:
			say("Saved the store folder's path in %s as store %s; later calls read it there.", userconf.Path(), p.name)
		}
	}
	if p.cmd != "" && isSaved(p.name, dir) {
		if _, _, err := userconf.Save("cmd."+p.name, p.cmd); err != nil {
			say("note: could not save store %s's command in %s (%v).", p.name, userconf.Path(), err)
		} else {
			if p.oldCmd != "" && isOurs(cmdFile(p.oldCmd)) {
				_ = os.Remove(cmdFile(p.oldCmd))
			}
			if primaryCmdFree() {
				makeCmd(primaryCmd, "<command> … works in the primary store")
			}
			makeCmd(p.cmd, "<command> … works in store "+p.name)
		}
	}
	if p.name == "" && isSaved("", dir) && primaryCmdFree() {
		makeCmd(primaryCmd, "<command> … works in the only store")
	}
	stores, primary := registry()
	if p.primary {
		old := effectivePrimary(stores, primary)
		if _, _, err := userconf.Save("primary", p.name); err != nil {
			say("note: could not save the primary store in %s (%v).", userconf.Path(), err)
		} else if old != "" && old != p.name {
			say("Store %s is this machine's primary store now, in place of %s: a command that names no store works in it.", p.name, old)
		} else {
			say("Store %s is this machine's primary store: a command that names no store works in it.", p.name)
		}
		stores, primary = registry()
	}
	prim := effectivePrimary(stores, primary)
	if len(stores) >= 2 && prim == "" && p.withDir {
		say("This machine has %d stores and no primary store, so a command that names none is refused: add --store <name> after the command word, or make one the primary (topictree init --store <name> --host <its host name> --primary).", len(stores))
	}
	// what init prints from here on is about this store
	chosenCache = &chosenStore{dir: dir, name: p.name, primary: p.name != "" && p.name == prim, multi: len(stores) >= 2}
	printStore = ""
	if chosenCache.multi && p.name != "" {
		printStore = p.name
	}
}

// isSaved says whether the config file saves the store folder by that name.
func isSaved(name, dir string) bool {
	stores, _ := registry()
	for _, s := range stores {
		if s.name == name && filepath.Clean(s.dir) == filepath.Clean(dir) {
			return true
		}
	}
	return false
}

// storesLine is what status adds on a machine with two or more stores: the
// store it shows and the others.
func storesLine() string {
	c := chooseStore()
	if !c.multi {
		return ""
	}
	stores, primary := registry()
	prim := effectivePrimary(stores, primary)
	var others []storeEntry
	for _, s := range stores {
		if filepath.Clean(s.dir) != filepath.Clean(c.dir) {
			others = append(others, s)
		}
	}
	this := c.name
	if c.primary {
		this += " (primary)"
	}
	return fmt.Sprintf("store: %s; the other stores on this machine: %s (a command names one with --store <name> after its word)", this, storeList(others, prim))
}

// allReads are the reading commands --store all runs in each store; topic
// takes it for topic list only.
var allReads = map[string]bool{"now": true, "log": true, "find": true, "topic": true, "settings": true, "check": true, "status": true}

// runAll runs a reading command in each store of the machine, one after
// another, each under a line naming the store, by running this program once
// per store; the exit status is the highest of theirs.
func runAll(cmd string, rest []string) int {
	if !allReads[cmd] || (cmd == "topic" && (len(rest) == 0 || rest[0] != "list")) {
		die("--store all is taken by the reading commands (now, log, find, topic list, settings, check, status); %s names one store. Nothing written.", strings.TrimSpace("topictree "+cmd+" "+firstWord(rest)))
	}
	for _, a := range rest {
		if a == "--json" {
			die("--store all prints one store after another, and --json prints one document: name one store with --store <name>. Nothing written.")
		}
	}
	stores, primary := registry()
	if len(stores) == 0 {
		die("--store all names no store: no store is saved on this machine; topictree init --dir <folder> --host <name> --remote <url> --branch <branch> sets one up. Nothing written.")
	}
	prim := effectivePrimary(stores, primary)
	self, err := os.Executable()
	if err != nil {
		die("cannot run topictree once per store: %v. Nothing written.", err)
	}
	var localProblems []Problem
	var localSnapshot []byte
	if cmd == "check" && (len(rest) == 0 || (len(rest) == 1 && rest[0] == "--full")) {
		local := snapshotLocalCommands()
		localProblems = local.parse().problems
		localSnapshot, err = json.Marshal(local)
		if err != nil {
			die("cannot share the local commands file with the store checks: %v", err)
		}
	}
	code := 0
	for i, s := range stores {
		if i > 0 {
			fmt.Fprintln(std.out)
		}
		head := "== store " + s.name
		if s.name == "" {
			head = "== the store without a name"
		}
		if s.name != "" && s.name == prim {
			head += " (primary)"
		}
		fmt.Fprintf(std.out, "%s, %s\n", head, s.dir)
		args := append([]string{cmd}, rest...)
		if s.name != "" {
			args = append(args, storeOpt, s.name)
		}
		c := exec.Command(self, args...)
		c.Env = append(os.Environ(), storeDirEnv+"="+s.dir)
		c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
		if localSnapshot != nil {
			c.Env = append(c.Env, checkLocalCommandsEnv+"=1")
			c.Stdin = bytes.NewReader(localSnapshot)
		}
		if err := c.Run(); err != nil {
			n := 1
			if ee, ok := err.(*exec.ExitError); ok {
				n = ee.ExitCode()
			}
			if n > code {
				code = n
			}
		}
	}
	if len(localProblems) > 0 {
		fmt.Fprintln(std.out, "\n== local commands")
		var lines []string
		for _, p := range localProblems {
			lines = append(lines, escapeDisplay(p.String()))
		}
		printProblems(std.out, lines, localProblems, nil)
		code = max(code, 1)
	}
	return code
}

func firstWord(xs []string) string {
	if len(xs) > 0 && !strings.HasPrefix(xs[0], "-") {
		return xs[0]
	}
	return ""
}

// ---- each store's rules for assistants

// rulesCall says that this call is topictree rules, which always exits 0.
var rulesCall bool

// maxRulesLines is how long a store's rules file is meant to stay: what a
// session keeps in view.
const maxRulesLines = 200

// rulesPathOK says whether a rules: value names a file the store can hold.
func rulesPathOK(p string) bool {
	if p == "" || p == settingsFile || strings.HasPrefix(p, "/") || strings.Contains(p, "\\") || strings.HasSuffix(p, "/") {
		return false
	}
	for _, part := range strings.Split(p, "/") {
		if part == "" || part == "." || part == ".." || strings.HasPrefix(part, ".") {
			return false
		}
	}
	return true
}

// storeRules reads the store's rules as of HEAD: the settings' rules file and
// its content's id ("" when the store names none, or the file is not there),
// and the text topictree rules prints.
func storeRules() (path, id, text string) {
	name := chooseStore().name
	label := "This store"
	if name != "" {
		label = "Store " + name
	}
	head, _ := git("rev-parse", "--short", "HEAD")
	t, err := treeSource("HEAD")
	if err != nil {
		return "", "", label + " has no commit yet, so it has no rules.\n"
	}
	set := settingsAt(t)
	var b strings.Builder
	if set.Rules == "" {
		fmt.Fprintf(&b, "%s gives no rules file (rules: in %s names none); what it holds is under \"About this store\" in topictree settings.\n", label, settingsFile)
	}
	if len(set.About) > 0 {
		b.WriteString("About this store:\n")
		for _, l := range set.About {
			b.WriteString("  " + l + "\n")
		}
	}
	if set.Rules == "" {
		return "", "", b.String()
	}
	body, err := t.bytes(set.Rules)
	if err != nil {
		fmt.Fprintf(&b, "%s names %s as its rules file in %s, and the store holds no such file at commit %s; tell the user.\n", label, set.Rules, settingsFile, head)
		return set.Rules, "", b.String()
	}
	id, _ = git("rev-parse", "HEAD:"+set.Rules)
	fmt.Fprintf(&b, "%s's rules for assistants (%s at commit %s), which every write to it follows:\n", label, set.Rules, head)
	txt := strings.TrimRight(strings.ReplaceAll(string(body), "\r\n", "\n"), "\n")
	b.WriteString(txt + "\n")
	if n := strings.Count(txt, "\n") + 1; n > maxRulesLines {
		fmt.Fprintf(&b, "note: %s holds %d lines, more than the %d a store's rules keep to; tell the user, whose store shortens it.\n", set.Rules, n, maxRulesLines)
	}
	return set.Rules, id, b.String()
}

// sessionKey names the Claude Code session in use for the rules gate, from
// CLAUDE_CODE_SESSION_ID; "" outside a session.
func sessionKey() string {
	v := os.Getenv(claudeSessionVar)
	if v == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(v))
	return hex.EncodeToString(sum[:8])
}

// markRulesSeen records that this session was shown the rules whose content
// has the id given.
func (s *State) markRulesSeen(id string) {
	k := sessionKey()
	if k == "" || id == "" {
		return
	}
	dir := s.tt("rules-seen")
	if os.MkdirAll(dir, 0o755) == nil {
		_ = atomicfile.Write(filepath.Join(dir, k), []byte(id+"\n"), 0o644)
	}
}

// cmdRules is topictree rules: the store's rules for assistants, printed for
// a session, which then counts as shown them. It reads the store folder as it
// stands and fetches nothing.
func cmdRules(args []string) {
	if len(args) != 0 {
		die("usage: topictree rules [--store <name>]")
	}
	st.setup()
	_, id, text := storeRules()
	fmt.Fprint(std.out, text)
	st.markRulesSeen(id)
}

// rulesGate holds a write of a Claude Code session to a store with a rules
// file until the session was shown those rules as they stand at the commit
// the write builds on; the refusal shows them, so the write can be repeated.
// A call outside a session (a script, a scheduled job, a terminal) is not
// held, and neither is the user's confirmation of a kept write, nor a write a
// batch runs in its scratch worktree: the batch was held before it began.
func (s *State) rulesGate() {
	if mode != "" || sessionKey() == "" || s.scratch {
		return
	}
	path, id, text := storeRules()
	if path == "" || id == "" {
		return
	}
	if b, err := os.ReadFile(filepath.Join(s.tt("rules-seen"), sessionKey())); err == nil && strings.TrimSpace(string(b)) == id {
		return
	}
	s.markRulesSeen(id)
	c := chooseStore()
	where := "this store"
	if c.name != "" {
		where = "store " + c.name
	}
	how := ""
	if c.multi && !callStore.given {
		how = " (the primary store; no --store was given)"
	}
	die("this write goes to %s%s, whose current rules this session has not been shown yet. They follow, and now count as shown: repeat the write if %s is the store meant, keeping to them.\n%sNothing written.", where, how, where, text)
}

// machineRules are the permission entries for every store folder of the
// machine, the given one among them, each entry once.
func machineRules(copy string) permissionRules {
	dirs := []string{copy}
	stores, _ := registry()
	for _, s := range stores {
		if filepath.Clean(s.dir) != filepath.Clean(copy) {
			dirs = append(dirs, s.dir)
		}
	}
	var r permissionRules
	seen := map[string]bool{}
	add := func(list *[]string, xs []string) {
		for _, x := range xs {
			if !seen[x] {
				seen[x] = true
				*list = append(*list, x)
			}
		}
	}
	for _, d := range dirs {
		one := rulesFor(d)
		add(&r.Allow, one.Allow)
		add(&r.Ask, one.Ask)
		add(&r.Deny, one.Deny)
	}
	cmds := storeCmdsOf()
	var words []string
	for _, w := range cmds {
		words = append(words, w)
	}
	sort.Strings(words)
	words = append([]string{primaryCmd}, words...)
	for _, w := range words {
		if path, err := exec.LookPath(w); err != nil || !isOurs(path) {
			continue
		}
		one := shortCmdEntries(w)
		add(&r.Allow, one.Allow)
		add(&r.Ask, one.Ask)
	}
	return r
}

// ---- short commands

// primaryCmd is the short command of the primary store; each other store
// gets tt and its name's first letter (cmd.<name>=<word> in the config file).
const primaryCmd = "tt"

// reCmdWord is a word a short command can be.
var reCmdWord = regexp.MustCompile(`^[a-z][a-z0-9-]{0,19}$`)

// storeCmdsOf reads the short commands the config file names, by store.
func storeCmdsOf() map[string]string {
	out := map[string]string{}
	for k, v := range userconf.Read() {
		if strings.HasPrefix(k, "cmd.") && reCmdWord.MatchString(v) {
			out[strings.TrimPrefix(k, "cmd.")] = v
		}
	}
	return out
}

// calledAs reads the name this program was called by: tt is the primary
// store's command, which needs nothing; a store's short command names its
// store, as --store would.
func calledAs(argv0 string) {
	base := strings.TrimSuffix(strings.ToLower(filepath.Base(argv0)), ".exe")
	if base == "topictree" || base == primaryCmd || !reCmdWord.MatchString(base) {
		return
	}
	for name, word := range storeCmdsOf() {
		if word == base {
			callStore.name, callStore.given = name, true
			return
		}
	}
}

// linkDir is the folder the short commands go in: beside this program, its
// links resolved (TT_TEST_LINK_DIR, a test switch, names another).
func linkDir() string {
	if d := os.Getenv("TT_TEST_LINK_DIR"); d != "" {
		return d
	}
	self, err := os.Executable()
	if err != nil {
		return ""
	}
	if r, err := filepath.EvalSymlinks(self); err == nil {
		self = r
	}
	return filepath.Dir(self)
}

// selfPath is this program's own file, its links resolved.
func selfPath() string {
	self, err := os.Executable()
	if err != nil {
		return ""
	}
	if r, err := filepath.EvalSymlinks(self); err == nil {
		return r
	}
	return self
}

// cmdFile is where a short command's link lies.
func cmdFile(word string) string {
	if runtime.GOOS == "windows" {
		word += ".exe"
	}
	return filepath.Join(linkDir(), word)
}

// isOurs says whether a path is this program: a link to it, or a hard link.
func isOurs(p string) bool {
	self := selfPath()
	if self == "" {
		return false
	}
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		return false
	}
	a, err1 := os.Stat(r)
	b, err2 := os.Stat(self)
	return err1 == nil && err2 == nil && os.SameFile(a, b)
}

// cmdTaken says why a word cannot be a store's short command, "" when it can.
func cmdTaken(word, name string) string {
	switch {
	case !reCmdWord.MatchString(word) || word == "topictree" || word == "all":
		return "a short command is a word of lowercase letters, digits and hyphens, starting with a letter, at most 20 long, and not topictree"
	case word == primaryCmd:
		return primaryCmd + " is the primary store's command"
	}
	for other, w := range storeCmdsOf() {
		if w == word && other != name {
			return "it is store " + other + "'s command"
		}
	}
	if _, err := os.Lstat(cmdFile(word)); err == nil && !isOurs(cmdFile(word)) {
		return cmdFile(word) + " is there and is not topictree"
	}
	if p, err := exec.LookPath(word); err == nil && !isOurs(p) {
		return p + " on the PATH is another program"
	}
	return ""
}

// primaryCmdFree says whether tt can be made, or is topictree already.
func primaryCmdFree() bool {
	if _, err := os.Lstat(cmdFile(primaryCmd)); err == nil && !isOurs(cmdFile(primaryCmd)) {
		return false
	}
	if p, err := exec.LookPath(primaryCmd); err == nil && !isOurs(p) {
		return false
	}
	return true
}

// shortCmdLines are status's lines about the shown store's short commands
// (tt for the primary or only store, and a named store's own): one that is
// missing, unless the word finds this topictree elsewhere on the PATH, a file
// there that is not topictree, or a link to another file, each with what
// makes it again; and a link in place that the PATH passes over for another
// program of the same name.
func shortCmdLines(host string) []string {
	c := chooseStore()
	if c.dir == "" || !isSaved(c.name, c.dir) {
		return nil
	}
	if host == "" || !hostOK(host) {
		host = "<name>"
	}
	rerun := "topictree init --dir " + shellWords([]string{c.dir}) + " --host " + host
	var words []string
	if c.primary {
		words = append(words, primaryCmd)
	}
	if w := storeCmdsOf()[c.name]; c.name != "" && w != "" {
		words = append(words, w)
	}
	var out []string
	for _, w := range words {
		f := cmdFile(w)
		other := ""
		if w != primaryCmd {
			other = " (or " + rerun + " --cmd <word> gives the store another)"
		}
		fi, err := os.Lstat(f)
		switch {
		case err != nil:
			p, err := exec.LookPath(w)
			switch {
			case err == nil && isOurs(p): // the word works from elsewhere on the PATH
			case err == nil && w == primaryCmd:
				out = append(out, fmt.Sprintf("short command %s: missing from %s, and %s on the PATH is another program, so init does not make it; topictree works without it", w, filepath.Dir(f), p))
			case err == nil:
				out = append(out, fmt.Sprintf("short command %s: missing from %s, and %s on the PATH is another program, so init does not make it; choose another with %s --cmd <word>", w, filepath.Dir(f), p, rerun))
			default:
				out = append(out, fmt.Sprintf("short command %s: missing from %s; %s makes it again", w, filepath.Dir(f), rerun))
			}
		case isOurs(f):
			if p, err := exec.LookPath(w); err == nil && !isOurs(p) {
				out = append(out, fmt.Sprintf("short command %s: %s runs %s from the PATH, another program, not the link in %s", w, w, p, filepath.Dir(f)))
			}
		case fi.Mode()&os.ModeSymlink != 0:
			to, _ := os.Readlink(f)
			out = append(out, fmt.Sprintf("short command %s: %s is a link to %s, not to this topictree; remove the link, then %s makes it again%s", w, f, to, rerun, other))
		default:
			out = append(out, fmt.Sprintf("short command %s: %s is another file, not topictree; move it away, then %s makes it again%s", w, f, rerun, other))
		}
	}
	return out
}

// makeCmd puts a short command's link in place and says so; a link that is
// there already is kept.
func makeCmd(word, what string) {
	f := cmdFile(word)
	if isOurs(f) {
		return
	}
	self := selfPath()
	how := "a link"
	err := os.Symlink(self, f)
	if err != nil && runtime.GOOS == "windows" {
		// a symbolic link needs a right Windows gives few users: a hard link,
		// which an update of topictree leaves on the old program
		if err = os.Link(self, f); err == nil {
			how = "a hard link (after an update of topictree, run topictree init again to renew it)"
		}
	}
	if err != nil {
		say("note: could not make the command %s in %s (%v); %s works without it.", word, filepath.Dir(f), err, "topictree")
		return
	}
	say("Made the command %s, %s to topictree in %s: %s %s.", word, how, filepath.Dir(f), word, what)
}

// shortCmdEntries are the permission entries of a short command: as
// topictree's own, with the word in its place.
func shortCmdEntries(word string) permissionRules {
	r := rulesFor("")
	var out permissionRules
	for _, a := range r.Allow {
		if suffix, ok := strings.CutPrefix(a, "Bash(topictree "); ok {
			out.Allow = append(out.Allow, "Bash("+word+" "+suffix)
		}
	}
	for _, a := range r.Ask {
		if suffix, ok := strings.CutPrefix(a, "Bash(topictree "); ok {
			out.Ask = append(out.Ask, "Bash("+word+" "+suffix)
		}
	}
	return out
}

// ---- deinit

// leaveBlockers lists what deleting the store folder would lose: what the
// guide's steps for leaving a machine name, as status and worktree list show
// it.
func (s *State) leaveBlockers() []string {
	var out []string
	if n := pendingCount(s.remoteRef()); n != "0" && n != "" {
		out = append(out, n+" commit(s) not pushed")
	}
	if n := len(s.proposals()); n > 0 {
		out = append(out, fmt.Sprintf("%d proposal(s) waiting", n))
	}
	if n := len(s.asides()); n > 0 {
		out = append(out, fmt.Sprintf("%d version(s) set aside by resolve", n))
	}
	if _, ok := s.readJournal(); ok || exists(s.tt("placing")) {
		out = append(out, "an interrupted write or sync to finish")
	}
	if st, _ := git("-c", "core.fsmonitor=false", "status", "--porcelain", "--untracked-files=all"); st != "" {
		out = append(out, "uncommitted changes in the store folder")
	}
	// a pull-request branch pushed waits on the host, and holds nothing back;
	// one not pushed yet is counted with the other branches
	held := map[string]bool{s.branch: true}
	for _, w := range s.worktrees() {
		held[w.branch] = true
		switch {
		case !exists(w.path) || w.gitdir == "":
		default:
			if o, _ := w.git("status", "--porcelain"); o != "" {
				out = append(out, "worktree "+w.name+" has uncommitted changes")
			}
			if n, err := w.git("rev-list", "--count", "HEAD", "--not", "--remotes"); err == nil && n != "0" {
				out = append(out, "worktree "+w.name+" has "+n+" commit(s) on no branch of the remote")
			}
		}
	}
	if refs, err := git("for-each-ref", "--format=%(refname:short)", "refs/heads/"); err == nil {
		for _, b := range strings.Split(refs, "\n") {
			if b == "" || held[b] {
				continue
			}
			if n, err := git("rev-list", "--count", "refs/heads/"+b, "--not", "--remotes"); err == nil && n != "0" {
				out = append(out, "branch "+b+" has "+n+" commit(s) on no branch of the remote")
			}
		}
	}
	return out
}

// cmdDeinit is topictree deinit [--store <name>]: it takes a store off this
// machine. It refuses while the store folder holds work the remote lacks; it
// takes the store out of TopicTree's config file, removes its short command,
// its skill and its permission entries, and, with the machine's last store,
// what the stores share (topictree's entries, the shared skill, tt). It
// deletes no folder: what is left to delete by hand, and to do on the host,
// it prints.
func cmdDeinit(args []string) {
	if len(args) != 0 {
		die("usage: topictree deinit [--store <name>]")
	}
	c := chooseStore()
	if c.err != "" {
		die("%s", c.err)
	}
	if c.dir == "" {
		die("no store is saved on this machine, so there is none to take off. Nothing changed.")
	}
	if c.from == storeDirEnv {
		die("deinit takes off a store this machine saves in TopicTree's config file. Nothing changed.")
	}
	dir := filepath.Clean(c.dir)
	what := "the store at " + dir
	if c.name != "" {
		what = "store " + c.name
	}
	present := isStoreFolder(dir)
	var prs []*prBranchInfo
	if present {
		needGit()
		st.copy = dir
		st.setup()
		if b := st.leaveBlockers(); len(b) > 0 {
			die("%s is not taken off this machine yet: its store folder holds %s, which deleting the folder would lose. topictree status and topictree worktree list show them: push, confirm or discard, redo and drop, or check in each first. Nothing changed.", what, strings.Join(b, "; "))
		}
		prs = st.prBranches()
		st.cleanup()
	}
	stores, primary := registry()
	word := storeCmdsOf()[c.name]
	err := userconf.With(func() error {
		keys := []string{"store_dir"}
		if c.name != "" {
			keys = []string{"store." + c.name, "cmd." + c.name}
			if primary == c.name {
				keys = append(keys, "primary")
			}
		}
		for _, k := range keys {
			if k == "store_dir" {
				if v := userconf.Read()["store_dir"]; filepath.Clean(v) != dir {
					continue
				}
			}
			if _, err := userconf.DropLine(k); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		die("could not take %s out of %s: %v. Nothing changed.", what, userconf.Path(), err)
	}
	say("Took %s out of %s.", what, userconf.Path())
	last := len(stores) <= 1
	if c.name != "" && c.name == primary && len(stores) > 2 {
		say("It was the primary store: a command that names no store is refused until another is made the primary (topictree init --store <name> --host <its host name> --primary).")
	}
	if word != "" && isOurs(cmdFile(word)) && os.Remove(cmdFile(word)) == nil {
		say("Removed the command %s (%s).", word, cmdFile(word))
	}
	if last && isOurs(cmdFile(primaryCmd)) && os.Remove(cmdFile(primaryCmd)) == nil {
		say("Removed the command %s (%s).", primaryCmd, cmdFile(primaryCmd))
	}
	deinitClaude(dir, c.name, word, last)
	say("Left for the user to do by hand:")
	if present {
		say("  delete the store folder %s, and %s.worktrees and %s.key where they are there;", dir, dir, dir)
	} else {
		say("  the store folder %s is gone already; delete %s.worktrees and %s.key where they are there;", dir, dir, dir)
	}
	say("  on GitHub, remove the store folder's deploy key from the repository's settings, if it has one;")
	if len(prs) > 0 {
		say("  %d pull-request branch(es) wait for the user's merge on the host: merge or close each request there.", len(prs))
	} else {
		say("  a pull request it made that waits on the host is merged or closed there.")
	}
}

// deinitClaude takes the store's skill and permission entries out of Claude
// Code's config folder, and, with the last store, what the stores share.
func deinitClaude(dir, name, word string, last bool) {
	d := claudeDir()
	if d == "" || !isDir(d) {
		return
	}
	one := rulesFor(dir)
	shared := sharedRules()
	drop := permissionRules{}
	for _, a := range one.Deny {
		if !slices.Contains(shared.Deny, a) {
			drop.Deny = append(drop.Deny, a)
		}
	}
	for _, a := range one.Allow {
		if strings.HasPrefix(a, "Read(") || strings.HasPrefix(a, "Edit(") {
			drop.Allow = append(drop.Allow, a)
		}
	}
	if word != "" {
		w := shortCmdEntries(word)
		drop.Allow, drop.Ask = append(drop.Allow, w.Allow...), append(drop.Ask, w.Ask...)
	}
	if last {
		// The shared rules (including the local commands and config file Edit
		// rules) go with the last store.
		drop.Allow, drop.Ask = append(drop.Allow, one.Allow...), append(drop.Ask, shared.Ask...)
		drop.Deny = append(drop.Deny, shared.Deny...)
		w := shortCmdEntries(primaryCmd)
		drop.Allow, drop.Ask = append(drop.Allow, w.Allow...), append(drop.Ask, w.Ask...)
	}
	f := filepath.Join(d, "settings.json")
	unlock, err := lockSettings(f)
	if err != nil {
		say("note: could not take the store's permission entries out of %s (%v); the user removes them.", f, err)
		return
	}
	defer unlock()
	removeStoreSkills(d, dir, name, last)
	gone, backup, err := editSettingsLocked(f, drop, true)
	switch {
	case err != nil:
		say("note: could not take the store's permission entries out of %s (%v); the user removes them.", f, err)
	case len(gone) > 0:
		say("Claude Code: took out of the permissions lists of %s:", f)
		for _, g := range gone {
			say("  %s", g)
		}
		if backup != "" {
			say("The file as it was is kept in %s.", backup)
		}
	}
}

// ---- what another store holds

// elsewhere names the machine's other stores that hold what a refusal says
// this store lacks: a topic of their tree, a page kind they declare, or a
// record or page with that id. It reads each other store folder as it stands
// and fetches nothing; on a machine with one store it reads nothing.
func elsewhere(what, value string) []string {
	c := chooseStore()
	if !c.multi || value == "" {
		return nil
	}
	stores, _ := registry()
	var out []string
	for _, s := range stores {
		if s.name == "" || filepath.Clean(s.dir) == filepath.Clean(c.dir) || !isStoreFolder(s.dir) {
			continue
		}
		if storeHolds(s, what, value) {
			out = append(out, s.name)
		}
	}
	return out
}

// storeHolds says whether one other store holds a topic, a page kind or an id.
func storeHolds(s storeEntry, what, value string) bool {
	switch what {
	case "id":
		_, _, err := gitCmd(0, nil, "-C", s.dir, "grep", "-q", "-E", "-e", "^id: "+regexp.QuoteMeta(value)+"$", "HEAD", "--")
		return err == nil
	case "kind", "topic":
		self := selfPath()
		args := []string{"help", "add", value, storeOpt, s.name}
		if what == "topic" {
			args = []string{"topic", "list", storeOpt, s.name}
		}
		cmd := exec.Command(self, args...)
		// the other store as it stands: no fetch, and no session's gate
		cmd.Env = append(os.Environ(), storeDirEnv+"="+s.dir, "TT_STALE=315360000")
		out, err := cmd.Output()
		if what == "kind" {
			return err == nil
		}
		if err != nil {
			return false
		}
		for _, l := range strings.Split(string(out), "\n") {
			l = strings.TrimSpace(l)
			for _, sep := range []string{": ", " - "} {
				if n, _, ok := strings.Cut(l, sep); ok && n == value {
					return true
				}
			}
		}
	}
	return false
}

// elsewhereNote is what a refusal adds when another store holds what this
// one lacks: which store, and that the item goes there with its --store, not
// into this store.
func elsewhereNote(what, value string) string {
	in := elsewhere(what, value)
	if len(in) == 0 {
		return ""
	}
	names := strings.Join(in, ", ")
	opt := storeOpt + " " + in[0]
	switch what {
	case "topic":
		return fmt.Sprintf(" '%s' is a topic of store %s: if the item belongs there, give %s after the command word; do not add the topic to this store.", value, names, opt)
	case "kind":
		return fmt.Sprintf(" Store %s declares the kind '%s': if the page belongs there, give %s after the command word.", names, value, opt)
	}
	return fmt.Sprintf(" Store %s holds %s: give %s after the command word.", names, value, opt)
}

// quoted is the first text in single quotes in a problem's message.
func quoted(msg string) string {
	if _, rest, ok := strings.Cut(msg, "'"); ok {
		if v, _, ok := strings.Cut(rest, "'"); ok {
			return v
		}
	}
	return ""
}
