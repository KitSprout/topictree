# The helpers of the scenario cases (a case folder holding a file scenario; the
# form is in the header of cases.sh). The runner runs a scenario with sh from
# the tests folder, with W (the case's run folder), TT (the launcher), BASE (the
# tests folder) and TSH (the shell that runs the launcher) set: it sources this
# file, calls scenario_home, then sources the scenario, so a scenario file holds
# only its own lines. Nothing here writes outside W.
#
# The transcript, descriptor 3, gets one line a check: PASS <id>, FAIL <id> or
# SKIP <id>, where <id> is the first word of the label (ok "S7f two ..." prints
# PASS S7f). Everything else a scenario prints, its standard error and the full
# labels go to $W/side.log.

# The variables the scenarios use. STALE is left unset: a scenario sets it on
# a line of its own and clears it after the call, and t reads ${STALE:-0}.
BIN=$(cd "$BASE/.." && pwd)/bin
VER=$(sed -n 's/^\tversion *= *"\([^"]*\)".*/\1/p' "$BASE/../go/main.go")
TOK="ghp_ABCDEFGHIJKLMNOPQRSTUV0123"
SID=
DIE=""

# scenario_home: the machine of the scenario's own, inside W: its HOME with a
# git identity (the hand commits in the copies carry it), no system git config,
# no XDG_CONFIG_HOME (TopicTree's config goes under HOME), APPDATA, Claude
# Code's folder and the folder of short commands under W. It opens the
# transcript on descriptor 3 and sends standard output and error to the side
# log. The runner calls it before the scenario's first line.
scenario_home() {
	set -u
	exec 3>&1 1>>"$W/side.log" 2>&1
	# topictree clears git's config variables for its own git, so the
	# scenario's git must not see them either: it would read and write another
	# global config than topictree does, possibly a real file that one of them
	# names.
	unset GIT_CONFIG GIT_CONFIG_GLOBAL GIT_CONFIG_SYSTEM GIT_CONFIG_COUNT GIT_CONFIG_PARAMETERS
	# The session id comes only from SID, set by the checks that need one.
	unset CLAUDE_CODE_SESSION_ID
	# Whose a commit is depends on the shell that makes it: the scenarios run
	# outside an agent's shell and under no job's name, and a check that needs
	# one sets it.
	unset CLAUDECODE CLAUDE_CODE_ENTRYPOINT AI_AGENT TOPICTREE_JOB TOPICTREE_LOCK_WAIT TOPICTREE_DEBUG TOPICTREE_INTERNAL
	unset TOPICTREE_BY TOPICTREE_DEPTH TOPICTREE_STORE TOPICTREE_STORE_DIR
	unset GIT_AUTHOR_NAME GIT_AUTHOR_EMAIL GIT_AUTHOR_DATE GIT_COMMITTER_NAME GIT_COMMITTER_EMAIL GIT_COMMITTER_DATE
	HOME="$W/home"
	mkdir -p "$HOME" || return 1
	GIT_CONFIG_NOSYSTEM=1
	export HOME GIT_CONFIG_NOSYSTEM
	unset XDG_CONFIG_HOME
	# The machine's own TopicTree settings and Claude Code folder stay out of
	# the scenario; the checks that need them set their own.
	unset TT_STORE_DIR TOPICTREE_COPY TOPICTREE_GH TOPICTREE_GH_CONFIG TOPICTREE_GLAB TOPICTREE_GLAB_CONFIG TOPICTREE_GLAB_CREATE
	APPDATA="$W/appdata"
	CLAUDE_CONFIG_DIR="$W/no-claude"
	TT_TEST_LINK_DIR="$W/links"
	mkdir -p "$TT_TEST_LINK_DIR" || return 1
	export APPDATA CLAUDE_CONFIG_DIR TT_TEST_LINK_DIR
	must git config --global user.name hand
	must git config --global user.email hand@example.invalid
	echo "info run folder: $W; launcher shell: $TSH; git: $(git --version)"
}

# scenario_seed: the seed store (its settings, the tree's closed values and the
# owner values) on main and dev of a bare repository, $W/remote.git, standing
# in for GitHub. Each step must succeed.
scenario_seed() {
	must git init -q --bare -b main "$W/remote.git"
	must git init -q -b main "$W/seed"
	must g seed config user.name tester
	must g seed config user.email tester@example.invalid
	# Personal data is refused only where a store turns it on; the seed store
	# does, since its refusal checks use phone numbers and e-mail addresses.
	must scenario_write "$W/seed/topictree.yaml" 'format: 3\nowners: [owner@example.invalid]\ntimezone: Asia/Taipei\npaths:\n  records/: {kind: record}\n  pages/: {kind: page}\n  lists/: {kind: list}\n  tasks/: {kind: task}\nrefuse:\n  personal_data: true\n'
	must mkdir -p "$W/seed/lists"
	must scenario_write "$W/seed/lists/area.md" -- '- home: The house and its systems.\n- office: The work room.\n'
	must scenario_write "$W/seed/lists/owner.md" -- '- owner: The owner of the store.\n- partner: The second decider.\n'
	must scenario_write "$W/seed/README.md" '# TopicTree data\n'
	must scenario_write "$W/seed/.gitattributes" '* text=auto eol=lf\n'
	must g seed add -A
	must g seed commit -q -m seed
	must g seed push -q "$W/remote.git" main
	must g seed push -q "$W/remote.git" main:dev
}

# scenario_write <file> <printf arguments...>: printf into the file, as one
# step that must can check (a redirection of must itself would take its report).
scenario_write() {
	scenario_write_f=$1
	shift
	printf "$@" >"$scenario_write_f"
}

# must <command...>: a step that builds the state the checks need; when it
# fails the scenario stops with FAIL prelude in the transcript and the step in
# the side log (through standard error, so that x=$(must ...) records it too).
# A step is not a check.
must() {
	"$@" && return 0
	must_rc=$?
	printf 'FAIL prelude\n' >&3
	printf 'no prelude %s (exit %s)\n' "$*" "$must_rc" >&2
	exit 1
}
# must_to <file> <command...>, must_add <file> <command...>: a step whose
# output is written into the file (must_to) or added at its end (must_add).
must_to() {
	must_f=$1
	shift
	"$@" >"$must_f" && return 0
	must_rc=$?
	printf 'FAIL prelude\n' >&3
	printf 'no prelude %s >%s (exit %s)\n' "$*" "$must_f" "$must_rc" >&2
	exit 1
}
must_add() {
	must_f=$1
	shift
	"$@" >>"$must_f" && return 0
	must_rc=$?
	printf 'FAIL prelude\n' >&3
	printf 'no prelude %s >>%s (exit %s)\n' "$*" "$must_f" "$must_rc" >&2
	exit 1
}
# fails <command...>: true when the command fails; must fails <command...> is
# a step that an earlier section expects to be refused.
fails() { ! "$@"; }

# ok <label>, no <label>: a check that passed or failed; skip <id> [<reason>]:
# a check that cannot run on this machine (allowed only for the ids in the
# case's skips file).
ok() {
	ok_label="$*"
	printf 'PASS %s\n' "${ok_label%%[ 	]*}" >&3
	printf 'ok %s\n' "$ok_label"
}
no() {
	no_label="$*"
	printf 'FAIL %s\n' "${no_label%%[ 	]*}" >&3
	printf 'no %s\n' "$no_label"
}
skip() {
	printf 'SKIP %s\n' "$1" >&3
	printf 'skip %s\n' "$*"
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
# which holds no single quote in these scenarios).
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
# mkrec <folder> <kind> <hex> <text> [<header line>...]: a record written by
# hand into the folder, as the data README says, with the store's local time
# (the seed's zone) as its time; sets REL (its path in the folder) and MID (its
# id).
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

# standin_gh: a stand-in for GitHub's gh program at $W/bin/gh: it logs its
# arguments to $W/gh.log and its folder to $W/gh.dirs, prints the pull
# request's base from $W/gh-base (dev when that file is missing) for --json, and
# fixed text for pr create, pr list and pr view. The scenario that uses it
# points TOPICTREE_GH at it itself.
standin_gh() {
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
}

# standin_ssh: two stand-ins for ssh in $W/bin (made by standin_gh first):
# ssh-any, which serves $W/c23.git with any key, and ssh, which stands in for
# GitHub over SSH and serves $W/c23.git to a key listed in $W/gh-keys (for
# writing when the line is marked rw).
standin_ssh() {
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
}

# The preludes of the scenarios moved from the chain of the old suite (its
# sections 2 to 20, which shared the copies A and B on $W/remote.git): each
# function runs the commands of those sections that change something, in
# their order, without their checks, so that a later scenario starts from
# the state those sections left. Every step is checked: a topictree call by
# the exit status the old suite's run showed for it, any other step through
# must. A scenario calls scenario_seed, then the functions of every section
# before its own, in order.

# prelude_s1: section 1's one call on a copy path, refused (a reserved host
# name), which leaves no copy A.
prelude_s1() {
	t A init --host con --remote "$W/remote.git" --branch dev
	must [ "$RC" = 1 ]
	must [ ! -d "$W/A" ]
}

# prelude_s8_long_page: the long page section 8 checks in.
prelude_s8_long_page() {
	printf '# Vacuum\n\n## What it is\nRobot.\n\n## Current setup\n'
	i=0
	while [ $i -lt 600 ]; do
		printf -- '- Setting line %s with some text to make the page long enough.\n' "$i"
		i=$((i + 1))
	done
	printf '\n## Rules and limits\n- Never mop the rug.\n\n## Pitfalls\n- The dock blinks red when the bin is full (2026-11-01, manual).\n'
}

# prelude_s2_s9: sections 2 to 9: copies A and B on dev, the topic network
# (renamed lan), vacuum, wifi (printer merged into it), decisions, tasks and
# pages. Sets D1 R1 T1 T2 T3 T4 T5 D2 DV DA DVA DN DP.
prelude_s2_s9() {
	# section 2
	t A init --host aa --remote "$W/remote.git" --branch dev
	must [ "$RC" = 0 ]
	t B init --host bb --remote "$W/remote.git" --branch dev
	must [ "$RC" = 0 ]
	tw "Home network: router, switches and Wi-Fi." A topic add network --under home
	must [ "$RC" = 0 ]
	tw "B uses the topic made on A." B add note --topic network
	must [ "$RC" = 0 ]
	t A init --host zz
	must [ "$RC" = 1 ]
	must mkdir -p "$W/full"
	must_to "$W/full/x" true
	t full init --host cc --remote "$W/remote.git" --branch dev
	must [ "$RC" = 1 ]
	t B init --host bb
	must [ "$RC" = 0 ]
	# section 3
	t A sync
	must [ "$RC" = 0 ]
	tw "Only a statement." A add decision --topic network
	must [ "$RC" = 1 ]
	tw "$(printf 'Statement.\n\n## Words\nyes\n\n## Premises\nP.\n')" A add decision --topic network
	must [ "$RC" = 1 ]
	tw "$(DEC "Servers get fixed addresses from the router's reservation list." "是，用路由器保留 \$HOME 'quoted' \`tick\`")" A add decision --topic network
	must [ "$RC" = 0 ]
	D1=$(idof)
	R1=$(relof)
	# section 4
	for bad in "token $TOK" "mail someone@example.com" "Password: hunter22" "密碼：abcd1234" "rtsp://admin:Secret123@10.0.0.5/stream" \
		"mobile 0912 345 678" "home 02-2345-6789" "住在民生路25號"; do
		tw "$bad" A add note --topic network
		must [ "$RC" = 1 ]
	done
	for good in "Router at 192.168.1.1, switch MAC aa:bb:cc:dd:ee:ff." "區網的路由器是 2 號機，韌體 v1.2.3。" "ssh root@nas.local works again."; do
		tw "$good" A add note --topic network
		must [ "$RC" = 0 ]
	done
	# section 5
	tw "x" A add note --topic nosuch
	must [ "$RC" = 1 ]
	tw "Reserved." A topic add aux --under home
	must [ "$RC" = 1 ]
	tw "Again." A topic add network --under home
	must [ "$RC" = 1 ]
	tw "Robot vacuum in the living room." A topic add vacuum --under home --also office
	must [ "$RC" = 0 ]
	tw "Bad also." A topic add printer --under home --also nosuch
	must [ "$RC" = 1 ]
	t A topic list
	must [ "$RC" = 0 ]
	tw "No home." A topic add printer
	must [ "$RC" = 1 ]
	tw "Tags are gone." A topic add printer --under home --tags network
	must [ "$RC" = 1 ]
	tw "Same text twice." A add note --topic network
	must [ "$RC" = 0 ]
	tw "Same text twice." A add note --topic network
	must [ "$RC" = 1 ]
	tw "Home network: router, switches, Wi-Fi and the NAS." A topic update network
	must [ "$RC" = 0 ]
	t A topic list
	must [ "$RC" = 0 ]
	# section 6
	tw "Ready by Friday." A add task --title "Move the printer to a reserved address" --topic network
	must [ "$RC" = 0 ]
	T1=$(idtask)
	tw "Its notes are on the page." A add task --title "Check the switch firmware" --topic network
	must [ "$RC" = 0 ]
	T2=$(idtask)
	tw "Before the move." A add task --title "Note the printer's MAC first" --topic network --parent "$T1"
	must [ "$RC" = 0 ]
	T3=$(idtask)
	tw "Waiting for the router." A update "$T1" --set state=waiting --set owner=owner
	must [ "$RC" = 0 ]
	tw "Waiting for the router." A update "$T1" --set state=deferred
	must [ "$RC" = 0 ]
	tw "Done." A update "$T2" --set state=done
	must [ "$RC" = 0 ]
	tw "Done." A update "$T3" --set state=done
	must [ "$RC" = 0 ]
	tw "Not done after all: it was dropped." A update "$T2" --set state=dropped
	must [ "$RC" = 0 ]
	tw "x" A entry "$T2"
	must [ "$RC" = 1 ]
	tw "Opened again." A update "$T2" --set state=todo
	must [ "$RC" = 0 ]
	tw "Closed for good." A update "$T2" --set state=done
	must [ "$RC" = 0 ]
	tw "x" A update "$T1" --set "state=Partly!"
	must [ "$RC" = 1 ]
	tw "Under the printer task." A add task --title "Child of the printer task" --topic network --parent "$T1"
	must [ "$RC" = 0 ]
	T4=$(idtask)
	tw "x" A update "$T4" --set state=waiting
	must [ "$RC" = 1 ]
	tw "Maybe later." A add task --title "Old idea" --topic network
	must [ "$RC" = 0 ]
	T5=$(idtask)
	tw "Not needed any more." A update "$T5" --set state=dropped
	must [ "$RC" = 0 ]
	t A now network
	must [ "$RC" = 0 ]
	t B now
	must [ "$RC" = 0 ]
	# section 7
	tw "$(DEC "Servers keep static addresses set on each device." "改成各自設定")" A add decision --topic network --replaces "$D1"
	must [ "$RC" = 0 ]
	D2=$(idof)
	t A now network
	must [ "$RC" = 0 ]
	tw "$(DEC "Something else." "再改")" A add decision --topic network --replaces "$D1"
	must [ "$RC" = 1 ]
	tw "$(DEC "Vacuum decision." "掃地機")" A add decision --topic vacuum
	must [ "$RC" = 0 ]
	DV=$(idof)
	tw "$(DEC "Unrelated replace." "無關")" A add decision --topic network --replaces "$DV"
	must [ "$RC" = 1 ]
	tw "$(DEC "Also keep a list of the static addresses on the page." "加一份清單")" A add decision --topic network --amends "$D2"
	must [ "$RC" = 0 ]
	DA=$(idof)
	t A now network
	must [ "$RC" = 0 ]
	t B now network >/dev/null
	must [ "$RC" = 0 ]
	must mv "$W/remote.git" "$W/remote.off"
	tw "$(DEC "A says: printers too." "A 的")" A add decision --topic network --replaces "$DA"
	must [ "$RC" = 3 ]
	tw "$(DEC "B says: no printers." "B 的")" B add decision --topic network --replaces "$DA"
	must [ "$RC" = 3 ]
	must mv "$W/remote.off" "$W/remote.git"
	t A sync
	must [ "$RC" = 0 ]
	t B sync
	must [ "$RC" = 0 ]
	t A sync
	must [ "$RC" = 0 ]
	t A now network
	must [ "$RC" = 0 ]
	tw "$(DEC "The vacuum also mops on Fridays." "週五拖地")" A add decision --topic vacuum --amends "$DV"
	must [ "$RC" = 0 ]
	DVA=$(idof)
	tw "$(DEC "The vacuum runs only at night." "只在晚上")" A add decision --topic vacuum --replaces "$DV"
	must [ "$RC" = 0 ]
	t A now vacuum
	must [ "$RC" = 0 ]
	# section 8
	must mkdir -p "$W/A/pages"
	must scenario_write "$W/A/pages/network.md" '# Home network\n\n## What it is\nThe router and switches.\n\n## Current setup\n- Router at 192.168.1.1.\n\n## Extra\nx\n'
	t A topic list
	must [ "$RC" = 0 ]
	t A checkin pages/network.md --why "First version of the page."
	must [ "$RC" = 0 ]
	must sleep 1
	tw "$(DEC "The guest Wi-Fi stays off." "訪客網路關掉")" A add decision --topic network
	must [ "$RC" = 0 ]
	DN=$(idof)
	tw "A note after the page." A add note --topic network
	must [ "$RC" = 0 ]
	t B now network
	must [ "$RC" = 0 ]
	t A checkin pages/network.md --why "No change."
	must [ "$RC" = 1 ]
	must scenario_write "$W/A/pages/vacuum.md" 'no title\n'
	t A checkin pages/vacuum.md --why "Bad page."
	must [ "$RC" = 1 ]
	must scenario_write "$W/A/pages/vacuum.md" '# Vacuum\n\n## Current setup\n%s\n' "$TOK"
	must cp "$W/A/pages/vacuum.md" "$W/vacuum.before"
	t A checkin pages/vacuum.md --why "Secret page."
	must [ "$RC" = 1 ]
	must scenario_write "$W/A/pages/vacuum.md" '# Vacuum\n\n## Current setup\n<<<<<<< HEAD\na\n=======\nb\n>>>>>>> x\n'
	t A checkin pages/vacuum.md --why "Conflicted page."
	must [ "$RC" = 1 ]
	must_to "$W/A/pages/vacuum.md" prelude_s8_long_page
	t A checkin pages/vacuum.md --why "I don't know \$why; it's long."
	must [ "$RC" = 0 ]
	t A now vacuum
	must [ "$RC" = 0 ]
	must rm "$W/A/pages/vacuum.md"
	t A checkin pages/vacuum.md --why "The page is no longer needed."
	must [ "$RC" = 1 ]
	confirm A
	must [ "$RC" = 0 ]
	t A now vacuum
	must [ "$RC" = 0 ]
	must cp "$W/A/README.md" "$W/readme.before"
	t A checkin ../README.md --why "Path trick."
	must [ "$RC" = 1 ]
	# section 9
	t A topic rename network lan
	must [ "$RC" = 0 ]
	tw "Written under the earlier name." A add note --topic network
	must [ "$RC" = 0 ]
	t B now network
	must [ "$RC" = 0 ]
	t A topic list
	must [ "$RC" = 0 ]
	tw "Still waiting for the router." A entry "$T1"
	must [ "$RC" = 0 ]
	t A log lan --all
	must [ "$RC" = 0 ]
	t A topic split lan wifi
	must [ "$RC" = 1 ]
	tw "Wi-Fi only." A topic add wifi --under lan
	must [ "$RC" = 0 ]
	tw "It is about the Wi-Fi." A refile "$DN" --topic wifi
	must [ "$RC" = 0 ]
	t A now wifi
	must [ "$RC" = 0 ]
	t A now lan
	must [ "$RC" = 0 ]
	tw "Printer." A topic add printer --under home
	must [ "$RC" = 0 ]
	tw "$(DEC "The printer sleeps after 10 minutes." "印表機十分鐘休眠")" A add decision --topic printer
	must [ "$RC" = 0 ]
	DP=$(idof)
	must scenario_write "$W/A/pages/printer.md" '# Printer\n\n## What it is\nThe printer.\n'
	t A checkin pages/printer.md --why "Printer page."
	must [ "$RC" = 0 ]
	t A topic merge printer lan
	must [ "$RC" = 1 ]
	t A topic merge printer wifi
	must [ "$RC" = 0 ]
	t A now wifi
	must [ "$RC" = 0 ]
	tw "$(DEC "Printer replaced along lineage." "沿著")" A add decision --topic wifi --replaces "$DP"
	must [ "$RC" = 0 ]
}

# prelude_s10_s12: sections 10 to 12: the clone raw of the remote, records
# from outside topictree (one with a format problem, one that raises an
# alert), a hand commit, the rewound and restored remote branch, offline and
# killed writes, a lock holder and the parallel writes.
prelude_s10_s12() {
	# section 10
	must g A checkout -q -b elsewhere
	tw "x" A add note --topic lan
	must [ "$RC" = 1 ]
	must g A checkout -q dev
	must git clone -q -b dev "$W/remote.git" "$W/raw"
	must cfg raw
	must scenario_write "$W/raw/README.md" 'hand\n'
	must g raw commit -q -am "README edit merged by the user" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
	must g raw push -q origin dev
	tw "After the README edit." A add note --topic lan
	must [ "$RC" = 0 ]
	must g raw pull -q origin dev
	must mkdir -p "$W/raw/records/2026-01/01"
	must scenario_write "$W/raw/records/2026-01/01/bad.md" -- '---\nid: bad\n---\nx\n'
	must g raw add -A
	must g raw commit -q -m "a record with a format problem from outside topictree"
	must g raw push -q origin dev
	tw "After the arrival of a format problem." A add note --topic lan
	must [ "$RC" = 0 ]
	t A check
	must [ "$RC" = 1 ]
	t A status
	must [ "$RC" = 0 ]
	must g raw pull -q origin dev
	must scenario_write "$W/raw/records/2026-01/01/worse.md" -- '---\nid: worse\n---\n%s\n' "$TOK"
	must g raw add -A
	must g raw commit -q -m "a record that breaks a rule from outside topictree"
	must g raw push -q origin dev
	tw "After the bad arrival." A add note --topic lan
	must [ "$RC" = 0 ]
	must_add "$W/A/README.md" printf 'hand edit\n'
	must g A commit -q -am "a hand commit in the store folder"
	tw "After the hand commit." A add note --topic lan
	must [ "$RC" = 0 ]
	must scenario_write "$W/A/pages/lan2.md" 'token %s\n' "$TOK"
	must g A add pages/lan2.md
	must fails g A commit -q -m "plain commit with a token"
	must g A reset -q HEAD pages/lan2.md
	must rm -f "$W/A/pages/lan2.md"
	must g A reset -q --hard refs/remotes/origin/dev
	must fails g A push -q --force origin HEAD~1:dev
	# section 11
	must git -C "$W/remote.git" update-ref refs/heads/dev "$(g seed rev-parse main)"
	tw "After the rewrite." B add note --topic lan
	must [ "$RC" = 1 ]
	t B init --host bb --branch dev
	must [ "$RC" = 1 ]
	tw "Still after the rewrite." B add note --topic lan
	must [ "$RC" = 1 ]
	t B now lan
	must [ "$RC" = 0 ]
	t B sync
	must [ "$RC" = 1 ]
	must g B pull -q --no-rebase origin dev
	must fails g B push -q origin HEAD:dev
	must git -C "$W/remote.git" update-ref refs/heads/dev "$(g A rev-parse HEAD)"
	# section 12
	must mv "$W/remote.git" "$W/remote.off"
	tw "Offline note." A add note --topic lan
	must [ "$RC" = 3 ]
	must mv "$W/remote.off" "$W/remote.git"
	t A sync
	must [ "$RC" = 0 ]
	DIE=after-place
	tw "Killed after placing." A add note --topic lan
	DIE=""
	must [ "$RC" = 137 ]
	tw "Next call." A add note --topic lan
	must [ "$RC" = 0 ]
	DIE=after-commit
	tw "Killed after commit." A add note --topic lan
	DIE=""
	must [ "$RC" = 137 ]
	t A sync
	must [ "$RC" = 0 ]
	(printf 'Holder.\n' | TT_TEST_HOLD=4 TT_TEST_HOLD_MARK="$W/held-a" TT_STORE_DIR="$W/A" TT_STALE=0 $TSH "$TT" add note --topic lan >"$W/hold.out" 2>&1) &
	hp=$!
	must wait_for "$W/held-a"
	STALE=0
	t A now lan
	STALE=
	must [ "$RC" = 0 ]
	tw "Waiter." A add note --topic lan
	must [ "$RC" = 0 ]
	must wait "$hp"
	must grep -q "pushed" "$W/hold.out"
	pids=""
	i=0
	while [ $i -lt 8 ]; do
		(printf 'Parallel note %s.\n' "$i" | TT_STORE_DIR="$W/A" TT_STALE=0 TOPICTREE_LOCK_WAIT=120 $TSH "$TT" add note --topic lan >"$W/par.$i" 2>&1) &
		pids="$pids $!"
		i=$((i + 1))
	done
	for p in $pids; do must wait "$p"; done
	t A sync
	must [ "$RC" = 0 ]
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
	must [ "$RC" = 0 ]
	t B sync
	must [ "$RC" = 0 ]
	t A sync
	must [ "$RC" = 0 ]
	# the old suite did not look at the rounds' exit statuses; what they
	# leave is checked instead: both copies equal, the 8 records there
	must [ "$(g A rev-parse 'HEAD^{tree}')" = "$(g B rev-parse 'HEAD^{tree}')" ]
	must [ "$(grep -l -r -E "(A|B) round" "$W/A/records" | wc -l | tr -d ' ')" = 8 ]
}

# prelude_s13_s15: sections 13 to 15: the format bump on the remote and its
# undoing, the store's own files outside TopicTree's paths, the edited record
# refused at the push gate and reset, a test note and its fix. Sets TN. Left
# out: section 13's check file calls (they read the files they are given) with
# their sample files and the .gitattributes swap they restore.
prelude_s13_s15() {
	# section 13
	must g raw pull -q origin dev
	must scenario_write "$W/raw/topictree.yaml" 'owners: [owner@example.invalid]\ntimezone: Asia/Taipei\nformat: 9\n'
	must g raw commit -q -am "format 9"
	must g raw push -q origin dev
	tw "Old topictree, new format." A add note --topic lan
	must [ "$RC" = 1 ]
	t A now lan
	must [ "$RC" = 0 ]
	h13=$(g A rev-parse HEAD)
	must [ -n "$h13" ]
	must g A fetch -q origin
	must g A reset -q --hard origin/dev
	must_add "$W/A/README.md" printf 'A hand edit while the format is newer.\n'
	must git -C "$W/A" commit -q -am "a hand commit while the format is newer"
	must g A reset -q --hard "$h13"
	must g raw pull -q origin dev
	must scenario_write "$W/raw/topictree.yaml" 'format: 3\nowners: [owner@example.invalid]\ntimezone: Asia/Taipei\npaths:\n  records/: {kind: record}\n  pages/: {kind: page}\n  lists/: {kind: list}\n  tasks/: {kind: task}\nrefuse:\n  personal_data: true\n'
	must g raw commit -q -am "format 2 again"
	must g raw push -q origin dev
	must g A fetch -q origin dev
	must g A merge -q --ff-only refs/remotes/origin/dev
	must mkdir -p "$W/raw/status" "$W/raw/attachments"
	must scenario_write "$W/raw/status/lan.md" '# lan\nState page.\n'
	must scenario_write "$W/raw/attachments/export.txt" 'token %s\n' "$TOK"
	must g raw add -A
	must g raw commit -q -m "files outside TopicTree's paths"
	must g raw push -q origin dev
	tw "After the store's own files." A add note --topic lan
	must [ "$RC" = 0 ]
	# section 14
	f=$(cd "$W/A" && find records -name '*.md' | sort | tail -n 1)
	must [ -n "$f" ]
	must_add "$W/A/$f" printf 'changed\n'
	must g A -c core.hooksPath=/dev/null commit -q -am "edit a record" -m "Written-by: topictree"
	tw "After editing a record." A add note --topic lan
	must [ "$RC" = 3 ]
	must g A reset -q --hard refs/remotes/origin/dev
	# section 15
	tw "Test-only note." A add note --topic lan --test
	must [ "$RC" = 0 ]
	TN=$(idof)
	tw "Fix of the test note." A fix "$TN"
	must [ "$RC" = 0 ]
	tw "Fix of a decision." A fix "$DN"
	must [ "$RC" = 1 ]
	t A find --test
	must [ "$RC" = 0 ]
	t A log lan
	must [ "$RC" = 0 ]
	t A version
	must [ "$RC" = 0 ]
}

# prelude_s18: section 18's commands on copy A and the clone raw: a foreign
# record file reported and removed, a camera topic and page from raw that
# fail today's checks, the refused rename, the page lan removed through the
# index, and the read within the refresh interval. Left out: the S18d
# commands, which build and read only repositories of their own (NR,
# other18, nt18, P18, Q18, R18, E53, F53 and their bare repositories).
prelude_s18() {
	must mkdir -p "$W/A/records/2026-01/01"
	must scenario_write "$W/A/records/2026-01/01/20260101-000000-zz-0001.md" -- '---\nid: 20260101-000000-zz-0001\nkind: note\ntime: 2026-01-01T00:00:00Z\nhost: zz\ntopics: nosuch\n---\nForeign.\n'
	tw "After a foreign file." A add note --topic lan
	must [ "$RC" = 0 ]
	must rm -f "$W/A/records/2026-01/01/20260101-000000-zz-0001.md"
	must g raw pull -q origin dev
	must mkdir -p "$W/raw/records/2026-01/02" "$W/raw/pages"
	must scenario_write "$W/raw/records/2026-01/02/20260102-000000-raw-0001.md" -- '---\nid: 20260102-000000-raw-0001\ntime: 2026-01-02T00:00:00\nkind: topic\nhost: raw\nslug: cam\nunder: home\n---\nCamera.\n'
	must scenario_write "$W/raw/pages/cam.md" '# Camera\n\n## Current setup\n%s\n' "$TOK"
	must g raw add -A
	must g raw commit -q -m "a camera topic with a page that fails today's checks"
	must g raw push -q origin dev
	t A sync
	must [ "$RC" = 0 ]
	t A topic rename cam camera
	must [ "$RC" = 1 ]
	must g A rm -q --cached pages/lan.md
	must rm -f "$W/A/pages/lan.md"
	t A checkin pages/lan.md --why "The page goes; it was taken out of the index by hand."
	must [ "$RC" = 1 ]
	confirm A
	must [ "$RC" = 0 ]
	must sleep 1
	STALE=99999
	t A now lan
	STALE=
	must [ "$RC" = 0 ]
}
