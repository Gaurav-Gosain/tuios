# AGENTS.md: Agent Guide for TUIOS

This file is for an agent **working on the TUIOS codebase**.

An agent **running inside a TUIOS pane** reads the other document: run
`tuios --skill`. Its source is [skills/tuios/SKILL.md](skills/tuios/SKILL.md)
and the other files in `skills/tuios/`, which the binary embeds.

## Project overview

TUIOS (Terminal UI Operating System) is a terminal window manager in Go, on
Bubble Tea v2 and Lipgloss v2. A daemon owns the sessions and the PTYs, and
clients attach to it. `tuios-web` is a separate binary
([docs/WEB.md](docs/WEB.md)).

## Find the code

Each package's doc comment says what the package owns. A lint holds every
package to one. Print them all:

```bash
go list -f '{{.ImportPath}}: {{.Doc}}' ./internal/... ./cmd/...
```

The folders that `go.work` uses beside the root are modules of their own.
The `tuios.dev/...` ones are libraries
([docs/agents/libraries.md](docs/agents/libraries.md)). `e2e/tui` is the e2e
suite.

## Topic files

Read a topic file when your task reaches it.

| File | Read it when you |
|------|------------------|
| [docs/agents/architecture.md](docs/agents/architecture.md) | change render code, colours or the emulator |
| [docs/agents/source-checks.md](docs/agents/source-checks.md) | trip a source check, or apply `go fix` |
| [docs/agents/ci.md](docs/agents/ci.md) | want to know which CI jobs and e2e tests a change runs, or a test fails on main |
| [docs/agents/e2e.md](docs/agents/e2e.md) | write or run an e2e test, or use the sim backend |
| [docs/agents/fuzzing.md](docs/agents/fuzzing.md) | change `vt/`, or turn a fuzz finding into a regression |
| [docs/agents/libraries.md](docs/agents/libraries.md) | change a library folder or move a pin |
| [docs/agents/generated-files.md](docs/agents/generated-files.md) | edit a file that `go generate` packs, or add a JSON verb |
| [docs/agents/browser-build.md](docs/agents/browser-build.md) | change `cmd/tuios-wasm`, `internal/learn` or `internal/webshell`, or a lesson |
| [docs/agents/builds.md](docs/agents/builds.md) | add a package to the noinline list, or test the ghostty backend |

## Commands

`just` lists the recipes. They build into `.dev/`, run under `nice` and
`taskset`, and use scratch daemons. Only `install`, `install-ghostty`,
`deploy`, `deploy-hosts` and `restart` touch the live daemon.

```bash
go build -o tuios ./cmd/tuios
just test             # the unit tests of every module
just check --changed  # the gate, before a pull request is ready
just e2e PATTERN      # e2e tests
```

Do not take every core. The maintainer works on this machine while tests run.
Run a long build or test under `nice -n 10 taskset -c 0-7`. `taskset` also
holds the daemons and shells that the e2e suite starts.

`scripts/check.sh --help` lists the checks of the gate. Fix a finding at the
root. A `//nolint` needs its reason on the same line. The gate runs no unit
tests beyond `internal/lint`. Also run the tests of the packages you changed.

## Land a pull request

A pull request lands on main by fast-forward (`ff-merge`), after the whole
suite passed on its head:

1. Rebase the branch on main, so main can fast-forward to the head.
2. Add the `full-suite` label. It runs every CI job and the whole e2e suite.
3. Wait until `CI result` and `e2e-tui result` pass.
   `scripts/full-suite-passed.sh OWNER/REPO SHA` exits 0 when both did.
4. Fast-forward main to that exact SHA.

A push after the label runs the whole suite again.

## Binary size

The binary-size job fails when a release build is over the ceiling in
`scripts/binary-size.sh`. State the size change in the pull request body,
and trim what you can. Raise the ceiling only on purpose, in its own commit,
with `docs/perf.md` ("Binary size budget").

## Source checks

Tests in `internal/lint` and in some packages reject code that the compiler
accepts. Their failure messages say what to do. Read the doc comment of the
test that failed for the reason.

## Testing rules

- Never write unit tests after you write code.
- Highly prefer E2E tests as the sole testing mechanism. Use them to verify complex features work. At the end of E2E tests, produce a verifiable and repeatable artifact.
- If you must test a system in isolation, first write down all the ways it could fail, then write the code.

A unit test is kept only when it catches a real bug the E2E suite misses. The
kinds that stay are VT conformance, fuzz, wire compatibility, security
boundaries, deterministic race regressions and perf budgets. Do not add one
outside those kinds. A benchmark is kept only for a perf budget.

## Commits and releases

Commit subjects are conventional commits, such as `fix: panic when closing
the last window`. `scripts/commit-check.sh` checks them in the gate.

Tagging a release is the maintainer's call. A release tag goes on the commit
that adds `docs/release-notes/vX.Y.Z.md`.
