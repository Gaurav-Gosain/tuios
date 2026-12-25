#!/usr/bin/env bash
# cards.sh: shows each demo card on the emulator, takes its picture in the
# shade, over the home screen and on the lock screen, and presses Reject. It
# fails when Android does not promote the card, when the buttons are not on the
# screen, when a press does not reach Go, or when the lock screen lacks the card.
set -uo pipefail
out=${TUIOS_SHOTS:?}
mkdir -p "$out"
app=dev.tuios.mobile
bad=0
say() { echo "$*" | tee -a "$out/report.md"; }
fail() { bad=$((bad + 1)); say "FAIL: $*"; }
shot() { adb exec-out screencap -p >"$out/$1.png"; }
card() {
	local got end=$((SECONDS + 60))
	while [ $SECONDS -lt $end ]; do
		got=''
		if exec 3<>/dev/tcp/127.0.0.1/7391; then
			echo "$1" >&3
			read -r -t 10 got <&3 || true
			exec 3>&-
		fi 2>/dev/null
		case $got in
		"$1 <nil>") return 0 ;;
		"$1 "*) fail "$got"; return 1 ;;
		esac
		sleep 1
	done
	fail "$1: the demo does not reply"
	return 1
}
screen() {
	for _ in 1 2 3 4; do
		adb shell rm -f /sdcard/ui.xml
		adb shell uiautomator dump /sdcard/ui.xml >/dev/null 2>&1
		adb exec-out cat /sdcard/ui.xml >"$out/$1.xml" 2>/dev/null
		grep -q '<node' "$out/$1.xml" && return 0
		sleep 1
	done
	fail "$1: the screen cannot be read"
	return 1
}
# where FILE TEXT prints the middle of the first node on the screen that has TEXT.
where() {
	python3 - "$out/$1.xml" "$2" <<'EOF'
import re, sys, xml.etree.ElementTree as E
for n in E.parse(sys.argv[1]).iter("node"):
    if sys.argv[2].lower() in (n.get("text") or "").lower():
        a, b, c, d = map(int, re.findall(r"-?\d+", n.get("bounds")))
        if c - a > 8 and d - b > 8:
            print((a + c) // 2, (b + d) // 2)
            sys.exit(0)
sys.exit(1)
EOF
}
has() { where "$1" "$2" >/dev/null || fail "$1: \"$2\" is not on the screen"; }
lacks() { where "$1" "$2" >/dev/null && fail "$1: \"$2\" is on the screen"; return 0; }
promoted() {
	adb shell dumpsys notification --noredact >"$out/$1-notification.txt"
	grep "pkg=$app" "$out/$1-notification.txt" >/dev/null || fail "$1: there is no card"
	awk -v app="pkg=$app" '/NotificationRecord\(/ { mine = index($0, app) } mine && /flags=/' "$out/$1-notification.txt" | grep PROMOTED_ONGOING >/dev/null || fail "$1: Android does not promote the card"
}
press() {
	local was at
	was=$(grep -c "live card: $2" "$out/logcat.txt")
	card task-asks
	sleep 3
	screen "press-$2"
	at=$(where "press-$2" "$1") || { fail "press: there is no $1"; return; }
	adb shell input tap $at
	sleep 4
	shot "press-$2-after"
	if [ "$(grep -c "live card: $2" "$out/logcat.txt")" -gt "$was" ]; then say "ok: the press on $1 reached Go"; else fail "the press on $1 did not reach Go"; fi
}
open() { adb shell cmd statusbar expand-notifications; sleep 2; }
home() { adb shell cmd statusbar collapse; adb shell input keyevent KEYCODE_HOME; sleep 2; }

say "Android $(adb shell getprop ro.build.version.release | tr -d '\r'), $(adb shell getprop ro.build.version.sdk_full | tr -d '\r'), $(adb shell getprop ro.build.id | tr -d '\r')"
adb install -r -g "$TUIOS_APK" || exit 1
adb logcat -G 16M
adb logcat -c
adb logcat -v time >"$out/logcat.txt" &
logs=$!
adb forward tcp:7391 tcp:7391
adb shell am start -W -n $app/dev.mygo.MyGoActivity
sleep 8
all="task-work list-work tilly-work task-asks task-three task-long list-asks tilly-asks who-asks task-lost list-seven task-seven task-done list-done tilly-done"
home
if card task-work; then
	sleep 3
	shot home-task-work
	card task-asks
	sleep 1.5
	shot home-task-asks-calls
	sleep 9
	shot home-task-asks
	card list-work
	sleep 3
	shot home-list-work
fi
for look in light dark large; do
	case $look in
	light) adb shell cmd uimode night no ;;
	dark) adb shell cmd uimode night yes ;;
	large) adb shell cmd uimode night no; adb shell settings put system font_scale 2.0 ;;
	esac
	sleep 3
	open
	for c in $all; do
		card "$c" || continue
		sleep 2
		[ "$c" != task-three ] || sleep 12
		shot "shade-$look-$c"
		[ $look = light ] || continue
		promoted "$c"
		case $c in
		task-long) screen "$c"; has "$c" Reject; lacks "$c" "Allow once"; has "$c" "Open tuios to read all of it" ;;
		task-three) screen "$c"; has "$c" "Allow once"; has "$c" "-tags integration" ;;
		*-asks) screen "$c"; has "$c" Reject; has "$c" "Allow once"; has "$c" "git push origin billing-split" ;;
		*) screen "$c"; has "$c" billing-split; lacks "$c" "Allow once" ;;
		esac
	done
done
adb shell settings put system font_scale 1.0
sleep 3
home
open
press Reject deny
open
press "Allow once" allow
home
adb shell settings put secure accessibility_interactive_ui_timeout_ms 30000
for c in task-asks task-three; do
	card task-work
	sleep 3
	card $c
	sleep 2
	shot "heads-up-$c"
	adb shell uiautomator dump --windows /sdcard/up.xml >"$out/heads-up-$c.txt" 2>&1
	adb exec-out cat /sdcard/up.xml >"$out/heads-up-$c.xml" 2>/dev/null
	has "heads-up-$c" Reject
	case $c in
	task-asks) has "heads-up-$c" "Allow once"; has "heads-up-$c" "git push origin billing-split" ;;
	task-three) lacks "heads-up-$c" "Allow once" ;;
	esac
	sleep 40
done
open
screen three-later && has three-later "Allow once"
shot three-later
home
adb shell locksettings set-disabled false
adb shell locksettings set-pin 1111
adb shell svc power stayon false
for c in task-work list-work task-asks who-asks; do
	card "$c" || continue
	adb shell input keyevent KEYCODE_SLEEP
	sleep 3
	adb shell input keyevent KEYCODE_WAKEUP
	sleep 3
	shot "lock-$c"
	adb shell dumpsys window | grep -E '(isKeyguardShowing|mKeyguardShowing|mShowingLockscreen|mIsShowing)=true' >/dev/null || fail "lock-$c: the lock screen is not up"
	screen "lock-$c" || continue
	has "lock-$c" billing-split
	case $c in
	task-asks) has "lock-$c" Reject; has "lock-$c" "git push origin billing-split" ;;
	who-asks) lacks "lock-$c" "git push"; lacks "lock-$c" "Allow once" ;;
	esac
done
grep -E "FATAL EXCEPTION" "$out/logcat.txt" >"$out/crashes.txt" && fail "the app or the system crashed: $(head -1 "$out/crashes.txt")"
kill $logs
say "$bad checks failed"
[ $bad = 0 ]