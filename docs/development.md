# Developing TopicTree

**English** | [繁體中文](development.zh-TW.md)

How the program repository is laid out, built, tested and released. Installing and using `topictree` is in the [README](../README.md).

## Layout

- `go/`: the Go source, the refusal patterns (`patterns.txt`, compiled in), the texts for assistants (`assistant/`, compiled in: the rules every store shares, `rules.md`, and the Claude Code skill that `topictree setup claude` writes, `SKILL.md` with its reference files), the vendored modules (`vendor/`, part of the source), the unit tests and `build.sh`.
- `tests/`: the tests' launcher (`bin/topictree`, which runs the binary for the machine from the repository's `bin/`), the scripted suite (`test.sh`), the cases (`cases.sh`, with one folder per case under `cases/` and the example stores they share under `stores/`) and the pattern samples the suite shares with the unit tests.
- `template/`: the starting files of a data repository, the master copy: `.gitattributes`, `README.md` (the format, and how to read and write a store by hand) and the maintenance procedures linked from the Procedures section of the store's README. A data repository keeps a copy so that it stays readable without TopicTree; after a release that changes `template/`, a pull request there brings the copy up to date. A store's `topictree.yaml` is written by `topictree init`.
- `.github/workflows/release.yml`: when a Release is published, builds the five binaries from its tag and attaches them and their `SHA256SUMS` to it.
- `.github/workflows/pages.yml`: when a Release is published, puts its `install.sh` on GitHub Pages, at `https://kitsprout.github.io/topictree/install.sh`.
- `install.sh`: the one-command install of the `topictree` command from a Release (the README, "Install"). Pages serves it; the repository's Pages source is "GitHub Actions" (Settings, Pages).
- `docs/`: the guide for people who use TopicTree (`guide.md` and `guide.zh-TW.md`) and this file.
- `README.zh-TW.md` beside the root `README.md`, `guide.zh-TW.md` beside `guide.md`, and `development.zh-TW.md` beside this file: their Traditional Chinese translations.

## Branches

- `main`: the released line. A merge into `main` releases nothing.
- Every other change goes on a branch of its own with a pull request into `main`, which the owner merges. A larger change may gather several pull requests on an integration branch (`feat/<name>`), which goes into `main` once it is complete and reviewed.
- A pull request's branch is deleted automatically when the request is merged.

## Building

The binaries are not committed. The tests run the ones in the repository's `bin/` folder (ignored by git), which must match the source in `go/`; both suites check it first (`topictree version --source` against `go/build.sh --sum`). After changing the source in `go/` (anything but the `_test.go` files and `testdata/`, which the checksum leaves out), build all of them, with Go installed:

```
sh go/build.sh bin
```

or in the official Go image, with the source mounted read-only and the binaries written by the host:

```
docker run --rm -v "$PWD/go":/src:ro golang:1.27.3 sh /src/build.sh --tar > /tmp/topictree-bin.tar
mkdir -p bin && tar -xf /tmp/topictree-bin.tar -C bin
```

The release workflow builds the Release's binaries the same way, in the same image, from the tag; the same source and Go version give the same bytes, so use that version (the image tag above) unless the change is meant to move Go forward, and then change it in `.github/workflows/release.yml` too.

## Testing

- In `go/`: `go vet ./...` and `go test -race ./...`. The tests that hold a fast path to the whole store's answer (the scoped check, the lookups, a page read alone, the index) run on a fixed sample of the example stores, of their variants and of random steps; `TT_FULL_TESTS=1 go test -timeout 60m .` runs every store, variant and step, which takes several minutes. Among the unit tests, `TestHelpComplete` holds the help to every command and option the parsers take, and `TestDocsNameKnownCommands` holds the documents (the READMEs, `docs/`, the skill, `template/`) to commands that exist.
- The surface listing, `go/testdata/surface.txt`, names every command, option, key and message of the program, so that a new name shows in a diff; `TT_UPDATE_SURFACE=1 go test -run TestSurface .` writes it again after a change.
- The scripted suite, `sh tests/test.sh`, and the cases, `sh tests/cases.sh [<case>…]`: an example store, a command and the output it must give, as the header of `tests/cases.sh` describes. Both also run under other POSIX shells through `TSH`, such as `TSH="bash --posix"` or `TSH=dash`.


## Releasing

1. On a branch, set the new version in `go/main.go` and the expected outputs of the cases that print it (`grep -rl 'topictree <old version>' tests/cases`), rebuild the binaries and run the tests; the pull request into `main` is merged by the owner.
2. The owner publishes a GitHub Release from `main` whose tag is `v` followed by the version in `go/main.go`, such as `v1.2.3`.
3. The release workflow checks that the tag matches `go/main.go`, builds the five binaries from the tag, checks that each carries the tag's source checksum, and attaches them and their `SHA256SUMS` to the Release. When the tag differs, the build or a check fails, or the upload fails, it fails and attaches nothing.
4. The `topictree` command is installed from the Release's assets (the README, "Install"); the pages workflow puts the tag's `install.sh` on GitHub Pages. A machine set up with `topictree setup claude` gets the new skill at its first call of a newer version that uses the store folder, or at a `help add <kind>` for a task or a store's own kind, which reads the store (`version`, `help`, `help <command>`, `help add note`, `help add decision`, `scan` and `identity` do not); the skill is rewritten only when the version in `go/main.go` is higher than the one that wrote it, so every Release that changes the skill raises the version. A Release that adds permission entries says so in its notes: `setup claude` adds them.

## Conventions

- **Translations.** The root `README.md`, `docs/guide.md` and this file each have a Traditional Chinese translation beside them (`.zh-TW.md`); where they differ, the English one is correct. A change to one is made to the other in the same pull request.
- **Before each push:** no file holds personal data, keys, passwords, private host names or machine identifiers. The refusal patterns guard a store's data, not this repository.

