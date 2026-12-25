#!/usr/bin/env bash
# A focused local run. Keep exact names so a new test that measures a budget
# never inherits debug flags through a prefix, a wildcard or an entire package.
set -euo pipefail
if [ -n "${CI:-}" ] || [ -n "${GITHUB_ACTIONS:-}" ]; then
	echo "Debug tests run locally only. Run the standard tests in CI." >&2
	exit 2
fi
if [ "$#" -ne 1 ]; then
	echo "Specify one test name. Use --list to see the available tests." >&2
	exit 2
fi

app=(
	TestNavParseStyledPassesOnlySGR
	TestNavPrintableDropsFormatCharacters
	TestNavParserKeepsNothingBetweenCaptures
	TestNavScreenLineClipsAWideGlyph
	TestParseKeyToMessage
	TestParseKeysToMessages
	TestTuiosWindowLinksParse
)
session=(
	TestParseAgentSource
	TestParseGrantsParam
	TestParseProcNetTCP
	TestParseSelectorRefusesWhatIsNotASelector
	TestParseSendKeysRepeat
	TestParseSendKeysSpellings
	TestParseSendKeysRejectsWhatLooksLikeAKey
	TestParseVerbParams
	TestSelectorMatch
	TestSelectorLocalHostIsEmptyOrLocal
)
if [ "$1" = --list ]; then
	printf '%s\n' "${app[@]}" "${session[@]}"
	exit 0
fi

for pkg in app session; do
	declare -n names=$pkg
	for name in "${names[@]}"; do
		if [ "$name" = "$1" ]; then
			echo "Run $name without compiler optimization."
			exec go test -count=1 -run "^$name\$" \
				'-gcflags=github.com/Gaurav-Gosain/tuios/internal/session=-N -l' \
				'-gcflags=github.com/Gaurav-Gosain/tuios/internal/app=-N -l' \
				"./internal/$pkg"
		fi
	done
done
echo "This test requires the standard build. Run just test-pkg with the package and -run." >&2
exit 2
