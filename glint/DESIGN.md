# glint design

glint is a syntax highlighter for tuios, module `tuios.dev/glint`. It has no
dependencies outside the standard library and no regular expressions at run
time. It replaces chroma in `internal/diffview`.

## API

```go
lang := glint.Detect("main.go", firstLine)  // file name, extension, shebang, first line
lang  = glint.ByName("ts")                  // a Markdown fence name or alias
var st glint.State                          // zero value: start of a file
toks := make([]glint.Token, 0, 64)
for _, line := range lines {
	st, toks = lang.Line(st, line, toks[:0])
	for start, t := range glint.Spans(toks) { _ = t.End(); _ = t.Class() }
}
```

`Lang` is a uint8 index into a static table. `Lang(0)` is "none": every line is
one Text token.

## State

`State` is 8 bytes, comparable with `==`, copied by value:

- `mode` (uint16): the open construct at the line end in the active scanner.
  A block comment and its nesting depth, a string kind, a raw string, a
  template literal, a heredoc.
- `outer` (uint16) and `sub` (Lang): the region of an embedding language,
  such as an HTML `<script>`, a Markdown fence, a Vue block, and the language
  inside it.
- `aux` (uint32): a hash of a heredoc or fence delimiter, or a raw string's
  hash count.

A caller keeps one State per line start. After an edit it re-highlights from
the changed line and stops when the new state at a line start equals the old
one. Two levels of embedding fit. A third level (HTML inside a Markdown fence,
with a script inside that HTML) draws the innermost region plain.

## Tokens

`Token` is a uint32: `end<<8 | class`. A token starts where the one before it
ends, so tokens cover the line with no gaps and need no start field. Lines up
to 16 MiB fit. The caller owns the slice. In steady state `Line` does not
allocate.

`Class` is chroma's token type set, named by chroma's short CSS classes
(`k`, `kt`, `s2`, `c1`, `nf`, ...), so the tuios themes and the HTML path
keep working. `Class.CSS()` gives the name.

## Scanners

Hand-written scanners, one per family, driven by per-language data:

- code: C, C++, C#, Go, Rust, Java, Kotlin, Swift, JS, TS, Python, Ruby, Lua,
  Zig, Dart, PHP, Haskell, OCaml, Elixir, SQL and the rest. The spec gives the
  comment markers, string kinds (triple, raw, template, prefixes), number
  syntax, identifier bytes, sigils, and keyword tables per class.
- shell: bash, zsh, fish, PowerShell, batch, Makefile, Dockerfile, with
  heredocs.
- lisp: Clojure and others.
- markup: HTML, XML, Vue, Svelte, templ, JSX regions, with `<script>` and
  `<style>` embedded.
- markdown: block structure, inline marks, fenced code in any glint language.
- config: JSON, YAML, TOML, INI, properties, systemd, nginx, HCL.
- one-offs: CSS/SCSS/Sass, diff, TeX, Go templates.

Keywords sit in one string slab per language. A table hashes the
identifier while the scanner reads it. A two-level perfect hash gives each
keyword its own slot, with about one slot per keyword, so a lookup costs one
displacement read, one probe and one compare. A language builds its table on
first use, in microseconds.

Detection uses a sorted table of extensions and file names, then the shebang
interpreter, then first-line marks (`<?xml`, `<!DOCTYPE`, modelines).

## How it is measured

- Speed: `go test -bench`, `-count=10`, benchstat. ns/line median and MB/s on
  real files of each language, allocs per line. Same files through chroma and
  through crayon's own benchmarks.
- Size: the stripped tuios binary with `just size`, before and after.
- Accuracy: a corpus of Tree-sitter highlight tests (MIT) and Sublime syntax
  tests, fetched by a script and not checked in, plus real files. Each
  assertion maps to one coarse class (keyword, type, function, string,
  number, comment, operator, punctuation, tag, attribute). The score is the
  share of assertions where the class agrees. chroma gets the same score on
  the same corpus.
- Robustness: a fuzz target per scanner. No panic, no endless loop, tokens in
  order and in bounds, every line covered, every token boundary on a UTF-8
  boundary.
