# cellstr

Measure, cut and wrap terminal text in cells.

```go
cellstr.Width("\x1b[31m日本語\x1b[m")           // 6
cellstr.Cut("hello world", 6, "…")               // "hello…"
cellstr.CutLeft("/home/me/dev/project", 10, "…") // "…v/project"
cellstr.CutMiddle("abcdefghij", 5, "…")          // "ab…ij"
cellstr.Wrap(text, 40, cellstr.WrapOptions{})    // lines of 40 cells or less
for g, w := range cellstr.Graphemes(s) { ... }   // printable clusters and widths
```

- Escape sequences have no width and stay in the result. A cut string still
  closes its colours and hyperlinks. Wrapped lines open and close the styles
  they carry.
- Widths come from the same tables and rules as
  `charmbracelet/x/ansi` `StringWidth`, so the results match Lip Gloss and
  Ultraviolet. The tables are copied from `clipperhouse/displaywidth`
  v0.11.0 (MIT). Grapheme clusters come from `clipperhouse/uax29`.
- Printable ASCII takes a fast path that checks eight bytes at a time.
- `Cut` returns the input and allocates nothing when the input fits.

| Function | What it does |
|---|---|
| `Width(s)` | Cells of `s`. Escapes and control bytes count as 0. |
| `Cut(s, n, tail)` | Keep the first `n` cells, `tail` included. |
| `CutMeasured(s, n, tail)` | `Cut` and the width of the result. |
| `CutLeft(s, n, head)` | Keep the last `n` cells, `head` included. |
| `CutMiddle(s, n, mid)` | Keep both ends and put `mid` between them. |
| `Wrap(s, n, o)` | Break into lines of `n` cells, at spaces or anywhere. |
| `Graphemes(s)` | The printable clusters of `s` with their widths. |
| `Next(s)` | The first token of `s`: size, width and kind. |
| `PrintableASCII(s)` | The prefix of `s` that is one cell per byte. |
| `ClusterWidth(g)` | The width of one cluster. |
| `Strip(s)` | `s` without escapes and control bytes. |
| `Runes(s, n)` | The first `n` code points. Not for layout. |
