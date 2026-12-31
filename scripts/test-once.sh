#!/usr/bin/env bash
# Run an unfiltered just test between the two halves of the isolation guard,
# as CI does. Running the guard inside this command would start a second suite.
# The guard checks writes after Go records passing packages in its cache.
# A cached pass on the next run would hide the same write from the guard.
set -euo pipefail

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
work=$(cd "$work" && pwd)
home="$work/home"
guard='^TestTheSuiteWritesNothingOutsideItsOwnTree$'

go test -c -o "$work/guard.test" ./internal/testutil
TUIOS_ISOLATION_SEED="$home" "$work/guard.test" -test.run "$guard"
if [ ! -f "$home/isolation-sums.txt" ]; then
	echo "The isolation guard did not start. Check the test name in scripts/test-once.sh." >&2
	exit 1
fi

cache=$(go env GOCACHE)
modules=$(go env GOMODCACHE)
status=0
GOCACHE="$cache" GOMODCACHE="$modules" HOME="$home" XDG_RUNTIME_DIR="$home/run" \
	XDG_CONFIG_HOME="$home/config" XDG_STATE_HOME="$home/state" \
	XDG_DATA_HOME="$home/data" XDG_CACHE_HOME="$home/cache" \
	go test -skip "$guard" -count=1 "$@" || status=$?
TUIOS_ISOLATION_VERIFY="$home" "$work/guard.test" -test.run "$guard"
exit "$status"
