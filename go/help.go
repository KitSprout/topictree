package main

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

type helpEntry struct {
	Forms                 []string
	Group, Summary, Stdin string
	Exit                  string // the kind of command, which says how its exit status reads (helpFooters)
	Footer                string // the entry's own exit footer, when its exits differ from its kind's
	Options               []helpOption
	Notes, Examples       []string
}

type helpOption struct {
	Name, Value string
	Repeat      bool
	Explain     string
}

const (
	helpRead      = "Read"
	helpWrite     = "Write"
	helpProposals = "Proposals and conflicts"
	helpChecks    = "Checks"
	helpSync      = "Sync"
	helpSetup     = "Set up"
	helpGit       = "Git and branches"
	helpAbout     = "About"
)

// helpAssistantVars are the variables whose being set marks an assistant's
// shell: the ones chat and usage --clear read.
var helpAssistantVars = orWords(chatAssistantVars)

var (
	helpTopic   = helpOption{Name: "--topic", Value: "<t>", Explain: "Name the main topic. Use topic list to see the tree."}
	helpAlso    = helpOption{Name: "--also", Value: "<t>,…", Explain: "Give a comma-separated list of other topics."}
	helpDetail  = helpOption{Name: "--detail", Value: "<d>,…", Explain: "Give a comma-separated list of detail values."}
	helpSet     = helpOption{Name: "--set", Value: "<key>=<value>", Repeat: true, Explain: "Set a declared field. Give <key>= to clear it."}
	helpTest    = helpOption{Name: "--test", Explain: "Mark the record as written only for testing."}
	helpDay     = helpOption{Name: "--date", Value: "<yyyy>-<mm>-<dd>", Explain: "Use this date in the store's time zone."}
	helpRange   = helpOption{Name: "--date", Value: "<when>", Explain: "Filter by day, inclusive day range (start..end), month, quarter or year."}
	helpSection = helpOption{Name: "--section", Value: "'<heading>'", Explain: "Choose the section by heading when the page has several eligible sections."}
	helpTime    = helpOption{Name: "--time", Value: "<hh>:<mm>", Explain: "Use this time in the store's time zone for the entry."}
	helpParent  = helpOption{Name: "--parent", Value: "<task>", Explain: "Set the parent task."}
	helpSeries  = helpOption{Name: "--series", Value: "<letters>", Explain: "Use this series when assigning a number to the page."}
	helpTree    = helpOption{Name: "--under", Value: "<node>", Explain: "Set the parent node in the topic tree."}
	helpRelated = helpOption{Name: "--related", Value: "<t>,…", Explain: "Give a comma-separated list of related topics."}
	helpNames   = helpOption{Name: "--names", Value: "<n>,…", Explain: "Give a comma-separated list of other names for this topic."}
	helpAddRel  = helpOption{Name: "--add-related", Value: "<t>,…", Explain: "Add to the list of related topics."}
	helpAddName = helpOption{Name: "--add-names", Value: "<n>,…", Explain: "Add to the list of other names for this topic."}
	helpWT      = helpOption{Name: "-w|--worktree", Value: "<worktree>", Explain: "Select a TopicTree worktree by name."}
)

// Forms omit the common "topictree " prefix. Alternatives outside brackets
// are separate strings so the same data drives display and command matching.
var helpTable = []helpEntry{
	{
		Forms: []string{"now [<topic>] [--json]"}, Group: helpRead, Exit: exitRead,
		Summary: "Show open tasks, or one topic's decisions, tasks and page.",
		Options: []helpOption{{Name: "--json", Explain: "Print one JSON document."}},
		Notes: []string{"Without a topic, tasks are grouped by state. With a topic, show its decisions in force, open tasks and page. See the guide for the text layout.",
			"With --json, print it as one JSON document with a version; notes go to standard error, and a refusal prints no document."},
		Examples: []string{"topictree now", "topictree now garden --json"},
	},
	{
		Forms: []string{"log <topic> [--all]"}, Group: helpRead, Exit: exitRead,
		Summary:  "Show the last 30 notes, fixes, page check-ins and task entries.",
		Options:  []helpOption{{Name: "--all", Explain: "Show the whole log for the topic."}},
		Examples: []string{"topictree log garden --all"},
	},
	{
		Forms: []string{"find [<words>…] [--date <when>] [--part record|page|entry|checkbox]… [--kind <kind>]… [--topic <node>] [--state <state>] [--where <filter>]… [--by <key>]… [--sum <field>]… [--all-words] [--json] [--text] [--test]"}, Group: helpRead, Exit: exitRead,
		Summary: "Find records, pages, entries and checkboxes.",
		Options: []helpOption{
			helpRange,
			{Name: "--part", Value: "record|page|entry|checkbox", Repeat: true, Explain: "Include items of the specified parts."},
			{Name: "--kind", Value: "<kind>", Repeat: true, Explain: "Include items of the specified store kinds. With --kind task, a task's entries appear as entry rows."},
			{Name: "--topic", Value: "<node>", Explain: "Match the node or its descendants via the main topic, also or detail."},
			{Name: "--state", Value: "<state>", Explain: "Match a store state or a category such as open or done."},
			{Name: "--where", Value: "<filter>", Repeat: true, Explain: "Require every filter to match. Use key=value, key!=value, key:none or key:pending."},
			{Name: "--by", Value: "<key>", Repeat: true, Explain: "Print a grouping table for each key. Use page to group by the containing page."},
			{Name: "--sum", Value: "<field>", Repeat: true, Explain: "Add overall and per-group totals for a declared number field."},
			{Name: "--all-words", Explain: "Require every word to match the same item, including ids and task numbers."},
			{Name: "--json", Explain: "Print one JSON document."},
			{Name: "--text", Explain: "Include the full text with each result. The summary line shows at most 200 characters of text."},
			{Name: "--test", Explain: "Show only records marked as written for testing."},
		},
		Notes: []string{
			"With no matches, text output says No items. and exits 0.",
			"A query of whole ids and task numbers lists the items they name and reports missing or ambiguous names on stderr.",
			"In a word search, every word must match the same item. A task number can also match an item that refers to the task by id.",
			"Date and number filters also take <, <=, > and >=.",
		},
		Examples: []string{"topictree find --part record --kind note --topic garden --text", "topictree find --part page --where 'next_review<=today'"},
	},
	{
		Forms: []string{"topic list"}, Group: helpRead, Exit: exitRead,
		Summary:  "Show the store's tree of closed values and open topics.",
		Examples: []string{"topictree topic list"},
	},
	{
		Forms: []string{"settings"}, Group: helpRead, Exit: exitRead,
		Summary: "Show the store's kinds, fields, tree, states and paths.",
		Notes: []string{
			"For each folder, show its kind, write mode, route and the paths entry that declares it.",
			"About this store, when the settings say something of it, comes right after the Store line; a value equal to its default is left out, and the guide names those defaults.",
		},
		Examples: []string{"topictree settings"},
	},
	{
		Forms: []string{"rules"}, Group: helpRead, Exit: exitRead,
		Summary:  "Show the store's rules for assistants and its about lines.",
		Notes:    []string{"Read the rules file named in topictree.yaml as of the store folder's commit. This command always exits 0."},
		Examples: []string{"topictree rules"},
	},
	{
		Forms: []string{"status [--json]", "status <proposal id>"}, Group: helpRead, Exit: exitRead,
		Summary: "Show the store folder's state or one proposal.",
		Options: []helpOption{{Name: "--json", Explain: "Print the store folder's status as JSON."}},
		Notes: []string{
			"Status includes commits to push, write and command proposals, work set aside or not checked in, the repair count, Claude Code skill setup, Claude Code's permission entries that are missing, and a short command that is missing, another file, a link elsewhere or another program on the PATH.",
			"A line that only states the normal value is left out; when nothing waits, status prints Nothing waits: and the kinds of work that could wait; --json holds the facts left out of the text.",
		},
		Examples: []string{"topictree status", "topictree status --json"},
	},
	{
		Forms: []string{"commands [<word>]"}, Group: helpRead, Exit: exitRead,
		Summary: "List user-defined commands or explain one word.",
		Notes: []string{
			"The listing includes refusals and file problems and exits 0.",
			"Repository definitions come from HEAD for assistants and jobs, and from disk for the user. Disk marks are relative to HEAD.",
			"Assistants and jobs propose repository command versions that have not been confirmed on this machine, unless that store's section of the config file says confirm_commands = off (for the store folder topictree init set up).",
		},
		Examples: []string{"topictree commands", "topictree commands build-pages"},
	},
	{
		Forms: []string{"add note --topic <t> [--also <t>,…] [--detail <d>,…] [--set <key>=<value>]… [--test]"}, Group: helpWrite, Exit: exitWrite,
		Summary:  "Record what was done and why.",
		Stdin:    "The note text.",
		Options:  []helpOption{helpTopic, helpAlso, helpDetail, helpSet, helpTest},
		Examples: []string{"topictree add note --topic garden <<'EOF'\nMoved the seedlings outside after the last frost.\nEOF"},
	},
	{
		Forms: []string{"add decision --topic <t> [--also <t>,…] [--detail <d>,…] [--replaces <id> | --amends <id>] [--allow '<kind>,…'] [--set <key>=<value>]… [--test]"}, Group: helpWrite, Exit: exitWrite,
		Summary: "Record a decision and the words it rests on.",
		Stdin:   "The decision statement followed by ## Words, ## Premises and ## Overrides.",
		Options: []helpOption{
			helpTopic, helpAlso, helpDetail,
			{Name: "--replaces", Value: "<id>", Explain: "Replace the decision named by id."},
			{Name: "--amends", Value: "<id>", Explain: "Amend the decision named by id."},
			{Name: "--allow", Value: "'<kind>,…'", Explain: "Allow the listed refused kinds, each the kind the refusal named, without its article (a built-in kind, or a store pattern's label), only after the user sees the refused words and agrees."},
			helpSet, helpTest,
		},
		Examples: []string{"topictree add decision --topic garden <<'EOF'\nPut the seedlings outside after the last frost.\n\n## Words\n「Wait until the last frost before putting the seedlings outside.」\n\n## Premises\n- Seedlings can be damaged by frost.\n\n## Overrides\nNothing.\nEOF"},
	},
	{
		Forms: []string{"add task --title '<text>' [--date <yyyy>-<mm>-<dd>] [--topic <t>] [--also <t>,…] [--detail <d>,…] [--parent <task>] [--series <letters>] [--set state=<s>] [--set <key>=<value>]…"}, Group: helpWrite, Exit: exitWrite,
		Summary: "Create a task page.",
		Stdin:   "Optional page text.",
		Options: []helpOption{
			{Name: "--title", Value: "'<text>'", Explain: "Give the task its title."},
			helpDay, helpTopic, helpAlso, helpDetail, helpParent, helpSeries,
			{Name: "--set", Value: "state=<s> or <key>=<value>", Repeat: true, Explain: "Set the starting state once or set another declared field. The default is the first open state."},
		},
		Examples: []string{"topictree add task --title 'Water seedlings' --topic garden </dev/null"},
	},
	{
		Forms: []string{"add <kind> [--title '<text>'] [--date <yyyy>-<mm>-<dd>] [--topic <t>] [--also <t>,…] [--detail <d>,…] [--series <letters>] [--set <key>=<value>]…"}, Group: helpWrite, Exit: exitWrite,
		Summary: "Create a page of a kind the store declares.",
		Stdin:   "Optional page text.",
		Options: []helpOption{
			{Name: "--title", Value: "'<text>'", Explain: "Give the page its title. Required if the kind's path or template uses {title}."},
			helpDay, helpTopic, helpAlso, helpDetail, helpSeries, helpSet,
		},
		Examples: []string{"topictree add journal --date 2026-04-20 </dev/null"},
	},
	{
		Forms: []string{"entry <page id> [--section '<heading>'] [--time <hh>:<mm>] [--date <yyyy>-<mm>-<dd>] [--set <key>=<value>]… [--after-close]"}, Group: helpWrite, Exit: exitWrite,
		Summary: "Add an entry to a page.",
		Stdin:   "For a section with {title}, the first line is the title. Otherwise, supply optional body text.",
		Options: []helpOption{
			helpSection, helpTime, helpDay, helpSet,
			{Name: "--after-close", Explain: "Append a late entry to a closed task, marked (after close)."},
		},
		Notes:    []string{"A task entry leaves its state unchanged. A duplicate task entry reports \"Already\" and writes nothing."},
		Examples: []string{"topictree entry \"$task_id\" <<'EOF'\nWatered the seedlings.\nEOF"},
	},
	{
		Forms: []string{"update <task> --set state=<s> [--set owner=|recheck=|blocked_by=<value>] [--set <key>=<value>]… [--section '<heading>'] [--date <yyyy>-<mm>-<dd>] [--time <hh>:<mm>]"}, Group: helpWrite, Exit: exitWrite,
		Summary: "Change a task's state and add an entry recording it.",
		Stdin:   "The text of the state-change entry.",
		Options: []helpOption{
			{Name: "--set", Value: "state=<s> or <key>=<value>", Repeat: true, Explain: "Set the new state once. Set or clear owner, recheck or blocked_by, or supply declared entry fields."},
			helpSection, helpDay, helpTime,
		},
		Notes:    []string{"Asking a closed task for the state it already has reports \"Already\" and writes nothing."},
		Examples: []string{"topictree update \"$task_id\" --set state=done <<'EOF'\nThe seedlings are in their new pots.\nEOF"},
	},
	{
		Forms: []string{"update <checkbox id> --set state=<s>"}, Group: helpWrite, Exit: exitWrite,
		Summary:  "Close, drop or reopen a checkbox.",
		Options:  []helpOption{{Name: "--set", Value: "state=<s>", Explain: "Use the store's first done, dropped or open state."}},
		Examples: []string{"topictree update \"$checkbox_id\" --set state=done"},
	},
	{
		Forms: []string{strings.TrimPrefix(updateEntryUsage, "topictree ")}, Group: helpWrite, Exit: exitWrite,
		Summary: "Change a field in an entry line.",
		Options: []helpOption{
			{Name: "--set", Value: "<field>=<value>", Explain: "Set one field in the entry line."},
			{Name: "--was", Value: "<old value>", Explain: "Require the field to have this value before changing it."},
			{Name: "--was-pending", Explain: "Require the field to be pending before changing it."},
		},
		Notes:    []string{"An unstable id requires --was or --was-pending."},
		Examples: []string{"topictree update \"$entry_id\" --set count=3 --was 2"},
	},
	{
		Forms: []string{"update <id> [--topic <t>] [--also <t>,…] [--detail <d>,…] [--parent <task>] [--set <key>=<value>]…"}, Group: helpWrite, Exit: exitWrite,
		Summary:  "Change a page's fields.",
		Options:  []helpOption{helpTopic, helpAlso, helpDetail, helpParent, helpSet},
		Examples: []string{"topictree update \"$task_id\" --set owner="},
	},
	{
		Forms: []string{"update <task> --renumber"}, Group: helpWrite, Exit: exitWrite,
		Summary:  "Assign a new number after another machine took the task's number.",
		Options:  []helpOption{{Name: "--renumber", Explain: "Replace the conflicting number. Give this option alone."}},
		Examples: []string{"topictree update \"$task_id\" --renumber"},
	},
	{
		Forms: []string{"checkbox <page id> [--section '<heading>']"}, Group: helpWrite, Exit: exitWrite,
		Summary:  "Add an open checkbox.",
		Stdin:    "The checkbox text on one line.",
		Options:  []helpOption{helpSection},
		Examples: []string{"topictree checkbox \"$task_id\" <<'EOF'\nWater seedlings.\nEOF"},
	},
	{
		Forms: []string{"checkin <path>… [--why '<one line>'] [--set <key>=<value>]… [--test]"}, Group: helpWrite, Exit: exitWrite,
		Summary: "Check in files edited by hand in the store folder.",
		Options: []helpOption{
			{Name: "--why", Value: "'<one line>'", Explain: "Give the reason for the edit. Required for a topic page."},
			{Name: "--set", Value: "<key>=<value>", Repeat: true, Explain: "Set a declared field on the topic page's change record."},
			{Name: "--test", Explain: "Mark the topic page's change record as written only for testing."},
		},
		Notes: []string{
			"Use for pages, topictree.yaml, list files, the commands file and the store's own files.",
			"A topic page holds only how things are now. Start with # <Title> and the topic pointer on the next line (" + pointerHead + "<topic>" + pointerTail + "). Then use ## What it is, ## Current setup, ## Rules and limits and ## Pitfalls. TopicTree adds the pointer if it is missing.",
			"The strictest route across the paths decides whether to commit and push, propose the change, or make a branch pr topictree/<id> for a pull request.",
		},
		Examples: []string{"topictree checkin pages/garden.md --why 'Update the planting schedule'"},
	},
	{
		Forms: []string{"fix <note id> [--set <key>=<value>]… [--test]"}, Group: helpWrite, Exit: exitWrite,
		Summary:  "Record a correction to a note.",
		Stdin:    "The correction. Its first line is the summary.",
		Options:  []helpOption{helpSet, helpTest},
		Examples: []string{"topictree fix \"$note_id\" <<'EOF'\nThe seedlings were moved on Monday.\nEOF"},
	},
	{
		Forms: []string{"refile <decision or note id> --topic <t> [--also <t>,…] [--detail <d>,…] [--set <key>=<value>]… [--test]"}, Group: helpWrite, Exit: exitWrite,
		Summary:  "File a decision or note under different topics.",
		Stdin:    "The reason for moving it. Its first line is the summary.",
		Options:  []helpOption{helpTopic, helpAlso, helpDetail, helpSet, helpTest},
		Examples: []string{"topictree refile \"$note_id\" --topic garden <<'EOF'\nFile this under the planting work.\nEOF"},
	},
	{
		Forms: []string{"topic add <slug> --under <node> [--also <top-level>,…] [--related <t>,…] [--names <n>,…] [--set <key>=<value>]… [--test]"}, Group: helpWrite, Exit: exitWrite,
		Summary: "Add an open topic to the tree.",
		Stdin:   "The topic's one-line description.",
		Options: []helpOption{
			helpTree,
			{Name: "--also", Value: "<top-level>,…", Explain: "Give a comma-separated list of other top-level tree values."},
			helpRelated, helpNames, helpSet, helpTest,
		},
		Examples: []string{"topictree topic add seedlings --under garden <<'EOF'\nStarting and caring for seedlings.\nEOF"},
	},
	{
		Forms: []string{"topic update <slug> [--under <node>] [--also …] [--related …] [--names …] [--add-related …] [--add-names …] [--set <key>=<value>]… [--test]"}, Group: helpWrite, Exit: exitWrite,
		Summary: "Update a topic's place, other fields or description.",
		Stdin:   "Optional new one-line description.",
		Options: []helpOption{
			helpTree,
			{Name: "--also", Value: "<top-level>,…", Explain: "Replace the list of other top-level tree values. An empty value clears it."},
			{Name: "--related", Value: "<t>,…", Explain: "Replace the list of related topics. An empty value clears it."},
			{Name: "--names", Value: "<n>,…", Explain: "Replace the list of other names for this topic. An empty value clears it."},
			helpAddRel, helpAddName, helpSet, helpTest,
		},
		Notes:    []string{"Each option changes only its own key; --add-related and --add-names change the keys of --related and --names."},
		Examples: []string{"topictree topic update seedlings --names 'plant starts' </dev/null"},
	},
	{
		Forms: []string{"topic rename|merge <from> <to> [--set <key>=<value>]… [--test]"}, Group: helpWrite, Exit: exitWrite,
		Summary:  "Rename or merge a topic, keeping its lineage.",
		Stdin:    "Optional new one-line description.",
		Options:  []helpOption{helpSet, helpTest},
		Notes:    []string{"The topic's page moves with it.", "A merge keeps the other names and the related topics of both."},
		Examples: []string{"topictree topic rename seedlings plant-starts </dev/null", "topictree topic merge seedlings garden </dev/null"},
	},
	{
		Forms: []string{"value add <field or list file> <value>"}, Group: helpWrite, Exit: exitWrite,
		Summary:  "Propose a new value for a declared list.",
		Stdin:    "The value's one-line definition.",
		Notes:    []string{"The user confirms the proposal."},
		Examples: []string{"topictree value add location greenhouse <<'EOF'\nThe glass greenhouse beside the garden.\nEOF"},
	},
	{
		Forms: []string{"value add <tree's list file> <value> [--under <closed value>]"}, Group: helpWrite, Exit: exitWrite,
		Summary:  "Propose a new closed value for the tree.",
		Stdin:    "The value's one-line definition.",
		Options:  []helpOption{{Name: "--under", Value: "<closed value>", Explain: "Put the value under this closed value in the tree."}},
		Notes:    []string{"The user confirms the proposal."},
		Examples: []string{"topictree value add lists/areas.md seedlings --under garden <<'EOF'\nWork on seedlings.\nEOF"},
	},
	{
		Forms: []string{"anchor <entry id or checkbox id> [--fingerprint <fingerprint>]"}, Group: helpWrite, Exit: exitWrite,
		Summary:  "Give an entry or checkbox a stable id.",
		Options:  []helpOption{{Name: "--fingerprint", Value: "<fingerprint>", Explain: "Use the fingerprint from find --json. Required for an entry named by its place."}},
		Notes:    []string{"The anchor is a mark at the end of the item's first line."},
		Examples: []string{"topictree anchor \"$entry_id\" --fingerprint \"$fingerprint\""},
	},
	{
		Forms: []string{"repair <id or path>", "repair <path> --remove"}, Group: helpWrite, Exit: exitWrite,
		Summary:  "Repair a record listed by check.",
		Stdin:    "The whole corrected file for an in-place repair.",
		Options:  []helpOption{{Name: "--remove", Explain: "Remove a non-record in the records folder, or a record if remove_records is true."}},
		Examples: []string{"topictree repair \"$record_id\" < corrected.md", "topictree repair records/stray.txt --remove"},
	},
	{
		Forms: []string{"batch [--dry-run]"}, Group: helpWrite, Exit: exitWrite,
		Summary: "Apply several writes together.",
		Stdin:   "One JSON object per line. Each has args and the text for that command.",
		Options: []helpOption{{Name: "--dry-run", Explain: "Run the checks and print outcomes without landing any writes."}},
		Notes: []string{
			"Accepts " + batchHeld + ". Each write runs its own checks and commits in a scratch worktree.",
			"When all pass, their commits land together and one push follows. A refused line or a write that needs the user's confirmation lands nothing.",
			"User-defined commands are refused.",
		},
		Examples: []string{"topictree batch --dry-run <<'EOF'\n{\"args\": [\"entry\", \"task-2026-04-20\"], \"text\": \"Watered the seedlings.\"}\nEOF"},
	},
	{
		Forms: []string{"confirm <id> '<text>'", "discard <id>"}, Group: helpProposals, Exit: exitWrite, Footer: helpConfirmExits,
		Summary:  "Confirm or drop a proposed write or user-defined command.",
		Notes:    []string{"Run the printed confirm command once the user agrees."},
		Examples: []string{"topictree confirm \"$proposal_id\" \"$proposal_text\"", "topictree discard \"$proposal_id\""},
	},
	{
		Forms: []string{"resolve [--drop <n>]"}, Group: helpProposals, Exit: exitWrite,
		Summary: "Set aside conflicting commits after a sync stops.",
		Options: []helpOption{{Name: "--drop", Value: "<n>", Explain: "Drop the numbered work set aside by resolve once it has been redone."}},
		Notes: []string{
			"Resolve sets aside the store folder's unpushed commits that changed the conflicting file, pushes the rest and prints this store folder's versions to redo.",
		},
		Examples: []string{"topictree resolve", "topictree resolve --drop 1"},
	},
	{
		Forms: []string{"check [--full]"}, Group: helpChecks, Exit: exitCheck,
		Summary: "List the store's problems and their fixes.",
		Options: []helpOption{{Name: "--full", Explain: "Read every file to check links, citations and the index. Run it by hand."}},
		Notes: []string{
			"The check includes checkout line endings and problems in repository and local commands files.",
			"For assistants and jobs it also reports working-copy command definition errors, marked [working copy].",
			"The full check reports broken internal links and citations of replaced decisions. It compares the index with a full rebuild, reports any difference and rebuilds the index if needed.",
		},
		Examples: []string{"topictree check", "topictree check --full"},
	},
	{
		Forms: []string{"check -w|--worktree <worktree>"}, Group: helpChecks, Exit: exitCheck,
		Summary:  "Check a worktree's branch against the configured branch.",
		Options:  []helpOption{helpWT},
		Examples: []string{"topictree check -w garden-edits"},
	},
	{
		Forms: []string{"check file <repository path> <file on disk>"}, Group: helpChecks, Exit: exitCheck,
		Summary:  "Check one file as it would stand in the store.",
		Notes:    []string{"This includes the repository commands file. Give its configured repository path and the draft file on disk."},
		Examples: []string{"topictree check file commands.yaml ./commands-draft.yaml"},
	},
	{
		Forms: []string{"check --staged [-w|--worktree <worktree>]"}, Group: helpChecks, Exit: exitCheck,
		Summary: "Run the commit checks on staged changes and list every problem.",
		Options: []helpOption{
			{Name: "--staged", Explain: "Check the staged changes using the commit checks."},
			helpWT,
		},
		Examples: []string{"topictree check --staged --worktree garden-edits"},
	},
	{
		Forms: []string{"check changes [--date <when>] [--json]"}, Group: helpChecks, Exit: exitRead,
		Summary:  "List commits that changed frozen text or edited a record by hand.",
		Options:  []helpOption{helpRange, {Name: "--json", Explain: "Print one JSON document containing the changes."}},
		Examples: []string{"topictree check changes --date 2026-04 --json"},
	},
	{
		Forms: []string{"scan [--json]"}, Group: helpChecks, Exit: exitCheck,
		Summary:  "Show where text meets the refusal patterns.",
		Stdin:    "The text to scan.",
		Options:  []helpOption{{Name: "--json", Explain: "Print one JSON document."}},
		Notes:    []string{"Reports line, start, end, label and kind without printing the matched text."},
		Examples: []string{"topictree scan --json < draft.md"},
	},
	{
		Forms: []string{"sync"}, Group: helpSync, Exit: exitWrite, Footer: helpSyncExits,
		Summary:  "Fetch, combine, check and push now.",
		Notes:    []string{"The store's sync setting in topictree.yaml selects merge or rebase. The first line names the outcome."},
		Examples: []string{"topictree sync"},
	},
	{
		Forms: []string{"sync off", "sync on"}, Group: helpSync, Exit: exitSetup,
		Summary: "Turn this store folder's automatic sync off or on.",
		Notes: []string{
			"With sync off, writes stay in this store folder and reading commands stay off the network. To push them, run topictree sync.",
		},
		Examples: []string{"topictree sync off", "topictree sync on"},
	},
	{
		Forms: []string{"init [--dir <folder>] --host <name> [--remote <url>] [--branch <name>] [--name <store name>] [--owner <e-mail>]… [--timezone <zone>] [--primary] [--cmd <word>]"}, Group: helpSetup, Exit: exitSetup, Footer: helpInitExits,
		Summary: "Set up a store folder on this machine and save its path.",
		Options: []helpOption{
			{Name: "--dir", Value: "<folder>", Explain: "Use this absolute path for the store folder. Without it, a --remote that no saved store uses is cloned into ~/topictree/<store name> unless a store is selected (--store or TT_STORE_DIR); otherwise init works on the selected or matching saved store."},
			{Name: "--name", Value: "<store name>", Explain: "Name a new store; it is written into the topictree.yaml init writes. An existing topictree.yaml's name must match."},
			{Name: "--host", Value: "<name>", Explain: "Give the store folder its machine name using lowercase letters, digits and hyphens."},
			{Name: "--remote", Value: "<url>", Explain: "Clone this remote, or name the remote of an existing clone."},
			{Name: "--branch", Value: "<name>", Explain: "Use this branch. A new clone defaults to main."},
			{Name: "--owner", Value: "<e-mail>", Repeat: true, Explain: "Name each hand-commit owner's email when creating the store settings."},
			{Name: "--timezone", Value: "<zone>", Explain: "Set the store's IANA time zone when creating its settings. The default is the machine's zone."},
			{Name: "--primary", Explain: "Make this named store the default for calls that name no store."},
			{Name: "--cmd", Value: "<word>", Explain: "Choose a short command for a named store instead of tt and the first letter of its name."},
		},
		Notes: []string{
			"A new store needs --owner. A second store is saved beside the first by the name in its topictree.yaml.",
			"Without --dir, the clone goes into a temporary folder in ~/topictree and is renamed to the store's name once it is read; a folder of that name that is there already stops init.",
			"When a saved store's topictree.yaml names it another name, init renames its section; the folder stays where it is.",
			"A new clone uses core.autocrlf=false and core.eol=lf.",
			"A single store gets tt whether or not it has a name. With several stores, tt selects the primary store if one is set.",
			"It is safe to rerun topictree init --dir <folder> --host <name> on an initialized store to recreate a missing short command.",
		},
		Examples: []string{"topictree init --host \"$host\" --remote \"$remote\" --branch main", "topictree init --dir \"$store_dir\" --host \"$host\""},
	},
	{
		Forms: []string{"deinit [--store <name>]"}, Group: helpSetup, Exit: exitSetup,
		Summary: "Remove a store's setup from this machine.",
		Options: []helpOption{{Name: "--store", Value: "<name>", Explain: "Name the store to take off. The default is the primary or only store."}},
		Notes: []string{
			"Refused while the store folder holds work the remote lacks, a git stash among it.",
			"Refused too when what deleting its folders would lose cannot be told: something there cannot be read, or a folder git does not list as a worktree is in <store folder>.worktrees or a folder in it that holds a worktree. The message names each and the way out.",
			"Removes the store from the config file, its short command, skill and permission entries, and any shared setup if this is the last store. Prints what to delete by hand.",
		},
		Examples: []string{"topictree deinit", "topictree deinit --store garden"},
	},
	{
		Forms: []string{"chat [<arguments>…]"}, Group: helpSetup, Exit: exitChat,
		Summary: "Start your assistant program in the folder this machine's chat.yaml names.",
		Notes: []string{
			"chat.yaml lies beside TopicTree's config file and holds dir (absolute, or starting with ~/) and run (the program, which may also start with ~/, and its fixed arguments), for example dir: ~/notes and run: [claude].",
			"Every argument after chat goes to the program unchanged: topictree chat -c is claude -c in that folder. It works the same through a short command.",
			"Refused where TopicTree recognises an assistant's shell (" + helpAssistantVars + " is set), inside a user-defined command or a job, and when the folder is, lies inside or holds a store folder. TopicTree's call variables do not reach the program, nor do git's location variables (GIT_DIR and the like).",
		},
		Examples: []string{"topictree chat", "topictree chat -c"},
	},
	{
		Forms: []string{"backup [--dir <folder>]"}, Group: helpSetup, Exit: exitSetup,
		Summary: "Copy this machine's TopicTree files to a dated folder; the default place keeps three.",
		Options: []helpOption{
			{Name: "--dir", Value: "<folder>", Explain: "Put the backup in this absolute folder instead of backups/ beside the config file. Refused inside a git work tree (also through a link), the backups folder or Claude Code's skills folder. Nothing there is ever deleted, a leftover .partial included."},
		},
		Notes: []string{
			"Copies the config file, chat.yaml, the local commands.yaml and the skill folders TopicTree installed in Claude Code's config folder; logs/ is not copied. A link inside a skill folder is not followed and is named; a file or folder that cannot be read stops the backup, named, and none is made; so does a settings path (the config file, chat.yaml, commands.yaml) that is there and is not a file.",
			"Backups are folders named for the date and time (backups/2026-12-11-093000). The default place keeps the last three; a backup holding the same files as the latest is not made. Run from an assistant's shell or a job, it deletes nothing. Folders and files are private to the user.",
			"A backup is written as <name>.partial and renamed when complete; a .partial an interrupted run left in the default place is removed by the next backup there once it is an hour old.",
			"To restore, copy the files back to the config folder and the skill folders back to Claude Code's skills/ folder, then run topictree setup claude.",
		},
		Examples: []string{"topictree backup", "topictree backup --dir /Users/you/safe"},
	},
	{
		Forms: []string{"usage [--no-names]", "usage --clear"}, Group: helpSetup, Exit: exitSetup,
		Summary: "Summarise the usage log, or remove the log files.",
		Options: []helpOption{
			{Name: "--no-names", Explain: "Replace store names, user-defined command words and session ids with store-1, command-1, session-1 and so on, so that the text can be forwarded."},
			{Name: "--clear", Explain: "Remove usage.log, topictree-debug.log, their .1 files and lock files in the logs folder beside the config file, and name what was removed. It takes no other option. A file named by TOPICTREE_DEBUG=<file> is left. Refused where TopicTree recognises an assistant's shell (" + helpAssistantVars + " is set, or TOPICTREE_BY=agent) and in a job."},
		},
		Notes: []string{
			"The usage log is off until usage = on is set under [log] in the config file; this command shows what it holds and never turns it on. It needs no store.",
			"The summary gives the period and the number of calls; per command the calls, median and slowest milliseconds and average git processes; refusals by kind and caller; non-zero exits by caller; calls by store; and for the newest ten sessions the calls, proposals, refusals, repeated refusals and help calls. A call that is killed leaves no line.",
			"Lines that are not usage lines are skipped and counted. With the log off and no file, it says so and how to turn the log on.",
		},
		Examples: []string{"topictree usage", "topictree usage --no-names"},
	},
	{
		Forms: []string{"upgrade [--check] [--version <X.Y.Z>] [--force] [--backup]"}, Group: helpSetup, Exit: exitSetup, Footer: helpUpgradeExits,
		Summary: "Replace this program with the latest release, or say whether one is out.",
		Options: []helpOption{
			{Name: "--check", Explain: "Only say whether a newer release is out. Nothing is downloaded or written."},
			{Name: "--version", Value: "<X.Y.Z>", Explain: "Install this release instead of the latest (vX.Y.Z works too): the running one again, or an older one down to 0.13.0, which is a rollback (it always makes a backup first)."},
			{Name: "--force", Explain: "Go on past the before-upgrade checks; what they found is still printed. A rollback, or an upgrade with --backup, does not go on past a config file that cannot be read, which it backs up first."},
			{Name: "--backup", Explain: "Back up this machine's TopicTree files first, as topictree backup does."},
		},
		Notes: []string{
			"Downloads the release's file for this system and its SHA256SUMS, checks one against the other, runs the new program to see its version, and only then moves it over the program file in one step. A run cut short leaves the old program; what it left beside it, the next upgrade removes.",
			"Stops while a store has proposals waiting, commits not pushed, or an interrupted write or sync, naming each, and when the config file cannot be read; --force goes on. A store folder that is missing is named and does not stop it.",
			"From an assistant's shell or a job it makes a proposal instead: confirming it downloads that version again and checks it against the checksum kept in the proposal. Inside a user-defined command only --check runs.",
			"An older --version is a rollback: a backup is made first, the skills topictree wrote in Claude Code are removed so that the older version writes its own, and for 0.13.x the config file is first written in that version's format (the file as it was is kept in backups/config-before-downgrade).",
			"Nothing checks for releases on its own: the network is used only when upgrade runs.",
		},
		Examples: []string{"topictree upgrade --check", "topictree upgrade --version 0.15.0 --backup"},
	},
	{
		Forms: []string{"setup claude [--check | --skills]"}, Group: helpSetup, Exit: exitSetup,
		Summary: "Assemble Claude Code skills and set store permissions.",
		Options: []helpOption{
			{Name: "--check", Explain: "Show the changes without applying them."},
			{Name: "--skills", Explain: "Write only the skill files."},
		},
		Notes:    []string{"Setup adds an ask rule for edits to the local commands.yaml."},
		Examples: []string{"topictree setup claude --check", "topictree setup claude --skills"},
	},
	{
		Forms: []string{"setup key"}, Group: helpSetup, Exit: exitSetup, Footer: helpKeyExits,
		Summary:  "Set up the store folder's GitHub key.",
		Examples: []string{"topictree setup key"},
	},
	{
		Forms: []string{"skill list"}, Group: helpSetup, Exit: exitSetup,
		Summary:  "List shipped policy templates and the store's copies and bases.",
		Examples: []string{"topictree skill list"},
	},
	{
		Forms: []string{"skill copy <template>"}, Group: helpSetup, Exit: exitSetup,
		Summary:  "Copy a template and save its base for check-in.",
		Examples: []string{"topictree skill copy topic-pages"},
	},
	{
		Forms: []string{"skill diff <template>"}, Group: helpSetup, Exit: exitSetup,
		Summary:  "Compare the saved base and store copy with the shipped template.",
		Examples: []string{"topictree skill diff topic-pages"},
	},
	{
		Forms: []string{"skill rebase <template>"}, Group: helpSetup, Exit: exitSetup,
		Summary:  "Accept the shipped base and update the copy's marker for check-in.",
		Examples: []string{"topictree skill rebase topic-pages"},
	},
	{
		Forms: []string{"identity [<name> | --remove]"}, Group: helpSetup, Exit: exitSetup,
		Summary:  "Show or set the Claude Code config folder's commit name.",
		Options:  []helpOption{{Name: "--remove", Explain: "Clear the commit name saved for this Claude Code config folder."}},
		Notes:    []string{"The name becomes the local part of <name>@topictree.invalid, and of <name>@assistant.topictree.invalid on an assistant's worktree commits."},
		Examples: []string{"topictree identity", "topictree identity assistant"},
	},
	{
		Forms: []string{
			"git [-w|--worktree <worktree>] status|log|show|diff|branch|fetch|commit|push|pull|merge|help", "git worktree list",
			"git [-w|--worktree <worktree>] commit [-m|--message '<summary>'] [-- <paths>]",
		}, Group: helpGit, Exit: exitWrite, Footer: helpGitExits,
		Summary: "Run supported Git commands in a store or worktree.",
		Stdin:   "In the store folder without -m, the check-in reason. A worktree commit reads no stdin and refuses text put there (on Windows, text on a pipe is not seen).",
		Options: []helpOption{
			helpWT,
			{Name: "-m|--message", Value: "'<summary>'", Explain: "In a worktree, give the commit message: the summary, then a blank line and the body. Several -m join as paragraphs. In the store folder, the check-in reason, once."},
			{Name: "--", Value: "<paths>", Explain: "End the commit options and name the paths to commit."},
		},
		Notes: []string{"In the store folder, push and pull run a sync. Merge works in a worktree.",
			"In an assistant's run, a worktree commit or merge is authored and committed as <name> <<name>@assistant.topictree.invalid>, <name> being the config folder's name (topictree identity) or assistant-<host>. The checks judge it as an agent's.",
			"Run topictree git help for the supported Git commands."},
		Examples: []string{"topictree git status",
			"topictree git -w garden-edits commit -m \"$(cat <<'EOF'\nUpdate planting schedule\n\nThe beds move a week later.\nEOF\n)\" -- lists/area.md"},
	},
	{
		Forms: []string{"worktree add <name>", "worktree list", "worktree remove <name> [--force]"}, Group: helpGit, Exit: exitSetup,
		Summary:  "Manage branches for hand edits beside the store folder.",
		Options:  []helpOption{{Name: "--force", Explain: "Remove the worktree and discard its uncommitted changes. An unmerged branch is kept."}},
		Examples: []string{"topictree worktree add garden-edits", "topictree worktree remove garden-edits"},
	},
	{
		Forms: []string{"pr create <worktree or topictree/<id>>", "pr list", "pr view <number>", "pr drop topictree/<id>"}, Group: helpGit, Exit: exitSetup,
		Summary:  "Manage pull or merge requests for the store's branches.",
		Stdin:    "For create, give the title, a blank line and the description.",
		Notes:    []string{"Uses gh for pull requests and glab for a store whose host is gitlab. The user merges the request."},
		Examples: []string{"topictree pr list", "topictree pr create garden-edits < request.md"},
	},
	{
		Forms: []string{"version [--source]"}, Group: helpAbout, Exit: exitRead,
		Summary:  "Show the version, source checksum and executable path.",
		Options:  []helpOption{{Name: "--source", Explain: "Print only the full source checksum."}},
		Examples: []string{"topictree version", "topictree version --source"},
	},
	{
		Forms: []string{"help [<command>…]"}, Group: helpAbout, Exit: exitRead,
		Summary: "Show the overview or detailed command help.",
		Notes: []string{
			"The overview includes the store's user-defined commands. Use topictree help options for general options and environment variables.",
			"Use topictree help add <kind> to see a kind as the store declares it.",
			"Use topictree help <word> for a user-defined command. The child's own --help goes to the child.",
			"Custom command usage and examples include --store when a store is named or several stores are saved.",
		},
		Examples: []string{"topictree help find", "topictree help add task"},
	},
}

const helpIntro = `topictree %s
Use a quoted heredoc (<<'EOF') for stdin. For no optional text use </dev/null.
Run topictree help <command> for details or topictree help options.`

// The kinds of command a help entry can be, in the order their footers print.
const (
	exitRead  = "read"  // shows something: 0 shown, 1 refused
	exitWrite = "write" // changes the store: 0, 1 and 3 as the skill reads them
	exitCheck = "check" // check and scan: 1 means something was found
	exitSetup = "setup" // sets up or changes this machine, or a branch: 0 or 1
	exitChat  = "chat"  // ends as its program does
)

var helpExitOrder = []string{exitRead, exitWrite, exitCheck, exitSetup, exitChat}

// helpFooters are the exit lines, one per kind of command.
var helpFooters = map[string]string{
	exitRead:  `Exit 0 shown; 1 refused or failed, with the reason on standard error.`,
	exitWrite: `Exit ` + helpWriteExits + `.`,
	exitCheck: `Exit 0 nothing found; 1 something found, listed above, or the call refused, with the reason on standard error.`,
	exitSetup: `Exit 0 done; 1 refused or failed, with the reason on standard error.`,
	exitChat:  `Exit: chat ends with the program's exit status; when it refuses, 1.`,
}

// helpWriteExits is what a write's exits 0, 1 and 3 mean; confirm and git
// build their own footers on it.
const helpWriteExits = `0 done and pushed (also "Already: …", when nothing needed writing); 1 nothing written on the store's branch (refused, kept as a proposal, or put on a pull-request branch); 3 written here or on a pull-request branch, push pending (the next write, or topictree sync, pushes it)`

// The footers of the entries whose exits differ from their kind's.
const (
	helpGitExits     = `Exit 0 done: a read shown, a worktree commit committed on the worktree's branch and not pushed, a push or merge made; 1 refused or failed, with the reason on standard error; 3 only for a commit, push or pull in the store folder, which end as a write or a sync does: written here, push pending.`
	helpConfirmExits = `Exit, for a confirmed write: ` + helpWriteExits + `. A confirmed user-defined command ends with that command's own exit status (127 when it cannot start), but a user-defined command's proposal refused before it runs (its entry, launch or files changed since it was proposed) ends 1; a confirmed upgrade ends 0 or 1. discard ends 0: the proposal is dropped and nothing is written.`
	helpSyncExits    = `Exit 0 done and pushed; 1 stopped, with nothing waiting to be pushed (the reason on standard error); 3 commits wait to be pushed.`
	helpInitExits    = `Exit 0 done; 1 refused or failed, with the reason on standard error; 3 written here, a push from the store folder not working yet.`
	helpKeyExits     = `Exit 0 done; 1 refused or failed, with the reason on standard error; 3 the key waits to be added on GitHub, or was added without write access.`
	helpUpgradeExits = `Exit 0 done; 1 refused or failed, or, from an assistant's shell or a job, kept as a proposal, with the reason on standard error.`
)

const helpOptionsWord = "options"

var helpGeneral = helpEntry{
	Forms:   []string{"help options"},
	Summary: "General options, command behavior and environment variables.",
	Options: []helpOption{
		{Name: "--store", Value: "<name>", Explain: "Select a store after the command word. The default is the primary or only store. Status lists the stores. backup, usage and upgrade work on the whole machine and take none."},
		{Name: "--store", Value: "all", Explain: "Run now, log, find, topic list, settings, check or status in each store, one after another. JSON output names one store."},
		{Name: "--set", Value: "<key>=<value>", Repeat: true, Explain: "Set a declared field. Give <key>= to clear it. Use --set state=<s> for a task's state regardless of the store's field name."},
		helpTest,
		{Name: "--", Explain: "End TopicTree's options for a user-defined command. Put its --store immediately after the command word, before child arguments."},
	},
	Notes: []string{
		"Reading commands (now, log, find, topic list, settings, check, check changes) fetch when the last fetch is more than a minute old, or at once for a topic not held yet, and take in what is a fast-forward; they never commit, push or delete.",
		"With check --store all, errors in local command definitions are listed once. Errors in their cwd directories appear under the affected stores.",
		"The child receives the remaining arguments and its exit code passes through.",
		"If TopicTree cannot find or start the program, it returns 127. Invalid relative program paths and symlinks in those paths are refused with exit code 1.",
		"Exit codes: 0, 1 and 3 read as the footer of each command's help says. 2 means an unexpected internal error: TopicTree prints a stack trace and stops. 128 plus n means signal n ended the call, as a shell reports it: a write interrupted by Ctrl-C (130), a terminate (143) or a hangup (129) gives its lock back and exits so.",
		"For assistants and jobs, tracked store files named in a repository command and programs it resolves inside the store must match HEAD.",
		"TOPICTREE_JOB=<name> names the job that made a write (job: in the record, Job: in the commit).",
		"TOPICTREE_LOCK_WAIT=<seconds> sets how long a write or sync waits for the store folder's lock (30 seconds by default).",
		"TOPICTREE_GH and TOPICTREE_GLAB choose the gh and glab executables. TOPICTREE_GH_CONFIG and TOPICTREE_GLAB_CONFIG choose their config folders. TOPICTREE_GLAB_CREATE adds options to glab mr create.",
		"CLAUDE_CONFIG_DIR names the Claude Code config folder that setup claude, status and identity use (~/.claude when unset).",
	},
	Examples: []string{"topictree status --store all"},
}

// overviewForm folds families into one row and abbreviates forms at the
// option boundary, so an 80-column terminal can wrap only the summary.
func overviewForm(entry helpEntry) (form, summary string) {
	summary = entry.Summary
	first := entry.Forms[0]
	word, _, _ := strings.Cut(first, " ")
	switch word {
	case "add":
		return "add note|decision|task|<kind> [options]", "Add a record, task or page."
	case "update":
		return "update <id> [options]", "Change a task, page, entry or checkbox."
	case "value":
		return "value add <list> <value> [options]", "Propose a new list or tree value."
	case "check":
		return "check [file|changes] [options]", "List store, file or branch problems and changes."
	case "skill":
		return "skill list|copy|diff|rebase", "Manage the store's copies of policy templates."
	case "backup":
		return "backup [--dir <folder>]", "Back up TopicTree files; the default place keeps three."
	case "usage":
		return "usage [--no-names] | usage --clear", "Summarise the usage log, or remove the log files."
	case "git":
		return "git [options] <command>", summary
	case "worktree":
		return "worktree add|list|remove [options]", summary
	case "pr":
		return "pr create|list|view|drop", summary
	case "repair":
		return "repair <id or path> [options]", summary
	case "init":
		return "init --host <name> [options]", summary
	case "topic":
		if first != "topic list" {
			return "topic add|update|rename|merge [options]", "Manage open topics and their place in the tree."
		}
	}
	form = strings.Join(entry.Forms, " | ")
	if utf8.RuneCountInString(form) > min(74, 94-utf8.RuneCountInString(summary)) {
		end := len(first)
		for _, start := range []string{" --", " [--"} {
			if i := strings.Index(first, start); i >= 0 {
				end = min(end, i)
			}
		}
		form = first[:end] + " [options]"
	}
	return form, summary
}

// helpOverview is the overview as a pipe, a file or an assistant gets it.
func helpOverview() string { return helpOverviewFor(layout{}) }

// helpWidth is the width help prose wraps at on a terminal: the window's, at
// most 100 cells. Off a terminal it is 0, no wrapping.
func helpWidth(l layout) int {
	if !l.on {
		return 0
	}
	return min(l.width, 100)
}

// helpRows lays out a group's rows (form, about) in two columns aligned by
// cells, each line indented two cells. On a terminal a line that is too long
// wraps with the about text hanging under its column; where the window leaves
// the about text less than 30 cells there, each row is its form with the about
// text wrapped under it, indented four cells.
func helpRows(l layout, rows [][]string) []string {
	hang := 4
	for _, r := range rows {
		if len(r) > 1 {
			hang = max(hang, cells(r[0])+4)
		}
	}
	w := helpWidth(l)
	if w > 0 && w-hang < 30 {
		var lines []string
		for _, r := range rows {
			if form := strings.TrimRight(r[0], " "); form != "" {
				lines = append(lines, wrap("  "+form, w, 4))
			}
			if len(r) > 1 && r[1] != "" {
				lines = append(lines, wrap("    "+r[1], w, 4))
			}
		}
		return lines
	}
	lines := columns(rows)
	for i, line := range lines {
		lines[i] = wrap("  "+line, w, hang)
	}
	return lines
}

// helpOverviewFor is the overview in layout l: its groups under headings with
// a blank line between, two aligned columns each, its prose wrapped on a
// terminal.
func helpOverviewFor(l layout) string {
	var out strings.Builder
	for line := range strings.SplitSeq(fmt.Sprintf(helpIntro, version), "\n") {
		out.WriteString(wrap(line, helpWidth(l), 0) + "\n")
	}
	group := ""
	shown := map[string]bool{}
	var rows [][]string
	flush := func() {
		if group == "" {
			return
		}
		out.WriteString("\n" + l.heading(group) + "\n")
		for _, line := range helpRows(l, rows) {
			out.WriteString(line + "\n")
		}
		rows = nil
	}
	for _, entry := range helpTable {
		if entry.Group != group {
			flush()
			group = entry.Group
			clear(shown)
		}
		form, summary := overviewForm(entry)
		if shown[form] {
			continue
		}
		shown[form] = true
		rows = append(rows, []string{form, summary})
	}
	flush()
	group = "For every command"
	rows = [][]string{
		{"--store <name>", "Selects a store after the command word."},
		{"--set <key>=<value>", "Sets a declared field where supported."},
		{"--test", "Marks a record as written for testing where a write takes it; find --test shows only such records."},
	}
	flush()
	return out.String()
}

func helpEntries(words []string) []helpEntry {
	var matches []helpEntry
	for _, entry := range helpTable {
		if slices.ContainsFunc(entry.Forms, func(form string) bool { return formStarts(form, words) }) {
			matches = append(matches, entry)
		}
	}
	return matches
}

// helpOptionRow is an option's row of the Options block: its name, its value
// and (repeatable) in the first column, what it does in the second.
func helpOptionRow(option helpOption) []string {
	name := option.Name
	if option.Value != "" {
		name += " " + option.Value
	}
	if option.Repeat {
		name += " (repeatable)"
	}
	return []string{name, option.Explain}
}

// writeHelpEntry prints one entry in layout l: Usage, the summary, the stdin
// line, Options, the notes and Examples. Prose wraps at helpWidth on a
// terminal and stays whole off one; the examples are never wrapped.
func writeHelpEntry(out *strings.Builder, l layout, entry helpEntry) {
	w := helpWidth(l)
	out.WriteString(l.heading("Usage") + "\n")
	out.WriteString(wrap("  topictree "+strings.Join(entry.Forms, " | "), w, 4) + "\n")
	fmt.Fprintf(out, "\n%s\n", wrap(entry.Summary, w, 0))
	if entry.Stdin != "" {
		fmt.Fprintf(out, "%s\n", wrap("Stdin: "+entry.Stdin, w, 0))
	}
	if len(entry.Options) != 0 {
		var rows [][]string
		for _, option := range entry.Options {
			rows = append(rows, helpOptionRow(option))
		}
		out.WriteString("\n" + l.heading("Options") + "\n")
		for _, line := range helpRows(l, rows) {
			out.WriteString(line + "\n")
		}
	}
	for _, note := range entry.Notes {
		fmt.Fprintf(out, "\n%s\n", wrap(note, w, 0))
	}
	out.WriteString("\n" + l.heading("Examples") + "\n")
	for _, example := range entry.Examples {
		fmt.Fprintf(out, "  %s\n", example)
	}
}

// helpDetailsFor is the entries as help prints them in layout l, a blank line
// between entries, without their exit footers.
func helpDetailsFor(l layout, entries []helpEntry) string {
	var out strings.Builder
	for i, entry := range entries {
		if i > 0 {
			out.WriteString("\n")
		}
		writeHelpEntry(&out, l, entry)
	}
	return out.String()
}

// helpDetails is helpDetailsFor as a pipe, a file or an assistant gets it.
func helpDetails(entries []helpEntry) string { return helpDetailsFor(layout{}, entries) }

// helpLead is what an entry is called in a footer's lead-in: its forms up to
// their first argument or option (a flag straight after the command word
// stays: check -w).
func helpLead(e helpEntry) string {
	var names []string
	for _, form := range e.Forms {
		var kept []string
		for i, word := range strings.Fields(form) {
			if strings.HasPrefix(word, "-") && i == 1 {
				kept = append(kept, strings.Split(word, "|")[0])
				break
			}
			if strings.ContainsAny(word[:1], "[<-") {
				break
			}
			kept = append(kept, word)
		}
		if name := strings.Join(kept, " "); !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return strings.Join(names, ", ")
}

// helpExits are the exit footers of the entries: for each kind in the order
// read, write, check, setup, chat, the footer the entries of that kind share,
// then the own footer of each entry of the kind that has one; each distinct
// footer once. An entry of no kind (help options) adds none. When a page
// prints more than one footer, each leads with the commands it belongs to.
func helpExits(l layout, entries []helpEntry) []string {
	type footer struct {
		text  string
		leads []string
	}
	var feet []*footer
	add := func(text, lead string) {
		for _, f := range feet {
			if f.text == text {
				if !slices.Contains(f.leads, lead) {
					f.leads = append(f.leads, lead)
				}
				return
			}
		}
		feet = append(feet, &footer{text, []string{lead}})
	}
	for _, kind := range helpExitOrder {
		for _, e := range entries {
			if e.Exit == kind && e.Footer == "" {
				add(helpFooters[kind], helpLead(e))
			}
		}
		for _, e := range entries {
			if e.Exit == kind && e.Footer != "" {
				add(e.Footer, helpLead(e))
			}
		}
	}
	var lines []string
	for _, f := range feet {
		text := f.text
		if len(feet) > 1 {
			text = strings.Join(f.leads, ", ") + ": " + text
		}
		lines = append(lines, wrap(text, helpWidth(l), 0))
	}
	return lines
}

// helpPage is what help prints for the entries: the entries, what follows
// them (a store's kind for help add <kind>), then the exit footers.
func helpPage(l layout, entries []helpEntry, after []string) string {
	page := helpDetailsFor(l, entries)
	if len(after) > 0 {
		page += "\n" + strings.Join(after, "\n") + "\n"
	}
	if exits := helpExits(l, entries); len(exits) > 0 {
		page += "\n" + strings.Join(exits, "\n") + "\n"
	}
	return page
}
