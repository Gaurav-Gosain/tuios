package kit

import (
	"strings"
	"testing"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/motion"
	"tuios.dev/ui/token"
)

type exitCase struct {
	name  string
	close func(now time.Time)
	draw  func(f *ui.Frame)
	rect  func() cell.Rect
}

func exitCases() []exitCase {
	d := newDialog()
	s := &Sheet{ID: 40, Title: "Settings"}
	s.Open(t0)
	p := &Popover{ID: 50, Anchor: cell.Rect{X: 30, Y: 6, W: 6, H: 1}}
	p.Open(t0)
	m := newMenu()
	pal := newPalette()
	ts := &Toasts{ID: 60}
	ts.Push(t0, Toast{ID: 1, Title: "Build passed", Body: "All checks are green.", For: -1})
	tip := &Tip{}
	tip.Point(t0.Add(-time.Second), 70, 40, 12)
	tipAt := cell.Rect{X: 38, Y: 12, W: 8, H: 1}
	text := func(f *ui.Frame, r cell.Rect) {
		f.Text(r.X, r.Y, "Name of the run", f.Style(ui.TextStrong, 0), r.W)
	}
	return []exitCase{
		{"dialog", d.Close, func(f *ui.Frame) { d.Draw(f, f.Rect()) }, func() cell.Rect { return d.rect }},
		{"sheet", s.Close, func(f *ui.Frame) { s.Draw(f, f.Rect(), text) }, func() cell.Rect { return s.rect }},
		{"popover", p.Close, func(f *ui.Frame) { p.Draw(f, f.Rect(), 20, 3, text) }, func() cell.Rect { return p.rect }},
		{"menu", m.Close, func(f *ui.Frame) { m.Draw(f, f.Rect()) }, func() cell.Rect { return m.rect }},
		{"palette", pal.Close, func(f *ui.Frame) { pal.Draw(f, f.Rect()) }, func() cell.Rect { return pal.rect }},
		{"toast", func(now time.Time) { ts.Dismiss(now, 1) }, func(f *ui.Frame) { ts.Draw(f, f.Rect()) }, func() cell.Rect {
			if len(ts.list) == 0 {
				return cell.Rect{}
			}
			return ts.list[0].rect
		}},
		{"tooltip", func(now time.Time) { tip.Point(now, 0, 0, 0) }, func(f *ui.Frame) { tip.Draw(f, tipAt, "Copy the path") }, func() cell.Rect { return tip.rect }},
	}
}

func ink(f *ui.Frame, c cell.Cell) float64 {
	if c.Rune == 0 || c.Rune == ' ' {
		return 0
	}
	st := f.Buf.Tab.StyleOf(c.Style)
	fg := f.Theme.Shown(token.Color(st.Fg)).Lab().L
	bg := f.Theme.Shown(token.Color(st.Bg)).Lab().L
	if fg > bg {
		return fg - bg
	}
	return bg - fg
}

// TestOverlayExitKeepsThePage closes each overlay kind over a page of text
// and draws its exit every 4 ms. The page text outside the overlay keeps its
// glyphs and at least half the ink it had under the open overlay at every
// frame. The box never goes blank: some glyph in it, of the overlay or the
// page, keeps a third of the ink the open overlay had.
func TestOverlayExitKeepsThePage(t *testing.T) {
	const page = "the page under the overlay "
	for _, c := range exitCases() {
		t.Run(c.name, func(t *testing.T) {
			f := overlayFrame(token.TrueColor)
			drawAt := func(now time.Time) {
				f.Begin(now)
				f.FillSlot(f.Rect(), ui.Surface, 0)
				for y := range f.Buf.H {
					f.Text(0, y, strings.Repeat(page, f.Buf.W/len(page)+1), f.Style(ui.TextStrong, 0), f.Buf.W)
				}
				c.draw(f)
				f.End()
			}
			shut := t0.Add(time.Second)
			drawAt(shut.Add(-500 * time.Millisecond))
			drawAt(shut)
			open := make([]float64, f.Buf.W*f.Buf.H)
			box := 0.0
			for y := range f.Buf.H {
				for x := range f.Buf.W {
					open[y*f.Buf.W+x] = ink(f, f.Buf.At(x, y))
				}
			}
			for r, y := c.rect(), c.rect().Y; y < r.Y+r.H; y++ {
				for x := r.X; x < r.X+r.W; x++ {
					box = max(box, open[y*f.Buf.W+x])
				}
			}
			c.close(shut)
			for ms := 4; ms <= 400; ms += 4 {
				drawAt(shut.Add(time.Duration(ms) * time.Millisecond))
				r := c.rect().Intersect(f.Rect())
				lit, bare := false, true
				for y := range f.Buf.H {
					for x := range f.Buf.W {
						cl := f.Buf.At(x, y)
						if x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H {
							lit = lit || ink(f, cl) >= box/3
							bare = bare && page[x%len(page)] == ' '
							continue
						}
						if x >= r.X-1 && x <= r.X+r.W && y >= r.Y-1 && y <= r.Y+r.H {
							continue
						}
						want := page[x%len(page)]
						if want == ' ' {
							continue
						}
						if cl.Rune != uint32(want) || ink(f, cl) < open[y*f.Buf.W+x]/2 {
							t.Fatalf("%d ms into the exit: page cell %d,%d shows %q with ink %.3f", ms, x, y, rune(cl.Rune), ink(f, cl))
						}
					}
				}
				if !r.Empty() && !lit && !bare {
					t.Fatalf("%d ms into the exit: the box %+v shows no glyph with ink", ms, r)
				}
			}
		})
	}
}

// TestOverlayMotionTokens times the enter and the exit of each overlay kind
// against its token, and shows that with motion off both happen at once.
func TestOverlayMotionTokens(t *testing.T) {
	d, s, p, m, pal := &Dialog{}, &Sheet{}, &Popover{}, &Menu{}, &Palette{}
	for _, c := range []struct {
		name string
		o    *Overlay
		open func(time.Time)
		span motion.Span
	}{
		{"dialog", &d.Overlay, d.Open, motion.DialogSpan},
		{"sheet", &s.Overlay, s.Open, motion.SheetSpan},
		{"popover", &p.Overlay, p.Open, motion.PopoverSpan},
		{"menu", &m.Overlay, m.Open, motion.PopoverSpan},
		{"palette", &pal.Overlay, pal.Open, motion.DialogSpan},
	} {
		t.Run(c.name, func(t *testing.T) {
			o := c.o
			c.open(t0)
			if got := o.p.Settles(t0); got.Sub(t0) != c.span.In {
				t.Errorf("enter takes %v, want %v", got.Sub(t0), c.span.In)
			}
			shut := t0.Add(time.Second)
			o.Close(shut)
			if got := o.p.Settles(shut); got.Sub(shut) != c.span.Out {
				t.Errorf("exit takes %v, want %v", got.Sub(shut), c.span.Out)
			}
			f := overlayFrame(token.TrueColor)
			f.Motion = motion.Off
			f.Begin(shut.Add(2 * time.Second))
			o.frame(f)
			c.open(shut.Add(2 * time.Second))
			if v := o.p.Value(shut.Add(2 * time.Second)); v != 1 {
				t.Errorf("motion off: open shows %.2f at once, want 1", v)
			}
			o.Close(shut.Add(2 * time.Second))
			if o.Visible(shut.Add(2 * time.Second)) {
				t.Error("motion off: the overlay is still visible after close")
			}
		})
	}
}

// TestMenuEdgeKeepsNoHalfGlyphs opens a select menu under its field, with a row of
// buttons in the row its top edge takes. The edge never cuts that row into
// half cells: it covers it whole. Over a blank ground the edge stays a lip.
func TestMenuEdgeKeepsNoHalfGlyphs(t *testing.T) {
	for _, busy := range []bool{true, false} {
		f := overlayFrame(token.TrueColor)
		f.Motion = motion.Off
		s := &Select{ID: 20, Options: []string{"opus", "sonnet", "haiku"}}
		m := &s.menu
		f.Begin(t0.Add(time.Second))
		f.FillSlot(f.Rect(), ui.Surface, 0)
		if busy {
			for y := 5; y < f.Buf.H; y++ {
				f.Text(10, y, "Cancel   Start agent", f.Style(ui.TextStrong, 0), 24)
			}
		}
		s.Draw(f, cell.Rect{X: 10, Y: 4, W: 24, H: 1})
		s.Open()
		s.DrawMenu(f, cell.Rect{X: 10, Y: 4, W: 24, H: f.Buf.H - 4})
		f.End()
		r := m.rect
		if r.Y-1 <= m.Anchor.Y {
			t.Fatalf("the menu %+v does not open under its field %+v", r, m.Anchor)
		}
		lips := 0
		for x := r.X; x < r.X+r.W; x++ {
			if f.Buf.At(x, r.Y-1).Rune == uint32(f.Glyph.LipTop) {
				lips++
			}
		}
		if busy && lips > 0 {
			t.Errorf("over buttons the top edge of the menu at row %d cuts %d cells in half", r.Y-1, lips)
		}
		if !busy && lips != r.W {
			t.Errorf("over a blank ground the top edge has %d lip cells, want %d", lips, r.W)
		}
	}
}
