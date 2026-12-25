package phone

import (
	"cmp"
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
	barRoom    = 96
	backRadius = 28
	backEdge   = 12
	// keyboardRoom is the least inset at the bottom that is a keyboard.
	keyboardRoom = 120
)

// shell is the frame of the app: the tabs or the rail, the four main screens,
// the sheet of New, and the notices.
func (a *App) shell() {
	back := ui.NewMemo(func() bool { return a.behind.Get() > 0 })
	safe, all := ui.Current().SafeArea(), s.Of(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0))
	ui.Box().Style(all, s.Background(func() s.Color {
		if back.Get() {
			return s.RGB(0, 0, 0)
		}
		return tone.Ground
	})).ObserveInput(func(ev ui.InputEvent) {
		a.seeInput(ev)
		if ev.Kind == ui.InputPointerDown {
			a.touched = ui.Point{X: ev.X, Y: ev.Y}
		}
	}).Children(func() {
		page := ui.Box().Style(all, s.Background(tone.Ground), s.PaddingTop(func() float32 { return safe.Get().Top }), s.PaddingRight(func() float32 { return safe.Get().Right }),
			s.PaddingBottom(func() float32 { return overEdge(safe.Get().Bottom) }), s.PaddingLeft(func() float32 { return safe.Get().Left }), ui.LivePose(func() s.Transform {
				return s.Transform{Scale: 1 - stepBack*a.behind.Get()}
			}))
		page.Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch), s.Background(tone.Ground)).Children(func() {
				ui.Show(a.wide, a.rail)
				ui.Box().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(a.pages)
			})
			ui.Show(a.showsTabs, a.tabBar)
			ui.Show(back.Get, func() {
				ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Insets(-backEdge), s.BorderWidth(backEdge), s.BorderColor(s.RGB(0, 0, 0)), s.Radius(backRadius+backEdge))
			})
		})
	})
	a.warmFonts()
	a.liftOver()
	a.menuPart()
	ui.Show(func() bool { return a.tab.Get() != TabHome && !a.routers[a.tab.Get()].CanGoBack() }, func() {
		ui.Shortcut(0, ui.KeyBack, func() { a.back() })
	})
	a.newSheet()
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
	a.dialogs()
	a.fs.sheets()
	a.notices()
	a.watchKeyboard()
}

// pages are the four main screens, one over the other. The one that goes stays
// whole until the next one is over it, so a change never shows bare ground.
func (a *App) pages() {
	var light [tabCount]*ui.Animated
	for t := range light {
		light[t] = ui.NewAnimated(1, quick)
	}
	turn := 0
	ui.Watch(a.tab.Get, func(now, was Tab) {
		if now == was {
			return
		}
		a.leaving.Set(was)
		for t := range light {
			light[t].Jump(1)
		}
		if now > was {
			light[now].Jump(0)
			light[now].Set(1)
		} else {
			light[was].Set(0)
		}
		turn++
		mine := turn
		a.after(quick.Duration, func() {
			if mine == turn {
				a.leaving.Set(noTab)
			}
		})
	})
	for t := range tabCount {
		away := func() bool { return a.tab.Get() != t }
		column(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0), s.Background(tone.Ground), ui.LiveOpacity(light[t])).
			Hidden(func() bool { return !a.draws(t) }).IgnoreInput(away).AccessHidden(away).Children(func() {
			ui.Show(a.visited[t], func() { a.region(t) })
		})
	}
}

// draws reports whether a main screen is on the screen: the one in use, and for
// a moment the one before it.
func (a *App) draws(t Tab) bool { return a.tab.Get() == t || a.leaving.Get() == t }

func (a *App) showsTabs() bool {
	r, over := a.top()
	if !over && a.tab.Get() == TabTerminal {
		a.on()
		r = a.lastStage()
		over = r.Machine != ""
	}
	return !a.wide() && !(over && (r.full() || r.Kind == routeItem)) && ui.Current().SafeArea().Get().Bottom < keyboardRoom
}

// pageGap and pageRadius are the space around the page beside a list and its
// corners. The page is a sheet of its own on the ground, so no line parts it
// from the list.
const (
	pageGap    = 10
	pageRadius = 30
)

// region is a main screen with its pages. On a tablet Home keeps its list
// beside the page.
func (a *App) region(t Tab) {
	first := []func(){TabHome: a.home, TabProjects: a.projects, TabTerminal: a.terminal, TabMore: a.more}[t]
	split := func() bool { return t == TabHome && a.homeSplit() }
	rt := a.routers[t]
	rt.Transition, rt.Animation = ui.PageSlide, &pageSpring
	if t == TabHome {
		ui.Watch(split, func(on, _ bool) {
			rt.Transition, rt.Animation = ui.PageSlide, &pageSpring
			if on {
				rt.Transition, rt.Animation = ui.PageFade, &quick
			}
		})
	}
	low := lowWindow()
	ui.Row().Style(s.Grow(1), s.Basis(0), s.Align(s.Stretch)).Children(func() {
		ui.Show(split, func() {
			column(s.NoShrink(true), s.Width(func() s.Length { return s.Px(a.listWidth()) })).Children(first)
		})
		column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Dynamic(func() s.Attr {
			if split() {
				gap := float32(pageGap)
				if low() {
					gap = 3
				}
				return s.Of(s.Margin(gap, gap, gap, 0), s.Radius(pageRadius), s.Overflow(s.Clip), raisedStyle, s.Background(tone.Pane), s.PaddingTop(gap))
			}
			return s.Of()
		})).PressKey(func() string { return a.aim(t) }).Children(func() {
			rt.View(func(p *ui.Route) {
				if r, ok := a.routeAt(p.Path()); ok {
					p.Title(func() string { return a.pageName(p.Path()) })
					p.KeepAlive(r.Kind != routePreview && r.Kind != routePreviewPage)
					ui.DynamicOn(func() string {
						a.on()
						now, _ := a.routeAt(p.Path())
						if now.Kind == routeSession {
							return ""
						}
						return now.Session
					}, func(string) {
						now, _ := a.routeAt(p.Path())
						a.page(now)
					})
					return
				}
				p.Title(tabs[t].label)
				ui.Show(split, a.pickOne, first)
			})
		})
	})
}

// hasList reports whether the window has room for a list beside a page. A phone
// on its side with large text has the rail, but one column beside it.
func (a *App) hasList() bool { return a.wide() && a.listWidth() > 0 }

// homeSplit reports whether Home keeps its list beside the page.
func (a *App) homeSplit() bool {
	return a.hasList() && !a.alone() && !a.besideTalk() && !a.paneAlone()
}

// pageLeft is where the page starts that a notice belongs to: after the rail,
// and after the list of Home.
func (a *App) pageLeft() float32 {
	switch {
	case !a.wide():
		return 0
	case a.tab.Get() == TabHome && a.homeSplit():
		return railWidth + a.listWidth()
	}
	return railWidth
}

// pageName is what a screen reader calls the page at path. A page of panes has
// the name of the pane that it shows, also after another one closed.
func (a *App) pageName(path string) string {
	a.on()
	r, _ := a.routeAt(path)
	if r.Kind != routePane && r.Kind != routeSession {
		return r.Title
	}
	st := a.stageOf(r)
	if pane := a.paneIn(st, a.panes(st)); pane != "" {
		return a.paneName(st.route(pane))
	}
	return cmp.Or(r.Title, r.Session)
}

// pageTone is the color under a page: the ground, or the sheet beside the list of
// Home.
func (a *App) pageTone() s.Color {
	if a.tab.Get() == TabHome && a.homeSplit() {
		return tone.Pane
	}
	return tone.Ground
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
	safe, named := ui.Current().SafeArea(), a.newNamed()
	fade := s.Of(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Padding(24, margin, 0, margin))
	row(fade, s.Gap(10), ui.GradientFill(ui.LinearGradient{From: tone.Ground.Alpha(0), To: tone.Ground, Angle: 180, End: 0.3}),
		s.PaddingBottom(func() float32 { return barEdge(safe.Get().Bottom) })).Children(func() {
		row(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(60), s.Align(s.Stretch), s.Padding(4), s.Radius(24), raisedStyle).Role(ui.RoleTabList).Children(func() {
			at := ui.AnimateTo(func() float32 { return float32(a.tab.Get()) }, rowSpring)
			row(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Stretch)).Children(func() {
				ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0), s.Width(s.Percent(100/float32(tabCount))), s.Radius(20), s.Background(tone.Fill2),
					ui.LivePose(func() s.Transform { return s.Transform{XPercent: 100 * at.Get()} }))
				for t := range tabCount {
					a.tabButton(t).Style(s.Grow(1), s.Basis(0), s.Radius(20), s.Pressed(s.Background(s.Transparent)))
				}
			})
		})
		ui.Show(a.canStart, func() {
			a.newButton().Style(s.Direction(s.Horizontal), s.MinHeight(60), s.PaddingX(20), s.Gap(8), s.Radius(24), s.Align(s.Center), raisedStyle, s.Pressed(s.Background(tone.Raised))).Children(func() {
				Icon("plus", 20, tone.Text)
				ui.Show(named, func() { txt("New", font.Button, tone.Text) })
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

func (a *App) warmFonts() {
	c := ui.Current()
	step := ui.NewSignal(0)
	type warmIcon struct {
		name string
		size float32
	}
	type warmItem struct {
		draw  s.Attr
		extra []s.Attr
		icons []warmIcon
	}
	var all []warmItem
	const sample = "etaoinshrdlcumwfgypbvkxjqzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789 .,-:/?%~_+'()·"
	build := func() []warmItem {
		uiFace := func(f appui.Font, weight int, feat string) s.Attr {
			if weight == 0 {
				weight = f.Weight
			}
			sz := ui.Untrack(textSize(f))
			a := s.Of(s.Font(UIFont), s.FontSize(sz), s.LineHeight(f.Line/f.Size), s.FontWeight(weight))
			if feat != "" {
				a = s.Of(a, s.FontFeatures(feat))
			}
			return a
		}
		monoWarm := func(f appui.Font) s.Attr {
			sz := ui.Untrack(textSize(f))
			return s.Of(s.Font(MonoFont), s.FontSize(sz), s.LineHeight(f.Line/f.Size), s.FontWeight(f.Weight))
		}
		const base = "cv11, ss01"
		const tab = "cv11, ss01, tnum"
		return []warmItem{
			{draw: uiFace(font.Sheet, 0, base)},
			{draw: uiFace(font.Header, 0, base), extra: []s.Attr{uiFace(font.Header, 0, tab)}},
			{draw: uiFace(font.Name, 0, base)},
			{draw: uiFace(font.Name, 400, "")},
			{draw: uiFace(font.Body, 0, base)},
			{draw: uiFace(font.Button, 0, base)},
			{draw: uiFace(font.Line, 0, base), extra: []s.Attr{uiFace(font.Line, 0, tab)}},
			{draw: uiFace(font.Line, 500, base)},
			{draw: uiFace(font.Line, 600, base)},
			{draw: uiFace(font.Section, 0, base), extra: []s.Attr{uiFace(font.Section, 0, tab)}},
			{draw: uiFace(font.Small, 0, base), extra: []s.Attr{uiFace(font.Small, 0, tab)}},
			{draw: uiFace(workFont, 0, base)},
			{draw: uiFace(fontStep, 400, base), extra: []s.Attr{uiFace(fontStep, 400, tab)}},
			{draw: uiFace(fontStep, 500, base)},
			{draw: uiFace(fontStep, 600, base), extra: []s.Attr{uiFace(fontStep, 600, tab)}},
			{draw: uiFace(fontResult, 0, base), extra: []s.Attr{uiFace(fontResult, 0, tab)}},
			{draw: monoWarm(fontCode)},
			{icons: []warmIcon{
				{"columns-2", 20}, {"rows-2", 20}, {"plus", 20}, {"chevrons-right", 20}, {"maximize-2", 20}, {"x", 20},
				{"clipboard-paste", 20}, {"command", 20}, {"laptop", 20}, {"bell", 20}, {"settings-2", 20},
				{"layout-grid", 20}, {"folder", 20}, {"arrow-down", 20}, {"chevron-right", 20}, {"chevron-down", 18},
				{"chevron-down", 16}, {"search", 19}, {"search", 20}, {"users", 20}, {"history", 20}, {"mail", 20}, {"terminal", 20},
				{"folder-plus", 20}, {"brain", 20}, {"file-pen", 20}, {"file-text", 20}, {"ellipsis", 21}, {"chevron-left", 22},
				{"wifi-off", 14}, {"wifi-off", 18}, {"wifi-off", 20}, {"trash-2", 19}, {"pencil", 19}, {"circle-alert", 20},
				{"sliders-horizontal", 20}, {"palette", 20}, {"shield", 20}, {"info", 20}, {"refresh-cw", 20},
				{"chevron-right", 18}, {"chevron-right", 19}, {"bot", 20}, {"message-square", 20},
			}},
		}
	}
	ui.Show(func() bool { return step.Get() >= 0 }, func() {
		var box ui.Element
		box = ui.Box().PassThrough(true).AccessHidden(true).Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Size(s.Px(1))).Draw(func(pt *ui.Painter, _ ui.Rect) {
			if all == nil {
				all = build()
			}
			i := step.Peek()
			if i >= len(all) {
				c.Post(func() { step.Set(-1) })
				return
			}
			it := all[i]
			pt.Clip(ui.Rect{X: 0, Y: 0, W: 1, H: 1}, 0, func() {
				ink := s.RGB(255, 255, 255)
				if len(it.icons) > 0 {
					for _, icn := range it.icons {
						if ic := icon(icn.name); ic != nil {
							pt.Icon(ic, ui.Rect{X: 50, Y: 50, W: icn.size, H: icn.size}, ink)
						}
					}
					return
				}
				l := pt.ShapeText(sample, it.draw, 0)
				pt.Text(l, 50, 50, ink)
				for _, ex := range it.extra {
					le := pt.ShapeText("0123456789smhdwy now·,-:/%Aa", ex, 0)
					pt.Text(le, 50, 50, ink)
				}
			})
			c.Post(func() {
				step.Set(i + 1)
				box.Repaint()
			})
		})
	})
}

// newRoom is the width of a phone that has room for the word New beside the names
// of the tabs.
const newRoom = 380

func (a *App) newNamed() func() bool {
	size := ui.Current().Size()
	return func() bool { return a.scale() < largeText && size.Get().Width >= newRoom*a.scale() }
}

// newButton opens New. A long press offers the last starts.
func (a *App) newButton() ui.Element {
	named := a.newNamed()
	face := func() {
		row(s.MinHeight(60), s.Gap(8), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			Icon("plus", 20, tone.Text)
			if !a.isWide() && ui.Untrack(named) {
				txt("New", font.Button, tone.Text).Style(s.NoWrap(true))
			}
		})
	}
	return a.onHold(tap("New", func() { a.newOpen.Set(true) }), "New", face, a.lastActs)
}

// tabWords is the width of the longest name of a tab for each point of its size.
const tabWords = 3.9

func (a *App) tabButton(t Tab) ui.Element {
	color := func() s.Color {
		if a.tab.Get() == t {
			return tone.Text
		}
		return tone.Text3
	}
	el := tap(tabs[t].label, func() {
		if a.tab.Peek() != t {
			a.feel(FeelStep)
		}
		a.SetTab(t)
	}).Role(ui.RoleTab).AccessSelected(func() bool { return a.tab.Get() == t }).
		Style(s.Direction(s.Vertical), s.Align(s.Center), s.Justify(s.Center), s.Gap(2), s.MinWidth(0), s.Shrink(1))
	wide, size := el.Size(), textSize(font.Tab)
	return el.Children(func() {
		ui.Icon(icon(tabs[t].icon)).Style(s.Size(s.Px(21)), s.TextColor(color))
		ui.Text(tabs[t].label).Style(face(font.Tab), s.TextColor(color), s.NoWrap(true), s.FontSize(func() float32 {
			if w := wide.Get().Width; w > 0 {
				return min(size(), (w-4)/tabWords)
			}
			return size()
		}))
	})
}

func (a *App) rail() {
	column(s.Width(railWidth), s.NoShrink(true), s.PaddingTop(20), s.Gap(4), s.Align(s.Center)).Children(func() {
		ui.Show(a.canStart, func() {
			a.newButton().Style(s.Direction(s.Vertical), s.Gap(6), s.Width(72), s.Align(s.Center), s.Radius(20), s.Padding(4, 0, 6, 0)).Children(func() {
				ui.Box().Style(s.Size(s.Px(54)), s.Radius(19), raisedStyle, s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					Icon("plus", 24, tone.Text)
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

// mainHead is the top of a main screen: a title, a line under it, buttons, and
// the search button. The list under it scrolls under the tabs, and foot stays
// over them.
type mainHead struct {
	title, sub    func() string
	refresh       bool
	buttons, foot func()
	// noSearch is for a page that has a way to the search of its own.
	noSearch bool
}

func (a *App) main(title, sub func() string, refresh bool, content func()) {
	a.mainWith(mainHead{title: title, sub: sub, refresh: refresh}, content)
}

func (a *App) mainWith(h mainHead, content func()) {
	a.scrollOver(h.refresh, h.foot, func() {
		row(s.Padding(16, 0, 8, 0), s.MarginRight(func() float32 { return 11*min(max(a.scale(), 1), 1.5) - 24 }), s.MinHeight(72)).Children(func() {
			column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
				txt(h.title, font.Title, tone.Text).Role(ui.RoleHeading).Style(s.LetterSpacing(-0.6))
				if h.sub != nil {
					ui.Show(func() bool { return h.sub() != "" }, func() { txt(h.sub, font.Line, tone.Text2) })
				}
			})
			if h.buttons != nil {
				h.buttons()
			}
			if !h.noSearch {
				iconButton("search", "Search", func() { a.Open(Route{Kind: routeActions, Title: "All actions"}, false) })
			}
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
		a.lowerEdge(foot)
	}
}

// lowerEdge is what stays at the lower edge of a page: a box or the main button. It
// stands over the tabs and over the keyboard.
func (a *App) lowerEdge(content func()) {
	column(s.NoShrink(true), s.PaddingX(margin), s.PaddingBottom(func() float32 {
		if a.showsTabs() {
			return barRoom
		}
		return 12
	})).Children(func() {
		ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(-24), s.Height(24), ui.GradientFill(ui.LinearGradient{From: tone.Ground.Alpha(0), To: tone.Ground, Angle: 180})).IgnoreInput(true)
		content()
	})
}

// pinned reports whether the main button of a page stands at its lower edge, over
// the tabs and the keyboard. A tablet has the room for it under the text.
func (a *App) pinned() bool { return !a.wide() || a.keyboardUp() }

// mainAtEdge shows the main button of a page at the lower edge while pinned. The
// page shows it under its text at other times.
func (a *App) mainAtEdge(foot func()) {
	ui.Show(a.pinned, func() {
		a.lowerEdge(func() {
			el := column(s.PaddingTop(8), s.Width(s.Fill), s.MaxWidth(readWidth), s.AlignSelf(s.Center))
			a.footed(el)
			el.Children(foot)
		})
	})
}

// overEdge is the room under a page. A scroll area that ends where the inset
// starts goes on under it, so a page with a keyboard ends one point higher.
func overEdge(inset float32) float32 {
	if inset >= keyboardRoom {
		return inset + 1
	}
	return inset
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
