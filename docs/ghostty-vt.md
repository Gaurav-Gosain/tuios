# The ghostty emulator backend

tuios has two terminal emulator implementations behind one interface
(`vt.Terminal`), selected at build time:

- **Pure Go** (default): `vt`'s own emulator. `go install` works
  with no toolchain, `CGO_ENABLED=0` cross-compilation works, nothing
  changes.
- **libghostty-vt** (`-tags ghostty`): parsing and grid state run inside
  [Ghostty](https://github.com/ghostty-org/ghostty)'s battle-tested VT
  library through the official Go bindings
  (`go.mitchellh.com/libghostty`). Release artifacts named `-ghostty` are
  built this way.

Exactly one implementation is compiled into a binary. The two never run
together in one process; comparing them is the differential harness's job
(`vt/ghostty_differential_test.go`,
`internal/session/ghostty_wire_test.go`), which feeds identical bytes to
both and asserts screens, cursor, scrollback, modes and wire snapshots
agree.

## Installing with Homebrew (Linux)

```sh
brew uninstall tuios
brew install gaurav-gosain/tap/tuios-ghostty
```

The cask installs the release `tuios` built with libghostty-vt. The `tuios`
formula installs a binary with the same name, so uninstall the formula first.
To go back, run `brew uninstall --cask tuios-ghostty`, then `brew install tuios`.

The cask is for Linux only. On macOS, download the
`tuios-ghostty_*_Darwin_*` archive from the
[release page](https://github.com/Gaurav-Gosain/tuios/releases).

## Installing a local build

`scripts/install.sh` builds and installs `tuios`, `tuios-web` and `tml-runner`.
The `ghostty` option builds the pinned library if needed. The script sets the build environment.

```sh
./scripts/install.sh            # the pure Go emulator (default)
./scripts/install.sh ghostty    # ghostty backend
```

The default destination is `~/.local/bin`; override it with `--prefix DIR`
or `$TUIOS_PREFIX`. Both backends install under the same name, so switching
between them is one run of the script with the other name.

Two things the script warns about, because either one makes a successful
install look like it did nothing:

- **Another `tuios` earlier on your PATH** shadowing what was just
  installed. A `go install`ed binary in `~/go/bin` is the usual culprit.
- **A running daemon**, which keeps serving the build it started from until
  it is moved. Pass `--upgrade-server` to have the script run
  `tuios daemon upgrade`, which moves it to the new build with every program
  in your panes still running (experimental; a daemon that cannot be
  upgraded live is left as it is, and the script says why. Run from one
  of its panes, the upgrade waits for your Yes in the tuios dialog).
  `--kill-server` has it run `tuios kill-server` instead, and
  `--keep-server` tells you and leaves it alone; with none of them, it asks.
  Stopping the daemon ends the programs in your panes; each session's layout
  and working directories are saved on the way out and come back with new
  shells when the daemon next starts. A live upgrade also carries the
  daemon from one emulator backend to the other.

Because the two builds install under one name, the binary is the only thing
that can say which emulator it carries, and `tuios --version` does:

```
tuios version dev+4b825dc642cb [ghostty backend]
Commit: 4b825dc642cb6eb9a060e54bf8d69288fbee4904
Built: 2026-08-22T13:41:07Z
By: install.sh
Library: libghostty-vt 1.1.0
```

The backend name comes from the build tag, not from anything the script
injects, so it cannot disagree with what was compiled. The commit is stamped
by the script because the stamps the go command embeds name the main
checkout's HEAD when the build runs in a linked worktree.

## Building with the tag

The script wraps this; run it directly when you want the build without the
install.

```sh
./scripts/ghostty-lib.sh            # needs Zig 0.17.x (set ZIG to pick a binary); caches in .ghostty-vt/
ghostty_root="$PWD"
ghostty_native="$PWD/.ghostty-vt/native"
. ./scripts/ghostty-env.sh
CGO_ENABLED=1 go build -tags ghostty ./...
```

`ghostty-lib.sh` pins a libghostty-vt release (1.1.0 now). It downloads
the release's source tarball and its dependency tarball from
`release.files.ghostty.org`, checks the SHA-256 it pins for each and their
minisign signatures against the libghostty-vt release key
(`scripts/minisign`, so no minisign install is needed), and builds
offline from them. Bumping it is a deliberate change, reviewed like a
dependency bump, and `vt/go.mod` pins the binding commit to match. It also
pins the CPU to baseline: the archive is cached
across CI runners and linked into release binaries, so tuning it for the
machine that built it earns a SIGILL on the machine that runs it. What SIMD
survives is in simdutf and highway, which pick their kernel at runtime.
Cross targets: pass a zig target triple
(`x86_64-windows-gnu`, `aarch64-macos`, ...). Linux and Windows artifacts
cross-compile from Linux with zig as the C compiler; darwin builds run
natively on a macOS runner in the release workflow because Apple's SDK
does not cross-compile cleanly.

## Architecture

`GhosttyTerminal` (`vt/ghostty_*.go`) owns what tuios needs on
top of the library:

- **Stream scanner** (`ghostty_scan.go`, pure Go, unit-tested without
  cgo): tokenizes the PTY stream once, forwards everything to the
  library, and intercepts what tuios owns: kitty APC and sixel DCS
  (withheld; tuios's passthrough pipeline is their only consumer, and
  forwarding sixel would render it twice), OSC 52/4/104/10/11/12
  (answered Go-side so the library cannot answer queries a second time),
  OSC 66 text sizing, OSC 133 semantic markers, and the CSI/ESC
  dispatches whose state the library keeps but does not expose (DECSTBM
  values, charset designations, the kitty keyboard stack). SOS, PM and
  any other APC are withheld too: the library does nothing with them. The
  scanner follows the library's parser state by state, 8-bit controls
  inside a sequence included, so what it observes is what the library
  carried out (see [REHYDRATION.md](REHYDRATION.md)).
- **Shadow grid**: a uv-typed copy of the viewport, refreshed from the
  render state's dirty rows on the first read after a write. Each cell
  costs one Go memory read: the packed cell layout is decoded using the
  manifest the library publishes at runtime (`TypeJSON`), never
  hardcoded, with cgo getters as the fallback. Only grapheme clusters,
  hyperlinks and style-cache misses call into the library.
- **Scrollback**. Call `SetScrollbackMaxLines` to change the limit on a running terminal.
  A value of zero or less restores the default.
- **Snapshot restore**: the `Restore*`/`SetCell` family used by daemon
  reattach buffers everything and flushes as one synthesized VT stream in
  a canonical order, so it does not depend on `ApplyTerminalState`'s call
  order. tuios paints soft-wrapped rows through the last column so the next row continues the line.
  It trims trailing blanks from other rows. It restores the open OSC 8 link on the pen.
- **Query answering**: DA1 is configured to answer exactly what the pure
  emulator answers; CPR/DSR/DECRQM come from the library itself through
  the `WritePty` callback into the same response pipe.

## Accepted divergences

Two are tracked in `TestGhosttyKnownDivergences`; each entry names which
side is right, and an entry that starts agreeing fails the test until it is
deleted.

- SGR `4:7`, an underline style no standard defines: the library falls back to
  a single underline, the pure emulator leaves the underline off, as tmux does.
  Neither is wrong by any specification.
- SGR `1;38;0`, colour type 0: the library reads the 0 as SGR 0 and resets the
  bold, the pure emulator consumes it as the colour type, as xterm and tmux
  do. The pure emulator is right.

The pure emulator now reads SGR 21 as a double underline, as the library does,
so that entry is gone. These differ by design and have no entry:

- Resize semantics: both backends reflow wrapped lines and move rows
  between the screen and the history. The library reflows the whole
  history. The pure emulator reflows the screen and the lines it takes back
  from the history, and keeps older history at the width it was written at.
  The pure emulator does not reflow a prompt the shell marked with OSC 133
  and still shows, so a shell that repaints its prompt on SIGWINCH leaves no
  row behind. The library instead clears the marked prompt on a resize, so
  the shell can repaint it: every prompt row by default, only the last with
  `OSC 133;A;redraw=last`. Bash repaints only the last line, so the tuios
  bash integration and the `tuios doctor shell` lines send `redraw=last`. A
  bash prompt theme that sends its own plain `133;A` leaves one extra prompt
  row after a narrowing on the library backend.
- The adapter tracks a history row to count page drops. It also counts rows that exceed the configured limit.
  A resize keeps the number of the main cursor row.
  The scanner applies `appearance.scrollback_keep_on_clear` to ED 3.
- Kitty images follow explicit line moves and scrolling at the history limit.
  During reflow, the adapter tracks the rows visible on the active main screen.
  It cannot map images in older history or on the hidden main screen.
  Automatic wrapping on the alternate screen can still move text away from its image.
- Grapheme clustering (DEC mode 2027) is set by default on both backends,
  and RIS keeps it set. The library's own default is off, which gives a ZWJ
  family or a flag one cell per codepoint; the host terminal draws the same
  bytes as one two-column glyph, so the row and the pane border shifted.
  A program that resets 2027 turns clustering off in the library only: the
  pure emulator always places by grapheme width. Pinned by
  `TestGhosttyGraphemeClusteringDefault`.

## Blast radius

The emulator runs inside the daemon, so this is the part to be honest
about: a Go panic in the pure emulator is also fatal to the daemon, but
it produces a stack and dies cleanly; a memory fault inside the C library
is a SIGSEGV that cannot be recovered and takes every session with it.
Three things bound that risk:

- The library is the same code Ghostty ships to production terminals,
  fuzzed and exercised far beyond what `vt` sees.
- `FuzzGhosttyTerminalWrite` fuzzes tuios's own cgo boundary: arbitrary
  bytes in adversarial chunkings through the full adapter path,
  interleaved with reads and resizes.
- Every path that reaches the library checks for a concurrent Close
  after taking the adapter lock, so teardown cannot race a reader into
  freed memory.

What it buys: the conformance classes the pure emulator keeps paying for
(CPR transposition, SO/SI, IRM, margins) cannot regress here, and the
parser is faster on large writes. Measured 2026-11 on libghostty-vt
1.0.0, both builds with release flags, interleaved runs compared with
benchstat:

| Measure | ghostty against pure Go |
|---------|-------------------------|
| `BenchmarkBackend*`, 32 KiB writes, M3 Pro, n=6 | DOOM-fire repaint 1.45x, editor redraw (`BackendTUI`) 1.09x, scroll 3.2x, apt 3.3x faster |
| Synthesized truecolor, editor and scroll streams at 4 KiB writes, i7-10700 (Linux), n=8 | truecolor 1.43x, editor redraw 1.33x, scroll 1.48x faster |
| The same streams at 64-byte writes | 0.4x to 0.5x (slower): the adapter makes 14 cgo calls per write |
| `cat` of a 17.5 MB log in a real daemon with a client attached, 207x55, time until done | 1.36x sooner (187 to 138 ms); 1.55x with nine panes printing at once, daemon CPU -42% |
| Typed latency, 200 keys | the same (p50 3.72 ms on both) |

The first row is `BenchmarkBackend*`, which runs against whichever backend
the build selected. The end-to-end rows ran a scratch daemon with a real
client attached, timing from the command to the marker printed after it,
with the daemon and client CPU read from /proc. The same runs measured the
costs: three to four times the memory per line of history,
and copy-mode search, selection text, attach snapshots and OSC 133 marks
that are slower on this backend today because of how the adapter reaches
the library. Earlier versions of this page said 1.6x, 2.7x and 15x; those
figures do not reproduce on the current pure emulator.

## Compare seeds 0 through 50

Seed 0 sends HPA with parameters 24, 24, 0 and 106.
[ECMA-48, sections 5.4.2 and 8.3.57](https://ecma-international.org/wp-content/uploads/ECMA-48_5th_edition_june_1991.pdf)
defines one parameter for HPA. The standard does not specify how to recover from this extra input.
[The xterm handler](https://github.com/ThomasDickey/xterm-snapshots/blob/master/charproc.c)
uses the first parameter in `CASE_HPA`. The Go emulator follows xterm and moves to column 24.
Ghostty ignores the sequence and stays at column 3. Both move to column 24 with one parameter.

Run the census with libghostty-vt 1.0.2 and the Ghostty build environment.

```sh
TUIOS_DIFF_CENSUS=51 TUIOS_DIFF_CENSUS_STEPS=100 go test -tags ghostty ./vt -run '^TestGhosttyDifferentialCensus$'
```

The census fails when it finds a difference. It records the first difference for each seed in each write mode.
The table shows the initial results for whole sequences and split writes. Each row counts a seed once.
A seed can appear in two rows. The example comes from the first matching seed.
Other seeds can have different causes.

| Difference | Seeds | Example |
| --- | --- | --- |
| `cursor:column` | 0, 4, 6, 11, 12, 15, 16, 21, 22, 25, 27, 29, 33, 40, 42, 43, 44, 50 | Extra HPA parameters |
| `cell[content:same-rune-count]` | 4, 9, 20, 23, 25, 26, 31, 34, 35, 38, 40 | DEL appears as text in Ghostty |
| `cell[content:ghostty-holds-more-runes]` | 14, 36, 41, 46, 47, 48, 49 | A base character has 40 combining marks |
| `cursor:row` | 2, 11, 24, 30, 35, 45, 49 | Extra CUU parameters |
| `cell[content:pure-holds-more-runes]` | 8, 17, 31 | REP follows a wide character with a combining mark |
| `cell[link]` | 1, 13, 18 | An escape interrupts an OSC 8 link |
| `cell[bg]` | 10, 28 | DCH requests 2147483647 cells |
| `cursor:both-axes` | 21, 39 | Extra HVP parameters |
| `altscreen` | 5 | A DCS sequence contains a screen switch |
| `cell[attrs,fg]` | 3 | A keycap wraps after an invalid RGB value |
| `cell[attrs,underline,fg]` | 48 | A flag wraps in one column after an invalid RGB value |
| `cell[attrs]` | 32 | A wide character wraps at an interior margin |
| `cell[content:ghostty-holds-more-runes,attrs,underline,bg]` | 43 | An APC sequence precedes HPA and a partial character |
| `cell[content:same-rune-count,attrs,ulcolor]` | 19 | A DCS sequence contains a screen switch after styled text |
| `cell[content:same-rune-count,attrs]` | 24 | Extra CNL parameters precede halfwidth text |
| `cell[content:same-rune-count,fg]` | 45 | The screen changes from two columns to one row |
| `cell[content:same-rune-count,width]` | 37 | REP has a large count and an extra parameter |
| `cell[underline]` | 7 | SGR requests underline style 7 |
| `scrollback:len` | 22 | A reset follows a sixel image |

The Go emulator now keeps the style of the blank cell when a wide character wraps at an interior right margin.
Both write modes now pass that step in seed 32.
Whole sequences next differ in the cursor row. Split writes next differ in cell text, width and foreground color.
