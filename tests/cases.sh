#!/bin/sh
# Cases for the topictree command: an example store, a command, and the output
# it must give. Each case is a folder under cases/:
#   store/    the example store, copied into a run folder before the command runs
#   use       instead of store/: the name of a store under stores/ that several
#             cases share
#   like      instead of both: the name of another case, whose store, use and
#             setup files this case takes (another command on the same store)
#   setup     optional: a shell script run with the copied store's path, for what
#             a checkout cannot hold exactly (a symbolic link, CRLF, a BOM)
#   cmd       the command's arguments, one per line; <case> in an argument
#             stands for the case's folder (a file the command is given), <run>
#             for the case's own run folder (a folder the command makes), and
#             <nl> for a line break; <proposal-id> and <proposal-text> take
#             a command proposal's id and description saved by before in
#             the run folder's proposal-id and proposal-text files
#   env       optional: KEY=value lines set for the command; <case> in a value
#             stands for the case's folder (a stand-in program the case holds),
#             <run> for its run folder (a HOME or config folder of its own);
#             TT_STORE_DIR= (empty) runs the command without the switch that
#             names the store folder, so the config file chooses the store
#   stdout    the standard output expected, with the store's path written <store>
#             and a commit's id written <commit> (after "commit ", and in the
#             JSON key "commit"), and the binary's source id written <source>
#             and a command proposal id written <proposal-id>
#             and the seconds since the last fetch <seconds> (in status's lines
#             and status --json's seconds_since_fetch)
#             and git's advice about a held lock, after "File exists.", <git advice>
#             and the file of the program the cases run written <program>
#   stderr    the standard error expected, the same way; the case's run folder
#             is written <run> in both, where it is not the store's path. The
#             runner's default user config folder in the local commands path
#             is written <user-config>; it stands for the config path in the usage
#             line as well
#   code      the exit status expected, on a line of its own
# Every command needs a copy that topictree init set up, so the runner makes one
# of the store: its files are committed on a seed clone and pushed to a bare
# repository's branch dev, and topictree init --host <host> --remote <that>
# --branch dev makes the store folder the command runs in. For that a case may also hold:
#   host      the store folder's host name (default nas)
#   init      more arguments for topictree init, one per line (a store without
#             topictree.yaml needs --owner <e-mail>)
#   remote    a shell script run with the seed clone's path once the store folder is
#             made: what it commits and pushes reaches the store folder as commits made
#             on another machine
#   before    a shell script run with the store folder's path just before the command,
#             for what a session does in the store folder by hand (a page it edits);
#             the remote, before and after scripts read nothing: their stdin is /dev/null
#   stdin     the text the command reads (default: nothing)
#   after     a shell script run with the store folder's path and the bare repository's
#             path after the command; its output must equal after.out, with the
#             store's path written <store> (a new record's bytes, the commit's
#             message, what reached the remote), and it must exit 0
#   nocopy    (any content) no copy is made: the command runs with the store folder path
#             as the store's files were copied, for what is refused before a copy
#             is looked at
#   comment   optional: what the case shows, in a sentence or two, for the reader
# A scenario case holds a file scenario instead: a shell script of several
# commands and checks, for what one command cannot show. It holds none of the
# files above but comment, and:
#   scenario     the script, which sets up the stores it uses itself
#                (scenario_seed makes the seed store; the helpers are described
#                in scenario-lib.sh); the runner runs it with sh from this
#                folder, with scenario-lib.sh sourced and its scenario_home
#                called first: W is the case's run folder, which holds the
#                scenario's own HOME, git identity and config
#                (scenario-lib.sh), TT the launcher,
#                BASE this folder. Its checks are ok "<id> <words>" (passed),
#                no "<id> <words>" (failed) and skip <id> [<reason>] (cannot
#                run here, for example a tool it lacks); each writes PASS
#                <id>, FAIL <id> or SKIP <id>, <id> being the label's first
#                word, to the transcript (descriptor 3).
#                Everything else it prints, its standard error and the full
#                labels go to the side log, side.log in the run folder; a step
#                that only builds the state the checks need is run through must,
#                which stops the scenario with FAIL prelude when it fails; a
#                script that sh -n cannot parse fails, as a syntax error,
#                before it runs
#   scenario.out the transcript expected: PASS <id> lines in order. The
#                transcript must equal it line for line and the script must
#                exit 0; a script that prints no check fails. The runner
#                waits for the background jobs the script started with & in
#                its own shell (it reads the transcript once they end, so a
#                check a job prints late counts), also when the script stops
#                early (must, exit, a set -u error); not for a job's
#                detached child (( cmd & )) or a job started inside $( ). A
#                scenario must not leave a job that never ends, or its run
#                hangs (in CI, until the job's timeout), and must not set an
#                EXIT trap of its own, which would replace the runner's wait
#   skips        optional: ids allowed to skip, one a line; a SKIP <id> line
#                stands for PASS <id> only when the id is listed here and
#                SCENARIO_NO_SKIP is not 1, and fails the case otherwise
# A scenario case's name must hold no word that one of its checks (has, mhas,
# grep) looks for: a path under its run folder would satisfy the check, and
# tests/cases-selftest.sh fails on such a name.
# A failed scenario's report names the first line that differs, the ids that
# failed, did not run, were not expected or skipped where they may not, the
# side log from the line of the last passed check before the first failed one
# (or its last 60 lines), and the run folder, which is kept. The runner
# compares what its own HOME, config, APPDATA and Claude Code folders hold
# before and after each scenario: a scenario that wrote there fails.
# Run from anywhere:
#   sh tests/cases.sh [-j <n>] [<case name>...]
# Without names it runs every case; a run that finds no case fails.
# -j <n> deals the cases round-robin to n runners at once, each with a run
# folder (and so a HOME) of its own under this run's folder, as n separate runs
# would have; their reports follow one runner after another.
# TSH picks the shell that runs the launcher (default sh; e.g. TSH="bash --posix").
# RUNBASE picks where the run folder goes (default: a new temporary folder).
# CASES_DIR picks the folder that holds the case folders (default: cases/).
# A passed case's folder is removed; KEEP=1 keeps them all.
# SCENARIO_NO_SKIP=1 fails every SKIP line of a scenario, listed or not (for a
# machine that has every tool the scenarios use).
# The run starts by checking that the binary for this machine and each of the
# five binaries in bin/ (topictree-*) are built from the current source
# (go/build.sh --sum); a mismatch is a failure and the cases still run.
# UPDATE=1 blesses (any other value is a normal run): for each named case
# (every case without names) whose stdout, stderr or after.out differs, the
# normalised actual is written into the case's folder and the case runs once
# more; BLESSED <case>: <files> when that run passes, and when it does not (an
# output that differs from run to run) the files are put back and the case
# fails. A missing expected file stays missing when the actual is empty; an
# existing one is written empty. Nothing is written for a case whose code
# differs or whose after script fails, for an actual that still holds a real
# path (the run folder, the repository, HOME or TMPDIR as they were before the
# runner changed them), or at all when a binary is not built from the current
# source. For a scenario, the transcript is written into scenario.out, a SKIP
# <id> as PASS <id>; a bless adds ids and never removes one: nothing is written
# when an expected id did not run, when the transcript holds a FAIL line or a
# skip its skips file does not allow, when the script exits non-zero or when
# it wrote outside its run folder. The run ends with "blessed <n> cases" and
# exits 0 only when every difference was blessed and no case failed otherwise.
# Review a blessed diff on a clean tree. A bless run that is stopped part way
# can leave files written without their second run; git checkout tests/cases
# puts them back on a clean tree.
set -u
# topictree clears git's config variables for its own git, so the cases' git
# must not see them either: it would read and write another global config than
# topictree does, possibly a real file that one of them names.
unset GIT_CONFIG GIT_CONFIG_GLOBAL GIT_CONFIG_SYSTEM GIT_CONFIG_COUNT GIT_CONFIG_PARAMETERS
# Whose a commit is depends on the shell that makes it: the cases run outside an agent's shell and under no job's name, and a
# case that needs one sets it (its env file, its scripts).
unset CLAUDECODE CLAUDE_CODE_ENTRYPOINT AI_AGENT TOPICTREE_JOB TOPICTREE_LOCK_WAIT CLAUDE_CODE_SESSION_ID TZ TOPICTREE_DEBUG TOPICTREE_INTERNAL
unset TOPICTREE_BY TOPICTREE_DEPTH TOPICTREE_STORE TOPICTREE_STORE_DIR
# The saved store path and Claude Code's folder are the machine's own: the
# cases see neither (W is set below; these are exported once it is).
unset TT_STORE_DIR TOPICTREE_COPY TOPICTREE_GH TOPICTREE_GH_CONFIG TOPICTREE_GLAB TOPICTREE_GLAB_CONFIG TOPICTREE_GLAB_CREATE
unset GIT_AUTHOR_NAME GIT_AUTHOR_EMAIL GIT_AUTHOR_DATE GIT_COMMITTER_NAME GIT_COMMITTER_EMAIL GIT_COMMITTER_DATE
NL='
'
BASE=$(cd "$(dirname "$0")" && pwd)
TT="$BASE/bin/topictree"
# CASES_DIR names the folder that holds the case folders (default: cases/ next
# to this file); the shared stores and everything else stay this folder's.
CASES_DIR=$(cd "${CASES_DIR:-$BASE/cases}" && pwd) || exit 2
export CASES_DIR
# The cases start from the tests folder, which holds no store folder: an
# agent's call warns when its working directory contains one, and / (a
# container's usual one) contains them all.
cd "$BASE" || exit 1
TSH=${TSH:-sh}
export TSH
J=1
if [ "${1:-}" = "-j" ]; then
	J=${2:-}
	shift 2 2>/dev/null || shift
fi
case $J in
'' | *[!0-9]* | 0*)
	echo "usage: sh tests/cases.sh [-j <n>] [<case name>...]"
	exit 2
	;;
esac
# A case name holds no whitespace: the runners get their names one a line
#.
for n in "$@"; do
	case $n in
	*[[:space:]]* | '')
		echo "usage: sh tests/cases.sh [-j <n>] [<case name>...]: '$n' is no case name"
		exit 2
		;;
	esac
done
# Only UPDATE=1 blesses; any other value is a normal run.
case ${UPDATE:-} in
1) ;;
*) UPDATE= ;;
esac
# The test-only variables count only with their marker, so that one left
# exported by hand changes nothing: TT_CASES_TEST_SUM and TT_CASES_TEST_BIN
# (the source check's, below) need TT_CASES_SELFTEST=1, which only the
# self-checks set; TT_CASES_RUNNER (a -j runner's) needs the file a -j parent
# writes into its run folder, RUNBASE for its runners, before it starts them.
# Without its marker a variable is dropped, and the run is a plain one.
[ "${TT_CASES_SELFTEST:-}" = 1 ] || unset TT_CASES_TEST_SUM TT_CASES_TEST_BIN
if [ -n "${TT_CASES_RUNNER:-}" ] && { [ -z "${RUNBASE:-}" ] || [ ! -f "$RUNBASE/.cases-runner" ]; }; then
	unset TT_CASES_RUNNER
fi
W0=$(mktemp -d "${RUNBASE:-${TMPDIR:-/tmp}}/tt-cases.XXXXXX")
# The folder by its physical path: git prints paths with links resolved (macOS's
# /var is /private/var), and a trailing / of TMPDIR (macOS's) is dropped.
W=$(cd "$W0" && pwd -P) || exit 1
# The real paths a blessed file must not hold, taken before HOME changes below:
# one "<what><tab><path>" a line, each path as given and with links resolved. A
# -j runner takes its parent's (its HOME is the parent's run folder's).
if [ -z "${TT_CASES_RUNNER:-}" ]; then
	TT_CASES_REAL=
	real_path() {
		rp=$2
		while :; do
			case $rp in
			?*/) rp=${rp%/} ;;
			*) break ;;
			esac
		done
		case $rp in
		'' | /) return ;;
		esac
		TT_CASES_REAL="$TT_CASES_REAL$1	$rp$NL"
		if rq=$(cd "$rp" 2>/dev/null && pwd -P) && [ "$rq" != "$rp" ]; then
			TT_CASES_REAL="$TT_CASES_REAL$1	$rq$NL"
		fi
	}
	real_path "the run folder" "$W"
	real_path "the run folder" "$W0"
	real_path "the repository" "$(dirname "$BASE")"
	real_path HOME "${HOME:-}"
	real_path TMPDIR "${TMPDIR:-}"
	export TT_CASES_REAL
fi
# A -j runner takes the git its parent chose (PATH).
[ -n "${TT_CASES_RUNNER:-}" ] || . "$BASE/fast-git.sh"
# HOME too: on macOS TopicTree's config file lies under HOME, and git reads
# ~/.gitconfig there; a case that needs its own sets <run>.
HOME="$W/home"
XDG_CONFIG_HOME="$W/.config"
APPDATA="$W/.appdata"
CLAUDE_CONFIG_DIR="$W/.claude"
mkdir -p "$HOME"
export HOME XDG_CONFIG_HOME APPDATA CLAUDE_CONFIG_DIR
echo "info run folder: $W; launcher shell: $TSH"
P=0
F=0
B=0

# The cases say nothing about a binary that is older than the source (checked
# once: a -j runner leaves it to the run that started it): the binary for this
# machine and each of the five in bin/ must carry the source's checksum. A
# bless run then writes nothing.
if [ -z "${TT_CASES_RUNNER:-}" ]; then
	# Test-only (with TT_CASES_SELFTEST=1, above): TT_CASES_TEST_SUM stands for
	# the source checksum, so that the runner's self-checks (cases-selftest.sh)
	# can hand the checksum they computed once, or a wrong one to make this
	# check fail; TT_CASES_TEST_BIN stands for bin/, so that they can make one
	# of the five stale.
	want=${TT_CASES_TEST_SUM:-$(sh "$BASE/../go/build.sh" --sum 2>/dev/null)}
	got=$($TSH "$TT" version --source 2>/dev/null)
	stale=
	if [ -z "$want" ] || [ "$want" != "$got" ]; then
		stale=1
		F=$((F + 1))
		echo "FAIL the binary ($got) is not built from the current source ($want): run go/build.sh"
	fi
	bindir=${TT_CASES_TEST_BIN:-$(cd "$BASE/.." && pwd)/bin}
	nb=0
	for b in "$bindir"/topictree-*; do
		[ -f "$b" ] || continue
		nb=$((nb + 1))
		if [ -z "$want" ] || ! grep -q -F -e "$want" "$b"; then
			stale=1
			F=$((F + 1))
			echo "FAIL the binary $b is not built from the current source ($want): run go/build.sh"
		fi
	done
	if [ "$nb" != 5 ]; then
		stale=1
		F=$((F + 1))
		echo "FAIL $bindir holds $nb of the five binaries (topictree-*): run go/build.sh"
	fi
	if [ -z "$stale" ]; then
		P=$((P + 1))
		echo "PASS the binary for this machine and the five in bin/ are built from the current source"
	elif [ -n "$UPDATE" ]; then
		echo "cases: $P passed, $F failed"
		echo "blessed 0 cases; review: git diff --stat tests/cases"
		exit 1
	fi
fi

# The program file the launcher runs, its links resolved, as topictree names
# it (in the deny entries setup claude adds): the expected files write it
# <program>.
PROG=$($TSH "$TT" version 2>/dev/null | sed -n '1s/^topictree [^,]*, //p')
if [ -n "$PROG" ] && d=$(cd "$(dirname "$PROG")" 2>/dev/null && pwd -P); then
	PROG="$d/$(basename "$PROG")"
fi

# make_copy turns a store's files into a copy that topictree init set up: a seed
# clone holds the files, a bare repository stands in for the remote.
make_copy() {
	mc_name=$1
	mc_case=$2
	mc_files=$3
	mc_copy=$4
	seed="$W/$mc_name/seed"
	bare="$W/$mc_name/remote.git"
	host=nas
	[ -f "$mc_case/host" ] && host=$(cat "$mc_case/host")
	if ! {
		git init -q --bare -b dev "$bare" &&
			git init -q -b dev "$seed" &&
			cp -RP "$mc_files/." "$seed/" &&
			git -C "$seed" add -A &&
			git -C "$seed" -c user.name=seed -c user.email=seed@example.invalid commit -q --allow-empty -m seed &&
			git -C "$seed" push -q "$bare" dev
	} >"$W/$mc_name/seed.out" 2>&1; then
		F=$((F + 1))
		echo "FAIL $mc_name: the seed repository could not be made"
		sed 's/^/    [seed] /' "$W/$mc_name/seed.out"
		return 1
	fi
	set -- init --host "$host" --remote "$bare" --branch dev
	if [ -f "$mc_case/init" ]; then
		while IFS= read -r a || [ -n "$a" ]; do
			set -- "$@" "$a"
		done <"$mc_case/init"
	fi
	if ! (
		unset CLAUDE_CODE_SESSION_ID TZ
		TT_STORE_DIR="$mc_copy" $TSH "$TT" "$@" >"$W/$mc_name/init.out" 2>&1 </dev/null
	); then
		F=$((F + 1))
		echo "FAIL $mc_name: topictree init did not make the store folder"
		sed 's/^/    [init] /' "$W/$mc_name/init.out"
		return 1
	fi
	if [ -f "$mc_case/remote" ]; then
		if ! sh "$mc_case/remote" "$seed" "$bare" </dev/null >"$W/$mc_name/remote.out" 2>&1; then
			F=$((F + 1))
			echo "FAIL $mc_name: its remote script failed"
			sed 's/^/    [remote] /' "$W/$mc_name/remote.out"
			return 1
		fi
	fi
	return 0
}

# do_case runs a case: it sets c (the case's folder), bad (the files that
# differ: stdout, stderr, code, after.out) and after_rc (the after script's
# status, 0 without one). A case that fails before its command finishes (no
# cmd, a seed, init, setup or before that fails) is counted and reported
# here, and do_case returns 1.
do_case() {
	name=$1
	c="$CASES_DIR/$name"
	scen=
	if [ -f "$c/scenario" ]; then
		scen=1
		do_scenario
		return
	fi
	if [ ! -f "$c/cmd" ] || [ ! -f "$c/code" ]; then
		F=$((F + 1))
		echo "FAIL $name: the case has no cmd or no code file"
		return 1
	fi
	mkdir -p "$W/$name"
	s="$W/$name/store"
	files=$s
	[ -f "$c/nocopy" ] || files="$W/$name/files"
	# like: the store comes from another case (its store, use and setup files)
	d=$c
	[ -f "$c/like" ] && d="$CASES_DIR/$(cat "$c/like")"
	if [ -d "$d/store" ]; then
		cp -RP "$d/store" "$files"
	elif [ -f "$d/use" ]; then
		shared="$BASE/stores/$(cat "$d/use")"
		if [ ! -d "$shared" ]; then
			F=$((F + 1))
			echo "FAIL $name: its use file names no store under stores/"
			return 1
		fi
		cp -RP "$shared" "$files"
	else
		mkdir -p "$files"
	fi
	# a folder that only holds a placeholder for git is an empty folder in the store
	find "$files" -name .keep -type f -exec rm -f {} +
	if [ -f "$d/setup" ]; then
		sh "$d/setup" "$files" || {
			F=$((F + 1))
			echo "FAIL $name: its setup script failed"
			return 1
		}
	fi
	if [ ! -f "$c/nocopy" ]; then
		make_copy "$name" "$c" "$files" "$s" || return 1
	fi
	if [ -f "$c/before" ]; then
		# the short commands a setup of the script names in Claude Code's
		# entries are the case's, as the command's are
		TT_TEST_LINK_DIR=${TT_TEST_LINK_DIR:-"$W/$name/links"} sh "$c/before" "$s" </dev/null >"$W/$name/before.out" 2>&1 || {
			F=$((F + 1))
			echo "FAIL $name: its before script failed"
			sed 's/^/    [before] /' "$W/$name/before.out"
			return 1
		}
	fi
	set --
	while IFS= read -r a || [ -n "$a" ]; do
		case $a in
		'<proposal-id>'|'<proposal-text>')
			field=${a#<}
			field=${field%>}
			if ! a=$(cat "$W/$name/$field"); then
				F=$((F + 1))
				echo "FAIL $name: before did not save $field"
				return 1
			fi
			set -- "$@" "$a"
			continue
			;;
		esac
		case $a in
		*'<case>'*) a="${a%%'<case>'*}$c${a#*'<case>'}" ;;
		esac
		case $a in
		*'<run>'*) a="${a%%'<run>'*}$W/$name${a#*'<run>'}" ;;
		esac
		while :; do
			case $a in
			*'<nl>'*) a="${a%%'<nl>'*}$NL${a#*'<nl>'}" ;;
			*) break ;;
			esac
		done
		set -- "$@" "$a"
	done <"$c/cmd"
	in=/dev/null
	[ -f "$c/stdin" ] && in="$c/stdin"
	(
		unset CLAUDE_CODE_SESSION_ID TZ
		if [ -f "$c/env" ]; then
			while IFS= read -r kv || [ -n "$kv" ]; do
				case $kv in
				'' | '#'*) ;;
				*'<case>'*) export "${kv%%'<case>'*}$c${kv#*'<case>'}" ;;
				*'<run>'*) export "${kv%%'<run>'*}$W/$name${kv#*'<run>'}" ;;
				*) export "$kv" ;;
				esac
			done <"$c/env"
		fi
		# Short commands made by init belong to the case.
		TT_TEST_LINK_DIR=${TT_TEST_LINK_DIR:-"$W/$name/links"}
		mkdir -p "$TT_TEST_LINK_DIR"
		export TT_TEST_LINK_DIR
		# TT_STORE_DIR names the case's store folder; an env file that sets it
		# empty leaves the store to TopicTree's config file (several stores).
		TT_STORE_DIR="${TT_STORE_DIR-$s}" $TSH "$TT" "$@" >"$W/$name/stdout.raw" 2>"$W/$name/stderr.raw" <"$in"
		echo $? >"$W/$name/code"
	)
	checks="stdout stderr code"
	after_rc=0
	if [ -f "$c/after" ]; then
		TT_TEST_LINK_DIR=${TT_TEST_LINK_DIR:-"$W/$name/links"} sh "$c/after" "$s" "$W/$name/remote.git" </dev/null >"$W/$name/after.out.raw" 2>&1
		after_rc=$?
		checks="$checks after.out"
	fi
	for f in stdout stderr after.out; do
		[ -f "$W/$name/$f.raw" ] || continue
		# the store's path differs per run; the expected files write it <store>
		# and so does a commit's id, which the expected files write <commit>
		awk -v s="$s" -v r="$W/$name" -v w="$W" -v p="$PROG" '
		function proposal_ids(line, output, start, end, following) {
			while (match(line, /(^|[[:space:]])c[0-9a-f]+/)) {
				start = RSTART + (substr(line, RSTART, 1) == "c" ? 0 : 1)
				end = RSTART + RLENGTH
				following = substr(line, end, 1)
				output = output substr(line, 1, start - 1)
				if (end - start == 13 && (following == "" || following ~ /[[:space:][:punct:]]/))
					output = output "<proposal-id>"
				else
					output = output substr(line, start, end - start)
				line = substr(line, end)
			}
			return output line
		}
		BEGIN {
			configs[1] = w "/home/Library/Application Support"
			configs[2] = w "/.config"
			configs[3] = w "/.appdata"
		}
		{
			if (p != "") while ((i = index($0, p)) > 0) $0 = substr($0, 1, i - 1) "<program>" substr($0, i + length(p))
			while ((i = index($0, s)) > 0) $0 = substr($0, 1, i - 1) "<store>" substr($0, i + length(s))
			while ((i = index($0, r)) > 0) $0 = substr($0, 1, i - 1) "<run>" substr($0, i + length(r))
			for (c in configs) {
				if ((i = index($0, configs[c] "/topictree/commands.yaml")) > 0 || (i = index($0, configs[c] "/topictree/config)")) > 0 || (i = index($0, configs[c] "/topictree/config;")) > 0 || (i = index($0, configs[c] "/topictree/chat.yaml)")) > 0 || (i = index($0, configs[c] "/topictree/proposals/")) > 0 || (i = index($0, configs[c] "/topictree/upgrade-token)")) > 0) $0 = substr($0, 1, i - 1) "<user-config>" substr($0, i + length(configs[c]))
			}
			while (match($0, /commit [0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f]+/)) $0 = substr($0, 1, RSTART - 1) "commit <commit>" substr($0, RSTART + RLENGTH)
			while (match($0, /"commit":"[0-9a-f]+"/)) $0 = substr($0, 1, RSTART - 1) "\"commit\":\"<commit>\"" substr($0, RSTART + RLENGTH)
			$0 = proposal_ids($0)
			if (match($0, /\(source [0-9a-f]+\)/)) $0 = substr($0, 1, RSTART - 1) "(source <source>)" substr($0, RSTART + RLENGTH)
			if (match($0, /^last fetch: [0-9]+ s ago$/)) $0 = "last fetch: <seconds> s ago"
			# git words its advice about a held index.lock differently by version
			if (match($0, /File exists\. Another git process.* exit status/)) $0 = substr($0, 1, RSTART - 1) "File exists. <git advice> exit status" substr($0, RSTART + RLENGTH)
			while (match($0, /"seconds_since_fetch":[0-9]+/)) $0 = substr($0, 1, RSTART - 1) "\"seconds_since_fetch\":<seconds>" substr($0, RSTART + RLENGTH)
			print
		}' "$W/$name/$f.raw" >"$W/$name/$f"
	done
	bad=""
	for f in $checks; do
		want="$c/$f"
		[ -f "$want" ] || want=/dev/null
		cmp -s "$want" "$W/$name/$f" || bad="$bad $f"
	done
	return 0
}

# runner_listing: what the runner's own HOME, config, APPDATA and Claude Code
# folders hold, one line a folder, link or file (a file with its checksum and
# size), sorted; a scenario must leave it as it found it
runner_listing() {
	for rl_d in "$HOME" "$XDG_CONFIG_HOME" "$APPDATA" "$CLAUDE_CONFIG_DIR"; do
		if [ ! -e "$rl_d" ]; then
			echo "absent $rl_d"
			continue
		fi
		find "$rl_d" -type d | sed 's/^/folder /'
		find "$rl_d" -type l | sed 's/^/link /'
		find "$rl_d" -type f -exec cksum {} + | awk '{ c = $1; z = $2; sub(/^[^ ]+ [^ ]+ /, ""); print "file " $0 "\t" c " " z }'
	done | LC_ALL=C sort
}

# do_scenario (called by do_case for a case folder holding a scenario file):
# runs the scenario in the case's run folder and sets sc_rc (its exit status),
# sc_wrote (the first path it changed in the runner's own folders, if any),
# sc_why (why it fails; empty when it passes) and the comparison's findings in
# $W/$name/compare. A case that holds a file of the other form is counted and
# reported here, and do_scenario returns 1.
do_scenario() {
	for f in cmd code store use like setup host init remote before stdin env after after.out stdout stderr nocopy; do
		if [ -e "$c/$f" ]; then
			F=$((F + 1))
			echo "FAIL $name: a scenario case may not hold a $f file"
			return 1
		fi
	done
	# a script the shell cannot parse fails before it runs: where sh is bash,
	# a syntax error in a dot-sourced file ends only that file, and the
	# wrapper below would go on to its exit 0
	if ! sc_syntax=$(sh -n "$c/scenario" 2>&1); then
		F=$((F + 1))
		echo "FAIL $name: syntax error: $(printf '%s\n' "$sc_syntax" | head -n 1)"
		printf '%s\n' "$sc_syntax" | sed 's/^/    [sh -n] /'
		return 1
	fi
	sw="$W/$name"
	mkdir -p "$sw"
	: >"$sw/side.log"
	runner_listing >"$sw/runner-before"
	# the library's scenario_home opens the transcript on descriptor 3 and
	# sends the script's own output to the side log; the wrapper exits 0 when
	# the sourced script returns (a script that parses, checked above, and
	# that did not exit on its own). However the wrapper ends (that exit, the
	# script's own exit, must's, a set -u error), its EXIT trap first waits
	# for the background jobs the script started with & in its own shell
	# (not a job's detached child, not one started inside $( ); a scenario's
	# own EXIT trap would replace this one), whose checks reach the
	# transcript before it is read, and keeps the wrapper's exit status.
	W="$sw" TT="$TT" BASE="$BASE" sh -c 'trap '\''sc_rc=$?; wait; exit "$sc_rc"'\'' EXIT
. "$BASE/scenario-lib.sh" || exit 125
scenario_home || exit 125
. "$1"
exit 0' scenario "$c/scenario" >"$sw/transcript" 2>>"$sw/side.log" </dev/null
	sc_rc=$?
	runner_listing >"$sw/runner-after"
	sc_wrote=
	if ! cmp -s "$sw/runner-before" "$sw/runner-after"; then
		# the first file that differs, else the first folder or link; comm on
		# the two sorted listings, not diff, whose format differs (busybox's
		# diff prints the unified one): an entry only in the second listing
		# comes with a leading tab
		LC_ALL=C comm -3 "$sw/runner-before" "$sw/runner-after" | sed 's/^	//' >"$sw/runner-changes"
		sc_wrote=$({ grep '^file ' "$sw/runner-changes"; cat "$sw/runner-changes"; } | head -n 1 | sed -e 's/^[a-z]* //' -e 's/	.*//')
		[ -n "$sc_wrote" ] || sc_wrote="(the listing differs)"
	fi
	# the transcript against scenario.out; a SKIP <id> stands for PASS <id>
	# when skips lists the id and SCENARIO_NO_SKIP is not 1
	awk -v wantf="$c/scenario.out" -v skipf="$c/skips" -v noskip="${SCENARIO_NO_SKIP:-}" '
	function add(list, id) { return list " " id }
	BEGIN {
		while ((getline l < wantf) > 0) {
			ne++
			wl[ne] = l
			if (l !~ /^PASS [^ \t]+$/) { print "scenario.out line " ne " is not PASS <id>: " l; bad = 1; continue }
			id = substr(l, 6)
			ecount[id]++
			if (!(id in eseen)) { eseen[id] = 1; eids[++neid] = id }
		}
		while ((getline l < skipf) > 0) {
			if (l == "") continue
			allowed[l] = 1
			if (!(l in ecount)) { badskips = add(badskips, l) }
		}
	}
	{
		nt++
		raw[nt] = $0
		norm[nt] = $0
		if ($0 !~ /^(PASS|FAIL|SKIP) [^ \t]+$/) { malformed = 1; next }
		st = substr($0, 1, 4)
		id = substr($0, 6)
		tcount[id]++
		if (!(id in tseen)) { tseen[id] = 1; tids[++ntid] = id }
		if (st == "FAIL") failed = add(failed, id)
		if (st == "SKIP") {
			if (noskip != "1" && (id in allowed)) norm[nt] = "PASS " id
			else badskip = add(badskip, id)
		}
		if (norm[nt] == "PASS " id) pcount[id]++
	}
	END {
		if (nt == 0) print "empty"
		n = ne > nt ? ne : nt
		for (i = 1; i <= n; i++) {
			e = i <= ne ? wl[i] : "nothing"
			g = i <= nt ? norm[i] : "nothing"
			if (e != g) {
				print "line " i ": expected " e ", got " (i <= nt ? raw[i] : "nothing")
				differ = 1
				break
			}
		}
		for (k = 1; k <= neid; k++) {
			id = eids[k]
			if (tcount[id] < ecount[id]) notrun = add(notrun, id)
			if (pcount[id] < ecount[id]) missing = add(missing, id)
		}
		for (k = 1; k <= ntid; k++) {
			id = tids[k]
			if (tcount[id] > ecount[id]) unexpected = add(unexpected, id)
		}
		for (i = 1; i <= nt; i++) if (raw[i] !~ /^(PASS|FAIL|SKIP) [^ \t]+$/) print "transcript line " i " is not PASS, FAIL or SKIP <id>: " raw[i]
		if (failed != "") print "failed:" failed
		if (notrun != "") print "not run:" notrun
		if (unexpected != "") print "unexpected:" unexpected
		if (badskip != "") print "skipped, not allowed:" badskip
		if (badskips != "") print "skips names ids scenario.out does not expect:" badskips
		if (missing != "") print "missing:" missing
		if (malformed) print "malformed"
		if (!differ && !bad && badskips == "" && nt > 0) print "same"
	}' "$sw/transcript" >"$sw/compare"
	sc_why=
	[ -z "$sc_wrote" ] || sc_why="the scenario wrote outside its run folder (or a process an earlier case left running): $sc_wrote"
	[ "$sc_rc" = 0 ] || sc_why="${sc_why:+$sc_why; }the scenario exited $sc_rc"
	if grep -q -x empty "$sw/compare"; then
		sc_why="${sc_why:+$sc_why; }the scenario printed no check"
	elif ! grep -q -x same "$sw/compare"; then
		sc_why="${sc_why:+$sc_why; }its checks differ from scenario.out"
	fi
	return 0
}

# scenario_report: what a failed scenario's comparison found, the side log
# from the line of the last passed check before the first failed one (or its
# last 60 lines), and the run folder, which is kept
scenario_report() {
	grep -v -x -e same -e empty -e malformed -e 'missing:.*' "$sw/compare" | sed 's/^/    [checks] /'
	awk -v rc="$sc_rc" '
	{ l[NR] = $0 }
	/^ok / && !firstno { lastok = NR }
	/^no / && !firstno { firstno = NR }
	END {
		if (firstno) {
			from = lastok ? lastok : 1
			print "the side log from the last passed check before the first failed one (lines " from "-" firstno "):"
			for (i = from; i <= firstno; i++) print "  " l[i]
			if (rc != 0 && NR > firstno) {
				from = NR - 9 > firstno ? NR - 9 : firstno + 1
				print "the side log'"'"'s last lines (" from "-" NR "):"
				for (i = from; i <= NR; i++) print "  " l[i]
			}
		} else {
			from = NR > 60 ? NR - 59 : 1
			print "the side log'"'"'s last lines (" from "-" NR "):"
			for (i = from; i <= NR; i++) print "  " l[i]
		}
	}' "$sw/side.log" | sed 's/^/    [side.log] /'
	echo "    run folder: $sw"
}

# scenario_refuse <why>: a scenario that bless leaves as it is
scenario_refuse() {
	F=$((F + 1))
	echo "FAIL $name: $1 (not blessed)"
	scenario_report
}

# ids_of <finding>: the ids of a finding of the comparison (failed, missing...)
ids_of() { sed -n "s/^$1: //p" "$sw/compare"; }

# bless_scenario (UPDATE=1): writes the transcript into scenario.out, a SKIP
# <id> as PASS <id>, and runs the case again; when that run fails, the file is
# put back. Never written: a scenario that wrote outside its run folder,
# exited non-zero or printed no check, a transcript with a FAIL line, a line
# of another form or a skip not allowed, and one that lacks an expected id.
bless_scenario() {
	if [ -n "$sc_wrote" ]; then
		scenario_refuse "the scenario wrote outside its run folder (or a process an earlier case left running): $sc_wrote"
	elif [ "$sc_rc" != 0 ]; then
		scenario_refuse "the scenario exited $sc_rc"
	elif grep -q -x empty "$sw/compare"; then
		scenario_refuse "the scenario printed no check"
	elif grep -q -x malformed "$sw/compare"; then
		scenario_refuse "its transcript holds a line that is not PASS, FAIL or SKIP <id>"
	elif grep -q '^failed: ' "$sw/compare"; then
		scenario_refuse "its transcript holds FAIL lines"
	elif grep -q '^scenario.out line ' "$sw/compare"; then
		scenario_refuse "its scenario.out holds a line that is not PASS <id>"
	elif grep -q '^skipped, not allowed: ' "$sw/compare"; then
		scenario_refuse "a skip not allowed: $(ids_of 'skipped, not allowed')"
	elif grep -q '^missing: ' "$sw/compare"; then
		scenario_refuse "expected checks did not run: $(ids_of missing)"
	elif what=$(real_path_in "$sw/transcript") && [ -n "$what" ]; then
		scenario_refuse "its transcript holds a real path ($what)"
	else
		kept="$W/.bless/$name"
		rm -rf "$kept"
		mkdir -p "$kept"
		if [ -f "$c/scenario.out" ]; then
			cp "$c/scenario.out" "$kept/scenario.out"
		else
			: >"$kept/scenario.out.none"
		fi
		sed 's/^SKIP /PASS /' "$sw/transcript" >"$c/scenario.out"
		rm -rf "${W:?}/${name:?}"
		if ! do_case "$name"; then
			echo "FAIL $name: not blessed: its second run failed (its files are put back)"
		elif [ -z "$sc_why" ]; then
			B=$((B + 1))
			echo "BLESSED $name: scenario.out"
			[ -n "${KEEP:-}" ] || rm -rf "${W:?}/${name:?}"
			rm -rf "$kept"
			return
		else
			F=$((F + 1))
			echo "FAIL $name: not blessed: its second run failed: $sc_why (its files are put back)"
			scenario_report
		fi
		if [ -f "$kept/scenario.out.none" ]; then
			rm -f "$c/scenario.out"
		else
			cp "$kept/scenario.out" "$c/scenario.out"
		fi
		rm -rf "$kept"
	fi
}

# show_diffs: what differs in a case run by do_case, and the output of an
# after script that failed
show_diffs() {
	for f in $bad; do
		want="$c/$f"
		[ -f "$want" ] || want=/dev/null
		diff "$want" "$W/$name/$f" | sed "s/^/    [$f] /"
	done
	if [ "$after_rc" != 0 ]; then
		case " $bad " in
		*" after.out "*) ;;
		*) sed 's/^/    [after] /' "$W/$name/after.out.raw" ;;
		esac
	fi
}

# real_path_in <file>: prints which real path (TT_CASES_REAL) the file holds,
# if any: a path counts where no name's character comes right before it (a /
# may: file:///<path>) and it ends a path or a path's part.
real_path_in() {
	awk '
	BEGIN { n = split(ENVIRON["TT_CASES_REAL"], e, "\n") }
	{
		for (k = 1; k <= n; k++) {
			t = index(e[k], "\t")
			if (t == 0) continue
			p = substr(e[k], t + 1)
			line = $0
			while ((i = index(line, p)) > 0) {
				b = i > 1 ? substr(line, i - 1, 1) : ""
				a = substr(line, i + length(p), 1)
				if (b !~ /[A-Za-z0-9._-]/ && a !~ /[A-Za-z0-9._-]/) {
					print substr(e[k], 1, t - 1)
					exit
				}
				line = substr(line, i + 1)
			}
		}
	}' "$1"
}

# bless_case (UPDATE=1): writes the normalised actual of each file that
# differs into the case's folder and runs the case again; when that run
# differs as well, the files are put back. Never written: a differing code,
# the output of a case whose after script fails, and an actual that holds a
# real path.
bless_case() {
	case " $bad " in
	*" code "*)
		F=$((F + 1))
		echo "FAIL $name: code differs (not blessed)"
		show_diffs
		return
		;;
	esac
	if [ "$after_rc" != 0 ]; then
		F=$((F + 1))
		echo "FAIL $name: its after script exited $after_rc (not blessed)"
		show_diffs
		return
	fi
	for f in $bad; do
		what=$(real_path_in "$W/$name/$f")
		if [ -n "$what" ]; then
			F=$((F + 1))
			echo "FAIL $name: $f holds a real path ($what; not blessed)"
			show_diffs
			return
		fi
	done
	kept="$W/.bless/$name"
	rm -rf "$kept"
	mkdir -p "$kept"
	blessed=$bad
	for f in $blessed; do
		if [ -f "$c/$f" ]; then
			cp "$c/$f" "$kept/$f"
		else
			: >"$kept/$f.none"
		fi
		cp "$W/$name/$f" "$c/$f"
	done
	rm -rf "${W:?}/${name:?}"
	if ! do_case "$name"; then
		# counted by do_case
		echo "FAIL $name: not blessed: its second run failed (its files are put back)"
	elif [ -z "$bad" ] && [ "$after_rc" = 0 ]; then
		B=$((B + 1))
		echo "BLESSED $name:$blessed"
		[ -n "${KEEP:-}" ] || rm -rf "${W:?}/${name:?}"
		rm -rf "$kept"
		return
	else
		F=$((F + 1))
		echo "FAIL $name: not blessed: its output differs from run to run (its files are put back)"
		show_diffs
	fi
	for f in $blessed; do
		if [ -f "$kept/$f.none" ]; then
			rm -f "$c/$f"
		else
			cp "$kept/$f" "$c/$f"
		fi
	done
	rm -rf "$kept"
}

run_case() {
	do_case "$1" || return
	if [ -n "$scen" ]; then
		if [ -z "$sc_why" ]; then
			P=$((P + 1))
			echo "PASS $name"
			[ -n "${KEEP:-}" ] || rm -rf "${W:?}/${name:?}"
		elif [ -n "$UPDATE" ]; then
			bless_scenario
		else
			F=$((F + 1))
			echo "FAIL $name: $sc_why"
			scenario_report
		fi
		return
	fi
	if [ -z "$bad" ] && [ "$after_rc" = 0 ]; then
		P=$((P + 1))
		echo "PASS $name"
		# A passed case leaves nothing behind (each store folder holds its own binary);
		# KEEP=1 keeps every case's folder.
		[ -n "${KEEP:-}" ] || rm -rf "${W:?}/${name:?}"
	elif [ -n "$UPDATE" ]; then
		bless_case
	else
		F=$((F + 1))
		why=""
		[ -z "$bad" ] || why="differs in$bad"
		[ "$after_rc" = 0 ] || why="${why:+$why; }its after script exited $after_rc"
		echo "FAIL $name: $why"
		show_diffs
	fi
}

# Without names, every case folder; a run that finds none fails (a name that
# matches no case fails as that case).
if [ $# -eq 0 ]; then
	for d in "$CASES_DIR"/*/; do
		[ -d "$d" ] && set -- "$@" "$(basename "$d")"
	done
	if [ $# -eq 0 ]; then
		F=$((F + 1))
		echo "FAIL no cases in $CASES_DIR"
	fi
fi
if [ "$J" -gt 1 ]; then
	# the marker a runner needs before it takes TT_CASES_RUNNER (see above)
	: >"$W/.cases-runner"
	k=0
	while [ "$k" -lt "$J" ]; do
		: >"$W/runner-$k.list"
		k=$((k + 1))
	done
	i=0
	for n in "$@"; do
		echo "$n" >>"$W/runner-$((i % J)).list"
		i=$((i + 1))
	done
	k=0
	while [ "$k" -lt "$J" ]; do
		if [ -s "$W/runner-$k.list" ]; then
			# the case names hold no blank (they are folder names of this suite)
			# shellcheck disable=SC2046
			TT_CASES_RUNNER=1 RUNBASE="$W" sh "$BASE/cases.sh" $(cat "$W/runner-$k.list") >"$W/runner-$k.out" 2>&1 &
		fi
		k=$((k + 1))
	done
	wait
	# the runners are done: a later run given this folder as RUNBASE is no
	# runner of this one (KEEP=1 too)
	rm -f "$W/.cases-runner"
	k=0
	while [ "$k" -lt "$J" ]; do
		if [ -s "$W/runner-$k.list" ]; then
			grep -v -e '^cases: [0-9]* passed, [0-9]* failed$' -e '^blessed [0-9]* cases; ' "$W/runner-$k.out"
			if [ -n "$UPDATE" ]; then
				b=$(sed -n 's/^blessed \([0-9][0-9]*\) cases; .*/\1/p' "$W/runner-$k.out" | tail -n 1)
				case $b in
				[0-9]*) B=$((B + b)) ;;
				*)
					F=$((F + 1))
					echo "FAIL runner $k gave no blessed count (its report: $W/runner-$k.out)"
					;;
				esac
			fi
			last=$(grep '^cases: [0-9]* passed, [0-9]* failed$' "$W/runner-$k.out" | tail -n 1)
			p=${last#cases: }
			p=${p%% passed*}
			f=${last#*passed, }
			f=${f%% failed}
			case "$p.$f" in
			[0-9]*.[0-9]*)
				P=$((P + p))
				F=$((F + f))
				;;
			*)
				F=$((F + 1))
				echo "FAIL runner $k gave no count (its report: $W/runner-$k.out)"
				;;
			esac
		fi
		k=$((k + 1))
	done
else
	for n in "$@"; do run_case "$n"; done
fi
echo "cases: $P passed, $F failed"
[ -z "$UPDATE" ] || echo "blessed $B cases; review: git diff --stat tests/cases"
[ "$F" = 0 ]
