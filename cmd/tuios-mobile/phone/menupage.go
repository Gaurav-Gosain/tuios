package phone

import (
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

type menuRow struct {
	icon, name, line, value string
	off, danger, here       bool
	on                      func() bool
	run                     func()
	step                    func() menuPage
	size                    *sizeChoice
}

type sizeChoice struct {
	now                 func() string
	own                 func() bool
	larger, less, reset func()
}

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
		Icon(x.icon, 20, ink)
		column(s.Shrink(1), s.MinWidth(0)).Children(func() {
			ui.Text(x.name)
			if x.line != "" {
				txt(x.line, font.Small, tone.Text3)
			}
		})
	})
}

type menuSheet struct {
	open     *ui.Signal[bool]
	turn     *ui.Signal[int]
	pages    []func() menuPage
	backward bool
}

func newMenuSheet() menuSheet {
	return menuSheet{open: ui.NewSignal(false), turn: ui.NewSignal(0)}
}

func (n *menuSheet) show(pages []func() menuPage) {
	if c := ui.Current(); c.Preferences().ReduceMotion {
		c.DisableAnimations()
	}
	n.backward = n.open.Peek() && len(pages) < len(n.pages)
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

func (a *App) sheets() bool {
	layout := a.lay.Peek()
	return layout.Width < appui.Expanded || layout.Nav == appui.NavTabs || layout.Short || !layout.First.Empty() && !layout.Second.Empty()
}

func (a *App) openMenu(page func() menuPage) {
	a.menus.show([]func() menuPage{page})
	a.menus.open.Set(true)
}

func (a *App) opens(el ui.Element, page func() menuPage) ui.Element {
	el.KeepFocus()
	if !a.sheets() {
		return pops(el, func(m *ui.Menu) { page().menu(m) })
	}
	return el.HasPopup(ui.PopupDialog).OnClick(func() { a.openMenu(page) })
}

const (
	choiceHigh = 48
	choiceLow  = 46
	lowSheet   = 700
	menuInset  = 12
	quickInset = 4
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
				head.Style(s.PaddingLeft(4)).OverlayShortcut(0, ui.KeyEscape, n.back)
			}
			head.Children(func() {
				if deep {
					iconButton("chevron-left", "Back", n.back)
				}
				if !deep && page.at.Machine != "" {
					iconName := "terminal"
					if len(page.tiles) > 0 && page.letters {
						iconName = "keyboard"
					}
					row(s.Size(s.Px(40)), s.MarginRight(8), s.NoShrink(true), s.Radius(12), s.Justify(s.Center), s.Background(tone.Accent.Alpha(0.08))).Children(func() { Icon(iconName, 22, tone.Accent) })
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
				under = column(s.Padding(0, menuInset, menuInset, menuInset), s.Gap(func() float32 {
					if size.Get().Height < lowSheet {
						return 8
					}
					return 12
				}))
				if deep || n.backward {
					distance := float32(24)
					if n.backward {
						distance = -distance
					}
					under.Style(ui.Animate(overMove), s.Enter(s.Opacity(0), s.X(distance)))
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
	plate := s.Of(s.Radius(16), s.Overflow(s.Clip), s.NoShrink(true), s.Background(tone.Fill))
	if len(page.tiles) > 0 {
		column(s.NoShrink(true), s.PaddingX(quickInset)).Children(func() {
			box := ui.Box().Style(columnStyle)
			scale, wide, window := textScale(), box.Size(), ui.Current().Size()
			layout := func() trayForm {
				width := wide.Get().Width
				if width == 0 && !a.inMiddle() {
					width = window.Get().Width - 2*(menuInset+quickInset)
				}
				return tilesFor(page.tiles, width, scale(), page.letters)
			}
			box.Children(func() {
				ui.DynamicOn(layout, func(form trayForm) {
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
						}).Role(ui.RoleMenuItem).Style(s.Background(tone.Accent.Alpha(0.08)))
					})
				})
			})
		})
	}
	for _, group := range page.groups {
		surface := plate
		if len(group) == 1 && group[0].danger && !group[0].off {
			surface = s.Of(plate, s.Background(tone.Err.Alpha(0.07)))
		}
		column(surface).Children(func() {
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
					if x.off {
						it.NoChevron = true
						it.Danger = false
					}
					entry := it.show().AccessSelected(x.here).Disabled(x.off).Style(s.MinHeight(least), s.PaddingY(6), s.NoShrink(true))
					if it.NoChevron && it.Line == nil && it.Value == nil {
						entry.Style(s.Dynamic(func() s.Attr {
							if w := entry.Size().Get().Width; w > 0 && w < 288 {
								return s.Of(s.PaddingRight(8), s.Gap(8))
							}
							return s.Of()
						}))
					}
				}
			}
		})
	}
}

func (x menuRow) face(first bool, least func() float32) s.Attr {
	if !first {
		hairline(48)
	}
	return s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.Padding(6, 16), s.MinHeight(least), s.NoShrink(true))
}

func (x menuRow) switchRow(first bool, least func() float32) {
	look := x.face(first, least)
	tap(x.name, x.run).Role(ui.RoleSwitch).Checked(x.on).Disabled(x.off).Style(look).Children(func() {
		Icon(x.icon, 20, tone.Text2)
		txt(x.name, font.Name, tone.Text).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontWeight(500))
		switchFace(x.on)
	})
}

func (x menuRow) sizeRow(first bool, least func() float32) {
	look, z := x.face(first, least), x.size
	box := row(look, s.PaddingRight(8))
	size, scale := box.Size(), textScale()
	stacked := func() bool { return fewLetters(size.Get().Width, scale()) || scale() >= hugeText }
	box.Style(s.Dynamic(func() s.Attr {
		if stacked() {
			return s.Of(columnStyle, s.Gap(8), s.Padding(12, 16))
		}
		return s.Of(s.Gap(8))
	})).Children(func() {
		row(s.Gap(12), s.MinWidth(0), s.Dynamic(func() s.Attr {
			if stacked() {
				return s.Of()
			}
			return s.Of(s.Grow(1), s.Basis(0))
		})).Children(func() {
			Icon(x.icon, 20, tone.Text2)
			txt(x.name, font.Name, tone.Text).Style(s.Shrink(1), s.MinWidth(0), s.FontWeight(500))
		})
		row(s.NoShrink(true), s.Justify(s.SpaceBetween), s.Background(tone.Fill), s.Radius(12)).Children(func() {
			step := func(icon, label string, fn func()) {
				tap(label, fn).Style(s.Size(s.Px(touch)), s.Radius(12), s.Align(s.Center), s.Justify(s.Center)).Children(func() { Icon(icon, 20, tone.Text) })
			}
			step("minus", "Smaller text", z.less)
			tap("Automatic text size", z.reset).AccessSelected(z.own).Style(s.MinWidth(56), s.Radius(12), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				txt(z.now, font.Line, tone.Text).Style(s.NoWrap(true), s.FontFeatures("tnum"))
			})
			step("plus", "Larger text", z.larger)
		})
	})
}
