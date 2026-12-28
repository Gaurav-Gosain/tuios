#!/usr/bin/env bash
# polish.sh: the fixes after the Android QA of the mobile stack, at phone
# width, with the on-screen keyboard.
#
#   qa/polish.sh [-s SERIAL] [-a APK]
#
# Against a scratch daemon on this computer, as first10.sh, with holds of
# 30 seconds. Each check prints PASS or FAIL, keeps its frame in the output
# folder, and the script goes on; it exits 1 when a check failed.
#
#  1. The tab bar covers no part of Settings, and hides with the keyboard.
#  2. The key bar shows each key whole.
#  3. The app asks for notifications once, after a computer is added, and
#     not when an approval comes while it is in the background.
#  4. A list of waiting agents with no approval above it is "Needs you",
#     and an ended hold keeps its reason after the app starts again.
#
# Each file in qa/mutants/polish-*.patch is a bug it must catch.
# QA_THEME=dark or light sets the appearance.
set -euo pipefail

serial=${ANDROID_SERIAL:-}
apk=""
while getopts "s:a:" o; do
	case $o in
	s) serial=$OPTARG ;;
	a) apk=$OPTARG ;;
	*) echo "usage: $0 [-s SERIAL] [-a APK]" >&2; exit 2 ;;
	esac
done
# shellcheck source-path=SCRIPTDIR source=lib.sh
. "$(dirname "$0")/lib.sh"

ended="No answer in 1 minute. Answer in the terminal."
failed=0
# check MESSAGE COMMAND...: PASS when the command succeeds, else FAIL, and go on.
check() {
	local msg=$1
	shift
	if "$@"; then
		pass "$msg"
	else
		printf 'FAIL %2d  %s\n' "$step" "$msg"
		cp "$out/ui.xml" "$out/fail-$step.xml" 2>/dev/null || true
		failed=1
	fi
}
# boxes TEXT: "x1 y1 x2 y2" of each node with the text, top first.
boxes() {
	tr '>' '\n' <"$out/ui.xml" | grep -F "text=\"$1\"" |
		sed -E 's/.*bounds="\[([0-9]+),([0-9]+)\]\[([0-9]+),([0-9]+)\]".*/\1 \2 \3 \4/' | sort -n -k2 || true
}
# list_bottom: where the scrolled list of the screen ends: the empty view
# that starts lowest under the title, its bottom edge.
list_bottom() {
	tr '>' '\n' <"$out/ui.xml" | grep 'text=""' | grep 'class="android.view.View"' |
		sed -E 's/.*bounds="\[([0-9]+),([0-9]+)\]\[([0-9]+),([0-9]+)\]".*/\2 \4/' |
		awk '$1 > 100 && $2 > max {max = $2} END {print max + 0}'
}
# list_above_tabs: the list ends above the tab bar.
list_above_tabs() {
	local tabs
	tabs=$(boxes Sessions | tail -1 | awk '{print $2}')
	[ -n "$tabs" ] && [ "$(list_bottom)" -gt 0 ] && [ "$(list_bottom)" -le "$tabs" ]
}
keyboard_shown() { adb shell dumpsys input_method | grep -q 'mInputShown=true'; }
# asks_notify: the system's dialog that asks for notifications shows.
asks_notify() { grep -q 'package="com.android.permissioncontroller"\|package="com.google.android.permissioncontroller"' "$out/ui.xml"; }
# whole_keys: no key of the key bar crosses the end of the keys, 8 dp
# before the Keyboard key. The bounds of a node are cut only at the screen's
# edge, so a key behind the Keyboard key starts past that end.
whole_keys() {
	local kb edge k x1 x2 n=0
	kb=$(boxes Keyboard | tail -1)
	[ -n "$kb" ] || return 1
	edge=$(($(echo "$kb" | awk '{print $1}') - 8 * $(adb shell wm density | tr -d '\r' | tail -1 | awk '{print $NF}') / 160))
	for k in esc tab ctrl alt up down left right "^C" home end pgup pgdn Inbox; do
		while read -r x1 _ x2 _; do
			[ -n "$x1" ] && [ "$x2" -gt "$x1" ] || continue
			[ "$x1" -lt "$edge" ] && n=$((n + 1))
			if [ "$x1" -lt "$edge" ] && [ "$x2" -gt $((edge + 2)) ]; then
				echo "cut: $k $x1..$x2, the keys end at $edge"
				return 1
			fi
		done < <(boxes "$k")
	done
	[ "$n" -ge 4 ]
}

step=1
build
daemon "${approvals/hold_seconds = 600/hold_seconds = 30}"
# The emulator has a hardware keyboard: show the on-screen one too.
ime_hw=$(adb shell settings get secure show_ime_with_hard_keyboard | tr -d '\r')
adb shell settings put secure show_ime_with_hard_keyboard 1
polish_cleanup() {
	adb shell settings put secure show_ime_with_hard_keyboard "${ime_hw:-0}" >/dev/null 2>&1 || true
	qa_cleanup
}
trap polish_cleanup EXIT
pass "scratch daemon, holds of 30 s"

step=2
screen_size phone
QA_NOTIFY="Don’t allow" phone_connects
check "the app asks for notifications after the computer is added" [ -n "${notify_asked:-}" ]
pass "the phone connects over SSH"

step=3
approval held
tap "Settings" || fail "open Settings"
see "Copy the key" 10 || fail "Settings shows Copy the key"
shot "$out/1-settings.png"
check "the tab bar covers no part of Settings: the list ends above it" list_above_tabs
tap "Always" || fail "show the key bar always"

step=4
tap "Inbox" || fail "open the Inbox"
see "held" 30 || fail "the Inbox shows held"
tap "Search" || fail "open the search"
end=$(($(date +%s) + 10))
until keyboard_shown; do
	[ "$(date +%s)" -gt "$end" ] && fail "the keyboard shows for the search"
	sleep 1
done
sleep 1
dump
shot "$out/1-search-keyboard.png"
check "the tab bar hides while the keyboard shows" [ -z "$(node Sessions)" ]
hide_keyboard
tap "Cancel" || fail "end the search"
check "the tab bar comes back with the keyboard gone" see Sessions 5

step=5
tap "Sessions" || fail "open Sessions"
see "qa" 30 || fail "Sessions lists the session qa"
tap "qa" || fail "open the session qa"
tap "held" || fail "open the pane held"
see "Pane menu" 10 || fail "the pane opens"
sleep 2
dump
shot "$out/2-keybar.png"
check "the key bar shows each key whole" whole_keys
for _ in 1 2 3; do
	see Sessions 2 && break
	tap Back || break
done

step=6
tap "Inbox" || fail "open the Inbox"
see "$ended" 40 || fail "the hold of held ends"
dump
shot "$out/4-inbox-ended.png"
check "no Also waiting with nothing above it" [ -z "$(node "Also waiting")" ]
check "the ended hold is under Needs you" see "Needs you" 3

step=7
adb shell input keyevent KEYCODE_HOME
sleep 3
approval fresh
sleep 10
adb shell am start -n "$pkg/$act" >/dev/null
sleep 4
dump
shot "$out/3-resume.png"
check "no notification dialog when an approval comes while the app is away" eval '! asks_notify'
for _ in 1 2 3; do
	asks_notify || break
	tap "Don’t allow" || true
	sleep 2
	dump
done
# End fresh, so that only held has an ended hold at the restart.
for p in $(pgrep -f "$dir/approve.sh fresh"); do
	pkill -TERM -P "$p" || true
	kill "$p" || true
done
gone "fresh" 15 || fail "fresh leaves the Inbox"

step=8
adb shell am force-stop "$pkg"
adb shell am start -W -n "$pkg/$act" >/dev/null
tap "Inbox" || fail "open the Inbox after the restart"
see "held" 30 || fail "the Inbox shows held after the restart"
dump
shot "$out/4-restart.png"
check "the ended hold keeps its reason after the restart" see "$ended" 10

echo "done in $(($(date +%s) - started)) s"
[ "$failed" = 0 ] || { echo "kept: $out"; exit 1; }
echo "all checks pass"
