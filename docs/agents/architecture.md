# Render code and the emulator

The rules for colours and backgrounds that no check holds.

## Colours

- The palette is built per colour depth (`chromekit.Depth`: truecolor, 256, 16).
  At 16 colours every ground is `chromekit.NoColor`. A state that a ground would
  show has to go through `pal.Row` or `pal.Mark`.
- Lists follow one rule: `chromekit.RowState{Cursor, Focused, Hover}`, the row's
  ground from `pal.Ground(st, base)`, and the finished row through
  `pal.Row(content, width, st, base)`. An unfocused list keeps its cursor.
- Blend with `chromekit.MixColors` (OKLab). Measure with `chromekit.Readable` and
  `ReadableAt`, which measure the colour that the depth shows.

## Backgrounds

The emulator keeps the default background as nil, for TUI apps.
`appearance.background` and the per-surface background options paint
default-background cells in the compositor (`internal/app/background.go`).
Never paint them in the emulator.

## More documents

`docs/ARCHITECTURE.md` draws the daemon and the client. `docs/protocol.md`
gives the wire protocol, and `docs/REHYDRATION.md` the snapshot and stream
contract for pane content on attach. `docs/perf.md` gives the measured
baselines.
