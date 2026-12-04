# E2E tests and the sim backend

The e2e suite runs a real `tuios` binary against real daemons. It is under
`e2e/tui`, its own Go module, and skips unless `TUIOS_E2E` is set. Without
`TUIOS_E2E_BIN` it builds the binary itself.

```bash
go build -o /tmp/tuios ./cmd/tuios
cd e2e/tui && TUIOS_E2E=1 TUIOS_E2E_BIN=/tmp/tuios go test -count=1 -timeout 40m -run '^TestX$' .
```

A test that claims to cover a bug must fail on a build with the fix removed.
`e2e/tui/NEGATIVE_CONTROLS.md` records those runs and the rules for them.

## The sim backend

`TUIOS_E2E_BACKEND=sim` runs the client and the daemon in the test process.
`real`, the default, runs the built binary on a PTY. The CLI calls and the
hooks run the built binary on both. Under `sim` the tests of a package share
one process environment, so a test sets its knobs with `testknob.Set`. A test
that needs a process of its own (real ssh, another tuios binary, a live
upgrade, pids or signals) calls `requireReal(t, why)` first.
`TUITEST_TRACE=FILE` writes the observation trace of each test. The same test
has the same trace on both backends.

## Tests that CI skips

The Rex tests (`TestRexPane*`, `TestRexShowsTuiosPanes`) skip in CI. Before
a change to the Rex bridge, `tuios.lua` or `internal/rexclient` lands, run
`just e2e-rex` on a machine with `rex` on PATH.

`TestDnDDesktopBridge` needs `TUIOS_E2E_KITTY`, `Xvfb`, `xdotool` and
`xclip`. The e2e-kitty workflow runs it.
