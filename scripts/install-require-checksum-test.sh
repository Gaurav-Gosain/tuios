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
        VERSION=v1
        download_file() { echo "abc  archive" > "$2"; }
        sha256_of() { return 1; }
        if output=$(verify_checksum archive archive); then exit 1; fi
        [[ $output == *"Cannot verify"* ]]
    )
done
