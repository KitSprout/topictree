when: The user asks to remember something, work worth remembering is done, or a task is set, updated or finished.

# Notes and tasks

- **Notes**: `topictree add note --topic <t>` says what was done and why. Correct a wrong note with `topictree fix <id>`; in a store whose records folder is `write: edit` (`topictree settings` shows it), you can also edit the note in place and check it in.
- A note that rests on key facts the user gave (amounts, dates, counts, thresholds) waits until the user has confirmed those facts.

- **Tasks** are pages: `topictree add task --title '<text>' --topic <t> [--parent <task>] [--set state=<s>]` (the page's text on stdin, if any). A state changes with `topictree update <task> --set state=<s>`, its text on stdin (what happened, or what closed it) written as an entry; an entry that changes no state is `topictree entry <task>`. In the usual states (`topictree settings` lists the store's), `waiting` needs `--set owner=<who>` or `--set blocked_by=<id>`, and `monitoring` needs `--set recheck=<date>`; what the user puts off is a `deferred` task even with no date (a `recheck` day when they name one), and what is given up is `dropped`. A closed task is reopened by an open state.
- **After a close**: a late answer or a fact added after the close goes through `topictree entry <task> --after-close` (marked `(after close)`, the state unchanged), and only those. Date an entry by its source (`--date`), not by today, when it records something said or done earlier.
- **Before a session ends**: check that work worth remembering has a note, that tasks set in it exist as pages, and that tasks changed or finished in it have their entries.
