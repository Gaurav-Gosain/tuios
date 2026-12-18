package kit

import (
	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
)

var (
	crumbLink    = ui.DefineSlot("breadcrumb.link", ui.Spec{Bg: ui.Fill, Fg: ui.Muted})
	crumbHover   = ui.DefineSlot("breadcrumb.hover", ui.Spec{Bg: ui.Fill, Fg: ui.Ink, Line: cell.SingleUnderline})
	crumbCurrent = ui.DefineSlot("breadcrumb.current", ui.Spec{Bg: ui.Fill, Fg: ui.Ink, Attrs: cell.Bold})
	crumbSep     = ui.DefineSlot("breadcrumb.separator", ui.Spec{Bg: ui.Fill, Fg: ui.Faint})
	crumbFocus   = ui.DefineSlot("breadcrumb.focus", ui.Spec{Bg: ui.Step, Fg: ui.Ink})
)

// Breadcrumb draws a path of places, from the root to the current place,
// on one row. Each place but the last is a link. When the row is too
// narrow, the places after the first fold into an ellipsis.
type Breadcrumb struct {
	ID    hit.ID
	Items []string
	// At is the place the keyboard is on while Focused.
	At      int
	Focused bool
	Name    string

	hits []crumbHit
}

type crumbHit struct {
	r cell.Rect
	i int
}

// Update moves the keyboard between places with the arrow keys and reports
// Activate, with the place in Index, for enter or a click on a link.
func (b *Breadcrumb) Update(ev ui.Event) ui.Action {
	last := len(b.Items) - 1
	if last < 0 {
		return ui.Action{}
	}
	if ev.Kind == ui.MouseEvent {
		m := ev.Mouse
		if m.Action != ui.Press || m.Button != ui.Left {
			return ui.Action{}
		}
		for _, h := range b.hits {
			if inside(h.r, m.X, m.Y) && h.i < last {
				b.At = h.i
				return ui.Action{Kind: ui.Activate, Index: h.i}
			}
		}
		return ui.Action{}
	}
	switch {
	case ev.Is("left", "h"):
		b.At = max(min(b.At, last)-1, 0)
	case ev.Is("right", "l"):
		b.At = min(b.At+1, last)
	case ev.Is("home"):
		b.At = 0
	case ev.Is("end"):
		b.At = last
	case ev.Is("enter", "space"):
		if b.At < last {
			return ui.Action{Kind: ui.Activate, Index: b.At}
		}
		return ui.Action{Kind: ui.Handled}
	default:
		return ui.Action{}
	}
	return ui.Action{Kind: ui.Handled}
}

func (b *Breadcrumb) sep(f *ui.Frame) rune {
	if f.Glyph == &ui.ASCIIGlyphs {
		return '/'
	}
	return '›'
}

// Draw draws the path on the top row of r.
func (b *Breadcrumb) Draw(f *ui.Frame, r cell.Rect) {
	b.hits = b.hits[:0]
	n := len(b.Items)
	if n == 0 || r.W <= 0 || r.H <= 0 {
		return
	}
	show := make([]int, 0, n)
	for i := range n {
		show = append(show, i)
	}
	width := func(s []int) int {
		w := 0
		for _, i := range s {
			if i < 0 {
				w += 1 + 3
				continue
			}
			w += ui.Width(b.Items[i]) + 3
		}
		return w - 3
	}
	for len(show) > 2 && width(show) > r.W {
		if show[1] >= 0 {
			show = append([]int{show[0], -1}, show[2:]...)
		} else if len(show) > 3 {
			show = append([]int{show[0], -1}, show[3:]...)
		} else {
			break
		}
	}
	x, end := r.X, r.X+r.W
	last := n - 1
	ss := f.Style(crumbSep, 0)
	for k, i := range show {
		if k > 0 {
			f.Set(x+1, r.Y, b.sep(f), ss)
			x += 3
		}
		if x >= end {
			break
		}
		if i < 0 {
			f.Set(x, r.Y, f.Glyph.Ellipsis, ss)
			x++
			continue
		}
		s := crumbLink
		id := b.ID.Sub(i)
		switch {
		case b.Focused && i == min(b.At, last):
			s = crumbFocus
		case i == last:
			s = crumbCurrent
		case b.ID != 0 && f.Hovered(id):
			s = crumbHover
		}
		w := f.TextCut(x, r.Y, b.Items[i], f.Style(s, 0), end-x)
		at := cell.Rect{X: x, Y: r.Y, W: w, H: 1}
		b.hits = append(b.hits, crumbHit{r: at, i: i})
		if b.ID != 0 && i < last {
			f.Region(hit.Region{Rect: at, ID: id, Kind: hit.Button, Cursor: hit.CursorPointer, Index: i})
		}
		x += w
	}
	if f.Reporting() {
		b.report(f, r)
	}
}

func (b *Breadcrumb) report(f *ui.Frame, r cell.Rect) {
	last := len(b.Items) - 1
	nd := ui.Node{ID: b.ID, Name: b.Name, Kind: "breadcrumb", Label: b.Name, Rect: r, Acts: ui.CanSelect,
		Total: len(b.Items), Cursor: min(b.At, last), Value: b.Items[last], Prev: "left", Next: "right"}
	if b.Focused {
		nd.Flags |= ui.NodeFocused
	}
	items := make([]ui.Item, min(len(b.Items), maxItems))
	for i := range items {
		items[i] = ui.Item{Label: b.Items[i], Disabled: i == last}
		for _, h := range b.hits {
			if h.i == i {
				items[i].Rect = h.r
			}
		}
	}
	nd.Items = items
	f.Report(&nd)
}
