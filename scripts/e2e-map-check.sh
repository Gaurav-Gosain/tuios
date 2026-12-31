#!/usr/bin/env bash
# Validate the generated map against the original binary listings.
set -euo pipefail
map=$1
manifest=$2
work=$(mktemp -d)
trap 'rm -r "$work"' EXIT
if ! grep -qx 'cover harness' "$map" || ! grep -q '^func ' "$map"; then
	echo "The map lacks coverage. Check the collector output." >&2
	exit 1
fi
sort "$manifest" >"$work/want"
uniq -d "$work/want" >"$work/duplicates"
if [[ ! -s $work/want || -s $work/duplicates ]]; then
	echo "The test list is empty or contains duplicates. Check the package lists." >&2
	cat "$work/duplicates" >&2
	exit 1
fi
awk '$1 == "test" {print $2}' "$map" | sort >"$work/got"
if ! diff -u "$work/want" "$work/got"; then
	echo "The map and binary lists differ. Check the shard artifacts." >&2
	exit 1
fi
awk '$1 == "test" {n++; if ($3 == "*") forced++}
	END {printf "The map lists %d tests. %d have coverage. %d always run on binary changes.\n", n, n-forced, forced}' "$map"
