when: Filing something under a topic or changing the topic tree.

# Topics

- A record is filed under one topic (`--topic`), a node of the tree; `--also` names further nodes it substantially concerns. Pick from `topictree topic list`.
- In a store whose tree has a detail level (the kinds' forms in `topictree settings` then carry `--detail`), name the detail values a record concerns with `--detail <d>,…` beside `--topic`: they are children of that topic, which itself stays above the detail level.
- The tree's top levels are closed lists. Below them, add an open topic with `topictree topic add <slug> --under <node>` (the one-line description on stdin) only for something that will come back; one-off things go under the closest topic. `topictree topic update <slug>` changes its keys; `topictree topic rename|merge <from> <to>` keeps the lineage and moves the page.
- A new value of a closed level or of a field's list (`topictree value add <field or list file> <value>`) is a change the user confirms; several for one list file are one edit and one `topictree checkin`. Draft each one-line definition yourself.
