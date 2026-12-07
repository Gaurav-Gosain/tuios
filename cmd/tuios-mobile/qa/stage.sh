#!/usr/bin/env bash
# stage.sh: the session stage at each size class, and a class change that
# keeps the session.
#
#   qa/stage.sh [-s SERIAL] [-a APK]
#
# Against a scratch daemon on this computer, as first10.sh. The session has
# three windows. The screen size changes while the app runs, as a fold
# opens and closes. Each check prints PASS or FAIL and keeps its frame in
# the output folder; the script exits 1 when a check failed.
#
#  1. Phone (compact): the session shows its list of windows, no stage.
#  2. Fold open (expanded): the stage shows 2 panes, the focused one and
#     its neighbour, and not the third.
#  3. Tablet (large): the stage shows all 3 panes.
#  4. Fold open again: 2 panes again.
#  5. Phone again: the same session is open.
#
# Each file in qa/mutants/stage-*.patch is a bug it must catch.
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
		shot "$out/fail-$step.png" || true
		failed=1
	fi
}
has() { [ -n "$(node "$1")" ]; }
panes() {
	local n=0 t
	for t in "$@"; do has "$t" && n=$((n + 1)); done
	echo "$n"
}
settle() {
	screen_size "$1"
	sleep 6
	dump
}

build
export SHELL=/bin/sh
daemon
tuios new-window -s qa --no-focus shell -- sh >/dev/null
tuios new-window -s qa --no-focus logs -- sh -c 'i=0; while :; do i=$((i+1)); echo "log line $i"; sleep 2; done' >/dev/null
screen_size phone
phone_connects
tap Sessions || fail "open Sessions"
tap qa || fail "open the session"
sleep 3
dump

step=1
check "phone: the session lists its 3 windows, with no stage" eval 'has shell && has logs && ! has esc'
shot "$out/1-phone.png"

step=2
settle fold
check "fold: the stage shows 2 panes and not the third" eval 'has esc && [ "$(panes shell logs)" = 1 ]'
shot "$out/2-fold.png"

step=3
settle tablet
check "tablet: the stage shows all 3 panes" eval 'has esc && [ "$(panes shell logs)" = 2 ]'
shot "$out/3-tablet.png"

step=4
settle fold
check "fold again: 2 panes" eval 'has esc && [ "$(panes shell logs)" = 1 ]'
shot "$out/4-fold-again.png"

step=5
settle phone
check "phone again: the same session is open" eval 'has qa && has shell && has logs && ! has esc'
shot "$out/5-phone-again.png"

echo "frames and log: $out"
exit "$failed"
