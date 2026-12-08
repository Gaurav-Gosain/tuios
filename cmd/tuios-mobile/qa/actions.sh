#!/usr/bin/env bash
# actions.sh: the Inbox actions besides an answer: snooze, wake, settle,
# dismiss, and Undo after each.
#
#   qa/actions.sh [-s SERIAL] [-a APK]
#
# Against a scratch daemon on this computer, as first10.sh. Three rows
# wait: gamma-ask asks a question, delta-fail failed, and mail to the
# person. On the phone the script long presses each row and uses its
# sheet: it snoozes the question for an hour and undoes it, dismisses the
# error of the failed agent and undoes it, dismisses the mail for good,
# then snoozes the question until it changes and wakes it from the
# Snoozed section. After
# each step it reads the daemon's own lists, so a button that changes only
# the screen fails. QA_THEME=dark or light sets the appearance.
# qa/mutants/actions-snooze-keeps-agent.patch and
# qa/mutants/actions-dismiss-keeps-agent.patch are bugs it must catch.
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

# The emulator's Wi-Fi drops now and then, which ends the link. Mobile
# data does not.
actions_cleanup() {
	adb shell svc wifi enable >/dev/null 2>&1 || true
	qa_cleanup
}
trap actions_cleanup EXIT
adb shell svc wifi disable >/dev/null 2>&1 || true

# press TEXT: hold a finger on the node with the text for a second.
press() {
	see "$1" 10 || return 1
	local xy
	xy=$(node "$1" | center)
	# shellcheck disable=SC2086
	adb shell input swipe $xy $xy 1000
	sleep 1
}
# count TEXT: how many nodes have the text.
count() { tr '>' '\n' <"$out/ui.xml" | grep -cF "text=\"$1\"" || true; }
# top TEXT: the top edge of the first node with the text.
top() { node "$1" | sed -E 's/.*bounds="\[[0-9]+,([0-9]+)\].*/\1/'; }
# item KIND: the id of the open item of a kind, empty for none.
item() { tuios list-attention --json | jq -r --arg k "$1" '.items[] | select(.kind == $k) | .id' | head -1; }
# asleep KIND: the id of the snoozed item of a kind, empty for none.
asleep() { tuios list-attention --snoozed --json | jq -r --arg k "$1" '.items[] | select(.kind == $k and (.snoozed_until // 0) != 0) | .id' | head -1; }
# until_daemon CMD...: wait up to 15 s for CMD to succeed.
until_daemon() {
	local end=$(($(date +%s) + 15))
	while ! "$@"; do
		[ "$(date +%s)" -gt "$end" ] && return 1
		sleep 1
	done
}

step=1
build
daemon
pass "scratch daemon"

step=2
screen_size phone
phone_connects
pass "the phone connects over SSH"

step=3
tuios new-window -s qa --no-focus gamma-ask -- sleep 900 >/dev/null
tuios new-window -s qa --no-focus delta-fail -- sleep 900 >/dev/null
sleep 1
tuios set-agent-state needs_input -s qa -w gamma-ask --harness claude-code --kind question -m "which retry policy?"
tuios set-agent-state errored -s qa -w delta-fail --harness claude-code -m "tests failed"
tuios send-agent-message -s qa -w human 'The docs build is green.' >/dev/null
tap "Inbox" || fail "open the Inbox"
see "gamma-ask" 30 || fail "the Inbox shows gamma-ask"
see "delta-fail" 10 || fail "the Inbox shows delta-fail"
see "The docs build is green." 10 || fail "the Inbox shows the mail"
shot "$out/inbox.png"
pass "the Inbox shows a question, a failed agent and mail"

step=4
question=$(item question)
[ -n "$question" ] || fail "the daemon has the question"
press "gamma-ask" || fail "long press gamma-ask"
tap "Snooze" || fail "the sheet offers Snooze"
see "1 hour" 5 || fail "Snooze offers the lengths"
see "Until it changes" 5 || fail "Snooze offers until it changes for a pane"
shot "$out/sheet-snooze.png"
tap "1 hour" || fail "tap 1 hour"
see "Undo" 10 || fail "an Undo button shows after the snooze"
shot "$out/snoozed.png"
until_daemon test -n "$(asleep question)" || fail "the daemon holds the question snoozed"
[ -z "$(item question)" ] || fail "the question is still open on the daemon"
see "Snoozed" 5 || fail "the Inbox shows a Snoozed section"
dump
[ "$(count gamma-ask)" = 1 ] || fail "gamma-ask shows $(count gamma-ask) times, not only under Snoozed"
[ "$(top gamma-ask)" -gt "$(top Snoozed)" ] || fail "gamma-ask is not under Snoozed"
tr '>' '\n' <"$out/ui.xml" | grep -q 'text="Snoozed until ' || fail "the row says until when"
pass "Snooze for an hour moves the question under Snoozed, on the daemon too"

step=5
tap "Undo" || fail "tap Undo"
until_daemon test -n "$(item question)" || fail "Undo opens the question again on the daemon"
gone "Snoozed" 10 || fail "the Snoozed section goes after Undo"
see "gamma-ask" 5 || fail "gamma-ask is back"
pass "Undo opens the question again"

step=6
errored=$(item errored)
[ -n "$errored" ] || fail "the daemon has the error of delta-fail"
press "delta-fail" || fail "long press delta-fail"
see "Dismiss" 5 || fail "the sheet of a failed agent offers Dismiss"
shot "$out/sheet-dismiss.png"
tap "Dismiss" || fail "tap Dismiss"
until_daemon test -z "$(item errored)" || fail "the daemon closed the error of delta-fail"
gone "delta-fail" 10 || fail "delta-fail leaves the Inbox"
see "Undo" 5 || fail "an Undo button shows after the dismiss"
shot "$out/dismissed.png"
tap "Undo" || fail "tap Undo after Dismiss"
until_daemon test -n "$(item errored)" || fail "Undo opens the error of delta-fail again on the daemon"
see "delta-fail" 10 || fail "delta-fail is back in the Inbox"
pass "Dismiss closes the error of a failed agent, and Undo brings it back"

step=7
mail=$(item mail)
[ -n "$mail" ] || fail "the daemon has the mail"
press "The docs build is green." || fail "long press the mail"
see "Dismiss" 5 || fail "the sheet of mail offers Dismiss"
dump
[ -z "$(node "Until it changes")" ] || fail "mail offers until it changes before Snooze is pressed"
tap "Dismiss" || fail "tap Dismiss"
until_daemon test -z "$(item mail)" || fail "the daemon closed the mail"
gone "The docs build is green." 10 || fail "the mail leaves the Inbox"
sleep 11
dump
[ -z "$(node "Undo")" ] || fail "the Undo button outlives its 10 seconds"
[ -z "$(item mail)" ] || fail "the mail came back"
pass "Dismiss closes the mail for good after the Undo time"

step=8
press "gamma-ask" || fail "long press gamma-ask again"
tap "Snooze" || fail "tap Snooze again"
tap "Until it changes" || fail "tap Until it changes"
until_daemon test -n "$(asleep question)" || fail "the daemon holds the question snoozed until it changes"
see "Snoozed until it changes" 10 || fail "the row says until it changes"
tap "gamma-ask" || fail "tap the snoozed row"
see "Wake" 5 || fail "the sheet of a snoozed item offers Wake"
shot "$out/sheet-wake.png"
tap "Wake" || fail "tap Wake"
until_daemon test -n "$(item question)" || fail "Wake opens the question on the daemon"
gone "Snoozed" 10 || fail "the Snoozed section goes after Wake"
shot "$out/woken.png"
pass "a snoozed row wakes from its sheet"

echo "all steps pass in $(($(date +%s) - started)) s"
