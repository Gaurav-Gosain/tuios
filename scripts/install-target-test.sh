#!/usr/bin/env bash
set -eu
cd "$(dirname "$0")/.."

probe() (
    source <(sed '/^main$/d' "$script")
    uname() {
        case "$1" in
            -s) echo "$system" ;;
            -m) echo "$machine" ;;
            -o) echo "$platform" ;;
        esac
    }
    launched_from_windows() { return 1; }
    get_latest_version() { echo v0.14.0; }
    download_file() { echo "Requested ${1##*/}"; return 1; }
    main
)

failures=0
for script in install.sh install-web.sh; do
    for target in MINGW64_NT:arm64:Windows Darwin:i386:Darwin FreeBSD:armv7l:FreeBSD OpenBSD:armv6l:OpenBSD Linux:aarch64:Android; do
        IFS=: read -r system machine platform <<<"$target"
        output=$(probe) && exit 1
        if [[ $script == install.sh && $platform == Android ]]; then
            [[ $output == *"Requested tuios_0.14.0_Android_arm64.tar.gz"* ]] && continue
        elif [[ $output == *"No build"* && $output != *"Requested "* ]]; then
            continue
        fi
        printf 'FAIL %s %s\n%s\n' "$script" "$target" "$output"
        failures=$((failures + 1))
    done
done
exit "$failures"
