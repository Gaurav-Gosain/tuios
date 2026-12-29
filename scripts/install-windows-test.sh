#!/usr/bin/env bash
set -eu
cd "$(dirname "$0")/.."

for script in install.sh install-web.sh; do
    (
        source <(sed '/^main$/d' "$script")
        detect_os() { echo Windows; }
        detect_arch() { echo x86_64; }
        get_latest_version() { echo v0.14.0; }
        download_file() { :; }
        verify_checksum() { :; }
        tar() { :; }
        install_windows() { WIN_DIR="D:\\Reader's Desk\\\$5 Local\\Programs\\tuios"; }
        output=$(main)
        echo "$output"
        exe="& 'D:\\Reader''s Desk\\\$5 Local\\Programs\\tuios\\$BINARY_NAME.exe'"
        [[ $output == *PowerShell*"$exe"*"$exe --help"* ]]
    )
done
