#!/usr/bin/env bash
# SPLIT="PKG..." [LANES=4] [ONLY=split|rest|N] [LOG=FILE] go-test-lanes.sh [GO_TEST_FLAG]... -- PATTERN...
#
# Runs go test on PATTERN, like `go test GO_TEST_FLAG... PATTERN...`, but
# splits the tests of each package in SPLIT across LANES processes
# that run at the same time. Every other package runs in one more go test
# process beside them. ONLY=split runs only the SPLIT packages, and
# ONLY=rest only the others. ONLY=N selects lane N (starting at zero)
# of each split package, so a CI matrix can give each lane its own runner.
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

here=$(cd "$(dirname "$0")" && pwd)
lanes=${LANES:-4}
profile=${LANE_PROFILE:-}
only=${ONLY:-}
if [[ ! $lanes =~ ^[1-9][0-9]*$ ]]; then
	echo "go-test-lanes.sh: Set LANES to a positive integer." >&2
	exit 2
fi
case $only in
"" | split | rest) ;;
*)
	if [[ ! $only =~ ^(0|[1-9][0-9]*)$ ]] || ((only >= lanes)); then
		echo "go-test-lanes.sh: Set ONLY to split, rest or a lane from 0 to $((lanes - 1))." >&2
		exit 2
	fi
	;;
esac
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
[[ -z $only || $only == rest ]] || restpkgs=()

# Start long packages first on the unit runner. The ranking is the ten
# slowest packages in run 51675480609 (37 to 11 s). Keep new packages.
if [[ $profile == native && $only == rest ]]; then
	awk -F/ 'BEGIN {
		n = split("dockengine federation server lint config trpserver terminal review input tuios", names, " ")
		for (i = 1; i <= n; i++) cost[names[i]] = n + 1 - i
	} {print cost[$NF]+0, $0}' "$work/rest" | sort -k1,1nr -k2 | cut -d' ' -f2- >"$work/ordered"
	mapfile -t restpkgs <"$work/ordered"
fi
if [[ -n $profile ]]; then
	for pkg in "${splitpkgs[@]}" "${restpkgs[@]}"; do
		echo "CI package $profile $pkg"
	done
fi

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
	# Compare the unsplit list with the concatenated lanes before starting
	# any process. This also catches a missing, duplicate or reordered test.
	awk -v profile="$profile" -v pkg="$pkg" -v lanes="$lanes" \
		-v total="$(wc -l <"$work/names$k")" -v prefix="$work/lane$k." \
		-f "$here/go-test-lanes.awk" "$work/names$k"
	for ((i = 0; i < lanes; i++)); do
		if [[ -s $work/lane$k.$i ]]; then cat "$work/lane$k.$i"; fi
	done >"$work/plan"
	diff -u "$work/names$k" "$work/plan"
done

# Record per-lane wall time without enabling verbose test output. Waiting
# for the children in launch order would overstate the later durations.
run_binary() {
	local rc=0 start=$SECONDS
	(cd "${dirs[k]}" && exec "$work/$k.test" "${args[@]}" -test.run "$run") || rc=$?
	if [[ -n $profile ]]; then
		echo "CI lane $profile $pkg $i $((SECONDS - start)) seconds"
	fi
	return "$rc"
}

procs=()
n=0
for k in "${!splitpkgs[@]}"; do
	pkg=${splitpkgs[k]}
	for ((i = 0; i < lanes; i++)); do
		[[ -z $only || $only == split || $only == "$i" ]] || continue
		lane="$work/lane$k.$i"
		[ -s "$lane" ] || continue
		if [[ -n $profile ]]; then
			awk -v p="$profile $pkg $i" '{print "CI test", p, $0}' "$lane"
		fi
		n=$((n + 1))
		run="^($(paste -sd'|' "$lane"))\$"
		if $binary; then
			run_binary >"$work/out$n" 2>&1 &
		else
			go test "${flags[@]}" -run "$run" "$pkg" >"$work/out$n" 2>&1 &
		fi
		procs+=("$n:$!")
	done
done
# Go checks the test binary and the inputs recorded by the test driver.
# Exclude external programs, source readers, fixtures, clocks and daemons.
# Never set CACHE_PURE for a mutation sweep or a full-suite run.
cached=()
if [[ ${CACHE_PURE:-} == true && $profile == native && $only == rest ]]; then
	# Pin the entire reviewed package, including test helpers and data.
	# New inputs require another review. A missing tree runs fresh too.
	declare -A reviewed=(
		[fnv]=74043536d7e36a8c042f891b788f169736aa4e07
		[invisible]=c3f6111f587a1df13f40be62302fc3d44a68aec0
		[keyenc]=1517cdf460e6964d903872b2658dbfc556248cee
		[listnav]=885164036ac6138f24cb8ec4fe2687c62a63bc70
		[multicopy]=9685dd449113885b52309ec8a9195526f390db85
		[restartplan]=03304630acbfd622288fd390f9de33546523f3da
		[scrollback]=3bfd517c5ddf585a0a8236f0a43f398d98a1cab4
		[textedit]=582a2a27ac5b7a076a9a101d968c9315cf0ecde1
	)
	fresh=()
	for pkg in "${restpkgs[@]}"; do
		name=${pkg##*/}
		if [[ $pkg == "github.com/Gaurav-Gosain/tuios/internal/$name" && -n ${reviewed[$name]:-} ]] &&
			[[ $(git rev-parse "HEAD:internal/$name" 2>/dev/null) == "${reviewed[$name]}" ]] &&
			[[ -z $(git status --porcelain --untracked-files=all -- "internal/$name" || echo unknown) ]]; then
			cached+=("$pkg")
		else
			fresh+=("$pkg")
		fi
	done
	restpkgs=("${fresh[@]}")
fi
if [ "${#restpkgs[@]}" -gt 0 ]; then
	n=$((n + 1))
	go test "${flags[@]}" "${restpkgs[@]}" >"$work/out$n" 2>&1 &
	procs+=("$n:$!")
fi

if [ "${#cached[@]}" -gt 0 ]; then
	n=$((n + 1))
	cacheflags=()
	for flag in "${flags[@]}"; do
		[[ $flag == -count=1 ]] || cacheflags+=("$flag")
	done
	go test -buildvcs=false "${cacheflags[@]}" "${cached[@]}" >"$work/out$n" 2>&1 &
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
