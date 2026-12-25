# glint

[![Go Reference](https://pkg.go.dev/badge/tuios.dev/glint.svg)](https://pkg.go.dev/tuios.dev/glint)

`tuios.dev/glint` highlights source code one line at a time. It has no
dependencies outside the Go standard library and uses no regular expressions.

```go
lang := glint.Detect("main.go", firstLine)
var st glint.State
var toks []glint.Token
for _, line := range lines {
	toks = toks[:0]
	st, toks = lang.Line(st, line, toks)
	for start, t := range glint.Spans(toks) {
		fmt.Println(line[start:t.End()], t.Class().CSS())
	}
}
```

## How it works

- `Lang.Line` scans one line from a `State` and returns the `State` for the
  next line. Keep the `State` of each line start to scan again from any line.
  Stop when the new `State` at a line start equals the old one.
- A `Token` is four bytes: the end of the run and its `Class`. The tokens of
  a line cover every byte of the line.
- `Class.CSS` gives the class name that chroma and Pygments use, such as
  `kd` or `s2`. Existing themes work with no change.
- `Lang.Text` scans a whole text into a `Doc`. `Lang.TextParallel` scans
  a large text in chunks on more than one goroutine. It gives the same tokens
  as `Lang.Text`.
- A line in steady state costs no allocation.

## Languages

`glint.Langs` lists the languages. `glint.ByName` finds a language by its
name or by a chroma lexer name. `glint.Detect` finds a language from a file
name and the first line of the file.

The languages are data on a small set of scanners: C-like code, shell,
config files (JSON, YAML, TOML, INI), Markdown, reStructuredText, AsciiDoc,
markup (HTML, XML, Vue) and Go templates. Template tags in markup (Svelte,
Astro, HEEx, ERB, EJS, Jinja, Liquid, Handlebars) use the markup scanner. Embedded code, such as a fenced block in Markdown, a script in
HTML or JSX in TypeScript, uses the scanner of its own language.

## Accuracy

The `bench` module compares glint with chroma on public source files. The
reference is the tree-sitter highlight of each file. Run `bench/fetch.sh` to
get the files, then `go test` in `bench`. See `bench/README.md`.
With `CHROMAREF=1`, a file with no tree-sitter reference uses chroma as the
reference.

## Credits

The design takes ideas from crayon, the highlighter in
[twig pull request 25](https://github.com/sam0uly/twig/pull/25) by sam0uly
(Apache-2.0). glint contains no code from crayon. The ideas are:

- Scan one line at a time from a small state, with no regular expressions.
- Keep each language as data on a shared scanner.
- Score the output against tree-sitter highlights.

[Standalone crayon](https://github.com/sam0uly/crayon) also inspired these changes.

- Find quotes and backslashes eight bytes at a time. Classify each JSON key before emitting its token.
- Filter keywords by the first byte and length together.
- Recognize Python constants with a leading underscore and class names with an initial capital.
- Save the enclosing JSX tag or child text when an expression spans lines.
- Use a byte table to skip plain Markdown text.
- Scan quoted TOML values eight bytes at a time.
- Use the fast token writer for common YAML keys, spaces and values.

## License

MIT
