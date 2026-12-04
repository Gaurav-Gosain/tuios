#!/usr/bin/env bash
# commit-check.sh RANGE: check the message of each commit in RANGE, such as
# origin/main..HEAD. commit-check.sh - checks one message from standard input.
#
# The subject is a conventional commit: a type from the list below, an
# optional (scope), an optional !, a colon and a space. A merge commit passes.
# The message carries no mark that a tool wrote it: no Claude-Session line, no
# "Generated with" line, and no Co-authored-by line that names a coding tool.
set -uo pipefail

types='feat|fix|docs|refactor|test|chore|perf|build|ci|spec|revert|style'

# check_message NAME prints one line per problem in the message on stdin.
check_message() {
	local name=$1 msg subject
	msg=$(cat)
	subject=$(head -n1 <<<"$msg")
	case "$subject" in "Merge "*) return 0 ;; esac
	if ! grep -qE "^($types)(\([^)]+\))?!?: [^ ]" <<<"$subject"; then
		echo "$name: the subject is not a conventional commit: $subject"
		echo "  Start it with one of $types, then an optional (scope), a colon and a space."
	fi
	local bad
	bad=$(grep -inE '^(claude-session:|generated with |co-authored-by:.*(claude|anthropic|copilot|codex|cursor|gemini))' <<<"$msg")
	if [ -n "$bad" ]; then
		echo "$name: the message has a tool attribution line: $bad"
		echo "  Remove the line: git commit --amend, or git rebase with reword for an older commit."
	fi
}

if [ "${1:-}" = - ]; then
	out=$(check_message message)
	[ -z "$out" ] && exit 0
	echo "$out"
	exit 1
fi
range=${1:?usage: commit-check.sh RANGE, or - to read one message from stdin}
fail=0
while read -r sha; do
	out=$(git log -1 --format=%B "$sha" | check_message "${sha:0:12}")
	if [ -n "$out" ]; then
		echo "$out"
		fail=1
	fi
done < <(git rev-list --no-merges "$range")
exit $fail
