#!/usr/bin/env bash
# run-phone.sh [TEST]: builds a test app, puts it on an iPhone on the cable and runs
# the tests of qa/simapp for a phone, TestPhone by default. The app has an
# identifier of its own, so a tuios on the phone stays as it is. At the end the
# script removes the app, its files and its key.
#
# It takes from the environment, and from no file:
#   DEVELOPER_DIR   Contents/Developer of an Xcode with a signed-in Apple Account
#   TUIOS_TEAM      the ID of the team, also a Personal Team
#   TUIOS_PHONE     the UDID of the iPhone: xcrun devicectl list devices
#   TUIOS_APP_ID    the identifier of the test app, dev.tuios.mobile.test by default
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
: "${TUIOS_APP_ID:=dev.tuios.mobile.test}"
export DEVELOPER_DIR TUIOS_APP_ID TUIOS_PHONE TUIOS_PHONE_HOST GOWORK=off TUIOS_PHONE_APP="$TUIOS_APP_ID" TUIOS_PHONE_FILES=tuios-test
cd "$(dirname "$0")/../.."
out=$PWD/dist/phone
rm -rf "$out"
mkdir -p "$out"

echo "run-phone.sh: Xcode makes the profiles for $TUIOS_APP_ID"
xcodebuild build -quiet -project qa/simapp/phone/Phone.xcodeproj -target Phone -configuration Debug -allowProvisioningUpdates \
	SYMROOT="$out/profiles" OBJROOT="$out/profiles" DEVELOPMENT_TEAM="$TUIOS_TEAM" TUIOS_APP_ID="$TUIOS_APP_ID"

APP_ID=$TUIOS_APP_ID livecard/widget/build.sh iphoneos
jq --arg id "$TUIOS_APP_ID" --arg team "$TUIOS_TEAM" '
	.name = "tuios-test" | .slug = "tuios-test" | .identifier = $id | .main = "../.." | .out = "." | .icon = "../../" + .icon
	| .ios.team = $team | .ios.distribution = "development" | .ios.darkIcon = "../../" + .ios.darkIcon
	| .ios.extensions[0].path = "../TuiosCard.appex" | del(.urlSchemes, .fileAssociations)' mygo.json >"$out/mygo.json"
GOFLAGS=-tags=devicetest nice -n 10 go tool mygo build -platform ios "$out"
ditto -x -k "$out"/ios-arm64/*.ipa "$out/ipa"
app=$(ls -d "$out"/ipa/Payload/*.app)
(cd ../.. && GOFLAGS="$(scripts/goflags.sh)" nice -n 10 go build -p 4 -o "$out/tuios" ./cmd/tuios)

clean() {
	xcrun devicectl device process launch --device "$TUIOS_PHONE" --terminate-existing --console \
		--environment-variables '{"TUIOS_FORGET_KEY": "1"}' "$TUIOS_APP_ID" 2>&1 | grep 'the key is forgotten' ||
		echo "run-phone.sh: the key of the test app may still be in the Keychain of the phone" >&2
	xcrun devicectl device uninstall app --device "$TUIOS_PHONE" "$TUIOS_APP_ID" >/dev/null &&
		echo "run-phone.sh: the test app is gone from the phone"
}
xcrun devicectl device install app --device "$TUIOS_PHONE" "$app"
trap clean EXIT
TUIOS_BIN="$out/tuios" nice -n 10 go test -p 4 -count=1 -timeout 20m -run "$test" -v ./qa/simapp 2>&1 | tee "$out/log.txt"
