package main

import (
	"encoding/binary"
	"image/color"
	"strings"
	"sync"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/egoist/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"tuios.dev/vt"
)

// palette is the terminal's colors, from a tuios theme.
type palette struct {
	ansi   [16]color.Color
	fg, bg color.Color
	cursor color.Color
}

func loadPalette(id string) palette {
	var p palette
	var ok bool
	p.ansi, p.fg, p.bg, p.cursor, ok = theme.Colors(id)
	if !ok {
		p.ansi, p.fg, p.bg, p.cursor, _ = theme.Colors("tokyonight")
	}
	if p.fg == nil {
		p.fg = color.RGBA{0xc0, 0xca, 0xf5, 0xff}
	}
	if p.bg == nil {
		p.bg = color.RGBA{0x1a, 0x1b, 0x26, 0xff}
	}
	if p.cursor == nil {
		p.cursor = p.fg
	}
	return p
}

func (p *palette) resolve(c color.Color, def color.Color) color.Color {
	switch v := c.(type) {
	case nil:
		return def
	case ansi.BasicColor:
		if int(v) < 16 && p.ansi[v] != nil {
			return p.ansi[v]
		}
	case ansi.IndexedColor:
		if int(v) < 16 && p.ansi[v] != nil {
			return p.ansi[v]
		}
	}
	return c
}

func uiColor(c color.Color) ui.Color {
	r, g, b, _ := c.RGBA()
	return ui.RGB(uint8(r>>8), uint8(g>>8), uint8(b>>8))
}

// paneView is one pane of the computer, live: the daemon's stream of it
// into tuios's own terminal emulator, which the view draws cell by cell.
type paneView struct {
	session, window, title string

	mu   sync.Mutex
	emu  *vt.Emulator
	ps   *session.PaneStream
	pal  palette
	err  string
	done bool

	changed func()
}

func newPaneView(sess, window, title string, pal palette, changed func()) *paneView {
	return &paneView{session: sess, window: window, title: title, pal: pal, changed: changed, emu: vt.NewEmulator(80, 24)}
}

// run streams the pane until it ends or the view closes.
func (v *paneView) run(r *Remote) {
	ps, reply, err := r.OpenPane(v.session, v.window)
	if err != nil {
		v.fail(err.Error())
		return
	}
	v.mu.Lock()
	v.ps = ps
	if reply.Cols > 0 && reply.Rows > 0 {
		v.emu.Resize(reply.Cols, reply.Rows)
	}
	if reply.Title != "" {
		v.title = reply.Title
	}
	v.mu.Unlock()
	for {
		kind, payload, err := ps.ReadFrame()
		if err != nil {
			v.fail("The stream ended.")
			return
		}
		switch kind {
		case session.PaneFrameSnapshot:
			if len(payload) < 12 {
				continue
			}
			cols, rows := int(binary.BigEndian.Uint16(payload[8:])), int(binary.BigEndian.Uint16(payload[10:]))
			v.mu.Lock()
			if cols > 0 && rows > 0 {
				v.emu.Resize(cols, rows)
			}
			_, _ = v.emu.Write([]byte("\x1bc"))
			_, _ = v.emu.Write(payload[12:])
			v.mu.Unlock()
		case session.PaneFrameOutput:
			if len(payload) > 8 {
				v.mu.Lock()
				_, _ = v.emu.Write(payload[8:])
				v.mu.Unlock()
			}
		case session.PaneFrameResize:
			if len(payload) >= 12 {
				cols, rows := int(binary.BigEndian.Uint16(payload[8:])), int(binary.BigEndian.Uint16(payload[10:]))
				v.mu.Lock()
				if cols > 0 && rows > 0 {
					v.emu.Resize(cols, rows)
				}
				v.mu.Unlock()
			}
		case session.PaneFrameEnd:
			v.fail("The pane closed: " + string(payload))
			return
		default:
			continue
		}
		v.changed()
	}
}

func (v *paneView) fail(msg string) {
	v.mu.Lock()
	v.err, v.done = msg, true
	v.mu.Unlock()
	v.changed()
}

// send types b into the pane.
func (v *paneView) send(b []byte) {
	v.mu.Lock()
	ps := v.ps
	v.mu.Unlock()
	if ps != nil {
		go func() { _ = ps.Input(b) }()
	}
}

func (v *paneView) close() {
	v.mu.Lock()
	ps := v.ps
	v.ps = nil
	v.mu.Unlock()
	if ps != nil {
		_ = ps.Close()
	}
}

// size is the pane's cells.
func (v *paneView) size() (int, int) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.emu.Width(), v.emu.Height()
}

// draw paints the screen in r, its font sized so the pane's columns fill the
// width. A run of cells with one style is one span.
func (v *paneView) draw(p *ui.Painter, r ui.Rect) {
	v.mu.Lock()
	defer v.mu.Unlock()
	cols, rows := v.emu.Width(), v.emu.Height()
	p.Fill(r, uiColor(v.pal.bg), 0)
	if cols <= 0 || rows <= 0 {
		return
	}
	const probe = "MMMMMMMMMM"
	w10, lineH := p.MeasureText(0, ui.Span{Text: probe, Font: "monospace", Size: 10})
	// The font fits the pane's columns in the width and its rows in the
	// height, and grows no larger than 16.
	size := float32(10)
	if w10 > 0 && lineH > 0 {
		size = min(r.W/(float32(cols)*w10/10/10), r.H/(float32(rows)*lineH/10))
	}
	size = min(size, 16)
	cellW := w10 / 10 * size / 10
	cellH := lineH * size / 10
	p.Clip(r, 0, func() { v.drawCells(p, r, cols, rows, size, cellW, cellH) })
}

func (v *paneView) drawCells(p *ui.Painter, r ui.Rect, cols, rows int, size, cellW, cellH float32) {
	var spans []ui.Span
	var run strings.Builder
	for y := range rows {
		spans = spans[:0]
		run.Reset()
		var cur uv.Style
		curSet := false
		flush := func() {
			if run.Len() == 0 {
				return
			}
			fg := v.pal.resolve(cur.Fg, v.pal.fg)
			bg := v.pal.resolve(cur.Bg, nil)
			if cur.Attrs&uv.AttrReverse != 0 {
				if bg == nil {
					bg = v.pal.bg
				}
				fg, bg = bg, fg
			}
			s := ui.Span{Text: run.String(), Font: "monospace", Size: size, Color: uiColor(fg)}
			if bg != nil {
				s.Background = uiColor(bg)
			}
			if cur.Attrs&uv.AttrBold != 0 {
				s.Weight = 700
			}
			if cur.Attrs&uv.AttrItalic != 0 {
				s.Italic = true
			}
			spans = append(spans, s)
			run.Reset()
		}
		for x := 0; x < cols; x++ {
			c := v.emu.CellAt(x, y)
			if c == nil {
				if !curSet || !cur.IsZero() {
					flush()
					cur, curSet = uv.Style{}, true
				}
				run.WriteByte(' ')
				continue
			}
			if c.Width == 0 {
				continue
			}
			if !curSet || !cur.Equal(&c.Style) {
				flush()
				cur, curSet = c.Style, true
			}
			if c.Content == "" {
				run.WriteByte(' ')
			} else {
				run.WriteString(c.Content)
			}
		}
		flush()
		p.RichText(r.X, r.Y+float32(y)*cellH, 0, spans...)
	}
	cp := v.emu.CursorPosition()
	if cp.X >= 0 && cp.X < cols && cp.Y >= 0 && cp.Y < rows {
		p.Fill(ui.Rect{X: r.X + float32(cp.X)*cellW, Y: r.Y + float32(cp.Y)*cellH, W: max(cellW, 2), H: cellH}, ui.RGBA(0xff, 0xff, 0xff, 0.35), 0)
	}
}
