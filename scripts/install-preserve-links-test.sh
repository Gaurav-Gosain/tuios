#!/usr/bin/env bash
set -eu
cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
export HOME="$tmp/home with spaces"
mkdir -p "$HOME/.local/bin"
for script in install.sh install-web.sh; do
    (
        eval "$(sed -e '/^main$/d' -e 's|/usr/local/bin|$HOME/prefix/bin|g' "$script")"
        TMP_DIR="$tmp"
        prefix="$HOME/prefix/bin"
        mkdir -p "$prefix"
        echo old > "$tmp/old"
        chmod +x "$tmp/old"
        ln -s "$tmp/old" "$prefix/$BINARY_NAME"
        printf '#!/bin/sh\necho new\n' > "$tmp/$BINARY_NAME"
        PATH="$prefix:$PATH"
        output=$(install_unix)
        [[ -L "$prefix/$BINARY_NAME" && $(cat "$tmp/old") == old ]]
        [[ -x "$HOME/.local/bin/$BINARY_NAME" && $output == *"shell finds $prefix/"* ]]
    )
done
