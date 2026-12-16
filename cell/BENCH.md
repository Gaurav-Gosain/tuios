# Benchmarks

Measured on a shared 16-core Linux machine under load (load average 12 to 18),
Go 1.27, with `go test -bench 'Frame|Wrap|Cut|Width' -benchmem -count 8` in
`cell/bench`. Each number is the fastest of the 8 runs. Load moves the
absolute numbers by about 20 percent. The ratios hold across runs.

## Frames against Ultraviolet

Both painters draw the same frames on a 207x55 screen (the scrolling log is
120x40). Ultraviolet runs with full-screen mode, scroll optimization and the
TrueColor profile. `TestFramesAgree` replays both outputs through the tuios
VT emulator and checks that the screens match.

| Frame | Ultraviolet | cell | Speed | Bytes out (UV / cell) | Allocs (UV / cell) | Memory held (UV / cell) |
|---|---|---|---|---|---|---|
| Full redraw | 1402 us | 158 us | 8.8x | 8599 / 8654 | 3087 / 52 | 2767 KB / 207 KB |
| Spinner | 833 us | 43.4 us | 19.2x | 318 / 20 | 107 / 53 | 2767 KB / 207 KB |
| Scrolling log | 289 us | 15.6 us | 18.5x | 105 / 106 | 42 / 2 | 1110 KB / 88 KB |
| Palette open | 780 us | 66.0 us | 11.8x | 796 / 306 | 274 / 62 | 2767 KB / 207 KB |

The allocations on the cell side come from the scene code (`fmt.Sprintf`
for the frame text). The encoder itself does not allocate in a steady frame.

Ultraviolet repaints each row that holds a wide or ambiguous character on
every frame. That is why its spinner and palette frames write more bytes.

The same scrolling log drawn from ANSI strings:

| Path | Time | Allocs |
|---|---|---|
| Ultraviolet `StyledString` | 413 us | 232 |
| `Buffer.Parse` | 27.2 us | 41 |
| `Cache.Draw` | 21.9 us | 47 |

## Width

| Input | ansi.StringWidth | app lineWidth | loom width | cellstr.Width |
|---|---|---|---|---|
| ASCII, 120 bytes | 2310 ns | 144 ns | 412 ns | 37.8 ns |
| SGR-heavy, 200 cells | 4213 ns | 426 ns | 3016 ns | 640 ns |
| CJK and emoji | 3581 ns | 5503 ns | 5138 ns | 3324 ns |
| Short, fits | 180 ns | 12.9 ns | 28.0 ns | 7.1 ns |

The app's `lineWidth` is faster on SGR-heavy ASCII. It only handles plain
ASCII with CSI and falls back to `ansi.StringWidth` for anything else.
`cellstr.Width` handles every input in one pass. No case allocates.

## Cut to 40 cells

| Input | app truncateMeasured | overlay.Truncate | loom truncate | ansi.Truncate | cellstr.Cut |
|---|---|---|---|---|---|
| ASCII, 120 bytes | 4323 ns, 1 alloc | 13706 ns, 10 | 1189 ns, 5 | 3846 ns, 4 | 404 ns, 1 |
| SGR-heavy, 200 cells | 9158 ns, 1 | 23405 ns, 12 | 3895 ns, 5 | 7954 ns, 7 | 2526 ns, 1 |
| CJK and emoji | 10228 ns, 1 | 18643 ns, 10 | 6518 ns, 5 | 8359 ns, 4 | 2074 ns, 1 |
| Short, fits | 354 ns, 0 | 187 ns, 0 | 33.1 ns, 0 | 173 ns, 0 | 38.2 ns, 0 |

Against the app's `truncateMeasured`, `cellstr.Cut` is 10.7x, 3.6x, 4.9x
and 9.3x faster. The SGR-heavy case is under the 4x goal. Its time goes to
copying the escape sequences after the cut, which keeps colours closed.

## Wrap

| Input | ansi.Wrap | cellstr.Wrap |
|---|---|---|
| ASCII, 120 bytes | 1684 ns, 5 allocs | 843 ns, 3 |
| SGR-heavy, 200 cells | 6814 ns, 7 | 4301 ns, 16 |
| CJK and emoji | 7110 ns, 6 | 3067 ns, 4 |
| Short, fits | 260 ns, 3 | 88.7 ns, 1 |

## Where the current truncate copies differ

`TestCutDifferences` runs each copy in the app on the same cases. "ok"
means the result fits, keeps whole clusters and closes what it opened.

| Case | app truncateMeasured | overlay.Truncate | loom truncate | plot truncate | session truncateCells | app truncateRunes | webshell ellipsize | ansi.Truncate | cellstr.Cut |
|---|---|---|---|---|---|---|---|---|---|
| CJK, 5 cells | ok | ok | ok | ok | width 10 > 5 | width 10 > 5 | width 9 > 5 | ok | ok |
| emoji ZWJ family, 3 cells | ok | ok | ok | ok | width 4 > 3, split a cluster | width 4 > 3, split a cluster | ok | ok | ok |
| combining mark at the cut | ok | ok | ok | ok | split a cluster | split a cluster | ok | ok | ok |
| SGR colour, 6 cells | ok | colour left open | escape bytes printed as text | escape bytes printed as text | only 1 cells, colour left open | only 1 cells, colour left open | only 1 cells, colour left open | ok | ok |
| hyperlink, 6 cells | ok | link left open | escape bytes printed as text | escape bytes printed as text | only 0 cells | only 0 cells | only 0 cells | ok | ok |
| tab inside, 4 cells | ok | ok | ok | ok | ok | ok | ok | ok | ok |
| tail wider than n, 1 cell | ok | ok | ok | ok | ok | ok | ok | ok | ok |
| wide char on the edge, 4 cells | ok | ok | ok | ok | width 6 > 4 | width 6 > 4 | width 6 > 4 | ok | ok |
| invalid UTF-8, 3 cells | ok | ok | ok | ok | ok | ok | ok | ok | ok |
| fits exactly | ok | ok | ok | ok | ok | ok | ok | ok | ok |

## Width parity

`TestWidthParity` compares `cellstr.Width` with `ansi.StringWidth` on
2,677,919 strings: every code point, VS15 and VS16 forms, combining marks,
ZWJ joins, emoji sequences, the Unicode grapheme break test, the
displaywidth test files, 200,000 random strings with escape sequences, and
200,000 random strings with 8-bit controls and stray bytes. No string
differs. `FuzzWidthParity` keeps checking this on fuzzed input.

## Fuzzing

`FuzzCut`, `FuzzWrap`, `FuzzParse`, `FuzzWidthParity` and
`FuzzEncodeReplay` ran for 1 to 4 minutes each per round. The last round
found no failure. The inputs that failed in earlier rounds are in
`testdata/fuzz` and run with `go test`.
