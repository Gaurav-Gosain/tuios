# glint checks

This folder compares glint with chroma and crayon. It is a module of its
own, so the comparison libraries never reach glint's own dependencies.

Fetch the inputs first. The script clones twig at a pinned commit and
downloads a public corpus. It then writes a tree-sitter reference for each
file. The reference needs Neovim with nvim-treesitter and its parsers.

```sh
./fetch.sh
```

Then run the checks:

```sh
go test -tags crayon -run TestAccuracy -v .          # agreement with tree-sitter, per language
go test -tags crayon -run '^$' -bench Engines .      # speed per line: glint, chroma and crayon
LATENCY=1 go test -tags crayon -run TestLatency -v . # first frame and growing block costs
```

Without the crayon tag, the checks run without twig and leave out the crayon column.

Set `LANGS` to a space-separated list to check fewer languages. Set
`CORPUS` to read another corpus folder with the same layout. Set
`CHROMAREF=1` to score a file that has no tree-sitter reference against
chroma.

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
