#!/usr/bin/env bash
# The library and pure build run in either tier. A missing base, configuration
# change or scheduled sweep also exercises every consumer of the backend.
set -euo pipefail
groups='["session","rest","app","tagged"]'
base=${GHOSTTY_BEFORE:-}
if [[ $GITHUB_EVENT_NAME == push && $GITHUB_REF == refs/heads/main && $base =~ ^[0-9a-f]{40}$ ]] &&
	git merge-base --is-ancestor "$base" HEAD &&
	git diff --quiet --no-renames "$base" HEAD -- vt .github scripts .golangci.yml \
		go.mod go.sum '**/go.mod' '**/go.sum' go.work go.work.sum; then
	groups='["vt","tagged"]'
fi
echo "groups=$groups" >>"$GITHUB_OUTPUT"
