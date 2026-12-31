# shellcheck shell=bash disable=SC2034
# lib.sh: the parts the QA scripts share. Source it after the script set
# serial, apk and its own name in qa_name. It makes a scratch tuios daemon
# with its own XDG folders, and drives the app through adb and the
# accessibility tree.
#
# Functions: build, daemon, phone_connects (clears the app data and adds
# this computer by address), dump, node, see, tap, field, hide_keyboard,
# pass, fail.

pkg=dev.tuios.mobile
act=dev.mygo.MyGoActivity
port=${QA_PORT:-2299}
here=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
root=$(cd "$here/../.." && pwd)
dir=${QA_DIR:-$(mktemp -d)}
out=$dir/out
mkdir -p "$out" "$dir/bin" "$dir/dev" "$dir/work"
adb() { command adb ${serial:+-s "$serial"} "$@"; }
tuios() { "$dir/bin/tuios" "$@"; }

export XDG_RUNTIME_DIR=$dir/run XDG_CONFIG_HOME=$dir/config XDG_STATE_HOME=$dir/state XDG_CACHE_HOME=$dir/cache XDG_DATA_HOME=$dir/data
mkdir -p "$XDG_RUNTIME_DIR" "$XDG_CONFIG_HOME/tuios"
chmod 700 "$XDG_RUNTIME_DIR"

step=0
started=$(date +%s)
pass() { printf 'PASS %2d  %s\n' "$step" "$1"; }
fail() {
	printf 'FAIL %2d  %s\n' "$step" "$1"
	shot "$out/fail-$step.png"
	cp "$out/ui.xml" "$out/fail-$step.xml" 2>/dev/null || true
	echo "kept: $out"
	exit 1
}

qa_cleanup() {
	if [ -n "${sized:-}" ]; then
		adb shell wm size reset >/dev/null 2>&1 || true
		adb shell wm density reset >/dev/null 2>&1 || true
	fi
	if [ -n "${devhost_pid:-}" ]; then kill "$devhost_pid" 2>/dev/null || true; fi
	tuios kill-server >/dev/null 2>&1 || true
}
trap qa_cleanup EXIT

# shot FILE: a screenshot of the display shot_display names (1 is the
# first, the default), as a foldable has two and screencap then needs the id
# of one.
shot() {
	local id
	id=$(adb shell dumpsys SurfaceFlinger --display-id 2>/dev/null | awk -v n="${shot_display:-1}" '/^Display /{if (++i == n) {print $2; exit}}')
	adb exec-out screencap ${id:+-d "$id"} -p >"$1" 2>/dev/null || true
}

# screen_size phone|fold|tablet: lay the screen out at a size until the
# script ends. phone is 1080x2400 at 420 dpi (411 dp wide, compact), fold
# the open Pixel Fold's 2076x2152 at 390 (851 dp, expanded), tablet
# 2560x1600 at 320 (1280 dp, large).
screen_size() {
	case $1 in
	phone) adb shell wm size 1080x2400 >/dev/null; adb shell wm density 420 >/dev/null ;;
	medium) adb shell wm size 1400x2400 >/dev/null; adb shell wm density 320 >/dev/null ;;
	fold) adb shell wm size 2076x2152 >/dev/null; adb shell wm density 390 >/dev/null ;;
	tablet) adb shell wm size 2560x1600 >/dev/null; adb shell wm density 320 >/dev/null ;;
	esac
	sized=1
	sleep 2
}

# QA_THEME=dark or light sets the system's appearance before the app
# starts. The emulator does not pass a live change to a running app.
theme() {
	case ${QA_THEME:-} in
	dark) adb shell cmd uimode night yes >/dev/null ;;
	light) adb shell cmd uimode night no >/dev/null ;;
	esac
}

# dump: the accessibility tree of the screen, in $out/ui.xml.
dump() {
	adb shell uiautomator dump /sdcard/qa.xml >/dev/null 2>&1 || true
	adb exec-out cat /sdcard/qa.xml >"$out/ui.xml" 2>/dev/null || true
}
# node TEXT: the first node whose text is TEXT.
node() { tr '>' '\n' <"$out/ui.xml" | grep -F "text=\"$1\"" | head -1 || true; }
center() {
	sed -E 's/.*bounds="\[([0-9]+),([0-9]+)\]\[([0-9]+),([0-9]+)\]".*/\1 \2 \3 \4/' |
		awk '{print int(($1+$3)/2), int(($2+$4)/2)}'
}
# see TEXT [SECONDS]: wait until a node has the text.
see() {
	local end=$(($(date +%s) + ${2:-20}))
	while [ "$(date +%s)" -le "$end" ]; do
		dump
		[ -n "$(node "$1")" ] && return 0
		sleep 1
	done
	return 1
}
# gone TEXT [SECONDS]: wait until no node has the text.
gone() {
	local end=$(($(date +%s) + ${2:-20}))
	while [ "$(date +%s)" -le "$end" ]; do
		dump
		[ -z "$(node "$1")" ] && return 0
		sleep 1
	done
	return 1
}
# tap TEXT: tap the centre of the node with the text.
tap() {
	see "$1" 10 || return 1
	# shellcheck disable=SC2046
	adb shell input tap $(node "$1" | center)
	sleep 1
}
# typein N TEXT: type TEXT into the Nth text field, and check that the
# field holds it. An emulator under load can drop or double a key, so it
# clears the field and types again, up to three times.
typein() {
	local _
	for _ in 1 2 3; do
		field "$1"
		adb shell input keyevent KEYCODE_MOVE_END
		# shellcheck disable=SC2046
		adb shell input keyevent $(printf 'KEYCODE_DEL %.0s' $(seq 40))
		adb shell input text "$2"
		sleep 1
		dump
		[ -n "$(node "$2")" ] && return 0
	done
	return 1
}
# hide_keyboard: close the on-screen keyboard when it shows. With a
# hardware keyboard, as on a foldable emulator, no on-screen keyboard
# shows, and BACK would leave the screen.
hide_keyboard() {
	if adb shell dumpsys input_method | grep -q 'mInputShown=true'; then
		adb shell input keyevent KEYCODE_BACK
		sleep 1
	fi
}
# field N: tap the Nth text field on the screen.
field() {
	dump
	# shellcheck disable=SC2046
	adb shell input tap $(tr '>' '\n' <"$out/ui.xml" | grep 'class="android.widget.EditText"' | sed -n "$1p" | center)
	sleep 1
}

# build: the tuios binary and devhost, into $dir/bin.
build() {
	(cd "$root" && nice -n 10 go run ./scripts/deferoverlay &&
		GOFLAGS="$(scripts/goflags.sh)" nice -n 10 go build -overlay=.dev/overlay/overlay.json -o "$dir/bin/tuios" ./cmd/tuios) || fail "build tuios"
	(cd "$here" && GOWORK=off nice -n 10 go build -o "$dir/bin/devhost" ./devhost) || fail "build devhost"
}

# approvals: the config lines that hold approvals for the phone.
approvals='[agents.approvals]
enabled = ["claude-code"]
hold_seconds = 600'

# approval NAME [COMMAND]: a pane NAME whose Claude Code hook asks to run
# COMMAND.
# Its answer goes to $dir/work/NAME.json.
approval() {
	if [ ! -x "$dir/approve.sh" ]; then
		cat >"$dir/approve.sh" <<EOF
#!/usr/bin/env bash
printf 'Running the auth tests now.\r\n'
printf '%s' '{"hook_event_name":"PermissionRequest","session_id":"qa-'"\$1"'","cwd":"$dir/work","tool_name":"Bash","tool_input":{"command":"'"\$2"'"}}' \
	| TUIOS_AGENT=claude-code "$dir/bin/tuios" agent-hook claude-code >"$dir/work/\$1.tmp" 2>&1
mv "$dir/work/\$1.tmp" "$dir/work/\$1.json"
sleep 600
EOF
		chmod +x "$dir/approve.sh"
	fi
	tuios new-window -s qa --no-focus "$1" -- "$dir/approve.sh" "$1" "${2:-go test ./internal/auth/... -count=1}" >/dev/null
}

# answer NAME [SECONDS]: wait for the hook of NAME to get its answer, and
# print it.
answer() {
	local end=$(($(date +%s) + ${2:-20}))
	while [ "$(date +%s)" -le "$end" ]; do
		if [ -f "$dir/work/$1.json" ]; then cat "$dir/work/$1.json"; return 0; fi
		sleep 1
	done
	return 1
}

# daemon [CONFIG]: a scratch daemon with the session qa, the phone's policy
# and the extra config lines given.
daemon() {
	cat >"$XDG_CONFIG_HOME/tuios/config.toml" <<EOF
[hosts.phone]
allow = ["list", "mail", "open", "write", "respond"]
${1:-}
EOF
	(cd "$dir/work" && tuios new -d qa >/dev/null) || fail "start the scratch daemon"
}

# phone_connects: install the app if given, clear its data, and add this
# computer by address over devhost.
phone_connects() {
	if [ -n "${apk:-}" ]; then adb install -r "$apk" >/dev/null || fail "install $apk"; fi
	adb shell pm clear "$pkg" >/dev/null || fail "clear the app data (is the app installed?)"
	theme
	adb shell am start -W -n "$pkg/$act" >/dev/null
	tap "Type an address" || fail "open Type an address"
	dump
	local key
	key=$(tr '>' '\n' <"$out/ui.xml" | grep -o 'ssh-ed25519 [^"&]*' | head -1 || true)
	[ -n "$key" ] || fail "the screen shows the phone's key"
	echo "$key" >"$dir/dev/authorized_keys"
	"$dir/bin/devhost" -dir "$dir/dev" -listen "127.0.0.1:$port" -tuios "$dir/bin/tuios" -device phone >"$out/devhost.log" 2>&1 &
	devhost_pid=$!
	typein 1 "10.0.2.2:$port" || fail "type the address"
	typein 2 qa || fail "type the user"
	hide_keyboard
	tap "Connect" || fail "tap Connect"
	local end=$(($(date +%s) + 30))
	while dump; ! tr '>' '\n' <"$out/ui.xml" | grep -q 'text="Connected'; do
		[ "$(date +%s)" -gt "$end" ] && fail "the machine shows Connected"
		notify_answer
		sleep 1
	done
	sleep 2
	dump
	notify_answer
}

# notify_answer: when the system asks for notifications, answer with
# QA_NOTIFY (default Allow; Android writes "Don’t allow"), and set
# notify_asked.
notify_answer() {
	grep -q 'package="com.android.permissioncontroller"\|package="com.google.android.permissioncontroller"' "$out/ui.xml" || return 0
	notify_asked=1
	tap "${QA_NOTIFY:-Allow}" || true
	dump
}
