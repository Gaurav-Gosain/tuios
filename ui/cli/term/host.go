// Package term runs a tuios.dev/ui frame on a terminal without Bubble Tea.
// It draws inline, under the shell prompt, or on the alternate screen. It
// reads keys and the mouse from the terminal and encodes each frame with
// tuios.dev/cell, so only the cells that changed are written.
//
// The terminal is /dev/tty when the process has one, so standard input and
// standard output stay free for data and for the answer.
package term

import (
	"context"
	"encoding/base64"
	"errors"
	"image/color"
	"os"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	xterm "golang.org/x/term"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/behavior"
	"tuios.dev/ui/token"
)

// ErrNoTerminal is the error Open returns when the process has no terminal.
var ErrNoTerminal = errors.New("no terminal: run this in a terminal, or give the output a file")

// ErrStopped is the error Run returns when the system asks the program to end,
// or when its terminal goes away. The caller saves its work, then calls Close.
var ErrStopped = errors.New("the program must end")

// Options set up a Host.
type Options struct {
	// Height is the rows of an inline frame. Zero or less uses the whole
	// screen, on the alternate screen.
	Height int
	// Theme makes the theme for the terminal's background, or for nil when
	// the terminal does not say. It is called again when the answer comes.
	Theme func(ground color.Color) *token.Fitted
	// Mouse turns on clicks, the wheel and hover.
	Mouse bool
	// Keep leaves the last frame on the screen when the host closes. Off,
	// an inline frame is erased.
	Keep bool
}

// Host owns the terminal while a frame runs on it.
type Host struct {
	Frame *ui.Frame

	opt           Options
	tty, screen   *os.File
	restoreScreen func()
	state         *xterm.State
	enc           *cell.Encoder
	out           []byte
	events        chan uv.Event
	initial       []ui.Event
	posted        chan ui.Event
	gone          chan struct{}
	cancel        context.CancelFunc
	top           int
	inline        bool
	clicks        behavior.Clicks
	closed        bool

	ground grounder
}

// Open takes the terminal, asks it for its background, and makes a frame of
// the terminal's width. It waits for the answer for at most a short time.
func Open(opt Options) (*Host, error) {
	tty, screen, restore, err := openTerminal()
	if err != nil {
		return nil, ErrNoTerminal
	}
	w, th, err := xterm.GetSize(int(screen.Fd()))
	if err != nil {
		restore()
		return nil, ErrNoTerminal
	}
	state, err := xterm.MakeRaw(int(tty.Fd()))
	if err != nil {
		restore()
		return nil, ErrNoTerminal
	}
	h := &Host{opt: opt, tty: tty, screen: screen, restoreScreen: restore, state: state, top: -1, inline: opt.Height > 0}
	h.enc = cell.NewEncoder(cell.DefaultCaps &^ cell.CapScroll)
	h.enc.Inline = h.inline
	rows := th
	if h.inline {
		rows = min(opt.Height, th)
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	h.events = make(chan uv.Event, 64)
	h.posted = make(chan ui.Event, 8)
	r := uv.NewTerminalReader(tty, os.Getenv("TERM"))
	h.gone = make(chan struct{})
	go func() {
		_ = r.StreamEvents(ctx, h.events)
		close(h.gone)
	}()

	var b []byte
	b = append(b, "\x1b[?25l\x1b[?2004h"...)
	if h.inline {
		for range rows - 1 {
			b = append(b, '\n')
		}
		if rows > 1 {
			b = append(b, "\x1b["...)
			b = appendInt(b, rows-1)
			b = append(b, 'A')
		}
		b = append(b, "\r\x1b[6n"...)
	} else {
		b = append(b, "\x1b[?1049h"...)
		h.top = 0
	}
	if opt.Mouse {
		b = append(b, "\x1b[?1003h\x1b[?1006h"...)
	}
	b = append(b, "\x1b]11;?\x07\x1b[c"...)
	_, _ = screen.Write(b)

	ground := h.readStartup()
	h.Frame = ui.NewFrame(w, rows, opt.Theme(ground))
	return h, nil
}

func (h *Host) readStartup() color.Color {
	var ground color.Color
	deadline := time.NewTimer(40 * time.Millisecond)
	defer deadline.Stop()
wait:
	for {
		select {
		case ev := <-h.events:
			switch e := ev.(type) {
			case uv.BackgroundColorEvent:
				ground = e.Color
			case uv.CursorPositionEvent:
				h.top = e.Y
			case uv.KeyPressEvent, uv.PasteEvent:
				if input, ok := h.event(e); ok {
					h.initial = append(h.initial, input)
				}
			case uv.PrimaryDeviceAttributesEvent:
				break wait
			}
		case <-h.gone:
			break wait
		case <-deadline.C:
			break wait
		}
	}
	return ground
}

func appendInt(b []byte, n int) []byte {
	var d [20]byte
	i := len(d)
	for {
		i--
		d[i] = byte('0' + n%10)
		n /= 10
		if n == 0 {
			break
		}
	}
	return append(b, d[i:]...)
}

// Run draws with draw, then gives each input to update until update reports
// true. It wakes only for input, a resize, or a deadline a part asked for.
func (h *Host) Run(draw func(f *ui.Frame), update func(ev ui.Event) bool) error {
	winch, stop := resizes()
	defer stop()
	end, endStop := stops()
	defer endStop()
	var timer *time.Timer
	var tick <-chan time.Time
	for {
		at, ok := h.draw(draw)
		if timer != nil {
			timer.Stop()
			tick = nil
		}
		if len(h.initial) > 0 {
			ev := h.initial[0]
			h.initial = h.initial[1:]
			if update(ev) {
				return nil
			}
			continue
		}
		if ok {
			timer = time.NewTimer(max(time.Until(at), 0))
			tick = timer.C
		}
		select {
		case raw := <-h.events:
			if _, ok := raw.(uv.WindowSizeEvent); ok {
				h.resize()
				continue
			}
			ev, ok := h.event(raw)
			if ok && update(ev) {
				return nil
			}
		case ev := <-h.posted:
			h.Frame.Seen = max(h.Frame.Seen, ev.Agent)
			if update(ev) {
				return nil
			}
		case <-tick:
		case <-end:
			return ErrStopped
		case <-h.gone:
			for len(h.events) > 0 {
				if ev, ok := h.event(<-h.events); ok && update(ev) {
					return nil
				}
			}
			return ErrStopped
		case <-winch:
			h.resize()
		}
	}
}

func (h *Host) draw(draw func(f *ui.Frame)) (time.Time, bool) {
	f := h.Frame
	f.Begin(time.Now())
	draw(f)
	at, _, ok := f.End()
	h.ground.apply(f)
	h.out = h.enc.Encode(h.out[:0], f.Buf, cell.Cursor{})
	if len(h.out) > 0 {
		_, _ = h.screen.Write(h.out)
	}
	return at, ok
}

type grounder struct {
	ids    map[uint16]uint16
	tab    *cell.Table
	gen    uint32
	theme  *token.Fitted
	ground cell.Color
}

func (g *grounder) apply(f *ui.Frame) {
	tab := f.Buf.Tab
	if g.ids == nil || g.tab != tab || g.gen != tab.Gen() || g.theme != f.Theme {
		g.ids = make(map[uint16]uint16)
		g.tab, g.gen, g.theme = tab, tab.Gen(), f.Theme
		g.ground = cell.Color(f.Theme.Fill(token.Canvas, 0).Bg)
	}
	if g.ground == 0 {
		return
	}
	for y := range f.Buf.H {
		if !f.Buf.IsDirty(y) {
			continue
		}
		row := f.Buf.Row(y)
		for x := range row {
			id := row[x].Style
			to, ok := g.ids[id]
			if !ok {
				to = id
				if st := tab.StyleOf(id); st.Bg == g.ground {
					st.Bg = 0
					to = tab.Style(st)
				}
				g.ids[id] = to
			}
			row[x].Style = to
		}
	}
}

func (h *Host) resize() {
	w, th, err := xterm.GetSize(int(h.screen.Fd()))
	if err != nil {
		return
	}
	rows := th
	if h.inline {
		rows = min(h.opt.Height, th)
		h.out = h.home(h.out[:0])
		h.out = append(h.out, "\x1b[J"...)
		_, _ = h.screen.Write(h.out)
		h.enc = cell.NewEncoder(h.enc.Caps)
		h.enc.Inline = true
		h.top = -1
		_, _ = h.screen.Write([]byte("\x1b[6n"))
	}
	h.Frame.Buf.Resize(w, rows)
	h.Frame.Buf.TouchAll()
}

func (h *Host) home(b []byte) []byte {
	_, y := h.enc.Pos()
	b = append(b, '\r')
	if y > 0 {
		b = append(b, "\x1b["...)
		b = appendInt(b, y)
		b = append(b, 'A')
	}
	return b
}

func (h *Host) event(raw uv.Event) (ui.Event, bool) {
	f := h.Frame
	switch e := raw.(type) {
	case uv.CursorPositionEvent:
		h.top = e.Y
	case uv.BackgroundColorEvent:
		f.Theme = h.opt.Theme(e.Color)
		f.Buf.TouchAll()
	default:
		return h.Input(raw)
	}
	return ui.Event{}, false
}

// Input translates terminal input without applying terminal replies.
func (h *Host) Input(raw uv.Event) (ui.Event, bool) {
	switch e := raw.(type) {
	case uv.KeyPressEvent:
		k := uv.Key(e)
		return ui.Event{Kind: ui.KeyEvent, Key: k.String(), Text: k.Text}, true
	case uv.PasteEvent:
		return ui.Event{Kind: ui.PasteEvent, Text: e.Content}, true
	case uv.MouseClickEvent:
		ev, ok := h.mouse(uv.Mouse(e), ui.Press)
		if ok {
			ev.Mouse.Count = h.clicks.Press(ev.Mouse.X, ev.Mouse.Y, time.Now(), 0)
		}
		return ev, ok
	case uv.MouseReleaseEvent:
		return h.mouse(uv.Mouse(e), ui.Release)
	case uv.MouseMotionEvent:
		return h.mouse(uv.Mouse(e), ui.Motion)
	case uv.MouseWheelEvent:
		return h.mouse(uv.Mouse(e), ui.Wheel)
	}
	return ui.Event{}, false
}

func (h *Host) mouse(m uv.Mouse, a ui.MouseAction) (ui.Event, bool) {
	if h.top < 0 {
		return ui.Event{}, false
	}
	y := m.Y - h.top
	if y < 0 || y >= h.Frame.Buf.H {
		h.Frame.Hover = 0
		return ui.Event{}, false
	}
	ev := ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: m.X, Y: y, Action: a}}
	switch m.Button {
	case uv.MouseLeft:
		ev.Mouse.Button = ui.Left
	case uv.MouseMiddle:
		ev.Mouse.Button = ui.Middle
	case uv.MouseRight:
		ev.Mouse.Button = ui.Right
	case uv.MouseWheelUp:
		ev.Mouse.Button = ui.WheelUp
	case uv.MouseWheelDown:
		ev.Mouse.Button = ui.WheelDown
	}
	h.Frame.Hover = 0
	if r, ok := h.Frame.Hits.At(m.X, y); ok {
		h.Frame.Hover = r.ID
	}
	return ev, true
}

// Send gives ev to the update function of Run, from any goroutine, such
// as when a command the frame waits for ends.
func (h *Host) Send(ev ui.Event) { h.posted <- ev }

// Wake makes Run call update with an empty event soon. It never blocks:
// a wake that is already waiting covers this one.
func (h *Host) Wake() {
	select {
	case h.posted <- ui.Event{}:
	default:
	}
}

// Copy puts text on the clipboard of the terminal. Call it from the function
// that Run calls.
func (h *Host) Copy(text string) {
	_, _ = h.screen.Write([]byte("\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte(text)) + "\x07"))
}

// Close gives the terminal back: it erases an inline frame unless Keep is
// set, leaves the alternate screen, and shows the cursor.
func (h *Host) Close() {
	if h.closed {
		return
	}
	h.closed = true
	h.cancel()
	b := h.out[:0]
	if h.opt.Mouse {
		b = append(b, "\x1b[?1003l\x1b[?1006l"...)
	}
	b = append(b, "\x1b[?2004l\x1b[0m"...)
	switch {
	case !h.inline:
		b = append(b, "\x1b[?1049l"...)
	case h.opt.Keep:
		_, y := h.enc.Pos()
		b = append(b, "\x1b[0m\r"...)
		for range h.Frame.Buf.H - y {
			b = append(b, '\n')
		}
	default:
		b = h.home(b)
		b = append(b, "\x1b[J"...)
	}
	b = append(b, "\x1b[?25h"...)
	_, _ = h.screen.Write(b)
	_ = xterm.Restore(int(h.tty.Fd()), h.state)
	h.restoreScreen()
}
