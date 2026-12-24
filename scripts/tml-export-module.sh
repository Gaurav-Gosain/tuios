#!/bin/sh
# Refresh the module shipped by tml export from the same published versions
# as the release. Keep a checked-in copy for development and go install.
set -eu
cd "$(dirname "$0")/.."
out=internal/tmlapp
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export GOWORK=off
cp "$out/run.go" "$tmp/run.go"
cp go.sum "$tmp/go.sum"
{
    printf 'module example.com/tmlapp\n\n'
    grep '^go ' ui/cli/go.mod
    awk '$1 == "tuios.dev/tml" || $1 == "tuios.dev/ui/cli" {print "require", $1, $2}' go.mod
} > "$tmp/go.mod"
(cd "$tmp" && go mod tidy)
cp "$tmp/go.mod" "$out/go.mod.tmpl"
cp "$tmp/go.sum" "$out/go.sum.tmpl"
