#!/usr/bin/env bash
# fetch.sh: get what the checks in this folder read. It clones twig (the
# crayon highlighter, for the speed and accuracy comparison) at a pinned
# commit into _twig, downloads the public corpus that corpus.txt lists into
# _corpus/real/LANG/, and writes a tree-sitter reference beside each file.
# Nothing it fetches is checked in.
set -euo pipefail
cd "$(dirname "$0")"

twig_rev=3ad8617b6b7977a17bc77b596bfcb29a856fbd0c
if [ ! -d _twig/.git ]; then
	mkdir -p _twig
	git -C _twig init -q
	git -C _twig remote add origin https://github.com/sam0uly/twig
	git -C _twig fetch -q --depth 1 origin "$twig_rev"
	git -C _twig checkout -q FETCH_HEAD
fi

n=0
while read -r lang url; do
	[ -n "$lang" ] || continue
	n=$((n + 1))
	out=_corpus/real/$lang/$n-$(basename "$url")
	[ -f "$out" ] && continue
	mkdir -p "_corpus/real/$lang"
	curl -fsSL "$url" -o "$out"
done <corpus.txt

./tsref.sh
