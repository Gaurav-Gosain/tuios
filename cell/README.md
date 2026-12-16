# cell

A terminal cell buffer with interned styles, a row diff and an encoder that
writes the fewest bytes it can. Read DESIGN.md for the choices and
BENCH.md for the numbers.

```go
tab := cell.NewTable()
buf := cell.NewBuffer(80, 24, tab)
enc := cell.NewEncoder(cell.DefaultCaps)

title := tab.Style(cell.Style{Fg: cell.RGB(230, 230, 230), Attrs: cell.Bold})
var out []byte
for frame := range frames {
	buf.Clear()
	buf.SetString(0, 0, "tuios", title)
	buf.Parse(0, 1, lipglossString, 0) // a styled string
	out = enc.Encode(out[:0], buf, cell.Cursor{})
	os.Stdout.Write(out)
}
```

- `Cell` is 8 bytes: a code point or cluster id, a style id, a width and
  flags.
- `Table` interns styles, grapheme clusters and hyperlinks. Buffers that
  diff or blit into each other share one table.
- `Buffer` marks each row it writes as dirty. `Blit` copies rows and
  keeps wide characters whole.
- `Encoder` writes only what changed: cursor moves, SGR deltas, EL, ECH,
  REP, scroll regions found by row hashes, and synchronized output. A frame
  where nothing changed writes nothing.
- `Buffer.Parse` reads strings with SGR and OSC 8. `Cache` keeps parsed
  strings between frames.

The package has no Bubble Tea or Lip Gloss imports. The caller says what the
terminal supports with `Caps`.
