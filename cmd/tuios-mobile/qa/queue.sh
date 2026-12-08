#!/usr/bin/env bash
# queue.sh: queue messages for a busy agent, cancel one, send one now.
#
#   qa/queue.sh [-s SERIAL] [-a APK]
#
# Against a scratch daemon on this computer, as first10.sh. A pane holds a
# fake Claude Code agent that is at work, and its program writes what is
# typed into it to a file. From the agent's Messages screen the phone
# queues two messages, cancels the second, sends the first now, then
# queues a third that the daemon types when the agent stops work. After
# each step the script reads the daemon's queue and the file, so a step
# passes only when the right message moved.
# QA_THEME=dark or light sets the appearance.
# qa/mutants/queue-cancel-first.patch and qa/mutants/queue-now-keeps-entry.patch
# are bugs it must catch.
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

queue_cleanup() {
	adb shell svc wifi enable >/dev/null 2>&1 || true
	qa_cleanup
}
trap queue_cleanup EXIT
adb shell svc wifi disable >/dev/null 2>&1 || true

typed=$dir/work/typed.txt
# queued: the previews in the agent's queue, one a line.
queued() { tuios call list-queued '{"session":"qa","window":"claude"}' | jq -r '.entries[].preview'; }
# until_daemon CMD WANT: wait for the output of CMD to be WANT.
until_daemon() {
	local end=$(($(date +%s) + ${3:-15}))
	while [ "$(eval "$1" 2>/dev/null)" != "$2" ]; do
		[ "$(date +%s)" -gt "$end" ] && return 1
		sleep 1
	done
}
# typed_has TEXT: wait for TEXT to be typed into the agent's pane.
typed_has() {
	local end=$(($(date +%s) + ${2:-15}))
	while ! grep -qF "$1" "$typed" 2>/dev/null; do
		[ "$(date +%s)" -gt "$end" ] && return 1
		sleep 1
	done
}
# send TEXT: type TEXT into the composer and send it.
send() {
	typein 1 "$1" || return 1
	tap "Send"
}

step=1
build
daemon
cat >"$dir/agent.sh" <<EOF
#!/usr/bin/env bash
hook() {
	printf '%s' "{\"hook_event_name\":\"\$1\",\"session_id\":\"qa-claude\",\"cwd\":\"$dir/work\"\$2}" |
		TUIOS_AGENT=claude-code "$dir/bin/tuios" agent-hook claude-code >>"$dir/work/hook.log" 2>&1
}
hook SessionStart
hook UserPromptSubmit ',"prompt":"Fix the auth tests"'
(
	while [ ! -f "$dir/work/rest" ]; do sleep 0.2; done
	hook Stop
	while ! grep -q "third-note" "$typed" 2>/dev/null; do sleep 0.2; done
	hook UserPromptSubmit ',"prompt":"third-note"'
) &
stty raw -echo
exec cat >"$typed"
EOF
chmod +x "$dir/agent.sh"
tuios new-window -s qa --no-focus claude -- "$dir/agent.sh" >/dev/null
end=$(($(date +%s) + 15))
until tuios list-agents -s qa --json 2>/dev/null | jq -e '.agents[] | select(.harness_id == "claude-code" and .state == "working")' >/dev/null; do
	if [ "$(date +%s)" -gt "$end" ]; then
		tuios list-agents -s qa --json >"$out/agents.json" 2>&1 || true
		cp "$dir/work/hook.log" "$out/" 2>/dev/null || true
		fail "the fake agent does not show in list-agents"
	fi
	sleep 1
done
pass "scratch daemon with a fake agent at work"

step=2
screen_size phone
phone_connects
pass "the phone connects over SSH"

step=3
tap "Sessions" || fail "open Sessions"
tap "qa" || fail "open the session qa"
tap "claude" || fail "open the pane claude"
hide_keyboard
tap "Pane menu" || fail "open the pane menu"
tap "Messages" || fail "open Messages"
send "first-note" || fail "send the first note"
shot "$out/sent.png"
until_daemon queued "first-note" || fail "the daemon queue has [$(queued | tr '\n' ' ')], not the first-note"
see "Waits until the agent stops work" 10 || fail "the phone shows the queued message"
[ ! -s "$typed" ] || fail "the pane got $(cat "$typed") while the agent works"
sleep 4
shot "$out/queue-one.png"
pass "Send queues the message while the agent works, and types nothing"

step=4
send "second-note" || fail "send the second-note"
until_daemon queued "$(printf 'first-note\nsecond-note')" || fail "the daemon queue has [$(queued | tr '\n' ' ')]"
see "2 messages wait" 10 || fail "the phone shows 2 queued messages"
hide_keyboard
sleep 4
shot "$out/queue-two.png"
hide_keyboard
tap "Cancel: second-note" || fail "tap Cancel on the second-note"
until_daemon queued "first-note" || fail "Cancel left [$(queued | tr '\n' ' ')], not only the first-note"
gone "second-note" 10 || fail "the second-note leaves the phone"
pass "Cancel drops only that message"

step=5
tap "Send now: first-note" || fail "tap Send now on the first-note"
until_daemon queued "" || fail "Send now left [$(queued | tr '\n' ' ')] in the queue"
typed_has "first-note" || fail "the pane got [$(cat "$typed" 2>/dev/null)], not the first-note"
grep -qF "second-note" "$typed" && fail "the pane got the cancelled second-note"
gone "Send now: first-note" 10 || fail "the first-note leaves the queue on the phone"
pass "Send now types the message at once and takes it out of the queue"

step=6
send "third-note" || fail "send the third-note"
until_daemon queued "third-note" || fail "the daemon queue has [$(queued | tr '\n' ' ')], not the third-note"
touch "$dir/work/rest"
typed_has "third-note" 30 || fail "the daemon did not type the third-note when the agent stopped work"
until_daemon queued "" 30 || fail "the queue keeps [$(queued | tr '\n' ' ')]"
gone "third-note" 15 || fail "the third-note stays on the phone"
shot "$out/queue-done.png"
pass "a queued message is typed when the agent stops work"

echo "all steps pass in $(($(date +%s) - started)) s"
