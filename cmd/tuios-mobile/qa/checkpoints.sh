#!/usr/bin/env bash
# checkpoints.sh: the pane menu opens the checkpoints of an agent pane.
# The phone lists them, the newest first, shows what one changed, keeps a
# note on a line, and restores it after the person confirms.
#
#   qa/checkpoints.sh [-s SERIAL] [-a APK]
#
# Against a scratch daemon on this computer, as first10.sh. The pane agent
# sits in a scratch git repository. Two turns, reported with
# set-agent-state, write notes.txt, and the daemon takes a checkpoint at
# the end of each. qa/mutants/checkpoints-*.patch are bugs it must catch.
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

repo="$dir/work/repo"
notes="$repo/notes.txt"
# checkpoints N: wait until the pane agent has N checkpoints.
checkpoints() {
	local end=$(($(date +%s) + 30))
	while [ "$(date +%s)" -le "$end" ]; do
		[ "$(tuios checkpoint list -s qa -w agent 2>/dev/null | grep -c 'turn [0-9] of the notes')" -ge "$1" ] && return 0
		sleep 1
	done
	return 1
}
turn() {
	tuios set-agent-state -s qa -w agent working >/dev/null
	printf '%b' "$2" >"$notes"
	tuios set-agent-state -s qa -w agent done -m "turn $1 of the notes" >/dev/null
	checkpoints "$1" || fail "the daemon takes checkpoint $1"
}
# line TEXT: the line of the screen dump that holds TEXT, 0 for none.
line() { tr '>' '\n' <"$out/ui.xml" | grep -nF "text=\"$1\"" | head -1 | cut -d: -f1 || true; }

step=1
build
export SHELL=/bin/sh
daemon
mkdir -p "$repo"
git -C "$repo" init -q
tuios new-window -s qa --no-focus --cwd "$repo" agent -- sh >/dev/null
turn 1 'first\n'
turn 2 'first\nsecond\n'
pass "scratch daemon with the pane agent and two checkpoints"

step=2
screen_size phone
phone_connects
pass "the phone connects over SSH"

step=3
tap Sessions || fail "open Sessions"
see qa 20 || fail "Sessions shows qa"
sleep 2
tap qa || fail "open the session"
tap agent || fail "open the pane agent"
see "Pane menu" 20 || fail "the pane opens"
tap "Pane menu" || fail "open the pane menu"
see Checkpoints 10 || { shot "$out/fail-menu.png"; fail "the pane menu offers Checkpoints"; }
shot "$out/1-menu.png"
pass "the pane menu offers Checkpoints"

step=4
tap Checkpoints || fail "tap Checkpoints"
see "turn 2 of the notes" 20 || fail "the list shows turn 2"
see "turn 1 of the notes" 5 || fail "the list shows turn 1"
[ "$(line "turn 2 of the notes")" -lt "$(line "turn 1 of the notes")" ] || fail "the newest checkpoint comes first"
shot "$out/2-list.png"
pass "the list shows both checkpoints, the newest first"

step=5
tap "turn 1 of the notes" || fail "open checkpoint 1"
see "Checkpoint 1" 10 || fail "the screen of checkpoint 1 opens"
see "notes.txt" 20 || fail "the diff shows notes.txt"
see "Added line 1: first" 5 || fail "the diff shows the line turn 1 added"
gone "Added line 2: second" 2 || fail "the diff of checkpoint 1 shows no line of turn 2"
shot "$out/3-diff.png"
pass "checkpoint 1 shows what turn 1 changed"

step=6
tap "Added line 1: first" || fail "tap the line"
see "Note on line 1" 10 || fail "a note opens under the line"
typein 1 rename || fail "type the note"
hide_keyboard
tap "Save note" || fail "save the note"
see "Send 1 note" 10 || fail "the review offers to send the note"
adb shell input keyevent KEYCODE_BACK
see "turn 2 of the notes" 10 || fail "Back shows the list"
tap "turn 1 of the notes" || fail "open checkpoint 1 again"
see rename 10 || fail "the note is there after Back"
shot "$out/4-note.png"
tap Delete || fail "tap Delete"
tap "Press again to delete" || fail "confirm Delete"
gone "Send 1 note" 5 || fail "the note goes"
pass "a note on a line stays until the person deletes it"

step=7
tap "Restore this checkpoint" || fail "tap Restore this checkpoint"
see "Restore checkpoint 1?" 10 || fail "a sheet asks to confirm the restore"
[ "$(cat "$notes")" = "$(printf 'first\nsecond')" ] || fail "nothing is restored before the person confirms"
shot "$out/5-confirm.png"
tap Cancel || fail "tap Cancel"
gone "Restore checkpoint 1?" 10 || fail "Cancel closes the sheet"
sleep 2
[ "$(cat "$notes")" = "$(printf 'first\nsecond')" ] || fail "Cancel restores nothing"
pass "the restore waits for the person to confirm, and Cancel does nothing"

step=8
tap "Restore this checkpoint" || fail "tap Restore this checkpoint again"
see "Restore checkpoint 1?" 10 || fail "the sheet opens again"
tap Restore || fail "tap Restore"
end=$(($(date +%s) + 15))
until [ "$(cat "$notes")" = first ]; do
	[ "$(date +%s)" -le "$end" ] || fail "notes.txt goes back to turn 1, got: $(cat "$notes")"
	sleep 1
done
see "before restoring checkpoint 1" 20 || fail "the list shows the safety checkpoint"
shot "$out/6-restored.png"
pass "Restore brings back the files of turn 1 and lists the safety checkpoint"

step=9
tuios set-agent-state -s qa -w agent working >/dev/null
tap "turn 2 of the notes" || fail "open checkpoint 2"
see "Checkpoint 2" 10 || fail "the screen of checkpoint 2 opens"
tap "Restore this checkpoint" || fail "tap Restore this checkpoint"
tap Restore || fail "tap Restore"
see_part() {
	local end=$(($(date +%s) + 10))
	while [ "$(date +%s)" -le "$end" ]; do
		dump
		grep -qF "$1" "$out/ui.xml" && return 0
		sleep 1
	done
	return 1
}
see_part "Not restored" || fail "a restore while the agent works shows why it failed"
shot "$out/7-refused.png"
[ "$(cat "$notes")" = first ] || fail "the refused restore changes nothing"
pass "a restore while the agent works is refused, with the reason"

echo "all steps pass in $SECONDS s"
