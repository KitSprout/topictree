# wait_for, shared by after-lib.sh (a case's before and after scripts) and
# scenario-lib.sh (the scenario cases); this file only defines it.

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
