#!/usr/bin/env bash
# e2e-select.sh
#
# Prints the end-to-end tests this checkout should run, one per line, and
# writes mode=all, mode=some or mode=none to $GITHUB_OUTPUT when it is set.
# It writes every test of the suite, one per line, to $E2E_SELECT_ALL when
# that is set. Run it from e2e/tui with TUIOS_E2E set.
#
# On a pull request the checkout is the merge of the head into the base, so
# HEAD^1 is the base, and e2e/tui/testselect keeps the tests that diff can
# reach. On main, compare with the previous tip after checking
# both the nightly run and the map. Other events, errors and E2E_SELECT_FULL=true (the
# full-suite label, or a push to a land/* branch) select every test.
#
# The test map is the newest one the e2e-tui test map workflow made on main
# before this run started (see map_for_run), or the committed one when that
# cannot be read. Every job of a run picks the same map, so the shards agree
# on the plan.
set -euo pipefail

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
all="$work/all"
# The names come from the source, as go list picks the files, so nothing is
# compiled here. e2e-tui.yml compares them with the ones the built suite has.
go list -f '{{$d := .Dir}}{{range .TestGoFiles}}{{$d}}/{{.}}{{"\n"}}{{end}}{{range .XTestGoFiles}}{{$d}}/{{.}}{{"\n"}}{{end}}' ./... |
	grep . | xargs -d '\n' sed -nE 's/^func (Test([^a-z(][A-Za-z0-9_]*)?)\([A-Za-z_][A-Za-z0-9_]* \*testing\.T\).*/\1/p' >"$all"
[ -s "$all" ]
[ -z "${E2E_SELECT_ALL:-}" ] || cp "$all" "$E2E_SELECT_ALL"

# map_for_run downloads the e2e-test-map artifact of the newest successful
# run of e2e-tui-map.yml on main that ended before this workflow run was
# created, and prints its path and the run's URL. It prints nothing when
# there is no such run or the API fails. A rerun keeps the created time, so
# it picks the same map.
map_for_run() {
	[ -n "${GITHUB_REPOSITORY:-}" ] && [ -n "${GITHUB_RUN_ID:-}" ] && command -v gh >/dev/null || return 0
	local created id url sha stamp
	created=$(gh api "repos/$GITHUB_REPOSITORY/actions/runs/$GITHUB_RUN_ID" --jq .created_at 2>/dev/null) || return 0
	read -r id url sha stamp < <(gh run list -R "$GITHUB_REPOSITORY" --workflow e2e-tui-map.yml --branch main \
		--status success --limit 20 --json databaseId,updatedAt,url,headSha,createdAt \
		--jq "[.[] | select(.updatedAt < \"$created\")] | first | select(. != null) | \"\\(.databaseId) \\(.url) \\(.headSha) \\(.createdAt)\"" 2>/dev/null) || return 0
	[ -n "${id:-}" ] || return 0
	gh run download "$id" -R "$GITHUB_REPOSITORY" -n e2e-test-map -D "$work/map" >/dev/null 2>&1 || return 0
	[ -s "$work/map/testmap.txt" ] || return 0
	echo "$work/map/testmap.txt $url $sha $stamp"
}

map=testselect/testmap.txt
read -r fetched url map_sha map_time < <(map_for_run) || true
if [ -n "${fetched:-}" ]; then
	map=$fetched
	echo "e2e-select: the test map is from $url" >&2
else
	echo "e2e-select: the test map is the committed one, $map" >&2
fi

# Use the pushed range, including intermediate commits. A failed night disables
# selection until another scheduled run passes. A shallow checkout, expired
# artifact or divergent history cannot justify skipping a test.
main_base() {
	local nightly status sha stamp cutoff
	[[ -n ${fetched:-} && ${E2E_BEFORE:-} =~ ^[0-9a-f]{40}$ ]] || return 1
	nightly=$(gh run list -R "$GITHUB_REPOSITORY" --workflow e2e-tui.yml --branch main \
		--event schedule --status completed --limit 1 --json conclusion,headSha,createdAt \
		--jq '.[0] | "\(.conclusion) \(.headSha) \(.createdAt)"') || return 1
	read -r status sha stamp <<<"$nightly"
	cutoff=$(date -u -d '36 hours ago' +%FT%TZ) || return 1
	[[ $status == success && $stamp > $cutoff && $map_time > $cutoff ]] || return 1
	[[ $sha =~ ^[0-9a-f]{40}$ && $map_sha =~ ^[0-9a-f]{40}$ ]] || return 1
	git merge-base --is-ancestor "$E2E_BEFORE" HEAD || return 1
	git merge-base --is-ancestor "$sha" "$E2E_BEFORE" || return 1
	git merge-base --is-ancestor "$map_sha" "$E2E_BEFORE" || return 1
	echo "$E2E_BEFORE"
}

base=""
if [ "${GITHUB_EVENT_NAME:-}" = pull_request ] && [ "$(git rev-list --parents -n 1 HEAD | wc -w)" -eq 3 ]; then
	base=$(git rev-parse HEAD^1)
elif [[ ${GITHUB_EVENT_NAME:-} == push && ${GITHUB_REF:-} == refs/heads/main ]]; then
	if ! base=$(main_base); then
		echo "No recent map and full pass with a common history. Run every test." >&2
		base=""
	else
		echo "Run tests for all changes since $base." >&2
	fi
fi

if [ "${E2E_SELECT_FULL:-}" = true ]; then
	echo "e2e-select: the full-suite label or a land/* branch, so every test runs" >&2
	selected=$(cat "$all")
elif ! selected=$(go run ./testselect -base "$base" -map "$map" -summary "${GITHUB_STEP_SUMMARY:-/dev/null}" <"$all"); then
	echo "::warning title=Test selection failed::testselect failed, so every e2e test runs."
	selected=$(cat "$all")
fi

total=$(wc -l <"$all")
count=$(printf '%s\n' "$selected" | grep -c '^Test' || true)
if [ "$count" -eq "$total" ]; then
	mode=all
elif [ "$count" -eq 0 ]; then
	mode=none
else
	mode=some
fi
if [ -n "${GITHUB_OUTPUT:-}" ]; then
	echo "mode=$mode" >>"$GITHUB_OUTPUT"
fi
printf '%s\n' "$selected" | grep '^Test' || true
