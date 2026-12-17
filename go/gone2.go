package main

// Format 2 is gone: its
// command and option names are unknown names, refused as any name that never
// existed, and a topictree.yaml without format: 3 is unusable settings
// (notFormat3Text), refused as missing settings are.

// commands are the built-in names. Dispatch resolves other command words
// through the selected store's user-defined commands.
var commands = map[string]bool{
	"init": true, "setup": true, "identity": true, "fix": true, "refile": true, "topic": true,
	"now": true, "log": true, "settings": true, "find": true, "checkin": true, "add": true,
	"entry": true, "update": true, "checkbox": true, "anchor": true, "resolve": true,
	"status": true, "confirm": true, "discard": true, "repair": true, "value": true,
	"scan": true, "sync": true, "version": true, "--version": true, "check": true, "git": true,
	"worktree": true, "pr": true, "hook": true, "help": true, "--help": true, "-h": true,
	"rules": true, "deinit": true,
	"batch": true, "skill": true, "commands": true, "chat": true, "backup": true, "upgrade": true, "usage": true,
}

// setsUpItself says whether a command finds the store folder itself, when it
// needs one: what runs without the store's content, and scan, which runs
// without a store folder. Every other command has the store folder set up
// before it parses its arguments, as the format-2 gate once did (the
// commands look at HEAD's settings first, from the store folder).
func setsUpItself(cmd string, rest []string) bool {
	sub := ""
	if len(rest) > 0 {
		sub = rest[0]
	}
	switch cmd {
	case "help", "--help", "-h", "version", "--version", "status", "init", "setup", "skill", "identity", "discard", "worktree", "hook", "confirm", "scan", "rules", "deinit", "commands", "chat", "backup", "upgrade", "usage":
		// confirm runs its kept command through dispatch, which sets it up in turn
		return true
	case "sync":
		return sub == "off" || sub == "on"
	case "pr":
		return sub == "list" || sub == "view"
	case "git":
		if sub == "-w" && len(rest) > 2 {
			sub = rest[2]
		}
		switch sub {
		case "status", "log", "show", "diff", "branch", "fetch":
			return true
		case "worktree":
			return len(rest) > 1 && rest[len(rest)-1] == "list"
		}
	}
	return false
}
