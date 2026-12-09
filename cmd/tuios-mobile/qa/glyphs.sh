#!/usr/bin/env bash
# glyphs.sh: block and box drawing characters on the cell grid, with no
# seam between cells, on a real screen.
#
#   qa/glyphs.sh [-s SERIAL] [-a APK]
#
# Against a scratch daemon on this computer, as first10.sh. A pane in the
# session qa draws block art: full blocks, cells with a background colour,
# upper and lower halves that meet, left and right halves around full
# blocks, and a box of light lines, each in a colour of its own. The script
# opens the pane at three text sizes (the default, three steps larger and
# two steps smaller, from the pane menu) and keeps a frame of each. For each frame it makes a
# mask of each colour: inside each filled shape no pixel may be the pane's
# ground, and each side of the box must be one unbroken line.
# qa/mutants/glyphs-from-font.patch is a bug it must catch: the app takes
# the characters from the font again.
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

# mask FRAME COLOUR OUT: white where the frame has the colour, else black.
mask() {
	magick "$1" -alpha off -fuzz 12% -fill black +opaque "$2" -fill white -opaque "$2" -colorspace gray "$3"
}
# solid FRAME COLOUR: the box around the pixels of the colour holds only
# that colour, one pixel in from its edges.
solid() {
	local m="$out/mask.png" min
	mask "$1" "$2" "$m"
	min=$(magick "$m" -trim +repage -shave 1x1 -format '%[fx:minima]' info:)
	echo "  $2: box $(magick "$m" -format '%@' info:), lowest $min" >>"$out/check.log"
	[ "$min" = 1 ]
}
# lines FRAME COLOUR: in the box around the pixels of the colour, the top
# half and the bottom half each have a row of the colour, and the left
# half and the right half each have a column of it.
lines() {
	local m="$out/mask.png" w h half
	mask "$1" "$2" "$m"
	magick "$m" -trim +repage "$out/box.png"
	w=$(magick "$out/box.png" -format '%w' info:)
	h=$(magick "$out/box.png" -format '%h' info:)
	for half in "100%x50%+0+0 1x$h" "100%x50%+0+$((h / 2)) 1x$h" "50%x100%+0+0 ${w}x1" "50%x100%+$((w / 2))+0 ${w}x1"; do
		local crop scale top
		read -r crop scale <<<"$half"
		top=$(magick "$out/box.png" -crop "$crop" +repage -scale "$scale!" -format '%[fx:maxima]' info:)
		echo "  lines $scale $crop: best $top" >>"$out/check.log"
		[ "$(echo "$top >= 0.99" | bc)" = 1 ] || return 1
	done
}

step=1
build
daemon
cat >"$dir/art.sh" <<'EOF'
#!/bin/sh
e=$(printf '\033')
draw() {
	printf '%s[?25l%s[H%s[2J' "$e" "$e" "$e"
	printf '%s[38;2;255;0;0m' "$e"
	for r in 2 3 4 5 6; do printf '%s[%d;3H██████████' "$e" $r; done
	printf '%s[0m%s[48;2;0;0;255m' "$e" "$e"
	for r in 2 3 4 5 6; do printf '%s[%d;16H          ' "$e" $r; done
	printf '%s[0m%s[38;2;0;255;0m' "$e" "$e"
	printf '%s[8;3H┌────────┐%s[9;3H│        │%s[10;3H│        │%s[11;3H└────────┘' "$e" "$e" "$e" "$e"
	printf '%s[0m%s[38;2;255;255;0m' "$e" "$e"
	printf '%s[8;16H▄▄▄▄▄▄▄▄▄▄%s[9;16H▀▀▀▀▀▀▀▀▀▀' "$e" "$e"
	printf '%s[0m%s[38;2;255;0;255m' "$e" "$e"
	printf '%s[10;16H▐████████▌%s[11;16H▐████████▌' "$e" "$e"
	printf '%s[0m' "$e"
}
trap draw WINCH
draw
while :; do sleep 0.2; done
EOF
chmod +x "$dir/art.sh"
tuios new-window -s qa --no-focus art -- "$dir/art.sh" >/dev/null || fail "start the art pane"
pass "scratch daemon with a pane of block art"

step=2
screen_size phone
QA_THEME=${QA_THEME:-dark} phone_connects
pass "the phone connects over SSH"

step=3
tap "Sessions" || fail "open Sessions"
see "qa" 30 || fail "Sessions lists the session qa"
tap "qa" || fail "open the session qa"
tap "art" || fail "open the pane art"
see "Pane menu" 10 || fail "the pane opens"
pass "the pane of block art opens"

# check NAME: keep a frame as NAME.png and check it.
check_frame() {
	sleep 2
	shot "$out/$1.png"
	echo "$1" >>"$out/check.log"
	solid "$out/$1.png" "rgb(255,0,0)" || fail "$1: a seam between the full blocks"
	solid "$out/$1.png" "rgb(0,0,255)" || fail "$1: a seam between the cells with a background"
	solid "$out/$1.png" "rgb(255,255,0)" || fail "$1: a seam between the upper and lower halves"
	solid "$out/$1.png" "rgb(255,0,255)" || fail "$1: a seam between the left and right halves and the full blocks"
	lines "$out/$1.png" "rgb(0,255,0)" || fail "$1: a side of the box has a break"
}
# text ITEM N: choose the pane menu's ITEM N times.
text() {
	local _
	for _ in $(seq "$2"); do
		tap "Pane menu" || fail "open the pane menu"
		tap "$1" || fail "choose $1"
	done
}

step=4
check_frame "text-default"
pass "default text size: no seam"

step=5
text "Larger text" 3
check_frame "text-larger"
pass "text three steps larger: no seam"

step=6
text "Smaller text" 5
check_frame "text-smaller"
pass "text two steps smaller than the default: no seam"

echo "all steps pass in $(($(date +%s) - started)) s"
