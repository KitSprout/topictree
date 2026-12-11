# Helpers for before and after scripts exercising command proposals.
prepare() {
	store=$1
	run=$(dirname "$store")
	tt=$(dirname "$0")/../../bin/topictree
}

run_tt() {
	TT_STORE_DIR="$store" PATH=${propose_path:-/bin:/usr/bin} TZ=UTC TT_TEST_NOW=2026-11-27T01:30:00Z /bin/sh "$tt" "$@"
}

propose() {
	code=0
	TOPICTREE_JOB=preview run_tt "$@" 2>"$run/propose.err" || code=$?
	[ "$code" -eq 1 ]
	sed -n 's/^topictree: proposed //p' "$run/propose.err" >"$run/proposal-id"
	test -s "$run/proposal-id"
	sed -n '/^store /,/^topictree confirm /{ /^topictree confirm /!{ /^topictree: confirming approves /!p; }; }' "$run/propose.err" >"$run/proposal-text"
	test -s "$run/proposal-text"
}

seed_confirmed() {
	printf '%s %s\n' "$1" "$2" >"$store/.git/topictree/confirmed-commands"
}

commit() {
	git -C "$store" -c user.name=Tester -c user.email=tester@example.invalid commit -q --no-verify -m 'Edit command fixture' -- "$1"
}
