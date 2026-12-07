#!/usr/bin/env bash
# trpadd.sh: a computer added by a tuios:// address connects over TRP, and
# an address without a pin is refused and saves nothing.
#
#   qa/trpadd.sh [-s SERIAL] [-a APK]
#
# Against a scratch daemon and a real "tuios server --listen" on this
# computer, as first10.sh. The server takes the phone's key from its own
# authorized_keys file.
#
#  1. tuios://HOST:PORT with no pin: the add screen says to add the pin,
#     and the Machines tab stays empty.
#  2. tuios://HOST:PORT?pin=PIN: the phone shows the computer Connected,
#     over tuios://.
#
# qa/mutants/trpadd-drops-pin.patch is the bug it must catch: Add keeps
# the address and drops the pin, so the computer never connects.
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

trp_port=${QA_TRP_PORT:-7979}
nopin="Add the pin of the server to the address: tuios://host:port?pin=SHA256:... Run tuios server pin on the computer to see the pin."

# typeraw N TEXT: as typein, for text with ? and = in it. The device shell
# reads the command line, so TEXT goes in single quotes.
typeraw() {
	local _
	for _ in 1 2 3; do
		field "$1"
		adb shell input keyevent KEYCODE_MOVE_END
		# shellcheck disable=SC2046
		adb shell input keyevent $(printf 'KEYCODE_DEL %.0s' $(seq 120))
		adb shell "input text '$2'"
		sleep 1
		dump
		[ -n "$(node "$2")" ] && return 0
	done
	return 1
}

step=1
build
daemon
if [ -n "${apk:-}" ]; then adb install -r "$apk" >/dev/null || fail "install $apk"; fi
adb shell pm clear "$pkg" >/dev/null || fail "clear the app data (is the app installed?)"
theme
screen_size phone
adb shell am start -W -n "$pkg/$act" >/dev/null
tap "Type an address" || fail "open Type an address"
dump
key=$(tr '>' '\n' <"$out/ui.xml" | grep -o 'text="ssh-ed25519 [^"]*"' | head -1 | sed -E 's/^text="(.*)"$/\1/' || true)
[ -n "$key" ] || fail "the screen shows the phone's key"
echo "$key" >"$dir/dev/trp_keys"
tuios server --listen "127.0.0.1:$trp_port" --authorized-keys "$dir/dev/trp_keys" >"$out/trp-server.log" 2>&1 &
trp_pid=$!
trap 'kill "$trp_pid" 2>/dev/null || true; qa_cleanup' EXIT
pin=""
for _ in $(seq 20); do
	pin=$(tuios server pin 2>/dev/null || true)
	[ -n "$pin" ] && break
	sleep 0.5
done
[ -n "$pin" ] || fail "the TRP server starts and prints its pin"
pass "scratch daemon and TRP server on port $trp_port"

step=2
typeraw 1 "tuios://10.0.2.2:$trp_port" || fail "type the address without a pin"
hide_keyboard
tap "Connect" || fail "tap Connect"
see "$nopin" 15 || fail "the add screen asks for the pin"
shot "$out/trpadd-nopin.png"
adb shell input keyevent KEYCODE_BACK
sleep 1
tap "Machines" || true
dump
[ -z "$(node "10.0.2.2")" ] || fail "an address without a pin saves no computer"
pass "an address without a pin is refused and saves nothing"

step=3
tap "Type an address" || fail "open Type an address again"
typeraw 1 "tuios://10.0.2.2:$trp_port?pin=$pin" || fail "type the address with the pin"
hide_keyboard
tap "Connect" || fail "tap Connect"
end=$(($(date +%s) + 30))
while dump; ! tr '>' '\n' <"$out/ui.xml" | grep -q 'text="Connected'; do
	[ "$(date +%s)" -gt "$end" ] && fail "the computer shows Connected over tuios://"
	notify_answer
	sleep 1
done
sleep 2
dump
notify_answer
see "tuios://" 10 || fail "the computer is connected over tuios://"
shot "$out/trpadd-connected.png"
pass "an address with a pin connects over tuios://"

echo "frames and log: $out"
