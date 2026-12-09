# Skill triggering evaluation

Checks whether a fresh Claude Code session loads the assembled `topictree` skill for requests that should load it, and leaves it for near misses. Run it by hand before a release and after a change to the skill's description. It is not part of CI: it needs a logged-in `claude` and `jq`, and costs model usage.

```
sh tests/skill-eval/run.sh <topictree binary> [runs]
```

`runs` defaults to 3. The script exits 0 when every query passes.

## What it does

1. Checks every line of `queries.txt` before any session starts.
2. Sets up `demo-store/` as a store in a temporary folder. Git and TopicTree run with a clean environment, a temporary home, no global or system Git config and no hooks, and TopicTree's short-command links go into the temporary folder, so nothing on the machine changes.
3. Runs `topictree setup claude` into a temporary Claude Code config folder, then copies the assembled skills into a temporary project's `.claude/skills/`. The sessions keep the machine's login and take their settings and skills from that project only (`--setting-sources project`): personal skills, plugins and MCP servers of the machine are not loaded; Claude Code's built-in skills and any managed settings still apply.
4. Runs each query of `queries.txt` `runs` times, each in a fresh session, the query given on stdin:
   `claude -p --no-session-persistence --output-format stream-json --verbose --setting-sources project --max-turns 2 --tools Skill --strict-mcp-config`.
   Skill is the only tool and no MCP server starts, so a session that goes on past loading the skill can do nothing on the machine.
5. Checks each run before counting it: the stream's `system`/`init` event must list `Skill` as the only tool, no MCP server and the `topictree` skill; the `result` event must be `success` or `error_max_turns`. Anything else (not logged in, an API error, an empty stream) stops the evaluation with the query, the run and the end of claude's stderr, so a failure cannot pass as a skill that was not loaded.
6. Counts a run as loading the skill when an `assistant` message holds a `tool_use` block with `name` `Skill` and `input.skill` `topictree` (read with `jq`). This form was checked by hand with Claude Code 2.1.339.
7. Prints, per query, the verdict, the count, the kind and split, and the query; then every model the sessions reported and the total.

A `should` query passes when its rate is above one half. A `shouldnot` query passes when its rate is below one half. `runs` is 1 to 20.

## Queries

`queries.txt` holds one query per line: `should` or `shouldnot`, then `train` or `validate`, then the text. The split is fixed at about 60/40. Tune the description against the `train` queries only, and check the `validate` queries afterwards. `should` queries are everyday requests about the demo store's subjects: a question about past decisions, a note, a decision, a task's state, a correction of how the assistant works. `shouldnot` queries are near misses: they use the same words (backup, NAS, UPS, Wi-Fi, pools) but ask for general knowledge, a script or a coding task, not for what the store records.

Results can differ between Claude Code versions and models; the output names both.

## Results

- `baseline-0.12.0.txt`: the 0.12.0 skill, 14 of 18. Every `should` query loads it; four near misses load it too (a UPS rating, a unit test, measuring Wi-Fi, a NAS script).
- `result-0.13.0.txt`: the 0.13.0 skill, 15 of 18. Every `should` query loads it; three near misses still load it (the UPS rating, measuring Wi-Fi, the NAS script).
