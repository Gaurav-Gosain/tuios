# glint checks

This folder compares glint with chroma and crayon. It is a module of its
own, so the comparison libraries never reach glint's own dependencies.

Fetch the inputs first. The script downloads a public corpus. It then writes
a tree-sitter reference for each file. The reference needs Neovim with nvim-treesitter and its parsers.

```sh
./fetch.sh
```

Run the checks outside the parent Go workspace.

```sh
export GOWORK=off
go test -tags crayon -run TestAccuracy -v .          # agreement with tree-sitter, per language
go test -tags crayon -run '^$' -bench Engines .      # speed per line: glint, chroma and crayon
LATENCY=1 go test -tags crayon -run TestLatency -v . # first frame and growing block costs
```

Without the crayon tag, the checks leave out the crayon column.

Set `LANGS` to a space-separated list to check fewer languages. Set
`CORPUS` to read another corpus folder with the same layout. Set
`CHROMAREF=1` to score a file that has no tree-sitter reference against
chroma.

## Standalone crayon comparison

Old glint is `5e93a3cf1`. New glint is `f92376f3e`.
Crayon is [0407a37](https://github.com/sam0uly/crayon/tree/0407a37dae702e144c9fb1f97b03e3d8f5be60a4).
The module URL returned 404. The Go replacement pins the GitHub source.

Each speed cell shows median / best MB/s. Agreement shows old / new / crayon percentages.

| Language | Old glint | New glint | Crayon | Agreement (%) |
|---|---:|---:|---:|---:|
| Bash | 109.0 / 122.2 | 112.4 / 123.9 | 64.6 / 71.5 | 94.2 / 94.2 / 77.1 |
| Go | 102.4 / 114.1 | 105.4 / 117.5 | 139.0 / 155.5 | 99.0 / 99.0 / 98.1 |
| JavaScript | 88.6 / 95.3 | 91.2 / 98.8 | 99.9 / 107.4 | 96.6 / 96.6 / 94.4 |
| JSON | 256.7 / 275.2 | 353.6 / 375.5 | 333.2 / 353.2 | 100 / 100 / 93.7 |
| Markdown | 177.9 / 196.2 | 244.8 / 269.6 | 416.4 / 464.6 | 91.6 / 91.6 / 54.2 |
| Python | 163.2 / 189.9 | 167.0 / 195.3 | 165.7 / 187.0 | 97.7 / 99.1 / 98.4 |
| Rust | 148.9 / 184.0 | 161.9 / 200.1 | 176.4 / 219.1 | 96.0 / 96.0 / 94.8 |
| TOML | 162.7 / 180.4 | 169.4 / 182.3 | 210.1 / 226.7 | 97.6 / 97.6 / 97.6 |
| TSX | 115.4 / 121.6 | 121.2 / 128.3 | 74.8 / 78.7 | 87.6 / 87.6 / 95.4 |
| TypeScript | 113.1 / 118.4 | 120.6 / 130.7 | 127.6 / 135.5 | 96.8 / 96.8 / 95.3 |
| YAML | 228.8 / 239.3 | 237.5 / 248.3 | 229.4 / 237.8 | 99.3 / 99.3 / 94.8 |
| Overall agreement | | | | 96.5 / 96.7 / 93.4 |

Run `./paired.sh 5e93a3cf1` on Linux with Bubblewrap. The script builds both revisions and crayon in one test binary.
It runs without network access. It mounts only the executable, the corpus and virtual filesystems.

The local run used Go 1.27.5 on logical CPU 3 of an Intel i7-10700.
Colab could not write its settings lock. The local machine was busy.
Each of 11 runs rotated the scanner order across 60 rounds and measured user CPU time.
Each round scanned whole files until the group exceeded 250,000 bytes.
The test counts one newline per line and reuses the output buffers.
Treat small differences as noise.

The 49 files in `corpus.txt` contain 35,428 lines.
`TestAccuracy` compares coarse classes with Neovim tree-sitter captures on 871,717 bytes, excluding spaces and tabs.
Only three Python files changed in the glint golden comparison.

### Size and memory

| Measure | Old glint | New glint | Crayon |
|---|---:|---:|---:|
| Registered languages | 140 | 140 | 150 |
| Stripped executable (bytes) | 1,732,768 | 1,740,960 | 2,130,080 |
| Static zero-filled storage (bytes) | 219,936 | 219,936 | 377,688 |
| Initial live heap (KiB) | 35.8–41.0 | 35.8–41.0 | 35.8–41.0 |
| Allocations per line | 0 | 0 | 0.00141 |

Crayon allocated once per file plus once more across the four Bash files.
Both scanners reuse their buffers. The counts include scanner creation and exclude detection.

The table gives additional live heap in bytes after the first file of each language.
Each measurement starts a fresh process and runs garbage collection twice before each reading.
The readings varied by about 16 bytes. YAML can load Bash for embedded commands.

| Language | Old glint | New glint | Crayon |
|---|---:|---:|---:|
| Bash, YAML | 1,600 | 1,696 | 0 |
| Go, Rust | 2,128 | 2,224 | 0 |
| JavaScript | 2,256 | 2,352 | 0 |
| Python | 3,872 | 3,968 | 0 |
| TSX, TypeScript | 2,904 | 3,000 | 0 |
| JSON, Markdown, TOML | 0 | 0 | 0 |

Build `./probe` with `CGO_ENABLED=0 go build -buildvcs=false -trimpath -ldflags='-s -w' -o /tmp/glint-probe ./probe`.
Add `-tags crayon` for crayon. Use the same probe with the old glint sources for the baseline.
Pass the first file in each directory in lexical order. Use `size` for static storage.

### Input limits and streaming

- Both scanners read a Go block comment through 16,777,215 bytes.
  At 16 MiB, glint drops the final slash and treats the next keyword as a comment.
  Crayon reads the closing delimiter. Its scanner uses 32-bit offsets.
  Keep glint's four-byte tokens. A wider token would increase storage on every line.
- `TestResume` saves the state, scans half a line and replays the full line from the saved state.
  Both scanners reproduced every line. Invalid UTF-8, a zero byte, broken quotes and an open comment also passed.
  Crayon marked 589 checkpoints as degraded in two TSX files, including the appended test cases.
  Its cursor cannot confirm state equality after saturation. Replay still produced the same spans.
- With one new line per frame, scanning 300 lines took 29 to 99 microseconds for glint and 15 to 101 for crayon.
  These are the best totals from five passes per language in `TestLatency`. They exclude rendering.

### Which ideas helped

The following experiments used separate paired runs. Their absolute speeds vary with machine load.
In a temporary crayon checkout, setting the scanner's `fs` field to `fsNone` disabled its main specialized paths.
The numbers below compare the general path with the default path in MB/s.
A path can change both the output and the work per byte.

- **Keep one code scanner.** In `scan_fast.go`, specialized loops raised Go from 69 to 146 and Rust from 84 to 169.
  JavaScript rose from 43 to 107 and TypeScript from 68 to 137.
  Glint already has a shared fast loop. Duplicating it would multiply the rules to maintain.
  Crayon also skips plain gaps. Glint callers need complete byte coverage.
- **Filter before keyword lookup.** Crayon's `state.go` packs short keywords and filters lengths by initial byte.
  Allowing every length reduced Go from 146 to 130 and TypeScript from 137 to 124.
  Glint already packs eight bytes. Keep its exact lookup and add the joint filter.
  The filter adds 96 allocated bytes per active table. It raised Go by 3.5% and TypeScript by 4.6% in paired trials.
- **Keep lazy tables.** Crayon fills static arrays during initialization and retains almost no extra heap per language.
  Its executable has about 154 KiB more zero-filled storage. Most views use few languages.
  Keep the current language list until a specific file type needs support.
- **Classify capitalized names once.** Crayon's `lexer.go` recognizes capitals after an underscore and mixed-case type names.
  Apply those rules to Python. Keep uppercase identifiers in the fast loop.
  Python agreement gained 1.4 percentage points. Rust throughput gained about 10%.
- **Scan quoted values eight bytes at a time.** Crayon's JSON path raised throughput from 105 to 332.
  TOML rose from 65 to 210. Glint now uses its own byte masks for quotes and escapes.
  In a separate JSON trial, deciding the class before writing the token raised throughput from 301 to 366.
  The byte masks raised it to 385. Reusing the scanner raised TOML from 271 to 285.
- **Inline frequent YAML writes.** Crayon's specialized path raised YAML from 107 to 243.
  Glint now uses its existing fast writer for common keys, spaces and values.
  This raised throughput from 348 to 361. Inlining every write cost another 4 KiB.
- **Use a Markdown delimiter table.** Crayon's specialized loop raised throughput from 60 to 456.
  It handles fewer inline constructs. Keep glint's links, tags and emphasis rules.
  A 256-byte table raised glint from 171 to 228 in the trial.
- **Resume multiline JSX expressions.** Crayon's `jsx.go` and `state.go` track where an expression returns.
  The first glint prototype reached 94.8% agreement and lost 9.1% of TSX throughput.

### TSX follow-up

The follow-up to `63cd48630` saves two JSX return points in the existing scanner state.
The scanner resumes the surrounding tag or child text after a multiline expression.
It also resumes after comments, template strings and nested elements.
Each return point tracks up to 31 enclosing elements and 63 nested delimiters.
Deeper nesting can lose context.

Only three of the 49 golden files changed. All three improved against tree-sitter.

| File | Before | After |
|---|---:|---:|
| image-component.tsx | 78.8% | 97.6% |
| LayerUI.tsx | 84.0% | 95.2% |
| Actions.tsx | 84.2% | 98.1% |
| link.tsx | 97.5% | 97.5% |
| All TSX | 87.6% | 97.0% |

The scanner handles punctuation in the main loop and checks simple JavaScript strings and line comments before the general rules.
Across 11 paired runs, TSX median throughput fell 4.0%, from 197.8 to 189.8 MB/s. Crayon reached 122.4 MB/s.
Both glint versions allocated zero times per line.
Python output stayed identical. Its median throughput fell 2.3% in that run and 0.9% in a repeat.
Run `LANGS=tsx ./paired.sh 63cd48630` to repeat the comparison.

### TUIOS uses

Folding can hide unchanged regions in a diff and long functions in the file viewer.
Bracket matching needs a cursor and fits the file viewer.
An outline can jump to declarations in a complete file. Diff hunks and streamed chat blocks often lack that context.
Chat can collapse a whole code block without syntax analysis.
TUIOS already maps glint classes to its own styles. Keep themes, output formats, annotations and diff indexing outside glint.

## Score against gotreesitter

The `tsgo` folder writes a second reference from gotreesitter's grammars
and highlight queries. It is a module of its own, so its large grammar set
never reaches this module.

```sh
(cd tsgo && go build -o /tmp/tsgo .) && /tmp/tsgo _corpus/real
REF=gts go test -tags crayon -run TestGTS -v .   # default check against gotreesitter
go test -tags crayon -run TestSplit -v .         # strict check and where the bytes go
```

`TestSplit` maps each capture and each class onto one small set of kinds and
counts a byte only when the kinds are equal. It then splits the bytes glint
loses into four parts. Unknown is the files in a language that glint does not
know. Mapping is the bytes that only the strict check fails. Refdiff is the
bytes where glint agrees with nvim-treesitter but not with gotreesitter.
Errors is the rest. Set `CONFUSE=N` to print the most common capture and
class pairs among the errors.

`TestFirstUseHeap` prints the heap that first use of each corpus language
keeps. Run it with `WHICH=glint` and again with `WHICH=crayon`.
