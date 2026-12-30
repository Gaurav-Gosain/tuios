#!/bin/sh
# Commit the changed picture to main with the workflow token.
set -eu
: "${GITHUB_REPOSITORY:?Set GITHUB_REPOSITORY to the owner and repository.}"
cd "$(dirname "$0")/.."
file=assets/contributors.svg
sha=$(git rev-parse ":$file")
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
base64 -w0 "$file" > "$work/content"
jq -n --rawfile content "$work/content" --arg sha "$sha" \
  '{message: "docs(readme): update the contributors mosaic", content: $content, sha: $sha, branch: "main"}' \
  > "$work/request.json"
gh api -X PUT "repos/$GITHUB_REPOSITORY/contents/$file" --input "$work/request.json" --jq .commit.sha
