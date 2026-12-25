package kit

import (
	"tuios.dev/cell"
	"tuios.dev/cellstr"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/motion"
	"tuios.dev/ui/token"
)

var (
	tabsStrip  = ui.DefineSlot("tabs", ui.Spec{Bg: ui.Fill, Fg: ui.Muted})
	tabsHover  = ui.DefineSlot("tabs.hover", ui.Spec{Bg: ui.Fill, Fg: ui.Ink})
	tabsPill   = ui.DefineSlot("tabs.pill", ui.Spec{Bg: ui.Tint, Fg: ui.Ink, Tone: ui.Accent})
	tabsCap    = ui.DefineSlot("tabs.pill.cap", ui.Spec{Bg: ui.Fill, Fg: ui.Tint, Tone: ui.Accent})
	tabsActive = ui.DefineSlot("tabs.pill.label", ui.Spec{Bg: ui.Tint, Fg: ui.Ink, Tone: ui.Accent, Attrs: cell.Bold})
	tabsBadge  = ui.DefineSlot("tabs.badge", ui.Spec{Bg: ui.Fill, Fg: ui.Faint})
	tabsBadgeP = ui.DefineSlot("tabs.pill.badge", ui.Spec{Bg: ui.Tint, Fg: ui.Muted, Tone: ui.Accent})
	tabsTone   = ui.DefineSlot("tabs.badge.tone", ui.Spec{Bg: ui.Fill, Fg: ui.Text})
	tabsArrow  = ui.DefineSlot("tabs.arrow", ui.Spec{Bg: ui.Fill, Fg: ui.Faint})
	tabsArrowH = ui.DefineSlot("tabs.arrow.hover", ui.Spec{Bg: ui.Fill, Fg: ui.Ink})
	tabsRing   = ui.DefineSlot("tabs.focus", ui.Spec{Bg: ui.Fill, Fg: ui.Ring})
	tabsFlat   = ui.DefineSlot("tabs.pill.flat", ui.Spec{Bg: ui.Default, Fg: ui.Default, Attrs: cell.Reverse | cell.Bold})
	tabsBlock  = ui.DefineSlot("tabs.block", ui.Spec{Bg: ui.Step, Fg: ui.Ink})
	tabsBlockA = ui.DefineSlot("tabs.block.label", ui.Spec{Bg: ui.Step, Fg: ui.Ink, Attrs: cell.Bold})
	tabsLine   = ui.DefineSlot("tabs.line.label", ui.Spec{Bg: ui.Fill, Fg: ui.Ink, Attrs: cell.Bold})
	tabsMark   = ui.DefineSlot("tabs.line", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Accent})
)

// Tab is one tab.
type Tab struct {
	Label string
	// Badge is a short count or mark after the label. Empty draws none.
	Badge string
	// Tone colours the badge. Neutral draws it faint.
	Tone ui.Tone
}

// Tabs is a tab strip. The active tab is a tinted pill that slides to a new
// tab under full motion. Tabs that do not fit scroll behind arrows.
type Tabs struct {
	Items []Tab
	// Active is the index of the active tab.
	Active int
	// ID names the strip in the hit map. Set it once.
	ID hit.ID
	// Focused marks the strip as the keyboard target.
	Focused bool
	// Name is the ref an agent reads the strip by.
	Name string

	pos, wid motion.Spring
	live     bool
	first    int
	xs, ws   []int
	strip    cell.Rect
	left     cell.Rect
	right    cell.Rect
}

const tabGap = 1

func (t *Tabs) measure() int {
	n := len(t.Items)
	if cap(t.ws) < n {
		t.ws = make([]int, n)
		t.xs = make([]int, n)
	}
	t.ws, t.xs = t.ws[:n], t.xs[:n]
	total := 0
	for i := range t.Items {
		w := cellstr.Width(t.Items[i].Label) + 2
		if b := t.Items[i].Badge; b != "" {
			w += cellstr.Width(b) + 1
		}
		t.ws[i] = w
		if i > 0 {
			total += tabGap
		}
		total += w
	}
	return total
}

func underline(f *ui.Frame, x0, x1, y int, ink cell.Color) {
	for x := max(x0, 0); x < x1 && x < f.Buf.W; x++ {
		c := f.Buf.At(x, y)
		st := f.Buf.Tab.StyleOf(c.Style)
		st.Underline = cell.SingleUnderline
		st.Ul = ink
		c.Style = f.Buf.Tab.Style(st)
		f.Buf.Set(x, y, c)
	}
}

// Draw draws the strip on the first row of r.
func (t *Tabs) Draw(f *ui.Frame, r cell.Rect) {
	r.H = 1
	if r.Empty() {
		return
	}
	g := glyph(f)
	t.Active = min(max(t.Active, 0), max(len(t.Items)-1, 0))
	total := t.measure()
	strip := r
	over := total > r.W
	if over {
		strip = cell.Rect{X: r.X + 2, Y: r.Y, W: r.W - 4, H: 1}
		t.first = min(t.first, t.Active)
		for t.first < t.Active {
			w := 0
			for i := t.first; i <= t.Active; i++ {
				w += t.ws[i] + tabGap
			}
			if w-tabGap <= strip.W {
				break
			}
			t.first++
		}
	} else {
		t.first = 0
	}
	t.strip = strip
	f.Region(hit.Region{Rect: r, ID: t.ID, Kind: hit.Area, Focusable: true})
	base := f.Style(tabsStrip, 0)
	f.Fill(r, base)

	x := strip.X
	for i := range t.Items {
		if i < t.first || x+t.ws[i] > strip.X+strip.W {
			t.xs[i] = -1
			continue
		}
		t.xs[i] = x
		x += t.ws[i] + tabGap
	}

	tx, tw := float64(-1000), float64(0)
	if len(t.Items) > 0 && t.xs[t.Active] >= 0 {
		tx, tw = float64(t.xs[t.Active]), float64(t.ws[t.Active])
	}
	if !t.live || f.Motion != motion.Full || tx < -999 {
		t.pos, t.wid = motion.NewSpring(motion.Snappy, tx), motion.NewSpring(motion.Snappy, tw)
		t.live = true
	}
	t.pos.Target, t.wid.Target = tx, tw
	t.pos.Update(f.Now)
	t.wid.Update(f.Now)
	if at, ok := t.pos.NextCell(f.Now, 1); ok {
		f.Wake(at)
	}
	if at, ok := t.wid.NextCell(f.Now, 1); ok {
		f.Wake(at)
	}
	px := int(t.pos.Pos + 0.5)
	pw := int(t.wid.Pos + 0.5)
	pl, pr := max(px, strip.X), min(px+pw, strip.X+strip.W)
	flat := f.Flat()
	var fs token.State
	if t.Focused {
		fs = token.Focused
	}
	pill, active := f.Style(tabsPill, fs), f.Style(tabsActive, fs)
	caps := !flat
	switch {
	case flat:
		pill = f.Style(tabsFlat, 0)
		active = pill
	case f.Look.Select == token.SelectFill:
		pill, active, caps = f.Style(tabsBlock, fs), f.Style(tabsBlockA, fs), false
	case f.Look.Select == token.SelectBar:
		pill, active, caps = base, f.Style(tabsLine, fs), false
	}
	if pr-pl >= 2 {
		f.Fill(cell.Rect{X: pl, Y: r.Y, W: pr - pl, H: 1}, pill)
	}

	for i := range t.Items {
		if t.xs[i] < 0 {
			continue
		}
		it := &t.Items[i]
		id := t.ID.Sub(i)
		f.Region(hit.Region{Rect: cell.Rect{X: t.xs[i], Y: r.Y, W: t.ws[i], H: 1}, ID: id, Kind: hit.Button, Cursor: hit.CursorPointer, Index: i})
		lx := t.xs[i] + 1
		off := base
		if i == t.Active || f.Hovered(id) {
			off = f.Style(tabsHover, 0)
		}
		on := pill
		if i == t.Active {
			on = active
		}
		lx = spanW(f, lx, r.Y, it.Label, labelW(t.ws[i], it.Badge), on, off, pl, pr)
		if it.Badge != "" {
			off, on = f.Style(tabsBadge, 0), f.Style(tabsBadgeP, 0)
			if flat {
				on = pill
			}
			if it.Tone != ui.Neutral {
				off = f.Style(tabsTone.Tone(it.Tone), 0)
			}
			span(f, lx+1, r.Y, it.Badge, on, off, pl, pr)
		}
	}
	if pr-pl >= 2 && !flat && f.Look.Select == token.SelectBar {
		underline(f, pl+1, pr-1, r.Y, f.Buf.Tab.StyleOf(f.Style(tabsMark, 0)).Fg)
	}
	if pr-pl >= 2 && caps {
		cp := f.Style(tabsCap, fs)
		if f.Buf.At(pl, r.Y).Rune == ' ' {
			f.Set(pl, r.Y, g.capL, cp)
		}
		if f.Buf.At(pr-1, r.Y).Rune == ' ' {
			f.Set(pr-1, r.Y, g.capR, cp)
		}
	}
	if t.Focused && pr-pl >= 2 && g.plain {
		f.Set(pl, r.Y, '[', f.Style(tabsRing, 0))
		f.Set(pr-1, r.Y, ']', f.Style(tabsRing, 0))
	}

	t.left, t.right = cell.Rect{}, cell.Rect{}
	if over {
		t.left = cell.Rect{X: r.X, Y: r.Y, W: 1, H: 1}
		t.right = cell.Rect{X: r.X + r.W - 1, Y: r.Y, W: 1, H: 1}
		t.arrow(f, t.left, g.arrowL, t.first > 0, -1)
		last := len(t.Items) - 1
		t.arrow(f, t.right, g.arrowR, last >= 0 && t.xs[last] < 0, -3)
	}
	if f.Reporting() {
		t.report(f, r)
	}
}

func labelW(tabW int, badge string) int {
	if badge == "" {
		return tabW - 2
	}
	return tabW - 3 - cellstr.Width(badge)
}

func span(f *ui.Frame, x, y int, s string, on, off uint16, pl, pr int) int {
	return spanW(f, x, y, s, cellstr.Width(s), on, off, pl, pr)
}

func spanW(f *ui.Frame, x, y int, s string, w int, on, off uint16, pl, pr int) int {
	switch {
	case x > pl && x+w < pr:
		return x + f.Text(x, y, s, on, w)
	case x+w <= pl || x >= pr-1:
		return x + f.Text(x, y, s, off, w)
	}
	for g, gw := range cellstr.Graphemes(s) {
		st := off
		if x > pl && x < pr-1 {
			st = on
		}
		x += f.Text(x, y, g, st, gw)
	}
	return x
}

func (t *Tabs) arrow(f *ui.Frame, r cell.Rect, ch rune, more bool, sub int) {
	if !more {
		return
	}
	id := t.ID.Sub(sub)
	f.Region(hit.Region{Rect: r, ID: id, Kind: hit.Button, Cursor: hit.CursorPointer})
	st := f.Style(tabsArrow, 0)
	if f.Hovered(id) {
		st = f.Style(tabsArrowH, 0)
	}
	f.Set(r.X, r.Y, ch, st)
}

// Update handles left and right, 1 to 9, a click on a tab or an arrow, and
// the wheel over the strip. A change of tab returns Change with the index.
func (t *Tabs) Update(ev ui.Event) ui.Action {
	switch ev.Kind {
	case ui.KeyEvent:
		switch ev.Key {
		case "left", "h":
			return t.set(t.Active - 1)
		case "right", "l":
			return t.set(t.Active + 1)
		case "home":
			return t.set(0)
		case "end":
			return t.set(len(t.Items) - 1)
		}
		if len(ev.Key) == 1 && ev.Key[0] >= '1' && ev.Key[0] <= '9' {
			return t.set(int(ev.Key[0] - '1'))
		}
	case ui.MouseEvent:
		m := ev.Mouse
		r := cell.Rect{X: t.left.X, Y: t.strip.Y, W: t.strip.W + 4, H: 1}
		if t.left.Empty() {
			r = t.strip
		}
		if !inside(r, m.X, m.Y) {
			return ui.Action{}
		}
		switch {
		case m.Action == ui.Wheel && (m.Button == ui.WheelUp || m.Button == ui.WheelLeft):
			return t.set(t.Active - 1)
		case m.Action == ui.Wheel && (m.Button == ui.WheelDown || m.Button == ui.WheelRight):
			return t.set(t.Active + 1)
		case m.Action != ui.Press || m.Button != ui.Left:
			return ui.Action{}
		case inside(t.left, m.X, m.Y):
			t.first = max(t.first-1, 0)
			return t.set(min(t.Active, t.lastShown()-1))
		case inside(t.right, m.X, m.Y):
			return t.set(max(t.Active, t.lastShown()+1))
		}
		for i := range t.Items {
			if i < len(t.xs) && t.xs[i] >= 0 && m.X >= t.xs[i] && m.X < t.xs[i]+t.ws[i] {
				return t.set(i)
			}
		}
		return ui.Action{Kind: ui.Handled}
	}
	return ui.Action{}
}

func (t *Tabs) lastShown() int {
	last := t.first
	for i := range t.xs {
		if t.xs[i] >= 0 {
			last = i
		}
	}
	return last
}

func (t *Tabs) set(i int) ui.Action {
	if len(t.Items) == 0 {
		return ui.Action{Kind: ui.Handled}
	}
	i = min(max(i, 0), len(t.Items)-1)
	if i == t.Active {
		return ui.Action{Kind: ui.Handled}
	}
	t.Active = i
	return ui.Action{Kind: ui.Change, Index: i}
}
