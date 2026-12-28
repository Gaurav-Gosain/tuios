#!/usr/bin/env bash
# push.sh: notifications while the app is closed, by Web Push through
# UnifiedPush (W7, N3), on an Android emulator against a scratch tuios
# daemon on this computer.
#
#   qa/push.sh [-s SERIAL] [-a APK] [-d DIST_APK]
#
# The distributor is qa/updist, a UnifiedPush distributor for tests: its
# push server listens on 127.0.0.1:18090 of the device, and adb forward
# makes the same address reach it from this computer. The daemon sends to
# it with [notify.webpush] allow_insecure. The script builds it when -d is
# not given.
#
#  1. With "Also while the app is closed" on, the phone registers with the
#     computer, and Settings says so.
#  2. The app does not run. An approval comes: Android starts the app
#     without a window, the app decrypts the push and shows the
#     notification, with Allow once and Reject.
#  3. Reject on the notification reaches the hook.
#  4. A second approval comes while the app does not run, and its pane
#     closes on the computer while the app again does not run: the close
#     push removes the notification.
#  5. A risky approval that comes twice is one notification without Allow
#     once, and its close push removes it.
#  6. With content_free = true, the notification has a count and no command.
#  7. With the setting off, the computer has no phone registered.
#
# Each file in qa/mutants/push-*.patch is a bug it must catch.
set -euo pipefail

serial=${ANDROID_SERIAL:-}
apk=""
dist=""
while getopts "s:a:d:" o; do
	case $o in
	s) serial=$OPTARG ;;
	a) apk=$OPTARG ;;
	d) dist=$OPTARG ;;
	*) echo "usage: $0 [-s SERIAL] [-a APK] [-d DIST_APK]" >&2; exit 2 ;;
	esac
done
# shellcheck source-path=SCRIPTDIR source=lib.sh
. "$(dirname "$0")/lib.sh"

dpkg=dev.tuios.qa.updist
push_cleanup() {
	adb logcat -d 2>/dev/null | grep -E 'push:|notify:|updist' >"$out/push-log.txt" || true
	adb forward --remove tcp:18090 >/dev/null 2>&1 || true
	qa_cleanup
}
trap push_cleanup EXIT

# shade_has TEXT [SECONDS]: wait until a notification in the shade has the text.
shade_has() {
	local end=$(($(date +%s) + ${2:-30}))
	while [ "$(date +%s)" -le "$end" ]; do
		if adb shell dumpsys notification --noredact 2>/dev/null | grep -q "android.title=.*$1\|android.text=.*$1"; then
			return 0
		fi
		sleep 1
	done
	return 1
}
# shade_lacks TEXT [SECONDS]: wait until no notification has the text.
shade_lacks() {
	local end=$(($(date +%s) + ${2:-30}))
	while [ "$(date +%s)" -le "$end" ]; do
		if ! adb shell dumpsys notification --noredact 2>/dev/null | grep -q "android.title=.*$1\|android.text=.*$1"; then
			return 0
		fi
		sleep 1
	done
	return 1
}
app_runs() { [ -n "$(adb shell pidof "$pkg" | tr -d '\r')" ]; }
# closed: the app leaves the screen and its process ends, as Android ends
# an app in the background. It is not force-stopped, which would also stop
# its receivers.
closed() {
	adb shell input keyevent KEYCODE_HOME
	sleep 2
	# am kill ends only a process Android counts as cached: try again
	# while the app still finishes work, such as an answer it sends.
	local end=$(($(date +%s) + 30))
	while app_runs; do
		[ "$(date +%s)" -gt "$end" ] && return 1
		adb shell am kill "$pkg"
		sleep 1
	done
}
# phones: the phones the daemon pushes to.
phones() { tuios notify push ls 2>/dev/null || true; }

step=1
build
if [ -z "$dist" ]; then
	dist=$dir/updist.apk
	"$here/qa/updist/build.sh" "$dist" >/dev/null || fail "build the test distributor"
fi
adb install -r "$dist" >/dev/null || fail "install the test distributor"
adb shell am start -W -n "$dpkg/.Main" >/dev/null
adb forward tcp:18090 tcp:18090 >/dev/null || fail "forward the distributor's port"
daemon "$approvals
[notify.webpush]
allow_insecure = true"
adb logcat -c
phone_connects
tap "Settings" || fail "open Settings"
see "Also while the app is closed" 10 || fail "Settings shows the push setting"
tap "Also while the app is closed" || fail "turn on push"
notify_answer
end=$(($(date +%s) + 40))
until phones | grep -q "phone-"; do
	[ "$(date +%s)" -gt "$end" ] && fail "the phone registers with the computer"
	sleep 1
done
see "Notifications come through QA push from 10.0.2.2." 20 || fail "Settings says where the pushes come through"
shot "$out/1-settings-push.png"
pass "the phone registers for pushes"

step=2
closed || fail "the app process ends"
approval auth
shade_has "auth\|Run" 40 || fail "the notification of the approval shows"
adb shell cmd statusbar expand-notifications
sleep 2
dump
shot "$out/2-shade-approval.png"
see "Reject" 5 || fail "the notification has Reject"
see "Allow once" 2 || fail "the notification has Allow once"
see "Reject with reason" 2 || fail "the notification has Reject with reason"
pass "a push with the app closed shows the approval"

step=3
tap "Reject" || fail "tap Reject"
ans=$(answer auth 30) || fail "the hook gets an answer"
echo "$ans" | grep -q '"deny"' || fail "the hook gets deny: $ans"
adb shell cmd statusbar collapse
pass "Reject on the notification reaches the hook"

step=4
closed || fail "the app process ends again"
approval desk
shade_has "desk" 40 || fail "the notification of the second approval shows"
# The push started the app, and its link would see the pane close too:
# end it again, so that only the close push can remove the notification.
closed || fail "the app process ends after the push"
adb shell cmd statusbar expand-notifications
sleep 2
shot "$out/3-shade-before-close.png"
adb shell cmd statusbar collapse
tuios close-window -s qa desk >/dev/null || fail "close the pane desk"
shade_lacks "desk" 30 || fail "the close push removes the notification"
adb shell cmd statusbar expand-notifications
sleep 2
shot "$out/4-shade-after-close.png"
adb shell cmd statusbar collapse
pass "a close push removes the notification"

# notes TEXT: how many notifications of the app have the text.
notes() {
	adb shell dumpsys notification --noredact 2>/dev/null | grep -c "android.title=.*$1\|android.text=.*$1" || true
}

step=5
closed || fail "the app process ends before the risky approval"
approval clean "rm -rf build"
shade_has "risk rule" 40 || fail "the notification of the risky approval shows"
adb shell cmd statusbar expand-notifications
sleep 2
dump
shot "$out/5-shade-risky.png"
see "Reject with reason" 5 || fail "the notification has Reject with reason"
[ -z "$(node "Allow once")" ] || fail "a risky approval has no Allow once"
[ "$(notes "risk rule")" = 1 ] || fail "a risky approval is one notification"
adb shell cmd statusbar collapse
closed || fail "the app process ends after the risky approval"
tuios close-window -s qa clean >/dev/null || fail "close the pane clean"
shade_lacks "risk rule" 30 || fail "the close push removes the risky approval"
pass "a risky approval is refused only"

step=6
closed || fail "the app process ends before the count"
echo "content_free = true" >>"$XDG_CONFIG_HOME/tuios/config.toml"
tuios config apply >/dev/null || fail "apply content_free"
approval count
shade_has "Agents need you" 40 || fail "the notification with a count shows"
[ "$(notes "go test")" = 0 ] || fail "the notification with a count has no command"
tuios close-window -s qa count >/dev/null || fail "close the pane count"
shade_lacks "Agents need you" 30 || fail "the close push removes the count"
pass "count only notifications have no command"

step=7
adb shell am start -W -n "$pkg/$act" >/dev/null
tap "Settings" || fail "open Settings"
tap "Also while the app is closed" || fail "turn off push"
end=$(($(date +%s) + 30))
while phones | grep -q "phone-"; do
	[ "$(date +%s)" -gt "$end" ] && fail "the computer forgets the phone"
	sleep 1
done
shot "$out/7-settings-off.png"
pass "with push off the computer has no phone"

echo "done in $(($(date +%s) - started)) s"
echo "all checks pass"
