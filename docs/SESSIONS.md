# Sessions

TUIOS runs in one of two modes: a daemon session that lives in a background
process and survives the client that draws it, and a local session that lives
and dies with the process you started. A plain `tuios` gives you a daemon
session. This document covers both, what attaching and detaching do, and exactly
what does and does not come back after each kind of interruption.

> **Note:** `Ctrl+B` is the default leader key throughout. It is configurable via
> `leader_key`, see [CONFIGURATION.md](CONFIGURATION.md).

## Table of Contents

- [Local Sessions](#local-sessions)
- [Daemon Sessions](#daemon-sessions)
- [Attaching and Detaching](#attaching-and-detaching)
- [Sessionizer](#sessionizer)
- [The Scratch Terminal](#the-scratch-terminal)
- [Picture in Picture](#picture-in-picture)
- [Return Notes](#return-notes)
- [What Survives](#what-survives)
- [Mail, Queued Prompts and Holds After a Crash](#mail-queued-prompts-and-holds-after-a-crash)
- [Upgrading the Daemon Without Ending Programs](#upgrading-the-daemon-without-ending-programs)
- [Running the Daemon as a Service](#running-the-daemon-as-a-service)
- [Resurrection](#resurrection)
- [The resurrect Command](#the-resurrect-command)
- [Windows on Another Machine](#windows-on-another-machine)
- [Agents and Worktrees on Another Machine](#agents-and-worktrees-on-another-machine)
- [Global Sessions](#global-sessions)
- [Keeping Hosts on One Version](#keeping-hosts-on-one-version)
- [Starting the Daemon on a Host](#starting-the-daemon-on-a-host)
- [Adding a Phone](#adding-a-phone)
- [Machines on a Tailnet](#machines-on-a-tailnet)
- [Where State Lives](#where-state-lives)
- [Local Network Access on macOS](#local-network-access-on-macos)
- [Limitations](#limitations)
- [Related Documentation](#related-documentation)

## Local Sessions

```bash
tuios --standalone
```

A local session keeps everything, the window manager, the terminal emulators and
the shell processes, inside one process. No daemon is started, no socket is
created and no state is written to disk. When the process exits, for any reason,
the session is gone: there is nothing to attach to and nothing to restore.

Local sessions are the right choice when you want a window manager for the
lifetime of one terminal window. Everything in this document from
[Attaching and Detaching](#attaching-and-detaching) onward applies only to
daemon sessions.

Ask for a local session in one of three ways:

```bash
tuios --standalone           # this one run
TUIOS_NO_DAEMON=1 tuios      # every tuios in this shell
```

```toml
[startup]
daemon = false               # every tuios, from the config file
```

The flag and the environment variable both beat the config file. They are the
way back to a terminal when the daemon is the thing that will not start.

## Daemon Sessions

```bash
tuios
```

Running `tuios` with no subcommand attaches to a daemon-backed session, and
starts the daemon first if none is running. This is `startup.daemon`, and it
ships on. A daemon that will not start does not leave you without a terminal:
`tuios` says so and runs the session standalone for that one run.

An install that already has a config file keeps what that file says. The
`[startup]` booleans are only read from the file, so `tuios` on an existing
machine goes on doing what it did.

### Start session and start pane

By default, `tuios` attaches to the most recent session. To open the same
session every time, set `startup.session`. To also focus one pane in it, set
`startup.window` to the name or id of that pane:

```toml
[startup]
session = "home"
window = "start"
```

- `tuios` then does what `tuios attach home -c` does. It attaches to `home`,
  and makes the session if it is gone.
- Before it attaches, `tuios` focuses the pane named `start`, as
  `tuios focus-window -s home start` does. It switches to the workspace of
  that pane.
- When no pane has that name, `tuios` attaches and the focus does not change.
  It does not make a pane.
- `startup.window` needs `startup.session`. Without a session it does nothing.
- A start session needs the daemon, so `startup.session` uses the daemon
  even when `startup.daemon` is `false`. `--standalone` and
  `TUIOS_NO_DAEMON=1` still run a local session.
- The options change a plain `tuios` only. `tuios attach`, `tuios new` and
  every other command use the session you give them.

To make the session start in a folder, make it once with
`tuios new home --cwd ~/some/folder --detach`. Give a pane its name with
`tuios set-window -s home --name start`.

A daemon session lives in a separate `tuios` daemon process. The daemon owns the
shell processes (PTYs) and runs a terminal emulator for each one, so output keeps
being parsed whether or not anyone is watching. A client is only a viewer: it
subscribes to PTY output, draws it, and forwards your keystrokes back.

```bash
tuios new mysession          # create a persistent session and attach to it
tuios new mysession --detach # create it headless, attach later
tuios attach mysession       # attach to an existing session
tuios attach                 # attach to the most recent session
tuios attach mysession -c    # attach, creating the session if it is missing
tuios ls                     # list live sessions
tuios ls --json              # the same list, machine readable
tuios kill-session mysession # terminate a session and all its windows
```

The daemon starts automatically when you create or attach to a session. You can
also run it explicitly:

```bash
tuios daemon                 # run in the foreground (useful for debugging)
tuios daemon --log-level=messages
tuios kill-server            # stop the daemon and all its sessions
tuios daemon upgrade         # move the daemon to another build, programs still running
tuios restart-server         # stop it and start the newest tuios installed
```

`tuios kill-server` is synchronous. It returns only after every session's state
has been written and the daemon's socket has been removed, so a new daemon can
be started as soon as it returns.

A restart ends the programs in every pane. `tuios daemon upgrade` moves the running daemon to another build with them still running; see [Upgrading the Daemon Without Ending Programs](#upgrading-the-daemon-without-ending-programs).

### Restart the daemon after an update

The daemon runs the build it started with until it stops. After an update,
`tuios restart-server` moves it to the new build. It lists the panes that run
a program in each session, and the agents that can resume, and asks. Then it
stops the daemon, starts the new one, and says which sessions came back. Each
session comes back with its layout, its pane history and new shells. See
[`tuios restart-server`](CLI_REFERENCE.md#tuios-restart-server).

In the app, the notice that says the daemon runs another version does the
same: click it, check the list and press `r`. The command palette has "Restart
the daemon" too. tuios then starts again in the same session, on the new
build. See [KEYBINDINGS.md](KEYBINDINGS.md#restart-the-daemon).

The daemon tells its clients why it stops. After `kill-server --restart`,
which `restart-server` and the app run, it says "restart". After a plain
`kill-server` it says "stop". A crash says nothing.

- After "restart", a client on this machine waits up to 15 seconds from the
  goodbye for the new daemon. When the new daemon holds the session, the
  client attaches to it again by itself and says "The daemon restarted. tuios
  reattached."
- After "stop", the client quits at once, as it always did.
- After a drop with no goodbye, the client waits up to 6 seconds.
- After a live upgrade (`tuios daemon upgrade`), the client waits up to 15
  seconds for the new image, attaches again by itself, and says "The daemon
  was upgraded. tuios reattached." When the new image is a newer build, the
  client runs that build instead, on the same terminal. See [Upgrading the Daemon Without Ending Programs](#upgrading-the-daemon-without-ending-programs).

Each dial of the wait gives the daemon 2 seconds to answer. After a restart or
a drop, keys typed while the client waits are not sent, and the wait note says
so. After a live upgrade, tuios keeps them for 10 seconds. When no daemon comes
back, or the new daemon does not hold the session, the client quits with the
same message as before.

More than one client can be attached to the same session at once. All of them
see the same windows and output. `window_size` in `[daemon]` sets the size of
the session. See [Session size with more than one client](#session-size-with-more-than-one-client).

Every attached client has full control: it sees all output, sends input, and
manipulates windows. There is no per-client permission tier, so share a session
only with people you would hand the keyboard to. Local clients are gated by the
socket's Unix permissions (same user only), SSH clients by SSH authentication,
and web clients by whatever stands in front of `tuios-web`. See
[Multi-client sessions](https://tuios.dev/docs/sessions) on the site for
the full picture.

### Session size with more than one client

A pane has one size, so a session has one size for all of its clients.
`window_size` in `[daemon]` selects the client that sets it. The values are
the values of the tmux `window-size` option.

- `latest` is the default, as in tmux since 3.1. The session uses the client
  that last had input.
- `smallest`: the session uses the smallest client. Every client shows the
  full session.
- `largest`: the session uses the largest client.

A client that is larger than the session shows the session's panes at the
top left of its pane area. Dots fill the rest of the area, as tmux does. A
line in that area names the machine of the client that sets the size and
tells you what to do. Under `latest`, type in the larger client to give it
the size. The rail and the dock stay at the edges of each client's screen.

Under `latest`, the panes are laid out around the rail and the dock of the
latest client. Under `smallest` and `largest`, they are laid out around the
largest rail and dock of all the clients.

For `latest`, input is a key, a paste, a click, a drag or a turn of the mouse
wheel. A resize is not input. A focus change is not input. A reply that your
terminal sends without you, such as a colour reply, is not input. tmux counts a
resize and a focus change. tuios does not, so a phone that only attaches does
not take the session from the person who types on a laptop.

A client keeps the session for 1 second after its last input. If two people
type at the same time, the session does not change size on each key. When one
person stops, the session goes to the other client 1 second after the last
key of the first.

guios takes part in `latest` too, as the latest client of each session it
shows. When you type in guios, or click its window to focus it, its panes take
the size guios shows them at, and a TUI client attached to the same session
shows those panes smaller in its own layout. Type in the TUI client to give
it the size again. The same 1-second hold applies both ways. A click on a pane
inside guios, when its window already has the focus, does not count. A guios
that runs inside a tuios pane does not take part, because a program in a pane
cannot act as you.

The first client that attaches sets the size until another client has input.
When the latest client leaves, by a detach, a switch or a disconnect, the
session keeps its size until someone types at a client that is still attached.
If none of the clients that were attached when it left is still there, a new
client takes its own size at once. When the latest client comes back before
anyone types, the session takes its size again right away.

A client that is smaller than the session shows a part of it, the part around
the cursor of the focused pane. This is the rule that tmux uses. In copy mode
the client follows the copy-mode cursor. If a program hides its cursor, the
client follows the place where the program left it. An agent CLI hides its
cursor and leaves it in its input box, so you see the input box. tmux shows
the top left corner of the window instead.

A mark at the right end of the line above the dock shows the size of the
session, with arrows that point to the parts you cannot see. This line covers
no pane. With the dock hidden, the mark is in the bottom right corner of the
panes. The rail and the dock stay at the edges of your screen. A click on a
pane goes to the pane under the pointer, also in capture mode. The copy-mode
search prompt and the multi copy "Save to" prompt stay on your screen.

To change the value for one session while it runs:

```bash
tuios set-config daemon.window_size latest -s mysession
tuios session-info -s mysession --json   # window_size, session_width, session_height
```

Under the tmux shim, `tmux set -g window-size latest` does the same.

A client from a version of tuios before `window_size` cannot show a part of a
session. While such a client is attached, the session uses `smallest`, and
`session-info` reports `window_size` as `smallest`. A new client attached to
an older daemon works as before, at the smallest size.

Native clients, `tuios-web` clients and clients through the SSH server all
report input in the same way, so each of them can be the latest client.

A client that cannot send input, such as `tuios-web --read-only`, does not set
the size under `largest` or `latest`. A viewer with a large browser window
does not make the session larger than the people who type can see. Under
`smallest` it counts like every other client.
If only viewers are attached, they set the size. A tool
that uses the verb socket only, such as Collie, is not a client with a size.
It does not change the size of the session.

### Layout with more than one client

The layout belongs to the session. Every client of a session shows the same
tiling mode and the same layout: BSP, master-stack or scrolling. The clients
also show the same floating panes, the same zoom and the same pane sizes. A
change in one client shows in the other clients at once.

Some things stay with each client:

- The input mode. One client can be in terminal mode while a different client
  is in window management mode.
- The size of the screen. Under `window_size = "latest"`, the client with the
  last input sets the session size. When you type in a different client, the
  session takes the size of that client, and tuios tiles the panes again.
  Floating panes keep their positions. A client that is larger than the
  session shows dots around the panes.
- The width of the sidebar, a scratch terminal on the screen and a
  picture-in-picture view.

To show the full session on every client, set `window_size = "smallest"` in
`[daemon]`.

### The sidebar with more than one client

The sidebar is part of the session. When you show or hide it on one client,
every client of the session shows or hides it. The panes then take the new
space on every client.

A new session takes the sidebar setting of the first client that attaches,
from `appearance.sidebar.enabled`. A later client with a different setting
uses the session's value. When you toggle the sidebar, tuios also keeps the
new value in your config for the next new session. A reload of the config
file does not change the sidebar of a session that is running.

The width of the sidebar stays per client. A client too narrow to show the
sidebar does not change it for the session. When the clients use different
widths, the panes use the space next to the widest sidebar. A client with a
narrower sidebar shows the difference as empty space.

A client from a version of tuios before this change keeps its sidebar to
itself. A new client attached to an older daemon also keeps its sidebar to
itself.

### In-app session switching

`Ctrl+B` `S` opens the go-to picker on the sessions: the query starts as `# `.
Type to fuzzy-filter, `Enter` to switch to the highlighted session, `Ctrl+D` to
delete one (with a confirmation prompt, and never the session you are currently
on). If your query is `# NAME` and matches no session, `Enter` creates a
session with that name and switches to it. `Ctrl+B` `W` opens it on the
workspaces of this session in the same way. See
[Go to anything](KEYBINDINGS.md#go-to-anything).

`Ctrl+R` renames the highlighted session. The rename changes the session's
name in the daemon, so `tuios ls`, `tuios attach` and every client show the
new name. The rail's rename and the `tuios rename-session` command do the
same. Panes that already run keep the old name in `TUIOS_SESSION`, and tuios
commands from them still reach the session. `tuios attach` and
`tuios kill-session` with the old name fail and name the new one. An event
stream on the session keeps its events under the new name. A name that another
session has is refused. A name that a saved session has is refused too.

With remote hosts in `[hosts]`, go-to also lists the sessions on your
other machines, with the machine's name on the row. `Enter` switches to it, and back again, in either
direction. The rail, the palette and session cycling switch across machines
the same way. Rename and delete work only on sessions on the machine you are
on.

`tuios switch-session` switches a client from the command line, also from a
pane. See [Sessionizer](#sessionizer).

Switching is not the same as detaching and reattaching: the client tears down
its view of the current session and builds a view of the target, in place. The
session you left keeps running.

## Attaching and Detaching

**Detach:** `Ctrl+B` `d`. The client pushes its current state to the daemon so
the session you come back to is the one you left, then quits. The session, its
windows and its shell processes keep running.

**Quit:** `Ctrl+B` `q`. This is not a detach. In a daemon session, quitting kills
the session, on the reasoning that quitting is the user saying the session is
over. A confirmation dialog appears first if a window is running a foreground
process; set `confirm_quit = true` to always show it.

**Exit terminal mode:** `Ctrl+B` `Esc`, or `Alt+Esc` as a direct shortcut. A
bare `Esc` in terminal mode is forwarded to the shell, as it must be for vim and
friends to work. Note that `Ctrl+B` `d` exits terminal mode only when there is no
daemon session to detach from; in a daemon session it detaches.

A client that dies without detaching (its terminal is closed, the SSH connection
drops, the process is killed) is equivalent to a detach as far as the session is
concerned. The daemon notices the connection go away and keeps the session
running. Nothing is lost, because nothing the session needs lived in the client.

## Sessionizer

A sessionizer opens a project as a session. You pick a folder, and tuios
shows its session. When the session does not exist, tuios makes it in that
folder first.

Add this command key to `config.toml`. It opens a popup with `fzf` over the
folders in `~/dev`:

```toml
[[keybindings.command]]
key = "prefix+alt+s"
type = "popup"
command = 'dir=$(find ~/dev -mindepth 1 -maxdepth 1 -type d | fzf) && tuios switch-session --create --cwd "$dir" "$(basename "$dir")"'
description = "Open a project"
```

Press `Ctrl+B` `Alt+S`, pick a folder, and press `Enter`. The client switches
to the session of that folder. Its windows start in the folder.

- [`tuios switch-session`](CLI_REFERENCE.md#tuios-switch-session) switches
  the client that shows the popup. Nothing is nested.
- `--create` makes the session when it is missing. `--cwd` sets the folder
  of its windows. The session keeps this folder after a daemon restart.
- With `startup.tiled = true`, the new session is tiled. tuios reads this
  setting from the config of the client that switches. This is also true
  for a session on a host.
- To open a project on a host, put the host before the name:
  `tuios switch-session --create --cwd "$dir" "build:$(basename "$dir")"`.
  The folder is a path on that host.

From a shell outside tuios, name the client with `-s`:

```sh
tuios switch-session -s work --create --cwd ~/dev/api api
```

To make a session without a switch, run `tuios new NAME --detach --cwd DIR`.

## The Scratch Terminal

`Ctrl+B` `g` shows the scratch terminal in a box over the current layout.
Press `Ctrl+B` `g` again to hide it. tmux-floax does the same for tmux.

The scratch terminal is a small layout of its own. It starts as one shell. You
can split it into more panes, and move, resize and zoom them, as on a
workspace. The key shows and hides all of its panes together. For example, keep
log tails of three services and a shell for tests in the scratch terminal, and
go back to your code with one key.

Hiding does not close a pane. Each shell keeps running with its scrollback. The
next `Ctrl+B` `g` shows the panes as you left them. The keyboard goes to the
pane that had the focus, in terminal mode.

- Each session has one scratch terminal. tuios creates it the first time you
  press the key.
- The first shell starts in the folder of the focused pane, or in your home
  folder.
- The box shows over the workspace you are on. Its frame shows the name.
- When you hide it, the focus goes back to the pane you used before, in the
  mode you used before.
- The window keys act inside the box while a pane of the scratch terminal has
  the focus: split, focus movement, resize, swap, zoom, close and multifocus.
  `tuios xpanes` that you run in a pane of the scratch terminal opens its panes
  in the scratch terminal.
- A pane of the scratch terminal is not minimized, not floated and not moved
  to a workspace. The dock shows a message for a move.
- Closing a pane closes it. When you close the last pane, the scratch terminal
  ends and the box goes away. The next `Ctrl+B` `g` starts a new one.
- A focus on a pane of the hidden scratch terminal, for example with
  `tuios focus-window`, shows the box first.
- A click outside the box hides it and focuses the pane under the pointer. The
  click does nothing else. A focus on a pane outside the box, by a key or from
  the sidebar, also hides it.
- The mouse acts on the panes inside the box, as on a workspace. The box
  itself does not move or change size. Its size comes from `[scratch]`.
- The key works from inside the box. tuios reads `Ctrl+B` before the shell
  gets it.
- The sidebar, the window list, the window count and the workspace list do not
  show the panes of the scratch terminal. The `tuios list-windows` table does
  not show them. `tuios list-windows --json` shows each with `"scratch": true`,
  its `"scratch_name"`, and a workspace number of 1000 or more.
- The focus is part of the session. When a client shows the scratch terminal,
  every client of the session shows it.
- When you detach, the scratch terminal stays as it is. It is there when you
  attach again.
- After a daemon restart, the scratch terminal comes back hidden. Each pane has
  a new shell in its own folder, under its saved history, in the same layout.
- In a session on a different machine, the key opens the scratch terminal on
  that machine. That machine must allow `"open"` for your machine in its
  `[hosts]` table.
- Until the daemon restarts after an upgrade, and while a client of an older
  tuios is attached to the session, the scratch terminal is one pane in a
  popup, as in older versions. The key shows and hides it the same way.

```toml
[scratch]
width = "80%"  # cells (100) or percent (80%)
height = "80%"
```

The `session` key is no longer used. tuios ignores it, and the config
warnings tell you to remove it.

The scratch terminal is part of the current session. It does not make a
separate session, so it does not change the session that a bare
`tuios attach` picks.

The first version of this key made a session called `scratch`. tuios does not
use that session any more. To remove it, run `tuios kill-session scratch`.

To add more scratch terminals, each on its own key and with its own command,
add `[[keybindings.command]]` entries of type `scratch`. See
[KEYBINDINGS.md](KEYBINDINGS.md#command-keys). Each one has its own layout,
and the rules above apply to each of them. One box is on the screen at a
time: a show replaces the other. After a daemon restart, the first pane of an
entry has a shell, not the command of the entry. To start the command again,
close the pane.

The action is `toggle_scratch`. To use a different key, bind the action in
`[keybindings.prefix_mode]` or in a different section. If your config puts `g`
on a different prefix action, `toggle_scratch` has no key.
`tuios keybinds doctor` shows this.

## Picture in Picture

The picture-in-picture view is a small live copy of one pane in a corner of
the screen. Use it to watch a pane, such as a coding agent, while you work in a
different pane.

To pin the focused pane, press `p` in window mode. Press `p` again, on any
pane, to unpin it. The command palette has the same command. From a shell, run
`tuios pip <window>` to pin a pane by ID or name, and `tuios pip --off` to
unpin it.

- The view is not the pane. The pane stays where it is in the layout. It keeps
  running when it is on a different workspace, minimized or in a hidden
  scratch terminal.
- The view shows the last rows of the pane that hold text, from the left edge,
  at one cell for each cell. Its border shows the pane name and the agent
  state mark. It shows text only. Images do not show in it.
- The view is on top of the tiled panes, a zoomed pane and the scratch
  terminal. Popups, menus and panels are on top of the view.
- The view never takes the focus or a key.
- A click on the view focuses the pane. tuios goes to the workspace of the
  pane, restores a minimized pane and shows a hidden scratch terminal.
- The view does not show while its pane has the focus.
- The view does not cover the cursor of the focused pane or the text to the
  left of the cursor. When that text reaches the view, the view moves to a
  different place. From the centre of an edge, it goes to the centre of the
  other edge first.
- When the pane closes, the view closes and the dock shows a message.
- Each client has its own view. The view is not in the session state, so a
  different client does not see it. A detach or a switch to a different
  session removes it.
- `tuios pip` reaches one client. With more than one client attached, it acts
  on the client that `tuios run-command` reaches. When you attach to a session
  on a different machine, that machine cannot pin a pane on your screen.
- A kitty image in a pane under the view is cut around the view. A sixel image
  is not, so it can draw over the view. Floating panes have the same limit.
- One pane at a time is pinned. A pin replaces the previous one.
- The view reads the cells that the pane already holds. It adds no timer and
  does no work while the pane is quiet.

```toml
[pip]
width = 40               # cells, border included, or a percent such as "30%"
height = 12
corner = "bottom-right"  # bottom-right, bottom-left, top-right, top-left,
                         # top-center or bottom-center
```

- `width` and `height` take a number of cells or a percent of the pane area,
  such as `"30%"`. Write a percent in quotes. A percent is from 1 to 100.
- A number of cells is from 12 to 200 for the width and from 3 to 100 for
  the height. The view uses the nearest end of the range for a number
  outside it.
- The view is at least 12 cells wide and 3 rows high. On a small screen, the
  view gets smaller to fit.
- A value that tuios cannot read shows as a config problem, and the view
  uses the default size.
- `top-center` and `bottom-center` put the view in the middle of the top or
  the bottom edge.

The action is `toggle_pip`. If your config puts `p` on a different window
mode action, `toggle_pip` has no key. `tuios keybinds doctor` shows this.

## Return Notes

A layout comes back after a detach or a restart. It does not tell you what you
wanted to do next. A return note does. It is one short line on a session, or on
one pane.

```bash
tuios note set next: run the migration
```

When you attach or switch to the session, the dock shows `Note: next: run the
migration`. The sidebar shows the note after the session name, in place of the
branch. Go-to shows it after the label. The focus of the Inbox
shows the note of the pane, else the note of its session.

`Ctrl+B I` edits the note of the session in the app. An agent can leave a note
from its pane before it stops. The note is saved with the session, so it
survives a daemon restart. See [`tuios note`](CLI_REFERENCE.md#tuios-note).

## What Survives

Five tiers of interruption, and what comes back after each. "Structure" means
window count, geometry, workspace assignment, custom names, minimize state, the
BSP tree and the layout mode.

| | Client exits (detach, crash, SSH drop) | Live upgrade (`daemon upgrade`) | Daemon restart (`kill-server`, `SIGTERM`) | Daemon crash (`SIGKILL`, OOM) | Reboot |
|---|---|---|---|---|---|
| Session exists afterwards | Yes | Yes, the daemon keeps running it | Yes, restored on daemon start | Yes, restored on daemon start | Yes, restored on daemon start |
| Session id | Yes | Yes | Yes | Yes | Yes |
| Window structure | Yes | Yes | Yes | Partial: as of the last save, a couple of seconds stale | Partial: as of the last save |
| Shell processes | Yes, they keep running | Yes, the same processes keep running | No, fresh shells are spawned | No, fresh shells are spawned | No, fresh shells are spawned |
| Working directories | Yes | Yes | Yes, on Linux and macOS (see below) | Partial: the cwd from the last save | Partial: the cwd from the last save |
| Screen contents | Yes | Yes, the live screen, alternate screen included | Yes, as history above a divider (see below) | Partial: as of the pane's last save, up to 30 seconds stale | Yes, as for a daemon restart |
| Scrollback | Yes | Partial: the last 1000 lines | Partial: the last 1000 lines by default | Partial: as of the pane's last save | Yes, as for a daemon restart |
| Running programs (vim, tail, a build) | Yes | Yes | No | No | No |
| Agent conversations (resumable harnesses) | Yes, the agent keeps running | Yes, the agent keeps running | The conversation, not the process: see below | Same | Same |
| Sidebar shown or hidden | Yes | Yes | Yes | Partial: as of the last save | Partial: as of the last save |
| Space membership | Yes | Yes | Yes | Partial: as of the last save | Partial: as of the last save |
| Return notes | Yes | Yes | Yes | Partial: as of the last save | Partial: as of the last save |
| Mail, queued prompts, holds, task cards | Yes | Yes | Yes, see below | Yes: all that a command reported, see below | Partial after a power loss: the last moment can be lost |
| Copy-mode position, selection | No, per-client | No, per-client: the client attaches again | No | No | No |
| Input mode (window vs terminal) | No, per-client | No, per-client: the client attaches again | No | No | No |

The client column is the important one: a detach costs you nothing, because the
daemon holds the PTYs and keeps a terminal emulator fed for each. On reattach the
client asks the daemon for each window's screen and scrollback and repaints it.
Copy-mode state and input mode are deliberately per-client and are not restored,
so that one client entering terminal mode does not change what another client is
doing.

The three daemon columns are all resurrection, described next. Nothing survives
a daemon exit except what was written to disk.

The session id is saved in the state file, so a restored session keeps its id
and a client that stored the id still finds the session. A state file from a
build before ids were saved has none, and that session gets a new id once.

## Mail, Queued Prompts and Holds After a Crash

When a command says that it left a message, queued a prompt, took a hold or
changed a task card, that is on file. If the daemon crashes or is killed one
moment later, the next daemon has it.

| What | After the next start |
|---|---|
| Mail between agents and to you | In the same inbox, read or unread as before. Unread mail to you is in the Inbox again. |
| Queued prompts | They wait for the agent in the same pane. tuios types them when it is back and at rest. |
| A prompt that tuios was typing | The Inbox says "Maybe typed already" and asks you. tuios does not type it again by itself. |
| Files in mail | A stashed file stays as long as its message. So does the copy of a file in mail that waits for another machine. Other stashed files go when the daemon ends. |
| Holds | The same holder has them, with the same end time. A hold of a pane that did not come back ends. |
| Task cards | As they were, with no holder. |

The question about a prompt has two answers: `Type it again` and `Drop it`.
Look at the pane first. Until you answer, the prompts behind it wait. If you
dismiss the question, tuios drops the prompt. tuios asks in the same way about a
prompt whose sender is gone or may no longer type into the pane, and about a
prompt for an earlier conversation when the pane now runs another one.

Each question is about one sender. It names the sender, the times and the whole
text, with a line break shown as `\n`. Your answer is only for the prompts in that
question. A prompt that comes later is a new question. A long text is cut, and
a text that looks like a password is hidden. The question then says so, and
`tuios queue ls --json` in a shell outside tuios shows all of it. For a sender
that is gone, such a question offers only `Drop it`, because your Yes would let
the pane type what you did not see. To use the text, queue it yourself.

tuios checks the rights again before it types. A linked machine has the rights
that `[hosts]` gives it now. A pane has the grants that it has now. A pane that
is gone has none.

**An older tuios** does not know this file. If you go back to one and later
forward again, the older tuios may have typed a prompt that the file still holds.
tuios sees that an older one ran: it saved a session, or it took the daemon over
in a live upgrade. Then tuios types nothing from the file by itself. Each prompt
is a "Maybe typed already" question, and so is the unread mail of an agent. Mail
to you comes back with its age. The holds are gone.

**A power loss** can lose the last moment. A command does not wait for the disk
to confirm: tuios writes the change at once and asks the disk to keep it right
after. That takes some milliseconds, or some seconds on a very busy disk. What
you did in that time can be gone. A prompt is still not typed two times, because
tuios waits for the disk before it types.

**When tuios cannot write**, for example on a full disk, a command waits at most
2 seconds. It then does its work and says that a crash can lose it. In JSON the
answer has `saved: false` and a `warning`. Queued prompts wait until the disk
works again.

The file is `messages/messages.log` in the state folder. Only you can read it
(mode 0600). It holds the text of mail and of queued prompts. A prompt leaves
the file about 10 minutes after it was typed, and mail about one day after it
was read. The mail of a session leaves with the session, and a new session with
the same name does not get it. With `[agents.mail] archive = false` no mail is
written, so mail does not survive a restart, and tuios removes the copies that
hold mail. If the file is damaged, tuios keeps what it can read, puts a copy in the
`archive` folder for 14 days, says so in the Inbox, and asks you before it types
a prompt.

## Upgrading the Daemon Without Ending Programs

`tuios daemon upgrade` replaces the running daemon's binary in place. The daemon keeps its pid, and every pane's program keeps running with the same process, the same terminal and the same screen. It is experimental, opt-in, and macOS and Linux only.

```bash
tuios daemon upgrade                          # to the tuios running the command
tuios daemon upgrade --binary ~/bin/tuios-next
tuios --server test daemon upgrade --binary ./tuios
tuios daemon upgrade --binary ~/.local/bin/tuios --or-restart   # live, else a restart
```

The new binary is run once first and must say it reads this daemon's state; a refusal changes nothing. The daemon then pauses every pane, writes down what each holds, and execs the new binary, which takes the panes over. The pause is well under a second, and a program writing output during it waits and loses nothing. If the new binary cannot take the panes over, the daemon goes back to the binary it was running, with every pane, and the command says so. If the new binary crashes or is killed before it is up, a keeper process the upgrade started holding every pane's terminal brings the binary that was running back in its place: every program keeps running, the daemon comes back under a new pid, and the command says so. A daemon brought back this way is no longer the parent of those programs: it learns when one ends, with its exit status on macOS, without it on Linux.

Attached clients are dropped, and a tuios client on this machine attaches again by itself: it waits up to 15 seconds for the new image, as after a restart, draws the session as it was, and says "The daemon was upgraded. tuios reattached." tuios keeps the keys that you type while it waits, and sends them to the same pane. If that pane is gone, or the wait is longer than 10 seconds, tuios drops them and says "The text you typed was not sent." When the new image is a newer build than the client's, the client runs that build instead of reattaching on its own: it starts the binary the upgrade named as `tuios attach <session>` on the same terminal, with the interface flags it was started with. The screen stays as it is, and the scroll position, the agents view and an unsent reply come back. The old version keeps the window until the new version has drawn it. After that the first process of the window waits as `tuios __window-parent`, with about 2 MB of its own memory. There is one such process for each window, also after many upgrades. It puts the terminal back if the window stops. The panes never stop. A source build counts as newer when it differs, and an upgrade to an older release keeps the newer client. Set `client_follows_upgrade = false` in `[daemon]` to keep the old client running. When the new image speaks another wire protocol than the client's build, the client learns it from the new daemon's answer to its hello, before it attaches, and exits instead, saying the daemon is being upgraded and that the programs are still running; run `tuios attach <session>` to continue. A client that does not get the session back within the wait says the same. A window that shows a session of another machine follows an upgrade of its own machine, and comes back to the same host and session. An upgrade of the other machine only connects it again. The clients that `tuios ssh` and `tuios-web` serve exit, and say that the daemon is being upgraded. The window waits until you do not type, drag, select, copy or answer a prompt. If the new version does not start, stops or hangs before it draws the window, the window keeps the old version and says so. The longest wait is 20 seconds. A copy-mode search starts fresh. Each pane carries the last 1000 lines of its history; deeper history is not carried.

What the daemon holds about a window carries over too: a window made with `close_on_exit` still closes when its program exits, also when the program exits during the upgrade, and so do popups and plugin panes; a session whose workspace empties still goes back where `xpanes` or the trail of workspaces says; and a session with no client attached keeps telling its programs the colours the last client pushed. Messages waiting in the delivery queue carry over with their order and ids. Paste buffers carry over too. Agent activity is memory only and does not carry; [CLI_REFERENCE.md](CLI_REFERENCE.md#tuios-daemon-upgrade) lists both in full.

The daemon refuses an upgrade while it holds something it cannot hand over: a pane hosted for another machine or one running on another machine, a running `tuios fan verify` check, or a popup capturing its output. It is refused on Windows, where `tuios restart-server` moves the daemon to another build and stops every program in every pane.

Run from inside a pane, the upgrade asks you first. The binary named runs as the daemon, which holds every pane's terminal, so a pane does not get one by asking. Every attached client shows a dialog with the binary's full path, its version and the pane that asked. No is the default, and only a key you press at a client answers it: bytes a pane writes, a paste, keys sent with `tuios send-keys` or a tape, a key on another machine, an answer from the Inbox or a `gui-bridge` renderer, and a client too old to show the dialog do not. The first answer counts and closes the dialog on the other clients. No, Esc, a minute without an answer, or no client attached refuses the upgrade, and nothing changes. A view-only client, such as `tuios-web --read-only`, cannot answer, so it does not count as one, and neither does a `gui-bridge` renderer or a client too old to show the dialog. A `gui-bridge` renderer cannot call `daemon-upgrade` at all. A plugin is refused without a dialog, and an upgrade from a terminal outside tuios needs none. The dialog rides the Inbox, so with `[agents] enabled = false` a pane's upgrade is refused. With no client attached or the agent features off, the refusal comes before the daemon runs the binary at all. The dialog stops mistakes and agents, not a local process that wants to get past it: tuios tells a pane by its process, so a process that leaves its pane and its environment behind, such as `env -i HOME="$HOME" setsid -f tuios daemon upgrade --binary <path>`, runs as one outside every pane and needs no dialog. So can a pane that can log in to this machine's `tuios ssh`: a client attached that way counts, and the keys typed through it answer the dialog, with the pane's environment unchanged. That is the limit of every verb that only the person may call.

`--or-restart` is for scripts that install a tuios and want the daemon on it in any case: when the daemon cannot be upgraded live, the command says why and restarts it with the binary instead, which ends the programs. With no daemon running it starts one. A daemon that went back to its old binary is not restarted, since its programs still run. Nor is any running daemon when the command runs in a pane, whatever the refusal, since a restart would end that pane and the command in it. The command says `restarted` only once a new daemon answers. The paths that install tuios use it:

| Path | What it does with a running daemon |
|------|-----------------------------------|
| `tuios hosts sync --restart` | Upgrades each old daemon live, on its own host, and restarts the ones that cannot be. Run from a pane of this machine's daemon, `--local` upgrades it live only after your Yes in the tuios dialog, and otherwise leaves it on the old version. It never restarts it. See [Keeping Hosts on One Version](#keeping-hosts-on-one-version) |
| `scripts/install.sh --upgrade-server` | Upgrades the default server's daemon live, or leaves it on the previous build and says why. From one of its panes, the upgrade waits for your Yes in the tuios dialog. Its prompt offers the same as `u`. `--kill-server` stops the daemon |
| `tuios update` | Leaves the daemon, and prints `tuios daemon upgrade`, then `tuios kill-server` for when it cannot be upgraded live |
| `just restart` (in a checkout) | `tuios daemon upgrade --binary <tuios on PATH> --or-restart`. From a pane of the daemon it drops `--or-restart`: it upgrades live after your Yes in the tuios dialog, and otherwise leaves the daemon on the old version |

The command, its output and everything it keeps and ends are in [CLI_REFERENCE.md](CLI_REFERENCE.md#tuios-daemon-upgrade). The design is in [design/live-handoff.md](design/live-handoff.md).

## Running the Daemon as a Service

A client starts the daemon when none runs. Nothing starts it at boot, and on
Linux a logout can end it. `tuios daemon install-service` makes the daemon a
service of your user, so it starts without a client:

```sh
tuios daemon install-service --dry-run   # show the file, change nothing
tuios daemon install-service
tuios daemon service-status
tuios daemon uninstall-service
```

| System | Service | Starts |
|--------|---------|--------|
| Linux | a systemd user unit, `tuios-daemon.service` | at boot with linger on, else at login |
| macOS | a launchd agent, `dev.tuios.tuios-daemon` | at login |
| Windows | a Task Scheduler task, `\TUIOS\tuios-daemon` | at logon |

A named server gets a service of its own, `tuios-daemon-NAME`. When a service
is installed, tuios starts each new daemon through it, so `tuios
restart-server` and a bare `tuios` start the daemon under the service. Set
`TUIOS_NO_SERVICE=1` to start a daemon directly.

On Linux, turn linger on. Without it, systemd stops the daemon when you log
out, and does not start it at boot. `install-service` and `service-status`
say when it is off:

```sh
loginctl enable-linger "$USER"
```

On macOS, the agent file is in `~/Library/LaunchAgents`.
The default file is `dev.tuios.tuios-daemon.plist`.
The agent starts at login. Waking the Mac does not trigger another login.
If launchd runs the daemon directly, it restarts the daemon after a failure.
If you install the service with TUIOS Daemon.app present, launchd opens the app instead.
In this case, launchd does not monitor the daemon for crashes.

To change a running agent, save your work in every pane first.
Run `tuios kill-server` outside tuios. This stops the programs in your panes.
Run `tuios daemon install-service` again.
To remove the file, run `tuios daemon uninstall-service`.
A loaded agent stays active until logout and can restart the daemon after a crash.

How the service and the daemon work together:

- **A daemon that runs now continues.** `install-service` does not stop it,
  because a stop ends the programs in its panes. It moves under the service
  when it starts again, for example after `tuios restart-server`.
- **Pane programs are not killed by the service manager.** The unit has
  `KillMode=process`. The daemon stops its panes itself, after it saves them.
  A program that outlives the daemon on purpose (one started with `nohup` or
  `setsid` in a pane), the `restart-server` worker started from a pane, and
  the keeper of a live upgrade stay in the unit. `KillMode=control-group`
  would kill each of them when the daemon stops.
- **A pane that runs out of memory does not stop the daemon.** The unit has
  `OOMPolicy=continue`. With systemd, each pane also runs in a scope of its
  own, `tuios-pane-<daemon>-<pid>.scope`, so `systemctl --user status` shows
  the memory of each pane. `<daemon>` is a short mark of the daemon's socket. A
  protocol agent (`start-agent --protocol`) waits up
  to half a second for the scope of its pane. When systemd does not answer in
  that time, the agent starts, and its pane says so. tuios asks again, and moves
  the pane and its programs when systemd answers. When there is no user manager,
  the panes stay in the daemon's unit. Run `install-service` again to add `OOMPolicy=continue` to
  a unit that an older tuios wrote.
- **A pane that an agent opens has a memory limit.** When an agent starts another
  agent, the scope of the new pane can use 12 GB of memory and 3 GB of swap. At
  the limit, the system ends the program in the pane that uses most. The pane
  and the daemon log say so. The agent itself can be that program. Files in
  `/tmp` count when `/tmp` is in memory. Your own panes have no limit. Set
  [`daemon.agent_memory_mb`](config-options.md#daemon.agent_memory_mb) to change
  the limit, or to a negative number for no limit. The swap limit is a quarter
  of it.
- **A closed agent pane leaves no idle programs.** tuios stops the programs that
  a closed pane left when an agent started the agent in it and all of them stay
  idle for 10 minutes. It leaves all of them when one of them runs for a moment
  in that time, listens on a port or a socket, has a network connection, is
  connected to a program outside the pane, or is a tuios daemon with sessions. It
  also leaves them when it cannot tell, and when tuios restarts or has an
  upgrade in the 10 minutes. So servers, `tmux` and jobs that wait for an answer
  stay. tuios stops only the scope of that pane. It never stops what your own
  panes leave, such as a server you started with `nohup`. Run `tuios doctor
  closed-panes` to list all programs that stay, the reason, and the command that
  stops them. The daemon log has the reason too. To keep an idle program, an agent
  starts it with `systemd-run --user`. Set
  [`daemon.stop_leftovers`](config-options.md#daemon.stop_leftovers) to `false`
  to keep them all.
- **The kernel takes a pane more readily than the daemon.** On Linux, the
  daemon lowers its own `oom_score_adj` as far as the system lets it, but not
  below 0. Panes, hooks and plugin commands get a value that is 200 higher, up
  to the limit of 1000. The kernel adds this value to the memory that a
  program uses, so a very large daemon can still end first. After a live
  upgrade, the panes that run get the higher value too. If the system refuses
  a value, the daemon log says so once. This also applies to a daemon that is
  not a service. There, a background program can keep the value of the daemon.
  This happens when it leaves its session and its parent at once, for example
  with `setsid` in a command that ends immediately.
- **On Linux, a crash starts the daemon again. A stop does not.** The unit has
  `Restart=on-failure`. `kill-server` and `restart-server` stop the daemon
  with exit status 0, and it stays stopped until a client starts it.
- **A live upgrade keeps the service.** `tuios daemon upgrade` execs the new
  binary in the same process, so systemd and launchd see the same pid. If the
  new binary fails and the keeper brings the old one back under a new pid,
  the programs keep running. The service then shows as stopped while that
  daemon runs. It is under the service again after the next restart.
- **A second daemon exits.** The service runs `tuios daemon --service`. When
  another daemon already serves the socket, it exits 0, and the service
  manager does not start it again and again.
- **The panes get the PATH of a login.** The service runs the daemon through
  your login shell (`$SHELL -l -c`), so the programs in a pane find what a
  terminal finds. The service runs the tuios it names. When tuios moves, run
  `install-service` again.
- **Programs get the PATH of your interactive shell.** A login shell does
  not read `.zshrc` or `.bashrc`. When it starts, a service daemon runs
  `$SHELL -l -i` one time, with no input and a limit of 3 seconds, and reads
  the variables it ends with. A program that a pane runs in place of a shell,
  such as `tuios start-agent` or `tuios new-window NAME -- PROGRAM`, and
  plugin commands get these variables and its PATH. A shell pane reads its
  own startup files and does not use them. The capture shell has
  `TUIOS_ENV_CAPTURE=1`, so a startup file can skip slow work.
- **The display follows the client.** The unit removes `DISPLAY`,
  `WAYLAND_DISPLAY` and `XAUTHORITY`. With `[daemon] display = "follow"`, the
  default, each session gets the display of the local client that attached
  last. A pane that the service restores before you attach gets
  `WAYLAND_DISPLAY` too. The display works in that pane when a client
  attaches. A shell that already runs gets it with
  `eval "$(tuios display-env)"`.
- **The panes do not see the service manager.** tuios removes
  `INVOCATION_ID`, `JOURNAL_STREAM`, `NOTIFY_SOCKET`, `MANAGERPID` and
  `SYSTEMD_EXEC_PID` from each pane.

On macOS with the TUIOS Daemon app installed (see
[Local Network Access on macOS](#local-network-access-on-macos)), the agent
opens the app, so the panes keep local network access. `tuios hosts sync
--service` installs the service on each host that has none.

## Resurrection

Resurrection is how a session comes back after the daemon that held it is gone.

Each live session writes its state to a JSON file within a couple of seconds of
any change to its structure, again every 30 seconds whether or not anything
changed (which is how each window's working directory stays current, since
typing `cd` changes no structure), and once more on a clean shutdown
(`kill-server`, `SIGTERM` or `SIGINT`). A session nothing has changed costs one
write per 30 seconds, as it always did. The final save happens
while the shells are still alive, which is what makes the working directories in
it accurate. The write is atomic: a temp file is renamed into place, so a crash
mid-write cannot leave a half-written file where a good one used to be.

When you take access away from a pane, tuios first locks the old file. It takes
every permission off the file (mode `000`). Then it saves the new file in its
place. If the disk is full or the folder is read-only, the locked file stays:

- The next daemon restores the layout from it, with no grants and no answers for
  any pane of that session. A note in the Inbox names these panes. Press Enter
  on the note to open the access dialog of the first pane. The dialog says what
  the pane had. **Yes** gives that back to this pane only, and **No** leaves the
  pane without access. The note then offers the next pane, until none is left.
  You can also run `tuios set-pane-grants -w PANE --reset` in a terminal
  outside tuios.
- An older version of tuios cannot open the file, so it does not restore the
  session. A daemon that runs as root can.
- The list of saved access (`access/access.json`) works the same way. Its
  access ends for every pane.

Only the daemon opens a locked file. Until it does, `tuios ls` and `tuios
resurrect` list the session with `-` for its windows, and `--json` adds
`"locked": true`.

If the whole file system is read-only, tuios cannot lock the file. The command
then warns that the access can come back after a restart. A daemon that starts
while the file system is still read-only gives no saved access.

The state file holds the session's structure: its windows with their geometry,
titles, custom names, workspace, minimize state, its focus, its BSP trees, its
layout mode, and each window's working directory. It does not hold anything
about the processes that were running. Each pane's history is saved in a
separate file. See [Pane history](#pane-history).

A session filed under a space (`tuios new --space`, or [`tuios set-session-space`](CLI_REFERENCE.md#tuios-set-session-space)) has the space's name in its state file, and a restore puts the session back in that space. A space's name is at most 64 bytes. A global session cannot be in a space: `set-session-space` refuses to file one unless `--global=false` takes the mark off in the same call. A daemon from before spaces ignores the `space` key.

The order of the sessions is the daemon's, not each client's. A session moved
up or down on the sidebar, by key or by drag, or put in place with
[`tuios set-session-order`](CLI_REFERENCE.md#tuios-set-session-order), moves on
every client's sidebar at once, a phone's over SSH too, and in `tuios ls`. The
order is in each session's state file as `rank`, and a restore puts it back. A
saved session restored after the order was set again comes back after the
placed sessions, since a live session may hold its old place. With a daemon
from before the order, each client keeps its own, as before. A client from
before the order keeps its own too, and does not change the daemon's: a new
client ignores the order an older one saved.

When the daemon starts, it restores every session it finds saved state for. For
each window it spawns a **fresh shell** in that window's saved working directory
(falling back to the directory the daemon runs in if the saved path no longer
exists), and writes a dim one-line notice into it:

```
-- tuios: session restored, fresh shell in /home/you/project --
```

The notice names the directory the shell started in, and the saved one when
the shell could not start there:

```
-- tuios: session restored, fresh shell in /home/you (/home/you/old no longer available) --
```

When the pane has saved history, the notice is a divider under that history:

```
$ make
...the last lines of the build...
$
-- tuios: restored from Sep 30 14:02, fresh shell in /home/you/project --
$ _
```

Restored shells get `TUIOS_RESTORED=1` in their environment, so your shell rc can
react to a restore without relying on the banner.

The session itself is marked too, so you can tell a session that just came back
from one that has been running for days without opening a pane. A restored
session shows a `restored` tag in `tuios ls`, in the sidebar and in the session
switcher, and `tuios attach` says so before it hands over the screen:

```
Session "work" was restored: layout came back from saved state; the shells are new.
```

The mark is cleared by the first attach, on the reasoning that once you have
looked at the session the question has been answered. It never comes back for
that session unless the daemon restores it again.

What this means in practice: your layout comes back and each pane is sitting in
the right directory, but whatever was running in those panes is not. A `vim` you
had open is closed and a build you had running is dead. The output they left
is still there to read, above the divider.

Agents are the exception worth knowing about. An agent's process ends like any
other, and whatever turn it was running does not finish. But a coding agent
keeps its conversation on disk, and a pane whose harness reported the
conversation id (the hooks `tuios integration install` sets up do) keeps that
id in the state file. For such a pane, when its harness has a resume command
(Claude Code, Codex, opencode and more), the restore offers to start the
harness again on the same conversation, as `daemon.resume_agents` says: `ask`
(the default) puts a Resume row in the Inbox that you answer with `y`, `auto`
types `claude --resume <id>` (or the harness's own form) into the new shell,
and `off` does neither. A Resume row goes away when any pane reports that
conversation, for example after you resume it by hand in another pane.
`tuios resume-agent -w <pane>` does it by hand, and `tuios resume-agent --all`
resumes every agent that waits, one after another. The resume passes the options of
the first start again. See
[Agent state](AGENT_STATE.md#resuming-after-a-restart).

#### Programs that say how to resume

A program can tell tuios how to start it again after a restart, with the
Program Resume Protocol (OSC 7577). Neovim with a session file, a REPL or a
wrapper such as `resume-wrap` can do this. Each pane's first process gets its
own `OSC7577_TOKEN`, and a program that has the token signs its report with
it. tuios ignores a report with a wrong signature or an old time. So text that
only passes through a pane, such as a file you show with `cat` or the output
of `ssh`, cannot add a command.

tuios keeps one command for each pane. It saves the command with the
session, in a file that only you can read. tuios removes the command when the
program sends a clear, when the program exits, or when you close the pane.

After a restart, the pane gets the same Resume row as an agent, as
`daemon.resume_agents` says. The row shows the command. When you press `y`,
tuios types one fixed line into the new shell at its first prompt. When you typed
text there, the program starts in a new pane beside it. The line
starts the program with the exact arguments and in its folder, after your
shell's startup files ran. tuios does not resume a program whose folder is
gone. It does not try again after a resume fails.

A pane that has an agent conversation to resume gets that offer instead. Set
`daemon.resume_programs = false` to turn program resume off.

tuios is also a program in your terminal. When the terminal gives tuios a
token, the client reports `tuios attach` and the session name, so that the
terminal can attach again after it restarts. The client sends a clear when
you detach or quit.

Start the daemon with `--no-restore` to skip automatic restoration; saved state
is left on disk and can still be restored on demand with `tuios resurrect`.

A session killed with `tuios kill-session` has its saved state deleted, because
an explicit kill is a deliberate teardown and must not leave the session
restorable. Quitting a daemon session from inside the client (`Ctrl+B` `q`) kills
the session and so does the same.

If a state file is corrupt, or was written by a newer TUIOS whose format this
build does not understand, it is moved into an archive directory rather than
deleted, and skipped. One bad file can never block the daemon from starting or
prevent other sessions from being restored.

### Pane history

The daemon saves each pane's history next to the session's state file, and a
restore shows it again. The history comes back as text to read. It is not
replayed into the new shell, and no command in it runs again.

What comes back:

- The pane's scrollback, up to 1000 lines by default, and the screen it
  showed. Colors, bold and other styles, wide characters and wrapped lines
  come back as they were.
- The shell's screen when a full-screen program such as `vim` or `htop` was
  open. The program's own screen does not come back.
- The scratch terminal's history. Other popups do not come back, so their
  history is not saved.

A pane that ran on another machine through `[hosts]` comes back without
history. That machine keeps its own copy. See
[After a daemon restart](#after-a-daemon-restart).

Copy mode, search and hints reach the restored lines like any other history.
An agent pane keeps its resume offer. The resumed agent starts under the
divider.

When the history is saved:

- On a clean stop (`kill-server`, `SIGTERM`, a reboot that stops the daemon),
  for every pane with new output.
- During the session, with the periodic save, for a pane with new output. One
  pane is saved at most once in 30 seconds, so a pane that prints without end
  costs one write in 30 seconds. An idle pane is not written again.

After a crash (`SIGKILL`, an out-of-memory kill), a pane comes back with its
history as of its last save, which can be up to 30 seconds old.

Where it goes and how big it gets:

- One file for each pane in
  `$XDG_STATE_HOME/tuios/sessions/scrollback/<session>/`. The directory is
  mode 0700 and each file is mode 0600.
- Each file is compressed. It is at most 2 MiB by default. A pane with more
  saves fewer lines.
- All the files of one session are at most 16 MiB together. A pane that does
  not fit saves fewer lines.
- The daemon deletes a pane's file when the pane closes, and a session's
  files when the session is killed. A renamed session keeps its files.
- When the daemon starts, it deletes history that has no saved session.

> **Privacy.** The history files hold what your panes printed, which can
> include passwords, tokens and other secrets. They stay on your disk until
> the pane or the session goes. To stop this, set `persist_scrollback = false`
> in `[daemon]`. The next time the daemon starts, it deletes the history it
> saved before.
>
> A client also saves the last screen of each session you switch away from, in
> `tuios/frames` in your cache folder. It uses the screen to draw the session at
> once when you switch back. This includes sessions on other machines. A screen
> goes when its session ends or when you remove its host. With
> `persist_scrollback = false`, tuios keeps these screens in memory only and
> deletes the folder.

```toml
[daemon]
persist_scrollback = true         # save each pane's history (default true)
persist_scrollback_lines = 1000   # most history lines one pane saves (0 = 1000)
persist_scrollback_kb = 2048      # most KiB one pane's file takes (0 = 2048)
```

The daemon reads these settings when it starts.

## The resurrect Command

```bash
tuios resurrect              # list the sessions that can be restored
tuios resurrect mysession    # restore that session and attach to it
```

With no arguments, `tuios resurrect` prints a table of every saved session with
its window count, whether it is already live, and how long ago its state was
saved.

With a name, it starts the daemon if necessary, asks it to restore that session
from saved state, and attaches. It is a no-op if the daemon already restored the
session on start, in which case you simply attach to the live one. `restore` is
an alias for the same command.

If the restore fails, the command says which of the reasons applies: there is no
saved state under that name, the state is corrupt, or the state was written by a
newer TUIOS. In the last two cases it also prints where the file was archived.

## Setting Up a Machine

`tuios hosts setup` sets up another machine from nothing: it tests ssh,
installs tuios there when it is missing, starts the daemon, adds the machine to
the `[hosts]` table here and tests the link. Then the agents on that machine
reach the Inbox here.

```bash
tuios hosts setup gaurav@buildbox                  # on a terminal: each choice is asked in place
tuios hosts setup gaurav@buildbox --dry-run        # test ssh and print every command
tuios hosts setup --tailnet                        # pick machines on your tailnet
```

In tuios, the palette row "Add a machine" and the Hosts page of the settings
open the same steps in a sheet. When a pane runs `ssh` to a machine that is not
added, tuios offers to add it (`notifications.machine_offer`).

What each step does:

- **Test ssh.** ssh runs with BatchMode, so it never asks. A failure gets its
  class and its one fix (see [`tuios hosts test`](CLI_REFERENCE.md#tuios-hosts-test)).
  A fix that needs you, such as `ssh-copy-id` or a host key to check, runs where
  you can answer it. tuios never takes a password and never accepts a changed
  host key.
- **Install tuios.** A copy of this tuios, the release of this version checked
  with its sha256, the package manager there, or the install script. Each
  choice shows its commands first. The install writes a temp file in the target
  folder and renames it only after it runs, so a stop leaves the old state.
  This is the same install path as `tuios hosts sync`.
- **Start the daemon** at login on macOS or at boot with Linux linger (`tuios daemon install-service`
  there).
- **Add and test.** `[hosts.NAME]` is written only after the daemon there
  answers. A link that does not come up is removed again.
- **Both ways.** Optional. The other machine tests its way back to this one
  first, then adds this machine. When it cannot reach back, for example behind
  a NAT, nothing is added there. On one tailnet, both ways work. A key that the
  step allows in `~/.ssh/authorized_keys` here is tagged, and
  `tuios hosts remove NAME` takes it out again.

Every choice can come from a flag, for scripts and agents. See
[`tuios hosts setup`](CLI_REFERENCE.md#tuios-hosts-setup).

## Windows on Another Machine

A window's process does not have to run on the machine the session is on.

```bash
tuios new-window deploy --host build
```

The window belongs to the session it was created in. It is drawn here, sized by
the layout here, and closed here; only the process is on `build`. The machine
comes from the `[hosts]` table, the same one `tuios hosts` lists, and a name
that is not in it is refused before anything is started.

A session holding such a window is still an ordinary session, so `tuios ls`, the
verbs, the mailbox, hooks and resurrection keep working on it with no special
case. What makes the window different is one field recording where its process
is.

Panes on two machines can sit side by side in one layout, because each pane is
a window of this session and the layout does not care where any of their
processes are.

### What it looks like

A pane whose shell is elsewhere says so on its title bar, as `build:name`. This
is not optional: two panes side by side are otherwise identical, and the same
typed line is a different act depending on which machine answers it.

### After a daemon restart

A restored window that ran on another machine stays on that machine. The
daemon restores it before the link to the machine is up, so the window waits:

- Its title bar says `[waiting] build:name`.
- The pane says that the window ran on `build` and opens there again when the
  link is up. While the link stays down, the pane shows the last error.
- When the link comes up, a new shell starts on `build` in the folder the
  window had. The pane says that the link is up.
- Keys typed while the window waits are not sent.

When `build` is no longer in the `[hosts]` table, the window does not open.
Its title bar says `[ended] build:name`, and the pane says why. Close it, or
add the machine again and open a new window.

### Agents in a pane on another machine

Agent detection works. The daemon that owns the window cannot do it alone: the
pane's process is on the other machine, so the pid it would read means nothing
here and every tier of detection starts from that process. It asks the other
machine what the pane is running, through the `pane-agent` verb, and decides
what the answer means itself. The rules, the manifests and your configuration
stay with the window.

An agent in such a pane also reports its own state and reads its mail, with the
same commands and hooks as anywhere. The pane has `TUIOS_PANE_ID`, the window's
id on the machine holding it, and `TUIOS_PANE_HOSTED=1`, and no `TUIOS_SOCKET`.
A report the agent sends naming `$TUIOS_PANE_ID` goes to the daemon on the
machine it runs on, which sends it back over a channel the daemon holding the
window opened, since the link is dialled one way. The daemon holding the window
runs it as that window and nothing else. Only the process in the pane is
forwarded for, and only state, meta, session id, its own mail and a wait for its
own mail cross. See [A pane on another machine](AGENT_STATE.md#a-pane-on-another-machine).
With a machine holding the window from before this, the pane has no
`TUIOS_PANE_ID` and a report fails with `protocol_mismatch`; the agent is still
detected.

`TUIOS_SESSION` is deliberately not set in such a pane. It would name a session
on the other machine, and every tool that reads it addresses a session on the
machine it is running on. `TUIOS_SESSION_REMOTE` carries the name for anything
that wants to know where the pane came from.

Sending mail between machines is a different thing and it does work: see
`tuios send-agent-message -s build:api -w 1 'text'`. When `build`'s link is
down the message waits on this machine and goes when the link is back; see
[Mail waiting for another machine](AGENT_STATE.md#mail-waiting-for-another-machine). A reply from the person
over a link is verified on the far machine only when this machine vouched for
the process that sent it: one outside every pane here. The far daemon hears
that from the link itself, not from the request, and an agent in a pane here
that attaches or sends through the link cannot be verified there. See [Who
can act as the person](AGENT_STATE.md#who-can-act-as-the-person).

### What crosses, and what does not

The machine supplying the process supplies a process and a pty, and nothing
else. It runs no terminal emulator for the pane and keeps no scrollback for it,
and it does not know which session the pane belongs to. All of that is here, on
the daemon that owns the window, exactly as it is for a pane of its own.

That division has a consequence worth knowing: the pane is **not** a window of
any session on the other machine. It will not appear in `tuios ls` there, and
it is not enrolled in that machine's size negotiation, so a layout here can
never shrink a session someone is working in there.

### Pasting an image

`Ctrl+B V` pastes the image on your clipboard into the focused pane. tuios
reads the image on your machine and sends it over the link. The other machine
writes it to a file and tuios pastes the path of that file into the pane. An
agent in the pane, such as Claude Code, can then read the image. The file is
8 MB or less, only you can read it, and it is deleted after one hour. The
other machine needs a tuios with `paste-pane-image`, and it must allow
`files` from this machine. See [Paste an image](KEYBINDINGS.md#paste-an-image).

### What it needs

Both machines need a tuios new enough to speak `open-pane`. An older one
refuses by name and says to update it.

### What the other machine may do here

The machine a link arrives at decides what the machine at the other end may
do there, from its own `[hosts]` table: read listings, send mail, open
sessions, windows and panes, write into panes, and answer prompts. By default
it may do everything but answer prompts for you. Opening a window on a host
needs `open` there; what is typed into that window travels on the pane's own
connection and needs nothing more. See [What another machine
may do here](CONFIGURATION.md#what-another-machine-may-do-here) for the table,
`hold_mail`, and pinning the name with a forced command.

### Limits

- **The window outlives a dropped link for a while.** When the link drops, the
  other machine keeps the process running for its `hosted_grace` (24 hours
  unless its `[hosts]` table says otherwise, see [What another machine may do
  here](CONFIGURATION.md#what-another-machine-may-do-here)) and keeps its last
  64 KB of output. The window stays, its title bar reads
  `[reconnecting] build:name`, the rail row reads `build reconnecting`, and
  keystrokes are refused rather than queued. When the link comes back the pane
  is reattached, what the process printed meanwhile is written to it, and it is
  live again. If more was printed than 64 KB, the whole 64 KB is written and the
  pane is resized a row and back, so a full screen program draws its screen
  again. If the grace runs out first, or the process exits meanwhile, the
  window closes the way it closes when its shell exits. With `hosted_grace =
  "0"` on the other machine, or a tuios there too old to keep a pane, the
  window ends when the link does, as it always did.
- **Closing the window ends the process at once.** A window closed on purpose
  tells the other machine with `close-pane`, so its process does not wait out
  the grace. If the link is down when it is closed, the grace ends it.
- **A restart of this daemon does not reattach.** The panes on the other
  machine wait out their grace and end.
- **A resurrected session brings the window back on this machine.** Resurrection
  respawns a shell from saved state, and it does not redial a host to do it.
- **A resurrected window runs a local shell.** The layout comes back and the
  pane in it is on this machine, whatever it said before.

## Agents and Worktrees on Another Machine

A hosted window keeps the window here and the process there, and ends when the
link stays down past the far machine's `hosted_grace`. For agent work that
should outlive the link for good, start the whole session on the other machine
instead. `tuios fan --host build`, `tuios worktree new --host
build` and `tuios start-agent -s build:SESSION` make the sessions on build,
where they run and survive like any of build's sessions, and they show in the
rail under build.

The repository is named by the origin URL of the checkout you run the command
in. build finds its own checkout of it under `repos_root` in `[hosts.build]`:

```toml
[hosts.build]
addr = "gaurav@buildbox"
repos_root = "~/src"   # a path on build, as build reads it
```

With no `repos_root`, build looks under `~/src`, `~/dev`, `~/code`,
`~/projects`, `~/repos`, `~/git`, `~/work` and `~/go/src` there. `--clone`
clones the repository there when build has none.

`tuios worktree pull build:SESSION` brings a worktree session's commits and its
uncommitted work into a new worktree session here, on a new branch. Nothing on
build changes. See [CLI Reference](CLI_REFERENCE.md#tuios-worktree).

## Global Sessions

A session whose panes are all on one machine is that machine's session. A
session holding panes from several is not, and the rail says so: once a second
machine is reachable, it draws a group called `global` above the machines.

```
global                +
  deploy
local                 +
  work
build                 +
  api
```

Sessions in the global group work like any other. What is different is that
every way of making a window in one asks which machine it should run on, by
every route: the key, the rail's `+`, the command palette. That question has one
sensible answer in an ordinary session and is worth asking in this one, which is
why the picker appears here and nowhere else.

Make one from the `+` on the group header, or from the shell:

```bash
tuios new deploy --global
```

A global session is created with no windows, since the first pane is the one you
pick a machine for.

A global session stays global across a daemon restart. To mark a session that
already exists as global, run this command. It also brings the mark back on a
session that an older daemon restored as a plain one.

```bash
tuios set-session-space -s deploy --global
```

`--global=false` takes the mark off.

The group holds as many sessions as you make. It is drawn above the machines
because a global session is not any machine's: it is held by a daemon, the way
any session is, but where it is held says nothing about where its panes run.

Turn the group off with `global_session = false` in the config. Sessions that
already exist stay listed.

## Switching a Host Off

Two switches act on one host and leave the `[hosts]` table as it is. The
daemon keeps both, so they work with a config file you cannot edit, and they
stay after a daemon restart.

| Switch | What it does |
|---|---|
| Disconnect | Closes the link and does not dial the host again. The rail shows the host as disconnected. Windows on the host lose their link, and mail for it waits here. |
| Mute | Keeps the link. The finished, errored and mail rows of the host's agents stay out of the Inbox, its counts and its badge. Approvals, plans and questions still come through. |

Use the host's menu on the rail (right-click its row), the command palette
("Disconnect a machine", "Mute a machine in the Inbox"), or a command:

```bash
tuios hosts disconnect build
tuios hosts connect build
tuios hosts mute build
tuios hosts unmute build
```

## Keeping Hosts on One Version

`tuios hosts sync` installs the tuios version of this machine on every host in
the `[hosts]` table that runs another one. A release build sends its own
release, `--dev` sends a build of the checkout, and `--binary` sends a file.

```sh
tuios hosts sync --dry-run    # see what would change
tuios hosts sync --dev        # install a build of this checkout everywhere
```

The daemon on a host keeps running the old version, and its sessions keep running. The row for the host gives the command to move it. Add `--restart` to move them in the same run. Each daemon is [upgraded live](#upgrading-the-daemon-without-ending-programs) where it can be, keeping every program in its panes, and restarted where it cannot, with the reason in its row: a daemon from before live upgrades, or one that refuses. A restarted daemon's sessions come back with their layouts and new shells. sync lists the sessions and the programs that a restart would end, and asks first. See [`tuios hosts sync`](CLI_REFERENCE.md#tuios-hosts-sync).

## Starting the Daemon on a Host

A link reaches a host only when a tuios daemon runs there. When none runs,
`tuios hosts test NAME` reports `no_daemon` and prints the command to run on
the host. To start the daemon from this machine, add `--start`:

```sh
tuios hosts test build --start    # start the daemon on build if it does not run
tuios hosts sync build --start    # install tuios on build if needed, then start it
```

`hosts test --start` does not install tuios. On a host with no tuios, use
`hosts sync --start`.

A daemon that a link started ends when the host restarts.
Install the service to start it at login on macOS or at boot with Linux linger. `tuios hosts sync` says which hosts have none:

```sh
tuios hosts sync build --service    # install the daemon service on build
```

See [Running the Daemon as a Service](#running-the-daemon-as-a-service). See [`tuios hosts test`](CLI_REFERENCE.md#tuios-hosts-test).

## Adding a Phone

The tuios phone app is not released yet. An Android app is in private
testing. An iOS app comes later. `tuios pair` pairs a phone with that app.

To use tuios on a phone today:

- Open tuios-web in the browser on the phone. Keep tuios-web on `localhost`
  and reach it over Tailscale or an ssh tunnel, or start it with a password.
  See [Who can connect](WEB.md#who-can-connect).
- Use [Collie](https://github.com/AltanS/collie) to talk to agents. Collie has
  its own pairing. It does not use `tuios pair`.

A phone connects to this machine over ssh and runs
`tuios stdio-proxy --as NAME`. To give the phone its key with no copy and
paste, use `tuios pair`:

```sh
tuios pair --name phone
```

1. Scan the QR code with the tuios app on the phone.
2. Compare the check code and the key fingerprint on the screen with the ones
   on the phone.
3. Type `1`, `2` or `3` to choose what the phone may do.

The phone must reach this machine, for example on the same Wi-Fi network or
on your tailnet. The code works one time, for 5 minutes. Anyone who sees the
code can try to pair until the phone does. Do not show the code on a shared
screen.

The key can only open a tuios link under the name `phone`. tuios writes a new
`[hosts.phone]` table first, and then adds the key. The table sets what the
phone may do. It holds the answer that you chose:

1. Everything you can do. The phone types in terminals, starts programs, and
   reads and saves files. What it starts runs with your rights.
2. See and answer agents. The phone sees terminals and conversations, sends
   mail, answers questions and approves commands.
3. Only look. The phone sees terminals and agents. It sends nothing.

To give another list, use `--allow`, for example `--allow list,mail,open,write`.
To change the list later, edit `allow` in `[hosts.phone]` in `config.toml`. Then
run `tuios config apply` in a terminal outside tuios. The running daemon applies the list when you accept the key in a terminal outside tuios.
When you pair the phone again, the other keys of its table stay as they are.
In a tuios pane, run `tuios config apply` outside tuios after you pair. See
[`tuios pair`](CLI_REFERENCE.md#tuios-pair) for each flag and the protocol.

To remove the phone, run `tuios hosts remove phone`. It removes the line that
ends in `tuios-pair:phone` from `~/.ssh/authorized_keys`, and then the
`[hosts.phone]` table from `config.toml`. A paired key whose table is gone
may do nothing here: the daemon refuses every call from it, also on a link
that is already open.

## Machines on a Tailnet

If this machine is on a [Tailscale](https://tailscale.com) tailnet, tuios can
list the machines on it and offer them as addresses:

```bash
tuios hosts tailnet
```

```
   arch-btw          arch-btw.example.ts.net          offline
 + ente              ente.example.ts.net
 = forgejo           forgejo.example.ts.net           already the host forgejo
   my-phone          my-phone.example.ts.net          cannot run tuios (iOS)
```

Add one:

```bash
tuios hosts add ente --tailnet
```

**Nothing is added on its own.** This is the same rule the ssh_config aliases
follow: a host exists because you named it. What is discovered is what to type,
not what to connect to.

**Nothing new is dialled either.** A host added this way is reached over ssh like
every other host. A MagicDNS name resolves like any other name, so the tailnet is
how the name resolves and how the traffic is carried, and tuios does not open a
tailnet connection itself. That also means ssh over a tailnet already worked
before this existed: you could always write the MagicDNS name as an address by
hand. This saves you the typing and tells you what is there.

tuios asks the `tailscaled` already running on this machine, through the local
API, which is the same thing `tailscale status` asks. It needs no root, no
auth key, and no operator setting. A machine with no tailscale on it gets an
empty list and behaves exactly as it did before.

Every machine is listed, offered or not, and one that is not offered says why.
By default a machine is left out when it is offline, when it is this machine,
when it was shared in from another tailnet, or when it runs an operating system
that cannot host a tuios daemon.

Change any of that in the `[tailscale]` table:

```toml
[tailscale]
# Offer tailnet machines as addresses at all.
enabled = true
# Which form of address: "dns" is the MagicDNS name and works anywhere on the
# tailnet, "name" is the short name and needs a search domain, "ip" is the
# 100.x address and needs no DNS.
addr = "dns"
# An ssh login put in front of every address.
user = "ubuntu"
# The operating systems to offer. An empty list offers every machine.
os = ["linux", "macOS", "windows"]
# Offer machines that are offline, this machine, and machines shared in.
offline = false
self = false
shared = false
# Glob patterns matched against the short name and the MagicDNS name.
# exclude wins over include.
include = ["*"]
exclude = ["*-pad-*"]
# How many to offer.
max = 50
# Where the tailscaled local API socket is, if it is not in the usual place.
socket = ""

# Per-machine logins, which win over the user above. This has to come last,
# because everything after a sub-table heading belongs to it.
[tailscale.users]
build = "root"
```

For a script or an agent, `tuios hosts tailnet --json` gives every machine with
`offered` and, when it is false, `skipped` saying which rule left it out.

### Tailscale SSH check mode

Tailscale SSH can hold a login until you approve it in a browser. This is
"check" mode. ssh then waits, and Tailscale prints a link to open:

```
# Tailscale SSH requires an additional check.
# To authenticate, visit: https://login.tailscale.com/a/l1d9c7e392d3020
```

tuios reads this link and shows it.

- **The rail** shows "sign in" beside the host, in the colour of an agent that
  needs you. Click "sign in", or move the cursor to it and press Enter, to open
  the sign-in page in your browser. The notice names the domain of the page and
  the host. A click on the name of the host still folds its group. Hover the
  host to see why it waits. On an ssh or web client, tuios cannot start your
  browser. It shows the address in a notice and puts it on your clipboard.
- **Only a Tailscale address opens.** The link comes from ssh's error output,
  and anything on the host can print there. tuios shows and opens it only when
  it is https on `login.tailscale.com` or `controlplane.tailscale.com`, matched
  exactly. For any other address, the rail says "The sign-in link from NAME is
  not a Tailscale address, so tuios did not open it." Run ssh to the host in a
  terminal to see it. With Headscale, give the origin of your server for that
  host: `tailscale_login = "https://headscale.example"` in `[hosts.NAME]`.
- **The daemon's link** waits up to 10 minutes on one page. It goes on when you
  sign in, and the host comes up on the rail with no other step. When Tailscale
  ends the wait, the link asks again and shows a new page. After you open a
  page from the rail or with `tuios hosts signin`, the link asks again every few
  seconds for two minutes.
- **`tuios hosts`** shows the status "sign in", with the page to open and the
  command that opens it. In `--json` the status stays `tailscale_check`, with
  `approval_url`.
- **`tuios hosts signin [NAME]`** opens the sign-in page of each host that
  waits, or of the named host. With no desktop, as over ssh, it prints the
  address. `--print` prints it and opens nothing. `--json` prints
  `{"hosts":[{"host","url","opened","note"}]}`.
- **`tuios hosts test`** and **`tuios hosts add`** report `tailscale_check`
  with the link. Open it, approve the login, then run the command again.
- **`tuios hosts sync`** on a terminal lists the link of each host that waits.
  Then it asks to wait up to 5 minutes. Each host continues when you approve
  its login. Without a terminal, or with `--json`, the host fails at once.
  Its row has `"error_kind": "tailscale_check"` and `approval_url`.

All ssh calls of one `hosts sync` run to a host use one shared connection.
Thus one approval covers the whole run. The connection uses a private socket
in `$XDG_RUNTIME_DIR` and stops when the run ends.

If the tailnet policy refuses the login, tuios names the user it refused. The
row has `"error_kind": "tailscale_policy"`. Change the user in the `addr` of the
host in `[hosts]`, for example `addr = "ubuntu@ente"`.

## Copying

Copying is the one gesture in a terminal with no result to look at: the text
does not change, and the selection usually disappears. So a copy sweeps a band
of light across the cells that were taken, once, and then it is gone.
Set `appearance.motion` to `none` to turn the sweep off.

```toml
[appearance.selection]
flash = true
flash_ms = 420
flash_color = "#FFF3C4"
# diagonal, diagonal-reverse, horizontal, vertical
flash_style = "diagonal"
```

The shape is a choice because which one reads best depends on what you copy.
A diagonal falls across a paragraph. A horizontal one crosses a single long
line properly, where a diagonal barely leans at all over one row. A vertical
one moves down a tall narrow block, which the other three cross in an instant.

The same table holds the colours a pane marks text with: the selection, search
matches, the match under the cursor, and the copy mode cursor. They follow the
theme nowhere else in tuios, because they are the one part of a pane's colours
tuios chooses rather than the program running in it, so they are settings. A
text colour left empty keeps the colour the program wrote, and tints only the
background behind it.

`multi_format` is the format that multi copy mode starts with: `plain`,
`markdown` or `json`. Multi copy mode copies the selection of each pane in the
multifocus set. See [Multi copy mode](LAYOUT_MODES.md#multi-copy-mode).

```toml
[appearance.selection]
multi_format = "plain"
```

`copy_entry` sets where the copy cursor starts when copy mode starts. `cursor`
is the terminal cursor, usually the prompt line, as in tmux. `center` is the
first column of the middle row. In multi copy mode, each pane starts at its own
cursor. See [Copy mode](KEYBINDINGS.md#copy-mode) for the search keys.

```toml
[appearance.selection]
copy_entry = "cursor"
```

`copy_command` is a command that gets each yank in copy mode on stdin. The
clipboard gets what the command writes to stdout. When the command exits 0
and writes nothing, the clipboard does not change. When the value is empty,
the default, `y` copies the selection as it is. See
[Pipe a yank through a command](KEYBINDINGS.md#pipe-a-yank-through-a-command).

```toml
[appearance.selection]
copy_command = "tr -s ' '"
```

`osc52_write` controls what happens when a program in a pane sets the
clipboard with OSC 52. An editor uses OSC 52 to yank over ssh. Any output can
also carry OSC 52, for example a file that a program prints.

| Value | What happens |
|---|---|
| `off` | The host clipboard does not change. |
| `ask` | The dock shows a message. Click the message to copy the text. |
| `focused` | The focused pane copies. Other panes ask. This is the default. |
| `on` | Every pane copies. |

When the focused pane copies text with a line break or a control character,
the dock shows one line for that pane. A one-line copy shows nothing. A click
on an ask copies only the text that the dock showed. If the text changes
first, click the new message.

A pane that runs without the daemon keeps its own copy of the text. The
program reads it back with an OSC 52 query. A pane under the daemon keeps no
copy. An OSC 52 query in that pane always gets an empty answer.

```toml
[appearance.selection]
osc52_write = "focused"
```

A paste into a pane drops ESC and the other control characters from the text.
Tabs and line breaks stay. Text that holds `ESC[201~` cannot end a bracketed
paste early.

The scrollback browser draws from the same two places: the theme for its
chrome, and these settings for its search and selection, so a match there and
a match in a pane are the same colour.

## Where State Lives

| What | Path |
|---|---|
| Saved session state | `$XDG_STATE_HOME/tuios/sessions/<name>.json` (typically `~/.local/state/tuios/sessions/`) |
| Mail, queued prompts and holds | `$XDG_STATE_HOME/tuios/sessions/messages/messages.log`, mode 0600 |
| Archived bad state | `$XDG_STATE_HOME/tuios/sessions/archive/`, pruned after 14 days |
| Daemon socket | `$XDG_RUNTIME_DIR/tuios/tuios.sock`. Without `XDG_RUNTIME_DIR`, `/run/user/<uid>/tuios/tuios.sock` on Linux, falling back to `/tmp/tuios-<uid>/tuios.sock` |
| Daemon PID file | the socket path with `.pid` appended |
| A named server's socket | `<socket folder>/servers/<name>/tuios.sock` (on Windows, `%LOCALAPPDATA%\tuios\servers\<name>\tuios.sock`) |
| A named server's state | `$XDG_STATE_HOME/tuios-servers/<name>/tuios/`, holding its sessions and `daemon.log` |

The socket lives in the runtime directory and does not survive a reboot, which is
correct: the daemon does not either. Saved session state lives in the state
directory and does survive, which is why a session can be resurrected after a
reboot.

### One daemon per user

A desktop session sets `XDG_RUNTIME_DIR`. A command run over ssh often does
not: a host link, `tuios hosts sync`, or a paired device. tuios picks the same
socket for both, so one user on one machine always reaches one daemon:

1. `$XDG_RUNTIME_DIR/tuios`, when the variable is set.
2. `/run/user/<uid>/tuios`, when the variable is unset and `/run/user/<uid>`
   is a directory that belongs to you and has mode `0700`. systemd makes it at
   login, for ssh logins too. macOS skips this step.
3. `/tmp/tuios-<uid>` otherwise.

An older tuios started its daemon in `/tmp/tuios-<uid>` when it ran over ssh.
When the socket from steps 1 or 2 is `/run/user/<uid>/tuios/tuios.sock`, a
command also looks for a live daemon in `/tmp/tuios-<uid>`:

- Only the daemon in `/tmp` answers: the command uses it. It does not start a
  second daemon. After that daemon stops, the next one starts in `/run/user`.
- Both answer: the daemon in `/run/user` wins, except for a command in a pane
  of the daemon in `/tmp`. That command reaches its own daemon, which
  `TUIOS_SOCKET` names. Otherwise, a command at a terminal says once that the
  other daemon runs, and gives its process ID. See
  [Two daemons on one machine](CLI_REFERENCE.md#two-daemons-on-one-machine).

tuios looks in `/tmp/tuios-<uid>` only when that directory belongs to you and
only you can open it.

### Running a separate daemon

`--server NAME` runs a command against a daemon of its own, named NAME. A named
server has its own socket, its own saved sessions, resurrection archive and
daemon log, and nothing in it is visible to the default daemon or to another
named one. Configuration is shared by all of them.

```bash
tuios --server scratch new work --detach   # starts the scratch daemon
tuios --server scratch ls                  # its sessions, and "Server: scratch (<socket>)"
tuios ls                                   # the default daemon, unchanged
tuios --server scratch kill-server         # stops only the scratch daemon
```

`TUIOS_SERVER=NAME` does the same for every `tuios` in a shell, and `--server`
wins over it. A named server's daemon gives its panes `TUIOS_SERVER`, so a
`tuios` run in one of them reaches that server, the `tmux` and `herdr` links
included. `--server ""` reaches the default daemon from there. A name is 1 to
14 letters, digits, `-` and `_`. `tuios ls --json` gives each row of a named
server a `server` field. The default server's rows have none.

The scope is held by tuios itself: `XDG_RUNTIME_DIR` and `XDG_STATE_HOME` keep
their values, in tuios and in every pane, so programs in a pane that use those
folders (a Wayland client, `systemctl --user`, an editor's undo history) find
their own folders where they always are.

`XDG_RUNTIME_DIR` (on Windows, `LOCALAPPDATA`) and `XDG_STATE_HOME` still choose
where all of this lives, so pointing them at directories of your own gives a
daemon, and every named server under it, a wholly separate tree. A runtime
directory other than `/run/user/<uid>` gives a daemon of its own, and tuios does
not look in `/tmp` for it:

```bash
export XDG_RUNTIME_DIR=/tmp/scratch/run XDG_STATE_HOME=/tmp/scratch/state
mkdir -p "$XDG_RUNTIME_DIR" && chmod 700 "$XDG_RUNTIME_DIR"
tuios new scratch --detach      # starts a daemon at /tmp/scratch/run/tuios/tuios.sock
```

`TUIOS_SOCKET` does not choose a daemon. tuios sets it in every pane to the
socket of the daemon that runs the pane, so a program can find that daemon, and
every process started from the pane inherits it. A command that finds
`TUIOS_SOCKET` naming a different socket where no daemon is listening refuses
and says what to set, because that is someone expecting it to select a daemon.
When it names the socket the command uses, or another live daemon (a script in
a pane that set its own `XDG_RUNTIME_DIR`), the command runs against the daemon
`XDG_RUNTIME_DIR` names.

### The tuios-server binary

`tuios-server` runs the daemon alone, with no TUI and no command line. It is
experimental. The `tuios` binary stays the supported way to run a daemon.

The daemon runs some helper programs from the `tuios` binary: the agent
protocol bridge, the `herdr` link, `SSH_ASKPASS`, program resume and a
plugin's `TUIOS_BIN`. Give the path of the `tuios` binary with `--tuios`:

```bash
tuios-server --tuios /usr/local/bin/tuios
```

Without `--tuios`, the server uses the `tuios` binary in its own folder, then
the `tuios` binary on `PATH`. When it finds none, it logs a warning and turns
these helpers off. A pane then gets no `SSH_ASKPASS` and no `herdr` link, and a
saved program restores as a plain shell.

`tuios-server` cannot hand over its panes in a live upgrade.
`tuios daemon upgrade` fails with `upgrade_refused`. To change the build, stop
the server and start it again.

## Local Network Access on macOS

On macOS 15 and later, a program needs permission to connect to devices on
your local network. The permission belongs to an app, not to a command-line
program. A daemon that a terminal started gets the permission of that terminal
app. When the terminal app quits, the daemon continues without an app. Then
programs in your panes get `No route to host` for local addresses, such as a
NAS, a router or a Kubernetes API server. Programs from Apple, such as
`/usr/bin/curl` and `/usr/bin/nc`, and connections to the internet continue to
work. See [issue #1133](https://github.com/Gaurav-Gosain/tuios/issues/1133).

To check for this problem, look at the parent of the daemon. A parent process
ID of 1 means that the app that started the daemon is gone. A daemon that the
TUIOS Daemon app (below) started has `tuios-daemon-app` as its parent:

```bash
ps -o pid,ppid,command -p "$(pgrep -f 'tuios daemon' | head -1)"
```

To fix it, run the daemon as an app of its own.
Save your work in all panes first. The `kill-server` command stops their programs.

```bash
tuios daemon-app install          # write and sign ~/Applications/TUIOS Daemon.app
tuios kill-server                 # run this in a terminal outside tuios
tuios                             # starts the daemon through the app
```

Then, in a pane, connect to a device on your local network. When macOS asks
about TUIOS Daemon, click Allow. If you see no question, turn on TUIOS Daemon
in System Settings > Privacy & Security > Local Network. The permission is for
all panes of every daemon that the app starts.

- **Each new daemon starts through the app.** `tuios`, `tuios new`,
  `tuios start-server` and `tuios restart-server` start the daemon with
  `open -a`, and give it the environment of the command that started it. Set
  `TUIOS_NO_DAEMON_APP=1` to start a daemon directly for one command.
- **Do not install the app again after you allow it.** The permission is tied
  to the signature of the app, and each install makes a new signature.
  `tuios daemon-app install` stops when the app exists. `--force` replaces
  it, and then you must allow TUIOS Daemon again.
- **An update of tuios does not change the app.** The app starts the tuios at
  the path that `tuios daemon-app status` shows, normally the link that your
  package manager keeps, such as `/opt/homebrew/bin/tuios`.
- **The app stays open while its daemon runs.** It starts the daemon as its
  child, so that macOS checks pane programs against TUIOS Daemon and not
  against the tuios binary, whose signature names it `a.out`. A signal
  that stops the app, such as `SIGTERM`, stops the daemon too. An app that
  tuios 0.13.3 or earlier wrote runs the daemon in its own place. On macOS
  27.2, install it again with `tuios daemon-app install --force`.
- **To start the daemon at login**, add `--login`. It writes a LaunchAgent and
  shows the `launchctl` command that loads it. A daemon that the login item
  starts gets the environment of your login shell.
- **Other protected resources.** macOS checks pane programs against the app.
  The app asks for the local network and the microphone. A request for
  another resource, such as the camera, is refused without a question.
- `tuios daemon-app status` shows the app, the tuios it starts and the login
  item. `tuios daemon-app uninstall` removes the app and the login item. The
  entry in System Settings can stay.

### If Local Network never turns on

Sometimes macOS keeps an old decision for the app and does not ask again. This
can occur after you used another app that started the daemon. Then panes still
get `No route to host`. Reset the permissions of the app, so that macOS asks
again. Save your work in all panes first.
The reset affects all permissions for this app. The second command stops the programs in your panes.
Run these commands in a terminal outside tuios.

```bash
tccutil reset All "$(osascript -e 'id of app "TUIOS Daemon"')"
tuios kill-server && tuios
```

Click Allow on each question. If macOS does not ask about the local network,
look in System Settings > Privacy & Security > Local Network. If that does not
help, restart the Mac. `tccutil` can only reset a permission. It cannot give one.

- `tccutil list` does not show the local network permission. To check it,
  connect to a device on your local network from a pane.
- The Local Network list can show the app as `tuios`, not as TUIOS Daemon.

## Limitations

- **Screen contents and scrollback survive a daemon restart only as saved
  history.** The daemon keeps them in memory and saves them to disk. A restored
  pane shows the saved history above a divider, with a new shell under it. After
  a crash, the history is as old as the last save. The setting
  `persist_scrollback = false` turns the save off, and then only a detach keeps
  them. A running program and its live screen never survive the daemon.
- **Working directory capture needs Linux or macOS.** The daemon reads where
  each shell is from the process itself: `/proc/<pid>/cwd` on Linux, and
  `proc_pidinfo` (libproc) on macOS, which needs no cgo. On other platforms
  (Windows, the BSDs) the read has no answer and restoration falls back to
  spawning the shell in its default directory. Everything else about the
  restore is unaffected.
- **A crash loses the last couple of seconds of structural change, and up to 30
  seconds of working-directory drift.** Structural changes are saved within a
  couple of seconds; the directory each shell is sitting in is captured on the
  30-second tick, so a `cd` immediately before a `SIGKILL` may not survive.
- **Restored shells use the daemon's environment.** No client is connected at
  restore time, so the shell comes from the daemon process's `$SHELL` and
  inherits the daemon's environment, not that of whichever terminal you later
  attach from.
- **Panes never inherit `TMUX` or `TMUX_PANE`.** Every pane starts from the
  environment of the process that spawns it, less these two, whether it is a
  daemon pane, a pane hosted for another machine, or a standalone pane. A tuios
  started from inside tmux used to pass them on, and a program in the pane then
  believed it was in a tmux pane: Codex wrapped its notifications in tmux
  passthrough, which tuios drops, and an agent that opens panes through tmux
  reached the outer tmux. Running tmux inside a tuios pane still works, and no
  longer warns about nesting.
- **Panes never inherit an agent tool call's session variables or its
  `NO_COLOR`.** A command such as `tuios new --detach` starts a daemon when
  none is running, and the daemon keeps that command's environment. When an
  agent ran it, every pane used to get the agent's session and tool-call
  variables, such as Codex's `CODEX_THREAD_ID` and `CODEX_CI` or Claude Code's
  `CLAUDECODE` and `CLAUDE_CODE_SESSION_ID`, the `AI_AGENT` marker and Codex's
  `CODEX_SANDBOX` variables, along with the `NO_COLOR` the
  tool call sets for its own output. Programs in every pane then drew without
  colour, and a Codex started in a pane was taken for a nested session, so the
  pane never reported its state. These are removed, together with `CLICOLOR`,
  `CLICOLOR_FORCE` and `FORCE_COLOR`; `CODEX_HOME`, `CODEX_API_KEY` and
  `CLAUDE_CONFIG_DIR` stay. Other variables, such as `GIT_PAGER`, still come
  from the daemon's environment. To have `NO_COLOR` in every pane, set it in
  your shell's startup file, or pass it with `--env` to `start-agent` and
  `fan`.
- **Resurrection restores structure, not work.** It is a way to get your layout
  and directories back, not a way to survive a crash without losing anything.

## Related Documentation

- [CLI_REFERENCE.md](CLI_REFERENCE.md): every command-line option
- [protocol.md](protocol.md): the JSON verb protocol for controlling the daemon
- [KEYBINDINGS.md](KEYBINDINGS.md): default keybindings
- [HOOKS.md](HOOKS.md): shell commands run on session and window events
