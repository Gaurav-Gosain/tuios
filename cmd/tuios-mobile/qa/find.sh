#!/usr/bin/env bash
# find.sh: find in a pane, and copy and paste from the pane menu.
#
#   qa/find.sh [-s SERIAL] [-a APK]
#
# Against a scratch daemon on this computer, as first10.sh. A pane prints
# 200 lines while the phone shows it, three of them with needle in a
# different case: NEEDLE one, Needle two, needle three. The script opens
# Find in pane, searches for needle and steps through the matches. After
# each step it copies the selection and pastes it back into the pane,
# whose program writes what it gets to a file: so the file proves which
# match the phone selected, not only what the counter says.
# QA_THEME=dark or light sets the appearance.
# qa/mutants/find-case.patch and qa/mutants/find-steps-newer.patch are
# bugs it must catch.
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

find_cleanup() {
	adb shell svc wifi enable >/dev/null 2>&1 || true
	qa_cleanup
}
trap find_cleanup EXIT
adb shell svc wifi disable >/dev/null 2>&1 || true

pasted=$dir/work/pasted.txt
# menu ITEM: choose an item of the pane menu.
menu() {
	hide_keyboard
	tap "Pane menu" || return 1
	tap "$1"
}
# copy_paste: copy the selection and paste it into the pane.
copy_paste() {
	menu "Copy the selection" || return 1
	menu "Paste"
}
# got TEXT: wait for the pane's program to have got TEXT in all.
got() {
	local end=$(($(date +%s) + 10))
	while [ "$(cat "$pasted" 2>/dev/null)" != "$1" ]; do
		[ "$(date +%s)" -gt "$end" ] && return 1
		sleep 1
	done
}

step=1
build
daemon
cat >"$dir/logs.sh" <<EOF
#!/usr/bin/env bash
while [ ! -f "$dir/work/go" ]; do sleep 0.2; done
for i in \$(seq 1 200); do
	case \$i in
	20) echo "line \$i NEEDLE one" ;;
	100) echo "line \$i Needle two" ;;
	180) echo "line \$i needle three" ;;
	*) echo "line \$i" ;;
	esac
done
stty raw -echo
exec cat >"$pasted"
EOF
chmod +x "$dir/logs.sh"
tuios new-window -s qa --no-focus logs -- "$dir/logs.sh" >/dev/null
pass "scratch daemon with a pane that waits to print"

step=2
screen_size phone
phone_connects
pass "the phone connects over SSH"

step=3
tap "Sessions" || fail "open Sessions"
tap "qa" || fail "open the session qa"
tap "logs" || fail "open the pane logs"
sleep 2
touch "$dir/work/go"
sleep 3
menu "Find in pane" || fail "the pane menu offers Find in pane"
adb shell input text needle
see "3 matches" 10 || fail "the search counts 3 matches, in any case"
shot "$out/find-count.png"
pass "Find in pane counts every match, in any case"

step=4
adb shell input keyevent KEYCODE_ENTER
see "3 of 3" 10 || fail "Enter goes to the newest match"
shot "$out/find-newest.png"
copy_paste || fail "copy and paste from the pane menu"
got "needle" || fail "the pane got $(cat "$pasted" 2>/dev/null), not the newest match"
pass "the newest match is selected, and Paste sends it to the pane"

step=5
tap "Previous match" || fail "tap Previous match"
see "2 of 3" 10 || fail "Previous goes to match 2"
shot "$out/find-older.png"
copy_paste || fail "copy and paste match 2"
got "needleNeedle" || fail "the pane got $(cat "$pasted" 2>/dev/null) after match 2"
tap "Previous match" || fail "tap Previous match again"
see "1 of 3" 10 || fail "Previous goes to match 1"
shot "$out/find-oldest.png"
copy_paste || fail "copy and paste match 1"
got "needleNeedleNEEDLE" || fail "the pane got $(cat "$pasted" 2>/dev/null) after match 1"
pass "Previous steps to older matches, deep in the scrollback"

step=6
tap "Previous match" || fail "tap Previous match at the oldest"
see "3 of 3" 10 || fail "Previous at the oldest match goes round to the newest"
tap "Next match" || fail "tap Next match"
see "1 of 3" 10 || fail "Next at the newest match goes round to the oldest"
pass "the matches go round both ways"

step=7
field 1
adb shell input keyevent KEYCODE_MOVE_END
# shellcheck disable=SC2046
adb shell input keyevent $(printf 'KEYCODE_DEL %.0s' $(seq 10))
adb shell input text zebra
see "No match" 10 || fail "a word the pane does not have finds no match"
shot "$out/find-none.png"
hide_keyboard
tap "Close the search" || fail "close the search"
gone "Close the search" 5 || fail "the find bar closes"
pass "a missing word says No match, and the bar closes"

echo "all steps pass in $(($(date +%s) - started)) s"
