package kit

import (
	"strings"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/layout/anchor"
	"tuios.dev/ui/token"
)

var comboChevron = ui.DefineSlot("combobox.chevron", ui.Spec{Bg: ui.Fill, Fg: ui.Muted})

var belowOnly = []anchor.Place{{Side: anchor.Below, Align: anchor.Start}}

// Combobox is a text field that filters a list of options as the user
// types. The matches open in a menu under the field. Up and down move in
// the menu, enter picks, and esc closes it and puts back the chosen text.
// A click on the field opens every option.
//
// Draw draws the field. DrawMenu draws the open menu: call it after the
// rest of the screen, so nothing draws over it.
type Combobox struct {
	// ID is the hit id of the field. The menu takes ids under it.
	ID      hit.ID
	Options []string
	// Value is the index of the chosen option, or -1 for none.
	Value       int
	Placeholder string
	// Empty shows in the menu when no option matches. The default is
	// "No match."
	Empty    string
	Focused  bool
	Disabled bool
	Name     string

	in    Input
	menu  Menu
	items []MenuItem
	match []int
	rect  cell.Rect
	typed bool
}

// IsOpen reports whether the menu is open.
func (c *Combobox) IsOpen() bool { return c.menu.IsOpen() }

func (c *Combobox) chosen() string {
	if c.Value >= 0 && c.Value < len(c.Options) {
		return c.Options[c.Value]
	}
	return ""
}

func (c *Combobox) filter(q string) {
	q = strings.ToLower(strings.TrimSpace(q))
	c.match = c.match[:0]
	var later []int
	for i, o := range c.Options {
		lo := strings.ToLower(o)
		switch {
		case q == "" || strings.HasPrefix(lo, q):
			c.match = append(c.match, i)
		case strings.Contains(lo, q):
			later = append(later, i)
		}
	}
	c.match = append(c.match, later...)
	c.items = c.items[:0]
	for _, i := range c.match {
		c.items = append(c.items, MenuItem{Label: c.Options[i], Checked: i == c.Value})
	}
	if len(c.match) == 0 {
		e := c.Empty
		if e == "" {
			e = "No match."
		}
		c.items = append(c.items, MenuItem{Label: e, Disabled: true})
	}
	c.menu.Items = c.items
	c.menu.ID = c.ID.Sub(0)
	c.menu.Cursor = -1
	for k, i := range c.match {
		if i == c.Value && q == "" {
			c.menu.Cursor = k
		}
	}
	if c.menu.Cursor < 0 && len(c.match) > 0 {
		c.menu.Cursor = 0
	}
}

func (c *Combobox) open(q string) {
	c.filter(q)
	if !c.menu.IsOpen() {
		c.menu.Open(c.menu.now())
	}
}

// Close closes the menu and puts back the text of the chosen option.
func (c *Combobox) Close() {
	c.menu.Close(c.menu.now())
	c.in.SetValue(c.chosen())
	c.typed = false
}

// Update handles one event. Change carries the new Value and its text.
func (c *Combobox) Update(ev ui.Event) ui.Action {
	if c.Disabled {
		return ui.Action{}
	}
	if ev.Kind == ui.MouseEvent {
		m := ev.Mouse
		if c.menu.IsOpen() {
			if a := c.menu.Update(ev); a.Used() {
				return c.picked(a)
			}
		}
		if m.Action == ui.Press && m.Button == ui.Left && inside(c.rect, m.X, m.Y) {
			if !c.menu.IsOpen() {
				c.open("")
			}
			c.in.Update(ev)
			return ui.Action{Kind: ui.Handled}
		}
		if m.Action == ui.Press && c.menu.IsOpen() {
			c.Close()
		}
		return ui.Action{}
	}
	if ev.Kind != ui.KeyEvent && ev.Kind != ui.PasteEvent {
		return ui.Action{}
	}
	if c.menu.IsOpen() && ev.Is("up", "down", "pgup", "pgdown", "enter", "esc") {
		return c.picked(c.menu.Update(ev))
	}
	if !c.menu.IsOpen() && ev.Is("down", "enter") {
		c.open("")
		return ui.Action{Kind: ui.Handled}
	}
	a := c.in.Update(ev)
	if a.Kind == ui.Change {
		c.typed = true
		c.open(c.in.Value())
		return ui.Action{Kind: ui.Handled}
	}
	return a
}

func (c *Combobox) picked(a ui.Action) ui.Action {
	switch a.Kind {
	case ui.Activate:
		if a.Index < 0 || a.Index >= len(c.match) {
			return ui.Action{Kind: ui.Handled}
		}
		c.Value = c.match[a.Index]
		c.Close()
		return ui.Action{Kind: ui.Change, Index: c.Value, Text: c.Options[c.Value]}
	case ui.Dismiss:
		c.Close()
		return ui.Action{Kind: ui.Handled}
	}
	return a
}

// Draw draws the field in r.
func (c *Combobox) Draw(f *ui.Frame, r cell.Rect) {
	r.H = 1
	c.rect = r
	c.menu.last = f.Now
	if !c.typed && c.in.Value() != c.chosen() {
		c.in.SetValue(c.chosen())
	}
	c.in.ID = c.ID
	c.in.Placeholder = c.Placeholder
	c.in.Disabled = c.Disabled
	c.in.Name = c.Name
	var st token.State
	if c.Focused {
		st = token.Focused
	}
	c.in.Draw(f, cell.Rect{X: r.X, Y: r.Y, W: r.W - 2, H: 1}, st)
	prev := f.On(f.Well(f.G), 0)
	f.FillSlot(cell.Rect{X: r.X + r.W - 2, Y: r.Y, W: 2, H: 1}, slotInput, 0)
	f.Set(r.X+r.W-2, r.Y, f.Glyph.Expand, f.Style(comboChevron, 0))
	f.Restore(prev)
	if !f.Flat() && !framedField(f) {
		f.LipsIn(cell.Rect{X: r.X + r.W - 2, Y: r.Y, W: 2, H: 1}, f.Well(f.G), 0)
		return
	}
	s := slotInputFrame
	if c.Focused {
		s = slotInputRing
	}
	fs := f.Style(s, 0)
	gl := f.Glyph.Frame
	x1 := r.X + r.W
	for x := r.X + r.W - 2; x < x1; x++ {
		f.Set(x, r.Y-1, gl[4], fs)
		f.Set(x, r.Y+1, gl[4], fs)
	}
	f.Set(x1, r.Y-1, gl[1], fs)
	f.Set(x1, r.Y+1, gl[3], fs)
	f.Set(x1, r.Y, gl[5], fs)
}

// DrawMenu draws the open menu under the field, inside bounds.
func (c *Combobox) DrawMenu(f *ui.Frame, bounds cell.Rect) {
	c.menu.Anchor = c.rect
	c.menu.Gap = 1
	c.menu.MinWidth = c.rect.W
	c.menu.Prefer = anchor.Menu
	_, h := c.menu.Size()
	if c.rect.Y+c.rect.H+c.menu.Gap+h+2 <= bounds.Y+bounds.H {
		c.menu.Prefer = belowOnly
	}
	c.menu.Draw(f, bounds)
}
