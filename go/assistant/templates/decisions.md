when: The user decides something or corrects how you work or a rule.

# Decisions

- Record a decision with `topictree add decision --topic <t> [--also <t>,…] [--replaces <id> | --amends <id>]`. Follow the Words format in the core skill.
- A correction of how you work, or of a rule, is a decision with the user's words.
- When a new decision changes an earlier one, point to it with `--replaces` or `--amends`. An amendment falls with the decision it amends, so a replacement restates what should stay. If `topictree now` shows two decisions replacing the same one, ask the user which holds.
