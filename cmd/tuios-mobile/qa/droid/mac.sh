#!/usr/bin/env bash
# mac.sh FOLDER phone|tablet quick|full: runs the walk on an Android emulator of
# this Mac, without a window and without sound, and takes the emulator away
# again. FOLDER holds tuios.apk with the package dev.tuios.mobile for arm64, and
# tuios, devhost, walk and repo as for device.sh. The emulator has a serial of
# its own, so a device on the cable is never touched. It does not start while
# the Mac is short of memory.
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
folder=$(cd "${1:?name the folder with the builds}" && pwd) || exit 1
kind=${2:-phone} part=${3:-quick}
export ANDROID_HOME=${ANDROID_HOME:-$HOME/.cache/android-sdk} QA_PORT=${QA_PORT:-5584} QA_CORES=2 QA_RAM=2048
export ANDROID_SERIAL=emulator-$QA_PORT
export PATH=$ANDROID_HOME/platform-tools:$PATH
free=$(memory_pressure | awk '/free percentage/ { print int($NF) }')
[ "${free:-0}" -ge "${QA_MIN_FREE:-35}" ] || { echo "The Mac has ${free:-?} percent of its memory free. The walk needs 35."; exit 75; }
runs() { [[ $(adb devices) == *"$ANDROID_SERIAL"* ]]; }
runs && { echo "$ANDROID_SERIAL runs already"; exit 1; }
work=$(mktemp -d "${TMPDIR:-/tmp}/tuios-emulator.XXXXXX") || exit 1
export ANDROID_AVD_HOME=$work/avd RUNNER_TEMP=$work
shots=$folder/shots/$(date +%m%d-%H%M%S)-$kind-$part
mkdir -p "$shots"

# shellcheck disable=SC2329
finish() {
	adb emu kill >/dev/null 2>&1
	for _ in $(seq 20); do
		runs || break
		sleep 1
	done
	cp "$work"/emulator*.log "$shots/" 2>/dev/null
	rm -rf "$work"
}
trap finish EXIT
trap 'exit 130' INT TERM HUP

"$here/emulator.sh" "$kind" || exit 1
export TUIOS_WALK=$part TUIOS_DEVICE=$kind TUIOS_SHOTS=$shots
export TUIOS_APK=$folder/tuios.apk TUIOS_BIN=$folder/tuios TUIOS_DEVHOST=$folder/devhost TUIOS_REPO=$folder/repo
"$folder/walk" -test.v -test.run '^TestWalk$' -test.timeout 45m >"$shots/walk.log" 2>&1 &
wait $!
code=$?
cat "$shots/report.md" 2>/dev/null
echo "$shots"
exit $code
