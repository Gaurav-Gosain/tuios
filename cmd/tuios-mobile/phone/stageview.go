package phone

import (
	"slices"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/arrange"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type stagePart struct {
	a          *App
	st         *stage
	view       *ui.Memo[stageView]
	live, drag *ui.Signal[uint64]
	moving     *ui.Signal[bool]
	slide      *slide
	body       ui.Element
	tabs       map[int]ui.Element
	heads      map[string]ui.Element
}

func bump(sig *ui.Signal[uint64]) { sig.Update(func(n uint64) uint64 { return n + 1 }) }

func (p *stagePart) phone() bool { return p.a.lay.Get().Panes == 1 }

func menuOf(name, label string, build func(m *ui.Menu)) ui.Element {
	return opens(iconButton(name, label, nil), build)
}

func opens(el ui.Element, build func(m *ui.Menu)) ui.Element {
	return el.PopoverMenuButton(func(m *ui.Menu) {
		menuLook(m)
		build(m)
	}, ui.PopoverMenuButtonOptions{Placement: ui.Placement{EdgeMargin: liftEdge}})
}

func (p *stagePart) bar(root bool) {
	a, st := p.a, p.st
	name := func() string {
		a.on()
		return st.at.Session
	}
	row(s.Gap(8), s.NoShrink(true), s.MinHeight(56), s.Padding(4, 8)).Children(func() {
		ui.Show(func() bool { return !root || p.phone() }, func() {
			tap("Back", func() { a.back() }).Style(s.Size(s.Px(48)), s.Radius(24), s.MarginRight(-8), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				Icon("chevron-left", 22, tone.Text)
			})
		})
		row(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(12)).Children(func() {
			opens(tap(func() string { return "Other terminals, " + name() }, nil), p.sessionsMenu).Style(s.MinWidth(0), s.NoShrink(false), s.Shrink(1), s.MinHeight(48), s.Direction(s.Vertical), s.Align(s.Stretch), s.Justify(s.Center), s.Radius(14), s.PaddingX(8)).Children(func() {
				row(s.Gap(5), s.MinWidth(0)).Children(func() {
					line(name, font.Header, tone.Text).Style(s.SingleLine(true), s.MaxLines(1), s.Shrink(1), s.MinWidth(0))
					Icon("chevron-down", 16, tone.Text3)
				})
				line(func() string {
					a.on()
					if words := p.lost(); words != "" {
						return words
					}
					if v := p.view.Get(); p.phone() && len(v.spaces) > 1 {
						return meta(p.spaceName(v.space), st.at.Machine)
					}
					return st.at.Machine
				}, font.Small, tone.Text2)
			})
			ui.Show(func() bool { return !p.phone() && len(p.view.Get().spaces) > 1 }, p.workspaces)
		})
		ui.Show(p.phone, func() {
			iconButton("plus", "New pane", func() { a.newPane(st.at) }).Disabled(func() bool { a.on(); return !a.mayOpen(st.at.Machine) })
		})
		menuOf("ellipsis", "Project menu", func(m *ui.Menu) {
			v := p.view.Peek()
			a.limits(m, st.at.Machine)
			if v.pane != "" && ui.Untrack(p.phone) {
				p.paneItems(m, v.pane, true)
				m.Separator()
			}
			p.projectItems(m)
		})
	})
}

func (p *stagePart) lost() string {
	open := p.a.openOf(p.st.route(p.view.Get().pane))
	if open == nil {
		return ""
	}
	switch h := open.state.Get(); {
	case h.err != Offline:
		return ""
	case h.waiting > 0:
		return Offline + " Keys wait."
	}
	return Offline + " Retrying."
}

func (p *stagePart) spaceName(n int) string {
	switch {
	case p.st.names[n] != "":
		return p.st.names[n]
	case p.st.scratch(n):
		return "Scratch"
	}
	return "Workspace " + itoa(n)
}

func (st *stage) scratch(n int) bool {
	return slices.ContainsFunc(st.ws, func(w dc.WindowRow) bool { return w.Workspace == n && w.Scratch })
}

func (p *stagePart) sessionsMenu(m *ui.Menu) {
	a := p.a
	at := p.st.at
	many := len(a.snap.Machines) > 1
	add := func(machine, name string) *ui.MenuItem {
		it := m.Item(name)
		if many {
			it.Subtitle(machine)
		}
		return it
	}
	add(at.Machine, at.Session).Checked(true)
	for _, mc := range a.snap.Machines {
		if !mc.Up() {
			m.Item(awayWords(mc)).Disabled(true)
			continue
		}
		for _, ss := range mc.State.Sessions {
			if mc.Name == at.Machine && ss.Name == at.Session {
				continue
			}
			add(mc.Name, ss.Name).OnClick(func() {
				a.showSession(Route{Kind: routeSession, Machine: mc.Name, Session: ss.Name, Title: ss.Name})
			})
		}
	}
	m.Separator()
	m.Item("New terminal").OnClick(func() { a.newProject("") })
}

func (a *App) showSession(r Route) {
	if _, over := a.peekTop(); over {
		a.Open(r, true)
		return
	}
	a.change(func() { a.usedNow(r) })
	a.look()
}

func (a *App) limits(m *ui.Menu, machine string) {
	g := a.lastGrantOf(machine, "write", "open")
	if len(g.Missing) == 0 {
		return
	}
	words := "This device may not start programs"
	if a.viewOnly(machine) {
		words = onlyLook
	}
	m.Item(words).Trailing("Allow").OnClick(func() { a.offerAccess(machine, g) })
	m.Separator()
}

func (a *App) mayOpen(machine string) bool { return len(a.lastGrantOf(machine, "open").Missing) == 0 }

func (p *stagePart) projectItems(m *ui.Menu) {
	a, r := p.a, p.st.at
	look, start, t := a.viewOnly(r.Machine), a.mayOpen(r.Machine), a.stageTarget(p.st, "")
	open := func(kind routeKind) func() {
		return func() { a.Open(Route{Kind: kind, Machine: r.Machine, Session: r.Session, Title: r.Session}, false) }
	}
	m.Item("New pane").Disabled(!start).OnClick(func() { a.newPane(r) })
	m.Item("New workspace").Disabled(!start).OnClick(func() { a.newSpace(p.st) })
	m.Item("Start an agent").Disabled(!start).OnClick(func() { a.startIn(r) })
	m.Item("Files").OnClick(open(routeFiles))
	if a.canPreview() {
		m.Item("Preview").OnClick(open(routePreview))
	}
	m.Separator()
	m.Item("Rename the project").Disabled(look).OnClick(func() { a.renameSession(t) })
	m.Item("End the project").Danger().Disabled(look).OnClick(func() { a.endSession(t) })
}

func (p *stagePart) splitItems(m *ui.Menu, id string) {
	r, start, narrow := p.st.route(id), p.a.mayOpen(p.st.at.Machine), ui.Untrack(p.phone)
	for _, side := range []struct {
		words string
		to    arrange.Side
	}{{"Split right", arrange.Right}, {"Split down", arrange.Down}} {
		it := m.Item(side.words).Disabled(!start).OnClick(func() { p.a.splitPane(r, side.to) })
		if narrow {
			it.Subtitle("You see it on a wide screen")
		}
	}
}

func (p *stagePart) paneItems(m *ui.Menu, id string, split bool) {
	a, st := p.a, p.st
	r, v := st.route(id), p.view.Peek()
	look := a.viewOnly(r.Machine)
	a.terminalItems(m, r)
	m.Separator()
	m.Item("Rename the pane").Disabled(look).OnClick(func() { a.renamePane(r) })
	if split {
		m.Submenu("Split", func(m *ui.Menu) { p.splitItems(m, id) })
	}
	f, pane := a.field(st, v, true), a.moved(st, id)
	places := f.Choices(pane)
	if len(places) > 0 && ui.Untrack(p.phone) {
		m.Item("Move the pane").Disabled(look).OnClick(func() { p.moving.Set(true) })
	} else if len(places) > 0 {
		m.Submenu("Move the pane", func(m *ui.Menu) {
			last := places[0]
			for _, t := range places {
				if t.Kind > arrange.Beside && t.Kind != last.Kind || t.Kind <= arrange.Beside && t.Pane != last.Pane {
					m.Separator()
				}
				last = t
				m.Item(p.words(t)).OnClick(func() { a.movePane(st, f, pane, t) })
			}
		}).Disabled(look)
	}
	m.Item("Close the pane").Danger().Disabled(look).OnClick(func() { a.closePane(r) })
}

func (p *stagePart) places() {
	a, st := p.a, p.st
	ui.DynamicOn(p.moving.Get, func(on bool) {
		if !on {
			return
		}
		f, pane := a.field(st, p.view.Peek(), true), a.moved(st, p.view.Peek().pane)
		card(func() {
			for i, t := range f.Choices(pane) {
				item{Icon: moveIcon(t), Name: fixed(p.words(t)), First: i == 0, NoChevron: true, Tap: func() {
					p.moving.Set(false)
					a.movePane(st, f, pane, t)
				}}.show()
			}
		})
	})
}

func moveIcon(t arrange.Target) string {
	switch {
	case t.Kind == arrange.ToSession:
		return "folder"
	case t.Kind == arrange.ToWorkspace:
		return "layers"
	case t.Kind == arrange.Swap:
		return "refresh-cw"
	}
	return map[arrange.Side]string{arrange.Left: "arrow-left", arrange.Right: "arrow-right", arrange.Up: "arrow-up", arrange.Down: "arrow-down"}[t.Side]
}

func (p *stagePart) words(t arrange.Target) string {
	if t.Kind == arrange.ToWorkspace {
		return "Move to " + p.spaceName(t.Workspace)
	}
	return t.Text(func(id string) string { return p.a.paneName(p.st.route(id)) })
}

func chip(label func() string, on func() bool, fn func()) ui.Element {
	el := tap(label, fn).AccessSelected(on).KeepFocus().Style(tabFace(on), s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.PaddingX(16))
	inSight(el, on)
	return el
}

var tabStyle = s.Of(s.Background(tone.Raised), s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: tone.Shadow}, s.BoxShadow{Y: 1, Color: tone.Edge, Inset: true}))

func tabFace(on func() bool) s.Attr {
	return s.Of(s.NoShrink(true), s.Radius(15), s.Dynamic(func() s.Attr {
		if on() {
			return tabStyle
		}
		return s.Background(s.Transparent)
	}))
}

func tabInk(on func() bool) func() s.Color {
	return func() s.Color {
		if on() {
			return tone.Text
		}
		return tone.Text2
	}
}

func inSight(el ui.Element, on func() bool) {
	ui.Watch(on, func(now, _ bool) {
		if now {
			ui.AfterFrame(func() { el.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true}) })
		}
	})
}

func tabRow(ground s.Color, tabs func(), attrs ...s.Attr) ui.Element {
	at := ui.NewScrollState()
	return ui.Box().Style(columnStyle, s.MinWidth(0), s.Position(s.Relative), s.Overflow(s.Clip)).Style(attrs...).Children(func() {
		ui.Row().Style(s.Overflow(s.ScrollX), s.Align(s.Center), s.Gap(4), s.Padding(4)).Scrollbars(false).TrackScroll(at).Children(tabs)
		fade := func(side s.Attr, from, to s.Color) {
			ui.Box().PassThrough(true).Style(s.Position(s.Absolute), side, s.Top(0), s.Bottom(0), s.Width(20), ui.GradientFill(ui.LinearGradient{From: from, To: to, Angle: 90}))
		}
		ui.Show(func() bool { return at.X() > 1 }, func() { fade(s.Left(0), ground, ground.Alpha(0)) })
		ui.Show(func() bool { return at.MaxX() > at.X()+1 }, func() { fade(s.Right(0), ground.Alpha(0), ground) })
	})
}

func (p *stagePart) workspaces() {
	spaces := ui.NewMemoFunc(func() []int { return p.view.Get().spaces }, slices.Equal)
	tabRow(tone.Ground, func() {
		ui.For(spaces, func(n int) int { return n }, func(n int) {
			name := func() string {
				p.a.on()
				return p.spaceName(n)
			}
			on := func() bool { return p.view.Get().space == n }
			waits := func() bool {
				p.a.on()
				return !on() && slices.ContainsFunc(p.st.ws, func(w dc.WindowRow) bool { return w.Workspace == n && p.a.paneRow(p.st.route(w.ID)).Item != nil })
			}
			p.tabs[n] = chip(func() string { return needsWords(name(), waits()) }, on, func() { p.showSpace(n) }).Children(func() {
				ui.Show(waits, needDot)
				line(name, font.Name, tone.Text).Style(s.TextColor(tabInk(on)))
			})
			p.a.onHoldNow(p.tabs[n], name, func() {
				row(s.Justify(s.Center), s.Padding(12, 14)).Children(func() { line(name, font.Name, tone.Text) })
			}, func() []act {
				if p.a.viewOnly(p.st.at.Machine) {
					return nil
				}
				return []act{{icon: "pencil", name: "Rename the workspace", run: func() { p.a.renameSpace(p.st, n, p.spaceName(n)) }}}
			})
			ui.OnCleanup(func() { delete(p.tabs, n) })
		})
		tap("New workspace", func() { p.a.newSpace(p.st) }).KeepFocus().Style(s.Radius(15), s.Align(s.Center), s.Justify(s.Center)).Children(func() { Icon("plus", 20, tone.Text2) }).
			Disabled(func() bool { return !p.a.mayOpen(p.st.at.Machine) })
	}, s.Shrink(1), s.Radius(19), s.Background(tone.Fill))
}

func needsWords(name string, waits bool) string {
	if waits {
		return name + ", needs you"
	}
	return name
}

func (p *stagePart) showSpace(n int) {
	a, st := p.a, p.st
	ws := a.panes(st)
	id := st.last[n]
	for _, w := range ws {
		if w.Workspace == n && (!has(ws, id) || a.workspaceOf(st, id) != n) {
			id = w.ID
		}
	}
	a.change(func() {
		st.enlarged = false
		a.choose(st, id)
		a.known.rev++
	})
}

func (a *App) workspaceOf(st *stage, id string) int {
	for _, w := range st.ws {
		if w.ID == id {
			return w.Workspace
		}
	}
	return 0
}

func (p *stagePart) paneChip(id string, close bool) {
	a, st := p.a, p.st
	name := func() string {
		a.on()
		return a.paneName(st.route(id))
	}
	waits := func() bool {
		a.on()
		return a.paneRow(st.route(id)).Item != nil
	}
	label, scale := func() string { return needsWords(name(), waits()) }, textScale()
	on := func() bool { return p.view.Get().pane == id }
	face := func() {
		ui.Show(waits, needDot)
		named(name, font.Name, tone.Text).Style(s.TextColor(tabInk(on)), s.MaxWidth(func() s.Length { return s.Px(150 * scale()) }))
	}
	hold := func(el ui.Element) {
		a.onHoldNow(el, name, func() { row(s.Gap(8), s.Justify(s.Center), s.Padding(12, 14)).Children(face) }, func() []act { return p.paneActs(id) })
	}
	if !close {
		el := chip(label, on, func() { a.choosePane(st.route(id)) })
		el.Children(face)
		hold(el)
		return
	}
	el := row(tabFace(on), s.MinHeight(touch))
	hold(el)
	el.Children(func() {
		tap(label, func() { a.choosePane(st.route(id)) }).AccessSelected(on).KeepFocus().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Radius(15), s.PaddingLeft(16), s.PaddingRight(func() float32 {
			if on() {
				return 4
			}
			return 16
		})).Children(face)
		ui.Show(on, func() {
			tap(func() string { return "Close " + name() }, func() { a.closePane(st.route(id)) }).KeepFocus().Style(s.Radius(15), s.Align(s.Center), s.Justify(s.Center)).Children(func() { Icon("x", 17, tone.Text2) })
		})
	})
	inSight(el, on)
}

func (p *stagePart) paneActs(id string) []act {
	a, r := p.a, p.st.route(id)
	at := a.paneRow(r)
	var out []act
	if at.Item != nil {
		out = append(out, act{icon: "circle-alert", name: "Open the question", run: func() { a.Open(itemRoute(at), false) }})
	}
	if h := at.Harness(); h != "" {
		out = append(out, act{icon: "message-square", name: "Open the conversation", run: func() { a.openTalkOf(r, h) }})
	}
	out = append(out, act{icon: "copy", name: "Copy the name", run: func() { a.copy(a.paneName(r)) }})
	if a.viewOnly(r.Machine) {
		return out
	}
	out = append(out, act{icon: "pencil", name: "Rename the pane", run: func() { a.renamePane(r) }})
	if len(a.field(p.st, p.view.Peek(), true).Choices(a.moved(p.st, id))) > 0 {
		out = append(out, act{icon: "layers", name: "Move the pane", run: func() {
			a.choosePane(r)
			p.moving.Set(true)
		}})
	}
	return append(out, act{icon: "x", name: "Close the pane", danger: true, run: func() { a.closePane(r) }})
}

func (p *stagePart) strip() {
	a, st := p.a, p.st
	ids := ui.NewMemoFunc(func() []string {
		a.on()
		var out []string
		for _, w := range a.panes(st) {
			out = append(out, w.ID)
		}
		return out
	}, slices.Equal)
	ui.Show(func() bool { return len(ids.Get()) > 1 }, func() {
		tabRow(tone.Ground, func() {
			ui.For(ids, func(id string) string { return id }, func(id string) { p.paneChip(id, true) })
		}, s.NoShrink(true), s.MinHeight(56), s.PaddingX(8))
	})
}

func (p *stagePart) hiddenPanes() {
	ids := ui.NewMemoFunc(func() []string { return p.view.Get().hidden }, slices.Equal)
	ui.Show(func() bool { return len(ids.Get()) > 0 }, func() {
		tabRow(tone.Ground, func() {
			ui.For(ids, func(id string) string { return id }, func(id string) { p.paneChip(id, false) })
		}, s.NoShrink(true), s.MinHeight(52), s.Padding(0, 10, 6, 10))
	})
}

func (p *stagePart) empty() {
	a, r := p.a, p.st.at
	column(s.Grow(1), s.Padding(0, margin), s.MaxWidth(440+2*margin)).Children(func() {
		a.emptyWords("No terminal is open here", "Open one, or start an agent in this project.")
		column(s.PaddingTop(24), s.Gap(10)).Children(func() {
			button("Open a terminal", lookMain, func() { a.newPane(r) })
			button("Start an agent", lookPlain, func() { a.startIn(r) })
		})
	})
}

func (p *stagePart) stage() {
	ids := ui.NewMemoFunc(func() []string { return p.view.Get().panes() }, slices.Equal)
	frames := ui.NewMemo(func() *map[string]arrange.Rect {
		v := p.view.Get()
		f := v.tree.Frames(v.box)
		return &f
	})
	ui.For(ids, func(id string) string { return id }, func(id string) {
		p.pane(id, func() arrange.Rect { return (*frames.Get())[id] })
	})
	p.borders()
	p.preview()
}

func spot(at func() arrange.Rect) s.Attr {
	return s.Of(s.Position(s.Absolute), s.Left(func() float32 { return at().X }), s.Top(func() float32 { return at().Y }),
		s.Width(func() s.Length { return s.Px(at().W) }), s.Height(func() s.Length { return s.Px(at().H) }))
}

const (
	stepsBack = 0.7
	splitRoom = 320
)

func (p *stagePart) frameOf(id string) (arrange.Rect, bool) {
	v := p.view.Get()
	r, ok := v.tree.Frames(v.box)[id]
	return r, ok
}

// underStrips is where the content of the chosen pane starts: under its title and
// under lines such as the one of unsent text.
func (p *stagePart) underStrips() float32 {
	v := p.view.Get()
	h := p.a.stripsOver(p.st.route(v.pane)) + v.tree.Frames(v.box)[v.pane].Y
	if head, ok := p.heads[v.pane]; ok && !p.phone() && !p.a.tightTyping() {
		h += head.Size().Get().Height
	}
	return h
}

func (p *stagePart) pane(id string, at func() arrange.Rect) {
	a, st := p.a, p.st
	chosen := func() bool { return p.view.Get().pane == id }
	bare := func() bool { return p.phone() || a.tightTyping() }
	paneTop := func() float32 {
		if a.tightTyping() {
			return 0
		}
		return appui.PaneRadius
	}
	box := column(spot(at), s.Overflow(s.Clip), s.Background(tone.Pane), s.Dynamic(func() s.Attr {
		if bare() {
			return s.Radius(paneTop(), paneTop(), 0, 0)
		}
		return s.Radius(appui.PaneRadius)
	}), s.Dynamic(func() s.Attr {
		p.live.Get()
		if st.pull != nil || p.slide.on.Get() {
			return ui.Animate(nil)
		}
		return ui.Animate(placeMove)
	}), s.Enter(s.Opacity(0), s.Scale(0.96)), s.Exit(s.Opacity(0), s.Scale(0.96)), s.Opacity(func() float32 {
		p.drag.Get()
		if d := st.drag; d != nil && d.Live && d.Pane.ID == id {
			return 0.45
		}
		if !chosen() && !bare() {
			return stepsBack
		}
		return 1
	})).Children(func() {
		ui.Show(func() bool { return !bare() }, func() { p.title(id, at) })
		a.paneView(st.route(id), chosen, func() bool { return p.phone() || !p.view.Get().many }).Style(s.Grow(1), s.Basis(0), s.MinHeight(0))
	})
	if v := a.viewIn(st.route(id)); v != nil {
		v.ahead = func() (float32, float32) {
			to, now := ui.Untrack(at), box.LayoutBounds()
			return to.W - now.W, to.H - now.H
		}
		v.slides = p.slide.on.Peek
		ui.Watch(p.slide.on.Get, func(on, was bool) {
			if was && !on {
				v.box.Repaint()
			}
		})
	}
}

func (p *stagePart) title(id string, at func() arrange.Rect) {
	a, st, scale := p.a, p.st, textScale()
	name := func() string {
		a.on()
		return a.paneName(st.route(id))
	}
	roomy := func(w float32) bool { return at().W >= w*max(1, scale()) }
	act := func(icon, label func() string, fn func()) ui.Element {
		return tap(label, fn).KeepFocus().Style(s.Size(s.Px(touch)), s.Radius(controlRadius), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.DynamicOn(icon, func(n string) { Icon(n, 19, tone.Text2) })
		})
	}
	alone := func() bool { return p.view.Get().single }
	type face struct {
		harness string
		lamp    lamp
	}
	p.heads[id] = row(s.MinHeight(titleHeight), s.NoShrink(true), s.Gap(2), s.Padding(2, 6, 0, 6)).Children(func() {
		p.handle(opens(tap(func() string { return "Menu of " + name() }, nil), func(m *ui.Menu) {
			a.limits(m, st.at.Machine)
			p.paneItems(m, id, !roomy(splitRoom))
		}), id).
			Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Start), s.Gap(9), s.Grow(1), s.Basis(0), s.MinWidth(0), s.Padding(4, 8), s.Radius(14), s.Cursor(s.CursorGrab)).Children(func() {
			ui.DynamicOn(func() face {
				a.on()
				r := a.paneRow(st.route(id))
				f := face{harness: r.Harness()}
				if r.Agent != nil || r.Item != nil {
					f.lamp = lampOf(r)
				}
				return f
			}, func(f face) { tile(f.harness, 20, f.lamp, tone.Pane) })
			line(name, font.Name, tone.Text).Style(s.SingleLine(true), s.MaxLines(1), s.Shrink(1), s.MinWidth(0))
			Icon("chevron-down", 16, tone.Text3)
			ui.Show(func() bool { return roomy(titleRoom) }, func() {
				line(func() string {
					a.on()
					a.clock.Get()
					return a.paneNote(st, id)
				}, font.Small, tone.Text3).Style(s.Shrink(1), s.MinWidth(0), s.PaddingLeft(4))
			})
		})
		ui.Show(func() bool { return roomy(splitRoom) }, func() {
			opens(act(fixed("columns-2"), func() string { return "Split " + name() }, nil), func(m *ui.Menu) {
				a.limits(m, st.at.Machine)
				p.splitItems(m, id)
			})
		})
		ui.Show(func() bool { return p.view.Get().many }, func() {
			act(func() string {
				if alone() {
					return "minimize-2"
				}
				return "maximize-2"
			}, func() string {
				if alone() {
					return "Show all panes"
				}
				return "Enlarge " + name()
			}, func() { a.enlargePane(st.route(id)) })
		})
		act(fixed("x"), func() string { return "Close " + name() }, func() { a.closePane(st.route(id)) })
	})
	ui.OnCleanup(func() { delete(p.heads, id) })
}

func (p *stagePart) at(e ui.PointerEvent) arrange.Point {
	b := p.body.LayoutBounds()
	return arrange.Point{X: e.Window.X - b.X, Y: e.Window.Y - b.Y}
}

func (p *stagePart) handle(el ui.Element, id string) ui.Element {
	a, st := p.a, p.st
	return el.OnPointer(func(e ui.PointerEvent) {
		switch e.Kind {
		case ui.PointerPress:
			if e.Button != 0 || a.viewOnly(st.at.Machine) {
				return
			}
			v := p.view.Peek()
			f := a.field(st, v, false)
			b := p.body.LayoutBounds()
			for i := range f.Zones {
				if tab, ok := p.tabs[f.Zones[i].Workspace]; ok {
					r := tab.Bounds()
					f.Zones[i].Rect = arrange.Rect{X: r.X - b.X, Y: r.Y - b.Y, W: r.W, H: r.H}
				}
			}
			st.drag = arrange.Grab(a.moved(st, id), f, p.at(e))
		case ui.PointerMove:
			if st.drag == nil {
				return
			}
			st.finger = p.at(e)
			st.drag.Move(st.finger)
			if st.drag.Live {
				bump(p.drag)
			}
		case ui.PointerRelease, ui.PointerCancel:
			d := st.drag
			st.drag = nil
			bump(p.drag)
			if d != nil && d.Live && e.Kind == ui.PointerRelease {
				a.movePane(st, d.Field, d.Pane, d.Over)
				if d.Over.Why != "" {
					a.say(d.Over.Why, nil)
				}
			}
		}
	})
}

type dragged struct {
	name, words string
	to          arrange.Rect
	drop        bool
	x, y        float32
}

func (p *stagePart) preview() {
	a, st := p.a, p.st
	now := ui.NewMemo(func() dragged {
		p.drag.Get()
		d := st.drag
		if d == nil || !d.Live {
			return dragged{}
		}
		out := dragged{name: a.paneName(st.route(d.Pane.ID)), words: p.words(d.Over), x: st.finger.X, y: st.finger.Y}
		if out.words == "" {
			out.words = "Move it over another pane"
		}
		out.to, out.drop = d.Preview()
		return out
	})
	ui.Show(func() bool { return now.Get().drop }, func() {
		ui.Box().IgnoreInput(true).Style(spot(func() arrange.Rect { return now.Get().to }), s.ZIndex(2), s.Radius(appui.PaneRadius), s.BorderWidth(2), s.BorderColor(tone.Accent), s.Background(tone.Accent.Alpha(0.18)),
			ui.Animate(placeMove))
	})
	ui.Show(func() bool { return now.Get().name != "" }, func() {
		column(s.Position(s.Absolute), s.ZIndex(3), s.Left(func() float32 { return max(0, now.Get().x-110) }), s.Top(func() float32 { return now.Get().y - 84 }), s.Width(220), s.Padding(10, 14), s.Gap(1), s.Radius(16), s.Background(tone.PrimBg)).IgnoreInput(true).Role(ui.RoleStatus).Children(func() {
			line(func() string { return now.Get().name }, font.Name, tone.PrimFg)
			txt(func() string { return now.Get().words }, font.Small, tone.PrimFg).Style(s.MaxLines(2))
		})
	})
}

func (p *stagePart) borders() {
	a, st := p.a, p.st
	count := ui.NewMemoFunc(func() []int {
		v := p.view.Get()
		n := 0
		if v.own && !v.single && a.lay.Get().Resize {
			n = len(v.tree.Leaves()) - 1
		}
		out := make([]int, max(0, n))
		for i := range out {
			out[i] = i
		}
		return out
	}, slices.Equal)
	grips := ui.NewMemo(func() *[]arrange.Grip {
		v := p.view.Get()
		g := v.tree.Grips(v.box)
		return &g
	})
	ui.For(count, func(i int) int { return i }, func(i int) {
		grip := func() arrange.Grip {
			if g := *grips.Get(); i < len(g) {
				return g[i]
			}
			return arrange.Grip{Split: &Tree{}}
		}
		held := func() bool {
			p.live.Get()
			return st.pull != nil && st.pull.Grip.Split == grip().Split
		}
		ui.Box().Label("Border").Style(spot(func() arrange.Rect { return grip().Touch }), s.ZIndex(1), s.Cursor(func() s.CursorShape {
			if grip().Split.Row {
				return s.CursorResizeColumn
			}
			return s.CursorResizeRow
		})).HitTest(func(x, y float32, r ui.Rect) bool { return p.free(ui.Untrack(grip), x-r.X, y-r.Y) }).OnPointer(func(e ui.PointerEvent) { p.pull(ui.Untrack(grip), e) })
		ui.Box().IgnoreInput(true).Style(spot(func() arrange.Rect {
			l, long := grip().Line, float32(36)
			if held() {
				long = 56
			}
			if grip().Split.Row {
				return arrange.Rect{X: l.X + 2, Y: l.Y + (l.H-long)/2, W: 4, H: long}
			}
			return arrange.Rect{X: l.X + (l.W-long)/2, Y: l.Y + 2, W: long, H: 4}
		}), s.ZIndex(1), s.Radius(2), s.Background(func() s.Color {
			if held() {
				return tone.Accent
			}
			return tone.Text3
		}))
	})
}

func (p *stagePart) free(g arrange.Grip, x, y float32) bool {
	if x < 0 || y < 0 || x > g.Touch.W || y > g.Touch.H {
		return false
	}
	v := p.view.Peek()
	at := arrange.Point{X: g.Touch.X + x, Y: g.Touch.Y + y}
	for id, r := range v.tree.Frames(v.box) {
		title := float32(titleHeight)
		if head, ok := p.heads[id]; ok {
			title = head.LayoutBounds().H
		}
		if at.X >= r.X && at.X < r.X+r.W && at.Y >= r.Y && at.Y < r.Y+title {
			return false
		}
	}
	return true
}

func (p *stagePart) pull(g arrange.Grip, e ui.PointerEvent) {
	a, st := p.a, p.st
	switch e.Kind {
	case ui.PointerPress:
		if e.Button == 0 && !a.viewOnly(st.at.Machine) {
			pull := g.Pull(p.at(e))
			st.pull, st.pulledFrom = &pull, g.Split.Ratio
		}
	case ui.PointerMove:
		if st.pull == nil {
			return
		}
		st.pull.Grip.Split.Ratio = st.pull.Move(p.at(e))
	case ui.PointerRelease, ui.PointerCancel:
		if st.pull == nil {
			return
		}
		split := st.pull.Grip.Split
		if e.Kind == ui.PointerCancel {
			split.Ratio = st.pulledFrom
		}
		moved := split.Ratio != st.pulledFrom
		st.pull = nil
		st.rev++
		if save := st.save; save != nil && moved {
			machine := st.at.Machine
			go func() {
				if err := save(); err != nil {
					a.fail(machine, "The size did not change", err)
				}
				a.later(func() {
					st.rev++
					a.known.rev++
				})
			}()
		}
	}
	bump(p.live)
}
