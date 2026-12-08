#!/usr/bin/env bash
# links.sh: after a long press on a web address in a pane, the pane menu
# offers Open the link, and the system opens that address.
#
#   qa/links.sh [-s SERIAL] [-a APK]
#
# Against a scratch daemon on this computer, as first10.sh. The pane shows
# an OSC 8 link with the text docs, and a row with two plain addresses.
# The second address wraps onto the next row. After a long press on docs,
# on the second address, and on its wrapped part, the pane menu offers
# Open the link, and the system opens that address. After a long press
# on a word that is not a link, the menu does not offer it. qa/mutants/links-*.patch are bugs it must catch.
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

# cell COL ROW: the screen centre of a cell of the pane, from the first
# row and the cell size the script reads off the pane at its start.
cell() { awk -v c="$1" -v r="$2" -v x="$x0" -v y="$y0" -v w="$cw" -v h="$ch" 'BEGIN{print int(x+(c+0.5)*w), int(y+(r+0.5)*h)}'; }
press() {
	# shellcheck disable=SC2046
	set -- $(cell "$1" "$2")
	adb shell input swipe "$1" "$2" "$1" "$2" 900
	sleep 1
	dump
}
opened() {
	local end=$(($(date +%s) + 10))
	while [ "$(date +%s)" -le "$end" ]; do
		adb logcat -d 2>/dev/null | grep -F "act=android.intent.action.VIEW" | grep -qF "$1" && return 0
		sleep 1
	done
	return 1
}
menu() {
	tap "Pane menu" || fail "open the pane menu"
	sleep 1
	dump
}
back_to_app() {
	adb shell am start -n "$pkg/$act" >/dev/null
	sleep 2
	dump
}

step=1
build
export SHELL=/bin/sh
daemon
cat >"$dir/work/links.sh" <<'EOF'
printf '\033[2J\033[H'
printf '\033]8;;https://osc.example/eight\033\\docs\033]8;;\033\\ plain\n'
printf 'see https://first.example/a and https://second.example/b\n'
exec cat >/dev/null
EOF
tuios new-window -s qa --no-focus links -- sh "$dir/work/links.sh" >/dev/null
pass "scratch daemon with a pane of links"

step=2
screen_size phone
phone_connects
pass "the phone connects over SSH"

step=3
tap Sessions || fail "open Sessions"
see qa 20 || fail "Sessions shows qa"
sleep 2
tap qa || fail "open the session"
tap links || fail "open the pane"
sleep 3
dump
header=$(node "Pane menu" | sed -E 's/.*bounds="\[[0-9]+,[0-9]+\]\[[0-9]+,([0-9]+)\]".*/\1/')
[ -n "$header" ] || fail "the pane shows its header"
x0=58 y0=$((header + 31))
cw=$(awk 'BEGIN{print 13*2.625*0.6}') ch=$(awk 'BEGIN{print 18*2.625}')
shot "$out/1-pane.png"
pass "the pane shows the links"

step=4
press 6 0
menu
see "Copy the selection" 5 || fail "the pane menu shows"
[ -z "$(node "Open the link")" ] || fail "a long press on plain text offers no link"
shot "$out/2-plain.png"
adb shell input keyevent 4
sleep 1
pass "a long press on a word that is not a link offers no link"

# open_at COL ROW HOST: a long press on the cell, then Open the link in the
# pane menu must open HOST.
open_at() {
	adb logcat -c
	press "$1" "$2"
	menu
	see "Open the link" 5 || fail "the pane menu offers Open the link"
	shot "$out/$4.png"
	tap "Open the link" || fail "tap Open the link"
	opened "$3" || fail "the system opens $3"
	back_to_app
}

step=5
open_at 1 0 osc.example 3-osc8
pass "an OSC 8 link opens its own address"

step=6
open_at 45 1 second.example 4-second
pass "a plain address opens the address under the finger, not the first one"

step=7
open_at 3 2 second.example 5-wrapped
pass "the wrapped part of an address opens the whole address"

echo "all steps pass in $SECONDS s"
