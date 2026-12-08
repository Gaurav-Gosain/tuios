#!/usr/bin/env bash
# fold.sh: fold postures and rotation on a foldable emulator, against a
# scratch daemon as first10.sh.
#
#   qa/fold.sh [-s SERIAL] [-a APK]
#
# It needs a foldable AVD with a hinge sensor, such as the Pixel Fold or
# the Pixel 9 Pro Fold profile. It turns the hinge and the screen with the
# emulator console, as a person opens, half closes and turns the phone. The
# session has a pane with 400 lines of history, an agent pane and a shell.
# Each check prints PASS or FAIL and keeps its frame in the output folder;
# the script exits 1 when a check failed.
#
#  1. Open flat, then shut before any tap: the outer screen shows the
#     pane the stage has in focus. Open again: a tap moves the focus to
#     the history pane, the stage shows it, and the tap marks no cell.
#  2. Book (half open, hinge down the middle): the list is left of the
#     hinge, the pane right of it, and no text, button or pane edge crosses
#     the hinge. The cursor block is in the cell after the prompt.
#  3. Tabletop (half open, turned): the focused pane is above the hinge,
#     its keys and its reply box below, and nothing crosses the hinge. The
#     pane's text has the same size as in book.
#  4. Open flat again, then tabletop: the text typed in the reply box is
#     still there.
#  5. The pane scrolled into its history, then the phone shut: the outer
#     screen shows the same pane, at the same line of its history.
#  6. Turned to landscape and back: the same pane, at the same line.
#  7. Open again: the stage shows the pane.
#
# Each file in qa/mutants/fold-*.patch is a bug it must catch.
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

# The emulator reports a fold to apps only with the display feature set,
# and it locks the screen when the phone shuts unless told to stay awake.
feature=$(adb shell cmd overlay lookup android android:string/config_display_features 2>/dev/null | tr -d '\r')
case $feature in
fold-\[*) ;;
*) echo "fold.sh: $serial is not a foldable with a hinge (display features: '$feature')" >&2; exit 2 ;;
esac
read -r fold_l _ < <(echo "$feature" | sed -E 's/^fold-\[([0-9]+),.*/\1/')
fold_cleanup() {
	adb emu sensor set hinge-angle0 180 >/dev/null 2>&1 || true
	adb shell wm user-rotation free >/dev/null 2>&1 || true
	adb shell settings delete global display_features >/dev/null 2>&1 || true
	adb shell settings delete system fold_lock_behavior_setting >/dev/null 2>&1 || true
	adb shell svc wifi enable >/dev/null 2>&1 || true
	qa_cleanup
}
trap fold_cleanup EXIT
adb shell settings put global display_features "$feature" >/dev/null
adb shell settings put system fold_lock_behavior_setting stay_awake_on_fold_key >/dev/null
# The emulator's Wi-Fi drops now and then, which ends the link to the host;
# its mobile data reaches the host as well and stays up.
adb shell svc wifi disable >/dev/null

# hinge DEGREES: open the phone to the angle: 180 is flat, 90 half open, 0
# shut. Shut, the outer screen shows the app.
hinge() {
	adb emu sensor set hinge-angle0 "$1" >/dev/null
	if [ "$1" = 0 ]; then shot_display=2; else shot_display=1; fi
	sleep 4
	adb shell input keyevent KEYCODE_WAKEUP >/dev/null
	adb shell wm dismiss-keyguard >/dev/null 2>&1 || true
	sleep 2
}
# turn N: turn the screen: 0 upright, 1 a quarter turn.
turn() {
	adb shell wm user-rotation lock "$1" >/dev/null
	sleep 5
}
# keyboard_top: the top edge of the on-screen keyboard, or the bottom of the
# screen when none shows.
keyboard_top() {
	local top=""
	if adb shell dumpsys input_method | grep -q 'mInputShown=true'; then
		top=$(adb shell dumpsys window windows | grep -A40 'Window{[^}]*InputMethod}' |
			sed -nE 's/.*touchable region=SkRegion\(\([0-9]+,([0-9]+),.*/\1/p' | head -1)
	fi
	echo "${top:-99999}"
}
# settle: wait up to a minute for the history pane to show, as after a
# posture change the link to the host can drop and come back.
settle() {
	local _
	for _ in $(seq 20); do
		dump
		[ -n "$(term_node)" ] && return 0
		sleep 3
	done
	return 1
}
# bounds LINE: the four edges of a node line of the tree.
bounds() { sed -E 's/.*bounds="\[([0-9]+),([0-9]+)\]\[([0-9]+),([0-9]+)\]".*/\1 \2 \3 \4/'; }
# crossing x|y AT: the texts and buttons that cross the line x=AT or y=AT,
# leaving out what fills the whole screen.
crossing() {
	tr '>' '\n' <"$out/ui.xml" | grep -E 'text="[^"]+"|clickable="true"' | grep 'bounds=' | while read -r line; do
		# shellcheck disable=SC2046
		set -- $(echo "$line" | bounds)
		case $axis in
		x) [ "$1" -lt "$at" ] && [ "$3" -gt "$at" ] && [ $(($3 - $1)) -lt "$span" ] && echo "$line" ;;
		y) [ "$2" -lt "$at" ] && [ "$4" -gt "$at" ] && [ $(($4 - $2)) -lt "$span" ] && echo "$line" ;;
		esac
	done || true
}
nothing_crosses() {
	axis=$1 at=$2 span=$3
	[ -z "$(crossing)" ]
}
# term_node WORD: the node line of the terminal that shows WORD.
term_node() { tr '>' '\n' <"$out/ui.xml" | grep -F 'text="history line' | head -1 || true; }
# top_line: the number of the first history line the history pane shows.
top_line() { term_node | sed -E 's/.*text="history line ([0-9]+).*/\1/'; }
# edge 1|2|3|4: one edge of the history pane: left, top, right, bottom.
edge() { term_node | bounds | cut -d' ' -f"$1"; }
# crop PNG: the history pane's box in a frame, as a magick crop.
crop() { echo "$(($(edge 3) - $(edge 1)))x$(($(edge 4) - $(edge 2)))+$(edge 1)+$(edge 2)"; }
# cursor_box PNG: left, top, right and bottom of the cursor block in the
# history pane, in frame pixels.
cursor_box() {
	magick "$1" -crop "$(crop)" +repage -fuzz 2% -fill red -opaque 'rgb(198,198,201)' -fuzz 0 \
		-fill black +opaque red -fill white -opaque red -morphology Open Square:3 -bordercolor black -trim \
		-format "%[fx:page.x+$(edge 1)] %[fx:page.y+$(edge 2)] %[fx:page.x+w+$(edge 1)] %[fx:page.y+h+$(edge 2)]" info:
}
# cursor_at_prompt PNG: the cursor block is in the cell after "sh-3.2$ ",
# where the shell's cursor is: the "2" three cells left of it sits inside
# the block's row, clear of its top and bottom, and the "$" has ink.
cursor_at_prompt() {
	local x0 y0 x1 y1 cw ch gx gy gw gh dollar
	read -r x0 y0 x1 y1 < <(cursor_box "$1")
	cw=$((x1 - x0)) ch=$((y1 - y0))
	[ "$cw" -gt 4 ] && [ "$ch" -gt 10 ] || return 1
	read -r gx gy gw gh < <(magick "$1" -crop "${cw}x${ch}+$((x0 - 3 * cw))+$y0" +repage \
		-colorspace gray -threshold 50% -negate -bordercolor black -trim -format '%[fx:page.x] %[fx:page.y] %w %h' info:)
	dollar=$(magick "$1" -crop "${cw}x${ch}+$((x0 - 2 * cw))+$y0" +repage -colorspace gray -threshold 50% -negate -format '%[fx:round(mean*w*h)]' info:)
	echo "cursor $x0,$y0 to $x1,$y1; the 2 before it is $gh high at $gy in the row; the \$ has $dollar ink pixels"
	[ "$gh" -gt $((ch / 3)) ] && [ "$gh" -lt "$ch" ] && [ "$gy" -ge $((ch / 8)) ] && [ $((gy + gh)) -le $((ch - ch / 8)) ] && [ "$dollar" -gt 20 ]
}
# cursor_height PNG: the height of the cursor block, one row of text.
cursor_height() { cursor_box "$1" | awk '{print $4 - $2}'; }
# no_mark PNG: no cell of the history pane has the selection's color.
no_mark() {
	[ "$(magick "$1" -crop "$(crop)" +repage -fx '(b-r)>0.15' -format '%[fx:round(mean*w*h)]' info:)" = 0 ]
}
# tap_term: tap the history pane's terminal.
tap_term() {
	dump
	# shellcheck disable=SC2046
	adb shell input tap $(term_node | center)
	sleep 2
}
# scroll_up: drag the history pane's text down, into its history, until
# its last line is out of view.
scroll_up() {
	local x y _
	for _ in 1 2 3; do
		dump
		read -r x y < <(term_node | center)
		adb shell input swipe "$x" "$((y - 300))" "$x" "$((y + 300))" 400
		sleep 1
		adb shell input swipe "$x" "$((y - 300))" "$x" "$((y + 300))" 400
		sleep 2
		dump
		term_node | grep -q 'history line 400' || return 0
	done
}

build
export SHELL=/bin/sh
daemon "$approvals"
tuios new-window -s qa --no-focus history -- sh -c 'seq 1 400 | sed "s/^/history line /"; exec sh' >/dev/null
approval agent1
turn 0
hinge 180
phone_connects
tap Sessions || fail "open Sessions"
tap qa || fail "open the session"
sleep 3
dump
[ -n "$(term_node)" ] || fail "the stage shows the history pane"

step=1
# Before any tap, the stage's own focus carries to the outer screen.
hinge 0
dump
check "shut before a tap: the outer screen shows a pane, not the list" has esc
shot "$out/1a-shut-untapped.png"
hinge 180
tap_term

step=1
dump
check "flat: the stage shows the history pane" eval '[ -n "$(term_node)" ]'
shot "$out/1-flat.png"
check "flat: a tap on the pane leaves no cell marked" no_mark "$out/1-flat.png"
check "flat: the cursor is in the cell after the prompt" cursor_at_prompt "$out/1-flat.png"

step=2
hinge 90
dump
wide=$(tr '>' '\n' <"$out/ui.xml" | grep -m1 'bounds=' | bounds | cut -d' ' -f3)
check "book: nothing crosses the hinge at x=$fold_l" nothing_crosses x "$fold_l" $((wide * 9 / 10))
check "book: the list is left of the hinge" eval '[ "$(node qa | bounds | cut -d" " -f3)" -le "$fold_l" ]'
check "book: the pane is right of the hinge" eval '[ -n "$(term_node)" ] && [ "$(edge 1)" -ge "$fold_l" ]'
crossing >"$out/2-crossing.txt"
shot "$out/2-book.png"
check "book: the cursor is in the cell after the prompt" cursor_at_prompt "$out/2-book.png"
book_row=$(cursor_height "$out/2-book.png")

step=3
turn 1
dump
# A quarter turn puts the fold across the screen, as far from the top as
# it was from the right.
w0=$(adb shell wm size | sed -nE 's/.*: ([0-9]+)x[0-9]+.*/\1/p' | tail -1)
fold_y=$((w0 - fold_l))
tall=$(tr '>' '\n' <"$out/ui.xml" | grep -m1 'bounds=' | bounds | cut -d' ' -f4)
check "tabletop: nothing crosses the hinge at y=$fold_y" nothing_crosses y "$fold_y" $((tall * 9 / 10))
check "tabletop: the focused pane is above the hinge" eval '[ -n "$(term_node)" ] && [ "$(edge 4)" -le "$fold_y" ]'
check "tabletop: its keys are below the hinge" eval 'has esc && [ "$(node esc | bounds | cut -d" " -f2)" -ge "$fold_y" ]'
crossing >"$out/3-crossing.txt"
shot "$out/3-tabletop.png"
check "book draws the pane's text at the tabletop size" eval '[ "$(cursor_height "$out/3-tabletop.png")" -ge $((book_row - 2)) ] && [ "$(cursor_height "$out/3-tabletop.png")" -le $((book_row + 2)) ]'

step=4
settle || fail "the history pane shows again in tabletop"
typein 1 draft-kept || fail "type in the reply box"
check "tabletop: the reply box shows above the keyboard" eval '[ "$(node draft-kept | bounds | cut -d" " -f4)" -le "$(keyboard_top)" ]'
shot "$out/4a-tabletop-typing.png"
hide_keyboard
turn 0
hinge 180
dump
check "flat again: the stage shows the history pane" eval '[ -n "$(term_node)" ]'
hinge 90
turn 1
dump
check "tabletop again: the reply box keeps its text" has draft-kept
shot "$out/4-tabletop-draft.png"
turn 0
hinge 180

step=5
scroll_up
before=$(top_line)
if [ -z "$before" ] || term_node | grep -q 'history line 400'; then
	fail "scroll the history pane up (top line '$before')"
fi
shot "$out/5a-scrolled.png"
hinge 0
dump
check "shut: the outer screen shows the history pane, not the list" eval '[ -n "$(term_node)" ] && ! has agent1'
check "shut: the pane shows line $before at the top" eval '[ "$(top_line)" = "$before" ]'
shot "$out/5-shut.png"

step=6
turn 1
dump
check "landscape: the history pane at line $before" eval '[ "$(top_line)" = "$before" ]'
shot "$out/6a-landscape.png"
turn 0
dump
check "upright again: the history pane at line $before" eval '[ "$(top_line)" = "$before" ] && ! has agent1'
shot "$out/6-upright.png"

step=7
hinge 180
dump
check "open again: the stage shows the history pane" eval '[ -n "$(term_node)" ] && has esc'
shot "$out/7-open.png"

echo "frames and log: $out"
exit "$failed"
