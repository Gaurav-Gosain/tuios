# Try tuios on your phone

**Use this early alpha only on a test machine with tuios v0.14.0.**
The app can lose drafts or send an incomplete command.
If another agent uses the same pane, it can receive your reply. Check the recipient in the terminal before you send.
Keep a separate copy of your text. Start with **Only look**.

## Install on Android

Use a 64-bit ARM phone with a camera and Android 8.0 or later.
The Android command-line archive contains the terminal program. The phone app comes in an APK.

**Android notice.** This app comes from outside Google Play.
Android can warn that apps from unknown sources can harm your phone or put your data at risk.
Keep Google Play Protect on. If Android cannot verify the developer, stop.

On your computer, open the [v0.14.0 release](https://github.com/Gaurav-Gosain/tuios/releases/tag/v0.14.0).
Wait until both files appear under **Assets**. Download both files.

- `tuios-mobile-0.14.0-alpha.1.apk`
- `tuios-mobile-0.14.0-alpha.1.apk.sha256`

Open a terminal in the download folder. Run the command for your computer.

| System | Command |
| --- | --- |
| Linux | `sha256sum tuios-mobile-0.14.0-alpha.1.apk` |
| macOS | `shasum -a 256 tuios-mobile-0.14.0-alpha.1.apk` |
| PowerShell | `Get-FileHash .\tuios-mobile-0.14.0-alpha.1.apk -Algorithm SHA256` |

1. Compare all 64 digits with the checksum in the `.sha256` file. Ignore letter case.
   If they differ, delete the APK and stop.
2. Copy the checked APK to your phone. Open it in the file manager.
3. If Android blocks the file manager, tap **Settings**. Turn on **Allow from this source** for that file manager only.
4. Return to the APK. Tap **Install**.
5. Open **Settings > Apps > Special app access > Install unknown apps**.
   Select the file manager. Turn off **Allow from this source**.

[Google shows these settings on a Pixel](https://support.google.com/pixelphone/answer/7391672?hl=en).
Names can differ on other phones.

## Build for iPhone

You need a Mac with Xcode and Go 1.27.5, a free Apple Account and an iPhone with
iOS 17 or later. The build is tested. The installation still needs a device test.

### Set up signing

1. Sign in to Xcode with your Apple Account. Connect and unlock your iPhone.
2. Create a temporary iOS app project. Select your iPhone as the destination.
3. Give the app a unique bundle identifier. Add a **Widget Extension** target.
   Use the same identifier with `.card` at the end for the widget.
4. For both targets, open **Signing & Capabilities**. Select **Automatically manage signing** and your **Personal Team**.
5. Record the team ID from **Development Team**. Build both targets to create the two development profiles.
6. On the phone, open **Settings > Privacy & Security > Developer Mode**.
   Turn it on. Restart the phone. Confirm when prompted.

### Build and install

Download the source archive from the [v0.14.0 release](https://github.com/Gaurav-Gosain/tuios/releases/tag/v0.14.0).
Extract it on your Mac. Edit `cmd/tuios-mobile/mygo.json`.

- Set the top-level `identifier` to the app identifier. Set `version` to `"0.14.0"`.
- In `ios`, add `team` with your team ID and `distribution` with the value `"development"`.
  Keep `extensions`.

Open Terminal on the Mac, in the extracted folder. Do not use SSH: macOS then hides
the profiles from the build. Run each command in order. Stop if a command fails.

```sh
cd cmd/tuios-mobile
export GOWORK=off
go build -o ./mygo github.com/Gaurav-Gosain/mygo/v2/cmd/mygo
bash livecard/widget/build.sh iphoneos
tags=$(sh tailnet/tags.sh)
GOFLAGS="-tags=$tags" ./mygo build -platform ios/arm64 .
```

If MyGo cannot find a profile, check both identifiers and the team in Xcode. Rebuild both targets.

In Device Hub, select your iPhone. Open **Apps**. Click **+**.
Select `cmd/tuios-mobile/dist/ios-arm64/tuios-mobile-0.14.0.ipa`. Click **Open**.

The free profiles expire after seven days. Renew both profiles in Xcode.
Build and install the app again. See [iPhone build notes](../cmd/tuios-mobile/IOS.md).

## Pair your phone

1. Connect both devices to the same trusted network. Check that the test machine accepts SSH connections.
2. Run `tuios pair` in a terminal outside tuios on the test machine.
   Keep the code and link private. The code expires after five minutes by default.
3. Open tuios on the phone. Tap **Scan the code**. Scan the code or tap **Paste** to use the link.
4. Check the machine and device names. Compare all six digits on both screens.
   If anything differs, tap **Cancel**. Press Enter on the machine to refuse the request.
5. For a new device, type `3` for **Only look** on the machine. Press Enter.
6. If the app requests `tuios config apply`, run it outside tuios on the machine.
7. Wait until the app says the machine is connected. Tap **Open Home** if it appears.

## Known limits

- At very large system text sizes, some labels stop growing. Text and controls can fall outside the screen.
  The keyboard can hide warnings. Close it before you continue. Stop if you cannot read the full command.
- A delayed alert can change the conversation. Check the machine, pane and question before you reply.
- If the connection fails, check **Outbox** and the machine before you send anything again.
- When the app is closed, Android needs a UnifiedPush app for alerts. The iPhone gets no new alerts.
  Its lock screen can show old information. The iPhone app lacks web previews and sharing into tuios.

## Remove the app

Run `tuios hosts remove DEVICE` on each test machine. Replace `DEVICE` with the paired device name.
On the phone, open the machine menu. Tap **Forget this machine**, then **Forget**.
Uninstall tuios. On Android, delete the downloaded APK.
