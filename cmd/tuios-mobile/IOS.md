# tuios-mobile on iPhone and iPad

The app is one Go program for Android and iOS. The build for iOS is not
complete yet. This page says what is there, what is missing, and what you need
to put the app on your own iPhone.

## Android and iOS side by side

| Part | Android | iOS | State |
|---|---|---|---|
| Key of the device | file in the app's folder | Keychain, for this app and this device only | done (`devicekey.go`). A key in a file moves to the Keychain |
| Key for push | Android Keystore | Keychain | done by MyGo |
| Notifications | with buttons and a reply field | the same, as notification categories | done in our MyGo fork. Try it on a device |
| Answer from the lock screen | receiver, app stays closed | iOS starts the app in the background and asks for Face ID or the passcode | Swift is ready. Try it on a device |
| Notification while the app is closed | UnifiedPush | only APNs can do this | missing. It needs the paid program and a relay (see [Push](#push)) |
| Link in the background | ends a few seconds after the app leaves the screen | the same: iOS stops the app | the app connects again when it is back |
| Message that is on its way when the app goes to the background | runs on | about 30 seconds with `Power.KeepRunning` | done |
| Camera for the pairing code | CameraX | AVFoundation, by the same MyGo plugin | done by MyGo. The simulator has no camera: paste the link |
| Permission for the local network | none | iOS asks one time | text is in `mygo.json` |
| Back | key or gesture of the system | swipe from the left edge | done by MyGo: it sends the same Back to the app |
| Keyboard and safe areas | MyGo | MyGo | done by MyGo |
| Hardware keyboard, mouse, trackpad | `hwinput` in Kotlin | `hwinput` in Swift | written. Try it on an iPad |
| Fold posture | `fold` in Kotlin | `Context.Reserved` of MyGo 1.0 | after the move to MyGo 1.0 |
| Pictures | system picker | system picker | done. `media` in Swift reads HEIC and removes the metadata |
| Dictate | speech service | microphone key of the iOS keyboard | done: the app has no button of its own on iOS |
| Preview of a web page | in the app | the web view cannot hold a page to one site yet | done: iOS has no Preview |
| Share into tuios | share target | share extension | missing |
| Icon | `icon.png` | `icon.png` on white, and as it is in dark mode | done. The file has 512 pixels, iOS wants 1024 |
| Card of the agents at work | ongoing notification | Live Activity on the Lock Screen and in the Dynamic Island | done (`livecard`). Try it on a device |

## Build and test

An iOS build needs a Mac with Xcode. The workflow `mobile-ios` builds and runs
the app on a macOS runner: push the branch `mobile-ios`. It keeps pictures of
iPhone and iPad.

Before each iOS build, run `livecard/widget/build.sh`. It makes the widget that
draws the Live Activity, for the simulator, or with `iphoneos` for a device.
Without it `mygo build` stops and names `dist/TuiosCard.appex`.

`qa/simapp` drives the app against a tuios daemon with its own folders. It reads
the screen, presses buttons and takes pictures. It connects over SSH and over
`tuios://`, pairs with a link of `tuios pair`, types in a terminal and answers
requests. What belongs to iOS and not to the app, such as the lock button, the
Dynamic Island and the questions of iOS, needs the UI test in `qa/simapp/robot`.
The workflow builds it, and `TUIOS_XCTESTRUN` names it.

A push to `ios/DEVICE/TEST`, as `ios/iPhone/ShowsWork`, runs one test on one
device. A Mac with Xcode runs the same without a window:

```sh
DEVELOPER_DIR=/Applications/Xcode.app/Contents/Developer cmd/tuios-mobile/qa/simapp/run.sh iPhone ShowsWork
```

Without Xcode, `qa/simapp` drives a build that shows no window:

```sh
cd cmd/tuios-mobile
GOWORK=off go build -tags headless -o /tmp/tuios-app .
GOWORK=off TUIOS_APP=/tmp/tuios-app go test ./qa/simapp
```

A Mac with only the command line tools can check the types of the Swift files,
and compile the Go code for iOS, against the Mac Catalyst part of the macOS SDK.
The target is `arm64-apple-ios17.0-macabi`. This finds errors in the code. It
makes no app for an iPhone.

## Put the app on your own iPhone

From Apple's documents, read on 24 December 2026.

| | Free Apple Account | Apple Developer Program |
|---|---|---|
| Price | free | [99 USD each year](https://developer.apple.com/programs/enroll/) |
| Install from Xcode on your device | [yes](https://developer.apple.com/support/compare-memberships/) | [yes](https://developer.apple.com/support/compare-memberships/) |
| How long an installed app runs | [7 days, then build and install again](https://developer.apple.com/support/compare-memberships/) | a TestFlight build: [90 days](https://developer.apple.com/help/app-store-connect/test-a-beta-version/testflight-overview/) |
| Limits | [3 devices, 10 App IDs, 3 apps on each device](https://developer.apple.com/support/compare-memberships/) | TestFlight: [100 internal and 10,000 external testers](https://developer.apple.com/help/app-store-connect/test-a-beta-version/testflight-overview/) |
| TestFlight | [no](https://developer.apple.com/support/compare-memberships/) | [yes](https://developer.apple.com/support/compare-memberships/) |
| Push notifications | [no](https://developer.apple.com/help/account/reference/supported-capabilities-ios/) | [yes](https://developer.apple.com/help/account/reference/supported-capabilities-ios/) |
| Time-sensitive notifications | [no](https://developer.apple.com/help/account/reference/supported-capabilities-ios/) | [yes](https://developer.apple.com/help/account/reference/supported-capabilities-ios/) |
| App groups (for a share extension) | [yes](https://developer.apple.com/help/account/reference/supported-capabilities-ios/) | [yes](https://developer.apple.com/help/account/reference/supported-capabilities-ios/) |
| Live Activity that the app updates | the list of capabilities has [no entry for it](https://developer.apple.com/help/account/reference/supported-capabilities-ios/), so nothing there excludes it. Not tried | yes |
| Live Activity that a server updates | no, it [needs push](https://developer.apple.com/documentation/activitykit/starting-and-updating-live-activities-with-activitykit-push-notifications) | yes |

### With a free account

1. You need a Mac with Xcode. Sign in to Xcode with your Apple Account. Xcode
   shows it as a Personal Team.
2. Turn on [Developer Mode](https://developer.apple.com/documentation/xcode/enabling-developer-mode-on-a-device)
   on the iPhone: Settings, Privacy & Security, Developer Mode.
3. Build and install the app each 7 days.

### With the paid program

1. [Enroll](https://developer.apple.com/programs/enroll/) as an individual. You
   need two-factor authentication and your legal name. Apple shows this name as
   the seller in the App Store.
2. The runner can build, sign and upload the app. It needs a distribution
   certificate, a provisioning profile and an App Store Connect API key as
   secrets of the repository. Your Mac needs no Xcode.
3. Install the app with TestFlight. Developer Mode is
   [not necessary](https://developer.apple.com/documentation/xcode/enabling-developer-mode-on-a-device)
   for TestFlight. A build for external testers
   [can need a review](https://developer.apple.com/help/app-store-connect/test-a-beta-version/testflight-overview/).

An upload must use [Xcode 26 or later](https://developer.apple.com/news/upcoming-requirements/).
The app has its own encryption (SSH and QUIC). MyGo writes
`ITSAppUsesNonExemptEncryption` as false. Answer
[Apple's questions about encryption](https://developer.apple.com/documentation/security/complying-with-encryption-export-regulations)
before the first upload, and correct the value if it is wrong.

### Push

iOS stops the app
[shortly after it leaves the screen](https://developer.apple.com/documentation/uikit/extending-your-app-s-background-execution-time).
From then on, only a push through Apple's server can show a new request. The
daemon cannot send this push itself: the sender needs a key of the developer
account that signs the app. So push on iOS needs the paid program and a small
relay that holds this key. The daemon encrypts each push for the device now, and
that stays: the relay and Apple see only ciphertext, and an extension of the
app decrypts it.

Without push, an iPhone shows notifications only while the app runs.

### Live Activities

- The app starts one [while it is on the screen](https://developer.apple.com/documentation/activitykit/displaying-live-data-with-live-activities).
- It is active for [up to 8 hours](https://developer.apple.com/documentation/activitykit/displaying-live-data-with-live-activities),
  and stays on the Lock Screen for up to 4 more.
- Its data has at most [4 KB](https://developer.apple.com/documentation/activitykit/displaying-live-data-with-live-activities).
- It [cannot use the network](https://developer.apple.com/documentation/activitykit/displaying-live-data-with-live-activities).
  The app updates it while the app runs. After that, only push does.

`keepcard.go` owns the card on iOS, and nothing else starts, changes or ends it. It
ends for two reasons: each agent on it ended its turn and its machine said so, or
the person took the card away or turned it off.

| What happens | On the screen | While the device locks | In the background | After a new start |
|---|---|---|---|---|
| The person looks at an agent at work | the card starts | - | - | the card starts |
| The agent has a new step | the card changes | the card changes | the card changes for about 30 seconds | the card changes |
| The link is lost, or no state is there yet | the card stays, and says "Offline" | stays | stays, and says "As of 9:41" after a minute | tuios takes the card over |
| The machine says that the turn ended | the card ends | the card says so | the card says so, and ends after 2 minutes without a next turn | the card ends |
| The person takes it away, or turns it off | ends | ends | ends | ends |

iOS starts no card for an app that left the screen, so the card starts while the
person looks at the agent. `presence.go` says when the app is on the screen: iOS
makes the app active for less than a second while the device locks or its Lock
Screen wakes, and that is no return.

Go decides what the card says and how it looks (`livecard.Card`): one task, all
agents, or Tilly. The widget only draws. iOS gives a card 160 points, so each look
has versions from roomy to short, and the first that fits is drawn. The card has
Allow only in a version that shows the whole command. The largest text sizes have a
layout of their own.

Allow and Reject are an App Intent (`LiveCardAnswer`). iOS runs it in the app, asks
a locked device for the unlock, and starts the app when it is closed.
`livecard/widget/build.sh` writes the list of intents for the widget and for the
app, in `resources`. Without the one for the app, iOS runs a press inside the
widget, and nothing hears it.

So without push, the card of a closed app shows old data. tuios keeps its link
for about 30 seconds after it leaves the screen, and updates the card in this
time. One minute after the last update, the card shows its time, as "As of 9:41".
On a dimmed Lock Screen iOS rounds a timer, so the card says "Since 9:41" there.
A touch on the card opens the agent. When the lock screen must show nothing, the
app shows no card, because iOS has no card that stays off the Lock Screen.
