#!/usr/bin/env bash
set -eu
cd "$(dirname "$0")/.."
source <(sed -n '/^detect_os() {/,/^}/p; /^detect_arch() {/,/^}/p' install-web.sh)
uname() {
    case "$1" in
        -s) echo "$system" ;;
        -m) echo "$machine" ;;
    esac
}
failures=0
for pair in Linux:Linux Darwin:Darwin MINGW64_NT:Windows FreeBSD:Freebsd OpenBSD:Openbsd; do
    system=${pair%:*}
    case "$system" in
        Linux) cpus='x86_64:x86_64 aarch64:arm64 i686:i386 armv6l:armv6 armv7l:armv7 armv8l:armv7' ;;
        Darwin) cpus='arm64:arm64 x86_64:x86_64' ;;
        MINGW64_NT) cpus='x86_64:x86_64 i686:i386' ;;
        *) cpus='amd64:x86_64 arm64:arm64 i386:i386' ;;
    esac
    for cpu in $cpus; do
        machine=${cpu%:*}
        name="tuios-web_0.14.0_$(detect_os)_$(detect_arch).tar.gz"
        result=PASS
        if [[ $name != "tuios-web_0.14.0_${pair#*:}_${cpu#*:}.tar.gz" ]]; then
            result=FAIL
            failures=$((failures + 1))
        fi
        echo "$result $system $machine $name"
    done
done

(
    source <(sed '/^main$/d' install-web.sh)
    detect_os() { echo Linux; }
    detect_arch() { echo x86_64; }
    launched_from_windows() { return 1; }
    get_latest_version() { echo v0.14.0; }
    download_file() { :; }
    verify_checksum() { :; }
    tar() { :; }
    install_unix() { :; }
    output=$(main)
    echo "$output"
    [[ $output == *"tuios-web --random-password"* ]]
)
exit "$failures"
