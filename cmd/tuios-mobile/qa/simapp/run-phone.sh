#!/usr/bin/env bash
# run-phone.sh [TEST]: builds a test app, puts it on an iPhone on the cable and runs
# the tests of qa/simapp for a phone, TestPhone by default. At the end the script
# removes the app, its files and its key. "run-phone.sh build" only builds and signs,
# and leaves the phone alone. "run-phone.sh install" also puts the app on the phone
# and stops there: the first time, iOS runs it only after the person trusts the
# developer in Settings, and it shows this only when an app is there. The next run
# goes on with this app and removes it.
#
# The test app is tuios-qa, dev.tuios.mobile.qa. It has its own folder and its own key
# (the Keychain keeps them by identifier), so the tuios of the person stays as it is.
# The script refuses the identifier of tuios. A free account can make 10 identifiers
# in 7 days, and the test app takes two.
#
# It takes from the environment, and from no file:
#   DEVELOPER_DIR   Contents/Developer of an Xcode with a signed-in Apple Account
#   TUIOS_TEAM      the ID of the team, also a Personal Team
#   TUIOS_PHONE     the UDID of the iPhone: xcrun devicectl list devices
#   TUIOS_APP_ID    the identifier of the test app, dev.tuios.mobile.qa by default
#   TUIOS_PHONE_HOST  the address of this Mac that the phone reaches
#
# Xcode makes the profiles, and a free account can have them: the test app asks for
# no capability. The SSH server of the test listens on TUIOS_PHONE_HOST only and
# takes the key of this app only. It gives no shell: it leads to the daemon of the
# test, where the app may only list. Both end with the test, also when the test is
# killed, and after 30 minutes at the latest.
set -euo pipefail
test=${1:-TestPhone}
for name in DEVELOPER_DIR TUIOS_TEAM TUIOS_PHONE TUIOS_PHONE_HOST; do
	if [ -z "${!name:-}" ]; then
		echo "run-phone.sh: set $name" >&2
		exit 2
	fi
done
: "${TUIOS_APP_ID:=dev.tuios.mobile.qa}"
if [ "$TUIOS_APP_ID" = "$(plutil -extract identifier raw "$(dirname "$0")/../../mygo.json")" ]; then
	echo "run-phone.sh: $TUIOS_APP_ID is the tuios of the person, and a test never touches it" >&2
	exit 2
fi
export DEVELOPER_DIR TUIOS_APP_ID TUIOS_PHONE TUIOS_PHONE_HOST GOWORK=off TUIOS_PHONE_APP="$TUIOS_APP_ID" TUIOS_PHONE_FILES=tuios-qa
cd "$(dirname "$0")/../.."
out=$PWD/dist/phone ours=$PWD/dist/phone-has-the-test-app
rm -rf "$out"
mkdir -p "$out"

echo "run-phone.sh: Xcode makes the profiles for $TUIOS_APP_ID"
xcodebuild build -quiet -project qa/simapp/phone/Phone.xcodeproj -scheme Phone -configuration Debug -destination "id=$TUIOS_PHONE" \
	-allowProvisioningUpdates -allowProvisioningDeviceRegistration -derivedDataPath "$out/profiles" \
	DEVELOPMENT_TEAM="$TUIOS_TEAM" TUIOS_APP_ID="$TUIOS_APP_ID"

APP_ID=$TUIOS_APP_ID livecard/widget/build.sh iphoneos
jq --arg id "$TUIOS_APP_ID" --arg team "$TUIOS_TEAM" '
	.name = "tuios-qa" | .slug = "tuios-qa" | .identifier = $id | .main = "../.." | .out = "." | .icon = "../../" + .icon
	| .ios.team = $team | .ios.distribution = "development" | .ios.darkIcon = "../../" + .ios.darkIcon
	| .ios.extensions[0].path = "../TuiosCard.appex" | del(.urlSchemes, .fileAssociations)' mygo.json >"$out/mygo.json"
cp -R resources "$out/resources"
GOFLAGS=-tags=devicetest nice -n 10 go tool mygo build -platform ios "$out"
ditto -x -k "$out"/ios-arm64/*.ipa "$out/ipa"
app=$(ls -d "$out"/ipa/Payload/*.app)
(cd ../.. && nice -n 10 go run ./scripts/deferoverlay &&
	GOFLAGS="$(scripts/goflags.sh)" nice -n 10 go build -overlay=.dev/overlay/overlay.json -p 4 -o "$out/tuios" ./cmd/tuios)

if [ "$test" = build ]; then
	echo "run-phone.sh: $app is signed"
	exit
fi
if [ ! -f "$ours" ] && xcrun devicectl device info apps --device "$TUIOS_PHONE" --bundle-id "$TUIOS_APP_ID" 2>/dev/null | grep -q "$TUIOS_APP_ID"; then
	echo "run-phone.sh: $TUIOS_APP_ID is on this phone already, and the test would remove it" >&2
	exit 1
fi

clean() {
	xcrun devicectl device process launch --device "$TUIOS_PHONE" --terminate-existing --console \
		--environment-variables '{"TUIOS_FORGET_KEY": "1"}' "$TUIOS_APP_ID" 2>&1 | grep 'the key is forgotten' ||
		echo "run-phone.sh: the key of the test app may still be in the Keychain of the phone" >&2
	xcrun devicectl device uninstall app --device "$TUIOS_PHONE" "$TUIOS_APP_ID" >/dev/null &&
		rm -f "$ours" && echo "run-phone.sh: the test app is gone from the phone"
}
touch "$ours"
xcrun devicectl device install app --device "$TUIOS_PHONE" "$app"
if [ "$test" = install ]; then exit; fi
trap clean EXIT
TUIOS_BIN="$out/tuios" nice -n 10 go test -p 4 -count=1 -timeout 20m -run "$test" -v ./qa/simapp 2>&1 | tee "$out/log.txt"
