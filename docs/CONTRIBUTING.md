# Contributing

The full guide (setup, PR process, code style, testing) lives on the docs site: https://tuios.dev/docs/contributing

For working in this tree, [AGENTS.md](../AGENTS.md) gives the build, test and check commands. The checks in `just check` and the tests hold the rules.

The short version:

```bash
git clone https://github.com/Gaurav-Gosain/tuios.git
cd tuios

go build -o tuios ./cmd/tuios   # pure Go backend, needs only go (1.27.3+)
go test ./...                   # the app module; `just test` adds the libraries

# Or build and install onto your PATH, pure Go emulator by default.
# `ghostty` installs the ghostty backend (needs zig; see docs/ghostty-vt.md).
./scripts/install.sh
```

## Local development

The `justfile` at the root holds the dev commands. Install [just](https://just.systems), then run `just` to list them. The main ones:

| Recipe | What it does |
|--------|--------------|
| `just build` | Builds `tuios`, `tuios-web` and `tml-runner` into `.dev/bin`, stamped `dev+COMMIT`. |
| `just install` | Installs all three to `~/.local/bin` and keeps the old ones as `.bak`. |
| `just deploy [host...]` | Installs this checkout locally and on the selected hosts. It tries a live upgrade first. A fallback restart ends pane programs. |
| `just restart` | Tries a live upgrade to the installed `tuios`. If that fails outside tuios, it restarts the daemon and ends pane programs. |
| `just sandbox [args]` | Runs tuios against a throwaway daemon. It does not touch your own daemon. |
| `just run-debug` | Runs the TUI with `--debug` against a throwaway daemon. |
| `just logs` | Follows the live daemon's log file. |
| `just test` | Runs the unit tests of every module on half the cores, at low priority. |
| `just test --debug --list` | Lists the functional tests that can run without compiler optimization. |
| `just test --debug NAME` | Runs one listed test locally. You can also use `scripts/check.sh --debug NAME`. |
| `just e2e [pattern]` | Builds the binary and runs the end-to-end suite, or the tests that match the pattern. |
| `just e2e-flake TEST N` | Runs one end-to-end test N times and counts the failures. |
| `just lint` | Runs golangci-lint, `go vet` for each OS, and `internal/lint`. |
| `just check --changed` | Runs the check gate on what your branch changed. Run it before you mark a pull request ready. |
| `CHECK_LANES=2 just check --changed` | Runs two processes per selected app or session package. They share one test binary per package. |
| `just size` | Builds the release binary and fails above the 60 MB ceiling. |
| `just wire-fixtures VERSION` | Records the daemon wire of this build as the fixtures of release VERSION. |
| `just ci` | Runs the local part of CI: format, tidy, lint, unit tests and binary size. |
| `just clean` | Stops the throwaway daemons and removes what the recipes built. |

From a tuios pane, both commands ask before they upgrade the local daemon.
They never restart that daemon from one of its panes.

The debug option disables optimization and inlining for app and session in the test build.
Use the standard build for tests that measure time, memory or size.
Run `just check --changed` separately before review.

## Release steps

Do these steps on the commit that adds `docs/release-notes/vX.Y.Z.md`, before the tag.

1. Write the release notes in `docs/release-notes/vX.Y.Z.md`.
2. Run `just wire-fixtures vX.Y.Z`. It records the messages of the daemon protocol into `internal/session/testdata/wire/vX.Y.Z.json`.
3. Commit the fixture file with the release notes.
4. Tag that commit.

`TestWireFixturesOfEveryRelease` replays the fixtures of every release against the current code. It fails when a change breaks a client or a daemon of that release. It also fails when the newest release notes have no fixture file.

Do not change a fixture file after its release. If a change breaks a fixture on purpose, bump `ProtocolVersion` or record the retired field in `wireRetiredFields`, with the reason.

Only `install`, `install-ghostty`, `deploy`, `deploy-hosts` and `restart` touch the daemon you work in.

Use conventional commit prefixes (`feat:`, `fix:`, `docs:`, `refactor:`, `test:`, `chore:`), keep commits focused, and run `go fmt` before committing. A commit message ends with its body: please add no trailers, such as `Co-authored-by:`. Security reports go through [SECURITY.md](../SECURITY.md), not the issue tracker.
