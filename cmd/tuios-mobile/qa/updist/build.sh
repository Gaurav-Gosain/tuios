#!/usr/bin/env bash
# build.sh OUT.apk: the QA push distributor, from Java with the SDK's own
# tools (javac, d8, aapt2, zipalign, apksigner), without Gradle. It signs
# with the debug key of ~/.android.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
sdk=${ANDROID_HOME:-$HOME/.cache/android-sdk}
bt=$(find "$sdk/build-tools" -mindepth 1 -maxdepth 1 -type d | sort -V | tail -1)
jar=$(find "$sdk/platforms" -mindepth 1 -maxdepth 1 -type d -name 'android-*' | sort -V | tail -1)/android.jar
out=$1
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/classes"
find "$here/src" -name '*.java' -print0 | xargs -0 javac -source 11 -target 11 -nowarn -d "$tmp/classes" -classpath "$jar"
find "$tmp/classes" -name '*.class' -print0 | xargs -0 "$bt/d8" --min-api 29 --lib "$jar" --output "$tmp"
"$bt/aapt2" link -o "$tmp/base.apk" --manifest "$here/AndroidManifest.xml" -I "$jar"
(cd "$tmp" && zip -q base.apk classes.dex)
"$bt/zipalign" -f 4 "$tmp/base.apk" "$tmp/aligned.apk"
"$bt/apksigner" sign --ks "$HOME/.android/debug.keystore" --ks-pass pass:android --key-pass pass:android --out "$out" "$tmp/aligned.apk"
