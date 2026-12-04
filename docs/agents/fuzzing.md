# Fuzzing and conformance

```bash
go test ./vt/                                              # the conformance corpus and the sweeps
go test -short ./vt/                                       # without the slow write-boundary sweep
go test ./vt/ -run XXX -fuzz FuzzEmulatorScript -fuzztime 10m
go test -tags differential ./vt/ -run TestDifferential -v  # against tmux
go test -list 'Fuzz' ./...                                 # every fuzz target
```

A conformance case that leaves `unhandled` false asserts that the emulator
recognised every sequence in its input. Keep it false unless the case tests
an ignored sequence.

## Keep a finding as a regression

- A vtgen target prints the reduced script as JSON. Save it under
  `vt/testdata/vtgen-repros/` with a `why`. Do not keep the input bytes:
  the next change to vtgen turns them into a different script that passes.
- `FuzzModel` and the other `internal/fuzz` runs print a `--- script ---`
  block. Save it under `internal/app/testdata/fuzz-repros/`.
- Any other target: keep the file that `go test` wrote under `testdata/fuzz/`.

A repro printed with `NOT REPRODUCIBLE` came from a target whose replays
differ. Fix the target before you trust the script.
