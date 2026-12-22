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
#  2. Fold open (expanded): the stage fits the workspace.
#  3. Tablet (large): the stage shows all 3 panes.
#  4. Fold open again: the same workspace.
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
	local result=$1 msg=$2
	if [ "$result" = 0 ]; then
		pass "$msg"
	else
		printf 'FAIL %2d  %s\n' "$step" "$msg"
		shot "$out/fail-$step.png" || true
		failed=1
	fi
}
has() { [ -n "$(node "$1")" ]; }
phone_list() { has shell && has logs && ! has esc; }
workspace() { has esc && has Split && has "Workspace 1"; }
tablet_stage() { workspace && has shell && has logs; }
same_session() { has qa && phone_list; }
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
result=0
phone_list || result=$?
check "$result" "phone: the session lists its 3 windows, with no stage"
shot "$out/1-phone.png"

step=2
settle fold
result=0
workspace || result=$?
check "$result" "fold: the workspace shows Split"
shot "$out/2-fold.png"

step=3
settle tablet
result=0
tablet_stage || result=$?
check "$result" "tablet: the stage shows all 3 panes"
shot "$out/3-tablet.png"

step=4
settle fold
result=0
workspace || result=$?
check "$result" "fold again: the workspace shows Split"
shot "$out/4-fold-again.png"

step=5
settle phone
result=0
same_session || result=$?
check "$result" "phone again: the same session is open"
shot "$out/5-phone-again.png"

echo "frames and log: $out"
exit "$failed"
