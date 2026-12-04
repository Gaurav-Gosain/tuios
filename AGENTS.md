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
