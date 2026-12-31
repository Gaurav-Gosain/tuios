#!/usr/bin/env bash
# Collect the test packages below e2e/tui. The ten main shards only run ".".
# Run here from e2e/tui after merging the coverage artifacts.
set -euo pipefail
out=$(cd "$1" && pwd)
work=$(mktemp -d)
trap 'rm -r "$work"' EXIT
: >"$out/packages.txt"
packages=github.com/Gaurav-Gosain/tuios/...,tuios.dev/...
root=$(go list .)
go list -f '{{if or .TestGoFiles .XTestGoFiles}}{{.ImportPath}}{{end}}' ./... >"$work/packages"
while read -r pkg; do
	[[ -n $pkg && $pkg != "$root" ]] || continue
	go test -count=1 -list '^Test' "$pkg" | awk '/^Test[[:alnum:]_]+$/' >"$work/names"
	while read -r test; do
		if [[ -e $out/$test.funcs ]]; then
			echo "Multiple packages use $test. Give the tests different names." >&2
			exit 1
		fi
		echo "$test" >>"$out/packages.txt"
		for attempt in 1 2; do
			: >"$work/profile"
			if go test -count=1 -v -run "^$test\$" -coverpkg="$packages" -coverprofile="$work/profile" "$pkg" >"$work/log" 2>&1 &&
				grep -q "^--- PASS: $test " "$work/log"; then
				break
			fi
			if [[ $attempt == 2 ]]; then
				cat "$work/log"
				echo "$test" >>"$out/failed-packages.txt"
				: >"$work/profile"
			fi
		done
		: >"$out/$test.funcs"
		if [[ -s $work/profile ]]; then
			go tool cover -func="$work/profile" |
				awk '$NF != "0.0%" && $1 != "total:" { sub(/:[0-9]+:$/, "", $1); print $1, $2 }' |
				sort -u >"$out/$test.funcs"
		fi
	done <"$work/names"
done <"$work/packages"
