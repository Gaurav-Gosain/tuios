package kit

import (
	"tuios.dev/cell"
	"tuios.dev/cellstr"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/layout/anchor"
	"tuios.dev/ui/token"
)

var (
	menuIcon     = ui.DefineSlot("menu.icon", ui.Spec{Bg: ui.Fill, Fg: ui.Muted})
	menuLabel    = ui.DefineSlot("menu.label", ui.Spec{Bg: ui.Fill, Fg: ui.Ink})
	menuKey      = ui.DefineSlot("menu.key", ui.Spec{Bg: ui.Fill, Fg: ui.Faint})
	menuDanger   = ui.DefineSlot("menu.label.danger", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Danger})
	menuDisabled = ui.DefineSlot("menu.label.disabled", ui.Spec{Bg: ui.Fill, Fg: ui.Faint})
	menuCheck    = ui.DefineSlot("menu.check", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Accent})
	menuSep      = ui.DefineSlot("menu.separator", ui.Spec{Bg: ui.Fill, Fg: ui.Border})
)

// MenuItem is one row of a menu.
type MenuItem struct {
	// Icon is a Nerd Font glyph drawn muted before the label, or 0.
	Icon rune
	// Label says what the row does, such as "Copy the branch".
	Label string
	// Key is the shortcut, drawn faint at the right edge.
	Key string
	// Value is carried in the Activate action's Text. Empty means Label.
	Value string
	// Danger draws the row in the danger colour.
	Danger bool
	// Disabled rows draw faint and cannot be chosen.
	Disabled bool
	// Separator makes the row a hairline. Other fields are ignored.
	Separator bool
	// Checked draws a check mark in the icon column, for the chosen option
	// of a select.
	Checked bool
	// Sub is a submenu that opens to the side.
	Sub *Menu
}

// Menu is a list of actions anchored to a rect: a context menu, a dropdown
// or a submenu. Up and down move the cursor over rows that can be chosen,
// right opens a submenu, left closes it, enter chooses, esc dismisses. The
// pointer moves the cursor and a click chooses.
type Menu struct {
	Overlay
	// ID is the hit id of the menu. Its rows take the ids after it.
	ID hit.ID
	// Items are the rows.
	Items []MenuItem
	// Anchor is the rect the menu opens from: the clicked cell, a button.
	Anchor cell.Rect
	// Prefer is the placement order. Nil means anchor.Menu.
	Prefer []anchor.Place
	// MinWidth is the narrowest the menu draws, such as a select's width.
	MinWidth int
	// Cursor is the row under the cursor, or -1.
	Cursor int

	// Gap is the space between the anchor and the menu.
	Gap int

	sub   int
	rect  cell.Rect
	place anchor.Place
	fd    fader
}

// Rect is where the menu drew last, lips not included.
func (m *Menu) Rect() cell.Rect { return m.rect }

// SubOpen returns the open submenu, or nil.
func (m *Menu) SubOpen() *Menu {
	if m.sub > 0 && m.sub-1 < len(m.Items) {
		if s := m.Items[m.sub-1].Sub; s != nil && s.IsOpen() {
			return s
		}
	}
	return nil
}

func (m *Menu) usable(i int) bool {
	it := m.Items[i]
	return !it.Separator && !it.Disabled
}

// Move moves the cursor by d rows that can be chosen, and wraps.
func (m *Menu) Move(d int) {
	n := len(m.Items)
	if n == 0 {
		return
	}
	i := m.Cursor
	if i < 0 && d < 0 {
		i = 0
	}
	for range n {
		i = ((i+d)%n + n) % n
		if m.usable(i) {
			m.Cursor = i
			return
		}
	}
}

func (m *Menu) openSub(i int, cursor bool) bool {
	if i < 0 || i >= len(m.Items) || m.Items[i].Sub == nil || m.Items[i].Disabled {
		return false
	}
	if s := m.SubOpen(); s != nil && m.sub-1 != i {
		s.Close(m.now())
	}
	s := m.Items[i].Sub
	m.sub = i + 1
	if !s.IsOpen() {
		s.Cursor = -1
		s.Open(m.now())
	}
	if cursor && s.Cursor < 0 {
		s.Move(1)
	}
	return true
}

func (m *Menu) closeSub() {
	if s := m.SubOpen(); s != nil {
		s.closeSub()
		s.Close(m.now())
	}
}

func (m *Menu) choose(i int) ui.Action {
	it := m.Items[i]
	if it.Sub != nil {
		m.openSub(i, true)
		return ui.Action{Kind: ui.Handled}
	}
	v := it.Value
	if v == "" {
		v = it.Label
	}
	return ui.Action{Kind: ui.Activate, Index: i, Text: v}
}

// Update handles one event. Activate carries the row index in the menu that
// owns the row and the row's Value. Dismiss asks the caller to close.
func (m *Menu) Update(ev ui.Event) ui.Action {
	if !m.IsOpen() {
		return ui.Action{}
	}
	if s := m.SubOpen(); s != nil {
		if ev.Kind == ui.KeyEvent {
			switch ev.Key {
			case "left", "esc":
				m.closeSub()
				return ui.Action{Kind: ui.Handled}
			}
			return s.Update(ev)
		}
		if ev.Kind == ui.MouseEvent && inside(s.rect, ev.Mouse.X, ev.Mouse.Y) {
			return s.Update(ev)
		}
	}
	switch ev.Kind {
	case ui.KeyEvent:
		switch ev.Key {
		case "up", "ctrl+p", "shift+tab":
			m.Move(-1)
		case "down", "ctrl+n", "tab":
			m.Move(1)
		case "home":
			m.Cursor = -1
			m.Move(1)
		case "end":
			m.Cursor = 0
			m.Move(-1)
		case "right":
			m.openSub(m.Cursor, true)
		case "enter", "space":
			if m.Cursor >= 0 && m.Cursor < len(m.Items) && m.usable(m.Cursor) {
				return m.choose(m.Cursor)
			}
		case "esc", "left":
			return ui.Action{Kind: ui.Dismiss}
		default:
			for i, it := range m.Items {
				if it.Key != "" && it.Key == ev.Key && m.usable(i) {
					m.Cursor = i
					return m.choose(i)
				}
			}
		}
		return ui.Action{Kind: ui.Handled}
	case ui.MouseEvent:
		ms := ev.Mouse
		i, in := m.rowAt(ms.X, ms.Y)
		switch ms.Action {
		case ui.Motion:
			if in && i >= 0 && m.usable(i) {
				m.Cursor = i
				if m.Items[i].Sub != nil {
					m.openSub(i, false)
				} else {
					m.closeSub()
				}
			}
			return ui.Action{Kind: ui.Handled}
		case ui.Press:
			if !in {
				return ui.Action{Kind: ui.Dismiss}
			}
			return ui.Action{Kind: ui.Handled}
		case ui.Release:
			if in && i >= 0 && m.usable(i) {
				m.Cursor = i
				return m.choose(i)
			}
			return ui.Action{Kind: ui.Handled}
		}
		return ui.Action{Kind: ui.Handled}
	}
	return ui.Action{}
}

func (m *Menu) rowAt(x, y int) (int, bool) {
	if !inside(m.rect, x, y) {
		return -1, false
	}
	return y - m.rect.Y, true
}

// Size returns the width and height the menu needs, lips and shadow not
// included.
func (m *Menu) Size() (w, h int) {
	label, key := 0, 0
	for _, it := range m.Items {
		label = max(label, cellstr.Width(it.Label))
		k := cellstr.Width(it.Key)
		if it.Sub != nil {
			k = 1
		}
		key = max(key, k)
	}
	w = label + 7
	if key > 0 {
		w += key + 1
	}
	w = max(w, m.MinWidth)
	return w, len(m.Items)
}

// Draw places the menu by its anchor inside bounds and draws it, then its
// open submenu. Draw it after the screen under it, so the placement can
// avoid what is drawn there.
func (m *Menu) Draw(f *ui.Frame, bounds cell.Rect) {
	if !m.Visible(f.Now) {
		return
	}
	mo := m.frame(f)
	w, h := m.Size()
	prefer := m.Prefer
	if prefer == nil {
		prefer = anchor.Menu
	}
	r, pl := anchor.Fit(anchor.Spec{Anchor: m.Anchor, W: w + 1, H: h + 2, Bounds: bounds, Prefer: prefer, Gap: m.Gap}, anchor.Cells{Buf: f.Buf})
	r = cell.Rect{X: r.X, Y: r.Y + 1, W: w, H: h}
	if pl.Side == anchor.Above {
		r.Y -= rise(mo)
	} else {
		r.Y += rise(mo)
	}
	m.rect, m.place = r, pl
	fd := &m.fd
	faded := fd.begin(f, cell.Rect{X: r.X, Y: r.Y - 1, W: r.W + 1, H: r.H + 2}, mo.Alpha)
	f.Region(hit.Region{Rect: r, ID: m.ID, Kind: hit.Area})
	prev := surface(f, r)
	for i, it := range m.Items {
		y := r.Y + i
		if it.Separator {
			if g, ok := lookRule(f); ok {
				st := f.Style(menuSep, 0)
				for x := r.X + 1; x < r.X+r.W-1; x++ {
					f.Set(x, y, g, st)
				}
			}
			continue
		}
		var st token.State
		switch {
		case it.Disabled:
			st = token.Disabled
		case i == m.Cursor:
			st = cursorState(f)
		}
		itemRow(f, r.X, y, r.W, st)
		label := menuLabel
		switch {
		case it.Disabled:
			label = menuDisabled
		case it.Danger:
			label = menuDanger
		}
		x := r.X + 2
		if it.Checked {
			f.Set(x, y, '✓', f.Style(menuCheck, st))
		} else if it.Icon != 0 {
			ic := menuIcon
			if it.Danger || it.Disabled {
				ic = label
			}
			f.Set(x, y, it.Icon, f.Style(ic, st))
		}
		x += 2
		end := r.X + r.W - 2
		if it.Sub != nil {
			f.Set(end-1, y, f.Glyph.Closed, f.Style(menuKey, st))
		} else if it.Key != "" {
			f.TextR(end, y, it.Key, f.Style(menuKey, st))
		}
		f.TextCut(x, y, it.Label, f.Style(label, st), max(end-x-1, 0))
		f.Region(hit.Region{Rect: cell.Rect{X: r.X, Y: y, W: r.W, H: 1}, ID: m.ID.Sub(i), Kind: hit.Row, Cursor: hit.CursorPointer, Index: i})
	}
	f.Restore(prev)
	if faded {
		fd.end(f, mo.Alpha)
	}
	if s := m.SubOpen(); s != nil || (m.sub > 0 && m.sub-1 < len(m.Items) && m.Items[m.sub-1].Sub != nil && m.Items[m.sub-1].Sub.Visible(f.Now)) {
		s = m.Items[m.sub-1].Sub
		s.Anchor = cell.Rect{X: r.X - 1, Y: r.Y + m.sub - 2, W: r.W + 2, H: 1}
		if s.Prefer == nil {
			s.Prefer = anchor.Submenu
		}
		s.Draw(f, bounds)
	}
}
