# TopicTree store

**English** | [繁體中文](README.zh-TW.md)

This repository is a [TopicTree](https://github.com/KitSprout/topictree) store: decisions, notes, tasks and topic pages in plain Markdown, shared by every machine that keeps a copy of it.

This page belongs to the store's owner: say here what the store holds and what a reader should know, in any language, and delete the translation if you do not need it. A newer TopicTree does not replace this page. Keep the last two sections, as TopicTree's messages name them.

## What is where

| Look for | In |
|---|---|
| how a topic stands now | `pages/` |
| what is left to do | `tasks/` |
| what was decided and noted, by day | `records/` |
| the values topics and fields may take | `lists/` |
| the store's settings | `topictree.yaml` |

## Format

[docs/topictree-format.md](docs/topictree-format.md) describes the files, and how to read and write them without TopicTree. TopicTree's messages name the three sections below; each stands there in full.

### Writing by hand

[docs/topictree-format.md, "Writing by hand"](docs/topictree-format.md#writing-by-hand): records, pages, topics and corrections, and what to check before a commit.

### Commit messages

[docs/topictree-format.md, "Commit messages"](docs/topictree-format.md#commit-messages): the form of each kind of commit.

### Where a machine's TopicTree folder goes

[docs/topictree-format.md, "Where a machine's TopicTree folder goes"](docs/topictree-format.md#where-a-machines-topictree-folder-goes): beside the folders where sessions start, never inside one.

## Procedures

[docs/procedures.md](docs/procedures.md) has the steps for removing a leak from history, repairing a checkout with CRLF line endings, resetting a store folder after a branch rewrite, cutting a machine off, and removing test records.
