# How-to

**English** | [繁體中文](how-to.zh-TW.md)

Short recipes for the common jobs: what to type, in order. Each ends with links to the [guide](guide.md), which explains how things work; the [README](../README.md) has the install and the quick start.

## Start a store on a first machine

You need this once, when you begin with TopicTree.

1. Install `topictree` with the one command in the README's [Install](../README.md#install) section.
2. Create the store's repository on your git host and commit the files of `template/` to it, as in the README's [Quick start](../README.md#quick-start), step 1 (set your git name and e-mail first if `git config user.name` or `git config user.email` prints nothing).
3. Make the store folder, with this machine's name and the e-mail your own git commits use: `topictree init --host laptop --remote git@github.com:you/notes.git --branch main --name notes --owner you@example.com`. It clones the repository into `~/topictree/notes`, away from your project folders, writes the store's `topictree.yaml` and pushes it.
4. If it ends with exit 3 and a warning that a push does not work without a prompt, give the store folder a credential of its own (on GitHub, `topictree setup key`, then run it again as it says), then run `topictree sync`.
5. Add the first topic: `echo 'The UPS and its shutdown rules.' | topictree value add area ups`. A new top-level value is a proposal: it exits 1, writes nothing and prints the `topictree confirm …` command that adds it.
6. Run that confirm command exactly as printed, once you agree: `topictree confirm <id> '<text>'`. The topic is added and pushed.
7. Write the first note:

   ```
   topictree add note --topic ups <<'EOF'
   Replaced the UPS battery; the runtime test passed.
   EOF
   ```

8. Read it back with `topictree now ups`. It shows the topic's decisions in force, its open tasks and its page.

More: [Setting up a machine](guide.md#setting-up-a-machine), [What a store holds](guide.md#what-a-store-holds), [Commands](guide.md#commands).

## Add a second machine

You need this when another machine should use the same store.

1. Install `topictree` there and make sure its git login can reach the repository.
2. Make the store folder with the same repository and this machine's own name: `topictree init --host desktop --remote git@github.com:you/notes.git --branch main`. There is no `--name` or `--owner`.
3. If it ends with exit 3 and a warning that a push does not work without a prompt, give the store folder a credential of its own (on GitHub, `topictree setup key`, then run it again as it says), then run `topictree sync`.
4. Look at what the first machine wrote: `topictree now`. It lists the open tasks, and `topictree now ups` the topic's decisions and page.
5. Write something here:

   ```
   topictree add note --topic ups <<'EOF'
   The desktop reads the same store.
   EOF
   ```

6. On the first machine, run `topictree sync`. It takes in the desktop's commit; writes and reads do this by themselves, so `sync` only makes it happen now.
7. On either machine, run `topictree status`. It prints `Nothing waits:` when nothing needs you.

More: [Setting up a machine](guide.md#setting-up-a-machine), [Sync, and when two machines change the same file](guide.md#sync-and-when-two-machines-change-the-same-file), [Several stores on one machine](guide.md#several-stores-on-one-machine).

## Work with an assistant day to day

You need this when Claude Code (or another assistant) keeps your records for you.

1. After starting Claude Code once, preview what setup would install: `topictree setup claude --check`. It lists the skill files and the permission entries, and writes nothing.
2. Install them: `topictree setup claude`. The assistant's skill is built from the program and the store's own policy, and it asks you before a command that confirms a change or changes the machine's setup.
3. Start a new session in a project folder, not the store folder; the session reads the skill when it begins.
4. Ask what waits: "What is waiting in TopicTree?" The assistant runs `topictree status` and `topictree now`, and `topictree now <topic>` for one topic.
5. Ask it to record a decision in your words. It runs a command like this and the record keeps the words, the premises and what it overrides:

   ```
   topictree add decision --topic ups <<'EOF'
   Shut the server down when the UPS has 5 minutes left.

   ## Words
   「Shut the server down when the UPS has 5 minutes left.」

   ## Premises
   - The server needs 3 minutes to shut down.

   ## Overrides
   Nothing.
   EOF
   ```

6. Ask it to close a task. It runs `topictree update <task> --set state=done` with a line saying what was done on stdin, and the task's state and its closing entry are written together.
7. Confirm or discard what it proposes yourself ([Confirm or discard a proposal](#confirm-or-discard-a-proposal)).
8. Run the commands that change the machine yourself: `topictree init` and `topictree setup claude`. An assistant that runs `topictree upgrade` only makes a proposal, which you confirm ([Upgrade, and go back](#upgrade-and-go-back)); in your own terminal, `topictree upgrade` carries the upgrade out.

More: [With Claude Code](guide.md#with-claude-code), [Tasks](guide.md#tasks), [Routes, proposals and confirmations](guide.md#routes-proposals-and-confirmations).

## Confirm or discard a proposal

You need this when a write printed `proposed <id>` and exited 1: a proposal is a change that waits for your OK, and nothing is written until you give it.

1. List what waits: `topictree status`. Each proposal has its id, its path and when it was made.
2. Read one: `topictree status <id>`. It shows the change as it stands now, the command that confirms it and the command that drops it.
3. If you agree, run the confirm command exactly as printed: `topictree confirm <id> '<text>'`. The text is the change itself; if the store has moved on, `confirm` names a newer command to run instead.
4. If you do not, drop it: `topictree discard <id>`. Nothing is written.
5. Check again: `topictree status`. The proposal is gone, and `Nothing waits:` appears when nothing else does.
6. On another machine, run `topictree sync` or any read. A confirmed change arrives with the next sync; a proposal stays in the store folder where it was made and is never pushed.

More: [Routes, proposals and confirmations](guide.md#routes-proposals-and-confirmations), [Hand changes](guide.md#hand-changes).

## Upgrade, and go back

You need this when a new release is out, or when the one you installed does not suit.

1. On every machine that writes to the store, start with `topictree sync`.
2. Run `topictree status`, and confirm or discard each proposal that waits ([Confirm or discard a proposal](#confirm-or-discard-a-proposal)); check in or undo your own edits listed after `files not checked in:` (`topictree checkin <path>`, with `--why '<one line>'` for a topic page), and confirm any proposal the check-in makes.
3. Run `topictree check`, so that you can tell today's problems from what the new version reports.
4. Ask whether a newer release is out: `topictree upgrade --check`. It downloads and writes nothing.
5. Upgrade: `topictree upgrade`. It stops, naming each store, while a proposal waits or a commit is not pushed; from an assistant's shell it makes an upgrade proposal for you to confirm instead.
6. Run `topictree version`. It names the new version; do the same on every other machine.
7. Run `topictree check` again and follow the remaining upgrade steps in the Release's notes.
8. To go back, run `topictree upgrade --version <X.Y.Z>` with an older version, as far as 0.13.0. It makes a backup first, and prints the line to run for any store it left on another version. Installing 0.14.0 or later again does not bring back the settings the rollback left out; they are in `backups/config-before-downgrade` in TopicTree's config folder, to copy back by hand.

More: [Upgrading](guide.md#upgrading), [Backups](guide.md#backups), [Installing without network access](guide.md#installing-without-network-access).

## Recover after a stop

You need this when `topictree sync` or a write stops and commits wait to be pushed. An assistant that meets a stop is told what to do by the skill's `stops.md` (in `skills/topictree/` in Claude Code's config folder). Two stops are not covered here: an ALERT (a commit from elsewhere brought in what looks like a key, a password or personal data) and a remote whose branch was rewritten. TopicTree prints the steps for them, and the store README's [Procedures](../template/README.md#procedures) section has them in full.

1. Run `topictree sync` and read its first line: `sync: stopped, <reason>` or `sync: refused, <reason>`. Exit 3 means commits wait to be pushed.
2. Run `topictree status`. It shows the commits not pushed and since when the sync has been behind.
3. After `sync: stopped, conflict in <path>` (two machines changed the same lines), run `topictree resolve`. It sets this machine's conflicting commits aside, takes the remote's version in, pushes the rest and prints both versions.
4. Redo each set-aside change on the file as it is now and check it in with `topictree checkin '<path>'` (or run the write again), then run `topictree resolve --drop <n>`. Where the two versions hold different values for the same thing, you choose.
5. After `sync: stopped, uncommitted change in <path>`, the file holds a change that is not checked in: if it is your own edit, run `topictree checkin <path>` (with `--why '<one line>'` for a topic page); if it is not, leave the file as it is and ask whose it is. Where the message below that line names another step (a file staged by hand, or a link, in the way), take that one.
6. After `sync: stopped by the check before the push: <problem>`, read the problem it names, with its fix; `topictree status` says it again, and since when. The pushes stay held back until a later check before the push passes: after a settings change from another machine, say, or, for a problem in a record's content, after a repair of that record that you confirm with `topictree repair`; everything that waits is then pushed, by the next `topictree sync` at the latest. Do not add a commit that only hides the problem; an assistant is told the same.
7. After a stop that names a number taken on the remote, run the `topictree update <task> --renumber` it prints; the other stops, such as a remote in a newer format ([Upgrade, and go back](#upgrade-and-go-back)) or one that cannot be reached, say what they need.
8. Run `topictree sync` again. Its first line is `sync: pushed <n>` or `sync: nothing to push`.

More: [Sync, and when two machines change the same file](guide.md#sync-and-when-two-machines-change-the-same-file), [Checks, alerts and repair](guide.md#checks-alerts-and-repair), [Hand changes](guide.md#hand-changes).

## Tidy the topics

You need this when `topictree topic list` ends with a line that starts `note: nearly the same names:`, or when the tree has grown untidy. A name is nearly the same as another when it differs only in letter case, spaces, hyphens or underscores (but for one between two digits: `x-1-2` is not `x-12`), or a plural ending.

1. See them: `topictree topic list`. A line near the end (before the line on pages not checked in, where there is one) names the pairs, at most ten, the pair whose topic was last named or given other names first, as `<a> and <b>`: `<a>` is the topic with the newer name, and `<b>` the other topic or a value of the tree's list. A name in brackets, as in `ceiling-light and lamp ("ceiling light")`, is the other name that matched.
2. Decide for each pair whether the two are two things or one. Only you can have a merge undone ([Take a merge back](#take-a-merge-back)), so an assistant asks you before it merges.
3. Two things: `topictree topic update <a> --add-related <b> </dev/null`. The pair is left out of the note from then on, on every machine once it has synced.
4. One: `topictree topic merge <a> <b> </dev/null`. `<a>` goes into `<b>`, which keeps the names and the related topics of both, except what a new record cannot hold (a note says so when something is left out), and the name of `<a>` leads to `<b>`. Where `<b>` is a value of the tree's list, the merge is refused, and the refusal says how to count `<a>` under the value.
5. Put a topic elsewhere in the tree: `topictree topic update <topic> --under <node>`.
6. Split one topic in two: make the new topic, `echo 'One line about it.' | topictree topic add <new> --under <node>`; list the records of the old one with `topictree find --topic <topic>`; then move each record that belongs to the new one, with the reason on stdin: `topictree refile <id> --topic <new> <<'EOF'` then `Why it belongs here.` and `EOF` on their own lines.

More: [Commands](guide.md#commands) (`topic list`), [Hand changes](guide.md#hand-changes).

## Take a merge back

You need this when you merged `<a>` into `<b>` and the two are two things after all. Only you decide this: the commit of step 3 is refused to an assistant, and what it proposes in step 2 waits for your confirmation.

`pages/` below is the folder of the topic pages; where the Folders table of `topictree settings` shows another, use that.

1. Find the merge. In the store folder, `git grep -l -E --all-match -e '^op: merge' -e '^(from:|  -) "?<a>"?$'` lists the files that may be it, by path (`<id>` is the file name without `.md`); the merge record is the one with `slug:` `<b>` and `<a>` under `from:`. Two machines that each merged the pair before syncing leave two records, and every one of them goes: do step 2 or 3 for each.
2. Where the store's `topictree.yaml` has `remove_records: true`, run `topictree repair <id> --remove </dev/null`. Read the proposal: one file removed, `op: merge`, `<a>` under `from:`. Then run the `topictree confirm …` command it prints, as it stands.
3. Otherwise `repair` refuses, and the removal is a commit of your own: `git rm <the path step 1 printed>`, then `git commit -m 'Take back the merge of <a> into <b>'`, then `topictree sync`. Your git e-mail has to be one of the store's `owners:`; with another one the hook refuses the commit, so fix the e-mail.
4. Look: `topictree topic list` shows `<a>` and `<b>`, each on a line of its own. If it does not, another merge record is left: of the pair (where `<a>` shows `[was: <b>]`, it was merged the other way round: search for `<b>` in step 1), or of `<a>` into another topic, where the list shows `[was: <a>]`. Find it as in step 1 and remove it too.
5. A page the merge moved is under `<b>`'s name now. Where `<b>` had no page, put it back: `mv pages/<b>.md pages/<a>.md`, then `topictree checkin pages/<b>.md pages/<a>.md --why '<why>'`, then the `topictree confirm …` it prints. Use no `git mv`. Where both had a page and `<a>`'s was folded into `<b>`'s before the merge, `<a>` has none: its text is in `git log -p -- pages/<a>.md`, or write it anew.
6. What was filed on `<b>` since and belongs to `<a>` moves: a note or a decision with `topictree refile <id> --topic <a> <<'EOF'`, the reason and `EOF`; a task with `topictree update <task> --topic <a> </dev/null`.
7. Only if names or related topics were added to `<b>` after the merge: the added ones stay on `<b>`, which then also keeps what it took from `<a>` in that list. Give `<b>` its lists again: `topictree topic update <b> --names '<its names>' --related '<its related topics>' </dev/null`.
8. End it as two things: `topictree topic update <a> --add-related <b> </dev/null`, so that `topic list` no longer names the pair. Then run `topictree check`: it ends `No problems.`

More: [Checks, alerts and repair](guide.md#checks-alerts-and-repair), [Hand changes](guide.md#hand-changes).

## More in the guide

- A command of your own: [User-defined commands](guide.md#user-defined-commands).
- Pull requests: [Routes, proposals and confirmations](guide.md#routes-proposals-and-confirmations) for the `pr` route, and [Hand changes](guide.md#hand-changes) for a worktree and `topictree pr create`.
- Scheduled jobs: [Jobs and scripts](guide.md#jobs-and-scripts).
