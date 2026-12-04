# CI and e2e test selection

## What a pull request runs

The changes job in `.github/workflows/ci.yml` runs `scripts/ci-changes.sh`.
It names the jobs and the Go packages that the change can affect. See what a
branch runs:

```bash
CHANGES_BASE=origin/main scripts/ci-changes.sh
```

`e2e/tui/testselect` picks the e2e tests from the diff and a test map. The
map records the functions that each test ran in a coverage run.

- A changed function selects the tests that ran it. A changed function that
  no test ran selects nothing, with no error. When your change needs e2e
  cover, add to a test that reaches the code.
- A changed comment selects no test. A change above the package clause of a
  test file runs the whole suite.
- A test newer than the map runs on every change that reaches the binary.
- A draft pull request skips the shards. Mark it ready to run them.

Run the selection with the current map:

```bash
id=$(gh run list -R Gaurav-Gosain/tuios --workflow e2e-tui-map.yml --branch main \
  --status success --limit 1 --json databaseId --jq '.[0].databaseId')
rm -rf .dev/map && gh run download "$id" -R Gaurav-Gosain/tuios -n e2e-test-map -D .dev/map
cd e2e/tui && TUIOS_E2E=1 go test -list '^Test' . |
  go run ./testselect -base origin/main -map ../../.dev/map/testmap.txt
```

## Keep main green

CI runs each test once, and no job retries it. A test that fails now and then
has a bug. Find the cause and fix it. Do not rerun the job until it passes.

Main runs every job and the whole e2e suite. When a test fails on main after
your change lands, fix the cause at once. Do not loosen a budget to make it
pass. A clock budget compares the fastest of several short runs, because load
only adds time, and does not apply under `-race`.
