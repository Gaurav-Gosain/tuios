#!/usr/bin/env bash
# A successful no-op inherits a pass on the same SHA. Never skip a red tip.
set -euo pipefail
previous=$(gh run list -R "$GITHUB_REPOSITORY" --workflow main-sweep.yml --branch main \
	--event schedule --status completed --limit 5 --json conclusion,headSha,createdAt,databaseId \
	--jq "[.[] | select(.databaseId != $GITHUB_RUN_ID)][0] | [.conclusion,.headSha,.createdAt] | @tsv" || true)
read -r result sha stamp <<<"$previous"
run=true
healthy=false
good=
if [[ $result == success && $sha =~ ^[0-9a-f]{40}$ ]]; then
	if [[ $sha == "$GITHUB_SHA" ]]; then
		run=false
	else
		good=$sha
	fi
	cutoff=$(date -u -d '2 hours ago' +%FT%TZ)
	if [[ $stamp > $cutoff ]]; then healthy=true; fi
fi
{
	echo "run=$run"
	echo "good=$good"
	echo "healthy=$healthy"
} >>"$GITHUB_OUTPUT"
