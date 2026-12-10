# The TopicTree guide

**English** | [繁體中文](guide.zh-TW.md)

The full reference for people who use TopicTree: setting up a machine, what a store holds, the commands, tasks, confirmations, sync, checks, leaving a machine and what TopicTree guarantees. The [README](../README.md) is the short version; building and releasing are in [development.md](development.md).

## Setting up a machine

Each machine needs git 2.38 or later, a POSIX shell (Git Bash, from Git for Windows, on Windows), and a credential that a non-interactive `git push` to the data repository can use. TopicTree's own git drops the variables that point it at another repository, configuration or program (such as `GIT_DIR`, `GIT_CONFIG_GLOBAL`, `GIT_SSH_COMMAND`, `GIT_ASKPASS` and `SSH_ASKPASS`), the ones that weaken or expose its network calls (`GIT_SSL_NO_VERIFY`, `GIT_CURL_VERBOSE`, the `GIT_TRACE` variables) and Git for Windows' `GIT_REDIRECT` variables, removes `ext` from `GIT_ALLOW_PROTOCOL` (the rest of a list that restricts git stays), and never runs a `core.fsmonitor` program, so that no session can point it at another configuration or program through git's own variables: the credential has to come from the store folder's own key (step 3), from the store folder's own git configuration, or from the user's or the system's git configuration file. It takes as given `HOME` and `XDG_CONFIG_HOME` (where the user's git configuration file is found; a session that changes them chooses which user configuration file git reads) and the environment's TLS and proxy settings (CA files such as `GIT_SSL_CAINFO` and `SSL_CERT_FILE`, and `HTTPS_PROXY`).

**A new store.** In a repository without `topictree.yaml`, `init` with `--owner` adds `topictree.yaml` with `format: 3` and four starting `paths` entries, `records/`, `pages/` (topic pages), `lists/` and `tasks/` (the folders themselves appear with their first files), and pushes it. On a new, empty data repository, whose branch holds no commit yet, that commit is the branch's first. The program repository's `template/` folder holds the store's README, the procedures it links to, and `.gitattributes`. The user commits these files before or after `init`. The topic tree has no values yet: before the first `--topic`, the top level's values are added with `topictree value add area <value>` (`area` is a new store's top level; the one-line definition on stdin), which the user confirms.

**Settings that cannot be used.** While the settings cannot be used (no `format: 3`, no `topictree.yaml`, or no owners), these still run: `status` and `check`, which name the problem; `help` and `version`; `setup claude`; `sync` in its safe form, which takes the remote in by fast-forward only and pushes the commits already made; and `topictree checkin topictree.yaml`, the repair, which the user confirms. So do `identity`, `scan`, `worktree`, `sync off` and `sync on`, and the reading `topictree git` commands. Every other command refuses with one line. The hooks refuse an agent's commit, and its push, until the settings can be used; the user's own commit passes with a warning. Settings that are not valid YAML stop only the writing commands.

1. Install the command (the README, "Install").
2. Create the store folder once, on storage that survives reboots:
   `topictree init --host <this machine's name> --remote <data repository URL> --branch <branch>`.
   - Without `--dir`, a remote no saved store has is cloned into a temporary folder in `~/topictree` (`%USERPROFILE%\topictree` on Windows; made when missing), and the folder is renamed to `~/topictree/<name>` once the store's `name:` is read (`main` for a store without one). A folder of that name that is there already stops `init`, which overwrites nothing, and a clone that fails or is refused before the rename leaves nothing behind. A temporary folder a killed `init` left is removed by a later `init` once it is an hour old. `init` refuses this placement when `~/topictree` is itself a git repository or a saved store's folder. With no `--remote`, or with the remote of a saved store, `init` works on that saved store, as before.
   - `--dir <absolute path>` puts the store folder elsewhere. A store belongs in a parent folder of its own, such as `~/topictree`: TopicTree keeps `<name>.key` (the store folder's key) and `<name>.worktrees` (its worktrees) beside the store folder, and a dedicated parent keeps them together, away from your projects and from any assistant session's working directory.
   - `--name <store name>` names a new store: the `topictree.yaml` `init` writes gives `name: <store name>`. On a repository that has a `topictree.yaml`, `--name` is refused unless it is the name the file gives. A `name:` that is not a store's name (lowercase letters, digits and hyphens, starting with a letter, at most 30 long) stops `init` with that rule, instead of making the store store main.
   - `init` saves the path in TopicTree's own config file, `<config folder>/topictree/config` (`~/.config` on Linux, or `$XDG_CONFIG_HOME`; `~/Library/Application Support` on macOS; `%AppData%` on Windows), in a section `[store "<name>"]` named by the store's own name, the `name:` of its settings, or `[store "main"]` for a store whose settings give none: such a store is called store main ("TopicTree's config file" and "Several stores on one machine" below). Every later call reads it there, and `topictree status` says where the path came from (`from [store "main"] in <config file>`). A later `init` for another folder adds that store beside the first under its own name; it replaces a saved store of the same name, and says so, only when the saved folder no longer holds a store folder.
   - The host name is lowercase letters, digits and hyphens; it goes into the id of every record written here.
   - The branch is the one the store's machines write to, the configured branch.
   - In a repository that has no `topictree.yaml` yet, `init` writes one and pushes it: give `--owner <e-mail>` at least once (the commit e-mail of each person who commits to the store by hand), and `--timezone <zone>` when the machine's zone cannot be found. In a repository that has the file, both options are refused: the settings change only with the user's confirmation.
   - `init` installs TopicTree's hook line (`pre-commit` and `pre-push`) in the store folder's hook folder. Where the store has hook files of its own there, or the folder is tracked or shared by other repositories, it writes nothing and prints the exact lines to add through the store's own hook source. It never sets `core.hooksPath` and writes no git identity into the store folder.
   - It checks that a push works without a prompt. Run again on an existing store folder, it keeps its branch unless `--branch` names another.
   - At the store folder's path it takes a new or empty folder. A clone that is there already and that `init` did not set up is taken only when `--remote` names its remote, so a mistyped path does not turn another project's clone into a store.
   - A new clone uses `core.autocrlf=false` and `core.eol=lf` from its first checkout to preserve LF line endings even when Git's user or system configuration enables conversion. Git still honors per-path `eol` attributes.
3. The store folder's credential:
   - **On GitHub**, the store folder can have a key of its own: `topictree setup key` (it needs OpenSSH's `ssh` and `ssh-keygen`). It makes an SSH key beside the store folder (`<store folder>.key/`, outside any repository), prints the public key and the repository's page for adding it, and stops with exit 3 until GitHub accepts the key. Add it there by hand once, as a deploy key with "Allow write access" ticked, then run the same command again: it checks that the key can read and write, and only then points the store folder at it. Until then the store folder keeps the credential it had. GitHub's published host keys are built in, and the key's ssh command reads none of the user's own ssh configuration. No session reads or prints the key.
   - **On GitLab or another host**, the store folder fetches and pushes with the git login its machine already has; `setup key` refuses there and says so.
4. For `topictree pr`, the host's command-line tool. Only the user sets where it is, in the environment or in TopicTree's config file, so no option of a `topictree` command chooses the program TopicTree runs. Everything else works without the tool.
   - A store on GitHub (the store's `host` setting is `github`, or not written): `gh` is found on the PATH, or where `TOPICTREE_GH` (`gh` in the config file's `[pr]` section) says; `TOPICTREE_GH_CONFIG` (`gh_config` in `[pr]`) names gh's config folder when gh keeps its login elsewhere. `init` reports where it found `gh` (or that it did not) only when the store's remote is on github.com or `host: github` is written in `topictree.yaml`; a store on another host, with `host` not written, gets no `gh` line.
   - A store on GitLab (`host: gitlab` in `topictree.yaml`): `glab`, or a glab-compatible command, is found on the PATH as `glab`, or where `TOPICTREE_GLAB` (`glab` in `[pr]`) says; `TOPICTREE_GLAB_CONFIG` (`glab_config` in `[pr]`) names glab's config folder. `TOPICTREE_GLAB_CREATE` (`glab_create` in `[pr]`) holds extra options for the tool's `mr create`, for a glab-compatible command that needs one glab does not have. **Whatever stands there reaches `mr create` as it is, before TopicTree's own options**: an option that names another project or lets the request merge by itself would act, so write there only what the tool needs. Leave it empty for glab.
   - The tool keeps its own login. In a store on GitLab the tool reads the project from the store folder's remote, so `topictree pr` stops where the store folder has a remote besides `origin`.
5. Place the store folder where no session works: no assistant session's working directory, the primary one or one added with `--add-dir`, is the store folder, lies inside it, or contains it. The data repository's README, "Where a machine's TopicTree folder goes", says where it belongs; a `topictree` call in an agent's shell warns when its working directory overlaps the store folder. The store folder's worktrees go beside it, in `<store folder>.worktrees/`, and its key in `<store folder>.key/`.

A job or script that has to set `TOPICTREE_JOB` or `TOPICTREE_LOCK_WAIT` sets it in its own environment before it starts.

**Commit names.** TopicTree commits under the store's `author`, or, where it sets none, as `TopicTree <host> <<host>@topictree.invalid>`. In Claude Code, `topictree identity <name>` gives the config folder in use (`CLAUDE_CONFIG_DIR`, or `~/.claude`; it must exist) a name of its own, 1 to 40 lowercase letters, digits and hyphens starting with a letter: TopicTree's commits in its sessions carry `<name> <<name>@topictree.invalid>`, so that each account's writes can be told apart. `topictree identity` prints the name, `--remove` takes it away. The name is saved in TopicTree's config file, in its `[identity]` section, as a line `<config folder> = <name>` (for example `/Users/you/.claude = claude-mac`); the folder is written with its symbolic links resolved.
When an assistant runs them (in an agent's shell, a job, or a command run for one), the commits of `topictree git -w <worktree> commit`, and the merge commits of `merge`, `pull` or a finished merge there, carry `<name> <<name>@assistant.topictree.invalid>` as author and committer instead of git's own identity: `<name>` is the config folder's name, or `assistant-<host>` where it has none. Their hooks see the same identity, and they are not signed, whatever git's signing settings say: a key there is the user's. The checks judge such a commit as an agent's at the commit, in `check -w` and at the push. The domain `assistant.topictree.invalid` is reserved: an `owners` entry or `author.email` at it is a problem that `check` reports and that stops the writing commands, and the entry is not used. Outside an assistant's run, a worktree commit keeps git's own identity.

### TopicTree's config file

The config file belongs to the machine: it is never synced, and it stays at `<config folder>/topictree/config`, which no setting or variable moves. It is plain text, readable and editable by hand. A line `[...]` starts a section, a line starting with `#` is a comment, and every other line is `key = value` (the rest of the line after `=`, blanks around it trimmed; no quotes). Machine-wide keys come first, then a section per store, then the sections for `topictree pr`, `topictree identity` and the usage log. An example (paths and names invented):

```
primary = work

[store "work"]
folder = /Users/you/topictree/work
command = tw
confirm_commands = on

[store "main"]
folder = /Users/you/topictree/main
confirm_commands = on

[pr]
gh = /opt/homebrew/bin/gh

[identity]
/Users/you/.claude = Your Name

[log]
usage = off
```

- A store section holds the store folder (`folder`), its short command (`command`, "Several stores on one machine" below) and `confirm_commands`, which `init` writes as `on` for a new store and leaves as it is afterwards. A store whose `topictree.yaml` gives no `name:` is store main: `[store "main"]`, `--store main`, and `ttm` as its short command once `init` runs on it. A machine holds one store main, so a second store without a name is refused; a store with a name goes beside it.
- A section written twice is read as one; a key written twice keeps the last value, and the run says so on standard error. A store given two different `folder` lines is refused until one is removed.
- Keys TopicTree does not know are kept in an `[unknown]` section, never dropped.

**Files from TopicTree 0.13 and earlier.** Those versions wrote `key=value` lines without sections (`store_dir=<path>`, `store.<name>=<path>`, `cmd.<name>=<word>`, `primary=<name>`, `commit_name:<folder>=<name>`, `gh=<path>` and the other `pr` keys). Every command reads that file as it is: `store_dir` is store main. The first command that writes the config file (`init`, `setup claude`, `identity`, `deinit`; the installer and `upgrade` run `setup claude`) converts it: it copies the old file to `backups/config-before-0.14.0` beside the config file first (a second copy gets `-2`, and so on; none is ever overwritten), writes the sections, keeps the user's comment lines at the top, and says so. If the conversion cannot be done safely, nothing is written, the old file keeps working, and each run says why on standard error. Lines a 0.13 version adds to a converted file later (`store.<name>=`, `cmd.<name>=`, after a rollback) are read with their old meaning and moved into their sections at the next write.

**Going back to 0.13.** A 0.13 version finds no store in the sectioned file. To go back, restore `backups/config-before-0.14.0` as the config file, and redo by hand what was changed since (a store added, a name saved with `identity`).

**Where the store folders go.** Give the stores a parent folder of their own, such as `~/topictree/`, with each store folder in it by name (`~/topictree/<name>`): the store folder's `<name>.worktrees/` and `<name>.key/` go beside it, so they stay together and outside every other project, and no assistant session's working directory contains them by chance. Keep that parent folder out of other repositories. A dotfiles repository that holds the config folder should ignore the `backups/` folder beside the config file: it holds old copies of the config file. A config file that is a symbolic link into such a repository stays a link: TopicTree writes the file it leads to.

### Installing without network access

On a machine with network access, use the Release page or run `gh release download --pattern 'topictree-*' --pattern SHA256SUMS --dir release`. Bring a copy of `install.sh`, the asset for the destination's system and architecture, and the same release's `SHA256SUMS` to the offline machine. Put the asset and checksum file in one folder and run the command below. [Releases](https://github.com/KitSprout/topictree/releases)

```sh
sh install.sh --from ./release
```

The installer checks the binary against `SHA256SUMS` before replacing it. It installs into `~/.local/bin` by default. Use `--dir <folder>` to choose another location. On Windows, run the script in Git Bash.

## Several stores on one machine

A machine can hold several stores, each in a store folder of its own: a personal store and a household one, say. Each store gives itself a name in its `topictree.yaml`, `name: <name>` (lowercase letters, digits and hyphens, starting with a letter, at most 30 long), so that it has the same name on every machine; its `about` lines say what it holds.

- `topictree init …` saves the store in TopicTree's config file as `[store "<name>"]`, beside the stores saved there already; a store whose settings give no name is store main. Without `--dir` its folder is `~/topictree/<name>`. A name or a folder is saved once, so a second store without a name beside store main is refused, and `init` never takes a saved store out of the file: it refuses, before changing anything, and says how to go on. Only a saved store whose folder no longer holds a store folder is replaced, and `init` says so.
- A store's name can change: a `name:` added to its `topictree.yaml` later, changed, or taken out. The folder is not renamed. `topictree status` points it out (`store main's topictree.yaml now names it home; topictree init --store main --host <host> renames it here (the folder stays where it is).`), and running `init` on the store again renames its section: the folder and `confirm_commands` stay, `primary` follows, and the short command made from the old name (`ttm`) is replaced by the new name's (`tth`); one chosen with `--cmd` is kept. A new name another saved store has is refused. A `topictree.yaml` that cannot be read (not valid YAML, not a plain file, no `key: value` settings at its top, or no `format: 3`) gives no name, so `init` refuses, naming the problem, and changes nothing until it is corrected, where the name matters: on a store saved already, without `--dir` (the folder is named after the store), and with `--name`. A store not saved yet, in a folder named with `--dir`, is set up under store main, so that `topictree check` names the problem and `topictree checkin topictree.yaml` repairs it.
- One store is the primary store, the one a command that names no store works in. `topictree init … --primary` makes a store the primary (`primary = <name>` in the config file), store main included. A machine with one store uses it by default. With two or more stores and no primary, a command that names no store is refused.
- Each store gets a short command, a link to `topictree` that `init` makes beside the program: `tt` and the store's first letter (`tth` for `home`, `ttp` for `personal`, `ttm` for store main), or the word `--cmd <word>` gives. `tth <command> …` is `topictree <command> … --store home`, and `tt` works in the primary or only store. A store main saved by an older version keeps its `tt`, and gets `ttm` the next time `init` runs on it. It is safe to rerun `topictree init --dir <folder> --host <name>` on an initialized store to recreate a missing short command. `status` prints a line when the shown store's short command is missing, is another file, is a link to another file, or runs another program of the same name from the PATH, with what to do: that rerun, or `--cmd <word>` when another program on the PATH has the word. A word another store, a file there, or another program on the PATH has is refused; but when `init` runs again on a saved store that has no short command saved (store main saved by an older version) and no `--cmd` is given, a taken default word is not made and `init` goes on, saying so (`note: store main's short command would be ttm, and …; init makes none (choose one with --cmd <word>).`). `setup claude` adds permission entries for short commands that resolve to TopicTree on the PATH. It allows entries such as `Bash(tth *)` and asks for the same commands as `topictree`. On Windows, where a symbolic link needs a right most users lack, the command is a hard link, which an update of `topictree` leaves on the old program: run `init` again after an update.
- `--store <name>` after the command word names the store: `topictree add note --topic boiler --store home`. Before the command word it is refused, so that a permission entry, which matches the command word, always sees the command. `--store all` runs a reading command (`now`, `log`, `find`, `topic list`, `settings`, `check`, `status`) in each store, one after another, each under a line naming the store; a write, or `--json`, names one store.
- With two or more stores, a write's closing sentence names the store it went to, every command TopicTree prints carries `--store <name>`, and a proposal keeps the store it was made in: `confirm`, `discard` or `status <id>` in another store names the store that holds it. `topictree status` names the store and the machine's other stores. A refusal for a topic, a page kind or an id the store lacks names the other store that holds it, with its `--store`, and then suggests no `topic add` in this store.
- A store keeps its rules for assistants in one file of its own repository, named by `rules: <path>` in its `topictree.yaml` (a short file: about 200 lines at most). A change of that file takes the user's confirmation, as a change of the settings does. `topictree rules --store <name>` prints the store's `about` lines and its rules as of the store folder's commit; it fetches nothing and always exits 0, saying why when it cannot print them.
- In a Claude Code session (`CLAUDE_CODE_SESSION_ID` is set), a write to a store with a rules file is refused until the session has been shown those rules as they stand at the commit the write builds on, by `topictree rules`. The refusal prints the rules, which then count as shown, so the write can be repeated. A call outside a session (a script, a scheduled job, a terminal) is not held, and neither is the user's `confirm`. A subagent shares its caller's session.
- A record filed in the wrong store is not moved by TopicTree. Where the store's settings say `remove_records: true`, `topictree repair <id> --remove` removes it, as a proposal the user confirms (git's history keeps it); without that setting no TopicTree command removes a valid record, and only the user's own commit does.
- Each store folder keeps its own lock, sync state, proposals and worktrees, so a write to one store neither waits for nor touches another.

## With Claude Code

`topictree setup claude` installs personal skills and adds permission entries for all stores saved on the machine. Start Claude Code once to create its config folder (`CLAUDE_CONFIG_DIR` or `~/.claude`). When run in a terminal, `init` offers to do the setup. An assistant's `init` prints the setup command for the user to approve.

- With one store, `skills/topictree/` holds the core instructions, that store's policy and a table of situations linked to the matching policy files. With several stores, it holds the core instructions, and each `skills/topictree-<name>/` holds that store's description, policy and table.
- Setup prints each skill folder's full path. It shows whether the folder is new or the TopicTree version changed, lists files added, changed, removed or kept, and names the source template or store file when applicable. It gives a reason when it removes a folder and prints one line for each unchanged skill.
- `setup claude --check` previews the same skill and permission changes without writing. `setup claude --skills` updates the skills, lists pending permission entries, and tells you to run `topictree setup claude` to apply them. After replacing the binary, the installer runs the skills-only setup and prints its report when Claude Code's folder exists; otherwise it says so and skips it. After replacing the binary by hand, run `topictree setup claude`.
- `status` uses the installed `.sources` inventory to tell you when the skill needs setup. Store policy changes reach each machine's Claude Code when setup runs there. A skill with store parts names the store folder they come from and the files setup installs from it, so an assistant edits them there instead of in the installed skill. A check-in of a file setup installs from the store's skills folder ends with a reminder to run `topictree setup claude`, as does a check-in of `topictree.yaml` that changes `skills:`, `skill:` or `rules:`.
- A skill's description says only when to use it. With one store, it starts with the store's `description.md`, followed by the core's triggers. Without `description.md`, the core's triggers come first, followed by the policy templates' triggers; an empty `description.md` still replaces them. With several stores, each store's skill has its name and its `description.md`, or the templates' triggers. The rules every store shares are listed near the top of the core instructions; `topictree settings` prints them too.
- Claude Code lists the descriptions at the start of each session. Setup warns about a description (with its `when_to_use`) over 1,024 characters, counting `<` and `>` as `&lt;` and `&gt;` as Claude Code shows them, and prints the text beyond the limit. A store's own skill (`skill: own`) and a complete extra skill are installed as written and only get this warning. Open a new session after setup to use the installed skills.
- Setup adds these entries to the `permissions` lists of `settings.json`:
  - allow `Bash(topictree *)`, `Read` and `Edit` of the store folder and of its worktrees folder: `topictree` runs, and the folder is read and edited, without a prompt;
  - ask `Bash(topictree confirm *)`, `Bash(topictree init *)`, `Bash(topictree setup *)`, `Bash(topictree identity *)` and `Bash(topictree deinit *)`: a confirmation, and every command that changes the machine's setup, asks the user each time it is written as a command of its own (the first setup, before any entry exists, is judged by Claude Code's own permission mode);
  - ask `Edit(<absolute path to the local commands.yaml>)` for [edits to the local commands file](#editing-command-files);
  - ask `Edit(<absolute path to TopicTree's config file>)`: the config file is not edited by Claude Code's editing tools without the user's say;
  - ask `Edit(<absolute path to chat.yaml>)`: its `run:` names the program `topictree chat` starts, so Claude Code's editing tools do not edit it without the user's say;
  - deny `Read` and `Edit` of the key folder;
  - deny `Edit` of the store folder's git folder and of each worktree's `.git`: the git configuration, hooks, confirmations and scan results are never edited by Claude Code's editing tools (in its default permission modes, Claude Code also asks before any edit under `.git` by itself);
  - deny `Edit` of TopicTree's `proposals` folder in the config folder.

  Setup prints each permission entry it adds and the full path of the settings file. Existing entries are kept without duplication. Before changing an existing file, setup backs it up to `settings.json.topictree-backup-<date>-<time>`. To undo the permission changes, remove the printed entries or restore the backup. If setup created the file, its report tells you how to undo that. Run setup again after adding or moving a store or when the installer reports that permissions need updating.

The allow entry covers `topictree` run as a command of its own: a call with a variable set in front (`NAME=value topictree …`), or chained to another command, is put to the user in the default permission mode. The entries reach Claude Code's own tools, not git or other programs. What a hand edit may not touch (a record in an add-only records folder, hidden files, excluded paths) is refused by `topictree checkin` and the commit check; a list file's edit becomes a proposal.

### Store policy and other skills

The store's `skills/` folder, or the path set by `skills:` in `topictree.yaml`, belongs to the store. The shipped policy templates are `decisions`, `notes-tasks`, `topics` and `topic-pages`. A file of the same name in the store takes precedence. Start each additional policy file with one `when: <situation>` line to add a row to the situation table. Put the store's description in `description.md`: when the skill should be used, written as "Use when…" sentences. It replaces the templates' triggers, so keep the triggers you want; setup prints the replaced text. Its current rules stay in the file named by `rules:`.

- `topictree skill list` shows the templates, their situations and the bases of the store's copies.
- `topictree skill copy <template>` starts a copy with a version marker and saves the original under `skills/base/`. Check in both files. A copy without a marker still supplies the store's policy. Setup and status report its unknown base.
- When setup reports an updated template, run `topictree skill diff <template>` to compare the saved base and your copy with the shipped text. Edit your copy, then run `topictree skill rebase <template>` to update its marker and saved base. It preserves your edits and can add the first marker to an existing copy. Check in the copy and base together. If the saved base is newer than the running binary, upgrade the binary to see its diff.

Extra skills are subfolders with their own `SKILL.md`. A single store installs them under their folder names. With several stores, the installed names start with the store name and a hyphen. The names `base`, `topictree` and `topictree-*` are reserved. Setup keeps the saved template bases in the store. For a complete replacement skill, set `skill: own` and put its `SKILL.md` and supporting files in the store's skill folder. Setup installs that skill in place of that store's assembled skill.

**Upgrading a hand-edited personal skill.** A hand-pinned old installation can have a bare `VERSION` or one naming a newer binary. When setup or status reports that skill, use `topictree skill copy` for each shipped template you changed and bring your changes into those copies. Bring other policy files into the store's skills folder with `when:` lines, or use `skill: own` for a whole replacement. If your store already has the migrated policy, you can skip copying it again. Move the folder named in the message aside and run `topictree setup claude` again. Setup also reports folders it cannot replace because they were installed separately. When it replaces a managed skill, it preserves and lists local files that are outside the `.sources` inventory. If a new skill file would overwrite one, move the local file aside before running setup again.

Set `reminders: {topic_page: false}` in `topictree.yaml` to turn off the topic-page reminder after writing a record. The default is on. `topictree settings` shows the skill folder, skill mode and reminder setting.

### Starting a session

`topictree chat [<arguments>…]` starts your assistant program in a folder you choose, so a new terminal does not have to start one in the home folder. Put the folder and the program in `chat.yaml`, beside TopicTree's config file (`~/Library/Application Support/topictree/` on macOS, `~/.config/topictree/` on Linux, `%AppData%\topictree\` on Windows):

```yaml
dir: ~/notes        # absolute, or starting with ~/
run: [claude]       # the program and its fixed leading arguments
```

Every argument after `chat` goes to the program unchanged: `topictree chat -c` is `claude -c` in that folder, and `tt chat -c` is the same. A program named with a path separator is taken relative to `dir`, and one starting with `~/` in your home folder; otherwise it is looked up on `PATH`. On Windows a `.cmd` or `.bat` program runs through `cmd.exe`, which may change arguments holding `&`, `%` or `^`. chat needs no store and exits with the program's exit status.

- chat is refused in an assistant's shell (Claude Code, Codex and the other agents TopicTree recognises), inside a user-defined command and in a job.
- It is refused when `dir` is a store folder of this machine, lies inside one or holds one. The check covers the starting folder only; a program's own options can still choose another.
- TopicTree's variables that describe the call it runs in (such as `TOPICTREE_DEPTH`, `TOPICTREE_STORE_DIR` and `TOPICTREE_CONFIRMED`) do not reach the program, so `topictree confirm` works in the session. Git's location variables (`GIT_DIR`, `GIT_WORK_TREE`, `GIT_INDEX_FILE`, `GIT_OBJECT_DIRECTORY`, `GIT_ALTERNATE_OBJECT_DIRECTORIES`, `GIT_COMMON_DIR`, `GIT_NAMESPACE` and `GIT_PREFIX`) do not reach it either, so the session's own git finds its repository from the folder. Your own settings, such as `TOPICTREE_LOCK_WAIT` and `GIT_SSH_COMMAND`, do.
- A user-defined command named `chat` is reported as a built-in name.

## What a store holds

- `topictree.yaml`, at the top folder: the store's settings (`format: 3`, its owners, time zone, prose language, what the store is for, topic tree, fields, page kinds, states, paths, sync mode, host). `topictree settings` prints what the store declares, and where each folder's rules come from.
- What belongs in a store, and what stays out of it, is the store's own to say: a few lines under `about` in its settings, which `topictree settings` prints first. The texts for assistants built into TopicTree are the same for every store and name no store's content.
- **Folders by kind.** Each entry under `paths` gives a folder a kind, a write mode and a route. The built-in kinds:
  - `record`: decisions, notes, fixes, refiles, topic records and page check-ins, one file each, filed by date, add-only: a later record corrects an earlier one;
  - `page`: topic pages, at most one per topic, holding only how things are now;
  - `list`: the topic tree's closed values and each list field's values, one Markdown file each;
  - `task`: task pages, each with a state, entries and checkboxes (below, "Tasks");
  - `asset`: plain files (attachments) taken by path;
  - `excluded`: never read or written by TopicTree.
  A store adds page kinds of its own under `kinds` (a day page, a device page, a project page), each in its folder, with its entry and checkbox sections.
- **Write modes**, per folder: `edit` (any change); `append` (text added at the end of a file's body is written, any other change becomes a proposal the user confirms); `add-only` (new files only); `frozen` (a hand change of a file's body becomes a proposal, TopicTree's own writes into the body are refused, its frontmatter may change). The records folder is add-only unless its entry sets `write: edit`: then a record may be changed by hand and checked in, while its `id`, `time`, `kind`, `host` and pointers stay and a decision's `## Words` changes only by the user's own commit.
- Anything no entry covers (a README, documents) is the store's own: TopicTree does not check its content, and takes it only by path, for the routes below.

The store's README describes the format and how to read and write the data by hand. TopicTree's leak alerts point to the Procedures section of that README. It links to instructions for maintenance with git, including how to remove leaked data from history or reset after a branch rewrite.

## Commands

`topictree help` groups the built-in commands and ends with a summary of the selected store's user-defined commands. `topictree help <command>` gives the full forms, stdin requirements, options and examples. `topictree help options` explains general options, exit codes and environment variables. `topictree help add <kind>` shows the forms for one kind this store declares. `topictree settings` prints the store's kinds, fields and states.

| Group | Commands |
|---|---|
| Reading | `now [<topic>]` (open tasks by state; with a topic, its decisions in force, open tasks and page), `topic list` (the tree), `log <topic>`, `find` (records, pages, entries and checkboxes, filtered, with totals; `--json` for programs), `settings`, `status` |
| Records | `add decision`, `add note`, `fix`, `refile`, `topic add`, `topic update`, `topic rename`, `topic merge` |
| Tasks and pages | `add task`, `add <kind>`, `entry <page id>` (`--after-close` on a closed task), `update <id>` (a task's state with its text, a checkbox's state, a page's fields or an entry's field), `checkbox <page id>`, `anchor <entry or checkbox id>` |
| Lists | `value add <field or list file> <value>` (a value of a field's list or of the tree) |
| Batches | `batch [--dry-run]`: several writes of records, tasks and pages, one JSON line each on stdin, landed together or not at all ("Jobs and scripts" below) |
| User-defined commands | `commands [<word>]` (list definitions and problems, or show detailed help for one word) |
| Hand edits | `checkin <path>…` checks in what was edited in place in the store folder: pages, `topictree.yaml`, list files, the commands file, the store's own files |
| Confirmations | `confirm <id> '<text>'`, `discard <id>`, `status <id>` |
| Sync | `sync`, `sync off`, `sync on`, `resolve`, `resolve --drop <n>` |
| Checks | `check [--full]`, `check -w <worktree>`, `check file`, `check --staged`, `check changes`, `scan`, `repair <id or path>` |
| Branches | `worktree add\|list\|remove`, `git [-w <worktree>] <command>`, `pr create\|list\|view\|drop` |
| Setup | `init [--dir <folder>] [--name <store name>]` (without `--dir`, a new store goes to `~/topictree/<name>`), `chat` (your assistant program in a chosen folder, "Starting a session" above), `setup claude [--check \| --skills]`, `setup key`, `skill list\|copy\|diff\|rebase`, `identity`, `version` |

- Text comes on stdin through a quoted heredoc (`<<'EOF'`); `confirm` takes its text as an argument, and `checkin` its reason with `--why`. A command whose text is optional (`add task`, `add <kind>`, `topic update`) reads stdin to its end: with no text, give `</dev/null`. Otherwise it waits on a pipe that stays open; where stdin is an open socket with nothing on it, as in some assistants' shells, it goes on without text after about a second and says so.
- `--set <key>=<value>` sets a field the store declares, and `<key>=` clears it; a state is always `--set state=<s>`, whatever the store calls its state field.
- Exit codes: 0 done and pushed (also after "Already: …", when nothing needed writing); 1 refused, or kept as a proposal or on a pull-request branch, with nothing written on the configured branch; 3 written in this store folder and not pushed (the next write, or `topictree sync`, pushes it; a read does not), or a pull-request branch committed and not pushed (`topictree sync` pushes it); for `setup key`, the key waits to be added on GitHub.
- A refusal names what is wrong and the valid forms. A writing command refuses what its own change would bring in, not what the store already held.
- A decision, note, fix or refile that repeats one of the same kind and text on the same topic (a fix or a refile: on the same record) written in the last 24 hours, in the store's local time, is refused as `already recorded as <id>` (exit 1), so that a repeated call writes nothing twice. A new event told in the same words gets in its text what tells it apart, such as the time or what differs.
- When `topictree find` receives only whole item ids or task numbers, it lists each named item once. Earlier topic ids that still refer to a current topic select that topic. Missing ids and numbers, and numbers shared by several pages, are reported on stderr. Any items found still go through the usual filters and totals, in both text and `--json` output.
- With other search words or `--all-words`, every word must match the same item. In this mode, a task number can also match an item that refers to the task by id, such as a note whose field holds the id. Use `topictree find --all-words T12 T15` to find items that mention both tasks.
- `find --by page` groups pages, entries and checkboxes by page and puts records in the `(none)` row. A page row shows its ID when present and uses its first level-one heading as the title. If the page has no heading, it shows the path. Use `level:page` or `field:page` for a level or field named `page`. Each `--by` makes a separate table. Each `--sum <field>` adds a sum and counts of pending or invalid values for each row as well as the overall total. Involved tables count an item under each of its values.
- `--test` marks a record as written only for testing; `topictree find --test` lists such records.
- `now <topic>` marks each line of the topic page whose oldest `as of <yyyy>-<mm>-<dd>` date is more than 90 days old, `[old: as of <date>, <n> days]`, under a header line that counts them; only the output carries the marks, and nothing is refused or asked over a date.
- **A page's review date.** When a store declares a date field named `next_review` for pages, `now <topic>` lists the topic's due pages under "Pages to review", earliest first, and shows how long each has been due. `topictree find --where 'next_review<=today'` lists due pages across the store. After a review, `topictree update <page id> --set next_review=<yyyy>-<mm>-<dd>` sets the next date, and `--set next_review=` clears it.

### User-defined commands

The repository file defaults to `commands.yaml` at the store root. Set `commands:` in `topictree.yaml` to use another visible path relative to the store root, outside excluded paths and the records folder. The local `commands.yaml` beside TopicTree's per-user `config` applies to every store on the machine. Each file is optional and must be a plain YAML file of at most 256 KiB.

Each file maps command words to definitions. A word starts with a lowercase ASCII letter and is at most 20 characters long, using lowercase ASCII letters, digits and hyphens. A built-in word always invokes the built-in. If both files define the same word, TopicTree refuses the custom command and names both files. Unknown or duplicate keys, wrong field types and other invalid fields disable the affected entry. An unreadable or malformed file is disabled as a whole. If the active repository file or its setting cannot be read, local commands are also held back because TopicTree cannot rule out a collision. Built-in commands remain available.

#### Definition fields

Each entry requires `about` and exactly one of `run` and `sh`. The other fields are optional.

| Field | Meaning |
| --- | --- |
| `about` | One non-empty line shown in listings and help. |
| `run` | A YAML list of strings beginning with the program, followed by any fixed arguments. TopicTree runs the program directly and appends the arguments from the call. |
| `sh` | POSIX shell text passed to `sh -c`. The shell sees the command word as `$0` and the arguments as `"$@"`. |
| `usage` | One line starting with the word. Defaults to `<word> [args…]`. |
| `help` | Detailed help text, which may span several lines. |
| `args` | A list with `name` and `about` for each argument and an optional `required` boolean (default `false`). These fields describe arguments in help. The child validates the arguments it receives. |
| `examples` | A list of calls, each with a `run` line starting with the word and an optional `about`. Help supplies the `topictree` prefix. |
| `ask` | `true` makes assistant and job calls propose the invocation for approval. Defaults to `false`. |
| `env` | A map of string values added to the child's environment. It can override `PATH`. Names must match `[A-Za-z_][A-Za-z0-9_]*` and be unique regardless of case. `TOPICTREE_` and `TT_` prefixes and the names `CLAUDECODE`, `CLAUDE_CODE_ENTRYPOINT`, `CLAUDE_CODE_SESSION_ID` and `AI_AGENT` are reserved, regardless of case. |
| `cwd` | An existing plain directory relative to the store root, even for a local definition. Defaults to the store root. |
| `os` | A non-empty list of distinct values from `darwin`, `linux` and `windows`. The entry is offered everywhere when omitted. |

A relative program path in `run` resolves from the store root for a repository definition and from the local config folder for a local definition. `cwd` only changes where the child starts. Relative program paths and `cwd` must stay inside their respective base directories and pass through plain directories, without symlinks or junctions. TopicTree searches `PATH` for bare program names from the store root, including when it proposes or confirms a command.

On Windows, `sh` entries need a POSIX `sh` on `PATH`, such as Git for Windows' shell. Name the interpreter in `run` to run a shell or batch script on Windows. The Windows binary is cross-built. Launch behavior has been verified on Unix.

```yaml
build-pages:
  about: Build the selected pages with just.
  run: [just, build-pages]
check-js:
  about: Pass options to the npm test script.
  run: [npm, run, test, --]
publish:
  about: Publish a make target, defaulting to publish-site.
  sh: 'if [ "$#" -eq 0 ]; then set -- publish-site; fi; exec make "$@"'
```

With these definitions, `build-pages` passes any arguments to the `just build-pages` recipe. Calling `check-js` with `--watch` runs `npm run test -- --watch`, which passes `--watch` to the test script. Calling `publish` with no arguments runs `make publish-site`, and calling it with `preview` runs `make preview`.

#### Running a command

Use `topictree <word> [args…]` or a store's short command followed by the word. TopicTree takes `--store <name>` or `--store=<name>` only before the first child argument. An optional `--` at that point ends TopicTree's options and is consumed. For `check-js`, `--store home -- --store assets` selects the `home` store and passes `--store assets` to the test script. To keep the default store while passing a leading `--store` to the child, put `--` immediately after the word. `--store all` and a store that conflicts with the short command are refused. A child's `--help` goes to the child. Use `topictree help <word>` for TopicTree's help on the definition.

An immediate run inherits stdin, stdout and stderr. The child's exit code passes through and follows the child's conventions. Failure to find or start the program returns 127, including when a relative executable is missing. Invalid relative paths and symlinks in those paths are refused with exit code 1. On Unix, termination by a signal returns 128 plus its number. TopicTree sends its own diagnostics to stderr with a `topictree:` prefix. An immediate run takes no store lock, does no fetch or general store check, and uses the store folder's current checkout. Creating and claiming a proposal use the usual store setup and lock, with the lock released before the child starts.

TopicTree sets `TOPICTREE_STORE` to the selected store's name (`main` for store main; empty only for a folder `TT_STORE_DIR` names that the config file does not save), `TOPICTREE_STORE_DIR` to its absolute path, `TOPICTREE_COMMAND` to the word and `TOPICTREE_COMMAND_FILE` to the source file's path. `TOPICTREE_DEPTH` starts at 1. A child at depth 5 cannot launch another user-defined command. `TOPICTREE_BY` carries `agent`, `job:<name>` or an empty value for a direct user call. Nested TopicTree calls use the inherited absolute store path by default, even if the command changes the config location. An explicit `--store` selects a store from the nested call's config. Nested calls keep the original assistant or job identity, including after confirmation. Nested writes follow their own routes and checks. `confirm` and `discard` must run outside user-defined commands, and `batch` accepts only its built-in writes.

#### Who is asked and which files are used

TopicTree recognizes assistant calls through non-empty `CLAUDECODE`, `CLAUDE_CODE_ENTRYPOINT` or `AI_AGENT`, jobs through `TOPICTREE_JOB`, and nested calls through inherited provenance. Your own calls run immediately, even with `ask: true`, and use the repository commands file and `commands:` setting on disk. A nested call follows its original caller, including when a command runs after confirmation.

Assistants and jobs read the repository definitions and the `commands:` setting from the same HEAD snapshot. They propose a repository command whenever its version has yet to be confirmed in this store folder. A version covers the entire definition, including its help and examples, and the HEAD blob IDs of the counted store files. When a previously confirmed version returns, TopicTree recognizes it. Confirmations are kept in this store folder's Git directory, so each clone starts with an empty list, including after upgrading. Scheduled jobs skip a repository command until its version is confirmed. For a confirmed version and for local commands, `ask: true` still asks on each call. TopicTree reads the local file from disk and requires it to be outside all TopicTree store folders.

For an assistant or job, TopicTree counts tracked plain files named by a repository definition's `run` items and literal `sh` words. It checks `run` arguments relative to the working directory and the store root, and `sh` words relative to the working directory after removing shell quotes. Programs resolved inside the store, including through `PATH` or an entry's `env: PATH` override, must be tracked plain files and count toward the version. Each counted file must match its committed blob byte for byte and be free of staged and unstaged changes. Shell expansions, a working directory or PATH that the `sh` text itself changes (`cd`, `PATH=… tool`), and files used only by the child, such as a sourced library or a recipe file the entry leaves implicit, fall outside the version. A `run` argument found on PATH counts as a program, since wrappers such as `env` run their arguments.

A proposed call prints `topictree: proposed <id>`, its reason, the launch and the confirmation command on stderr, then exits 1. The child has yet to run and stdin remains unread. Repeating the same pending call reuses its proposal. Use `topictree status` to list proposals and `topictree status <id>` to see the full saved launch and blob IDs before showing it to the user. The confirmation text includes the source, resolved program, exact arguments, working directory, PATH, `env` overrides and a line with the counted files and short blob IDs. When space is tight, TopicTree shows a PATH digest and entry count, then shortens the file list to its count and a version digest if needed. The compacted PATH line points to detailed status. Confirming rebuilds the launch with the PATH the proposal recorded, not the confirming shell's, and the child runs with that PATH, so a job's or an assistant's proposal can be confirmed from a terminal with another PATH. Each directory on the recorded PATH must also be on the confirming shell's PATH, in any order (unless the command's entry sets `PATH` in `env`). A recorded directory reached through a symlink matches its target only when root owns the links and the folders on the way, as with `/bin` linking to `/usr/bin`. Otherwise `confirm` refuses, names the extra directories and prints the confirm line with them added, to run once they are checked. The proposal is refused if it still exceeds seven lines or 500 bytes after shell escaping. Keep secrets out of `env` and arguments because these values are shown and stored.

After the user agrees, run the printed `topictree confirm <id> '<text>'` exactly as shown. TopicTree rechecks the definition, full launch and counted files against HEAD and disk. If they changed, or the proposal comes from an older release, run the original command again to propose it. For a repository command, TopicTree records the approved version and consumes the proposal before starting the child with null stdin. If recording fails, the proposal remains pending and the child stays stopped. A launch failure returns 127 and the version remains approved. The child receives the proposing Claude Code session for nested writes. Use `topictree discard <id>` to drop a proposal without recording a confirmation.

Version confirmation guards against unnoticed changes. Agent detection relies on environment markers, and Claude Code prompts when its permission rule matches the direct confirmation command. These checks are a safeguard rather than a security boundary against a hostile assistant. Scripts run with the caller's permissions and can read live files. Their direct file and Git operations use the same permissions and Git hooks as commands run by that caller.

#### Editing command files

Use `topictree check file <repository path> <file on disk>` to check a draft of the repository commands file. Give the path set by `commands:` in `topictree.yaml`, or `commands.yaml` by default. TopicTree checks the draft's definitions and their `cwd` folders in the store and exits 1 if it finds a problem.

Use `topictree checkin <path>` after editing the repository file. The change needs confirmation unless a stricter route sends it to a pull-request branch or refuses it. A change to the `commands:` setting puts both the old and new file paths under the same rule. Hand commits are subject to the same routing rules as settings edits.

You can edit the local file directly. `topictree setup claude` adds an `Edit` ask rule for its absolute path, so Claude Code prompts before its file-editing tools change it. Rerun setup to add the rule to an existing installation. Subprocess writes and other assistants' editing tools fall outside this rule.

#### Discovering commands

Run `topictree commands` to see words, source files, `ask` values, descriptions, supported operating systems, refusals and file problems. The listing exits 0 even when it reports these problems. Add `--store <name>` to inspect another store. The listing and detailed help use the same resolver as execution and identify the active repository version. Marks show definitions that are new, changed or removed on disk relative to HEAD. When either version is unreadable, the output reports the problem without inferring changes from it. Displayed definitions escape terminal and bidirectional control characters.

`topictree check` also reports commands file problems. It checks the same active definitions as `topictree commands` and names both files in a collision. For assistants and jobs, it also reports errors in the working-copy definitions, marked `[working copy]` when the same diagnostic does not appear at HEAD. These problems count toward `check`'s exit status of 1 and leave built-in writes available. With `--store all`, each repository is checked against the shared local file. Errors in the local definitions are listed once, and errors in local `cwd` directories appear under the affected stores.

Use `topictree help <word>` or `topictree commands <word>` for detailed help. The word `options` is reserved for general help. `topictree commands` reports a user-defined command with that name as a conflict. When you name a store explicitly or several stores are saved, usage and examples for a named store include `--store <name>` immediately after the command word. `topictree help` ends with the selected store's short summary and reports unreadable commands files. Built-in help is also available without a store.

### Filter by field

Repeat `--where` to require every filter. Use `key=value` or `key!=value` with a declared field or the task keys `owner`, `recheck`, and `blocked_by`. For a field with several values, equality matches any equal value and inequality requires all its values to differ. Dates and numbers also support `<`, `<=`, `>`, and `>=`. Quote the filter in the shell. Use `today` for the current day in the store's time zone.

Use `key:none` for missing values and `key:pending` for the field's pending text. Comparisons report how many pending and invalid values they skipped. To match a page's fields on its entries or checkboxes, give `--part entry` or `--part checkbox`.

Store a note's original date in a declared date field, such as `original_date` with `type: date`, and query it with `--where 'original_date=2026-11-15'`. The `--date` option reads the record's timestamp.

## Tasks

- `topictree add task --title '<text>'` makes a task page in the task folder, named `<date> <title>` unless the kind's `path` says otherwise; `--set state=<s>` gives its starting state (the first open state otherwise), `--parent <task>` its parent, and the text on stdin, if any, is its body.
- Change a state with `topictree update <task> --set state=<s>` and put the required text on stdin. TopicTree writes the entry and the state in one commit. `--set owner=`, `recheck=` and `blocked_by=` update the page in that command. Closing a task clears `recheck` and `owner` unless the command supplies them or the closed state's needs include them.
- `topictree settings` lists the fields each state needs. Declare them under `states` in `topictree.yaml`. Each key in `needs` is required, and a nested list requires at least one of its keys. Use `owner`, `recheck`, `blocked_by` with an item ID, or a declared field allowed on task pages.

  ```yaml
  states:
    - todo: open
    - deferred: {category: open, needs: [recheck]}
    - waiting: {category: open, needs: [[owner, blocked_by]]}
    - done: closed-done
  ```

  Omitting `needs` keeps the defaults. `waiting` needs `owner` or `blocked_by`, and `monitoring` needs `recheck`. `needs: []` removes a state's default requirements. If a settings change adds a requirement that existing tasks lack, supply the missing values on those pages and include them with `topictree.yaml` in the same check-in.
- `topictree entry <page id>` takes its title from the first line of stdin when the entry template holds `{title}`. With a template that omits `{title}`, the options fill the entry line and stdin supplies optional body text. Use `</dev/null` for an empty body. The command checks the entry against the page's format. Only task entries use the `Already` check for equal entries, and task entry templates keep `{title}`.
- `topictree entry <task>` adds an entry that changes no state.
- **A write that would change nothing is not made**, at any time: an entry whose date, text (spaces ignored, letter case counted) and fields equal those of an entry the task holds prints `Already: <task> holds this entry (…); nothing written.`, and asking a closed task for the closed state it has prints `Already: <task> is <state> already, so the text was not added.`, naming the two ways on (an entry after the close, or reopening the task): both exit 0. A script that runs again over the same source writes nothing twice, as long as it dates its entries by their source (`--date`) and the task's state has not changed since: a close repeated after the task was reopened is a new change, and writes its entry again.
- **After the close**, a late answer or a repair goes through `topictree entry <task> --after-close`: the entry's title starts with the marker `(after close)`, and the state does not change. Any other entry without a state change on a closed task is refused. On a closed task, the last entry without the marker is the closing entry.
- A task closed by hand without its closing entry gets it from the next `update <task> --set state=<that closed state>` with the text.
- `topictree update <entry id> --set <field>=<value> --was <old value>` changes one store-defined field in the entry's line template, including on a closed task. The command refuses `{date}`, `{time}`, `{title}` and fields outside the line template. An unstable ID, such as `<page id>/<date>/<n>`, requires `--was` or `--was-pending`. An anchored ID can omit the guard. Use `--was-pending` to match the field's configured pending text, as in `topictree update <entry id> --set hour=3 --was-pending`. An unquoted `~` can expand to your home directory in the shell.
- The guard checks the field at the commit the write builds on. Two entries on the same day can still hold the same old value, so inspect the before and after lines shown in the output and saved in the commit message. To undo a change, set the previous value and give the value you wrote with `--was`. An `edit` page follows its write route, an `append` page needs confirmation for an in-place change, and a `frozen` page refuses it.
- An update to the last entry can conflict with an append from another machine. If sync stops and `topictree resolve` sets the update aside, run the update again to check the guard on the new base. Changing the field also changes the task entry's `Already` key. Repeating the original `entry` command with the old value adds a second entry.
- Checkboxes: `topictree checkbox <page id>` adds an open one (its one line on stdin); `topictree update <checkbox id> --set state=<s>` closes, drops or reopens it, with no text; a checkbox shows only open, done or dropped, so it takes the store's first state of each (`todo`, `done`, `dropped` by default).

`topictree git` runs a short list of git commands in the store folder or a worktree (`status`, `log`, `show`, `diff`, `branch`, `worktree list`, `fetch`, `commit`, `push`, `pull`, `merge`), with its arguments rebuilt from a list per command; anything else is refused.

## Routes, proposals and confirmations

A store's settings give folders a route (`route` in a `paths` entry, `default_route`), and deletes, renames and moves one (`operations`):

- `main`: the write goes straight to the configured branch.
- `ask`: the user confirms the change first. The write writes nothing: it prints `proposed <id>` and the change, keeps the proposal in the store folder's git folder (never pushed), exits 1, and prints the command that confirms it, `topictree confirm <id> '<text>'`, whose text is the change itself. The assistant shows the user the change; when they agree, it runs that command alone and exactly as printed. In Claude Code, the ask entry that `topictree setup claude` adds puts every such call to the user, and the prompt shows the command with its change; `confirm` refuses a text that is not the change's. `confirm` builds the change again on the store as it then stands, and names a newer command when the change differs by then. `topictree discard <id>` drops a proposal; `topictree status` lists the ones waiting.
- `pr`: the change goes on a branch of its own for a pull request (a merge request on GitLab) that the user merges. `checkin` makes that branch itself (`topictree/<id>`), pushes it, prints `pr topictree/<id>` and exits 1 (3 when the branch could not be pushed: `topictree sync` pushes it); `topictree pr create topictree/<id>` then opens the request. Other writes to such a path are refused and name the worktree.
- `refused`: only the user changes the path.

Changes to `topictree.yaml`, list files, and the [repository commands file](#editing-command-files) need the user's confirmation even where no route is written for them, as do record repairs. A stricter route the store sets still applies. The user's own commits (an author e-mail listed under `owners`, made outside assistant runs and jobs) pass every route. TopicTree never merges a pull request.

A folder's write mode holds back what its route lets through ("Write modes" above). A page kind can protect sections (only the user changes them).

**Fewer confirmations.** What needs the user's confirmation is set by the store's own settings, so a store that is asked too often changes them (that change of `topictree.yaml` is confirmed too):

- A folder's writes go straight in when its route is `main`, or when it has no route and the store sets no `default_route`. A folder that a job writes to can take `route: main`.
- `operations` gives deletes, renames and moves their route, `ask` for each unless set: `operations: {rename: main, move: main}` lets renames and moves go straight in.
- A folder's write mode `edit` takes any change; `append` and `frozen` turn other changes into proposals.
- Changes to `topictree.yaml`, list files, and the repository commands file take the confirmation route or a stricter route.

Several changes can share one confirmation. Values added to one list file, or files renamed, are made in one edit and checked in with one `topictree checkin <path>…` (a rename names both paths): one proposal, one confirmation. Separate `topictree value add` proposals for one list file can be confirmed one after another. Two check-ins of the same file cannot: once one is confirmed, the other is dropped, since its file has changed.

**A job with nobody present.** A write that gives a field a value its list does not hold yet is refused, and the refusal names `topictree value add`. The job writes the item without that field and proposes the value. The proposal waits for the user (`topictree status` lists it); once they confirm it, `topictree update <id> --set <field>=<value>` sets the field on the page or task. Where the field is required, the job leaves the item for the user and reports it.

## Sync, and when two machines change the same file

With automatic sync on, a writing command fetches and combines the remote before it writes and pushes after it; reading commands (`now`, `log`, `find`, `topic list`, `settings`, `check`) fetch when the last fetch is more than a minute old and take in what is a fast-forward; they never commit, push or delete. `topictree sync off` keeps this store folder's writes local and its reads off the network until `topictree sync` runs; `topictree sync on` turns automatic sync back on, and the next write or `topictree sync` pushes what waits; the switch is this store folder's own. `topictree sync` names after its outcome how many commits this sync fetched from the remote (`pushed 1; took in 2 commits`), only when a sync that pushed, re-applied or had nothing to push fetched new commits; a stopped or refused sync does not report it. `topictree status` shows what waits.

The store's `sync` setting says how a moved remote is combined: `merge` (the default) or `rebase`, which re-applies this store folder's unpushed commits on the remote's head. Neither rewrites a pushed commit, and nothing is forced. After combining, the store folder's unpushed commits are checked again before the push.

**A number clash.** A task numbered while this store folder could not push (a `serial` field's number) may find its number taken by another machine's task. The check before the push then stops, naming both tasks and `topictree update <task> --renumber`, which gives this store folder's unpushed task the next free number; in a `sync: rebase` store it makes the unpushed commits again with the new number. Nothing pushed changes. Then tell whoever saw the old number.

Changes that two machines made to different parts of one file are combined by git, as in any repository. Where both changed the same lines, TopicTree does not choose: when combining stops on such a conflict, the attempt is undone completely, the write is kept in this store folder (exit 3), and every call says so until it is resolved. `topictree resolve` then sets aside this store folder's unpushed commits that changed the conflicting file, whole (with what they changed in other files, and the commits that build on them), keeps this store folder's versions in the store folder's git folder, takes the remote's commits in, pushes the rest, and prints this store folder's versions beside the ones now in place. The assistant redoes each set-aside change on the new versions and checks it in again, or runs its generated write again; once everything is redone, `topictree resolve --drop <n>` drops what was set aside (it checks nothing itself). Where the two versions hold different values for the same thing, the user chooses.

**List files.** Two machines that each add a value to the same list file usually add it at the same place, its end, so combining stops on a conflict. A store can have git join such additions instead: a line such as `lists/*.md merge=union` in the store's own `.gitattributes` (with the path of its lists folder) makes git keep the lines of both sides. TopicTree writes no such line itself; `.gitattributes` is a hidden file, which changes in a worktree or by the user's own commit. Where both machines changed the same lines, git keeps both versions: the check before the push then stops on a value listed twice, until one of its lines is taken out and the list file is checked in again.

## Hand changes

- **In the store folder**: a page, a task page, `topictree.yaml`, a list file, the commands file or one of the store's own files is edited in place and checked in with `topictree checkin <path>…` (a topic page with `--why '<one line>'`). Several paths make one commit by the strictest route among them. Changes to `topictree.yaml`, list files, and the commands file wait for the user's confirmation unless a stricter route sends them to a pull request or refuses them. `checkin` refuses a record in an add-only records folder, whose records change only through their commands.
- A task folder or a folder for a declared page kind can contain an `asset` folder. Give each asset folder its own literal `paths` entry. It inherits the enclosing `write` and `route` unless it sets them. Check in its files with `topictree checkin`. Markdown there is treated as an asset, and only `excluded` can be set as a nested kind.
- **In a worktree**, for anything larger or for what the store folder's routes hold back: `topictree worktree add <name>` makes `<store folder>.worktrees/<name>` on a branch from the configured branch as the remote has it; `topictree git -w <name> commit` and `push` commit and push it (the whole message goes in `-m`: the summary, a blank line, then the body with any trailers last, as a quoted heredoc gives it: `-m "$(cat <<'EOF'`, the message lines, then `EOF` and `)"` each on a line of its own, the form a refused commit prints; several `-m` join as paragraphs; a line that starts with one of TopicTree's own keys, such as `Topic:` or `Session:`, is refused; stdin is not read, and text put there is refused); `topictree check -w <name>` checks the branch as a whole; `topictree pr create <name>` opens the request with the title, a blank line and the description on stdin; after the user's merge, `topictree worktree remove <name>` removes the worktree and the merged branch, on the remote too. `topictree pr view <number>` adds TopicTree's checks of a request's commits, an advisory verdict for the user before the merge.

## Checks, alerts and repair

- Every write to TopicTree's own paths (records, topic pages, task pages, the lists, the settings, pages of declared kinds) is checked before it is committed: the format; known topics and values; pointers that resolve; duplicates; conflict markers; plain files only; and the refusal patterns, in those files and in commit messages: keys, tokens and passwords by default, and e-mail addresses, phone and ID numbers and street addresses where the store turns personal data on. The store's `refuse` setting turns either group on or off (`secrets`, `personal_data`), lets single built-in kinds through (`allow`), and refuses more (`add`): patterns of its own, each a label and a regular expression, named by its label in a refusal; a built-in kind by name, turned on alone; or a built-in kind with a regular expression of the store's, replacing its pattern. `topictree settings` prints what a store sets under "Refusals". Every write, to any path, goes by the path's route.
- The store's own files that no `paths` entry covers are taken by path only: nothing in them is checked, the refusal patterns included, and no file's name is checked. Files in an `asset` folder are held to the plain-file rule and the refusal patterns, except a file TopicTree takes for non-text (not ending in `.md`, and not valid UTF-8 or holding a zero byte), which no refusal check reads. What must stay out of them is the writer's to keep out.
- The same checks run in the store folder's git hooks when a commit is made with `git commit`, so an assistant's plain commit there is held to them too.
- Each text is scanned for the refusal patterns once: the result is kept in the store folder's git folder (`.git/topictree/scan-cache`, never pushed), by the text, the kinds that pass and the program's source, and a later read of the same text uses it; a scan gives the same answer either way. TopicTree's own push is checked once, before it pushes; the pre-push hook does not check that range a second time. A push made by hand is checked in full.
- Commits arriving from the remote are taken in whatever they hold. A leak among them raises an ALERT that names the file, the line, the commit and the step that takes the line out; other problems go to the repair list.
- `topictree check` lists the store's problems, each with its fix. `status` and each sync summarize the store's repair list. A problem in the store's settings or data is repaired by a change of the settings or of a list, by a later record that replaces the value, or by `topictree repair <id or path>` (the whole corrected file on stdin), which the user confirms.
- In a page's frontmatter, YAML ends an unquoted value at ` #` (a space or tab, then `#`) and reads the rest of the line as a comment, so `note: waiting on Issue #10 fix` holds only `waiting on Issue`. An intended comment after a value looks the same and is reported too. A value written as `#…` (`issue: #10`, `tags:` then `- #home`, `due: # yyyy-mm-dd`) is read as empty, and is reported the same way. Quote a value that starts with `#` (`issue: "#10"`), and put format hints on a line of their own; the problem's fix gives the line rewritten that way. An explicit null (`~` or `null`) followed by a comment is reported as cut; its fix is only to move the comment to a line of its own, since quoting would turn the null into text. `check` and `check file` report each such value with its key and line, in pages and in the frontmatter of a kind's template. `checkin` refuses a page or template that holds one, even one that was there before the edit. Other writing commands refuse only such a value their own change would bring in: an entry added to a page that already holds one is written. `update` refuses to change the key whose value is cut, and names it. `add` refuses a page whose cut value would come from its template's line, and names that line of the template. Quote the value (`note: "waiting on Issue #10 fix"`), or move the comment to a line of its own. A quoted value, a block value (`|` or `>`) and a `#` with no space before it, as in a URL, are not cut. TopicTree's own writes quote such values, including a value filled into a template's placeholder; a filled value that the template's own comment follows is always written quoted (`plain: {title} # the note` gives `plain: "lamp" # the note`).
- For a tracked file with CRLF line endings in the working folder, `check` reports them if Git's index keeps CRLF at that exact path.
- `checkout-crlf` is one report for the store folder when `check` finds a tracked file whose CRLF bytes match Git's index after conversion to LF. It checks modified files and samples tracked files even when Git reports a clean status. It skips symlinks and paths that pass through them, paths declared `kind: excluded` and files with Git's `eol=crlf` attribute.

  To repair a checkout made with `core.autocrlf=true`, save any other uncommitted work separately, including staged changes and untracked files. In the store folder, run these commands in order, continuing only if the first succeeds.

  ```
  git rm --cached -r -q .
  git -c core.autocrlf=false -c core.eol=lf reset --hard -q
  ```

  Clearing the index makes Git recreate the tracked files from the current commit. Run `git status --short` and `topictree check` to verify the repair. Leave the line-ending changes out of commits.
- **Internal links** are checked on every write and check-in, in the Markdown files it writes: a wikilink (`[[name]]`, with `|alias` or `#heading`, or an embed `![[file.png]]`) answers to a file name anywhere in the store without regard to case, as Obsidian reads it; a Markdown link (`[text](path)`) to the path, relative to its file, exactly as git records names. A link the change newly breaks refuses it, naming the file and line; one broken before is warned about. A rename or a removal lists the files whose links pointed to the old file: a page refuses it until its links are corrected in the same check-in, a record (never changed in place) only warns. A file present in the store folder but not checked in counts as present. Links with a scheme (`https:`, `obsidian:`), `#anchor` parts and code are never checked. `topictree check --full`, run by hand, adds to `check` every broken internal link of the store, ambiguous wikilink names, case differences, and page lines of every kind citing a replaced decision; sync and the push checks never run it, so it also finds what a change outside TopicTree broke.
- `topictree check --full` also compares the store's index (in `.git/topictree/index/`, which writes read instead of every file) with one built from every file, and builds it again when the two differ. A write that finds no index, or one kept by another version, builds it from every file and says so in one line.
- `topictree check changes` lists the commits that changed a frozen text, or a record, by hand; `topictree scan` says where a text on stdin meets the refusal patterns, without printing what matched.

## Jobs and scripts

- `TOPICTREE_JOB=<name>`, set in a job's environment, names the job a write is made by (`job:` in its record, `Job:` in its commit).
- `topictree batch` takes several writes at once, one JSON line each on stdin: `{"args": ["entry", "Q5"], "text": "Bought the hinges"}`, the command's arguments and the text it would read on stdin (blank lines are skipped). It holds `add`, `entry`, `update`, `checkbox`, `fix`, `refile`, `topic add|update|rename|merge` and `anchor`. The writes run one after another in a scratch worktree of the store folder (in its git folder), each as its own command with its own checks and its own commit there, and nothing is pushed from it. When every write passes, the store folder's branch moves to the scratch's last commit, keeping each write's commit, and one push follows; the exit codes are a single write's. A line that is not valid JSON or names another command refuses the batch before anything runs; a write that is refused, or that would need the user's confirmation (a proposal), refuses it with that write's own refusal, naming its line; a refused batch writes nothing in the store folder (exit 1). The batch starts from the store folder as a write does (the remote taken in) and lands under the store folder's lock, refused when another write moved the branch meanwhile or a file it changes holds an uncommitted change. `--dry-run` runs the same, prints each write's outcome and the files the batch changes, and writes nothing in the store folder. A batch writes in one store: on a machine with several, `--store <name>` goes to `topictree batch` itself, and a line that gives `--store` refuses the batch. A Claude Code session not shown the store's current rules is held once, before any write runs.
- `TOPICTREE_LOCK_WAIT=<seconds>` sets how long a write or a sync waits for the store folder's lock (30 seconds by default); a timeout prints fixed words and exits 1.
- The first line of `topictree sync` names the outcome in fixed words (`sync: nothing to push`, `sync: pushed <n>`, `sync: re-applied <k>, pushed <n>`, `sync: no remote`, `sync: refused, <reason>`, `sync: stopped, <reason>`). The `; took in <n> commit(s)` part follows the outcome's words only when a sync that pushed, re-applied or had nothing to push fetched new commits, counting what a push retry took in too (`sync: pushed 2; took in 1 commit`); a stopped or refused sync does not report it.
- `topictree find --json` prints one document with a `version`; keys are only added within a version.
- A store folder can be shared with other writers that use plain git: TopicTree's commits hold the store folder's HEAD plus their own change and never take in another writer's staged or uncommitted changes.

## Upgrading

Before upgrading a machine:

1. Read the Release's notes. Their upgrade steps say what that version needs from you: settings to fix, scripts to change, permission entries to clean up, commands to confirm again (scheduled jobs skip a repository command until you confirm it).
2. Run `topictree sync`, then `topictree status`. Status lists proposals waiting for confirmation, commits not pushed, an interrupted write or sync, and the store's repair list. Confirm or discard each waiting proposal (`topictree confirm …` or `topictree discard <id>`). A command proposal made by an older version can be refused as an old format after the upgrade: then discard it and have the assistant or job run the command again. Run `topictree sync` again for an interrupted sync.
3. Check in or undo your own hand edits in the store folder (`topictree checkin <path>`), so that nothing uncommitted is left behind.
4. Run `topictree check`. Starting from an empty repair list makes the problems the new version reports easy to tell apart.

On a machine with several stores, do steps 2 to 4 for each store (`--store <name>`, or `--store all` for `status` and `check`).

Then upgrade: run the installer again (the README, "Install") or replace the binary. Upgrade every machine that writes to the store: a machine not yet upgraded may stop taking in the remote until it is.

After upgrading:

1. `topictree version` names the new version.
2. Run `topictree setup claude`. The installer only refreshes the skills; setup also updates the permission entries, adding any a newer version brings. `topictree status` names skill differences that remain.
3. If `topictree status` says the store folder's hooks run another version, or on Windows the short command still runs the old program, run `topictree init --dir <folder> --host <name>` again; it is safe on a store folder already set up.
4. Run `topictree check` and follow the Release's remaining upgrade steps.

## Leaving a machine

`topictree deinit` takes a store off the machine; on a machine with several stores, `--store <name>` names which. Claude Code asks the user each time it runs (its ask entry).

1. It refuses, changing nothing, while the store folder holds what deleting it would lose: commits not pushed, proposals waiting, commits set aside by `resolve`, an interrupted write or sync, uncommitted changes in the store folder, a branch with commits on no branch of the remote (a pull-request branch not pushed yet among them), or a worktree with uncommitted changes or commits on no branch of the remote. `topictree status` and `topictree worktree list` show them: push, confirm or discard, redo and drop, or check in each first. A pull-request branch that waits for the user's merge is on the remote already and holds nothing back.
2. It takes the store out of TopicTree's config file (with the `primary` line, when it was the primary store) and removes its short command, its skill `skills/topictree-<name>/`, its extra skills, and its permission entries in Claude Code's `settings.json`: the `Read`, `Edit` and deny entries of its paths and its short command's entries, the file backed up first. The last store's `deinit` also removes the shared entries (`Bash(topictree *)`, the command prompts, the ask rules for the local `commands.yaml`, TopicTree's config file and `chat.yaml`, and the deny rule for the `proposals` folder), the shared skill `skills/topictree/` and `tt`. A later `setup claude` adds the permissions again. Run setup after moving from several stores to one to install the remaining store's policy and extra skills under their single-store names.
3. It deletes no folder, and prints what is left for the user: delete the store folder, its worktrees folder `<store folder>.worktrees/` and its key folder `<store folder>.key/`; on GitHub, remove the store folder's deploy key from the repository's settings. A pull request waiting for the user's merge survives, and the user merges or closes it on the host (`topictree pr drop topictree/<id>` only forgets the branch in the store folder).

A store folder deleted by hand first is taken out of the config file and Claude Code's settings by `deinit` all the same. A store folder moved earlier leaves `allow` entries for `Read` and `Edit` of its old path: the user removes those from `settings.json` (an assistant does not edit that file), or copies back a backup `settings.json.topictree-backup-<date>-<time>`, which holds the file as it was then, so copying it back drops every later change, TopicTree's or not.

## Running cost

- **Session start (Claude Code, after `topictree setup claude`):** Claude Code lists the installed descriptions. It loads `SKILL.md` when the skill is used and reads the linked policy or reference files when their situations arise.
- **A reading command:** reads the store folder; no network, unless the last fetch is more than a minute old (then one fetch).
- **A writing command:** one fetch, one commit and one push. It reads the store before and after its change, and the pre-commit hook and the check before the push read it again; that reading grows with the number of records, while the refusal scan covers only text not scanned before.
- No model calls, no background process, nothing running between calls.
- Measured on one Linux machine (a container with 10 cores), a remote on the same disk (the network not counted): a read (`now`, `find`, `check`) about 35 ms with a few dozen records, 0.25 s with 2,000 and 1.1 s with 10,000; a write about 0.2 s, 0.4 s and 1.1 s.

## What TopicTree guarantees

- It changes nothing in a repository that `topictree init` has not set up.
- A write is checked before anything is written, and a refusal leaves nothing behind.
- Records are add-only (unless the store sets its records folder `write: edit`): one is changed only by a repair the user confirms, and removed only when it is marked as a test. A task write that would change nothing writes nothing.
- Ids and times are taken in the store's time zone, under the store folder's lock; an id that a record or a page holds is never given again.
- A lock per store folder that the operating system releases when the process ends, so it is never left behind and never taken from a live holder.
- A call killed midway is finished or undone by the next write, from a journal that names the write in progress.
- Every commit says, readable from `git log` alone, what was done and to what, as the data repository's README, "Commit messages", describes (unless the store sets `trailers: false`).
- TopicTree's store writes work only on the store folder's configured branch and its own branches. TopicTree never rewrites a pushed commit, never forces a push, and stops when the remote branch has been rewritten.
- No downgrade: a call from an older version (a session that started before an update) leaves a newer version's program in the store folder alone.
- It refuses a store in a newer format than it understands, and one whose settings do not say `format: 3` ("Setting up a machine" lists what still runs).

Known limits:

- Telling the user's commits from an assistant's rests on the author's e-mail and on the environment variables for agent shells, jobs, and inherited command provenance; it is not a security boundary. `git commit --no-verify` and `git push --no-verify` skip the hooks, and git runs no commit hook for a fast-forward merge, a cherry-pick, a rebase or a revert; before the push such a commit is judged by its author's e-mail alone, so on a machine whose git identity is the user's it passes as the user's. (TopicTree's worktree commits in an assistant's run carry the assistant's identity, so they are not among these.) An assistant therefore runs no plain git in the store folder that changes it; the skill says so.
- A confirmation is recognized when the commit is made: a commit that skipped the hooks is not caught as unconfirmed before the push.
- TopicTree's own push names the range it checked in `TOPICTREE_PUSH_CHECKED`; a push that sets that variable to its exact range is not checked again by the hook, as with `--no-verify`. The scan results in `.git/topictree/scan-cache` can be changed by whoever can write the store folder's git folder, as can the program copy the hooks run from there. `setup claude` denies Claude Code's editing tools that folder (and the `.git` of each worktree); subprocesses and other assistants are outside that rule.
- Claude Code's ask entry for `topictree confirm` matches a call written out as `topictree confirm …`; a call written another way (the program by its path, the word in a variable, a script file) is not matched. `confirm` still refuses a text that is not the change's; the user's attention is what remains.
- A value after a password label passes when a word follows it ("password: … for the card"), since such a line reads as prose, and a value without a digit passes; the patterns know the common key and token forms, not every service's.
- The variables whose names start with `TT_` (`TT_TEST_NOW` and the like) are the test suites' switches, and what the program sets for its own child processes; they change the clock, the store folder and other limits of a call, and are not for use.
- GitHub's SSH host keys are built in; if GitHub changes them, pushes with the store folder's key fail with a host key error until TopicTree is updated.
- The phone, ID and address patterns follow few countries' formats; the patterns let ambiguous shapes pass (a bare number counts as a phone or ID number only next to a word that says so), so what stays out of a store is still a matter of judgement.
- In a time zone with daylight saving, records written in the repeated hour may be ordered wrongly.
- `topictree pr` on GitLab follows glab's documented options; a glab-compatible command is the user's to test.
