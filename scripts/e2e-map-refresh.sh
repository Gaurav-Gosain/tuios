#!/usr/bin/env bash
# Refresh the offline fallback from the last successful scheduled collector.
# Run from a clean checkout of main. Review the diff before committing.
set -euo pipefail
repo=Gaurav-Gosain/tuios
target=e2e/tui/testselect/testmap.txt
if ! git diff --quiet HEAD -- "$target"; then
	echo "The local map has changes. Save them before you refresh it." >&2
	exit 1
fi
work=$(mktemp -d)
trap 'rm -r "$work"' EXIT
row=$(gh run list -R "$repo" -w e2e-tui-map.yml -b main --event schedule --status success -L 1 \
	--json databaseId,headSha --jq '.[0] | [.databaseId,.headSha] | @tsv')
read -r run sha <<<"$row"
if [[ ! $run =~ ^[0-9]+$ || ! $sha =~ ^[0-9a-f]{40}$ ]] || ! git merge-base --is-ancestor "$sha" HEAD; then
	echo "The last map has no matching ancestor. Fetch main and check the coverage run." >&2
	exit 1
fi
gh run download "$run" -R "$repo" -n e2e-test-map -D "$work"
if [[ ! -s $work/tests.txt || ! -s $work/commit.txt ]] || ! grep -qx "$sha" "$work/commit.txt"; then
	echo "The map lacks a matching test list or revision. Wait for a verified coverage run." >&2
	exit 1
fi
scripts/e2e-map-check.sh "$work/testmap.txt" "$work/tests.txt"
cp "$work/testmap.txt" "$target"
echo "Updated $target from run $run at $sha."
