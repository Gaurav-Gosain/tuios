#!/bin/sh
# Build tuios from this checkout and install it on your PATH as `tuios` and
# `tuios-web`, with `tml-runner` beside them, which `tuios tml edit` puts in
# each app it makes.
#
# tuios and tuios-web are installed together and stamped with the same commit, because they are
# two halves of one thing: tuios-web is a client of the same daemon, and a
# tuios-web left behind by an upgrade is a client running last month's code
# against this month's daemon. The two builds are compared at the handshake and
# the window reports a mismatch, but the better answer is that it does not
# happen.
#
# Usage: scripts/install.sh [pure|ghostty] [options]
#
#   pure      link the pure Go emulator (default). Needs nothing but go.
#   ghostty   link the libghostty-vt emulator. Needs zig; the pinned
#             static library is built on first use and cached in .ghostty-vt/.
#
#   --prefix DIR       install into DIR (default: $TUIOS_PREFIX, else ~/.local/bin)
#   --upgrade-server   upgrade a running daemon live to the new build, without
#                      asking. Every program in its panes keeps running. When it
#                      cannot be upgraded live, it is left running and the
#                      reason is printed. From one of its panes, the upgrade
#                      waits for a Yes in the tuios dialog (experimental)
#   --kill-server      stop a running daemon after installing, without asking
#   --keep-server      leave a running daemon alone, without asking
#   -h, --help         show this text
#
# Both backends install under the same name, so switching is one run of this
# script with the other name. `tuios --version` reports which one is installed.
set -eu

usage() {
    awk 'NR==1 { next } /^#/ { sub(/^#[[:space:]]?/, ""); print; next } { exit }' "$0"
}

die() {
    printf 'install.sh: %s\n' "$*" >&2
    exit 1
}

say() {
    printf '%s\n' "$*"
}

note() {
    printf '\n%s\n' "$*" >&2
}

# Resolved from the script rather than the working directory, so the script
# runs from anywhere.
ROOT=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)
[ -f "$ROOT/go.mod" ] || die "no tuios checkout above $0 (the script builds the tree it lives in)"

backend=pure
prefix=${TUIOS_PREFIX:-$HOME/.local/bin}
daemon_action=ask

while [ $# -gt 0 ]; do
    case $1 in
        ghostty | pure) backend=$1 ;;
        --prefix)
            [ $# -ge 2 ] || die "--prefix needs a directory"
            prefix=$2
            shift
            ;;
        --prefix=*) prefix=${1#--prefix=} ;;
        --upgrade-server) daemon_action=upgrade ;;
        --kill-server) daemon_action=stop ;;
        --keep-server) daemon_action=keep ;;
        -h | --help)
            usage
            exit 0
            ;;
        *) die "unknown argument: $1 (try --help)" ;;
    esac
    shift
done

command -v go >/dev/null || die "go not found. Install Go from https://go.dev/dl and re-run."

# The same sockets the daemon uses; see internal/sockpath/sockpath_unix.go.
# Without XDG_RUNTIME_DIR, /run/user/<uid> counts when it is a real directory
# of this user with mode 0700 (not on macOS). A daemon an older tuios started
# in /tmp/tuios-<uid> is also looked at when the socket is under /run/user.
uid=$(id -u)
run_user=/run/user/$uid
private_dir() {
    [ -d "$1" ] && [ ! -L "$1" ] || return 1
    # ls -ldn prints the mode and the numeric owner: drwx------ N uid ...
    # shellcheck disable=SC2046
    set -- $(ls -ldn "$1" 2>/dev/null)
    # A trailing . is an SELinux label. A + is an ACL, which may let others in.
    case ${1:-} in
        drwx------ | drwx------.) [ "${3:-}" = "$uid" ] ;;
        *) return 1 ;;
    esac
}
legacy=/tmp/tuios-$uid/tuios.sock
if [ -n "${XDG_RUNTIME_DIR:-}" ]; then
    socket=$XDG_RUNTIME_DIR/tuios/tuios.sock
elif [ "$(uname -s)" != Darwin ] && private_dir "$run_user"; then
    socket=$run_user/tuios/tuios.sock
else
    socket=$legacy
fi
other=
if [ "$socket" = "$run_user/tuios/tuios.sock" ] && private_dir "/tmp/tuios-$uid"; then
    other=$legacy
fi

# Prints the pid of a live daemon, or fails. The pid file outlives a crash, so
# the signal probe is what makes the answer true.
daemon_pid() {
    pid_at "$socket" || { [ -n "$other" ] && pid_at "$other"; }
}

pid_at() {
    [ -f "$1.pid" ] || return 1
    _pid=$(cat "$1.pid" 2>/dev/null) || return 1
    [ -n "$_pid" ] || return 1
    kill -0 "$_pid" 2>/dev/null || return 1
    printf '%s\n' "$_pid"
}

buildtags=''
if [ "$backend" = ghostty ]; then
    cache=${GHOSTTY_VT_CACHE:-$ROOT/.ghostty-vt}
    # A cached build needs no zig. ghostty-lib.sh checks the version when it must build.
    [ -f "$cache/native/.commit" ] || command -v "${ZIG:-zig}" >/dev/null || die "zig not found, and the ghostty backend needs it to build libghostty-vt.
Install Zig 0.17.x from https://ziglang.org/download, or build the pure Go
emulator instead with: $0 pure"

    if [ -d "$cache/native" ]; then
        say "==> libghostty-vt"
    else
        say "==> libghostty-vt (first run downloads the libghostty-vt release and takes a few minutes)"
    fi
    "$ROOT/scripts/ghostty-lib.sh" native

    [ -d "$cache/native/pkgconfig" ] || die "no pkgconfig directory at $cache/native/pkgconfig"
    ghostty_root=$ROOT
    ghostty_native=$cache/native
    . "$ROOT/scripts/ghostty-env.sh"
    export CGO_ENABLED=1
    buildtags='-tags=ghostty'
fi

mkdir -p "$prefix" || die "cannot create $prefix"
# Checked up front so a system prefix fails here rather than after the build.
[ -w "$prefix" ] || die "$prefix is not writable. Pick a prefix you own, or re-run under sudo."
dest=$prefix/tuios
webdest=$prefix/tuios-web
rundest=$prefix/tml-runner

# The commit is stamped in rather than left to the stamps the go command
# embeds by itself: in a linked worktree those come back naming the main
# checkout's HEAD, so a build made on a branch would report the wrong commit.
#
# It is stamped into the version string as well, and both binaries get the same
# one. The version is what a client announces to the daemon at the handshake, so
# "dev" on its own says nothing: two builds months apart both announce "dev" and
# a mismatch that matters reads as a match. With the commit in it the daemon and
# the client can tell whether they are the same build, and say so when they are
# not.
ldflags='-s -w -X main.builtBy=install.sh'
buildversion=dev
if rev=$(cd "$ROOT" && git rev-parse HEAD 2>/dev/null); then
    buildversion="dev+$(printf '%s' "$rev" | cut -c1-12)"
    # A tree with uncommitted work is not the commit it sits on, and two builds
    # from it are not each other either. Saying so is what keeps the version
    # honest for the comparison the daemon makes at the handshake.
    if [ -n "$(cd "$ROOT" && git status --porcelain 2>/dev/null)" ]; then
        rev="$rev-dirty"
        buildversion="$buildversion-dirty"
    fi
    ldflags="$ldflags -X main.commit=$rev -X main.date=$(date -u +%Y-%m-%dT%H:%M:%SZ)"
fi
ldflags="$ldflags -X main.version=$buildversion"

# Built next to the destination so each install is one rename on one filesystem:
# writing over the destination in place would fail with ETXTBSY while a daemon
# is running it.
tmp=$prefix/.tuios.install.$$
webtmp=$prefix/.tuios-web.install.$$
runtmp=$prefix/.tml-runner.install.$$
trap 'rm -f "$tmp" "$webtmp" "$runtmp"' EXIT HUP INT TERM

say "==> tuios ($backend backend)"
# Inlining off in the packages scripts/noinline-packages.txt lists, as the
# release builds it.
(cd "$ROOT" && GOOS= GOARCH= go run ./scripts/deferoverlay &&
    GOFLAGS="$(scripts/goflags.sh)" go build -overlay=.dev/overlay/overlay.json ${buildtags:+"$buildtags"} -trimpath \
    -ldflags "$ldflags $(scripts/ldflags.sh)" -o "$tmp" ./cmd/tuios)
chmod 755 "$tmp"

# The binary says which libghostty-vt it linked. Anything but the pinned one
# means the build linked a library from another folder, and is not installed.
if [ "$backend" = ghostty ]; then
    linked=$("$tmp" --version 2>/dev/null | sed -n 's/^Library: //p')
    [ "$linked" = "libghostty-vt $TUIOS_GHOSTTY_VT_PIN" ] || die "the build linked ${linked:-no libghostty-vt}, not the pinned libghostty-vt $TUIOS_GHOSTTY_VT_PIN.
Nothing was installed. The Go build cache holds a build made against another
libghostty-vt folder. Clear it with: go clean -cache, then run this again."
    say "    linked libghostty-vt $TUIOS_GHOSTTY_VT_PIN"
fi

# Built before either is moved into place, so a compile error in one does not
# leave the pair half installed and mismatched, the state this is here to
# prevent.
say "==> tuios-web ($backend backend)"
(cd "$ROOT" && go build ${buildtags:+"$buildtags"} -trimpath \
    -ldflags "$ldflags" -o "$webtmp" ./cmd/tuios-web)
chmod 755 "$webtmp"

say "==> tml-runner"
(cd "$ROOT" && CGO_ENABLED=0 GOFLAGS="$(scripts/goflags.sh)" go build -trimpath \
    -ldflags "$ldflags $(scripts/ldflags.sh)" -o "$runtmp" ./cmd/tml-runner)
chmod 755 "$runtmp"

mv -f "$tmp" "$dest"
mv -f "$webtmp" "$webdest"
mv -f "$runtmp" "$rundest"
trap - EXIT HUP INT TERM

say ""
say "installed $dest"
say "installed $webdest"
say "installed $rundest"
"$dest" --version

case ":$PATH:" in
    *":$prefix:"*)
        found=$(command -v tuios 2>/dev/null || true)
        if [ -n "$found" ] && [ "$found" != "$dest" ]; then
            note "PATH still finds tuios at $found, which shadows what was just installed.
Delete that one, or install over it with:
    $0 $backend --prefix $(dirname "$found")"
        fi
        ;;
    *)
        note "$prefix is not on your PATH, so \`tuios\` will not be found. Add it:
    fish:      fish_add_path $prefix
    bash/zsh:  export PATH=\"$prefix:\$PATH\""
        ;;
esac

# A running daemon keeps serving the binary it started from, so until it is
# moved the new build is only what new clients run. The daemon looked at is the
# default server's, so every command below is run with TUIOS_SERVER empty: a
# TUIOS_SERVER in this shell would aim it at another daemon.
if pid=$(daemon_pid); then
    case $daemon_action in
        keep) daemon_action=no ;;
        ask)
            if [ -t 0 ] && [ -r /dev/tty ]; then
                printf '\nA daemon (pid %s) is still running the previous build.\n  u  upgrade it live: every program in your panes keeps running (experimental)\n  y  stop it: programs end, and layouts and working directories come back\n     with new shells\n  N  leave it running the previous build\nChoice? [u/y/N] ' "$pid" >&2
                read -r answer </dev/tty || answer=n
                case $answer in
                    [uU] | [uU][pP][gG][rR][aA][dD][eE]) daemon_action=upgrade ;;
                    [yY] | [yY][eE][sS]) daemon_action=stop ;;
                    *) daemon_action=no ;;
                esac
            else
                daemon_action=no
            fi
            ;;
    esac

    case $daemon_action in
        stop)
            say "==> stopping the daemon"
            TUIOS_SERVER='' "$dest" kill-server
            ;;
        upgrade)
            say "==> upgrading the daemon live"
            # Never a restart here: nobody asked for one. A daemon that cannot
            # be upgraded live keeps running the previous build, and the
            # command has said why.
            # From one of its panes the daemon asks for a Yes in the tuios
            # dialog first, and a restart would end the pane this runs in.
            if ! TUIOS_SERVER='' "$dest" daemon upgrade --binary "$dest"; then
                if [ -n "${TUIOS_PANE_ID:-}" ]; then
                    note "The new build is installed. The daemon (pid $pid) was not upgraded live,
and still runs the previous build with every program in its panes. The lines
above say why. This runs in one of its panes, so it was not restarted. Run
    tuios daemon upgrade
and answer Yes in the tuios dialog, or run it from a terminal outside tuios."
                else
                    note "The daemon (pid $pid) was not upgraded live, and still runs the previous
build with every program in its panes. The lines above say why. To move it
anyway, run:
    tuios daemon upgrade --or-restart
That restarts it when it cannot be upgraded live, which ends the programs
running in your panes."
                fi
            fi
            ;;
        *)
            note "A daemon (pid $pid) is still running the previous build, and every
attached session goes through it. Run this when you are ready to switch:
    tuios daemon upgrade
That keeps every program in your panes running (experimental). Where it cannot,
it says why, and this restarts the daemon instead:
    tuios kill-server
That ends the programs running in your panes. Each session's layout and
working directories are saved on the way out and come back with new shells
when the daemon starts again."
            ;;
    esac
fi
