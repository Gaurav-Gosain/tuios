#!/usr/bin/env bash
# background.sh: the link after another app covers tuios-mobile.
#
#   qa/background.sh [-s SERIAL] [-a APK] [-t]
#
# Against a scratch daemon on this computer, as first10.sh. A pane in the
# session qa runs a program that writes each line it gets to a file and
# paints the pane in a colour the line names. The script opens the pane
# and types a line. Then the Android Settings app covers tuios-mobile for
# 10 s, 30 s and 120 s (QA_COVER sets other times). Android 15 and later
# ends the sockets of an app in the background a few seconds after it
# leaves the screen, and the app pauses its links after 10 s. After each
# cover the script brings the app back in the same process and types a
# line at once, while the pane can still be connecting again. The line
# must reach the program, and the phone must show the colour, in 15 s.
# Frames go to the output folder: back-N.png just after the return, and
# live-N.png with the colour.
# qa/mutants/background-pane-keeps-client.patch is a bug it must catch:
# the pane keeps the client of the link it opened on.
#
# With -t the link is tuios:// (TRP, QUIC) and not SSH. A TRP server
# (tuios server --listen) runs beside the scratch daemon. The phone learns
# its pin over SSH, then the script stops the SSH host and starts the app
# again, so only TRP can carry the link. QA_TRP_PORT sets its port.
set -euo pipefail

serial=${ANDROID_SERIAL:-}
apk=""
trp=""
while getopts "s:a:t" o; do
	case $o in
	s) serial=$OPTARG ;;
	a) apk=$OPTARG ;;
	t) trp=1 ;;
	*) echo "usage: $0 [-s SERIAL] [-a APK] [-t]" >&2; exit 2 ;;
	esac
done
# shellcheck source-path=SCRIPTDIR source=lib.sh
. "$(dirname "$0")/lib.sh"

bg_cleanup() {
	adb shell svc wifi enable >/dev/null 2>&1 || true
	if [ -n "${logcat_pid:-}" ]; then kill "$logcat_pid" 2>/dev/null || true; fi
	if [ -n "${trp_pid:-}" ]; then kill "$trp_pid" 2>/dev/null || true; fi
	qa_cleanup
}
trap bg_cleanup EXIT
# The emulator's Wi-Fi drops now and then, which ends the link to the host;
# its mobile data reaches the host as well and stays up.
adb shell svc wifi disable >/dev/null

# arrived LINE [SECONDS]: wait until the program in the pane got the line.
arrived() {
	local end=$(($(date +%s) + ${2:-15}))
	while [ "$(date +%s)" -le "$end" ]; do
		grep -qx "$1" "$dir/work/typed" 2>/dev/null && return 0
		sleep 1
	done
	return 1
}
# shows NAME red|green|blue [SECONDS]: wait until the middle of the pane on
# the phone has the colour, and keep the frame as NAME.png. The colour is
# the channel that leads the others, so the check holds for the palettes of
# the light and the dark theme.
shows() {
	local end=$(($(date +%s) + ${3:-15})) r=0 g=0 b=0
	while [ "$(date +%s)" -le "$end" ]; do
		shot "$out/$1.png"
		read -r r g b < <(magick "$out/$1.png" -crop 40x40+520+1200 +repage -scale '1x1!' -format '%[fx:int(255*r)] %[fx:int(255*g)] %[fx:int(255*b)]\n' info: 2>/dev/null || echo 0 0 0)
		case $2 in
		red) [ "$r" -gt $((g + 60)) ] && [ "$r" -gt $((b + 40)) ] && return 0 ;;
		green) [ "$g" -gt 90 ] && [ "$g" -gt $((r + 30)) ] && [ "$g" -gt $((b + 30)) ] && return 0 ;;
		blue) [ "$b" -gt $((r + 60)) ] && [ "$b" -gt $((g + 40)) ] && return 0 ;;
		esac
		sleep 1
	done
	echo "the middle of the pane is $r $g $b" >&2
	return 1
}
# say TEXT: type a line into the pane.
say() {
	adb shell input text "$1"
	adb shell input keyevent KEYCODE_ENTER
}
app_pid() { adb shell pidof "$pkg" | tr -d '\r'; }

step=1
build
daemon
cat >"$dir/paint.sh" <<'EOF'
#!/bin/sh
# paint.sh: keep each line got in $TYPED, and paint the pane in its colour.
stty -echo
printf 'ready\r\n'
while IFS= read -r l; do
	printf '%s\n' "$l" >>"$TYPED"
	case $l in red*) c=31 ;; green*) c=32 ;; blue*) c=34 ;; *) c=35 ;; esac
	printf '\033[0m\033[2J\033[H got %s\r\n' "$l"
	i=0
	bar=$(printf '%40s' '' | sed "s/ /$(printf '\342\226\210')/g")
	while [ $i -lt 24 ]; do
		printf '\033[%sm%s\033[0m\r\n' "$c" "$bar"
		i=$((i + 1))
	done
done
EOF
chmod +x "$dir/paint.sh"
tuios new-window -s qa --no-focus paint -- env TYPED="$dir/work/typed" "$dir/paint.sh" >/dev/null || fail "start the paint pane"
pass "scratch daemon with a pane that paints the lines it gets"
if [ -n "$trp" ]; then
	trp_port=${QA_TRP_PORT:-2298}
	: >"$dir/dev/authorized_keys"
	"$dir/bin/tuios" server --listen "127.0.0.1:$trp_port" --authorized-keys "$dir/dev/authorized_keys" >"$out/trp.log" 2>&1 &
	trp_pid=$!
	for _ in 1 2 3 4 5 6 7 8 9 10; do
		tuios server pin >/dev/null 2>&1 && grep -q . "$out/trp.log" && break
		sleep 1
	done
	kill -0 "$trp_pid" 2>/dev/null || fail "the TRP server starts (see trp.log)"
	pass "TRP server on port $trp_port"
fi

step=2
screen_size phone
adb logcat -c || true
adb logcat -v threadtime >"$out/logcat.txt" 2>&1 &
logcat_pid=$!
phone_connects
uid=$(adb shell pm list packages -U "$pkg" | sed -nE 's/.*uid:([0-9]+).*/\1/p' | head -1)
pass "the phone connects over SSH (app uid $uid)"

if [ -n "$trp" ]; then
	step=$((step + 1))
	end=$(($(date +%s) + 30))
	until grep -q "TRP server at" "$out/logcat.txt"; do
		[ "$(date +%s)" -gt "$end" ] && fail "the phone learns the TRP server's pin over SSH"
		sleep 1
	done
	kill "$devhost_pid" 2>/dev/null || true
	devhost_pid=""
	adb shell am force-stop "$pkg"
	adb shell am start -W -n "$pkg/$act" >/dev/null
	tap "Machines" || fail "open Machines"
	see "tuios://" 30 || fail "the machine is connected over tuios:// with the SSH host stopped"
	shot "$out/trp-connected.png"
	uid=$(adb shell pm list packages -U "$pkg" | sed -nE 's/.*uid:([0-9]+).*/\1/p' | head -1)
	pass "the app starts again and connects over tuios:// only"
fi

step=$((step + 1))
tap "Sessions" || fail "open Sessions"
tap "qa" || fail "open the session qa"
tap "paint" || fail "open the pane paint"
sleep 2
# A tap on the pane gives it the keys; the on-screen keyboard is not needed.
adb shell input tap 540 1200
sleep 1
hide_keyboard
say red0
arrived red0 || fail "the line red0 reaches the pane"
shows pane-red red || fail "the phone shows the pane in red"
pid=$(app_pid)
pass "the pane takes a line and shows its output"

colour=blue
for d in ${QA_COVER:-10 30 120}; do
	step=$((step + 1))
	adb shell am start -a android.settings.SETTINGS >/dev/null 2>&1
	sleep "$d"
	cut=$(grep -c "Destroyed live tcp sockets for uids={$uid}" "$out/logcat.txt" || true)
	adb shell am start -n "$pkg/$act" >/dev/null 2>&1
	sleep 2
	shot "$out/back-$d.png"
	[ "$(app_pid)" = "$pid" ] || fail "after $d s: the app comes back in the same process"
	t0=$(date +%s)
	say "$colour$d"
	arrived "$colour$d" 15 || fail "after $d s under Settings: the line $colour$d reaches the pane in 15 s"
	shows "live-$d" "$colour" 15 || fail "after $d s under Settings: the phone shows the pane in $colour in 15 s"
	pass "after $d s under Settings: input and output in $(($(date +%s) - t0)) s (Android ended the app's sockets $cut times so far)"
	if [ "$colour" = blue ]; then colour=green; else colour=blue; fi
done

grep -E " mygo +:" "$out/logcat.txt" >"$out/app.log" || true
cp "$XDG_STATE_HOME/tuios/daemon.log" "$out/" 2>/dev/null || true
echo "all steps pass in $(($(date +%s) - started)) s"
