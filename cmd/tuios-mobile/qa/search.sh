#!/usr/bin/env bash
# search.sh: the Inbox search and the machine pill with one machine.
#
#   qa/search.sh [-s SERIAL] [-a APK]
#
# Against a scratch daemon on this computer, as first10.sh. Two agents ask
# for approval: alpha-build first, then beta-docs. The script searches for
# beta and allows the approval the card shows: the answer must reach
# beta-docs, not alpha-build. Then it searches for a word nothing has,
# and cancels. QA_THEME=dark or light sets the appearance.
# qa/mutants/search-keeps-decision.patch is a bug it must catch.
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

step=1
build
daemon "$approvals"
pass "scratch daemon"

step=2
screen_size phone
phone_connects
pass "the phone connects over SSH"

step=3
approval alpha-build
sleep 2
approval beta-docs
tap "Inbox" || fail "open the Inbox"
see "alpha-build" 30 || fail "the Inbox shows alpha-build"
see "beta-docs" 30 || fail "the Inbox shows beta-docs"
see "Machine: 10.0.2.2" 5 || fail "the machine pill names the one machine"
shot "$out/inbox.png"
pass "the Inbox shows both approvals and names the machine"

step=4
tap "Search" || fail "open the search"
adb shell input text beta
sleep 1
see "beta-docs" 10 || fail "the search keeps beta-docs"
gone "alpha-build" 10 || fail "the search hides alpha-build"
shot "$out/search.png"
pass "the search for beta shows beta-docs alone"

step=5
adb shell input keyevent KEYCODE_BACK
sleep 1
tap "Allow" || fail "tap Allow on the card"
got=$(answer beta-docs) || fail "the hook of beta-docs got no answer"
echo "$got" | grep -q '"behavior":"allow"' || fail "Allow reached beta-docs as: $got"
[ ! -f "$dir/work/alpha-build.json" ] || fail "Allow reached alpha-build: $(cat "$dir/work/alpha-build.json")"
pass "Allow on the found card reaches beta-docs and not alpha-build"

step=6
tap "Clear the search" || fail "clear the search"
adb shell input text zebra
see "No match for zebra." 10 || fail "the search says it found nothing"
shot "$out/nomatch.png"
pass "a search that finds nothing says so"

step=7
tap "Cancel" || fail "tap Cancel"
see "alpha-build" 10 || fail "Cancel shows the whole Inbox again"
see "Inbox" 5 || fail "Cancel shows the title again"
pass "Cancel shows the whole Inbox"

echo "all steps pass in $(($(date +%s) - started)) s"
