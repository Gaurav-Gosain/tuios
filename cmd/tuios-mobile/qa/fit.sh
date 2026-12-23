#!/usr/bin/env bash
# fit.sh: a pane fits the phone's screen when the phone holds it alone,
# and keeps the desktop's size while a TUI client shows its session.
#
#   qa/fit.sh [-s SERIAL] [-a APK]
#
# Against a scratch daemon on this computer, as first10.sh. A pane in the
# session qa writes its size (stty size) to a file on each SIGWINCH. The
# script opens that pane on the phone, then attaches a TUI client of
# 200x50 to the session, then detaches it, and reads the size each time.
# Then it lays the screen out as a medium window, an open foldable and a
# tablet, where the pane fits the screen at the normal text size while no TUI client shows
# the session and keeps the client's size while one does, and leaves the
# pane. Frames go to the output folder.
# QA_THEME=dark or light sets the appearance.
# qa/mutants/fit-without-yield.patch and fit-medium-as-tiles.patch are bugs
# it must catch.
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

# desktop_attach: a TUI client of 200x50 attaches to the session qa.
desktop_attach() {
	TERM=xterm-256color python3 -I - "$dir/bin/tuios" >"$out/desktop.log" 2>&1 <<-'EOF' &
	import fcntl, os, pty, struct, sys, termios, time
	pid, fd = pty.fork()
	if pid == 0:
	    os.execv(sys.argv[1], [sys.argv[1], "attach", "qa"])
	fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack("HHHH", 50, 200, 0, 0))
	os.kill(pid, 28)
	end = time.time() + 600
	while time.time() < end:
	    try:
	        os.read(fd, 65536)
	    except OSError:
	        break
	EOF
	desktop_pid=$!
}
# desktop_leave: the TUI client of desktop_attach leaves.
desktop_leave() {
	kill "$desktop_pid" 2>/dev/null || true
	pkill -P "$desktop_pid" 2>/dev/null || true
	wait "$desktop_pid" 2>/dev/null || true
}
# size: the pane's size as "ROWS COLS".
size() { cat "$dir/work/size" 2>/dev/null || true; }
# cols_in MIN MAX [SECONDS]: wait until the pane has MIN to MAX columns.
cols_in() {
	local end=$(($(date +%s) + ${3:-15})) c
	while [ "$(date +%s)" -le "$end" ]; do
		c=$(size | awk '{print $2}')
		if [ -n "$c" ] && [ "$c" -ge "$1" ] && [ "$c" -le "$2" ]; then return 0; fi
		sleep 1
	done
	return 1
}

step=1
build
daemon
cat >"$dir/sizer.sh" <<EOF
#!/bin/sh
report() { stty size >"$dir/work/size.tmp"; mv "$dir/work/size.tmp" "$dir/work/size"; printf 'size %s\r\n' "\$(stty size)"; }
trap report WINCH
report
while :; do sleep 0.2; done
EOF
chmod +x "$dir/sizer.sh"
tuios new-window -s qa --no-focus sizer -- "$dir/sizer.sh" >/dev/null || fail "start the sizer pane"
for _ in 1 2 3 4 5; do [ -n "$(size)" ] && break; sleep 1; done
pass "scratch daemon with a pane that reports its size ($(size))"

step=2
screen_size phone
phone_connects
pass "the phone connects over SSH"

step=3
tap "Sessions" || fail "open Sessions"
tap "qa" || fail "open the session qa"
tap "sizer" || fail "open the pane sizer"
tap "Pane menu" || fail "open the pane menu"
tap "Resize pane to fit this device" || fail "request the phone size"
cols_in 30 60 20 || fail "the pane fits the phone: 30 to 60 columns, got $(size)"
pass "the pane fits the phone alone: $(size)"
shot "$out/alone.png"

step=4
desktop_attach
cols_in 80 200 20 || fail "a TUI client attaches: the pane takes its size, got $(size)"
see "sizer" 5 || fail "the phone still shows the pane"
pass "a TUI client shows the session: the pane keeps its size, $(size)"
shot "$out/shared.png"

step=5
desktop_leave
cols_in 30 60 20 || fail "the TUI client leaves: the pane fits the phone again, got $(size)"
pass "the TUI client leaves: the pane fits the phone again, $(size)"

step=6
screen_size medium
cols_in 20 39 30 || fail "a medium window fits the pane beside the list at the normal text size, got $(size)"
pass "a medium window fits the pane beside the list: $(size)"
shot "$out/medium.png"
screen_size fold
cols_in 40 70 30 || fail "an open foldable fits the pane at the normal text size, got $(size)"
pass "an open foldable fits the pane at the normal text size: $(size)"
shot "$out/fold.png"
screen_size tablet
cols_in 40 200 30 || fail "a tablet fits the pane, got $(size)"
tablet=$(size)
[ "$(echo "$tablet" | awk '{print $2}')" -gt 52 ] || fail "a tablet fits more columns than an open foldable, got $tablet"
pass "a tablet fits the pane: $tablet"
shot "$out/tablet.png"
desktop_attach
cols_in 80 200 20 || fail "a TUI client on a tablet: the pane takes its size, got $(size)"
pass "a TUI client shows the session on a tablet: the pane keeps its size, $(size)"
shot "$out/tablet-shared.png"
desktop_leave

step=7
screen_size phone
cols_in 30 60 20 || fail "a phone size again: the pane fits, got $(size)"
pass "a phone size again: the pane fits, $(size)"

step=8
adb shell input keyevent KEYCODE_BACK
sleep 1
adb shell input keyevent KEYCODE_BACK
sleep 1
cols_in 70 200 30 || fail "the phone leaves the pane: the pane gets its size back, got $(size)"
pass "the phone leaves the pane: the pane gets its size back, $(size)"

echo "all steps pass in $(($(date +%s) - started)) s"
