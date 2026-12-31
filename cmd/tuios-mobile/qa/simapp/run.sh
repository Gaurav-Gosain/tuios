#!/usr/bin/env bash
# run.sh DEVICE [TEST]: builds the app for the iOS simulator and runs qa/simapp
# on this Mac, as run.sh iPhone ShowsWork. DEVICE is iPhone or iPad, and TEST is a
# pattern for the names of the tests. DEVELOPER_DIR names the Xcode, so
# xcode-select stays as it is. The simulator has a device of its own, "tuios
# iPhone" or "tuios iPad", no window and no sound. OUT gets the pictures and the log, and
# BUILD=no uses the last build.
set -euo pipefail
device=${1:?run.sh iPhone or iPad, and a pattern for the tests}
test=${2:-Tuios}
: "${DEVELOPER_DIR:?set DEVELOPER_DIR to Contents/Developer of an Xcode}"
export DEVELOPER_DIR GOWORK=off
case $device in
iPhone) kind='iPhone 17 Pro' ;;
iPad) kind='iPad Pro 13-inch' ;;
*)
	echo "run.sh: no device $device" >&2
	exit 2
	;;
esac
xcrun --sdk iphonesimulator --show-sdk-version >/dev/null || {
	echo "run.sh: $DEVELOPER_DIR has no SDK for the iOS simulator" >&2
	exit 1
}
free=$(df -g /System/Volumes/Data | awk 'END { print $4 }')
if ((free < ${FREE_GB:=46})); then
	echo "run.sh: $free GB are free, and it needs $FREE_GB" >&2
	exit 1
fi
cd "$(dirname "$0")/../.."
out=${OUT:-$PWD/dist/simapp}
mkdir -p "$out"

id=$(xcrun simctl list devices available -j | jq -r --arg name "tuios $device" '[.devices[][] | select(.name == $name)][0].udid // empty')
if [ -z "$id" ]; then
	type=$(xcrun simctl list devicetypes -j | jq -r --arg kind "$kind" '[.devicetypes[] | select(.name | startswith($kind))][-1].identifier // empty')
	runtime=$(xcrun simctl list runtimes available -j | jq -r '[.runtimes[] | select(.platform == "iOS")] | max_by(.version | split(".") | map(tonumber)).identifier // empty')
	if [ -z "$type" ] || [ -z "$runtime" ]; then
		echo "run.sh: this Xcode has no $kind or no iOS to run in the simulator" >&2
		exit 1
	fi
	id=$(xcrun simctl create "tuios $device" "$type" "$runtime")
fi

if [ "${BUILD:-yes}" != no ]; then
	livecard/widget/build.sh iphonesimulator
	nice -n 10 go tool mygo build -debug -platform ios/simulator .
	nice -n 10 xcodebuild build-for-testing -quiet -project qa/simapp/robot/Robot.xcodeproj -scheme Robot \
		-destination 'generic/platform=iOS Simulator' -derivedDataPath dist/robot
	(cd ../.. && nice -n 10 go run ./scripts/deferoverlay &&
		GOFLAGS="$(scripts/goflags.sh)" nice -n 10 go build -overlay=.dev/overlay/overlay.json -p 4 -o "$out/tuios" ./cmd/tuios)
fi
TUIOS_APP=$(ls -d "$PWD"/dist/ios-simulator/*.app)
TUIOS_XCTESTRUN=$(ls "$PWD"/dist/robot/Build/Products/*.xctestrun)
export TUIOS_APP TUIOS_XCTESTRUN TUIOS_BIN="$out/tuios" TUIOS_SIM="$device" TUIOS_SIM_ID="$id" TUIOS_SHOTS="$out/shots"

trap 'xcrun simctl shutdown "$id" 2>/dev/null || true' EXIT
xcrun simctl boot "$id" 2>/dev/null || true
xcrun simctl bootstatus "$id" >/dev/null
for verb in disable bootout; do
	xcrun simctl spawn "$id" launchctl "$verb" system/com.apple.audio.systemsoundserver-simd 2>/dev/null || true
done
if xcrun simctl spawn "$id" launchctl print system/com.apple.audio.systemsoundserver-simd 2>/dev/null | grep -q 'state = running' ||
	pmset -g assertions | grep -q iOSSimulatorAudioDevice; then
	echo "run.sh: the simulator can still make a sound, so nothing runs" >&2
	exit 1
fi
nice -n 10 go test -p 4 -count=1 -timeout 35m -run "$test" -v ./qa/simapp 2>&1 | tee "$out/log.txt"
