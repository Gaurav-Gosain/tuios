package kit

import (
	"math"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/motion"
)

var (
	splitHandle    = ui.DefineSlot("split.handle", ui.Spec{Bg: ui.Fill, Fg: ui.Border})
	splitHover     = ui.DefineSlot("split.handle.hover", ui.Spec{Bg: ui.Fill, Fg: ui.Strong})
	splitDrag      = ui.DefineSlot("split.handle.drag", ui.Spec{Bg: ui.Fill, Fg: ui.Ring})
	splitGrip      = ui.DefineSlot("split.grip", ui.Spec{Bg: ui.Fill, Fg: ui.Faint})
	splitGripHover = ui.DefineSlot("split.grip.hover", ui.Spec{Bg: ui.Fill, Fg: ui.Ink})
)

// Axis is the direction a split divides.
type Axis uint8

const (
	// Horizontal puts the panes side by side.
	Horizontal Axis = iota
	// Vertical stacks the panes.
	Vertical
)

// Split divides a rect into two panes with a one-cell handle between them:
// a quiet line with a grip at its middle, brighter under the pointer and
// in the ring colour while held or focused. Drag the handle, or focus it
// and use the arrows, to resize. A double
// click on the handle resets the ratio. Keyboard changes and resets spring
// to the new size under full motion; a drag follows the pointer.
type Split struct {
	Axis Axis
	// Ratio is the share of the first pane, from 0 to 1.
	Ratio float64
	// Reset is the ratio a double click restores. Zero is one half.
	Reset float64
	// Min is the smallest size of each pane in cells. Zero is 4.
	Min int
	// ID names the handle in the hit map. Set it once.
	ID hit.ID
	// Focused makes the arrows resize.
	Focused bool

	shown  motion.Spring
	live   bool
	drag   bool
	r      cell.Rect
	handle cell.Rect
}

func (s *Split) span() int {
	if s.Axis == Vertical {
		return s.r.H - 1
	}
	return s.r.W - 1
}

func (s *Split) limits() (lo, hi float64) {
	n := s.span()
	m := s.Min
	if m <= 0 {
		m = 4
	}
	if n <= 2*m {
		return 0.5, 0.5
	}
	return float64(m) / float64(n), float64(n-m) / float64(n)
}

// Layout draws the handle in r and returns the two pane rects.
func (s *Split) Layout(f *ui.Frame, r cell.Rect) (a, b cell.Rect) {
	s.r = r
	if s.Ratio <= 0 || s.Ratio >= 1 {
		s.Ratio = s.reset()
	}
	lo, hi := s.limits()
	s.Ratio = min(max(s.Ratio, lo), hi)
	if !s.live || s.drag || f.Motion != motion.Full {
		s.shown = motion.NewSpring(motion.Snappy, s.Ratio)
		s.live = true
	}
	s.shown.Target = s.Ratio
	s.shown.Update(f.Now)
	n := s.span()
	if at, ok := s.shown.NextCell(f.Now, float64(n)); ok {
		f.Wake(at)
	}
	k := int(math.Round(s.shown.Pos * float64(n)))
	k = min(max(k, 0), max(n, 0))
	if s.Axis == Vertical {
		a = cell.Rect{X: r.X, Y: r.Y, W: r.W, H: k}
		s.handle = cell.Rect{X: r.X, Y: r.Y + k, W: r.W, H: 1}
		b = cell.Rect{X: r.X, Y: r.Y + k + 1, W: r.W, H: r.H - k - 1}
	} else {
		a = cell.Rect{X: r.X, Y: r.Y, W: k, H: r.H}
		s.handle = cell.Rect{X: r.X + k, Y: r.Y, W: 1, H: r.H}
		b = cell.Rect{X: r.X + k + 1, Y: r.Y, W: r.W - k - 1, H: r.H}
	}
	cur := hit.CursorResizeH
	if s.Axis == Vertical {
		cur = hit.CursorResizeV
	}
	f.Region(hit.Region{Rect: s.handle, ID: s.ID, Kind: hit.Handle, Cursor: cur, Focusable: true})
	g := glyph(f)
	line, grip := f.Style(splitHandle, 0), f.Style(splitGrip, 0)
	switch {
	case s.drag || s.Focused:
		line = f.Style(splitDrag, 0)
		grip = line
	case f.Hovered(s.ID):
		line, grip = f.Style(splitHover, 0), f.Style(splitGripHover, 0)
	}
	f.Fill(s.handle, line)
	hl := max(s.handle.W, s.handle.H)
	ch, gc := g.guide, g.grip
	if s.Axis == Vertical {
		ch, gc = g.rule, g.gripH
	}
	if g.plain {
		gc = ':'
		if s.Axis == Vertical {
			gc = '='
		}
	}
	for i := range hl {
		c, st := ch, line
		if i >= hl/2-1 && i <= hl/2+1 && hl >= 5 {
			c, st = gc, grip
		}
		if s.Axis == Vertical {
			f.Set(s.handle.X+i, s.handle.Y, c, st)
		} else {
			f.Set(s.handle.X, s.handle.Y+i, c, st)
		}
	}
	return a, b
}

func (s *Split) reset() float64 {
	if s.Reset > 0 && s.Reset < 1 {
		return s.Reset
	}
	return 0.5
}

// Grow moves the handle n cells toward the end, or toward the start for a
// negative n.
func (s *Split) Grow(n int) {
	sp := s.span()
	if sp <= 0 {
		return
	}
	lo, hi := s.limits()
	cells := math.Round(s.Ratio*float64(sp)) + float64(n)
	s.Ratio = min(max(cells/float64(sp), lo), hi)
}

// Update handles a drag and a double click on the handle and, while
// focused, the arrows (shift for five cells), home, end and enter to reset.
// A change returns Change.
func (s *Split) Update(ev ui.Event) ui.Action {
	switch ev.Kind {
	case ui.KeyEvent:
		if !s.Focused {
			return ui.Action{}
		}
		lo, hi := s.limits()
		k := ev.Key
		if s.Axis == Vertical {
			k = across(k)
		}
		switch k {
		case "left":
			s.Grow(-1)
		case "right":
			s.Grow(1)
		case "shift+left":
			s.Grow(-5)
		case "shift+right":
			s.Grow(5)
		case "home":
			s.Ratio = lo
		case "end":
			s.Ratio = hi
		case "enter", "=":
			s.Ratio = s.reset()
		default:
			return ui.Action{}
		}
		return ui.Action{Kind: ui.Change}
	case ui.MouseEvent:
		m := ev.Mouse
		if s.drag {
			switch m.Action {
			case ui.Motion:
				p, o := m.X-s.r.X, s.r.W-1
				if s.Axis == Vertical {
					p, o = m.Y-s.r.Y, s.r.H-1
				}
				if o > 0 {
					lo, hi := s.limits()
					s.Ratio = min(max(float64(p)/float64(o), lo), hi)
				}
				return ui.Action{Kind: ui.Change}
			case ui.Release:
				s.drag = false
				return ui.Action{Kind: ui.Change}
			}
			return ui.Action{Kind: ui.Handled}
		}
		if m.Action == ui.Press && m.Button == ui.Left && inside(s.handle, m.X, m.Y) {
			if m.Count >= 2 {
				s.Ratio = s.reset()
				return ui.Action{Kind: ui.Change}
			}
			s.drag = true
			return ui.Action{Kind: ui.Handled}
		}
	}
	return ui.Action{}
}

func across(k string) string {
	switch k {
	case "up":
		return "left"
	case "down":
		return "right"
	case "shift+up":
		return "shift+left"
	case "shift+down":
		return "shift+right"
	case "left", "right", "shift+left", "shift+right":
		return ""
	}
	return k
}

// Dragging reports whether the handle is held.
func (s *Split) Dragging() bool { return s.drag }
