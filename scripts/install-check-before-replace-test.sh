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
        OS=Darwin
        installed="$HOME/.local/bin/$BINARY_NAME"
        echo old > "$installed"
        printf '#!/bin/sh\nexit 1\n' > "$tmp/$BINARY_NAME"
        xattr() { return 1; }
        if output=$(install_unix); then exit 1; fi
        [[ $output == *"cannot start"* && $(cat "$installed") == old ]]
        xattr() { return 0; }
        if output=$(install_unix); then exit 1; fi
        [[ $output == *quarantine* && $(cat "$installed") == old ]]
    )
done
