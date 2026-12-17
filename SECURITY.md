# Security policy

## Supported versions

Security fixes go into the latest release only. Update with `topictree upgrade` (from 0.14.0 on), with the install command in the [README](README.md#install) for an older version, or download the latest release from the [Releases](https://github.com/KitSprout/topictree/releases/latest) page.

`topictree upgrade` and the installer check each download against the release's `SHA256SUMS`. That checks integrity, not authenticity: the release files are not signed.

## Reporting a vulnerability

Please report a vulnerability privately through GitHub: on this repository's **Security** tab, choose **Report a vulnerability**. Do not open a public issue, pull request or discussion for it.

Include what you found, the TopicTree version (`topictree version`), the operating system, and the steps that show it. You will get an answer in the private report. TopicTree is maintained by one person, and reports are handled on a best-effort basis. A fixed vulnerability may be published as a security advisory; say in the report whether you want to be credited.

## Scope

TopicTree runs on your own machine against your own Git repositories. Its write checks and Claude Code permission entries help an assistant follow a store's rules; they are not a security boundary against a program or person that can already run commands as you (see "Known limits" under [What TopicTree guarantees](docs/guide.md#what-topictree-guarantees) in the guide). Reports about the program itself, its installer (`install.sh`), `topictree upgrade` and its release files are in scope.
