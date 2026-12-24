#!/usr/bin/env bash
# emulator.sh phone|tablet: makes a new Android emulator, starts it without a
# window and waits until it is ready. For a Linux runner with KVM and the
# Android SDK in ANDROID_HOME. The tablet lies on its long side, 1280 by 853 dp, and is dark. The
# phone is light. The tablet has no camera: the emulator ended with it. QA_GPU
# is the way to draw, and QA_CHANNEL=3 takes the newest emulator.
set -euo pipefail

kind=${1:?give phone or tablet}
api=${QA_API:-36} gpu=${QA_GPU:-swangle} channel=${QA_CHANNEL:-0}
case $kind in
phone) camera=emulated width=1080 height=2340 density=420 profile=pixel_7 night=no ;;
tablet) camera=none width=1920 height=1280 density=240 profile=pixel_tablet night=yes ;;
*) echo "phone or tablet, not $kind" >&2; exit 2 ;;
esac

sdk=${ANDROID_HOME:?}
tools=$sdk/cmdline-tools/latest/bin
image="system-images;android-$api;google_apis;x86_64"
export ANDROID_AVD_HOME=${ANDROID_AVD_HOME:-$HOME/.android/avd}
mkdir -p "$ANDROID_AVD_HOME"
PATH=$sdk/platform-tools:$PATH

if [ -e /dev/kvm ] && [ ! -w /dev/kvm ]; then
	echo 'KERNEL=="kvm", GROUP="kvm", MODE="0666", OPTIONS+="static_node=kvm"' | sudo tee /etc/udev/rules.d/99-kvm4all.rules
	sudo udevadm control --reload-rules
	sudo udevadm trigger --name-match=kvm
	sudo udevadm settle
fi
[ -w /dev/kvm ] || { echo "this machine has no KVM" >&2; exit 1; }

(yes || true) | "$tools/sdkmanager" --licenses >/dev/null
for try in 1 2 3; do
	"$tools/sdkmanager" --channel="$channel" emulator platform-tools "$image" >/dev/null && break
	[ "$try" = 3 ] && exit 1
	sleep 10
done

echo no | "$tools/avdmanager" create avd --force -n walk -k "$image" -d "$profile"
config=$ANDROID_AVD_HOME/walk.avd/config.ini
grep -vE '^(hw\.lcd\.|hw\.keyboard|hw\.ramSize|hw\.cpu\.ncore|hw\.initialOrientation|skin\.|showDeviceFrame|disk\.dataPartition)' "$config" >"$config.new"
cat >>"$config.new" <<EOF
hw.lcd.width=$width
hw.lcd.height=$height
hw.lcd.density=$density
hw.keyboard=no
hw.ramSize=4096
hw.cpu.ncore=4
disk.dataPartition.size=6G
skin.name=${width}x$height
skin.path=${width}x$height
showDeviceFrame=no
EOF
mv "$config.new" "$config"

log=${RUNNER_TEMP:-/tmp}/emulator.log
nohup sh -c '"$@"; echo "the emulator ended with status $?"; sudo -n dmesg | tail -20' sh \
	"$sdk/emulator/emulator" -avd walk -no-window -no-audio -no-boot-anim -no-snapshot -no-metrics \
	-gpu "$gpu" -camera-back "$camera" -camera-front none >"$log" 2>&1 &
pid=$!
nohup sh -c 'while kill -0 "$1" 2>/dev/null; do echo "$(date -u +%T) $(free -m | awk "/Mem/ { print \$7 }") MB free, load $(cut -d" " -f1 /proc/loadavg)"; sleep 10; done' sh $pid >>"${log%.log}-host.log" 2>&1 &

end=$((SECONDS + 420))
until [ "$(adb shell getprop sys.boot_completed 2>/dev/null | tr -d '\r')" = 1 ]; do
	if [ $SECONDS -gt $end ] || ! kill -0 $pid 2>/dev/null; then
		echo "the emulator does not start" >&2
		tail -50 "$log" >&2
		exit 1
	fi
	sleep 2
done
until adb shell pm path android >/dev/null 2>&1; do sleep 1; done
adb shell locksettings set-disabled true || true
adb shell svc power stayon true
adb shell settings put system screen_off_timeout 1800000
adb shell settings put secure immersive_mode_confirmations confirmed
adb shell settings put global hide_error_dialogs 0
adb shell cmd uimode night $night
adb shell input keyevent KEYCODE_WAKEUP
adb shell wm dismiss-keyguard || true
quiet=$((SECONDS + 90))
until adb shell cat /proc/loadavg | awk '{ exit !($1 < 3) }' || [ $SECONDS -gt $quiet ]; do sleep 3; done
echo "$kind: Android $(adb shell getprop ro.build.version.release | tr -d '\r'), $(adb shell wm size | tr -d '\r'), $(adb shell wm density | tr -d '\r'), ready after $SECONDS s"
