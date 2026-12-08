#!/usr/bin/env bash
# multiwindow.sh: split screen and freeform windows on a large-screen
# emulator, against a scratch daemon as first10.sh.
#
#   qa/multiwindow.sh [-s SERIAL] [-a APK]
#
# It needs an emulator whose launcher offers Split in Recents and whose
# display can take freeform windows, such as the Pixel Fold (open) or a
# tablet profile. The session has a pane with 400 lines of history and an
# agent pane. Each check prints PASS or FAIL and keeps its frame in the
# output folder; the script exits 1 when a check failed. At each size the
# app must keep its process, show the layout of the window's width class
# (FORMFACTORS.md: compact the pane alone, medium the list and the pane,
# expanded the panes as tiles), keep the line of history at the top of the
# pane, and draw its whole window with every button inside it.
#
#  1. Full screen, the pane scrolled into its history; then the link to
#     the computer drops and comes back: the same line, and each line of
#     the history once.
#  2. Split screen with another app: the app in half of the screen, then
#     in two thirds and in a third, then full screen again.
#  3. A freeform window, resized live to compact, medium, expanded and a
#     small square.
#  4. The pane menu opens on a tap; text typed in the pane's message box,
#     then the window resized: the text is still there.
#
# The emulator draws a freeform window that is made full screen at its old
# size, as it does for every app, so the freeform steps come last.
#
# Each file in qa/mutants/multiwindow-*.patch is a bug it must catch.
# shellcheck disable=SC2016 # the checks are eval'd strings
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
		cp "$out/ui.xml" "$out/fail-$step.xml" 2>/dev/null || true
		failed=1
	fi
}
has() { [ -n "$(node "$1")" ]; }

mw_cleanup() {
	adb shell cmd window set-display-windowing-mode 1 >/dev/null 2>&1 || true
	adb shell svc wifi enable >/dev/null 2>&1 || true
	qa_cleanup
}
trap mw_cleanup EXIT
# The emulator's Wi-Fi drops now and then, which ends the link to the host;
# its mobile data reaches the host as well and stays up.
adb shell svc wifi disable >/dev/null

read -r screen_w screen_h < <(adb shell wm size | sed -nE 's/.*: ([0-9]+)x([0-9]+).*/\1 \2/p' | tail -1)
density=$(adb shell wm density | sed -nE 's/.*: ([0-9]+).*/\1/p' | tail -1)

# bounds LINE: the four edges of a node of the tree, or of a task of
# am stack list.
bounds() { sed -E 's/.*bounds="?\[([0-9]+),([0-9]+)\]\[([0-9]+),([0-9]+)\]"?.*/\1 \2 \3 \4/'; }
term_node() { tr '>' '\n' <"$out/ui.xml" | grep -F 'text="history line' | head -1 || true; }
top_line() { term_node | sed -E 's/.*text="history line ([0-9]+).*/\1/'; }
edge() { term_node | bounds | cut -d' ' -f"$1"; }
app_pid() { adb shell pidof "$pkg" | tr -d '\r'; }
task_id() { adb shell am stack list | sed -nE "s/.*taskId=([0-9]+): $pkg.*/\1/p" | head -1; }
# app_box: the edges of the app's window on the screen.
app_box() { adb shell am stack list | grep "taskId=[0-9]*: $pkg" | head -1 | bounds; }
# width_dp: the width of the app's window in dp.
width_dp() {
	local l r
	read -r l _ r _ < <(app_box)
	echo $(((r - l) * 160 / density))
}
# class: the width class of the app's window, as appui.WidthClassOf.
class() {
	local w
	w=$(width_dp)
	if [ "$w" -lt 600 ]; then echo compact; elif [ "$w" -lt 840 ]; then echo medium; else echo expanded; fi
}
# painted NAME: the frame shows the app's background, not black, at the
# far corner of its window, so the app drew the whole window.
painted() {
	local r b
	read -r _ _ r b < <(app_box)
	[ "$(magick "$out/$1.png" -crop "24x24+$((r - 60))+$((b - 60))" +repage -format '%[fx:mean > 0.02]' info:)" = 1 ]
}
# inside: every text and button of the app shown in its window is inside
# it from top to bottom. A key bar lists keys it has no room for, to the
# right of the window, and those are left out.
inside() {
	local l t r b
	read -r l t r b < <(app_box)
	tr '>' '\n' <"$out/ui.xml" | grep -F "package=\"$pkg\"" | grep -E 'text="[^"]+"|content-desc="[^"]+"' | bounds |
		awk -v l="$l" -v t="$t" -v r="$r" -v b="$b" '$3 > $1 && $1 >= l && $1 < r && ($2 < t || $4 > b + 1) {bad = 1; print "outside the window: " $0 > "/dev/stderr"} END {exit bad}'
}
# laid_out CLASS: the screen has the layout of the class.
laid_out() {
	[ -n "$(term_node)" ] || return 1
	case $1 in
	compact) ! has qa ;;
	medium) has qa && ! has agent1 && [ "$(node qa | bounds | cut -d' ' -f3)" -le "$(edge 1)" ] ;;
	expanded) has agent1 ;;
	esac
}
# settle: wait up to a minute for the history pane to show.
settle() {
	local _
	for _ in $(seq 20); do
		dump
		[ -n "$(term_node)" ] && return 0
		sleep 3
	done
	return 1
}
# resize R B: move the freeform window to the edges 0, the status bar's
# bottom, R and B. A window put under the status bar moves below it, but
# the emulator then draws it where it was asked for, at the top.
bar=$(adb shell dumpsys window | sed -nE 's/.*type=statusBars frame=\[0,0\]\[[0-9]+,([0-9]+)\].*/\1/p' | head -1)
resize() {
	adb shell am task resize "$(task_id)" 0 "${bar:-0}" "$1" "$2" >/dev/null
	sleep 4
}
# keeps NAME: the checks of a window size.
keeps() {
	local want
	settle || true
	want=$(class)
	shot "$out/$step-$1.png"
	check "$1 ($(width_dp) dp): the $want layout" laid_out "$want"
	check "$1: the history pane at line $before" eval '[ "$(top_line)" = "$before" ]'
	check "$1: the same app process, so no new link" eval '[ "$(app_pid)" = "$pid" ]'
	check "$1: every text and button is inside the window" inside
	check "$1: the app draws its whole window" painted "$step-$1"
}
# divider X: drag the split screen's divider to x.
divider() {
	local x
	local l
	read -r l _ < <(app_box)
	x=$((l - 12))
	adb shell input swipe "$x" $((screen_h / 2)) "$1" $((screen_h / 2)) 1500
	sleep 5
}
# scroll_up: drag the history pane's text down, into its history, until
# line 320 or an older one is at the top. The view is then more rows into
# the history than a pane at any size has, so a window that makes the pane
# taller leaves the same line at the top.
scroll_up() {
	local x y top _
	for _ in $(seq 8); do
		dump
		top=$(top_line)
		[ -n "$top" ] && [ "$top" -le 320 ] && return 0
		read -r x y < <(term_node | center)
		adb shell input swipe "$x" "$((y - 300))" "$x" "$((y + 300))" 400
		sleep 2
	done
}
# link_drops: stop the SSH server the phone reaches and start it again, as
# when the phone loses its network for a moment.
link_drops() {
	kill "$devhost_pid" 2>/dev/null || true
	wait "$devhost_pid" 2>/dev/null || true
	sleep 3
	"$dir/bin/devhost" -dir "$dir/dev" -listen "127.0.0.1:$port" -tuios "$dir/bin/tuios" -device phone >>"$out/devhost.log" 2>&1 &
	devhost_pid=$!
	local end=$(($(date +%s) + 60))
	until grep -q 'signed in' <(tail -n +"$signed" "$out/devhost.log"); do
		[ "$(date +%s)" -gt "$end" ] && return 1
		sleep 2
	done
	sleep 4
}
# in_order: the history pane shows each of its lines once, in order.
in_order() {
	term_node | sed -E 's/.*text="([^"]*)".*/\1/; s/&#10;/\n/g' | sed -nE 's/^history line ([0-9]+).*/\1/p' |
		awk 'NR > 1 && $1 != p + 1 {bad = 1} {p = $1} END {exit bad}'
}
# scroll_to_end: drag the history pane's text up a few rows at a time
# until its last line, 400, is in view.
scroll_to_end() {
	local x y _
	for _ in $(seq 30); do
		dump
		term_node | grep -q 'history line 400' && return 0
		read -r x y < <(term_node | center)
		adb shell input swipe "$x" "$((y + 100))" "$x" "$((y - 100))" 800
		sleep 1
	done
	return 1
}
# desc TEXT: tap the node whose content description is TEXT.
desc() {
	dump
	local n
	n=$(tr '>' '\n' <"$out/ui.xml" | grep -F "content-desc=\"$1\"" | head -1 || true)
	[ -n "$n" ] || return 1
	# shellcheck disable=SC2046
	adb shell input tap $(echo "$n" | center)
	sleep 2
}

build
export SHELL=/bin/sh
daemon "$approvals"
tuios new-window -s qa --no-focus history -- sh -c 'seq 1 400 | sed "s/^/history line /"; exec sh' >/dev/null
approval agent1
adb shell cmd window set-display-windowing-mode 1 >/dev/null
phone_connects
tap Sessions || fail "open Sessions"
tap qa || fail "open the session"
sleep 3
settle || fail "the stage shows the history pane"
# shellcheck disable=SC2046
adb shell input tap $(term_node | center)
sleep 2
scroll_up
before=$(top_line)
if [ -z "$before" ] || [ "$before" -gt 320 ]; then
	fail "scroll the history pane up (top line '$before')"
fi
# shellcheck disable=SC2034 # read in the eval'd checks
pid=$(app_pid)

step=1
keeps full
signed=$(($(wc -l <"$out/devhost.log") + 1))
link_drops || fail "the phone signs in again after the link drops"
keeps "link back"
scroll_to_end || fail "scroll the history pane to its last line"
shot "$out/1-end.png"
check "link back: the history shows each line once, in order" in_order
scroll_up
before=$(top_line)

step=2
adb shell am start -a android.settings.SETTINGS >/dev/null
sleep 3
adb shell am start -n "$pkg/$act" >/dev/null
sleep 3
adb shell input keyevent KEYCODE_APP_SWITCH
sleep 3
tap Split || fail "tap Split in Recents"
sleep 2
desc Settings || fail "choose Settings for the other half"
sleep 5
adb shell am stack list | grep -q "taskId=[0-9]*: $pkg.*bounds=\[[1-9]" || fail "the app is in the right half"
# The tree holds the window in focus only, so a tap on the pane's title
# gives the app the focus.
read -r l t r _ < <(app_box)
adb shell input tap $((l + (r - l) * 2 / 5)) $((t + 200))
sleep 2
keeps half
divider $((screen_w / 3))
keeps "two-thirds"
divider $((screen_w * 2 / 3))
keeps third
divider 0
keeps "full again"

step=3
adb shell cmd window set-display-windowing-mode 5 >/dev/null
adb shell am start -n "$pkg/$act" --windowingMode 5 >/dev/null
sleep 5
px() { echo $(($1 * density / 160)); }
resize "$(px 400)" $((screen_h * 9 / 10))
keeps compact
resize "$(px 700)" $((screen_h * 9 / 10))
keeps medium
resize "$screen_w" $((screen_h * 9 / 10))
keeps expanded
resize "$(px 380)" "$(px 380)"
keeps small

step=4
resize "$(px 400)" $((screen_h * 9 / 10))
tap "Pane menu" || fail "open the pane menu"
shot "$out/4-menu.png"
tap Messages || fail "choose Messages"
typein 1 draft-kept || fail "type in the message box"
hide_keyboard
shot "$out/4a-draft.png"
resize "$(px 700)" $((screen_h * 9 / 10))
dump
check "medium: the message box keeps its text" has draft-kept
shot "$out/4b-medium.png"
resize "$(px 400)" $((screen_h * 9 / 10))
dump
check "compact again: the message box keeps its text" has draft-kept
shot "$out/4c-compact.png"

echo "frames and log: $out"
exit "$failed"
