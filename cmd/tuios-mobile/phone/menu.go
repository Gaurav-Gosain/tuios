package phone

import (
	"math"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

// menuItem is one choice of a menu. gap draws a line above it. tile puts it in
// a strip with the tiles beside it, under its short name. dim shows an item that
// has nothing to do yet: a tap says why. A stepper has less
// and more, which keep the menu open, and shows value between them. reset
// goes back to the automatic value, and auto is set while that is the value.
type menuItem struct {
	icon, label, short string
	danger, gap, tile  bool
	dim                bool
	checked            bool
	run                func()
	stepper            *stepper
	draw               func()
}

type stepper struct {
	value              string
	auto               bool
	less, more, reset  func()
	lessName, moreName string
	resetName          string
}

// menuSpec is a menu: its title, which a phone always shows and a tablet only
// when titled is set, and its items. choice is set when one of them is the
// current one.
type menuSpec struct {
	title  string
	titled bool
	choice bool
	items  []menuItem
}

const (
	menuRow      = 48
	menuMinWidth = 264
	menuMaxWidth = 344
	menuPad      = 6
	menuTiles    = 3
	menuLeast    = 280
	wideWindow   = 600
	stepperWidth = 316
	holdWait     = 400 * time.Millisecond
	holdStep     = 120 * time.Millisecond
)

// menuButton is a button that opens a menu: beside the button on a tablet, and
// as a bottom sheet on a phone. look dresses the button.
func (a *App) menuButton(c *ui.Context, s *Style, key string, look func(b ui.Element), build func() menuSpec) ui.Element {
	open := a.menu == key
	m := ui.MenuBase(c.Key(key), &open)
	look(m.Trigger)
	a.drawMenu(c, s, m, key, &open, build)
	return m.Trigger
}

// contextMenu gives target the same menu on a right click, where it was
// clicked.
func (a *App) contextMenu(c *ui.Context, s *Style, key string, target ui.Element, build func() menuSpec) {
	open := a.menu == key
	m := ui.ContextMenuBase(c, target, &open)
	a.drawMenu(c, s, m, key, &open, build)
}

func (a *App) drawMenu(c *ui.Context, s *Style, m ui.MenuParts, key string, open *bool, build func() menuSpec) {
	if m.Open() {
		a.menuDrawn = a.frame
		spec := build()
		w, h := c.Size()
		top, _, bottom, _ := c.SafeArea()
		sheet := !a.wide(c)
		var shade ui.Element
		ui.Overlay(c, func() {
			shade = ui.Box(c.Key("menu-shade-"+key)).Absolute().Left(0).Top(0).Size(w, h).Label("Close the menu")
			if sheet {
				shade.Background(s.Scrim)
			}
			if shade.Clicked() {
				*open = false
			}
		})
		m.Popup(func(panel ui.Element) {
			if sheet {
				panel.AttachTo(shade, ui.AnchorBottom, ui.AnchorBottom).AttachEdgeMargin(0).Width(w).MaxHeight(h-top-12).
					Padding(10, 12, 12+bottom, 12)
				s.sheetLook(panel, appui.SheetRadius, true)
				if _, dy, ended := panel.DragEnded(); ended && dy > pullClose {
					*open = false
				}
				s.grabber(c)
			} else {
				panel.AttachEdgeMargin(12).Margin(menuPad).MinWidth(menuMinWidth).MaxWidth(menuMaxWidth).Padding(menuPad)
				a.menuRoom(c, m, panel)
				s.popoverLook(panel)
			}
			if spec.title != "" && (sheet || spec.titled) {
				s.paneTitle(c, spec.title, s.Type.Section).TextColor(s.Text2).SingleLine().Ellipsis("...").Padding(10, 14, 6, 14).Shrink(0)
			}
			a.menuItems(c, s, m, spec)
		})
	}
	switch {
	case *open:
		if a.menu != key {
			a.menu, a.menuDrawn = key, a.frame
			c.Invalidate()
		}
	case a.menu == key:
		a.menu = ""
		c.Invalidate()
	}
}

// menuRoom keeps the panel of a menu above the keyboard and the system bars. A
// longer menu scrolls.
func (a *App) menuRoom(c *ui.Context, m ui.MenuParts, panel ui.Element) {
	_, h := c.Size()
	top, _, bottom, _ := c.SafeArea()
	room := h - top - bottom - 24
	if b := m.Trigger.Bounds(); b.W > 0 && b.H < room/2 {
		below := h - bottom - 12 - menuPad - b.Y - b.H
		above := b.Y - menuPad - top - 12
		room = below
		if below < menuLeast && above > below {
			room = above
			panel.AttachTo(m.Trigger, ui.AnchorTopRight, ui.AnchorBottomRight)
		}
	}
	panel.MaxHeight(max(room, 2*menuRow))
}

func (a *App) menuItems(c *ui.Context, s *Style, m ui.MenuParts, spec menuSpec) {
	for i := 0; i < len(spec.items); i++ {
		it := spec.items[i]
		if it.gap && i > 0 {
			ui.Box(c.Key("gap-"+it.label)).Height(1).Margin(6, 14).Background(s.Line2).Shrink(0)
		}
		if it.tile {
			end := i
			for end < len(spec.items) && spec.items[end].tile && end < i+menuTiles {
				end++
			}
			ui.Row(c.Key("tiles-"+it.label)).Gap(menuPad).Padding(0, 0, menuPad, 0).Shrink(0).Children(func() {
				for _, t := range spec.items[i:end] {
					a.menuTile(c, s, m, t)
				}
			})
			i = end - 1
			continue
		}
		if it.stepper != nil {
			a.menuStepper(c, s, m, it)
			continue
		}
		a.menuRow(c, s, m, spec, it)
	}
}

func (s *Style) menuTint(e ui.Element, rest ui.Color) ui.Element {
	switch {
	case e.Pressed():
		return e.Background(s.Fill2)
	case e.Highlighted():
		return e.Background(s.Fill)
	}
	return e.Background(rest)
}

func (a *App) menuRow(c *ui.Context, s *Style, m ui.MenuParts, spec menuSpec, it menuItem) {
	var row ui.Element
	if spec.choice {
		row = m.RadioItem(it.checked)
	} else {
		row = m.Item()
	}
	row.Row().MinHeight(a.menuRowHeight(c)).Padding(0, 14).Gap(14).AlignItems(ui.Center).Radius(appui.PopoverRadius - menuPad + 2).Shrink(0).Label(it.label)
	s.menuTint(row, ui.Color{})
	ink, mark := s.Text, s.Text2
	if it.danger {
		ink, mark = s.Err, s.Err
	}
	row.Children(func() {
		if it.icon != "" {
			Icon(c, it.icon, 20, mark).Shrink(0)
		}
		s.paneTitle(c, it.label, fontMenu).TextColor(ink).SingleLine().Ellipsis("...").Grow(1).Shrink(1)
		if it.checked {
			Icon(c, "check", 20, s.Accent).Shrink(0)
		}
	})
	if row.Clicked() {
		it.run()
	}
}

func (a *App) menuTile(c *ui.Context, s *Style, m ui.MenuParts, it menuItem) {
	tile := m.Item().Column().Center().Gap(6).Grow(1).Basis(0).Height(64).Radius(appui.PopoverRadius - menuPad + 2).Label(it.label)
	s.menuTint(tile, s.Fill)
	if it.draw != nil {
		tile.Height(104).Gap(12)
	}
	tile.Children(func() {
		switch {
		case it.draw != nil:
			it.draw()
		case it.icon != "":
			Icon(c, it.icon, 20, s.Text2)
		default:
			s.Txt(c, it.short, fontMenu, s.Text).SingleLine()
			return
		}
		s.Txt(c, it.short, s.Type.Section, s.Text).SingleLine()
	})
	if it.dim {
		tile.Opacity(0.45)
	}
	if tile.Clicked() {
		it.run()
	}
}

func (a *App) menuStepper(c *ui.Context, s *Style, m ui.MenuParts, it menuItem) {
	st := it.stepper
	h := a.menuRowHeight(c)
	ui.Row(c.Key("step-"+it.label)).MinHeight(h).MinWidth(stepperWidth).Padding(0, 0, 0, 14).AlignItems(ui.Center).Shrink(0).Children(func() {
		Icon(c, it.icon, 20, s.Text2).Shrink(0)
		s.Txt(c, it.label, fontMenu, s.Text).SingleLine().Grow(1).PaddingLeft(14)
		dress := func(b ui.Element, name string, rest ui.Color) ui.Element {
			return s.menuTint(b.KeepOpen().MinWidth(menuRow).Height(h).Center().Radius(h/2).Label(name), rest)
		}
		item := func(name string) ui.Element { return dress(m.Item(), name, ui.Color{}) }
		ink := s.Text2
		if st.auto {
			ink = s.Accent
		}
		auto := dress(m.CheckItem(st.auto), st.resetName, ui.Color{}).Children(func() { s.Txt(c, "Auto", s.Type.Section, ink).SingleLine() })
		if auto.Clicked() {
			st.reset()
		}
		a.repeats(c, item(st.lessName).Children(func() { Icon(c, "minus", 20, s.Text) }), st.lessName, st.less)
		s.Txt(c, st.value, s.Type.RowLine, s.Text2).FontFeatures("tnum").SingleLine().MinWidth(44).TextAlign(ui.Center)
		a.repeats(c, item(st.moreName).Children(func() { Icon(c, "plus", 20, s.Text) }), st.moreName, st.more)
	})
}

// repeats runs run on a tap of b, and again and again while a finger holds b.
func (a *App) repeats(c *ui.Context, b ui.Element, key string, run func()) {
	mine := a.holdKey == key
	if b.Pressed() {
		now := a.now()
		switch {
		case !mine:
			a.holdKey, a.holdAt, a.held = key, now.Add(holdWait), false
		case !now.Before(a.holdAt):
			run()
			a.holdAt, a.held = now.Add(holdStep), true
			c.Invalidate()
		}
		c.After(a.holdAt.Sub(now))
		return
	}
	if b.Clicked() && !(mine && a.held) {
		run()
	}
	if mine {
		a.holdKey, a.held = "", false
	}
}

// menuRowHeight keeps the longest menu whole on a tablet on its side.
func (a *App) menuRowHeight(c *ui.Context) float32 {
	if a.wide(c) {
		return menuRow - 4
	}
	return menuRow
}

func percent(v float32) string { return itoa(int(math.Round(float64(v)*100))) + "%" }

// wide reports whether questions show as a card and menus beside their button,
// as on a tablet, rather than as bottom sheets.
func (a *App) wide(c *ui.Context) bool {
	w, _ := c.Size()
	return w >= wideWindow && !a.lay.Short
}

func (s *Style) popoverLook(e ui.Element) {
	e.Background(s.Raised).Radius(appui.PopoverRadius+2).Border(1, s.Line2).
		Shadow(0, 12, 36, -6, ui.RGBA(0, 0, 0, shadowAlpha(s)+0.04)).
		Transition(ui.ElementTransition{Duration: 120 * time.Millisecond, Colors: true, Enter: &ui.Motion{Y: -6, Flip: true}})
}

func (s *Style) sheetLook(e ui.Element, radius float32, docked bool) {
	e.Background(s.Sheet)
	enter := &ui.Motion{Y: 12}
	if docked {
		e.Radius(radius, radius, 0, 0)
		enter = &ui.Motion{Y: 40}
	} else {
		e.Radius(radius)
	}
	switch {
	case s.Dark && docked:
		e.Border(1, s.Line)
	case s.Dark:
		e.Border(1, s.Line2).Shadow(0, 20, 60, -10, ui.RGBA(0, 0, 0, 0.7))
	case docked:
		e.Shadow(0, -8, 40, -8, ui.RGBA(20, 20, 30, 0.18))
	default:
		e.Shadow(0, 20, 60, -10, ui.RGBA(20, 20, 30, 0.28))
	}
	e.Transition(ui.ElementTransition{Duration: 160 * time.Millisecond, Colors: true, Enter: enter})
}

func (s *Style) grabber(c *ui.Context) {
	ui.Row(c.Key("grabber")).Justify(ui.Center).Shrink(0).Children(func() {
		ui.Box(c).Size(36, 5).Radius(2.5).Background(s.Line2)
	})
}
