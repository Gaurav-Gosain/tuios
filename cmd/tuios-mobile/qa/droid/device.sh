#!/usr/bin/env bash
# device.sh FOLDER SERIAL quick|full|undo: runs the walk on a real device that a
# person lends. lent.go says what the walk may do there. FOLDER holds tuios.apk
# with the package dev.tuios.mobile.qa, and tuios, devhost and walk for this
# computer, and repo with the files of the repository that the walk shows.
# Pictures and the report go to FOLDER/shots.
#
# "undo" puts a device back that was unplugged in the middle of a walk.
set -uo pipefail
folder=$(cd "${1:?name the folder with the builds}" && pwd) || exit 1
serial=${2:?name the serial of the device}
part=${3:-quick}
adb=${TUIOS_ADB:-$(command -v adb || echo /opt/homebrew/bin/adb)}
undo=$folder/undo.txt

put_back() {
	[ -f "$undo" ] || return 0
	while read -r -a words; do
		case "${words[*]}" in
		"uninstall dev.tuios.mobile.qa" | "shell settings put "* | "shell settings delete "*) ;;
		*) continue ;;
		esac
		"$adb" -s "$serial" "${words[@]}" </dev/null || echo "not done: ${words[*]}"
	done <"$undo"
	if [ "$("$adb" -s "$serial" get-state 2>/dev/null)" = device ]; then
		rm -f "$undo"
		echo "The device is as it was."
	else
		echo "The device does not answer. Connect it and run: $0 $folder $serial undo"
		return 1
	fi
}

case $part in
undo) put_back; exit ;;
quick | full) ;;
*) echo "say quick, full or undo"; exit 2 ;;
esac
[ "$("$adb" -s "$serial" get-state 2>/dev/null)" = device ] || { echo "no device with that serial"; exit 1; }
[ -f "$undo" ] && { echo "An earlier walk did not end well. Run: $0 $folder $serial undo"; exit 1; }
shots=$folder/shots/$(date +%m%d-%H%M%S)-$part
mkdir -p "$shots"
export ANDROID_SERIAL=$serial TUIOS_ADB=$adb TUIOS_LENT=1 TUIOS_LENT_UNDO=$undo TUIOS_WALK=$part TUIOS_DEVICE=tablet TUIOS_SHOTS=$shots
export TUIOS_APK=$folder/tuios.apk TUIOS_BIN=$folder/tuios TUIOS_DEVHOST=$folder/devhost TUIOS_REPO=$folder/repo
trap : INT TERM HUP
"$folder/walk" -test.v -test.run '^TestWalk$' -test.timeout 45m >"$shots/walk.log" 2>&1 &
walk=$!
trap 'kill -TERM $walk 2>/dev/null' INT TERM HUP
while kill -0 $walk 2>/dev/null; do wait $walk; done
wait $walk
code=$?
put_back
cat "$shots/report.md" 2>/dev/null
echo "$shots"
exit $code
