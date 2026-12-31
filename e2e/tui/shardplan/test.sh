#!/usr/bin/env bash
# Run from e2e/tui with the path to the compiled planner.
set -euo pipefail
plan=$(realpath "$1")
notice=$PWD/shardplan/notice.sh
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cd "$work"
mkdir shardplan
printf '%s\n' 'TestLong 240' 'TestShort 150' 'TestOne 10' 'TestTwo 8' >shardplan/durations.txt
printf '%s\n' TestLong TestShort >shardplan/alone.txt
printf '%s\n' TestOne TestTwo >names
cat shardplan/alone.txt >>names
"$plan" -shards 3 -isolated 2 -lanes 2 -max 6m <names >/dev/null
if "$plan" -shards 3 -lanes 2 -max 6m <names >/dev/null; then
	echo "The planner accepted a 390-second lane." >&2
	exit 1
fi
# Partial selections use fewer regular shards. The isolated shards keep
# their indices and must contain neither regular lanes nor duplicate tests.
for shard in 1 2 3 4 5; do
	for lane in 0 1 2; do
		"$plan" -shards 3 -isolated 2 -lanes 2 -fill 3m -shard "$shard" -lane "$lane" <names >"list-$shard-$lane"
	done
done
diff <(sort names) <(sort list-*)
grep -qx TestLong list-4-0
grep -qx TestShort list-5-0
diff <(sort list-1-1 list-1-2) <(printf '%s\n' TestOne TestTwo)
# The tests of builds.txt share the first shard, whatever its load.
printf '%s\n' TestLong TestShort TestOne >shardplan/builds.txt
printf '%s\n' TestLong TestOne TestShort TestTwo >all
"$plan" -alone none -shards 2 -lanes 2 -shard 1 -lane 1 <all >b1
"$plan" -alone none -shards 2 -lanes 2 -shard 1 -lane 2 <all >b2
diff <(sort b1 b2) <(printf '%s\n' TestLong TestOne TestShort)
rm shardplan/builds.txt

printf '%s\n' 'build-once TestLong TestShort' >shardplan/together.txt
"$plan" -alone none -shards 1 -lanes 1 -max 240s <shardplan/alone.txt >/dev/null
if "$plan" -alone none -shards 1 -lanes 1 -max 239s <<<TestShort >/dev/null; then
	echo "The planner omitted the shared build. Check the estimate for a partial group." >&2
	exit 1
fi
printf '%s\n' 'TestLong TestShort' >shardplan/together.txt
if "$plan" -alone none -shards 1 -lanes 1 -max 240s <shardplan/alone.txt >/dev/null; then
	echo "The planner counted only one test. Check the sum for a regular group." >&2
	exit 1
fi

# The mean is 102 seconds. An unknown test at 132 seconds is on the
# boundary. Ignore it, known names, subtests and removed tests.
printf '%s\n' TestEdge TestNew >>names
cat >gh <<'FAKE'
#!/usr/bin/env bash
if [ "$2" = list ]; then echo 1; exit; fi
echo '--- PASS: TestEdge (132.00s)'
echo '--- PASS: TestNew (132.01s)'
echo '--- PASS: TestNew/subtest (140.00s)'
echo '--- PASS: TestGone (140.00s)'
echo '--- PASS: TestLong (240.00s)'
FAKE
chmod +x gh
PATH="$PWD:$PATH" "$notice" names >notices
[ "$(wc -l <notices)" -eq 1 ]
grep -q '^::notice .*TestNew ' notices

# The idle link waits for 75 seconds by day and 195 seconds at night.
idle=TestTRPHostLinkStaysUpWhenIdleOverTCP
echo "$idle 76" >shardplan/durations.txt
TUIOS_E2E_LONG_WAITS='' "$plan" -shards 1 -max 76s <<<"$idle" >/dev/null
if TUIOS_E2E_LONG_WAITS=1 "$plan" -shards 1 -max 194s <<<"$idle" >/dev/null; then
	echo "The nightly plan accepted 194 seconds. Allow at least 195 seconds for the idle link." >&2
	exit 1
fi
TUIOS_E2E_LONG_WAITS=1 "$plan" -shards 1 -max 195s <<<"$idle" >/dev/null
echo "$idle 200" >shardplan/durations.txt
if TUIOS_E2E_LONG_WAITS=1 "$plan" -shards 1 -max 195s <<<"$idle" >/dev/null; then
	echo "The plan reduced the measured time. Keep the higher estimate for the idle link." >&2
	exit 1
fi
