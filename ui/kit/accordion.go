package kit

import (
	"math"
	"time"

	"tuios.dev/cell"
	"tuios.dev/cellstr"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/motion"
)

var (
	accTitle   = ui.DefineSlot("accordion.title", ui.Spec{Bg: ui.Fill, Fg: ui.Ink, Attrs: cell.Bold})
	accHover   = ui.DefineSlot("accordion.hover", ui.Spec{Bg: ui.Fill, Fg: ui.Ink, Attrs: cell.Bold, Line: cell.SingleUnderline})
	accChevron = ui.DefineSlot("accordion.chevron", ui.Spec{Bg: ui.Fill, Fg: ui.Muted})
	accBody    = ui.DefineSlot("accordion.body", ui.Spec{Bg: ui.Fill, Fg: ui.Muted})
	accRule    = ui.DefineSlot("accordion.rule", ui.Spec{Bg: ui.Fill, Fg: ui.Border})
)

// AccordionItem is one section: a title row and a body that wraps.
type AccordionItem struct {
	Title, Body string
}

// Accordion is a list of sections that open and close in place. An open
// body grows from its title over a short tween, and the sections under it
// move down with it. With Multiple false, opening one section closes the
// others. Up and down move between titles, enter or space opens and
// closes, and a click on a title does the same.
type Accordion struct {
	ID       hit.ID
	Items    []AccordionItem
	Multiple bool
	Cursor   int
	Focused  bool
	Name     string

	open  []motion.Presence
	heads []cell.Rect
	wraps []accWrap
	lvl   motion.Level
	now   time.Time
}

type accWrap struct {
	body  string
	w     int
	lines []string
}

func (a *Accordion) grow() {
	for len(a.open) < len(a.Items) {
		a.open = append(a.open, motion.Presence{Ease: motion.InOutCubic, ExitEase: motion.InOutCubic})
	}
}

// IsOpen reports whether section i is open, or opening.
func (a *Accordion) IsOpen(i int) bool {
	a.grow()
	return i >= 0 && i < len(a.open) && a.open[i].Shown(a.now)
}

// Toggle opens section i, or closes it when it is open.
func (a *Accordion) Toggle(i int, now time.Time) {
	a.grow()
	if i < 0 || i >= len(a.Items) {
		return
	}
	d := a.lvl.Dur(motion.Base)
	if a.open[i].Shown(now) {
		a.open[i].Dur = d
		a.open[i].Hide(now)
		return
	}
	if !a.Multiple {
		for k := range a.open {
			if k != i && a.open[k].Shown(now) {
				a.open[k].Dur = d
				a.open[k].Hide(now)
			}
		}
	}
	a.open[i].Dur = d
	a.open[i].Show(now)
}

func (a *Accordion) lines(i, w int) []string {
	body := a.Items[i].Body
	if body == "" {
		return nil
	}
	tw := max(w, 1)
	for len(a.wraps) < len(a.Items) {
		a.wraps = append(a.wraps, accWrap{})
	}
	c := &a.wraps[i]
	if c.w == tw && c.body == body {
		return c.lines
	}
	c.body = body
	c.w = tw
	c.lines = cellstr.Wrap(body, tw, cellstr.WrapOptions{})
	return c.lines
}

func (a *Accordion) rows(i, w int, now time.Time) int {
	v := a.open[i].Value(now)
	if v == 0 {
		return 0
	}
	n := len(a.lines(i, w)) + 1
	return int(math.Round(float64(n) * v))
}

// Height is the rows the accordion uses at width w at now: a title row and
// a rule for each section, and the open part of each body.
func (a *Accordion) Height(w int, now time.Time) int {
	a.grow()
	h := 0
	for i := range a.Items {
		h += 2 + a.rows(i, w, now)
	}
	return h
}

// Update moves between titles and opens and closes sections. It reports
// Change, with the section in Index, when one opens or closes.
func (a *Accordion) Update(ev ui.Event) ui.Action {
	n := len(a.Items)
	if n == 0 {
		return ui.Action{}
	}
	if ev.Kind == ui.MouseEvent {
		m := ev.Mouse
		if m.Action != ui.Press || m.Button != ui.Left {
			return ui.Action{}
		}
		for i, h := range a.heads {
			if inside(h, m.X, m.Y) {
				a.Cursor = i
				a.Toggle(i, a.now)
				return ui.Action{Kind: ui.Change, Index: i}
			}
		}
		return ui.Action{}
	}
	switch {
	case ev.Is("up", "k"):
		a.Cursor = max(a.Cursor-1, 0)
	case ev.Is("down", "j"):
		a.Cursor = min(a.Cursor+1, n-1)
	case ev.Is("home"):
		a.Cursor = 0
	case ev.Is("end"):
		a.Cursor = n - 1
	case ev.Is("enter", "space"):
		a.Toggle(a.Cursor, a.now)
		return ui.Action{Kind: ui.Change, Index: a.Cursor}
	default:
		return ui.Action{}
	}
	return ui.Action{Kind: ui.Handled}
}

// Draw draws the sections from the top of r.
func (a *Accordion) Draw(f *ui.Frame, r cell.Rect) {
	a.grow()
	a.lvl, a.now = f.Motion, f.Now
	a.heads = a.heads[:0]
	if r.W < 6 {
		return
	}
	shut, opened := '\uf078', '\uf077'
	if f.Glyph == &ui.ASCIIGlyphs {
		shut, opened = 'v', '^'
	}
	y, end := r.Y, r.Y+r.H
	for i, it := range a.Items {
		if y >= end {
			break
		}
		if t, ok := a.open[i].Next(f.Now); ok {
			f.Wake(t)
		}
		head := cell.Rect{X: r.X, Y: y, W: r.W, H: 1}
		a.heads = append(a.heads, head)
		id := a.ID.Sub(i)
		if a.ID != 0 {
			f.Region(hit.Region{Rect: head, ID: id, Kind: hit.Button, Cursor: hit.CursorPointer, Index: i})
		}
		ts := accTitle
		if a.ID != 0 && f.Hovered(id) {
			ts = accHover
		}
		n := f.TextCut(r.X, y, it.Title, f.Style(ts, 0), r.W-3)
		if a.Focused && i == a.Cursor {
			focusRing(f, cell.Rect{X: r.X, Y: y, W: n, H: 1})
		}
		ch := shut
		if a.open[i].Shown(f.Now) {
			ch = opened
		}
		f.Set(r.X+r.W-1, y, ch, f.Style(accChevron, 0))
		y++
		rows := a.rows(i, r.W, f.Now)
		if rows > 0 {
			bs := f.Style(accBody, 0)
			for k, l := range a.lines(i, r.W) {
				if k >= rows || y+k >= end {
					break
				}
				f.TextCut(r.X, y+k, l, bs, r.W)
			}
			y += rows
		}
		if y < end {
			rs := f.Style(accRule, 0)
			for x := r.X; x < r.X+r.W; x++ {
				f.Set(x, y, f.Glyph.Rule, rs)
			}
		}
		y++
	}
	if f.Reporting() {
		a.report(f, r)
	}
}

func (a *Accordion) report(f *ui.Frame, r cell.Rect) {
	nd := ui.Node{ID: a.ID, Name: a.Name, Kind: "accordion", Label: a.Name, Rect: r, Acts: ui.CanSelect,
		Total: len(a.Items), Cursor: a.Cursor, Prev: "up", Next: "down"}
	if a.Focused {
		nd.Flags |= ui.NodeFocused
	}
	items := make([]ui.Item, min(len(a.Items), maxItems, len(a.heads)))
	for i := range items {
		items[i] = ui.Item{Label: a.Items[i].Title, Rect: a.heads[i]}
	}
	nd.Items = items
	f.Report(&nd)
}
