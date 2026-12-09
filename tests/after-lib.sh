# Helpers for a case's after script (tests/cases.sh runs it with the
# copy's path and the bare repository's path). A case's after script starts with
#   . "$(dirname "$0")/../../after-lib.sh"

# newrec <store folder>: the record files the store folder's last commit added, in path order.
newrec() {
	git -C "$1" show --format= --name-only HEAD -- records | sort | while IFS= read -r p; do
		[ -n "$p" ] && cat "$1/$p"
	done
}

# msg <store folder>: the message of the store folder's last commit, without the blank lines
# git prints after it.
msg() {
	git -C "$1" log -1 --format=%B | awk 'NF { for (i = 0; i < b; i++) print ""; b = 0; print; next } { b++ }'
}

# pushed <store folder> <bare>: whether the remote's branch dev is at the store folder's last commit.
pushed() {
	if [ "$(git -C "$1" rev-parse HEAD)" = "$(git -C "$2" rev-parse dev)" ]; then
		echo "the remote holds the commit"
	else
		echo "the remote does NOT hold the commit"
	fi
}

# commits <store folder>: how many commits the store folder holds beyond the seed.
commits() {
	echo "commits since the seed: $(($(git -C "$1" rev-list --count HEAD) - 1))"
}

# untouched <store folder> <bare>: what a refused write leaves: no commit, nothing in
# the store folder that git does not hold, the remote where it was.
untouched() {
	commits "$1"
	if [ -z "$(git -C "$1" status --porcelain)" ]; then
		echo "the store folder holds nothing new"
	else
		echo "the store folder holds something new:"
		git -C "$1" status --porcelain
	fi
	pushed "$1" "$2"
}

# written <store folder>: the usual three for a write: the record, the message, the remote.
written() {
	newrec "$1"
	echo "--- the commit's message"
	msg "$1"
	echo "--- the remote"
	pushed "$1" "$2"
}

# tt <store folder> <arguments>: topictree run on a copy, for what a case does besides
# its command (a proposal made before it, the status after it). The clock is
# the cases' usual instant; TT_ENV, set on a line before, holds other
# variables for the call ("TT_TEST_NOW=... TOPICTREE_JOB=...").
tt() {
	tt_copy=$1
	shift
	# shellcheck disable=SC2086
	env TT_TEST_NOW=2026-11-16T01:30:00Z ${TT_ENV:-} TT_STORE_DIR="$tt_copy" \
		sh "$(dirname "$0")/../../bin/topictree" "$@"
}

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

# waiting <store folder>: how many proposals wait in the store folder.
waiting() {
	echo "proposals waiting: $(find "$1/.git/topictree/proposals" -type f 2>/dev/null | wc -l | tr -d ' ')"
}

# hand_commit <who> <folder> [<variable>]: a plain git commit of what is staged
# there, by an agent (inside an agent's shell), by the store's owner or by a
# script with an identity of its own; with a variable, the shell carries it as
# an agent's shell does. Prints what the hook said and git's exit status.
hand_commit() {
	case $1 in
	agent) hc_name=Agent hc_mail=agent@example.invalid hc_var=${3:-CLAUDECODE} ;;
	owner) hc_name=Owner hc_mail=owner@example.com hc_var=${3:-} ;;
	*) hc_name=Script hc_mail=report-job@example.invalid hc_var=${3:-} ;;
	esac
	if [ -n "$hc_var" ]; then
		env "$hc_var=1" git -C "$2" -c user.name="$hc_name" -c user.email="$hc_mail" commit -q -m 'a hand change' 2>&1
	else
		git -C "$2" -c user.name="$hc_name" -c user.email="$hc_mail" commit -q -m 'a hand change' 2>&1
	fi
	echo "exit $?"
}
