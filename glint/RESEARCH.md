# glint research notes

These notes collect what we read and measured before we chose the scanner
architecture. Numbers marked "measured" come from this repository's floor
benchmarks (`bench_test.go`, `dfa_test.go`) under perf stat, as marginal user
cycles per line, on a shared amd64 box with every core busy. Ratios between
rows are more reliable than the absolute values.

## Discovery

We looked wider than syntax highlighters, because the fastest text scanners
come from JSON, DNS, terminal and compiler work.

| Project or paper | What it does | Verdict |
| --- | --- | --- |
| simdjson, [Parsing Gigabytes of JSON per Second](https://arxiv.org/abs/1902.08318) (Langdale, Lemire) | Stage 1 turns 64-byte blocks into bitmasks (quotes, backslashes, structurals); quoted regions come from a prefix XOR of the quote mask after escaped quotes are removed. Stage 2 walks the structural index. About a quarter of the instructions of RapidJSON. | Shortlist for the idea of two stages. The prefix XOR trick needs one string delimiter and no comments, so it does not carry over to code as is. |
| simdzone, [Parsing Millions of DNS Records per Second](https://arxiv.org/abs/2411.12035) | simdjson style indexing for zone files, which have quotes, escapes and `;` comments. A scalar loop fixes up comments that contain quotes and quotes inside comments. 0.8 GB/s, 3 to 4 times Knot DNS. | Shortlist. Closest published case to code: bitmask indexing plus a scalar fix-up where comments and strings interact. |
| [Accelerated-Zig-Parser](https://github.com/Validark/Accelerated-Zig-Parser) | Tokenizes Zig with per-chunk bitstrings, skips identifier and blank runs by counting trailing ones, SWAR byte matching with a multiply to gather the high bits, perfect hash keywords checked with one 16-byte compare. 1.41 GB/s against 0.51 GB/s for the standard tokenizer. | Shortlist. A real programming language tokenizer built on bitmasks; its keyword scheme matches ours. |
| [300 MiB/s Zig lexer](https://ziggit.dev/t/300-mib-s-zig-lexer-fixing-an-edge-case-in-the-grammar/) | A table driven DFA in a loop of about 15 instructions beat a SIMD version (100 MiB/s), because the table loop is latency bound with no mispredicts. | Shortlist. Direct evidence that a branch free table loop beats a switch per byte. |
| [Beating the fastest lexer generator in Rust](https://alic.dev/blog/fast-lexing) | Hand lexer with an ASCII fast path, a NEON class lookup to skip identifier and blank runs, perfect hash keywords. 35% faster than logos. | Shortlist for the skip loop and the out of line slow path lesson. |
| [logos](https://crates.io/crates/logos) | Rust lexer generator that compiles a DFA into jump tables. | Considered. Same DFA idea, compile time instead of init time. |
| re2c and Ragel | DFA lexer generators that emit direct-threaded C. | Considered. Go has no computed goto, so the table form is the practical one. |
| Go `cmd/compile/internal/syntax` scanner | Keyword lookup by a perfect hash of the first two bytes and the length into a 64-entry table, then one compare. | Adopted in spirit: our perfect hash is one probe and one 8-byte compare. |
| Lemire, [SWAR to detect quotes, backslashes and control bytes](https://lemire.me/blog/2025/04/13/detect-control-characters-quotes-and-backslashes-efficiently-using-swar/), [SWAR explained](https://lemire.me/blog/2022/01/21/swar-explained-parsing-eight-digits/), [fast static lookup tables](https://lemire.me/blog/2026/10/26/billion-query-per-second-lookup-tables-in-c/) | About one operation per byte to flag several byte values in a uint64; gperf style perfect hashes with one wide compare. | Adopted: `swar.go`, the keyword table. |
| [Validating UTF-8 in less than one instruction per byte](https://arxiv.org/abs/2010.03090), [simdutf](https://github.com/simdutf/simdutf) | Lookup table classification with vector shuffles. | Background. glint does not validate UTF-8; it treats bytes of 0x80 and up as identifier bytes. |
| Hyperscan, [NSDI 2019](https://www.usenix.org/conference/nsdi19/presentation/wang-xiang) | Splits regexes into literals and automata, finds literals with SIMD matchers (FDR, Teddy) first. | Missed the shortlist. It solves many patterns over long inputs; our per line work is a few tokens. |
| [Ghostty devlog 006](https://mitchellh.com/writing/ghostty-devlog-006) | SIMD scan for the escape byte and UTF-8 decode, a scalar CSI fast path that avoids the VT state machine, precomputed width tables. Plain text runs as fast as memcpy. | Shortlist for one lesson: a fast path for the common case, the full state machine only when needed. |
| Paul Williams, [DEC ANSI parser](https://vt100.net/emu/dec_ansi_parser) | A state table with actions on transitions, the model most terminal parsers follow (vte, ghostty). | Adopted: the DFA table with an action bit per transition. |
| tree-sitter and [highlight queries](https://tree-sitter.github.io/tree-sitter/syntax-highlighting) | Incremental GLR parsing, then queries map nodes to captures. Accurate, much heavier per byte. | Missed as an engine. We use it as the accuracy reference. |
| Zed, Helix ([tree-house](https://github.com/helix-editor/tree-house)) | tree-sitter with incremental reparse and injections. | Missed, same reason. Their injection model informed our embedded regions. |
| [syntect](https://github.com/trishume/syntect) | TextMate grammars on Oniguruma. jQuery (9200 lines) in about 600 ms. Caches parse state every 1000 lines. | Missed as an engine. Adopted the sparse state cache idea for whole files. |
| [VS Code tokenization](https://code.visualstudio.com/blogs/2017/02/08/syntax-highlighting-optimizations) | Tokens in a Uint32Array as (start, metadata) pairs, merges equal neighbours, retokenizes after an edit until the end state matches. | Adopted: packed uint32 tokens, merging, stop when the state matches. |
| Monaco Monarch, CodeMirror 5 modes, Scintilla | Line tokenizers with a copyable state per line. | Same API model as glint. |
| Lezer (CodeMirror 6) | Incremental LR parser with a compact tree. | Missed: a parser, not a scanner. |
| KSyntaxHighlighting, Pygments, chroma, highlight.js, Prism, Shiki | Regex rule engines. | Missed: regex per token is what we replace. |
| crayon ([sam0uly/twig#25](https://github.com/sam0uly/twig/pull/25)) | Hand written Go scanners per family, per line cursor. | The baseline we measure against. |
| speed-highlight, a [WebGPU lexer](https://gpu-lexer.vercel.app/) | Small regex based JS highlighter; a GPU lexer demo. | Missed: no transferable technique for a Go library. |

## Go compiler realities

- **Calls clobber every register.** Go has no callee saved registers, so a value
  live across a call is spilled and restored
  ([Red Hat on Go register allocation](https://developers.redhat.com/articles/2024/09/24/go-compiler-register-allocation)).
  A hot loop with a call in any branch spills its state at the loop head. We
  saw 0x150 byte frames and spills on every iteration. A hot loop must make no
  calls; slow cases leave the loop.
- **Jump tables** exist since Go 1.19 for integer switches with at least 8 cases
  and a density of 1 in 4 (`walk/switch.go`). Smaller switches compile to
  compare chains.
- **Inlining budget** is 80 nodes. `identBytes` fits (cost 43); a loop that
  calls it does not, so the loop body goes inline by hand.
- **Bounds checks** stay unless the compiler can prove the index. A table of
  256 entries indexed by a byte needs no check.
- **State as one uint64.** A struct of five small fields passed by value was
  spilled field by field and read back as one word, which stalls store
  forwarding. State is now one uint64.
- **PGO** cuts 10 to 13% of instructions here, but only a main package can use
  it.
- **simd/archsimd** exists behind `GOEXPERIMENT=simd`, amd64 only. tuios does
  not build with it, so it can only be an optional fast path.

## Floors (measured)

Cycles per line on the Go corpus (28 bytes and about 5 tokens per line):

| Loop | Cycles per line |
| --- | --- |
| read each byte through a 256-entry table, no output | 138 |
| byte loop, one token per word | 458 |
| SWAR, 8 bytes per step, one token per run | 277 |
| table DFA: one class load and one transition load per byte, a branch free token write | 280 |
| glint, switch based scanner, hot loop with no calls | about 900 |
| crayon | about 1100 |

## Decision

The per-family scalar scanner stays. The measured floors leave too little
room for a rewrite: a table DFA alone costs 280 to 335 cycles per line, and
598 with keyword lookup. The current scanner costs 440 to 1500 cycles per
line on the corpus. The gap is in per-line setup, calls that spill registers,
and special-case checks, so the work goes there instead.

1. **One scanner per family, hot state in locals.** The code scanner keeps the
   open token, the token slice and the position in registers, and parks them
   in a struct only around rare constructs (strings, comments, sigils).
2. **Words eight bytes at a time.** Identifier ends use SWAR loads with an
   overlapped tail. Keywords resolve through a two-level perfect hash on the first
   eight bytes, the last eight, the length and a prefilter on the first byte and the length.
3. **Blanks fold into the token before them** when that token draws no
   background, which cuts the token count by a fifth to a third.
4. **Whole text** (`Lang.Text`) scans line by line and keeps the state at each
   line start. `Lang.TextParallel` splits a large text into chunks at line
   starts, scans each chunk from the zero state on its own goroutine, then
   checks each chunk start against the true state from the chunk before. It
   rescans lines only until the state agrees again, so a wrong guess costs a
   few lines, not a chunk.
5. **Viewport first.** A caller that shows a long file scans the lines on
   screen first. The line API makes that free: the state at the top of the
   file is the zero state.
6. **Data layout** stays: one uint32 per token (end << 8 | class), one uint64
   State per line start.

The DFA and bitmap prototypes stay in the tests as floor benchmarks. Assembly for
the run walk was rejected: it would need one kernel per family and per
architecture, and the measured gain over the scalar walk was under 1.6x.
