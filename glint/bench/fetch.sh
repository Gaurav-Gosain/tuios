#!/usr/bin/env bash
# fetch.sh: get what the checks in this folder read. It clones twig (the
# crayon highlighter, for the speed and accuracy comparison) at a pinned
# commit, downloads the public corpus that corpus.txt lists into
# corpus/real/LANG/, and writes a tree-sitter reference beside each file.
# Nothing it fetches is checked in.
set -euo pipefail
cd "$(dirname "$0")"

twig_rev=3ad8617b6b7977a17bc77b596bfcb29a856fbd0c
if [ ! -d twig/.git ]; then
	mkdir -p twig
	git -C twig init -q
	git -C twig remote add origin https://github.com/sam0uly/twig
	git -C twig fetch -q --depth 1 origin "$twig_rev"
	git -C twig checkout -q FETCH_HEAD
fi

n=0
while read -r lang url; do
	[ -n "$lang" ] || continue
	n=$((n + 1))
	out=corpus/real/$lang/$n-$(basename "$url")
	[ -f "$out" ] && continue
	mkdir -p "corpus/real/$lang"
	curl -fsSL "$url" -o "$out"
done <corpus.txt

./tsref.sh
