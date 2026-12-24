package phone

import (
	"runtime"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

const (
	// railWidth is the width of the navigation of a tablet.
	railWidth = 88
	// barRoom is the room a page leaves at its end for the tabs over it.
	barRoom = 96
	// keyboardRoom is the least inset at the bottom that is a keyboard.
	keyboardRoom = 120
)

// shell is the frame of the app: the tabs or the rail, the four main screens,
// the sheet of New, and the notices.
func (a *App) shell() {
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch), s.Background(tone.Ground)).Children(func() {
		ui.Show(a.wide, a.rail)
		for t := range tabCount {
			away := func() bool { return a.tab.Get() != t }
			column(s.Grow(1), s.Basis(0), s.MinWidth(0)).Hidden(away).IgnoreInput(away).AccessHidden(away).Children(func() {
				ui.Show(a.visited[t], func() { a.region(t) })
			})
		}
	})
	ui.Show(a.showsTabs, a.tabBar)
	ui.Show(func() bool { return a.tab.Get() != TabHome && !a.routers[a.tab.Get()].CanGoBack() }, func() {
		ui.Shortcut(0, ui.KeyBack, func() { a.back() })
	})
	a.sheetOver(a.newOpen, "New agent", fixed("New agent"), 0.92, a.newParts)
	ui.Watch(a.newOpen.Get, func(on, _ bool) {
		a.look()
		if on {
			a.beginNew()
		} else {
			a.endNew()
		}
	})
	a.homeSheet()
	a.machinePicker()
	a.watchClosing()
	a.dialogs()
	a.fs.sheets()
	a.notices()
}

func (a *App) showsTabs() bool {
	r, over := a.top()
	if !over && a.tab.Get() == TabTerminal {
		a.on()
		r = a.lastStage()
		over = r.Machine != ""
	}
	return !a.wide() && !(over && (r.full() || r.Kind == routeItem)) && ui.Current().SafeArea().Get().Bottom < keyboardRoom
}

// region is a main screen with its pages. On a tablet Home keeps its list
// beside the page.
func (a *App) region(t Tab) {
	first := []func(){TabHome: a.home, TabProjects: a.projects, TabTerminal: a.terminal, TabMore: a.more}[t]
	split := func() bool { return t == TabHome && a.wide() && !a.alone() }
	rt := a.routers[t]
	rt.Transition = ui.PageSlideFade
	if t == TabHome {
		ui.Watch(split, func(on, _ bool) {
			rt.Transition = ui.PageSlideFade
			if on {
				rt.Transition = ui.PageNone
			}
		})
	}
	ui.Row().Style(s.Grow(1), s.Basis(0), s.Align(s.Stretch)).Children(func() {
		ui.Show(split, func() {
			column(s.NoShrink(true), s.Width(func() s.Length { return s.Px(a.listWidth()) })).Children(first)
			ui.Box().Style(s.Width(1), s.NoShrink(true), s.Background(tone.Line))
		})
		column(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			rt.View(func(p *ui.Route) {
				if r, ok := a.routeAt(p.Path()); ok {
					p.Title(r.Title)
					a.page(r)
					return
				}
				p.Title(tabs[t].label)
				ui.Show(split, a.pickOne, first)
			})
		})
	})
}

// listWidth is the width of the list beside a page: up to the fold when the
// device is held as a book.
func (a *App) listWidth() float32 {
	l := a.lay.Get()
	if !l.First.Empty() && l.First.H > l.First.W && l.First.W > railWidth+200 {
		return l.First.W - railWidth
	}
	return max(l.List, min(l.List*a.scale(), (a.width()-railWidth)/2))
}

func (a *App) tabBar() {
	safe := ui.Current().SafeArea()
	fade := s.Of(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Padding(24, margin, 0, margin))
	row(fade, s.Gap(10), ui.GradientFill(ui.LinearGradient{From: tone.Ground.Alpha(0), To: tone.Ground, Angle: 180, End: 0.3}),
		s.PaddingBottom(func() float32 { return barEdge(safe.Get().Bottom) })).Children(func() {
		row(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(60), s.Align(s.Stretch), s.Padding(4), s.Radius(30), s.Background(tone.Raised), s.BorderWidth(1), s.BorderColor(tone.Line2)).Role(ui.RoleTabList).Children(func() {
			for t := range tabCount {
				a.tabButton(t).Style(s.Grow(1), s.Basis(0), s.Radius(26), s.Background(func() s.Color {
					if a.tab.Get() == t {
						return tone.Fill2
					}
					return s.Transparent
				}))
			}
		})
		ui.Show(a.canStart, func() {
			tap("New", func() { a.newOpen.Set(true) }).Style(s.Direction(s.Horizontal), s.MinHeight(60), s.PaddingX(20), s.Gap(8), s.Radius(30), s.Align(s.Center), s.Background(tone.PrimBg), s.Pressed(s.Background(tone.PrimBg), s.Opacity(0.8))).Children(func() {
				Icon("plus", 19, tone.PrimFg)
				ui.Show(func() bool { return a.scale() < largeText }, func() { txt("New", font.Button, tone.PrimFg) })
			})
		})
	})
}

// barEdge is the space between the tabs and the edge of the screen: 28 pt over
// the home indicator of an iPhone, and clear of the buttons of Android.
func barEdge(inset float32) float32 {
	if runtime.GOOS == "ios" && inset > 0 {
		return 28
	}
	return inset + 12
}

func (a *App) tabButton(t Tab) ui.Element {
	color := func() s.Color {
		if a.tab.Get() == t {
			return tone.Text
		}
		return tone.Text2
	}
	return tap(tabs[t].label, func() { a.SetTab(t) }).Role(ui.RoleTab).AccessSelected(func() bool { return a.tab.Get() == t }).
		Style(s.Direction(s.Vertical), s.Align(s.Center), s.Justify(s.Center), s.Gap(2), s.MinWidth(0), s.Shrink(1)).Children(func() {
		ui.Icon(icon(tabs[t].icon)).Style(s.Size(s.Px(21)), s.TextColor(color))
		ui.Text(tabs[t].label).Style(face(font.Tab), s.TextColor(color), s.NoWrap(true))
	})
}

func (a *App) rail() {
	column(s.Width(railWidth), s.NoShrink(true), s.PaddingTop(20), s.Gap(4), s.Align(s.Center)).Children(func() {
		ui.Show(a.canStart, func() {
			tap("New", func() { a.newOpen.Set(true) }).Style(s.Direction(s.Vertical), s.Gap(6), s.Width(72), s.Align(s.Center), s.Radius(20), s.Padding(4, 0, 6, 0)).Children(func() {
				ui.Box().Style(s.Size(s.Px(52)), s.Radius(26), s.Background(tone.PrimBg), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					Icon("plus", 22, tone.PrimFg)
				})
				txt("New", font.Tab, tone.Text)
			})
			ui.Box().Style(s.Height(16), s.NoShrink(true))
		})
		for t := range tabCount {
			a.tabButton(t).Style(s.Width(72), s.MinHeight(60), s.Radius(18), s.Background(func() s.Color {
				if a.tab.Get() == t {
					return tone.Fill2
				}
				return s.Transparent
			}))
		}
	})
}

// canStart reports whether New has a machine to start on. Before that, the page
// itself is the next step.
func (a *App) canStart() bool {
	a.on()
	for _, m := range a.snap.Machines {
		if m.Up() || len(m.State.Sessions) > 0 {
			return true
		}
	}
	return false
}

// main is a main screen: a title, a line under it, the search button, and a
// list that scrolls under the tabs.
func (a *App) main(title, sub func() string, refresh bool, content func()) {
	a.mainOver(title, sub, refresh, nil, nil, content)
}

// mainOver is a main screen with more buttons beside the search, and with a
// foot that stays over the tabs while the content scrolls.
func (a *App) mainOver(title, sub func() string, refresh bool, buttons, foot, content func()) {
	a.scrollOver(refresh, foot, func() {
		row(s.Gap(12), s.Padding(16, 0, 8, 0)).Children(func() {
			column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
				txt(title, font.Title, tone.Text).Role(ui.RoleHeading).Style(s.LetterSpacing(-0.6))
				if sub != nil {
					ui.Show(func() bool { return sub() != "" }, func() { txt(sub, font.Line, tone.Text2) })
				}
			})
			if buttons != nil {
				buttons()
			}
			iconButton("search", "Search", func() { a.Open(Route{Kind: routeActions, Title: "All actions"}, false) })
		})
		content()
	})
}

// sub is a page over a main screen: Back, its name, and its content.
func (a *App) sub(title func() string, content func()) {
	row(s.Gap(4), s.MinHeight(56), s.NoShrink(true), s.Padding(4, margin, 4, 8)).Children(func() {
		tap("Back", func() { a.back() }).Style(s.Size(s.Px(48)), s.Radius(24), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			Icon("chevron-left", 22, tone.Text)
		})
		line(title, font.Header, tone.Text).Role(ui.RoleHeading).Style(s.Grow(1), s.Basis(0))
	})
	a.scroll(false, content)
}

func (a *App) scroll(refresh bool, content func()) { a.scrollOver(refresh, nil, content) }

func (a *App) scrollOver(refresh bool, foot, content func()) {
	view := ui.ScrollView().Style(s.Grow(1), s.Basis(0), columnStyle).KeyboardDismiss()
	if refresh {
		c, on := ui.Current(), ui.NewSignal(false)
		view.PullToRefresh(on, func() {
			a.B.Refresh()
			c.After(600*time.Millisecond, func() { on.Set(false) })
		})
	}
	view.Children(func() {
		column(s.Padding(0, margin), s.PaddingBottom(func() float32 {
			if a.wide() || foot != nil {
				return 32
			}
			return barRoom
		})).Children(content)
	})
	if foot != nil {
		safe := ui.Current().SafeArea()
		column(s.NoShrink(true), s.PaddingX(margin), s.PaddingBottom(func() float32 {
			if a.showsTabs() {
				return barRoom
			}
			return safe.Get().Bottom + 12
		})).Children(func() {
			ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(-24), s.Height(24), ui.GradientFill(ui.LinearGradient{From: tone.Ground.Alpha(0), To: tone.Ground, Angle: 180})).IgnoreInput(true)
			foot()
		})
	}
}

// columns puts groups side by side on a wide screen and under each other on a
// phone.
func (a *App) columns(left, right func()) {
	ui.Box().Style(s.Direction(func() s.Axis {
		if a.lay.Get().Width >= appui.Expanded {
			return s.Horizontal
		}
		return s.Vertical
	}), s.Align(s.Stretch), s.GapX(20)).Children(func() {
		for _, side := range []func(){left, right} {
			column(s.MinWidth(0), s.Dynamic(func() s.Attr {
				if a.lay.Get().Width >= appui.Expanded {
					return s.Of(s.Grow(1), s.Basis(0))
				}
				return s.Attr{}
			})).Children(side)
		}
	})
}

// pickOne is the page beside the list of Home before the person opens an agent.
func (a *App) pickOne() {
	ui.DynamicOn(a.first.Get, func(key string) {
		for _, r := range questions(a.inbox.Peek()) {
			if r.Key() == key {
				a.itemPage(itemRoute(r))
				return
			}
		}
		a.pickHint()
	})
}

func (a *App) pickHint() {
	column(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(24)).Children(func() {
		txt("Open an agent to read its conversation.", font.Body, tone.Text2).Style(s.TextAlign(s.Center))
	})
}

func (a *App) todoPage(r Route) {
	a.sub(func() string { return r.Title }, func() {
		todo("This page")
	})
}

// todo stands for a screen that is not on MyGo 1.0 yet. No release has one.
func todo(what string) {
	column(s.Padding(40, 0), s.Gap(8)).Children(func() {
		txt(what+" is not in this build yet.", font.Body, tone.Text2)
	})
}
