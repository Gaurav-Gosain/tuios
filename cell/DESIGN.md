# tuios.dev/cell design

A terminal cell buffer, a style table, a row diff and an encoder that writes
the fewest bytes it can. The package has no tuios, Bubble Tea or Lip Gloss
imports. Text measuring comes from tuios.dev/cellstr.

This note was written before the code. Numbers in it come from
`bench/layout_test.go` on arch-btw (cores 0-7, nice 10, GOMAXPROCS 6, shared
box: read the ratios). The comparison with Ultraviolet is in BENCH.md.

## What a cell must hold

| Need | Size | Where it goes |
|---|---|---|
| A code point | 21 bits | in the cell |
| A grapheme cluster of several code points (ZWJ emoji, flags, combining marks, Hangul jamo) | any length | interned in the table, the cell holds its index |
| Width: 0 (continuation of a wide cell), 1 or 2 | 2 bits | in the cell |
| Foreground, background, underline colour: default, 16 ANSI, 256 index or 24-bit RGB | 3 x 26 bits | in the style |
| Attributes: bold, faint, italic, blink, rapid blink, reverse, conceal, strikethrough, overline | 9 bits | in the style |
| Underline style: none, single, double, curly, dotted, dashed | 3 bits | in the style |
| Hyperlink (OSC 8 URI and id) | any length | interned in the table, the style holds its index |
| Kitty image placeholder (U+10EEEE with row, column and high id byte as diacritics) | 26 bits | in the cell, see below |

Colours and attributes repeat across cells. A frame of the tuios mocks has 77
to 190 distinct styles. So the cell holds a 16-bit style id, and the style
lives once in a table.

## The cell: 8 bytes

```go
type Cell struct {
	Rune  uint32 // code point, cluster index, or packed placeholder
	Style uint16 // index into the Table, 0 is the default style
	Width uint8  // 0 for the right half of a wide cell, else 1 or 2
	Flags uint8  // Cluster, Placeholder
}
```

The zero Cell is not a blank: a blank is `Cell{Rune: ' ', Width: 1}`. The
buffer fills new rows with blanks. Width 0 marks the right half of a wide
cell, so a zero Cell is a continuation with the default style.

Alternatives measured on a 207x55 screen (11,385 cells):

| Choice | Measured | Decision |
|---|---|---|
| Ultraviolet cell (string, 3 colour interfaces, link, width) | 112 B a cell, 1.27 MB a screen, compare by interface calls | rejected |
| 8-byte cell, array of structs | 91 KB a screen. Row compare as one memequal per row: 3.3 us a screen. Compare cell by cell with `==`: 23 us | **chosen** |
| Struct of arrays (rune, style, width, flags in four slices) | Row compare 3.6 us (four memequals), no gain; blit needs four copies | rejected |
| UTF-8 bytes inline in the cell (4 bytes and a length) | emit of a full screen 44 us against 23 us for `utf8.AppendRune` | rejected: decoding costs less than variable copies |
| Rune biased by 0x20 so that the zero cell is a blank (vt's compact cell) | saves a fill at allocation, costs an XOR on every read and write | rejected for the public type: a library type should read plainly. vt keeps its own |

Wide characters: the left cell has Width 2 and the content. The right cell is
a continuation (Width 0) with the same style. Writing over either half of a
wide cell turns the other half into a blank, as terminals do. Blit and the
encoder never leave half a wide character: at a clip edge it becomes a blank.

Clusters past 4 bytes: `Flags&Cluster` and `Rune` is an index into
`Table.clusters`. Clusters are interned by string, so a screen of the same
emoji keeps one copy. ASCII and single code points never touch the table.

Hyperlinks: part of the style. A link changes the style id, not the cell size.
The encoder opens and closes OSC 8 as the style changes, like a colour.

Underline styles and colours: in the style (`Underline` and `Ul`). SGR
4:3 and 58 come out only when a style asks for them.

Image placeholders: kitty's Unicode placeholder is U+10EEEE followed by up to
three combining diacritics that give the row, the column and the high byte of
the image id. Interning each one as a cluster would fill the cluster table:
every cell of an image is a different cluster. With `Flags&Placeholder` the
cell packs row (9 bits), column (9 bits) and the id byte (8 bits) into Rune.
The image id low bits sit in the foreground colour, as the protocol says. The
encoder writes the diacritics back from the table of 297 marks in the kitty
spec.

## Style table

```go
type Color uint32 // top byte is the kind: 0 default, 1 ANSI 0-15, 2 index 0-255, 3 RGB

type Style struct {
	Fg, Bg, Ul Color
	Attrs      Attr  // uint16 bit set
	Underline  UnderlineStyle
	Link       uint32 // 0 none, else index into the link table
}
```

`Style` is comparable, so the table interns with a `map[Style]uint16` and a
slice. An id costs one map lookup when a style is first used per call site;
components keep their ids in a struct and pass them on.

The table lives as long as the app: themes intern their styles once. When it
fills (65,535 styles or 1M clusters), `Reset` starts a new generation. The
encoder sees the generation change and repaints everything once, because old
ids no longer mean the same thing. vercel tui uses the same rule.

Buffers that are diffed against each other, or blitted into each other
without a remap, share one table. Blit between tables remaps style ids
through a per-call slice: measured, a remapped blit of 120x40 cells costs
29 us against 1.3 us for a plain row copy, so the shared table is the fast
path and the remap the fallback.

## Buffer and damage

```go
type Buffer struct {
	W, H  int
	Cells []Cell   // one slab, row-major
	Dirty []uint64 // one bit per row
	Tab   *Table
}
```

Every write sets the row's dirty bit. Readers that only want changed rows
walk the bitmap with `bits.TrailingZeros64`. `DiffRows` compares dirty rows
with the previous frame as raw bytes (one memequal per row) and reports the
first and last changed column.

## Encoder

`Encoder.Encode(dst []byte, next *Buffer, cur Cursor) []byte` appends the
bytes that turn the screen (the encoder's own copy of the last frame) into
`next`. It writes into a caller-owned slice so a steady state allocates
nothing.

1. Lazy frame start. When no row is dirty and the cursor did not move, the
   result is empty: no synchronized-output pair, no cursor hide.
2. Scroll detection, as Ultraviolet does (the ncurses hashmap algorithm):
   hash every row of the old and new frame (maphash over the cell bytes: 9 us
   a screen, against 25 us for a word-at-a-time FNV loop), pair rows whose
   hash is unique in both, grow the pairs into hunks, drop hunks that move
   too far for their size, then scroll the hunks with DECSTBM and SU/SD (or
   LF and RI at the bottom and top). The encoder's copy of the screen shifts
   to match, so the row diff then writes only what the scroll did not fix.
   It runs only when at least a quarter of the rows changed.
3. Row diff. For each changed row: the first and last changed cells, widened
   to whole wide characters. A run of blanks with one background at the end
   of the row becomes EL (CSI K). Inside the row, a run of the same blank
   longer than the cost of ECH and a cursor move becomes ECH. A run of the
   same printable character becomes REP when the terminal has it.
4. Cursor moves: the cheapest of CUP, CR plus CUF, CUF, CUB, CUD, LF, BS, or
   writing the cells in between when they are already on screen in the right
   style. A cursor at the right margin has a pending wrap, so its column is
   treated as unknown.
5. SGR deltas: from the pen to the next style, only the parts that differ.
   Turning an attribute off uses its own off code (22, 23, 24, 25, 27, 28, 29,
   55) when that is shorter than a reset and the whole style again.
6. Synchronized output (mode 2026) wraps a frame that writes anything, when
   the terminal reports it.

## Parse path

`Parse(dst *Buffer, x, y int, s string, base uint16)` writes a string with
SGR and OSC 8 into cells and returns the end column. It knows SGR 0-9, 21-29,
30-49 with 38 and 48 in both the colon and the semicolon form, 53 and 55,
58 and 59, 90-107, and 4:0 to 4:5. Other escapes are dropped. A newline moves
to the next row at x.

`Cache` maps an input string to its parsed lines and keeps entries for a
number of frames after their last use. A View-string app that redraws the same
strings each frame pays one map lookup and a blit per string after the first
frame. This is the bridge for Lip Gloss output and Bubble Tea child views.

## Decisions made while building

- The encoder owns the terminal between frames. It does not reset the pen or
  move the cursor home at the end of a frame, so the next frame starts from
  where this one stopped. Call `Invalidate` after anything else writes to
  the terminal.
- An erase (EL, ECH) is used for a blank whose style only shows its
  background: no reverse, underline, strikethrough, overline, conceal or
  link. Bold, faint, italic and blink do not show on a blank. With
  `CapBCE` off, only blanks on the default background are erased.
- A frame where the dirty rows turn out unchanged writes nothing, not even
  the synchronized-output pair.
- Scroll detection runs only when a quarter of the rows or more are dirty. A
  spinner frame never pays for row hashes.
- Ultraviolet repaints every row that holds a wide or ambiguous character on
  each frame ("drift" rows), in case the terminal measures it differently.
  This encoder does not: the width tables are the same as the terminal's in
  the cases tuios cares about, and the replay tests check the result.
- Invalid UTF-8 measures the way `ansi.StringWidth` measures it, which
  depends on the bytes that follow. The width limits of `Cut` and `Wrap`
  hold for valid UTF-8.

## Tests

- `bench/replay_test.go` feeds the encoder output for random frame
  sequences (text, wide characters, clusters, fills, scrolled regions, parsed
  SGR and links, all cap sets) into the tuios VT emulator and compares the
  screen with the buffer after every frame. `FuzzEncodeReplay` does the
  same with fuzzed seeds and caps.
- `bench/frames_test.go` `TestFramesAgree` draws the benchmark frames
  through Ultraviolet and through this package and checks that both
  emulator screens match.
- `FuzzParse` checks that no input breaks a wide character pair.

## Not in this package

Layout, borders, widgets, input and terminal capability detection. The
caller says what the terminal supports in `Caps`.
