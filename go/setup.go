package main

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"topictree/internal/userconf"
)

// Format 3's setup commands: topictree
// setup claude and topictree setup key take over init --claude and init
// --key; topictree identity gives the Claude config folder in use a commit
// name. Claude Code asks the user before each of them runs (their ask
// entries).

const setupUsage = "topictree setup claude [--check | --skills] | setup key"
const identityUsage = "topictree identity [<name> | --remove]"

// reCommitName is a commit name a Claude config folder may give TopicTree:
// it becomes the local part of <name>@topictree.invalid.
var reCommitName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)

func cmdSetup(args []string) {
	switch {
	case len(args) == 1 && args[0] == "key":
		st.setup()
		st.setupKey()
	case len(args) > 0 && args[0] == "claude":
		mode := ""
		if len(args) == 2 && (args[1] == "--check" || args[1] == "--skills") {
			mode = args[1]
		} else if len(args) != 1 {
			die("usage: %s", setupUsage)
		}
		setupClaude(mode)
		if mode == "" {
			sayUsageOff()
		}
	case len(args) == 1:
		die("topictree setup does not take %s; usage: %s", args[0], setupUsage)
	default:
		die("usage: %s", setupUsage)
	}
}

// setupClaude is topictree setup claude, with --check or --skills as mode
// ("" for neither).
func setupClaude(mode string) {
	if mode == "--check" {
		sayWouldConvert()
	} else {
		convertConfig()
	}
	stores := skillStores("")
	copy := ""
	if len(stores) == 0 || os.Getenv(storeDirEnv) != "" || callStore.given {
		copy = copyPath()
		if !isStoreFolder(copy) {
			die("no TopicTree store folder at %s; run: topictree init --host <name> --remote <url> --branch <branch>", copy)
		}
		stores = skillStores(copy)
	} else {
		copy = stores[0].dir
		if c := chooseStore(); c.err == "" {
			copy = c.dir
		}
	}
	d := claudeConfigFolder("topictree setup claude", "Nothing changed.")
	claudeSetup(d, stores, machineRules(copy), mode)
}

// convertConfig brings an old-format config file to the sectioned format, as
// setup claude and setup claude --skills do first; a failure is a note, and TopicTree
// keeps reading the file as it is.
func convertConfig() {
	backup, err := userconf.Convert()
	if err != nil {
		say("note: could not convert %s: %v; TopicTree keeps reading it as it is.", userconf.Path(), err)
		return
	}
	saidConverted(backup)
}

// sayWouldConvert is setup claude --check's word on an old-format config
// file, which it leaves as it is: setup claude without --check converts it.
// A file that would not convert safely is named by every run already.
func sayWouldConvert() {
	b, err := os.ReadFile(userconf.Path())
	if err != nil || userconf.ConversionProblem() != "" {
		return
	}
	if _, old := userconf.Parse(string(b)); old {
		say("%s is in the format before 0.14.0; topictree setup claude without --check converts it to the sectioned format, keeping the file before in backups/.", userconf.Path())
	}
}

// claudeConfigFolder is the Claude Code config folder in use, which must
// exist: a machine without Claude Code, or a CLAUDE_CONFIG_DIR no session has
// used yet, gets nothing made or written.
func claudeConfigFolder(again, nothing string) string {
	d := claudeDir()
	if d == "" {
		die("Claude Code's config folder cannot be named (no CLAUDE_CONFIG_DIR, and no home folder). %s", nothing)
	}
	if a, err := filepath.Abs(d); err == nil {
		d = a
	}
	if !isDir(d) {
		die("Claude Code's config folder %s does not exist (CLAUDE_CONFIG_DIR, else ~/.claude): start Claude Code once with it, then run %s again. %s", d, again, nothing)
	}
	return d
}

// nameKey is the key of a Claude config folder's commit name in the config
// file's [identity] section: the folder with its symbolic links resolved.
func nameKey(d string) string { return realFolder(d) }

// realFolder is a folder's path with its symbolic links resolved, or the path
// as given when that cannot be done.
func realFolder(d string) string {
	if r, err := filepath.EvalSymlinks(d); err == nil {
		return r
	}
	return d
}

// keyable says whether a config folder's path can be a key of the config file:
// no =, no line break, no space at its start or end (keys are read trimmed).
func keyable(d string) bool {
	return !strings.ContainsAny(d, "=\r\n") && strings.TrimSpace(d) == d
}

// nameOf finds the commit name saved for the existing config folder d: under
// its own key, else under the key of a saved spelling of the same folder that
// holds no link (another case on a volume that ignores case), so that one
// folder has one name. A saved path through a link is not
// followed: a link may point elsewhere since. keys are every key that names
// the folder, its own first; name is the first one's; none when nothing does.
func nameOf(d string, f *userconf.File) (keys []string, name string) {
	fi, err := os.Stat(d)
	if err != nil || !fi.IsDir() {
		return nil, ""
	}
	if n := f.Get("identity", nameKey(d)); n != "" {
		keys, name = []string{nameKey(d)}, n
	}
	var others []string
	for _, k := range f.Keys("identity") {
		if k != nameKey(d) {
			others = append(others, k)
		}
	}
	sort.Strings(others)
	for _, k := range others {
		p := k
		if realFolder(p) != filepath.Clean(p) {
			continue
		}
		if fj, err := os.Stat(p); err == nil && os.SameFile(fi, fj) {
			if len(keys) == 0 {
				name = f.Get("identity", k)
			}
			keys = append(keys, k)
		}
	}
	return keys, name
}

// sessionName is the commit name of the Claude config folder this call runs
// under, in a Claude Code session; "" outside one, or where the folder has
// none, does not exist, or cannot be a key (commits made under that
// config folder; the user's own shell commits as before).
func sessionName() string {
	if os.Getenv("CLAUDECODE") == "" && os.Getenv("CLAUDE_CODE_ENTRYPOINT") == "" {
		return ""
	}
	d := claudeDir()
	if d == "" {
		return ""
	}
	if a, err := filepath.Abs(d); err == nil {
		d = a
	}
	if !keyable(realFolder(d)) {
		return ""
	}
	if _, n := nameOf(d, userconf.Load()); reCommitName.MatchString(n) {
		return n
	}
	return ""
}

func cmdIdentity(args []string) {
	if len(args) > 1 {
		die("usage: %s", identityUsage)
	}
	d := claudeConfigFolder("topictree identity", "Nothing saved.")
	if r := realFolder(d); !keyable(r) {
		die("Claude Code's config folder %s has a character the config file cannot hold in a key (=, a line break, or a space at its start or end). Nothing saved.", r)
	}
	switch {
	case len(args) == 0:
		if _, n := nameOf(d, userconf.Load()); n != "" {
			say("Claude Code config folder %s: name %s (TopicTree's commits in its sessions: %s <%s@topictree.invalid>; an assistant's worktree commits: %s <%s@assistant.topictree.invalid>).", d, n, n, n, n, n)
		} else {
			say("Claude Code config folder %s: no name (TopicTree's commits in its sessions carry the store's author, else TopicTree <host>; an assistant's worktree commits carry assistant-<host>).", d)
		}
	case args[0] == "--remove":
		old, backup, err := removeIdentity(d)
		switch {
		case err != nil:
			die("could not change %s: %v. Nothing changed.%s", userconf.Path(), err, keptBackup(backup))
		case old == "":
			saidConverted(backup)
			say("%s gives TopicTree no name; nothing changed.", d)
		default:
			saidConverted(backup)
			say("Removed the name %s of %s; TopicTree's commits in its sessions carry the store's author, else TopicTree <host>, and an assistant's worktree commits assistant-<host>.", old, d)
		}
	default:
		n := args[0]
		if !reCommitName.MatchString(n) {
			die("a commit name is 1 to 40 lowercase letters, digits and hyphens, starting with a letter (got '%s'). Nothing saved.", n)
		}
		old, same, backup, err := saveIdentity(d, n)
		switch {
		case err != nil:
			die("could not save the name in %s: %v. Nothing saved.%s", userconf.Path(), err, keptBackup(backup))
		case same:
			saidConverted(backup)
			say("%s already gives TopicTree the name %s; nothing changed.", d, n)
			return
		}
		saidConverted(backup)
		replacing := ""
		if old != "" && old != n {
			replacing = ", replacing " + old
		}
		say("Commits TopicTree makes in Claude Code sessions of %s carry the name %s (%s@topictree.invalid, and %s@assistant.topictree.invalid on an assistant's worktree commits)%s; saved in %s.", d, n, n, n, replacing, userconf.Path())
	}
}

// keptBackup is the sentence a failure adds when a conversion's backup was
// made before the write failed.
func keptBackup(backup string) string {
	if backup == "" {
		return ""
	}
	return " The file before is kept at " + backup + "."
}

// removeIdentity drops every spelling of the folder's name from [identity];
// old is the name that was there, "" when none.
func removeIdentity(d string) (old, backup string, err error) {
	backup, err = userconf.Update(func(f *userconf.File) error {
		var ks []string
		ks, old = nameOf(d, f)
		for _, k := range ks {
			f.Unset("identity", k)
		}
		return nil
	})
	return old, backup, err
}

// saveIdentity gives the folder the name n under its own key and drops the
// other spellings; same says it already had exactly that, and nothing was
// written.
func saveIdentity(d, n string) (old string, same bool, backup string, err error) {
	backup, err = userconf.Update(func(f *userconf.File) error {
		ks, o := nameOf(d, f)
		old = o
		if o == n && len(ks) == 1 && ks[0] == nameKey(d) {
			same = true
			return nil
		}
		f.Set("identity", nameKey(d), n)
		for _, k := range ks {
			if k != nameKey(d) {
				f.Unset("identity", k)
			}
		}
		return nil
	})
	return old, same, backup, err
}
