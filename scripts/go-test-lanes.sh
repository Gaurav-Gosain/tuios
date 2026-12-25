#!/usr/bin/env bash
# SPLIT="PKG..." [LANES=4] [ONLY=split|rest] [LOG=FILE] go-test-lanes.sh [GO_TEST_FLAG]... -- PATTERN...
#
# Runs go test on PATTERN, like `go test GO_TEST_FLAG... PATTERN...`, but
# splits the tests of each package in SPLIT across LANES processes
# that run at the same time. Every other package runs in one more go test
# process beside them. ONLY=split runs only the SPLIT packages, and
# ONLY=rest only the others, so two CI jobs can share the work.
#
# Why: internal/app and internal/session hold no t.Parallel, so each runs its
# tests one after another for over three minutes, and a CI job waits for the
# slowest package. Those tests mostly wait (on a pty, a daemon, a timer), not
# compute: internal/session used 23 CPU seconds in 207 seconds of wall time on
# four cores. Each lane starts the same binary afresh, with its own TestMain
# and its own isolated XDG tree, which is the same isolation two packages
# already get when go test runs them side by side.
#
# A lane takes one contiguous run of the package's tests, in the order go test
# runs them, so each test still follows the tests it follows in a plain run.
# Some tests measure the process heap and are sensitive to what the tests
# before them left behind. A round-robin split put
# TestAFloodedStreamGivesBackItsBatchAfterASecond right after a test whose
# daemon frees two megabytes seconds later, and it failed every time.
#
# Every test, fuzz target and example that `go test -list .` names in a split
# package runs in exactly one lane. The output of each process goes to LOG
# (default go-test-lanes.log) one after another, and then to stdout, so it
# reads as one go test run. The exit status is 0
# only when every process passed.
#
# A SPLIT package that PATTERN does not select runs no lane. If no package is
# left to test, the script says so and exits 0.
#
# Build tags go through GOFLAGS (GOFLAGS=-tags=ghostty), so go list and every
# go test process see them.
set -euo pipefail

lanes=${LANES:-4}
only=${ONLY:-}
case $only in
"" | split | rest) ;;
*)
	echo "go-test-lanes.sh: ONLY is split or rest, not $only" >&2
	exit 2
	;;
esac
if [[ ! $lanes =~ ^[1-9][0-9]*$ ]]; then
	echo "go-test-lanes.sh: Set LANES to a positive integer." >&2
	exit 2
fi
log=${LOG:-go-test-lanes.log}
read -r -a split <<<"${SPLIT:?name the packages to split in SPLIT}"

flags=()
while [ $# -gt 0 ] && [ "$1" != -- ]; do
	flags+=("$1")
	shift
done
if [ $# -eq 0 ]; then
	echo "go-test-lanes.sh: put -- before the package patterns" >&2
	exit 2
fi
shift
patterns=("$@")

# Only translate flags that testing understands. Keep go test for driver
# flags (for example -json, -exec or -coverprofile). Tags come from GOFLAGS.
binary=true
# go test -c cannot forward test flags supplied through GOFLAGS. Preserve
# the Go driver's behavior if the environment includes anything else.
read -r -a defaults <<<"${GOFLAGS:-}"
for flag in "${defaults[@]}"; do
	case $flag in
	-p=* | -tags=* | -mod=* | -modcacherw | -trimpath) ;;
	*) binary=false ;;
	esac
done
args=(-test.timeout=10m)
for ((i = 0; i < ${#flags[@]}; i++)); do
	flag=${flags[i]}
	case $flag in
	-short | -v | -short=* | -v=* | -count=* | -timeout=* | -skip=*)
		args+=("-test.${flag#-}")
		;;
	-count | -timeout | -skip)
		if ((i + 1 >= ${#flags[@]})); then
			binary=false
			break
		fi
		args+=("-test.${flag#-}=${flags[i + 1]}")
		i=$((i + 1))
		;;
	*)
		binary=false
		break
		;;
	esac
done

work=$(mktemp -d)
work=$(cd "$work" && pwd)
trap 'rm -rf "$work"' EXIT

# The import paths of the split packages, and of every other package. go list
# fails on a SPLIT name that is not a package, which stops the script.
go list "${split[@]}" | sort -u >"$work/split"
go list "${patterns[@]}" | sort -u >"$work/all"
comm -23 "$work/all" "$work/split" >"$work/rest"
# A split package the patterns do not name was not selected (a pull request
# tests only the packages its change can reach), so it runs no lane.
comm -12 "$work/all" "$work/split" >"$work/picked"
mapfile -t splitpkgs <"$work/picked"
mapfile -t restpkgs <"$work/rest"
[ "$only" != rest ] || splitpkgs=()
[ "$only" != split ] || restpkgs=()

# Prepare every package before starting lanes. A build error must not leave
# a test process behind when the temporary directory is removed.
for k in "${!splitpkgs[@]}"; do
	pkg=${splitpkgs[k]}
	if $binary; then
		dirs[k]=$(go list -f '{{.Dir}}' "$pkg")
		go test -c -o "$work/$k.test" "$pkg"
		(cd "${dirs[k]}" && "$work/$k.test" -test.list .) >"$work/list"
	else
		go test -list . "$pkg" >"$work/list"
	fi
	awk '/^(Test|Fuzz|Example)/ && !seen[$0]++' "$work/list" >"$work/names$k"
	if [ ! -s "$work/names$k" ]; then
		echo "go-test-lanes.sh: $pkg lists no tests" >&2
		exit 1
	fi
done

procs=()
n=0
for k in "${!splitpkgs[@]}"; do
	pkg=${splitpkgs[k]}
	total=$(wc -l <"$work/names$k")
	per=$(((total + lanes - 1) / lanes))
	for ((i = 0; i < lanes; i++)); do
		sed -n "$((i * per + 1)),$(((i + 1) * per))p" "$work/names$k" >"$work/lane"
		[ -s "$work/lane" ] || continue
		n=$((n + 1))
		# The pattern is read here, before the next lane writes the file.
		run="^($(paste -sd'|' "$work/lane"))\$"
		if $binary; then
			(cd "${dirs[k]}" && exec "$work/$k.test" "${args[@]}" -test.run "$run") >"$work/out$n" 2>&1 &
		else
			go test "${flags[@]}" -run "$run" "$pkg" >"$work/out$n" 2>&1 &
		fi
		procs+=("$n:$!")
	done
done
if [ "${#restpkgs[@]}" -gt 0 ]; then
	n=$((n + 1))
	go test "${flags[@]}" "${restpkgs[@]}" >"$work/out$n" 2>&1 &
	procs+=("$n:$!")
fi

if [ "${#procs[@]}" -eq 0 ]; then
	echo "go-test-lanes.sh: no package to test" >&2
	: >"$log"
	exit 0
fi

status=0
: >"$log"
for entry in "${procs[@]}"; do
	if ! wait "${entry#*:}"; then
		status=1
	fi
	cat "$work/out${entry%%:*}" >>"$log"
done
cat "$log"
exit $status
