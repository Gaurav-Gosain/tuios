# Web Terminal

The `tuios-web` guide lives on the docs site: https://tuios.dev/docs/web

It covers install, TLS (`--auto-tls` and the `cert` subcommand), touch support, read-only mode, and every flag. The serving machinery is the [sip library](https://github.com/Gaurav-Gosain/sip).

Sixel pictures from panes are converted to kitty images for the browser's
graphics overlay, so they move and clear with the pane's text.

When the session stops, the daemon stops, or the link to a remote host closes,
the browser shows a last message that says which one happened and when to
connect again. This needs sip v0.8.2 or newer, which tuios takes after v0.8.0.
Older builds could close the tab before the message arrived.

## Who can connect

Every browser that opens tuios-web gets a shell on this machine. The session
switcher reaches every session. Set a password to control who connects.

```bash
# A new password at each start. tuios-web prints it.
tuios-web --host 0.0.0.0 --auto-tls --random-password

# A fixed password in a file that only you can read (mode 600 or 400)
mkdir -p ~/.config/tuios
(umask 077; head -c 18 /dev/urandom | base64 > ~/.config/tuios/web-password)
tuios-web --host 0.0.0.0 --auto-tls --password-file ~/.config/tuios/web-password
```

- The browser asks for a user name and a password. The user name is `tuios`.
  Use `--user` to change it.
- There is no flag that takes the password itself. Other users can see command
  line arguments in `ps`.
- The password file must belong to you. Its mode must be 600 or 400. On
  Windows, only you, SYSTEM and Administrators may read or change it.
- tuios-web also reads the password from `TUIOS_WEB_PASSWORD`. It does not
  pass this variable to panes. But your own processes can still read it from
  `/proc`. Use `--password-file` instead.
- A password from a file or from `TUIOS_WEB_PASSWORD` that is shorter than
  12 characters gets a warning at start, because tuios-web does not slow down
  wrong guesses. Use `--random-password`, or a longer password.
- A host other than `localhost` needs a password too. TLS encrypts the
  connection, but it does not check who connects. Use `--no-auth` only on a
  network you trust.
- `--no-auth` does not work with `--host 0.0.0.0` or `--host ::`. These
  addresses also listen on this machine. tuios-web checks the Host header only
  on a loopback host, so a web page in your browser can open a shell (DNS
  rebinding). Give `--no-auth` the address of one interface, or set a password.
- tuios-web finds the address of a `--host` name once and binds that address.
  The rules above apply to the address, not to the name. tuios-web refuses a
  name that has both loopback and other addresses.
- On `localhost`, tuios-web also needs a password. Every user on this
  machine can connect to a loopback port. Use `--no-auth` only when you are
  the only user on this machine. `tuios ssh` has the same rule.
- On `localhost`, tuios-web accepts a session only when the Host header names
  this machine. This stops DNS rebinding.
- Only a page from tuios-web itself can show tuios-web in a frame. Other sites
  cannot put it in a frame.

### Behind a reverse proxy

A reverse proxy on this machine sends its own host name. Use `--allow-host` to
accept that name. Give the name with no port.

```bash
tuios-web --allow-host term.example.com --password-file ~/.config/tuios/web-password
```

- A proxied setup needs a password. The proxy lets the network in, so
  `--allow-host` does not start without a password or `--no-auth`.
- `--allow-host` works only with a loopback `--host`.
- With a password, sessions use WebSocket. A WebTransport connection carries
  no password, so tuios-web refuses it and the browser falls back to
  WebSocket.

## Paste

The browser pastes the text. The page needs no clipboard permission.

- Press Ctrl+V, Ctrl+Shift+V or Shift+Insert. On macOS, press Cmd+V.
- Hold Shift, right-click, and select Paste. A right-click without Shift goes
  to the program in the pane.
- On Linux, click the middle mouse button to paste the primary selection.

These keys do not reach the program in the pane. A paste key of the program,
such as Ctrl+V in fish, would read the clipboard of the server.

### Send Ctrl+V to the program

Start tuios-web with `--ctrl-v-to-program` to send Ctrl+V to the program.
Ctrl+Shift+V and Shift+Insert still paste.

Use this option for vim. In vim, Ctrl+V starts a block selection. Ctrl+Q also
starts a block selection, without this option.

On macOS, Ctrl+V always goes to the program, and Cmd+V pastes.

## Window size limit

A browser window can be 1200 columns wide and 500 rows high at most. It can
also have 250000 cells at most. Each cell costs tuios-web memory. A window at
the limit costs up to about 325 MB. Several windows at the limit can still use
gigabytes together.

- tuios-web cuts a window that is too large down to the limit. The browser
  shows the smaller size.
- A window with too many cells keeps its columns and loses rows. A window that
  is 1200 columns wide gets 208 rows.

## Scroll the strip with a finger

With the worker engine renderer (`?renderer=engine`, or Renderer in the
settings panel), a finger dragged sideways scrolls the strip of the
`scrolling` layout. The strip follows the finger. A tap, a vertical swipe and
a long press keep their meaning: click, scroll and right click.

- The strip moves one cell for each cell the finger crosses.
  `appearance.niri_scroll_cells` and `appearance.niri_reverse_scroll` are
  about the wheel and do not change it.
- `appearance.niri_scroll_snap = true` lines the strip up on the nearest
  column when the finger lifts, and not before. See
  [LAYOUT_MODES.md](LAYOUT_MODES.md#scrolling-layout).
- A drag that starts on the rail, a docked session or the picture-in-picture
  view does nothing, and so does one in another layout. It does not reach
  the pane.
- A second finger that lands during the drag is ignored until it lifts.
- The page sends the drag to tuios as `CSI 7503 ; kind ; col ; row ; cells ~`,
  a sequence no terminal sends, so no key or wheel is taken for it.

## Open the agents view from a notification

A push notification from the `[notify]` table links to the Inbox item when
`notify.web_url` is the address of tuios-web. See
[Push notifications to your phone](CONFIGURATION.md#push-notifications-to-your-phone).

The link is `web_url/inbox?item=ID`. tuios-web answers it with a cookie that
names the item, and sends the browser to the page. When the page connects,
tuios opens the Inbox with the cursor on that item. Answer the item there as
at any other client.

- The link needs the same password as the page.
- The cookie holds only the item number. It expires after 60 seconds.
- An item that closed before you open the link leaves the cursor on the
  first item.
- Behind a reverse proxy, set `web_url` to the address with the proxy's path.
  The link sends the browser back to that path.
- With `--no-auth` and TLS, a browser can connect over WebTransport. Some
  browsers do not send the cookie there. Then the Inbox does not open by
  itself.

## A pane over TRP (experimental)

The page at `/trp/` shows one pane over TRP, the tuios remote protocol, in
place of the WebSocket of the page at `/`. tuios-web serves TRP over
WebTransport for it, and the page signs in with an SSH key that the browser
makes and keeps. The protocol is in [docs/protocol/TRP.md](protocol/TRP.md).

1. Open `/trp/` on tuios-web. The first time, the page shows the key of the
   browser and says that the server did not accept it.
2. Add that line to `~/.ssh/authorized_keys` on this machine, then load the
   page again.

- `/trp/?session=NAME&window=ID` shows that pane. Without them, the page
  shows the focused pane of the most recent session.
- When the connection drops, the page connects again and continues the
  session and the pane from where it stopped.
- tuios-web opens the WebTransport port when the page first asks for it,
  on the address of `--host` and a free UDP port. The page gets the port
  from `/trp/info`. Allow UDP to that port in a firewall between you and
  tuios-web.
- The browser pins the certificate of that port by its hash, which
  `/trp/info` gives. The certificate is valid for 13 days, and tuios-web
  makes a new one 3 days before it ends.
- tuios-web in `--ephemeral` mode has no daemon, so the page cannot
  connect.
- The private key stays in the browser. The browser cannot export it. To
  stop a browser, remove its line from `authorized_keys`.
- A browser with no WebTransport cannot use the page. Use the page at `/`.
- `/trp/` needs the same password as the page at `/`.

### The full terminal page over TRP

Add `?trp` to the address of the page at `/`, for example
`/?trp&session=NAME&window=ID`, to show one pane over TRP in the full
terminal page: its settings, its key bar on a phone and its status line.
The browser key is the same key as on `/trp/`.

- The pane takes the size of the browser window when no tuios client shows
  the session. When a tuios client shows it, the pane keeps its size in the
  layout, and the terminal in the browser takes the size of the pane.
- When TRP cannot connect (no WebTransport, no daemon, a key that is not in
  `authorized_keys`), the page uses WebTransport or WebSocket and shows the
  full tuios screen. The status line names the transport: `Connected (TRP)`
  for TRP.
- Without `?trp`, the page does not use TRP.
