#!/bin/sh
# Builds the guios app for one platform with MyGo's CLI, with a tuios of the
# same commit inside it for the daemon.
#
#   scripts/guios-app.sh [GOOS/GOARCH] [mygo build flags...]
#
# The default platform is this machine's. The app lands in
# cmd/guios/build/<os>-<arch>/: guios.app on macOS (signed ad hoc unless
# mygo.json names an identity), the executable and its packages on Linux.
# Signing and the disk image need macOS.
set -e
ROOT=$(cd "$(dirname "$0")/.." && pwd)
PLATFORM=${1:-$(go env GOOS)/$(go env GOARCH)}
[ $# -gt 0 ] && shift
OS=${PLATFORM%/*}
ARCH=${PLATFORM#*/}
VERSION=$(git -C "$ROOT" describe --tags --always --dirty 2>/dev/null || echo dev)
RES="$ROOT/cmd/guios/resources/$OS-$ARCH"
mkdir -p "$RES"
EXE=tuios
[ "$OS" = windows ] && EXE=tuios.exe
echo "building tuios $VERSION for $PLATFORM"
(cd "$ROOT" && GOOS= GOARCH= go run ./scripts/deferoverlay &&
    CGO_ENABLED=0 GOOS=$OS GOARCH=$ARCH GOFLAGS="$(scripts/goflags.sh)" go build -overlay=.dev/overlay/overlay.json -trimpath \
	-ldflags "-s -w -X main.version=$VERSION $(GOOS=$OS GOARCH=$ARCH scripts/ldflags.sh)" -o "$RES/$EXE" ./cmd/tuios)
# The terminals' font, JetBrains Mono in Nerd Fonts' Mono build (one cell an
# icon). The files are not in git: fetch them once. Without them guios draws
# with the system's monospaced font.
FONTS="$ROOT/cmd/guios/resources/fonts"
NERD=v3.4.0
if ! ls "$FONTS"/JetBrainsMonoNerdFontMono-Regular.ttf >/dev/null 2>&1; then
	echo "fetching JetBrainsMono Nerd Font Mono $NERD"
	TMP=$(mktemp -d)
	curl -fsSL -o "$TMP/f.zip" "https://github.com/ryanoasis/nerd-fonts/releases/download/$NERD/JetBrainsMono.zip"
	unzip -q -o "$TMP/f.zip" 'JetBrainsMonoNerdFontMono-Regular.ttf' 'JetBrainsMonoNerdFontMono-Bold.ttf' \
		'JetBrainsMonoNerdFontMono-Italic.ttf' 'JetBrainsMonoNerdFontMono-BoldItalic.ttf' -d "$FONTS"
	rm -rf "$TMP"
fi
MYGO=$(cd "$ROOT" && go list -m -f '{{.Version}}' github.com/Gaurav-Gosain/mygo)
echo "building guios with mygo $MYGO"
cd "$ROOT/cmd/guios"
go run "github.com/Gaurav-Gosain/mygo/cmd/mygo@$MYGO" build -platform "$PLATFORM" "$@"
