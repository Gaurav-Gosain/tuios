package phone

import (
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

// menuRow is one thing that a menu offers. One with a step opens a page of the
// same menu, and one with on is a switch.
type menuRow struct {
	icon, name, line, value string
	off, danger, here       bool
	on                      func() bool
	run                     func()
	step                    func() menuPage
	size                    *sizeChoice
}

// sizeChoice makes something smaller and larger, or gives it back its own size.
type sizeChoice struct {
	now                 func() string
	own                 func() bool
	larger, less, reset func()
}

// menuPage is one page of a menu. A tablet shows it beside its button, and a
// phone as a sheet from below, so that each thing is written once.
type menuPage struct {
	title, line string
	tiles       []barAction
	letters     bool
	at          Route
	groups      [][]menuRow
}

func (c *menuPage) add(list ...menuRow) {
	if len(list) > 0 {
		c.groups = append(c.groups, list)
	}
}

func (c menuPage) menu(m *ui.Menu) {
	for i, group := range c.groups {
		if i > 0 {
			m.Separator()
		}
		for _, x := range group {
			x.item(m)
		}
	}
}

func (x menuRow) item(m *ui.Menu) {
	if z := x.size; z != nil {
		m.Item("Larger text").OnClick(z.larger)
		m.Item("Smaller text").OnClick(z.less)
		m.Item("Automatic text size").Checked(ui.Untrack(z.own)).OnClick(z.reset)
		return
	}
	var it *ui.MenuItem
	if x.step != nil {
		it = m.Submenu(x.name, func(m *ui.Menu) { x.step().menu(m) })
	} else {
		it = m.Item(x.name).OnClick(x.run)
	}
	if x.line != "" {
		it.Subtitle(x.line)
	}
	if x.icon != "" {
		it.Content(func(ui.MenuItemContent) { x.inMenu() })
	}
	if x.value != "" {
		it.Trailing(x.value)
	}
	if x.on != nil || x.here {
		it.Checked(x.here || ui.Untrack(x.on))
	}
	if x.danger {
		it.Danger()
	}
	it.Disabled(x.off)
}

func (x menuRow) inMenu() {
	row(s.Gap(12)).Children(func() {
		ink := tone.Text2
		if x.danger {
			ink = tone.Err
		}
		Icon(x.icon, 19, ink)
		column(s.Shrink(1), s.MinWidth(0)).Children(func() {
			ui.Text(x.name)
			if x.line != "" {
				txt(x.line, font.Small, tone.Text3)
			}
		})
	})
}

// menuSheet is the sheet that shows the menus of a phone. pages are the page
// that shows and those that Back returns to.
type menuSheet struct {
	open  *ui.Signal[bool]
	turn  *ui.Signal[int]
	pages []func() menuPage
}

func newMenuSheet() menuSheet {
	return menuSheet{open: ui.NewSignal(false), turn: ui.NewSignal(0)}
}

func (n *menuSheet) show(pages []func() menuPage) {
	n.pages = pages
	n.turn.Update(func(v int) int { return v + 1 })
}

func (n *menuSheet) back() {
	if last := len(n.pages) - 1; last > 0 {
		n.show(n.pages[:last:last])
		return
	}
	n.open.Set(false)
}

// sheets says that menus come as a sheet: on a phone, also on its side.
func (a *App) sheets() bool { return !a.isWide() || a.lay.Peek().Short }

func (a *App) openMenu(page func() menuPage) {
	a.menus.show([]func() menuPage{page})
	a.menus.open.Set(true)
}

// opens makes el the button of a menu. The button leaves the text focus where it
// is, so that the keyboard stays while a menu shows beside it.
func (a *App) opens(el ui.Element, page func() menuPage) ui.Element {
	el.KeepFocus()
	if !a.sheets() {
		return pops(el, func(m *ui.Menu) { page().menu(m) })
	}
	return el.HasPopup(ui.PopupDialog).OnClick(func() { a.openMenu(page) })
}

const (
	choiceHigh = 52
	choiceLow  = 46
	lowSheet   = 700
)

func (a *App) menuPart() {
	n, size := &a.menus, ui.Current().Size()
	a.sheetFrame(n.open, "Menu", 0.94, func() bool { return false }, func(grow s.Attr, height *ui.Signal[float32]) {
		ui.DynamicOn(n.turn.Get, func(int) {
			if len(n.pages) == 0 {
				return
			}
			deep, page := len(n.pages) > 1, n.pages[len(n.pages)-1]()
			least := func() float32 {
				if size.Get().Height < lowSheet {
					return choiceLow
				}
				return choiceHigh
			}
			head := row(s.NoShrink(true), s.Gap(4), s.Padding(0, 8, 8, margin), s.MinHeight(56))
			if deep {
				head.Style(s.PaddingLeft(6)).OverlayShortcut(0, ui.KeyEscape, n.back)
			}
			head.Children(func() {
				if deep {
					iconButton("chevron-left", "Back", n.back)
				}
				column(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
					line(page.title, font.Sheet, tone.Text).Role(ui.RoleHeading)
					if page.line != "" {
						line(page.line, font.Small, tone.Text2)
					}
				})
				iconButton("x", "Close", func() { n.open.Set(false) })
			})
			var under ui.Element
			ui.ScrollView().Style(grow, s.MinHeight(0)).Children(func() {
				under = column(s.Padding(0, 12, 12, 12), s.Gap(10))
				if deep {
					under.Style(ui.Animate(overMove), s.Enter(s.Opacity(0), s.X(20)))
				}
				under.Children(func() { a.menuBody(page, least) })
			})
			ui.Watch(func() [2]float32 { return [2]float32{head.Size().Get().Height, under.Size().Get().Height} }, func(v, _ [2]float32) {
				if v[0] > 0 && v[1] > 0 {
					height.Set(v[0] + v[1])
				}
			})
		})
	})
}

func (a *App) menuBody(page menuPage, least func() float32) {
	n := &a.menus
	then := func(fn func()) func() {
		return func() {
			n.open.Set(false)
			if fn != nil {
				fn()
			}
		}
	}
	plate := s.Of(s.Radius(20), s.Overflow(s.Clip), s.NoShrink(true), s.Background(tone.Fill))
	if len(page.tiles) > 0 {
		column(plate, s.Padding(tilePad)).Children(func() {
			box := ui.Box().Style(columnStyle)
			scale, wide := textScale(), box.Size()
			box.Children(func() {
				ui.DynamicOn(func() trayForm { return tilesFor(page.tiles, wide.Get().Width, scale(), page.letters) }, func(form trayForm) {
					if form.per == 0 {
						return
					}
					tileGrid(form, len(page.tiles), func(i int) {
						act := page.tiles[i]
						a.tile(act, form, page.letters, page.at.Machine, func() {
							if act.step != nil {
								n.show(append(n.pages[:len(n.pages):len(n.pages)], func() menuPage { return act.step(page.at) }))
								return
							}
							then(func() { act.run(page.at) })()
						})
					})
				})
			})
		})
	}
	for _, group := range page.groups {
		column(plate).Children(func() {
			for i, x := range group {
				switch {
				case x.size != nil:
					x.sizeRow(i == 0, least)
				case x.on != nil:
					x.switchRow(i == 0, least)
				default:
					it := item{Icon: x.icon, Name: fixed(x.name), First: i == 0, NoChevron: x.step == nil, Danger: x.danger, Tap: then(x.run)}
					if x.step != nil {
						it.Tap = func() { n.show(append(n.pages[:len(n.pages):len(n.pages)], x.step)) }
					}
					if x.line != "" {
						it.Line = fixed(x.line)
					}
					if x.value != "" {
						it.Value = fixed(x.value)
					}
					if x.here {
						it.Icon = "check"
					}
					it.show().AccessSelected(x.here).Disabled(x.off).Style(s.MinHeight(least), s.PaddingY(6), s.NoShrink(true))
				}
			}
		})
	}
}

func (x menuRow) face(first bool, least func() float32) s.Attr {
	if !first {
		hairline(52)
	}
	return s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(14), s.Padding(6, 14, 6, 18), s.MinHeight(least), s.NoShrink(true))
}

func (x menuRow) switchRow(first bool, least func() float32) {
	look := x.face(first, least)
	tap(x.name, x.run).Role(ui.RoleSwitch).Checked(x.on).Disabled(x.off).Style(look).Children(func() {
		Icon(x.icon, 20, tone.Text2)
		txt(x.name, font.Name, tone.Text).Style(s.Grow(1), s.Basis(0))
		switchFace(x.on)
	})
}

func (x menuRow) sizeRow(first bool, least func() float32) {
	look, z := x.face(first, least), x.size
	row(look, s.PaddingRight(6), s.Gap(0)).Children(func() {
		Icon(x.icon, 20, tone.Text2)
		txt(x.name, font.Name, tone.Text).Style(s.Grow(1), s.Basis(0), s.PaddingLeft(14))
		step := func(icon, label string, fn func()) {
			tap(label, fn).Style(s.Size(s.Px(touch)), s.Radius(touch/2), s.Align(s.Center), s.Justify(s.Center)).Children(func() { Icon(icon, 20, tone.Text) })
		}
		step("minus", "Smaller text", z.less)
		tap("Automatic text size", z.reset).AccessSelected(z.own).Style(s.MinWidth(56), s.Radius(touch/2), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			txt(z.now, font.Line, tone.Text2).Style(s.NoWrap(true), s.FontFeatures("tnum"))
		})
		step("plus", "Larger text", z.larger)
	})
}
