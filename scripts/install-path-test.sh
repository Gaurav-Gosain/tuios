#!/usr/bin/env bash
set -eu
cd "$(dirname "$0")/.."

tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
export HOME="$tmp/home \$5"
mkdir -p "$HOME/.local/bin" "$tmp/old" "$tmp/unpack"
export PATH="$tmp/old:$HOME/.local/bin:$PATH"

for script in install.sh install-web.sh; do
    (
        eval "$(sed -e '/^main$/d' -e 's|/usr/local/bin|$HOME/absent|g' "$script")"
        TMP_DIR="$tmp/unpack"
        printf '#!/bin/sh\necho old-version\n' >"$tmp/old/$BINARY_NAME"
        chmod +x "$tmp/old/$BINARY_NAME"
        printf '#!/bin/sh\necho installed-version\n' >"$TMP_DIR/$BINARY_NAME"
        (
            export PATH="$HOME/.local/bin:$PATH"
            hash "$BINARY_NAME"
            hint=$(hash -r; install_unix)
            echo "$hint"
            [[ $(hash -t "$BINARY_NAME") == "$tmp/old/$BINARY_NAME" ]]
            if [[ $hint == *"  hash -r"* ]]; then hash -r; fi
            [[ $("$BINARY_NAME" --help) == installed-version ]]
            mv "$HOME/.local/bin/$BINARY_NAME" "$TMP_DIR/"
        )
        output=$(install_unix)
        echo "$output"
        [[ $output == *installed-version* && $output != *old-version* ]]
        [[ $output == *"$tmp/old/$BINARY_NAME"* ]]
        printf -v entry '%q' "$HOME/.local/bin"
        [[ $output == *"export PATH=$entry:"* ]]
    )
done
