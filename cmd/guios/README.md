# guios

guios is the desktop app of tuios, for macOS, Linux and Windows. It is
built with [MyGo](https://github.com/Gaurav-Gosain/mygo).

> **Experimental.** guios is new. Its look, its keys and its settings can
> change in a release.

guios is a client of the tuios daemon. It shows the sessions, workspaces,
panes and agents of the daemon in one window. When no daemon runs, guios
starts one. The panes keep running when you quit guios.

## What it does

- **Panes**: tiled panes, multifocus, picture in picture and the pane
  navigator.
- **Go to**: one picker for agents, sessions, workspaces and panes.
- **Agents**: the agents view with subagent rows, a recap, a filter,
  groups and bulk marks.
- **Changes**: stage and unstage hunks of an agent's changes, put a note on
  a line, and ship from the Changes tab.
- **Inbox**: system notifications for what waits for you, and a menu bar
  popover on macOS.
- **Keep awake**: Settings > General keeps the machine awake while agents
  work.
- **Keys**: guios reads its keys from `[keybindings.gui]` in
  `config.toml`, and has the keybind presets and the look picker. See
  [Keybindings](../../docs/KEYBINDINGS.md).
- **Mouse**: the pane gestures of the TUI. The guios help lists them.

## Mouse

| Gesture | What it does |
| --- | --- |
| drag title bar | Move a pane |
| alt+drag | Move a pane, also over a program that uses the mouse |
| alt+right-drag | Resize a pane from the nearest corner. It never opens the menu |
| ctrl+drag | Move a pane. The pane drops when you release ctrl |
| ctrl+shift+click | Add a pane to multi-select, or remove it (cmd+shift+click on macOS) |
| drag pane border | Resize one edge: a divider or a floating side |
| ctrl/shift+right-click | Open the pane menu, also over a program that uses the mouse |

On a tiled pane, a move swaps the pane or splits it beside another pane, and
a resize moves the dividers. On a floating pane, a move and a resize change
its rectangle. `appearance.alt_drag = false` in `config.toml` turns off
alt+drag.

A window manager can take a gesture before guios gets it. If alt+drag moves
the whole window, change the modifier of the window manager. For example,
OmniWM on macOS can use Option for its own move and resize.

## Build and run

```sh
scripts/guios-app.sh                 # this machine
scripts/guios-app.sh darwin/arm64    # another platform
```

The script builds a tuios of the same commit and puts it in the app. The
app goes to `cmd/guios/build/<os>-<arch>/`. Signing and the disk image
need macOS.

guios looks for tuios in this order: next to its own executable, in the
`Resources` folder of the app, on `PATH`, on the login `PATH`, then in
`/opt/homebrew/bin`, `/usr/local/bin`, `~/.local/bin`, `~/go/bin` and
`~/.nix-profile/bin`.

## Environment

| Variable | What it does |
|----------|--------------|
| `GUIOS_TUIOS` | The path of the tuios binary to use. |
| `GUIOS_HOME` | The folder of guios state. The default is `guios` in the user config folder. |
| `GUIOS_CONFIG` | The guios settings file. The default is `$XDG_CONFIG_HOME/guios/config`. |

## Upstream

guios started as a fork of [kero](https://github.com/egoist/kero).
`UPSTREAM` names the commit, and `LICENSE.kero` and `NOTICE` hold its
license.
