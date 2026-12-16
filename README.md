<div align="center">

<img alt="TopicTree" src="docs/assets/topictree-logo-light.svg#gh-light-mode-only" width="420">
<img alt="TopicTree" src="docs/assets/topictree-logo-dark.svg#gh-dark-mode-only" width="420">

<br><br>

[![Release](https://img.shields.io/github/v/release/KitSprout/topictree?label=release)](https://github.com/KitSprout/topictree/releases/latest)
[![License: MIT](https://img.shields.io/github/license/KitSprout/topictree?label=license)](LICENSE)
[![Platforms](https://img.shields.io/badge/platforms-Linux%20%7C%20macOS%20%7C%20Windows-4D8A1F)](#install)
[![Claude Code](https://img.shields.io/badge/Claude%20Code-skill-183E34)](#with-claude-code)

**English** | [繁體中文](README.zh-TW.md)

</div>

**TopicTree** is where your AI assistant keeps its records: a command-line tool that keeps decisions, notes and tasks as Markdown in a git repository of your own, shared by every machine you use.

It sorts what you decide, what is still to do and what you have learned by topic, in the shape each store sets, and checks every write before it commits it. Every machine you use, and every assistant session on it, reads and writes them through one command, `topictree`, so a decision made on one machine today is still there, with its reasons, on another next month.

<p align="center">
  🌐 <a href="https://kitsprout.github.io/topictree/">Website</a> ·
  🚀 <a href="#quick-start">Quick start</a> ·
  📦 <a href="https://github.com/KitSprout/topictree/releases/latest">Download</a> ·
  📖 <a href="docs/guide.md">Guide</a> ·
  🧭 <a href="docs/how-to.md">How-to</a> ·
  🗂️ <a href="template/README.md">Data format</a> ·
  🛠️ <a href="docs/development.md">Development</a>
</p>

## How it works

- **The store** is one git repository, the data repository, holding the notes, decisions, tasks and pages.
- **The store folder** is a machine's clone of it. `topictree init` makes it once per machine; every command afterwards works there.
- **Every write** adds or changes a file in the store folder, is checked, then committed and pushed. A read fetches first when the last fetch is more than a minute old.

## Highlights

- **Your files, your repository.** Notes, decisions, tasks and topic pages are plain Markdown in a git repository you host; git and a text editor are enough to read it ([the format](template/README.md)).
- **Every write is checked.** Before a commit, TopicTree checks it against the store's format and rules and refuses keys, tokens and passwords (and personal data, where the store turns that on); a refused write commits nothing. The store's git hooks hold hand-made commits to the same checks.
- **You confirm what matters.** A new top-level value of the topic tree, any change of a list or of the settings and, by default, a delete, rename or move wait as a proposal until you confirm it.
- **One store, many machines.** Each write is committed and pushed at once. Writes from two machines are combined without rewriting a pushed commit or forcing a push; a real conflict stops and waits, it is never guessed.
- **Organised by topic.** `topictree now <topic>` shows a topic's decisions in force, its open tasks and its page together; `find` searches and `log` gives the history.
- **Built for assistants, fine without them.** It works in any shell; `topictree setup claude` gives Claude Code a skill and the permission entries to use it.

## What it is not

- **Not an app or a service.** There is no window, server or account of its own: one program for Linux, macOS and Windows, and the git host you already use.
- **Not an AI model or agent.** It calls no model, and nothing runs between commands; the assistant you already use does the writing.
- **Not a general git client.** It works only in the folder `topictree init` set up, and changes nothing in any other repository.

## Why not CLAUDE.md, or plain Markdown in git?

- **CLAUDE.md and auto memory.** Claude Code loads CLAUDE.md into every session as instructions you write, so it is best kept short; auto memory is notes Claude writes for itself, kept on one machine. They suit how to work. TopicTree holds the record itself: each decision, note and task is a file of its own in a repository every machine shares, read by topic when a session needs it, and a decision keeps the words it rests on and what it overrides. The two work together: `topictree setup claude` adds a skill and permission entries and leaves your CLAUDE.md as it is.
- **Plain Markdown in git.** A store is exactly that, and git and an editor are enough to read and edit it. TopicTree adds a shape and one command for it: records filed by date and topic, tasks with states, fields and lists the store defines, `topictree now <topic>` for a topic's decisions in force and open tasks, and every write checked, committed and pushed, with writes from several machines combined and a real conflict stopped for you. Without it, every assistant session has to be told the format and keep to it.
- **When it is more than you need.** One machine, one project and a few notes: auto memory or a notes file in the project is enough.

## Install

Each machine needs git 2.38 or later and a POSIX shell (on Windows, Git Bash from Git for Windows).

Windows support is partial. The unit tests run on Windows in CI, and `topictree upgrade` is best effort there. The terminal layout, `chat`'s Ctrl-C, the renewal of short commands and the conditions for taking a debug-log file you name (`TOPICTREE_DEBUG=<file>`) have not been checked by hand on a Windows machine.

**One command.** It downloads the program for this system and the Release's `SHA256SUMS`, checks the file and puts it in `~/.local/bin` (`--dir <folder>` for another folder, `--version <tag>` for another Release). It needs `curl` or a `wget` that can be limited to HTTPS (GNU wget), and `sha256sum` or `shasum`; downloads start over HTTPS with TLS 1.2 or later; curl also keeps redirects on HTTPS (wget follows the server's redirects). After replacing the binary, it tries to update Claude Code's personal skills if a store and Claude Code are set up; without Claude Code it says so and skips this. To update later, run `topictree upgrade` (running the installer again also works); see [Upgrading](docs/guide.md#upgrading). [Installing without network access](docs/guide.md#installing-without-network-access)

```
curl -fsSL https://kitsprout.github.io/topictree/install.sh | sh
```

Options go after `sh -s --`, for example `… | sh -s -- --dir /usr/local/bin`; `TOPICTREE_INSTALL_DIR` also sets the folder. Run `which -a topictree` to see the installed copies on your PATH in search order.

<details>
<summary><b>By hand</b>: download the file for your system from Releases</summary>

Download the file for your system and `SHA256SUMS` from [Releases](https://github.com/KitSprout/topictree/releases):

| System | File |
|---|---|
| Linux, x86-64 | `topictree-linux-amd64` |
| Linux, ARM64 | `topictree-linux-arm64` |
| macOS, Apple silicon | `topictree-darwin-arm64` |
| macOS, Intel | `topictree-darwin-amd64` |
| Windows, x86-64 | `topictree-windows-amd64.exe` |

```
curl -fsSLO https://github.com/KitSprout/topictree/releases/latest/download/topictree-linux-amd64
curl -fsSLO https://github.com/KitSprout/topictree/releases/latest/download/SHA256SUMS
sha256sum --check --ignore-missing SHA256SUMS
install -m 755 topictree-linux-amd64 ~/.local/bin/topictree
```

On macOS, check the file with `shasum -a 256 <file>`; on Windows, with `certutil -hashfile <file> SHA256`. Name it `topictree` (`topictree.exe` on Windows) in a folder on the PATH. To update, run `topictree upgrade`, or replace the file.

</details>

## Quick start

**1. The store's repository.** Create a repository on GitHub, GitLab or any git host and commit to it the files in this repository's [`template/`](template/) folder. The store's README describes the format and links to maintenance instructions in its Procedures section. TopicTree's messages refer to that section. The one `git commit` below is yours: if `git config user.email` prints nothing on this machine, set an identity first (`git config --global user.name 'Your Name'` and `git config --global user.email you@example.com`, with your own values).

```
git clone git@github.com:you/notes.git /tmp/notes-seed
cp -R <this repository>/template/. /tmp/notes-seed/      # the store README and its translation, the linked procedures, and .gitattributes
git -C /tmp/notes-seed add -A
git -C /tmp/notes-seed commit -m 'The store format files'
git -C /tmp/notes-seed push
```

**2. The store folder on each machine.** `init` clones the repository, so the machine needs a git login that can reach it; on GitHub, `topictree setup key` can then give the store folder a deploy key of its own. Put the folder where no assistant session starts: beside your project folders, not inside one and not the home folder itself (TopicTree warns when a session's working directory overlaps it).

The clone uses `core.autocrlf=false` and `core.eol=lf` from its first checkout to preserve LF line endings. Git still honors per-path `eol` attributes.

```
# The first machine: a new store also needs --owner, the e-mail your own git commits use;
# --name gives it its name
topictree init --host laptop --remote git@github.com:you/notes.git --branch main \
  --name notes --owner you@example.com

# Every other machine: the same without --name and --owner, with its own --host
topictree init --host desktop --remote git@github.com:you/notes.git --branch main
```

Without `--dir`, a `--remote` this machine has not saved is cloned, unless a store is selected, into `~/topictree/<name>` (`%USERPROFILE%\topictree\<name>` on Windows), named by the `name:` in the store's `topictree.yaml` (folder `main` for a store without a name); without `--remote`, with a saved store's remote, or when a store is selected (`--store` or `TT_STORE_DIR`), `init` works on the selected or matching saved store; `--dir <absolute path>` puts the store folder elsewhere. A store belongs in a parent folder of its own such as `~/topictree`: TopicTree keeps two folders beside the store folder, `<store folder>.key` (its key) and `<store folder>.worktrees` (its worktrees), and a dedicated parent keeps the three together, away from your projects and from any assistant session's working directory.

A machine can hold several stores (a personal and a household one, say): each names itself with `name:` in its `topictree.yaml`, `init` saves each folder by that name, `init --primary` picks the store a command that names none works in, and `--store <name>` after the command word picks another ([the guide](docs/guide.md#several-stores-on-one-machine)).

**3. Write and read.** Text goes in on stdin. A command that can take text reads it when stdin is not a terminal, so in a script or an assistant's shell give it a heredoc or `</dev/null`.

```
# A topic is a value of the store's topic tree, whose top level is `area`.
# A new top-level value is a proposal: it exits 1, writes nothing, and prints
# the change and the `topictree confirm …` command that adds it; run that command.
echo 'The UPS and its shutdown rules.' | topictree value add area ups

topictree add note --topic ups <<'EOF'
Replaced the UPS battery; the runtime test passed.
EOF
topictree add task --title 'Check the UPS runtime again' --topic ups </dev/null

topictree now ups      # decisions in force, open tasks and the topic's page
topictree log ups      # the topic's notes and task entries
```

- **Exit codes:** 0 done and pushed; 1 refused or proposed, nothing written; 3 written here but not pushed: do not repeat it, the next write or `topictree sync` pushes it.
- **What is waiting:** `topictree status` shows what needs attention after the store heading and prints `Nothing waits:` when the store has nothing pending. `topictree now` lists every open task.
- **Decisions** carry the words they rest on: their text ends with `## Words`, `## Premises` and `## Overrides` (`topictree help add decision`).
- **Help:** `topictree help` groups the built-in commands and summarizes the selected store's user-defined commands. `topictree help <command>` shows full forms, options and examples. Use `topictree help options` for general options and environment variables. Assistants and jobs propose repository command versions that have yet to be confirmed on this machine, unless that store's section of the config file says `confirm_commands = off` (for the store folder `topictree init` set up). The [guide](docs/guide.md) covers task states, topic pages, sync and conflicts, and the checks. The [data format](template/README.md) covers every kind of record.

## With Claude Code

After `init`, run once (in a terminal, `init` offers to do it; Claude Code's config folder must exist, so start Claude Code once first):

```
topictree setup claude
```

It installs personal skills under `~/.claude/skills/` (in `CLAUDE_CONFIG_DIR` when that is set) and adds TopicTree's permission entries to Claude Code's `settings.json`, after backing up an existing file; it prints what it added and how to undo it. Run it again after adding or moving a store, when `topictree status` reports stale skills, or when the installer reports that permissions need updating. No plugin is needed. Writes made by an assistant session are marked with that session.

Among the entries is a prompt for edits to your local `commands.yaml` by Claude Code's file-editing tools. After an update that adds entries, run `topictree setup claude` again; the Release notes say when.

## Documentation

- [Guide](docs/guide.md): setting up a machine, every command, tasks, confirmations, sync, checks, and what TopicTree guarantees.
- [How-to](docs/how-to.md): short recipes for the common jobs: starting a store, adding a machine, working with an assistant, confirming a proposal, upgrading and recovering after a stop.
- [Data format](template/README.md): the store's layout, its records (decisions, notes and the rest) and how to read or write a store by hand. Each store keeps a copy (Quick start, step 1).
- [Development](docs/development.md): building, testing and releasing.
- [Contributing](CONTRIBUTING.md): how to propose a change and the checks before a pull request.
- [Security](SECURITY.md): which versions get fixes and how to report a vulnerability privately.

## License

MIT; see [LICENSE](LICENSE).
