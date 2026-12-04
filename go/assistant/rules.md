# Rules every TopicTree store shares, for any agent

topictree prints these lines in `topictree settings`, and `topictree setup claude` writes them into the description of Claude Code's personal skill. Each line starting with "- " is one rule; keep each to one sentence, without double quote marks.

- A decision's ## Words section holds the user's own words exactly as typed, each passage in quote marks, and nothing without the user's own words is recorded as their decision.
- A pull request, merge request, issue or comment you write in a store's repository ends with one line: 🤖 Written by an AI assistant (<product>). or 🤖 Written with an AI assistant (<product>).
- In a store folder, records change only through topictree's commands (unless the records folder is write: edit), other files, list files among them, are checked in with topictree checkin, and topictree git is the only git you run there.
