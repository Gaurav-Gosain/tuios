# tuios/ui

[![Go Reference](https://pkg.go.dev/badge/tuios.dev/ui.svg)](https://pkg.go.dev/tuios.dev/ui)

A component kit for terminal interfaces in Go. Components draw cells into a
retained buffer each time the model changes. A component asks for a style slot
in a state and never names a colour. One theme fits truecolor, 256 colours, 16
colours and no colour. A warm frame does not allocate.

The kit does not import Bubble Tea or Lip Gloss. The `tea` module connects it
to Bubble Tea v2. tuios/ui is a working name.

## See every component

```sh
go install tuios.dev/ui/examples/gallery@latest
gallery
```

The first page opens six small apps: a system monitor, a music player, a task
board, a chat, a settings app and a motion playground. Press ctrl+k to go to a
page, a theme, a colour depth or a motion level. Press tab to go to the next
page. Press ctrl+t to change the theme and ctrl+d to change the colour depth. `gallery -shot DIR` writes every page at every
theme and depth as PNG frames.

## Packages

| Package | What it does |
| --- | --- |
| `ui` | The frame, input events, the actions that components return, and style slots |
| `ui/token` | Seven seed colours to a full theme in OKLab, fitted for each colour depth |
| `ui/motion` | Springs, tweens, presence with an exit, and one clock with no timers |
| `ui/hit` | The hit map of a frame: regions, focus order, focus traps and pointer state |
| `ui/behavior` | State and input with no drawing: list, fuzzy filter, scroll, text edit, history, tree |
| `ui/kit` | The components |
| `ui/agent` | Tells an AI agent what is on screen, and runs its steps as clicks and keys |
| `ui/layout/anchor` | Places menus, tooltips and popovers next to the rect they belong to |
| `tuios.dev/ui/tea` | The Bubble Tea v2 host. It is a module of its own |

## Components

- Small parts: badge, dot, key cap, key hints, button, checkbox, switch, card,
  separator, empty state, progress bar, spinner and sparkline.
- Lists and data: list with sections and sticky headers, table, tree, tabs,
  select, split, scroll and status bar.
- Overlays: dialog, menu, command palette, toast, tooltip and guided tour.
- Text: input and text area, with history, paste chips and word moves.
- Media: image, image viewer, code block, markdown and QR code. The image
  viewer zooms with the wheel around the pointer and moves with a drag.

Key hints drop the lowest priority first when the row is too narrow. The
spinner and the other parts that move ask the frame clock for the next
deadline. Nothing wakes when nothing moves.

## Example

```go
package main

import (
	"fmt"
	"os"
	"time"

	tea "charm.land/bubbletea/v2"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/kit"
	uitea "tuios.dev/ui/tea"
	"tuios.dev/ui/token"
)

type model struct {
	host  *uitea.Host
	start time.Time
	on    bool
}

func (m *model) Init() tea.Cmd { return nil }

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.host.Resize(msg.Width, msg.Height)
	case uitea.TickMsg:
		if !m.host.Tick(msg) {
			return m, nil
		}
	}
	if ev, ok := m.host.Event(msg); ok {
		switch {
		case ev.Is("q", "ctrl+c"):
			return m, tea.Quit
		case ev.Is("space"):
			m.on = !m.on
		}
	}
	return m, m.host.Draw(time.Now(), m.draw)
}

func (m *model) View() tea.View { return m.host.View() }

func (m *model) draw(f *ui.Frame) {
	f.FillSlot(f.Rect(), ui.Surface, 0)
	ctx := kit.Card(f, cell.Rect{X: 2, Y: 1, W: 40, H: 6}, token.Raised)
	x := 4 + kit.Badge(f, 4, 2, "working", ui.Accent) + 1
	kit.Spinner(f, x, 2, m.start, ui.Accent)
	kit.Switch(f, 4, 4, "Follow the terminal theme", m.on, 0)
	f.Restore(ctx)
	kit.Hints(f, cell.Rect{X: 2, Y: 8, W: 40, H: 1}, []kit.Hint{
		{Key: "space", Label: "switch", Priority: 2},
		{Key: "q", Label: "quit", Priority: 1},
	}, 3)
}

func main() {
	theme := token.MustDerive(token.Seeds{Accent: token.Hex("#7aa2f7")})
	m := &model{host: uitea.NewHost(80, 24, theme.Fit(token.TrueColor)), start: time.Now()}
	if _, err := tea.NewProgram(m).Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
```

## How it works

- `Frame` holds the buffer, the fitted theme, the hit map, the time and the
  motion level. A host keeps one frame and calls `Begin` before each draw.
- A slot has a name such as `button.ghost`. When a theme does not define a
  name, the frame uses the part before the last dot.
- `f.On(ground, state)` sets the ground and state for the parts inside a
  container. `f.Restore` puts the old values back.
- At 16 colours and with no colour, cards draw a rounded frame and selected
  rows use reverse video.
- Components return an `Action` such as Activate, Select, Dismiss or Change.
  The model decides what the action does.

## token

```go
th, err := token.Derive(token.Seeds{
	Ground: token.Hex("#1a1b26"),
	Ink:    token.Hex("#c0caf5"),
	Accent: token.Hex("#7aa2f7"),
})
f := th.Fit(token.Color256)

fill := f.Fill(token.Surface, token.Selected|token.Hover)
ink := f.Ink(token.Surface, token.Selected|token.Hover)
danger := f.Family(token.Danger, token.Surface, 0)
```

- Only `Accent` is required. A missing ground is a dark neutral. A missing ink is
  the most readable near-neutral on the ground. Missing status colours come from
  the ANSI palette when you give it, else from built-in hues.
- Ink tiers hold 7:1, 4.5:1 and 3:1 on every ground in every state. Family text
  holds 4.5:1. The floors are measured on the colour the depth shows.
- At 256 colours, neighbours on the ramp and the rest, hover and selected fills
  of a ground stay apart. `Fitted.Distinct` reports what you can rely on.
- At 16 colours there are no fills. Hover is underline, selected and pressed are
  reverse video. `NoColor` uses attributes only.
- `Fitted.Lerp` crossfades two truecolor themes for a theme change.

## motion

- `Spring` is solved in closed form for under, critical and over damping. A
  step of any length is exact. Changing `Target` keeps the velocity.
- `Presence` stays visible until its exit ends. It turns around from where it
  is when you show or hide it half way.
- `Clock` collects the earliest deadline of one draw. No request lands sooner
  than one frame: 60 frames a second, 20 without focus.
- `Level` is off, basic or full. At basic a slide becomes a fade of the same
  length. At off every change shows at once.
