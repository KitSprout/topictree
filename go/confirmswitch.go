package main

import (
	"fmt"
	"path/filepath"

	"topictree/internal/userconf"
)

const confirmOnLine = "repository commands: confirmation on"

// confirmFor reads confirm_commands in the chosen store's section of the
// config file: whether an assistant's or a job's run of a repository command
// waits for the user's confirmation, and the line status prints about it.
// Only the value off turns confirmation off; no section, no field, on and
// any other value (read as on, the line named) leave it on. A folder that is
// not the named store's saved folder (TT_STORE_DIR) takes no store's switch.
func confirmFor(c chosenStore) (on bool, status string) {
	if c.name == "" || userconf.Path() == "" {
		return true, confirmOnLine
	}
	s, ok := loadConfig().Store(c.name)
	if !ok || s.Folder == "" || filepath.Clean(s.Folder) != filepath.Clean(c.dir) {
		return true, confirmOnLine
	}
	return confirmOf(s, ok)
}

// confirmOf reads a store's section, which the caller read once.
func confirmOf(s userconf.Store, ok bool) (on bool, status string) {
	switch {
	case !ok || s.ConfirmLine == 0 || s.ConfirmCommands == "on":
		return true, confirmOnLine
	case s.ConfirmCommands == "off":
		return false, fmt.Sprintf(`repository commands: confirmation off (confirm_commands = off in [store "%s"] of %s)`, s.Name, userconf.Path())
	}
	return true, fmt.Sprintf("%s (confirm_commands = %s on line %d of %s is neither on nor off; read as on)", confirmOnLine, escapeDisplay(s.ConfirmCommands), s.ConfirmLine, userconf.Path())
}
