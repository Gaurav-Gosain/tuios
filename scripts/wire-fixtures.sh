#!/usr/bin/env bash
# wire-fixtures.sh VERSION
#
# Records the daemon wire of this checkout as the fixtures of release VERSION,
# into internal/session/testdata/wire/VERSION.json. Run it on the commit that
# adds docs/release-notes/VERSION.md, before the tag, and commit the file
# with the release notes. TestWireFixturesOfEveryRelease then replays the
# file against every later build.
#
# A recorded release is history: the script refuses to write over one.
set -euo pipefail
version=${1:?usage: wire-fixtures.sh vX.Y.Z}
case $version in v[0-9]*.[0-9]*.[0-9]*) ;; *)
	echo "version must look like v1.2.3: $version" >&2
	exit 2
	;;
esac
cd "$(git rev-parse --show-toplevel)"
out=internal/session/testdata/wire/$version.json
if [ -e "$out" ]; then
	echo "$out exists. Record a new version instead." >&2
	exit 1
fi
TUIOS_WIRE_RECORD=$version go test -count=1 -run '^TestRecordWireFixtures$' -v ./internal/session/ |
	grep -E '^\s+wire_fixtures_test\.go|^(ok|FAIL|---)' || true
[ -e "$out" ] || {
	echo "recording failed: $out was not written" >&2
	exit 1
}
go test -count=1 -run '^TestWireFixturesOfEveryRelease$' ./internal/session/
echo "recorded $out ($(wc -c <"$out") bytes)"
