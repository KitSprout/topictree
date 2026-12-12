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
