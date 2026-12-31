#!/usr/bin/env bash
# Run from the repository root. Each fresh home must see the package run,
# even when the previous run passed and Go could reuse its result.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
for run in 1 2; do
	output=$("$here/test-once.sh" ./internal/testutil -run '^TestIsolationPassesAnUntouchedTree$' -v)
	if [[ $output == *'(cached)'* || $output != *'--- PASS: TestIsolationPassesAnUntouchedTree '* ]]; then
		printf '%s\n' "$output" >&2
		echo "Run $run did not execute the test. Check the Go test flags in test-once.sh." >&2
		exit 1
	fi
done
