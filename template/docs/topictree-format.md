# The TopicTree store format

**English** | [繁體中文](topictree-format.zh-TW.md)

TopicTree's text for store format 3, as of TopicTree 0.15.0. A newer text replaces the whole file; what this store does differently stands in its README.

This repository is a TopicTree store, in format 3: the user's decisions, notes, tasks and pages, shared by every machine that keeps a copy of it. On each machine that uses it, the store folder is that machine's TopicTree folder, and `topictree` reads and writes it, checking every write before it commits and pushes it to the configured branch. This page describes the format, so that the store stays readable and writable without TopicTree.

The configured branch is the branch every machine's store folder writes to. On a machine with TopicTree, `git -C <store folder> config topictree.branch` prints it.

## Layout

`topictree.yaml`, at the top folder, holds the store's settings ("Settings" below). Its `paths` entries give each folder a kind; a new store has four:

- `records/` (kind `record`): `records/<yyyy>-<mm>/<dd>/<id>.md`, one record per file, add-only: a later record corrects an earlier one ("Records").
- `pages/` (kind `page`): at most one topic page per topic, holding only how things are now ("Topic pages").
- `lists/` (kind `list`): the topic tree's closed values and each list field's values ("The topic tree and the lists").
- `tasks/` (kind `task`): one task page per task, with its state and entries, and checkboxes where the task kind declares a checkbox section ("Task pages").

A store may add folders of its own page kinds (a day page, a device page; "Pages of declared kinds"), folders of plain files (kind `asset`) and folders TopicTree never reads (kind `excluded`). Everything no entry covers (the README, `docs/`, a notes application's own folder) is the store's own: TopicTree does not check its content.

Times are local times in the store's time zone (`timezone` in the settings), written without an offset.

## Settings

`topictree.yaml` is YAML. A key that is not written takes its default; an unknown key is a problem, never ignored silently. On a machine with TopicTree, `topictree settings` prints what the store declares and where each folder's rules come from, and `topictree check` lists the settings' problems.

| Key | Holds | When not written |
|---|---|---|
| `format` | `3`: the format this page describes | required: a file without `format: 3` is not read |
| `owners` | the commit e-mail addresses of the people who commit to the store by hand; none at `assistant.topictree.invalid`, the domain of an assistant's commits | required |
| `timezone` | an IANA zone name | the machine's zone; `topictree init` writes it |
| `language` | the language the store's prose is written in, such as `en` or `zh-Hant` | `en` |
| `about` | what the store is for and what stays out of it: a list of at most 20 lines of text, each at most 300 characters, which `topictree settings` prints first | nothing is printed |
| `name` | the store's name, the same on every machine, for a machine that holds several stores: lowercase letters, digits and hyphens, starting with a letter, at most 30 long (`--store <name>` names the store) | the store has no name: a machine holds it alone |
| `rules` | the path of a file in the store that holds its rules for assistants (about 200 lines at most), which `topictree rules` prints; a change of the file takes the user's confirmation, as a change of the settings does | no rules file |
| `commands` | a visible path relative to the store root and outside excluded paths and the records folder, naming a plain YAML file of at most 256 KiB | `commands.yaml` at the store root, if present |
| `skills` | the path of a folder in the store (relative, without `..`, and not `.git` or `topictree.yaml`) that holds the store's own policy files, `description.md` and extra skills, which `topictree setup claude` installs in Claude Code | `skills/` |
| `skill` | `shared` or `own`: `own` installs the store's skills folder whole (its `SKILL.md` and the files beside it), except the `base/` folder and the rules file, in place of the skill TopicTree assembles for the store | `shared` |
| `reminders` | `topic_page`: `true` or `false`; `false` leaves out the reminder, printed after a record is written, that the topic has a page to check in | `true` |
| `remove_records` | `true` lets `topictree repair <id> --remove` remove a valid record (one filed in the wrong store, say), as a proposal the user confirms; git's history keeps it | `false`: no TopicTree command removes a valid record |
| `paths` | per folder (ending with `/`) or file: `kind` (`record`, `page`, `list`, `task`, `asset`, `excluded`, or a page kind under `kinds`), `write` (`edit`, `append`, `add-only`, `frozen`) and `route` (`main`, `ask`, `pr`, `refused`); a deeper entry takes what it does not write from the one above it | none: `topictree init` writes the four above |
| `tree` | `levels`: the closed levels at the top of the topic tree, top first | `levels: [area]` |
| `detail` | `true` turns on the `detail` key, for a store whose tree has a detail level | `false` |
| `fields` | the store's own fields: per name, `type` (`date`, `time`, `number`, `list`, `link`, `text`, `serial`), `many`, `kinds`, `required`, `pending`, `min`, `max`, `list` (the list file a list field reads: a file name in the lists folder, such as `list: owner.md`), `series` (a `serial` field's series: a map from each series' letters to `open` or `closed`, such as `series: {Q: open}`; a closed series takes no new numbers) | none |
| `kinds` | page kinds: per name, `path`, `kind_value`, `template`, `id`, `date`, `topic`, `entries`, `checkboxes`, `protected`; under `task`, the task kind's own keys and `state`, its state field | the task kind's defaults |
| `kind_key` | the frontmatter key whose value gives a page's kind wherever it sits | pages are found by their kind's folder |
| `states` | the task states, in order, each with its category (`open`, `closed-done`, `closed-cancelled`) | `todo`, `waiting`, `deferred`, `monitoring` (open); `done`; `dropped` |
| `operations` | the route for `delete`, `rename` and `move` | `ask` |
| `default_route` | the route of every path that `paths` does not cover | TopicTree's own folders go to `main` |
| `refuse` | `secrets`, `personal_data`: `true` or `false`; `allow`: built-in kinds let through one by one, named as TopicTree reports them; `add`: what the store refuses beyond that: its own patterns (a `label` and a `match`, a regular expression in Go's syntax), a built-in kind's name alone (turned on where its group is off) or with a `match` (that kind's pattern replaced) | `secrets: true`, `personal_data: false`; none; none |
| `sync` | `merge` or `rebase` | `merge` |
| `author` | `name`, `email`: the identity of TopicTree's own commits; the e-mail not at `assistant.topictree.invalid` | `TopicTree <host> <<host>@topictree.invalid>` |
| `trailers` | `false` leaves out the lines TopicTree adds at the end of its commit messages | `true` |
| `host` | `github` or `gitlab`: the kind of host the remote is on | `github` |

A change of this file needs the user's confirmation ("Changing this repository").

The repository commands file maps each word to a definition with a one-line `about` and exactly one of `run` and `sh`. `run` gives a program and its initial arguments as a YAML list of strings. `sh` supplies POSIX shell text that receives arguments as `"$@"`. A relative `run` program path resolves from the store root even when `commands:` places the file in another folder. Set `cwd` to an existing plain directory relative to the store root to change the child's working directory. Direct user calls read the setting and definitions from disk. Assistants and jobs read both from the same HEAD commit and propose each repository command version until it is confirmed in this store folder, unless the machine's config file turns confirmation off for the store (`confirm_commands = off`). The version includes the definition and the HEAD blob IDs of the tracked store files named by the command. Use `topictree commands` to inspect the active definitions. Both `topictree commands` and `topictree check` report commands file problems.

Write modes: `edit` takes any change; `append` takes text added at the end of a file's body, and any other change waits for the user's confirmation; `add-only` takes new files and no change to an existing one; in a `frozen` folder a hand change of a file's body waits for the user's confirmation, TopicTree's own writes into the body are refused, and the frontmatter may change. A records folder is add-only unless its entry sets `write: edit`: then a record may be changed by hand, while its `id`, `time`, `kind`, `host`, `ref`, `replaces`, `amends` and `parent` stay, a decision's `## Words` changes only by the user's own commit, and no record is removed. The user's own commits pass every mode.

Some keys by example: the folders, the tree's closed levels, the states and a page kind with its entry section:

```yaml
format: 3
owners: [owner@example.com]
timezone: Europe/Berlin
paths:
  'records/': {kind: record}
  'pages/': {kind: page}
  'lists/': {kind: list}
  'tasks/': {kind: task}
  'projects/': {kind: project}
  'archive/': {write: frozen}
tree:
  levels: [area, system]
states:
  - todo: open
  - waiting: open
  - done: closed-done
  - dropped: closed-cancelled
kinds:
  project:
    path: "{title}.md"
    topic: required
    entries:
      - upper: "## Log"
        start: "- {date} {title}"
```

A kind's `path` is relative to its folder (`{yyyy}`, `{mm}`, `{dd}`, `{date}` and `{title}` are the placeholders, and `{<field>}` for a `serial` field allowed on the kind, such as `"{number} {title}.md"`); its `topic` is `required`, `optional` (when not written) or `none`.

`about` is where a store says, in its own words, what belongs in it and what does not, for example:

```yaml
about:
  - "In: the workshop's machines, tools and projects, and the decisions, tasks and notes about them."
  - "Out: customers' data; anything that belongs to another store."
```

No program can check whether a thing belongs in a store; `topictree settings` prints these lines, together with the rules every store shares, so that whoever writes next, a person or an assistant, reads them first.

## The topic tree and the lists

Every record (but a fix, which follows the note it corrects) and every page of a kind with a topic is filed under one topic, a node of the store's tree. The tree's top levels are closed: their values are listed in one file of the lists folder, named after the top level (`lists/area.md` by default), lower closed levels nested under their parents by indentation. Below the closed values hang open topics, each made by a `topic` record that names its home with `under:`.

A list file is Markdown. A value line is `- <value>: <one-line definition>`, then `(was: <old name>, …)` after a rename or merge, then `(retired)` once it is no longer to be used; other lines are the file's own text. Each list field reads its file, `<lists>/<field>.md` unless the field names another file of the lists folder with `list:`, such as `list: owner.md` (two fields may read one file), and the people a task can wait for are in `<lists>/owner.md`.

Values and topic names are lowercase ASCII letters, digits and hyphens, and a name is unique across the whole tree. A name listed under `was:` is read as its value; a retired value stays valid where it is already written.

A change of a list file needs the user's confirmation.

## Records

A record is a file `<records folder>/<yyyy>-<mm>/<dd>/<id>.md`: a YAML header between two `---` lines, then the text. It ends with a newline, uses LF line endings and is written in NFC, without a BOM. A header value holds no line break; lists are written one `- value` per line.

Every record has:

- `id`: `<yyyymmdd>-<hhmmss>-<host>-<4 hex digits>`, from the record's local time; it is also the file's name, and the folders come from the same date;
- `time`: the same instant, `YYYY-MM-DDTHH:MM:SS`, local, without an offset;
- `kind`: one of the kinds below;
- `host`: the machine that wrote it, the same name as in the id (lowercase letters, digits and hyphens).

Optional on any record: `session` (the first 8 characters of the Claude Code session id that wrote it), `job` (the name of the job that wrote it), `test: yes` (written only for testing), and the store's own fields allowed on its kind.

| Kind | Keys | Text |
|---|---|---|
| `decision` | `topic`; optionally `also`, `detail`, `replaces: <id>` or `amends: <id>` (not both), `allow` | the statement, then three non-empty sections: `## Words` (the user's words exactly as typed, in any language, each passage in quote marks such as 「」), `## Premises`, `## Overrides` ("Nothing." when nothing is overridden) |
| `note` | `topic`; optionally `also`, `detail` | what was done and why |
| `fix` | `ref: <id of a note>` | the correction |
| `topic` | `slug`; `under` (required on a topic's first record); optionally `also`, `related`, `names`; for a rename or merge, `from: <topic>` with `op: rename` or `op: merge` | the one-line description (may be left out on an update) |
| `change` | `topic`, `page: <topic-pages folder><topic>.md`; `op: removed` when the page was removed | why the topic page was checked in |
| `refile` | `ref: <id of a decision or a note>`, `topic`; optionally `also`, `detail` | why it is filed there |

- Tasks are pages, not records ("Task pages"): a record of kind `todo` or `progress` is a problem.
- `topic` holds exactly one topic; `also` names further nodes the record concerns; `detail` exists only where the settings turn it on.
- A `fix` record carries no topic: it counts under the topic of the note its `ref` names.
- `clear: [<key>, …]` on a topic or refile record clears those keys.
- `allow` on a decision lists the kinds of detail that the user saw in their own `## Words` and said yes to keeping as typed ("Before committing").
- A key that is neither TopicTree's for the kind nor a declared field allowed on it is a problem.

Examples:

```
---
id: 20261110-100000-laptop-b001
time: 2026-11-10T10:00:00
kind: decision
host: laptop
topic: printer
replaces: 20261020-114500-laptop-5e10
---
The printer gets its address from a reservation on the router, never from a static setting on the printer.

## Words
「印表機改用路由器保留位址」

## Premises
The static setting on the printer was lost after power cuts.

## Overrides
20261020-114500-laptop-5e10, which kept a static address on the printer.
```

```
---
id: 20261112-100000-laptop-a001
time: 2026-11-12T10:00:00
kind: topic
host: laptop
slug: printer
under: network
---
The shared printer in the study: its address, drivers and supplies.
```

## Topic pages

A topic page, `<topic-pages folder><topic>.md` (`pages/<topic>.md` in a new store), starts with `# <Title>` and, right under it, the pointer line `> Read this page through topictree now <topic>: the decisions in force shown there override it.`, then has the sections `## What it is`, `## Current setup`, `## Rules and limits` and `## Pitfalls`, holding only how things are now.

- A rule the user set is a short entry with its scope and reason, citing its decision's id, or "set by the user, <date>, <source>" when there is no decision record. A value that can be read live is given by where to read it; others are written "as of <date>, <source>". A pitfall carries the date found and the source. Other topics are mentioned by name.
- Quote marks such as 「」 attribute words to the user only in a decision's Words, not in pages.
- Every check-in of a topic page is committed together with a `change` record; a removed page gets one with `op: removed`.

## Task pages

A task is a page in the task folder, named `<date> <title>.md` unless `kinds: task: path:` says otherwise:

```
---
id: 20261110-110000-laptop-c001
topic: printer
state: done
---
# Reserve an address for the printer

The router's admin page is under Network, DHCP.

## Log
- 2026-11-12 Reservation added on the router and checked after a restart.
- 2026-11-20 (after close) The vendor confirmed the firmware keeps the reservation.
```

- **Frontmatter**: `id`, in the form of a record id; optionally the state field (`state`, or the field `kinds: task: state:` names), one of the store's states: TopicTree writes it, and a page without it reads as in the store's first open state (`todo` by default); optionally `topic`, `also`, `detail`, `parent: <task id>`, `owner`, `recheck`, `blocked_by`, a `serial` field's number, and the store's own fields allowed on the task kind. In the default states, `waiting` needs an `owner` or a `blocked_by`, and `monitoring` a `recheck` date; `deferred` is for what the user puts off for a stated time, `dropped` for what is given up.
- **Entries**: lines in the entry section (`## Log` with `- {date} {title}` unless the kind declares others). Each change of state is written with an entry that says what happened, in the same commit. An entry equal to one already on the task (the same date, text and fields) is not written twice, unless it comes with a change of state (a close after a reopen writes its entry again).
- **After the close**: on a task in a closed state, an entry added later starts its title with `(after close)`, and the last entry without that mark is the closing entry. Any other entry added to a closed task without changing its state is refused.
- **A number field**: a field of type `serial` holds a number TopicTree gives each new task, unique across the store, in one of the field's series; a hand edit or a merge that brings in a second task with the same number is a problem. A number given while the machine could not push and taken meanwhile on the remote is given anew by `topictree update <task> --renumber` on that machine.

## Pages of declared kinds

A store may declare page kinds of its own under `kinds:` in its settings: a day page, a device page, a project page. Such a page is a Markdown file in its kind's folder (a `paths` entry with `kind: <name>`), where its kind's `path` pattern points, or, in a store with a `kind_key`, any page whose frontmatter names the kind.

- **Frontmatter.** TopicTree reads `id`, `topic`, `also`, `detail` and the store's own fields allowed on the kind (on task pages also the keys above). Any other frontmatter key is the store's own. In every key, YAML ends an unquoted value at ` #` and reads the rest of the line as a comment: `topictree check` reports such a value as a problem, in a page or in a kind's template, and `checkin` refuses the file, so quote the value or put the comment on a line of its own. A value written as `#…` (`issue: #10`) is read as empty and reported the same way: quote a value that starts with `#`, and put format hints on a line of their own.
- **Ids.** A page's id is its frontmatter `id`, in the form of a record id, or `<kind>-<date>` for a kind with `id: date`. `topictree checkin` gives a new page its id; by hand, write one as for a record.
- **Entries.** A kind's `entries` declare sections (from an `upper` heading to a `lower` one) and the line each entry starts with (`start`, a template such as `### {time} {title}`). An entry runs to the next entry start or to its section's end. An entry is named `<page id>#<HH:MM>` on a kind with `id: date` whose entries start with a time, else `<page id>/<date>/<n>` by its place among that date's entries.
- **Checkboxes** under the headings a kind lists in `checkboxes`: `- [ ]` open, `- [x]` done, `- [-]` dropped. A checkbox is named `<page id>/x/<fingerprint of its text>`.
- **Anchors.** A mark at the end of an entry's or a checkbox's first line, a space, a caret and letters, digits or dashes (`- [ ] buy the filter ^k3f9a2`), gives the item an id that stays where it is: `<page id>#^<anchor>`. Only such an id, a page's id or a record's id may be stored elsewhere, for example in a `blocked_by`.
- **Protected sections** (a kind's `protected` headings) change only by the user's hand.

## Reading by hand

`topictree` does this for you (`topictree now <topic>`, `topictree topic list`, `topictree log <topic>`, `topictree find`). Without it:

- **Order**: "later" means the later `time`, then the greater id.
- **Topics**: a `topic` record creates a topic (`slug`, `under`). Later `topic` records with the same `slug` update it, each key coming from the latest record that writes it. One with `from: <old>` and `op: rename` or `op: merge` retires `<old>`: its records count under the new topic. A merge record carries the other names (`names`) and the related topics (`related`) of both topics where the merge changes them, because each key comes from the latest record that writes it and the topic that stays would otherwise lose the other's. A record that adds a value (`topictree topic update <topic> --add-related <t>` or `--add-names <n>`) lists the whole list: the values the topic has, then the new one.
- **A topic's records and tasks**: `git grep -l -E '^topic: <topic>$' -- records tasks`, repeated for each earlier name, plus the records a later `refile` moved there; `fix` records follow the note their `ref` names.
- **Decisions in force**: a decision is in force until another decision names it in `replaces`. A decision with `amends: <id>` adds to that decision and falls with it. If two decisions replace the same one, the user decides which holds.
- **Open tasks**: the task pages whose state field holds an open state. `parent` places a task under another.
- **Corrections**: a `fix` record corrects the note its `ref` names; a `refile` record replaces the `topic` of the record it names, and its `also` and `detail` when it gives them.
- **Test records** carry `test: yes` (`git grep -l '^test: yes' -- records`; `topictree find --test`).
- **The session** that wrote a record: `git grep -l '^session: <8 characters>' -- records`.

## Writing by hand

Where `topictree` is installed, use its commands: they write the files below and check them. To change the store without them:

1. Work on a branch, never on the configured branch of a machine's store folder: in a worktree of the store folder (`topictree worktree add <name>` makes `<store folder>.worktrees/<name>` on its own branch, from the configured branch as the remote has it), or in a separate clone (`git clone <repository URL> <clone>`, then a branch from the latest configured branch).
2. Write the files as the sections above say, one operation per commit: one record; a topic page with its `change` record; a topic rename with its page move; a task page, or one state change with its entry.
3. Go through "Before committing". Where `topictree` is installed, `topictree check file <path in the repository> <file on disk>` checks one file, including the repository commands file. In a worktree `topictree check -w <name>` checks the branch as a whole against the configured branch.
4. Commit with a message as "Commit messages" says, without `Written-by: topictree`, which only TopicTree's own commits carry. In a worktree, `topictree git -w <name> commit` does this: it takes the title and lines from the one new record, or the message given with `-m` for a change that adds no record (the summary, then a blank line and a body). By hand, write the message to a file and commit with `git commit --cleanup=whitespace -F <file>`: an editor would otherwise drop the lines that start with `#`, such as a decision's `## Words`.
5. Push the branch (`topictree git -w <name> push`, or `git push -u origin <branch>`); never use `--no-verify`, in a worktree as in the folder. Open a pull request into the configured branch, its description ending with the disclosure line of "Changing this repository": `topictree pr create <name>`, the host's own tool, or its web page. The user reviews and merges it.
6. After the merge each machine's store folder takes the commits in at its next sync. A leak among them raises an ALERT there; other problems are listed by `topictree check`. Correct a mistake with another pull request and a correcting record.

### A new record

- Take the time once, in the store's zone: `TZ=<the store's timezone> date +'%Y%m%d-%H%M%S %Y-%m-%dT%H:%M:%S'` prints the id's start and the `time` value of the same instant.
- The host: the machine's name as its store folder uses it (`git -C <store folder> config topictree.host`), or another lowercase name for a machine without one.
- Four random lowercase hex digits, for example from `od -An -N2 -tx1 /dev/urandom | tr -d ' \n'`.
- The file: `records/<yyyy>-<mm>/<dd>/<id>.md`, the header as above (`id`, `time`, `kind`, `host`, then the kind's keys), the text after the closing `---`.
- Its `topic` and `also` name nodes of the tree; `ref`, `replaces` and `amends` name existing records of the right kind.

### A page

- A topic page: edit `pages/<topic>.md` (in the topic-pages folder), keeping the shape in "Topic pages", and commit it together with a `change` record (`topic`, `page: pages/<topic>.md`, one line saying why). To remove it, delete the file and commit that with a `change` record carrying `op: removed`.
- A task page or a page of a declared kind needs no `change` record: write it where its kind's path points, with the frontmatter its kind asks for. A task's state changes together with an entry saying what happened; an entry added after the close starts with `(after close)`.

### Topics

- A new open topic: a `topic` record with a new `slug`, `under: <its home>` and the one-line description.
- Changing its description or keys: a `topic` record with the same `slug`, holding only what changes.
- Renaming `<old>` to `<new>`: a `topic` record `slug: <new>`, `from: <old>`, `op: rename`; in the same commit the topic page `<old>.md`, if any, moves to `pages/<new>.md` and its pointer line names `<new>`. Merging `<old>` into an existing `<new>`: `op: merge`; where that adds a value to the topic that stays, or `related` named one of the two topics, its record also lists the `names` and `related` of both topics (each value once; `related` names neither of the two topics, and where nothing is left in it the record says `clear: [related]`; `names` leaves out the name of the topic that stays), since a key is read from the latest record that writes it; when both have pages, first fold them into one.
- A closed value changes by an edit of the tree's list file.

### Corrections

Never delete a record, and never edit one in an add-only records folder (the default). A wrong note: a `fix` record. A record filed under the wrong topic: a `refile` record. A decision that changes: a new decision with the user's words and `replaces` (the old one no longer holds) or `amends` (it adds to the old one and falls with it). A task that ends: its state set to a closed one, with the entry that closes it. A record that `topictree check` lists as broken is repaired in place only with the user's confirmation (`topictree repair`).

### Before committing

These are refused in a machine's store folder, and listed by `topictree check` wherever they arrive from:

- a changed record in an add-only records folder, or a removed record (a record marked `test: yes` may be removed); a removed `topictree.yaml`;
- in the records, topic-pages, lists and task folders, a file that is not a plain file (a symbolic link, an executable, a submodule), and a line that is a git conflict marker;
- a record or a page that breaks the format above: a header that is not valid YAML, a missing or unknown key, an id, time and folder that disagree, an unknown topic or list value, a pointer that names no record, a decision without its three sections, a state the store does not have, a change a folder's write mode does not take;
- a file in the topic-pages folder whose name is not a topic, or in a subfolder there;
- a change the store's routes hold back ("Changing this repository");
- a line, in a record, a page, a list file, the settings or a commit message, that looks like a key or token, a private key, a password (in a URL, or after its label), and, where the store's settings turn them on, an e-mail address, a phone or national ID number, a street address, or what the store adds. Leave such a value out; never reshape it (split, encode, spell out) to get it past the patterns.
  - The patterns let ambiguous shapes pass: a bare number shaped like a phone or ID number counts only next to a word that says so, and a value after a password label only when it has a digit and no word follows it. Nothing is checked in the store's own files that no `paths` entry covers, nor in any file's name; files in an `asset` folder are held to the patterns, except a file TopicTree takes for non-text (a file not ending in `.md` that is not valid UTF-8 or holds a zero byte), which no refusal check reads: keeping keys and personal data out of such files stays the writer's. Keys, tokens, e-mail addresses and street addresses need no context. An e-mail address whose part before `@` is `noreply` or `no-reply` passes.
  - The store's `refuse` settings say which kinds apply. By default keys, tokens and passwords are refused and personal data is not: `personal_data: true` turns that group on, `secrets: false` turns the other off, `allow` lets single kinds through, and `add` refuses more: the store's own patterns, named by their label in a refusal; a built-in kind's name alone, which turns that kind on; or a built-in kind's name with a `match`, which replaces that kind's pattern. `topictree settings` prints what a store sets under "Refusals". An `add` entry holds a shape, never the secret itself: `topictree.yaml` is in the repository.
  - A decision's `allow` lets the kinds it names through in its `## Words` and nowhere else: when a pattern refuses the user's own words, show the user the refused part (point to a key, token or password instead of repeating it) and let them choose: keep the words as typed, retype them, cut that part out and mark it, or skip the decision. Write `allow` only after their explicit yes to keeping them. A commit message never carries such a detail.

Nothing checks these; they are judgement:

- The Words rule: a decision's `## Words` holds the user's own words exactly as typed, each passage in quote marks, copied from the user's own message or from a record that keeps it word for word; another assistant's paraphrase or summary is not their words, and nothing without the user's own words is recorded as their decision. Other prose is written in the store's language, except a line the user dictates for a file of the store ("add a line: …"), which stays as given, whatever the store's language.
- Since the patterns let ambiguous shapes pass, a contact detail or a password written without a label is still to be kept out. When unsure, leave it out.

## Commit messages

Each commit says, readable from `git log` alone, what was done, on which topic, what it says and why; what changed is the commit's diff. TopicTree's own commits follow this convention unless the store sets `trailers: false`; hand commits follow it too.

The title names the operation and its object in at most 72 characters (a longer title is cut and ends with "…"); a final period is dropped. `<topic>` is the record's topic:

| Operation | Title |
|---|---|
| a decision | `decide <topic>: <the statement's first line>`; one that replaces or amends another: `decide <topic> (replaces): …` or `decide <topic> (amends): …` |
| a note | `note <topic>: <its first line>` |
| a fix | `fix <topic>: <the first line of the record corrected>` |
| a refile | `refile <topic>: <the first line of the record refiled>` |
| a topic | `topic add <topic>: <description>`; `topic update <topic>: <description>`; `topic rename <old> -> <new>`; `topic merge <old> -> <new>`; a new closed value of the tree: `topic add <value> (closed value): <definition>` |
| a new page | `add <kind> <topic>: <title>`, such as `add task printer: Reserve an address for the printer` |
| a task's state | `update task <topic> (<state>): <title>` for an open state; `close task <topic>: <title>` for a closed-done state; `drop task <topic>: <title>` for a closed-cancelled one; a task's number, when it has one, before its title |
| an entry | `entry <kind> <topic>: <the entry's first line>` |
| a checkbox | `checkbox <kind> <topic>: <its text>`; its state: `update checkbox <kind> <topic> (<state>): <its text>` |
| a page's fields | `update <kind> <topic>: <the fields>` |
| a hand edit checked in | `checkin <path>, <path>…: <why>` for up to three paths, sorted, a removed one marked `(removed)`; `checkin <n> files: <why>` for more; `: <why>` only where a reason was given |
| TopicTree's other writes | the command's own words and what it wrote, for example `value add <field> <value>: <definition>`, `anchor <kind> <topic>: <the item>`, `repair <path>`, `init <host>: topictree.yaml`, `sync <host>: merge <n> commits from origin/<branch>` |
| anything else | a plain summary of the change |

A page's title leaves `<topic>` out when the page has none.

The body, after a blank line, is the record's whole text, or a state change's entry text. Then, after another blank line, these lines, in this order:

- the operation's target, when it has one: `Replaces: <id> <first line>` or `Amends: …` (a decision), `Corrects: …` (a fix), `Refiles: …` (a refile);
- `Record: <path of the record>`, on a record's commit;
- `Op: <operation>`: the title's first words (`decide`, `note`, `topic add`, `add`, `entry`, `checkin`, …), except that a state change of a task or a checkbox carries `Op: update`, a `close task …` or `drop task …` title included;
- `Topic: <topic>`, one line per topic, the main one first, then each `also` value; for a rename or merge, the old name and then the new one; for a refile, the topic it sets and then the one it replaces;
- `Session: <first 8 characters of the session id>`, when written in a Claude Code session; `Job: <name>`, when written by a named job;
- `Written-by: topictree`, on TopicTree's own commits only;
- last, the product's attribution line, when the assistant's product adds one.

An example, of TopicTree's own commit:

```
note printer: Moved the printer to a reserved address

Moved the printer to a reserved address; the static setting kept failing after power cuts.

Record: records/2026-11/12/20261112-083015-laptop-3f2a.md
Op: note
Topic: printer
Session: 1a2b3c4d
Written-by: topictree
```

## Querying history

- `git log --oneline` lists the titles; `git log --stat` adds what changed; `git show <commit>` shows one commit.
- A topic: `git log --grep='^Topic: <topic>$'`, repeated for each earlier name of a renamed or merged topic (`topictree log <topic>` follows the names by itself).
- An operation: `git log --grep='^Op: update$'` (state changes and field updates). A session: `git log --grep='^Session: <8 characters>$'`. Two conditions together: two `--grep` options and `--all-match`.
- A page's history: `git log --follow -p -- <path>`. A record's commit: `git log -- <path of the record>`.
- `topictree git log`, `show` and `diff` run these reads in a machine's store folder or a worktree (`-w <name>`), with the same options.

## Where a machine's TopicTree folder goes

One folder per machine, on storage that survives reboots, shared by every assistant session on that machine.

- No session's working directory, the primary one or one added with `--add-dir`, is the folder, lies inside it, or contains it, with symbolic links resolved first: a session may change files in its working directories without asking, and the folder changes through `topictree`.
- So the folder goes beside the folders where sessions start, never inside one and never the home folder itself; outside any other repository's tracked files, or ignored by that repository; not under an assistant's config folder (such as `.claude`).
- `topictree init` sets up any empty folder. A `topictree` call in an assistant's shell warns when the working directory it starts in overlaps the folder; it cannot see folders added with `--add-dir`.
- Two folders sit beside it, outside any repository like the folder itself: `<folder>.worktrees/`, its worktrees for hand changes, and `<folder>.key/`, the machine's own key for this repository (`topictree setup key`), which no session reads or prints.

## Changing this repository

- TopicTree's own writes go to the configured branch by each path's route: `main` (straight to the branch), `ask` (the user confirms the change first), `pr` (a branch of its own, for a pull request the user merges) or `refused` (only the user changes the path). Changes to `topictree.yaml`, the commands file, or a list file, and repairs to records need the user's confirmation even where no route is written for them. A stricter route (`pr`, `refused`) still applies. If a change moves the `commands:` setting, the confirmation rule covers both the old and new paths.
- The user's own commits (an author e-mail listed under `owners`) pass every route. An assistant's plain git commit is held to the routes and the format in a machine's store folder; in a worktree it goes through a pull request, and the user's merge is the confirmation.
- Pull requests are merged by the user, with a merge commit, never squash or rebase, so that each commit and its lines stay in the history. TopicTree never merges.
- AI-written contributions: each pull request description, issue or comment an assistant writes in this repository ends with one line, `🤖 Written by an AI assistant (<product>).`, or `🤖 Written with an AI assistant (<product>).` when the user wrote it together with the assistant; assistants get this rule from `topictree settings`, and `topictree pr` notes a description without it. Their commits keep their product's usual attribution.

## Procedures

Follow the procedures for removing a leak from history, repairing a checkout with CRLF line endings, resetting a store folder after a branch rewrite, cutting a machine off, or removing test records. [procedures.md](procedures.md)
