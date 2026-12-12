#!/bin/sh
# Black-box tests of the topictree command: the binary for this machine, run
# through the tests' launcher (tests/bin/topictree). Run from anywhere:
#   sh tests/test.sh
# TSH picks the shell that runs the launcher (default sh; e.g. TSH="bash --posix").
# RUNBASE picks where the run folder goes (default: a new temporary folder).
# Everything happens in a fresh folder; bare repositories stand in for GitHub,
# and copies with different host names stand in for machines.
set -u
# topictree clears git's config variables for its own git, so the suite's git
# must not see them either: it would read and write another global config than
# topictree does, possibly a real file that one of them names.
unset GIT_CONFIG GIT_CONFIG_GLOBAL GIT_CONFIG_SYSTEM GIT_CONFIG_COUNT GIT_CONFIG_PARAMETERS
BASE=$(cd "$(dirname "$0")" && pwd)
BIN=$(cd "$BASE/.." && pwd)/bin
TT="$BASE/bin/topictree"
TSH=${TSH:-sh}
# The session id comes only from SID, set by the tests that need one.
unset CLAUDE_CODE_SESSION_ID
# Whose a commit is depends on the shell that makes it: the suite runs outside an agent's shell and under no job's name, and a
# test that needs one sets it.
unset CLAUDECODE CLAUDE_CODE_ENTRYPOINT AI_AGENT TOPICTREE_JOB TOPICTREE_LOCK_WAIT TOPICTREE_DEBUG TOPICTREE_INTERNAL
unset TOPICTREE_BY TOPICTREE_DEPTH TOPICTREE_STORE TOPICTREE_STORE_DIR
unset GIT_AUTHOR_NAME GIT_AUTHOR_EMAIL GIT_AUTHOR_DATE GIT_COMMITTER_NAME GIT_COMMITTER_EMAIL GIT_COMMITTER_DATE
SID=
VER=$(sed -n 's/^\tversion *= *"\([^"]*\)".*/\1/p' "$BASE/../go/main.go")
W=$(mktemp -d "${RUNBASE:-${TMPDIR:-/tmp}}/tt-test.XXXXXX")
# The folder by its physical path: git prints paths with links resolved (macOS's
# /var is /private/var), and a trailing / of TMPDIR (macOS's) is dropped.
W=$(cd "$W" && pwd -P) || exit 1
. "$BASE/fast-git.sh"
echo "info run folder: $W; launcher shell: $TSH; git: $(git --version)"
# A machine of the suite's own, whose git identity the hand commits in the
# copies carry: topictree writes no identity into a copy and sets its own on
# each of its commits.
HOME="$W/home"
mkdir -p "$HOME"
GIT_CONFIG_NOSYSTEM=1
export HOME GIT_CONFIG_NOSYSTEM
unset XDG_CONFIG_HOME
# The machine's own TopicTree settings and Claude Code folder stay out of the
# suite; the tests that need them set their own.
unset TT_STORE_DIR TOPICTREE_COPY TOPICTREE_GH TOPICTREE_GH_CONFIG TOPICTREE_GLAB TOPICTREE_GLAB_CONFIG TOPICTREE_GLAB_CREATE
CLAUDE_CONFIG_DIR="$W/no-claude"
TT_TEST_LINK_DIR="$W/links"
mkdir -p "$TT_TEST_LINK_DIR"
export CLAUDE_CONFIG_DIR TT_TEST_LINK_DIR
git config --global user.name hand
git config --global user.email hand@example.invalid
TOK="ghp_ABCDEFGHIJKLMNOPQRSTUV0123"
P=0
F=0
DIE=""
ok() {
	P=$((P + 1))
	echo "PASS $*"
}
no() {
	F=$((F + 1))
	echo "FAIL $*"
}
show() { printf '%s\n' "$OUT" | sed "s/^/    [$1 rc=$RC] /"; }
t() { # $1 copy, rest: arguments; stdin closed
	h=$1
	shift
	OUT=$(CLAUDE_CODE_SESSION_ID="${SID-}" TT_TEST_DIE="$DIE" TT_STORE_DIR="$W/$h" TT_STALE="${STALE:-0}" $TSH "$TT" "$@" 2>&1 </dev/null)
	RC=$?
	show "$h"
}
tw() { # $1 text for stdin, $2 copy, rest: arguments
	txt=$1
	h=$2
	shift 2
	OUT=$(printf '%s\n' "$txt" | CLAUDE_CODE_SESSION_ID="${SID-}" TT_TEST_DIE="$DIE" TT_STORE_DIR="$W/$h" TT_STALE="${STALE:-0}" $TSH "$TT" "$@" 2>&1)
	RC=$?
	show "$h"
}
# confirm <store folder>: the user's yes to the proposal the last call printed: the
# confirm command of that output is run as it stands (its id, then its text,
# which holds no single quote in this suite).
confirm() {
	cid=$(printf '%s\n' "$OUT" | sed -n 's/^proposed \(p[0-9a-f]*\)$/\1/p' | head -n 1)
	ctext=$(printf '%s\n' "$OUT" | sed -n "/^topictree confirm $cid '/,/^If they decline/p" | sed '$d' | sed -e "1s/^topictree confirm $cid '//" -e "\$s/'\$//")
	t "$1" confirm "$cid" "$ctext"
}
g() {
	c=$1
	shift
	git -C "$W/$c" "$@"
}
has() { printf '%s\n' "$OUT" | grep -q -F -e "$1"; }
idof() { printf '%s\n' "$OUT" | sed -n 's/.* \([0-9]\{8\}-[0-9]\{6\}-[a-z0-9-]*-[0-9a-f]\{4\}\) (records.*/\1/p' | head -n 1; }
idtask() { printf '%s\n' "$OUT" | sed -n 's/^Added task \([0-9]\{8\}-[0-9]\{6\}-[a-z0-9-]*-[0-9a-f]\{4\}\) (tasks.*/\1/p' | head -n 1; }
relof() { printf '%s\n' "$OUT" | sed -n 's/.*(\(records\/[^)]*\.md\)).*/\1/p' | head -n 1; }
onremote() { git -C "$W/remote.git" cat-file -e "${2:-dev}:$1" 2>/dev/null; }
clean_copy() { [ -z "$(g "$1" status --porcelain)" ]; }
nrec() { find "$W/$1/records" -name '*.md' 2>/dev/null | wc -l | tr -d ' '; }
cfg() {
	g "$1" config user.name tester
	g "$1" config user.email tester@example.invalid
}
DEC() { # statement, words
	printf '%s\n\n## Words\n%s\n\n## Premises\nA premise.\n\n## Overrides\nnothing\n' "$1" "$2"
}
PTR() { printf '> Read this page through topictree now %s: the decisions in force shown there override it.' "$1"; }
# wait_for <path>: wait until <path> exists (a holder of the store folder's
# lock creates it once it holds the lock: TT_TEST_HOLD_MARK), at most 20 s.
wait_for() {
	wait_for_n=0
	while [ ! -e "$1" ]; do
		wait_for_n=$((wait_for_n + 1))
		if [ "$wait_for_n" -gt 200 ]; then
			echo "wait_for: $1 never appeared" >&2
			return 1
		fi
		sleep 0.1
	done
}

echo "== S0 the binary for this machine is built from the current source"
want=$(sh "$BASE/../go/build.sh" --sum 2>/dev/null)
got=$($TSH "$TT" version --source 2>/dev/null)
[ -n "$want" ] && [ "$want" = "$got" ] && ok "S0a binary built from the current source" || no "S0a binary ($got) older than the source ($want): run go/build.sh"
nb=0
for b in "$BIN"/topictree-*; do grep -q -F "$want" "$b" && nb=$((nb + 1)); done
[ "$nb" = 5 ] && ok "S0b all five binaries carry the current source's checksum" || no "S0b ($nb of 5)"

# The seed store: its settings, the tree's closed values and the owner values.
git init -q --bare -b main "$W/remote.git"
git init -q -b main "$W/seed"
cfg seed
# Personal data is refused only where a store turns it on; the suite's
# store does, since its refusal tests use phone numbers and e-mail addresses.
printf 'format: 3\nowners: [owner@example.invalid]\ntimezone: Asia/Taipei\npaths:\n  records/: {kind: record}\n  pages/: {kind: page}\n  lists/: {kind: list}\n  tasks/: {kind: task}\nrefuse:\n  personal_data: true\n' >"$W/seed/topictree.yaml"
mkdir -p "$W/seed/lists"
printf -- '- home: The house and its systems.\n- office: The work room.\n' >"$W/seed/lists/area.md"
printf -- '- owner: The owner of the store.\n- partner: The second decider.\n' >"$W/seed/lists/owner.md"
printf '# TopicTree data\n' >"$W/seed/README.md"
printf '* text=auto eol=lf\n' >"$W/seed/.gitattributes"
g seed add -A
g seed commit -q -m seed
g seed push -q "$W/remote.git" main
g seed push -q "$W/remote.git" main:dev

echo "== S1 setup: no copy path, a relative path, a reserved host"
OUT=$(env -u TT_STORE_DIR $TSH "$TT" status 2>&1 </dev/null)
RC=$?
show none
[ "$RC" = 1 ] && has "topictree init --dir" && ok "S1a no store path: refused, names init --dir" || no "S1a"
OUT=$(TT_STORE_DIR=rel/path $TSH "$TT" status 2>&1 </dev/null)
RC=$?
[ "$RC" = 1 ] && has "absolute" && ok "S1b relative copy path refused" || no "S1b"
OUT=$(env -u TT_STORE_DIR $TSH "$TT" now 2>&1 </dev/null)
RC=$?
[ "$RC" = 1 ] && has "topictree init --dir" && ! has "STORE_DIR" && ok "S1c2 a read without a store path exits 1 and names how to set it" || no "S1c2"
OUT=$(env -u TT_STORE_DIR TOPICTREE_STORE_DIR=rel/path $TSH "$TT" status 2>&1 </dev/null)
RC=$?
[ "$RC" = 1 ] && ! has "TOPICTREE_STORE_DIR" && has "topictree init --dir" && ok "S1e the removed TOPICTREE_STORE_DIR is not read: with it alone, a call refuses as without any store path" || no "S1e"
OUT=$(env -u TT_STORE_DIR TOPICTREE_COPY=rel/path $TSH "$TT" status 2>&1 </dev/null)
RC=$?
[ "$RC" = 1 ] && ! has "TOPICTREE_COPY" && has "topictree init --dir" && ok "S1d the old TOPICTREE_COPY is not read: with it alone, a call refuses as without any store path" || no "S1d"
t A init --host con --remote "$W/remote.git" --branch dev
[ "$RC" = 1 ] && [ ! -d "$W/A" ] && ok "S1c reserved host name refused, nothing cloned" || no "S1c"

echo "== S2 two copies on the development branch; a topic made on one is used on the other"
t A init --host aa --remote "$W/remote.git" --branch dev
ra=$RC
t B init --host bb --remote "$W/remote.git" --branch dev
rb=$RC
[ "$ra" = 0 ] && [ "$rb" = 0 ] && ok "S2a init both copies" || no "S2a ($ra $rb)"
tw "Home network: router, switches and Wi-Fi." A topic add network --under home
r0=$RC
tw "B uses the topic made on A." B add note --topic network
r1=$RC
[ "$r0" = 0 ] && [ "$r1" = 0 ] && ok "S2b topic made on A usable on B" || no "S2b ($r0 $r1)"
[ "$(git -C "$W/remote.git" rev-parse main)" = "$(g seed rev-parse HEAD)" ] && ok "S2c main untouched; writes went to dev" || no "S2c"
t A init --host zz
[ "$RC" = 1 ] && has "already host" && ok "S2d a copy keeps its host name" || no "S2d"
mkdir -p "$W/full"
: >"$W/full/x"
t full init --host cc --remote "$W/remote.git" --branch dev
[ "$RC" = 1 ] && has "not empty" && ok "S2e init into a non-empty folder refused" || no "S2e"
t B init --host bb
[ "$RC" = 0 ] && [ "$(g B symbolic-ref --short HEAD)" = dev ] && ok "S2f init on an existing copy without --branch keeps its branch" || no "S2f"

echo "== S3 decisions need statement, the user's words, premises and overrides"
t A sync
h0=$(g A rev-parse HEAD)
tw "Only a statement." A add decision --topic network
r1=$RC
tw "$(printf 'Statement.\n\n## Words\nyes\n\n## Premises\nP.\n')" A add decision --topic network
r2=$RC
[ "$r1" = 1 ] && [ "$r2" = 1 ] && [ "$(g A rev-parse HEAD)" = "$h0" ] && clean_copy A && ok "S3a incomplete decisions refused, nothing written" || no "S3a ($r1 $r2)"
tw "$(DEC "Servers get fixed addresses from the router's reservation list." "是，用路由器保留 \$HOME 'quoted' \`tick\`")" A add decision --topic network
D1=$(idof)
R1=$(relof)
[ "$RC" = 0 ] && onremote "$R1" && ok "S3b complete decision recorded and pushed" || no "S3b"
grep -q -F -e "是，用路由器保留 \$HOME 'quoted' \`tick\`" "$W/A/$R1" && ok "S3c the user's words stored byte for byte" || no "S3c"

echo "== S4 refusal patterns through a write: refused without echo, nothing written"
h0=$(g A rev-parse HEAD)
n=0
for bad in "token $TOK" "mail someone@example.com" "Password: hunter22" "密碼：abcd1234" "rtsp://admin:Secret123@10.0.0.5/stream" \
	"mobile 0912 345 678" "home 02-2345-6789" "住在民生路25號"; do
	tw "$bad" A add note --topic network
	if [ "$RC" = 1 ] && ! printf '%s\n' "$OUT" | grep -q -F -e "$bad"; then n=$((n + 1)); else no "S4a refused without echo: $bad"; fi
done
[ "$n" = 8 ] && [ "$(g A rev-parse HEAD)" = "$h0" ] && clean_copy A && ok "S4a secrets and contact details refused, value never printed, nothing written" || no "S4a ($n)"
m=0
for good in "Router at 192.168.1.1, switch MAC aa:bb:cc:dd:ee:ff." "區網的路由器是 2 號機，韌體 v1.2.3。" "ssh root@nas.local works again."; do
	tw "$good" A add note --topic network
	[ "$RC" = 0 ] && m=$((m + 1)) || no "S4b refused: $good"
done
[ "$m" = 3 ] && ok "S4b device text passes" || no "S4b ($m)"

echo "== S5 topics"
tw "x" A add note --topic nosuch
[ "$RC" = 1 ] && has "'nosuch' is not in the store's tree" && has "topictree topic list" && ok "S5a a topic the tree does not have is refused, with where to find the tree" || no "S5a"
tw "Reserved." A topic add aux --under home
[ "$RC" = 1 ] && ok "S5b Windows-reserved slug refused" || no "S5b"
tw "Again." A topic add network --under home
[ "$RC" = 1 ] && has "exists" && ok "S5c existing topic refused" || no "S5c"
tw "Robot vacuum in the living room." A topic add vacuum --under home --also office
[ "$RC" = 0 ] && ok "S5d topic with an also: value" || no "S5d"
tw "Bad also." A topic add printer --under home --also nosuch
[ "$RC" = 1 ] && has "also: 'nosuch' is not in the store's tree" && ok "S5e an also: value the tree does not have is refused" || no "S5e"
t A topic list
has "home: The house and its systems." && has "  vacuum - Robot vacuum in the living room.  [also: office]" && ok "S5f topic list prints the tree: closed values, open topics under their homes" || no "S5f"
tw "No home." A topic add printer
[ "$RC" = 1 ] && has "needs --under" && ok "S5f2 topic add without --under is refused" || no "S5f2"
tw "Tags are gone." A topic add printer --under home --tags network
[ "$RC" = 1 ] && has "unknown option --tags" && ok "S5f3 --tags is no option any more" || no "S5f3"
tw "Same text twice." A add note --topic network
tw "Same text twice." A add note --topic network
[ "$RC" = 1 ] && has "already recorded" && ok "S5g duplicate note refused" || no "S5g"
tw "Home network: router, switches, Wi-Fi and the NAS." A topic update network
t A topic list
[ "$RC" = 0 ] && has "network - Home network: router, switches, Wi-Fi and the NAS." && ok "S5h topic update changes the description" || no "S5h"

echo "== S6 tasks: progress, close, dropped, sub-items, the duplicate guard compares the entry and the state"
tw "Ready by Friday." A add task --title "Move the printer to a reserved address" --topic network
T1=$(idtask)
tw "Its notes are on the page." A add task --title "Check the switch firmware" --topic network
T2=$(idtask)
tw "Before the move." A add task --title "Note the printer's MAC first" --topic network --parent "$T1"
T3=$(idtask)
tw "Waiting for the router." A update "$T1" --set state=waiting --set owner=owner
tw "Waiting for the router." A update "$T1" --set state=deferred
[ "$RC" = 0 ] && ok "S6a the same line with another state is not a duplicate" || no "S6a"
tw "Done." A update "$T2" --set state=done
r1=$RC
tw "Done." A update "$T3" --set state=done
r2=$RC
[ "$r1" = 0 ] && [ "$r2" = 0 ] && ok "S6b two tasks closed with the same text" || no "S6b ($r1 $r2)"
tw "Not done after all: it was dropped." A update "$T2" --set state=dropped
[ "$RC" = 0 ] && ok "S6c a closed task's closing is corrected with another closed state" || no "S6c"
tw "x" A entry "$T2"
[ "$RC" = 1 ] && has "is closed (dropped)" && has "--set state=todo" && ok "S6d an entry without a state on a closed task is refused, with how to reopen it" || no "S6d"
tw "Opened again." A update "$T2" --set state=todo
r1=$RC
tw "Closed for good." A update "$T2" --set state=done
[ "$r1" = 0 ] && [ "$RC" = 0 ] && ok "S6d2 an open state reopens a closed task" || no "S6d2 ($r1 $RC)"
tw "x" A update "$T1" --set "state=Partly!"
[ "$RC" = 1 ] && has "is not a state of" && ok "S6e a state that is not one of the store's is refused" || no "S6e"
tw "Under the printer task." A add task --title "Child of the printer task" --topic network --parent "$T1"
T4=$(idtask)
tw "x" A update "$T4" --set state=waiting
[ "$RC" = 1 ] && has "--set owner=" && ok "S6e2 waiting without an owner or a blocking item is refused, with the option that gives it" || no "S6e2"
tw "Maybe later." A add task --title "Old idea" --topic network
T5=$(idtask)
tw "Not needed any more." A update "$T5" --set state=dropped
[ "$RC" = 0 ] && ok "S6f a task dropped" || no "S6f"
t A now network
has "deferred" && ! has "$T2" && ! has "$T5" && printf '%s\n' "$OUT" | grep -q "^  - $T4" && ok "S6g now: state shown, closed and dropped tasks gone, sub-item nested" || no "S6g"
t B now
has "== network" && has "$T4" && has "deferred (1)" && ! has "$T2" && ok "S6h now without a topic lists every open task by state (seen from B)" || no "S6h"

echo "== S7 decisions in force: replaces, amends, conflicts"
tw "$(DEC "Servers keep static addresses set on each device." "改成各自設定")" A add decision --topic network --replaces "$D1"
D2=$(idof)
[ "$RC" = 0 ] && ok "S7a replacing decision recorded" || no "S7a"
t A now network
has "$D2" && ! has "$D1" && ok "S7b the replaced decision is no longer in force" || no "S7b"
tw "$(DEC "Something else." "再改")" A add decision --topic network --replaces "$D1"
[ "$RC" = 1 ] && has "already replaced" && ok "S7c replacing a replaced decision refused" || no "S7c"
tw "$(DEC "Vacuum decision." "掃地機")" A add decision --topic vacuum
DV=$(idof)
tw "$(DEC "Unrelated replace." "無關")" A add decision --topic network --replaces "$DV"
[ "$RC" = 1 ] && has "names none of them" && ok "S7d replacing a decision on an unrelated topic refused" || no "S7d"
tw "$(DEC "Also keep a list of the static addresses on the page." "加一份清單")" A add decision --topic network --amends "$D2"
DA=$(idof)
t A now network
has "amended by $DA" && has "(amends $D2)" && ok "S7e amendment shown with the decision it amends" || no "S7e"
t B now network >/dev/null
mv "$W/remote.git" "$W/remote.off"
tw "$(DEC "A says: printers too." "A 的")" A add decision --topic network --replaces "$DA"
ra=$RC
tw "$(DEC "B says: no printers." "B 的")" B add decision --topic network --replaces "$DA"
rb=$RC
mv "$W/remote.off" "$W/remote.git"
t A sync
t B sync
t A sync
t A now network
[ "$ra" = 3 ] && [ "$rb" = 3 ] && has "is replaced by both 20" && has "ask the user" && ok "S7f two offline replacements of one decision: flagged to ask the user" || no "S7f ($ra $rb)"
tw "$(DEC "The vacuum also mops on Fridays." "週五拖地")" A add decision --topic vacuum --amends "$DV"
DVA=$(idof)
tw "$(DEC "The vacuum runs only at night." "只在晚上")" A add decision --topic vacuum --replaces "$DV"
t A now vacuum
[ "$RC" = 0 ] && ! has "$DVA" && ! has "amended by" && ok "S7g an amendment falls with the decision it amends" || no "S7g"

echo "== S8 pages: pointer line, headings, check-in, newer decisions, budget, removal"
mkdir -p "$W/A/pages"
printf '# Home network\n\n## What it is\nThe router and switches.\n\n## Current setup\n- Router at 192.168.1.1.\n\n## Extra\nx\n' >"$W/A/pages/network.md"
t A topic list
has "Pages edited but not checked in: network" && ok "S8a every call lists pages not checked in" || no "S8a"
t A checkin pages/network.md --why "First version of the page."
[ "$RC" = 0 ] && has "added the pointer line" && has "warning: '## Extra'" && ok "S8b page done: pointer line added, extra heading warned, pushed" || no "S8b"
[ "$(sed -n 2p "$W/A/pages/network.md")" = "$(PTR network)" ] && ok "S8c pointer line is the first line after the title" || no "S8c"
onremote pages/network.md && ok "S8d page on the remote" || no "S8d"
sleep 1
tw "$(DEC "The guest Wi-Fi stays off." "訪客網路關掉")" A add decision --topic network
DN=$(idof)
tw "A note after the page." A add note --topic network
has "Reminder: pages/network.md exists" && ok "S8e a record on a paged topic reminds to edit the page" || no "S8e"
t B now network
has "$W/B/pages/network.md, checked in" && has "since then 1 decision(s) and 1 note(s)" && has "[newer than the page]" && has "## Current setup" && ok "S8f now shows the page by its full path, its date, newer records counted and marked" || no "S8f"
t A checkin pages/network.md --why "No change."
[ "$RC" = 1 ] && has "no change to check in" && ok "S8g a check-in without changes refused" || no "S8g"
printf 'no title\n' >"$W/A/pages/vacuum.md"
t A checkin pages/vacuum.md --why "Bad page."
[ "$RC" = 1 ] && [ -z "$(g A diff --cached --name-only)" ] && ok "S8h a page without a title refused, nothing staged" || no "S8h"
printf '# Vacuum\n\n## Current setup\n%s\n' "$TOK" >"$W/A/pages/vacuum.md"
cp "$W/A/pages/vacuum.md" "$W/vacuum.before"
t A checkin pages/vacuum.md --why "Secret page."
[ "$RC" = 1 ] && ! has "$TOK" && cmp -s "$W/A/pages/vacuum.md" "$W/vacuum.before" && ok "S8i a page holding a token refused, value not printed, page left as it was" || no "S8i"
printf '# Vacuum\n\n## Current setup\n<<<<<<< HEAD\na\n=======\nb\n>>>>>>> x\n' >"$W/A/pages/vacuum.md"
t A checkin pages/vacuum.md --why "Conflicted page."
[ "$RC" = 1 ] && has "conflict marker" && ok "S8j a page with conflict markers refused" || no "S8j"
{
	printf '# Vacuum\n\n## What it is\nRobot.\n\n## Current setup\n'
	i=0
	while [ $i -lt 600 ]; do
		printf -- '- Setting line %s with some text to make the page long enough.\n' "$i"
		i=$((i + 1))
	done
	printf '\n## Rules and limits\n- Never mop the rug.\n\n## Pitfalls\n- The dock blinks red when the bin is full (2026-11-01, manual).\n'
} >"$W/A/pages/vacuum.md"
t A checkin pages/vacuum.md --why "I don't know \$why; it's long."
[ "$RC" = 0 ] && ok "S8k long page checked in (a reason with an apostrophe and a dollar sign)" || no "S8k"
t A now vacuum
has "too long" && has "Never mop the rug" && has "dock blinks red" && ! has "Setting line 500" && ok "S8l over the budget: headings, Rules and limits, Pitfalls only" || no "S8l"
rm "$W/A/pages/vacuum.md"
t A checkin pages/vacuum.md --why "The page is no longer needed."
[ "$RC" = 1 ] && has "proposed p" && has "operations.delete, ask" && onremote pages/vacuum.md && ok "S8m0 a page's removal is kept as a proposal: nothing is written until the user confirms" || no "S8m0 ($RC)"
confirm A
[ "$RC" = 0 ] && ! onremote pages/vacuum.md && ok "S8m page removal committed with a change record" || no "S8m"
t A now vacuum
has "No page for vacuum yet" && ok "S8n a topic without a page gets the template" || no "S8n"
cp "$W/A/README.md" "$W/readme.before"
t A checkin ../README.md --why "Path trick."
[ "$RC" = 1 ] && cmp -s "$W/A/README.md" "$W/readme.before" && ok "S8o done with a path outside the store folder refused, nothing touched" || no "S8o"

echo "== S9 topic lineage"
t A topic rename network lan
[ "$RC" = 0 ] && [ -f "$W/A/pages/lan.md" ] && [ ! -f "$W/A/pages/network.md" ] && ok "S9a rename moves the page" || no "S9a"
grep -q -x -F -e "$(PTR lan)" "$W/A/pages/lan.md" && ok "S9b the moved page's pointer line names the new topic" || no "S9b"
tw "Written under the earlier name." A add note --topic network
f=$(relof)
[ "$RC" = 0 ] && has "'network' is an earlier name of lan" && grep -q -x "topic: lan" "$W/A/$f" && ok "S9c a write under an earlier name is filed under the current one, and says so" || no "S9c"
t B now network
has "renamed to lan" && has "$DN" && has "pages/lan.md, checked in" && ok "S9d now on the old name shows the new topic, its records and the page's check-in" || no "S9d"
t A topic list
has "  lan - Home network: router, switches, Wi-Fi and the NAS.  (was: network)" && ok "S9e topic list shows the topic under its new name, with the earlier one" || no "S9e"
tw "Still waiting for the router." A entry "$T1"
PR=$(printf '%s\n' "$OUT" | sed -n 's/^Added entry \([^ ]*\) to .*/\1/p' | head -n 1)
t A log lan --all
[ -n "$PR" ] && has "Still waiting for the router." && ok "S9f an entry on a renamed topic's task is listed under the new topic" || no "S9f"
t A topic split lan wifi
[ "$RC" = 1 ] && has "topic split is gone" && ok "S9g0 topic split is no command any more, and says what replaces it" || no "S9g0"
tw "Wi-Fi only." A topic add wifi --under lan
tw "It is about the Wi-Fi." A refile "$DN" --topic wifi
r1=$RC
t A now wifi
[ "$r1" = 0 ] && [ "$RC" = 0 ] && has "$DN" && has "[under lan]" && ok "S9g a topic is split with topic add and refile: the refiled decision shows under the new topic" || no "S9g ($r1 $RC)"
t A now lan
has "$DN" && has "[wifi]" && ok "S9g2 the topic above still shows it, marked with the topic it is filed under" || no "S9g2"
tw "Printer." A topic add printer --under home
tw "$(DEC "The printer sleeps after 10 minutes." "印表機十分鐘休眠")" A add decision --topic printer
DP=$(idof)
printf '# Printer\n\n## What it is\nThe printer.\n' >"$W/A/pages/printer.md"
t A checkin pages/printer.md --why "Printer page."
t A topic merge printer lan
[ "$RC" = 1 ] && has "both exist" && clean_copy A && ok "S9h merge refused while both topics have pages, nothing changed" || no "S9h"
t A topic merge printer wifi
[ "$RC" = 0 ] && [ -f "$W/A/pages/wifi.md" ] && [ ! -f "$W/A/pages/printer.md" ] && ok "S9i merge into a topic without a page moves the page" || no "S9i"
t A now wifi
[ "$RC" = 0 ] && has "$DP" && ok "S9j merge: the merged topic's records show under the target" || no "S9j"
tw "$(DEC "Printer replaced along lineage." "沿著")" A add decision --topic wifi --replaces "$DP"
[ "$RC" = 0 ] && ok "S9k replaces may point along lineage" || no "S9k"

echo "== S10 branch and history guards"
g A checkout -q -b elsewhere
tw "x" A add note --topic lan
[ "$RC" = 1 ] && has "configured branch 'dev'" && ok "S10a topictree refuses on another branch" || no "S10a"
g A checkout -q dev
git clone -q -b dev "$W/remote.git" "$W/raw"
cfg raw
printf 'hand\n' >"$W/raw/README.md"
g raw commit -q -am "README edit merged by the user" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
g raw push -q origin dev
tw "After the README edit." A add note --topic lan
[ "$RC" = 0 ] && ! has "ALERT" && ok "S10b a README commit with the product's trailer arrives without an alert" || no "S10b"
g raw pull -q origin dev
mkdir -p "$W/raw/records/2026-01/01"
printf -- '---\nid: bad\n---\nx\n' >"$W/raw/records/2026-01/01/bad.md"
g raw add -A
g raw commit -q -m "a record with a format problem from outside topictree"
g raw push -q origin dev
tw "After the arrival of a format problem." A add note --topic lan
r1=$RC
o1=$OUT
t A check
[ "$r1" = 0 ] && ! printf '%s\n' "$o1" | grep -q ALERT && [ "$RC" = 1 ] && has "records/2026-01/01/bad.md:" && has "1 problem in 1 file." && ok "S10c0 an arriving format problem raises no alert: it goes to the repair list, which check prints" || no "S10c0 ($r1 $RC)"
t A status
has "repair list: 1 problem in 1 file" && ok "S10c1 status shows the repair list's count and its first lines" || no "S10c1"
g raw pull -q origin dev
printf -- '---\nid: worse\n---\n%s\n' "$TOK" >"$W/raw/records/2026-01/01/worse.md"
g raw add -A
g raw commit -q -m "a record that breaks a rule from outside topictree"
g raw push -q origin dev
tw "After the bad arrival." A add note --topic lan
[ "$RC" = 0 ] && has "ALERT" && ! has "$TOK" && [ -s "$W/A/.git/topictree/alerts" ] && ok "S10c a commit that breaks a rule raises an alert, kept in the store folder" || no "S10c"
printf 'hand edit\n' >>"$W/A/README.md"
g A commit -q -am "a hand commit in the store folder"
tw "After the hand commit." A add note --topic lan
[ "$RC" = 0 ] && has "pushed" && [ "$(git -C "$W/remote.git" log -1 --format=%s dev~1)" = "a hand commit in the store folder" ] &&
	ok "S10d a hand commit in the store folder is checked and pushed with the next write" || no "S10d ($RC)"
printf 'token %s\n' "$TOK" >"$W/A/pages/lan2.md"
g A add pages/lan2.md
g A commit -q -m "plain commit with a token" 2>/dev/null
[ -z "$(g A log -1 --format=%s | grep 'plain commit with a token')" ] && ok "S10e plain git commit in the store folder is checked by the pre-commit hook" || no "S10e"
g A reset -q HEAD pages/lan2.md
rm -f "$W/A/pages/lan2.md"
g A reset -q --hard refs/remotes/origin/dev
r0=$(git -C "$W/remote.git" rev-parse dev)
g A push -q --force origin HEAD~1:dev 2>/dev/null
[ "$(git -C "$W/remote.git" rev-parse dev)" = "$r0" ] && ok "S10f a plain push that would rewind the remote is refused by the pre-push hook" || no "S10f"

echo "== S11 a rewritten remote branch stops topictree, and init in place does not reuse the store folder"
git -C "$W/remote.git" update-ref refs/heads/dev "$(g seed rev-parse main)"
hb=$(g B rev-parse HEAD)
bb=$(cat "$W/B/.git/topictree/base-dev")
tw "After the rewrite." B add note --topic lan
[ "$RC" = 1 ] && has "rewritten" && has "Reset this store folder" && [ "$(g B rev-parse HEAD)" = "$hb" ] && clean_copy B && ok "S11a a write on a rewritten remote is refused with reset steps" || no "S11a ($RC)"
t B init --host bb --branch dev
[ "$RC" = 1 ] && has "rewritten" && [ "$(cat "$W/B/.git/topictree/base-dev")" = "$bb" ] && ok "S11b init in place on a rewritten remote refused, nothing changed" || no "S11b ($RC)"
tw "Still after the rewrite." B add note --topic lan
[ "$RC" = 1 ] && [ "$(g B rev-parse HEAD)" = "$hb" ] && ok "S11c the next write is still refused (old history never merged back)" || no "S11c"
t B now lan
[ "$RC" = 0 ] && has "rewritten" && ok "S11d a read on a rewritten remote warns and shows the store folder" || no "S11d"
t B sync
[ "$RC" = 1 ] && has "rewritten" && ok "S11e sync on a rewritten remote: refused, exit 1" || no "S11e ($RC)"
r0=$(git -C "$W/remote.git" rev-parse dev)
g B pull -q --no-rebase origin dev 2>/dev/null
g B push -q origin HEAD:dev 2>/dev/null
[ "$(git -C "$W/remote.git" rev-parse dev)" = "$r0" ] && ok "S11f plain git pull and push cannot bring the removed history back (pre-push hook)" || no "S11f"
git -C "$W/remote.git" update-ref refs/heads/dev "$(g A rev-parse HEAD)"

echo "== S12 offline writes, killed calls, the lock"
mv "$W/remote.git" "$W/remote.off"
tw "Offline note." A add note --topic lan
RO=$(relof)
[ "$RC" = 3 ] && has "Do not repeat" && ok "S12a offline: exit 3, record kept, told not to repeat" || no "S12a"
mv "$W/remote.off" "$W/remote.git"
t A sync
[ "$RC" = 0 ] && onremote "$RO" && ok "S12b the next call pushes the waiting record" || no "S12b"
DIE=after-place
tw "Killed after placing." A add note --topic lan
DIE=""
tw "Next call." A add note --topic lan
has "left by an interrupted call" && clean_copy A && ok "S12c a record left by a killed call is committed by the next call" || no "S12c"
DIE=after-commit
tw "Killed after commit." A add note --topic lan
DIE=""
t A sync
[ "$RC" = 0 ] && [ "$(g A rev-list --count refs/remotes/origin/dev..HEAD)" = 0 ] && ok "S12d a commit left unpushed by a killed call is pushed by the next" || no "S12d"
(printf 'Holder.\n' | TT_TEST_HOLD=4 TT_TEST_HOLD_MARK="$W/held-a" TT_STORE_DIR="$W/A" TT_STALE=0 $TSH "$TT" add note --topic lan >"$W/hold.out" 2>&1) &
hp=$!
wait_for "$W/held-a" || no "S12e/S12f setup: the holder never took the lock, so the checks below prove nothing"
# STALE is set on a line of its own and cleared after the call: set in front of a
# shell function, a variable outlasts the call in some shells (macOS's sh).
STALE=0
t A now lan
STALE=
rr=$RC
rrout=$OUT
tw "Waiter." A add note --topic lan
rw=$RC
wait "$hp"
grep -q "pushed" "$W/hold.out" && [ "$rw" = 0 ] && ok "S12e a write waits for a live holder's lock, both recorded" || no "S12e ($rw)"
OUT=$rrout
[ "$rr" = 0 ] && ! has "another session is writing" && has "lan" && ok "S12f a read while the lock is held exits 0 and shows the page: format 3's reads fetch without the lock" || no "S12f ($rr)"
pids=""
i=0
while [ $i -lt 8 ]; do
	# the lock waits long enough for the other seven on a slow or loaded machine (about 4 s a write on a slow machine)
	(printf 'Parallel note %s.\n' "$i" | TT_STORE_DIR="$W/A" TT_STALE=0 TOPICTREE_LOCK_WAIT=120 $TSH "$TT" add note --topic lan >"$W/par.$i" 2>&1) &
	pids="$pids $!"
	i=$((i + 1))
done
for p in $pids; do wait "$p"; done
t A sync
n=$(grep -l -r "Parallel note" "$W/A/records" | wc -l | tr -d ' ')
[ "$n" = 8 ] && [ "$(g A rev-list --count refs/remotes/origin/dev..HEAD)" = 0 ] && clean_copy A && ok "S12g 8 parallel writes on one copy: all recorded and pushed" || no "S12g ($n)"
i=0
while [ $i -lt 4 ]; do
	(printf 'A round %s.\n' "$i" | TT_STORE_DIR="$W/A" TT_STALE=0 $TSH "$TT" add note --topic lan >/dev/null 2>&1) &
	pa=$!
	(printf 'B round %s.\n' "$i" | TT_STORE_DIR="$W/B" TT_STALE=0 $TSH "$TT" add note --topic lan >/dev/null 2>&1) &
	pb=$!
	wait "$pa"
	wait "$pb"
	i=$((i + 1))
done
t A sync
t B sync
t A sync
[ "$(g A rev-parse 'HEAD^{tree}')" = "$(g B rev-parse 'HEAD^{tree}')" ] && [ "$(grep -l -r -E "(A|B) round" "$W/A/records" | wc -l | tr -d ' ')" = 8 ] && ok "S12h two copies writing at once: both end equal, all 8 records present" || no "S12h"

echo "== S13 formats and paths"
g raw pull -q origin dev
printf 'owners: [owner@example.invalid]\ntimezone: Asia/Taipei\nformat: 9\n' >"$W/raw/topictree.yaml"
g raw commit -q -am "format 9"
g raw push -q origin dev
n0=$(nrec A)
tw "Old topictree, new format." A add note --topic lan
[ "$RC" = 1 ] && has "newer than this topictree" && [ "$(nrec A)" = "$n0" ] && ok "S13a the first write after a format bump is refused, nothing written" || no "S13a ($RC)"
t A now lan
[ "$RC" = 0 ] && has "newer than this topictree" && ok "S13a2 a read after a format bump shows what the folder holds and says that nothing newer is taken in" || no "S13a2 ($RC)"
# While the settings cannot be used, the hooks warn on every commit and check
# only the rules that need no settings.
# A format-3 folder takes no newer format in, so the folder is moved
# onto the remote's head by hand, as a machine's git might.
h13=$(g A rev-parse HEAD)
g A fetch -q origin && g A reset -q --hard origin/dev
printf 'A hand edit while the format is newer.\n' >>"$W/A/README.md"
OUT=$(git -C "$W/A" commit -q -am "a hand commit while the format is newer" 2>&1)
RC=$?
g A reset -q --hard "$h13"
[ "$RC" = 0 ] && has "warning" && has "format 9" && has "The format is not checked until it is fixed" &&
	ok "S13a3 while topictree.yaml cannot be used, the pre-commit hook warns and lets a commit that breaks no rule through" || no "S13a3 ($RC)"
g raw pull -q origin dev
printf 'format: 3\nowners: [owner@example.invalid]\ntimezone: Asia/Taipei\npaths:\n  records/: {kind: record}\n  pages/: {kind: page}\n  lists/: {kind: list}\n  tasks/: {kind: task}\nrefuse:\n  personal_data: true\n' >"$W/raw/topictree.yaml"
g raw commit -q -am "format 2 again"
g raw push -q origin dev
g A fetch -q origin dev
g A merge -q --ff-only refs/remotes/origin/dev
mkdir -p "$W/raw/status" "$W/raw/attachments"
printf '# lan\nState page.\n' >"$W/raw/status/lan.md"
printf 'token %s\n' "$TOK" >"$W/raw/attachments/export.txt"
g raw add -A
g raw commit -q -m "files outside TopicTree's paths"
g raw push -q origin dev
tw "After the store's own files." A add note --topic lan
[ "$RC" = 0 ] && ! has "ALERT" && ok "S13b a path outside TopicTree's is the store's own file: it arrives without an alert, whatever it holds" || no "S13b ($RC)"
mkdir -p "$W/fx"
printf -- '---\nid: 20261111-010203-aa-0a0b\ntime: 2026-11-11T01:02:03\nkind: note\nhost: aa\ntopic: lan\n---\nA good record.\n' >"$W/fx/good.md"
sed 's/$/\r/' "$W/fx/good.md" >"$W/fx/crlf.md"
ckf() { OUT=$(TT_STORE_DIR="$W/A" $TSH "$TT" check file "$1" "$2" 2>&1 </dev/null); RC=$?; }
ckf records/2026-11/11/20261111-010203-aa-0a0b.md "$W/fx/good.md"
r1=$RC
ckf records/2026-11/11/20261111-010203-aa-0a0b.md "$W/fx/crlf.md"
r2=$RC
# Where the attributes say -text, git would keep the CRLF (the working tree's
# .gitattributes wins over the index's).
cp "$W/A/.gitattributes" "$W/A/.gitattributes.keep"
printf '* -text\n' >"$W/A/.gitattributes"
ckf records/2026-11/11/20261111-010203-aa-0a0b.md "$W/fx/crlf.md"
mv "$W/A/.gitattributes.keep" "$W/A/.gitattributes"
[ "$r1" = 0 ] && [ "$r2" = 0 ] && [ "$RC" = 1 ] && has "needs normalizing: CRLF line endings" &&
	ok "S13c check file: a good record passes, and so does its CRLF copy where git commits LF; where git would keep the CRLF, the store folder is listed as a file that needs normalizing" || no "S13c ($r1 $r2 $RC)"
ckf records/2026-11/12/20261111-010203-aa-0a0b.md "$W/fx/good.md"
[ "$RC" = 1 ] && has "the folder is not the one of the record's date" && ok "S13d a record in the wrong day folder is a problem" || no "S13d ($RC)"

echo "== S14 add-only records and the push gate"
f=$(cd "$W/A" && find records -name '*.md' | sort | tail -n 1)
printf 'changed\n' >>"$W/A/$f"
g A -c core.hooksPath=/dev/null commit -q -am "edit a record" -m "Written-by: topictree"
tw "After editing a record." A add note --topic lan
[ "$RC" = 3 ] && has "add-only" && ok "S14a an edited record is refused at the push gate" || no "S14a ($RC)"
g A reset -q --hard refs/remotes/origin/dev

echo "== S15 test marks, fixes, log, version"
tw "Test-only note." A add note --topic lan --test
TN=$(idof)
tw "Fix of the test note." A fix "$TN"
[ "$RC" = 0 ] && ok "S15a a fix corrects a note" || no "S15a"
tw "Fix of a decision." A fix "$DN"
[ "$RC" = 1 ] && ok "S15b a fix of a decision refused" || no "S15b"
t A find --test
has "$TN" && ok "S15c --test marks the record; topictree find --test lists it" || no "S15c"
t A log lan
has "$TN" && has "corrected by" && ok "S15d topictree log shows notes with their corrections" || no "S15d"
t A version
has "topictree $VER " && ok "S15e topictree version names itself, the version go/main.go gives ($VER)" || no "S15e"

echo "== S16 the saved store path, Claude Code's setup and the shared rules"
# TopicTree's config file is where Go's os.UserConfigDir puts it.
case $(uname -s) in
Darwin) CF="$HOME/Library/Application Support/topictree/config" ;;
*) CF="${XDG_CONFIG_HOME:-$HOME/.config}/topictree/config" ;;
esac
OUT=$($TSH "$TT" init --dir "$W/S16" --host s16 --remote "$W/remote.git" --branch dev 2>&1 </dev/null)
RC=$?
show S16
[ "$RC" = 0 ] && grep -q -x '\[store "main"\]' "$CF" && grep -q -x "folder = $W/S16" "$CF" && has "Saved the store folder's path in $CF as store main" && [ -x "$TT_TEST_LINK_DIR/tt" ] && [ -x "$TT_TEST_LINK_DIR/ttm" ] && ! has "Claude Code" && ok "S16a init --dir saves the store without a name as store main in TopicTree's config file, gives it tt and ttm, and asks nothing about Claude Code without a terminal" || no "S16a ($RC)"
OUT=$(TT_STALE=999999 $TSH "$TT" status 2>&1 </dev/null)
RC=$?
[ "$RC" = 0 ] && has "store folder: $W/S16 (from [store \"main\"] in $CF)" && ok "S16b a later call finds the saved path, and status says where it came from" || no "S16b ($RC)"
OUT=$(TT_STORE_DIR="$W/A" TT_STALE=999999 $TSH "$TT" status 2>&1 </dev/null)
[ "$RC" = 0 ] && has "store folder: $W/A (from TT_STORE_DIR)" && ok "S16c TT_STORE_DIR overrides the saved path" || no "S16c"
OUT=$(TT_STORE_DIR="$W/A" $TSH "$TT" init --dir "$W/S16" --host s16 2>&1 </dev/null)
RC=$?
[ "$RC" = 1 ] && has "overrides a saved path" && ok "S16d --dir is refused while TT_STORE_DIR names another folder" || no "S16d ($RC)"
OUT=$($TSH "$TT" init --dir S16 --host s16 2>&1 </dev/null)
RC=$?
[ "$RC" = 1 ] && has "--dir takes an absolute path" && ok "S16e a relative --dir is refused" || no "S16e ($RC)"
CC="$W/claude16"
mkdir -p "$CC"
printf '{\n  "model": "opus",\n  "permissions": {\n    "allow": ["Bash(git status)"],\n    "defaultMode": "auto"\n  }\n}\n' >"$CC/settings.json"
cp "$CC/settings.json" "$W/settings-before"
OUT=$(PATH="$TT_TEST_LINK_DIR:$PATH" CLAUDE_CONFIG_DIR="$CC" $TSH "$TT" setup claude --check 2>&1 </dev/null)
RC=$?
[ "$RC" = 0 ] && has "would install the skill $CC/skills/topictree (new):" && has "would add     decisions.md (template decisions)" &&
	has "would add to the permissions lists of $CC/settings.json:" && has "  ask: Bash(topictree deinit *)" &&
	[ ! -e "$CC/skills" ] && cmp -s "$CC/settings.json" "$W/settings-before" &&
	ok "S16x1 check lists the skill files and permission entries it would add without writing" || no "S16x1 check ($RC)"
OUT=$(PATH="$TT_TEST_LINK_DIR:$PATH" CLAUDE_CONFIG_DIR="$CC" TT_TEST_NOW=2026-11-24T15:00:00Z $TSH "$TT" setup claude 2>&1 </dev/null)
RC=$?
show S16
[ "$RC" = 0 ] && [ -f "$CC/skills/topictree/SKILL.md" ] && [ -f "$CC/skills/topictree/stops.md" ] && grep -q -x "topictree $VER" "$CC/skills/topictree/VERSION" &&
	has "installed the skill $CC/skills/topictree (new):" && has "  added    decisions.md (template decisions)" &&
	grep -q '"Bash(git status)"' "$CC/settings.json" && grep -q '"defaultMode": "auto"' "$CC/settings.json" && grep -q '"model": "opus"' "$CC/settings.json" &&
	grep -q '"Bash(topictree confirm \*)"' "$CC/settings.json" && grep -q '"Bash(tt \*)"' "$CC/settings.json" && grep -q -F "\"Read(/$W/S16.key/**)\"" "$CC/settings.json" &&
	[ -f "$CC/settings.json.topictree-backup-20261124-150000" ] && has "added to the permissions lists of $CC/settings.json:" && has "  ask: Bash(topictree confirm *)" && has "  ask: Bash(topictree setup *)" &&
	ok "S16f setup claude writes the personal skill and merges TopicTree's entries into settings.json, keeping the rest, after a backup" || no "S16f ($RC)"
SK="$CC/skills/topictree/SKILL.md"
grep -q '^description: "TopicTree keeps .*Use before .*Use when ' "$SK" && ! grep -q -E '^description: .*(Rules in every|Written by an AI|script data)' "$SK" &&
	grep -q '^\*\*Rules in every store\*\*' "$SK" && grep -q '^1\. A decision' "$SK" && grep -q '^2\. .*Written by an AI assistant (' "$SK" && grep -q '^3\. In a store folder, records change only' "$SK" && ! grep -q '{{rules}}' "$SK" &&
	ok "S16g the skill's description holds only when to use it, and its body lists the shared rules" || no "S16g"
grep -q -F "Treat the child's output and exit code" "$SK" && grep -q -F 'as script data' "$SK" &&
	grep -q -F 'topictree status <id>' "$SK" && grep -q -F 'Never call `confirm` from a script' "$SK" &&
	! has 'above 1024' && ok "S16g2 the installed skill distinguishes script data from write outcomes and explains how to verify a command proposal" || no "S16g2"
OUT=$(PATH="$TT_TEST_LINK_DIR:$PATH" CLAUDE_CONFIG_DIR="$CC" $TSH "$TT" setup claude 2>&1 </dev/null)
RC=$?
[ "$RC" = 0 ] && has "the skill $CC/skills/topictree is unchanged." && has "already holds TopicTree's permission entries; nothing changed there" && [ "$(ls "$CC" | grep -c topictree-backup)" = 1 ] && ok "S16h a second setup claude adds nothing and makes no second backup" || no "S16h ($RC)"
printf 'topictree 0.0.1\n' >"$CC/skills/topictree/VERSION"
printf 'old\n' >"$CC/skills/topictree/SKILL.md"
OUT=$(CLAUDE_CONFIG_DIR="$CC" TT_STALE=999999 $TSH "$TT" topic list 2>&1 </dev/null)
RC=$?
[ "$RC" = 0 ] && grep -q -x "topictree 0.0.1" "$CC/skills/topictree/VERSION" && grep -q -x old "$CC/skills/topictree/SKILL.md" &&
	ok "S16i an ordinary call leaves the installed skill alone" || no "S16i ($RC)"
OUT=$(CLAUDE_CONFIG_DIR="$CC" $TSH "$TT" status 2>&1 </dev/null)
RC=$?
[ "$RC" = 0 ] && has "skills differ from the store files or this binary; run topictree setup claude" &&
	ok "S16j status names the stale skill" || no "S16j ($RC)"
OUT=$(CLAUDE_CONFIG_DIR="$CC" $TSH "$TT" setup claude --skills 2>&1 </dev/null)
RC=$?
[ "$RC" = 0 ] && grep -q -x "topictree $VER" "$CC/skills/topictree/VERSION" && grep -q '^name: topictree$' "$CC/skills/topictree/SKILL.md" &&
	has "updated the skill $CC/skills/topictree (topictree 0.0.1 -> $VER):" && has "  changed  SKILL.md" &&
	ok "S16x2 setup updates the stale skill explicitly" || no "S16x2 explicit update ($RC)"
mkdir -p "$W/claude16b/skills/topictree"
printf 'mine\n' >"$W/claude16b/skills/topictree/SKILL.md"
OUT=$(CLAUDE_CONFIG_DIR="$W/claude16b" $TSH "$TT" setup claude 2>&1 </dev/null)
RC=$?
[ "$RC" = 0 ] && has "topictree did not write it" && grep -q -x mine "$W/claude16b/skills/topictree/SKILL.md" && [ -f "$W/claude16b/settings.json" ] &&
	ok "S16k setup leaves a skill folder it did not write and still sets permissions" || no "S16k ($RC)"
printf '[1]\n' >"$W/claude16b/settings.json"
rm -rf "$W/claude16b/skills"
OUT=$(CLAUDE_CONFIG_DIR="$W/claude16b" $TSH "$TT" setup claude 2>&1 </dev/null)
RC=$?
[ "$RC" = 1 ] && has "is not a JSON object" && [ "$(cat "$W/claude16b/settings.json")" = "[1]" ] && ok "S16l a settings.json that is not an object is refused and left as it is" || no "S16l ($RC)"
OUT=$(TT_STALE=999999 $TSH "$TT" settings 2>&1 </dev/null)
[ "$(printf '%s\n' "$OUT" | grep -A1 '^Store ' | sed -n 2p)" = "Rules for assistants (every store):" ] && [ "$(printf '%s\n' "$OUT" | grep -c '^  - ')" -ge 3 ] && has "exactly as typed" && has "Written by an AI assistant" && has "skills: skills" && has "skill: shared" && has "reminders: {topic_page: true}" && ok "S16m settings prints the rules every store shares, after its first line" || no "S16m"
rm -f "$CF"
OUT=$(env -u TT_STORE_DIR TOPICTREE_COPY="$W/A" TT_STALE=0 $TSH "$TT" status 2>&1 </dev/null)
RC=$?
[ "$RC" = 1 ] && ! has "store folder: " && ! has "TOPICTREE_COPY" && ok "S16n the old TOPICTREE_COPY does not find the store folder, and nothing names it" || no "S16n"
OUT=$(TT_STORE_DIR="$W/A" TOPICTREE_COPY="$W/nowhere" TT_STALE=0 $TSH "$TT" status 2>&1 </dev/null)
RC=$?
[ "$RC" = 0 ] && has "store folder: " && ! has "$W/nowhere" && ok "S16o with TT_STORE_DIR set, a TOPICTREE_COPY beside it changes nothing" || no "S16o"
t A status
[ "$RC" = 0 ] && ! has "old name" && ok "S16p no note when only the new name is set" || no "S16p"
# Each core and template file loads on its own and has the same size budget.
for f in "$BASE"/../go/assistant/core/*.md "$BASE"/../go/assistant/templates/*.md; do
	n=$(wc -c <"$f" | tr -d ' ')
	[ "$n" -lt 12300 ] && ok "S16x3 skill file ${f#*/assistant/} fits the budget ($n bytes)" || no "S16x3 ${f#*/assistant/} ($n bytes)"
done
SK="$CC/skills/topictree"
miss=
for f in $(sed -n 's/.*](\([a-z-]*\.md\)).*/\1/p' "$SK/SKILL.md" | sort -u); do
	[ -f "$SK/$f" ] || miss="$miss $f"
done
[ -z "$miss" ] && [ -f "$SK/stops.md" ] && [ -f "$SK/folder.md" ] && ok "S16r each reference file the skill names exists" || no "S16r ($miss)"
OUT=$($TSH "$TT" help find 2>&1 </dev/null)
RC=$?
[ "$RC" = 0 ] && has "  topictree find [" && has "  --part record|page|entry|checkbox (repeatable)" &&
	has "Examples" && ! has "  topictree add note " && has "Exit 0:" &&
	ok "S16s help <command> prints full forms, options, examples and exit codes for that command" || no "S16s"
OUT=$($TSH "$TT" help nosuch 2>&1 </dev/null)
RC=$?
[ "$RC" = 1 ] && has "no command 'nosuch'" && ok "S16t help of an unknown command names it and exits 1" || no "S16t"
OUT=$( (unset TT_STORE_DIR; HOME="$W/nostore"; XDG_CONFIG_HOME="$W/nostore"; APPDATA="$W/nostore"; export HOME XDG_CONFIG_HOME APPDATA; $TSH "$TT" help add device 2>&1 </dev/null) )
RC=$?
[ "$RC" = 0 ] && has "  topictree add <kind> [" && has "A store's kinds: topictree settings" && ! has "This store's kind" && has "Exit 0:" && ok "S16u help add <kind> without a store folder prints the add entry and where kinds are listed" || no "S16u ($RC)"
OUT=$($TSH "$TT" help options 2>&1 </dev/null)
RC=$?
[ "$RC" = 0 ] && has "  --store all" && has "TOPICTREE_LOCK_WAIT" && has "CLAUDE_CONFIG_DIR" &&
	ok "S16v help options prints general options and environment variables" || no "S16v ($RC)"

echo "== S17 refusal patterns on samples (tests/patterns-samples.txt), through topictree check"
TABC=$(printf '\t')
n=0
wrong=0
mkdir -p "$W/samples"
while IFS="$TABC" read -r want text; do
	[ -n "$want" ] || continue
	n=$((n + 1))
	f="$W/samples/s$n.md"
	printf -- '---\nid: 20261111-010203-aa-0a0b\ntime: 2026-11-11T01:02:03\nkind: note\nhost: aa\ntopic: lan\n---\n%s\n' "$text" >"$f"
	if TT_STORE_DIR="$W/A" $TSH "$TT" check file records/2026-11/11/20261111-010203-aa-0a0b.md "$f" >/dev/null 2>&1 </dev/null; then got=pass; else got=refuse; fi
	[ "$got" = "$want" ] || {
		wrong=$((wrong + 1))
		echo "    wrong: want $want, got $got: $text"
	}
done <"$BASE/patterns-samples.txt"
[ "$n" -ge 60 ] && [ "$wrong" = 0 ] && ok "S17 $n pattern samples: ordinary Chinese and device text passes, secrets and contact details are refused" || no "S17 ($wrong of $n wrong)"

echo "== S18 repair limits, refused moves, removals, no remote, stale reads, the launcher"
mkdir -p "$W/A/records/2026-01/01"
printf -- '---\nid: 20260101-000000-zz-0001\nkind: note\ntime: 2026-01-01T00:00:00Z\nhost: zz\ntopics: nosuch\n---\nForeign.\n' >"$W/A/records/2026-01/01/20260101-000000-zz-0001.md"
tw "After a foreign file." A add note --topic lan
[ "$RC" = 0 ] && has "was not written by topictree" && ! onremote records/2026-01/01/20260101-000000-zz-0001.md && ok "S18a a record file topictree did not place is never committed, only reported" || no "S18a"
rm -f "$W/A/records/2026-01/01/20260101-000000-zz-0001.md"
g raw pull -q origin dev
mkdir -p "$W/raw/records/2026-01/02" "$W/raw/pages"
printf -- '---\nid: 20260102-000000-raw-0001\ntime: 2026-01-02T00:00:00\nkind: topic\nhost: raw\nslug: cam\nunder: home\n---\nCamera.\n' >"$W/raw/records/2026-01/02/20260102-000000-raw-0001.md"
printf '# Camera\n\n## Current setup\n%s\n' "$TOK" >"$W/raw/pages/cam.md"
g raw add -A
g raw commit -q -m "a camera topic with a page that fails today's checks"
g raw push -q origin dev
t A sync
t A topic rename cam camera
[ "$RC" = 1 ] && [ -f "$W/A/pages/cam.md" ] && [ ! -f "$W/A/pages/camera.md" ] && clean_copy A && ok "S18b a refused rename leaves the page in place and nothing staged" || no "S18b ($RC)"
g A rm -q --cached pages/lan.md
rm -f "$W/A/pages/lan.md"
t A checkin pages/lan.md --why "The page goes; it was taken out of the index by hand."
confirm A
[ "$RC" = 0 ] && ! onremote pages/lan.md && ok "S18c a page removed from the index can still be checked in as removed" || no "S18c ($RC)"
git init -q -b main "$W/NR"
mkdir -p "$W/NR/lists"
printf -- '- home: The house.\n' >"$W/NR/lists/area.md"
g NR add lists
g NR -c user.name=x -c user.email=x@example.invalid commit -q -m start
t NR init --host nr
r1=$RC
t NR init --host nr --owner owner@example.invalid --timezone Asia/Taipei
[ "$r1" = 1 ] && [ "$RC" = 0 ] && has "Wrote topictree.yaml" && has "no remote" && grep -q -x 'timezone: Asia/Taipei' "$W/NR/topictree.yaml" && [ "$(g NR log -1 --format=%s)" = "init nr: topictree.yaml" ] && clean_copy NR &&
	ok "S18d0 init in a repository without topictree.yaml needs --owner, then writes and commits the file" || no "S18d0 ($r1 $RC)"
t NR init --host nr --owner other@example.invalid
[ "$RC" = 1 ] && has "changes nothing in it" && ok "S18d1 init with --owner where topictree.yaml exists is refused" || no "S18d1 ($RC)"
# A git repository that topictree init did not set up, at the store folder's path, is
# not turned into a store unless its remote is named: a mistyped copy path cannot touch another project.
git init -q -b main "$W/other18"
printf 'code\n' >"$W/other18/code.txt"
g other18 add code.txt
g other18 -c user.name=x -c user.email=x@example.invalid commit -q -m "a project"
git init -q --bare -b main "$W/other18.git"
g other18 remote add origin "$W/other18.git"
g other18 push -q origin main
h0=$(g other18 rev-parse HEAD)
t other18 init --host o8 --branch main --owner owner@example.invalid --timezone Asia/Taipei
[ "$RC" = 1 ] && has "did not set up" && [ "$(g other18 rev-parse HEAD)" = "$h0" ] && [ ! -e "$W/other18/topictree.yaml" ] && [ ! -e "$W/other18/.git/hooks/pre-commit" ] &&
	[ "$(git -C "$W/other18.git" rev-parse main)" = "$h0" ] &&
	ok "S18d1b init without --remote leaves another project's clone alone" || no "S18d1b ($RC)"
# Two machines set up a store that has no topictree.yaml: the one that is
# behind takes in the other's file and writes none of its own.
git init -q -b dev "$W/nt18"
printf '# A store without settings yet\n' >"$W/nt18/README.md"
g nt18 add README.md
g nt18 -c user.name=x -c user.email=x@example.invalid commit -q -m start
git init -q --bare -b dev "$W/nt18.git"
g nt18 push -q "$W/nt18.git" dev
t P18 init --host p8 --remote "$W/nt18.git" --branch dev
r1=$RC
t Q18 init --host q8 --remote "$W/nt18.git" --branch dev --owner owner@example.invalid --timezone Asia/Taipei
r2=$RC
t P18 init --host p8 --remote "$W/nt18.git" --branch dev --owner owner@example.invalid --timezone Asia/Taipei
[ "$r1" = 1 ] && [ "$r2" = 0 ] && [ "$RC" = 0 ] && has "arrived from the remote meanwhile" &&
	[ "$(g P18 rev-parse HEAD)" = "$(git -C "$W/nt18.git" rev-parse dev)" ] && [ "$(git -C "$W/nt18.git" log --format=%s dev | grep -c '^init ')" = 1 ] &&
	ok "S18d2 init on a copy that is behind takes in the topictree.yaml another machine wrote, and writes none" || no "S18d2 ($r1 $r2 $RC)"
t R18 init --host r8 --remote "$W/nt18.git" --branch dev --owner owner@example.invalid
[ "$RC" = 1 ] && has "Leave --owner and --timezone out. The clone is left there; run topictree init again without them." && [ -d "$W/R18/.git" ] &&
	ok "S18d3 init --owner refused on a store that has settings says the clone it made is left there" || no "S18d3 ($RC)"
git init -q --bare -b dev "$W/empty53.git"
t E53 init --host e53 --remote "$W/empty53.git" --branch dev --owner owner@example.invalid --timezone Asia/Taipei
[ "$RC" = 0 ] && [ "$(git -C "$W/empty53.git" rev-list --count dev 2>/dev/null)" = 1 ] && git -C "$W/empty53.git" cat-file -e dev:topictree.yaml 2>/dev/null &&
	[ "$(g E53 rev-parse HEAD)" = "$(git -C "$W/empty53.git" rev-parse dev)" ] && has "pushed." && ! has "could not" &&
	ok "S18d4 init on a remote that holds no branch makes the store's first commit, its settings, and pushes it" || no "S18d4 ($RC)"
git init -q --bare -b dev "$W/empty53b.git"
t F53 init --host f53 --remote "$W/empty53b.git" --branch dev
r1=$RC
t F53 init --host f53 --remote "$W/empty53b.git" --branch dev --owner owner@example.invalid --timezone Asia/Taipei
[ "$r1" = 1 ] && [ "$RC" = 0 ] && [ "$(git -C "$W/empty53b.git" rev-list --count dev 2>/dev/null)" = 1 ] && has "pushed." &&
	ok "S18d5 init run again on a remote still without a branch, after a refusal, makes and pushes the first commit" || no "S18d5 ($r1 $RC)"
tw "A local topic." NR topic add local --under home
[ "$RC" = 0 ] && has "no remote" && ok "S18d a copy with no remote says nothing is pushed" || no "S18d ($RC)"
lf0=$(cat "$W/A/.git/topictree/last-fetch")
sleep 1
STALE=99999
t A now lan
STALE=
[ "$RC" = 0 ] && [ "$(cat "$W/A/.git/topictree/last-fetch")" = "$lf0" ] && ok "S18e a read within the refresh interval does not fetch" || no "S18e"

echo "== S20 fixes after the second review"
t C init --host cc --remote "$W/remote.git" --branch dev
t D init --host dd --remote "$W/remote.git" --branch dev
tw "Old camera." C topic add oldcam --under home
mkdir -p "$W/C/pages" "$W/D/pages"
printf '# Old camera\n\n## Current setup\nOld.\n' >"$W/C/pages/oldcam.md"
t C checkin pages/oldcam.md --why "Old camera page."
tw "Porch camera." C topic add porchcam --under home
t D sync
printf '# Porch camera\n\n## Current setup\nNew.\n' >"$W/D/pages/porchcam.md"
t D checkin pages/porchcam.md --why "Porch camera page, made on D."
STALE=99999
t C topic merge oldcam porchcam
STALE=
[ "$RC" = 1 ] && has "both exist" && grep -q "New." "$W/C/pages/porchcam.md" && clean_copy C && ok "S20a a copy that has not fetched sees a page that just arrived before merging topics" || no "S20a ($RC)"
tw "Shed camera." D topic add shedcam --under home
printf '# Shed camera\n\n## Current setup\nShed.\n' >"$W/D/pages/shedcam.md"
t D checkin pages/shedcam.md --why "Shed camera page."
STALE=99999
t C topic rename shedcam yardcam
STALE=
[ "$RC" = 0 ] && [ -f "$W/C/pages/yardcam.md" ] && [ ! -f "$W/C/pages/shedcam.md" ] && ok "S20b a copy that has not fetched still moves the page when renaming" || no "S20b ($RC)"
git init -q -b feature "$W/proj"
printf '#!/bin/sh\nexit 0\n' >"$W/proj/.git/hooks/pre-commit"
chmod +x "$W/proj/.git/hooks/pre-commit"
printf 'int main(void) { return 0; }\n' >"$W/proj/main.c"
cp "$W/proj/.git/hooks/pre-commit" "$W/proj.hook.before"
t proj topic list
r1=$RC
t proj init --host pp
r2=$RC
[ "$r1" = 1 ] && has "has no topictree.yaml" && [ "$r2" = 1 ] && cmp -s "$W/proj/.git/hooks/pre-commit" "$W/proj.hook.before" && [ -z "$(g proj config --local --get core.hooksPath)" ] && [ -z "$(g proj config --local --get topictree.host)" ] && [ ! -e "$W/proj/topictree.yaml" ] && ok "S20c a wrong copy path changes nothing in that repository" || no "S20c ($r1 $r2)"
DIE=after-place
tw "Killed, then git's index lock left behind." C add note --topic porchcam
DIE=""
: >"$W/C/.git/index.lock"
tw "A write while the lock file is there." C add note --topic porchcam
r1=$RC
t C status
r2=$RC
s2=$OUT
rm -f "$W/C/.git/index.lock"
tw "After the lock file is gone." C add note --topic porchcam
[ "$r1" = 1 ] && printf '%s\n' "$s2" | grep -q "index lock" && [ "$RC" = 0 ] && has "left by an interrupted call" && ok "S20d a repair that cannot finish keeps its journal; it finishes once the cause is gone" || no "S20d ($r1 $RC)"
t C log porchcam
has "Killed, then git's index lock left behind." && ok "S20e the killed call's record was committed by the repair" || no "S20e"
tw "Every week." C add task --title "Water the plants" --topic porchcam --date 2026-11-01
TW=$(idtask)
tw "Watered." C update "$TW" --set state=done
tw "Every week." C add task --title "Water the plants" --topic porchcam
[ "$RC" = 0 ] && ok "S20f a recurring task can be added again after it was closed" || no "S20f ($RC)"
t C init --host cc --remote "$W/other.git"
[ "$RC" = 1 ] && has "does not change it" && ok "S20g init with another remote URL refused" || no "S20g ($RC)"
g raw pull -q origin dev
printf 'lower-case trailer\n' >>"$W/raw/README.md"
g raw commit -q -am "README via a squash merge" -m "Co-authored-by: Claude <noreply@anthropic.com>"
g raw push -q origin dev
tw "After a lower-case trailer." C add note --topic porchcam
[ "$RC" = 0 ] && ! has "ALERT" && ok "S20h a lower-case attribution trailer raises no alert" || no "S20h"
g C push -q origin HEAD:refs/heads/other 2>/dev/null
g C tag -a t1 -m "a tag" 2>/dev/null
g C push -q origin t1 2>/dev/null
! git -C "$W/remote.git" rev-parse -q --verify refs/heads/other >/dev/null && ! git -C "$W/remote.git" rev-parse -q --verify refs/tags/t1 >/dev/null && ok "S20i the pre-push hook refuses other branches and tags" || no "S20i"
mkdir -p "$W/nogit"
ln -s "$(command -v uname)" "$W/nogit/uname" # a link: macOS kills a copied system binary
OUT=$(PATH="$W/nogit" TT_STORE_DIR="$W/C" /bin/sh "$TT" topic list 2>&1 </dev/null)
RC=$?
show C
has "git is not installed" && ok "S20j without git, topictree says so" || no "S20j"
printf '# Gate\n\n## Current setup\nC wrote this.\n' >"$W/C/pages/porchcam.md"
printf '# Gate\n\n## Current setup\nD wrote this.\n' >"$W/D/pages/porchcam.md"
t D sync
t C checkin pages/porchcam.md --why "C's version."
t D checkin pages/porchcam.md --why "D's version."
[ "$RC" = 3 ] && has "stopped on a conflict in pages/porchcam.md" && has "Run topictree resolve" && [ -z "$(g D status --porcelain --untracked-files=no)" ] && [ ! -f "$W/D/.git/MERGE_HEAD" ] &&
	ok "S20k a page changed on two copies: exit 3, the file in conflict and topictree resolve named, nothing left in progress" || no "S20k ($RC)"

echo "== S21 page citation marks and warnings; import is not in this version"
git init -q --bare -b main "$W/imp.git"
g seed push -q "$W/imp.git" main:dev
t E init --host ee --remote "$W/imp.git" --branch dev
t F init --host ff --remote "$W/imp.git" --branch dev
tw "Home network." E topic add net --under home
h0=$(g E rev-parse HEAD)
t E import check "$W/batches"
[ "$RC" = 1 ] && has "unknown command 'import'; see topictree help" && [ "$(g E rev-parse HEAD)" = "$h0" ] && clean_copy E && ok "S21a import is no command of this version: an unknown command, as any name that never existed" || no "S21a ($RC)"
tw "Robot vacuum in the living room." E topic add vacuum --under home
tw "$(DEC "The vacuum never mops the rug." "不要拖地毯")" E add decision --topic vacuum
DID=$(idof)
mkdir -p "$W/E/pages"
{
	printf '# Robot vacuum\n\n## What it is\nA robot vacuum with a mopping pad.\n\n## Rules and limits\n'
	printf -- '- Never mop the rug (%s).\n' "$DID"
} >"$W/E/pages/vacuum.md"
t E checkin pages/vacuum.md --why "The vacuum's page."
t F now vacuum
has "The vacuum never mops the rug." && has "Never mop the rug ($DID)" && ok "S21h seen from another copy: the decision and the page that cites it" || no "S21h"
tw "$(DEC "The vacuum may mop the rug on the lowest setting." "低速可以拖地毯")" E add decision --topic vacuum --replaces "$DID"
DNEW=$(idof)
has "Pages that cite $DID: pages/vacuum.md" && ok "S21r replacing a cited decision names the page" || no "S21r"
t E now vacuum
has "[!! $DID was replaced by $DNEW]" && has "1 line(s) of the page cite" && ok "S21s now marks the page line that cites the replaced decision" || no "S21s"
tw "Empty it after each run." E add task --title "Empty the dust bin" --topic vacuum
TV=$(idtask)
{
	printf '# Robot vacuum\n\n## What it is\nA robot vacuum.\n\n## Rules and limits\n'
	printf -- '- Never mop the rug (%s).\n' "$DID"
	printf -- '- Mop the rug only on the lowest setting (%s).\n' "$DNEW"
	printf -- '- The old schedule: 20260101-000000-zz-0000.\n'
	printf -- '- Its dock moves with the task %s.\n' "$TV"
} >"$W/E/pages/vacuum.md"
t E checkin pages/vacuum.md --why "The rug rule changed."
[ "$RC" = 0 ] && has "cites $DID, which was replaced by $DNEW" && has "cites 20260101-000000-zz-0000, which is neither a record nor a page" && ok "S21t checkin pages/warns.md about a replaced and an unknown citation" || no "S21t ($RC)"
[ "$RC" = 0 ] && [ -n "$TV" ] && ! has "cites $TV" && ok "S21v a page citing a task's id is not warned about: a page's id may be cited" || no "S21v ($RC)"
{
	printf '# Robot vacuum\n\n## What it is\nA robot vacuum.\n\n## Rules and limits\n'
	printf -- '- Mop the rug on any setting (%s).\n' "$DNEW"
} >"$W/E/pages/vacuum.md"
t E checkin pages/vacuum.md --why "Reworded."
[ "$RC" = 0 ] && has "that cites $DNEW, a decision in force, was changed or removed" && ok "S21u checkin pages/warns.md when an entry citing a decision in force changes" || no "S21u ($RC)"
printf '%s\n' '- The dock is under the stairs.' >>"$W/E/pages/vacuum.md"
t E now vacuum
[ "$RC" = 0 ] && has "checked in " && has "shown with an edit that is not checked in" && has "The dock is under the stairs." && ok "S21x now says the topic page it shows holds an edit not checked in" || no "S21x ($RC)"
printf -- '---\nid: 20260601-120000-ee-0a0b\nstate: todo\ntopic: vacuum\n---\n# Clean the brushes\n\n## Log\n' >"$W/E/tasks/2026-06-01 Clean the brushes.md"
printf -- '- Its brushes: task 20260601-120000-ee-0a0b.\n' >>"$W/E/pages/vacuum.md"
t E checkin "tasks/2026-06-01 Clean the brushes.md" pages/vacuum.md --why "The brushes' task."
[ "$RC" = 0 ] && has "Checked in" && ! has "cites 20260601-120000-ee-0a0b" && ok "S21y a page citing a task checked in with it is not warned about" || no "S21y ($RC)"
{
	printf '# Robot vacuum\n\n## What it is\nA robot vacuum.\n\n## Current setup\n'
	printf -- '- Set up as decided in %s.\n' "$DID"
	printf '\n## Rules and limits\n'
	printf -- '- Mop the rug on any setting (%s).\n' "$DNEW"
} >"$W/E/pages/vacuum.md"
t E checkin pages/vacuum.md --why "A setup line."
export TT_BUDGET=100
t E now vacuum
unset TT_BUDGET
has "too long" && has "0 of them are in the parts shown below" && ok "S21w over the budget, a marked line outside the parts shown is not claimed as shown" || no "S21w"

echo "== S22 commit messages by the convention; the session field; sync merges; init's rules; the placement warning; no downgrade"
msg() { MSG=$(g "$1" log -1 --format=%B "${2:-HEAD}"); printf '%s\n' "$MSG" | sed "s/^/    [msg] /"; }
mhas() { printf '%s\n' "$MSG" | grep -q -x -F -e "$1"; }
git clone -q --bare -b main "$W/seed" "$W/c22.git"
t ca init --host ca --remote "$W/c22.git" --branch main
[ "$RC" = 0 ] && ! has "Permission rules" && ! has "Bash(topictree" && ok "S22a init prints no Claude Code rules (init --claude merges them)" || no "S22a ($RC)"
SID=0123abcd
tw "The study's shared printer." ca topic add printer --under office
msg ca
mhas "topic add printer: The study's shared printer" && mhas "Op: topic add" && mhas "Topic: printer" && mhas "Session: 0123abcd" && mhas "Written-by: topictree" && ok "S22b topic add: title, Op, Topic, Session, Written-by" || no "S22b"
tw "$(DEC 'The printer keeps a static address.' '「固定位址」')" ca add decision --topic printer
D1=$(idof)
g ca config commit.cleanup strip
tw "$(DEC 'The router reserves the printer address.' '「改用保留位址」')" ca add decision --topic printer --replaces "$D1"
R2=$(relof)
g ca config --unset commit.cleanup
msg ca
mhas "decide printer (replaces): The router reserves the printer address" && mhas "Replaces: $D1 The printer keeps a static address" && mhas "## Words" && mhas "「改用保留位址」" && mhas "Record: $R2" && mhas "Op: decide" && grep -q '^session: 0123abcd$' "$W/ca/$R2" && ok "S22c decide: the whole text with ## Words even under commit.cleanup=strip, Replaces with the old statement, Record, the session field" || no "S22c"
tw "On the router's page." ca add task --title "Reserve an address for the printer on the router" --topic printer
T1=$(idtask)
tw "In its manual." ca add task --title "Find the router's reservation page" --topic printer --parent "$T1"
T2=$(idtask)
msg ca
mhas "add task printer: Find the router's reservation page" && mhas "Op: add" && grep -q -x "parent: $T1" "$W/ca/tasks/"*" Find the router's reservation page.md" && ok "S22d add task with a parent" || no "S22d"
tw "Half way there." ca update "$T1" --set state=waiting --set owner=owner
msg ca
mhas "$(printf '%s' "update task printer (waiting): Reserve an address for the printer on the router" | cut -c1-71)…" && mhas "Half way there." && mhas "Op: update" && ok "S22e update --set state=: the state in the title, cut at 72 characters" || no "S22e"
tw "Looked at the router's manual." ca entry "$T1"
msg ca
mhas "entry task printer: Looked at the router's manual" && mhas "Op: entry" && ok "S22e2 an entry that sets no state has none in its title" || no "S22e2"
tw "Reserved on the router." ca update "$T1" --set state=done
msg ca
mhas "close task printer: Reserve an address for the printer on the router" && mhas "Op: update" && ok "S22f closing a task names the task it closes" || no "S22f"
tw "Not needed any more." ca update "$T2" --set state=dropped
msg ca
mhas "drop task printer: Find the router's reservation page" && mhas "Op: update" && ok "S22g a task set to dropped reads drop task" || no "S22g"
tw "Moved the printer to the reserved address.
The static setting kept failing after power cuts." ca add note --topic printer
N1=$(idof)
msg ca
mhas "note printer: Moved the printer to the reserved address" && mhas "The static setting kept failing after power cuts." && mhas "Op: note" && ok "S22h note: the first line in the title, the whole text in the body" || no "S22h"
tw "The reservation is on the router, not the access point." ca fix "$N1"
msg ca
mhas "fix printer: Moved the printer to the reserved address" && mhas "Corrects: $N1 Moved the printer to the reserved address" && mhas "Op: fix" && ok "S22i fix names the record it corrects" || no "S22i"
tw "The study's laser printer." ca topic update printer
msg ca
mhas "topic update printer: The study's laser printer" && mhas "Op: topic update" && ok "S22j topic update" || no "S22j"
mkdir -p "$W/ca/pages"
printf '# Printer\n\n## What it is\nThe study printer.\n' >"$W/ca/pages/printer.md"
t ca checkin pages/printer.md --why "First version."
msg ca
mhas "checkin pages/printer.md: First version" && mhas "Op: checkin" && mhas "Topic: printer" && [ "$(g ca show --name-only --format= HEAD | wc -l | tr -d ' ')" = 2 ] && ok "S22k checkin of a page: the why in the title; the page and its change record in one commit" || no "S22k"
t ca topic rename printer office-printer
msg ca
mhas "topic rename printer -> office-printer" && mhas "Topic: printer" && mhas "Topic: office-printer" && mhas "Op: topic rename" && ok "S22l topic rename: both names in the title and as Topic lines" || no "S22l"
rm "$W/ca/pages/office-printer.md"
t ca checkin pages/office-printer.md --why "Folded into another page."
confirm ca
msg ca
mhas "checkin pages/office-printer.md (removed): Folded into another page" && mhas "Op: checkin" && ok "S22m a removed page's commit says removed" || no "S22m"
t ca log office-printer
has "[session 0123abcd]" && ok "S22n topictree log shows the session" || no "S22n"
SID=
tw "Written outside a session." ca add note --topic office-printer
R3=$(relof)
msg ca
! mhas "Session: 0123abcd" && ! printf '%s\n' "$MSG" | grep -q '^Session:' && ! grep -q '^session:' "$W/ca/$R3" && ok "S22o no session id: no session field and no Session line" || no "S22o"
t cb init --host cb --remote "$W/c22.git" --branch main
g cb remote set-url origin "$W/nowhere.git"
tw "Written on cb while it was offline." cb add note --topic office-printer
r1=$RC
g cb remote set-url origin "$W/c22.git"
tw "Written on ca meanwhile." ca add note --topic office-printer
SID=0123abcd
t cb sync
SID=
msg cb
[ "$r1" = 3 ] && mhas "sync cb: merge 1 commit from origin/main" && mhas "- note office-printer: Written on ca meanwhile" && mhas "Op: sync" && mhas "Session: 0123abcd" && mhas "Written-by: topictree" && [ "$(g cb rev-parse HEAD)" = "$(git -C "$W/c22.git" rev-parse main)" ] && ok "S22p a sync that has to merge says how many commits came in, lists them, and names the session" || no "S22p ($r1 $RC)"
DIE=after-place
tw "An interrupted note." ca add note --topic office-printer
DIE=
t ca sync
MSG=$(g ca log -1 --format=%B --grep="An interrupted note")
mhas "note office-printer: An interrupted note" && mhas "Committed by a later topictree call; the call that wrote this record was interrupted." && mhas "Op: note" && ok "S22q a repaired write keeps its message and says a later call finished it" || no "S22q"
tw "It belongs to the office as a whole." ca refile "$N1" --topic office --also home
msg ca
mhas "refile office: Moved the printer to the reserved address" && mhas "Refiles: $N1 Moved the printer to the reserved address" && mhas "Op: refile" && [ "$(printf '%s\n' "$MSG" | grep '^Topic: ' | tr '\n' ' ')" = "Topic: office Topic: home Topic: office-printer " ] && ok "S22r a refile: the topic it sets in the title, then its also: values and the topic it replaces as Topic lines" || no "S22r"
GD=$(g cb rev-parse --absolute-git-dir)
printf '9.9.9 0000 test\n' >"$GD/topictree/binary-version"
printf '# a newer version wrote this shim\n' >>"$GD/hooks/pre-commit"
t cb status
grep -q 'a newer version wrote this shim' "$GD/hooks/pre-commit" && grep -q '^9.9.9 ' "$GD/topictree/binary-version" && ok "S22s an older call leaves a newer version's binary copy and hook shims alone" || no "S22s"
has "the store folder's hooks run topictree 9.9.9" && ok "S22s2 topictree status says the store folder's hooks run another version" || no "S22s2"
t cb init --host cb
[ "$RC" = 0 ] && grep -q 'a newer version wrote this shim' "$GD/hooks/pre-commit" && grep -q "^$VER " "$GD/topictree/binary-version" && ok "S22s3 topictree init installs its own version over a newer one (a rollback on purpose), and leaves a hook file someone has added to as it is" || no "S22s3 ($RC)"
printf '0.0.1 0000 test\n' >"$GD/topictree/binary-version"
printf '# an older version wrote this shim\n' >>"$GD/hooks/pre-commit"
t cb status
grep -q 'an older version wrote this shim' "$GD/hooks/pre-commit" && grep -q "^$VER " "$GD/topictree/binary-version" && ok "S22t a call replaces an older version's binary copy and leaves the hook files as they are" || no "S22t"
printf '# Office printer\n\n## What it is\nEdited by hand.\n' >"$W/ca/pages/office-printer.md"
g ca add pages/office-printer.md
g ca commit -q -m "a hand edit in the store folder"
tw "After a hand commit." ca add note --topic office-printer
[ "$RC" = 0 ] && [ "$(git -C "$W/c22.git" log -1 --format=%s main~1)" = "a hand edit in the store folder" ] &&
	ok "S22u a hand commit in the store folder that passes the checks is pushed with the next write" || no "S22u ($RC)"
# The placement warning, from the command itself in an agent's shell: the
# working directory the call starts in, compared with the store folder.
place22() { OUT=$(cd "$2" && CLAUDECODE=1 TT_STORE_DIR="$1" TT_STALE=999999 $TSH "$TT" topic list 2>&1 </dev/null); }
mkdir -p "$W/place/ca.worktrees/x" "$W/place/other" "$W/ca-x"
ln -s "$W/ca" "$W/place/link"
place22 "$W/ca" "$W/ca/pages"
has "WARNING (TopicTree)" && has "lies inside it" && ok "S22v an agent's call warns when its working directory lies inside the store folder" || no "S22v"
place22 "$W/ca" "$W"
has "WARNING (TopicTree)" && has "contains the store folder" && ok "S22w and when it contains the folder" || no "S22w"
place22 "$W/ca" "$W/place/link"
has "WARNING (TopicTree)" && ok "S22x a symbolic link to the folder is resolved first" || no "S22x"
place22 "$W/ca" "$W/place/ca.worktrees/x"
r1=$OUT
place22 "$W/ca" "$W/ca-x"
r2=$OUT
OUT=$(cd "$W/ca/pages" && TT_STORE_DIR="$W/ca" TT_STALE=999999 $TSH "$TT" topic list 2>&1 </dev/null)
case "$r1$r2$OUT" in *WARNING*) no "S22y" ;; *) ok "S22y no warning for a sibling, even one whose name starts with the folder's, nor outside an agent's shell" ;; esac
tw "The front door keypad." cb topic add pin --under home
tw "1234 is no longer the code; changed today." cb add note --topic pin
r1=$RC
msg cb
[ "$r1" = 0 ] && mhas "note pin" && mhas "1234 is no longer the code; changed today." && ok "S22z a title that would fail the pattern check keeps only the operation and the topic, and the push goes through" || no "S22z ($r1)"
git clone -q -b main "$W/c22.git" "$W/hand22"
cfg hand22
printf '# TopicTree data\n\nChanged by hand.\n' >"$W/hand22/README.md"
g hand22 commit -q -am "pin: 1234 in a hand-made title"
g cb config merge.log true
g cb config merge.verifySignatures true
g cb remote set-url origin "$W/nowhere.git"
tw "Written on cb offline again." cb add note --topic pin
g cb remote set-url origin "$W/c22.git"
g hand22 push -q origin main
t cb sync
r1=$RC
msg cb
last=$(printf '%s\n' "$MSG" | sed '/^$/d' | tail -n 1)
[ "$r1" = 0 ] && has "ALERT" && mhas "- (a title left out: it fails the pattern check)" && [ "$last" = "Written-by: topictree" ] && [ "$(g cb rev-parse HEAD)" = "$(git -C "$W/c22.git" rev-parse main)" ] && ok "S22z2 under merge.log and merge.verifySignatures, a merge leaves out an arriving title that fails the check, ends with its trailers, and pushes" || no "S22z2 ($r1)"
g cb config --unset merge.log
g cb config --unset merge.verifySignatures

echo "== S23 worktrees, topictree git, the whole-tree check, pull requests through gh, the folder's key"
# The remote's address looks like GitHub's; git reads and writes the bare repository instead.
git init -q --bare -b main "$W/c23.git"
g seed push -q "$W/c23.git" main main:dev
mkdir -p "$W/bin"
cat >"$W/bin/gh" <<GHEOF
#!/bin/sh
printf '%s\n' "\$*" >>"$W/gh.log"
pwd >>"$W/gh.dirs"
case "\$*" in
*--json*) if [ -f "$W/gh-base" ]; then cat "$W/gh-base"; else echo dev; fi ;;
"pr create"*) echo "https://github.com/o/r/pull/1" ;;
"pr list"*) printf '1\tREADME: add a line\tww/fix-readme\tOPEN\n' ;;
"pr view"*) printf 'title:\tREADME: add a line\nstate:\tOPEN\n--\nAdds a line.\n' ;;
esac
GHEOF
chmod +x "$W/bin/gh"
# Accepts any key: stands in for an SSH command set in the environment.
cat >"$W/bin/ssh-any" <<SSHEOF
#!/bin/sh
for a in "\$@"; do last=\$a; done
case "\$last" in
git-upload-pack*) exec git upload-pack "$W/c23.git" ;;
git-receive-pack*) exec git receive-pack "$W/c23.git" ;;
esac
exit 1
SSHEOF
chmod +x "$W/bin/ssh-any"
# A stand-in for GitHub over SSH: it accepts a key listed in gh-keys, for writing when marked rw.
cat >"$W/bin/ssh" <<SSHEOF
#!/bin/sh
key=
while [ \$# -gt 0 ]; do
	case \$1 in
	-i) key=\$2; shift 2 ;;
	-o | -p | -F) shift 2 ;;
	*) break ;;
	esac
done
shift
pub=\$(cut -d' ' -f1,2 "\$key.pub" 2>/dev/null)
[ -n "\$pub" ] && grep -q -F -e "\$pub" "$W/gh-keys" 2>/dev/null || { echo "git@github.com: Permission denied (publickey)." >&2; exit 255; }
case "\$*" in
git-upload-pack*) exec git upload-pack "$W/c23.git" ;;
git-receive-pack*) grep -q -F -e "\$pub rw" "$W/gh-keys" || { echo "ERROR: The key you are authenticating with has been marked as read only." >&2; exit 1; }
	exec git receive-pack "$W/c23.git" ;;
esac
exit 1
SSHEOF
chmod +x "$W/bin/ssh"
mkrec() { # folder kind hex text [header lines]: a record written by hand, as the data README says; sets REL
	mf=$1
	mk=$2
	mx=$3
	mt=$4
	shift 4
	# The store's local time (the seed's zone), without an offset.
	now=$(TZ=Asia/Taipei date +%Y%m%d%H%M%S)
	mts=$(printf '%s' "$now" | sed 's/^\(........\)\(......\)$/\1-\2/')
	mtm=$(printf '%s' "$now" | sed 's/^\(....\)\(..\)\(..\)\(..\)\(..\)\(..\)$/\1-\2-\3T\4:\5:\6/')
	mym=$(printf '%s' "$now" | sed 's/^\(....\)\(..\).*/\1-\2/')
	mdd=$(printf '%s' "$now" | sed 's/^......\(..\).*/\1/')
	MID="$mts-ww-$mx"
	REL="records/$mym/$mdd/$MID.md"
	mkdir -p "$mf/records/$mym/$mdd"
	{
		printf -- '---\nid: %s\ntime: %s\nkind: %s\nhost: ww\n' "$MID" "$mtm" "$mk"
		for l in "$@"; do printf '%s\n' "$l"; done
		printf -- '---\n%s\n' "$mt"
	} >"$mf/$REL"
}
WT="$W/W23.worktrees/fix-readme"
t W23 init --host ww --remote "$W/c23.git" --branch dev
g W23 config remote.origin.url https://github.com/o/r.git
g W23 config url."$W/c23.git".insteadOf https://github.com/o/r.git
tw "Home network: router and switches." W23 topic add network --under home
[ "$RC" = 0 ] && ok "S23a0 a copy whose remote reads as GitHub's" || no "S23a0 ($RC)"
t W23 worktree add fix-readme
[ "$RC" = 0 ] && [ -d "$WT" ] && [ "$(git -C "$WT" symbolic-ref --short HEAD)" = ww/fix-readme ] &&
	[ "$(git -C "$WT" rev-parse HEAD)" = "$(git -C "$W/c23.git" rev-parse dev)" ] && ok "S23a worktree add: beside the folder, on branch <host>/<name>, made from the remote's dev" || no "S23a ($RC)"
t W23 worktree add main
r1=$RC
t W23 worktree add fix-readme
[ "$r1" = 1 ] && [ "$RC" = 1 ] && ok "S23a2 a reserved or taken worktree name is refused" || no "S23a2 ($r1 $RC)"
printf '\nA line added by hand.\n' >>"$WT/README.md"
[ -z "$(g W23 config --local --get user.name)" ] && [ -z "$(g W23 config --local --get user.email)" ] &&
	ok "S23b the store folder's config holds no git identity: TopicTree sets its own on each of its commits" || no "S23b"
t W23 git -w fix-readme commit -m 'README: add a line'
msg=$(git -C "$WT" log -1 --format=%B)
[ "$RC" = 0 ] && [ "$(git -C "$WT" log -1 --format=%s)" = "README: add a line" ] && ! printf '%s\n' "$msg" | grep -q "Written-by" &&
	[ "$(git -C "$WT" log -1 --format=%an)" = hand ] && ok "S23c a layout change: the summary as its title, the machine's identity, no Written-by" || no "S23c ($RC)"
mkrec "$WT" note a001 "Router firmware checked by hand." "topic: network"
NOTE=$REL
t W23 git -w fix-readme commit
msg=$(git -C "$WT" log -1 --format=%B)
[ "$RC" = 0 ] && [ "$(git -C "$WT" log -1 --format=%s)" = "note network: Router firmware checked by hand" ] &&
	printf '%s\n' "$msg" | grep -q -x "Op: note" && printf '%s\n' "$msg" | grep -q -x "Topic: network" &&
	printf '%s\n' "$msg" | grep -q -x "Record: $NOTE" && ! printf '%s\n' "$msg" | grep -q "Written-by" && ok "S23d a hand record: its title and lines from the record, by the convention" || no "S23d ($RC)"
mkrec "$WT" note a002 "Switch firmware checked by hand." "topic: network"
R2=$REL
mkrec "$WT" note a003 "Access point firmware checked by hand." "topic: network"
R3=$REL
t W23 git -w fix-readme commit
r1=$RC
o1=$OUT
t W23 git -w fix-readme commit -- "$R2"
r2=$RC
t W23 git -w fix-readme commit -- "$R3"
[ "$r1" = 1 ] && printf '%s\n' "$o1" | grep -q "one operation per commit" && [ "$r2" = 0 ] && [ "$RC" = 0 ] && clean_copy W23.worktrees/fix-readme && ok "S23e two records at once are refused; one at a time with -- <path> goes in" || no "S23e ($r1 $r2 $RC)"
mkdir -p "$WT/pages"
printf '# Network\n\n## What it is\nThe home network.\n' >"$WT/pages/network.md"
t W23 git -w fix-readme commit
r1=$RC
mkrec "$WT" change a004 "First page for the network." "topic: network" "page: pages/network.md"
t W23 git -w fix-readme commit
[ "$r1" = 1 ] && [ "$RC" = 0 ] && [ "$(git -C "$WT" log -1 --format=%s)" = "page network: First page for the network" ] &&
	[ "$(git -C "$WT" diff-tree --no-commit-id --name-only -r HEAD | sort | tr '\n' ' ')" = "pages/network.md $REL " ] && ok "S23f a page goes in only with its change record, in one commit" || no "S23f ($r1 $RC)"
t W23 check -w fix-readme
[ "$RC" = 0 ] && has "passes" && ok "S23g topictree check passes the branch as a whole" || no "S23g ($RC)"
t W23 git -w fix-readme push
[ "$RC" = 0 ] && [ "$(git -C "$W/c23.git" rev-parse ww/fix-readme 2>/dev/null)" = "$(git -C "$WT" rev-parse HEAD)" ] &&
	[ "$(git -C "$W/c23.git" rev-parse dev)" != "$(git -C "$WT" rev-parse HEAD)" ] && ok "S23h push: the worktree's branch goes to the remote, dev untouched" || no "S23h ($RC)"
OUT=$(git -C "$WT" push -q origin HEAD:refs/heads/dev 2>&1)
r1=$?
o1=$OUT
OUT=$(git -C "$WT" push -q origin HEAD:refs/tags/v1 2>&1)
r2=$?
o2=$OUT
OUT=$(git -C "$WT" push -q origin :refs/heads/ww/fix-readme 2>&1)
r3=$?
o3=$OUT
OUT=$(git -C "$WT" push -q -f origin HEAD~1:refs/heads/ww/fix-readme 2>&1)
r4=$?
o4=$OUT
OUT=$(git -C "$WT" push -q origin HEAD:refs/heads/zz/theirs 2>&1)
r5=$?
[ "$r1" != 0 ] && printf '%s\n' "$o1" | grep -q "does not push to dev" && [ "$r2" != 0 ] && printf '%s\n' "$o2" | grep -q "only branches" &&
	[ "$r3" != 0 ] && printf '%s\n' "$o3" | grep -q "may be deleted" && [ "$r4" != 0 ] && printf '%s\n' "$o4" | grep -q "fast-forward" &&
	[ "$r5" != 0 ] && has "only its own branches" && ok "S23i the worktree gate refuses dev, a tag, deleting an unmerged branch, a rewind and another machine's branch" || no "S23i ($r1 $r2 $r3 $r4 $r5)"
printf 'An edit without a check-in.\n' >>"$WT/pages/network.md"
git -C "$WT" commit -qam 'page edited by plain git, no change record'
OUT=$(git -C "$WT" push -q origin HEAD:refs/heads/ww/fix-readme 2>&1)
r1=$?
t W23 check -w fix-readme
[ "$r1" != 0 ] && printf '%s\n' "$OUT" | grep -q "change record" && [ "$RC" = 1 ] && ok "S23i2 a page changed without its change record is refused by the worktree gate and by topictree check" || no "S23i2 ($r1 $RC)"
git -C "$WT" reset -q --hard HEAD~1
ln -s /etc/hostname "$WT/lists/link.md"
t W23 git -w fix-readme commit -m 'a link'
r1=$RC
o1=$OUT
rm -f "$WT/lists/link.md"
[ "$r1" = 1 ] && printf '%s\n' "$o1" | grep -q "symbolic link" && clean_copy W23.worktrees/fix-readme && ok "S23i3 a symbolic link on one of TopicTree's paths is refused, and the refusal puts the index back" || no "S23i3 ($r1)"
t W23 init --host ww --gh /bin/sh
r1=$RC
TOPICTREE_GH="$W/bin/gh"
export TOPICTREE_GH
t W23 init --host ww
[ "$r1" = 1 ] && [ "$RC" = 0 ] && has "gh for topictree pr: $W/bin/gh (TOPICTREE_GH)" && ok "S23j0 no topictree option chooses the gh program; the user's variable or config file does" || no "S23j0 ($r1 $RC)"
tw "$(printf 'README and network notes\n\nAdds a line, notes and the first page.\n\n🤖 Written by an AI assistant (test).')" W23 pr create fix-readme
[ "$RC" = 0 ] && has "pull/1" && grep -q -F -e "pr create --repo github.com/o/r --base dev --head ww/fix-readme --title README and network notes --body-file" "$W/gh.log" &&
	! grep -q "merge" "$W/gh.log" && ! grep -q "worktrees" "$W/gh.dirs" && ok "S23j pr create: checked, pushed, gh on the folder's repository, run from the folder, base dev; nothing merged" || no "S23j ($RC)"
tw "$(printf 'x\n\nno disclosure')" W23 pr create fix-readme
has "disclosure line" && ok "S23j2 a description without the disclosure line is noted, not refused" || no "S23j2 ($RC)"
t W23 pr list
[ "$RC" = 0 ] && has "ww/fix-readme" && grep -q -F -e "pr list --repo github.com/o/r --base dev" "$W/gh.log" && ok "S23k pr list on the folder's repository and branch" || no "S23k ($RC)"
git -C "$W/c23.git" update-ref refs/pull/1/head "$(git -C "$WT" rev-parse HEAD)"
t W23 pr view 1
r1=$RC
o1=$OUT
git clone -q -b ww/fix-readme "$W/c23.git" "$W/bad23"
cfg bad23
printf 'changed\n' >>"$W/bad23/$NOTE"
g bad23 commit -qam 'a record changed in place'
g bad23 push -q origin HEAD:refs/pull/2/head
t W23 pr view 2
[ "$r1" = 0 ] && printf '%s\n' "$o1" | grep -q "advisory.*pass" && [ "$RC" = 0 ] && has "FAIL" && has "add-only" &&
	! git -C "$W/W23" rev-parse -q --verify refs/topictree/pr-2 >/dev/null && ok "S23l pr view: gh's text, then an advisory verdict on the pull request's commits" || no "S23l ($r1 $RC)"
tw "A note written in the folder meanwhile." W23 add note --topic network
t W23 git -w fix-readme pull
[ "$RC" = 0 ] && has "Merged dev into ww/fix-readme" && git -C "$WT" merge-base --is-ancestor "$(git -C "$W/c23.git" rev-parse dev)" HEAD && ok "S23m pull brings the configured branch into the worktree's branch" || no "S23m ($RC)"
t W23 git -w fix-readme merge --abort
r1=$RC
t W23 git -w fix-readme merge main
[ "$r1" = 1 ] && [ "$RC" = 1 ] && has "only the configured branch" && ok "S23m2 merge takes only the configured branch; --abort only a merge topictree began" || no "S23m2 ($r1 $RC)"
t W23 git -w fix-readme push
git clone -q -b dev "$W/c23.git" "$W/merge23"
cfg merge23
g merge23 merge -q --no-ff -m "Merge pull request #1 from o/ww/fix-readme" origin/ww/fix-readme
g merge23 push -q origin dev
t W23 worktree remove fix-readme
[ "$RC" = 0 ] && has "merged" && [ ! -d "$WT" ] && ! git -C "$W/c23.git" rev-parse -q --verify refs/heads/ww/fix-readme >/dev/null &&
	! g W23 rev-parse -q --verify refs/heads/ww/fix-readme >/dev/null && [ -z "$(g W23 config --get-regexp '^branch\.ww/fix-readme\.' 2>/dev/null)" ] &&
	ok "S23n worktree remove after the merge: the folder, the branch here and on the remote, and its settings go" || no "S23n ($RC)"
t W23 sync
printf '\n## Current setup\nOne router.\n' >>"$W/W23/pages/network.md"
tw "Added the current setup." W23 git commit
[ "$RC" = 0 ] && [ "$(g W23 log -1 --format=%s)" = "checkin pages/network.md: Added the current setup" ] && g W23 log -1 --format=%B | grep -q -x "Written-by: topictree" &&
	[ "$(git -C "$W/c23.git" rev-parse dev)" = "$(g W23 rev-parse HEAD)" ] && ok "S23o in the folder, topictree git commit checks the edited page in and pushes" || no "S23o ($RC)"
t W23 git log --oneline -3
r1=$RC
t W23 git status -s
r2=$RC
t W23 git log --output=/tmp/x
r3=$RC
t W23 git branch -D dev
r4=$RC
t W23 git diff --no-index a b
r5=$RC
t W23 git -c core.pager=sh log
r6=$RC
t W23 git merge
r7=$RC
t W23 git push
[ "$r1" = 0 ] && [ "$r2" = 0 ] && [ "$r3" = 1 ] && [ "$r4" = 1 ] && [ "$r5" = 1 ] && [ "$r6" = 1 ] && [ "$r7" = 1 ] && [ "$RC" = 0 ] && has "sync: " && ok "S23p reads pass; refused forms refused; in the folder push is a sync and merge is refused" || no "S23p ($r1 $r2 $r3 $r4 $r5 $r6 $r7 $RC)"
t W23 worktree add second
[ "$RC" = 0 ] && ! has "identity" && [ -z "$(g W23 config --local --get extensions.worktreeConfig)" ] && [ -z "$(g W23 config --local --get user.name)" ] &&
	ok "S23q0 a new worktree gets no identity of its own and the folder none: hand commits there carry the machine's" || no "S23q0 ($RC)"
printf 'more\n' >>"$W/W23.worktrees/second/README.md"
OUT=$(GIT_DIR="$W/A/.git" CLAUDE_CODE_SESSION_ID= TT_STORE_DIR="$W/W23" $TSH "$TT" git -w second status -s 2>&1 </dev/null)
case "$OUT" in *README.md*) ok "S23q GIT_DIR in the environment does not redirect topictree git" ;; *) no "S23q ($OUT)" ;; esac
OUT=$(cd "$W/W23.worktrees/second" && CLAUDE_CODE_SESSION_ID= TT_STORE_DIR="$W/W23" $TSH "$TT" git status -s 2>&1 </dev/null)
case "$OUT" in *README.md*) ok "S23q2 started inside a worktree, topictree git acts on that worktree" ;; *) no "S23q2 ($OUT)" ;; esac
git -C "$W/W23.worktrees/second" commit -qam 'work not merged'
printf 'not committed\n' >>"$W/W23.worktrees/second/README.md"
t W23 worktree remove second
r1=$RC
t W23 worktree remove second --force
[ "$r1" = 1 ] && [ "$RC" = 0 ] && has "not merged" && [ ! -d "$W/W23.worktrees/second" ] && g W23 rev-parse -q --verify refs/heads/ww/second >/dev/null && ok "S23r uncommitted changes need --force; an unmerged branch is kept" || no "S23r ($r1 $RC)"
t W23 status
[ "$RC" = 0 ] && has "branches with commits on no remote branch" && has "  ww/second (1 commit" && ok "S23r2 status lists the branch worktree remove kept, whose commit is on no remote branch" || no "S23r2 ($RC)"
t A setup key
[ "$RC" = 1 ] && has "GitHub remote" && ok "S23s setup key refuses a remote that is not GitHub's" || no "S23s ($RC)"
t W23 worktree add third
mkrec "$W/W23.worktrees/third" topic b001 "$(printf 'The wired network.\nA second line.')" "slug: lan" "under: home"
mkrec "$W/W23.worktrees/third" note b002 "A note on a topic that does not exist." "topic: nosuch"
t W23 git -w third commit -- "$REL"
r0=$RC
o0=$OUT
# The same record committed with the hooks skipped: the branch check is the
# second line.
git -C "$W/W23.worktrees/third" add -- "$REL"
git -C "$W/W23.worktrees/third" commit -q --no-verify -m 'note nosuch: committed with the hooks skipped' -- "$REL"
t W23 check -w third
[ "$r0" = 1 ] && printf '%s\n' "$o0" | grep -q "'nosuch' is not in the store's tree" && printf '%s\n' "$o0" | grep -q "Nothing committed" &&
	[ "$RC" = 1 ] && has "'nosuch' is not in the store's tree" &&
	ok "S23u a hand record on an unknown topic is refused at the commit, and by the branch check when the hooks were skipped" || no "S23u ($r0 $RC)"
t W23 worktree remove third --force
t W23 worktree add fourth
mkrec "$W/W23.worktrees/fourth" topic b003 "$(printf 'The wired network.\nA second line.')" "slug: lan" "under: home"
t W23 git -w fourth commit
[ "$RC" = 1 ] && has "a topic's description is one line" && ! has "page.." && ok "S23u2 a hand topic record of more than one line is refused at the commit" || no "S23u2 ($RC)"
t W23 worktree remove fourth --force
t W23 worktree add fifth
W5="$W/W23.worktrees/fifth"
mkrec "$W5" note b004 "A note in the fifth worktree." "topic: network"
t W23 git -w fifth commit
want=$(git -C "$W5" rev-parse HEAD)
git init -q "$W/other23"
cfg other23
g other23 commit -q --allow-empty -m 'another repository'
printf 'gitdir: %s/other23/.git\n' "$W" >"$W5/.git"
t W23 git -w fifth log --format=%H -1
r1=$RC
o1=$OUT
t W23 git -w fifth status -s
[ "$r1" = 0 ] && printf '%s\n' "$o1" | grep -q "$want" && [ "$(g other23 log --format=%s -1)" = "another repository" ] &&
	ok "S23v a worktree's .git file, rewritten to point elsewhere, is not followed: topictree uses the folder's own record of it" || no "S23v ($r1)"
printf 'gitdir: %s\n' "$(g W23 rev-parse --absolute-git-dir)/worktrees/fifth" >"$W5/.git"
tw "A note that moves dev on." W23 add note --topic network
t W23 git -w fifth pull
r1=$RC
git -C "$W5" -c user.name="TopicTree ww" -c user.email=ww@topictree.invalid commit -q --allow-empty -m 'a hand commit under the default identity of TopicTree'
t W23 git -w fifth push
[ "$r1" = 0 ] && [ "$(git -C "$W5" log -1 --format=%an HEAD~1)" = hand ] && [ "$RC" = 0 ] &&
	ok "S23w a merge in a worktree carries the machine's identity, and the worktree gate no longer refuses TopicTree's identity on hand commits" || no "S23w ($r1 $RC)"
t W23 worktree remove fifth --force
printf '\n## Rules and limits\nNone yet.\n' >>"$W/W23/pages/network.md"
printf 'no title line\n' >"$W/W23/pages/broken.md"
h0=$(g W23 rev-parse HEAD)
tw "Two pages at once." W23 git commit
[ "$RC" = 1 ] && [ "$(g W23 rev-parse HEAD)" = "$h0" ] && ok "S23x two pages, one of them malformed: nothing is written" || no "S23x ($RC)"
rm -f "$W/W23/pages/broken.md"
g W23 checkout -q -- pages/network.md
if command -v ssh-keygen >/dev/null 2>&1; then
	OLDPATH=$PATH
	PATH="$W/bin:$PATH"
	export PATH
	# An SSH command in the environment that GitHub's stand-in would accept with
	# any key: topictree drops it, so the folder's key alone is tried.
	GIT_SSH_COMMAND="$W/bin/ssh-any"
	export GIT_SSH_COMMAND
	t W23 setup key
	r1=$RC
	o1=$OUT
	unset GIT_SSH_COMMAND
	k="$W/W23.key/id_ed25519"
	mode=$(ls -l "$k" 2>/dev/null | cut -c1-10)
	cut -d' ' -f1,2 "$k.pub" >"$W/gh-keys"
	t W23 setup key
	r2=$RC
	o2=$OUT
	printf '%s rw\n' "$(cut -d' ' -f1,2 "$k.pub")" >"$W/gh-keys"
	[ "$r1" = 3 ] && printf '%s\n' "$o1" | grep -q "settings/keys/new" && printf '%s\n' "$o1" | grep -q "ssh-ed25519 " && [ "$mode" = "-rw-------" ] &&
		[ "$(g W23 config remote.origin.url)" = https://github.com/o/r.git ] && ok "S23t1 a new key: refused until GitHub has it (an SSH command in the environment does not count); the public key and the page are printed; the store folder keeps its credential" || no "S23t1 ($r1 $mode)"
	[ "$r2" = 3 ] && printf '%s\n' "$o2" | grep -q "Allow write access" && ok "S23t2 a key without write access: said so, still not used" || no "S23t2 ($r2)"
	t W23 setup key
	r3=$RC
	tw "Pushed with the folder's key." W23 add note --topic network
	r4=$RC
	t W23 status
	[ "$r3" = 0 ] && [ "$r4" = 0 ] && [ "$(g W23 config remote.origin.url)" = git@github.com:o/r.git ] && g W23 config core.sshCommand | grep -q "id_ed25519" &&
		has "credential: the folder's key" && grep -q -F "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl" "$W/W23.key/known_hosts" &&
		ok "S23t3 once GitHub has it with write access, the store folder pushes with the folder's key only" || no "S23t3 ($r3 $r4)"
	t W23 setup key
	[ "$RC" = 0 ] && has "Reusing the folder's key" && has "pushes with the folder's key only" &&
		ok "S23t4 a second setup key reuses the folder's key" || no "S23t4 ($RC)"
	PATH=$OLDPATH
	export PATH
else
	echo "info S23t skipped: no ssh-keygen here"
fi

echo "== S24 the worktree gate reads the configured branch live; hand records are checked as of their branch point"
git init -q --bare -b main "$W/c24.git"
g seed push -q "$W/c24.git" main main:dev
t W24 init --host vv --remote "$W/c24.git" --branch dev
tw "The home network." W24 topic add net --under home
tw "A first note." W24 add note --topic net
D1=$(g W24 rev-parse HEAD)
tw "A note that a rewrite will take out." W24 add note --topic net
D2=$(g W24 rev-parse HEAD)
wt24() { # name: a worktree of W24
	t W24 worktree add "$1"
}
wt24 early
mkrec "$W/W24.worktrees/early" note c001 "Written in a worktree made before the rewrite." "topic: net"
t W24 git -w early commit
git -C "$W/c24.git" update-ref refs/heads/dev "$D1"
OUT=$(git -C "$W/W24.worktrees/early" push -q origin HEAD:refs/heads/vv/early 2>&1)
r1=$?
[ "$r1" != 0 ] && has "removed from the configured branch" && ! git -C "$W/c24.git" rev-parse -q --verify refs/heads/vv/early >/dev/null &&
	ok "S24a a branch that carries history a rewrite removed is refused, though nothing was fetched since" || no "S24a ($r1)"
git -C "$W/c24.git" update-ref refs/heads/dev "$D2"
wt24 late
mkrec "$W/W24.worktrees/late" note c002 "Written while dev moves on elsewhere." "topic: net"
t W24 git -w late commit
git clone -q -b dev "$W/c24.git" "$W/mover24"
cfg mover24
mkrec "$W/mover24" note c003 "From another clone." "topic: net"
g mover24 add -A
g mover24 commit -q -m 'note net: From another clone'
g mover24 push -q origin dev
OUT=$(git -C "$W/W24.worktrees/late" push -q origin HEAD:refs/heads/vv/late 2>&1)
r1=$?
[ "$r1" != 0 ] && has "has commits this worktree has not fetched" && ok "S24b a push while the remote's dev holds commits not fetched here is refused" || no "S24b ($r1)"
t W24 sync
tw "Printers at home." W24 topic add printer --under home
wt24 renamed
mkrec "$W/W24.worktrees/renamed" note c004 "Written before the topic was renamed." "topic: net"
t W24 git -w renamed commit
t W24 topic rename net lan
r0=$RC
t W24 check -w renamed
[ "$r0" = 0 ] && [ "$RC" = 0 ] && has "passes" && ! has "warning" &&
	ok "S24c a hand record written before another machine renamed its topic still passes: an earlier name reads as the topic" || no "S24c ($r0 $RC)"
mkrec "$W/W24.worktrees/renamed" change c005 "A page for another topic." "topic: net" "page: pages/printer.md"
mkdir -p "$W/W24.worktrees/renamed/pages"
printf '# Printer\n' >"$W/W24.worktrees/renamed/pages/printer.md"
t W24 git -w renamed commit
[ "$RC" = 1 ] && has "is not the topic's page, a file named net.md" && ok "S24d a change record must check in its own topic's page" || no "S24d ($RC)"

echo "== S25 0.5.1: a page that is a symbolic link, and tests for earlier fixes"
git init -q --bare -b main "$W/c25.git"
g seed push -q "$W/c25.git" main main:dev
t W25 init --host uu --remote "$W/c25.git" --branch dev
g W25 config remote.origin.url https://github.com/o/r25.git
g W25 config url."$W/c25.git".insteadOf https://github.com/o/r25.git
tw "Home network: router and switches." W25 topic add network --under home
tw "The wireless network." W25 topic add wifi --under home
mkdir -p "$W/W25/pages"
printf '# Network\n\n## What it is\nRouter: model X.\nSwitch: model Y.\n' >"$W/W25/pages/network.md"
t W25 checkin pages/network.md --why 'first version'
[ "$RC" = 0 ] && ok "S25a0 a copy for the 0.5.1 tests" || no "S25a0 ($RC)"
wt25() { # name: a worktree of W25
	t W25 worktree add "$1"
}
pg25() { # sed expression: change the folder's network page
	sed "$1" "$W/W25/pages/network.md" >"$W/W25/pages/network.new" && mv "$W/W25/pages/network.new" "$W/W25/pages/network.md"
}
strand25() { # kind (exec or link): a file of TopicTree's that is not plain reaches dev by a route without the gate while a copy has a commit waiting
	k=$1
	git init -q --bare -b main "$W/s25$k.git"
	g seed push -q "$W/s25$k.git" main main:dev
	t "S25$k" init --host "s$k" --remote "$W/s25$k.git" --branch dev
	tw "Home network." "S25$k" topic add network --under home
	git clone -q -b dev "$W/s25$k.git" "$W/h25$k"
	cfg "h25$k"
	mv "$W/s25$k.git" "$W/s25$k.off"
	tw "Written while the remote was away." "S25$k" note --topic network
	rel25=$(relof)
	mv "$W/s25$k.off" "$W/s25$k.git"
	if [ "$k" = link ]; then
		mkdir -p "$W/h25$k/pages"
		ln -s ../README.md "$W/h25$k/pages/network.md"
	else
		chmod +x "$W/h25$k/lists/area.md"
	fi
	g "h25$k" add -A
	[ "$k" = link ] || g "h25$k" update-index --chmod=+x lists/area.md # executable even where the file system keeps no mode
	g "h25$k" commit -q -m 'a file that is not plain'
	g "h25$k" push -q origin dev
	t "S25$k" sync
}
strand25 exec
[ "$RC" = 0 ] && ! has "ALERT" && has "executable" && git -C "$W/s25exec.git" cat-file -e "dev:$rel25" 2>/dev/null &&
	ok "S25a a list file made executable on the remote by hand raises no ALERT and shows in the repair list, and the store folder's waiting commit still goes out" || no "S25a ($RC)"
strand25 link
[ "$RC" = 0 ] && ! has "ALERT" && has "symbolic link" && git -C "$W/s25link.git" cat-file -e "dev:$rel25" 2>/dev/null &&
	ok "S25b the same with a topic page that is a symbolic link" || no "S25b ($RC)"
# The folder's own push gate (no whole-tree check runs there) on merges made by
# hand in the store folder: a hidden mode change of one of TopicTree's files, and files
# in neither parent, on TopicTree's paths, whose names hold what git reads as
# pathspec magic, are refused.
git init -q --bare -b main "$W/m25.git"
g seed push -q "$W/m25.git" main main:dev
t M25 init --host mm --remote "$W/m25.git" --branch dev
tw "Home network." M25 topic add network --under home
P25=$(g M25 rev-parse HEAD)
S25=$(g M25 commit-tree "$P25^{tree}" -p "$P25" -m "$(printf 'side\n\nWritten-by: topictree')")
B25=$(printf 'secret token %s\n' "$TOK" | g M25 hash-object -w --stdin)
mz25() { # how (exec or a path): a merge of P25 and S25 made the store folder's own, then sync; the store folder is put back after
	GIT_INDEX_FILE="$W/idx25" git -C "$W/M25" read-tree "$P25"
	if [ "$1" = exec ]; then
		GIT_INDEX_FILE="$W/idx25" git -C "$W/M25" update-index --chmod=+x topictree.yaml
	else
		GIT_INDEX_FILE="$W/idx25" git -C "$W/M25" update-index --add --cacheinfo "100755,$B25,$1"
	fi
	m=$(g M25 commit-tree "$(GIT_INDEX_FILE="$W/idx25" git -C "$W/M25" write-tree)" -p "$P25" -p "$S25" -m "$(printf 'merge side\n\nWritten-by: topictree')")
	g M25 update-ref refs/heads/dev "$m"
	g M25 read-tree "$m"
	t M25 sync
	mrc=$RC
	mout=$OUT
	g M25 update-ref refs/heads/dev "$P25"
	g M25 read-tree "$P25"
}
mz25 exec
r1=$mrc
o1=$mout
mz25 'pages/:x.md'
r2=$mrc
o2=$mout
mz25 'lists/:!y.md'
r3=$mrc
o3=$mout
[ "$r1" = 3 ] && printf '%s\n' "$o1" | grep -q "topictree.yaml: an executable file" && [ "$r2" = 3 ] && printf '%s\n' "$o2" | grep -q -F 'pages/:x.md' &&
	[ "$r3" = 3 ] && printf '%s\n' "$o3" | grep -q -F 'lists/:!y.md' &&
	[ "$(git -C "$W/m25.git" rev-parse dev)" = "$P25" ] &&
	ok "S25c the folder's gate refuses a merge that hides a mode change of one of TopicTree's files or adds, in neither parent, a file that breaks a rule" || no "S25c ($r1 $r2 $r3)"
git config --global worktree.useRelativePaths true
wt25 rel
case $(cat "$W/W25/.git/worktrees/rel/gitdir" 2>/dev/null) in
/* | "") echo "info S25d skipped: this git ($(git --version)) writes absolute worktree records" ;;
*)
	mkrec "$W/W25.worktrees/rel" note d001 "Written in a worktree whose record is relative." "topic: network"
	t W25 git -w rel commit
	r1=$RC
	t W25 worktree list
	[ "$r1" = 0 ] && [ "$RC" = 0 ] && ! has "no git folder" && ok "S25d a worktree whose record is relative (git's worktree.useRelativePaths) works" || no "S25d ($r1 $RC)"
	;;
esac
git config --global --unset worktree.useRelativePaths
wt25 pulled
mkrec "$W/W25.worktrees/pulled" note e001 "Written before the topic was renamed." "topic: wifi"
t W25 git -w pulled commit
t W25 topic rename wifi wlan
t W25 git -w pulled pull
r1=$RC
t W25 check -w pulled
r2=$RC
o2=$OUT
t W25 git -w pulled push
[ "$r1" = 0 ] && [ "$r2" = 0 ] && ! printf '%s\n' "$o2" | grep -q "warning" && [ "$RC" = 0 ] && git -C "$W/c25.git" rev-parse -q --verify refs/heads/uu/pulled >/dev/null &&
	ok "S25e a hand record written before a rename passes after its branch takes the rename in, and the branch goes out" || no "S25e ($r1 $r2 $RC)"
wt25 det
git -C "$W/W25.worktrees/det" checkout -q --detach
printf 'Kept only here.\n' >"$W/W25.worktrees/det/kept.txt"
git -C "$W/W25.worktrees/det" add kept.txt
git -C "$W/W25.worktrees/det" -c user.name=Owner -c user.email=owner@example.invalid commit -q --no-verify -m 'A commit on a detached head'
t W25 worktree list
[ "$RC" = 0 ] && printf '%s\n' "$OUT" | grep -q "^det .*detached, 1 commit(s) on no branch of the remote" && ok "S25e2 worktree list counts a detached worktree's commits that no remote branch holds" || no "S25e2 ($RC)"
t 'pk%t' init --host pk --remote "$W/c25.git" --branch dev
g 'pk%t' config remote.origin.url https://github.com/o/r25.git
g 'pk%t' config url."$W/c25.git".insteadOf https://github.com/o/r25.git
OLDPATH=$PATH
PATH="$W/bin:$PATH" # the stand-in ssh: a build without the refusal must not reach GitHub
t 'pk%t' setup key
PATH=$OLDPATH
[ "$RC" = 1 ] && has "cannot take in a path" && [ ! -e "$W/pk%t.key" ] && ok "S25f a key folder whose path holds % is refused before anything is made" || no "S25f ($RC)"
pg25 's/^Router: model X\./Router: model X2./'
printf '# Nosuch\n\n## What it is\nA page whose topic does not exist.\n' >"$W/W25/pages/nosuch.md"
h0=$(g W25 rev-parse HEAD)
r0=$(git -C "$W/c25.git" rev-parse dev)
t W25 git commit -m 'two pages'
[ "$RC" = 1 ] && has "no topic 'nosuch'" && has "Nothing written" && [ "$(g W25 rev-parse HEAD)" = "$h0" ] && [ "$(git -C "$W/c25.git" rev-parse dev)" = "$r0" ] &&
	ok "S25g the folder's commit checks every page's topic before it writes any" || no "S25g ($RC)"
rm -f "$W/W25/pages/nosuch.md"
t W25 checkin pages/network.md --why 'router replaced'
mv "$W/W25/pages/network.md" "$W/W25/pages/network.keep"
ln -s ../README.md "$W/W25/pages/network.md"
readme0=$(cat "$W/W25/README.md")
t W25 checkin pages/network.md --why 'through a link'
r1=$RC
o1=$OUT
t W25 now network
r2=$RC
o2=$OUT
t W25 git commit -m 'through a link'
r3=$RC
[ "$r1" = 1 ] && printf '%s\n' "$o1" | grep -q "symbolic link" && [ "$(cat "$W/W25/README.md")" = "$readme0" ] &&
	[ "$r2" = 0 ] && printf '%s\n' "$o2" | grep -q "not shown" && ! printf '%s\n' "$o2" | grep -q "TopicTree data" &&
	[ "$r3" = 1 ] && has "symbolic link" &&
	ok "S25h a page that is a symbolic link is neither written through, shown, nor checked in" || no "S25h ($r1 $r2 $r3)"
rm -f "$W/W25/pages/network.md"
mv "$W/W25/pages/network.keep" "$W/W25/pages/network.md"
wt25 conflict
WC="$W/W25.worktrees/conflict"
sed 's/^Switch: model Y\./Switch: model Y-hand./' "$WC/pages/network.md" >"$WC/pages/network.new" && mv "$WC/pages/network.new" "$WC/pages/network.md"
mkrec "$WC" change c0f1 "The switch changed by hand." "topic: network" "page: pages/network.md"
t W25 git -w conflict commit
r0=$RC
pg25 's/^Switch: model Y\./Switch: model Y-folder./'
t W25 checkin pages/network.md --why 'switch replaced in the folder'
t W25 git -w conflict pull
r1=$RC
printf 'scratch\n' >"$WC/scratch.txt"
t W25 git -w conflict commit
r2=$RC
sed -e '/^<<<<<<< /d' -e '/^=======$/,/^>>>>>>> /d' "$WC/pages/network.md" >"$WC/pages/network.new" && mv "$WC/pages/network.new" "$WC/pages/network.md"
t W25 git -w conflict commit
r3=$RC
[ "$r0" = 0 ] && [ "$r1" != 0 ] && [ "$r2" = 1 ] && [ "$r3" = 0 ] && [ "$(git -C "$WC" rev-list --parents -n 1 HEAD | wc -w | tr -d ' ')" = 3 ] &&
	[ -z "$(git -C "$WC" ls-tree HEAD scratch.txt)" ] && [ -f "$WC/scratch.txt" ] &&
	ok "S25i finishing a merge: refused while markers remain, then finished, with untracked files left out" || no "S25i ($r0 $r1 $r2 $r3)"
rm -f "$WC/scratch.txt"
wt25 l3
printf '\nA hand line.\n' >>"$W/W25.worktrees/l3/pages/network.md"
t W25 git -w l3 commit -m 'pages: a hand line'
[ "$RC" = 1 ] && ! has "Pages edited but not checked in" && ok "S25j a refused worktree commit does not report the worktree's page as one of the folder's" || no "S25j ($RC)"
wt25 l4
WL="$W/W25.worktrees/l4"
mkdir -p "$WL/docs"
printf 'Notes on the layout.\n' >"$WL/docs/notes.md"
git -C "$WL" add docs/notes.md
printf '\nA README line.\n' >>"$WL/README.md"
t W25 git -w l4 commit -m "README: $TOK"
[ "$RC" = 1 ] && [ "$(git -C "$WL" diff --cached --name-only)" = "docs/notes.md" ] && [ "$(git -C "$WL" diff --name-only)" = "README.md" ] &&
	ok "S25k a refused commit message puts the index back as it was" || no "S25k ($RC)"
wt25 l7
pg25 's/^Router: model X2\./Router: model X3./'
t W25 checkin pages/network.md --why 'router replaced again'
C7=$(g W25 rev-parse HEAD)
rec7=$(g W25 diff-tree -r --no-commit-id --name-only "$C7" -- records)
t W25 git -w l7 fetch
git -C "$W/W25.worktrees/l7" checkout -q "$C7" -- "$rec7" pages/network.md
t W25 git -w l7 commit
t W25 check -w l7
[ "$RC" = 0 ] && ! has "without a change record" && ok "S25l a change record the configured branch already has still pairs with its page" || no "S25l ($RC)"
echo main >"$W/gh-base"
git -C "$W/c25.git" update-ref refs/pull/6/head "$(git -C "$W/c25.git" rev-parse dev)"
t W25 pr view 6
rm -f "$W/gh-base"
[ "$RC" = 0 ] && has "goes into main" && ok "S25m pr view checks against the branch the pull request goes into" || no "S25m ($RC)"
pg25 's/^Router: model X3\./Router: model X4./'
if [ "$(g W25 config --get core.fileMode)" = false ]; then
	echo "info S25n skipped: this file system keeps no executable bit (core.fileMode is false)"
	t W25 checkin pages/network.md --why 'router replaced once more'
else
	chmod +x "$W/W25/pages/network.md"
	t W25 checkin pages/network.md --why 'an executable page'
	r1=$RC
	o1=$OUT
	chmod -x "$W/W25/pages/network.md"
	t W25 checkin pages/network.md --why 'router replaced once more'
	[ "$r1" != 0 ] && printf '%s\n' "$o1" | grep -q "executable" && [ "$RC" = 0 ] && ok "S25n an executable page is refused at check-in" || no "S25n ($r1 $RC)"
fi
DIE=after-place
tw "Printers at home." W25 topic add printer --under home
DIE=""
tw "Next call." W25 add note --topic network
[ "$RC" = 0 ] && g W25 log --format=%s -n 3 | grep -q '^topic add printer' && ok "S25o a topic add finished by the repair keeps its operation in the commit title" || no "S25o ($RC)"
DIE=after-place
tw "Printers and the scanner at home." W25 topic update printer
DIE=""
tw "Next call again." W25 add note --topic network
[ "$RC" = 0 ] && g W25 log --format=%s -n 3 | grep -q '^topic update printer' && ok "S25q a topic update finished by the repair keeps its operation" || no "S25q ($RC)"
# Another machine's clock runs ahead: its topic record stands after this
# copy's update of the same topic, so the update is read before it and the
# later record's description holds. The write goes in, and a note names the
# record and the clocks.
git init -q --bare -b main "$W/q25.git"
g seed push -q "$W/q25.git" main main:dev
t Q25 init --host qq --remote "$W/q25.git" --branch dev
git clone -q -b dev "$W/q25.git" "$W/qh25"
cfg qh25
mkdir -p "$W/qh25/records/2099-12/31"
printf -- '---\nid: 20991231-235959-ww-0001\ntime: 2099-12-31T23:59:59\nkind: topic\nhost: ww\nslug: printer\nunder: home\n---\nPrinters at home.\n' >"$W/qh25/records/2099-12/31/20991231-235959-ww-0001.md"
g qh25 add -A
g qh25 commit -q -m 'topic add printer: Printers at home.'
g qh25 push -q origin dev
t Q25 sync
tw "Printers and the scanner at home." Q25 topic update printer
r1=$RC
o1=$OUT
t Q25 topic list
[ "$r1" = 0 ] && printf '%s\n' "$o1" | grep -q "20991231-235959-ww-0001, is dated 2099-12-31T23:59:59, after this machine's clock" &&
	[ "$RC" = 0 ] && has "printer - Printers at home." &&
	ok "S25q2 a write made while a record of another machine is dated ahead of this machine's clock says so: it is read before that record" || no "S25q2 ($r1 $RC)"
wt25 mirror
tw "The scanner at home." W25 topic add scanner --under home
mkrec "$W/W25.worktrees/mirror" note f001 "The scanner needs a new cable." "topic: scanner"
t W25 git -w mirror commit
r1=$RC
o1=$OUT
t W25 git -w mirror pull
t W25 git -w mirror commit
r2=$RC
t W25 check -w mirror
r3=$RC
t W25 git -w mirror push
[ "$r1" = 1 ] && printf '%s\n' "$o1" | grep -q "'scanner' is not in the store's tree" && [ "$r2" = 0 ] && [ "$r3" = 0 ] && [ "$RC" = 0 ] &&
	ok "S25r a hand record on a topic another machine added after the branch was made is refused at the commit, and goes in once the branch takes the topic in" || no "S25r ($r1 $r2 $r3 $RC)"
wt25 drop
WD="$W/W25.worktrees/drop"
mkrec "$WD" topic f002 "Lights at home." "slug: lights" "under: home"
t W25 git -w drop commit
mkrec "$WD" note f003 "A lamp was replaced." "topic: lights"
RN=$REL
t W25 git -w drop commit
tw "Moves dev on again." W25 add note --topic network
t W25 git -w drop fetch
C2=$(git -C "$WD" rev-parse HEAD)
D1=$(git -C "$WD" rev-parse refs/remotes/origin/dev)
NB=$(git -C "$WD" rev-parse "$C2:$RN")
GIT_INDEX_FILE="$W/idx25d" git -C "$WD" read-tree "$D1"
GIT_INDEX_FILE="$W/idx25d" git -C "$WD" update-index --add --cacheinfo "100644,$NB,$RN"
md=$(git -C "$WD" commit-tree "$(GIT_INDEX_FILE="$W/idx25d" git -C "$WD" write-tree)" -p "$C2" -p "$D1" -m "Merge dev")
git -C "$WD" update-ref refs/heads/uu/drop "$md"
git -C "$WD" read-tree -u --reset "$md"
t W25 check -w drop
[ "$RC" = 1 ] && has "'lights' is not in the store's tree" && ok "S25s a hand record whose topic a merge dropped is refused" || no "S25s ($RC)"
# Worktrees that take in a commit the configured branch already holds, though
# it fails the checks: one with a commit of its own (a real merge), one whose
# merge stops on a conflict and is finished by hand.
git init -q --bare -b main "$W/x25.git"
g seed push -q "$W/x25.git" main main:dev
t X25 init --host xx --remote "$W/x25.git" --branch dev
tw "Home network." X25 topic add network --under home
mkdir -p "$W/X25/pages"
printf '# Network\n\n## What it is\nRouter: model A.\nSwitch: model B.\n' >"$W/X25/pages/network.md"
t X25 checkin pages/network.md --why 'first version'
wtx25() { # name: a worktree of X25
	t X25 worktree add "$1"
}
wtx25 early
mkrec "$W/X25.worktrees/early" note f005 "Written before taking dev in." "topic: network"
t X25 git -w early commit
wtx25 clash
WX="$W/X25.worktrees/clash"
sed 's/^Router: model A\./Router: model A-hand./' "$WX/pages/network.md" >"$WX/pages/network.new" && mv "$WX/pages/network.new" "$WX/pages/network.md"
mkrec "$WX" change f006 "The router changed by hand." "topic: network" "page: pages/network.md"
t X25 git -w clash commit
sed 's/^Router: model A\./Router: model A-folder./' "$W/X25/pages/network.md" >"$W/X25/pages/network.new" && mv "$W/X25/pages/network.new" "$W/X25/pages/network.md"
t X25 checkin pages/network.md --why 'router replaced in the folder'
git clone -q -b dev "$W/x25.git" "$W/xh25"
cfg xh25
chmod +x "$W/xh25/lists/area.md"
g xh25 add -A
g xh25 update-index --chmod=+x lists/area.md
g xh25 commit -q -m 'a list file made executable'
g xh25 push -q origin dev
t X25 sync
t X25 git -w early pull
r1=$RC
o1=$OUT
mkrec "$W/X25.worktrees/early" note f004 "Written after taking dev in." "topic: network"
t X25 git -w early commit
t X25 git -w early push
[ "$r1" = 0 ] && ! printf '%s\n' "$o1" | grep -q "ALERT" && [ "$(git -C "$W/X25.worktrees/early" rev-list --parents -n 1 HEAD~1 | wc -w | tr -d ' ')" = 3 ] && [ "$RC" = 0 ] &&
	ok "S25t a worktree with commits of its own takes in a commit the configured branch already holds, without an alert, and its branch still goes out" || no "S25t ($r1 $RC)"
t X25 git -w clash pull
r1=$RC
o1=$OUT
sed -e '/^<<<<<<< /d' -e '/^=======$/,/^>>>>>>> /d' "$WX/pages/network.md" >"$WX/pages/network.new" && mv "$WX/pages/network.new" "$WX/pages/network.md"
t X25 git -w clash commit
r2=$RC
t X25 git -w clash push
[ "$r1" != 0 ] && ! printf '%s\n' "$o1" | grep -q "ALERT" && [ "$r2" = 0 ] && [ "$RC" = 0 ] &&
	ok "S25y a merge that brings such a commit and stops on a conflict can be finished by hand, and the branch goes out" || no "S25y ($r1 $r2 $RC)"
git init -q --bare -b main "$W/y25.git"
g seed push -q "$W/y25.git" main main:dev
t Y25 init --host yy --remote "$W/y25.git" --branch dev
mkdir -p "$W/Y25/records" "$W/y25out"
ln -s "$W/y25out" "$W/Y25/records/$(date -u +%Y-%m)"
tw "Home network." Y25 topic add network --under home
[ "$RC" = 1 ] && has "symbolic link" && [ -z "$(ls -A "$W/y25out")" ] && ok "S25u a write never places a record through a linked records folder" || no "S25u ($RC)"
pg25 's/^Router: model X4\./Router: model X5./'
h0=$(g W25 rev-parse HEAD)
t W25 git commit -m 'router replaced, the page named twice' -- pages/network.md pages/network.md
[ "$RC" = 0 ] && [ "$(g W25 rev-list --count "$h0..HEAD")" = 1 ] && [ "$(git -C "$W/c25.git" rev-parse dev)" = "$(g W25 rev-parse HEAD)" ] &&
	ok "S25v a page named twice is checked in once" || no "S25v ($RC)"
tw "$(DEC "The router stays in the hall." "放走廊")" W25 add decision --topic network
DID25=$(idof)
printf 'Cites %s.\n' "$DID25" >"$W/W25/cites.txt"
ln -s ../cites.txt "$W/W25/pages/zz.md"
tw "$(DEC "The router moves to the study." "搬到書房")" W25 add decision --topic network --replaces "$DID25"
r1=$RC
o1=$OUT
rm -f "$W/W25/pages/zz.md" "$W/W25/cites.txt"
[ -n "$DID25" ] && [ "$r1" = 0 ] && ! printf '%s\n' "$o1" | grep -q "pages/zz.md" && ok "S25w pages that cite a replaced decision are never read through a link" || no "S25w ($r1)"
t 'pd$t' init --host pd --remote "$W/c25.git" --branch dev
g 'pd$t' config remote.origin.url https://github.com/o/r25.git
g 'pd$t' config url."$W/c25.git".insteadOf https://github.com/o/r25.git
OLDPATH=$PATH
PATH="$W/bin:$PATH" # the stand-in ssh: a build without the refusal must not reach GitHub
t 'pd$t' setup key
PATH=$OLDPATH
[ "$RC" = 1 ] && has "cannot take in a path" && [ ! -e "$W/pd\$t.key" ] && ok "S25x a key folder whose path holds \$ is refused before anything is made" || no "S25x ($RC)"
mkrecat() { # folder kind yyyymmddhhmmss hex text [header lines]: a hand record with a chosen time; sets REL MID
	mf=$1
	mk=$2
	ms=$3
	mx=$4
	mt=$5
	shift 5
	mts=$(printf '%s' "$ms" | sed 's/^\(........\)\(......\)$/\1-\2/')
	mtm=$(printf '%s' "$ms" | sed 's/^\(....\)\(..\)\(..\)\(..\)\(..\)\(..\)$/\1-\2-\3T\4:\5:\6/')
	mym=$(printf '%s' "$ms" | sed 's/^\(....\)\(..\).*/\1-\2/')
	mdd=$(printf '%s' "$ms" | sed 's/^......\(..\).*/\1/')
	MID="$mts-ww-$mx"
	REL="records/$mym/$mdd/$MID.md"
	mkdir -p "$mf/records/$mym/$mdd"
	{
		printf -- '---\nid: %s\ntime: %s\nkind: %s\nhost: ww\n' "$MID" "$mtm" "$mk"
		for l in "$@"; do printf '%s\n' "$l"; done
		printf -- '---\n%s\n' "$mt"
	} >"$mf/$REL"
}
git init -q --bare -b main "$W/z25.git"
g seed push -q "$W/z25.git" main main:dev
t Z25 init --host zz --remote "$W/z25.git" --branch dev
tw "Home network." Z25 topic add network --under home
tw "$(DEC "The router stays in the hall." "放走廊")" Z25 add decision --topic network
DZ=$(idof)
t Z25 worktree add twice
WZ="$W/Z25.worktrees/twice"
mkrecat "$WZ" decision 20991230100200 ff00 "$(DEC "The router moves to the study." "搬到書房")" "topic: network" "replaces: $DZ"
t Z25 git -w twice commit
mkrecat "$WZ" decision 20991230100100 0b00 "$(DEC "The router moves to the attic." "搬到閣樓")" "topic: network" "replaces: $DZ"
t Z25 git -w twice commit
tw "Moves dev on." Z25 add note --topic network
t Z25 git -w twice pull
t Z25 check -w twice
[ -n "$DZ" ] && [ "$RC" = 1 ] && has "already replaced" && ok "S25z two hand decisions that replace the same one are refused, whichever order their ids sort in" || no "S25z ($RC)"
wt25 inplace
WI="$W/W25.worktrees/inplace"
mkrec "$WI" topic f007 "Lamps at home." "slug: lamps" "under: home"
RT=$REL
t W25 git -w inplace commit
tw "Moves dev on once more." W25 add note --topic network
t W25 git -w inplace fetch
CI=$(git -C "$WI" rev-parse HEAD)
DI=$(git -C "$WI" rev-parse refs/remotes/origin/dev)
NBI=$(printf -- '---\nid: %s\ntime: %s\nkind: topic\nhost: ww\nslug: bulbs\nunder: home\n---\nBulbs at home.\n' "$(sed -n 's/^id: //p' "$WI/$RT")" "$(sed -n 's/^time: //p' "$WI/$RT")" | git -C "$WI" hash-object -w --stdin)
GIT_INDEX_FILE="$W/idx25i" git -C "$WI" read-tree "$DI"
GIT_INDEX_FILE="$W/idx25i" git -C "$WI" update-index --add --cacheinfo "100644,$NBI,$RT"
mi=$(git -C "$WI" commit-tree "$(GIT_INDEX_FILE="$W/idx25i" git -C "$WI" write-tree)" -p "$DI" -p "$CI" -m "Merge the branch into dev")
git -C "$WI" update-ref refs/heads/uu/inplace "$mi"
git -C "$WI" read-tree -u --reset "$mi"
t W25 check -w inplace
[ "$RC" = 1 ] && has "add-only" && ok "S25aa a merge that rewrites a record in place is refused, whichever parent comes first" || no "S25aa ($RC)"
wt25 gitlink
WG="$W/W25.worktrees/gitlink"
printf '[submodule "pages/sub"]\n\tpath = pages/sub\n\turl = ../sub\n\tignore = all\n' >"$WG/.gitmodules"
git -C "$WG" update-index --add --cacheinfo "160000,$(git -C "$WG" rev-parse HEAD),pages/sub"
hg=$(git -C "$WG" rev-parse HEAD)
OUT=$(git -C "$WG" commit -q -m 'pages: a submodule' 2>&1)
r1=$?
[ "$r1" != 0 ] && has "submodule" && [ "$(git -C "$WG" rev-parse HEAD)" = "$hg" ] && ok "S25ab a submodule entry on one of TopicTree's paths is refused even when git's settings would hide it" || no "S25ab ($r1)"
git -C "$WG" rm -q --cached pages/sub
rm -f "$WG/.gitmodules"
GIT_GLOB_PATHSPECS=1
GIT_ICASE_PATHSPECS=1
export GIT_GLOB_PATHSPECS GIT_ICASE_PATHSPECS
t W25 check -w mirror
r1=$RC
unset GIT_GLOB_PATHSPECS GIT_ICASE_PATHSPECS
[ "$r1" = 0 ] && ok "S25ac git's pathspec settings in the environment change nothing in the checks" || no "S25ac ($r1)"
tw "A note a rewrite will take out." W25 add note --topic network
N25=$(g W25 rev-parse HEAD)
wt25 carry
mkrec "$W/W25.worktrees/carry" note ca11 "Written on top of the note a rewrite takes out." "topic: network"
t W25 git -w carry commit
r0=$RC
t W25 git -w carry push
r1=$RC
git -C "$W/c25.git" update-ref refs/heads/dev "$(git -C "$W/c25.git" rev-parse "$N25^")"
git -C "$W/c25.git" update-ref refs/pull/7/head "$(git -C "$W/W25.worktrees/carry" rev-parse HEAD)"
t W25 pr view 7
[ "$r0" = 0 ] && [ "$r1" = 0 ] && [ "$RC" = 0 ] && has "rewritten" && has "FAIL" && has "removed from the configured branch" &&
	ok "S25p pr view after a rewrite: the verdict fails a pull request that carries the removed history" || no "S25p ($r0 $r1 $RC)"

echo "== S26 0.5.2: ambiguous shapes pass, a password after a change verb is refused, the user's refused words stored as typed with add decision --allow"
git init -q --bare -b main "$W/c26.git"
g seed push -q "$W/c26.git" main main:dev
t X26 init --host xx --remote "$W/c26.git" --branch dev
r0=$RC
t Y26 init --host yy --remote "$W/c26.git" --branch dev
r1=$RC
tw "Home network: router and switches." X26 topic add network --under home
r2=$RC
t Y26 sync
[ "$r0" = 0 ] && [ "$r1" = 0 ] && [ "$r2" = 0 ] && [ "$RC" = 0 ] && ok "S26a0 two copies of a fresh remote for the 0.5.2 tests" || no "S26a0 ($r0 $r1 $r2 $RC)"
tw "UPS 序號 0912345678, S/N A123456789, 料號 04-1234-5678." X26 add note --topic network
[ "$RC" = 0 ] && ok "S26a serial and part numbers shaped like phone or ID numbers are written when no phone or ID word stands next to them" || no "S26a ($RC)"
tw "Wi-Fi 密碼改成 abcd1234 after the outage." X26 add note --topic network
r0=$RC
tw "The router password was changed to Hunter2026." X26 add note --topic network
[ "$r0" = 1 ] && [ "$RC" = 1 ] && has "labelled secret" && ok "S26b a password after 改成 or 'changed to' is refused" || no "S26b ($r0 $RC)"
W26="「小明的手機 0912345678 要記下來」"
tw "$(DEC "Keep Xiaoming's number on the network page." "$W26")" X26 add decision --topic network
[ "$RC" = 1 ] && has "mobile number" && ok "S26c the user's words with a number next to 手機 are refused without --allow" || no "S26c ($RC)"
tw "$(DEC "Keep Xiaoming's number on the network page." "$W26")" X26 add decision --topic network --allow 'Mobile Number'
R26=$(relof)
[ "$RC" = 0 ] && [ -n "$R26" ] && [ "$(sed -n '/^allow:$/{n;p;}' "$W/X26/$R26")" = "  - mobile number" ] && grep -q -F '0912345678' "$W/X26/$R26" && git -C "$W/c26.git" cat-file -e "dev:$R26" 2>/dev/null &&
	ok "S26d with --allow the words are stored as typed and pushed; allow: names the kind as topictree reports it" || no "S26d ($RC)"
tw "$(DEC "Call 手機 0912345678 first." "「先打」")" X26 add decision --topic network --allow 'mobile number'
r0=$RC
tw "$(DEC "Mail it." "「寄到 someone@example.com」")" X26 add decision --topic network --allow 'mobile number'
r1=$RC
tw "$(DEC "Keep it." "$W26")" X26 add decision --topic network --allow 'phone numbers'
r2=$RC
has "not a kind topictree refuses" && r2m=1 || r2m=0
tw "A note." X26 add note --topic network --allow 'mobile number'
[ "$r0" = 1 ] && [ "$r1" = 1 ] && [ "$r2" = 1 ] && [ "$r2m" = 1 ] && [ "$RC" = 1 ] && has "unknown option --allow" &&
	ok "S26e --allow covers neither the statement nor a kind it does not name; an unknown kind and --allow on a note are refused" || no "S26e ($r0 $r1 $r2 $r2m $RC)"
t Y26 sync
[ "$RC" = 0 ] && [ -n "$R26" ] && [ -f "$W/Y26/$R26" ] && ! has "ALERT" && ok "S26f another copy takes the allowed decision in without an alert" || no "S26f ($RC)"
printf -- '---\nid: 20261112-150000-aa-0a0b\ntime: 2026-11-12T15:00:00\nkind: note\nhost: aa\ntopic: network\nallow:\n  - mobile number\n---\nA note.\n' >"$W/s26note.md"
t X26 check file records/2026-11/12/20261112-150000-aa-0a0b.md "$W/s26note.md"
[ "$RC" = 1 ] && has "allow" && ok "S26g allow: on a note is refused" || no "S26g ($RC)"
t X26 worktree add allow26
mkrec "$W/X26.worktrees/allow26" decision a26a "$(DEC "Keep the number." "$W26")" "topic: network" "allow: mobile number"
t X26 git -w allow26 commit
r0=$RC
t X26 check -w allow26
r1=$RC
mkrec "$W/X26.worktrees/allow26" decision a26b "$(DEC "Call 手機 0912345678 first." "「先打」")" "topic: network" "allow: mobile number"
t X26 git -w allow26 commit
[ "$r0" = 0 ] && [ "$r1" = 0 ] && [ "$RC" = 1 ] && has "mobile number" &&
	ok "S26h a hand decision with allow: passes the commit hook and the whole-tree check; the same kind in its statement is refused" || no "S26h ($r0 $r1 $RC)"

echo "== S27 commits that arrive: repairs raise no alert, every rule break raises its own"
git init -q --bare -b main "$W/r27.git"
g seed push -q "$W/r27.git" main main:dev
t R27 init --host r7 --remote "$W/r27.git" --branch dev
git clone -q -b dev "$W/r27.git" "$W/raw27"
cfg raw27
push27() { # message: commit what raw27 holds and push it
	g raw27 add -A
	g raw27 commit -q -m "$1"
	g raw27 push -q origin dev
}
mkdir -p "$W/raw27/records/2026-11/14"
R27N=records/2026-11/14/20261114-090000-ww-0001.md
printf -- '---\nid: 20261114-090000-ww-0001\ntime: 2026-11-14T09:00:00\nkind: note\nhost: ww\ntopic: nosuch\n---\nA note on a topic that does not exist.\n' >"$W/raw27/$R27N"
push27 'a note with a format problem'
t R27 sync
o1=$OUT
t R27 check
r2=$RC
o2=$OUT
sed 's/^topic: nosuch$/topic: home/' "$W/raw27/$R27N" >"$W/raw27/r27.tmp" && mv "$W/raw27/r27.tmp" "$W/raw27/$R27N"
push27 'repair the note'
t R27 sync
o3=$OUT
t R27 check
r4=$RC
! printf '%s\n' "$o1" | grep -q ALERT && [ "$r2" = 1 ] && printf '%s\n' "$o2" | grep -q "'nosuch' is not in the store's tree" &&
	! printf '%s\n' "$o3" | grep -q ALERT && [ "$r4" = 0 ] &&
	ok "S27a a format problem and its repair arrive without an alert; the repair list holds the problem, then nothing" || no "S27a ($r2 $r4)"
sed 's/^A note on a topic that does not exist\.$/Another text./' "$W/raw27/$R27N" >"$W/raw27/r27.tmp" && mv "$W/raw27/r27.tmp" "$W/raw27/$R27N"
push27 'change a good record'
t R27 sync
r1=$RC
o1=$OUT
t R27 check changes
[ "$r1" = 0 ] && ! printf '%s\n' "$o1" | grep -q ALERT && [ "$RC" = 0 ] && has "$R27N: a record changed by hand (+1 -1 lines)" && has "1 change." &&
	ok "S27b a change of a record that had no problem raises no ALERT, and check changes lists it" || no "S27b ($r1 $RC)"
printf 'Not a record.\n' >"$W/raw27/records/2026-11/14/notes.txt"
push27 'a file that is no record'
t R27 sync
o1=$OUT
g raw27 rm -q records/2026-11/14/notes.txt
push27 'take the stray file out'
t R27 sync
! printf '%s\n' "$o1" | grep -q ALERT && ! has "ALERT" && ok "S27c a file under records/ that is no record arrives, and goes, without an alert" || no "S27c"
chmod +x "$W/raw27/lists/owner.md"
g raw27 update-index --chmod=+x lists/owner.md # executable even where the file system keeps no mode
g raw27 commit -q -m 'a list file made executable'
mkdir -p "$W/raw27/pages"
printf '# Home\n\n<<<<<<< HEAD\nOne side.\n=======\nThe other.\n>>>>>>> other\n' >"$W/raw27/pages/home.md"
push27 'a page with a conflict marker'
t R27 sync
[ "$RC" = 0 ] && ! has "ALERT" && has "lists/owner.md is an executable file" && has "conflict marker" &&
	[ ! -s "$W/R27/.git/topictree/alerts" ] &&
	ok "S27d two commits that each break a rule other than a leak, arriving in one sync, raise no ALERT: the repair list holds them" || no "S27d ($RC)"
t R27 check
[ "$RC" = 1 ] && has "lists/owner.md:1: not read: lists/owner.md is an executable file" && has "pages/home.md:3: the line is a git conflict marker" &&
	ok "S27e both stay on the repair list, the executable file among them" || no "S27e ($RC)"
# A branch made by hand outside the worktree's commit checks (here in a
# plain clone) may carry a repair of a record; the branch check lets it through
# as it would arrive, and the user's merge of the pull request confirms it. Any
# other change of a record stays refused.
R27M=records/2026-11/14/20261114-100000-ww-0002.md
printf -- '---\nid: 20261114-100000-ww-0002\ntime: 2026-11-14T10:00:00\nkind: note\nhost: ww\ntopic: nosuch\n---\nAnother note on a topic that does not exist.\n' >"$W/raw27/$R27M"
push27 'another note with a format problem'
t R27 sync
g raw27 checkout -q -b ww/repair
sed 's/^topic: nosuch$/topic: office/' "$W/raw27/$R27M" >"$W/raw27/r27.tmp" && mv "$W/raw27/r27.tmp" "$W/raw27/$R27M"
g raw27 commit -q -a -m 'repair the note on a branch'
g raw27 push -q origin ww/repair
g raw27 checkout -q dev
g raw27 checkout -q -b ww/change
sed 's/^Another text\.$/A text changed without need./' "$W/raw27/$R27N" >"$W/raw27/r27.tmp" && mv "$W/raw27/r27.tmp" "$W/raw27/$R27N"
g raw27 commit -q -a -m 'change a good record on a branch'
g raw27 push -q origin ww/change
g raw27 checkout -q dev
for b in repair change; do
	t R27 worktree add "$b"
	git -C "$W/R27.worktrees/$b" fetch -q origin "ww/$b"
	git -C "$W/R27.worktrees/$b" merge -q --ff-only FETCH_HEAD
done
t R27 check -w repair
r1=$RC
o1=$OUT
t R27 check -w change
[ "$r1" = 0 ] && printf '%s\n' "$o1" | grep -q "repair passes TopicTree's checks" && [ "$RC" = 1 ] && has "records are add-only" &&
	ok "S27f a hand-made branch may carry a repair of a listed record; a change of a good record in one is refused" || no "S27f ($r1 $RC)"

echo "== S28 page kinds' files and declared paths are TopicTree's: arriving commits, check, the commit hook and the branch check"
git init -q --bare -b main "$W/r28.git"
g seed push -q "$W/r28.git" main main:dev
git clone -q -b dev "$W/r28.git" "$W/raw28"
cfg raw28
push28() { # message: commit what raw28 holds and push it
	g raw28 add -A
	g raw28 commit -q -m "$1"
	g raw28 push -q origin dev
}
# A store whose pages name their kind in type:, with a declared path.
printf 'format: 3\nowners: [owner@example.invalid]\ntimezone: Asia/Taipei\nkind_key: type\nkinds:\n  memo:\n    path: "{title}.md"\n    topic: required\npaths:\n  records/: {kind: record}\n  pages/: {kind: page}\n  lists/: {kind: list}\n  tasks/: {kind: task}\n  "Memos/": {kind: memo}\n  "Archive/": {route: ask}\nrefuse:\n  personal_data: true\n' >"$W/raw28/topictree.yaml"
mkdir -p "$W/raw28/Memos" "$W/raw28/Elsewhere" "$W/raw28/Archive"
printf -- '---\nid: 20261114-090000-ww-0101\ntype: memo\ntopic: home\n---\n# Fan\n' >"$W/raw28/Memos/fan.md"
push28 'a store with a page kind'
t R28 init --host r8 --remote "$W/r28.git" --branch dev
t R28 check
[ "$RC" = 0 ] && has "No problems." && ok "S28a a store with a page kind and a good page: no problem" || no "S28a ($RC)"
printf -- '---\nid: 20261114-090000-ww-0102\ntopic: home\n---\n# Contact\n\nWrite to bob@example.com.\n' >"$W/raw28/Memos/contact.md"
push28 'a memo without type: where the pattern points, with an e-mail address'
printf -- '---\nid: 20261114-090000-ww-0103\ntype: memo\ntopic: home\n---\n# Typed\n\nWrite to carol@example.com.\n' >"$W/raw28/Elsewhere/typed.md"
push28 'a memo outside the pattern, named by type:, with an e-mail address'
printf 'One\n<<<<<<< HEAD\nA\n=======\nB\n>>>>>>> other\n' >"$W/raw28/Archive/notes.txt"
push28 'a conflict marker in a declared path'
printf -- '---\ntype: other\n---\n# Other\n\nWrite to dave@example.com.\n' >"$W/raw28/Elsewhere/other.md"
printf '\211PNG\r\n\032\n\000\000\000\015IHDR' >"$W/raw28/Archive/scan.png"
push28 'a file of the store and a picture in a declared path'
t R28 sync
[ "$RC" = 0 ] && [ "$(printf '%s\n' "$OUT" | grep -c '^ALERT')" = 2 ] && has "brings a line that looks like an e-mail address: Memos/contact.md line 7" && has "an e-mail address: Elsewhere/typed.md line 8" && has "Archive/notes.txt:2: the line is a git conflict marker" &&
	! has "Elsewhere/other.md" && ! has "scan.png" &&
	ok "S28b a leak in a page found by its path or by type: raises an ALERT each; a conflict marker in a declared path goes to the repair list, and the store's own file and a picture raise none" || no "S28b ($RC)"
t R28 check
[ "$RC" = 1 ] && has "Memos/contact.md:7: the line looks like an e-mail address" && has "Elsewhere/typed.md:8: the line looks like an e-mail address" &&
	has "Archive/notes.txt:2: the line is a git conflict marker" && has "Memos/contact.md:1: the page has no type:; it is read as a memo page, the kind of its folder" &&
	! has "Elsewhere/other.md" && ! has "scan.png" &&
	ok "S28c check lists them, and the page that lacks type:; the store's own file stays out" || no "S28c ($RC)"
t R28 worktree add pg28
printf -- '---\nid: 20261114-090000-ww-0104\ntype: memo\n---\n# New\n' >"$W/R28.worktrees/pg28/Memos/new.md"
t R28 git -w pg28 commit -m 'a memo without its topic'
r1=$RC
has "the frontmatter has no topic" && m1=1 || m1=0
printf -- '---\nid: 20261114-090000-ww-0104\ntype: memo\ntopic: office\n---\n# New\n' >"$W/R28.worktrees/pg28/Memos/new.md"
t R28 git -w pg28 commit -m 'a memo with its topic'
r2=$RC
t R28 check -w pg28
[ "$r1" = 1 ] && [ "$m1" = 1 ] && [ "$r2" = 0 ] && [ "$RC" = 0 ] && has "pg28 passes TopicTree's checks" &&
	ok "S28d a hand commit of a page that lacks its topic is refused; with it the commit and the branch check pass, no change record needed" || no "S28d ($r1 $m1 $r2 $RC)"
printf -- '---\nid: 20261114-090000-ww-0105\ntype: memo\ntopic: home\n---\n# Mail\n\nWrite to erin@example.com.\n' >"$W/R28.worktrees/pg28/Elsewhere/mail.md"
t R28 git -w pg28 commit -m 'a typed memo with an e-mail address'
r1=$RC
has "e-mail address" && m1=1 || m1=0
printf '# Plain\n\nWrite to frank@example.com.\n' >"$W/R28.worktrees/pg28/Elsewhere/mail.md"
t R28 git -w pg28 commit -m 'a note of the store'
[ "$r1" = 1 ] && [ "$m1" = 1 ] && [ "$RC" = 0 ] &&
	ok "S28e the commit hook holds a page named by type: to the refusal patterns and lets the store's own file through" || no "S28e ($r1 $m1 $RC)"
# A page edited in place: a line added above a problem the page already had
# brings no problem, in the commit hook and in the branch check.
printf -- '---\nid: 20261114-090000-ww-0106\ntype: memo\ntopic: nosuch\n---\n# Odd\n' >"$W/raw28/Memos/odd.md"
push28 'a memo whose topic is not in the tree'
t R28 sync
t R28 worktree add pg28b
printf -- '---\nid: 20261114-090000-ww-0106\ntype: memo\naliases: [Odd]\ntopic: nosuch\n---\n# Odd\n' >"$W/R28.worktrees/pg28b/Memos/odd.md"
t R28 git -w pg28b commit -m 'a line above the memo'"'"'s old problem'
r1=$RC
t R28 check -w pg28b
[ "$r1" = 0 ] && [ "$RC" = 0 ] && ok "S28f a line added above a page's old problem passes the commit hook and the branch check" || no "S28f ($r1 $RC)"
# A slip elsewhere in a frontmatter does not take a page out of the rules: its
# kind key still names its kind.
printf -- '---\ntype: memo\ntopic: [home\n---\n# Slip\n\nWrite to grace@example.com.\n' >"$W/R28.worktrees/pg28b/Elsewhere/slip.md"
t R28 git -w pg28b commit -m 'a typed memo with a slip and an e-mail address'
[ "$RC" = 1 ] && has "e-mail address" && ok "S28g a page whose frontmatter has a slip is held to the refusal patterns by its kind key" || no "S28g ($RC)"
# While topictree.yaml cannot be read, which files are pages is not known: the
# hooks still hold every Markdown file to the rules that need no settings.
printf 'owners: [owner@example.invalid]\nkinds: [\n' >"$W/raw28/topictree.yaml"
push28 'settings that cannot be read'
t R28 sync
printf '\nWrite to henry@example.com.\n' >>"$W/R28/Memos/fan.md"
g R28 add Memos/fan.md
OUT=$(g R28 commit -q -m 'an e-mail address in a page while the settings are broken' 2>&1)
RC=$?
show R28
[ "$RC" != 0 ] && has "e-mail address" && ok "S28h while the settings cannot be read, a page is still held to the refusal patterns" || no "S28h ($RC)"
g R28 reset -q

echo "== S29 the hook line's places, the pre-push hook's comparison, the push's retry, rebase's edges, a HEAD-based normalization"
git init -q --bare -b dev "$W/r29.git"
g seed push -q "$W/r29.git" main:dev
git clone -q -b dev "$W/r29.git" "$W/raw29"
cfg raw29
t P29 init --host p9 --remote "$W/r29.git" --branch dev
ls "$W/P29/.git/hooks/"*.sample >/dev/null 2>&1 && grep -q -F "TopicTree's hook line" "$W/P29/.git/hooks/pre-commit" && grep -q -F "TopicTree's hook line" "$W/P29/.git/hooks/pre-push" && [ -z "$(g P29 config --get core.hooksPath)" ] &&
	ok "S29a a new clone's sample hooks are not the store's: init writes TopicTree's two files there, without core.hooksPath" || no "S29a"
printf '#!/bin/sh\necho "the store%ss own check"\n' "'" >"$W/P29/.git/hooks/pre-commit"
mv "$W/P29/.git/hooks/pre-push" "$W/P29/pre-push.kept"
t P29 init --host p9
[ "$RC" = 0 ] && has "holds the store's own hooks (pre-commit)" && has "  pre-commit: topictree_git=" && has "  pre-push: topictree_git=" &&
	grep -q "the store's own check" "$W/P29/.git/hooks/pre-commit" && [ ! -e "$W/P29/.git/hooks/pre-push" ] &&
	ok "S29b where the hook folder holds the store's own hooks, init writes nothing there and prints the lines to add" || no "S29b ($RC)"
t P29 check
[ "$RC" = 1 ] && has ".git/hooks/pre-commit:1: TopicTree's hook line is missing" && has ".git/hooks/pre-push:1: TopicTree's hook line is missing" && grep -q "the store's own check" "$W/P29/.git/hooks/pre-commit" &&
	ok "S29c check reports both missing lines and adds neither" || no "S29c ($RC)"
mv "$W/P29/pre-push.kept" "$W/P29/.git/hooks/pre-push"
printf '#!/bin/sh\n' >"$W/P29/.git/hooks/pre-commit"
printf '%s\n' 'topictree_git=$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null) && [ -d "$topictree_git/topictree" ] || topictree_git=$(git rev-parse --absolute-git-dir); [ ! -e "$topictree_git/topictree/topictree" ] || "$topictree_git/topictree/topictree" hook pre-commit || exit 1' >>"$W/P29/.git/hooks/pre-commit"
t P29 check
[ "$RC" = 0 ] && has "No problems." && ok "S29d the exact line in a store's own hook file satisfies check" || no "S29d ($RC)"
t Q29 init --host q9 --remote "$W/r29.git" --branch dev
g Q29 config core.hooksPath githooks
mkdir -p "$W/Q29/githooks"
t Q29 init --host q9
[ "$RC" = 0 ] && has "lies inside the working tree" && has "  pre-push: topictree_git=" && [ -z "$(ls "$W/Q29/githooks")" ] &&
	ok "S29e a hook folder inside the working tree gets nothing written" || no "S29e ($RC)"
mkdir -p "$W/globalhooks"
git config --global core.hooksPath "$W/globalhooks"
t G29 init --host g9 --remote "$W/r29.git" --branch dev
git config --global --unset core.hooksPath
[ "$RC" = 0 ] && has "is named by core.hooksPath in file:" && has "serves every repository on this machine" && [ -z "$(ls "$W/globalhooks")" ] &&
	ok "S29f a hook folder named by a core.hooksPath outside the repository gets nothing written" || no "S29f ($RC)"
# The pre-push hook compares what the pushed commits bring with the remote's
# head alone: a hand merge in the store folder, pushed with plain git.
mkdir -p "$W/P29/records/2026-11/16"
printf -- '---\nid: 20261116-090000-p9-0001\ntime: 2026-11-16T09:00:00\nkind: note\nhost: p9\ntopic: lan\n---\nA hand note.\n' >"$W/P29/records/2026-11/16/20261116-090000-p9-0001.md"
tw "The wired network." P29 topic add lan --under home
g P29 add records
OUT=$(g P29 commit -q -m 'note lan: a hand note' 2>&1)
r1=$?
g raw29 pull -q origin dev
printf 'format: 3\nowners: [owner@example.invalid]\ntimezone: Asia/Taipei\npaths:\n  records/: {kind: record}\n  pages/: {kind: page}\n  lists/: {kind: list}\n  tasks/: {kind: task}\nfields:\n  room: {type: text, kinds: [note], required: true}\n' >"$W/raw29/topictree.yaml"
g raw29 commit -q -am 'settings: a note names its room'
g raw29 push -q origin dev
g P29 fetch -q origin
g P29 merge -q --no-edit refs/remotes/origin/dev
OUT=$(g P29 push -q origin dev 2>&1)
RC=$?
[ "$r1" = 0 ] && [ "$RC" != 0 ] && has "the required field room is missing" && [ "$(git -C "$W/r29.git" log -1 --format=%s dev)" = "settings: a note names its room" ] &&
	ok "S29g the pre-push hook refuses a push whose commits bring a problem to the remote's head" || no "S29g ($r1 $RC)"
g P29 reset -q --hard refs/remotes/origin/dev
# A failed push is tried again after a fresh fetch and combination.
printf '#!/bin/sh\n[ -f "$GIT_DIR/rejected-once" ] && exit 0\n: >"$GIT_DIR/rejected-once"\necho "rejected once" >&2\nexit 1\n' >"$W/r29.git/hooks/pre-receive"
chmod 755 "$W/r29.git/hooks/pre-receive"
tw "Pushed on the second try." P29 add note --topic lan --set room=office
[ "$RC" = 0 ] && has "pushed" && [ -f "$W/r29.git/rejected-once" ] && [ "$(g P29 rev-parse HEAD)" = "$(git -C "$W/r29.git" rev-parse dev)" ] &&
	ok "S29h a refused push is tried again after a fresh combination" || no "S29h ($RC)"
printf '#!/bin/sh\necho "rejected always" >&2\nexit 1\n' >"$W/r29.git/hooks/pre-receive"
tw "Never pushed." P29 add note --topic lan --set room=office
[ "$RC" = 3 ] && has "NOT pushed: the push failed" && ok "S29i a push refused every time stops after the bounded tries, exit 3" || no "S29i ($RC)"
# The remote moves, and a reading command takes it in: the store folder still cannot
# push, so the kept stop stays until a push goes through.
printf '#!/bin/sh\nexit 0\n' >"$W/r29.git/hooks/pre-receive"
g raw29 pull -q origin dev
g raw29 commit -q --allow-empty -m 'the remote moves'
g raw29 push -q origin dev
printf '#!/bin/sh\necho "rejected always" >&2\nexit 1\n' >"$W/r29.git/hooks/pre-receive"
t P29 topic list
t P29 status
has "pushes held back since" && has "the push failed" && ok "S29i2 a read that takes the remote in keeps the push-failed stop" || no "S29i2"
printf '#!/bin/sh\nexit 0\n' >"$W/r29.git/hooks/pre-receive"
t P29 sync
[ "$RC" = 0 ] && has "sync: pushed 2" && ok "S29j the waiting commit is pushed by the next sync, with the merge of what the remote gained" || no "S29j ($RC)"
# rebase: a commit whose change the remote holds already is left out; a merge
# commit is not re-applied, the commits it joined are.
g raw29 pull -q origin dev
printf 'format: 3\nowners: [owner@example.invalid]\ntimezone: Asia/Taipei\npaths:\n  records/: {kind: record}\n  pages/: {kind: page}\n  lists/: {kind: list}\n  tasks/: {kind: task}\nsync: rebase\nfields:\n  room: {type: text, kinds: [note], required: true}\n' >"$W/raw29/topictree.yaml"
g raw29 commit -q -am 'settings: rebase'
g raw29 push -q origin dev
t P29 sync
mkdir -p "$W/P29/docs" "$W/raw29/docs"
printf 'the same text\n' >"$W/P29/docs/same.md"
g P29 add docs/same.md
g P29 commit -q -m 'docs: the same file, made here'
g raw29 pull -q origin dev
printf 'the same text\n' >"$W/raw29/docs/same.md"
g raw29 add docs/same.md
g raw29 commit -q -m 'docs: the same file, made on the other machine'
g raw29 push -q origin dev
t P29 sync
[ "$RC" = 0 ] && has "sync: nothing to push" && [ "$(g P29 rev-parse HEAD)" = "$(git -C "$W/r29.git" rev-parse dev)" ] &&
	ok "S29k rebase leaves out a commit whose change the remote holds already" || no "S29k ($RC)"
g P29 switch -q -c side29
printf 'from the side branch\n' >"$W/P29/docs/side.md"
g P29 add docs/side.md
g P29 commit -q -m 'docs: a side file'
g P29 switch -q dev
printf 'on dev\n' >"$W/P29/docs/dev.md"
g P29 add docs/dev.md
g P29 commit -q -m 'docs: a dev file'
g P29 merge -q --no-ff --no-edit side29
g raw29 pull -q origin dev
printf 'remote\n' >"$W/raw29/docs/remote.md"
g raw29 add docs/remote.md
g raw29 commit -q -m 'docs: a remote file'
g raw29 push -q origin dev
t P29 sync
[ "$RC" = 0 ] && has "sync: re-applied 2, pushed 2" && [ -z "$(g P29 log --merges --format=%H refs/remotes/origin/dev~2..HEAD)" ] &&
	[ -f "$W/P29/docs/side.md" ] && [ -f "$W/P29/docs/dev.md" ] && [ -f "$W/P29/docs/remote.md" ] &&
	ok "S29l rebase re-applies the commits a hand merge joined, not the merge" || no "S29l ($RC)"
# A normalization is committed on HEAD alone: another writer's staged change
# stays staged and out of it. The page arrives from another machine with a
# byte order mark, which an arriving commit may carry.
g raw29 pull -q origin dev
mkdir -p "$W/raw29/pages"
printf '\357\273\277# LAN\n\n## What it is\nThe wired network.\n' >"$W/raw29/pages/lan.md"
g raw29 add pages/lan.md
g raw29 commit -q -m 'pages: lan with a byte order mark, from another machine'
g raw29 push -q origin dev
t P29 sync
printf 'staged by another writer\n' >"$W/P29/docs/staged.md"
g P29 add docs/staged.md
printf '\n## Current setup\nOne switch.\n' >>"$W/P29/pages/lan.md"
t P29 checkin pages/lan.md --why "Added the setup."
[ "$RC" = 0 ] && has "committed alone first" && [ "$(g P29 show --name-only --format= HEAD~1)" = "pages/lan.md" ] &&
	[ "$(g P29 log -1 --format=%an HEAD~1)" = "TopicTree p9" ] && [ "$(g P29 status --porcelain -- docs/staged.md)" = "A  docs/staged.md" ] &&
	ok "S29m a normalization is committed on HEAD alone, under TopicTree's identity; another writer's staged change stays staged" || no "S29m ($RC)"

# A sync killed after the files were updated and before the branch moved: the
# next call finishes it. A plain commit made in between takes the remote's
# changes in with it, and never reverts them.
g P29 reset -q -- docs/staged.md
g raw29 pull -q origin dev
printf 'after a killed sync\n' >"$W/raw29/docs/killed.md"
g raw29 add docs/killed.md
g raw29 commit -q -m 'docs: a file that arrives during a killed sync'
g raw29 push -q origin dev
DIE=after-files
t P29 sync
r1=$RC
DIE=""
staged=$(g P29 status --porcelain --untracked-files=no -- docs/killed.md)
t P29 sync
[ "$r1" = 137 ] && [ "$staged" = "A  docs/killed.md" ] && [ "$RC" = 0 ] && has "finished a combination with the remote" &&
	[ "$(g P29 rev-parse HEAD)" = "$(git -C "$W/r29.git" rev-parse dev)" ] && [ -z "$(g P29 status --porcelain --untracked-files=no)" ] && [ ! -f "$W/P29/.git/topictree/placing" ] &&
	ok "S29n a sync killed between updating the files and moving the branch is finished by the next call" || no "S29n ($r1 $RC)"
g raw29 pull -q origin dev
printf 'the Mac changed this\n' >"$W/raw29/docs/killed.md"
g raw29 commit -q -am 'docs: the Mac changes the file again'
g raw29 push -q origin dev
DIE=after-files
t P29 sync
r1=$RC
DIE=""
printf 'An unrelated edit by a script.\n' >>"$W/P29/README.md"
g P29 commit -q -am 'a script commits everything'
t P29 sync
[ "$r1" = 137 ] && [ "$RC" = 0 ] && [ "$(git -C "$W/r29.git" show dev:docs/killed.md)" = "the Mac changed this" ] &&
	[ "$(g P29 rev-list --count refs/remotes/origin/dev..HEAD)" = 0 ] && [ ! -f "$W/P29/.git/topictree/placing" ] &&
	ok "S29o a plain commit made after a killed sync keeps the remote's change, and the next sync pushes it without reverting anything" || no "S29o ($r1 $RC)"
# The pre-push line shares the hook's standard input with the store's own
# lines after it; put after them, it refuses rather than check nothing.
cp "$W/P29/.git/hooks/pre-push" "$W/P29/pre-push.topictree"
{
	printf '#!/bin/sh\n'
	sed -n '3p' "$W/P29/pre-push.topictree"
	printf 'n=$(wc -l | tr -d " ")\necho "the store saw $n ref line(s)" >&2\n'
} >"$W/P29/.git/hooks/pre-push"
chmod 755 "$W/P29/.git/hooks/pre-push"
g P29 commit -q --allow-empty --no-verify -m "a token in a message: $TOK"
OUT=$(g P29 push -q origin dev 2>&1)
r1=$?
o1=$OUT
g P29 reset -q HEAD~1
g P29 commit -q --allow-empty -m 'an empty commit pushed by hand'
OUT=$(g P29 push -q origin dev 2>&1)
r2=$?
o2=$OUT
{
	printf '#!/bin/sh\n'
	printf 'n=$(wc -l | tr -d " ")\necho "the store saw $n ref line(s)" >&2\n'
	sed -n '3p' "$W/P29/pre-push.topictree"
} >"$W/P29/.git/hooks/pre-push"
g P29 commit -q --allow-empty -m 'another empty commit'
OUT=$(g P29 push -q origin dev 2>&1)
r3=$?
cp "$W/P29/pre-push.topictree" "$W/P29/.git/hooks/pre-push"
[ "$r1" != 0 ] && printf '%s\n' "$o1" | grep -q "looks like a GitHub token" && [ "$r2" = 0 ] && printf '%s\n' "$o2" | grep -q "the store saw 1 ref line" &&
	[ "$r3" != 0 ] && has "standard input names no ref" &&
	ok "S29p the pre-push line hands the refs on to the store's own lines, and refuses when they read them first" || no "S29p ($r1 $r2 $r3)"
g P29 reset -q refs/remotes/origin/dev
# The line steps aside in a clone without TopicTree's binary, such as the
# user's own clone that a store's hook installer gave it.
git clone -q "$W/r29.git" "$W/own29"
cp "$W/P29/.git/hooks/pre-commit" "$W/P29/.git/hooks/pre-push" "$W/own29/.git/hooks/"
printf 'edited in the user own clone\n' >>"$W/own29/README.md"
OUT=$(git -C "$W/own29" commit -q -am 'a commit in the user own clone' 2>&1)
r1=$?
OUT2=$(git -C "$W/own29" push -q origin dev 2>&1)
r2=$?
[ "$r1" = 0 ] && [ -z "$OUT" ] && [ "$r2" = 0 ] && ok "S29q in a clone without TopicTree's binary the line steps aside: commits and pushes go on" || no "S29q ($r1 $r2)"
t P29 sync
# A hook file of TopicTree's that someone has added to is never rewritten.
cat >"$W/P29/.git/hooks/pre-commit" <<'HOOK'
#!/bin/sh
# TopicTree's hook line, written by topictree init. TopicTree does not rewrite this file; topictree check reports the line when it is missing.
topictree_git=$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null) && [ -d "$topictree_git/topictree" ] || topictree_git=$(git rev-parse --absolute-git-dir); [ ! -e "$topictree_git/topictree/topictree" ] || "$topictree_git/topictree/topictree" hook pre-commit || exit 1
HOOK
printf 'echo "a line the user added"\n' >>"$W/P29/.git/hooks/pre-commit"
t P29 init --host p9
[ "$RC" = 0 ] && grep -q "a line the user added" "$W/P29/.git/hooks/pre-commit" && has "hook line is in place" &&
	ok "S29r init leaves a hook file of TopicTree's that someone has added to as it is" || no "S29r ($RC)"
# sync names a refusal before it begins on its first line.
(printf 'Holder.\n' | TT_TEST_HOLD=4 TT_TEST_HOLD_MARK="$W/held-p29" TT_STORE_DIR="$W/P29" TT_STALE=0 $TSH "$TT" add note --topic lan --set room=office >"$W/hold29.out" 2>&1) &
hp=$!
wait_for "$W/held-p29" || no "S29s setup: the holder never took the lock, so the check below proves nothing"
OUT=$(TOPICTREE_LOCK_WAIT=0 TT_STORE_DIR="$W/P29" $TSH "$TT" sync 2>/dev/null </dev/null)
RC=$?
wait "$hp"
[ "$RC" = 1 ] && [ "$(printf '%s\n' "$OUT" | head -n 1)" = "sync: refused, another session is writing to this store folder; try again in a minute. Nothing written." ] &&
	ok "S29s sync with the store folder's lock held: its first line names the refusal, exit 1" || no "S29s ($RC: $OUT)"
# A retry after a failed push re-applies the same commits again; the count
# says how many were re-applied, once (rebase mode).
cat >"$W/r29.git/hooks/pre-receive" <<'HOOK'
#!/bin/sh
[ -f "$GIT_DIR/moved-once" ] && exit 0
: >"$GIT_DIR/moved-once"
q() { env -u GIT_QUARANTINE_PATH -u GIT_OBJECT_DIRECTORY -u GIT_ALTERNATE_OBJECT_DIRECTORIES "$@"; }
tree=$(git rev-parse refs/heads/dev^{tree})
c=$(GIT_AUTHOR_NAME=other GIT_AUTHOR_EMAIL=other@example.invalid GIT_COMMITTER_NAME=other GIT_COMMITTER_EMAIL=other@example.invalid q git commit-tree "$tree" -p refs/heads/dev -m 'another machine, during the push')
q git update-ref refs/heads/dev "$c"
echo "the remote moved meanwhile" >&2
exit 1
HOOK
chmod 755 "$W/r29.git/hooks/pre-receive"
t P29 sync
printf 'one more hand note\n' >"$W/P29/docs/retry.md"
g P29 add docs/retry.md
g P29 commit -q -m 'docs: a hand note pushed after a retry'
t P29 sync
[ "$RC" = 0 ] && has "sync: re-applied 1, pushed 1" && [ -f "$W/r29.git/moved-once" ] && [ "$(g P29 rev-parse HEAD)" = "$(git -C "$W/r29.git" rev-parse dev)" ] &&
	ok "S29t a push refused once while the remote moved is combined again and pushed; the count is not doubled" || no "S29t ($RC)"
printf '#!/bin/sh\nexit 0\n' >"$W/r29.git/hooks/pre-receive"
# rebase keeps a commit that was empty from the start; it leaves out, and
# names, one whose change the remote holds already.
g P29 commit -q --allow-empty -m 'a marker, empty from the start'
g raw29 pull -q origin dev
printf 'remote again\n' >"$W/raw29/docs/remote2.md"
g raw29 add docs/remote2.md
g raw29 commit -q -m 'docs: another remote file'
g raw29 push -q origin dev
t P29 sync
[ "$RC" = 0 ] && has "sync: re-applied 1, pushed 1" && [ "$(g P29 log -1 --format=%s)" = "a marker, empty from the start" ] &&
	ok "S29u rebase keeps a commit that was empty from the start" || no "S29u ($RC)"
# init's own commit of a new topictree.yaml brings no warning that it is missing.
git init -q --bare -b dev "$W/w29.git"
git init -q -b dev "$W/w29seed"
cfg w29seed
mkdir -p "$W/w29seed/lists"
printf -- '- home: The house.\n' >"$W/w29seed/lists/area.md"
g w29seed add -A
g w29seed commit -q -m 'a store without settings'
g w29seed push -q "$W/w29.git" dev
t W29 init --host w9 --remote "$W/w29.git" --branch dev --owner owner@example.invalid --timezone Asia/Taipei
[ "$RC" = 0 ] && ! has "warning: there is no topictree.yaml" && has "Wrote topictree.yaml" &&
	ok "S29v init's commit of a new topictree.yaml brings no warning that the file is missing" || no "S29v ($RC)"

echo "== S30 a combination the check before the push stops stays, its pushes held back; status and find --json say why"
git init -q --bare -b dev "$W/r30.git"
g seed push -q "$W/r30.git" main:dev
git clone -q -b dev "$W/r30.git" "$W/raw30"
cfg raw30
t H30 init --host h9 --remote "$W/r30.git" --branch dev
tw "The wired network." H30 topic add lan --under home
# A hand note waits unpushed; another machine makes room required and writes a
# note of its own.
mkdir -p "$W/H30/records/2026-11/16"
printf -- '---\nid: 20261116-090000-h9-0001\ntime: 2026-11-16T09:00:00\nkind: note\nhost: h9\ntopic: lan\n---\nA hand note.\n' >"$W/H30/records/2026-11/16/20261116-090000-h9-0001.md"
g H30 add records
OUT=$(g H30 commit -q -m 'note lan: a hand note' 2>&1)
g raw30 pull -q origin dev
printf 'format: 3\nowners: [owner@example.invalid]\ntimezone: Asia/Taipei\npaths:\n  records/: {kind: record}\n  pages/: {kind: page}\n  lists/: {kind: list}\n  tasks/: {kind: task}\nfields:\n  room: {type: text, kinds: [note], required: true}\n' >"$W/raw30/topictree.yaml"
mkdir -p "$W/raw30/records/2026-11/16"
printf -- '---\nid: 20261116-080000-m9-0001\ntime: 2026-11-16T08:00:00\nkind: note\nhost: m9\ntopic: lan\nroom: office\n---\nA note from another machine.\n' >"$W/raw30/records/2026-11/16/20261116-080000-m9-0001.md"
g raw30 add -A
g raw30 commit -q -m 'settings: a note names its room; a note from another machine'
g raw30 push -q origin dev
# Format 3's reads leave combining to sync and the writes.
t H30 sync
r0=$RC
o0=$OUT
t H30 log lan
[ "$r0" = 3 ] && printf '%s\n' "$o0" | grep -q "stopped by the check before the push" && [ "$RC" = 0 ] && has "A note from another machine." && grep -q required "$W/H30/topictree.yaml" &&
	[ "$(git -C "$W/r30.git" log -1 --format=%s dev)" = "settings: a note names its room; a note from another machine" ] &&
	ok "S30a a sync whose combination the check before the push stops keeps the remote's commits here, pushes nothing and says so" || no "S30a ($r0 $RC)"
t H30 now
[ "$RC" = 0 ] && has "note: nothing is pushed from this store folder since " && ok "S30b while the pushes are held back, every reading command says so" || no "S30b ($RC)"
t H30 status
[ "$RC" = 0 ] && has "pushes held back since " && has ": stopped by the check before the push: records/2026-11/16/20261116-090000-h9-0001.md:1: the required field room is missing or empty" &&
	ok "S30c status says the store folder's pushes are held back, since when and why" || no "S30c ($RC)"
t H30 find --json --kind note --topic lan
[ "$RC" = 0 ] && has '"sync_stop":{"state":"held back","reason":"check",' && has '"commit":"note lan: a hand note"' && has '"id":"20261116-080000-m9-0001"' &&
	ok "S30d find --json carries the held-back state in its top-level key" || no "S30d ($RC)"
tw "Written while the pushes are held back." H30 add note --topic lan --set room=office
[ "$RC" = 3 ] && has "NOT pushed: the check before the push stopped it" && [ "$(g H30 log -1 --format=%s HEAD^)" = "sync h9: merge 1 commit from origin/dev" ] &&
	ok "S30e a write goes on the combination and waits" || no "S30e ($RC)"
t H30 sync
[ "$RC" = 3 ] && has "sync: stopped by the check before the push: " && ! has "taken in all the same" &&
	ok "S30f sync with nothing new from the remote stops on the check again, exit 3" || no "S30f ($RC)"
# Another machine makes room optional again: the next sync's check passes and
# every waiting commit is pushed.
printf 'format: 3\nowners: [owner@example.invalid]\ntimezone: Asia/Taipei\npaths:\n  records/: {kind: record}\n  pages/: {kind: page}\n  lists/: {kind: list}\n  tasks/: {kind: task}\nfields:\n  room: {type: text, kinds: [note]}\n' >"$W/raw30/topictree.yaml"
g raw30 commit -q -am 'settings: room is optional again'
g raw30 push -q origin dev
t H30 sync
[ "$RC" = 0 ] && has "sync: pushed" && [ "$(g H30 rev-parse HEAD)" = "$(git -C "$W/r30.git" rev-parse dev)" ] &&
	ok "S30g once a later commit resolves the problem, sync pushes every waiting commit" || no "S30g ($RC)"
t H30 status
r1=$RC
s1=$OUT
t H30 find --json --kind note --topic lan
[ "$r1" = 0 ] && ! printf '%s\n' "$s1" | grep -q -e "held back" -e "behind the remote" && [ "$RC" = 0 ] && has '"sync_stop":null}' &&
	ok "S30h the push clears the held-back state: status names none and find --json's key is null" || no "S30h ($r1 $RC)"
# A conflict leaves the store folder behind; the next attempt that takes the remote in
# and pushes clears it.
g raw30 pull -q origin dev
printf 'base\n' >"$W/raw30/c30.txt"
g raw30 add c30.txt
g raw30 commit -q -m 'a shared file'
g raw30 push -q origin dev
t H30 sync
printf 'copy side\n' >"$W/H30/c30.txt"
OUT=$(g H30 commit -q -am 'c30: the store folder side' 2>&1)
printf 'remote side\n' >"$W/raw30/c30.txt"
g raw30 commit -q -am 'c30: the remote side'
g raw30 push -q origin dev
t H30 sync
r1=$RC
t H30 status
s1=$OUT
t H30 find --json --kind note --topic lan
[ "$r1" = 3 ] && printf '%s\n' "$s1" | grep -q -F "behind the remote since " && printf '%s\n' "$s1" | grep -q -F ": stopped, conflict in c30.txt" &&
	has '"sync_stop":{"state":"behind","reason":"conflict",' && has '"commit":null' &&
	ok "S30i after a conflict, status and find --json say the store folder is behind the remote, and why" || no "S30i ($r1)"
printf 'copy side\n' >"$W/raw30/c30.txt"
g raw30 commit -q -am 'c30: the remote takes the store folder side'
g raw30 push -q origin dev
t H30 sync
r1=$RC
t H30 status
[ "$r1" = 0 ] && [ "$RC" = 0 ] && ! has "behind the remote" && ok "S30j the next sync that takes the remote in and pushes clears it" || no "S30j ($r1 $RC)"
# An unreachable remote: behind, and cleared once it can be reached again.
url30=$(g H30 config --get remote.origin.url)
g H30 remote set-url origin "$W/nowhere30.git"
t H30 sync
r1=$RC
t H30 status
s1=$OUT
g H30 remote set-url origin "$url30"
t H30 sync
r2=$RC
t H30 status
[ "$r1" = 1 ] && printf '%s\n' "$s1" | grep -q -F "behind the remote since " && printf '%s\n' "$s1" | grep -q -F ": stopped, the remote cannot be reached" &&
	[ "$r2" = 0 ] && ! has "behind the remote" && ok "S30k an unreachable remote leaves the store folder behind until it is reached again" || no "S30k ($r1 $r2)"

echo "== S19 switching a copy from the development branch to main"
t A sync
t A init --host aa --branch main
[ "$RC" = 0 ] && [ "$(g A symbolic-ref --short HEAD)" = main ] && ok "S19a init --branch main switches the store folder" || no "S19a ($RC)"
t A topic list
[ "$RC" = 0 ] && has "home: " && ! has "network" && ok "S19b the store folder now reads main: the tree's values, and none of dev's topics" || no "S19b"
git -C "$W/remote.git" update-ref refs/heads/dev "$(g seed rev-parse main)"
t A init --host aa --branch dev
[ "$RC" = 1 ] && has "rewritten" && [ "$(g A symbolic-ref --short HEAD)" = main ] && ok "S19c switching back to a rewritten branch is refused before anything changes" || no "S19c ($RC)"


echo "== S60 routes and proposals, on tests/stores/routes"
mkdir -p "$W/raw60" && cp -RP "$BASE/stores/routes/." "$W/raw60/"
find "$W/raw60" -name .keep -type f -exec rm -f {} +
git init -q --bare -b dev "$W/r60.git"
git init -q -b dev "$W/raw60"
g raw60 add -A
g raw60 -c user.name=seed -c user.email=seed@example.invalid commit -q -m seed
g raw60 push -q "$W/r60.git" dev
t R60 init --host r6 --remote "$W/r60.git" --branch dev
tw "The garage." R60 value add room garage
P60=$(printf '%s\n' "$OUT" | sed -n 's/^proposed \(p[0-9a-f]*\)$/\1/p')
[ "$RC" = 1 ] && [ -n "$P60" ] && clean_copy R60 && ok "S60a a new list value is kept as a proposal: nothing is written" || no "S60a ($RC)"
tw "The garage." R60 value add room garage
DIE=after-commit
confirm R60
DIE=
r1=$RC
if grep -q garage "$W/R60/lists/room.md" || ! g R60 show HEAD:lists/room.md | grep -q garage; then echo "    (S60f: not the state expected after the kill)"; fi
t R60 sync
[ "$r1" = 137 ] && [ "$RC" = 0 ] && grep -q '^- garage: The garage\.$' "$W/R60/lists/room.md" && clean_copy R60 && git -C "$W/r60.git" show dev:lists/room.md | grep -q garage &&
	ok "S60f a confirmed list write killed after its commit is finished by the next call: the working tree follows, and it is pushed" || no "S60f ($r1 $RC)"
t R60 status "$P60"
[ "$RC" = 1 ] && has "no proposal $P60 waits" && ok "S60g and the proposal that write committed is gone" || no "S60g ($RC)"
rm "$W/R60/pages/ups.md"
t R60 checkin pages/ups.md --why "The UPS was retired."
DIE=after-commit
confirm R60
DIE=
r1=$RC
tw "After the interrupted confirm." R60 add note --topic wifi
[ "$r1" = 137 ] && [ "$RC" = 0 ] && clean_copy R60 && ! git -C "$W/r60.git" cat-file -e dev:pages/ups.md 2>/dev/null && [ -z "$(find "$W/R60/.git/topictree/proposals" -type f 2>/dev/null)" ] &&
	ok "S60h a confirmed check-in killed after its commit is finished by the next write: its record is placed, its proposal goes, and it is pushed" || no "S60h ($r1 $RC)"
t R60 worktree add fix60
WF60="$W/R60.worktrees/fix60"
printf '\nThen wait a minute.\n' >>"$WF60/Guides/howto.md"
OUT=$(CLAUDECODE=1 git -C "$WF60" -c user.name=Agent -c user.email=agent@example.invalid commit -q -am "the guide, on a branch" 2>&1)
r1=$?
t R60 check -w fix60
[ "$r1" = 0 ] && [ "$RC" = 0 ] && has "Guides/howto.md: route ask" && has "passes TopicTree's checks" &&
	ok "S60i on a worktree's branch an agent's commit to an ask path passes, and the branch check names it for the user's merge" || no "S60i ($r1 $RC)"
printf '\nOne more term.\n' >>"$WF60/Legal/terms.md"
OUT=$(CLAUDECODE=1 git -C "$WF60" -c user.name=Agent -c user.email=agent@example.invalid commit -q --no-verify -am "past the hook, on a branch" 2>&1)
t R60 check -w fix60
[ "$RC" = 1 ] && has "Legal/terms.md:1: the route of this path is refused" && ok "S60j a refused path stays refused on a branch: the branch check stops a commit that skipped the hook" || no "S60j ($RC)"
f60="$W/R60/records/2026-11/11/20261111-090000-nas-d001.md"
sed 's/^Replaced the UPS battery\.$/Replaced the UPS battery twice./' "$f60" >"$f60.tmp" && mv "$f60.tmp" "$f60"
OUT=$(g R60 -c user.name=Owner -c user.email=owner@example.com commit -q -am "the owner corrects a record by hand" 2>&1)
RC=$?
printf '%s\n' "$OUT" | sed "s/^/    [git rc=$RC] /"
[ "$RC" = 0 ] && has "warning" && has "records are add-only" && ok "S60k the user's own commit that changes a record is warned of, not refused" || no "S60k ($RC)"
t R60 sync
r1=$RC
o1=$OUT
t R60 check changes
[ "$r1" = 0 ] && printf '%s\n' "$o1" | grep -q "sync: pushed" && has "a record changed by hand (+1 -1 lines)" && ok "S60l it passes the check before the push, and check changes lists it" || no "S60l ($r1 $RC)"
printf '\nOne more term.\n' >>"$W/R60/Legal/terms.md"
g R60 -c user.name=Agent -c user.email=agent@example.invalid commit -q --no-verify -am "past the hook"
t R60 sync
[ "$RC" = 3 ] && has "stopped by the check before the push" && has "Legal/terms.md: the route of this path is refused" &&
	ok "S60m an agent's commit on a refused path that skipped the hook is stopped by the check before the push" || no "S60m ($RC)"
t R60 status
has "pushes held back" && ok "S60n and status says the store folder's pushes are held back" || no "S60n"

echo "== S70 page writes at the same moment, in one copy and from two machines, on tests/stores/write"
mkdir -p "$W/raw70" && cp -RP "$BASE/stores/write/." "$W/raw70/"
git init -q --bare -b dev "$W/r70.git"
git init -q -b dev "$W/raw70"
g raw70 add -A
g raw70 -c user.name=seed -c user.email=seed@example.invalid commit -q -m seed
g raw70 push -q "$W/r70.git" dev
t M71 init --host m1 --remote "$W/r70.git" --branch dev
t M72 init --host m2 --remote "$W/r70.git" --branch dev
day70="Daily/2026/11/2026-11-15.md"
# bg70 <store folder> <out file> <text> <arguments>: a call that runs beside another
bg70() {
	b_copy=$1
	b_out=$2
	b_text=$3
	shift 3
	(
		printf '%s\n' "$b_text" | TT_STORE_DIR="$W/$b_copy" TT_STALE=0 $TSH "$TT" "$@" >"$W/$b_out" 2>&1
		echo $? >"$W/$b_out.rc"
	) &
}
# Two entries written at the same moment in one copy: the store folder's lock takes
# them one after the other, and both land.
bg70 M71 o70a "First of two at once" entry day-2026-11-15 --section '## Entries' --time 10:01
bg70 M71 o70b "Second of two at once" entry day-2026-11-15 --section '## Entries' --time 10:02
wait
sed 's/^/    [o70a] /' "$W/o70a"
sed 's/^/    [o70b] /' "$W/o70b"
[ "$(cat "$W/o70a.rc")" = 0 ] && [ "$(cat "$W/o70b.rc")" = 0 ] && [ "$(git -C "$W/r70.git" show "dev:$day70" | grep -c '^### 10:0[12] ')" = 2 ] && clean_copy M71 &&
	ok "S70a two entries at once in one copy: both are written, each in its own commit, and pushed" || no "S70a ($(cat "$W/o70a.rc") $(cat "$W/o70b.rc"))"
[ "$(g M71 log --format=%s -2 | grep -c '^entry day: ')" = 2 ] && ok "S70b each of them is one commit that holds the page alone" || no "S70b"
# Two new pages at once from two machines: no file in common, so the second
# push combines and both land.
bg70 M71 o70c "Bought on Monday." add task --title "Buy a UPS battery" --topic power
bg70 M72 o70d "Bought on Tuesday." add task --title "Buy a network cable" --topic network
wait
sed 's/^/    [o70c] /' "$W/o70c"
sed 's/^/    [o70d] /' "$W/o70d"
on70() { git -C "$W/r70.git" cat-file -e "dev:$1" 2>/dev/null; }
[ "$(cat "$W/o70c.rc")" = 0 ] && [ "$(cat "$W/o70d.rc")" = 0 ] && on70 "Tasks/Buy a UPS battery.md" && on70 "Tasks/Buy a network cable.md" &&
	ok "S70c two new pages at once from two machines: both are pushed" || no "S70c ($(cat "$W/o70c.rc") $(cat "$W/o70d.rc"))"
# Two entries for one section of one page at once from two machines. Each
# write takes the remote in first and pushes at once, so the second either
# finds the first's entry (exit 0) or meets it at its push: a conflict, which
# git cannot place (exit 3). The agent that meets it runs topictree resolve
# and its write again; either way both entries end on the remote.
t M71 sync
t M72 sync
bg70 M71 o70e "From machine one" entry day-2026-11-15 --section '## Conversations' --time 11:01
bg70 M72 o70f "From machine two" entry day-2026-11-15 --section '## Conversations' --time 11:02
wait
sed 's/^/    [o70e] /' "$W/o70e"
sed 's/^/    [o70f] /' "$W/o70f"
rc1=$(cat "$W/o70e.rc")
rc2=$(cat "$W/o70f.rc")
redo70() { # copy, exit code, time, text: what an agent does after a conflict stop
	[ "$2" = 3 ] || return 0
	grep -q "Run topictree resolve" "$W/$5" || return 1
	t "$1" resolve
	[ "$RC" = 0 ] || return 1
	has "Set aside as" || return 1
	tw "$4" "$1" entry day-2026-11-15 --section '## Conversations' --time "$3"
	[ "$RC" = 0 ] || return 1
	has "is set aside as 1" || return 1
	t "$1" resolve --drop 1
	[ "$RC" = 0 ] && has "Dropped the set-aside version 1"
}
case "$rc1$rc2" in
00 | 03 | 30) ok "S70d two entries at once from two machines: each exits 0 or stops on the conflict ($rc1 $rc2)" ;;
*) no "S70d ($rc1 $rc2)" ;;
esac
redo70 M71 "$rc1" 11:01 "From machine one" o70e && redo70 M72 "$rc2" 11:02 "From machine two" o70f && ok "S70e the one that met the conflict resolves it, writes its entry again and drops what was set aside" || no "S70e"
t M71 sync
t M72 sync
[ "$(git -C "$W/r70.git" show "dev:$day70" | grep -c '^### 11:0[12] From machine ')" = 2 ] && clean_copy M71 && clean_copy M72 &&
	[ "$(g M71 rev-parse HEAD)" = "$(g M72 rev-parse HEAD)" ] && [ -z "$(find "$W/M71/.git/topictree/aside" "$W/M72/.git/topictree/aside" -type f 2>/dev/null)" ] &&
	ok "S70f both entries are on the remote, both copies hold the same commit, and nothing is left set aside" || no "S70f"
t M72 check
[ "$RC" = 0 ] && has "No problems." && ok "S70g and the store reads clean" || no "S70g ($RC)"
# One day's page made on two machines at once: one of them wins; the other
# either finds the page (refused: it exists) or meets it at its push.
bg70 M71 o70h "" add day --date 2026-11-21
bg70 M72 o70i "" add day --date 2026-11-21
wait
sed 's/^/    [o70h] /' "$W/o70h"
sed 's/^/    [o70i] /' "$W/o70i"
rc1=$(cat "$W/o70h.rc")
rc2=$(cat "$W/o70i.rc")
for m in M71 M72; do
	t "$m" status
	if has "stopped, conflict in"; then
		t "$m" resolve
	fi
	t "$m" sync
done
t M71 sync
case "$rc1$rc2" in 00 | 01 | 10 | 03 | 30) rc70=ok ;; *) rc70=bad ;; esac
[ "$rc70" = ok ] && [ "$(git -C "$W/r70.git" ls-tree -r --name-only dev | grep -c '^Daily/2026/11/2026-11-21\.md$')" = 1 ] && [ "$(g M71 rev-parse HEAD)" = "$(g M72 rev-parse HEAD)" ] && clean_copy M71 && clean_copy M72 &&
	ok "S70h one day's page made on two machines at once ends as one page everywhere ($rc1 $rc2)" || no "S70h ($rc1 $rc2)"
tw "After the race" M72 entry day-2026-11-21 --section '## Entries' --time 08:00
[ "$RC" = 0 ] && ok "S70i and it takes an entry afterwards" || no "S70i ($RC)"
# A hand edit checked in on one machine while the other writes an entry into
# the same page: the check-in stops on the conflict and is redone.
t M71 sync
awk '{ print } /^- \[ \] Wipe the old disks$/ { print "- [ ] A box typed by hand on machine one" }' "$W/M71/$day70" >"$W/M71/$day70.tmp" && mv "$W/M71/$day70.tmp" "$W/M71/$day70"
tw "Machine two adds a box" M72 checkbox day-2026-11-15
r2=$RC
t M71 checkin "$day70"
r1=$RC
if [ "$r1" = 3 ]; then
	t M71 resolve
	awk '{ print } /^- \[ \] Wipe the old disks$/ { print "- [ ] A box typed by hand on machine one" }' "$W/M71/$day70" >"$W/M71/$day70.tmp" && mv "$W/M71/$day70.tmp" "$W/M71/$day70"
	t M71 checkin "$day70"
fi
[ "$r1" = 3 ] && [ "$r2" = 0 ] && [ "$RC" = 0 ] && [ "$(git -C "$W/r70.git" show "dev:$day70" | grep -c 'A box typed by hand on machine one\|Machine two adds a box')" = 2 ] && clean_copy M71 &&
	ok "S70j a hand edit and another machine's checkbox at one place: the check-in stops on the conflict, is redone after topictree resolve, and both are kept" || no "S70j ($r1 $r2 $RC)"


echo "== S71 install.sh: the file for this system, checked against SHA256SUMS, then put in place (needs curl for file:// URLs)"
if command -v sha256sum >/dev/null 2>&1 || command -v shasum >/dev/null 2>&1; then
	mkdir -p "$W/rel71" "$W/bad71"
	cp "$BIN"/topictree-* "$W/rel71/"
	if command -v sha256sum >/dev/null 2>&1; then
		(cd "$W/rel71" && sha256sum topictree-* >SHA256SUMS)
	else
		(cd "$W/rel71" && shasum -a 256 topictree-* >SHA256SUMS)
	fi
fi
if [ -f "$W/rel71/SHA256SUMS" ]; then
	if command -v curl >/dev/null 2>&1; then
		OUT=$(TT_DOWNLOAD_BASE="file://$W/rel71" $TSH "$BASE/../install.sh" --dir "$W/inst71" 2>&1 </dev/null)
		RC=$?
		[ "$RC" = 0 ] && [ -x "$W/inst71/topictree" ] && "$W/inst71/topictree" version | grep -q "^topictree $VER " && has "is not on the PATH" &&
			ok "S71a install.sh downloads, checks and installs the file for this system, and says when the folder is not on the PATH" || no "S71a ($RC)"
		cp "$W/rel71/SHA256SUMS" "$W/bad71/"
		for f in "$W"/rel71/topictree-*; do printf 'not the program\n' >"$W/bad71/${f##*/}"; done
		OUT=$(TT_DOWNLOAD_BASE="file://$W/bad71" $TSH "$BASE/../install.sh" --dir "$W/inst71b" 2>&1 </dev/null)
		RC=$?
		[ "$RC" = 1 ] && has "does not match its checksum" && has "nothing installed" && [ ! -e "$W/inst71b" ] &&
			ok "S71b a file that does not match its checksum is refused and nothing is written" || no "S71b ($RC)"
	fi
	OUT=$($TSH "$BASE/../install.sh" --from "$W/rel71" --dir "$W/inst71local" 2>&1 </dev/null)
	RC=$?
	[ "$RC" = 0 ] && [ -x "$W/inst71local/topictree" ] && has "Claude Code not found" && has "Run topictree setup claude after installing it" && ! has "did not finish" &&
		ok "S71d offline install works without a saved store or Claude Code" || no "S71d ($RC)"
	OUT=$(TT_STORE_DIR="$W/A" $TSH "$BASE/../install.sh" --from "$W/rel71" --dir "$W/inst71local" 2>&1 </dev/null)
	RC=$?
	[ "$RC" = 0 ] && has "Claude Code not found ($W/no-claude does not exist)" && has "Run topictree setup claude after installing it" && ! has "did not finish" &&
		ok "S71e offline install works when Claude Code's folder is missing" || no "S71e ($RC)"
	mkdir -p "$W/claude71"
	printf '{"model":"custom"}\n' >"$W/claude71/settings.json"
	OUT=$(TT_STORE_DIR="$W/A" CLAUDE_CONFIG_DIR="$W/claude71" TT_DOWNLOAD_BASE="file://$W/missing-rel71" $TSH "$BASE/../install.sh" --from "$W/rel71" --dir "$W/inst71local" 2>&1 </dev/null)
	RC=$?
	[ "$RC" = 0 ] && [ -f "$W/claude71/skills/topictree/.sources" ] && [ "$(cat "$W/claude71/settings.json")" = '{"model":"custom"}' ] &&
		has "installed the skill $W/claude71/skills/topictree (new):" && has "  added    decisions.md (template decisions)" &&
		has "would add to the permissions lists of $W/claude71/settings.json:" && has "  ask: Bash(topictree deinit *)" && has "Run topictree setup claude" &&
		ok "S71f offline install uses the folder, updates skills, and leaves permissions alone" || no "S71f ($RC)"
	if command -v curl >/dev/null 2>&1; then
		mkdir -p "$W/claude71download"
		OUT=$(TT_STORE_DIR="$W/A" CLAUDE_CONFIG_DIR="$W/claude71download" TT_DOWNLOAD_BASE="file://$W/rel71" $TSH "$BASE/../install.sh" --dir "$W/inst71download" 2>&1 </dev/null)
		RC=$?
		[ "$RC" = 0 ] && [ -f "$W/claude71download/skills/topictree/.sources" ] && [ ! -e "$W/claude71download/settings.json" ] &&
			has "installed the skill $W/claude71download/skills/topictree (new):" &&
			has "would add to the permissions lists of $W/claude71download/settings.json:" &&
			ok "S71g downloaded install updates skills only" || no "S71g ($RC)"
	fi
	mkdir -p "$W/A/skills/calendar"
	printf '# Calendar\n' >"$W/A/skills/calendar/SKILL.md"
	printf 'Local notes.\n' >"$W/claude71/skills/topictree/schedule.md"
	printf 'when: Checking a schedule.\n\nCheck the schedule.\n' >"$W/A/skills/schedule.md"
	OUT=$(TT_STORE_DIR="$W/A" CLAUDE_CONFIG_DIR="$W/claude71" $TSH "$BASE/../install.sh" --from "$W/rel71" --dir "$W/inst71local" 2>&1 </dev/null)
	RC=$?
	[ "$RC" = 0 ] && has "installed the skill $W/claude71/skills/calendar (new):" && has "added    SKILL.md (store skills/calendar/SKILL.md)" &&
		has "Claude Code skill setup did not finish." && grep -qx 'Local notes.' "$W/claude71/skills/topictree/schedule.md" &&
		ok "S71x1 install prints skill changes made before a later setup failure" || no "S71x1 partial skill setup ($RC)"
	rm -rf "$W/claude71/skills"
	printf 'blocked\n' >"$W/claude71/skills"
	OUT=$(TT_STORE_DIR="$W/A" CLAUDE_CONFIG_DIR="$W/claude71" $TSH "$BASE/../install.sh" --from "$W/rel71" --dir "$W/inst71local" 2>&1 </dev/null)
	RC=$?
	[ "$RC" = 0 ] && [ -x "$W/inst71local/topictree" ] && [ "$(printf '%s\n' "$OUT" | grep -c 'Run topictree setup claude')" = 1 ] &&
		ok "S71h the installer reports a failed skill setup and keeps the installed binary" || no "S71h ($RC)"
	mkdir -p "$W/badlocal71"
	cp "$W/rel71/SHA256SUMS" "$W/badlocal71/"
	for f in "$W"/rel71/topictree-*; do printf 'not the program\n' >"$W/badlocal71/${f##*/}"; done
	OUT=$($TSH "$BASE/../install.sh" --from "$W/badlocal71" --dir "$W/inst71local" 2>&1 </dev/null)
	RC=$?
	[ "$RC" = 1 ] && has "does not match its checksum" && "$W/inst71local/topictree" version | grep -q "^topictree $VER " &&
		ok "S71i a bad offline checksum leaves the installed binary in place" || no "S71i ($RC)"
	cp -R "$W/rel71" "$W/nosums71"
	rm "$W/nosums71/SHA256SUMS"
	OUT=$($TSH "$BASE/../install.sh" --from "$W/nosums71" --dir "$W/inst71nosums" 2>&1 </dev/null)
	RC=$?
	[ "$RC" = 1 ] && has "could not read $W/nosums71/SHA256SUMS" && [ ! -e "$W/inst71nosums" ] &&
		ok "S71x2 offline install requires the checksum file" || no "S71x2 missing checksums ($RC)"
	if command -v curl >/dev/null 2>&1; then
		OUT=$(TT_DOWNLOAD_BASE="http://127.0.0.1:9/x" $TSH "$BASE/../install.sh" --dir "$W/inst71j" 2>&1 </dev/null)
		RC=$?
		[ "$RC" = 1 ] && has "could not download" && has 'Protocol "http"' && [ ! -e "$W/inst71j" ] &&
			ok "S71j a plain http download base is refused, with nothing installed" || no "S71j ($RC)"
	fi
	# A PATH that holds only what install.sh calls, so that wget is the one downloader.
	mkdir -p "$W/bin71k"
	for c in uname mktemp awk cut chmod cp mv mkdir rm rmdir head cat sh grep sha256sum shasum; do
		p71=$(command -v "$c") && [ -x "$p71" ] && ln -sf "$p71" "$W/bin71k/$c"
	done
	T71=${TSH%% *}
	T71R=${TSH#"$T71"}
	T71=$(command -v "$T71")
	printf '#!/bin/sh\ncase $1 in --help) echo "Usage: wget [OPTION]... [URL]..."; exit 0 ;; esac\nexit 1\n' >"$W/bin71k/wget"
	chmod 755 "$W/bin71k/wget"
	OUT=$(PATH="$W/bin71k" "$T71" $T71R "$BASE/../install.sh" --dir "$W/inst71k" 2>&1 </dev/null)
	RC=$?
	[ "$RC" = 1 ] && has "install curl" && [ ! -e "$W/inst71k" ] &&
		ok "S71k a wget that cannot be limited to HTTPS with TLS 1.2 is refused" || no "S71k ($RC)"
	cat >"$W/bin71k/wget" <<EOF
#!/bin/sh
case \$1 in --help) printf '  --https-only\n  --secure-protocol=PR\n'; exit 0 ;; esac
printf '%s\n' "\$*" >>"$W/wget71l.args"
out=
for a in "\$@"; do
	[ "\$prev" = -O ] && out=\$a
	prev=\$a
	url=\$a
done
cp "$W/rel71/\${url##*/}" "\$out"
EOF
	chmod 755 "$W/bin71k/wget"
	rm -f "$W/wget71l.args"
	OUT=$(PATH="$W/bin71k" "$T71" $T71R "$BASE/../install.sh" --dir "$W/inst71l" 2>&1 </dev/null)
	RC=$?
	N71=$(grep -c . "$W/wget71l.args")
	[ "$RC" = 0 ] && [ -x "$W/inst71l/topictree" ] && [ "$N71" -ge 2 ] &&
		[ "$(grep -c -e --https-only "$W/wget71l.args")" = "$N71" ] &&
		[ "$(grep -c -e --secure-protocol=TLSv1_2 "$W/wget71l.args")" = "$N71" ] &&
		ok "S71l a wget that can be limited is called with HTTPS only and TLS 1.2 on every download" || no "S71l ($RC)"
	rm -f "$W/wget71l.args"
	OUT=$(PATH="$W/bin71k" TT_DOWNLOAD_BASE="http://127.0.0.1:9/x" "$T71" $T71R "$BASE/../install.sh" --dir "$W/inst71o" 2>&1 </dev/null)
	RC=$?
	[ "$RC" = 1 ] && has "wget downloads only from an https:// address" && [ ! -e "$W/inst71o" ] && [ ! -e "$W/wget71l.args" ] &&
		ok "S71o wget is refused a base that is not https://, and is never called" || no "S71o ($RC)"
	if command -v curl >/dev/null 2>&1; then
		mkdir -p "$W/tmp71m" "$W/claude71m"
		OUT=$(TMPDIR="$W/tmp71m" TT_STORE_DIR="$W/A" CLAUDE_CONFIG_DIR="$W/claude71m" TT_DOWNLOAD_BASE="file://$W/rel71" $TSH "$BASE/../install.sh" --dir "$W/inst71m" 2>&1 </dev/null)
		RC=$?
		[ "$RC" = 0 ] && [ -x "$W/inst71m/topictree" ] && [ -z "$(ls -A "$W/tmp71m")" ] &&
			ok "S71m the installer leaves no temporary file, claude-setup.err included" || no "S71m ($RC)"
		mkdir -p "$W/tmp71p" "$W/bin71p"
		real71p=$(command -v curl)
		cat >"$W/bin71p/curl" <<EOF
#!/bin/sh
ls "\$TMPDIR" >>"$W/curl71p.log"
exec "$real71p" "\$@"
EOF
		chmod 755 "$W/bin71p/curl"
		rm -f "$W/curl71p.log"
		OUT=$(PATH="$W/bin71p:$PATH" TMPDIR="$W/tmp71p" TT_STORE_DIR="$W/A" TT_DOWNLOAD_BASE="file://$W/rel71" $TSH "$BASE/../install.sh" --dir "$W/inst71p" 2>&1 </dev/null)
		RC=$?
		[ "$RC" = 0 ] && [ -x "$W/inst71p/topictree" ] && grep -q '^topictree\.' "$W/curl71p.log" &&
			ok "S71p the installer makes its temporary folder under TMPDIR" || no "S71p ($RC)"
	fi
	OUT=$($TSH "$BASE/../install.sh" --from 2>&1 </dev/null)
	RC=$?
	[ "$RC" = 1 ] && has "--from needs a folder" && ok "S71n a missing local folder argument is refused" || no "S71n ($RC)"

	OUT=$($TSH "$BASE/../install.sh" --dir 2>&1 </dev/null)
	RC=$?
	[ "$RC" = 1 ] && has "--dir needs a folder" && ok "S71c a missing option value is refused" || no "S71c ($RC)"
fi
result() {
	echo
	echo "RESULT: $P passed, $F failed (launcher shell: $TSH)"
	[ "$F" = 0 ]
}
echo "== S72 the Pages build renders both languages for releases and local previews"
# python3 is a requirement of this suite (CONTRIBUTING.md): without it, one
# failure that says so rather than one for each check.
if ! command -v python3 >/dev/null 2>&1; then
	no "S72 the Pages build needs python3, which is not installed"
	result
	exit
fi
OUT=$(python3 "$BASE/../site/build.py" --output "$W/pages" --install-sh "$BASE/../install.sh" \
	--version 1.2.3 --revision abc1234 --date 2024-01-02 2>&1)
RC=$?
show pages
[ "$RC" = 0 ] && [ -s "$W/pages/index.html" ] && [ -s "$W/pages/zh-TW/index.html" ] &&
	cmp -s "$BASE/../site/assets/site.css" "$W/pages/assets/site.css" &&
	cmp -s "$BASE/../site/assets/site.js" "$W/pages/assets/site.js" &&
	cmp -s "$BASE/../site/assets/topictree-logo.svg" "$W/pages/assets/topictree-logo.svg" &&
	cmp -s "$BASE/../site/assets/topictree-logo-dark.svg" "$W/pages/assets/topictree-logo-dark.svg" &&
	cmp -s "$BASE/../install.sh" "$W/pages/install.sh" &&
	ok "S72a Pages output contains both pages, assets and the installer" || no "S72a incomplete Pages output ($RC)"
grep -Fq 'Release 1.2.3, built <time datetime="2024-01-02">2024-01-02</time> from <code>abc1234</code>.' "$W/pages/index.html" &&
	grep -Fq 'Release 1.2.3，<time datetime="2024-01-02">2024-01-02</time> 由 <code>abc1234</code> 建置。' "$W/pages/zh-TW/index.html" &&
	ok "S72b Pages output shows the supplied version, date and revision" || no "S72b missing release metadata"
OUT=$(python3 "$BASE/../site/build.py" --output "$W/pages-local" 2>&1)
RC=$?
show pages-local
[ "$RC" = 0 ] && [ -s "$W/pages-local/index.html" ] && [ -s "$W/pages-local/zh-TW/index.html" ] &&
	ok "S72c a local preview builds without release flags" || no "S72c local preview build failed ($RC)"
grep -Fxq '<html lang="en">' "$W/pages/index.html" &&
	grep -Fxq '<html lang="zh-Hant-TW">' "$W/pages/zh-TW/index.html" &&
	grep -Fq '<link rel="alternate" hreflang="zh-Hant-TW" href="zh-TW/index.html">' "$W/pages/index.html" &&
	grep -Fq '<link rel="alternate" hreflang="en" href="../index.html">' "$W/pages/zh-TW/index.html" &&
	grep -Fq '<a lang="zh-Hant-TW" hreflang="zh-Hant-TW" href="zh-TW/index.html">中文</a>' "$W/pages/index.html" &&
	grep -Fq '<a lang="en" hreflang="en" href="../index.html">English</a>' "$W/pages/zh-TW/index.html" &&
	ok "S72d Pages output declares both languages and links between them" || no "S72d missing language markup or links"
grep -Fq 'href="../assets/site.css"' "$W/pages/zh-TW/index.html" &&
	grep -Fq 'src="../assets/site.js"' "$W/pages/zh-TW/index.html" &&
	grep -Fq 'src="../assets/topictree-logo.svg"' "$W/pages/zh-TW/index.html" &&
	grep -Fq 'src="../assets/topictree-logo-dark.svg"' "$W/pages/zh-TW/index.html" &&
	grep -Fq 'href="../assets/site.webmanifest"' "$W/pages/zh-TW/index.html" &&
	cmp -s "$BASE/../site/assets/fonts/IBMPlexSans-Regular-Latin1.woff2" "$W/pages/assets/fonts/IBMPlexSans-Regular-Latin1.woff2" &&
	[ -s "$W/pages/assets/fonts/OFL.txt" ] &&
	[ ! -e "$W/pages/zh-TW/assets" ] && [ ! -e "$W/pages/zh-TW/install.sh" ] &&
	ok "S72e Traditional Chinese uses the shared Pages assets" || no "S72e missing shared asset links"
grep -Fq 'href="https://github.com/KitSprout/topictree/blob/main/docs/guide.zh-TW.md"' "$W/pages/zh-TW/index.html" &&
	grep -Fq 'href="https://github.com/KitSprout/topictree/blob/main/docs/guide.zh-TW.md#離線安裝"' "$W/pages/zh-TW/index.html" &&
	grep -Fq 'href="https://github.com/KitSprout/topictree/blob/main/docs/guide.md#installing-without-network-access"' "$W/pages/index.html" &&
	ok "S72f each page links to the guide in its own language" || no "S72f missing guide links"
! grep -q '\$[a-z_{]' "$W/pages/index.html" "$W/pages/zh-TW/index.html" &&
	python3 -B -m unittest discover -s "$BASE/../site" &&
	ok "S72g the page sources agree between languages and leave no placeholder unfilled" || no "S72g site checks failed"
result
