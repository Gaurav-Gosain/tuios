# tuios-mobile

The tuios app for phones, foldables and tablets, on Android first. It is
built with [MyGo](https://github.com/Gaurav-Gosain/mygo), from design v2.

> **Experimental.** The app is new and has no release yet. Build it from
> source as shown below.

It shows what your agents need from you and lets you answer:

- **Inbox**: a search by agent, session, machine, harness and question,
  and a machine pill. An approval is a card with Allow once and Reject. A
  long command opens in a sheet that scrolls above its buttons. The sheet
  also has Always allow and Reject and say why. Then come the messages that
  are not sent, what else waits, what works and what failed. A long press on a row snoozes or dismisses it, with Undo,
  and a snoozed row waits in its own section until it wakes.
- **Agents**: every agent of every machine, by state: needs you, working,
  done and quiet, with its task, session, machine and last change. A tap
  opens the conversation: prose, code, collapsed tool calls and edits. It
  loads older messages as you scroll up, follows new ones, and reads what
  it missed after a reconnect. Terminal is one tap away, and the way back
  keeps the place and the draft. On a large screen the list and the
  conversation are side by side. The machine must allow the device to read
  conversations (see [Read conversations](#read-conversations)).
- **Sessions** and their panes, **machines**
  and **settings**. The Sessions tab starts a session; a session's menu
  opens a new pane, renames the session and ends it; a pane's menu
  renames and closes the pane. A sheet asks before a pane closes or a
  session ends. In an agent's Messages, Send queues the message as
  the agent's next prompt, or answers its open text prompt. The messages
  that wait show above the composer with Send now and Cancel.
- **Preview**: the web servers that run in panes, first the ones of the
  session. A tap opens the page in the app, and a comment on a part of the
  page goes to the agent (see [Preview a page](#preview-a-page)).
- **Panes**: one pane at a time on a compact screen. On a large screen the
  session's layout tree is drawn as tiles, the panes that wait first, with
  chips for the panes that do not fit. A key bar shows only when no
  hardware keyboard is there. The pane menu finds text in the pane and
  its scrollback, copies the selection and pastes. Gestures run action ids
  (`internal/appui/gestures.go`). A mouse and a trackpad work.
- **Foldables**: the app reads the fold posture and keeps content off the
  hinge (`fold`, FF1), and reads hardware keyboards and pointers
  (`hwinput`, FF2). Half open as a book, the list is on one side of the
  hinge and the pane on the other. Half open on a table, the pane is above
  the hinge, and its keys and reply box are below it, above the on-screen
  keyboard. A fold, an unfold or a turn of the screen keeps the focused
  pane, the line of its history in view, and the draft reply.
- **Lost links**: the app stays readable and says that it is not
  connected. A message that you send then waits on the phone, also when
  the app starts again, and goes one time when the link is back. The app
  asks before it sends a message again if it cannot tell that the first
  one arrived. An answer goes only to the question that it was for.
- **Notifications** for each request while the app is not in front: approvals,
  plans and questions. A finished turn that you asked for and problems have
  their own switches, which are off. Mail and notices never notify. When you
  turn a switch on, a request that is open already sends nothing. Hold an agent,
  or use the button of its notification, to mute it on this device. A tap opens that request. A short approval that
  matches no risk rule has Allow once, Reject and Reject with reason. A
  risky or long one has no Allow once. A question has its answers when the
  machine can take them. The notification goes when another device answers.
  The app asks for the permission once: after the first machine is added, or when the person
  turns notifications on.

The app links the client side of tuios only. It reaches the daemon with
tuios:// (TRP) when the machine runs `tuios server --listen`, and
otherwise over SSH with `tuios stdio-proxy`, through the desktop link
layer (`internal/federation` by way of `internal/dial`).

## Pictures and speech on Android

Open an agent’s conversation. Tap **Add pictures** to choose up to eight pictures.
Tap the cross beside a preview to remove that picture.
The app saves the pictures with the draft. It reduces large pictures and removes location metadata.
Tap **Send** to queue the caption and the pictures in preview order.
A picture message waits for the agent to finish any open question.

The machine must support the picture check in `queue-prompt`.
The link needs `write` and `files` access. The agent must accept pictures.
If the check fails, the draft stays on the device. Tap **Retry** after you correct the problem.

### Dictate a message

In an Android build with [TinyASR](../../voice/README.md), open a conversation.
Tap the microphone beside the reply box.
Tap **Allow microphone access**.
If Android blocks access, tap **Open Settings**.
Select **Permissions** and allow microphone access.

Tap **Download 35.4 MB**.
The speech files need 41 MB of free space.
Tap **Cancel download** to stop the download.
When the files are ready, tap **Done**.

Tap the microphone and wait for **Listening**.
Speak and tap **Finish** to add the words to your draft.
You can also hold the microphone and release it to finish.
Slide away while you hold it to cancel.

Colored words can change.
Tap **Restore** to undo a correction.
Tap **Done** to edit the draft.
Tap **Send** when the message is ready.
Speech stays on this device. TUIOS saves the draft without the audio.

In **Settings**, open **Dictation** to select English, Russian or Ukrainian.
Shell is the default display. You can select Trace or Tilly.
Turn on **Spoken line breaks** to say “new line” in English.
Turn on **Show the read aloud button** to listen to an answer.
Tap **Play** below the answer. Tap **Stop** to stop reading.

Builds without TinyASR use the device speech service.
That service can send audio to its servers.

## Pane size

The phone keeps the pane size and follows the cursor. Drag sideways to read other columns.
Pinch to change the text size.
Drag one or two fingers to scroll a pane or the program in it.
Swipe left or right to go to the next pane, and with two fingers to go to the next session.
Hold a word, then drag, to select text.
Drag a request in the Inbox to the right to allow it, or to the left to reject it.
Lift the finger when the row says "Release". Drag the row back to cancel.

To resize the pane, open the pane menu and select **Resize pane to fit this device**.
This can change the pane size on a desktop that uses `window_size latest`.
Select **Stop resizing the pane** to release the size request.

## Pair

On the machine, run `tuios pair` and scan the code. The app shows the name
of the machine and a code of six digits. Check that the machine shows the
same digits, then accept the device there. The phone sends its key and
keeps the machine's host key.

If you cannot scan, copy the link that `tuios pair` shows and paste it on
the same screen. If the pairing fails, the screen says why and what to do
next. The camera does not scan again until you tap **Scan again**. A
machine that you pair again keeps its place in the list.

Or choose **Type an address** and give `USER@HOST:PORT` for SSH, or
`tuios://HOST:PORT?pin=PIN` for TRP. Run `tuios server pin` on the machine
to see the pin. Copy the line that the app shows to
`~/.ssh/authorized_keys` on the machine. The app saves the machine after
it connects.

## Read conversations

A paired device can list agents and send mail. It cannot read
conversations until you allow it. On the machine, run
`tuios config edit` and add `transcripts` to the list of the device:

```toml
[hosts.phone]
allow = ["list", "mail", "transcripts"]
```

Save the file. Then run `tuios config apply`. `respond` includes
`transcripts`. Without it, the app shows this setting in place of the
conversation.

## Preview a page

Open the menu of a session, a pane or a conversation. Tap **Preview**.
The list shows the web servers that run in panes on that machine.
Tap a server to open its page.

The machine must allow the device to open pages. If it does not, tap **Ask**.
tuios shows a question on the machine. Choose **Yes** there, and the page opens.
You can also add the right in `tuios config edit`:

```toml
[hosts.phone]
allow = ["list", "mail", "transcripts", "write", "preview"]
```

Save the file. Then run `tuios config apply`.

`preview` opens only web servers that run in panes. It does not give the
device a shell. `open` includes `preview`.

To comment, tap **Comment**, then tap the part of the page that you mean.
Write or dictate the text, and tap **Send**. The agent of the session gets your
text, the part of the page, its address and the size of the screen. This needs
`write`.

A page loads nothing from other sites until you allow it. The app names one site
at a time, such as fonts.example.com. Tap **Allow** to load from that site. The
page can then also send data to it. The app asks again when you open the page
again. The buttons take a tap after they show for a moment, so that a page
cannot catch your tap.

When a page asks for a file, tap **Choose a file** and select it. The page gets
only the files that you select.

Limits:

- An allowed site must be on the internet and use https. An address of your
  network does not open.
- A server that uses https does not open.
- A page has no WebRTC.
- Android System WebView must be version 152 or later. If it is older, the app
  tells you to update it.
- A page cannot call a second port of the machine. Use the proxy of your dev
  server for its API.
- A server that runs outside a pane does not show in the list.

## Build and run

The module is its own. Build it outside the workspace with the MyGo CLI
of the fork:

```sh
go install github.com/Gaurav-Gosain/mygo/cmd/mygo@<the version in go.mod>
cd cmd/tuios-mobile
GOWORK=off mygo build -platform android/arm64 .   # dist/android/*.apk
GOWORK=off mygo dev -platform android .           # on the device adb reaches
```

## Try it against a scratch daemon

`devhost` is an SSH server for a machine whose own sshd you do not want
to touch. It runs `tuios stdio-proxy --as DEVICE` for each session and
takes the keys in its own authorized_keys file.

```sh
GOWORK=off go build -o devhost ./devhost
./devhost -dir STATE -listen 127.0.0.1:2222 -tuios "$(command -v tuios)" -device phone
```

Give the daemon a policy for the device that allows answers:

```toml
[hosts.phone]
allow = ["list", "mail", "open", "write", "respond"]
```

An Android emulator reaches the machine's 127.0.0.1 at 10.0.2.2.

## Push while the app is closed

Settings, Notifications, **Also while the app is closed** registers the
phone with each computer for Web Push (docs/protocol.md, register-push),
through a UnifiedPush app on the phone, such as ntfy. The app makes a P-256
key and an authentication secret for each computer and keeps them in the
Android Keystore. The computer encrypts each push for that key, and the
app decrypts it in Go (internal/pushnotify, Decrypt). The UnifiedPush app
and its server see only ciphertext.

A push that comes while the app does not run starts it without a window
(`upush`, a MyGo plugin). The app shows the same notification as when it
runs, and a close push removes it. A push that comes twice shows once. With `[notify.webpush] content_free = true` on the
computer, the notification says only how many requests wait, also when
the app is connected.

This needs the MyGo fork with plugin queries (mygo pull request 5), so
that the app can see the UnifiedPush apps on Android 11 and later.

## Check it

- `qa/first10.sh` runs the first ten minutes of a new user on an emulator
  against a scratch daemon, and checks each answer at the agent's hook.
  `qa/mutants/allow-sends-deny.patch` is a bug it must catch.
- `qa/push.sh` checks the notifications that come by push while the app
  is closed, through the test distributor `qa/updist`.
  `qa/mutants/push-close-ignored.patch` is a bug it must catch.
- `qa/fit.sh` checks that a pane fits the phone when the phone holds it
  alone, on a phone, a medium window, an open foldable and a tablet, and
  keeps a TUI client's size while one shows the session.
  `qa/mutants/fit-without-yield.patch`, `fit-only-compact.patch` and
  `fit-medium-as-tiles.patch` are bugs it must catch. The QA
  scripts share `qa/lib.sh`.
- `qa/search.sh` checks the Inbox search: a search for one agent shows its
  approval on the card, and Allow once reaches that agent and not the other.
  `qa/mutants/search-keeps-decision.patch` is a bug it must catch.
- `qa/find.sh` checks Find in pane: it counts matches in any case, steps
  through them both ways deep into the scrollback, and copies and pastes
  each match back into the pane, whose program records what it gets.
  `qa/mutants/find-case.patch` and `qa/mutants/find-steps-newer.patch`
  are bugs it must catch.
- `qa/manage.sh` starts a session from the phone, renames it, opens and
  renames a second pane, closes that pane and ends the session, and reads
  the daemon's lists after each step. Cancel on each sheet must change
  nothing. `qa/mutants/manage-close-wrong-pane.patch` and
  `qa/mutants/manage-cancel-runs.patch` are bugs it must catch.
- `qa/queue.sh` queues two messages for a fake agent at work, cancels
  the second, sends the first now, and queues a third that the daemon
  types when the agent stops work. It reads the daemon's queue and what
  the pane got after each step. `qa/mutants/queue-cancel-first.patch`
  and `qa/mutants/queue-now-keeps-entry.patch` are bugs it must catch.
- `qa/preview.sh` opens the page of a server in a pane, first without the
  right `preview`, then with it. The page tries to start the phone app, to
  open a window and to reach a second port. Then a comment on its button must
  reach the pane of a fake agent, with the words of the button.
- `qa/stale.sh` checks approvals that can no longer be answered: when the
  program in a pane ends, its approval leaves the Inbox; when a hold ends,
  the sheet and the row say why and offer no Allow once button.
- `qa/polish.sh` checks at phone width, with the on-screen keyboard: the
  tab bar covers no part of a screen and hides with the keyboard, the key
  bar shows only whole keys, the app asks for notifications once, after a
  machine is added, and not when an approval comes while it is in the
  background, and an ended hold keeps its reason after the app starts
  again. Each `qa/mutants/polish-*.patch` is a bug it must catch.
- `qa/background.sh` covers the app with the Settings app for 10 s, 30 s
  and 120 s, then types into a pane at once: the text must reach the pane
  and its output must show on the phone in 15 s. Android 15 and later ends
  the sockets of an app in the background a few seconds after it leaves
  the screen, so the pane must follow the link that the app makes again.
  `qa/mutants/background-pane-keeps-client.patch` is a bug it must catch.
  With `-t` the link is tuios:// (TRP over QUIC): a TRP server runs
  beside the scratch daemon, the phone learns its pin over SSH, and the
  script stops the SSH host, so only TRP carries the link. Both mutants
  `background-pane-keeps-client.patch` and
  `background-trp-never-dialled.patch` are bugs it must catch.
- `qa/actions.sh` checks the Inbox actions besides an answer: a long
  press on a row opens its sheet, which snoozes a question for an hour or
  until it changes, dismisses a failed agent's error or mail, and wakes a
  row from the Snoozed section, each with Undo for 10 seconds. After each
  step it reads the daemon's own lists.
  `qa/mutants/actions-snooze-keeps-agent.patch` and
  `qa/mutants/actions-dismiss-keeps-agent.patch` are bugs it must catch.
- `qa/glyphs.sh` checks that block and box drawing characters show no
  seam between cells at three text sizes, pixel by pixel on the frames.
  `qa/mutants/glyphs-from-font.patch` is a bug it must catch.
  `TestBlockArtHasNoSeams` checks the same without a device, at five
  densities.
- `qa/fold.sh` checks the fold postures and turns on a foldable emulator:
  nothing crosses the hinge as a book or on a table, the reply box stays
  above the keyboard, and a fold, an unfold or a turn keeps the focused
  pane, its line of history and the draft. Each `qa/mutants/fold-*.patch`
  is a bug it must catch.
- `qa/multiwindow.sh` checks split screen and freeform windows on a
  foldable or tablet emulator: at a half, two thirds and a third of the
  screen, and in a window resized live through each width class, the app
  keeps its process, the layout of the class, the line of history at the
  top of the pane and the text in the message box, and draws its whole
  window. A link that drops and comes back keeps the line too, with each
  line of the history once. Each `qa/mutants/multiwindow-*.patch` is a bug
  it must catch.
- `qa/lastpane.sh` checks the Last pane item of the pane menu: it opens
  the pane seen before, a second turn goes back, and Back then shows the
  session. `qa/mutants/lastpane-keeps-first.patch` and
  `qa/mutants/lastpane-pushes.patch` are bugs it must catch.
- `qa/links.sh` checks web links in a pane: after a long press on an
  OSC 8 link, on a plain address, or on the wrapped part of one, the pane
  menu offers Open the link, and the system opens that address.
  `qa/mutants/links-no-osc8.patch` and `qa/mutants/links-no-wrap.patch`
  are bugs it must catch.
- `qa/next.sh` checks the Next agent that needs you item of the pane
  menu: it goes through the agents that need the person in the Inbox
  order, round to the first, and Back then shows the session.
  `qa/mutants/next-always-first.patch` and `qa/mutants/next-pushes.patch`
  are bugs it must catch.
- `qa/progress.sh` checks the OSC 7501 reports of a pane in the session
  list: the message and the progress of a working report, and the
  message alone for done. `qa/mutants/progress-no-bar.patch` and
  `qa/mutants/progress-window-only.patch` are bugs it must catch.
- `qa/checkpoints.sh` checks the checkpoints of an agent pane: the list,
  the newest first, the diff of one, a note on a line, a restore that
  waits for the confirm sheet, and a refused restore while the agent works.
  `qa/mutants/checkpoints-no-confirm.patch` and
  `qa/mutants/checkpoints-oldest-first.patch` are bugs it must catch.
- `framegen` draws every screen at phone, fold and tablet sizes, in dark
  and light, without a device.
- `TestAppTransportOverSSH`, `TestAppModelAnswersAnApprovalOverSSH` and
  `TestAppModelReadsAConversationOverSSH` in `e2e/tui` drive the link
  without a phone.
