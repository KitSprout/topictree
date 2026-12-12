# Developing TopicTree

**English** | [繁體中文](development.zh-TW.md)

How the program repository is laid out, built, tested and released, and what a change must update beside its code. Installing and using `topictree` is in the [README](../README.md); how to propose a change, the checks before a pull request and the privacy check before a push are in [CONTRIBUTING.md](../CONTRIBUTING.md).

## Layout

- `go/`: the Go source, the refusal patterns (`patterns.txt`, compiled in), the texts for assistants (`assistant/`, compiled in), the vendored modules (`vendor/`, part of the source), the program's own internal packages (`internal/`: `filelock`, `atomicfile`, `userconf`, `gitrun`), the unit tests and `build.sh`.
  - `assistant/core/`: the skill's mechanics (`SKILL.md`, `folder.md`, `stops.md`), its description's triggers (`description.md`, first line) and the rules every store shares (`rules.md`, its `- ` lines; `topictree settings` prints them and `setup claude` lists them in the skill's body).
  - `assistant/templates/`: the policy templates (`decisions.md`, `notes-tasks.md`, `topics.md`, `topic-pages.md`), each opening with its `when:` line, and `description.md`, the policy triggers of the skill's description, used for a store without its own `description.md`. A store may copy a template into its own `skills/` folder (`topictree skill copy`); `topictree setup claude` assembles the core, the store's policy files and its own files into the skills it installs.
- `tests/`: the tests' launcher (`bin/topictree`, which runs the binary for the machine from the repository's `bin/`), the scripted suite (`test.sh`, which also tests `install.sh` and builds the product page), the cases (`cases.sh`, with one folder per case under `cases/` and the example stores they share under `stores/`), the pattern samples the suite shares with the unit tests, and the skill triggering evaluation (`skill-eval/`, run by hand, not in CI).
- `template/`: the starting files of a data repository, the master copy: `.gitattributes`, `README.md` (the format, and how to read and write a store by hand) and the maintenance procedures linked from the Procedures section of the store's README. A data repository keeps a copy so that it stays readable without TopicTree; after a release that changes `template/`, a pull request there brings the copy up to date. A store's `topictree.yaml` is written by `topictree init`.
- `.github/workflows/release.yml`: when a Release is published, builds the five binaries from its tag and attaches them and their `SHA256SUMS` to it.
- `.github/workflows/pages.yml` builds the English and Traditional Chinese product pages from the released tag's `site/` and publishes them with the tag's `install.sh` on GitHub Pages.
- `.github/workflows/ci.yml` runs the unit tests, scripted suite and case shards on Ubuntu, and a Windows job, for pull requests to `main` or to an integration branch (`feat/<name>`) and pushes to `main`.
- `.github/pull_request_template.md`: the checklist a new pull request starts from.
- `install.sh`: the one-command install of the `topictree` command from a Release, or from a local folder holding a Release's files (`--from <folder>`; the README, "Install"). Pages serves it; the repository's Pages source is "GitHub Actions" (Settings, Pages).
- `site/` holds the English and Traditional Chinese content for the static product pages, their shared template, assets and fonts, the Python build script and its tests (`test_build.py`). See [the site README](../site/README.md).
- `docs/`: the guide for people who use TopicTree (`guide.md`) and this file.
- `CONTRIBUTING.md`: how to propose a change.
- Translations: `README.zh-TW.md` beside the root `README.md`, `CONTRIBUTING.zh-TW.md` beside `CONTRIBUTING.md`, `guide.zh-TW.md` beside `guide.md`, and `development.zh-TW.md` beside this file.

## Branches

- `main`: the released line. A merge into `main` releases nothing.
- Every other change goes on a branch of its own with a pull request into `main`, which the owner merges. A larger change may gather several pull requests on an integration branch (`feat/<name>`), which goes into `main` once it is complete and reviewed.
- A pull request's branch is deleted automatically when the request is merged.

## What a change updates

A pull request holds its code, its tests and everything below that the change reaches; none of it is left for later.

| When the change touches… | It also updates |
|---|---|
| any behaviour | a case (`tests/cases/<name>/`) or a unit test that fails before the change and passes after it |
| a command, option or message | Update affected help in `go/help.go` and case output. For CLI changes, search both guides, both root READMEs, `template/`, `go/assistant/`, both contributor guides and `.github/pull_request_template.md` for old forms, and update `TestHelpForms` where it pins a changed form. |
| source files or the program surface | Register new production Go files, top-level or under `go/internal/`, in `formatTwoFiles` in `go/surface_test.go`. Regenerate `go/testdata/surface.txt` and review the diff for changes to captured text, imports, settings keys or defaults, or problem metadata. |
| a problem code | Update `go/problems.go` and the applicable tests for settings (`TestSettingsProblems`), lists (`TestListProblems`), pages (`TestPageProblems`) or records (`TestRecordProblems` and `TestRepairRouteSentences` where relevant). Refresh the surface listing when codes, wording or write-blocking behaviour change. |
| the refusal patterns (`go/patterns.txt`) | Add refused and nearby accepted examples to `tests/patterns-samples.txt` (`TestPatternSamples`, `TestScanSpans` and `tests/test.sh`). When renaming a label, decide how to handle existing `refuse.allow` settings and decision `allow` values, test both with old values, and document any migration in `template/README.md` and the Release notes. |
| what a user sees or does | Update `docs/guide.md` and `docs/guide.zh-TW.md`, plus `README.md` and `README.zh-TW.md` when installation or first use changes. |
| store settings, defaults or file formats | Update the store reference in `template/README.md`. |
| alerts or recovery procedures | Update `template/docs/procedures.md` as applicable and check the references in `go/copy.go`, `go/assistant/core/` and both user guides. |
| the skill (`go/assistant/`) | When adding or renaming a shipped file, update the applicable list (`templates` or `addCore` in `go/skills.go`), installed links and fixtures. Keep each file within the `tests/test.sh` budget and each policy template's `when:` line. Check that the assembled `description` and `when_to_use` together fit 1,024 characters, counting `<` and `>` as `&lt;` and `&gt;`, and note template changes for the Release notes. After a change to a description's triggers, run the skill triggering evaluation (Testing). |
| Claude permission entries | `topictree setup claude` adds missing entries and preserves existing ones. For additions, tell users to run it. For removals or replacements, name the exact `settings.json` lists and entries to clean up in the Release notes and test the upgrade steps with the old entries present. |
| `template/` | Note changes for the Release notes and open a pull request to update each data repository's copy after release. |
| `install.sh` | Update the install tests in `tests/test.sh` and run them with `TSH=dash`. Update the Install section in both root READMEs as needed. |
| the product page (`site/`) or the program's output | Update `site/content.json` and `site/content.zh-TW.json` together for page changes. Check that every sentence still holds for the program, then build the page and open both languages (`site/README.md`). |
| how the repository is built, tested or released | Update `docs/development.md` and `docs/development.zh-TW.md`, plus `CONTRIBUTING.md` and `CONTRIBUTING.zh-TW.md` when the checks change. |
| the Go build image or minimum Go version | Update the image tag under Building and in `.github/workflows/release.yml` when changing the image. If raising the minimum, update the `go` directive in `go/go.mod` and check that the build image meets it. |
| Go dependencies | Run `(cd go && go mod tidy && go mod vendor)` after changing requirements, and keep `go/go.mod`, `go/go.sum` and `go/vendor/` in sync for the vendored build. |
| release targets or asset names | Update `go/build.sh`, `install.sh`, `tests/bin/topictree`, the binary count and install checks in `tests/test.sh`, `.github/workflows/release.yml` and both root README asset tables as applicable. |

The version in `go/main.go` changes only in the release pull request (Releasing).

## Building

Tests run binaries from the git-ignored `bin/` folder. Both shell suites compare `topictree version --source` with `go/build.sh --sum` and count a mismatch as a test failure while continuing. In path order, the checksum hashes paths relative to `go/` and file contents for `go/go.mod`, `go/go.sum`, `go/patterns.txt`, top-level non-test `go/*.go` files, non-test `.go` files under `go/internal/` and every regular file under `go/assistant/` and `go/vendor/`. Rebuild after changes to these inputs, and after changes to the build recipe (`go/build.sh`) or toolchain, which the checksum does not cover. With Go installed, build all targets from the repository root.

```
sh go/build.sh bin
```

To build in the official Go image, mount the source read-only and write the binaries locally.

```
docker run --rm -v "$PWD/go":/src:ro golang:1.27.5 sh /src/build.sh --tar > /tmp/topictree-bin.tar
mkdir -p bin && tar -xf /tmp/topictree-bin.tar -C bin
```

The release workflow uses this image to build from the tag. To reproduce its binaries, match the source, Go toolchain, build environment and flags, including inherited settings such as `GOFLAGS`.

## Testing

CI uses Go 1.27.5 and runs `go vet ./...` and `go test -race -timeout 30m ./...` from `go/`. It runs them again with `-tags upgradetest`, which builds in the upgrade tests' hooks (a fake release host, another program file to replace, a failing swap) and the end-to-end upgrade tests; release builds never use the tag. The unit job also builds 0.13.0 from its tag and runs the rollback test against it (`TT_TEST_013_BINARY`). The Windows and macOS jobs run only the upgrade tests with the tag (`-run 'Upgrade|E2E|Swap|Stage|Finish|Rollback|Downgrade|UnderTag|RefreshBinaryAt'`), not the whole suite twice. The shell jobs build their binaries before running with Ubuntu's `/bin/sh`. CI sorts case names in the C locale and assigns each case to one of eight shards by its zero-based index modulo eight. A failing shard uploads its run folder, which holds logs and any failed cases. The Windows job runs `go vet ./...` and `go test -count=1 -timeout 30m ./...`, so every unit test runs there; tests that check POSIX-only behaviour (mode bits, the POSIX `build.sh`, names git for Windows refuses) skip with a reason, and symlink fixtures skip when the runner cannot create links. The shell suites run only on Unix. Ctrl-C while `chat` runs on Windows is not covered by CI.

The macOS workflow (`macos.yml`) runs the unit tests and the scripted suite in one job and the cases in four shards (the same rule, modulo four) on pushes to `main` and on demand (Actions, macOS, Run workflow), not on pull requests: the suites take far longer on macOS (see below). Before a release, check that its last run on `main` passed, and run it by hand if that run failed or was cancelled. The govulncheck workflow checks the Go module and the standard library of CI's Go version against the Go vulnerability database on pull requests, pushes to `main`, every Monday and on demand.

- In `go/`, run `go vet ./...` and `go test -race ./...`. Run both again with `-tags upgradetest` after a change to `upgrade` or its package. `TT_TEST_013_BINARY=<a 0.13.x program> go test -tags upgradetest -run Real013 .` also rolls back to a real 0.13 release (build one from its tag with `go/build.sh`); without the variable that test is skipped. Tests comparing fast paths with whole-store results sample stores, variants and random steps. `TT_FULL_TESTS=1 go test -timeout 60m .` runs every store, variant and step, which takes several minutes.
- `TestHelpComplete` checks the help table for command entries and explained options found by a limited source scan, with exceptions. `TestDocsNameKnownCommands` checks the first `topictree` command word in code spans and blocks and selected retired forms in prose too. It scans root READMEs and Markdown files in `docs/`, `template/`, `template/docs/`, `go/assistant/core/` and `go/assistant/templates/`. Review subcommands and options yourself, including examples in both contributor guides and the PR template.
- `go/testdata/surface.txt` captures help, settings keys and defaults, problem metadata, string literals and imports from `formatTwoFiles`, and only `case` and equality or inequality comparison strings from earlier files. Regenerate it from the root with `(cd go && TT_UPDATE_SURFACE=1 go test -run TestSurface .)` and review the diff.
- Run the scripted suite with `sh tests/test.sh` and cases with `sh tests/cases.sh [-j <n>] [<case>…]`. The header of `tests/cases.sh` describes the example stores, commands and expected outputs. `TSH="bash --posix"` or `TSH=dash` changes the shell for the launcher and installer. Run a changed harness or case helper directly under the alternate shell, since the case harness invokes helpers and parallel runners with `sh`.
- `sh tests/matrix.sh [-j <n>] [-o <log folder>] [<entry>…]` runs the whole matrix in docker, on any machine with docker: the unit tests (`unit`: `go vet`, also for Windows, and `go test -race`) and the scripted suite and the cases with dash, bash, `bash --posix` and busybox sh (`dash`, `bash`, `bash-posix`, `busybox`; in the bash entries, `TSH` runs the launcher and installer with bash and the harness runs with dash), every entry in containers of its own at once, as the user who owns the files. It tests the working tree as a commit would hold it (tracked files as they are now, and untracked files unless ignored). For the shell entries it builds the binaries in the Go image of the version CI uses (`GO_IMAGE` overrides it), for `busybox` it builds the busybox image from `tests/busybox.Dockerfile`, and it writes each suite's log, a `summary.txt` and each failed shell suite's run folder (`<entry>-<test|cases>-run.tar`) to `bin/matrix/<time>-<process id>/` (or `-o`). `-j` sets the case runners per shell (default: docker's CPUs shared out among the shells). On a 10-core machine the whole matrix takes about 50 minutes (the unit tests 10, the scripted suites 12, the cases 49).
- On macOS the suites run several times slower than on Linux. Each store a case sets up holds its own copy of the binary, and macOS checks every new executable on its first run, one at a time (about 0.7 s each on an Apple M4), so more case runners help little. When `/usr/bin/git` (a shim that looks up the developer tools on every call) is the git on `PATH`, the suites put the selected developer tools' own folder just before `/usr/bin` (`tests/fast-git.sh`), which makes a case run about a quarter faster.
- The checkout cases exercise `core.autocrlf=true` with a local Git remote. The clean-checkout case runs the printed [repair commands](../template/docs/procedures.md#repairing-a-checkout-with-crlf-line-endings) and verifies LF working files, a clean Git status and no remaining `topictree check` problems. The Windows cross-build verifies compilation. Verifying checkout behavior on Windows requires running the cases with Git for Windows.
- `sh tests/skill-eval/run.sh <binary> [runs]` sets up the skill with the given TopicTree binary and checks whether fresh Claude Code sessions load the assembled skill for requests that should load it and leave it for near misses ([its README](../tests/skill-eval/README.md)). It needs a logged-in `claude` and `jq` and costs model usage, so it is not part of CI; run it after a change to the skill's description and before a release.
- When investigating what a call did (where it spends its time, which git run failed, why it ended as it did), run it once with `TOPICTREE_DEBUG=1`, or `TOPICTREE_DEBUG=<absolute file>` to keep its lines apart, and read the file: its `start`, `env`, `git`, `phase` and `end` lines, with those of the hooks, batch writes and nested calls it started under their own pids ([the guide](guide.md#usage-log-and-debug-log)). In a test, a machine of the test's own (`newUsageMachine`) runs the test binary as topictree, so a call and every child it starts write to the file the test reads. The file holds paths, page names, messages and variable values: never attach it to an issue or a pull request as it is.
- Before a release, the owner runs `sh tests/matrix.sh`: the unit tests, the cases and the scripted suite on Linux, under bash, `bash --posix`, dash and busybox sh.

## Releasing

1. Set the new version in `go/main.go` on a release branch and search fixtures with `grep -rFn '<old version>' tests/cases`. Update expectations that use the running binary's version, including template markers and rebase output, and preserve historical fixture versions. Regenerate and review `go/testdata/surface.txt`, rebuild, and run the tests before the owner merges the pull request into `main`.

   In the release pull request, update both language versions of the product page to reflect what this Release adds or changes, and describe only what it ships.
2. The owner publishes a GitHub Release from `main` with a tag of `v` plus the version in `go/main.go`. Its notes tell users to remove obsolete permission entries as specified in the update table and rerun `topictree setup claude` for additions or replacements, review changes to templates they copied with `topictree skill diff <template>`, and update their copy of `template/` when it changes. Setup reports template changes against a known saved base and keeps copied policy in force until the store owner reviews and edits it.
3. The workflow checks the tag, builds five binaries and checks their embedded source checksums. A failure at this stage stops before upload. `gh release upload --clobber` deletes replaced assets before uploading and has no rollback, so a failed upload can leave assets missing or mismatched. Before directing users to the release, the owner downloads the assets into an empty folder, checks that all five expected binaries are present and listed in `SHA256SUMS`, and runs `sha256sum -c SHA256SUMS` there. If verification fails, the owner reruns the asset workflow for the same tag to replace the entire set, then downloads and verifies it again.
4. The Pages workflow checks out the release tag and builds its `site/` with Python 3. It publishes English at `index.html` and Traditional Chinese at `zh-TW/index.html` with shared assets, and serves the tag's installer at `https://kitsprout.github.io/topictree/install.sh`. After installing the binary from the release assets, `install.sh` attempts a skills-only refresh with `topictree setup claude --skills`, which requires a store and an existing Claude Code config folder. If refresh fails, the installer reports it, keeps the binary and exits successfully. Setup can leave protected skills, including those from newer versions, in place. If refresh fails, resolve the reported problem and retry `topictree setup claude --skills`. After other upgrade methods, check `topictree status` for skill differences and run the same command to refresh the skills.

## Conventions

- **Translations.** The root `README.md`, `CONTRIBUTING.md`, `docs/guide.md` and this file each have a Traditional Chinese translation beside them (`.zh-TW.md`); where they differ, the English one is correct. A change to one is made to the other in the same pull request.
- **Published documents** describe the current state only, with no history or plans; the README names no version. "TopicTree" is the product, `topictree` the command.
- **Before each push:** the privacy check in [CONTRIBUTING.md](../CONTRIBUTING.md#privacy-and-security). The refusal patterns guard a store's data, not this repository.
