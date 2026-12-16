#!/usr/bin/env bash
# tsref.sh: write _corpus/real/LANG/FILE.ref for each corpus file: the
# tree-sitter highlight capture of each run of bytes, from Neovim's parsers
# and queries (nvim-treesitter). The accuracy check scores against it.
set -euo pipefail
cd "$(dirname "$0")"
list=$(mktemp)
trap 'rm -f "$list"' EXIT
for d in _corpus/real/*/; do
	lang=$(basename "$d")
	for f in "$d"*; do
		case $f in *.ref) continue ;; esac
		[ -f "$f.ref" ] && [ "$f.ref" -nt "$f" ] && continue
		printf '%s\t%s\t%s\n' "$lang" "$PWD/$f" "$PWD/$f.ref" >>"$list"
	done
done
rtp=${NVIM_TS_RTP:-$HOME/.local/share/nvim/site,$HOME/.local/share/nvim/lazy/nvim-treesitter/runtime}
nvim --headless --clean --cmd "set rtp^=$rtp" -l tsref.lua "$list"
