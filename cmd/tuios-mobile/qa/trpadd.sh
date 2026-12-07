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

# free_port: a port on 127.0.0.1 that is free for both UDP and TCP, so a
# server left over from another run cannot hold it.
free_port() {
	python3 - <<'EOF'
import socket
for _ in range(50):
    u = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    u.bind(("127.0.0.1", 0))
    p = u.getsockname()[1]
    t = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
    try:
        t.bind(("127.0.0.1", p))
        print(p)
        break
    except OSError:
        pass
    finally:
        t.close()
        u.close()
EOF
}

# in_front: the app has the focused window.
in_front() {
	adb shell dumpsys window | grep -E 'mCurrentFocus=' | grep -qF "$pkg/"
}

# restart_app: stop the app and start it again. The app then shows only
# what it saved. No BACK goes in: on the first screen BACK closes the app.
restart_app() {
	adb shell am force-stop "$pkg"
	adb shell am start -W -n "$pkg/$act" >/dev/null
	sleep 2
	in_front || fail "the app starts again"
}

trp_port=${QA_TRP_PORT:-$(free_port)}
[ -n "$trp_port" ] || { echo "no free port for the TRP server" >&2; exit 1; }
trp_pid=""
# stop_trp: stop the TRP server and its process group, by the exact pid.
stop_trp() {
	[ -n "$trp_pid" ] || return 0
	kill -TERM -- "-$trp_pid" 2>/dev/null || kill -TERM "$trp_pid" 2>/dev/null || true
	wait "$trp_pid" 2>/dev/null || true
	trp_pid=""
}
trap 'stop_trp; qa_cleanup' EXIT
nopin="Add the pin of the server to the address: tuios://host:port?pin=SHA256:... Run tuios server pin on the computer to see the pin."

# typeraw N TEXT: as typein, for text with ? and = in it. The device shell
# reads the command line, so TEXT goes in single quotes. A long input text
# loses keys on an emulator with the on-screen keyboard, so TEXT goes in
# parts of 10 characters.
typeraw() {
	local _
	for _ in 1 2 3; do
		field "$1"
		adb shell input keyevent KEYCODE_MOVE_END
		# shellcheck disable=SC2046
		adb shell input keyevent $(printf 'KEYCODE_DEL %.0s' $(seq 120))
		local rest=$2
		while [ -n "$rest" ]; do
			adb shell "input text '${rest:0:10}'"
			rest=${rest:10}
			sleep 0.5
		done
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
# The binary, not the tuios function: a function runs in a subshell, and $!
# is then the pid of the subshell, not of the server. set -m gives the
# server its own process group, and stop_trp stops that group.
set -m
"$dir/bin/tuios" server --listen "127.0.0.1:$trp_port" --authorized-keys "$dir/dev/trp_keys" >"$out/trp-server.log" 2>&1 &
trp_pid=$!
set +m
pin=""
for _ in $(seq 20); do
	pin=$(tuios server pin 2>/dev/null || true)
	[ -n "$pin" ] && break
	sleep 0.5
done
[ -n "$pin" ] || fail "the TRP server starts and prints its pin"
kill -0 "$trp_pid" 2>/dev/null || fail "the TRP server of this run listens on port $trp_port"
pass "scratch daemon and TRP server on port $trp_port"

step=2
typeraw 1 "tuios://10.0.2.2:$trp_port" || fail "type the address without a pin"
hide_keyboard
tap "Connect" || fail "tap Connect"
see "$nopin" 15 || fail "the add screen asks for the pin"
shot "$out/trpadd-nopin.png"
restart_app
see "Type an address" 15 || fail "the first screen shows again, with no computer saved"
dump
[ -z "$(tr '>' '\n' <"$out/ui.xml" | grep -F '10.0.2.2' || true)" ] || fail "an address without a pin saves no computer"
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
