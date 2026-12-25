#!/usr/bin/env bash
# Check the pinned release before using it. Keep the download in this
# branch of the parallel group so an outage cannot skip either SDK.
set -euo pipefail
if [[ $OLD_HIT != true ]]; then
	(
		dir="$RUNNER_TEMP/old"
		mkdir -p "$dir"
		cd "$dir"
		url="https://github.com/Gaurav-Gosain/tuios/releases/download/v$OLD_VERSION"
		archive="tuios_${OLD_VERSION}_Linux_x86_64.tar.gz"
		curl -fsSL --retry 3 -o "$archive" "$url/$archive"
		curl -fsSL --retry 3 -o checksums.txt "$url/checksums.txt"
		grep " $archive\$" checksums.txt | sha256sum -c -
		echo "$OLD_SHA256  $archive" | sha256sum -c -
		tar -xzf "$archive" tuios
	)
fi
# The default group runs both old-client cases and both daemon pairings.
export MIXED_LOGS="$RUNNER_TEMP/mixed-logs"
exec scripts/e2e-mixed-versions.sh "$TUIOS_E2E_BIN" "$RUNNER_TEMP/old/tuios"
