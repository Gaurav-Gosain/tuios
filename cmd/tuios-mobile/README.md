# tuios-mobile (spike)

The first tuios app for phones and tablets, on [MyGo](https://github.com/egoist/mygo)
v0.11.1. It is a spike: it proves the path end to end and finds the walls. It is
not a product yet.

What it does:

- Reaches the tuios daemon on a computer over the tuios host link. The phone has
  no ssh binary, so the link's transport is an SSH client in Go
  (golang.org/x/crypto/ssh) that runs `tuios stdio-proxy` on the computer. The
  link layer itself is the desktop daemon's (`internal/federation`), run in the
  app through `internal/dial`. Views talk to the `Transport` interface of
  `internal/daemonclient`, which tuios:// (TRP over QUIC) fills next. The app
  links the client side of tuios only, not the daemon.
- Lists the sessions, their windows and the agents.
- Shows a pane live: the daemon's stream of the pane into the apps' pane view
  (`internal/appui/termview`, on `tuios.dev/vt`), drawn by MyGo's native UI,
  with a key bar and a line of text to send. A tap on the pane brings up the keyboard; a hardware keyboard
  types into the pane and hides the key bar.
- Lays out by window size class (`internal/appui`): one screen at a time below
  600 DIPs, the list beside a pane up to 840 DIPs, the list beside two panes
  from 840 DIPs.
- Puts an agent that waits for the person in a notification: what it asks, with
  Approve, Deny and a reply typed in the notification. The answer goes to the
  agent with the daemon's `respond` verb, as the person (`attach-presence` on a
  link stream marked human). A reply to a menu goes to the agent as mail.
  The notification is a MyGo plugin (`agentnotify`): Kotlin on Android, Swift
  on iOS.

## Build and run

The module is its own: it needs MyGo v0.11.1, which the tuios module does not
carry. Build it outside the workspace.

```sh
go install github.com/egoist/mygo/cmd/mygo@v0.11.1
cd cmd/tuios-mobile
GOWORK=off mygo build -platform android/arm64 .   # dist/android/*.apk
GOWORK=off mygo dev -platform android .           # on the emulator or device adb reaches
```

## Try it against a scratch daemon

`devhost` is an SSH server for a computer whose own sshd you do not want to touch.
It runs `tuios stdio-proxy --as DEVICE` for each session, the command that
`tuios pair` forces for a phone's key, and takes the keys in its own
authorized_keys file.

```sh
GOWORK=off go build -o devhost ./devhost
./devhost -dir STATE -listen 127.0.0.1:2222 -tuios "$(command -v tuios)" -device phone
```

Give the daemon a policy for the device that allows answers:

```toml
[hosts.phone]
allow = ["list", "mail", "open", "write", "respond"]
```

Add the key that the app shows on its first screen to STATE/authorized_keys. An
Android emulator reaches the computer's 127.0.0.1 at 10.0.2.2.

`TestAppTransportOverSSH` and `TestAppModelAnswersAnApprovalOverSSH` in
`e2e/tui` drive the same path without a phone.
