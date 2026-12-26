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
unset UPDATE CASES_DIR RUNBASE TT_CASES_RUNNER TT_CASES_REAL TT_CASES_TEST_SUM TT_CASES_TEST_BIN TT_CASES_SELFTEST SCENARIO_NO_SKIP
BASE=$(cd "$(dirname "$0")" && pwd)
REPO=$(cd "$BASE/.." && pwd -P)
TSH=${TSH:-sh}
export TSH
# The source checksum, computed once: every runner call below is handed it
# rather than computing it again (the stale-binary checks hand a wrong one).
SUM=$(sh "$REPO/go/build.sh" --sum 2>/dev/null)
if [ -z "$SUM" ]; then
	echo "FAIL template: go/build.sh --sum printed no checksum"
	echo "selftest: 0 passed, 1 failed"
	exit 1
fi
S=$(mktemp -d "${TMPDIR:-/tmp}/tt-selftest.XXXXXX") || exit 1
S=$(cd "$S" && pwd -P) || exit 1
# The runner under test sees a HOME, a TMPDIR and a run folder of their own,
# none inside another, so a check can tell which real path a refusal names.
mkdir -p "$S/home" "$S/tmp" "$S/runs"
KEEP=${KEEP:-}
if [ -z "$KEEP" ]; then
	# an interrupt exits non-zero, and the exit runs the clean-up
	trap 'rm -rf "$S"' EXIT
	trap 'exit 130' INT
	trap 'exit 143' TERM
fi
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
# not have (stale), with KEEP=1 (keep), with SCENARIO_NO_SKIP=1 (noskip), with
# UPDATE set to another value (update=<value>), or with another folder standing
# in for bin/ (bin=<folder>, and blessbin=<folder> with UPDATE=1); its output
# goes to $S/out, its exit status to rc.
runner() {
	r_mode=$1
	r_dir=$2
	shift 2
	r_update=
	r_sum=$SUM
	r_keep=
	r_noskip=
	r_bin=
	case $r_mode in
	bless) r_update=1 ;;
	stale)
		r_update=1
		r_sum=0000
		;;
	keep) r_keep=1 ;;
	noskip) r_noskip=1 ;;
	update=*) r_update=${r_mode#update=} ;;
	bin=*) r_bin=${r_mode#bin=} ;;
	blessbin=*)
		r_update=1
		r_bin=${r_mode#blessbin=}
		;;
	esac
	# TSH is a command with its arguments (bash --posix)
	# shellcheck disable=SC2086
	TT_CASES_SELFTEST=1 UPDATE=$r_update TT_CASES_TEST_SUM=$r_sum TT_CASES_TEST_BIN=$r_bin SCENARIO_NO_SKIP=$r_noskip KEEP=$r_keep HOME="$S/home" TMPDIR="$S/tmp" RUNBASE="$S/runs" CASES_DIR="$r_dir" $TSH "$BASE/cases.sh" "$@" >"$S/out" 2>&1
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
# (the runner's HOME), the developer's HOME, TMPDIR or the repository's path,
# and HOME in a file:/// address (a path right after a /)
d=$(fresh raw)
rm -rf "$d/good"
why=""
for kind in run home tmp repo url; do
	mkcase "$d" "raw-$kind"
	cp "$S/template/good/stdout" "$d/raw-$kind/stdout"
	[ -f "$S/template/good/stderr" ] && cp "$S/template/good/stderr" "$d/raw-$kind/stderr"
	case $kind in
	run) printf 'printf "%%s\\n" "$HOME"\n' >"$d/raw-$kind/after" ;;
	home) printf 'echo "seen at %s/notes"\n' "$S/home" >"$d/raw-$kind/after" ;;
	tmp) printf 'echo "seen at %s/x"\n' "$S/tmp" >"$d/raw-$kind/after" ;;
	repo) printf 'echo "seen at %s"\n' "$REPO" >"$d/raw-$kind/after" ;;
	url) printf 'echo "seen at file://%s/x"\n' "$S/home" >"$d/raw-$kind/after" ;;
	esac
done
runner bless "$d"
[ "$rc" = 1 ] || why="$why; exit $rc"
for pair in "run:the run folder" "home:HOME" "tmp:TMPDIR" "repo:the repository" "url:HOME"; do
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

# update-other-values-run-normally: only UPDATE=1 blesses; another value is a
# normal run, with no error
d=$(fresh otherupdate)
printf 'wrong\n' >"$d/good/stdout"
why=""
for v in 0 yes 2; do
	runner "update=$v" "$d" good
	[ "$rc" = 1 ] || why="$why; UPDATE=$v: exit $rc"
	has "FAIL good: differs in stdout" || why="$why; UPDATE=$v: no failure line"
	! has "usage" || why="$why; UPDATE=$v: a usage line"
	! has "blessed" || why="$why; UPDATE=$v: a blessed line"
	[ "$(cat "$d/good/stdout")" = wrong ] || why="$why; UPDATE=$v: stdout rewritten"
done
if [ -z "$why" ]; then pass update-other-values-run-normally; else fail update-other-values-run-normally "${why#; }"; fi

# The scenario cases: a case folder holding a scenario file.
# mkscen <cases folder> <name> [<expected id>...]: a scenario case whose script
# is read from stdin and whose scenario.out expects PASS <id> for each id
mkscen() {
	ms=$1/$2
	shift 2
	mkdir -p "$ms"
	cat >"$ms/scenario"
	: >"$ms/scenario.out"
	for id in "$@"; do
		printf 'PASS %s\n' "$id" >>"$ms/scenario.out"
	done
}
# kept <name>: the run folder a keep run left for the case
kept() {
	for k in "$S"/runs/tt-cases.*/"$1"; do
		[ -d "$k" ] && echo "$k"
	done
}

# scenario-pass: the library's machine state, its seed, the launcher through t,
# and a passing transcript; the passed case's folder is removed
d="$S/scen-pass"
rm -rf "$d"
mkscen "$d" pass Pa Pb Pc <<'EOF'
scenario_seed
echo "== P0 a heading"
t A version
[ "$RC" = 0 ] && has "topictree $VER" && ok "Pa the launcher runs the binary ($VER)" || no "Pa"
onremote topictree.yaml main && onremote README.md dev && ok "Pb the seed is on main and dev" || no "Pb"
[ "$(git config --global user.name)" = hand ] && [ "$HOME" = "$W/home" ] && [ -d "$BIN" ] && [ -n "$TOK" ] && ok "Pc the machine state" || no "Pc"
EOF
rm -rf "${S:?}"/runs/tt-cases.*
runner plain "$d"
why=""
[ "$rc" = 0 ] || why="$why; exit $rc"
has "PASS pass" || why="$why; no PASS pass"
[ -z "$(kept pass)" ] || why="$why; the passed case's folder was kept"
if [ -z "$why" ]; then pass scenario-pass; else fail scenario-pass "${why#; }"; fi

# scenario-fail-lists-missing: a scenario that stops at its third check (set -u
# meets an unset name) reports that id failed, every later id not run, and the
# side log from the last PASS on
d="$S/scen-missing"
rm -rf "$d"
mkscen "$d" stops Ma Mb Mc Md Me <<'EOF'
ok "Ma first"
echo "noise before the second check"
ok "Mb second"
echo "evidence for the third check"
no "Mc third went wrong"
echo "$no_such_name"
ok "Md fourth"
ok "Me fifth"
EOF
rm -rf "${S:?}"/runs/tt-cases.*
runner plain "$d"
why=""
[ "$rc" = 1 ] || why="$why; exit $rc"
has "FAIL stops: " || why="$why; no FAIL stops"
has "the scenario exited" || why="$why; the exit status not named"
has "line 3: expected PASS Mc, got FAIL Mc" || why="$why; no first differing line"
has "failed: Mc" || why="$why; Mc not named failed"
has "not run: Md Me" || why="$why; Md Me not named as not run"
has "ok Mb second" || why="$why; the side log does not start at the last PASS"
has "evidence for the third check" || why="$why; the side log's evidence missing"
has "no Mc third went wrong" || why="$why; the failed check's label missing"
! has "noise before the second check" || why="$why; the side log starts before the last PASS"
k=$(kept stops)
{ [ -n "$k" ] && has "run folder: $k"; } || why="$why; the kept run folder not named"
if [ -z "$why" ]; then pass scenario-fail-lists-missing; else fail scenario-fail-lists-missing "${why#; }"; fi

# scenario-extra-or-reordered-id-fails
d="$S/scen-extra"
rm -rf "$d"
mkscen "$d" extra Xa Xb <<'EOF'
ok "Xa one"
ok "Xb two"
ok "Xc three"
EOF
mkscen "$d" reordered Xa Xb <<'EOF'
ok "Xb two"
ok "Xa one"
EOF
mkscen "$d" twice Xa Xb <<'EOF'
ok "Xa one"
ok "Xa one"
ok "Xb two"
EOF
runner plain "$d"
why=""
[ "$rc" = 1 ] || why="$why; exit $rc"
has "FAIL extra: " || why="$why; extra passed"
has "line 3: expected nothing, got PASS Xc" || why="$why; extra's first differing line"
has "unexpected: Xc" || why="$why; Xc not named unexpected"
has "FAIL reordered: " || why="$why; reordered passed"
has "line 1: expected PASS Xa, got PASS Xb" || why="$why; reordered's first differing line"
has "FAIL twice: " || why="$why; twice passed"
has "unexpected: Xa" || why="$why; the second Xa not named unexpected"
if [ -z "$why" ]; then pass scenario-extra-or-reordered-id-fails; else fail scenario-extra-or-reordered-id-fails "${why#; }"; fi

# scenario-stdout-noise-goes-to-side-log: what the script prints, on standard
# output or error, and the full labels reach the side log, not the transcript
d="$S/scen-noise"
rm -rf "$d"
mkscen "$d" noise Na <<'EOF'
echo "noise on standard output"
echo "noise on standard error" >&2
OUT="shown text"
RC=0
show X
ok "Na the check, with its words"
EOF
rm -rf "${S:?}"/runs/tt-cases.*
runner keep "$d"
why=""
[ "$rc" = 0 ] || why="$why; exit $rc"
k=$(kept noise)
if [ -z "$k" ]; then
	why="$why; no kept run folder"
else
	[ "$(cat "$k/transcript")" = "PASS Na" ] || why="$why; transcript: $(cat "$k/transcript")"
	grep -F -x "noise on standard output" "$k/side.log" >/dev/null || why="$why; stdout not in the side log"
	grep -F -x "noise on standard error" "$k/side.log" >/dev/null || why="$why; stderr not in the side log"
	grep -F -x "    [X rc=0] shown text" "$k/side.log" >/dev/null || why="$why; show not in the side log"
	grep -F -x "ok Na the check, with its words" "$k/side.log" >/dev/null || why="$why; the full label not in the side log"
fi
if [ -z "$why" ]; then pass scenario-stdout-noise-goes-to-side-log; else fail scenario-stdout-noise-goes-to-side-log "${why#; }"; fi

# the skips: a scenario that skips Kb
skipcase() {
	mkscen "$1" "$2" Ka Kb Kc <<'EOF'
ok "Ka one"
skip Kb "no such tool here"
ok "Kc three"
EOF
}

# scenario-skip-listed-matches-pass
d="$S/scen-skip"
rm -rf "$d"
skipcase "$d" listed
printf 'Kb\n' >"$d/listed/skips"
runner plain "$d"
why=""
[ "$rc" = 0 ] || why="$why; exit $rc"
has "PASS listed" || why="$why; no PASS listed"
if [ -z "$why" ]; then pass scenario-skip-listed-matches-pass; else fail scenario-skip-listed-matches-pass "${why#; }"; fi

# scenario-skip-unlisted-fails: no skips file, or one that names another id
d="$S/scen-unlisted"
rm -rf "$d"
skipcase "$d" unlisted
skipcase "$d" other
printf 'Ka\n' >"$d/other/skips"
runner plain "$d"
why=""
[ "$rc" = 1 ] || why="$why; exit $rc"
has "FAIL unlisted: " || why="$why; unlisted passed"
has "FAIL other: " || why="$why; other passed"
[ "$(grep -c 'skipped, not allowed: Kb' "$S/out")" = 2 ] || why="$why; Kb not named a skip not allowed in both"
if [ -z "$why" ]; then pass scenario-skip-unlisted-fails; else fail scenario-skip-unlisted-fails "${why#; }"; fi

# scenario-no-skip: with SCENARIO_NO_SKIP=1 a listed skip fails too
d="$S/scen-noskip"
rm -rf "$d"
skipcase "$d" listed
printf 'Kb\n' >"$d/listed/skips"
runner noskip "$d"
why=""
[ "$rc" = 1 ] || why="$why; exit $rc"
has "FAIL listed: " || why="$why; listed passed"
has "skipped, not allowed: Kb" || why="$why; Kb not named"
if [ -z "$why" ]; then pass scenario-no-skip; else fail scenario-no-skip "${why#; }"; fi

# scenario-isolation: the scenario's machine state is its own; a scenario that
# writes into the runner's config folder, HOME or Claude Code folder fails; two
# scenarios that set git's global config each see only their own
d="$S/scen-iso"
rm -rf "$d"
mkscen "$d" iso-claude Ia <<'EOF'
mkdir -p "${W%/*}/.claude"
echo x >"${W%/*}/.claude/settings.json"
ok "Ia wrote"
EOF
mkscen "$d" iso-config Ia <<'EOF'
mkdir -p "${W%/*}/.config/topictree"
echo "store: /x" >"${W%/*}/.config/topictree/config"
ok "Ia wrote"
EOF
mkscen "$d" iso-env Ia Ib <<'EOF'
[ -z "${XDG_CONFIG_HOME+set}" ] && [ "$HOME" = "$W/home" ] && [ "$CLAUDE_CONFIG_DIR" = "$W/no-claude" ] && [ "$APPDATA" = "$W/appdata" ] &&
	[ "$TT_TEST_LINK_DIR" = "$W/links" ] && [ "$GIT_CONFIG_NOSYSTEM" = 1 ] && ok "Ia the machine state lies in the run folder" || no "Ia"
scenario_seed
t A init --host aa --remote "$W/remote.git" --branch dev
[ "$RC" = 0 ] && ok "Ib a copy set up in the scenario" || no "Ib ($RC)"
EOF
mkscen "$d" iso-git-a Ga <<'EOF'
git config --global user.name alpha
[ "$(git config --global user.name)" = alpha ] && ok "Ga its own name" || no "Ga"
EOF
mkscen "$d" iso-git-b Gb Gc <<'EOF'
[ "$(git config --global user.name)" = hand ] && ok "Gb the library's name, not another scenario's" || no "Gb"
git config --global user.name beta
[ "$(git config --global user.name)" = beta ] && ok "Gc its own name" || no "Gc"
EOF
mkscen "$d" iso-home Ia <<'EOF'
echo x >"${W%/*}/home/stray"
ok "Ia wrote"
EOF
runner plain "$d"
why=""
[ "$rc" = 1 ] || why="$why; exit $rc"
for pair in "claude:/.claude/settings.json" "config:/.config/topictree/config" "home:/home/stray"; do
	n=iso-${pair%%:*}
	p=${pair#*:}
	grep "^FAIL $n: the scenario wrote outside its run folder (or a process an earlier case left running): .*$p\$" "$S/out" >/dev/null ||
		grep "^FAIL $n: the scenario wrote outside its run folder (or a process an earlier case left running): .*$p;" "$S/out" >/dev/null || why="$why; $n not failed naming $p"
done
for n in iso-env iso-git-a iso-git-b; do
	has "PASS $n" || why="$why; $n did not pass"
done
if [ -z "$why" ]; then pass scenario-isolation; else fail scenario-isolation "${why#; }"; fi

# scenario-bless-adds-never-removes: a new id is written, a SKIP as PASS; an
# expected id that did not run, a FAIL line and a skip not allowed keep the
# case failing and write nothing
d="$S/scen-bless"
rm -rf "$d"
mkscen "$d" adds Ba <<'EOF'
ok "Ba one"
ok "Bb new"
skip Bc "no such tool here"
EOF
printf 'Bc\n' >"$d/adds/skips"
mkscen "$d" drops Ba Bb <<'EOF'
ok "Ba one"
ok "Bn new"
EOF
mkscen "$d" fails Ba <<'EOF'
ok "Ba one"
no "Bb broken"
EOF
mkscen "$d" badskip Ba <<'EOF'
ok "Ba one"
skip Bb "not in skips"
EOF
cp -R "$d" "$S/scen-bless.before"
runner bless "$d"
why=""
[ "$rc" = 1 ] || why="$why; exit $rc"
has "BLESSED adds: scenario.out" || why="$why; adds not blessed"
[ "$(cat "$d/adds/scenario.out")" = "PASS Ba
PASS Bb
PASS Bc" ] || why="$why; adds' scenario.out: $(cat "$d/adds/scenario.out")"
has "FAIL drops: expected checks did not run: Bb (not blessed)" || why="$why; drops not refused"
has "FAIL fails: its transcript holds FAIL lines (not blessed)" || why="$why; fails not refused"
has "FAIL badskip: a skip not allowed: Bb (not blessed)" || why="$why; badskip not refused"
for n in drops fails badskip; do
	diff -r "$S/scen-bless.before/$n" "$d/$n" >/dev/null || why="$why; $n's files changed"
done
[ "$(last_line)" = "blessed 1 cases; review: git diff --stat tests/cases" ] || why="$why; last line: $(last_line)"
if [ -z "$why" ]; then
	runner plain "$d" adds
	{ [ "$rc" = 0 ] && has "PASS adds"; } || why="; the blessed case fails without UPDATE (exit $rc)"
fi
if [ -z "$why" ]; then pass scenario-bless-adds-never-removes; else fail scenario-bless-adds-never-removes "${why#; }"; fi

# scenario-exit-nonzero-fails: every check passed, then exit 3; not blessed
# either
d="$S/scen-exit"
rm -rf "$d"
mkscen "$d" exits Ea <<'EOF'
ok "Ea one"
exit 3
EOF
mkscen "$d" exits-new Ea <<'EOF'
ok "Ea one"
ok "Eb new"
exit 3
EOF
runner plain "$d" exits
why=""
[ "$rc" = 1 ] || why="$why; exit $rc"
has "FAIL exits: the scenario exited 3" || why="$why; no failure line"
runner bless "$d" exits-new
[ "$rc" = 1 ] || why="$why; bless: exit $rc"
has "FAIL exits-new: the scenario exited 3 (not blessed)" || why="$why; bless: no refusal line"
[ "$(cat "$d/exits-new/scenario.out")" = "PASS Ea" ] || why="$why; bless: scenario.out written"
if [ -z "$why" ]; then pass scenario-exit-nonzero-fails; else fail scenario-exit-nonzero-fails "${why#; }"; fi

# scenario-form-refusals: a scenario case that also holds a file of the other
# form, or prints no check at all, fails
d="$S/scen-form"
rm -rf "$d"
mkscen "$d" with-cmd Fa <<'EOF'
ok "Fa one"
EOF
printf 'settings\n' >"$d/with-cmd/cmd"
mkscen "$d" silent <<'EOF'
echo "no check"
EOF
runner bless "$d"
why=""
[ "$rc" = 1 ] || why="$why; exit $rc"
has "FAIL with-cmd: a scenario case may not hold a cmd file" || why="$why; with-cmd not refused"
has "FAIL silent: the scenario printed no check" || why="$why; silent not refused"
[ ! -s "$d/silent/scenario.out" ] || why="$why; silent's scenario.out written"
if [ -z "$why" ]; then pass scenario-form-refusals; else fail scenario-form-refusals "${why#; }"; fi

# scenario-syntax-error-fails: a script sh -n cannot parse fails as a syntax
# error, with the shell's message, before any of it runs, and bless writes
# nothing for it
d="$S/scen-syntax"
rm -rf "$d"
mkscen "$d" broken Sa <<'EOF2'
ok "Sa one"
if [ -n "x" ]; then
	echo "never closed"
EOF2
cp "$d/broken/scenario.out" "$S/scen-syntax.out"
runner plain "$d"
why=""
[ "$rc" = 1 ] || why="$why; exit $rc"
has "FAIL broken: syntax error: " || why="$why; no syntax error line"
grep '^    \[sh -n\] ' "$S/out" >/dev/null || why="$why; the shell's message not shown"
! has "PASS broken" || why="$why; broken passed"
runner bless "$d"
[ "$rc" = 1 ] || why="$why; bless: exit $rc"
! has "BLESSED" || why="$why; bless: blessed"
cmp -s "$S/scen-syntax.out" "$d/broken/scenario.out" || why="$why; bless: scenario.out written"
if [ -z "$why" ]; then pass scenario-syntax-error-fails; else fail scenario-syntax-error-fails "${why#; }"; fi

# scenario-must-in-substitution: a must step that fails inside x=$(...) still
# writes FAIL prelude to the transcript and the failed step to the side log
d="$S/scen-must"
rm -rf "$d"
mkscen "$d" mustsub Ua <<'EOF2'
x=$(must false)
echo "captured: [$x]"
exit 1
EOF2
rm -rf "${S:?}"/runs/tt-cases.*
runner keep "$d"
why=""
[ "$rc" = 1 ] || why="$why; exit $rc"
k=$(kept mustsub)
if [ -z "$k" ]; then
	why="$why; no kept run folder"
else
	grep -x "FAIL prelude" "$k/transcript" >/dev/null || why="$why; no FAIL prelude in the transcript"
	grep -F -x "no prelude false (exit 1)" "$k/side.log" >/dev/null || why="$why; the failed step not in the side log"
	grep -F -x "captured: []" "$k/side.log" >/dev/null || why="$why; the step's report was captured by the substitution"
fi
if [ -z "$why" ]; then pass scenario-must-in-substitution; else fail scenario-must-in-substitution "${why#; }"; fi

# names_in_checks <cases folder>: for each case folder holding a scenario,
# the literal strings its checks look for that occur in the folder's name, one
# line each: <case>: <string>. The strings are those of its has "..." and
# mhas "..." calls and the patterns of its grep calls (the quoted argument
# after grep and its options, and each -e "..."), double- or single-quoted,
# without a $. A check whose string the name holds passes on any output that
# names a path under the case's run folder.
names_in_checks() {
	for nc_s in "$1"/*/scenario; do
		[ -f "$nc_s" ] || continue
		nc_d=${nc_s%/scenario}
		awk -v name="${nc_d##*/}" '
		# qlit: the quoted string that s starts with (its first character is
		# the quote), a backslash taking the next character inside double
		# quotes; QEND is the position after the closing quote
		function qlit(s,    q, i, ch, lit) {
			q = substr(s, 1, 1)
			lit = ""
			i = 2
			while (i <= length(s)) {
				ch = substr(s, i, 1)
				if (ch == q) break
				if (q == "\"" && ch == "\\" && i < length(s)) {
					i++
					ch = substr(s, i, 1)
				}
				lit = lit ch
				i++
			}
			QEND = i + 1
			return lit
		}
		function found(lit) {
			if (lit != "" && index(lit, "$") == 0 && index(name, lit) > 0) print name ": " lit
		}
		{
			line = $0
			while (match(line, /(^|[^A-Za-z0-9_])m?has ["'"'"']/)) {
				rest = substr(line, RSTART + RLENGTH - 1)
				found(qlit(rest))
				line = substr(rest, QEND)
			}
			line = $0
			while (match(line, /(^|[^A-Za-z0-9_])grep[ \t]+/)) {
				rest = substr(line, RSTART + RLENGTH)
				pat = 0
				for (;;) {
					sub(/^[ \t]+/, "", rest)
					if (rest ~ /^-e[ \t]+["'"'"']/) {
						sub(/^-e[ \t]+/, "", rest)
						found(qlit(rest))
						rest = substr(rest, QEND)
						pat = 1
					} else if (rest ~ /^-[^ \t]/) {
						match(rest, /^-[^ \t]*/)
						rest = substr(rest, RLENGTH + 1)
					} else
						break
				}
				if (!pat && rest ~ /^["'"'"']/) {
					found(qlit(rest))
					rest = substr(rest, QEND)
				}
				line = rest
			}
		}' "$nc_s"
	done
}

# scenario-names-not-in-checks: a scratch case named with a word its has (or
# mhas) looks for is found, and one named with a word one of its grep calls
# looks for (a piped output's or a file's, after options, or after -e); a
# string holding a variable is left out; and no case of the repository's own
# cases folder (read, not run) is found
d="$S/scen-names"
rm -rf "$d"
mkscen "$d" shapes-allow Na <<'EOF2'
has "allow" && ok "Na one" || no "Na"
EOF2
mkscen "$d" kept-words Nb <<'EOF2'
! has 'words' && mhas "shapes" && has "kept$x" && ok "Nb one" || no "Nb"
EOF2
mkscen "$d" clean-name Nc <<'EOF2'
has "allow" && has "kept$x" && grep -q "clean$x" "$W/f" && ok "Nc one" || no "Nc"
EOF2
mkscen "$d" filed-under-each Nd <<'EOF2'
printf '%s\n' "$o1" | grep -q "filed" && grep -q -x -e 'under' -e "each$x" "$W/f" && ok "Nd one" || no "Nd"
EOF2
mkscen "$d" note-tally Ne <<'EOF2'
[ "$r1" = 0 ] && grep -c -F "tally" "$W/f" && printf '%s\n' "$o1" | grep -q -v 'other' && ok "Ne one" || no "Ne"
EOF2
why=""
got=$(names_in_checks "$d")
want="filed-under-each: filed
filed-under-each: under
kept-words: words
note-tally: tally
shapes-allow: allow"
[ "$got" = "$want" ] || why="$why; on the scratch cases: $(printf '%s' "$got" | tr '\n' '|')"
got=$(names_in_checks "$BASE/cases")
[ -z "$got" ] || why="$why; in tests/cases: $(printf '%s' "$got" | tr '\n' '|')"
if [ -z "$why" ]; then pass scenario-names-not-in-checks; else fail scenario-names-not-in-checks "${why#; }"; fi

# source-check-all-five: one of the five binaries in bin/ stale, or one
# missing, fails the run as a stale binary for this machine does, and a bless
# run writes nothing
mkdir -p "$S/bin5" "$S/bin4"
for b in "$REPO"/bin/topictree-*; do
	ln -s "$b" "$S/bin5/$(basename "$b")"
	ln -s "$b" "$S/bin4/$(basename "$b")"
done
rm -f "$S/bin5/topictree-linux-arm64" "$S/bin4/topictree-linux-arm64"
printf 'an older build\n' >"$S/bin5/topictree-linux-arm64"
d=$(fresh five)
runner "bin=$S/bin5" "$d" good
why=""
[ "$rc" = 1 ] || why="$why; exit $rc"
has "FAIL the binary $S/bin5/topictree-linux-arm64 is not built from the current source" || why="$why; the stale file not named"
has "PASS good" || why="$why; the cases did not run on"
runner "bin=$S/bin4" "$d" good
[ "$rc" = 1 ] || why="$why; four binaries: exit $rc"
has "FAIL $S/bin4 holds 4 of the five binaries" || why="$why; four binaries: no failure line"
printf 'wrong\n' >"$d/good/stdout"
runner "blessbin=$S/bin5" "$d" good
[ "$rc" = 1 ] || why="$why; bless: exit $rc"
! has "BLESSED" || why="$why; bless: a case was blessed"
[ "$(cat "$d/good/stdout")" = wrong ] || why="$why; bless: stdout written"
if [ -z "$why" ]; then pass source-check-all-five; else fail source-check-all-five "${why#; }"; fi

# runner-no-cases-fails: a run that finds no case, serial, under -j and as a
# bless run, fails and says where it looked
mkdir -p "$S/nocases"
why=""
for m in plain j bless; do
	case $m in
	j) runner plain "$S/nocases" -j 2 ;;
	*) runner "$m" "$S/nocases" ;;
	esac
	[ "$rc" != 0 ] || why="$why; $m: exit 0"
	has "FAIL no cases in $S/nocases" || why="$why; $m: no failure line"
done
if [ -z "$why" ]; then pass runner-no-cases-fails; else fail runner-no-cases-fails "${why#; }"; fi

# scenario-late-check-compared: a check a background job prints after the
# script's last line is compared like any other: a late FAIL fails the case, a
# late PASS that scenario.out expects passes it; a scenario stopped by must
# still has its job waited for, and its exit status stays its own
d="$S/scen-late"
rm -rf "$d"
mkscen "$d" latefail L1 <<'EOF'
( sleep 2; no "L2 late" ) &
ok "L1 one"
EOF
mkscen "$d" latepass L1 L2 <<'EOF'
( sleep 2; ok "L2 late" ) &
ok "L1 one"
EOF
mkscen "$d" muststop L1 L3 <<'EOF'
ok "L1 one"
( sleep 2; ok "L3 late" ) &
must false
EOF
rm -rf "${S:?}"/runs/tt-cases.*
runner keep "$d"
why=""
[ "$rc" = 1 ] || why="$why; exit $rc"
has "FAIL latefail: its checks differ from scenario.out" || why="$why; latefail not failed for its checks"
has "failed: L2" || why="$why; L2 not named failed"
has "PASS latepass" || why="$why; latepass did not pass"
has "FAIL muststop: the scenario exited 1" || why="$why; muststop's exit status not 1"
k=$(kept muststop)
[ -n "$k" ] && [ "$(cat "$k/transcript")" = "PASS L1
FAIL prelude
PASS L3" ] || why="$why; muststop's transcript: $(tr '\n' '|' <"$k/transcript" 2>/dev/null)"
if [ -z "$why" ]; then pass scenario-late-check-compared; else fail scenario-late-check-compared "${why#; }"; fi

# runner-ignores-test-variables: the runner's test-only variables, exported by
# hand without the self-checks' marker, change nothing: a wrong
# TT_CASES_TEST_SUM and TT_CASES_TEST_BIN are ignored, and TT_CASES_RUNNER
# without the file a -j parent writes still runs the source check
d=$(fresh testvars)
why=""
TT_CASES_TEST_SUM=0000 TT_CASES_TEST_BIN="$S/no-bin" HOME="$S/home" TMPDIR="$S/tmp" RUNBASE="$S/runs" CASES_DIR="$d" $TSH "$BASE/cases.sh" good >"$S/out" 2>&1
rc=$?
[ "$rc" = 0 ] || why="$why; test sum: exit $rc"
has "PASS the binary for this machine and the five in bin/ are built from the current source" || why="$why; test sum: the source check did not pass"
TT_CASES_RUNNER=1 HOME="$S/home" TMPDIR="$S/tmp" RUNBASE="$S/runs" CASES_DIR="$d" $TSH "$BASE/cases.sh" good >"$S/out" 2>&1
rc=$?
[ "$rc" = 0 ] || why="$why; runner: exit $rc"
has "PASS the binary for this machine and the five in bin/ are built from the current source" || why="$why; runner: no source check"
# a -j run removes its marker once its runners are done, kept folders or not
rm -rf "${S:?}"/runs/tt-cases.*
cp -R "$d/good" "$d/second"
runner keep "$d" -j 2
[ "$rc" = 0 ] || why="$why; -j: exit $rc"
for k in "$S"/runs/tt-cases.*; do
	[ -d "$k" ] || why="$why; -j: no run folder"
	[ ! -e "$k/.cases-runner" ] || why="$why; -j: the marker is left in $k"
done
if [ -z "$why" ]; then pass runner-ignores-test-variables; else fail runner-ignores-test-variables "${why#; }"; fi

rm -f "$S/out"
echo "selftest: $P passed, $F failed"
[ "$F" = 0 ]
