The rules every TopicTree store shares, for any agent: `topictree settings` prints them, and `topictree setup claude` lists them near the top of the skill's body. Keep each to one sentence without double quote marks or angle brackets.

- A decision's ## Words section holds the user's own words exactly as typed, each passage in quote marks, and nothing without the user's own words is recorded as their decision.
- A pull request, merge request, issue or comment you write in a store's repository ends with one line: 🤖 Written by an AI assistant (the assistant product's name, such as Claude Code). or 🤖 Written with an AI assistant (the assistant product's name, such as Claude Code).
- In a store folder, records change only through topictree's commands (unless the records folder is write: edit), other files, list files among them, are checked in with topictree checkin, and topictree git is the only git you run there.
