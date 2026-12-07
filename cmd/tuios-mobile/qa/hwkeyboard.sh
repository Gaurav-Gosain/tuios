#!/usr/bin/env bash
# hwkeyboard.sh: a hardware keyboard on the phone and on the tablet stage.
#
#   qa/hwkeyboard.sh [-s SERIAL] [-a APK]
#
# Against a scratch daemon on this computer, as first10.sh. The keyboard is
# a uinput device that the script adds and takes away while the app runs,
# as a Bluetooth keyboard comes and goes. Each check prints PASS or FAIL
# and keeps its frame in the output folder; the script exits 1 when a
# check failed.
#
#  1. On the phone, the key bar of a pane hides when the keyboard comes.
#  2. Keys typed on it reach the shell, and Ctrl+C stops a command.
#  3. Ctrl+Shift+K shows and hides the key bar; Ctrl+Shift+A opens the
#     Inbox.
#  4. The key bar shows again when the keyboard goes.
#  5. On the tablet, keys reach a pane of the session stage.
#
# Each file in qa/mutants/hwkb-*.patch is a bug it must catch.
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

failed=0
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

# The keys of the QA keyboard, by their Linux names.
kb_keys='"KEY_A","KEY_B","KEY_C","KEY_D","KEY_E","KEY_F","KEY_G","KEY_H","KEY_I","KEY_J","KEY_K","KEY_L","KEY_M","KEY_N","KEY_O","KEY_P","KEY_Q","KEY_R","KEY_S","KEY_T","KEY_U","KEY_V","KEY_W","KEY_X","KEY_Y","KEY_Z","KEY_0","KEY_1","KEY_2","KEY_3","KEY_4","KEY_5","KEY_6","KEY_7","KEY_8","KEY_9","KEY_LEFTCTRL","KEY_LEFTSHIFT","KEY_LEFTALT","KEY_TAB","KEY_ENTER","KEY_ESC","KEY_SPACE","KEY_MINUS","KEY_EQUAL","KEY_COMMA","KEY_DOT","KEY_SLASH","KEY_LEFTBRACE","KEY_RIGHTBRACE","KEY_BACKSPACE"'
# code KEY: the Linux key code of a key name.
code() {
	case $1 in
	ctrl) echo 29 ;; shift) echo 42 ;; alt) echo 56 ;; enter) echo 28 ;; space) echo 57 ;;
	tab) echo 15 ;; esc) echo 1 ;; -) echo 12 ;; =) echo 13 ;; 0) echo 11 ;; [1-9]) echo $(($1 + 1)) ;;
	*)
		local row1=qwertyuiop row2=asdfghjkl row3=zxcvbnm
		case $row1 in *"$1"*) local p=${row1%%"$1"*}; echo $((16 + ${#p})); return ;; esac
		case $row2 in *"$1"*) local p=${row2%%"$1"*}; echo $((30 + ${#p})); return ;; esac
		case $row3 in *"$1"*) local p=${row3%%"$1"*}; echo $((44 + ${#p})); return ;; esac
		echo "no key $1" >&2; return 1 ;;
	esac
}
# kb_attach: add the keyboard. kb_detach: take it away.
kb_attach() {
	rm -f "$dir/kb"
	mkfifo "$dir/kb"
	adb shell uinput - <"$dir/kb" >"$out/uinput.log" 2>&1 &
	kb_pid=$!
	exec 3>"$dir/kb"
	printf '{"id":1,"command":"register","name":"QA Keyboard","vid":6353,"pid":43981,"bus":"usb","configuration":[{"type":"UI_SET_EVBIT","data":["EV_KEY"]},{"type":"UI_SET_KEYBIT","data":[%s]}]}\n' "$kb_keys" >&3
	sleep 3
}
kb_detach() {
	[ -n "${kb_pid:-}" ] || return 0
	exec 3>&-
	kill "$kb_pid" 2>/dev/null || true
	wait "$kb_pid" 2>/dev/null || true
	kb_pid=""
	sleep 3
}
# press COMBO...: press each combo, as ctrl+shift+a, in turn.
press() {
	local combo k ev i ks
	for combo in "$@"; do
		ev=""
		IFS=+ read -r -a ks <<<"$combo"
		for k in "${ks[@]}"; do ev="$ev,1,$(code "$k"),1,0,0,0"; done
		for ((i = ${#ks[@]} - 1; i >= 0; i--)); do ev="$ev,1,$(code "${ks[i]}"),0,0,0,0"; done
		printf '{"id":1,"command":"inject","events":[%s]}\n' "${ev#,}" >&3
		sleep 0.2
	done
}
# typekeys TEXT: type TEXT: letters, digits, space, - and =.
typekeys() {
	local s=$1 c i
	for ((i = 0; i < ${#s}; i++)); do
		c=${s:i:1}
		[ "$c" = " " ] && c=space
		press "$c"
	done
}
# printed TEXT: the shell pane has a line that starts with TEXT, as the
# output of echo; the line of the command itself starts with the prompt.
# shellcheck disable=SC2329
printed() {
	local end=$(($(date +%s) + ${2:-10}))
	while [ "$(date +%s)" -le "$end" ]; do
		tuios capture-pane -s qa shell 2>/dev/null | grep -q "^$1" && return 0
		sleep 1
	done
	return 1
}
# focus_term NAME: tap the middle of the pane under the title NAME.
focus_term() {
	dump
	local x y
	read -r x y < <(node "$1" | center)
	adb shell input tap "$x" $((y + 200))
	sleep 1
}
open_shell() {
	tap "Sessions" || fail "open Sessions"
	tap "qa" || fail "open the session qa"
	if ! tap "shell"; then
		# The first list of a session can fail on a loaded emulator: go
		# back and open it again once.
		adb shell input keyevent KEYCODE_BACK
		sleep 2
		tap "qa" || fail "open the session qa again"
		tap "shell" || fail "open the pane shell"
	fi
	sleep 2
	dump
}

# shellcheck disable=SC2329
hw_cleanup() {
	adb logcat -d 2>/dev/null | grep -E " mygo +:|InputDispatcher" >"$out/app.log" || true
	kb_detach
	qa_cleanup
}
trap hw_cleanup EXIT

step=1
adb logcat -c 2>/dev/null || true
build
daemon
tuios new-window -s qa --no-focus shell -- sh >/dev/null
pass "scratch daemon with the pane shell"

step=2
screen_size phone
phone_connects
open_shell
see "esc" 10 || fail "the pane shows the key bar with no keyboard"
shot "$out/1-phone-no-keyboard.png"
pass "the pane shows the key bar"

step=3
kb_attach
check "the key bar hides when the keyboard comes" gone "esc" 10
shot "$out/2-phone-keyboard.png"

step=4
focus_term shell
typekeys "echo hw41 quick brown fox"
press enter
check "keys typed on the keyboard reach the shell in order" printed "hw41 quick brown fox"
typekeys "sleep 30"
press enter
sleep 2
press ctrl+c
sleep 1
typekeys "echo hw42"
press enter
check "Ctrl+C stops the command" printed "hw42"
typekeys "echo a-b=c"
press enter
check "punctuation keys reach the shell" printed "a-b=c"
shot "$out/3-phone-typed.png"

step=5
press ctrl+shift+k
check "Ctrl+Shift+K shows the key bar" see "esc" 5
shot "$out/4-phone-bar-shown.png"
press ctrl+shift+k
check "Ctrl+Shift+K hides it again" gone "esc" 5
press ctrl+shift+a
check "Ctrl+Shift+A opens the Inbox" see "Nothing needs you." 5
shot "$out/5-phone-inbox.png"

step=6
open_shell
kb_detach
check "the key bar shows again when the keyboard goes" see "esc" 10
shot "$out/6-phone-keyboard-gone.png"

step=7
screen_size tablet
kb_attach
tap "Sessions" || fail "open Sessions"
tap "qa" || fail "open the session qa"
see "shell" 30 || fail "the stage shows the pane shell"
sleep 3
focus_term shell
typekeys "echo hw43 jumps over the lazy dog"
press enter
check "keys reach a pane of the tablet stage in order" printed "hw43 jumps over the lazy dog" 30
check "the stage shows no key bar with the keyboard" gone "esc" 3
shot "$out/7-tablet-stage-typed.png"

echo "frames: $out ($(($(date +%s) - started)) s)"
exit "$failed"
