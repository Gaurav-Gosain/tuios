#!/usr/bin/env bash
# progress.sh: the session list shows what a program in a pane reports
# with OSC 7501: its state, its message and its progress.
#
#   qa/progress.sh [-s SERIAL] [-a APK]
#
# Against a scratch daemon on this computer, as first10.sh. The pane build
# reports working at 40 percent, then at 80 percent, then done. The pane
# plain reports nothing. The session list must show each report on the
# row of build alone. qa/mutants/progress-*.patch are bugs it must catch.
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
export SHELL=/bin/sh
daemon
cat >"$dir/work/prog.sh" <<'EOF'
t=$1 w=$2
"$t" status working --app build --msg Compiling --progress 40
while [ ! -f "$w/p80" ]; do sleep 0.5; done
"$t" status working --app build --msg Linking --progress 80
while [ ! -f "$w/pdone" ]; do sleep 0.5; done
"$t" status done --app build --msg Built
exec cat >/dev/null
EOF
tuios new-window -s qa --no-focus build -- sh "$dir/work/prog.sh" "$dir/bin/tuios" "$dir/work" >/dev/null
tuios new-window -s qa --no-focus plain -- sh >/dev/null
pass "scratch daemon with the panes build and plain"

step=2
screen_size phone
phone_connects
pass "the phone connects over SSH"

step=3
tap Sessions || fail "open Sessions"
see qa 20 || fail "Sessions shows qa"
sleep 2
tap qa || fail "open the session"
see build 10 || fail "the session lists build"
shot "$out/1-list.png"
pass "the session lists build and plain"

bars() { grep -o 'text="[0-9]*%"' "$out/ui.xml" | tr '\n' ' ' || true; }

step=4
see "Compiling" 20 || fail "the row of build shows Compiling"
see "40%" 20 || fail "the row of build shows 40%"
[ "$(bars)" = 'text="40%" ' ] || fail "one progress, 40%, got: $(bars)"
shot "$out/2-forty.png"
pass "the row of build shows Compiling at 40%, and plain shows no progress"

step=5
touch "$dir/work/p80"
see "80%" 20 || fail "the row of build shows 80%"
see "Linking" 5 || fail "the row of build shows Linking"
[ "$(bars)" = 'text="80%" ' ] || fail "one progress, 80%, got: $(bars)"
shot "$out/3-eighty.png"
pass "a new report replaces the old one: Linking at 80%"

step=6
touch "$dir/work/pdone"
see "Built" 20 || fail "the row of build shows Built"
gone "80%" 10 || fail "the progress goes when the program is done"
[ -z "$(bars)" ] || fail "done shows no progress, got: $(bars)"
shot "$out/4-done.png"
pass "done shows its message and no progress"

echo "all steps pass in $SECONDS s"
