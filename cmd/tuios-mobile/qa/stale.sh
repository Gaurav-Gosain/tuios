#!/usr/bin/env bash
# stale.sh: an approval that can no longer be answered leaves the Inbox, or
# shows why it ended.
#
#   qa/stale.sh [-s SERIAL] [-a APK]
#
# Against a scratch daemon on this computer, as first10.sh, with holds of
# 30 seconds. Two agents ask for approval: slow-hold, then gone-pane. The
# program in gone-pane is killed: its approval must leave the Inbox. The
# approve sheet of slow-hold is open when its hold ends: the sheet must
# say so and lose its Allow button, and the row must say why.
# QA_THEME=dark or light sets the appearance.
# qa/mutants/exit-keeps-approval.patch is a bug it must catch: the daemon
# keeps the approval and the waiting agent of a pane whose program ended.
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

step=1
build
daemon "${approvals/hold_seconds = 600/hold_seconds = 30}"
pass "scratch daemon, holds of 30 s"

step=2
screen_size phone
phone_connects
tap "Inbox" || fail "open the Inbox"
pass "the phone connects over SSH"

step=3
approval slow-hold
sleep 1
approval gone-pane
see "slow-hold" 20 || fail "the Inbox shows slow-hold"
see "gone-pane" 20 || fail "the Inbox shows gone-pane"
pass "the Inbox shows both approvals"

step=4
pgrep -fl "approve.sh gone-pane" >"$out/pids-4.txt" || true
for p in $(pgrep -f "$dir/approve.sh gone-pane"); do
	pkill -TERM -P "$p" || true
	kill "$p" || true
done
tuios list-attention -s qa --json >"$out/attention-4.json" 2>&1 || true
gone "gone-pane" 15 || fail "the approval of a pane whose program ended leaves the Inbox"
pass "the program of gone-pane ends: its approval leaves the Inbox"

step=5
tap "Allow Bash?" || fail "open the approve sheet of slow-hold"
see "Allow once" 5 || fail "the sheet offers Allow once"
shot "$out/sheet-held.png"
see "$ended" 40 || fail "the sheet says the hold ended"
gone "Allow once" 5 || fail "the sheet takes Allow once away"
shot "$out/sheet-ended.png"
pass "the hold of slow-hold ends: the sheet says why and offers no Allow"

step=6
adb shell input tap 540 300
sleep 1
see "$ended" 5 || fail "the row says why the approval ended"
gone "Allow once" 5 || fail "no Allow button stays in the Inbox"
shot "$out/inbox-ended.png"
pass "the row of slow-hold says why, with no Allow button"

step=7
tap "slow-hold" || fail "tap the row"
see "Pane menu" 10 || fail "the row opens the pane"
pass "the row opens the pane, where the agent asks"

echo "all steps pass in $(($(date +%s) - started)) s"
