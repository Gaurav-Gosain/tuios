package kit

import (
	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/layout/anchor"
)

// PopoverPlaces is the default order of places for a popover: under its
// anchor, then above it. Set Prefer to add the sides.
var PopoverPlaces = []anchor.Place{
	{Side: anchor.Below, Align: anchor.Center}, {Side: anchor.Below, Align: anchor.Start},
	{Side: anchor.Below, Align: anchor.End}, {Side: anchor.Above, Align: anchor.Center},
	{Side: anchor.Above, Align: anchor.Start}, {Side: anchor.Above, Align: anchor.End},
}

// Popover is a floating card that belongs to a thing on the screen, its
// anchor: a button, a cell, a row. It places itself beside the anchor
// where it hides the least, and enters and leaves with the overlay
// motion. Esc or a press outside it closes it. The caller draws the
// content in the rect that Draw passes to body.
type Popover struct {
	Overlay
	ID hit.ID
	// Anchor is the rect the popover belongs to.
	Anchor cell.Rect
	// Prefer is the order of places to try. Nil uses PopoverPlaces.
	Prefer []anchor.Place
	// Gap is the rows or columns left between the anchor and the card.
	Gap int

	rect cell.Rect
	fd   fader
}

// Rect is where the card drew last, with its padding.
func (p *Popover) Rect() cell.Rect { return p.rect }

// Update closes the popover on esc or on a press outside the card and the
// anchor, and reports Dismiss. It takes every other press inside the card
// that the content did not use.
func (p *Popover) Update(ev ui.Event) ui.Action {
	if !p.IsOpen() {
		return ui.Action{}
	}
	switch ev.Kind {
	case ui.KeyEvent:
		if ev.Is("esc") {
			p.Close(p.now())
			return ui.Action{Kind: ui.Dismiss}
		}
	case ui.MouseEvent:
		m := ev.Mouse
		if m.Action != ui.Press {
			return ui.Action{}
		}
		if inside(p.rect, m.X, m.Y) {
			return ui.Action{Kind: ui.Handled}
		}
		if !inside(p.Anchor, m.X, m.Y) {
			p.Close(p.now())
			return ui.Action{Kind: ui.Dismiss}
		}
	}
	return ui.Action{}
}

// Draw places a card for content of w by h cells beside the anchor,
// inside bounds, and calls body with the content rect. Draw it after the
// screen under it.
func (p *Popover) Draw(f *ui.Frame, bounds cell.Rect, w, h int, body func(f *ui.Frame, r cell.Rect)) {
	if !p.Visible(f.Now) {
		return
	}
	mo := p.frame(f)
	prefer := p.Prefer
	if prefer == nil {
		prefer = PopoverPlaces
	}
	cw, ch := min(w+4, bounds.W), h+2
	r, pl := anchor.Fit(anchor.Spec{Anchor: p.Anchor, W: cw, H: ch + 2, Bounds: bounds, Prefer: prefer, Gap: p.Gap}, anchor.Cells{Buf: f.Buf})
	r = cell.Rect{X: r.X, Y: r.Y + 1, W: cw, H: ch}
	switch pl.Side {
	case anchor.Above:
		r.Y -= rise(mo)
	case anchor.Below:
		r.Y += rise(mo)
	}
	p.rect = r
	faded := p.fd.begin(f, cell.Rect{X: r.X, Y: r.Y - 1, W: r.W + 1, H: r.H + 2}, mo.Alpha)
	f.Region(hit.Region{Rect: r, ID: p.ID, Kind: hit.Area})
	prev := surface(f, r)
	if body != nil {
		body(f, cell.Rect{X: r.X + 2, Y: r.Y + 1, W: r.W - 4, H: h})
	}
	f.Restore(prev)
	if faded {
		p.fd.end(f, mo.Alpha)
	}
}
