#!/usr/bin/env bash
# Download the corpus and write the tree-sitter references.
set -euo pipefail
cd "$(dirname "$0")"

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
