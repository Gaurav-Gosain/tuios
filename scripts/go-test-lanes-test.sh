#!/usr/bin/env bash
# go-test-lanes-test.sh
#
# Checks which go test processes scripts/go-test-lanes.sh starts for each
# selection of packages. A fake go on PATH writes a test binary and
# records its invocations, so the check needs no build and no network.
# The split packages are example.test/app and example.test/session.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir "$work/bin"
cat >"$work/bin/go" <<'FAKE'
#!/usr/bin/env bash
case $1 in
list)
	shift
	if [ "$1" = -f ]; then
		echo "$FAKE_ROOT/${3##*/}"
		exit
	fi
	for a in "$@"; do
		case $a in
		./...) printf '%s\n' example.test/app example.test/session example.test/other example.test/more ;;
		./nope) echo "package nope: no such package" >&2; exit 1 ;;
		./*) echo "example.test/${a#./}" ;;
		*) echo "$a" ;;
		esac
	done
	;;
test)
	shift
	if [ "$1" = -c ]; then
		echo "$4 ${GOFLAGS:-}" >>"$FAKE_ROOT/builds"
		if [ "${FAIL_BUILD:-}" = "$4" ]; then exit 1; fi
		cat >"$3" <<'BINARY'
#!/usr/bin/env bash
if [ "$1" = -test.list ]; then
	if [ -z "${EMPTY:-}" ]; then printf 'TestA\nTestB\nFuzzC\nExampleD\n'; fi
	exit 0
fi
echo "${PWD##*/} $*" >>"$FAKE_GO_RUNS"
if [ -n "${FAIL_LANE:-}" ] && [[ $* == *TestA* ]]; then exit 1; fi
BINARY
		chmod +x "$3"
		exit
	fi
	if [ "$1" = -list ]; then
		printf 'TestA\nTestB\nTestC\nTestD\nok\n'
		exit 0
	fi
	echo "$*" >>"$FAKE_GO_RUNS"
	;;
esac
FAKE
chmod +x "$work/bin/go"

mkdir "$work/app" "$work/session"
fail=0
# check NAME EXPECTED_RUNS ENV... -- PATTERN...
# EXPECTED_RUNS is the number of go test processes, or "error".
check() {
	local name=$1 want=$2
	shift 2
	local envs=()
	while [ "$1" != -- ]; do
		envs+=("$1")
		shift
	done
	shift
	: >"$work/runs"
	: >"$work/builds"
	local rc=0
	PATH="$work/bin:$PATH" FAKE_ROOT="$work" FAKE_GO_RUNS="$work/runs" LOG="$work/log" LANES=2 \
		env "${envs[@]}" "$here/go-test-lanes.sh" -count=1 -short -timeout 20m -- "$@" >/dev/null 2>"$work/err" || rc=$?
	local got
	got=$(wc -l <"$work/runs")
	if [ "$want" = error ]; then
		[ "$rc" -ne 0 ] || {
			echo "FAIL $name: expected an error, exit 0"
			fail=1
			return
		}
	else
		[ "$rc" -eq 0 ] || {
			echo "FAIL $name: exit $rc: $(cat "$work/err")"
			fail=1
			return
		}
		[ "$got" -eq "$want" ] || {
			echo "FAIL $name: $got go test runs, want $want"
			fail=1
			return
		}
	fi
	echo "ok   $name"
}

split='SPLIT=./app ./session'
# Two lanes for each picked split package, one more for the rest.
# Pin the test to a simulated reviewed tree so a later edit can safely
# disable reuse in CI without failing the lane test itself.
cat >"$work/bin/git" <<'FAKE'
#!/usr/bin/env bash
case $1 in
rev-parse) echo "$TEST_TREE" ;;
status) echo "${TEST_STATUS:-}" ;;
*) exit 1 ;;
esac
FAKE
chmod +x "$work/bin/git"
pure=github.com/Gaurav-Gosain/tuios/internal/fnv
other=github.com/Gaurav-Gosain/tuios/internal/session
tree=$(sed -n 's/^[[:space:]]*\[fnv\]=//p' "$here/go-test-lanes.sh")
native=(LANE_PROFILE=native ONLY=rest SPLIT=./app)
check reviewed 2 "${native[@]}" CACHE_PURE=true TEST_TREE="$tree" -- "$pure" "$other"
grep -q "^-buildvcs=false .* $pure$" "$work/runs"
grep -q "^-count=1 .* $other$" "$work/runs"
for change in TEST_TREE=changed TEST_STATUS=dirty CACHE_PURE=false; do
	check fresh 1 "${native[@]}" CACHE_PURE=true TEST_TREE="$tree" "$change" -- "$pure"
	grep -q "^-count=1 .* $pure$" "$work/runs"
done

check "app only" 2 "$split" -- ./app
check "session only" 2 "$split" -- ./session
check "both" 4 "$split" -- ./app ./session
check "neither (rest only)" 1 "$split" -- ./other
check "all" 5 "$split" -- ./...
check "app and rest" 3 "$split" -- ./app ./other
check "app only, ONLY=rest" 0 "$split" ONLY=rest -- ./app
check "app and rest, ONLY=split" 2 "$split" ONLY=split -- ./app ./other
check "session only, ONLY=split" 2 "$split" ONLY=split -- ./session
check "other only, ONLY=split" 0 "$split" ONLY=split -- ./other
check "first lane without the rest" 1 "$split" ONLY=0 -- ./app ./other
grep -Fq 'app -test.timeout=10m -test.count=1 -test.short -test.timeout=20m -test.run ^(TestA|TestB)$' "$work/runs" || fail=1
check "second lane of both packages" 2 "$split" ONLY=1 -- ./...
[[ $(grep -Fc '^(FuzzC|ExampleD)$' "$work/runs") == 2 ]] || fail=1
check "lane out of range" error "$split" ONLY=2 -- ./app
check "failed selected lane" error "$split" ONLY=0 FAIL_LANE=1 -- ./app
check "driver mode with a numbered lane" 1 "$split" ONLY=1 GOFLAGS=-short -- ./app ./other
grep -Fq -- '-run ^(TestC|TestD)$ example.test/app' "$work/runs" || fail=1
check "a SPLIT name that is no package" error 'SPLIT=./app ./nope' -- ./app

check "Go driver flags" 2 "$split" GOFLAGS=-short -- ./app
[ ! -s "$work/builds" ]
check "empty list" error "$split" EMPTY=1 -- ./app
check "failed lane" error "$split" FAIL_LANE=1 -- ./app
check "failed build" error "$split" FAIL_BUILD=example.test/session -- ./app ./session
[ ! -s "$work/runs" ]
check "tagged build" 4 "$split" GOFLAGS=-tags=ghostty -- ./app ./session
for pkg in app session; do
	echo "example.test/$pkg -tags=ghostty"
done | diff - "$work/builds"
for pkg in app session; do
	for names in 'TestA|TestB' 'FuzzC|ExampleD'; do
		echo "$pkg -test.timeout=10m -test.count=1 -test.short -test.timeout=20m -test.run ^($names)$"
	done
done | sort >"$work/want"
sort "$work/runs" | diff "$work/want" -
# The first half of session took longer than the second.
# The first lane should end before the midpoint. No name moves or disappears.
seq 1 40 >"$work/names"
awk -v pkg=example.test/internal/session -v profile=native -v total=40 -v lanes=2 \
	-v prefix="$work/lane" -f "$here/go-test-lanes.awk" "$work/names"
test "$(wc -l <"$work/lane0")" -lt 20
cat "$work/lane0" "$work/lane1" | diff - "$work/names"
seq 1 240 >"$work/names"
for profile in native ghostty; do
	awk -v pkg=example.test/internal/session -v profile="$profile" -v total=240 -v lanes=8 \
		-v prefix="$work/$profile" -f "$here/go-test-lanes.awk" "$work/names"
	cat "$work/$profile"{0..7} | diff - "$work/names"
done
# Three adjacent phone tests account for more than one runner. New tests
# before and after them still run once in their original order.
seq 1 805 | sed '716c\
TestNothingIsWiderThanTheScreen
717c\
TestNoRowIsWiderThanTheScreen
718c\
TestNoFileIsWiderThanTheScreen' >"$work/names"
awk -v pkg=example.test/phone -v profile=mobile -v total=805 -v lanes=6 \
	-v prefix="$work/phone" -f "$here/go-test-lanes.awk" "$work/names"
cat "$work"/phone{0..5} | diff - "$work/names"
test "$(grep -l 'WiderThanTheScreen' "$work"/phone{0..5} | wc -l)" -ge 2
exit $fail
