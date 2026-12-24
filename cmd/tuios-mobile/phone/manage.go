//go:build mygo0

package phone

import (
	"cmp"
	"strings"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

type askState struct {
	title string
	note  string
	ok    string
	value string
	input bool
	risky bool
	focus bool
	run   func(value string)
	why   *whyNot
}

func (a *App) askName(title, ok, value string, run func(string)) {
	a.ask = &askState{title: title, ok: ok, value: value, input: true, focus: true, run: run}
}

func (a *App) askSure(title, note, ok string, run func()) {
	a.ask = &askState{title: title, note: note, ok: ok, risky: true, run: func(string) { run() }}
}

func (a *App) askSheet(c *ui.Context, s *Style) {
	q := a.ask
	cancel := func() { a.ask = nil }
	a.sheetFrame(c, s, sheetSpec{key: "ask", width: askWidth, pad: 24, gap: 14, close: cancel, keep: !q.input && a.typing != ""}, func(float32) {
		s.Txt(c, q.title, fontAskT, s.Text).LetterSpacing(-0.3).Wrap()
		if q.note != "" {
			s.Txt(c, q.note, s.Type.RowLine, s.Text2).Wrap()
		}
		if w := q.why; w != nil {
			s.Txt(c, w.body, s.Type.RowLine, s.Text2).Wrap()
			a.settingBox(c, s, *w)
			s.Txt(c, w.after, s.Type.RowLine, s.Text2).Wrap()
		}
		done := false
		if q.input {
			ui.Row(c).Height(52).Radius(26).Background(s.Well).Padding(0, 20).AlignItems(ui.Center).Shrink(0).Children(func() {
				in := ui.TextInput(c.Key("ask-name"), &q.value).Placeholder("Name").PlaceholderColor(s.Text3).Padding(0).
					Font(UIFont).FontSize(16).TextColor(s.Text).Background(ui.Color{}).Border(0, ui.Color{}).
					Autocorrect(false).Capitalize(ui.CapitalizeNone).ReturnKey(ui.ReturnDone).Grow(1).Basis(0)
				if q.focus {
					q.focus = false
					in.Focus()
				}
				done = in.Submitted()
			})
		}
		if s.choices(c, "ask", q.ok, q.risky, cancel) {
			done = true
		}
		if done && (!q.input || strings.TrimSpace(q.value) != "") {
			a.ask = nil
			v := strings.TrimSpace(q.value)
			go q.run(v)
		}
	})
}

func (a *App) do(machine, verb string, params map[string]any, fail string) (map[string]any, bool) {
	out, err := a.B.Do(machine, verb, params)
	if err != nil {
		a.fail(machine, fail, err)
		return nil, false
	}
	a.pending <- func() { a.listGen++ }
	a.B.Refresh()
	a.redraw()
	return out, true
}

func (a *App) renamePane(r Route, name string) {
	if !a.may(r.Machine, "write") {
		return
	}
	a.askName("Rename the pane", "Rename", name, func(v string) {
		if _, ok := a.do(r.Machine, "set-window", map[string]any{"session": r.Session, "window": r.Window, "name": v}, "The pane name did not change"); ok {
			a.pending <- func() {
				for i := range a.stack {
					if a.stack[i].Kind == routePane && a.stack[i].key() == r.key() {
						a.stack[i].Title = v
					}
				}
			}
		}
	})
}

func (a *App) newPane(machine, session string) {
	if !a.may(machine, "open") {
		return
	}
	go func() {
		out, ok := a.do(machine, "new-window", map[string]any{"session": session, "focus": false}, "The pane did not open")
		if !ok {
			return
		}
		id, _ := out["window_id"].(string)
		given, _ := out["name"].(string)
		if id != "" {
			a.pending <- func() {
				name := a.newName(Route{Machine: machine, Session: session, Window: id}, given, "Shell")
				if !a.goTo(Route{Machine: machine, Session: session}, id, name) {
					a.openPane(machine, session, id, name, "")
				}
			}
			a.redraw()
		}
	}()
}

func (a *App) newName(r Route, given, plain string) string {
	a.listGen++
	if defaultTitle(given, r.Window) {
		given = ""
	}
	return cmp.Or(a.titles[r.key()], given, plain)
}

func (a *App) newSession(machine string) {
	if !a.may(machine, "open") {
		return
	}
	go func() {
		out, ok := a.do(machine, "new-session", map[string]any{}, "The session did not start")
		if !ok {
			return
		}
		name, _ := out["session"].(string)
		if name != "" {
			a.pending <- func() {
				a.Open(Route{Kind: routeSession, Machine: machine, Session: name, Title: name}, a.lay.Regions > 1)
			}
		}
	}()
}

func (a *App) renameSession(r Route) {
	if !a.may(r.Machine, "write") {
		return
	}
	a.askName("Rename the session", "Rename", r.Session, func(v string) {
		if v == r.Session {
			return
		}
		if _, ok := a.do(r.Machine, "rename-session", map[string]any{"session": r.Session, "name": v}, "The session name did not change"); ok {
			a.pending <- func() {
				for i := range a.stack {
					if a.stack[i].Machine == r.Machine && a.stack[i].Session == r.Session {
						a.stack[i].Session = v
						if a.stack[i].Kind == routeSession {
							a.stack[i].Title = v
						}
					}
				}
			}
		}
	})
}

func endNote(panes int) string {
	if panes == 1 {
		return "Its pane closes, and the program in it stops."
	}
	return "Its " + itoa(panes) + " panes close, and the programs in them stop."
}

func (a *App) endSession(r Route) {
	if !a.may(r.Machine, "write") {
		return
	}
	go func() {
		ws, _ := a.windowsOf(r.Machine, r.Session)
		a.pending <- func() { a.askEnd(r, len(ws)) }
		a.redraw()
	}()
}

func (a *App) askEnd(r Route, panes int) {
	a.askSure("End the session "+r.Session+"?", endNote(panes), "End the session", func() {
		if _, ok := a.do(r.Machine, "kill-session", map[string]any{"session": r.Session}, "The session did not end"); ok {
			a.pending <- func() {
				kept := a.stack[:0]
				for _, x := range a.stack {
					if x.Machine != r.Machine || x.Session != r.Session {
						kept = append(kept, x)
					}
				}
				a.stack = kept
			}
		}
	})
}

func (a *App) newSessionButton(c *ui.Context, s *Style) {
	var up []string
	for _, m := range a.snap.Machines {
		if m.Up() && (a.filter == "" || m.Name == a.filter) {
			up = append(up, m.Name)
		}
	}
	if len(up) == 0 {
		return
	}
	if len(up) == 1 {
		if s.IconButton(c.Key("new-session"), "plus", "New session", 48, true).Clicked() {
			a.newSession(up[0])
		}
		return
	}
	a.menuButton(c, s, "new-session", s.iconLook(c, "plus", "New session"), func() menuSpec {
		spec := menuSpec{title: "New session on", titled: true}
		for _, name := range up {
			spec.items = append(spec.items, menuItem{icon: "laptop", label: name, run: func() { a.newSession(name) }})
		}
		return spec
	})
}

func (a *App) sessionMenu(c *ui.Context, s *Style, r Route, changes bool) {
	a.menuButton(c, s, "session-menu", s.iconLook(c, "ellipsis", "Session menu"), func() menuSpec {
		spec := menuSpec{title: r.Session}
		if a.mayOpen(r.Machine) {
			spec.items = append(spec.items, menuItem{icon: "plus", label: "New pane", run: func() { a.newPane(r.Machine, r.Session) }})
		}
		if a.canPreview() {
			spec.items = append(spec.items, menuItem{icon: "monitor", label: "Preview", run: func() {
				a.Open(Route{Kind: routePreview, Machine: r.Machine, Session: r.Session, Title: r.Session}, false)
			}})
		}
		if !changes {
			return spec
		}
		spec.items = append(spec.items,
			menuItem{icon: "pencil", label: "Rename the session", run: func() { a.renameSession(r) }},
			menuItem{icon: "trash-2", label: "End the session", danger: true, gap: true, run: func() { a.endSession(r) }})
		return spec
	})
}

func splitDiagram(c *ui.Context, s *Style, below bool, w, h float32) {
	diagram := ui.Row(c).Size(w, h).Gap(3).AlignItems(ui.Stretch)
	if below {
		diagram.Column()
	}
	diagram.Children(func() {
		ui.Box(c).Grow(1).Basis(0).Radius(3).Border(1.5, s.Text2)
		ui.Box(c).Grow(1).Basis(0).Radius(3).Background(s.Accent)
	})
}

func (a *App) splitButton(c *ui.Context, s *Style, r Route, h float32) {
	look := func(b ui.Element) {
		b.Label("Split").Height(48).Shrink(0).Center().Children(func() {
			face := ui.Row(c).Height(h).Radius(h / 2).PaddingX(h * 0.31).Gap(8).AlignItems(ui.Center).Background(s.Fill).Children(func() {
				splitDiagram(c, s, false, 18, 15)
				s.Txt(c, "Split", fontNav, s.Text)
			})
			if b.Pressed() {
				face.Background(s.Fill2)
			}
		})
	}
	a.menuButton(c, s, "split-"+r.Window, look, func() menuSpec {
		side := func(label, side string) menuItem {
			return menuItem{label: label, short: label, tile: true, run: func() {
				if a.may(r.Machine, "open") {
					go a.splitPane(r, side)
				}
			},
				draw: func() { splitDiagram(c, s, side == "down", 52, 36) }}
		}
		spec := menuSpec{title: "Split " + r.Title, titled: true, items: []menuItem{side("Right", "right"), side("Below", "down")}}
		if a.lay.Panes == 1 {
			spec.note = "This screen shows one pane at a time. Change panes with the tabs."
		}
		return spec
	})
}

func (a *App) splitPane(r Route, side string) {
	out, ok := a.do(r.Machine, "split-window", map[string]any{"session": r.Session, "window": r.Window, "focus": false, "side": side}, "The pane did not split")
	if !ok {
		return
	}
	id, _ := out["window_id"].(string)
	if id == "" {
		a.Toast("The pane ID is missing. Open the session again.")
		return
	}
	given, _ := out["name"].(string)
	a.pending <- func() {
		top := a.top()
		if top == nil || top.Machine != r.Machine || top.Session != r.Session {
			return
		}
		if top.Kind == routePane && top.Window != r.Window {
			return
		}
		name := a.newName(Route{Machine: r.Machine, Session: r.Session, Window: id}, given, "Shell")
		a.roomForSplit(side)
		if !a.goTo(r, id, name) {
			a.selectPane(r, id, name)
		}
	}
	a.redraw()
}

const splitCols = 60

func (a *App) roomForSplit(side string) {
	if side != "right" || a.lay.Panes == 1 || !a.canHideSidebar() {
		return
	}
	each := (a.roomW-appui.RailWidth-a.lay.List)/2 - 36
	if each < splitCols*8*a.fontScale {
		a.sidebarHidden = true
	}
}

func (a *App) selectPane(r Route, id, title string) {
	a.used()
	top := a.top()
	if top == nil || top.Machine != r.Machine || top.Session != r.Session {
		return
	}
	next := Route{Kind: routePane, Machine: r.Machine, Session: r.Session, Window: id, Title: title}
	switch top.Kind {
	case routePane:
		if a.lay.Panes != 1 {
			next.Kind = routeSession
			next.Title = r.Session
		}
		a.stack = a.stack[:len(a.stack)-1]
		a.Open(next, false)
	case routeSession:
		top.Window = id
	default:
		return
	}
	a.titles[next.key()] = title
	a.focusTerm = next.key()
}
