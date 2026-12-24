#!/usr/bin/env bash
# Build both revisions in one process. Only the executable and corpus enter the sandbox.
set -euo pipefail
cd "$(dirname "$0")"
work=$(mktemp -d)
trap 'rm -r "$work"' EXIT
mkdir "$work/old" "$work/bench"
git -C ../.. archive "${1:-5e93a3cf1}:glint" | tar -C "$work/old" -xf -
sed -i '1c module local/old' "$work/old/go.mod"
cp go.mod go.sum ./*_test.go _paired/paired_linux_test.go "$work/bench/"
export GOWORK=off CGO_ENABLED=0
root=$(realpath ..)
(
 cd "$work/bench"
 go mod edit -module=local/pair -replace="tuios.dev/glint=$root" \
  -require=local/old@v0.0.0 -replace=local/old=../old
 nice -n 10 taskset -c 0-7 go test -tags crayon -c -o "$work/test" .
)
nice -n 10 taskset -c "${CPU:-3}" bwrap --unshare-all --die-with-parent --clearenv \
 --setenv GOMAXPROCS 1 --setenv LANGS "${LANGS:-}" --ro-bind "$work/test" /test \
 --ro-bind "$PWD/_corpus" /_corpus --dev /dev --proc /proc --tmpfs /tmp \
 /test -test.run '^TestPaired$' -test.v
