#!/bin/sh
# Checks of the case runner itself (cases.sh): each check makes a few small
# cases in a scratch folder and runs the real runner on them through CASES_DIR.
# Run from anywhere, after sh go/build.sh bin:
#   sh tests/cases-selftest.sh
# It prints PASS <check> or FAIL <check> with what differed, one line per
# check, and the counts last; it exits 1 when a check fails. TSH picks the
# shell that runs the runner under test and the launcher (default sh).
# KEEP=1 keeps the scratch folder.
set -u
unset UPDATE CASES_DIR RUNBASE TT_CASES_RUNNER TT_CASES_REAL TT_CASES_TEST_SUM
BASE=$(cd "$(dirname "$0")" && pwd)
REPO=$(cd "$BASE/.." && pwd -P)
TSH=${TSH:-sh}
export TSH
S=$(mktemp -d "${TMPDIR:-/tmp}/tt-selftest.XXXXXX") || exit 1
S=$(cd "$S" && pwd -P) || exit 1
# The runner under test sees a HOME, a TMPDIR and a run folder of their own,
# none inside another, so a check can tell which real path a refusal names.
mkdir -p "$S/home" "$S/tmp" "$S/runs"
KEEP=${KEEP:-}
[ -n "$KEEP" ] || trap 'rm -rf "$S"' EXIT
echo "info scratch folder: $S; shell: $TSH"
P=0
F=0
pass() {
	P=$((P + 1))
	echo "PASS $1"
}
# fail <check> <what differed>: the runner's last output follows
fail() {
	F=$((F + 1))
	echo "FAIL $1: $2"
	[ -f "$S/out" ] && sed 's/^/    [runner] /' "$S/out"
}

# runner <mode> <cases folder> [<runner argument>...]: runs the runner, plain,
# with UPDATE=1 (bless), with UPDATE=1 and a source checksum the binary does
# not have (stale), or with KEEP=1 (keep); its output goes to $S/out, its exit
# status to rc.
runner() {
	r_mode=$1
	r_dir=$2
	shift 2
	r_update=
	r_sum=
	r_keep=
	case $r_mode in
	bless) r_update=1 ;;
	stale)
		r_update=1
		r_sum=0000
		;;
	keep) r_keep=1 ;;
	esac
	# TSH is a command with its arguments (bash --posix)
	# shellcheck disable=SC2086
	UPDATE=$r_update TT_CASES_TEST_SUM=$r_sum KEEP=$r_keep HOME="$S/home" TMPDIR="$S/tmp" RUNBASE="$S/runs" CASES_DIR="$r_dir" $TSH "$BASE/cases.sh" "$@" >"$S/out" 2>&1
	rc=$?
}
# has <text>: the runner's output holds a line with the text
has() {
	grep -F -- "$1" "$S/out" >/dev/null
}
last_line() {
	tail -n 1 "$S/out"
}

# mkcase <cases folder> <name>: a case that prints its store's settings
mkcase() {
	mk=$1/$2
	mkdir -p "$mk/store"
	printf 'format: 3\nowners: [owner@example.com]\ntimezone: Asia/Taipei\n' >"$mk/store/topictree.yaml"
	printf 'settings\n' >"$mk/cmd"
	printf '0\n' >"$mk/code"
}
# fresh <name>: a new cases folder holding a copy of the blessed template case
# named good
fresh() {
	rm -rf "${S:?}/$1"
	mkdir -p "$S/$1"
	cp -R "$S/template/good" "$S/$1/good"
	echo "$S/$1"
}

# The template: a passing case, its expected files taken from the normalised
# output a run kept (not from the bless mode under test); the checks below
# copy it.
mkcase "$S/template" good
runner keep "$S/template"
for f in stdout stderr; do
	for k in "$S"/runs/tt-cases.*/good/$f; do
		[ -s "$k" ] && cp "$k" "$S/template/good/$f"
	done
done
rm -rf "${S:?}"/runs/tt-cases.*
runner plain "$S/template"
if [ "$rc" != 0 ] || ! grep -F '<store>' "$S/template/good/stdout" >/dev/null 2>&1; then
	fail template "the template case does not pass, or its stdout names no <store> (exit $rc)"
	echo "selftest: $P passed, $F failed"
	exit 1
fi

# bless-writes-differing-files
d=$(fresh writes)
printf 'wrong\n' >"$d/good/stdout"
runner bless "$d" good
why=""
[ "$rc" = 0 ] || why="$why; exit $rc"
has "BLESSED good: stdout" || why="$why; no BLESSED line"
[ "$(last_line)" = "blessed 1 cases; review: git diff --stat tests/cases" ] || why="$why; last line: $(last_line)"
cmp -s "$d/good/stdout" "$S/template/good/stdout" || why="$why; stdout not rewritten"
grep -F '<store>' "$d/good/stdout" >/dev/null || why="$why; no <store> in the written stdout"
! grep -F "$S" "$d/good/stdout" >/dev/null || why="$why; a scratch path in the written stdout"
if [ -z "$why" ]; then
	runner plain "$d" good
	{ [ "$rc" = 0 ] && has "PASS good"; } || why="; the run without UPDATE fails (exit $rc)"
fi
if [ -z "$why" ]; then pass bless-writes-differing-files; else fail bless-writes-differing-files "${why#; }"; fi

# bless-leaves-passing-cases
d=$(fresh leaves)
cp -R "$d/good" "$d/other"
printf 'wrong\n' >"$d/other/stdout"
runner bless "$d"
why=""
[ "$rc" = 0 ] || why="$why; exit $rc"
has "PASS good" || why="$why; no PASS good"
! has "BLESSED good" || why="$why; good was blessed"
has "BLESSED other: stdout" || why="$why; other not blessed"
diff -r "$S/template/good" "$d/good" >/dev/null || why="$why; good's files changed"
if [ -z "$why" ]; then pass bless-leaves-passing-cases; else fail bless-leaves-passing-cases "${why#; }"; fi

# bless-refuses-code
d=$(fresh code)
printf '3\n' >"$d/good/code"
printf 'wrong\n' >"$d/good/stdout"
runner bless "$d" good
why=""
[ "$rc" = 1 ] || why="$why; exit $rc"
has "FAIL good: code differs (not blessed)" || why="$why; no refusal line"
[ "$(cat "$d/good/code")" = 3 ] || why="$why; code rewritten"
[ "$(cat "$d/good/stdout")" = wrong ] || why="$why; stdout rewritten"
if [ -z "$why" ]; then pass bless-refuses-code; else fail bless-refuses-code "${why#; }"; fi

# bless-refuses-stale-binary
d=$(fresh stale)
printf 'wrong\n' >"$d/good/stdout"
cp -R "$d" "$S/stale.before"
runner stale "$d" good
why=""
[ "$rc" = 1 ] || why="$why; exit $rc"
has "not built from the current source" || why="$why; no source check failure"
! has "BLESSED" || why="$why; a case was blessed"
diff -r "$S/stale.before" "$d" >/dev/null || why="$why; files were written"
if [ -z "$why" ]; then pass bless-refuses-stale-binary; else fail bless-refuses-stale-binary "${why#; }"; fi

# bless-refuses-raw-path: an after script that prints the run folder's path
# (the runner's HOME), the developer's HOME, TMPDIR or the repository's path
d=$(fresh raw)
rm -rf "$d/good"
why=""
for kind in run home tmp repo; do
	mkcase "$d" "raw-$kind"
	cp "$S/template/good/stdout" "$d/raw-$kind/stdout"
	[ -f "$S/template/good/stderr" ] && cp "$S/template/good/stderr" "$d/raw-$kind/stderr"
	case $kind in
	run) printf 'printf "%%s\\n" "$HOME"\n' >"$d/raw-$kind/after" ;;
	home) printf 'echo "seen at %s/notes"\n' "$S/home" >"$d/raw-$kind/after" ;;
	tmp) printf 'echo "seen at %s/x"\n' "$S/tmp" >"$d/raw-$kind/after" ;;
	repo) printf 'echo "seen at %s"\n' "$REPO" >"$d/raw-$kind/after" ;;
	esac
done
runner bless "$d"
[ "$rc" = 1 ] || why="$why; exit $rc"
for pair in "run:the run folder" "home:HOME" "tmp:TMPDIR" "repo:the repository"; do
	kind=${pair%%:*}
	label=${pair#*:}
	has "FAIL raw-$kind: after.out holds a real path ($label; not blessed)" || why="$why; raw-$kind not refused for $label"
	[ ! -e "$d/raw-$kind/after.out" ] || why="$why; raw-$kind's after.out written"
done
! has "BLESSED" || why="$why; a case was blessed"
if [ -z "$why" ]; then pass bless-refuses-raw-path; else fail bless-refuses-raw-path "${why#; }"; fi

# bless-reruns-and-restores: an after script whose output changes on every run
d=$(fresh rerun)
cp -R "$d/good" "$d/flaky-new"
printf 'echo "process $$"\n' >"$d/good/after"
printf 'old\n' >"$d/good/after.out"
printf 'echo "process $$"\n' >"$d/flaky-new/after"
runner bless "$d"
why=""
[ "$rc" = 1 ] || why="$why; exit $rc"
has "FAIL good: not blessed: its output differs from run to run" || why="$why; good not reported"
has "FAIL flaky-new: not blessed: its output differs from run to run" || why="$why; flaky-new not reported"
[ "$(cat "$d/good/after.out")" = old ] || why="$why; good's after.out not put back"
[ ! -e "$d/flaky-new/after.out" ] || why="$why; flaky-new's after.out left behind"
! has "BLESSED" || why="$why; a case was blessed"
if [ -z "$why" ]; then pass bless-reruns-and-restores; else fail bless-reruns-and-restores "${why#; }"; fi

# bless-refuses-failing-after
d=$(fresh failafter)
printf 'echo out\nexit 3\n' >"$d/good/after"
printf 'wrong\n' >"$d/good/after.out"
runner bless "$d" good
why=""
[ "$rc" = 1 ] || why="$why; exit $rc"
has "FAIL good: its after script exited 3 (not blessed)" || why="$why; no refusal line"
[ "$(cat "$d/good/after.out")" = wrong ] || why="$why; after.out rewritten"
if [ -z "$why" ]; then pass bless-refuses-failing-after; else fail bless-refuses-failing-after "${why#; }"; fi

# after-failure-fails-the-case: in a normal run, its output right
d=$(fresh afterfail)
printf 'echo ok\nexit 1\n' >"$d/good/after"
printf 'ok\n' >"$d/good/after.out"
runner plain "$d" good
why=""
[ "$rc" = 1 ] || why="$why; exit $rc"
has "FAIL good: its after script exited 1" || why="$why; no failure line"
! has "PASS good" || why="$why; the case passed"
if [ -z "$why" ]; then pass after-failure-fails-the-case; else fail after-failure-fails-the-case "${why#; }"; fi

# bless-empty-file-convention: an expected file that exists is written empty;
# a missing one stays missing when the actual is empty
d=$(fresh empty)
printf ':\n' >"$d/good/after"
printf 'stale\n' >"$d/good/after.out"
cp -R "$d/good" "$d/nofile"
rm -f "$d/nofile/after.out"
printf 'wrong\n' >"$d/nofile/stdout"
runner bless "$d"
why=""
[ "$rc" = 0 ] || why="$why; exit $rc"
has "BLESSED good: after.out" || why="$why; good not blessed"
{ [ -f "$d/good/after.out" ] && [ ! -s "$d/good/after.out" ]; } || why="$why; good's after.out not written empty"
has "BLESSED nofile: stdout" || why="$why; nofile not blessed"
[ ! -e "$d/nofile/after.out" ] || why="$why; nofile's after.out made"
if [ -f "$S/template/good/stderr" ]; then
	cmp -s "$S/template/good/stderr" "$d/nofile/stderr" || why="$why; nofile's stderr changed"
else
	[ ! -e "$d/nofile/stderr" ] || why="$why; nofile's stderr made"
fi
if [ -z "$why" ]; then pass bless-empty-file-convention; else fail bless-empty-file-convention "${why#; }"; fi

# bless-named-cases-only
d=$(fresh named)
printf 'wrong\n' >"$d/good/stdout"
cp -R "$d/good" "$d/unnamed"
runner bless "$d" good
why=""
[ "$rc" = 0 ] || why="$why; exit $rc"
has "BLESSED good: stdout" || why="$why; good not blessed"
[ "$(cat "$d/unnamed/stdout")" = wrong ] || why="$why; unnamed was written"
! has unnamed || why="$why; unnamed was run"
if [ -z "$why" ]; then pass bless-named-cases-only; else fail bless-named-cases-only "${why#; }"; fi

# bless-under-j: -j 2 blesses the same files as a serial run, and the parent
# sums the runners' counts
d=$(fresh jobs)
printf 'wrong\n' >"$d/good/stdout"
cp -R "$d/good" "$d/second"
cp -R "$d/good" "$d/third"
printf 'echo third\n' >"$d/third/after"
cp -R "$d" "$S/serial"
runner bless "$S/serial"
serial_rc=$rc
runner bless "$d" -j 2
why=""
[ "$serial_rc" = 0 ] || why="$why; the serial run exited $serial_rc"
[ "$rc" = 0 ] || why="$why; exit $rc"
[ "$(last_line)" = "blessed 3 cases; review: git diff --stat tests/cases" ] || why="$why; last line: $(last_line)"
[ "$(grep -c '^blessed ' "$S/out")" = 1 ] || why="$why; more than one blessed line"
has "cases: 1 passed, 0 failed" || why="$why; counts wrong"
diff -r "$S/serial" "$d" >/dev/null || why="$why; files differ from the serial run's"
[ "$(cat "$d/third/after.out" 2>/dev/null)" = third ] || why="$why; third's after.out not written"
if [ -z "$why" ]; then pass bless-under-j; else fail bless-under-j "${why#; }"; fi

# bless-exit-1-on-early-failure: a failing before script
d=$(fresh early)
printf 'wrong\n' >"$d/good/stdout"
cp -R "$S/template/good" "$d/early"
printf 'exit 1\n' >"$d/early/before"
runner bless "$d"
why=""
[ "$rc" = 1 ] || why="$why; exit $rc"
has "FAIL early: its before script failed" || why="$why; no failure line"
has "BLESSED good: stdout" || why="$why; good not blessed"
[ "$(last_line)" = "blessed 1 cases; review: git diff --stat tests/cases" ] || why="$why; last line: $(last_line)"
if [ -z "$why" ]; then pass bless-exit-1-on-early-failure; else fail bless-exit-1-on-early-failure "${why#; }"; fi

rm -f "$S/out"
echo "selftest: $P passed, $F failed"
[ "$F" = 0 ]
