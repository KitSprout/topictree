#!/bin/sh
# A development tool for moving the sections of tests/test.sh into scenario
# cases: it shows that a moved section kept its checks. It goes when test.sh
# goes. Run from anywhere:
#   sh tests/move-check.sh ids <section>
#       the ids (first words of the ok labels) of a section of test.sh, in
#       order; a label inside a loop counts once, as written (S1, S16, ...)
#   sh tests/move-check.sh ids-of-case <case>
#       the ids in the case's scenario.out, in order
#   sh tests/move-check.sh diff <section> <case>
#       the section's lines in test.sh against the case's scenario file, after
#       the substitutions below (diff -u; exit 1 when they differ)
#   For ids and diff, <section> may be a comma-separated list (S2,S3,S4):
#   the sections' lines, one after another in the order given.
#   sh tests/move-check.sh rc <test.sh output> <section> <side.log>
#       the [<copy> rc=<n>] prefixes of the show lines of the section in a
#       saved output of test.sh beside those of the scenario's side log (from
#       the section's heading when the side log holds it), each run of equal
#       prefixes counted once (exit 1 when they differ)
#   sh tests/move-check.sh map <file>
#       checks a file of "<id> <place>" lines (blank lines and lines starting
#       with # are left out), <place> being case:<name>, go:<TestName> or
#       runner:source-check: every id of test.sh in exactly one line, no id
#       that test.sh lacks, each case's scenario.out holding PASS <id>, each Go
#       test defined, and every id of a scenario case's scenario.out placed in
#       that case (exit 1 on a problem)
# Sections are found by the lines of test.sh that start echo "== S<n> .
#
# The substitutions diff makes, the only ones:
#   1. on the scenario's side, the lines that are exactly a call of the
#      library's seed (scenario_seed): the state test.sh's earlier lines built;
#   2. on both sides, blank lines before the first line and after the last.
set -u
BASE=$(cd "$(dirname "$0")" && pwd)
REPO=$(cd "$BASE/.." && pwd)
T="$BASE/test.sh"
CASES="$BASE/cases"

usage() {
	echo "usage: sh tests/move-check.sh ids <section> | ids-of-case <case> | diff <section> <case> | rc <test.sh output> <section> <side.log> | map <file>" >&2
	exit 2
}

# section_lines <section>: the section's lines of test.sh, from its heading to
# the line before the next heading (or the end)
# (the caller checks it exists first: need_section)
need_section() {
	if ! grep -q "^echo \"== $1 " "$T"; then
		echo "move-check: test.sh has no section $1" >&2
		exit 2
	fi
}
# sections_lines <list>: section_lines of each section of a comma-separated
# list, in its order (need_sections checks each exists)
need_sections() {
	for ns_s in $(printf '%s' "$1" | tr ',' ' '); do need_section "$ns_s"; done
}
sections_lines() {
	for sl_s in $(printf '%s' "$1" | tr ',' ' '); do section_lines "$sl_s"; done
}
section_lines() {
	awk -v s="$1" '
	/^echo "== S[0-9]+ / {
		if (on) exit
		if (index($0, "echo \"== " s " ") == 1) on = 1
	}
	on { print }' "$T"
}

# label_ids: the first words of the ok labels in the lines read, comment lines
# left out
label_ids() {
	awk '
	/^[ \t]*#/ { next }
	{
		line = $0
		while (match(line, /(^|[^A-Za-z0-9_])ok "/)) {
			rest = substr(line, RSTART + RLENGTH)
			id = rest
			sub(/[ "].*/, "", id)
			print id
			line = rest
		}
	}'
}

# case_ids <case>: the ids of its scenario.out; a line that is not PASS <id> is
# an error
case_ids() {
	f="$CASES/$1/scenario.out"
	if [ ! -f "$f" ]; then
		echo "move-check: no file $f" >&2
		exit 2
	fi
	awk -v f="$f" '
	/^PASS [^ ]+$/ { print substr($0, 6); next }
	{ print "move-check: " f " line " NR " is not PASS <id>: " $0 > "/dev/stderr"; bad = 1 }
	END { exit bad }' "$f"
}

trim_blank() {
	awk '
	NF == 0 && !started { next }
	{ started = 1 }
	NF == 0 { blanks = blanks $0 "\n"; next }
	{ printf "%s", blanks; blanks = ""; print }'
}

# rc_prefixes [<section>]: the show prefixes of the lines read, from the
# section's heading line to the next heading when the input holds it
rc_prefixes() {
	awk -v s="${1:-}" '
	{ lines[++n] = $0 }
	END {
		from = 1
		to = n
		if (s != "") {
			for (i = 1; i <= n; i++) if (index(lines[i], "== " s " ") == 1) break
			if (i <= n) {
				from = i
				for (j = i + 1; j <= n; j++) if (lines[j] ~ /^== S[0-9]+ /) break
				to = j - 1
			}
		}
		for (i = from; i <= to; i++) {
			if (match(lines[i], /^    \[[^] ]+ rc=[0-9]+\]/)) {
				k = substr(lines[i], RSTART + 4, RLENGTH - 4)
				if (k != last) print k
				last = k
			}
		}
	}'
}

[ $# -ge 1 ] || usage
cmd=$1
shift
case $cmd in
ids)
	[ $# = 1 ] || usage
	need_sections "$1"
	sections_lines "$1" | label_ids
	;;
ids-of-case)
	[ $# = 1 ] || usage
	case_ids "$1"
	;;
diff)
	[ $# = 2 ] || usage
	need_sections "$1"
	[ -f "$CASES/$2/scenario" ] || {
		echo "move-check: no file $CASES/$2/scenario" >&2
		exit 2
	}
	tmp=$(mktemp -d "${TMPDIR:-/tmp}/move-check.XXXXXX") || exit 2
	trap 'rm -rf "$tmp"' EXIT
	sections_lines "$1" | trim_blank >"$tmp/test.sh-$1"
	sed '/^scenario_seed$/d' "$CASES/$2/scenario" | trim_blank >"$tmp/$2-scenario"
	if (cd "$tmp" && diff -u "test.sh-$1" "$2-scenario"); then
		echo "same: test.sh's $1 and $2's scenario, after the substitutions"
	else
		exit 1
	fi
	;;
rc)
	[ $# = 3 ] || usage
	need_section "$2"
	for f in "$1" "$3"; do
		[ -f "$f" ] || {
			echo "move-check: no file $f" >&2
			exit 2
		}
	done
	tmp=$(mktemp -d "${TMPDIR:-/tmp}/move-check.XXXXXX") || exit 2
	trap 'rm -rf "$tmp"' EXIT
	rc_prefixes "$2" <"$1" >"$tmp/a"
	rc_prefixes "$2" <"$3" >"$tmp/b"
	awk -v fa="$tmp/a" -v fb="$tmp/b" '
	BEGIN {
		while ((getline l < fa) > 0) a[++na] = l
		while ((getline l < fb) > 0) b[++nb] = l
		n = na > nb ? na : nb
		printf "%-4s %-28s %-28s\n", "", "test.sh", "scenario"
		for (i = 1; i <= n; i++) {
			x = i <= na ? a[i] : "-"
			y = i <= nb ? b[i] : "-"
			m = x == y ? "" : "<>"
			if (m != "" && first == 0) first = i
			printf "%-4s %-28s %-28s %s\n", i, x, y, m
		}
		if (first) { print "differ: from step " first; exit 1 }
		print "same: " na " steps"
	}'
	;;
map)
	[ $# = 1 ] || usage
	[ -f "$1" ] || {
		echo "move-check: no file $1" >&2
		exit 2
	}
	tmp=$(mktemp -d "${TMPDIR:-/tmp}/move-check.XXXXXX") || exit 2
	trap 'rm -rf "$tmp"' EXIT
	label_ids <"$T" >"$tmp/ids"
	: >"$tmp/scen"
	for d in "$CASES"/*/; do
		[ -f "$d/scenario" ] || continue
		n=$(basename "$d")
		if (case_ids "$n") >"$tmp/one" 2>>"$tmp/scen.bad"; then
			sed "s/\$/ $n/" "$tmp/one" >>"$tmp/scen"
		else
			echo "case $n: its scenario.out holds a line that is not PASS <id>" >>"$tmp/scen.bad"
		fi
	done
	# the places, checked one by one
	: >"$tmp/problems"
	[ -f "$tmp/scen.bad" ] && cat "$tmp/scen.bad" >>"$tmp/problems"
	n=0
	while IFS= read -r line || [ -n "$line" ]; do
		n=$((n + 1))
		case $line in
		'' | '#'*) continue ;;
		esac
		set -f
		# shellcheck disable=SC2086
		set -- $line
		set +f
		if [ $# != 2 ]; then
			echo "line $n: not \"<id> <place>\": $line" >>"$tmp/problems"
			continue
		fi
		echo "$1" >>"$tmp/mapped"
		case $2 in
		case:?*)
			c=${2#case:}
			if [ ! -f "$CASES/$c/scenario.out" ]; then
				echo "line $n: $1: no case $c with a scenario.out" >>"$tmp/problems"
			elif ! grep -q -F -x "PASS $1" "$CASES/$c/scenario.out"; then
				echo "line $n: $1: $c's scenario.out has no PASS $1" >>"$tmp/problems"
			fi
			;;
		go:?*)
			g=${2#go:}
			g=${g%%/*}
			if [ -z "$(find "$REPO/go" -path "$REPO/go/vendor" -prune -o -name '*_test.go' -exec grep -l "^func $g(" {} + 2>/dev/null)" ]; then
				echo "line $n: $1: no Go test $g" >>"$tmp/problems"
			fi
			;;
		runner:source-check) ;;
		*) echo "line $n: $1: unknown place $2" >>"$tmp/problems" ;;
		esac
		echo "$1 $2" >>"$tmp/pairs"
	done <"$1"
	[ -f "$tmp/mapped" ] || : >"$tmp/mapped"
	[ -f "$tmp/pairs" ] || : >"$tmp/pairs"
	sort "$tmp/ids" | uniq -d | sed 's/^/test.sh holds more than one label with the id /' >>"$tmp/problems"
	sort "$tmp/mapped" | uniq -d | sed 's/^/placed more than once: /' >>"$tmp/problems"
	sort -u "$tmp/ids" >"$tmp/ids.u"
	sort -u "$tmp/mapped" >"$tmp/mapped.u"
	comm -23 "$tmp/ids.u" "$tmp/mapped.u" | sed 's/^/not placed: /' >>"$tmp/problems"
	comm -13 "$tmp/ids.u" "$tmp/mapped.u" | sed 's/^/not an id of test.sh: /' >>"$tmp/problems"
	sort -u "$tmp/scen" | while read -r id c; do
		grep -q -F -x "$id case:$c" "$tmp/pairs" || echo "$c's scenario.out expects $id, which the map does not place in $c"
	done >>"$tmp/problems"
	cat "$tmp/problems"
	np=$(wc -l <"$tmp/problems" | tr -d ' ')
	echo "map: $(wc -l <"$tmp/ids.u" | tr -d ' ') ids in test.sh, $(wc -l <"$tmp/mapped.u" | tr -d ' ') placed, $np problems"
	[ "$np" = 0 ]
	;;
*) usage ;;
esac
