package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"topictree/internal/atomicfile"
	"topictree/internal/gitrun"
	"topictree/internal/userconf"
)

// Several stores on one machine. TopicTree's config file has a section per
// store folder, named by the store's own name, the name: of its
// topictree.yaml ([store "<name>"] with folder = <folder>); a store whose
// topictree.yaml gives no name is store main. With two or more stores, the
// primary store (primary = <name>) is the one a call uses when it names none;
// until one is set, a call that names no store is refused. A call names a
// store with --store <name> after its command word, so that an option never
// stands before the word a permission entry matches.

// storeEntry is one store the config file names.
type storeEntry struct {
	name string // never "" for a store of the config file
	dir  string
}

// storeOpt is the option that names a store.
const storeOpt = "--store"

// callStore is the store the call named with --store.
var callStore struct {
	name  string
	given bool
}

// configWarned is set once the config file's warnings were printed.
var configWarned bool

// loadConfig reads the config file, printing what it found odd on standard
// error once per run.
func loadConfig() *userconf.File {
	f := userconf.Load()
	warnConfig(func() *userconf.File { return f })
	return f
}

// registry reads the stores the config file names, by name, and the primary
// store's name as written.
func registry() (stores []storeEntry, primary string) {
	if userconf.Path() == "" {
		return nil, ""
	}
	f := loadConfig()
	return storesOf(f), f.Primary()
}

// storesOf lists the stores of a config file that have a folder.
func storesOf(f *userconf.File) []storeEntry {
	var stores []storeEntry
	for _, s := range f.Stores() {
		if s.Folder != "" {
			stores = append(stores, storeEntry{s.Name, filepath.Clean(s.Folder)})
		}
	}
	return stores
}

// storeFrom is where a store's folder path came from, for messages: its
// section, or the old key a file from before 0.14.0 gave it in.
func storeFrom(name string) string {
	if k := loadConfig().FolderKey(name); k != "" {
		return k + " in " + userconf.Path() + `, read as [store "` + name + `"]`
	}
	return `[store "` + name + `"] in ` + userconf.Path()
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
	name      string // the store's name; "" only for a folder the switch names that the config file does not
	primary   bool   // the machine's primary store (or its one store)
	multi     bool   // the machine has two or more stores
	err       string // why no store can be chosen
}

var chosenCache *chosenStore

// printStore is the name printed commands carry: set once the call's store
// is chosen, and only on a machine with two or more stores.
var printStore string

// effectivePrimary is the primary store's name: its one store's, or the
// primary line's while it names a store of the config file.
func effectivePrimary(stores []storeEntry, primary string) string {
	if len(stores) == 1 {
		return stores[0].name
	}
	for _, s := range stores {
		if s.name == primary {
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
		if facts.store == "" && chosenCache.err == "" && chosenCache.dir != "" {
			stores, _ := registry()
			noteStore(*chosenCache, stores)
		}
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
		noteStore(c, stores)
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
			if s.name == callStore.name {
				c.dir, c.from, c.name = s.dir, storeFrom(s.name), s.name
				c.primary = s.name == prim
				c.refuseTwoFolders()
				return c
			}
		}
		switch {
		case len(stores) == 0:
			c.err = fmt.Sprintf("--store %s names no store: no store is saved on this machine; topictree init --dir <folder> --host <name> --remote <url> --branch <branch> sets one up. Nothing written.", callStore.name)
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
		c.from = storeFrom(s.name)
		c.refuseTwoFolders()
		return c
	}
	for _, s := range stores {
		if s.name == prim {
			c.dir, c.name, c.primary = s.dir, s.name, true
			c.from = storeFrom(s.name) + ", the primary store"
			c.refuseTwoFolders()
			return c
		}
	}
	c.err = fmt.Sprintf("this machine has %d stores (%s) and no primary store, so a command that names none is refused: add --store <name> after the command word (topictree settings --store <name> says what a store is for), or make one the primary: topictree init --store <name> --host <its host name> --primary. Nothing written.", len(stores), storeList(stores, ""))
	return c
}

// refuseTwoFolders refuses the chosen store when a hand-edited config file
// gives it two different folders.
func (c *chosenStore) refuseTwoFolders() {
	if why := twoFolders(c.name); why != "" {
		c.err = why + " Nothing written."
		c.dir, c.from = "", ""
	}
}

// twoFolders is "" or the refusal of a store a hand-edited config file gives
// two different folders, without its closing sentence.
func twoFolders(name string) string {
	if why := loadConfig().StoreErr(name); why != "" {
		return why + "; keep one folder line in its section."
	}
	return ""
}

// storeList names the stores with their folders, the primary marked.
func storeList(stores []storeEntry, prim string) string {
	var out []string
	for _, s := range stores {
		n := "store " + s.name
		if s.name == prim {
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

// subWords are the words each command's forms in help take next, which a
// printed command keeps before --store. Any other word after a command belongs
// to the sentence around it ("topictree sync pushes it").
var subWords = sync.OnceValue(func() map[string]map[string]bool {
	words := map[string]map[string]bool{}
	for _, e := range helpTable {
		for _, form := range e.Forms {
			cmd, rest, _ := strings.Cut(form, " ")
			for strings.HasPrefix(rest, "[") {
				_, after, ok := strings.Cut(rest, "] ")
				if !ok {
					break
				}
				rest = after
			}
			next, _, _ := strings.Cut(rest, " ")
			for _, w := range strings.Split(next, "|") {
				if !reSubWord.MatchString(w) {
					continue
				}
				if words[cmd] == nil {
					words[cmd] = map[string]bool{}
				}
				words[cmd][w] = true
			}
		}
	}
	return words
})

var reSubWord = regexp.MustCompile("^[a-z][a-z-]*$")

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
		if next != "" && subWords()[cmd][next[1:]] {
			at = m[7] // after its sub-command or built-in kind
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

// heldNoStoreAt says whether the folder init sets up held no store folder
// before the run. The default placement has no folder yet (dir is empty, and
// a path read from the working folder would be that folder's): it always
// clones into a new one.
func heldNoStoreAt(dir string, deflt bool) bool {
	return deflt || !isStoreFolder(dir)
}

// resetConfirmAt writes confirm_commands = on into each section that saves
// dir with another value, for init on a folder that held no store folder: a
// value there was given for an earlier folder. Init calls it before it sets
// the folder up (topictree.host), so that a run stopped before save cannot
// leave that value honoured for the new folder, with nothing to reset it when
// init runs again. It returns the value it replaced, "" when it changed
// nothing, and the backup a conversion of the file made.
func resetConfirmAt(dir string) (was, backup string, err error) {
	if userconf.Path() == "" {
		return "", "", nil
	}
	stale := func(s userconf.Store) bool {
		return s.Folder != "" && filepath.Clean(s.Folder) == filepath.Clean(dir) &&
			s.ConfirmCommands != "" && s.ConfirmCommands != "on"
	}
	need := false
	for _, s := range userconf.Load().Stores() {
		need = need || stale(s)
	}
	if !need {
		return "", "", nil // the file is not written, nor converted
	}
	backup, err = userconf.Update(func(f *userconf.File) error {
		was = ""
		for _, s := range f.Stores() {
			if stale(s) {
				if was == "" {
					was = s.ConfirmCommands
				}
				s.ConfirmCommands = "on"
				f.PutStore(s)
			}
		}
		return nil
	})
	if err != nil {
		was = ""
	}
	return was, backup, err
}

// initPlan is what init keeps in the config file for the store folder it
// sets up, decided before anything changes.
type initPlan struct {
	name     string // the store's name: its topictree.yaml's, main for none
	unnamed  bool   // its topictree.yaml gives no name
	withDir  bool   // init --dir: the folder's path is saved
	primary  bool   // init --primary
	replaced string // the folder of a store that is gone, whose section the new one takes
	cmd      string // the store's short command
	oldCmd   string // the short command it had, when --cmd gives another
	rename   string // the name the folder is saved under, when its topictree.yaml now names it another
	cmdNote  string // why the store gets no short command, when its default word is taken
	cmdKept  bool   // the store keeps its saved word, whose link init does not make
	saved    bool   // the folder is saved already: init runs on it again
	// heldNoStore: the folder held no store folder before this run began (no
	// clone, no setup yet); not the clone a run makes. Its section is written
	// fresh, confirm_commands = on, a short command kept.
	heldNoStore bool
	// confirmWas: the confirm_commands value resetConfirmAt replaced before
	// the folder was set up, said by save.
	confirmWas string
}

// planInit decides how init registers the store folder dir, whose
// topictree.yaml gives yamlName ("" for a store called main; nameRead false
// when the file could not be read, so a saved name is never changed), and refuses what
// would put a registered store out of the config file: a second store is
// added by its name beside the first, and a name or a folder is registered
// once.
func planInit(dir string, withDir bool, yamlName string, nameRead, primary, fresh bool, cmdWord, cmdLeft string) initPlan {
	name := storeName(yamlName)
	p := initPlan{name: name, unnamed: yamlName == "", withDir: withDir, primary: primary}
	left := " Nothing changed."
	if fresh {
		left = " The clone is left there."
	}
	if why := twoFolders(name); why != "" {
		die("%s%s", why, left)
	}
	stores, _ := registry()
	// a folder saved under another name than its topictree.yaml's now is
	// renamed: the name was added, changed or taken out
	for _, s := range stores {
		if nameRead && filepath.Clean(s.dir) == filepath.Clean(dir) && s.name != name {
			p.rename = s.name
		}
	}
	if p.rename != "" {
		if why := twoFolders(p.rename); why != "" {
			die("%s%s", why, left)
		}
	}
	if withDir || p.rename != "" || isSaved(name, dir) {
		if cmdLeft == "" {
			cmdLeft = left
		}
		p.saved = p.rename != "" || isSaved(name, dir)
		p.planCmd(cmdWord, cmdLeft) // a folder the switch names gets no short command
	}
	if !withDir && p.rename == "" {
		if primary && !isSaved(name, dir) {
			die("--primary makes a store this machine has saved the primary store, and store %s is not saved here; run topictree init --dir %s --host <name> --primary.%s", name, shellWords([]string{dir}), left)
		}
		return p
	}
	for _, s := range stores {
		if filepath.Clean(s.dir) == filepath.Clean(dir) || s.name != name {
			continue
		}
		if !isStoreFolder(s.dir) {
			p.replaced = s.dir
			continue
		}
		if p.rename != "" {
			now := "now names it " + name
			if yamlName == "" {
				now = "now gives it no name, which makes it store main"
			}
			die("store %s's %s %s, and store %s is saved on this machine at %s already, and a machine holds a store once; take that one off first (topictree deinit --store %s), then run topictree init again.%s", p.rename, settingsFile, now, name, s.dir, name, left)
		}
		die("store %s is saved on this machine at %s already, and a machine holds a store once; to use %s instead, take the other off first: topictree deinit --store %s.%s", name, s.dir, dir, name, left)
	}
	return p
}

// planCmd chooses the store's short command: --cmd's word, the one it has,
// or tt and its name's first letter; a word another store or program has is
// refused, except the default word of a saved store with no command saved
// (one an older version saved, init run on it again), which is left unmade
// with a note.
func (p *initPlan) planCmd(word, left string) {
	had := storeCmdsOf()[p.name]
	given := word != ""
	if !given {
		word = had
	}
	if p.rename != "" {
		// a renamed store keeps a command chosen with --cmd; the one made
		// from its old name is made again from the new
		had = storeCmdsOf()[p.rename]
		if !given {
			word = had
			if had == primaryCmd+p.rename[:1] {
				word = ""
			}
		}
	}
	if word == "" {
		word = primaryCmd + p.name[:1]
	}
	if why := cmdTaken(word, p.name, p.rename); why != "" {
		if given {
			die("--cmd %s cannot be store %s's command: %s.%s", word, p.name, why, left)
		}
		if !given && had != "" && word == had {
			// the store's saved word stays; only the link is not made
			if strings.HasSuffix(why, " on the PATH is another program") {
				p.cmdNote = fmt.Sprintf("note: store %s keeps its short command %s, and %s, so %s runs that one; init makes no link (choose another with --cmd <word>).", p.name, word, why, word)
				p.cmdKept = true
				return
			}
			if strings.HasSuffix(why, " is there and is not topictree") {
				p.cmdNote = fmt.Sprintf("note: store %s keeps its short command %s, and %s; init makes no link (choose another with --cmd <word>).", p.name, word, why)
				p.cmdKept = true
				return
			}
		}
		if had == "" && p.saved {
			p.cmdNote = fmt.Sprintf("note: store %s's short command would be %s, and %s; init makes none (choose one with --cmd <word>).", p.name, word, why)
			return
		}
		die("store %s's short command would be %s, and %s: choose another with --cmd <word>.%s", p.name, word, why, left)
	}
	p.cmd = word
	if had != "" && had != word {
		p.oldCmd = had
	}
}

// save writes the plan into the config file and says what it saved; the
// call's store is then the folder init set up. A store's new section gets
// confirm_commands = on; a section that has it keeps its value, except one
// written fresh, which gets on again with only its short command kept: a gone
// store's section taken over for a new folder, a section with no folder line
// taken over (init --dir), and the section of a folder that held no store
// folder before the run (heldNoStore). The old value is said, also when
// resetConfirmAt set it on before the folder was set up (confirmWas).
func (p initPlan) save(dir string) {
	oldPrim := effectivePrimary(registry())
	saved := false
	takenAt := ""
	wasConfirm := ""  // the section's confirm_commands when a fresh write left it not on
	noFolder := false // the section taken over had no folder line
	backup, err := userconf.Update(func(f *userconf.File) error {
		wasConfirm, noFolder = "", false
		cur, ok := f.Store(p.name)
		folderless := ok && cur.Folder == ""
		// planInit found the name free, saved at dir, or saved at p.replaced,
		// a folder that is gone; another init may have saved it elsewhere
		// meanwhile, and that store is kept. A section with no folder line
		// holds nothing to keep.
		if ok && !folderless && (p.withDir || p.rename != "") &&
			filepath.Clean(cur.Folder) != filepath.Clean(dir) &&
			(p.replaced == "" || filepath.Clean(cur.Folder) != filepath.Clean(p.replaced)) {
			takenAt = cur.Folder
			if p.rename != "" {
				return errRenameTaken
			}
			return errNameTaken
		}
		if p.rename != "" {
			if old, ok := f.Store(p.rename); ok && filepath.Clean(old.Folder) == filepath.Clean(dir) {
				if p.replaced != "" || folderless {
					f.RemoveStore(p.name)
				}
				if !f.RenameStore(p.rename, p.name) {
					return errRenameTaken // another init saved the new name meanwhile
				}
			}
		}
		cur, ok = f.Store(p.name)
		fresh := false // the section is written anew: only its short command is kept
		switch {
		case p.withDir:
			switch {
			case ok && cur.Folder == "":
				noFolder, fresh = true, true
			case ok && p.replaced != "" && filepath.Clean(cur.Folder) == filepath.Clean(p.replaced):
				// the gone store's section, taken over for a folder that may
				// hold another repository
				fresh = true
			case ok && p.heldNoStore && filepath.Clean(cur.Folder) == filepath.Clean(dir):
				fresh = true
			}
			if !ok {
				cur = userconf.Store{Name: p.name, ConfirmCommands: "on"}
			}
			cur.Folder = dir
		case !ok || filepath.Clean(cur.Folder) != filepath.Clean(dir):
			return nil // init without --dir on a folder the file does not save
		default:
			fresh = p.heldNoStore
		}
		if fresh {
			if cur.ConfirmCommands != "" && cur.ConfirmCommands != "on" {
				wasConfirm = cur.ConfirmCommands
			}
			cur = userconf.Store{Name: p.name, Folder: dir, Command: cur.Command, ConfirmCommands: "on"}
		}
		saved = true
		if p.cmd != "" {
			cur.Command = p.cmd
		}
		if fresh {
			f.PutStoreFresh(cur)
		} else {
			f.PutStore(cur)
		}
		if p.primary {
			f.SetPrimary(p.name)
		}
		return nil
	})
	switch {
	case errors.Is(err, errNameTaken):
		say("note: store %s was not saved: store %s is saved in %s at %s now; nothing was written there.%s", p.name, p.name, userconf.Path(), takenAt, keptBackup(backup))
		saved = false
	case errors.Is(err, errRenameTaken):
		say("note: store %s was not renamed to store %s: store %s is saved in %s now; nothing was written there.%s", p.rename, p.name, p.name, userconf.Path(), keptBackup(backup))
		saved = false
	case err != nil:
		say("note: could not save store %s in %s (%v); later calls cannot find it there.%s", p.name, userconf.Path(), err, keptBackup(backup))
		saved = false
	default:
		saidConverted(backup)
	}
	switch {
	case saved && p.rename != "":
		say("Renamed store %s to store %s in %s, as its %s names it now; the folder stays at %s.", p.rename, p.name, userconf.Path(), settingsFile, dir)
	case saved && p.withDir:
		switch {
		case noFolder:
			say("Saved the store folder's path in %s as store %s, replacing a section with no folder line; later calls read it there.", userconf.Path(), p.name)
		case p.replaced != "":
			say("Saved the store folder's path in %s as store %s, replacing %s, which holds no store folder; later calls read it there.", userconf.Path(), p.name, p.replaced)
		default:
			say("Saved the store folder's path in %s as store %s; later calls read it there.", userconf.Path(), p.name)
		}
	}
	if wasConfirm == "" || !saved {
		wasConfirm = p.confirmWas // set on already, whether or not save wrote now
	}
	if wasConfirm != "" {
		say("confirm_commands is on again for the new folder (it was %s).", escapeDisplay(wasConfirm))
	}
	if saved && p.cmdNote != "" {
		say("%s", p.cmdNote)
	}
	// tt is made or renewed also when the store keeps a word whose link
	// init does not make
	if saved && (p.cmd != "" || p.cmdKept) {
		if p.oldCmd != "" && isOurs(cmdFile(p.oldCmd)) {
			_ = os.Remove(cmdFile(p.oldCmd))
		}
		if primaryCmdFree() {
			makeCmd(primaryCmd, "<command> … works in the primary store")
		}
		if p.cmd != "" {
			makeCmd(p.cmd, "<command> … works in store "+p.name)
		}
	}
	stores, primary := registry()
	if saved && p.primary {
		if oldPrim != "" && oldPrim != p.name && oldPrim != p.rename {
			say("Store %s is this machine's primary store now, in place of store %s: a command that names no store works in it.", p.name, oldPrim)
		} else {
			say("Store %s is this machine's primary store: a command that names no store works in it.", p.name)
		}
	}
	prim := effectivePrimary(stores, primary)
	if len(stores) >= 2 && prim == "" && p.withDir {
		say("This machine has %d stores and no primary store, so a command that names none is refused: add --store <name> after the command word, or make one the primary (topictree init --store <name> --host <its host name> --primary).", len(stores))
	}
	// what init prints from here on is about this store
	name := p.name
	if !isSaved(p.name, dir) && p.unnamed {
		name = "" // a folder the switch names, as chooseStore has it
	}
	chosenCache = &chosenStore{dir: dir, name: name, primary: name != "" && name == prim, multi: len(stores) >= 2}
	noteStore(*chosenCache, stores)
	printStore = ""
	if chosenCache.multi && name != "" {
		printStore = name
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
	others, prim := otherStores(c)
	this := c.name
	if c.primary {
		this += " (primary)"
	}
	return fmt.Sprintf("store: %s; the other stores on this machine: %s (a command names one with --store <name> after its word)", this, storeList(others, prim))
}

func otherStores(c chosenStore) (others []storeEntry, primary string) {
	stores, primary := registry()
	for _, s := range stores {
		if filepath.Clean(s.dir) != filepath.Clean(c.dir) {
			others = append(others, s)
		}
	}
	return others, effectivePrimary(stores, primary)
}

// allReads are the reading commands --store all runs in each store; topic
// takes it for topic list only.
var allReads = map[string]bool{"now": true, "log": true, "find": true, "topic": true, "settings": true, "check": true, "status": true}

// runAll runs a reading command in each store of the machine, one after
// another, each under a heading, by running this program once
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
	facts.store = "all"
	l := layoutOf(std.out)
	code := 0
	for _, s := range stores {
		label := s.name
		if s.name == prim {
			label += "  [primary]"
		}
		fmt.Fprintln(std.out, "\n"+l.heading(fmt.Sprintf("store %s  %s", escapeDisplayWithTabs(label), escapeDisplayWithTabs(s.dir))))
		args := append(append([]string{cmd}, rest...), storeOpt, s.name)
		c := exec.Command(self, args...)
		c.Env = internalEnv(append(os.Environ(), storeDirEnv+"="+s.dir))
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
		fmt.Fprintln(std.out, "\n"+l.heading("local commands"))
		var lines []string
		for _, p := range localProblems {
			lines = append(lines, escapeDisplay(p.String()))
		}
		printProblems(std.out, lines, localProblems, nil, false)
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
	if copy != "" {
		copy = filepath.Clean(copy)
	}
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
// gets tt and its name's first letter (command = <word> in its section of
// the config file).
const primaryCmd = "tt"

// reCmdWord is a word a short command can be.
var reCmdWord = regexp.MustCompile(`^[a-z][a-z0-9-]{0,19}$`)

// storeCmdsOf reads the short commands the config file names, by store.
func storeCmdsOf() map[string]string {
	out := map[string]string{}
	for _, s := range loadConfig().Stores() {
		if reCmdWord.MatchString(s.Command) {
			out[s.Name] = s.Command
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

// programFile is the file of the topictree program this call runs (see
// programFileOf), "" when it cannot be told.
func programFile() string { return programFileOf(selfPath()) }

// programFileOf is the program file of the program at self: self, or, for a
// short command that is a file of its own (a hard link on Windows), the
// topictree file beside it that it is.
func programFileOf(self string) string {
	if self == "" {
		return ""
	}
	if p := filepath.Join(filepath.Dir(self), binaryName()); p != self && samePathFile(p, self) {
		return p
	}
	return self
}

// shortCmdWords are tt and the short commands the config file names, sorted.
func shortCmdWords() []string {
	var words []string
	if userconf.Path() != "" {
		for _, w := range storeCmdsOf() {
			if w != primaryCmd && !slices.Contains(words, w) {
				words = append(words, w)
			}
		}
	}
	sort.Strings(words)
	return append([]string{primaryCmd}, words...)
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

// windowsLinks says whether short commands are hard links that an update
// leaves on the old program (a test sets it to run that on any system).
var windowsLinks = runtime.GOOS == "windows"

// staleOurs says whether a file is a short command left on another version of
// topictree, which init renews: on Windows, a regular topictree binary that
// is not this one.
func staleOurs(f string) bool {
	return windowsLinks && isTopicTreeBinary(f) && !isOurs(f)
}

// samePathFile says whether two paths are the same file, however each is
// spelled; a path that cannot be read is not.
func samePathFile(a, b string) bool {
	x, err1 := os.Stat(a)
	y, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(x, y)
}

// cmdTaken says why a word cannot be a store's short command, "" when it can.
func cmdTaken(word string, names ...string) string {
	switch {
	case !reCmdWord.MatchString(word) || word == "topictree" || word == "all":
		return "a short command is a word of lowercase letters, digits and hyphens, starting with a letter, at most 20 long, and not topictree"
	case word == primaryCmd:
		return primaryCmd + " is the primary store's command"
	}
	for other, w := range storeCmdsOf() {
		if w == word && !slices.Contains(names, other) {
			return "it is store " + other + "'s command"
		}
	}
	if _, err := os.Lstat(cmdFile(word)); err == nil && !isOurs(cmdFile(word)) && !staleOurs(cmdFile(word)) {
		return cmdFile(word) + " is there and is not topictree"
	}
	if p, err := exec.LookPath(word); err == nil && !isOurs(p) && !(samePathFile(p, cmdFile(word)) && staleOurs(p)) {
		return p + " on the PATH is another program"
	}
	return ""
}

// shadowedOnPath gives the path of another program that the PATH finds for a
// word before (or instead of) its link f, "" when there is none.
func shadowedOnPath(word, f string) string {
	p, err := exec.LookPath(word)
	if err == nil && !isOurs(p) && !samePathFile(p, f) {
		return p
	}
	return ""
}

// primaryCmdFree says whether tt can be made, or is topictree already.
func primaryCmdFree() bool {
	if _, err := os.Lstat(cmdFile(primaryCmd)); err == nil && !isOurs(cmdFile(primaryCmd)) && !staleOurs(cmdFile(primaryCmd)) {
		return false
	}
	if p, err := exec.LookPath(primaryCmd); err == nil && !isOurs(p) && !(samePathFile(p, cmdFile(primaryCmd)) && staleOurs(p)) {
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
func shortCmdLines(report *statusReport, host string) {
	c := chooseStore()
	if c.dir == "" || !isSaved(c.name, c.dir) {
		return
	}
	if host == "" || !hostOK(host) {
		host = "<name>"
	}
	rerun := "topictree init --dir " + shellWords([]string{c.dir}) + " --host " + host
	var words []string
	if c.primary {
		words = append(words, primaryCmd)
	}
	if w := storeCmdsOf()[c.name]; w != "" {
		words = append(words, w)
	}
	for _, w := range words {
		f := cmdFile(w)
		other := ""
		if w != primaryCmd {
			other = " (or " + rerun + " --cmd <word> gives the store another)"
		}
		fi, err := os.Lstat(f)
		switch {
		case err != nil && !os.IsNotExist(err):
			report.statusLine(statusWaiting, groupSetUp, "short command %s: unknown", w)
		case os.IsNotExist(err):
			p, err := exec.LookPath(w)
			switch {
			case err == nil && isOurs(p): // the word works from elsewhere on the PATH
			case err == nil && w == primaryCmd:
				report.statusLine(statusInforming, noGroup, "%s", fmt.Sprintf("short command %s: missing from %s, and %s on the PATH is another program, so init does not make it; topictree works without it", w, filepath.Dir(f), p))
			case err == nil:
				report.statusLine(statusWaiting, groupSetUp, "%s", fmt.Sprintf("short command %s: missing from %s, and %s on the PATH is another program, so init does not make it; choose another with %s --cmd <word>", w, filepath.Dir(f), p, rerun))
			default:
				report.statusLine(statusWaiting, groupSetUp, "%s", fmt.Sprintf("short command %s: missing from %s; %s makes it again", w, filepath.Dir(f), rerun))
			}
		case isOurs(f):
			p, err := exec.LookPath(w)
			switch {
			case errors.Is(err, exec.ErrNotFound):
				d := filepath.Dir(f)
				report.statusLine(statusWaiting, groupSetUp, "%s", fmt.Sprintf("short command %s: made in %s, which is not on the PATH; add %s to PATH or use topictree", w, d, d))
			case (err == nil || errors.Is(err, exec.ErrDot)) && !isOurs(p):
				report.statusLine(statusInforming, noGroup, "%s", fmt.Sprintf("short command %s: %s runs %s from the PATH, another program, not the link in %s", w, w, p, filepath.Dir(f)))
			}
		case fi.Mode()&os.ModeSymlink != 0:
			to, err := os.Readlink(f)
			if err != nil {
				report.statusLine(statusWaiting, groupSetUp, "short command %s: unknown", w)
				continue
			}
			report.statusLine(statusWaiting, groupSetUp, "%s", fmt.Sprintf("short command %s: %s is a link to %s, not to this topictree; remove the link, then %s makes it again%s", w, f, to, rerun, other))
		case staleOurs(f) && shadowedOnPath(w, f) != "":
			tail := "choose another with topictree init --store " + c.name + " --cmd <word>"
			kind, group := statusWaiting, groupSetUp
			if w == primaryCmd {
				kind, group = statusInforming, noGroup
				tail = "topictree works without it"
			}
			report.statusLine(kind, group, "%s", fmt.Sprintf("short command %s: %s is a topictree of another version, and %s on the PATH is another program, so init does not renew it; %s", w, f, shadowedOnPath(w, f), tail))
		case staleOurs(f):
			report.statusLine(statusWaiting, groupSetUp, "%s", fmt.Sprintf("short command %s: %s is a topictree of another version; %s renews it", w, f, rerun))
		default:
			report.statusLine(statusWaiting, groupSetUp, "%s", fmt.Sprintf("short command %s: %s is another file, not topictree; move it away, then %s makes it again%s", w, f, rerun, other))
		}
	}
}

// makeCmd puts a short command's link in place and says so; a link that is
// there already is kept.
func makeCmd(word, what string) {
	f := cmdFile(word)
	if isOurs(f) {
		if windowsLinks {
			removeOldAsides(f) // one an earlier renewal left, held open then
		}
		return
	}
	self := selfPath()
	if staleOurs(f) {
		// a short command left on another topictree: renew it
		how, err := renewStaleLink(f, self)
		if err != nil {
			say("note: could not renew the command %s in %s (%v); %s works without it.", word, filepath.Dir(f), err, "topictree")
			return
		}
		more := ""
		if removeOldAsides(f) {
			more = " (the old file, which Windows holds open, is removed by a later init)"
		}
		say("Renewed the command %s, %s to topictree in %s: %s %s%s.", word, how, filepath.Dir(f), word, what, more)
		return
	}
	// a symbolic link needs a right Windows gives few users: there, a hard
	// link, which a program replaced another way leaves on the old program
	how, err := linkTo(self, f, windowsLinks)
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
// it, and a git stash, which neither shows. held is what was counted (work
// to push, confirm, discard or check in); untold is what could not be told,
// because something cannot be read. The two are kept apart because the way
// out differs.
func (s *State) leaveBlockers() (held, untold []string) {
	// Whatever cannot be read stops the call like what is found: a folder
	// deleted past it may hold work that exists nowhere else.
	if n, why := readGit(nil, "rev-list", "--count", s.remoteRef()+"..HEAD"); why != "" {
		if !gitOK("rev-parse", "-q", "--verify", s.remoteRef()+"^{commit}") {
			untold = append(untold, "commits whose number not pushed is unknown (no origin/"+s.branch+")")
		} else {
			untold = append(untold, "commits whose number not pushed is unknown ("+why+")")
		}
	} else if n != "0" && n != "" {
		held = append(held, n+" commit(s) not pushed")
	}
	ps, err := s.readProposals()
	if err != nil {
		untold = append(untold, "proposals that cannot be read ("+err.Error()+")")
	}
	if n := len(ps); n > 0 {
		held = append(held, fmt.Sprintf("%d proposal(s) waiting", n))
	}
	as, unread, err := s.readAsides()
	if err == nil && len(unread) > 0 {
		err = fmt.Errorf("%s is not a folder", filepath.Join(s.asideDir(), unread[0]))
	}
	if err != nil {
		untold = append(untold, "versions set aside that cannot be read ("+err.Error()+")")
	}
	if n := len(as); n > 0 {
		held = append(held, fmt.Sprintf("%d version(s) set aside by resolve", n))
	}
	if _, ok, err := s.readStatusJournal(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		untold = append(untold, "an interrupted write or sync that cannot be told ("+err.Error()+")")
	} else if ok {
		held = append(held, "an interrupted write or sync to finish")
	} else if _, err := os.Lstat(s.tt("placing")); err == nil {
		held = append(held, "an interrupted write or sync to finish")
	} else if !errors.Is(err, fs.ErrNotExist) {
		untold = append(untold, "an interrupted write or sync that cannot be told ("+err.Error()+")")
	}
	if o, why := readGit(unopened, "-c", "core.fsmonitor=false", "status", "--porcelain", "--untracked-files=all"); why != "" {
		untold = append(untold, "changes that cannot be looked at ("+why+")")
	} else if o != "" {
		held = append(held, "uncommitted changes in the store folder")
	}
	// a pull-request branch pushed waits on the host, and holds nothing back;
	// one not pushed yet is counted with the other branches
	inWorktree := map[string]bool{s.branch: true}
	wh, wu := s.worktreeBlockers(inWorktree)
	held, untold = append(held, wh...), append(untold, wu...)
	if _, err := s.readPRBranches(); err != nil {
		untold = append(untold, "pull-request branches that cannot be read ("+err.Error()+")")
	}
	// a stash belongs to the whole repository: one made in a worktree is here
	// too. The list is asked whatever the ref listing says (a refs folder that
	// cannot be read lists nothing); a ref printed with an empty list means the
	// log is gone.
	if r, why := readGit([]string{"ignoring broken ref"}, "for-each-ref", "refs/stash"); why != "" {
		untold = append(untold, "a git stash that cannot be read ("+why+")")
	} else if l, why := readGit(nil, "stash", "list"); why != "" {
		untold = append(untold, "a git stash that cannot be read ("+why+")")
	} else if l != "" {
		held = append(held, fmt.Sprintf("%d git stash(es) (git -C %s stash list shows them; the user applies each, checks it in and then drops it, or drops it at once)", len(strings.Split(l, "\n")), shellWords([]string{s.copy})))
	} else if r != "" {
		untold = append(untold, "a git stash that cannot be read (git stash list does not show it)")
	}
	if why := s.unreadBranchRefs(); why != "" {
		untold = append(untold, "branches that cannot be read ("+why+")")
	} else if refs, why := readGit([]string{"ignoring broken ref", "ignoring ref with broken name"}, "for-each-ref", "--format=%(refname:short)", "refs/heads/"); why != "" {
		untold = append(untold, "branches that cannot be read ("+why+")")
	} else {
		for _, b := range strings.Split(refs, "\n") {
			if b == "" || inWorktree[b] {
				continue
			}
			if n, why := readGit(nil, "rev-list", "--count", "refs/heads/"+b, "--not", "--remotes"); why != "" {
				untold = append(untold, "branch "+b+", whose state cannot be read ("+why+")")
			} else if n != "0" {
				held = append(held, "branch "+b+" has "+n+" commit(s) on no branch of the remote")
			}
		}
	}
	return held, untold
}

// worktreeBlockers looks at each worktree git lists for the store, then at
// what git leaves out: the worktree records it does not list and the folders
// in <store folder>.worktrees it names no worktree for. It adds the branch of
// each worktree whose folder is there to inWorktree. A worktree whose folder is
// gone is not looked at: its branch is counted with the others.
func (s *State) worktreeBlockers(inWorktree map[string]bool) (held, untold []string) {
	worktrees, listErr := s.readWorktrees(true)
	var looked []string
	blind := false // a worktree's folder or git folder could not be found
	for _, w := range worktrees {
		if w.gitdir == "" && s.isStoreItself(w) {
			continue // git names the store folder as the disk spells it
		}
		_, statErr := os.Lstat(w.path)
		if notThere(statErr) {
			continue
		}
		inWorktree[w.branch] = true
		looked = append(looked, w.path)
		h, why := s.worktreeHeld(w, statErr, listErr)
		held = append(held, h...)
		if why != "" {
			untold = append(untold, "worktree "+w.name+", whose state cannot be read ("+why+")")
		}
		blind = blind || statErr != nil || w.gitdir == ""
	}
	switch {
	case blind:
		// what is left out would only repeat it
	case listErr != nil:
		untold = append(untold, "worktrees that cannot be read ("+listErr.Error()+")")
	default:
		unlisted := s.unlistedWorktrees()
		if len(unlisted) == 0 {
			unlisted = s.strayWorktreeFolders(looked)
		}
		untold = append(untold, unlisted...)
	}
	return held, untold
}

// isStoreItself says whether w is the store folder, which git lists among its
// worktrees and may spell otherwise than the disk does.
func (s *State) isStoreItself(w wtree) bool {
	return samePlace(w.path, s.copy) || samePlace(w.path, s.gitDir) || samePlace(filepath.Join(w.path, ".git"), s.gitDir)
}

// worktreeHeld reads what the worktree w holds: statErr is what looking at its
// folder gave, listErr what reading the git folder's worktree records gave.
// why says what cannot be read, and is empty when all could be.
func (s *State) worktreeHeld(w wtree, statErr, listErr error) (held []string, why string) {
	switch {
	case statErr != nil:
		return nil, statErr.Error()
	case w.gitdir != "":
	case listErr != nil:
		return nil, listErr.Error()
	default:
		return nil, "its git folder is not named in the store folder's records"
	}
	status, why := readGit(unopened, append(w.gitDirArgs(), "status", "--porcelain", "--untracked-files=all")...)
	if why != "" {
		return nil, why
	}
	count, why := readGit(nil, append(w.gitDirArgs(), "rev-list", "--count", "HEAD", "--not", "--remotes")...)
	if why != "" {
		return nil, why
	}
	if status != "" {
		held = append(held, "worktree "+w.name+" has uncommitted changes")
	}
	if count != "0" {
		held = append(held, "worktree "+w.name+" has "+count+" commit(s) on no branch of the remote")
	}
	return held, ""
}

// strayWorktreeFolders names each folder directly in <store folder>.worktrees
// that holds anything, is not the folder of a worktree git lists (looked at),
// and holds none below it: it may hold work that only it has, as when the store
// and its worktrees were moved or a worktree's folder renamed by hand. A plain
// file such as .DS_Store, an empty folder and an absent worktrees folder are
// nothing.
func (s *State) strayWorktreeFolders(looked []string) []string {
	return strayFoldersIn(s.worktreesDir(), looked)
}

// strayFoldersIn is that rule for the folders directly in root. A folder that
// holds a looked-at worktree below it is gone into by the same rule, where it
// is a real folder; a link is not gone into, so the rule cannot go round.
func strayFoldersIn(root string, looked []string) []string {
	ents, err := os.ReadDir(root)
	switch {
	case notThere(err):
		return nil
	case err != nil:
		return []string{"the folder " + root + ", which cannot be read (" + err.Error() + ")"}
	}
	var out []string
	for _, e := range ents {
		folder := filepath.Join(root, e.Name())
		if slices.ContainsFunc(looked, func(p string) bool { return samePlace(p, folder) }) {
			continue // a worktree already looked at: not read again
		}
		fi, err := os.Stat(folder)
		if err != nil && !notThere(err) {
			out = append(out, "the folder "+folder+", which cannot be read ("+err.Error()+")")
			continue
		}
		if err != nil || !fi.IsDir() {
			continue // a file, or a link leading nowhere
		}
		inside, err := os.ReadDir(folder)
		switch {
		case err != nil:
			out = append(out, "the folder "+folder+", which cannot be read ("+err.Error()+")")
		case len(inside) == 0:
		case holdsWorktree(folder, looked):
			if li, err := os.Lstat(folder); err == nil && li.IsDir() {
				out = append(out, strayFoldersIn(folder, looked)...)
			}
		default:
			out = append(out, "the folder "+folder+", which git does not list as a worktree of this store (it was moved or renamed, say): copy out what you want to keep, then delete it")
		}
	}
	return out
}

// holdsWorktree says whether folder is, or lies above, one of the paths.
func holdsWorktree(folder string, paths []string) bool {
	for _, p := range paths {
		for a := filepath.Clean(p); ; a = filepath.Dir(a) {
			if samePlace(a, folder) {
				return true
			}
			if filepath.Dir(a) == a {
				break
			}
		}
	}
	return false
}

// leaveRefusal is deinit's message for a store folder that holds work (held)
// or whose contents cannot be told (untold): the way out differs, so each list
// ends with its own advice.
func leaveRefusal(what, dir string, held, untold []string) string {
	// the fixed sentences name commands, which a machine with several stores
	// prints with --store; the store folder's own words are left as they are
	heldEnd := storeCmds("topictree status and topictree worktree list show all but a stash: push, confirm or discard, redo and drop, or check in each first.")
	untoldEnd := storeCmds("Make each readable, or copy out what you want to keep from the store folder and from ") + dir + storeCmds(".worktrees and move the store folder aside; then run topictree deinit again. Nothing changed.")
	msg := what + " is not taken off this machine yet: "
	switch {
	case len(untold) == 0:
		return msg + "its store folder holds " + strings.Join(held, "; ") + ", which deleting the folder would lose. " + heldEnd + " Nothing changed."
	case len(held) == 0:
		return msg + "what deleting its folders would lose cannot be told because of " + strings.Join(untold, "; ") + ". " + untoldEnd
	}
	return msg + "its store folder holds " + strings.Join(held, "; ") + ", which deleting the folder would lose. " + heldEnd + " What else would be lost cannot be told because of " + strings.Join(untold, "; ") + ". " + untoldEnd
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
	what := "store " + c.name
	present, unreadable := deinitFolder(dir)
	if unreadable != nil {
		die("%s is not taken off this machine yet: its store folder %s cannot be read (%v), so what it holds is not known. Make it readable first, or, where that cannot be done, copy out what you want to keep, move the folder aside and run topictree deinit again. Nothing changed.", what, dir, unreadable)
	}
	var prs []*prBranchInfo
	if present {
		needGit()
		st.copy = dir
		st.setup()
		if held, untold := st.leaveBlockers(); len(held)+len(untold) > 0 {
			die("%s", leaveRefusal(what, dir, held, untold))
		}
		prs = st.prBranches()
		st.cleanup()
	}
	stores, primary := registry()
	word := storeCmdsOf()[c.name]
	removed := false
	backup, err := userconf.Update(func(f *userconf.File) error {
		if s, ok := f.Store(c.name); ok && filepath.Clean(s.Folder) == dir {
			removed = f.RemoveStore(c.name)
		}
		if removed && f.Primary() == c.name {
			f.SetPrimary("")
		}
		return nil
	})
	if err != nil {
		die("could not take %s out of %s: %v. Nothing changed.%s", what, userconf.Path(), err, keptBackup(backup))
	}
	saidConverted(backup)
	if !removed {
		die("%s is no longer saved at %s in %s: the file changed since this call read it. Nothing taken off; run topictree deinit again.", what, dir, userconf.Path())
	}
	say("Took %s out of %s.", what, userconf.Path())
	last := len(stores) <= 1
	if c.name == primary && len(stores) > 2 {
		say("It was the primary store: a command that names no store is refused until another is made the primary (topictree init --store <name> --host <its host name> --primary).")
	}
	if word != "" && isOurs(cmdFile(word)) && os.Remove(cmdFile(word)) == nil {
		say("Removed the command %s (%s).", word, cmdFile(word))
	}
	if word == "" {
		// a store whose config names no command (an older version made its
		// default word without saving it) has the default word's link; it goes
		// when it is topictree's and no other saved store uses that word
		if d := primaryCmd + c.name[:1]; !defaultWordUsed(d, c.name, stores) && isOurs(cmdFile(d)) && os.Remove(cmdFile(d)) == nil {
			say("Removed the command %s (%s).", d, cmdFile(d))
			word = d
		}
	}
	if last && isOurs(cmdFile(primaryCmd)) && os.Remove(cmdFile(primaryCmd)) == nil {
		say("Removed the command %s (%s).", primaryCmd, cmdFile(primaryCmd))
	}
	deinitClaude(dir, c.name, word, last)
	say("Left for the user to do by hand:")
	if present {
		say("  look first at what was not looked at: files git ignores, files put in %s.worktrees by hand, and commits made on no branch in a worktree whose folder is gone (git -C %s worktree list marks it prunable or locked, until git clears its record away; git -C %s fsck then names them as dangling commits); topictree no longer uses %s, %s.worktrees and %s.key: delete them, where they are there, once nothing in them is missed, and before this machine leaves your hands;", dir, shellWords([]string{dir}), shellWords([]string{dir}), dir, dir, dir)
	} else {
		say("  no store folder topictree set up is at %s, so nothing there or in %s.worktrees was looked at: copy out what you want to keep, then delete what is left of the store there, and %s.key where it is there;", dir, dir, dir)
	}
	say("  on GitHub, remove the store folder's deploy key from the repository's settings, if it has one;")
	if len(prs) > 0 {
		say("  %d pull-request branch(es) wait for the user's merge on the host: merge or close each request there.", len(prs))
	} else {
		say("  a pull request it made that waits on the host is merged or closed there.")
	}
}

// defaultWordUsed says whether a saved store other than name has word as its
// short command: the one it saved, or, with none saved, the default word made
// from its name's first letter.
func defaultWordUsed(word, name string, stores []storeEntry) bool {
	saved := storeCmdsOf()
	for _, o := range stores {
		if o.name == name {
			continue
		}
		w, ok := saved[o.name]
		if !ok {
			w = primaryCmd + o.name[:1]
		}
		if w == word {
			return true
		}
	}
	return false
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
		if word != primaryCmd {
			if f, err := filepath.Abs(cmdFile(word)); err == nil {
				drop.Deny = append(drop.Deny, "Edit("+rulePath(f)+")")
			}
		}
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
		say("note: could not take the store's permission entries out of %s (%v); the user removes them.%s", f, err, keptBackup(backup))
	case len(gone) > 0:
		say("Claude Code: took out of the permissions lists of %s:", f)
		for _, g := range gone {
			say("  %s", g)
		}
		if backup != "" {
			say("The file as it was is kept in %s.", backup)
		}
		if t := linkedTo(f); t != "" {
			say("%s is a link; the file changed is %s.", f, t)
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
		if filepath.Clean(s.dir) == filepath.Clean(c.dir) || !isStoreFolder(s.dir) {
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
		cmd.Env = internalEnv(append(os.Environ(), storeDirEnv+"="+s.dir, "TT_STALE=315360000"))
		out, err := cmd.Output()
		if what == "kind" {
			return err == nil
		}
		if err != nil {
			return false
		}
		return topicListHas(string(out), value)
	}
	return false
}

// topicListHas reads the slug at the start of each topic list row, after
// any indentation and before the aligned description and marks.
func topicListHas(out, name string) bool {
	if !reSlug.MatchString(name) {
		return false
	}
	for line := range strings.SplitSeq(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 && fields[0] == name {
			return true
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

// saidConverted tells that a writing command converted the config file; the
// backup is the path Update or Convert returned, "" when nothing was converted.
// What the old file's reading found odd (an unknown key kept under
// [unknown], say) goes to standard error, unless this run printed it already.
func saidConverted(backup string) {
	if backup == "" {
		return
	}
	say("Converted %s to the sectioned format; the file before is kept at %s.", userconf.Path(), backup)
	if kept := userconf.LatestDowngradeBackup(); kept != "" {
		say("A rollback left settings out of that file; the file from before it is %s: copy back by hand what you want, for example [log] usage.", kept)
	}
	warnConfig(func() *userconf.File {
		b, err := os.ReadFile(backup)
		if err != nil {
			return nil
		}
		f, _ := userconf.Parse(string(b))
		return f
	})
}

// warnConfig prints a config file's warnings on standard error, once per run:
// the first file read, or the old file a conversion replaced.
func warnConfig(read func() *userconf.File) {
	if configWarned {
		return
	}
	configWarned = true
	if f := read(); f != nil {
		for _, w := range f.Warnings() {
			fmt.Fprintf(std.err, "topictree: %s\n", w)
		}
	}
}

// storeName is the name a store goes by: its topictree.yaml's name:, or main
// for a store whose topictree.yaml gives none.
func storeName(yamlName string) string {
	if yamlName == "" {
		return "main"
	}
	return yamlName
}

// errRenameTaken stops a rename whose new name another init saved meanwhile.
var errRenameTaken = errors.New("the new name is saved already")

// errNameTaken stops init --dir from saving a store whose name another init
// saved meanwhile at another folder.
var errNameTaken = errors.New("the name is saved already")

// initTempPrefix starts the name of the temporary folder init clones into
// before it knows the store's name.
const initTempPrefix = ".topictree-init-"

// defaultStoreParent is the folder init puts a new store in when no --dir
// names one: topictree in the home folder, the store's key and worktrees
// folders beside it.
func defaultStoreParent() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "topictree"), nil
}

// initTempDir makes an empty temporary folder in parent for init's clone,
// first removing those a killed init left there an hour ago or more; a
// younger one may be an init's that is still running.
func initTempDir(parent string) (string, error) {
	if ents, err := os.ReadDir(parent); err == nil {
		for _, e := range ents {
			if !e.IsDir() || !strings.HasPrefix(e.Name(), initTempPrefix) {
				continue
			}
			if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) >= time.Hour {
				_ = os.RemoveAll(filepath.Join(parent, e.Name()))
			}
		}
	}
	d, err := os.MkdirTemp(parent, initTempPrefix)
	if err != nil {
		return "", err
	}
	// as a folder git clone makes: a store's folder is not private
	if err := os.Chmod(d, 0o755); err != nil {
		_ = os.Remove(d)
		return "", err
	}
	return d, nil
}

// initPlacement is the store folder init without --dir works in: a saved
// store's (the one the call or the machine chooses, or the one whose remote
// --remote names), or, for a --remote no saved store has, a new folder in
// the default parent (deflt).
func initPlacement(remote string) (dir string, deflt bool) {
	if remote == "" || callStore.given || os.Getenv(storeDirEnv) != "" ||
		(os.Getenv(commandStoreDirVar) != "" && commandDepth() >= 1) {
		return copyPath(), false
	}
	stores, _ := registry()
	for _, s := range stores {
		if origin, _ := git("-C", s.dir, "remote", "get-url", "origin"); origin == remote {
			callStore.name, callStore.given = s.name, true
			chosenCache = nil
			return copyPath(), false
		}
	}
	return "", true
}

// unopened are the lines on git's standard error that say it left something
// out of what it listed, and still ended without an error.
var unopened = []string{"could not open directory"}

// readGit runs git for deinit. It gives why git could not read, in git's own
// words: the call failed, or a line on standard error names one of marks (git
// skips a folder or a ref it cannot open and still exits 0). Any other
// warning, a line-ending notice or an advice, is not a reason.
func readGit(marks []string, args ...string) (out, why string) {
	o, errOut, err := gitCmd(0, nil, args...)
	if err != nil {
		return "", gitrun.FirstLine(errOut, err)
	}
	for _, l := range strings.Split(errOut, "\n") {
		for _, m := range marks {
			if strings.Contains(l, m) {
				return "", strings.TrimSpace(l)
			}
		}
	}
	return strings.TrimRight(o, "\n"), ""
}

// unreadBranchRefs walks the folder git keeps its branches in: a folder in it
// that cannot be read is left out by git's own listing without a word.
func (s *State) unreadBranchRefs() string {
	root := filepath.Join(s.gitDir, "refs", "heads")
	var why string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil && !notThere(err) {
			why = err.Error()
			return fs.SkipAll
		}
		return nil
	})
	return why
}

// unlistedWorktrees names each worktree record in the git folder that git does
// not list because its gitdir file cannot be read or names no .git: the
// worktree may hold work, and nothing else looks at it.
func (s *State) unlistedWorktrees() []string {
	dir := filepath.Join(s.gitDir, "worktrees")
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil // an absent folder holds none; one that cannot be read is said by the listing
	}
	var out []string
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name(), "gitdir"))
		var why string
		switch {
		case err != nil:
			why = err.Error()
		case filepath.Base(filepath.FromSlash(strings.TrimSpace(string(b)))) != ".git":
			why = filepath.Join(dir, e.Name(), "gitdir") + " names no .git"
		default:
			continue
		}
		// the worktree folder may hold work that only this record points to, so
		// the advice is to copy that folder out and delete the record, naming both
		// because the record has the worktree's name too; it is left out where
		// the record folder itself cannot be read, which deleting by hand may not
		// clear either
		record := filepath.Join(dir, e.Name())
		if _, err := os.ReadDir(record); err == nil {
			why += "; the worktree's own folder (in " + shellWords([]string{s.worktreesDir()}) + ", unless it was made elsewhere) may hold work: copy that out first, then delete git's record of it, " + shellWords([]string{record})
		}
		out = append(out, "worktree "+e.Name()+", whose state cannot be read ("+why+")")
	}
	return out
}

// notThere says whether err means nothing is at the path (or a file stands
// where a folder above it should).
func notThere(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

// deinitFolder says whether dir holds a store folder topictree init set up,
// and, when that cannot be told because something there cannot be read, why.
// A folder that is not there, or is there and holds no store folder, is not an
// error: deinit goes on without it.
func deinitFolder(dir string) (present bool, unreadable error) {
	if _, err := os.Lstat(dir); err != nil {
		if notThere(err) {
			return false, nil
		}
		return false, err
	}
	fi, err := os.Stat(filepath.Join(dir, ".git"))
	switch {
	case err != nil && notThere(err):
		return false, nil
	case err != nil:
		return false, err
	case !fi.IsDir():
		return false, nil
	}
	// the git folder is named, so that git never goes up to a repository
	// around this one when it cannot read this one
	h, errOut, err := gitCmd(0, nil, "--git-dir="+filepath.Join(dir, ".git"), "config", "--local", "--get", "topictree.host")
	if err != nil {
		if gitExited(err, 1) && strings.TrimSpace(errOut) == "" {
			return false, nil // the key is not set: no store folder
		}
		return false, fmt.Errorf("%s", gitrun.FirstLine(errOut, err))
	}
	if strings.TrimSpace(h) == "" {
		return false, nil
	}
	// git names the git folder above, so it does not check who owns the store
	// folder: ask once with the folder itself
	if _, errOut, err := gitCmd(0, nil, "-C", dir, "rev-parse", "--git-dir"); err != nil {
		return false, fmt.Errorf("%s", gitrun.FirstLine(errOut, err))
	}
	return true, nil
}

// samePlace says whether two paths lead to one file or folder, whatever way
// each is spelled.
func samePlace(a, b string) bool {
	fa, err1 := os.Stat(a)
	fb, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(fa, fb)
}
