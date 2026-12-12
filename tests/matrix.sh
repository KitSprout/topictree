#!/bin/sh
# The full test matrix in docker, on any machine with docker: the unit tests,
# and tests/test.sh, tests/cases.sh and the case runner's self-checks
# (tests/cases-selftest.sh) under each Linux shell the project supports.
#   unit        go vet (also for Windows) and go test -race, in the Go image
#   dash        the Go image's /bin/sh (Debian's dash)
#   bash        the Go image; the launcher and installer run with bash (TSH),
#               the harness with dash
#   bash-posix  the same with bash --posix
#   busybox     Alpine's /bin/sh (busybox ash), from tests/busybox.Dockerfile
# Run from anywhere:
#   sh tests/matrix.sh [-j <n>] [-o <log folder>] [<entry>...]   (default: all)
# The run tests the working tree as a commit would hold it: tracked files as
# they are now, and untracked files unless ignored. They are copied into a
# folder with a repository of its own (a worktree's .git file names a path
# the containers cannot see), beside the logs. The binaries are built there
# in the Go image of the version CI uses (GO_IMAGE overrides it). Every entry
# runs in containers of its own, all at once; -j is the case runners per shell
# (default: the CPUs docker has, shared out among the shells). The logs,
# summary.txt and the run folder of a failed suite
# (<entry>-<test|cases|selftest>-run.tar) go to
# the log folder (default bin/matrix/<time>-<pid>/). Exits 0 only when every suite
# passed. The busybox image is built once per version of its Dockerfile;
# docker rmi topictree-tests-busybox:<tag> makes the next run build it anew.
set -u
BASE=$(cd "$(dirname "$0")" && pwd)
ROOT=$(cd "$BASE/.." && pwd)
usage() {
	echo "usage: sh tests/matrix.sh [-j <n>] [-o <log folder>] [unit|dash|bash|bash-posix|busybox...]" >&2
	exit 2
}
J=
LOGS=
while [ $# -gt 0 ]; do
	case $1 in
	-j) [ $# -ge 2 ] || usage; J=$2; shift 2 ;;
	-o) [ $# -ge 2 ] || usage; LOGS=$2; shift 2 ;;
	-*) usage ;;
	*) break ;;
	esac
done
[ $# -gt 0 ] || set -- unit dash bash bash-posix busybox
entries=
shells=0
for s in "$@"; do
	case $s in unit | dash | bash | bash-posix | busybox) ;; *) usage ;; esac
	case " $entries " in *" $s "*) continue ;; esac
	entries="$entries $s"
	[ "$s" = unit ] || shells=$((shells + 1))
done
# shellcheck disable=SC2086 # entry names hold no spaces
set -- $entries
command -v docker >/dev/null 2>&1 || {
	echo "matrix: docker is not installed" >&2
	exit 1
}
if ! ncpu=$(docker info --format '{{.NCPU}}' 2>&1); then
	echo "matrix: docker cannot be used: $ncpu" >&2
	exit 1
fi
if [ -z "$J" ]; then
	# The shells' case runners share docker's CPUs.
	case $ncpu in '' | *[!0-9]*) ncpu=4 ;; esac
	n=$shells
	[ "$n" -ge 1 ] || n=1
	J=$((ncpu / n))
	[ "$J" -ge 1 ] || J=1
fi
case $J in '' | *[!0-9]* | 0*) usage ;; esac
if [ -z "${GO_IMAGE:-}" ]; then
	v=$(sed -n "s/^ *go-version: *'\([0-9.]*\)'.*/\1/p" "$ROOT/.github/workflows/ci.yml" | head -n 1)
	[ -n "$v" ] || {
		echo "matrix: no go-version in .github/workflows/ci.yml; set GO_IMAGE" >&2
		exit 1
	}
	GO_IMAGE=golang:$v
fi
[ -n "$LOGS" ] || LOGS="$ROOT/bin/matrix/$(date -u +%Y%m%d-%H%M%S)-$$"
mkdir -p "$LOGS" || exit 1
LOGS=$(cd "$LOGS" && pwd -P)
SUMMARY="$LOGS/summary.txt"
: >"$SUMMARY"
say() { echo "$*" | tee -a "$SUMMARY"; }

# The snapshot sits beside the logs (a folder docker shares wherever the
# repository is shared, unlike some machines' temporary folder). Every
# container of this run carries a label, so an interrupted run removes them
# before the snapshot they mount.
SNAP="$LOGS/snapshot"
LABEL=topictree-matrix=$$
cleanup() {
	ids=$(docker ps -aq --filter "label=$LABEL" 2>/dev/null)
	# shellcheck disable=SC2086 # container ids
	[ -z "$ids" ] || docker rm -f $ids >/dev/null 2>&1
	rm -rf "$SNAP"
}
trap cleanup EXIT
trap 'exit 130' INT TERM HUP
mkdir "$SNAP" || exit 1

# The working tree's files as a commit would hold them, written through a
# temporary index (the repository's own index and refs stay as they are) and
# checked out from that tree into the snapshot.
idx="$SNAP/.index"
real=$(git -C "$ROOT" rev-parse --path-format=absolute --git-path index) || exit 1
[ -f "$real" ] && cp "$real" "$idx"
tree=$(cd "$ROOT" && GIT_INDEX_FILE="$idx" git add -A . && GIT_INDEX_FILE="$idx" git write-tree) || {
	echo "matrix: cannot read the working tree" >&2
	exit 1
}
rm -f "$idx"
mkdir "$SNAP/repo" &&
	GIT_INDEX_FILE="$idx" git -C "$ROOT" --work-tree="$SNAP/repo" read-tree "$tree" &&
	GIT_INDEX_FILE="$idx" git -C "$ROOT" --work-tree="$SNAP/repo" checkout-index -a &&
	rm -f "$idx" || {
	echo "matrix: cannot copy the working tree" >&2
	exit 1
}
(
	cd "$SNAP/repo" &&
		GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 &&
		export GIT_CONFIG_GLOBAL GIT_CONFIG_NOSYSTEM &&
		git init -q &&
		git add -A &&
		git -c user.name=matrix -c user.email=matrix@example.invalid -c commit.gpgsign=false \
			commit -q --no-verify -m "matrix snapshot of $(git -C "$ROOT" rev-parse --short HEAD)"
) || {
	echo "matrix: cannot make the snapshot's repository" >&2
	exit 1
}
say "matrix: tree $tree (HEAD $(git -C "$ROOT" rev-parse --short HEAD)), image $GO_IMAGE, -j $J, entries: $*"
say "matrix: logs in $LOGS"

start=$(date +%s)
elapsed() { echo "$(($(date +%s) - $1))s"; }

# The binaries, built once in the Go image (all five: test.sh checks each);
# the unit tests alone need none.
if [ "$shells" -gt 0 ]; then
	mkdir "$SNAP/repo/bin"
	t=$(date +%s)
	if docker run --rm --label "$LABEL" -e GOTOOLCHAIN=local -v "$SNAP/repo/go:/src:ro" "$GO_IMAGE" sh /src/build.sh --tar 2>"$LOGS/build.log" |
		tar -xf - -C "$SNAP/repo/bin" && [ -n "$(ls "$SNAP/repo/bin")" ]; then
		say "ok   build ($(elapsed "$t"))"
	else
		say "FAIL build ($(elapsed "$t")): see build.log"
		exit 1
	fi
fi

BUSYBOX_IMAGE=
case " $* " in *" busybox "*)
	# Tagged by the Dockerfile's checksum: a changed Dockerfile builds a new image.
	if command -v sha256sum >/dev/null 2>&1; then
		sum=$(sha256sum <"$BASE/busybox.Dockerfile" | cut -c1-12)
	else
		sum=$(shasum -a 256 <"$BASE/busybox.Dockerfile" | cut -c1-12)
	fi
	BUSYBOX_IMAGE=topictree-tests-busybox:$sum
	if ! docker image inspect "$BUSYBOX_IMAGE" >/dev/null 2>&1; then
		docker build -q -t "$BUSYBOX_IMAGE" - <"$BASE/busybox.Dockerfile" >"$LOGS/busybox-image.log" 2>&1 || {
			say "FAIL busybox image: see busybox-image.log"
			exit 1
		}
	fi
	;;
esac

# The suites run as the user who owns the files, as CI runs (git refuses a
# repository another user owns, and root passes permission checks the tests
# expect to fail). That user needs an entry in /etc/passwd (ssh-keygen looks
# it up): each image's own file with one line added, mounted over it. Made
# before the suites start, one file per image.
passwd_for() { # <image>: prints the path of its passwd file
	echo "$SNAP/passwd-$(echo "$1" | tr -c 'A-Za-z0-9.\n' '-')"
}
make_passwd() { # <image>
	f=$(passwd_for "$1")
	[ -f "$f" ] && return 0
	docker run --rm --label "$LABEL" "$1" cat /etc/passwd >"$f" || return 1
	grep -q "^[^:]*:[^:]*:$(id -u):" "$f" ||
		echo "matrix:x:$(id -u):$(id -g):matrix:/tmp:/bin/sh" >>"$f"
}
make_passwd "$GO_IMAGE" || {
	say "FAIL cannot read /etc/passwd of $GO_IMAGE"
	exit 1
}
if [ -n "$BUSYBOX_IMAGE" ]; then
	make_passwd "$BUSYBOX_IMAGE" || {
		say "FAIL cannot read /etc/passwd of $BUSYBOX_IMAGE"
		exit 1
	}
fi
run_as_user() { # <image> <log name> <TSH> <command line for sh -c>
	docker run --rm --init --label "$LABEL" --user "$(id -u):$(id -g)" -e HOME=/tmp -e GOTOOLCHAIN=local \
		-v "$(passwd_for "$1"):/etc/passwd:ro" -v "$SNAP/repo:/repo:ro" -v "$LOGS:/logs" \
		-e "TSH=$3" -e "NAME=$2" "$1" sh -c "$4" >"$LOGS/$2.log" 2>&1
}

# One suite in a container of its own; its log, then one summary line. A
# failed suite's run folder is kept in the log folder as <name>-run.tar (for
# the self-checks, their scratch folder, kept under it).
suite() { # <shell> <test|cases|selftest>
	case $1 in
	dash) img=$GO_IMAGE tsh=sh ;;
	bash) img=$GO_IMAGE tsh=bash ;;
	bash-posix) img=$GO_IMAGE tsh="bash --posix" ;;
	busybox) img=$BUSYBOX_IMAGE tsh=sh ;;
	esac
	case $2 in
	cases) cmd="sh /repo/tests/cases.sh -j $J" ;;
	selftest) cmd="TMPDIR=/tmp/run KEEP=1 sh /repo/tests/cases-selftest.sh" ;;
	*) cmd="sh /repo/tests/test.sh" ;;
	esac
	name=$1-$2
	t=$(date +%s)
	run_as_user "$img" "$name" "$tsh" \
		"mkdir /tmp/run && RUNBASE=/tmp/run $cmd; rc=\$?; [ \$rc = 0 ] || tar -C /tmp -cf \"/logs/\$NAME-run.tar\" run 2>/dev/null; exit \$rc"
	rc=$?
	result=$(grep -E '^(RESULT: |cases: |selftest: )[0-9]* passed' "$LOGS/$name.log" | tail -n 1)
	if [ "$rc" = 0 ]; then
		say "ok   $name ($(elapsed "$t")): ${result:-no result line}"
	else
		say "FAIL $name ($(elapsed "$t")), exit $rc: ${result:-no result line}; see $name.log"
	fi
	return "$rc"
}

unit() {
	t=$(date +%s)
	run_as_user "$GO_IMAGE" unit sh 'cd /repo/go && go vet ./... && GOOS=windows go vet ./... && go test -race -timeout 30m ./...'
	rc=$?
	if [ "$rc" = 0 ]; then
		say "ok   unit ($(elapsed "$t"))"
	else
		say "FAIL unit ($(elapsed "$t")), exit $rc; see unit.log"
	fi
	return "$rc"
}

pids=
for s in "$@"; do
	if [ "$s" = unit ]; then
		unit &
		pids="$pids $!"
		continue
	fi
	suite "$s" test &
	pids="$pids $!"
	suite "$s" cases &
	pids="$pids $!"
	suite "$s" selftest &
	pids="$pids $!"
done
failed=0
for p in $pids; do
	wait "$p" || failed=$((failed + 1))
done
if [ "$failed" = 0 ]; then
	say "matrix: every suite passed ($(elapsed "$start"))"
else
	say "matrix: $failed suite(s) failed ($(elapsed "$start"))"
	exit 1
fi
