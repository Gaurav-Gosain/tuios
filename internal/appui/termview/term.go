package termview

import (
	"encoding/binary"
	"image/color"
	"sync"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	kcell "tuios.dev/cell"
	"tuios.dev/progstatus"
	"tuios.dev/vt"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// Term is one pane in a view: its emulator, fed by the pane's stream, and
// the view's state on top of it. It is safe for use from several
// goroutines: the stream reader applies frames while the UI reads frames
// and sends input.
type Term struct {
	mu  sync.Mutex
	emu *vt.Emulator
	pal Palette

	offset int
	seen   int64
	ends   int

	sel     Selection
	selOn   bool
	latched Mods
	locked  Mods

	title string
	ended string

	img images

	gen         uint64
	runCacheGen uint64
	runCache    map[int64]cachedRow
	cellTab     *kcell.Table
	rowMap      vt.RowMap
	rowBuf      []kcell.Cell

	changed   func()
	repainted func()
}

type cachedRow struct {
	runs   []Run
	hasImg bool
}

func (t *Term) invalidateLocked() {
	t.gen++
}

// New returns a Term of cols by rows with the palette pal. changed, when
// not nil, is called after every change a frame or a scroll makes, on the
// goroutine that made it.
func New(cols, rows int, pal Palette, changed func()) *Term {
	t := &Term{emu: vt.NewEmulator(max(cols, 1), max(rows, 1)), pal: pal, changed: changed}
	t.emu.SetCallbacks(vt.Callbacks{
		Title:     func(s string) { t.title = s },
		AltScreen: func(bool) { t.dropPlaces(func(p *place) bool { return p.alt }) },
		ProgramStatus: func(ev progstatus.Event) {
			if ev.Reset {
				t.clearPlaces(false)
				t.clearPlaces(true)
			}
		},
	})
	t.hookImages()
	return t
}

func (t *Term) notify() {
	if t.changed != nil {
		t.changed()
	}
}

// SetPalette replaces the colours the frames resolve.
func (t *Term) SetPalette(p Palette) {
	t.mu.Lock()
	t.pal = p
	t.invalidateLocked()
	report := t.repainted
	t.mu.Unlock()
	if report != nil {
		report()
	}
	t.notify()
}

// OnPalette sets a function that runs after SetPalette, so that a client can
// send the daemon a new Report.
func (t *Term) OnPalette(fn func()) {
	t.mu.Lock()
	t.repainted = fn
	t.mu.Unlock()
}

// Apply feeds one frame of the pane's stream (daemonclient.PaneStream) to
// the emulator. It returns false when the frame ends the stream. A
// snapshot, as after the link comes back, replaces the history, and a view
// scrolled into the history stays on the line it showed.
func (t *Term) Apply(kind byte, payload []byte) bool {
	t.mu.Lock()
	more := t.applyLocked(kind, payload)
	t.mu.Unlock()
	t.notify()
	return more
}

func (t *Term) applyLocked(kind byte, payload []byte) bool {
	switch kind {
	case daemonclient.PaneFrameSnapshot:
		if len(payload) < 12 {
			return true
		}
		cols, rows := int(binary.BigEndian.Uint16(payload[8:])), int(binary.BigEndian.Uint16(payload[10:]))
		if cols > 0 && rows > 0 {
			t.emu.Resize(cols, rows)
		}
		was, kept := t.offset, t.emu.ScrollbackLen()
		t.emu.ClearScrollback()
		_, _ = t.emu.Write([]byte("\x1bc"))
		t.resetImages()
		_, _ = t.emu.Write(payload[12:])
		t.offset, t.selOn = 0, false
		t.emu.ReleaseScrollbackCache()
		t.rowMap = vt.RowMap{}
		if was > 0 && !t.emu.IsAltScreen() {
			t.offset = min(was+max(0, t.emu.ScrollbackLen()-kept), t.emu.ScrollbackLen())
		}
		t.seen = t.historyLocked()
		t.invalidateLocked()
	case daemonclient.PaneFrameGraphics:
		t.graphicsLocked(payload)
		t.invalidateLocked()
	case daemonclient.PaneFrameOutput:
		if len(payload) > 8 {
			_, _ = t.emu.Write(payload[8:])
			t.keepViewLocked()
			t.invalidateLocked()
		}
	case daemonclient.PaneFrameResize:
		if len(payload) >= 12 {
			cols, rows := int(binary.BigEndian.Uint16(payload[8:])), int(binary.BigEndian.Uint16(payload[10:]))
			if cols > 0 && rows > 0 {
				t.emu.Resize(cols, rows)
				t.keepViewLocked()
				t.invalidateLocked()
			}
		}
	case daemonclient.PaneFrameEnd:
		t.ended = string(payload)
		if t.ended == "" {
			t.ended = "The pane closed."
		}
		return false
	case daemonclient.PaneFrameError:
		t.ended = string(payload)
		return false
	}
	return true
}

// Write feeds raw output to the emulator, for a pane that is not a stream,
// such as a recording.
func (t *Term) Write(p []byte) (int, error) {
	t.mu.Lock()
	n, err := t.emu.Write(p)
	t.keepViewLocked()
	t.invalidateLocked()
	t.mu.Unlock()
	t.notify()
	return n, err
}

// Ended is why the stream ended, or empty while it runs.
func (t *Term) Ended() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.ended
}

// Title is the title the pane's program set last.
func (t *Term) Title() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.title
}

// Size is the pane's size in cells.
func (t *Term) Size() (cols, rows int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.emu.Width(), t.emu.Height()
}

// Resize sets the emulator's size, as when the view takes a lease of its
// own. The daemon's next R frame says the size the pane has.
func (t *Term) Resize(cols, rows int) {
	if cols <= 0 || rows <= 0 {
		return
	}
	t.mu.Lock()
	t.emu.Resize(cols, rows)
	t.keepViewLocked()
	t.invalidateLocked()
	t.mu.Unlock()
	t.notify()
}

func (t *Term) historyLocked() int64 {
	return t.emu.HistoryDropped() + int64(t.emu.ScrollbackLen())
}

func (t *Term) keepViewLocked() {
	h := t.historyLocked()
	moved := int(h - t.seen)
	t.seen = h
	if t.offset > 0 {
		t.offset = max(0, t.offset+moved)
	}
	t.offset = min(t.offset, t.emu.ScrollbackLen())
}

// ScrollBy moves the view n rows into the scrollback, or back towards the
// live screen for a negative n. The alternate screen has no scrollback.
func (t *Term) ScrollBy(n int) {
	t.mu.Lock()
	t.scrollLocked(n)
	t.mu.Unlock()
	t.notify()
}

func (t *Term) scrollLocked(n int) {
	was := t.offset
	if t.emu.IsAltScreen() {
		t.offset = 0
	} else {
		t.offset = max(0, min(t.offset+n, t.emu.ScrollbackLen()))
	}
	if was > 0 && t.offset == 0 {
		t.emu.ReleaseScrollbackCache()
	}
}

// Trim drops frame caches and emulator scratch buffers that can be rebuilt on
// the next paint, reducing memory for background panes.
func (t *Term) Trim() {
	t.mu.Lock()
	t.runCache = nil
	t.rowBuf = nil
	t.cellTab = nil
	t.rowMap = vt.RowMap{}
	if t.offset == 0 {
		t.emu.ReleaseScrollbackCache()
	}
	t.emu.ReleaseReflowScratch()
	t.mu.Unlock()
}

// ScrollToBottom shows the live screen.
func (t *Term) ScrollToBottom() {
	t.mu.Lock()
	t.ends++
	t.mu.Unlock()
	t.ScrollBy(-1 << 30)
}

// Ends counts the calls of ScrollToBottom, so that a painter with a position
// of its own can go to the end too.
func (t *Term) Ends() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.ends
}

// History is how many rows the view can scroll back: the scrollback, or none
// on the alternate screen.
func (t *Term) History() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.emu.IsAltScreen() {
		return 0
	}
	return t.emu.ScrollbackLen()
}

// Offset is how many rows the view sits above the live screen.
func (t *Term) Offset() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.offset
}

func (t *Term) lineLocked(abs int64) uv.Line {
	dropped := t.emu.HistoryDropped()
	n := int64(t.emu.ScrollbackLen())
	switch {
	case abs < dropped:
		return nil
	case abs < dropped+n:
		return t.emu.ScrollbackLine(int(abs - dropped))
	}
	y := int(abs - dropped - n)
	if y >= t.emu.Height() {
		return nil
	}
	w := t.emu.Width()
	line := make(uv.Line, w)
	for x := range w {
		if c := t.emu.CellAt(x, y); c != nil {
			line[x] = *c
		} else {
			line[x] = uv.EmptyCell
		}
	}
	return line
}

func (t *Term) topLocked() int64 {
	return t.historyLocked() - int64(t.offset)
}

// Palette is a pane's colours: the sixteen ANSI colours and the defaults.
type Palette struct {
	ANSI      [16]color.Color
	Fg, Bg    color.Color
	Cursor    color.Color
	Selection color.Color
}

func (p *Palette) resolve(c, def color.Color) color.Color {
	switch v := c.(type) {
	case nil:
		return def
	case ansi.BasicColor:
		if int(v) < 16 && p.ANSI[v] != nil {
			return p.ANSI[v]
		}
	case ansi.IndexedColor:
		if int(v) < 16 && p.ANSI[v] != nil {
			return p.ANSI[v]
		}
	}
	return c
}
