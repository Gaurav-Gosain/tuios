#!/usr/bin/env bash
# Run from the checkout root. Each nested module needs its own invocation.
set -euo pipefail
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
modules=(progstatus vt swatch shot tml plot loom sketch acp harness progresume trp glint cell cellstr ui nitpick)

changes=()
lint() (
	cd "$1" || exit 1
	shift
	golangci-lint config path || exit 1
	golangci-lint config verify || exit 1
	golangci-lint run "${changes[@]}" "$@"
)

# Compare the action's original commands with the parallel commands in two
# throwaway modules. Never inject a fault into the checkout or its work file.
if [[ $# == 1 && $1 == --check-findings ]]; then
	cp .golangci.yml "$work/"
	cd "$work"
	export GOWORK=off
	mkdir vt
	for dir in . vt; do
		name=root
		args=(--timeout 20m)
		if [[ $dir == vt ]]; then
			name=vt
			args=(--path-mode=abs --timeout 10m)
		fi
		printf 'module example.org/%s\n\ngo 1.24\n' "$name" >"$dir/go.mod"
		printf 'package %s\n\nfunc unused%s() {}\n' "$name" "$name" >"$dir/fault.go"
		for mode in old new; do
			if [[ $mode == new ]]; then args+=(--allow-parallel-runners); fi
			rc=0
			lint "$dir" "${args[@]}" >"$mode" 2>&1 || rc=$?
			cat "$mode"
			[[ $rc == 1 ]]
			grep -E "fault.go:3:.*unused$name.*\\(unused\\)" "$mode" >"$mode.issue"
		done
		diff -u old.issue new.issue
	done
	exit 0
fi

# Keep a single library worker beside the root on large runners. Reserve
# at least 8 GiB for the root, the Go compiler and the OS.
selected=${LINT_LIBS:-all}
# A revision filter limits reported issues. The linter can still analyze
# the entire package graph. Never filter a change to the analysis itself.
if [[ ${GITHUB_EVENT_NAME:-} == push && ${GITHUB_REF:-} == refs/heads/main ]]; then
	base=${LINT_BEFORE:-}
	if [[ $base =~ ^[0-9a-f]{40}$ ]] && git merge-base --is-ancestor "$base" HEAD &&
		git diff --quiet --no-renames "$base" HEAD -- .github scripts '.golangci*' '**/.golangci*' \
			go.mod go.sum '**/go.mod' '**/go.sum' go.work go.work.sum; then
		changes=("--new-from-rev=$base")
		echo "Report new findings since $base."
	else
		selected=all
		echo "Run all lint checks."
	fi
fi

libraries() {
	local dir rc=0
	for dir in "${modules[@]}"; do
		[[ $selected == all || " $selected " == *" $dir "* ]] || continue
		echo "::group::golangci-lint ($dir)"
		GOMAXPROCS=2 lint "$dir" --path-mode=abs --timeout 10m --allow-parallel-runners || rc=1
		echo "::endgroup::"
	done
	return "$rc"
}

status=0
lint . --timeout 20m --allow-parallel-runners &
root=$!
if awk '/MemAvailable:/ {exit ($2 < 12*1024*1024)}' /proc/meminfo; then
	libraries >"$work/libs" 2>&1 || status=1
	wait "$root" || status=1
	cat "$work/libs"
else
	wait "$root" || status=1
	libraries || status=1
fi
exit "$status"
