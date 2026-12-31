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
        download_file() { return 7; }
        if output=$(get_latest_version 2>&1); then exit 1; fi
        [[ $output == *"Check your connection"* ]]
        download_file() { echo '{"tag_name":"v1.2.3","name":"Release"}'; }
        [[ $(get_latest_version) == v1.2.3 ]]
        download_file() { echo '{"message":"unavailable"}'; }
        if output=$(get_latest_version 2>&1); then exit 1; fi
        [[ $output == *"Cannot read"* ]]
    )
done
