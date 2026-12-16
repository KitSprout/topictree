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

**1. The store's repository.** Create a repository on GitHub, GitLab or any git host and commit to it the files in this repository's [`template/`](template/) folder (it is in a clone of this repository and in a Release's source archive; the installer does not put it on your machine): the store's README, which describes the format and links to its maintenance procedures, and `.gitattributes`. The one `git commit` below is yours: if `git config user.email` prints nothing on this machine, set an identity first (`git config --global user.name 'Your Name'` and `git config --global user.email you@example.com`, with your own values).

```
git clone git@github.com:you/notes.git /tmp/notes-seed
cp -R <this repository>/template/. /tmp/notes-seed/      # the store README and its translation, the linked procedures, and .gitattributes
git -C /tmp/notes-seed add -A
git -C /tmp/notes-seed commit -m 'The store format files'
git -C /tmp/notes-seed push
```

**2. The store folder on each machine.** `init` clones the repository, so the machine needs a git login that can push to it without a prompt (on GitHub, `topictree setup key` can give the store folder a deploy key of its own). Without `--dir`, the store folder is `~/topictree/<name>`; keep stores in that folder of their own, away from your projects, because each store's key and worktrees sit beside it.

```
# The first machine: a new store also needs --owner, the e-mail your own git commits use;
# --name gives it its name
topictree init --host laptop --remote git@github.com:you/notes.git --branch main \
  --name notes --owner you@example.com

# Every other machine: the same without --name and --owner, with its own --host
topictree init --host desktop --remote git@github.com:you/notes.git --branch main
```

If `init` ends with exit 3 and a warning that a push does not work without a prompt, fix the git login (on GitHub, run `topictree setup key` and then again as it says), then run `topictree sync`.

Other places for the folder, several stores on one machine and every option of `init`: [Setting up a machine](docs/guide.md#setting-up-a-machine) and [Several stores on one machine](docs/guide.md#several-stores-on-one-machine).

**3. Write and read.** Text goes in on stdin: in a script or an assistant's shell, give a command a heredoc or `</dev/null`.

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

A command that ends with exit 3 has written here but not pushed: do not repeat it; the next write or `topictree sync` pushes it.

`topictree status` shows what waits. `topictree help` groups the built-in commands and summarizes the selected store's user-defined commands; `topictree help <command>` shows full forms, options and examples, and `topictree help options` general options and environment variables. The [how-to](docs/how-to.md) has recipes for the next jobs. The [guide](docs/guide.md) covers exit codes, task states, topic pages, confirmations, sync and conflicts, and the checks. The [data format](template/README.md) covers every kind of record.

## With Claude Code

After `init`, run once (in a terminal, `init` offers to do it; Claude Code's config folder must exist, so start Claude Code once first):

```
topictree setup claude
```

It installs personal skills and adds TopicTree's permission entries to Claude Code's `settings.json`, after backing up an existing file, and prints how to undo it. Run it again after adding or moving a store, and when `topictree status`, the installer or the Release notes say so. More: [With Claude Code](docs/guide.md#with-claude-code).

## Documentation

- [Guide](docs/guide.md): setting up a machine, every command, tasks, confirmations, sync, checks, and what TopicTree guarantees.
- [How-to](docs/how-to.md): short recipes for the common jobs: starting a store, adding a machine, working with an assistant, confirming a proposal, upgrading and recovering after a stop.
- [Data format](template/README.md): the store's layout, its records (decisions, notes and the rest) and how to read or write a store by hand. Each store keeps a copy (Quick start, step 1).
- [Development](docs/development.md): building, testing and releasing.
- [Contributing](CONTRIBUTING.md): how to propose a change and the checks before a pull request.
- [Security](SECURITY.md): which versions get fixes and how to report a vulnerability privately.

## License

MIT; see [LICENSE](LICENSE).
