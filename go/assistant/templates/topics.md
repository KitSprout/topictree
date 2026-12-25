when: Filing something under a topic or changing the topic tree.

# Topics

- A record is filed under one topic (`--topic`), a node of the tree; `--also` names further nodes it substantially concerns. Pick from `topictree topic list`.
- A topic that runs on one system and serves another goes under the one it serves; `topic add --also` names the top level it runs in (a broker for the house's sensors: under `home`, also `compute`).
- In a store whose tree has a detail level (the kinds' forms in `topictree settings` then carry `--detail`), name the detail values a record concerns with `--detail <d>,…` beside `--topic`: they are children of that topic, which itself stays above the detail level.
- The tree's top levels are closed lists. Below them, add an open topic with `topictree topic add <slug> --under <node>` (the one-line description on stdin) only for something that will come back; one-off things go under the closest topic. `topictree topic update <slug>` changes its keys; `topictree topic rename|merge <from> <to>` keeps the lineage and moves the page; ask the user before a merge.
- Name a new topic for a countable thing in the singular (`wall-switch`), with an acronym only where it is the usual name (`nas`). A part or an aspect starts with its whole's name (`nas-backup` under `nas`); a narrower kind does not (`bicycle` under `vehicle`). One unit among several is `<role>-<room>[-<position>]` (`wall-switch-kitchen-left`).
- Before adding a topic, look in the list for the same thing under another word. When the user calls a topic by another English word or a model name, keep it: `topictree topic update <slug> --add-names <n>,…`.
- A new value of a closed level or of a field's list (`topictree value add <field or list file> <value>`) is a change the user confirms; several for one list file are one edit and one `topictree checkin`. Draft each one-line definition yourself.
