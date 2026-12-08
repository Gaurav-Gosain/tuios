#!/usr/bin/env bash
# lastpane.sh: the pane menu goes back to the last pane, as last_pane does
# in the TUI.
#
#   qa/lastpane.sh [-s SERIAL] [-a APK]
#
# Against a scratch daemon on this computer, as first10.sh. The session qa
# has the panes alpha and beta. The phone opens alpha, goes back, and opens
# beta. The pane menu then names alpha as the last pane. Two turns of it
# go to alpha and back to beta, and Back after them shows the session.
# qa/mutants/lastpane-*.patch are bugs it must catch.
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

has_last() { grep -q 'text="Last pane' "$out/ui.xml"; }
title_is() {
	local end=$(($(date +%s) + 15))
	while [ "$(date +%s)" -le "$end" ]; do
		dump
		[ -n "$(node "$1")" ] && [ -z "$(node "$2")" ] && [ -n "$(node "Pane menu")" ] && return 0
		sleep 1
	done
	return 1
}
menu() {
	tap "Pane menu" || fail "open the pane menu"
	sleep 1
	dump
}

step=1
build
export SHELL=/bin/sh
daemon
tuios new-window -s qa --no-focus alpha -- sh >/dev/null
tuios new-window -s qa --no-focus beta -- sh >/dev/null
pass "scratch daemon with the panes alpha and beta"

step=2
screen_size phone
phone_connects
pass "the phone connects over SSH"

step=3
tap Sessions || fail "open Sessions"
see qa 20 || fail "Sessions shows qa"
sleep 2
tap qa || fail "open the session"
tap alpha || fail "open alpha"
title_is alpha beta || fail "the pane alpha is open"
menu
! has_last || fail "with one pane seen, the menu has no Last pane item"
shot "$out/1-menu-first.png"
adb shell input keyevent 4
sleep 1
pass "with one pane seen, the pane menu has no Last pane item"

step=4
title_is alpha beta || fail "the menu closes and alpha stays open"
tap Back || fail "go back to the session"
tap beta || fail "open beta"
title_is beta alpha || fail "the pane beta is open"
menu
see "Last pane: alpha" 5 || fail "the menu names alpha as the last pane"
shot "$out/2-menu-last.png"
pass "the pane menu names alpha as the last pane"

step=5
tap "Last pane: alpha" || fail "choose Last pane: alpha"
title_is alpha beta || fail "Last pane opens alpha"
shot "$out/3-alpha.png"
pass "Last pane opens alpha"

step=6
menu
see "Last pane: beta" 5 || fail "the menu now names beta as the last pane"
tap "Last pane: beta" || fail "choose Last pane: beta"
title_is beta alpha || fail "Last pane opens beta again"
shot "$out/4-beta.png"
pass "a second Last pane goes back to beta"

step=7
tap Back || fail "go back"
sleep 2
dump
[ -n "$(node alpha)" ] && [ -n "$(node beta)" ] && [ -z "$(node "Pane menu")" ] ||
	fail "Back after the turns shows the session with both panes"
shot "$out/5-session.png"
pass "Back after the turns shows the session, not the other pane"

echo "all steps pass in $SECONDS s"
