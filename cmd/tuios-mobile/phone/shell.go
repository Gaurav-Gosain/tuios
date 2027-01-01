package phone

import (
	"cmp"
	"runtime"
	"slices"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

const (
	railWidth    = 88
	barRoom      = 96
	keyboardRoom = 120
)

func (a *App) shell(warm bool) {
	safe, all := ui.Current().SafeArea(), s.Of(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0))
	ui.Box().Style(all, s.Background(tone.Ground)).ObserveInput(func(ev ui.InputEvent) {
		a.seeInput(ev)
		if ev.Kind == ui.InputPointerDown {
			a.touched = ui.Point{X: ev.X, Y: ev.Y}
		}
	}).Children(func() {
		page := ui.Box().Style(all, s.Background(tone.Ground), s.PaddingTop(func() float32 { return safe.Get().Top }), s.PaddingRight(func() float32 { return safe.Get().Right }),
			s.PaddingBottom(func() float32 { return overEdge(safe.Get().Bottom) }), s.PaddingLeft(func() float32 { return safe.Get().Left }))
		page.Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch), s.Background(tone.Ground)).Children(func() {
				ui.Show(a.wide, a.rail)
				ui.Box().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(a.pages)
			})
			ui.Show(a.showsTabs, a.tabBar)
		})
	})
	if warm {
		a.warmFonts()
	}
	a.liftOver()
	a.menuPart()
	ui.Show(func() bool {
		a.on()
		return (a.tab.Get() != TabHome || a.wantAsk != nil) && !a.routers[a.tab.Get()].CanGoBack()
	}, func() {
		ui.Shortcut(0, ui.KeyBack, func() { a.back() })
	})
	if !a.terminalsOnly() {
		a.newSheet()
		ui.Watch(a.newOpen.Get, func(on, _ bool) {
			a.look()
			if on {
				a.beginNavigation()
				a.beginNew()
			} else {
				a.endNew()
			}
		})
		a.homeSheet()
	} else {
		ui.Watch(a.newOpen.Get, func(on, _ bool) {
			if on {
				a.newOpen.Set(false)
				a.newProject("")
			}
		})
	}
	if a.terminalsOnly() {
		a.sheet(a.term.bar.order, "Key order", 0.85, a.orderKeys)
		a.sheet(a.term.bar.commands, "Saved commands", 0.85, a.commandList)
		ui.Watch(a.term.bar.commands.Get, func(open, _ bool) {
			if !open {
				a.term.bar.target = nil
			}
		})
		ui.OnCleanup(func() {
			a.term.bar.commands.Set(false)
			a.term.bar.order.Set(false)
			a.term.bar.target = nil
		})
	}
	a.machinePicker()
	a.dialogs()
	a.fs.sheets()
	a.bigPicturePart()
	a.notices()
	a.watchKeyboard()
	if !a.terminalsOnly() {
		a.voiceLayer()
	}
}

func (a *App) pages() {
	var light, offset [tabCount]*ui.Animated
	for t := range light {
		light[t] = ui.NewAnimated(1, quick)
		offset[t] = ui.NewAnimated(0, overSpring)
	}
	turn := 0
	ui.Watch(a.tab.Get, func(now, was Tab) {
		if now == was {
			return
		}
		reverse := a.leaving.Peek() == now
		a.leaving.Set(was)
		step := float32(16)
		if now < was {
			step = -step
		}
		if !reverse {
			offset[now].Jump(step)
			if now > was {
				light[now].Jump(0)
			}
		}
		offset[now].Set(0)
		offset[was].Set(-step)
		if now > was {
			light[was].Jump(1)
			light[now].Set(1)
		} else {
			light[now].Jump(1)
			light[was].Set(0)
		}
		turn++
		mine := turn
		a.after(quick.Duration, func() {
			if mine == turn {
				a.leaving.Set(noTab)
				offset[was].Jump(0)
			}
		})
	})
	for _, t := range a.tabsShown() {
		away := func() bool { return a.tab.Get() != t }
		column(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0), s.Background(tone.Ground), ui.LiveOpacity(light[t]), ui.LivePose(ui.AnimatedPose{X: offset[t]})).
			Hidden(func() bool { return !a.draws(t) }).IgnoreInput(away).AccessHidden(away).Children(func() {
			ui.Show(a.visited[t], func() { a.region(t) })
		})
	}
}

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

const (
	pageGap    = 10
	pageRadius = 30
)

func (a *App) region(t Tab) {
	first := []func(){TabHome: a.home, TabProjects: a.projects, TabTerminal: a.terminal, TabMore: a.more}[t]
	if t == TabHome && a.terminalsOnly() {
		first = a.terminalHome
	}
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
					if r.Kind == routeTalk && a.flight.Peek() == headOf(r) {
						p.Transition(ui.PageFade)
						p.Animation(quick)
					}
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
						if now.Kind == routeThread || now.Kind == routeCheckpoints {
							mail := &a.talks[now.key()].mail
							start := mail.startList
							mail.startList = nil
							start(func() bool { return a.tab.Get() == t && p.Active() })
						}
					})
					return
				}
				p.Title(tabs[t].label)
				ui.Show(split, a.pickOne, first)
			})
		})
	})
}

func (a *App) hasList() bool { return a.wide() && a.listWidth() > 0 }

func (a *App) homeSplit() bool {
	return !a.terminalsOnly() && a.hasList() && !a.alone() && !a.besideTalk() && !a.paneAlone()
}

func (a *App) pageLeft() float32 {
	switch {
	case !a.wide():
		return 0
	case a.tab.Get() == TabHome && a.homeSplit():
		return railWidth + a.listWidth()
	}
	return railWidth
}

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

func (a *App) pageTone() s.Color {
	if a.tab.Get() == TabHome && a.homeSplit() {
		return tone.Pane
	}
	return tone.Ground
}

func (a *App) listWidth() float32 {
	l := a.lay.Get()
	if !l.First.Empty() && l.First.H > l.First.W && l.First.W > railWidth+200 {
		return l.First.W - railWidth
	}
	return max(l.List, min(l.List*a.scale(), (a.width()-railWidth)/2))
}

func (a *App) tabBar() {
	safe, named := ui.Current().SafeArea(), a.newNamed()
	fade := s.Of(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Padding(24, 12, 0, 12))
	row(fade, s.Gap(8), ui.GradientFill(ui.LinearGradient{From: tone.Ground.Alpha(0), To: tone.Ground, Angle: 180, End: 0.23}),
		s.PaddingBottom(func() float32 { return barEdge(safe.Get().Bottom) })).Children(func() {
		row(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(60), s.Align(s.Stretch), s.Padding(4), s.Radius(20), raisedStyle).Role(ui.RoleTabList).Children(func() {
			shown := a.tabsShown()
			at := ui.AnimateTo(func() float32 { return float32(slices.Index(shown, a.tab.Get())) }, rowSpring)
			row(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Stretch)).Children(func() {
				ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0), s.Width(s.Percent(100/float32(len(shown)))), s.Radius(16), s.Background(tone.Fill),
					ui.LivePose(func() s.Transform { return s.Transform{XPercent: 100 * at.Get()} }))
				for _, t := range shown {
					a.tabButton(t).Style(s.Grow(1), s.Basis(0), s.Radius(16), s.Pressed(s.Background(s.Transparent)))
				}
			})
		})
		ui.Show(a.showNew, func() {
			a.newButton().Style(s.Direction(s.Horizontal), s.MinHeight(60), s.PaddingX(16), s.Gap(8), s.Radius(20), s.Align(s.Center), raisedStyle, s.Pressed(s.Background(tone.Raised))).Children(func() {
				Icon("plus", 20, tone.Accent)
				ui.Show(named, func() { txt("New", font.Button, tone.Text) })
			})
		})
	})
}

func barEdge(inset float32) float32 {
	if runtime.GOOS == "ios" && inset > 0 {
		return 28
	}
	return inset + 12
}

func (a *App) warmFonts() {
	c := ui.Current()
	step := -1
	type warmIcon struct {
		name string
		size float32
	}
	type warmItem struct {
		draw  s.Attr
		words []string
		extra []s.Attr
		icons []warmIcon
	}
	var all []warmItem
	const common = "etaoinshrd"
	samples := []string{common + "lcumwfgypbvkxjqzTSAC", "0123456789 .,-:/?%_+'()·", common}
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
		if a.Settings().ChooseMode {
			return []warmItem{
				{draw: uiFace(font.Line, 0, base)},
				{draw: uiFace(font.Name, 0, base)},
				{draw: uiFace(font.Name, 500, base)},
				{icons: []warmIcon{{"terminal", 22}, {"keyboard", 20}, {"chevron-left", 22}, {"chevron-right", 18}}},
				{draw: s.Of(monoWarm(font.Line), s.FontWeight(600)), words: []string{"tuios pair"}},
				{draw: monoWarm(font.Line)},
				{draw: uiFace(font.Header, 0, base)},
			}
		}
		if a.terminalsOnly() {
			icons := []warmIcon{{"ellipsis", 22}, {"keyboard", 20}, {"search", 22}, {"plus", 22}, {"chevron-down", 16}, {"terminal", 22}, {"maximize-2", 20}}
			if len(a.snap.Machines) == 0 && !ui.Untrack(a.pairShows) {
				return []warmItem{{icons: icons}}
			}
			return []warmItem{
				{draw: faceAt(10), words: []string{probe}},
				{draw: uiFace(font.Small, 0, base)},
				{draw: uiFace(font.Line, 0, base)},
				{draw: uiFace(font.Header, 0, base)},
				{icons: icons},
			}
		}
		if a.reach.Peek() == reachIdle {
			samples = samples[:2]
		}
		const tab = "cv11, ss01, tnum"
		return []warmItem{
			{draw: s.Of(uiFace(font.Title, 0, base), s.LetterSpacing(-0.6)), words: []string{questionCount(1), questionCount(2), "34567890 asks"}},
			{draw: uiFace(font.Sheet, 0, base)},
			{draw: uiFace(font.Header, 0, base), extra: []s.Attr{uiFace(font.Header, 0, tab)}},
			{draw: uiFace(font.Name, 400, "")},
			{draw: uiFace(font.Body, 0, base)},
			{draw: uiFace(font.Body, 500, base)},
			{draw: monoWarm(font.Command)},
			{draw: uiFace(font.Line, 0, base), extra: []s.Attr{uiFace(font.Line, 0, tab)}},
			{draw: uiFace(font.Line, 500, base)},
			{draw: uiFace(font.Line, 600, base), extra: []s.Attr{uiFace(font.Line, 600, tab)}},
			{draw: uiFace(font.Section, 0, base), extra: []s.Attr{uiFace(font.Section, 0, tab)}},
			{draw: uiFace(font.Small, 0, base), extra: []s.Attr{uiFace(font.Small, 0, tab)}},
			{draw: uiFace(workFont, 0, base)},
			{draw: monoWarm(fontCode)},
			{draw: faceAt(10), words: []string{probe}},
			{draw: faceAt(termSize)},
			{draw: faceAt(termLarge)},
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
	revision := a.ver.Peek()
	var box ui.Element
	box = ui.Box().PassThrough(true).AccessHidden(true).Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Size(s.Px(1))).Draw(func(pt *ui.Painter, _ ui.Rect) {
		if step < 0 {
			return
		}
		i := step
		if now := a.ver.Peek(); now != revision {
			revision = now
			c.Post(func() { box.Repaint() })
			return
		}
		it, part := all[i%len(all)], i/len(all)
		pt.Clip(ui.Rect{X: 0, Y: 0, W: 1, H: 1}, 0, func() {
			ink := tone.Text
			if len(it.icons) > 0 {
				for _, icn := range it.icons {
					if ic := icon(icn.name); ic != nil {
						pt.Icon(ic, ui.Rect{X: 50, Y: 50, W: icn.size, H: icn.size}, ink)
					}
				}
				return
			}
			sample := samples[part]
			if part < len(it.words) {
				sample = it.words[part]
			}
			l := pt.ShapeText(sample, it.draw, 0)
			if sample == common {
				for i := 1; i < 4; i++ {
					pt.Text(l, 50+float32(i)/(4*pt.Scale()), 0, ink)
				}
				return
			}
			pt.Text(l, 50, 0, ink)
			if part != 1 {
				return
			}
			for _, ex := range it.extra {
				le := pt.ShapeText("0123456789", ex, 0)
				pt.Text(le, 50, 0, ink)
			}
		})
		step++
		for step >= len(all) && step < len(all)*len(samples) && len(all[step%len(all)].icons) > 0 {
			step++
		}
		if step == len(all)*len(samples) {
			step, all = -1, nil
			return
		}
		c.Post(func() { box.Repaint() })
	})
	ui.OnCleanup(c.After(waitsAfter, func() {
		all = build()
		revision = a.ver.Peek()
		step = 0
		box.Repaint()
	}))
}

const newRoom = 380

func (a *App) newNamed() func() bool {
	size := ui.Current().Size()
	return func() bool { return a.scale() < largeText && size.Get().Width >= newRoom*a.scale() }
}

func (a *App) newButton() ui.Element {
	if a.terminalsOnly() {
		return tap("New terminal", func() { a.newProject("") }).Disabled(func() bool { return !a.canStart() })
	}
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

const tabWords = 4.1

func (a *App) tabButton(t Tab) ui.Element {
	color := func() s.Color {
		if a.tab.Get() == t {
			return tone.Accent
		}
		return tone.Text2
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
		ui.Icon(icon(tabs[t].icon)).Style(s.Size(s.Px(22)), s.TextColor(color), ui.Animate(colorMove))
		ui.Text(tabs[t].label).Style(face(font.Tab), s.TextColor(color), ui.Animate(colorMove), s.NoWrap(true), s.FontSize(func() float32 {
			if w := wide.Get().Width; w > 0 {
				return min(size(), (w-4)/tabWords)
			}
			return size()
		}))
	})
}

func (a *App) rail() {
	column(s.Width(railWidth), s.NoShrink(true), s.PaddingTop(20), s.Gap(4), s.Align(s.Center)).Children(func() {
		ui.Show(a.showNew, func() {
			a.newButton().Style(s.Direction(s.Vertical), s.Gap(6), s.Width(72), s.Align(s.Center), s.Radius(20), s.Padding(4, 0, 6, 0)).Children(func() {
				ui.Box().Style(s.Size(s.Px(54)), s.Radius(19), raisedStyle, s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					Icon("plus", 24, tone.Accent)
				})
				txt("New", font.Tab, tone.Text)
			})
			ui.Box().Style(s.Height(16), s.NoShrink(true))
		})
		for _, t := range a.tabsShown() {
			a.tabButton(t).Style(s.Width(72), s.MinHeight(60), s.Radius(16), s.Background(func() s.Color {
				if a.tab.Get() == t {
					return tone.Fill
				}
				return s.Transparent
			}))
		}
	})
}

func (a *App) showNew() bool {
	a.on()
	if a.terminalsOnly() {
		return slices.ContainsFunc(a.snap.Machines, func(m Machine) bool {
			return len(m.State.Sessions) > 0 || m.Name == a.known.last.Machine && a.known.last.Session != "" && (!m.Up() || !m.State.Fresh())
		})
	}
	return a.canStart()
}

func (a *App) canStart() bool {
	a.on()
	if a.terminalsOnly() {
		return slices.ContainsFunc(a.snap.Machines, func(m Machine) bool { return m.Up() })
	}
	for _, m := range a.snap.Machines {
		if m.Up() || len(m.State.Sessions) > 0 {
			return true
		}
	}
	return false
}

type mainHead struct {
	title, sub    func() string
	refresh       bool
	buttons, foot func()
	noSearch      bool
}

func (a *App) main(title, sub func() string, refresh bool, content func()) {
	a.mainWith(mainHead{title: title, sub: sub, refresh: refresh}, content)
}

func (a *App) mainWith(h mainHead, content func()) {
	a.scrollOver(h.refresh, h.foot, func() {
		titleSize := textSize(font.Title)
		row(s.Wrap(true), s.Justify(s.End), s.Padding(16, 0, 8, 0), s.MarginRight(func() float32 { return 11*min(max(a.scale(), 1), 1.5) - 24 }), s.MinHeight(72)).Children(func() {
			column(s.Grow(1), s.Basis(func() s.Length { return s.Px(min(5, 0.6*float32(len([]rune(h.title())))) * titleSize()) }), s.MinWidth(0), s.Gap(2)).Children(func() {
				txt(h.title, font.Title, tone.Text).Role(ui.RoleHeading).Style(s.LetterSpacing(-0.6))
				if h.sub != nil {
					ui.Show(func() bool { return h.sub() != "" }, func() { txt(h.sub, font.Line, tone.Text2) })
				}
			})
			row(s.NoShrink(true)).Children(func() {
				if h.buttons != nil {
					h.buttons()
				}
				if !h.noSearch {
					iconButton("search", "Search", func() { a.Open(Route{Kind: routeActions, Title: "All actions"}, false) })
				}
			})
		})
		content()
	})
}

func (a *App) sub(title func() string, content func(), heading ...s.Attr) {
	row(s.Gap(4), s.MinHeight(56), s.NoShrink(true), s.Padding(4, margin, 4, 8)).Children(func() {
		tap("Back", func() { a.back() }).Style(s.Size(s.Px(48)), s.Radius(24), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			Icon("chevron-left", 22, tone.Text)
		})
		line(title, font.Header, tone.Text).Role(ui.RoleHeading).Style(s.Grow(1), s.Basis(0)).Style(heading...)
	})
	a.scroll(false, content)
}

func (a *App) scroll(refresh bool, content func()) { a.scrollOver(refresh, nil, content) }

func (a *App) scrollOver(refresh bool, foot, content func()) {
	view := ui.ScrollView().Style(s.Grow(1), s.Basis(0), columnStyle).KeyboardDismiss()
	a.pageEdges(view, transientScroll(view, false))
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

func (a *App) lowerEdge(content func()) {
	column(s.NoShrink(true), s.PaddingX(margin), s.PaddingBottom(func() float32 { return a.footRoom(12) })).Children(func() {
		ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(-24), s.Height(24), ui.GradientFill(ui.LinearGradient{From: tone.Ground.Alpha(0), To: tone.Ground, Angle: 180})).IgnoreInput(true)
		content()
	})
}

func (a *App) pinned() bool { return !a.wide() || a.keyboardUp() }

func (a *App) mainAtEdge(foot func()) {
	ui.Show(a.pinned, func() { a.edgeButton(foot) })
}

func (a *App) edgeButton(foot func()) {
	a.lowerEdge(func() {
		el := column(s.PaddingTop(8), s.Width(s.Fill), s.MaxWidth(readWidth), s.AlignSelf(s.Center))
		a.footed(el)
		el.Children(foot)
	})
}

func overEdge(inset float32) float32 {
	if inset >= keyboardRoom {
		return inset + 1
	}
	return inset
}

func (a *App) footRoom(least float32) float32 {
	if a.showsTabs() {
		return barRoom
	}
	return least
}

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

func (a *App) pickOne() {
	ui.DynamicOn(a.first.Get, func(key string) {
		for _, r := range questions(a.inbox.Peek()) {
			if r.Key() == key {
				column(s.Grow(1), s.Basis(0), s.MinHeight(0), ui.Animate(answerSwap), s.Enter(s.Opacity(0), s.Y(12)), s.Exit(s.Opacity(0), s.Y(-12))).Children(func() { a.itemPage(itemRoute(r)) })
				return
			}
		}
		a.pickHint()
	})
}

func (a *App) pickHint() {
	ui.DynamicOn(func() entry {
		b := a.inbox.Get()
		for _, rows := range [][]Row{b.Done, b.Working, b.Ready} {
			if len(rows) > 0 {
				e := entryOf(rows[0])
				if e.to.Kind == routeTalk {
					return e
				}
			}
		}
		return entry{}
	}, func(e entry) {
		column(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(24), s.Gap(12)).Children(func() {
			if e.key == "" {
				txt("Open an agent to read its conversation.", font.Body, tone.Text2).Style(s.TextAlign(s.Center))
				return
			}
			tile(e.harness, 48, e.lamp, tone.Pane)
			txt(e.name, font.Sheet, tone.Text).Style(s.TextAlign(s.Center), s.MaxLines(2))
			txt(e.where, font.Line, tone.Text2).Style(s.TextAlign(s.Center), s.MaxLines(2))
			if e.words != "" {
				txt(e.words, font.Body, tone.Text).Style(s.TextAlign(s.Center), s.MaxWidth(420), s.MaxLines(3))
			}
			button("Open conversation", lookMain, func() { a.Open(e.to, true) }).PressKey(func() string { return e.key })
		})
	})
}
