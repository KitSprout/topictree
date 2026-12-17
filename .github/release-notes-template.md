<!-- Title: TopicTree vX.Y.Z. Delete every comment, and every optional section left empty, before publishing. -->
<!-- Notice: only when the Release is amended after publication: a quote block starting with the date. -->

Released YYYY-MM-DD.

<!-- Summary, always: one to three sentences: what this release is, whether users must act (then "Read Upgrading first"), from which version the steps apply. -->

## Highlights
<!-- Only when the sections below hold more than ten items: three to five one-line pointers to them. -->

## Breaking changes
<!-- Changes to a stable interface or that need an action; each item ends with what to do. -->

## Added
<!-- New commands, options, settings keys, files and checks. -->

## Changed
<!-- Changes to existing behaviour or text output that need no action; skill changes start with "Skill:". -->

## Deprecated
<!-- What still works but will be removed, and what to use instead. -->

## Removed
<!-- What no longer exists, and what to use instead. -->

## Fixed
<!-- Bugs fixed: what went wrong before, in the user's terms. -->

## Security
<!-- Changes to what is protected, in either direction: who is affected and whether an action is needed. -->

## Upgrading
<!-- Always: what to do before, during and after the upgrade, and how to go back; "Nothing to do beyond installing." is valid. -->

### Before
<!-- Which earlier Releases' steps to read first; the checks to run; upgrade every machine that writes to the store. -->

### Steps
<!-- Numbered steps to upgrade, by `topictree upgrade` and by the installer. -->

### Claude Code and templates
<!-- Always: permission entries added, removed or none; skills changed or not; template/ changed or not. -->

### After
<!-- Numbered steps after the upgrade; a "Scripts" step links the Breaking items that concern scripts. -->

### Going back
<!-- How to return to the previous version, and the oldest version `topictree upgrade --version` reaches. -->

## Platform notes
<!-- What differs or was not verified on Windows, macOS or Linux, said plainly. -->

## Known limits
<!-- What this release does not do or guarantee; carried forward while still true; no plans. -->

## For contributors
<!-- Tests, CI, build and repository layout. -->

## Install
<!-- Always, this text unchanged but for the version. -->

The README, "Install": one command, or the file for your system from this Release checked against `SHA256SUMS`. With the GitHub CLI: `gh release download vX.Y.Z --repo KitSprout/topictree --pattern <file for this system> --pattern SHA256SUMS`.

**Full diff**: https://github.com/KitSprout/topictree/compare/vPREVIOUS...vX.Y.Z

🤖 Written by an AI assistant (Claude Code).
