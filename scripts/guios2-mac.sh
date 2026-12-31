#!/bin/sh
# Build an ad hoc bundle for the local Mac.
set -eu
cd "$(dirname "$0")/.."
export GOMAXPROCS=2
arch=$(go env GOARCH)
version=$(git describe --tags --always --dirty)
short=$(git describe --tags --abbrev=0 --match 'v[0-9]*' | sed -En 's/^v([0-9]+\.[0-9]+\.[0-9]+).*$/\1/p')
count=$(git rev-list --count HEAD)
build="$((count / 10000 + 1)).$((count / 100 % 100)).$((count % 100))"
dest=${1:-out/guios.app}
if [ -e "$dest" ]; then
    echo "The app already exists. Specify a new path for the app." >&2
    exit 1
fi
mkdir -p "$(dirname "$dest")"
tmp=$(mktemp -d "$(dirname "$dest")/.guios.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
app="$tmp/guios.app"
bin="$app/Contents/MacOS"
res="$app/Contents/Resources"
mkdir -p "$bin" "$res"
go build -p 2 -trimpath -ldflags "-s -w -X github.com/Gaurav-Gosain/tuios/internal/guios/client.Version=$version" -o "$bin/guios" ./cmd/guios2
GOOS= GOARCH= go run ./scripts/deferoverlay
CGO_ENABLED=0 GOFLAGS="$(scripts/goflags.sh)" go build -p 2 -overlay=.dev/overlay/overlay.json -trimpath -ldflags "-s -w -X main.version=$version $(scripts/ldflags.sh)" -o "$bin/tuios" ./cmd/tuios

manifest=$(go list -f '{{.Dir}}' github.com/Gaurav-Gosain/mygo/v2/plugins/terminal)/mygo-plugin.json
key="libraries.0.files.darwin-$arch"
url=$(plutil -extract "$key.url" raw "$manifest")
hash=$(plutil -extract "$key.sha256" raw "$manifest")
lib="$res/libghostty-vt.dylib"
curl -fsSL --retry 2 "$url" -o "$lib"
test "$(shasum -a 256 "$lib" | cut -d ' ' -f 1)" = "$hash"
chmod 755 "$lib"

go run -p 2 scripts/guios2-icns.go "$res/guios.icns"
cat >"$app/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>CFBundleName</key><string>guios</string>
    <key>CFBundleDisplayName</key><string>guios</string>
    <key>CFBundleIdentifier</key><string>dev.tuios.guios2</string>
    <key>CFBundleExecutable</key><string>guios</string>
    <key>CFBundleIconFile</key><string>guios.icns</string>
    <key>CFBundlePackageType</key><string>APPL</string>
    <key>CFBundleInfoDictionaryVersion</key><string>6.0</string>
    <key>CFBundleDevelopmentRegion</key><string>en</string>
    <key>CFBundleShortVersionString</key><string>${short:-0.0.0}</string>
    <key>CFBundleVersion</key><string>$build</string>
    <key>LSMinimumSystemVersion</key><string>13.0</string>
    <key>NSPrincipalClass</key><string>NSApplication</string>
    <key>NSHighResolutionCapable</key><true/>
    <key>NSSupportsAutomaticGraphicsSwitching</key><true/>
    <key>NSCameraUsageDescription</key><string>A program in guios requests the camera to capture video.</string>
    <key>NSMicrophoneUsageDescription</key><string>A program in guios requests the microphone to record audio.</string>
    <key>NSAppleEventsUsageDescription</key><string>A program in guios requests control of another app to run a command.</string>
    <key>NSLocalNetworkUsageDescription</key><string>guios connects to machines and development servers on your local network.</string>
</dict>
</plist>
PLIST
plutil -lint "$app/Contents/Info.plist"
for target in "$lib" "$bin/tuios" "$app"; do
    codesign --force --sign - --timestamp=none "$target"
done
codesign --verify --deep --strict "$app"
mv "$app" "$dest"
