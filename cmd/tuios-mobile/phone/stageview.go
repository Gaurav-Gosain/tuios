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
					line(name, font.Header, tone.Text).Style(s.Shrink(1), s.MinWidth(0))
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
		ui.Show(func() bool { return !p.phone() && p.view.Get().many }, func() {
			alone := func() bool { return p.view.Get().single }
			enlarge := func() { a.enlargePane(st.route(p.view.Peek().pane)) }
			ui.DynamicOn(func() [2]bool { return [2]bool{alone(), a.lay.Get().Short || a.scale() >= largeText} }, func(is [2]bool) {
				icon, words := "maximize-2", "Enlarge pane"
				if is[0] {
					icon, words = "columns-2", "Show all panes"
				}
				if is[1] {
					iconButton(icon, words, enlarge).KeepFocus()
					return
				}
				button(words, lookPlain, enlarge).KeepFocus()
			})
		})
		ui.Show(p.phone, func() {
			iconButton("plus", "New pane", func() { a.newPane(st.at) }).Disabled(func() bool { a.on(); return !a.mayOpen(st.at.Machine) })
		})
		menuOf("ellipsis", "Project menu", func(m *ui.Menu) {
			v := p.view.Peek()
			a.limits(m, st.at.Machine)
			if v.pane != "" && ui.Untrack(p.phone) {
				p.paneItems(m, v.pane)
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
	many := len(a.snap.Machines) > 1
	for _, mc := range a.snap.Machines {
		if !mc.Up() {
			m.Item(awayWords(mc)).Disabled(true)
			continue
		}
		for _, ss := range mc.State.Sessions {
			here := mc.Name == p.st.at.Machine && ss.Name == p.st.at.Session
			it := m.Item(ss.Name).Checked(here)
			if many {
				it.Subtitle(mc.Name)
			}
			it.OnClick(func() {
				if !here {
					a.showSession(Route{Kind: routeSession, Machine: mc.Name, Session: ss.Name, Title: ss.Name})
				}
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
	look, start := a.viewOnly(r.Machine), a.mayOpen(r.Machine)
	open := func(kind routeKind) func() {
		return func() { a.Open(Route{Kind: kind, Machine: r.Machine, Session: r.Session, Title: r.Session}, false) }
	}
	m.Item("New pane").Disabled(!start).OnClick(func() { a.newPane(r) })
	m.Item("Start an agent").Disabled(!start).OnClick(func() { a.startIn(r) })
	m.Item("Files").OnClick(open(routeFiles))
	m.Separator()
	m.Item("Rename the project").Disabled(look).OnClick(func() { a.renameSession(r) })
	m.Item("End the project").Danger().Disabled(look).OnClick(func() { a.endSession(r) })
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

func (p *stagePart) paneItems(m *ui.Menu, id string) {
	a, st := p.a, p.st
	r, v := st.route(id), p.view.Peek()
	look := a.viewOnly(r.Machine)
	a.terminalItems(m, r)
	m.Separator()
	m.Item("Rename the pane").Disabled(look).OnClick(func() { a.renamePane(r) })
	p.splitItems(m, id)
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
	el := tap(label, fn).AccessSelected(on).KeepFocus().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.PaddingX(14), s.Radius(16), s.BorderWidth(1.5), s.Dynamic(func() s.Attr {
		if on() {
			return s.Of(s.Background(tone.Sel), s.BorderColor(tone.Accent))
		}
		return s.Of(s.Background(tone.Fill), s.BorderColor(s.Transparent))
	}))
	ui.Watch(on, func(now, _ bool) {
		if now {
			ui.AfterFrame(func() { el.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true}) })
		}
	})
	return el
}

func tabRow(attrs ...s.Attr) ui.Element {
	return ui.Row().Style(s.Overflow(s.ScrollX), s.Align(s.Center), s.Gap(8)).Style(attrs...).Scrollbars(false)
}

func (p *stagePart) workspaces() {
	spaces := ui.NewMemoFunc(func() []int { return p.view.Get().spaces }, slices.Equal)
	tabRow(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
		ui.For(spaces, func(n int) int { return n }, func(n int) {
			name := func() string {
				p.a.on()
				return p.spaceName(n)
			}
			p.tabs[n] = chip(name, func() bool { return p.view.Get().space == n }, func() { p.showSpace(n) }).Children(func() {
				line(name, font.Line, tone.Text)
			})
			ui.OnCleanup(func() { delete(p.tabs, n) })
		})
	})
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

func (p *stagePart) paneChip(id string) {
	a, st := p.a, p.st
	name := func() string {
		a.on()
		return a.paneName(st.route(id))
	}
	waits := func() bool {
		a.on()
		return a.paneRow(st.route(id)).Item != nil
	}
	label := func() string {
		if waits() {
			return name() + ", needs you"
		}
		return name()
	}
	scale := textScale()
	chip(label, func() bool { return p.view.Get().pane == id }, func() { a.choosePane(st.route(id)) }).Children(func() {
		ui.Show(waits, func() {
			ui.Box().Style(s.Size(s.Px(8)), s.Radius(4), s.NoShrink(true), s.Background(tone.Need))
		})
		named(name, font.Line, tone.Text).Style(s.MaxWidth(func() s.Length { return s.Px(150 * scale()) }))
	})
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
	scale := textScale()
	ui.Show(func() bool { return len(ids.Get()) > 1 }, func() {
		row(s.NoShrink(true), s.MinHeight(52)).Children(func() {
			tabRow(s.Grow(1), s.Basis(0), s.MinWidth(0), s.PaddingX(12)).Children(func() {
				ui.For(ids, func(id string) string { return id }, p.paneChip)
			})
			tap(func() string {
				a.on()
				return "Close " + a.paneName(st.route(p.view.Get().pane))
			}, func() { a.closePane(st.route(p.view.Peek().pane)) }).KeepFocus().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(5), s.NoShrink(true), s.MinWidth(48), s.MinHeight(48), s.PaddingX(8), s.MarginRight(6), s.Radius(16)).Children(func() {
				Icon("x", 15, tone.Text2)
				ui.Show(func() bool { return scale() < largeText }, func() { line("Close", font.Line, tone.Text2) })
			})
		})
	})
}

func (p *stagePart) hiddenPanes() {
	ids := ui.NewMemoFunc(func() []string { return p.view.Get().hidden }, slices.Equal)
	ui.Show(func() bool { return len(ids.Get()) > 0 }, func() {
		tabRow(s.NoShrink(true), s.MinHeight(52), s.Padding(0, 14, 8, 14)).Children(func() {
			ui.For(ids, func(id string) string { return id }, p.paneChip)
		})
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
	lit := func() bool { return chosen() && len(p.view.Get().tree.Leaves()) > 1 }
	bare := func() bool { return p.phone() || a.tightTyping() }
	box := column(spot(at), s.Overflow(s.Clip), s.Dynamic(func() s.Attr {
		switch {
		case bare():
			return s.Of(s.Radius(0), s.BorderWidth(0), s.Background(tone.Pane))
		case !p.view.Get().many:
			return s.Of(s.Radius(appui.PaneRadius), s.BorderWidth(2), s.BorderColor(s.Transparent), s.Background(tone.Ground))
		}
		edge := tone.Line
		if lit() {
			edge = tone.Accent
		}
		return s.Of(s.Radius(appui.PaneRadius), s.BorderWidth(2), s.BorderColor(edge), s.Background(tone.Pane))
	}), s.Dynamic(func() s.Attr {
		p.live.Get()
		if st.pull != nil {
			return ui.Animate(nil)
		}
		return ui.Animate(placeMove)
	}), s.Enter(s.Opacity(0), s.Scale(0.96)), s.Exit(s.Opacity(0), s.Scale(0.96)), s.Opacity(func() float32 {
		p.drag.Get()
		if d := st.drag; d != nil && d.Live && d.Pane.ID == id {
			return 0.45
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
	}
}

func (p *stagePart) title(id string, at func() arrange.Rect) {
	a, st, scale := p.a, p.st, textScale()
	name := func() string {
		a.on()
		return a.paneName(st.route(id))
	}
	type face struct {
		harness string
		lamp    lamp
	}
	p.heads[id] = row(s.MinHeight(titleHeight), s.NoShrink(true), s.Gap(4), s.Padding(0, 2, 0, 4)).Children(func() {
		p.handle(opens(tap(func() string { return "Menu of " + name() }, nil), func(m *ui.Menu) {
			a.limits(m, st.at.Machine)
			p.paneItems(m, id)
		}), id).
			Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Start), s.Gap(9), s.Grow(1), s.Basis(0), s.MinWidth(0), s.PaddingX(8), s.Radius(10), s.Cursor(s.CursorGrab)).Children(func() {
			ui.DynamicOn(func() face {
				a.on()
				r := a.paneRow(st.route(id))
				f := face{harness: r.Harness()}
				if r.Agent != nil || r.Item != nil {
					f.lamp = lampOf(r)
				}
				return f
			}, func(f face) { tile(f.harness, 20, f.lamp, tone.Pane) })
			named(name, font.Line, tone.Text).Style(s.Shrink(1), s.MinWidth(0))
			Icon("chevron-down", 14, tone.Text3)
		})
		opens(tap(func() string { return "Split " + name() }, nil).KeepFocus(), func(m *ui.Menu) {
			a.limits(m, st.at.Machine)
			p.splitItems(m, id)
		}).
			Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.PaddingX(12), s.Radius(22)).Children(func() {
			row(s.Gap(3), s.Size(s.Px(18), s.Px(15)), s.Align(s.Stretch)).Children(func() {
				ui.Box().Style(s.Grow(1), s.Radius(3), s.BorderWidth(1.5), s.BorderColor(tone.Text2))
				ui.Box().Style(s.Grow(1), s.Radius(3), s.Background(tone.Accent))
			})
			ui.Show(func() bool { return scale() < largeText && at().W >= titleRoom }, func() { line("Split", font.Line, tone.Text) })
		})
		tap(func() string { return "Close " + name() }, func() { a.closePane(st.route(id)) }).KeepFocus().
			Style(s.Size(s.Px(touch)), s.Radius(22), s.Align(s.Center), s.Justify(s.Center)).Children(func() { Icon("x", 17, tone.Text2) })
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
			st.pull = &pull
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
		st.pull = nil
		st.rev++
		if save := st.save; save != nil {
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
