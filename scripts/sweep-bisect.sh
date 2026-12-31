#!/usr/bin/env bash
# Copy this driver outside the checkout before changing revisions.
set -euo pipefail

probe() (
	local log="$RUNNER_TEMP/result" rc=0
	cd "$TEST_DIR" || exit 125
	local args=()
	if [[ $TEST_DIR == e2e/tui ]]; then
		export TUIOS_E2E=1
		args=(-tags nosim)
	elif [[ ${TEST_BACKEND:-} == ghostty ]]; then
		args=(-tags ghostty -short)
	fi
	go test "${args[@]}" -v -count=1 -timeout 3m -run "^$TEST_NAME$" . >"$log" 2>&1 || rc=$?
	# The runner starts clean. Go can update this file on old revisions.
	git restore -- ':(top)go.work.sum' || exit 125
	echo "Probe $(git rev-parse --short HEAD) returned $rc." >&2
	if [[ $rc == 0 ]] && grep -q "^--- PASS: $TEST_NAME " "$log"; then exit 0; fi
	if [[ $rc == 1 ]] && grep -q "^--- FAIL: $TEST_NAME " "$log"; then exit 1; fi
	exit 125
)

if [[ ${1:-} == probe ]]; then
	probe
	exit 0
fi

report() {
	echo "$TEST_DIR/$TEST_NAME. $1" | tee -a "$GITHUB_STEP_SUMMARY"
	exit 0
}

git merge-base --is-ancestor "$GOOD" "$GITHUB_SHA" || report "The last pass is outside this history."
git diff --quiet HEAD || report "The checkout has changes. Use a clean runner."
if [[ ${TEST_BACKEND:-} == ghostty ]]; then
	git diff --quiet "$GOOD" "$GITHUB_SHA" -- scripts/ghostty-lib.sh vt/go.mod ||
		report "The library inputs changed. Check the native build."
fi
git checkout --quiet --detach "$GOOD"
trap 'git checkout --quiet --detach "$GITHUB_SHA"' EXIT
probe || report "The test did not pass on the previous revision. Inspect the log."
git checkout --quiet --detach "$GITHUB_SHA"
rc=0
probe || rc=$?
[[ $rc == 1 ]] || report "The test did not reproduce the failure. Inspect the log."
git bisect start "$GITHUB_SHA" "$GOOD"
trap 'git bisect reset' EXIT
git bisect run "$0" probe >/dev/null || report "The search was inconclusive. Inspect the skipped revisions."
first=$(git rev-parse refs/bisect/bad)
git checkout --quiet --detach "$first"
rc=0
probe || rc=$?
[[ $rc == 1 ]] || report "The candidate did not fail again. Inspect the log."
git checkout --quiet --detach "$first^"
probe || report "The parent did not pass. Inspect the log."
report "The first failing revision appears to be $first. Check the change."
