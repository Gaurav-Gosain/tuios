#!/usr/bin/env bash
# build.sh [iphonesimulator|iphoneos]: builds the widget that draws the Live
# Activity, as dist/TuiosCard.appex, where mygo.json names it, and for the widget
# and the app the list of their App Intents, which iOS reads before it runs a press
# on the card. It needs Xcode.
# Run it before mygo build -platform ios or ios/simulator. APP_ID is the identifier
# of an app that is not the one of mygo.json.
set -euo pipefail
cd "$(dirname "$0")/../.."
sdk=${1:-iphonesimulator}
case $sdk in
iphonesimulator) target=$(uname -m)-apple-ios17.0-simulator platform=iPhoneSimulator ;;
iphoneos) target=arm64-apple-ios17.0 platform=iPhoneOS ;;
*)
	echo "build.sh: no SDK $sdk" >&2
	exit 2
	;;
esac
out=dist/TuiosCard.appex
version=$(plutil -extract version raw mygo.json)
rm -rf "$out"
work=$PWD/dist/intents
mkdir -p "$out" "$work"
echo '["AppIntent"]' >"$work/protocols.json"

# intents MODULE FOLDER: writes Metadata.appintents, with the answer to an agent as
# MODULE has it, into the folder.
intents() {
	local module=$1 folder=$2 source=$PWD/livecard/ios/LiveCardAnswer.swift tools
	tools=$(dirname "$(dirname "$(dirname "$(xcrun -f swiftc)")")")
	echo "$source" >"$work/$module.sources"
	echo "$work/$module.swiftconstvalues" >"$work/$module.values"
	xcrun --sdk "$sdk" swiftc -parse-as-library -module-name "$module" -target "$target" -wmo -c -o "$work/$module.o" \
		-Xfrontend -const-gather-protocols-file -Xfrontend "$work/protocols.json" \
		-emit-const-values-path "$work/$module.swiftconstvalues" "$source"
	xcrun --sdk "$sdk" appintentsmetadataprocessor --output "$folder" --module-name "$module" --toolchain-dir "$tools" \
		--sdk-root "$(xcrun --sdk "$sdk" --show-sdk-path)" --platform-family iOS --deployment-target 17.0 --target-triple "$target" \
		--xcode-version "$(xcodebuild -version | awk '/Build version/ { print $3 }')" \
		--source-file-list "$work/$module.sources" --swift-const-vals-list "$work/$module.values" --force >"$work/$module.log" 2>&1 || {
		cat "$work/$module.log" >&2
		return 1
	}
	test -f "$folder/Metadata.appintents/extract.actionsdata"
}
intents TuiosCard "$out"
mkdir -p resources
intents MyGoHost resources

xcrun --sdk "$sdk" swiftc -O -parse-as-library -application-extension -module-name TuiosCard -target "$target" \
	-framework ActivityKit -framework AppIntents -framework SwiftUI -framework WidgetKit \
	-Xlinker -e -Xlinker _NSExtensionMain -Xlinker -dead_strip \
	-o "$out/TuiosCard" livecard/ios/LiveCard.swift livecard/ios/LiveCardAnswer.swift livecard/widget/*.swift
cp livecard/widget/tilly@3x.png "$out/tilly.png"
cat >"$out/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleDevelopmentRegion</key><string>en</string>
	<key>CFBundleDisplayName</key><string>tuios</string>
	<key>CFBundleExecutable</key><string>TuiosCard</string>
	<key>CFBundleIdentifier</key><string>${APP_ID:-$(plutil -extract identifier raw mygo.json)}.card</string>
	<key>CFBundleInfoDictionaryVersion</key><string>6.0</string>
	<key>CFBundleName</key><string>TuiosCard</string>
	<key>CFBundlePackageType</key><string>XPC!</string>
	<key>CFBundleShortVersionString</key><string>$version</string>
	<key>CFBundleSupportedPlatforms</key><array><string>$platform</string></array>
	<key>CFBundleVersion</key><string>$version</string>
	<key>MinimumOSVersion</key><string>17.0</string>
	<key>NSExtension</key>
	<dict><key>NSExtensionPointIdentifier</key><string>com.apple.widgetkit-extension</string></dict>
	<key>UIDeviceFamily</key><array><integer>1</integer><integer>2</integer></array>
</dict>
</plist>
EOF
plutil -lint -s "$out/Info.plist"
