// Package userconf reads and writes TopicTree's own per-user config file:
// topictree init saves each store folder's path there, in a section per
// store, and every later call reads it, so no shell profile, plugin or agent
// has to pass the path. A line starting with # is a comment.
//
// Sections read: [store "<name>"] (folder, command, confirm_commands) and
// the primary store's name before them; [identity] (topictree identity);
// [pr] for topictree pr: gh, gh_config, glab, glab_config and glab_create
// (each overridden by its TOPICTREE_ variable). The key=value file 0.13.x
// wrote is read as well and converted at the first write.
package userconf

import (
	"os"
	"path/filepath"
)

// Path is the config file's path: <the user's config folder>/topictree/config
// (Go's os.UserConfigDir: $XDG_CONFIG_HOME or ~/.config on Linux,
// ~/Library/Application Support on macOS, %AppData% on Windows), or "" when
// the system names no config folder.
func Path() string {
	d, err := os.UserConfigDir()
	if err != nil || d == "" {
		return ""
	}
	return filepath.Join(d, "topictree", "config")
}
