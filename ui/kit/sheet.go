package kit

import (
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/motion"
)

var (
	sheetTitle = ui.DefineSlot("sheet.title", ui.Spec{Bg: ui.Fill, Fg: ui.Ink, Attrs: cell.Bold})
	sheetEdge  = ui.DefineSlot("sheet.edge", ui.Spec{Bg: ui.Fill, Fg: ui.Border})
)

// SheetSide is the edge a sheet slides in from.
type SheetSide uint8

const (
	SheetRight SheetSide = iota
	SheetLeft
)

// Sheet is a panel that slides in from the side of the screen, over a
// scrim, for work that needs more room than a popover: settings, details,
// a form. It traps the pointer while open. Esc or a press on the scrim
// closes it. The caller draws the content in the rect that Draw passes to
// body.
type Sheet struct {
	Overlay
	ID    hit.ID
	Side  SheetSide
	Title string
	// Width is the width of the panel. Zero is 44, and the panel never
	// takes more than three quarters of the screen.
	Width int

	rect cell.Rect
	fd   fader
}

// Rect is where the panel drew last.
func (s *Sheet) Rect() cell.Rect { return s.rect }

// Update closes the sheet on esc or a press outside the panel, and reports
// Dismiss. It takes every other press, so nothing under the scrim gets it.
func (s *Sheet) Update(ev ui.Event) ui.Action {
	if !s.IsOpen() {
		return ui.Action{}
	}
	switch ev.Kind {
	case ui.KeyEvent:
		if ev.Is("esc") {
			s.Close(s.now())
			return ui.Action{Kind: ui.Dismiss}
		}
	case ui.MouseEvent:
		m := ev.Mouse
		if m.Action != ui.Press {
			return ui.Action{Kind: ui.Handled}
		}
		if !inside(s.rect, m.X, m.Y) {
			s.Close(s.now())
			return ui.Action{Kind: ui.Dismiss}
		}
		return ui.Action{Kind: ui.Handled}
	}
	return ui.Action{}
}

// Draw draws the scrim over screen and the panel at its side, and calls
// body with the content rect under the title.
func (s *Sheet) Draw(f *ui.Frame, screen cell.Rect, body func(f *ui.Frame, r cell.Rect)) {
	if !s.Visible(f.Now) {
		return
	}
	m := s.frame(f)
	w := s.Width
	if w == 0 {
		w = 44
	}
	w = max(min(w, screen.W*3/4), 12)
	off := int(float64(w)*(1-m.Pos) + 0.5)
	r := cell.Rect{X: screen.X + screen.W - w + off, Y: screen.Y, W: w, H: screen.H}
	edge := r.X
	if s.Side == SheetLeft {
		r.X = screen.X - off
		edge = r.X + r.W - 1
	}
	s.rect = r
	faded := s.fd.begin(f, screen, m.Alpha)
	f.Scrim(screen)
	f.Region(hit.Region{Rect: screen, ID: s.ID, Kind: hit.Area})
	if f.Hits != nil {
		f.Hits.Trap(s.ID)
	}
	prev := panel(f, r)
	if !f.Flat() {
		es := f.Style(sheetEdge, 0)
		for y := r.Y; y < r.Y+r.H; y++ {
			f.Set(edge, y, f.Glyph.Frame[5], es)
		}
	}
	x, inner := r.X+3, r.W-6
	f.TextCut(x, r.Y+1, s.Title, f.Style(sheetTitle, 0), inner-6)
	Kbd(f, r.X+r.W-3-KbdWidth("esc"), r.Y+1, "esc")
	if body != nil {
		body(f, cell.Rect{X: x, Y: r.Y + 3, W: inner, H: max(r.H-4, 0)})
	}
	f.Restore(prev)
	if faded {
		s.fd.end(f, m.Alpha)
	}
}

// Open shows the sheet from now.
func (x *Sheet) Open(now time.Time) { x.open(now, motion.SheetSpan) }
