<div align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="./assets/brand/banner-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="./assets/brand/banner-light.svg">
    <img alt="tuios: a terminal window manager that knows what your agents are doing. Tilly, a small purple CRT whose screen is a tiled layout, stands beside the tuios wordmark and a tiled terminal session." src="./assets/brand/banner-light.svg" width="100%">
  </picture>

  <p><strong>TUIOS: Terminal UI Operating System</strong></p>

  <a href="https://github.com/Gaurav-Gosain/tuios/releases"><img src="https://img.shields.io/github/release/Gaurav-Gosain/tuios.svg" alt="Latest Release"></a>
  <a href="https://pkg.go.dev/github.com/Gaurav-Gosain/tuios?tab=doc"><img src="https://godoc.org/github.com/Gaurav-Gosain/tuios?status.svg" alt="GoDoc"></a>
  <a href="https://deepwiki.com/Gaurav-Gosain/tuios"><img src="https://img.shields.io/badge/Ask-DeepWiki-1f6feb" alt="Ask DeepWiki"></a>
  <br>
  <a title="This tool is Tool of The Week on Terminal Trove, The $HOME of all things in the terminal" href="https://terminaltrove.com/"><img src="https://cdn.terminaltrove.com/media/badges/tool_of_the_week/png/terminal_trove_tool_of_the_week_green_on_dark_grey_bg.png" alt="Terminal Trove Tool of The Week" style="width: 250px;" /></a>
  <a href="https://trendshift.io/repositories/19270" target="_blank" rel="noopener noreferrer"><img src="https://trendshift.io/api/badge/repositories/19270" alt="Gaurav-Gosain/tuios on Trendshift" width="250" height="55"/></a>
  <br>
  <a href="https://ko-fi.com/gauravgosain">
    <picture>
      <source media="(prefers-color-scheme: dark)" srcset="./assets/brand/kofi-dark.svg">
      <source media="(prefers-color-scheme: light)" srcset="./assets/brand/kofi-light.svg">
      <img alt="tuios is free and built by one person. A coffee keeps it going. Support tuios on Ko-fi at ko-fi.com/gauravgosain." src="./assets/brand/kofi-light.svg" width="720">
    </picture>
  </a>
</div>

<picture>
  <source srcset="./assets/demo.avif" type="image/avif">
  <img alt="TUIOS" src="./assets/demo.gif">
</picture>

TUIOS is a modern terminal multiplexer and window manager built with Go. It provides a vim-like modal interface with multiple terminal panes, workspaces, BSP tiling, kitty graphics protocol support, and a command palette, all running inside your existing terminal. A daemon keeps sessions alive, reaches sessions on your other machines, and lets the coding agents in your panes report their state and message each other.

Built on the Charm stack (Bubble Tea v2, Lipgloss v2), TUIOS features event-driven rendering for low CPU use at idle, flicker-free kitty image passthrough, and comprehensive keyboard/mouse interaction.

## Documentation

Read the documentation at **[tuios.dev](https://tuios.dev)** or in the [`docs/`](./docs/) folder. Try tuios in your browser at **[tuios.dev/learn](https://tuios.dev/learn)**. Run `tuios tutor` for the same tour in your terminal. The tutor uses a practice shell and saves your progress locally.

What changed in v0.14.0 is in the [release notes](docs/release-notes/v0.14.0.md).

### Quick Links
- **[Getting Started](https://tuios.dev/docs/getting-started)**: Install and first session
- **[Keybindings](docs/KEYBINDINGS.md)**: Default keys and how to rebind them
- **[BSP Tiling](docs/BSP_TILING.md)**: Tiling with preselection and split control
- **[Layout Modes](docs/LAYOUT_MODES.md)**: BSP, master-stack and scrolling layouts, every window, multifocus
- **[Configuration](docs/CONFIGURATION.md)**: Customize keybindings, themes, and behavior
- **[Hooks](docs/HOOKS.md)**: Run shell commands on window, session and agent events
- **[Themes](docs/THEMES.md)**: Built-in themes and custom theme JSON
- **[Glyph sets](docs/GLYPHS.md)**: The characters the chrome is drawn with
- **[CLI Reference](docs/CLI_REFERENCE.md)**: All command-line options
- **[Tape Scripting](docs/TAPE_SCRIPTING.md)**: Automate workflows
- **[Sessions](docs/SESSIONS.md)**: Daemon mode, attach/detach, other machines, and what survives
- **[Agents](docs/AGENT_STATE.md)**: Running coding agents in tuios: state, the Inbox, approvals, fleets, other machines, grants and MCP
- **[Program Status](docs/PROGRAM_STATUS.md)**: OSC 7501 from any program, `tuios status`, and the reports tuios sends to its own terminal
- **[tmux Shim](docs/TMUX_SHIM.md)**: Run tools that drive tmux, such as Claude Code agent teams
- **[Rex](docs/REX.md)**: Use tuios from the Rex terminal, and open Rex blocks as tuios panes
- **[TRP](docs/TRP.md)**: Reach the daemon of another machine over the tuios remote protocol (experimental)
- **[Control Protocol](docs/protocol.md)**: JSON verb protocol for driving the daemon
- **[Architecture](docs/ARCHITECTURE.md)**: Technical design

<details>
<summary>Table of Contents</summary>

<!--toc:start-->
- [Installation](#installation)
- [Features](#features)
- [Quick Start](#quick-start)
- [Architecture](#architecture)
- [Performance](#performance)
- [Development](#development)
- [Support](#support)
- [Contributors](#contributors)
- [License](#license)
<!--toc:end-->

</details>

## Installation

### Package Managers

**Homebrew (macOS/Linux):**
```bash
brew install tuios
```

**Homebrew, ghostty build (Linux only):** `tuios` built with the [libghostty-vt emulator](./docs/ghostty-vt.md). It installs a binary with the same name as the `tuios` formula. Uninstall the formula first.
```bash
brew uninstall tuios
brew install gaurav-gosain/tap/tuios-ghostty
```

**Arch Linux (AUR):**
```bash
yay -S tuios-bin
```

**FreeBSD:** the [`sysutils/tuios`](https://www.freshports.org/sysutils/tuios) port. The package installs `tuios`, `tuios-web` and the shell completions.
```bash
pkg install tuios
```

**Nix:**
```bash
nix run github:Gaurav-Gosain/tuios/v0.14.0#tuios   # a release
nix run github:Gaurav-Gosain/tuios#tuios          # the latest main
nix run nixpkgs#tuios                             # the nixpkgs package
```

Put a release tag after the repo name to build that release. Without a tag, Nix builds the newest commit on `main`.

### Other Methods

```bash
# Quick install script (Linux/macOS, and Windows from Git Bash or PowerShell with WSL)
curl -fsSL https://raw.githubusercontent.com/Gaurav-Gosain/tuios/main/install.sh | bash

# Go install
go install github.com/Gaurav-Gosain/tuios/cmd/tuios@latest

# Docker
docker run -it --rm ghcr.io/gaurav-gosain/tuios:latest
```

**[GitHub Releases](https://github.com/Gaurav-Gosain/tuios/releases)**: Pre-built binaries for Linux, macOS, Windows, FreeBSD and OpenBSD, with a `checksums.txt`. The `tuios-ghostty_*` archives are `tuios` built on the [libghostty-vt emulator](./docs/ghostty-vt.md), for Linux, macOS and Windows on amd64 and arm64.

To build `main` from source, use Go 1.27.3 or later. For a release, check the Go version in its `go.mod`.

**Updating.** If you installed with the quick install script or a release
binary, `tuios update` fetches the newest release and puts it in place
(`tuios update --check` just reports). Everything else has a package manager
that owns the binary, so use that instead; `tuios update` detects which you have
and prints the right command rather than overwriting it.

**Images and input methods on Windows.** The built-in console host drops
sixel images before tuios receives them. Use `conpty.dll` and `OpenConsole.exe`
together to display sixel images. The pair also keeps the candidate window
of your input method at the cursor.

Download the
[Microsoft.Windows.Console.ConPTY](https://www.nuget.org/packages/Microsoft.Windows.Console.ConPTY)
package. Replace `<arch>` with the architecture of `tuios.exe` (x64, x86 or arm64).
Copy both files to the folder that contains `tuios.exe`.

- `runtimes/win-<arch>/native/conpty.dll`
- `build/native/runtimes/<arch>/OpenConsole.exe`

The daemon checks for both files when it opens its first local pane.
If either file is missing, it uses the built-in ConPTY.

**Save your work in every session before you restart the daemon.**
Stopping it closes local panes and can stop their programs.
Restart only if the daemon opened a local pane before you added the files.
To restart, run `tuios kill-server` outside TUIOS. Then run `tuios start-server`.

### Upgrade or remove tuios on macOS

Use one installation method for each binary. Run `command -v tuios` to see which copy your shell finds.

If you use the deprecated tuios cask, run `brew uninstall --cask tuios`.
Then run `brew install tuios` to install the formula.
For the separate web server, run `brew install --cask gaurav-gosain/tap/tuios-web`.

**Upgrade.** Run `brew upgrade tuios` for the formula or `tuios update` for the quick install script.
The running daemon keeps its version.
Run these commands outside tuios to [upgrade the daemon](docs/SESSIONS.md#upgrading-the-daemon-without-ending-programs).

```sh
tuios daemon upgrade --check
tuios daemon upgrade
```

If tuios refuses the upgrade, read the reason before you restart.
A restart stops the programs in every pane.
If a client disconnects, run `tuios attach NAME` with your session name.

**Remove.** Save your work in all sessions. Run these commands outside tuios while the binary is still available.

1. If you installed the service, run `tuios daemon uninstall-service`. A loaded agent stays active until logout.
2. If you installed the app, run `tuios daemon-app uninstall`.
3. Run `tuios kill-server` to stop the daemon and its pane programs.
4. Run `brew uninstall tuios` for the formula. For a script installation, remove the binary from the folder the installer printed.
5. To remove the web cask, run `brew uninstall --cask gaurav-gosain/tap/tuios-web`.

Removing the binaries leaves your configuration, saved sessions, logs and manually installed completions.
Run `tuios config path` before removal to find your configuration.
The app can stay in the Local Network list in System Settings.

### Shell Completions

`tuios completion <shell>` prints a completion script for bash, zsh, fish or
PowerShell. Besides subcommands and flags, it completes values such as session
names for `--session` and configured hosts for `--host`.

```bash
# Bash needs the bash-completion package.
mkdir -p "${XDG_DATA_HOME:-$HOME/.local/share}/bash-completion/completions"
tuios completion bash > "${XDG_DATA_HOME:-$HOME/.local/share}/bash-completion/completions/tuios"
```

```zsh
# Zsh
mkdir -p ~/.zsh/completions
tuios completion zsh > ~/.zsh/completions/_tuios
```

For Zsh, add `fpath=(~/.zsh/completions $fpath)` to `~/.zshrc` before you run `compinit`.

```fish
# Fish
mkdir -p "$__fish_config_dir/completions"
tuios completion fish > "$__fish_config_dir/completions/tuios.fish"
```

```powershell
# PowerShell: add this line to your $PROFILE
tuios completion powershell | Out-String | Invoke-Expression
```

Start a new shell afterwards. Run `tuios completion <shell> --help` for more
options, or see the [CLI reference](docs/CLI_REFERENCE.md#tuios-completion).

**Requirements:** A terminal with true color support. Kitty graphics and sixel support recommended (Ghostty, Kitty, WezTerm).

## Features

![TUIOS](./assets/tuios.gif)

<table>
  <tr>
    <td width="50%"><a href="https://tuios.dev/docs/layout-modes"><img src="https://tuios.dev/shots/overview.webp" width="400" alt="tuios with four tiled panes: a git diff, a Go file, test output and a build. The sidebar lists the session, its files and four agents with their states."></a><br><b>Panes and the rail.</b> Tiled panes, and every agent's state at a glance.</td>
    <td width="50%"><a href="https://tuios.dev/docs/agent-inbox"><img src="https://tuios.dev/shots/inbox.webp" width="400" alt="The tuios Inbox listing an approval marked risky, a question and an errored agent, with the reason the approval is risky."></a><br><b>The Inbox.</b> Everything your agents wait on, in one list.</td>
  </tr>
  <tr>
    <td width="50%"><a href="https://tuios.dev/docs/agent-inbox#reviewing-an-agents-changes"><img src="https://tuios.dev/shots/review.webp" width="400" alt="The tuios review view: a file list on the left and a highlighted diff on the right, with keys for notes, hunks and files."></a><br><b>Review.</b> Read an agent's changes and send notes back to it.</td>
    <td width="50%"><a href="https://tuios.dev/docs/configuration"><img src="https://tuios.dev/shots/settings.webp" width="400" alt="The tuios settings page searched for theme. The Theme row carries a dot because it differs from the default."></a><br><b>Settings.</b> Search the settings or browse by tab.</td>
  </tr>
</table>

Each picture is a capture that tuios made of itself. Click one to read its docs page.

### Core
- **Multiple Terminal Panes**: Create, resize, drag, and organize terminal sessions
- **9 Workspaces**: Independent workspace isolation with instant switching
- **Modal Interface**: Vim-inspired Window Management and Terminal modes
- **Command Palette**: Fuzzy-searchable action launcher (<kbd>Ctrl</kbd>+<kbd>P</kbd>)
- **Launcher**: Fuzzy search everything on `$PATH` plus your installed desktop apps (<kbd>Alt</kbd>+<kbd>Space</kbd>), ranked by what you actually run. <kbd>Enter</kbd> starts it; <kbd>Tab</kbd> opens a shell with the command typed but not entered, so you can add arguments. App icons are drawn where the terminal supports kitty graphics.
- **Pane Zoom**: Zoom a pane with <kbd>z</kbd> in window mode or <kbd>Prefix</kbd>+<kbd>z</kbd>. By default, you can still see the edges of nearby panes. Set `appearance.zoom_size = 100` for full screen. A fullscreen zoom hides the shared borders, and the dockbar shows a **Z** indicator.
- **Session Rail**: A sidebar with sessions, terminals, files, git state and agents, on by default on the right (`appearance.sidebar.enabled`)
- [**Settings**](#essential-keys) lets you change how tuios works.
- **Popups**: `tuios popup -- fzf` runs a command in a floating pane that closes when it exits

### Agents
The guide is [docs/AGENT_STATE.md](docs/AGENT_STATE.md).
- **Agent State**: The pane title and the rail show when an agent works, needs input, finishes or reports an error. Run `tuios integration install claude-code` to enable reports. Codex, Gemini CLI, opencode and more work the same way. tuios also recognizes agents by their process and screen.
- **Program Status (OSC 7501)**: Any program can say what it is doing with the Program Status Protocol, or with `tuios status working --app build --progress 40`. A build, a deploy script or `brew` then shows on the rail and in the Inbox like an agent. tuios also reports its panes to a terminal that reads the protocol, such as Rex ([docs](docs/PROGRAM_STATUS.md))
- **Inbox**: Press <kbd>Prefix</kbd>+<kbd>i</kbd> to open Agents. The Inbox lists approvals, questions, mail, errors and finished turns across sessions and machines. <kbd>Prefix</kbd>+<kbd>o</kbd> jumps to the oldest. Answer a prompt from there without going to the pane, and with `[agents.approvals]` answer Claude Code, opencode, Kilo and Qwen Code permission requests with one key
- **Questions and Messages**: `tuios ask-human` puts a question with fixed answers in your Inbox. Agents mail each other with `tuios send-agent-message`, and `tuios ask-agent` asks one and waits for its answer. It never types into a pane waiting on a prompt, and replies from you are marked verified
- **Helper agents** can run beside you in a terminal or headless over ACP or the Codex app-server. Run `tuios start-agent` to start one. Use `tuios worktree new <branch> --agent <agent>` to give it a separate worktree. Run `tuios fan` to send one prompt to several agents.
- **Resume**: After a daemon restart, the Inbox offers to resume each agent conversation that was running
- **Pane grants** control what an agent can do. The grants are `read`, `write`, `mail`, `fan`, `respond`, `files`, `task` and `admin`. Use `--grants` to limit a helper.
- **MCP Server**: `tuios mcp` serves the same surface as MCP tools, read-only and held to the agent's own session unless you say otherwise
- **tmux Shim**: `tuios tmux-shim` runs tools that drive tmux, such as Claude Code agent teams, with their panes opened as tuios panes
- **Session stash** keeps files for other agents in the session. Run `tuios stash put <file>` to add a file.
- **Agent Skill**: `tuios --skill` prints the short guide an agent in a pane reads to drive tuios, and `tuios --skill TOPIC` the rest, recipes included. To move your tmux, zellij or herdr settings over, tell your agent: "Run `tuios --skill config` and move my tmux settings over."

### Machines
- **Hosts**: `tuios hosts add` names another machine, reached over ssh. `tuios hosts tailnet` lists the machines on a Tailscale tailnet
- **Remote sessions**. Run `tuios attach --host build api` to open session `api` on host `build`. Run `tuios list-windows -s build:api` to list its panes.
- **Hosted Panes**: `tuios new-window NAME --host build` runs one pane's process on another machine, in a session here
- **Global Sessions**: `tuios new NAME --global` holds panes from several machines ([docs](docs/SESSIONS.md))
- **Remote agents**. Run `tuios start-agent -s build:api claude` from a repository that also has a checkout on `build`. The agent's Inbox items appear here. Each machine's `[hosts]` policy controls access.
- **TRP (experimental)**: `tuios server --listen :7878` serves this daemon over QUIC, and `tuios connect HOST` attaches to it. Off by default ([docs](docs/TRP.md))
- **Rex**: `tuios integration install rex` adds tuios actions to Rex. `tuios rex ls` lists the sessions and blocks of Rex servers, and tuios can run as the backend of Rex ([docs](docs/REX.md))

### Apps
- **Desktop App (experimental)**: guios shows the sessions, panes and agents of the daemon in one window, on macOS, Linux and Windows ([docs](cmd/guios/README.md))
- **[Phone app (early alpha)](docs/MOBILE.md)**. Install the Android app or build it for iPhone. See the [developer guide](cmd/tuios-mobile/README.md).

### Tiling
- **BSP Tiling**: Binary Space Partitioning with spiral layout
- **Scrolling Layout**: niri-style columns on an infinite horizontal strip ([docs](docs/LAYOUT_MODES.md))
- **Master-Stack Layout**: One master pane with the rest stacked beside it
- **Smart Auto-Split**: Aspect-ratio-aware splitting (opt-in)
- **Shared Borders**: tmux-style separator lines between panes (`--shared-borders`)
- **Preselection**: Control where the next pane spawns
- **Equalize Splits**: Reset all splits to balanced ratios

### Scrollback & Copy Mode
- **Vim-Style Copy Mode**: Navigate 10,000-line scrollback with hjkl, search down with `/` and up with `?`, yank with `y`
- **Multi Copy Mode**: Copy mode on every pane of the multifocus set at once. Search once, select with `v`/`V` in each pane, and yank all selections as plain text, markdown or JSON, to the clipboard or a file ([docs](docs/LAYOUT_MODES.md#multi-copy-mode))
- **Mouse Wheel Scrollback**: The wheel scrolls history with no mode entered; typing or reaching the bottom returns to live output
- **Interactive Scrollbar**: Click or drag the right border to jump to scroll position
- **Selection Auto-Scroll**: Drag selection above/below pane to scroll
- **Scrollback Browser**: OSC 133-aware command/output block navigation
- **Scroll Position Indicator**: Shows offset/total on the bottom border

### Graphics & Protocols
- **Kitty Graphics Protocol**: Full image rendering with flicker-free video playback. `mpv --vo=kitty` works (both shm and base64), and [youterm](https://github.com/Gaurav-Gosain/youterm) works.
- **Sixel Graphics**: Sixel image passthrough (experimental, no pixel-level clipping yet)
- **Kitty Keyboard Protocol**: Progressive enhancement (CSI u) with push/pop/query support. Fish 4.x compatible; Shift+printable bypasses the protocol and sends text directly.
- **Synchronized Output**: Mode 2026 prevents screen tearing
- **Shared Memory Support**: `t=s` passthrough for mpv `--vo-kitty-use-shm`
- **Kitty animation** supports frame edits (`a=f`), composition (`a=c`) and control (`a=a`). TUIOS can also send only the changed part of a picture. In standalone mode, `TUIOS_KITTY_ANIMATION` reports host support to the pane. The daemon does not set this variable.
- **Terminal Queries**: OSC 4 palette, OSC 10-12 colors, CSI 14/16/18t sizing, DA1/DA2
- **Experimental**: Kitty text sizing protocol (OSC 66). Basic passthrough works but has known issues with scrollback and window repositioning

### Session Management
- **Daemon Mode**: Persistent sessions with detach/reattach (like tmux)
- **Session Resurrection**: Sessions come back after a daemon restart or reboot with their structure and working directories ([docs](docs/SESSIONS.md))
- **Go to anything**: One list of agents, sessions, workspaces and panes (<kbd>Prefix</kbd>+<kbd>G</kbd>; <kbd>Prefix</kbd>+<kbd>S</kbd> opens it on the sessions)
- **Layout Templates**: Save/load window arrangements with working directories and startup commands
- **Layout CLI**: `tuios layout list`, `tuios layout delete`, `tuios layout export`

### Automation
- **Tape Scripting**: DSL for recording and replaying terminal workflows
- **Tape Recording**: Record live sessions (<kbd>Prefix</kbd>+<kbd>T</kbd> <kbd>r</kbd>)
- **Headless Execution**: `tuios tape exec` runs a tape against a running daemon session
- **Layout Export**: Convert layouts to tape scripts for sharing

### Discovery & Navigation
- **Which-key popup**. Press the prefix key. Wait for the list of keys (`appearance.whichkey_enabled`, [docs](docs/KEYBINDINGS.md))
- **App Launcher**: <kbd>Alt</kbd>+<kbd>Space</kbd> runs anything on `$PATH`, frecency-ranked, with desktop-entry names and icons
- **Keybind Manager**: <kbd>Prefix</kbd>+<kbd>k</kbd> in-app, or `tuios keybinds doctor` and `tuios keybinds explain <key>` from the shell
- **Multifocus**: Broadcast typing to several panes at once, `Ctrl`+`Shift`+click to select ([docs](docs/LAYOUT_MODES.md#multifocus))

### More
- **Showkeys Overlay**: Display pressed keys for presentations
- **Spotlight**: Light one area of the screen and dim the rest, for demos and recordings (`[spotlight]` config table)
- **Screenshots**: `tuios screenshot` renders a pane to PNG, SVG, ANSI, HTML or text
- **Dock Components**: Your own commands drawn in the dock, updated on events, from a running command, or by polling ([examples](examples/dock/README.md))
- **Customizable Keybindings**: TOML configuration with Kitty protocol support
- **Hooks**: Run shell commands when you attach, switch workspaces or open a pane, or when an agent changes state ([docs](docs/HOOKS.md))
- **Mouse Support**: Wheel scrollback, drag-to-select with copy on release, double-click word and triple-click line, window drag, resize, scrollbar
- **SSH Server Mode**: Remote terminal multiplexing
- **Web Terminal Mode**: Browser-based access (separate `tuios-web` binary)
- **Themes**: Bundled themes plus custom themes from JSON, with chrome designed for truecolor, 256 and 16 colours and for light themes ([docs](docs/THEMES.md))
- **Host Colours**: tuios asks your terminal for its colours, passes them to programs that ask, and follows its light and dark switch
- **Backgrounds**: `appearance.background` paints empty cells with the theme's background or a colour of your own, per surface if you like
- **Motion**: `appearance.motion` is `none`, `basic` or `full` (fades, the working shimmer, confetti)
- **Glyph Sets**: Choose the characters the chrome is drawn with ([docs](docs/GLYPHS.md))

## Quick Start

```bash
tuios                    # Launch TUIOS
tuios --show-keys        # Launch with key overlay for learning
tuios --standalone       # Launch without the daemon, for this run only
```

Inside tmux with its default keys, press <kbd>Ctrl</kbd>+<kbd>B</kbd> twice to send the prefix to tuios.
Then press <kbd>?</kbd> to open tuios Help. Press <kbd>?</kbd> again to close it.
To detach from tuios, press <kbd>Ctrl</kbd>+<kbd>B</kbd> twice and then <kbd>d</kbd>.
A single <kbd>Ctrl</kbd>+<kbd>B</kbd> followed by <kbd>d</kbd> detaches tmux.

`tuios` attaches to a daemon-backed session, so the session outlives the
terminal window it started in. New panes are tiled. See
[SESSIONS.md](docs/SESSIONS.md) to turn either off.

In **terminal mode**, the program in the active pane receives your keys.
In **window mode**, single keys control panes and workspaces.
Choose **Keyboard** at first start to use window mode by default.

### Essential Keys

On an empty screen, press <kbd>n</kbd> to open your first pane.
With **Keyboard**, press <kbd>i</kbd> to type in that first pane.
With **Simple controls** or **tmux keys**, you can type immediately by default.
If you keep window mode on, press <kbd>i</kbd> first.

The default prefix is <kbd>Ctrl</kbd>+<kbd>B</kbd>. Release both keys before you press the next key.

| Task | Keyboard or Simple controls | tmux keys |
|------|-----------------------------|-----------|
| Open Settings | Prefix then <kbd>,</kbd> | Prefix then <kbd>Shift</kbd>+<kbd>C</kbd> |
| Open another pane | Prefix then <kbd>c</kbd> | Prefix then <kbd>t</kbd> then <kbd>n</kbd> |
| Go to the next pane | Prefix then <kbd>n</kbd> | Prefix then <kbd>o</kbd> |
| Zoom a pane or restore its size | Prefix then <kbd>z</kbd> | Prefix then <kbd>z</kbd> |
| Close the current pane | Prefix then <kbd>x</kbd> | Prefix then <kbd>x</kbd> |
| Detach and keep your programs running | Prefix then <kbd>d</kbd> | Prefix then <kbd>d</kbd> |

Run `tuios ls` to find your session. Run `tuios attach NAME` with the session name to return.
Use quotes around a name with spaces, as in `tuios attach 'api logs'`.
In standalone mode, you cannot detach or create sessions. Quitting closes all panes.

Press the prefix and then <kbd>?</kbd> to open Help. Press <kbd>/</kbd> to search for a key or action.

### More shortcuts for Keyboard

| Key | Action |
|-----|--------|
| <kbd>Ctrl</kbd>+<kbd>P</kbd> | **Command palette**: search and run any action |
| <kbd>Alt</kbd>+<kbd>Space</kbd> | **Launcher**: search and start a program (<kbd>Enter</kbd> runs it, <kbd>Tab</kbd> types it out) |
| <kbd>i</kbd> / <kbd>Enter</kbd> | Switch from window mode to terminal mode |
| <kbd>Prefix</kbd>+<kbd>Esc</kbd> or <kbd>Alt</kbd>+<kbd>Esc</kbd> | Return to window mode (a bare <kbd>Esc</kbd> goes to the shell) |
| <kbd>n</kbd> in window mode | Open a pane |
| <kbd>z</kbd> in window mode | Zoom a pane or restore its size |
| <kbd>Prefix</kbd>+<kbd>d</kbd> in standalone mode | Return to window mode if it is on |
| <kbd>Prefix</kbd>+<kbd>Space</kbd> | Toggle BSP tiling |
| <kbd>Prefix</kbd>+<kbd>[</kbd> | Enter copy mode (vim scrollback) |
| <kbd>Prefix</kbd>+<kbd>S</kbd> | Go to a session |
| <kbd>Prefix</kbd>+<kbd>L</kbd> then <kbd>l</kbd>/<kbd>s</kbd> | Load/Save layout template |
| <kbd>Prefix</kbd>+<kbd>q</kbd> | Open the quit menu in a daemon session. Detach leaves your programs running. |

### Daemon Mode

```bash
tuios new mysession          # Create persistent session
tuios attach mysession       # Reattach
tuios ls                     # List sessions
tuios kill-session mysession # Kill session
```

### Layout Templates

```bash
# In-app: Ctrl+B, L, l to load / Ctrl+B, L, s to save
# Or via command palette: Ctrl+P → "Save layout" / "Load layout"

# CLI:
tuios layout list            # List saved layouts
tuios layout export mysetup  # Export a saved layout as a tape script
# To remove the layout, run tuios layout delete mysetup
```

### Configuration

```bash
tuios config edit            # Edit config in $EDITOR
tuios keybinds list          # List keybindings and their actions
tuios --list-themes          # List themes

# With a running session
tuios list-options appearance.show_clock  # Show the default clock setting
```

Run `tuios list-options` to find the full paths that `tuios set-config` accepts.
See the [configuration reference](https://tuios.dev/docs/configuration) for settings you can change only in the file.

## Architecture

TUIOS follows the Model-View-Update pattern on Bubble Tea v2. For details, see [Architecture Guide](docs/ARCHITECTURE.md).

**Key design decisions:**
- **Event-driven rendering**: PTY reader goroutines signal bubbletea via a buffered channel. No fixed-rate ticking for terminal content.
- **Kitty graphics passthrough**: Image IDs are reused across frames for flicker-free video. Output is batched with the render cycle and wrapped in mode 2026 sync.
- **BSP tiling**: Binary space partitioning tree with configurable schemes (spiral, smart split). Shared borders mode overlaps window rects and draws separator lines as a separate layer.
- **Copy mode**: Full vim navigation over scrollback. Wheel scrolling and mouse selection borrow the same machinery through an implicit session that presents as nothing at all, plus scrollbar interaction and selection auto-scroll (timer-based continuous drag scrolling).

**Core Components:**
- **Window Manager** ([`internal/app/os.go`](./internal/app/os.go)): Central state, workspaces, overlays
- **Terminal Emulation** ([`vt/`](./vt/)): ANSI parser with scrollback, kitty/sixel graphics, kitty keyboard protocol, OSC 133
- **Rendering** ([`internal/app/render.go`](./internal/app/render.go)): Layer composition, viewport culling, graphics batching
- **Input** ([`internal/input/`](./internal/input/)): Modal routing, 100+ configurable keybindings, mouse handling
- **Kitty Passthrough** ([`internal/app/kitty_passthrough.go`](./internal/app/kitty_passthrough.go)): Flicker-free image forwarding with ID reuse and sync output

## Performance

- **Event-driven rendering**: tuios draws nothing while nothing changes. Input, terminal output and animations trigger a redraw.
- **Kitty graphics**: Flicker-free via image ID reuse. Tearing-free via mode 2026 sync + render cycle batching.
- **Fast unfocused render**: Unfocused panes use emulator's built-in `Render()` instead of cell-by-cell, unless `appearance.dim_unfocused` needs each cell.
- **Style caching**: LRU cache with sequence-based change detection (40-60% allocation reduction).
- **Viewport culling**: Off-screen and minimized panes skip rendering.
- **Memory pooling**: Pooled strings, buffers, and styles.

## Development

```bash
git clone https://github.com/gaurav-gosain/tuios.git
cd tuios
go build -o tuios ./cmd/tuios
./tuios
```

To install a local build on your PATH instead, `./scripts/install.sh` builds
and installs into `~/.local/bin`. It builds the pure Go emulator.
`./scripts/install.sh ghostty` builds the
[ghostty emulator backend](./docs/ghostty-vt.md) instead, and `tuios --version`
says which is installed.

```bash
go test ./...              # Run the tests of the app module
just test                  # Run the tests of every module, the libraries too
just check --changed       # Run fmt, vet, lint, vulns, tidy and cross builds on your branch's changes
```

The `justfile` holds the other dev commands, and `just` lists them. See
[CONTRIBUTING.md](docs/CONTRIBUTING.md).

## Support

tuios is free and built by one person. If it helps you, you can buy Tilly a coffee on [Ko-fi](https://ko-fi.com/gauravgosain).

### Supporters

Thank you to everyone who keeps tuios going.

**Sponsors:** ElZorro

**Daily drivers:** sladi, aBI

**Coffee club and one-time supporters:** n 1 L, louranicas, Joe, Dennis Roberts, Nikhil Kapila, Jacob Sabella, and three supporters who stayed anonymous.

## Star History

[![Star History Chart](https://raw.githubusercontent.com/Gaurav-Gosain/tuios/star-history/star-history.svg)](https://github.com/Gaurav-Gosain/tuios/stargazers)

<p style="display:flex;flex-wrap:wrap;">
<img alt="GitHub Language Count" src="https://img.shields.io/github/languages/count/Gaurav-Gosain/tuios" style="padding:5px;margin:5px;" />
<img alt="GitHub Top Language" src="https://img.shields.io/github/languages/top/Gaurav-Gosain/tuios" style="padding:5px;margin:5px;" />
<img alt="Repo Size" src="https://img.shields.io/github/repo-size/Gaurav-Gosain/tuios" style="padding:5px;margin:5px;" />
<img alt="GitHub Issues" src="https://img.shields.io/github/issues/Gaurav-Gosain/tuios" style="padding:5px;margin:5px;" />
<img alt="GitHub Closed Issues" src="https://img.shields.io/github/issues-closed/Gaurav-Gosain/tuios" style="padding:5px;margin:5px;" />
<img alt="GitHub Pull Requests" src="https://img.shields.io/github/issues-pr/Gaurav-Gosain/tuios" style="padding:5px;margin:5px;" />
<img alt="GitHub Closed Pull Requests" src="https://img.shields.io/github/issues-pr-closed/Gaurav-Gosain/tuios" style="padding:5px;margin:5px;" />
<img alt="GitHub Contributors" src="https://img.shields.io/github/contributors/Gaurav-Gosain/tuios" style="padding:5px;margin:5px;" />
<img alt="GitHub Last Commit" src="https://img.shields.io/github/last-commit/Gaurav-Gosain/tuios" style="padding:5px;margin:5px;" />
<img alt="GitHub Commit Activity (Week)" src="https://img.shields.io/github/commit-activity/w/Gaurav-Gosain/tuios" style="padding:5px;margin:5px;" />
</p>

## Contributors

Thank you to everyone who helps build tuios. To join them, read the [contributing guide](docs/CONTRIBUTING.md).

<p align="center">
<img alt="The word TUIOS spelled out in contributor avatars." src="./assets/contributors.svg" width="100%">
</p>

## License

MIT License. See [LICENSE](LICENSE) for details.

## Acknowledgments

- The [Charm](https://charm.sh) team for Bubble Tea, Lipgloss, and the Go terminal ecosystem
- [CharmTone](https://github.com/charmbracelet/tone) by Charmbracelet, Inc. (Apache License 2.0) for the colours of the `charmtone` themes
- The vim, tmux, and i3 communities for interface design inspiration
- [Ghostty](https://ghostty.org), [Kitty](https://sw.kovidgoyal.net/kitty/), and [WezTerm](https://wezfurlong.org/wezterm/) for excellent terminal emulators with graphics support
