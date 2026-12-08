#!/usr/bin/env bash
# next.sh: the pane menu goes to the next agent that needs the person, as
# the next attention key does in the TUI.
#
#   qa/next.sh [-s SERIAL] [-a APK]
#
# Against a scratch daemon on this computer, as first10.sh. The session qa
# has a quiet pane. While nothing needs the person, its menu does not offer
# the item. Then alpha-build, beta-docs and gamma-tests ask for approval,
# in that order. The item goes from the quiet pane to alpha-build, then to
# beta-docs, then to gamma-tests, then round to alpha-build again, and
# Back after that shows the session.
# qa/mutants/next-*.patch are bugs it must catch.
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

item="Next agent that needs you"
title_is() {
	local end=$(($(date +%s) + 15))
	while [ "$(date +%s)" -le "$end" ]; do
		dump
		[ -n "$(node "$1")" ] && [ -n "$(node "Pane menu")" ] && { [ -z "${2:-}" ] || [ -z "$(node "$2")" ]; } && return 0
		sleep 1
	done
	return 1
}
menu() {
	tap "Pane menu" || fail "open the pane menu"
	sleep 1
	dump
}
close_menu() {
	adb shell input keyevent 4
	sleep 1
}
next() {
	local end=$(($(date +%s) + 40))
	while :; do
		menu
		[ -n "$(node "$item")" ] && break
		if [ "$(date +%s)" -gt "$end" ]; then
			shot "$out/menu-$step.png"
			fail "the pane menu offers $item"
		fi
		close_menu
		sleep 3
	done
	shot "$out/menu-$step.png"
	tap "$item" || fail "tap $item"
}

step=1
build
export SHELL=/bin/sh
daemon "$approvals"
tuios new-window -s qa --no-focus quiet -- sh >/dev/null
pass "scratch daemon with a quiet pane"

step=2
screen_size phone
phone_connects
pass "the phone connects over SSH"

step=3
tap Sessions || fail "open Sessions"
see qa 20 || fail "Sessions shows qa"
sleep 2
tap qa || fail "open the session"
tap quiet || fail "open the quiet pane"
title_is quiet || fail "the quiet pane is open"
menu
see "Copy the selection" 5 || fail "the pane menu shows"
[ -z "$(node "$item")" ] || fail "with nothing that needs the person, the menu does not offer the item"
shot "$out/1-nothing.png"
close_menu
pass "with nothing that needs the person, the menu does not offer the item"

step=4
approval alpha-build
sleep 2
approval beta-docs
sleep 2
approval gamma-tests
next
title_is alpha-build beta-docs || fail "the item opens alpha-build, the one that asked first"
shot "$out/2-alpha.png"
pass "the item opens alpha-build, the one that asked first"

step=5
next
title_is beta-docs alpha-build || fail "the item now opens beta-docs"
shot "$out/3-beta.png"
pass "from alpha-build the item opens beta-docs"

step=6
next
title_is gamma-tests beta-docs || fail "the item now opens gamma-tests"
pass "from beta-docs the item opens gamma-tests, not alpha-build"

step=7
next
title_is alpha-build gamma-tests || fail "the item goes round to alpha-build"
pass "from gamma-tests the item goes round to alpha-build"

step=8
tap Back || fail "go back"
sleep 2
dump
[ -n "$(node quiet)" ] && [ -n "$(node alpha-build)" ] && [ -z "$(node "Pane menu")" ] ||
	fail "Back shows the session, not an earlier pane"
shot "$out/4-session.png"
pass "Back after the turns shows the session, not an earlier pane"

echo "all steps pass in $SECONDS s"
