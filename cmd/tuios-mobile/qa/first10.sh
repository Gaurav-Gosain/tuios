#!/usr/bin/env bash
# first10.sh: the first ten minutes of a new tuios-mobile user, on an
# Android device or emulator, against a scratch tuios daemon on this
# computer. It starts from a clean app, adds the computer by address,
# answers one approval with Allow once and one with Reject, and checks that each
# answer reaches the agent's hook. Then it opens Sessions and Settings.
#
#   qa/first10.sh [-s SERIAL] [-a APK]
#
# The app must be installed, or give -a. The device reaches this computer
# at 10.0.2.2, as an emulator does. The script clears the app's data.
# Each step prints PASS or FAIL. On a failure it keeps the screen and the
# accessibility tree in the output folder, and exits 1.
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
pkg=dev.tuios.mobile
act=dev.mygo.MyGoActivity
port=${QA_PORT:-2299}
here=$(cd "$(dirname "$0")/.." && pwd)
root=$(cd "$here/../.." && pwd)
dir=${QA_DIR:-$(mktemp -d)}
out=$dir/out
mkdir -p "$out" "$dir/bin" "$dir/dev" "$dir/work"
adb() { command adb ${serial:+-s "$serial"} "$@"; }

export XDG_RUNTIME_DIR=$dir/run XDG_CONFIG_HOME=$dir/config XDG_STATE_HOME=$dir/state XDG_CACHE_HOME=$dir/cache XDG_DATA_HOME=$dir/data
mkdir -p "$XDG_RUNTIME_DIR" "$XDG_CONFIG_HOME/tuios"
chmod 700 "$XDG_RUNTIME_DIR"

step=0
started=$(date +%s)
pass() { printf 'PASS %2d  %s\n' "$step" "$1"; }
fail() {
	printf 'FAIL %2d  %s\n' "$step" "$1"
	local id
	id=$(adb shell dumpsys SurfaceFlinger --display-id 2>/dev/null | awk '/^Display /{print $2; exit}')
	adb exec-out screencap ${id:+-d "$id"} -p >"$out/fail-$step.png" 2>/dev/null || true
	cp "$out/ui.xml" "$out/fail-$step.xml" 2>/dev/null || true
	echo "kept: $out"
	exit 1
}

cleanup() {
	if [ -n "${devhost_pid:-}" ]; then kill "$devhost_pid" 2>/dev/null || true; fi
	"$dir/bin/tuios" kill-server >/dev/null 2>&1 || true
}
trap cleanup EXIT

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
# tap TEXT: tap the centre of the node with the text.
tap() {
	see "$1" 10 || return 1
	# shellcheck disable=SC2046
	adb shell input tap $(node "$1" | center)
	sleep 1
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
# answer NAME: wait for the hook of NAME to get its answer, and print it.
answer() {
	local end=$(($(date +%s) + 20))
	while [ "$(date +%s)" -le "$end" ]; do
		if [ -f "$dir/work/$1.json" ]; then cat "$dir/work/$1.json"; return 0; fi
		sleep 1
	done
	return 1
}
approval() {
	"$dir/bin/tuios" new-window -s qa --no-focus "$1" -- "$dir/approve.sh" "$1" >/dev/null
}

step=1
(cd "$root" && nice -n 10 go run ./scripts/deferoverlay &&
	GOFLAGS="$(scripts/goflags.sh)" nice -n 10 go build -overlay=.dev/overlay/overlay.json -o "$dir/bin/tuios" ./cmd/tuios) || fail "build tuios"
(cd "$here" && GOWORK=off nice -n 10 go build -o "$dir/bin/devhost" ./devhost) || fail "build devhost"
cat >"$XDG_CONFIG_HOME/tuios/config.toml" <<'EOF'
[agents.approvals]
enabled = ["claude-code"]
hold_seconds = 600

[hosts.phone]
allow = ["list", "mail", "open", "write", "respond"]
EOF
cat >"$dir/approve.sh" <<EOF
#!/usr/bin/env bash
printf 'Running the auth tests now.\r\n'
printf '%s' '{"hook_event_name":"PermissionRequest","session_id":"qa-'"\$1"'","cwd":"$dir/work","tool_name":"Bash","tool_input":{"command":"go test ./internal/auth/... -count=1"}}' \
	| TUIOS_AGENT=claude-code "$dir/bin/tuios" agent-hook claude-code >"$dir/work/\$1.tmp" 2>&1
mv "$dir/work/\$1.tmp" "$dir/work/\$1.json"
sleep 600
EOF
chmod +x "$dir/approve.sh"
(cd "$dir/work" && "$dir/bin/tuios" new -d qa >/dev/null) || fail "start the scratch daemon"
pass "scratch daemon and binaries"

step=2
if [ -n "$apk" ]; then adb install -r "$apk" >/dev/null || fail "install $apk"; fi
adb shell pm clear "$pkg" >/dev/null || fail "clear the app data (is the app installed?)"
cold=$(adb shell am start -W -n "$pkg/$act" | tr -d '\r' | awk '/TotalTime/ {print $2}')
see "Pair a machine" 20 || fail "a new app shows Pair a machine"
pass "a new app opens on Pair a machine (cold start $cold ms)"

step=3
tap "Type an address" || fail "open Type an address"
dump
key=$(tr '>' '\n' <"$out/ui.xml" | grep -o 'ssh-ed25519 [^"&]*' | head -1 || true)
[ -n "$key" ] || fail "the screen shows the phone's key"
echo "$key" >"$dir/dev/authorized_keys"
"$dir/bin/devhost" -dir "$dir/dev" -listen "127.0.0.1:$port" -tuios "$dir/bin/tuios" -device phone >"$out/devhost.log" 2>&1 &
devhost_pid=$!
pass "the phone shows its key"

step=4
field 1
adb shell input text "10.0.2.2:$port"
field 2
adb shell input text qa
hide_keyboard
tap "Connect" || fail "tap Connect"
end=$(($(date +%s) + 30))
while dump; ! tr '>' '\n' <"$out/ui.xml" | grep -q 'text="Connected'; do
	[ "$(date +%s)" -gt "$end" ] && fail "the machine shows Connected"
	sleep 1
done
pass "the machine connects over SSH"

step=5
approval qa-allow
tap "Inbox" || fail "open the Inbox"
see "qa-allow" 30 || fail "the Inbox shows the approval"
# A wide screen lists the approvals, and shows one when it is chosen.
see "Allow Bash?" 3 || tap "qa-allow" || fail "choose the approval"
see "Allow Bash?" 10 || fail "the approval asks Allow Bash?"
tap "Allow once" || fail "tap Allow once"
got=$(answer qa-allow) || fail "the hook of qa-allow got no answer"
echo "$got" | grep -q '"behavior":"allow"' || fail "Allow reached the hook as: $got"
pass "Allow once reaches the agent"

step=6
approval qa-deny
see "qa-deny" 30 || fail "the Inbox shows the second approval"
see "Reject" 3 || tap "qa-deny" || fail "choose the second approval"
tap "Reject" || fail "tap Reject"
got=$(answer qa-deny) || fail "the hook of qa-deny got no answer"
echo "$got" | grep -q '"behavior":"deny"' || fail "Reject reached the hook as: $got"
pass "Reject reaches the agent"

step=7
tap "Sessions" || fail "open Sessions"
see "qa" 10 || fail "Sessions lists the qa session"
pass "Sessions lists the session"

step=8
tap "Settings" || fail "open Settings"
see "Appearance" 10 || fail "Settings shows Appearance"
pass "Settings opens"

echo "all steps pass in $(($(date +%s) - started)) s"
