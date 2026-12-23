#!/usr/bin/env bash
# preview.sh: open the page of a server in a pane, and comment on it.
#
#   qa/preview.sh [-s SERIAL] [-a APK]
#
# Against a scratch daemon on this computer, as first10.sh. A pane runs a web
# server, and another pane holds a fake Claude Code agent whose program writes
# what is typed into it to a file. The phone may not open pages at first: it
# shows the question to ask the machine. With the right preview the page opens
# in the app. The page tries to start the phone app, to open a new window and
# to reach a second port, and none of that may work. Then the person taps the
# button of the page, writes a comment, and the agent gets it with the element.
# The app needs a MyGo that knows cleartextHosts.
# QA_THEME=dark or light sets the appearance.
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

web=${QA_WEB_PORT:-5183}
other=$((web + 1))
other_pid=
preview_cleanup() {
	if [ -n "$other_pid" ]; then kill "$other_pid" 2>/dev/null || true; fi
	qa_cleanup
}
trap preview_cleanup EXIT

typed=$dir/work/typed.txt
# allow RIGHT...: write the policy of the phone.
allow() {
	local rights
	rights=$(printf '"%s", ' "$@")
	printf '[hosts.phone]\nallow = [%s]\n' "${rights%, }" >"$XDG_CONFIG_HOME/tuios/config.toml"
}
# front: the package of the screen in front.
front() { adb shell dumpsys activity activities | tr -d '\r' | grep -m1 -E 'topResumedActivity|ResumedActivity' || true; }
# at TEXT: the centre of the first node whose text or description has TEXT.
at() { tr '>' '\n' <"$out/ui.xml" | grep -F "$1" | head -1 | center; }

step=1
build
allow list mail transcripts write respond
(cd "$dir/work" && tuios new -d qa >/dev/null) || fail "start the scratch daemon"
mkdir -p "$dir/site" "$dir/secret"
cat >"$dir/site/index.html" <<EOF
<!doctype html><meta name="viewport" content="width=device-width"><title>Harbor Coffee</title>
<style>body{font:18px sans-serif;margin:24px}a,button{display:block;margin:28px 0;padding:16px;font:inherit}</style>
<h1>Harbor Coffee</h1><p id="probe">Probe waits</p>
<button id="order">Order now</button>
<a href="tel:5550100">Call the shop</a>
<a href="http://10.0.2.2:$other/window" target="_blank">Open a window</a>
<script>
fetch("http://10.0.2.2:$other/fetch",{mode:"no-cors"}).then(()=>"Probe got out",()=>"Probe was stopped").then(t=>{document.getElementById("probe").textContent=t})
</script>
EOF
echo secret >"$dir/secret/index.html"
python3 -m http.server --bind 0.0.0.0 --directory "$dir/secret" "$other" >"$out/other.log" 2>&1 &
other_pid=$!
cat >"$dir/agent.sh" <<EOF
#!/usr/bin/env bash
hook() {
	printf '%s' "{\"hook_event_name\":\"\$1\",\"session_id\":\"qa-claude\",\"cwd\":\"$dir/work\"\$2}" |
		TUIOS_AGENT=claude-code "$dir/bin/tuios" agent-hook claude-code >>"$dir/work/hook.log" 2>&1
}
hook SessionStart
hook UserPromptSubmit ',"prompt":"Build the shop"'
hook Stop
stty raw -echo
exec cat >"$typed"
EOF
chmod +x "$dir/agent.sh"
tuios new-window -s qa --no-focus claude -- "$dir/agent.sh" >/dev/null
tuios new-window -s qa --no-focus shop -- python3 -m http.server --bind 127.0.0.1 --directory "$dir/site" "$web" >/dev/null
end=$(($(date +%s) + 20))
until tuios call list-ports 2>/dev/null | grep -q "\"port\": *$web"; do
	[ "$(date +%s)" -gt "$end" ] && fail "the machine does not list the server"
	sleep 1
done
pass "scratch daemon with a web server and a fake agent"

step=2
screen_size phone
phone_connects
tap "Sessions" || fail "open Sessions"
tap "qa" || fail "open the session qa"
tap "claude" || fail "open the pane claude"
hide_keyboard
tap "Pane menu" || fail "open the pane menu"
tap "Preview" || fail "open Preview"
see "Ask 10.0.2.2" 15 || fail "the phone offers to ask the machine"
shot "$out/ask.png"
grep -q "port $web" "$out/ui.xml" && fail "the phone shows a page without the right"
tap "Ask 10.0.2.2" || fail "tap Ask"
see "Waiting for the answer on 10.0.2.2" 10 || fail "the phone waits for the answer"
shot "$out/asked.png"
tuios call list-access >"$out/access.json" 2>&1 || true
pass "without the right the phone asks the machine and waits"

step=3
allow list mail transcripts write respond preview
tuios config apply >/dev/null || fail "apply the config"
row="Open Harbor Coffee, port $web"
see "$row" 30 || fail "the phone lists the server after the right came"
shot "$out/list.png"
pass "with the right preview the phone lists the server of the session"

step=4
tap "$row" || fail "tap the server"
see "Order now" 30 || fail "the page shows in the app"
shot "$out/page.png"
front | grep -q "$pkg" || fail "the page is in the app: $(front)"
pass "with the right preview the page shows in the app"

step=5
see "Probe was stopped" 10 || fail "the page reached the second port"
# shellcheck disable=SC2046
adb shell input tap $(at 'Call the shop')
sleep 3
front | grep -q "$pkg" || fail "a link of the page started another app: $(front)"
dump
# shellcheck disable=SC2046
adb shell input tap $(at 'Open a window')
sleep 3
front | grep -q "$pkg" || fail "a link of the page opened another app: $(front)"
grep -E 'GET /(fetch|window)' "$out/other.log" && fail "the page reached the second port"
dump
shot "$out/held.png"
pass "the page starts no app, opens no window and reaches no other port"

step=6
button=$(at 'text="Order now"')
tap "Comment on the page" || fail "tap Comment"
sleep 1
dump
shot "$out/pick.png"
# shellcheck disable=SC2086
adb shell input tap $button
sleep 3
typein 1 "bigger-button" || fail "write the comment"
hide_keyboard
dump
shot "$out/comment.png"
tap "Send" || fail "tap Send"
end=$(($(date +%s) + 20))
until grep -q "bigger-button" "$typed" 2>/dev/null; do
	[ "$(date +%s)" -gt "$end" ] && fail "the agent did not get the comment"
	sleep 1
done
cp "$typed" "$out/typed.txt"
grep -q "Order now" "$typed" || fail "the message has the words of the element: $(cat "$typed")"
grep -q "order" "$typed" || fail "the message has the selector"
sleep 1
shot "$out/sent.png"
pass "the agent gets the comment with the element"

step=7
tuios close-window -s qa shop >/dev/null || fail "stop the server"
see "The server on port $web stopped." 30 || fail "the phone says that the server stopped"
shot "$out/stopped.png"
pass "a server that stops says so"

echo "all steps pass in $(($(date +%s) - started)) s"
