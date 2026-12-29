#!/usr/bin/env bash
set -eu
cd "$(dirname "$0")/.."

for script in install.sh install-web.sh; do
    (
        source <(sed '/^main$/d' "$script")
        detect_os() { echo Darwin; }
        detect_arch() { echo arm64; }
        get_latest_version() { echo v0.14.0; }
        mktemp() { echo "tmp folder/archive"; }
        download_file() { return 1; }
        rm() { printf 'cleanup %s <%s>\n' "$#" "$3"; }
        output=$(main) && exit 1
        echo "$output"
        [[ $output == *"cleanup 3 <tmp folder/archive>" ]]
    )
done
