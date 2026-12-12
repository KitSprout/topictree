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
#   code      the exit status expected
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
#             message, what reached the remote)
#   nocopy    (any content) no copy is made: the command runs with the store folder path
#             as the store's files were copied, for what is refused before a copy
#             is looked at
# Run from anywhere:
#   sh tests/cases.sh [-j <n>] [<case name>...]
# -j <n> deals the cases round-robin to n runners at once, each with a run
# folder (and so a HOME) of its own under this run's folder, as n separate runs
# would have; their reports follow one runner after another.
# TSH picks the shell that runs the launcher (default sh; e.g. TSH="bash --posix").
# RUNBASE picks where the run folder goes (default: a new temporary folder).
# A passed case's folder is removed; KEEP=1 keeps them all.
set -u
# topictree clears git's config variables for its own git, so the cases' git
# must not see them either (see test.sh).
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
W=$(mktemp -d "${RUNBASE:-${TMPDIR:-/tmp}}/tt-cases.XXXXXX")
# The folder by its physical path: git prints paths with links resolved (macOS's
# /var is /private/var), and a trailing / of TMPDIR (macOS's) is dropped.
W=$(cd "$W" && pwd -P) || exit 1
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

# The cases say nothing about a binary that is older than the source (checked
# once: a -j runner leaves it to the run that started it).
if [ -z "${TT_CASES_RUNNER:-}" ]; then
	want=$(sh "$BASE/../go/build.sh" --sum 2>/dev/null)
	got=$($TSH "$TT" version --source 2>/dev/null)
	if [ -n "$want" ] && [ "$want" = "$got" ]; then
		P=$((P + 1))
		echo "PASS the binary for this machine is built from the current source"
	else
		F=$((F + 1))
		echo "FAIL the binary ($got) is not built from the current source ($want): run go/build.sh"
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

run_case() {
	name=$1
	c="$BASE/cases/$name"
	if [ ! -f "$c/cmd" ] || [ ! -f "$c/code" ]; then
		F=$((F + 1))
		echo "FAIL $name: the case has no cmd or no code file"
		return
	fi
	mkdir -p "$W/$name"
	s="$W/$name/store"
	files=$s
	[ -f "$c/nocopy" ] || files="$W/$name/files"
	# like: the store comes from another case (its store, use and setup files)
	d=$c
	[ -f "$c/like" ] && d="$BASE/cases/$(cat "$c/like")"
	if [ -d "$d/store" ]; then
		cp -RP "$d/store" "$files"
	elif [ -f "$d/use" ]; then
		shared="$BASE/stores/$(cat "$d/use")"
		if [ ! -d "$shared" ]; then
			F=$((F + 1))
			echo "FAIL $name: its use file names no store under stores/"
			return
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
			return
		}
	fi
	if [ ! -f "$c/nocopy" ]; then
		make_copy "$name" "$c" "$files" "$s" || return
	fi
	if [ -f "$c/before" ]; then
		# the short commands a setup of the script names in Claude Code's
		# entries are the case's, as the command's are
		TT_TEST_LINK_DIR=${TT_TEST_LINK_DIR:-"$W/$name/links"} sh "$c/before" "$s" </dev/null >"$W/$name/before.out" 2>&1 || {
			F=$((F + 1))
			echo "FAIL $name: its before script failed"
			sed 's/^/    [before] /' "$W/$name/before.out"
			return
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
				return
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
	if [ -f "$c/after" ]; then
		TT_TEST_LINK_DIR=${TT_TEST_LINK_DIR:-"$W/$name/links"} sh "$c/after" "$s" "$W/$name/remote.git" </dev/null >"$W/$name/after.out.raw" 2>&1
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
	if [ -z "$bad" ]; then
		P=$((P + 1))
		echo "PASS $name"
		# A passed case leaves nothing behind (each store folder holds its own binary);
		# KEEP=1 keeps every case's folder.
		[ -n "${KEEP:-}" ] || rm -rf "${W:?}/${name:?}"
	else
		F=$((F + 1))
		echo "FAIL $name: differs in$bad"
		for f in $bad; do
			want="$c/$f"
			[ -f "$want" ] || want=/dev/null
			diff "$want" "$W/$name/$f" | sed "s/^/    [$f] /"
		done
	fi
}

if [ $# -eq 0 ] && [ "$J" -gt 1 ]; then
	for d in "$BASE"/cases/*/; do
		[ -d "$d" ] && set -- "$@" "$(basename "$d")"
	done
fi
if [ "$J" -gt 1 ]; then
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
	k=0
	while [ "$k" -lt "$J" ]; do
		if [ -s "$W/runner-$k.list" ]; then
			grep -v '^cases: [0-9]* passed, [0-9]* failed$' "$W/runner-$k.out"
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
elif [ $# -gt 0 ]; then
	for n in "$@"; do run_case "$n"; done
else
	for d in "$BASE"/cases/*/; do
		[ -d "$d" ] || continue
		run_case "$(basename "$d")"
	done
fi
echo "cases: $P passed, $F failed"
[ "$F" = 0 ]
