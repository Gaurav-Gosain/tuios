package kit

import (
	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/motion"
	"tuios.dev/ui/token"
)

var (
	toggleWell   = ui.DefineSlot("toggle.well", ui.Spec{Bg: ui.Down, Fg: ui.Muted})
	toggleHover  = ui.DefineSlot("toggle.hover", ui.Spec{Bg: ui.Down, Fg: ui.Ink})
	toggleOn     = ui.DefineSlot("toggle.on", ui.Spec{Bg: ui.Up, Fg: ui.Ink, Attrs: cell.Bold})
	toggleCap    = ui.DefineSlot("toggle.on.cap", ui.Spec{Bg: ui.Down, Fg: ui.Up})
	toggleChosen = ui.DefineSlot("toggle.chosen", ui.Spec{Bg: ui.Tint, Fg: ui.Ink, Tone: ui.Accent})
	toggleOff    = ui.DefineSlot("toggle.disabled", ui.Spec{Bg: ui.Down, Fg: ui.Faint})
	toggleFlat   = ui.DefineSlot("toggle.on.flat", ui.Spec{Bg: ui.Default, Fg: ui.Default, Attrs: cell.Reverse | cell.Bold})
	toggleBlock  = ui.DefineSlot("toggle.block", ui.Spec{Bg: ui.Step, Fg: ui.Ink, Attrs: cell.Bold})
	toggleBare   = ui.DefineSlot("toggle.line.well", ui.Spec{Bg: ui.Fill, Fg: ui.Muted})
	toggleBareH  = ui.DefineSlot("toggle.line.hover", ui.Spec{Bg: ui.Fill, Fg: ui.Ink})
	toggleBareX  = ui.DefineSlot("toggle.line.disabled", ui.Spec{Bg: ui.Fill, Fg: ui.Faint})
	toggleLineOn = ui.DefineSlot("toggle.line.on", ui.Spec{Bg: ui.Fill, Fg: ui.Ink, Attrs: cell.Bold})
	toggleLine   = ui.DefineSlot("toggle.line", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Accent})
)

type toggleMode uint8

const (
	togglePill toggleMode = iota
	toggleFill
	toggleBar
)

func toggleModeOf(f *ui.Frame) toggleMode {
	if f.Flat() {
		return togglePill
	}
	switch f.Look.Select {
	case token.SelectFill:
		return toggleFill
	case token.SelectBar:
		return toggleBar
	}
	return togglePill
}

// ToggleItem is one segment of a ToggleGroup.
type ToggleItem struct {
	Label string
	// Icon is drawn before the label. Zero draws none.
	Icon     rune
	Disabled bool
}

// ToggleGroup is a segmented control: a row of segments in one sunken
// well. In the default mode one segment is on, and a raised block slides
// to it under full motion. With Multiple, each segment turns on and off
// by itself. Left and right move; in Multiple mode space or enter flips
// the segment under the cursor. A click picks or flips a segment.
type ToggleGroup struct {
	// ID is the hit id of the group. Segments take ids under it.
	ID    hit.ID
	Items []ToggleItem
	// Value is the segment that is on, in the default mode.
	Value int
	// Multiple lets each segment be on or off. On holds the states.
	Multiple bool
	On       []bool
	// Focused draws the focus mark. Disabled draws the group faint and
	// ignores input.
	Focused, Disabled bool
	// Name is the ref an agent reads the group by.
	Name string

	cursor   int
	pos, wid motion.Spring
	live     bool
	xs, ws   []int
	rect     cell.Rect
	bar      [2]int
}

// Width is the width Draw needs for the items.
func (t *ToggleGroup) Width() int {
	w := 2
	for _, it := range t.Items {
		w += toggleItemWidth(it)
	}
	return w
}

func toggleItemWidth(it ToggleItem) int {
	w := ui.Width(it.Label) + 2
	if it.Icon != 0 {
		w += 2
	}
	return w
}

func (t *ToggleGroup) usable(i int) bool {
	return i >= 0 && i < len(t.Items) && !t.Items[i].Disabled
}

func (t *ToggleGroup) move(d int) ui.Action {
	n := len(t.Items)
	from := t.Value
	if t.Multiple {
		from = t.cursor
	}
	for k := 1; k < n; k++ {
		i := from + d*k
		if i < 0 || i >= n {
			break
		}
		if t.usable(i) {
			if t.Multiple {
				t.cursor = i
				return ui.Action{Kind: ui.Handled}
			}
			return t.pick(i)
		}
	}
	return ui.Action{Kind: ui.Handled}
}

func (t *ToggleGroup) pick(i int) ui.Action {
	if t.Multiple {
		if len(t.On) < len(t.Items) {
			t.On = append(t.On, make([]bool, len(t.Items)-len(t.On))...)
		}
		t.cursor = i
		t.On[i] = !t.On[i]
		return ui.Action{Kind: ui.Change, Index: i, Text: t.Items[i].Label}
	}
	if i == t.Value {
		return ui.Action{Kind: ui.Handled}
	}
	t.Value = i
	return ui.Action{Kind: ui.Change, Index: i, Text: t.Items[i].Label}
}

// IsOn reports whether segment i is on.
func (t *ToggleGroup) IsOn(i int) bool {
	if t.Multiple {
		return i < len(t.On) && t.On[i]
	}
	return i == t.Value
}

// Update handles one event. Change carries the segment that changed.
func (t *ToggleGroup) Update(ev ui.Event) ui.Action {
	if t.Disabled || len(t.Items) == 0 {
		return ui.Action{}
	}
	switch ev.Kind {
	case ui.KeyEvent:
		switch ev.Key {
		case "left", "h":
			return t.move(-1)
		case "right", "l":
			return t.move(1)
		case "home":
			return t.move(-len(t.Items))
		case "end":
			return t.move(len(t.Items))
		case "space", "enter":
			if t.Multiple && t.usable(t.cursor) {
				return t.pick(t.cursor)
			}
			return ui.Action{Kind: ui.Handled}
		}
	case ui.MouseEvent:
		m := ev.Mouse
		if m.Action != ui.Press || m.Button != ui.Left || !inside(t.rect, m.X, m.Y) {
			return ui.Action{}
		}
		for i := range t.xs {
			if m.X >= t.xs[i] && m.X < t.xs[i]+t.ws[i] && t.usable(i) {
				return t.pick(i)
			}
		}
		return ui.Action{Kind: ui.Handled}
	}
	return ui.Action{}
}

// Draw draws the group on the first row of r, from its left.
func (t *ToggleGroup) Draw(f *ui.Frame, r cell.Rect) {
	r.H = 1
	n := len(t.Items)
	if cap(t.xs) < n {
		t.xs, t.ws = make([]int, n), make([]int, n)
	}
	t.xs, t.ws = t.xs[:n], t.ws[:n]
	w := min(t.Width(), r.W)
	t.rect = cell.Rect{X: r.X, Y: r.Y, W: w, H: 1}
	flat := f.Flat()
	mode := toggleModeOf(f)
	well, hover, off, on := toggleWell, toggleHover, toggleOff, toggleOn
	switch mode {
	case toggleFill:
		on = toggleBlock
	case toggleBar:
		well, hover, off, on = toggleBare, toggleBareH, toggleBareX, toggleLineOn
	}
	f.Region(hit.Region{Rect: t.rect, ID: t.ID, Kind: hit.Area, Focusable: !t.Disabled})
	f.Fill(t.rect, f.Style(well, 0))
	if !flat && mode == togglePill {
		f.Lips(t.rect, f.Well(f.G))
	}
	x := r.X + 1
	if mode == toggleBar {
		x = r.X - 1
	}
	for i, it := range t.Items {
		t.xs[i], t.ws[i] = x, toggleItemWidth(it)
		x += t.ws[i]
	}
	if !t.Multiple {
		t.slide(f, flat, mode)
	}
	for i, it := range t.Items {
		id := t.ID.Sub(i)
		seg := cell.Rect{X: t.xs[i], Y: r.Y, W: t.ws[i], H: 1}.Intersect(t.rect)
		if seg.Empty() {
			continue
		}
		f.Region(hit.Region{Rect: seg, ID: id, Kind: hit.Button, Cursor: hit.CursorPointer, Index: i})
		s := well
		switch {
		case t.Disabled || it.Disabled:
			s = off
		case t.IsOn(i) && t.Multiple && mode != toggleBar:
			s = toggleChosen
		case t.IsOn(i):
			s = on
		case f.Hovered(id):
			s = hover
		}
		st := f.Style(s, 0)
		if flat && t.IsOn(i) {
			st = f.Style(toggleFlat, 0)
		}
		if t.Multiple && t.IsOn(i) || flat && t.IsOn(i) {
			f.Fill(seg, st)
		}
		lx := t.xs[i] + 1
		if it.Icon != 0 {
			f.Set(lx, r.Y, it.Icon, st)
			lx += 2
		}
		lw := f.TextCut(lx, r.Y, it.Label, st, seg.X+seg.W-lx-1)
		if mode == toggleBar && t.Multiple && t.IsOn(i) {
			underline(f, t.xs[i]+1, seg.X+seg.W-1, r.Y, f.Buf.Tab.StyleOf(f.Style(toggleLine, 0)).Fg)
		}
		ring := i == t.Value
		if t.Multiple {
			ring = i == t.cursor
		}
		if t.Focused && ring && !t.Disabled {
			focusRing(f, cell.Rect{X: lx, Y: r.Y, W: lw, H: 1})
		}
	}
	if mode == toggleBar && !t.Multiple {
		underline(f, t.bar[0], t.bar[1], r.Y, f.Buf.Tab.StyleOf(f.Style(toggleLine, 0)).Fg)
	}
	if f.Reporting() {
		t.report(f)
	}
}

func (t *ToggleGroup) slide(f *ui.Frame, flat bool, mode toggleMode) {
	if len(t.Items) == 0 {
		return
	}
	v := min(max(t.Value, 0), len(t.Items)-1)
	tx, tw := float64(t.xs[v]), float64(t.ws[v])
	if !t.live || f.Motion != motion.Full {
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
	if flat {
		return
	}
	px, pw := int(t.pos.Pos+0.5), int(t.wid.Pos+0.5)
	l, r := max(px, t.rect.X), min(px+pw, t.rect.X+t.rect.W)
	if r-l < 2 {
		return
	}
	switch mode {
	case toggleFill:
		f.Fill(cell.Rect{X: l, Y: t.rect.Y, W: r - l, H: 1}, f.Style(toggleBlock, 0))
		return
	case toggleBar:
		t.bar = [2]int{max(px+1, t.rect.X), r - 1}
		return
	}
	f.Fill(cell.Rect{X: l, Y: t.rect.Y, W: r - l, H: 1}, f.Style(toggleOn, 0))
	cp := f.Style(toggleCap, 0)
	f.Set(l, t.rect.Y, f.Glyph.CapL, cp)
	f.Set(r-1, t.rect.Y, f.Glyph.CapR, cp)
}

func (t *ToggleGroup) report(f *ui.Frame) {
	nd := ui.Node{ID: t.ID, Name: t.Name, Kind: "toggle group", Label: t.Name, Rect: t.rect, Acts: ui.CanSelect,
		Total: len(t.Items), Cursor: t.Value, Prev: "left", Next: "right"}
	if t.Multiple {
		nd.Acts, nd.Cursor, nd.Commit = ui.CanToggle, t.cursor, "space"
	}
	if t.Focused {
		nd.Flags |= ui.NodeFocused
	}
	if t.Disabled {
		nd.Flags |= ui.NodeDisabled
		nd.Acts = 0
	}
	items := make([]ui.Item, min(len(t.Items), maxItems))
	for i := range items {
		items[i] = ui.Item{Label: t.Items[i].Label, Rect: cell.Rect{X: t.xs[i], Y: t.rect.Y, W: t.ws[i], H: 1}, Disabled: t.Items[i].Disabled}
	}
	nd.Items = items
	if !t.Multiple && t.Value >= 0 && t.Value < len(t.Items) {
		nd.Value = t.Items[t.Value].Label
	}
	f.Report(&nd)
}
