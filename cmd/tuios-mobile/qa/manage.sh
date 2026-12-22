#!/usr/bin/env bash
# manage.sh: start, rename and end sessions and panes from the phone.
#
#   qa/manage.sh [-s SERIAL] [-a APK]
#
# Against a scratch daemon on this computer, as first10.sh. The phone
# starts a session, renames it, opens a second pane in it, renames that
# pane, closes it and ends the session. After each step the script reads
# the daemon's own lists, so a step passes only when the daemon changed,
# not when the screen says so. Cancel on each confirm sheet must change
# nothing. QA_THEME=dark or light sets the appearance.
# qa/mutants/manage-close-wrong-pane.patch and
# qa/mutants/manage-cancel-runs.patch are bugs it must catch.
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

manage_cleanup() {
	adb shell svc wifi enable >/dev/null 2>&1 || true
	qa_cleanup
}
trap manage_cleanup EXIT
adb shell svc wifi disable >/dev/null 2>&1 || true

# sessions: the daemon's session names, one a line, sorted.
sessions() { tuios ls --json | jq -r '.[].name' | sort; }
# panes SESSION: the names of the session's panes, one a line, sorted.
panes() {
	tuios list-windows -s "$1" --json |
		jq -r '.windows[] | select(.scratch != true) | (.display_name // .title)' | sort
}
# until_daemon CMD WANT: wait for the output of CMD to be WANT.
until_daemon() {
	local end=$(($(date +%s) + 15))
	while [ "$(eval "$1" 2>/dev/null)" != "$2" ]; do
		[ "$(date +%s)" -gt "$end" ] && return 1
		sleep 1
	done
}
# menu NAME ITEM: open the menu NAME in the header and choose ITEM.
menu() {
	hide_keyboard
	tap "$1" || return 1
	tap "$2"
}

step=1
build
daemon
tuios new-window -s qa --no-focus keep -- sleep 3600 >/dev/null
pass "scratch daemon with the session qa"

step=2
screen_size phone
phone_connects
pass "the phone connects over SSH"

step=3
tap "Sessions" || fail "open Sessions"
before=$(sessions)
tap "New session" || fail "tap New session"
end=$(($(date +%s) + 15))
while [ "$(sessions | wc -l | tr -d ' ')" != 2 ]; do
	[ "$(date +%s)" -gt "$end" ] && fail "the daemon has no new session: $(sessions | tr '\n' ' ')"
	sleep 1
done
fresh=$(comm -13 <(echo "$before") <(sessions))
see "$fresh" 10 || fail "the phone shows the new session $fresh"
see "Session menu" 10 || fail "the new session opens"
# The header is at the top of the screen, above the list of panes.
hy=$(node "Session menu" | center | cut -d' ' -f2)
[ "$hy" -lt 400 ] || fail "the session header is at y $hy, not at the top"
shot "$out/manage-new-session.png"
pass "New session starts a session on the computer and opens it"

step=4
menu "Session menu" "Rename the session" || fail "the session menu offers Rename the session"
typein 1 phone || fail "type the new name"
shot "$out/manage-rename-sheet.png"
tap "Rename" || fail "tap Rename"
until_daemon sessions "$(printf 'phone\nqa')" || fail "the daemon has $(sessions | tr '\n' ' '), not phone and qa"
see "phone" 10 || fail "the header shows the new name"
pass "Rename the session renames it on the computer"

step=5
first=$(panes phone)
menu "Session menu" "New pane" || fail "the session menu offers New pane"
until_daemon "panes phone | wc -l | tr -d ' '" 2 || fail "the session phone has $(panes phone | wc -l) panes, not 2"
see "Pane menu" 10 || fail "the new pane opens"
pass "New pane opens a second pane in the session, and shows it"

step=6
menu "Pane menu" "Rename the pane" || fail "the pane menu offers Rename the pane"
typein 1 build || fail "type the pane name"
tap "Rename" || fail "tap Rename"
until_daemon "panes phone | grep -c build" 1 || fail "the daemon has panes $(panes phone | tr '\n' ' '), none named build"
pass "Rename the pane renames it on the computer"

tap "Split" || fail "open the split choices"
see "Right" 5 || fail "show Right"
see "Below" 5 || fail "show Below"
shot "$out/manage-split.png"
tap "Cancel" || fail "cancel the split"
gone "Below" 5 || fail "close the split choices"
[ "$(panes phone | wc -l)" -eq 2 ] || fail "Cancel created a pane"

step=7
menu "Pane menu" "Close the pane" || fail "the pane menu offers Close the pane"
see "Close the pane build?" 10 || fail "a sheet asks before the pane closes"
shot "$out/manage-close-sheet.png"
tap "Cancel" || fail "tap Cancel"
sleep 3
[ "$(panes phone | wc -l | tr -d ' ')" = 2 ] || fail "Cancel closed a pane: $(panes phone | tr '\n' ' ')"
menu "Pane menu" "Close the pane" || fail "open Close the pane again"
tap "Close the pane" || fail "confirm Close the pane"
until_daemon "panes phone" "$first" || fail "the session phone has $(panes phone | tr '\n' ' '), not only $first"
see "Session menu" 10 || fail "the phone goes back to the session"
shot "$out/manage-closed.png"
pass "Close the pane asks first, Cancel keeps it, and the pane that closes is build"

step=8
menu "Session menu" "End the session" || fail "the session menu offers End the session"
see "End the session phone?" 10 || fail "a sheet asks before the session ends"
see "Its pane closes, and the program in it stops." 5 || fail "the sheet says what ends"
shot "$out/manage-end-sheet.png"
tap "Cancel" || fail "tap Cancel"
sleep 3
[ "$(sessions | wc -l | tr -d ' ')" = 2 ] || fail "Cancel ended a session: $(sessions | tr '\n' ' ')"
menu "Session menu" "End the session" || fail "open End the session again"
see "End the session phone?" 10 || fail "the sheet shows again"
tap "End the session" || fail "confirm End the session"
until_daemon sessions qa || fail "the daemon has $(sessions | tr '\n' ' '), not only qa"
gone "phone" 10 || fail "the phone still shows the session phone"
shot "$out/manage-ended.png"
pass "End the session asks first, Cancel keeps it, and only that session ends"

echo "all steps pass in $(($(date +%s) - started)) s"
