# Using TUIOS as a Library

TUIOS can be imported and used as a library in your own Go applications. This allows you to embed a full-featured terminal window manager in your Bubble Tea applications.

This page is about embedding the whole window manager. Smaller parts of tuios
are Go modules of their own, such as `tuios.dev/progstatus`, or
`tuios.dev/acp` for a client of the Agent Client Protocol (see
[ACP_LIBRARY.md](ACP_LIBRARY.md)), or
`tuios.dev/harness` to recognise coding-agent CLIs and read their state (see
[HARNESS_LIBRARY.md](HARNESS_LIBRARY.md)). See
[the libraries section](https://tuios.dev/docs/libraries) on tuios.dev.

## Installation

```bash
go get github.com/Gaurav-Gosain/tuios/pkg/tuios
```

## Quick Start

### Basic Usage

```go
package main

import (
    "log"

    "github.com/Gaurav-Gosain/tuios/pkg/tuios"
    tea "charm.land/bubbletea/v2"
)

func main() {
    // Create a new TUIOS instance with default options
    model := tuios.New()

    // Create the Bubble Tea program with recommended options
    p := tea.NewProgram(model, tuios.ProgramOptions()...)

    model.BindProgram(p)

    // Run the program
    if _, err := p.Run(); err != nil {
        log.Fatal(err)
    }
}
```

`tuios.ProgramOptions()` includes `tea.WithoutSignalHandler()`. Handle `SIGINT` and `SIGTERM` in your application.
Call `model.BindProgram(p)` so changes to `max_fps` take effect.

### With Custom Options

```go
model := tuios.New(
    tuios.WithTheme("dracula"),
    tuios.WithShowKeys(true),
    tuios.WithAnimations(false),
    tuios.WithWorkspaces(9),
    tuios.WithBorderStyle("rounded"),
    tuios.WithDockbarPosition("bottom"),
    tuios.WithScrollbackLines(20000),
)
```

### With Mouse Motion Filtering

For better performance, use the provided mouse motion filter:

```go
p := tea.NewProgram(
    model,
    tea.WithFPS(60),
    tea.WithFilter(tuios.FilterMouseMotion),
)
```

## Options Reference

### WithTheme(name string)

Set the color theme. Available themes include "dracula", "nord", "tokyonight", and 300+ others from bubbletint.

```go
tuios.WithTheme("dracula")
```

### WithShowKeys(enabled bool)

Enable the showkeys overlay to display pressed keys (useful for demos).

```go
tuios.WithShowKeys(true)
```

### WithAnimations(enabled bool)

Enable or disable window animations. When disabled, windows snap instantly.

```go
tuios.WithAnimations(false)
```

### WithASCIIOnly(enabled bool)

Use ASCII characters instead of Nerd Font icons for compatibility.

```go
tuios.WithASCIIOnly(true)
```

### WithWorkspaces(n int)

Set the number of workspaces (1-9).

```go
tuios.WithWorkspaces(4)
```

### WithBorderStyle(style string)

Set the window border style. Valid values:
- `"rounded"` (default)
- `"normal"`
- `"thick"`
- `"double"`
- `"hidden"`
- `"block"`
- `"outer-half-block"`
- `"inner-half-block"`
- `"ascii"`
- `"glyphs"`

```go
tuios.WithBorderStyle("thick")
```

### WithDockbarPosition(position string)

Set the dockbar position. Valid values:
- `"top"` (default)
- `"bottom"`
- `"hidden"`

```go
tuios.WithDockbarPosition("bottom")
```

### WithHideWindowButtons(hide bool)

Hide the minimize/maximize/close buttons in window title bars.

```go
tuios.WithHideWindowButtons(true)
```

### WithWindowButtonStyle(style string)

How the window controls are drawn: `"pill"` (glyphs on a filled pill) or
`"dots"` (macOS traffic lights, which name themselves on hover). On the left,
the pill puts close at the outer corner: close, zoom, minimize. See
[the configuration reference](https://tuios.dev/docs/configuration).

```go
tuios.WithWindowButtonStyle("dots")
```

### WithWindowButtonPosition(position string)

Which end of the title bar the window controls sit on: `"left"` (default, the
way macOS does it) or `"right"`. See
[the configuration reference](https://tuios.dev/docs/configuration).

```go
tuios.WithWindowButtonPosition("left")
```

### WithScrollbackLines(lines int)

Set the scrollback buffer size (100-1000000).

```go
tuios.WithScrollbackLines(50000)
```

### WithSize(width, height int)

Set the initial terminal size. Usually not needed as TUIOS auto-detects.

```go
tuios.WithSize(120, 40)
```

### WithSSHMode(enabled bool)

Enable SSH mode for running over SSH connections.

```go
tuios.WithSSHMode(true)
```

### NewForPTY

`tuios.NewForPTY(pty, opts...)` reads only the initial width and height from a
`tuios.PTY` (`Width() int`, `Height() int`). It does not bind input or output to
the PTY. Pass I/O options to `tea.NewProgram`. For structs with `Width` and
`Height` fields (such as `sip.Pty`), use `tuios.WithSize(pty.Width, pty.Height)`.

### WithUserConfig(cfg)

Pass a custom configuration instead of loading `config.toml`. Create `cfg` with
`tuios.Config.DefaultConfig()`. To load a file, use `cfg, err := tuios.Config.LoadUserConfig()`. Do not import
`internal/config`, because Go blocks external modules from importing internal
packages.

```go
cfg := tuios.Config.DefaultConfig()
cfg.Keybindings.LeaderKey = "ctrl+a"
tuios.WithUserConfig(cfg)
```

## Web Terminal Integration

TUIOS can be served through the browser using the [sip library](https://github.com/Gaurav-Gosain/sip):

```go
package main

import (
    "context"
    "log"

    "github.com/Gaurav-Gosain/sip"
    "github.com/Gaurav-Gosain/tuios/pkg/tuios"
    tea "charm.land/bubbletea/v2"
)

func main() {
    server := sip.NewServer(sip.DefaultConfig())

    err := server.ServeWithProgram(context.Background(), func(sess sip.Session) *tea.Program {
        pty := sess.Pty()

        // Create TUIOS for the web session
        model := tuios.New(
            tuios.WithSize(pty.Width, pty.Height),
            tuios.WithTheme("dracula"),
        )

        // sip's options first, then tuios's.
        return tea.NewProgram(model, append(sip.MakeOptions(sess), tuios.ProgramOptions()...)...)
    })

    if err != nil {
        log.Fatal(err)
    }
}
```

Build the program yourself with `ServeWithProgram` rather than returning the
options from `Serve`. Both `sip.MakeOptions` and `tuios.ProgramOptions` carry a
`tea.WithFilter`, and the last one set wins. `Serve` appends sip's options after
yours, which drops the tuios mouse motion filter. `tuios-web` builds its
program the same way.

## SSH Server Integration

For SSH server integration, use the Wish library:

```go
package main

import (
    "github.com/Gaurav-Gosain/tuios/pkg/tuios"
    tea "charm.land/bubbletea/v2"
    "charm.land/ssh"
    "charm.land/wish/v2"
    "charm.land/wish/v2/bubbletea"
)

func main() {
    s, _ := wish.NewServer(
        wish.WithAddress(":2222"),
        wish.WithMiddleware(
            bubbletea.MiddlewareWithProgramHandler(func(sess ssh.Session) *tea.Program {
                pty, _, _ := sess.Pty()

                model := tuios.New(
                    tuios.WithSize(pty.Window.Width, pty.Window.Height),
                    tuios.WithSSHMode(true),
                )

                // wish's options first, then tuios's.
                return tea.NewProgram(model, append(bubbletea.MakeOptions(sess), tuios.ProgramOptions()...)...)
            }),
        ),
    )

    s.ListenAndServe()
}
```

`bubbletea.Middleware` has the same ordering problem as sip's `Serve`: it
appends `MakeOptions` after the options you return, so its `tea.WithFilter`
replaces the tuios one. `MiddlewareWithProgramHandler` lets you put them in the
right order. The `tuios ssh` server in `internal/server` does the same.

`WithSSHMode` makes the model an SSH client: the settings page does not write
the operator's config file and desktop actions do not run on the server. It
does not give the model the SSH session, a graphics output or the client's
terminal capabilities, so images are not forwarded to the client. A model
served without it, including one behind sip, is treated as a local client.

## Configuration Access

The `tuios.Config` struct provides access to configuration utilities:

```go
// Load user config from file
cfg, err := tuios.Config.LoadUserConfig()

// Get default config
cfg := tuios.Config.DefaultConfig()

// Get config file path
path, err := tuios.Config.GetConfigPath()
```

## Model Methods

The TUIOS model provides several public methods:

### Window Management

- `AddWindow(name string, command ...string) *Model`: Create a new terminal window
- `DeleteWindow(i int) *Model`: Close window at index
- `FocusWindow(i int) *Model`: Focus window at index
- `GetFocusedWindow() *terminal.Window`: Get the currently focused window (returns an internal type)

### Workspace Management

- `SwitchWorkspace(workspace int) error`: Switch to a workspace from `1` to `model.NumWorkspaces`
- `MoveWindowToWorkspace(windowIndex, workspace int)`: Move a window

### Layout

- `ToggleTiling() error`: Toggle automatic tiling mode
- `TileAllWindows()`: Retile all windows

### Cleanup

- `Cleanup()`: Clean up resources (call when done)

## Example: Custom Wrapper

You can wrap TUIOS in your own model for additional functionality:

```go
type MyApp struct {
    tuios *tuios.Model
    // your additional state
}

func (m *MyApp) Init() tea.Cmd {
    return m.tuios.Init()
}

func (m *MyApp) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
    // Handle your custom messages first
    switch msg.(type) {
    case myCustomMsg:
        // handle it
        return m, nil
    }

    // Delegate to TUIOS
    updated, cmd := m.tuios.Update(msg)
    m.tuios = updated.(*tuios.Model)
    return m, cmd
}

func (m *MyApp) View() tea.View {
    return m.tuios.View()
}
```

## Related Documentation

- [Architecture](ARCHITECTURE.md): Technical architecture
- [Keybindings](KEYBINDINGS.md): Keyboard shortcuts
- [Configuration](CONFIGURATION.md): Config file options
- [Web Terminal](WEB.md): Browser-based access
- [sip](https://github.com/Gaurav-Gosain/sip): the web serving library behind `tuios-web`
