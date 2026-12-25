#!/usr/bin/env bash
# The two SDKs run beside each other against one build. Keep their frames,
# language environments, filters and test timeouts independent.
set -euo pipefail
export TUIOS_E2E=1 TUIOS_E2E_FRAMES="$RUNNER_TEMP/frames-$1"
case $1 in
python)
	python3 -m venv "$RUNNER_TEMP/venv"
	"$RUNNER_TEMP/venv/bin/pip" install --require-hashes --no-deps -r trp/sdk/python/requirements.txt
	export TUIOS_TRP_PYTHON="$RUNNER_TEMP/venv/bin/python"
	(
		cd trp/sdk/python
		"$TUIOS_TRP_PYTHON" tools/gen_messages.py --check ../../proto/tuios.proto tuios_trp/messages.py
	)
	(
		cd trp
		PYTHONPATH=sdk/python go run ./cmd/trpconform -- "$TUIOS_TRP_PYTHON" -m tuios_trp.conform
	)
	(cd trp/sdk/python && "$TUIOS_TRP_PYTHON" -m unittest -v tests.test_session)
	pattern='^TestTRPPythonSDK'
	;;
typescript)
	(
		cd trp/sdk/typescript
		node --version
		npm ci --no-audit --no-fund
		npm run gen:check
		npm run check
		npm test
	)
	pattern='^TestTRPTypeScriptSDK'
	;;
*) exit 2 ;;
esac
cd e2e/tui
exec "$TUIOS_E2E_TEST" -test.count=1 -test.timeout=15m -test.v -test.run "$pattern"
