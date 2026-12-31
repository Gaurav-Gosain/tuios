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
	slide      *slide
	body       ui.Element
	tabs       map[int]ui.Element
	heads      map[string]ui.Element
}

func bump(sig *ui.Signal[uint64]) { sig.Update(func(n uint64) uint64 { return n + 1 }) }

func (p *stagePart) phone() bool { return p.a.lay.Get().Panes == 1 }

func menuOf(name, label string, build func(m *ui.Menu)) ui.Element {
	return pops(iconButton(name, label, nil), build)
}

func pops(el ui.Element, build func(m *ui.Menu)) ui.Element {
	return el.PopoverMenuButton(func(m *ui.Menu) {
		menuLook(m)
		build(m)
	}, ui.PopoverMenuButtonOptions{Placement: ui.Placement{EdgeMargin: liftEdge}})
}

func (p *stagePart) bar(root bool) {
	a, st := p.a, p.st
	name := func() string {
		a.on()
		if st.label != "" {
			return st.label
		}
		return st.at.Session
	}
	ids := ui.NewMemoFunc(func() []string {
		if !p.phone() {
			return nil
		}
		a.on()
		var out []string
		for _, w := range a.panes(st) {
			out = append(out, w.ID)
		}
		return out
	}, slices.Equal)
	compact := func() bool {
		if !p.phone() || !a.keyboardUp() || p.lost() != "" {
			return false
		}
		return len(ids.Get()) > 1
	}
	ui.Show(compact, func() {
		row(s.NoShrink(true), s.MinHeight(56), s.PaddingX(4)).Children(func() {
			iconButton("chevron-left", "Back", func() { a.back() }).Style(s.Size(s.Px(touch)))
			a.opens(iconButton("terminal", "Other terminals", nil).Label(func() string { return "Other terminals, " + name() }).Style(s.Size(s.Px(touch))), p.titlePage)
			p.strip(ids, true)
			p.barActions(true)
		})
	}, func() {
		dense := func() bool { return p.phone() && a.terminalsOnly() && a.width() < 450*a.scale() }
		narrow := func() bool { return dense() && a.width() < max(370, 360*a.scale()) }
		place := func() {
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
		}
		row(s.Gap(8), s.NoShrink(true), s.MinHeight(56), s.Padding(4, 8), s.When(dense, s.Gap(0)), s.When(narrow, s.Padding(0, 4), s.MinHeight(48))).Children(func() {
			ui.Show(func() bool { return !root || p.phone() }, func() {
				tap("Back", func() { a.back() }).Style(s.Size(s.Px(48)), s.Radius(24), s.MarginRight(-8), s.When(narrow, s.Width(44), s.MarginRight(0)), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					Icon("chevron-left", 22, tone.Text)
				})
			})
			row(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(12)).Children(func() {
				a.opens(tap(func() string { return "Other terminals, " + name() }, nil), p.titlePage).Style(s.MinWidth(func() s.Length {
					if p.phone() {
						return s.Px(0)
					}
					return s.Px(40 + 112*a.scale())
				}), s.NoShrink(false), s.Shrink(1), s.MinHeight(48), s.Direction(s.Vertical), s.Align(s.Stretch), s.Justify(s.Center), s.Radius(14), s.Padding(2, 8), s.When(dense, s.Padding(2, 0), s.Grow(1))).Children(func() {
					row(s.Gap(5), s.MinWidth(0)).Children(func() {
						normal, small := textSize(font.Header), textSize(font.Small)
						line(name, font.Header, tone.Text).Style(s.SingleLine(true), s.MaxLines(1), s.Shrink(1), s.MinWidth(0), s.FontSize(func() float32 {
							if narrow() {
								return small()
							}
							return normal()
						}))
						Icon("chevron-down", 16, tone.Text3)
					})
					ui.Show(func() bool { return !narrow() }, place)
				})
				ui.Show(func() bool { return !p.phone() && len(p.view.Get().spaces) > 1 }, p.workspaces)
			})
			p.barActions(false)
		})
		ui.Show(narrow, func() { column(s.Padding(0, 12, 4, 12)).Children(place) })
		ui.Show(p.phone, func() { p.strip(ids, false) }, p.hiddenPanes)
	})
}

func (p *stagePart) barActions(compact bool) {
	a, st := p.a, p.st
	if !compact && a.terminalsOnly() {
		current := func() Route { return st.route(p.view.Peek().pane) }
		ui.Show(func() bool { return p.view.Get().pane != "" }, func() {
			ui.Show(func() bool { a.on(); return !p.phone() && !a.viewOnly(st.at.Machine) }, func() {
				iconButton("file-text", "Saved commands", func() { a.openCommands(current()) }).Style(s.Size(s.Px(touch)))
			})
			ui.Show(func() bool {
				last := a.term.last.Get()
				return last != nil && last.key() != st.route(p.view.Get().pane).key()
			}, func() {
				iconButton("undo-2", "Last pane", func() { a.goToLastPane(current()) }).Style(s.Size(s.Px(touch)))
			})
			iconButton("search", "Find in pane", func() { a.openFind(current()) }).Style(s.Size(s.Px(touch)))
		})
	}
	ui.Show(p.phone, func() {
		iconButton("plus", "New pane", func() { a.newPane(st.at) }).Style(s.Size(s.Px(touch))).Disabled(func() bool { a.on(); return !a.mayOpen(st.at.Machine) })
	})
	menuName := sentence(a.sessionWord()) + " menu"
	a.opens(iconButton("ellipsis", menuName, nil).Style(s.Size(s.Px(touch)), s.Radius(12), s.Background(tone.Fill)).Label(func() string {
		if p.view.Get().pane != "" && p.phone() {
			return "Pane menu"
		}
		return menuName
	}), func() menuPage {
		if pane := p.view.Peek().pane; pane != "" && ui.Untrack(p.phone) {
			return p.panePage(pane, false)
		}
		return p.projectPage()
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
		return Offline
	}
	return Offline + " Retrying."
}

func (p *stagePart) spaceName(n int) string {
	switch {
	case n == 0:
		return ""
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

func (p *stagePart) titlePage() menuPage {
	if !ui.Untrack(p.phone) {
		return p.terminalsPage()
	}
	c, all := p.projectPage(), p.terminalsPage()
	c.line = p.st.at.Machine
	n := 0
	for _, g := range all.groups {
		n += len(g)
	}
	if n <= fewTerminals {
		c.groups = append(all.groups, c.groups...)
		return c
	}
	c.groups = append([][]menuRow{{{icon: "terminal", name: "Other terminals", step: p.terminalsPage}}}, c.groups...)
	return c
}

const fewTerminals = 4

func (p *stagePart) terminalsPage() menuPage {
	a := p.a
	at := p.st.at
	many := len(a.snap.Machines) > 1
	row := func(machine, name string) menuRow {
		x := menuRow{icon: "folder", name: name}
		if many {
			x.line = machine
		}
		return x
	}
	first := row(at.Machine, at.Session)
	first.here = true
	list := []menuRow{first}
	for _, mc := range a.snap.Machines {
		if !mc.Up() {
			list = append(list, menuRow{icon: "wifi-off", name: awayWords(mc), off: true})
			continue
		}
		for _, ss := range mc.State.Sessions {
			if mc.Name == at.Machine && ss.Name == at.Session {
				continue
			}
			x := row(mc.Name, ss.Name)
			x.run = func() {
				a.showSession(Route{Kind: routeSession, Machine: mc.Name, Session: ss.Name, Title: ss.Name})
			}
			list = append(list, x)
		}
	}
	c := menuPage{title: "Other terminals"}
	c.add(list...)
	c.add(menuRow{icon: "plus", name: "New terminal", run: func() { a.newProject("") }})
	return c
}

func (a *App) showSession(r Route) {
	if _, over := a.peekTop(); over {
		a.Open(r, true)
		return
	}
	a.change(func() { a.usedNow(r) })
	a.look()
}

func (a *App) limit(machine string) []menuRow {
	g := a.lastGrantOf(machine, "write", "open")
	if len(g.Missing) == 0 {
		return nil
	}
	words := "This device may not start programs"
	if a.viewOnly(machine) {
		words = onlyLook
	}
	return []menuRow{{icon: "circle-alert", name: "Limited access", line: words, value: "Allow", run: func() { a.offerAccess(machine, g) }}}
}

func (a *App) mayOpen(machine string) bool { return len(a.lastGrantOf(machine, "open").Missing) == 0 }

func (p *stagePart) projectPage() menuPage {
	a, r := p.a, p.st.at
	look, start, t := a.viewOnly(r.Machine), a.mayOpen(r.Machine), a.stageTarget(p.st, "")
	open := func(kind routeKind) func() {
		return func() { a.Open(Route{Kind: kind, Machine: r.Machine, Session: r.Session, Title: r.Session}, false) }
	}
	c := menuPage{title: r.Session}
	c.add(a.limit(r.Machine)...)
	work := []menuRow{
		{icon: "plus", name: "New pane", off: !start, run: func() { a.newPane(r) }},
		{icon: "layers", name: "New workspace", off: !start, run: func() { a.newSpace(p.st) }},
		{icon: "folder", name: "Files", run: open(routeFiles)},
	}
	if a.agentsOn(r.Machine) {
		work = slices.Insert(work, 2, menuRow{icon: "bot", name: "Start an agent", off: !start, run: func() { a.startIn(r) }})
	}
	if a.canPreview() {
		work = append(work, menuRow{icon: "globe", name: "Preview", run: open(routePreview)})
	}
	c.add(work...)
	c.add(
		menuRow{icon: "pencil", name: "Rename the " + a.sessionWord(), off: look, run: func() { a.renameSession(t) }},
		menuRow{icon: "trash-2", name: "End the " + a.sessionWord(), danger: true, off: look, run: func() { a.endSession(t) }},
	)
	return c
}

func (p *stagePart) splitPage(id string) menuPage {
	r, start := p.st.route(id), p.a.mayOpen(p.st.at.Machine)
	c := menuPage{title: "Split"}
	c.add(p.a.limit(p.st.at.Machine)...)
	c.add(
		menuRow{icon: "columns-2", name: "Split right", off: !start, run: func() { p.a.splitPane(r, arrange.Right) }},
		menuRow{icon: "rows-2", name: "Split down", off: !start, run: func() { p.a.splitPane(r, arrange.Down) }},
	)
	return c
}

func (p *stagePart) panePage(id string, split bool) menuPage {
	a, r := p.a, p.st.route(id)
	look := a.viewOnly(r.Machine)
	c := menuPage{title: a.paneName(r), line: p.placeOf(id), at: r}
	c.add(a.limit(r.Machine)...)
	if !a.sheets() {
		c.add(a.textRows(r)...)
	} else {
		c.tiles = a.trayActions()
		if look {
			c.tiles = nil
			c.add(menuRow{icon: "search", name: "Find in pane", run: func() { a.openFind(r) }})
		}
		c.add(a.chosenRows(r)...)
	}
	if a.terminalsOnly() && (look || !a.sheets()) {
		if last := a.term.last.Peek(); last != nil && last.key() != r.key() {
			c.add(menuRow{icon: "undo-2", name: "Last pane", run: func() { a.goToLastPane(r) }})
		}
	}
	links := a.agentLinks(r)
	low := a.sheets() && ui.Current().Size().Peek().Height < lowSheet
	own := []menuRow{{icon: "a-large-small", name: "View", value: ui.Untrack(a.viewPage(r).groups[0][0].size.now), step: func() menuPage { return a.viewPage(r) }}}
	if split {
		own = append(own, menuRow{icon: "columns-2", name: "Split", step: func() menuPage { return p.splitPage(id) }})
	}
	if len(a.field(p.st, p.view.Peek(), true).Choices(a.moved(p.st, id))) > 0 {
		own = append(own, menuRow{icon: "layers", name: "Move the pane", off: look, step: func() menuPage { return p.movePage(id) }})
	}
	own = append(own, menuRow{icon: "pencil", name: "Rename the pane", off: look, run: func() { a.renamePane(r) }})
	shut := menuRow{icon: "x", name: "Close the pane", danger: true, off: look, run: func() { a.closePane(r) }}
	if !low {
		c.add(links...)
		c.add(own...)
		c.add(shut)
		return c
	}
	if i := slices.IndexFunc(links, func(x menuRow) bool { return x.name == "Preview" }); i >= 0 {
		own, links = append(own, links[i]), slices.Delete(links, i, i+1)
	}
	if len(c.tiles) > 0 && ui.Untrack(a.scale) >= cramped {
		c.tiles = nil
		c.add(menuRow{icon: "layout-grid", name: paneActions, step: func() menuPage {
			return menuPage{title: paneActions, line: a.paneName(r), tiles: a.trayActions(), at: r}
		}})
	}
	c.add(links...)
	c.add(menuRow{icon: "ellipsis", name: "More for this pane", step: func() menuPage {
		rest := menuPage{title: a.paneName(r), line: p.placeOf(id), at: r}
		rest.add(own...)
		return rest
	}}, shut)
	return c
}

func (p *stagePart) placeOf(id string) string {
	if open := p.a.openOf(p.st.route(id)); open != nil && open.state.Peek().err == Offline {
		return meta("Offline", p.st.at.Machine)
	}
	ws := p.a.panes(p.st)
	i := slices.IndexFunc(ws, func(w dc.WindowRow) bool { return w.ID == id })
	if len(ws) < 2 || i < 0 {
		return p.st.at.Session
	}
	words := "Pane " + itoa(i+1) + " of " + itoa(len(ws))
	if len(p.view.Peek().spaces) > 1 {
		return meta(p.spaceName(ws[i].Workspace), words)
	}
	return words
}

func (p *stagePart) movePage(id string) menuPage {
	a, st := p.a, p.st
	f, pane := a.field(st, p.view.Peek(), true), a.moved(st, id)
	c := menuPage{title: "Move the pane", line: a.paneName(st.route(id))}
	var group []menuRow
	var last arrange.Target
	for i, t := range f.Choices(pane) {
		if i > 0 && (t.Kind > arrange.Beside && t.Kind != last.Kind || t.Kind <= arrange.Beside && t.Pane != last.Pane && (t.Kind != arrange.Swap || last.Kind != arrange.Swap)) {
			c.add(group...)
			group = nil
		}
		last = t
		group = append(group, menuRow{icon: moveIcon(t), name: p.words(t), run: func() { a.movePane(st, f, pane, t) }})
	}
	c.add(group...)
	return c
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

func (p *stagePart) chip(label func() string, on func() bool, fn func(), at *ui.ScrollState) ui.Element {
	el := tap(label, fn).Role(ui.RoleTab).AccessSelected(on).KeepFocus().Style(tabFace(on), s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.PaddingX(16))
	machine := p.a.machineIn(p.st.at.Machine)
	revealTab(el, on, at, s.Center, func() bool { return machine().Up() })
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

func inSight(el ui.Element, on func() bool, at *ui.ScrollState) {
	revealTab(el, on, at, 0, nil)
}

func revealTab(el ui.Element, on func() bool, at *ui.ScrollState, align s.Alignment, connected func() bool) {
	type place struct {
		active, online       bool
		width, limit, window float32
	}
	win := ui.Current().Size()
	ui.Watch(func() place {
		if !on() {
			return place{}
		}
		return place{true, connected == nil || connected(), el.Size().Get().Width, at.MaxX(), win.Get().Width}
	}, func(now, _ place) {
		if now.active {
			el.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true, Align: align})
		}
	})
}

const tabFade = 20

func tabRow(ground s.Color, tabs func(at *ui.ScrollState), attrs ...s.Attr) ui.Element {
	at := ui.NewScrollState()
	return ui.Box().Style(columnStyle, s.MinWidth(0), s.Position(s.Relative), s.Overflow(s.Clip)).Style(attrs...).Children(func() {
		withMark(ui.Row().Style(s.Overflow(s.ScrollX), s.Align(s.Center), s.Gap(4), s.Padding(4)).Scrollbars(false).TrackScroll(at), MarkWide).Children(func() { tabs(at) })
		fade := func(side s.Attr, from, to s.Color) {
			ui.Box().PassThrough(true).Style(s.Position(s.Absolute), side, s.Top(0), s.Bottom(0), s.Width(tabFade), ui.GradientFill(ui.LinearGradient{From: from, To: to, Angle: 90}))
		}
		ui.Show(func() bool { return at.X() > 1 }, func() { fade(s.Left(0), ground, ground.Alpha(0)) })
		ui.Show(func() bool { return at.MaxX() > at.X()+1 }, func() { fade(s.Right(0), ground.Alpha(0), ground) })
	})
}

func (p *stagePart) workspaces() {
	compact := func() bool { return p.a.width() < 1100*p.a.scale() }
	spaces := ui.NewMemoFunc(func() []int { return p.view.Get().spaces }, slices.Equal)
	tabRow(tone.Ground, func(at *ui.ScrollState) {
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
			p.tabs[n] = p.chip(func() string { return needsWords(name(), waits()) }, on, func() { p.showSpace(n) }, at).Style(s.When(compact, s.PaddingX(10))).Children(func() {
				ui.Show(waits, needDot)
				normal, small := textSize(font.Name), textSize(font.Line)
				line(name, font.Name, tone.Text).Style(s.TextColor(tabInk(on)), s.FontSize(func() float32 {
					if compact() {
						return small()
					}
					return normal()
				}))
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

func (p *stagePart) paneChip(id string, compact bool, at *ui.ScrollState) {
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
	win := ui.Current().Size()
	title, reserved := font.Name, float32(120)
	if compact {
		title, reserved = font.Line, 5*touch+8+4+2*tabFade+2*6
	}
	on := func() bool { return p.view.Get().pane == id }
	face := func() {
		ui.Show(waits, needDot)
		pathLine(name, title, tone.Text).Style(s.TextColor(tabInk(on)), s.MaxWidth(func() s.Length {
			return s.Px(min(150*scale(), max(44, win.Get().Width-reserved)))
		}))
	}
	hold := func(el ui.Element) {
		a.onHoldNow(el, name, func() { row(s.Gap(8), s.Justify(s.Center), s.Padding(12, 14)).Children(face) }, func() []act { return p.paneActs(id) })
	}
	el := p.chip(label, on, func() { a.choosePane(st.route(id)) }, at)
	el.Style(ui.Animate(colorMove), s.PaddingX(12), s.Radius(12))
	if compact {
		el.Style(s.PaddingX(6), s.Gap(4))
	}
	el.Children(face)
	hold(el)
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
			a.openMenu(func() menuPage { return p.movePage(id) })
		}})
	}
	return append(out, act{icon: "x", name: "Close the pane", danger: true, run: func() { a.closePane(r) }})
}

func (p *stagePart) strip(ids *ui.Memo[[]string], compact bool) {
	a, st := p.a, p.st
	attrs := s.Of(s.NoShrink(true), s.MinHeight(56), s.PaddingX(8))
	if compact {
		attrs = s.Of(s.Grow(1), s.Basis(0), s.MinWidth(0))
	}
	ui.Show(func() bool { return len(ids.Get()) > 1 }, func() {
		row(attrs, s.Gap(4)).Children(func() {
			tabRow(tone.Ground, func(at *ui.ScrollState) {
				ui.For(ids, func(id string) string { return id }, func(id string) { p.paneChip(id, compact, at) })
			}, s.Grow(1), s.Basis(0), s.MinWidth(0))
			ui.DynamicOn(func() string { return p.view.Get().pane }, func(id string) {
				r := st.route(id)
				tap(func() string { a.on(); return "Close " + a.paneName(r) }, func() { a.closePane(r) }).KeepFocus().Style(s.Size(s.Px(touch)), s.Radius(12), s.Align(s.Center), s.Justify(s.Center)).Children(func() { Icon("x", 18, tone.Text2) })
			})
		})
	})
}

func (p *stagePart) hiddenPanes() {
	ids := ui.NewMemoFunc(func() []string { return p.view.Get().hidden }, slices.Equal)
	ui.Show(func() bool { return len(ids.Get()) > 0 }, func() {
		tabRow(tone.Ground, func(at *ui.ScrollState) {
			ui.For(ids, func(id string) string { return id }, func(id string) { p.paneChip(id, false, at) })
		}, s.NoShrink(true), s.MinHeight(52), s.Padding(0, 10, 6, 10))
	})
}

func (p *stagePart) empty() {
	a, r := p.a, p.st.at
	column(s.Grow(1), s.Padding(0, margin), s.MaxWidth(440+2*margin)).Children(func() {
		if !a.agentsOn(r.Machine) {
			a.emptyPage("No terminal is open here", "Open a terminal in this session.", func() { button("Open a terminal", lookMain, func() { a.newPane(r) }) })
			return
		}
		a.emptyPage("No terminal is open here", "Open one, or start an agent in this project.", func() {
			button("Open a terminal", lookMain, func() { a.newPane(r) })
			button("Start an agent", lookPlain, func() { a.startIn(r) })
		})
	})
}

func (p *stagePart) stage() {
	ids := ui.NewMemoFunc(func() []string {
		slots := p.view.Get().panes()
		for i, id := range slots {
			slots[i] = p.st.slot(id)
		}
		slices.Sort(slots)
		return slots
	}, slices.Equal)
	frames := ui.NewMemo(func() *map[string]arrange.Rect {
		v := p.view.Get()
		f := v.tree.Frames(v.box)
		return &f
	})
	ui.For(ids, func(slot string) string { return slot }, func(slot string) {
		p.pane(slot, func() arrange.Rect { return (*frames.Get())[p.st.real(slot)] })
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
	chosen := func() bool { return p.view.Get().pane == st.real(id) }
	bare := func() bool { return p.phone() || a.tightTyping() }
	paneTop := func() float32 {
		if a.tightTyping() {
			return 0
		}
		return appui.PaneRadius
	}
	split := spot(p.glide(id, at))
	full := s.Of(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Bottom(0))
	box := column(s.Dynamic(func() s.Attr {
		if bare() {
			return full
		}
		if p.slide.on.Get() && p.slide.tracksInset {
			frame, h := at(), p.view.Get().box.H
			if h > 0 {
				return s.Of(s.Position(s.Absolute), s.Left(frame.X), s.Width(frame.W), s.Top(s.Percent(100*frame.Y/h)), s.Height(s.Percent(100*frame.H/h)))
			}
		}
		return split
	}), s.Overflow(s.Clip), s.Background(tone.Pane), s.Dynamic(func() s.Attr {
		if bare() {
			return s.Radius(paneTop(), paneTop(), 0, 0)
		}
		return s.Radius(appui.PaneRadius)
	}), s.Dynamic(func() s.Attr {
		p.drag.Get()
		if d := st.drag; d != nil && d.Live && d.Pane.ID == st.real(id) {
			return s.ZIndex(2)
		}
		return s.ZIndex(0)
	}), s.Opacity(func() float32 {
		p.drag.Get()
		if d := st.drag; d != nil && d.Live && d.Pane.ID == st.real(id) {
			return 0.68
		}
		return 1
	})).Children(func() {
		ui.Show(func() bool { return !bare() }, func() {
			ui.DynamicOn(func() string { a.on(); return st.real(id) }, func(real string) { p.title(real, at) })
		})
		a.paneView(st.route(st.real(id)), chosen, func() bool { return p.phone() || !p.view.Get().many }).Style(s.Grow(1), s.Basis(0), s.MinHeight(0))
		ui.Show(func() bool { return !chosen() && !bare() }, func() {
			ui.Box().PassThrough(true).Style(full, s.Background(tone.Ground.Alpha(1-stepsBack)))
		})
		ui.Show(func() bool {
			v := p.view.Get()
			return chosen() && !bare() && v.tree != nil && v.tree.Pane == ""
		}, func() {
			ui.Box().IgnoreInput(true).Style(full, s.Radius(appui.PaneRadius), s.BorderWidth(2), s.BorderColor(tone.Accent))
		})
	})
	if v := a.viewIn(st.route(st.real(id))); v != nil {
		ui.Watch(at, func(to, was arrange.Rect) {
			if was.W > 0 && (to.W != was.W || to.H != was.H) && !ui.Untrack(bare) && !p.slide.on.Peek() {
				v.ps.gridSize, v.ps.gridScale = v.faces.size, a.term.scale.Peek()
			}
		})
		v.ahead = func() (float32, float32) {
			if ui.Untrack(bare) {
				return 0, 0
			}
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
		p.handle(a.opens(tap(func() string { return "Menu of " + name() }, nil), func() menuPage { return p.panePage(id, !roomy(splitRoom)) }), id).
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
			a.opens(act(fixed("columns-2"), func() string { return "Split " + name() }, nil), func() menuPage { return p.splitPage(id) })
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
			st.grab = p.at(e)
			st.drag = arrange.Grab(a.moved(st, id), f, st.grab)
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
		if st.save != nil && moved {
			ratio := split.Ratio
			split.Ratio = st.pulledFrom
			a.resize(st, split, ratio)
		}
	}
	bump(p.live)
}
