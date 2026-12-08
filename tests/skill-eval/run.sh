#!/bin/sh
# Triggering evaluation of the assembled skill: does a fresh Claude Code
# session load the skill for the queries that should load it, and leave it
# for the near misses? See README.md.
#   sh tests/skill-eval/run.sh <topictree binary> [runs]
# Needs claude on the PATH, logged in, and jq. Run by hand; it is not part
# of CI.
set -eu

if [ $# -lt 1 ] || [ $# -gt 2 ]; then
	echo "usage: sh tests/skill-eval/run.sh <topictree binary> [runs]" >&2
	exit 2
fi
case $1 in
/*) TT=$1 ;;
*) TT=$PWD/$1 ;;
esac
RUNS=3
[ $# -lt 2 ] || RUNS=$2
case $RUNS in
[1-9] | 1[0-9] | 20) ;;
*) echo "runs must be a whole number from 1 to 20" >&2 && exit 2 ;;
esac
HERE=$(cd "$(dirname "$0")" && pwd)
QUERIES=$HERE/queries.txt
[ -x "$TT" ] || { echo "not an executable: $TT" >&2 && exit 2; }
command -v claude >/dev/null || { echo "claude is not on the PATH" >&2 && exit 2; }
command -v jq >/dev/null || { echo "jq is not on the PATH" >&2 && exit 2; }

# Every query line is checked before any paid session starts.
n=0
while IFS= read -r line || [ -n "$line" ]; do
	n=$((n + 1))
	case $line in
	'' | '#'*) ;;
	'should train '?* | 'should validate '?* | 'shouldnot train '?* | 'shouldnot validate '?*) ;;
	*) echo "queries.txt:$n: expected <should|shouldnot> <train|validate> <text>" >&2 && exit 2 ;;
	esac
done <"$QUERIES"

W=""
child=""
cleanup() {
	if [ -n "$child" ]; then
		kill "$child" 2>/dev/null || true
		wait "$child" 2>/dev/null || true
	fi
	[ -z "$W" ] || rm -rf "$W"
}
trap cleanup EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM
W=$(mktemp -d "${TMPDIR:-/tmp}/topictree-skill-eval.XXXXXX")
mkdir -p "$W/seed" "$W/home" "$W/claude" "$W/work" "$W/links"

# The store's setup and TopicTree itself run with a clean environment and a
# home of their own: no git config, hooks, repository variables or store
# settings of this machine apply, and nothing outside $W changes.
clean() {
	env -i PATH="$PATH" HOME="$W/home" XDG_CONFIG_HOME="$W/home/.config" TMPDIR="$W" \
		GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null \
		GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=core.hooksPath GIT_CONFIG_VALUE_0=/dev/null \
		CLAUDE_CONFIG_DIR="$W/claude" TT_TEST_LINK_DIR="$W/links" "$@" </dev/null
}
cp -R "$HERE/demo-store/." "$W/seed/"
clean sh -c '
	set -e
	cd "$1/seed"
	git init -q -b main
	git add -A
	git -c core.hooksPath=/dev/null -c user.name=eval -c user.email=owner@example.com commit -q -m "Demo store"
	git clone -q --bare . "$1/remote.git"
	cd "$1/work"
	git init -q
' sh "$W"
clean "$TT" init --dir "$W/store" --host eval --remote "$W/remote.git" --branch main >"$W/init.log" 2>&1 ||
	{ cat "$W/init.log" >&2 && exit 1; }
clean "$TT" setup claude >"$W/setup.log" 2>&1 || { cat "$W/setup.log" >&2 && exit 1; }

# The assembled skill goes into a project folder, so the sessions keep this
# machine's login while loading skills from the project only.
mkdir -p "$W/work/.claude/skills"
cp -R "$W/claude/skills/." "$W/work/.claude/skills/"
[ -f "$W/work/.claude/skills/topictree/SKILL.md" ] ||
	{ echo "setup claude wrote no topictree skill" >&2 && exit 1; }

version=$(claude --version) || { echo "claude --version failed" >&2 && exit 1; }
echo "topictree: $(clean "$TT" version | sed "s/, .*//")"
echo "claude: $version"
echo "runs per query: $RUNS"

models=""
fails=0
total=0
out="$W/out.jsonl"
err="$W/err.log"
while IFS= read -r line || [ -n "$line" ]; do
	case $line in '' | '#'*) continue ;; esac
	want=${line%% *}
	rest=${line#* }
	split=${rest%% *}
	query=${rest#* }
	loaded=0
	i=0
	while [ "$i" -lt "$RUNS" ]; do
		i=$((i + 1))
		# Skill is the only tool and no MCP server starts, so a session that
		# goes on past loading the skill cannot act on this machine. The
		# query goes in on stdin, so no text is read as an option; claude is
		# exec'd, so $! is claude itself and a signal stops it.
		status=0
		printf '%s' "$query" >"$W/query"
		(cd "$W/work" && exec claude -p --no-session-persistence \
			--output-format stream-json --verbose --setting-sources project --max-turns 2 \
			--tools Skill --strict-mcp-config <"$W/query") >"$out" 2>"$err" &
		child=$!
		wait "$child" || status=$?
		child=""
		where="query \"$query\", run $i"
		if ! jq -e 'select(.type == "system" and .subtype == "init")
			| select(.tools == ["Skill"] and .mcp_servers == [] and (.skills | index("topictree")))' \
			"$out" >/dev/null 2>&1; then
			echo "$where: the session did not start with Skill as its only tool and the topictree skill installed (claude exit $status)" >&2
			tail -n 20 "$err" >&2
			exit 1
		fi
		result=$(jq -r 'select(.type == "result") | .subtype' "$out" 2>/dev/null | tail -n 1)
		case $result in
		success | error_max_turns) ;;
		*)
			echo "$where: the session ended with \"${result:-no result}\" (claude exit $status)" >&2
			tail -n 20 "$err" >&2
			exit 1
			;;
		esac
		if jq -e 'select(.type == "assistant") | .message.content[]?
			| select(.type == "tool_use" and .name == "Skill" and .input.skill == "topictree")' \
			"$out" >/dev/null 2>&1; then
			loaded=$((loaded + 1))
		fi
		for m in $(jq -r 'select(.type == "assistant") | .message.model // empty | select(startswith("claude-"))' "$out"); do
			case " $models " in *" $m "*) ;; *) models="${models:+$models }$m" ;; esac
		done
	done
	# A rate above one half passes a should query; below one half passes a
	# shouldnot query.
	verdict=FAIL
	case $want in
	should) [ $((loaded * 2)) -gt "$RUNS" ] && verdict=PASS ;;
	shouldnot) [ $((loaded * 2)) -lt "$RUNS" ] && verdict=PASS ;;
	esac
	total=$((total + 1))
	[ "$verdict" = PASS ] || fails=$((fails + 1))
	printf '%s %s/%s %-9s %-8s %s\n' "$verdict" "$loaded" "$RUNS" "$want" "$split" "$query"
done <"$QUERIES"
echo "models: ${models:-unknown}"
echo "result: $((total - fails)) of $total queries passed"
[ "$fails" = 0 ]
