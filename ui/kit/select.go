package kit

import (
	"strings"
	"unicode/utf8"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/layout/anchor"
)

var (
	selectField       = ui.DefineSlot("select.field", ui.Spec{Bg: ui.Down, Fg: ui.Ink})
	selectPlaceholder = ui.DefineSlot("select.placeholder", ui.Spec{Bg: ui.Down, Fg: ui.Faint})
	selectChevron     = ui.DefineSlot("select.chevron", ui.Spec{Bg: ui.Down, Fg: ui.Muted})
	selectFocus       = ui.DefineSlot("select.chevron.focused", ui.Spec{Bg: ui.Down, Fg: ui.Ring})
	selectDisabled    = ui.DefineSlot("select.field.disabled", ui.Spec{Bg: ui.Down, Fg: ui.Faint})
)

// Select is a closed field that shows one option, and opens a menu of all
// of them. Enter, space or down opens it. Typing a letter picks the next
// option that starts with it. A click on the field opens and closes it.
//
// Draw draws the field. DrawMenu draws the open menu: call it after the rest
// of the screen, so nothing draws over it.
type Select struct {
	// ID is the hit id of the field. The menu takes ids under it.
	ID hit.ID
	// Options are the choices.
	Options []string
	// Value is the index of the chosen option, or -1 for none.
	Value int
	// Placeholder shows while Value is -1.
	Placeholder string
	// Focused draws the focus mark.
	Focused bool
	// Disabled draws the field faint and ignores input.
	Disabled bool
	// Name is the ref an agent reads the field by.
	Name string

	menu  Menu
	items []MenuItem
	rect  cell.Rect
}

// IsOpen reports whether the menu is open.
func (s *Select) IsOpen() bool { return s.menu.IsOpen() }

// Open opens the menu, with the cursor on the chosen option.
func (s *Select) Open() {
	if len(s.Options) == 0 {
		return
	}
	if cap(s.items) < len(s.Options) {
		s.items = make([]MenuItem, len(s.Options))
	}
	s.items = s.items[:len(s.Options)]
	for i, o := range s.Options {
		s.items[i] = MenuItem{Label: o, Checked: i == s.Value}
	}
	s.menu.Items = s.items
	s.menu.ID = s.ID.Sub(0)
	s.menu.Cursor = s.Value
	if s.menu.Cursor < 0 {
		s.menu.Move(1)
	}
	s.menu.Open(s.menu.now())
}

// Close closes the menu.
func (s *Select) Close() { s.menu.Close(s.menu.now()) }

// Update handles one event. Change carries the new Value.
func (s *Select) Update(ev ui.Event) ui.Action {
	if s.Disabled {
		return ui.Action{}
	}
	if s.menu.IsOpen() {
		if ev.Kind == ui.MouseEvent && ev.Mouse.Action == ui.Press && inside(s.rect, ev.Mouse.X, ev.Mouse.Y) {
			s.Close()
			return ui.Action{Kind: ui.Handled}
		}
		if ev.Kind == ui.KeyEvent && ev.Printable() && ev.Text != " " {
			if i := s.next(ev.Text, s.menu.Cursor); i >= 0 {
				s.menu.Cursor = i
			}
			return ui.Action{Kind: ui.Handled}
		}
		a := s.menu.Update(ev)
		switch a.Kind {
		case ui.Activate:
			s.Close()
			s.Value = a.Index
			return ui.Action{Kind: ui.Change, Index: a.Index, Text: s.Options[a.Index]}
		case ui.Dismiss:
			s.Close()
			return ui.Action{Kind: ui.Handled}
		}
		return a
	}
	switch ev.Kind {
	case ui.KeyEvent:
		switch ev.Key {
		case "enter", "space", "down":
			s.Open()
			return ui.Action{Kind: ui.Handled}
		}
		if ev.Printable() && ev.Text != " " && utf8.RuneCountInString(ev.Text) == 1 {
			if i := s.next(ev.Text, s.Value); i >= 0 && i != s.Value {
				s.Value = i
				return ui.Action{Kind: ui.Change, Index: i, Text: s.Options[i]}
			}
			return ui.Action{Kind: ui.Handled}
		}
	case ui.MouseEvent:
		m := ev.Mouse
		if m.Action == ui.Press && m.Button == ui.Left && inside(s.rect, m.X, m.Y) {
			s.Open()
			return ui.Action{Kind: ui.Handled}
		}
	}
	return ui.Action{}
}

func (s *Select) next(prefix string, from int) int {
	n := len(s.Options)
	for k := 1; k <= n; k++ {
		i := ((from+k)%n + n) % n
		o := s.Options[i]
		if len(o) >= len(prefix) && strings.EqualFold(o[:len(prefix)], prefix) {
			return i
		}
	}
	return -1
}

// Draw draws the closed field in r: a sunken well with half-block lips.
func (s *Select) Draw(f *ui.Frame, r cell.Rect) {
	r.H = 1
	s.rect = r
	s.menu.last = f.Now
	field := selectField
	if s.Disabled {
		field = selectDisabled
	}
	st := f.Style(field, 0)
	f.Fill(r, st)
	if framedField(f) {
		fieldBox(f, r, false)
	} else {
		f.Lips(r, f.Well(f.G))
	}
	if f.Flat() {
		f.Set(r.X, r.Y, '[', st)
		f.Set(r.X+r.W-1, r.Y, ']', st)
	}
	text, ts := s.Placeholder, f.Style(selectPlaceholder, 0)
	if s.Value >= 0 && s.Value < len(s.Options) {
		text, ts = s.Options[s.Value], st
	}
	if s.Disabled {
		ts = st
	}
	n := f.TextCut(r.X+2, r.Y, text, ts, max(r.W-6, 0))
	ch := selectChevron
	if s.Focused && !s.Disabled {
		ch = selectFocus
		focusRing(f, cell.Rect{X: r.X + 2, Y: r.Y, W: n, H: 1})
	}
	f.Set(r.X+r.W-3, r.Y, f.Glyph.Expand, f.Style(ch, 0))
	f.Region(hit.Region{Rect: r, ID: s.ID, Kind: hit.Button, Cursor: hit.CursorPointer, Focusable: !s.Disabled})
	if f.Reporting() {
		s.report(f, r)
	}
}

// DrawMenu draws the open menu under the field, inside bounds.
func (s *Select) DrawMenu(f *ui.Frame, bounds cell.Rect) {
	s.menu.Anchor = s.rect
	s.menu.Gap = 1
	s.menu.MinWidth = s.rect.W
	s.menu.Prefer = anchor.Menu
	s.menu.Draw(f, bounds)
}
