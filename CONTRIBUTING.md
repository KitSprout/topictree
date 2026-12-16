# Contributing to TopicTree

**English** | [繁體中文](CONTRIBUTING.zh-TW.md)

How to propose a change to the `topictree` program and its documents, and what a pull request must hold before it is merged. How the repository is laid out, built, tested and released is in [docs/development.md](docs/development.md); this file refers to it rather than repeating it.

## Before you start

- **One change per pull request.** A fix, a feature or a document change, each on a branch of its own, with a pull request into `main`. A larger feature may gather several pull requests on an integration branch (`feat/<name>`) that goes into `main` once it is complete and reviewed. The owner reviews and merges; a merge releases nothing.
- **Open an issue first** for a new command, option, settings key or change of behaviour, so the form can be agreed before the code. A bug report names `topictree version`, the operating system, the command run, what it printed and what was expected, and the smallest store that shows it (made-up content only, see [Privacy and security](#privacy-and-security)).
- **General, not one store's need.** A feature is judged by whether stores in general need it. When one store's need can be met by its own settings, files or skill, that is the way.
- **One way to say a thing.** A new option does not add a second spelling of something that already has one; a refusal names the form that works.

## Making the change

1. **A case first.** Write the case that shows the change (`tests/cases/<name>/`, format in the header of `tests/cases.sh`; a scenario case when one command cannot show it) or the unit test, and see it fail on the current code. Name a case by what it shows, in plain words (`setup-claude-keeps-local-skill-files`).
2. **Change the code** in `go/`. Keep the change to what it needs: no refactor or new package it does not require.
3. **Build** the binaries the tests run (`sh go/build.sh bin`). The case runner reports a stale source checksum as a test failure and continues.
4. **Update what the change reaches**, in the same pull request (below).
5. **Run the checks** (below) and say in the pull request which ones you ran.

### What else a change touches

Use the table in [What a change updates](docs/development.md#what-a-change-updates) for all updates that belong in the same pull request, including the search for old forms when the CLI changes.

### Documents

- **English is correct; the Traditional Chinese file follows it.** `README`, `docs/guide`, `docs/how-to`, `docs/development`, `template/README` and this file each have a `.zh-TW.md` beside them. A change to one is made to the other in the same pull request, at the same place, with the same commands, options and paths. If you cannot write Chinese, change the English file and say so in the pull request; the owner completes the translation before merging.
- **Published documents describe the current state.** No "new in", no history, no plans. The README names no version.
- **Names.** "TopicTree" is the product, `topictree` the command; commands, options, keys and paths stay in code format, untranslated.
- `TestHelpComplete` checks the help table for command entries and explained options found by a limited source scan, with exceptions. `TestDocsNameKnownCommands` checks the first `topictree` command word in code spans and blocks and selected retired forms in prose too. It scans root READMEs and Markdown files in `docs/`, `template/`, `template/docs/`, `go/assistant/core/` and `go/assistant/templates/`. Review subcommands and options yourself, including examples in both contributor guides and the PR template.

### Commits and the pull request

- Commit messages and pull request texts describe the behaviour in plain English: what changes, and why, for someone who reads only the repository. No references to private notes, internal discussion numbers, review codes, people's or machines' names.
- The pull request lists the checks run, their results, the documents updated and any Release-note instructions from the update table. For removed or replaced Claude permissions, include the exact cleanup steps and the upgrade test result with the old entries present.
- Do not change the version in `go/main.go` in a feature pull request; the release pull request does (see [Releasing](docs/development.md#releasing)).
- **AI-assisted work.** When an AI assistant wrote or substantially shaped the change, the pull request description ends with one line, `🤖 Written by an AI assistant (<tool>).` or `🤖 Written with an AI assistant (<tool>).`. A person who opens the pull request has read and run what it contains, and answers for it.

## Checks before a pull request

GitHub Actions runs vet, race-enabled unit tests, the same again with the `upgradetest` tag (the upgrade tests' hooks), the case runner's self-checks and all eight case shards on Ubuntu for pull requests to `main` or to an integration branch (`feat/<name>`) and pushes to `main`, and on Windows vet and every unit test (tests of POSIX-only behaviour skip there). Failed case shards attach their run folders to the workflow run. govulncheck checks the Go module and the standard library on the same events, every Monday and on demand. The macOS suites run only after a merge to `main` and on demand.

Run from the repository's root, after `sh go/build.sh bin`:

| Check | Command |
|---|---|
| vet and unit tests | `(cd go && go vet ./... && go test -race ./...)` |
| the upgrade tests, when a change touches `go/upgrade*.go` or `go/internal/upgrade` | `(cd go && go vet -tags upgradetest ./... && go test -race -tags upgradetest ./...)` |
| surface listing current | `(cd go && go test -run TestSurface .)` (after updating it as above) |
| cases (requires Python 3 for the product page build) | `sh tests/cases.sh -j 4` (all cases, or run affected cases by name while working) |
| the case runner, when `tests/cases.sh` or `tests/scenario-lib.sh` changes | `sh tests/cases-selftest.sh`, also with `TSH=dash` and `TSH="bash --posix"` |
| product page, when it changes | `python3 -B -m unittest discover -s site`, then build it (`site/README.md`) and open both pages |
| another shell, when shell scripts change | `TSH=dash sh tests/cases.sh` for the launcher and the installer (`tt71-install-sh`) |
| every Linux shell, when shell scripts change (needs docker) | `sh tests/matrix.sh` (unit tests once; under each of dash, bash, `bash --posix` and busybox sh, the cases run the launcher and installer and the case runner's self-checks run the runner and the launcher) |
| no stray whitespace | `git diff --check origin/main...` |

Run a changed harness directly under the alternate shell (`dash tests/cases.sh`) and invoke changed case helpers directly under it with their usual arguments. `TSH` selects the shell for the launcher and installer. The case harness invokes its helpers and parallel runners with `sh`.

When a change is meant to alter what many cases print, `UPDATE=1 sh tests/cases.sh [<case>…]` writes the new output into their expected files, refusing a changed exit code, a failing `after` script, a real path or output that differs from run to run; for a scenario case it adds ids to `scenario.out` and never removes one (details in `docs/development.md`). Run it on a clean tree and never to silence a failure you have not explained. Review the diff with `git diff -U0 tests/cases | grep '^[-+][^-+]' | sort | uniq -c | sort -rn`, which groups identical changed lines so the odd ones stand out, and let CI confirm.

The full case suite takes a while. Run the affected cases while working and the whole suite once before the pull request. The owner also runs `sh tests/matrix.sh` before a release.

## Privacy and security

This repository is public. Before each push, review every commit it would publish, including its patch, full message, and author and committer names and email addresses.

- **No personal data**: names, e-mail addresses (tests use `example.com` or `.invalid`), phone numbers, addresses.
- **No secrets**: keys, tokens, passwords, even revoked ones.
- **No private details**: host names, machine identifiers, home-folder paths (`/Users/<name>`, `/home/<name>`), the content of a real store.
- **Test stores are made up.** Do not copy a real store's records, pages or lists into a case, not even shortened; write invented content that shows the same thing.

For a branch based on `origin/main`, use the following after refreshing the remote refs. Adjust the range for what each pushed ref would publish.

```
git fetch origin
git log --format=fuller --no-mailmap --patch --diff-merges=separate --root origin/main..HEAD
```

A security problem in TopicTree itself (a way to bypass a refusal, a leak, a permission it grants too widely) is reported to the owner privately, not in a public issue; [SECURITY.md](SECURITY.md) says how.
