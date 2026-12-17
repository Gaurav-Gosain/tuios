# AGENTS.md

TUIOS is a terminal window manager in Go, on Bubble Tea v2 and Lipgloss v2. A
daemon owns the sessions and the PTYs, and clients attach to it.

```bash
go build -o tuios ./cmd/tuios
just test             # the unit tests of every module
just check --changed  # the gate, before a pull request is ready
just e2e PATTERN      # e2e tests, under e2e/tui (TUIOS_E2E=1)
```

Use conventional commit subjects, such as `fix: ...` or `feat: ...`.

Rules that no check holds:

- A raw `go test` or build uses every core. Use `just`, or `nice -n 10 taskset -c 0-7`.
- `just install`, `deploy` and `restart` touch the live daemon. Run them only when asked.
- Never tag a release.
- State the binary size change in the pull request (`just size`).
- Main moves by fast-forward only. Never merge on GitHub.
- Maintainer work goes to main by a fast-forward push. CI runs on main after the push. Fix a red run at its root cause.
- A contributor pull request lands only after the full suite passes on it.
