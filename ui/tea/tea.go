// Package tea connects tuios/ui to Bubble Tea v2. It is the only package
// of the kit that imports Bubble Tea: it turns Bubble Tea messages into
// ui.Event, draws a frame into a styled string for tea.View, and turns the
// frame's next deadline into one tick.
//
// Draw in Update, each time the model changes, and return the command Draw
// gives. View only hands back what the last Draw made.
package tea

import (
	"slices"
	"strconv"
	"time"
	"unsafe"

	bt "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/agent"
	"tuios.dev/ui/behavior"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/token"
)

// TickMsg is the clock tick Draw asks for. Pass it to Host.Tick.
type TickMsg struct {
	Gen uint64
	At  time.Time
}

// Host owns the frame of a Bubble Tea program.
type Host struct {
	Frame *ui.Frame
	// Pointer is the pointer state, updated from mouse events against the
	// last frame's hit map.
	Pointer hit.Pointer
	// Link, when set, lets agents read and drive the app. Draw records for
	// it only while an agent waits. Set its Post to Program.Send.
	Link *agent.Link

	content  string
	images   []bt.Image
	kitty    kittyHost
	placed   []placedPicture
	ready    map[string]*readyPicture
	asked    bool
	marked   bool
	moved    bool
	marks    uint64
	line     []cell.Cell
	pictured uint64
	out      []byte
	drawn    bool
	rows     [][]byte
	prev     []cell.Cell
	tab      *cell.Table
	gen      uint32
	w, hh    int
	clicks   behavior.Clicks
	pressed  bool
	mx, my   int
	moused   bool
	shape    hit.Cursor
	cursor   *bt.Cursor
	curX     int
	curY     int
	curStyle ui.CursorStyle
}

// NewHost makes a host with a w by h frame for theme t.
func NewHost(w, h int, t *token.Fitted) *Host {
	f := ui.NewFrame(w, h, t)
	f.HostCursor = true
	return &Host{Frame: f}
}

// Resize changes the frame size. Every row repaints.
func (h *Host) Resize(w, hh int) {
	h.kitty.redraw()
	h.Frame.Buf.Resize(w, hh)
	h.Frame.Buf.TouchAll()
}

// Quit is a command that deletes the pictures the terminal holds for the
// program, and then quits.
func (h *Host) Quit() bt.Cmd {
	if s := h.kitty.close(); s != "" {
		return bt.Sequence(bt.Raw(s), bt.Quit)
	}
	return bt.Quit
}

// Event turns msg into a ui.Event. It reports false for a message that is
// not input. Mouse events also update Pointer and the frame's Hover from the
// last frame's hit map. Pass every message: the replies of a kitty terminal
// tell the host which pictures it still holds.
func (h *Host) Event(msg bt.Msg) (ui.Event, bool) {
	switch m := msg.(type) {
	case ui.Event:
		h.Frame.Seen = max(h.Frame.Seen, m.Agent)
		if m.Kind == ui.MouseEvent {
			h.Pointer.Hover = 0
			if h.Frame.Hits != nil {
				if r, ok := h.Frame.Hits.At(m.Mouse.X, m.Mouse.Y); ok {
					h.Pointer.Hover = r.ID
				}
			}
			h.Frame.Hover = h.Pointer.Hover
		}
		return m, true
	case bt.KeyPressMsg:
		k := bt.Key(m)
		return ui.Event{Kind: ui.KeyEvent, Key: k.String(), Text: k.Text}, true
	case bt.PasteMsg:
		return ui.Event{Kind: ui.PasteEvent, Text: m.Content}, true
	case bt.ClipboardMsg:
		return ui.Event{Kind: ui.PasteEvent, Text: m.Content}, true
	case bt.ResumeMsg:
		h.kitty.redraw()
	case uv.KittyGraphicsEvent:
		h.kitty.reply(uint32(m.Options.ID), string(m.Payload))
	case bt.FocusMsg:
		h.Frame.Clock.Unfocused = false
		return ui.Event{Kind: ui.FocusEvent}, true
	case bt.BlurMsg:
		h.Frame.Clock.Unfocused = true
		return ui.Event{Kind: ui.BlurEvent}, true
	case bt.MouseClickMsg:
		ev := h.mouse(bt.Mouse(m), ui.Press)
		ev.Mouse.Count = 1
		if ev.Mouse.Button == ui.Left {
			ev.Mouse.Count = h.clicks.Press(ev.Mouse.X, ev.Mouse.Y, time.Now(), 0)
		}
		h.pressed = true
		h.Pointer.Press = h.Pointer.Hover
		return ev, true
	case bt.MouseReleaseMsg:
		h.pressed = false
		h.Pointer.Press, h.Pointer.Drag = 0, 0
		return h.mouse(bt.Mouse(m), ui.Release), true
	case bt.MouseMotionMsg:
		ev := h.mouse(bt.Mouse(m), ui.Motion)
		if h.pressed && h.Pointer.Drag == 0 {
			h.Pointer.Drag = h.Pointer.Press
		}
		return ev, true
	case bt.MouseWheelMsg:
		return h.mouse(bt.Mouse(m), ui.Wheel), true
	}
	return ui.Event{}, false
}

func (h *Host) mouse(m bt.Mouse, a ui.MouseAction) ui.Event {
	ev := ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: m.X, Y: m.Y, Action: a, Mod: mods(m.Mod)}}
	switch m.Button {
	case bt.MouseLeft:
		ev.Mouse.Button = ui.Left
	case bt.MouseMiddle:
		ev.Mouse.Button = ui.Middle
	case bt.MouseRight:
		ev.Mouse.Button = ui.Right
	case bt.MouseWheelUp:
		ev.Mouse.Button = ui.WheelUp
	case bt.MouseWheelDown:
		ev.Mouse.Button = ui.WheelDown
	case bt.MouseWheelLeft:
		ev.Mouse.Button = ui.WheelLeft
	case bt.MouseWheelRight:
		ev.Mouse.Button = ui.WheelRight
	}
	h.mx, h.my, h.moused = m.X, m.Y, true
	h.Pointer.Hover = 0
	if h.Frame.Hits != nil {
		if r, ok := h.Frame.Hits.At(m.X, m.Y); ok {
			h.Pointer.Hover = r.ID
		}
	}
	h.Frame.Hover = h.Pointer.Hover
	return ev
}

func (h *Host) pointerShape() bt.Cmd {
	if !h.moused || h.Frame.Hits == nil {
		return nil
	}
	c := hit.CursorDefault
	if r, ok := h.Frame.Hits.At(h.mx, h.my); ok {
		c = r.Cursor
	}
	if c == h.shape {
		return nil
	}
	h.shape = c
	return bt.Raw("\x1b]22;" + c.String() + "\x1b\\")
}

func mods(m bt.KeyMod) ui.Mod {
	var out ui.Mod
	if m&bt.ModShift != 0 {
		out |= ui.Shift
	}
	if m&bt.ModAlt != 0 {
		out |= ui.Alt
	}
	if m&bt.ModCtrl != 0 {
		out |= ui.Ctrl
	}
	if m&bt.ModMeta != 0 {
		out |= ui.Meta
	}
	return out
}

// Tick reports whether a tick is still wanted. A stale tick, from before a
// later draw, is dropped.
func (h *Host) Tick(m TickMsg) bool { return h.Frame.Clock.Current(m.Gen) }

// Draw draws a frame at now with draw, encodes it for View, and returns the
// tick for the next deadline, or nil when nothing moves.
func (h *Host) Draw(now time.Time, draw func(f *ui.Frame)) bt.Cmd {
	f := h.Frame
	if h.Link != nil {
		h.Link.Begin(f)
	}
	f.Begin(now)
	draw(f)
	at, gen, ok := f.End()
	if h.Link != nil {
		h.Link.End(f)
	}
	extra := h.pictures()
	h.encode(f.Buf)
	if h.moved {
		h.moved = false
		h.marks++
		done := bt.RawMsg{Msg: unmark{h, h.marks}}
		extra = batch(extra, bt.Tick(markSettle, func(time.Time) bt.Msg { return done }))
	}
	f.Buf.ClearDirty()
	if shape := h.pointerShape(); extra == nil {
		extra = shape
	} else if shape != nil {
		extra = bt.Batch(extra, shape)
	}
	if !ok {
		return extra
	}
	tick := bt.Tick(max(at.Sub(now), 0), func(t time.Time) bt.Msg { return TickMsg{Gen: gen, At: t} })
	if extra == nil {
		return tick
	}
	return bt.Batch(extra, tick)
}

func (h *Host) encode(b *cell.Buffer) {
	full := !h.drawn || b.W != h.w || b.H != h.hh || b.Tab != h.tab || b.Tab.Gen() != h.gen
	if full {
		h.drawn, h.w, h.hh, h.tab, h.gen = true, b.W, b.H, b.Tab, b.Tab.Gen()
		h.prev = slices.Grow(h.prev[:0], len(b.Cells))[:len(b.Cells)]
		h.rows = slices.Grow(h.rows[:0], b.H)[:b.H]
	} else if b.DirtyRows() == 0 {
		return
	}
	changed := 0
	for y := range b.H {
		if !full && !b.IsDirty(y) {
			continue
		}
		row, old := b.Row(y), h.prev[y*b.W:(y+1)*b.W]
		if !full && sameCells(row, old) {
			continue
		}
		copy(old, row)
		h.rows[y] = h.encodeRow(h.rows[y][:0], y)
		changed++
	}
	if changed == 0 && !full {
		return
	}
	if changed >= markRows && !full && h.kitty.showing() {
		h.moved = true
		if !h.marked {
			h.marked = true
			h.encodeRows()
		}
	}
	h.join()
}

const plainEnd = "\x1b[m"

func (h *Host) join() {
	h.out = h.out[:0]
	for y, r := range h.rows {
		if y > 0 {
			h.out = append(h.out, '\n')
		}
		h.out = append(h.out, r...)
	}
	h.content = string(append(h.out, plainEnd...))
}

const (
	markRows   = 3
	markBits   = 9
	markSettle = 120 * time.Millisecond
	markRune   = 0xa0
)

type unmark struct {
	h *Host
	n uint64
}

func (u unmark) String() string {
	if h := u.h; h.marked && u.n == h.marks {
		h.marked = false
		h.encodeRows()
		h.join()
	}
	return ""
}

func (h *Host) encodeRows() {
	for y := range h.rows {
		h.rows[y] = h.encodeRow(h.rows[y][:0], y)
	}
}

func (h *Host) encodeRow(dst []byte, y int) []byte {
	row := h.prev[y*h.w : (y+1)*h.w]
	if !h.marked {
		return encodeCells(dst, row, h.tab)
	}
	h.line = append(h.line[:0], row...)
	bit := 0
	for i := range h.line {
		c := &h.line[i]
		if c.Rune != ' ' || c.Flags != 0 || c.Width != 1 {
			continue
		}
		if (y+1)>>bit&1 != 0 {
			c.Rune = markRune
		}
		if bit++; bit == markBits {
			break
		}
	}
	return encodeCells(dst, h.line, h.tab)
}

func sameCells(a, b []cell.Cell) bool {
	if len(a) != len(b) {
		return false
	}
	n := len(a) * int(unsafe.Sizeof(cell.Cell{}))
	return string(unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(a))), n)) ==
		string(unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(b))), n))
}

// View is the last frame as a tea.View, with the cursor a part asked for.
// Each time a kitty picture moves, the content gains or loses a style reset
// at its end, which shows nothing. Bubble Tea stops its frame clock while the
// view stays the same, and a picture that moves alone would wait for it.
func (h *Host) View() bt.View {
	content := h.content
	if n := len(content) - len(plainEnd); n > 0 && !h.kitty.turned() {
		content = content[:n]
	}
	v := bt.NewView(content)
	v.AltScreen = true
	v.MouseMode = bt.MouseModeAllMotion
	v.ReportFocus = true
	v.Images = h.images
	if x, y, ok := h.Frame.CursorAt(); ok {
		st := h.Frame.CursorStyleAt()
		if h.cursor == nil || h.curX != x || h.curY != y || h.curStyle != st {
			h.curX, h.curY, h.curStyle = x, y, st
			h.cursor = teaCursor(x, y, st)
		}
		v.Cursor = h.cursor
	}
	return v
}

func teaCursor(x, y int, s ui.CursorStyle) *bt.Cursor {
	c := bt.NewCursor(x, y)
	switch s.Shape {
	case ui.ShapeBar:
		c.Shape = bt.CursorBar
	case ui.ShapeUnderline:
		c.Shape = bt.CursorUnderline
	}
	c.Blink = s.Blink != ui.BlinkOff
	return c
}

// String draws with draw into a fresh w by h frame and returns it as a
// styled string, for Lip Gloss layout around kit parts.
func String(t *token.Fitted, w, hh int, draw func(f *ui.Frame)) string {
	f := ui.NewFrame(w, hh, t)
	f.Begin(time.Now())
	draw(f)
	return string(Encode(nil, f.Buf))
}

// Encode appends b as styled lines: SGR on each style change, a reset at the
// end of each line, lines joined by newlines.
func Encode(dst []byte, b *cell.Buffer) []byte {
	for y := range b.H {
		if y > 0 {
			dst = append(dst, '\n')
		}
		dst = encodeCells(dst, b.Row(y), b.Tab)
	}
	return dst
}

func encodeCells(dst []byte, row []cell.Cell, tab *cell.Table) []byte {
	cur := -1
	for _, c := range row {
		if c.Width == 0 {
			continue
		}
		if int(c.Style) != cur {
			dst = appendSGR(dst, tab.StyleOf(c.Style))
			cur = int(c.Style)
		}
		switch {
		case c.Flags&cell.FlagCluster != 0:
			dst = append(dst, tab.ClusterOf(c.Rune)...)
		case c.Rune < 0x80:
			dst = append(dst, byte(c.Rune))
		default:
			dst = appendRune(dst, rune(c.Rune))
		}
	}
	return append(dst, "\x1b[0m"...)
}

func appendSGR(dst []byte, s cell.Style) []byte {
	dst = append(dst, "\x1b[0"...)
	if s.Attrs&cell.Bold != 0 {
		dst = append(dst, ";1"...)
	}
	if s.Attrs&cell.Faint != 0 {
		dst = append(dst, ";2"...)
	}
	if s.Attrs&cell.Italic != 0 {
		dst = append(dst, ";3"...)
	}
	switch s.Underline {
	case cell.NoUnderline:
	case cell.SingleUnderline:
		dst = append(dst, ";4"...)
	default:
		dst = append(dst, ";4:"...)
		dst = strconv.AppendInt(dst, int64(s.Underline), 10)
	}
	if s.Attrs&cell.Reverse != 0 {
		dst = append(dst, ";7"...)
	}
	if s.Attrs&cell.Strikethrough != 0 {
		dst = append(dst, ";9"...)
	}
	dst = appendColor(dst, s.Fg, 30)
	dst = appendColor(dst, s.Bg, 40)
	return append(dst, 'm')
}

var byteDec = func() [256]string {
	var a [256]string
	for i := range a {
		a[i] = strconv.Itoa(i)
	}
	return a
}()

func appendColor(dst []byte, c cell.Color, base int) []byte {
	v := uint32(c)
	switch v >> 24 {
	case 1:
		n := int(v & 15)
		dst = append(dst, ';')
		if n < 8 {
			return append(dst, byteDec[base+n]...)
		}
		return append(dst, byteDec[base+60+n-8]...)
	case 2:
		dst = append(dst, ';')
		dst = append(dst, byteDec[base+8]...)
		dst = append(dst, ";5;"...)
		return append(dst, byteDec[v&0xff]...)
	case 3:
		dst = append(dst, ';')
		dst = append(dst, byteDec[base+8]...)
		dst = append(dst, ";2;"...)
		dst = append(dst, byteDec[v>>16&0xff]...)
		dst = append(dst, ';')
		dst = append(dst, byteDec[v>>8&0xff]...)
		dst = append(dst, ';')
		return append(dst, byteDec[v&0xff]...)
	}
	return dst
}

func appendRune(b []byte, r rune) []byte {
	switch {
	case r < 0x800:
		return append(b, 0xc0|byte(r>>6), 0x80|byte(r)&0x3f)
	case r < 0x10000:
		return append(b, 0xe0|byte(r>>12), 0x80|byte(r>>6)&0x3f, 0x80|byte(r)&0x3f)
	}
	return append(b, 0xf0|byte(r>>18), 0x80|byte(r>>12)&0x3f, 0x80|byte(r>>6)&0x3f, 0x80|byte(r)&0x3f)
}
