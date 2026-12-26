# Procedures for a TopicTree store

TopicTree's text, as of TopicTree 0.15.0. A newer text replaces the whole file; what this store does differently stands in its README.

These procedures need only git, plus `topictree` where a step names it. Each one starts with the user's yes. "The store folder" is a machine's TopicTree folder; "the configured branch" is the branch every machine's store folder writes to (`git -C <store folder> config topictree.branch` prints it). Work that rewrites history is done in a separate clone made for it, never in a machine's store folder or its worktrees.

## Taking a leaked key, password or someone's personal data out of history

`topictree` refuses such a value when it writes, and raises an ALERT when a commit from elsewhere brings one in. Taking the line out of the files is an ordinary change (the ALERT names the step). The history still keeps it; taking it out there is the user's decision, each time.

1. Tell the user what leaked, in which file or commit message, in which commit and on which branch. A leaked key or password is also replaced at its service; say so.
2. In a fresh clone made for this, rewrite the branch so the value is gone from every commit, the commit messages included:
   - a whole file: `git filter-branch --index-filter 'git rm -q --cached --ignore-unmatch <path>' -- <branch>`;
   - one line in a file: a `--tree-filter` that edits that line;
   - a commit message: a `--msg-filter` that deletes or rewrites the line.
   Check with `git log -p` and `git log --format=%B` that nothing of the value is left.
3. Push the rewritten branch with `--force-with-lease=<branch>:<old tip>`. A machine's permission rules or automatic reviewer may block a force push: the user allows that one command, or runs it.
4. Every machine's store folder then stops with a message that the remote branch was rewritten, and resets as that message says ("Resetting a machine's store folder" below).
5. Branches on the remote made before the rewrite also hold the value: list them (`git ls-remote --heads origin`), and delete each one that does not come from the rewritten branch (`git push origin :refs/heads/<branch>`, with the user's OK), after any work in it worth keeping was noted for redoing.
6. The host may keep the removed commits reachable by their id until its support purges them, and forks or caches may hold them: for personal data, which cannot be replaced like a key, tell the user so they can ask the host to purge it.

## Repairing a checkout with CRLF line endings

`topictree check` reports `checkout-crlf` when it finds a tracked file whose CRLF bytes in the store folder match Git's index after conversion to LF. It checks modified files and samples tracked files even when Git reports a clean status. It skips symlinks and paths that pass through them, paths declared `kind: excluded` and files with Git's `eol=crlf` attribute.

Have the user save any other uncommitted work separately, including staged changes and untracked files. In the store folder, the user runs these commands in order, continuing only if the first succeeds.

```
git rm --cached -r -q .
git -c core.autocrlf=false -c core.eol=lf reset --hard -q
```

Clearing the index makes Git recreate the tracked files from the current commit. Verify the repair with `git status --short` and `topictree check`. Leave the line-ending changes out of commits.

## Resetting a machine's store folder

Use these steps whenever the store's configured branch has been rewritten. `topictree sync` stops and prints steps for the store folder it runs in. `topictree init` requires an empty folder for the replacement. With the user's approval, and while no session is writing to the old folder:

1. Before moving the store folder or removing any worktree, check for unpushed work. Read `commits not pushed:` in a successful `topictree status` with a remote set. A missing count line means zero when the remote is known to be set. The `commits_not_pushed` field in `topictree status --json` is another way to read the count, with zero also used when the count is unavailable. Run `git -C <store folder> log --name-status <last remote commit it saw>..HEAD` for the commits and the paths they changed. Run `git -C <store folder> status --short` for work that is still uncommitted.
2. List its worktrees (`topictree worktree list`), note any work there that is not on the remote, then the user removes them (`git -C <store folder> worktree remove <path>`: `topictree worktree remove` stops on the rewritten remote, as TopicTree's other commands do, and an assistant runs no plain git that changes the store folder). A branch made before the rewrite carries the removed history and is not pushed again.
3. Move the store folder aside, with the folders beside it (`<store folder>.worktrees/`, `<store folder>.key/`).
4. Run `topictree init --host <the same name> --remote <repository URL> --branch <branch>` into the now empty folder. If the store folder had a key of its own, move its key folder back and run `topictree setup key` once more, which reuses the key.
5. Use `topictree` to redo the work from steps 1 and 2 that the rewritten branch lacks.

The moved-aside folder, and any other clone, still hold the old history: list them for the user, who decides when they go.

The same steps serve whenever a store folder is to be made anew, for example after its folder was damaged.

## Cutting a machine off

When a machine is lost, retired, or must stop writing:

1. Revoke the credential it pushes with, where that credential was issued: the store folder's own deploy key (the repository's settings on GitHub), or the git login the machine uses (a token is deleted at the host; a tool's login is signed out on that machine, or its access revoked in the account's settings, which ends it for every machine that shares it).
2. Its store folder then stops pushing (exit 3), and what it has not pushed stays there. If the machine is still reachable, `topictree status` and `git -C <store folder> log --name-only origin/<configured branch>..HEAD` list it, to be written again elsewhere if the user wants it.
3. The folder on that machine, its worktrees (`<store folder>.worktrees/`) and its key (`<store folder>.key/`) are deleted when the user says so.
4. If the machine's e-mail identity is listed under `owners` in `topictree.yaml` only for that machine, the user takes it out.

## Removing test records

Records marked `test: yes` are the only records that may be removed (`topictree find --test` lists them). When the user wants them gone:

1. Agree with the user which go. A record marked as a test never changes a record that is not one, but another record or a task page may still point at a test record (a `ref`, a task's `blocked_by`): such a pointer becomes a problem that `topictree check` lists once its target is gone, so it is agreed on with the removal.
2. In a worktree (`topictree worktree add <name>`) or a separate clone, delete the agreed files in the records folder and commit with plain git (`git -C <worktree> commit`; `topictree git -w <name> commit` writes new records only and takes no removal). Never use `--no-verify`, in a worktree as in the folder. Then `topictree check -w <name>`, `topictree git -w <name> push` and `topictree pr create <name>`, or the same by hand from a clone. The checks let the removal of a test record pass and refuse the removal of any other record.
3. The user merges it; each machine's store folder takes the removal in at its next sync.
