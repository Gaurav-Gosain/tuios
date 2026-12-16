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
