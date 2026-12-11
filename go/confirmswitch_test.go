package main

import (
	"strings"
	"testing"

	"topictree/internal/userconf"
)

// confirm_commands in a store's section: absent or on asks, off does not,
// any other value (OFF included: values are lowercase) asks and status names
// the line.
func TestConfirmCommands(t *testing.T) {
	for _, tc := range []struct {
		name, config, store string
		on                  bool
		status              string // %p is the config file's path
	}{
		{"no config file", "", "work", true, "repository commands: confirmation on"},
		{"no section", "[store \"home\"]\nfolder = /h\nconfirm_commands = off\n", "work", true, "repository commands: confirmation on"},
		{"no field", "[store \"work\"]\nfolder = /w\n", "work", true, "repository commands: confirmation on"},
		{"on", "[store \"work\"]\nfolder = /w\nconfirm_commands = on\n", "work", true, "repository commands: confirmation on"},
		{"off", "[store \"work\"]\nfolder = /w\nconfirm_commands = off\n", "work", false,
			"repository commands: confirmation off (confirm_commands = off in [store \"work\"] of %p)"},
		{"OFF", "# mine\n[store \"work\"]\nfolder = /w\nconfirm_commands = OFF\n", "work", true,
			"repository commands: confirmation on (confirm_commands = OFF on line 4 of %p is neither on nor off; read as on)"},
		{"maybe", "primary = work\n\n[store \"work\"]\nfolder = /w\ncommand = tw\n\nconfirm_commands = maybe\n", "work", true,
			"repository commands: confirmation on (confirm_commands = maybe on line 7 of %p is neither on nor off; read as on)"},
		{"empty value reads as no field", "[store \"work\"]\nfolder = /w\nconfirm_commands =\n", "work", true, "repository commands: confirmation on"},
		{"control character shown escaped", "[store \"work\"]\nfolder = /w\nconfirm_commands = of\u202ef\n", "work", true,
			"repository commands: confirmation on (confirm_commands = of\\u202ef on line 3 of %p is neither on nor off; read as on)"},
		{"unnamed folder", "[store \"work\"]\nfolder = /w\nconfirm_commands = off\n", "", true, "repository commands: confirmation on"},
		{"old file", "store.work=/w\n", "work", true, "repository commands: confirmation on"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolateConfig(t)
			if tc.config != "" {
				writeConfig(t, tc.config)
			}
			// the store at its section's folder, as init saved it
			on, status := confirmFor(chosenStore{name: tc.store, dir: "/w"})
			want := strings.ReplaceAll(tc.status, "%p", userconf.Path())
			if on != tc.on || status != want {
				t.Errorf("confirmFor(%q at /w) = %v, %q; want %v, %q", tc.store, on, status, tc.on, want)
			}
		})
	}
}

// A store chosen with a folder that is not its saved folder (TT_STORE_DIR
// beside --store) reads as on whatever its section says.
func TestConfirmCommandsForOtherFolder(t *testing.T) {
	isolateConfig(t)
	writeConfig(t, "[store \"work\"]\nfolder = /w\nconfirm_commands = off\n")
	if on, _ := confirmFor(chosenStore{name: "work", dir: "/w"}); on {
		t.Errorf("store work at its own folder: on, want off")
	}
	if on, status := confirmFor(chosenStore{name: "work", dir: "/elsewhere"}); !on || status != "repository commands: confirmation on" {
		t.Errorf("store work at another folder: %v, %q; want on", on, status)
	}
	if on, _ := confirmFor(chosenStore{dir: "/w2"}); !on {
		t.Errorf("a folder no saved store names: off, want on")
	}
}
