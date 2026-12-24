package kit

import (
	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/behavior"
	"tuios.dev/ui/hit"
)

var (
	scrollThumb = ui.DefineSlot("scroll.thumb", ui.Spec{Bg: ui.Fill, Fg: ui.Faint})
	scrollTrack = ui.DefineSlot("scroll.track", ui.Spec{Bg: ui.Fill, Fg: ui.Border})
	scrollHover = ui.DefineSlot("scroll.thumb.hover", ui.Spec{Bg: ui.Fill, Fg: ui.Strong})
	scrollDrag  = ui.DefineSlot("scroll.thumb.drag", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Accent})
	scrollEdge  = ui.DefineSlot("scroll.edge", ui.Spec{Bg: ui.Fill, Fg: ui.Border})
)

// Scroll is a scrolled view with a thin bar at its right edge. The bar shows
// only when the content is longer than the view. The model keeps it and sets
// Content before each draw. Drawing the content is the caller's.
type Scroll struct {
	behavior.Scroll
	// ID names the area in the hit map. Set it once.
	ID hit.ID

	drag  bool
	grab  int
	track cell.Rect
	view  cell.Rect
}

// Draw lays out the view in r, calls content with the rect to draw in and
// the first line to show, and draws the bar. The content rect is one column
// narrower and one row shorter while the bar shows. The spare row is the
// edge: a faint rule while more content is below, blank at the end.
func (s *Scroll) Draw(f *ui.Frame, r cell.Rect, content func(f *ui.Frame, r cell.Rect, first int)) {
	edge := s.Content > r.H && r.H > 2
	if edge {
		s.SetSize(s.Content, r.H-1)
	} else {
		s.SetSize(s.Content, r.H)
	}
	at := s.Shown(f.Now, f.Motion)
	if t, ok := s.Next(f.Now); ok {
		f.Wake(t)
	}
	view := r
	if s.Overflows() && r.W > 1 {
		view.W--
	}
	if edge {
		view.H--
	}
	s.view = view
	f.Region(hit.Region{Rect: r, ID: s.ID, Kind: hit.Area, Focusable: true})
	content(f, view, int(at+0.5))
	if edge {
		drawEdge(f, view.X, view.X+view.W, r.Y+r.H-1, at < float64(s.Max())-0.5)
	}
	s.track = cell.Rect{X: r.X + r.W - 1, Y: r.Y, W: 1, H: r.H}
	if view.W == r.W {
		s.track = cell.Rect{}
		return
	}
	drawBar(f, s.track, &s.Scroll, at, s.drag, s.ID.Sub(0))
}

func drawEdge(f *ui.Frame, x0, x1, y int, more bool) {
	g, ok := lookRule(f)
	switch {
	case !more:
		g = ' '
	case !ok:
		g = '╌'
		if f.Glyph.Rule < 0x80 {
			g = f.Glyph.Rule
		}
	}
	st := f.Style(scrollEdge, 0)
	for x := x0; x < x1; x++ {
		f.Set(x, y, g, st)
	}
}

func drawBar(f *ui.Frame, r cell.Rect, sc *behavior.Scroll, at float64, drag bool, id hit.ID) {
	f.Region(hit.Region{Rect: r, ID: id, Kind: hit.Handle, Cursor: hit.CursorPointer})
	hover := f.Hovered(id) || drag
	g := glyph(f)
	track := f.Style(scrollTrack, 0)
	thumb := f.Style(scrollThumb, 0)
	switch {
	case drag:
		thumb = f.Style(scrollDrag, 0)
	case hover:
		thumb = f.Style(scrollHover, 0)
	}
	start, size := sc.Thumb(r.H, at)
	for i := range r.H {
		top, bot := 2*i >= start && 2*i < start+size, 2*i+1 >= start && 2*i+1 < start+size
		switch {
		case top && bot:
			f.Set(r.X, r.Y+i, g.thumb, thumb)
		case bot:
			f.Set(r.X, r.Y+i, g.thumbTop, thumb)
		case top:
			f.Set(r.X, r.Y+i, g.thumbBottom, thumb)
		case hover:
			f.Set(r.X, r.Y+i, g.guide, track)
		default:
			f.Set(r.X, r.Y+i, ' ', track)
		}
	}
}

// Update handles page keys, home and end, the wheel, a click on the track
// and a drag of the thumb. Up and down move one line. The wheel over a view
// whose content fits is not used, so a scrolled view around it gets it.
func (s *Scroll) Update(ev ui.Event) ui.Action {
	switch ev.Kind {
	case ui.KeyEvent:
		if scrollKey(&s.Scroll, ev) {
			return ui.Action{Kind: ui.Handled}
		}
	case ui.MouseEvent:
		if barMouse(&s.Scroll, ev.Mouse, s.track, &s.drag, &s.grab) {
			return ui.Action{Kind: ui.Handled}
		}
		m := ev.Mouse
		if m.Action == ui.Wheel && s.Overflows() && inside(s.view, m.X, m.Y) {
			return wheel(&s.Scroll, m)
		}
	}
	return ui.Action{}
}

func scrollKey(sc *behavior.Scroll, ev ui.Event) bool {
	switch ev.Key {
	case "up", "k":
		sc.By(-1)
	case "down", "j":
		sc.By(1)
	case "pgup", "ctrl+b":
		sc.Page(-1)
	case "pgdown", "ctrl+f", "space":
		sc.Page(1)
	case "home", "g":
		sc.Top()
	case "end", "G":
		sc.End()
	default:
		return false
	}
	return true
}

func wheel(sc *behavior.Scroll, m ui.Mouse) ui.Action {
	switch m.Button {
	case ui.WheelUp:
		sc.By(-3)
	case ui.WheelDown:
		sc.By(3)
	default:
		return ui.Action{}
	}
	return ui.Action{Kind: ui.Handled}
}

func barMouse(sc *behavior.Scroll, m ui.Mouse, track cell.Rect, drag *bool, grab *int) bool {
	if *drag {
		switch m.Action {
		case ui.Motion:
			sc.To(sc.FromTrack(track.H, (m.Y-track.Y)*2-*grab))
		case ui.Release:
			*drag = false
		}
		return true
	}
	if m.Action != ui.Press || m.Button != ui.Left || track.Empty() || !inside(track, m.X, m.Y) {
		return false
	}
	start, size := sc.Thumb(track.H, float64(sc.Offset))
	y := (m.Y - track.Y) * 2
	switch {
	case y+1 >= start && y < start+size:
		*drag, *grab = true, y-start
	case y < start:
		sc.Page(-1)
	default:
		sc.Page(1)
	}
	return true
}
