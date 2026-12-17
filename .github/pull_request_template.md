## What and why

<!-- What changes, and why, in plain words. Link the issue if there is one. -->

## Checks run

- [ ] `sh go/build.sh bin`
- [ ] `(cd go && go vet ./... && go test -race ./...)`
- [ ] `(cd go && go vet -tags upgradetest ./... && go test -race -tags upgradetest ./...)`, as applicable: a change to `go/upgrade*.go` or `go/internal/upgrade`
- [ ] Surface listing regenerated as needed and diff reviewed (`(cd go && TT_UPDATE_SURFACE=1 go test -run TestSurface .)`)
- [ ] `sh tests/cases.sh` (all), new cases first seen failing
- [ ] Blessed expected files (`UPDATE=1`), if any, made on a clean tree and their grouped diff reviewed; `sh tests/cases-selftest.sh` if `tests/cases.sh` or `tests/scenario-lib.sh` changed
- [ ] For shell changes, `TSH=dash sh tests/cases.sh` as applicable. Run changed harnesses and helpers directly under the alternate shell too.

## Documents

- [ ] Reviewed the update table in `docs/development.md` and made the applicable updates.

## For the Release notes

- [ ] Listed any user steps, or wrote "none". For Claude permission additions, include `topictree setup claude`. For removals or replacements, include exact cleanup steps and the upgrade test result with old entries present.

## Privacy

- [ ] Reviewed the patch, full message and both identities in every commit this push would publish (see `CONTRIBUTING.md`).
