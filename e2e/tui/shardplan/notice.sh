#!/usr/bin/env bash
# Run from e2e/tui. Read only prior main runs. The current plan precedes
# execution, so a new test's first observation arrives in the next plan.
set -euo pipefail
names=$1
runs=$(gh run list -w e2e-tui.yml -b main -e push -s completed -L 3 --json databaseId -q '.[].databaseId')
for run in $runs; do
	# A push that reused a previous result has no test logs.
	if gh run view "$run" --log | awk '
		FILENAME == ARGV[1] && /^Test/ { known[$1] = 1; sum += $2; n++ }
		FILENAME == ARGV[2] && /^Test/ { selected[$1] = 1 }
		FILENAME == "-" && /--- (PASS|FAIL): Test[[:alnum:]_]+ \([0-9.]+s\)$/ {
			seen = 1
			name = $(NF-1)
			seconds = substr($NF, 2) + 0
			if (selected[name] && !known[name] && seconds > (n ? sum/n : 1) + 30) {
				printf "::notice title=Missing test time::%s took %.2f seconds. Add its time to shardplan/durations.txt.\n", name, seconds
				known[name] = 1
			}
		}
		END { if (!seen) exit 1 }
	' shardplan/durations.txt "$names" -; then
		break
	fi
done
