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
        detect_os() { echo Darwin; }
        detect_arch() { echo x86_64; }
        sysctl() { echo "$translated"; }
        get_latest_version() { echo v1; }
        download_file() { echo "$1"; return 1; }
        translated=1
        if output=$(main); then exit 1; fi
        [[ $output == *Darwin_arm64.tar.gz* ]]
        translated=0
        if output=$(main); then exit 1; fi
        [[ $output == *Darwin_x86_64.tar.gz* ]]
    )
done
