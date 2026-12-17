// Package uitest drives a kit app with no terminal. A Host keeps the app's
// frame and a clock of its own. Tests press keys, type, click, scroll,
// move the clock and resize, then read the screen as text, read single
// cells, find parts by hit id, and check the layout for overlap and spill.
// Tests read like the steps a person takes.
package uitest

import (
	"strings"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/token"
)

// App is a kit app: it takes events and draws into a frame.
type App interface {
	Update(ev ui.Event) ui.Action
	Draw(f *ui.Frame)
}

// Epoch is the time a Host starts at.
var Epoch = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

const doubleClick = 400 * time.Millisecond

// Host runs an App on a frame of its own, at a clock that moves only when
// the test moves it.
type Host struct {
	App   App
	Frame *ui.Frame
	// Now is the clock. Advance moves it.
	Now time.Time
	// Pointer is the pointer state, kept like a terminal host keeps it.
	Pointer hit.Pointer

	next    time.Time
	due     bool
	copied  []string
	lastX   int
	lastY   int
	lastAt  time.Time
	count   int
	pressed bool
}

// New makes a host for app on a w by h frame in theme t, and draws once.
func New(app App, w, h int, t *token.Fitted) *Host {
	hst := &Host{App: app, Frame: ui.NewFrame(w, h, t), Now: Epoch, lastX: -1}
	hst.Draw()
	return hst
}

// Draw draws a frame at Now.
func (h *Host) Draw() {
	f := h.Frame
	f.Begin(h.Now)
	h.App.Draw(f)
	h.next, _, h.due = f.End()
}

// Send hands ev to the app and draws. A mouse event first updates the
// hover from the last frame's hit map. A Copy or Cut is kept for Copied.
func (h *Host) Send(ev ui.Event) ui.Action {
	if ev.Kind == ui.MouseEvent {
		h.Pointer.Hover = 0
		if r, ok := h.Frame.Hits.At(ev.Mouse.X, ev.Mouse.Y); ok {
			h.Pointer.Hover = r.ID
		}
		h.Frame.Hover = h.Pointer.Hover
		switch ev.Mouse.Action {
		case ui.Press:
			h.Pointer.Press = h.Pointer.Hover
			h.pressed = true
		case ui.Release:
			h.Pointer.Press, h.Pointer.Drag = 0, 0
			h.pressed = false
		case ui.Motion:
			if h.pressed && h.Pointer.Drag == 0 {
				h.Pointer.Drag = h.Pointer.Press
			}
		}
	}
	a := h.App.Update(ev)
	if a.Kind == ui.Copy || a.Kind == ui.Cut {
		h.copied = append(h.copied, a.Text)
	}
	h.Draw()
	return a
}

// Press sends each key in turn, by its Bubble Tea name: "enter",
// "ctrl+k", "a". It returns the last action.
func (h *Host) Press(keys ...string) ui.Action {
	var a ui.Action
	for _, k := range keys {
		a = h.Send(ui.Key(k))
	}
	return a
}

// Type sends one key for each character of s.
func (h *Host) Type(s string) {
	for _, r := range s {
		k := string(r)
		if r == ' ' {
			k = "space"
		}
		h.Send(ui.Event{Kind: ui.KeyEvent, Key: k, Text: string(r)})
	}
}

// Paste sends s as one bracketed paste.
func (h *Host) Paste(s string) ui.Action {
	return h.Send(ui.Event{Kind: ui.PasteEvent, Text: s})
}

// Click presses and releases the left button at x, y. Two clicks at one
// place within 400 ms count as a double click.
func (h *Host) Click(x, y int) ui.Action {
	if x == h.lastX && y == h.lastY && h.Now.Sub(h.lastAt) < doubleClick {
		h.count = h.count%3 + 1
	} else {
		h.count = 1
	}
	h.lastX, h.lastY, h.lastAt = x, y, h.Now
	ev := ui.Click(x, y)
	ev.Mouse.Count = h.count
	a := h.Send(ev)
	h.Send(ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: x, Y: y, Button: ui.Left, Action: ui.Release}})
	return a
}

// RightClick presses and releases the right button at x, y.
func (h *Host) RightClick(x, y int) ui.Action {
	a := h.Send(ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: x, Y: y, Button: ui.Right, Action: ui.Press, Count: 1}})
	h.Send(ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: x, Y: y, Button: ui.Right, Action: ui.Release}})
	return a
}

// Move moves the pointer to x, y, with the left button held when a press
// is still down.
func (h *Host) Move(x, y int) ui.Action {
	b := ui.NoButton
	if h.pressed {
		b = ui.Left
	}
	return h.Send(ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: x, Y: y, Button: b, Action: ui.Motion}})
}

// Drag presses at x0, y0, moves to x1, y1 and lets go there.
func (h *Host) Drag(x0, y0, x1, y1 int) {
	h.Send(ui.Click(x0, y0))
	h.Move(x1, y1)
	h.Send(ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: x1, Y: y1, Button: ui.Left, Action: ui.Release}})
}

// Wheel turns the wheel at x, y by one notch: up when dy is below 0, down
// otherwise.
func (h *Host) Wheel(x, y, dy int) ui.Action {
	b := ui.WheelDown
	if dy < 0 {
		b = ui.WheelUp
	}
	return h.Send(ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: x, Y: y, Button: b, Action: ui.Wheel}})
}

const maxSteps = 10000

// Advance moves the clock by d. It draws every frame the app asked for on
// the way, as a terminal host would, then draws at the new time.
func (h *Host) Advance(d time.Duration) {
	end := h.Now.Add(d)
	for range maxSteps {
		if !h.due || h.next.After(end) {
			break
		}
		h.Now = h.next
		if !h.Now.After(h.Frame.Now) {
			h.Now = h.Frame.Now.Add(time.Millisecond)
		}
		h.Draw()
	}
	h.Now = end
	h.Draw()
}

// Animating reports whether the last frame asked for another one, and
// when.
func (h *Host) Animating() (time.Time, bool) { return h.next, h.due }

// Resize changes the frame size and draws.
func (h *Host) Resize(w, hh int) {
	h.Frame.Buf.Resize(w, hh)
	h.Frame.Buf.TouchAll()
	h.Draw()
}

// Copied is the text of every Copy and Cut the app returned, oldest first.
func (h *Host) Copied() []string { return h.copied }

// Screen is the frame as lines of text, with trailing blanks cut.
func (h *Host) Screen() []string {
	b := h.Frame.Buf
	out := make([]string, b.H)
	var sb strings.Builder
	for y := range b.H {
		sb.Reset()
		for _, c := range b.Row(y) {
			sb.WriteString(cellText(b, c))
		}
		out[y] = strings.TrimRight(sb.String(), " ")
	}
	return out
}

// Text is Screen joined by newlines.
func (h *Host) Text() string { return strings.Join(h.Screen(), "\n") }

// Find is the cell where s first shows on screen, reading rows top to
// bottom. It counts cells, so wide characters before s are fine.
func (h *Host) Find(s string) (x, y int, ok bool) {
	b := h.Frame.Buf
	for y := range b.H {
		row := b.Row(y)
		var sb strings.Builder
		starts := make([]int, 0, len(row))
		for x, c := range row {
			t := cellText(b, c)
			for range len(t) {
				starts = append(starts, x)
			}
			sb.WriteString(t)
		}
		if i := strings.Index(sb.String(), s); i >= 0 {
			return starts[i], y, true
		}
	}
	return 0, 0, false
}

// Cell is one cell of the screen.
type Cell struct {
	// Text is what the cell shows. A wide character's second cell is empty.
	Text string
	// ID is the style id. Compare it with Frame.StyleOn for a slot, so a
	// test asserts a role and not a colour.
	ID    uint16
	Style cell.Style
	Width int
}

// Cell is the cell at x, y.
func (h *Host) Cell(x, y int) Cell {
	b := h.Frame.Buf
	c := b.At(x, y)
	return Cell{Text: cellText(b, c), ID: c.Style, Style: b.Tab.StyleOf(c.Style), Width: int(c.Width)}
}

// Is reports whether the cell at x, y is drawn in slot s, in state st, on
// ground g.
func (h *Host) Is(x, y int, s ui.Slot, g token.Ground, st token.State) bool {
	return h.Frame.Buf.At(x, y).Style == h.Frame.StyleOn(s, g, st)
}

// Part is the region with id in the last frame's hit map.
func (h *Host) Part(id hit.ID) (hit.Region, bool) { return h.Frame.Hits.Find(id) }

// ClickPart clicks the middle of the region with id. It reports false when
// no region has that id.
func (h *Host) ClickPart(id hit.ID) (ui.Action, bool) {
	r, ok := h.Part(id)
	if !ok || r.Rect.Empty() {
		return ui.Action{}, false
	}
	return h.Click(r.Rect.X+r.Rect.W/2, r.Rect.Y+r.Rect.H/2), true
}

func cellText(b *cell.Buffer, c cell.Cell) string {
	switch {
	case c.Width == 0:
		return ""
	case c.Flags&cell.FlagCluster != 0:
		return b.Tab.ClusterOf(c.Rune)
	case c.Rune == 0:
		return " "
	}
	return string(rune(c.Rune))
}
