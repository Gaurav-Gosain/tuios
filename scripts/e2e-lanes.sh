#!/usr/bin/env bash
# e2e-lanes.sh [--changed BASE] [--run REGEXP] [--lanes N] [--out DIR] [--list] [--] [TEST FLAGS]
#
# Runs the end-to-end suite under e2e/tui in N go test lanes side by side.
# It compiles the suite once (go test -c), packs the tests into the lanes by
# the measured times in e2e/tui/shardplan/durations.txt, and runs the tests in
# shardplan/alone.txt one at a time after the lanes end. Tests on one line of
# shardplan/together.txt share a lane, as on CI.
#
# --changed BASE runs only the tests the change since the merge base of BASE
# and HEAD can reach, uncommitted and untracked files included, as
# e2e/tui/testselect picks them on a pull request. The test map is the newest
# one the e2e-tui test map workflow made on main, or the committed one when gh
# cannot fetch it.
#
# N defaults to half the CPUs: half of the online CPUs, or all of this
# process's CPUs when its affinity already holds fewer (heavy.sh pins to
# cores 0-7). Each lane writes lane-N.log under the output dir (default
# .dev/e2e/run), and summary.txt lists the failed tests and each lane's time.
# --run REGEXP keeps only the selected tests whose names match it, as grep -E
# reads it. --list prints the selected tests and runs none. Flags after -- go to every
# test binary run, such as -test.failfast.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
base=""
changed=false
list=false
only=""
lanes=""
out="$root/.dev/e2e/run"
while [ $# -gt 0 ]; do
	case $1 in
	--changed) changed=true; base=$2; shift 2 ;;
	--lanes) lanes=$2; shift 2 ;;
	--out) out=$2; shift 2 ;;
	--list) list=true; shift ;;
	--run) only=$2; shift 2 ;;
	--) shift; break ;;
	*) echo "e2e-lanes: unknown argument $1" >&2; exit 2 ;;
	esac
done
extra=("$@")

online=$(getconf _NPROCESSORS_ONLN 2>/dev/null || nproc --all)
mine=$(nproc)
pin=()
if [ "$mine" -lt "$online" ]; then
	cpus=$mine
else
	cpus=$(( online > 1 ? online / 2 : 1 ))
	if [ "$online" -gt 1 ] && command -v taskset >/dev/null; then
		pin=(taskset -c "0-$((cpus - 1))")
	fi
fi
lanes=${lanes:-$cpus}
case $lanes in '' | *[!0-9]* | 0) echo "e2e-lanes: --lanes wants a number over 0, got $lanes" >&2; exit 2 ;; esac
run=(nice -n 10 "${pin[@]}")

start=$SECONDS
bin="$root/.dev/e2e"
mkdir -p "$bin"
rm -rf "$out"
mkdir -p "$out"

# The pane this runs in must not leak into the daemons the suite starts.
for v in TUIOS_SESSION TUIOS_HOST TUIOS_WINDOW_ID TUIOS_PANE_ID TUIOS_PANE_TOKEN \
	TUIOS_PANE_GRANTS TUIOS_ENV TUIOS_SOCKET TUIOS_PANE_TTY TUIOS_PANE_SCOPE; do
	unset "$v"
done
export TUIOS_E2E=1 TUIOS_E2E_BIN="$bin/tuios"

echo "e2e: building tuios and the suite"
cd "$root"
"${run[@]}" go run ./scripts/deferoverlay
GOFLAGS="$(scripts/goflags.sh)" "${run[@]}" go build -overlay=.dev/overlay/overlay.json -o "$bin/tuios" ./cmd/tuios
cd "$root/e2e/tui"
"${run[@]}" go test -c -o "$bin/e2e.test" . &
tbuild=$!
"${run[@]}" go build -o "$bin/shardplan" ./shardplan
if $changed; then "${run[@]}" go build -o "$bin/testselect" ./testselect; fi
wait "$tbuild"
"$bin/e2e.test" -test.list '^Test' | grep '^Test' >"$out/all.txt"
built=$((SECONDS - start))

# newest_map prints the path of the newest test map the e2e-tui test map
# workflow made on main, cached by run id, or nothing when gh cannot get it.
newest_map() {
	command -v gh >/dev/null || return 0
	local repo id dir
	repo=$(git -C "$root" remote get-url origin 2>/dev/null | sed -E 's#(\.git)?$##; s#.*github\.com[:/]##')
	[ -n "$repo" ] || return 0
	id=$(gh run list -R "$repo" --workflow e2e-tui-map.yml --branch main --status success \
		--limit 1 --json databaseId --jq '.[0].databaseId' 2>/dev/null) || return 0
	[ -n "$id" ] || return 0
	dir="$bin/map/$id"
	if [ ! -s "$dir/testmap.txt" ]; then
		rm -rf "$bin/map"
		gh run download "$id" -R "$repo" -n e2e-test-map -D "$dir" >/dev/null 2>&1 || return 0
		[ -s "$dir/testmap.txt" ] || return 0
	fi
	echo "$dir/testmap.txt"
}

if $changed; then
	from=$(git -C "$root" merge-base "$base" HEAD)
	# The working tree as a commit that no ref holds, so testselect sees the
	# uncommitted and untracked files. The real index and the refs stay as
	# they are.
	idx=$(mktemp)
	trap 'rm -f "$idx"' EXIT
	cp "$(git -C "$root" rev-parse --path-format=absolute --git-path index)" "$idx"
	GIT_INDEX_FILE=$idx git -C "$root" add -A
	tree=$(GIT_INDEX_FILE=$idx git -C "$root" write-tree)
	head=$(git -C "$root" commit-tree -p HEAD -m "e2e-lanes working tree" "$tree")
	map=$(newest_map)
	if [ -n "$map" ]; then
		echo "e2e: the test map is the newest one from CI"
	else
		map=testselect/testmap.txt
		echo "e2e: gh cannot fetch the newest test map, so the committed one is used"
	fi
	"$bin/testselect" -base "$from" -head "$head" -map "$map" <"$out/all.txt" >"$out/selected.txt" 2>"$out/select.log" || {
		echo "e2e: testselect failed, so every test runs. See $out/select.log." >&2
		cp "$out/all.txt" "$out/selected.txt"
	}
else
	cp "$out/all.txt" "$out/selected.txt"
fi
if [ -n "$only" ]; then
	grep -E -- "$only" "$out/selected.txt" >"$out/matched.txt" || true
	mv "$out/matched.txt" "$out/selected.txt"
fi
total=$(grep -c . "$out/all.txt" || true)
count=$(grep -c '^Test' "$out/selected.txt" || true)
echo "e2e: $count of $total tests selected"
if $list; then
	cat "$out/selected.txt"
	exit 0
fi
if [ "$count" -eq 0 ]; then
	echo "e2e: no test to run, in $((SECONDS - start))s"
	exit 0
fi

plan() { "$bin/shardplan" -shards 1 -lanes "$lanes" "$@" <"$out/selected.txt"; }
for lane in $(seq 1 "$lanes"); do
	plan -shard 1 -lane "$lane" >"$out/names-$lane.txt"
done
plan -shard 2 -lane 0 >"$out/names-0.txt"
# The local suite uses one binary and only one isolated lane. Fail before
# starting it if the planner dropped or duplicated a selected test.
if ! diff <(sort "$out/selected.txt") <(sort "$out"/names-*.txt); then
	echo "The lanes do not match the selected tests. Check the lists in $out." >&2
	exit 1
fi

# run_lane N: run the tests of lane N, write lane-N.log, and record the exit
# status and the seconds it took.
# GOTMPDIR is unset for the tests: heavy.sh points it at a long path, and
# t.TempDir follows it, which puts some sockets over the length limit.
run_lane() {
	local lane=$1 t=$SECONDS s=0
	env -u GOTMPDIR "${run[@]}" "$bin/e2e.test" -test.count=1 -test.timeout 40m -test.v \
		-test.run "^($(paste -sd'|' "$out/names-$lane.txt"))$" "${extra[@]}" \
		>"$out/lane-$lane.log" 2>&1 || s=$?
	echo "$s $((SECONDS - t))" >"$out/status-$lane"
}

echo "e2e: $lanes lanes, logs in $out"
pids=()
for lane in $(seq 1 "$lanes"); do
	[ -s "$out/names-$lane.txt" ] || continue
	run_lane "$lane" &
	pids+=("$!")
done
[ "${#pids[@]}" -eq 0 ] || wait "${pids[@]}"
if [ -s "$out/names-0.txt" ]; then
	echo "e2e: the lanes ended in $((SECONDS - start - built))s; now $(grep -c . "$out/names-0.txt") tests run alone"
	run_lane 0
fi

# The summary: each lane, then every failed test, then a line to run those
# again. A lane that failed with no failed test line (a panic, a timeout)
# names its log.
status=0
: >"$out/failed.txt"
{
	for lane in $(seq 0 "$lanes"); do
		[ -s "$out/names-$lane.txt" ] || continue
		read -r s took <"$out/status-$lane"
		what="lane $lane"
		[ "$lane" = 0 ] && what="alone"
		printf '%-8s %4d tests %5ds  exit %s\n' "$what" "$(grep -c . "$out/names-$lane.txt")" "$took" "$s"
		grep -oE '^--- FAIL: Test\w+' "$out/lane-$lane.log" | sed 's/^--- FAIL: //' >>"$out/failed.txt" || true
		if [ "$s" != 0 ]; then
			status=1
			if ! grep -qE '^--- FAIL: ' "$out/lane-$lane.log"; then
				echo "  $what failed with no failed test: read $out/lane-$lane.log"
			fi
		fi
	done
	grep -hoE '^--- (PASS|FAIL): Test\w+ \([0-9.]+s\)' "$out"/lane-*.log |
		sed -E 's/^--- (PASS|FAIL): (Test\w+) \(([0-9.]+)s\)/\2 \3/' | sort >"$out/durations.txt" || true
	ran=$(grep -c . "$out/durations.txt" || true)
	skipped=$(cat "$out"/lane-*.log | grep -cE '^--- SKIP: ' || true)
	nfail=$(grep -c . "$out/failed.txt" || true)
	if [ "$nfail" -gt 0 ]; then
		echo "FAIL: $nfail of $ran tests, $skipped skipped"
		sed 's/^/  /' "$out/failed.txt"
		echo "Run them again: just e2e '^($(paste -sd'|' "$out/failed.txt"))\$'"
	elif [ "$status" = 0 ]; then
		echo "PASS: $ran tests, $skipped skipped"
	fi
	echo "wall time $((SECONDS - start))s (build ${built}s), $lanes lanes"
} >"$out/summary.txt"
cat "$out/summary.txt"
exit "$status"
