package main

import (
	"context"
	"image/color"
	"sync"

	"github.com/egoist/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

type palette = termview.Palette

func loadPalette(id string) palette {
	var p palette
	ansi, fg, bg, cursor, ok := theme.Colors(id)
	if !ok {
		ansi, fg, bg, cursor, _ = theme.Colors("tokyonight")
	}
	p.ANSI, p.Fg, p.Bg, p.Cursor = ansi, fg, bg, cursor
	if p.Fg == nil {
		p.Fg = color.RGBA{0xc0, 0xca, 0xf5, 0xff}
	}
	if p.Bg == nil {
		p.Bg = color.RGBA{0x1a, 0x1b, 0x26, 0xff}
	}
	if p.Cursor == nil {
		p.Cursor = p.Fg
	}
	return p
}

func uiColor(c color.Color) ui.Color {
	r, g, b, _ := c.RGBA()
	return ui.RGB(uint8(r>>8), uint8(g>>8), uint8(b>>8))
}

type paneView struct {
	session, window, title string

	term *termview.Term
	pal  palette

	mu   sync.Mutex
	ps   *dc.PaneStream
	err  string
	done bool

	changed func()
}

func newPaneView(sess, window, title string, pal palette, changed func()) *paneView {
	return &paneView{session: sess, window: window, title: title, pal: pal, changed: changed, term: termview.New(80, 24, pal, nil)}
}

func (v *paneView) run(r *Remote) {
	ps, reply, err := r.OpenPane(context.Background(), map[string]any{"session": v.session, "window": v.window})
	if err != nil {
		v.fail(err.Error())
		return
	}
	v.mu.Lock()
	v.ps = ps
	if reply.Cols > 0 && reply.Rows > 0 {
		v.term.Resize(reply.Cols, reply.Rows)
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
		if !v.term.Apply(kind, payload) {
			v.fail("The pane closed: " + v.term.Ended())
			return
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

func (v *paneView) send(b []byte) {
	v.mu.Lock()
	ps := v.ps
	v.mu.Unlock()
	if ps != nil && len(b) > 0 {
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

func (v *paneView) size() (int, int) { return v.term.Size() }

func (v *paneView) draw(p *ui.Painter, r ui.Rect) {
	f := v.term.Frame()
	p.Fill(r, uiColor(v.pal.Bg), 0)
	if f.Cols <= 0 || f.Rows <= 0 {
		return
	}
	const probe = "MMMMMMMMMM"
	w10, lineH := p.MeasureText(0, ui.Span{Text: probe, Font: "monospace", Size: 10})
	size := float32(10)
	if w10 > 0 && lineH > 0 {
		size = min(r.W/(float32(f.Cols)*w10/10/10), r.H/(float32(f.Rows)*lineH/10))
	}
	size = min(size, 16)
	cellW := w10 / 10 * size / 10
	cellH := lineH * size / 10
	p.Clip(r, 0, func() { drawFrame(p, r, f, size, cellW, cellH) })
}

func drawFrame(p *ui.Painter, r ui.Rect, f termview.Frame, size, cellW, cellH float32) {
	spans := make([]ui.Span, 0, 16)
	for y, line := range f.Lines {
		spans = spans[:0]
		for _, run := range line.Runs {
			s := ui.Span{Text: run.Text, Font: "monospace", Size: size, Color: uiColor(run.Fg), Italic: run.Italic}
			if run.Bg != nil {
				s.Background = uiColor(run.Bg)
			}
			if run.Bold {
				s.Weight = 700
			}
			spans = append(spans, s)
		}
		p.RichText(r.X, r.Y+float32(y)*cellH, 0, spans...)
		if line.SelTo > line.SelFrom {
			p.Fill(ui.Rect{X: r.X + float32(line.SelFrom)*cellW, Y: r.Y + float32(y)*cellH, W: float32(line.SelTo-line.SelFrom) * cellW, H: cellH}, ui.RGBA(0x7a, 0xa2, 0xf7, 0.3), 0)
		}
	}
	if c := f.Cursor; c != nil {
		p.Fill(ui.Rect{X: r.X + float32(c.X)*cellW, Y: r.Y + float32(c.Y)*cellH, W: max(cellW, 2), H: cellH}, ui.RGBA(0xff, 0xff, 0xff, 0.35), 0)
	}
}
