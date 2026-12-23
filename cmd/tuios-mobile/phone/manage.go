package phone

import (
	"strings"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

type askState struct {
	split bool
	title string
	note  string
	ok    string
	value string
	input bool
	risky bool
	focus bool
	run   func(value string)
}

func (a *App) askName(title, ok, value string, run func(string)) {
	a.ask = &askState{title: title, ok: ok, value: value, input: true, focus: true, run: run}
}

func (a *App) askSure(title, note, ok string, run func()) {
	a.ask = &askState{title: title, note: note, ok: ok, risky: true, run: func(string) { run() }}
}

func (a *App) askSheet(c *ui.Context, s *Style) {
	q := a.ask
	ui.Overlay(c, func() {
		w, h := c.Size()
		scrim := ui.Box(c.Key("ask-scrim")).Absolute().Left(0).Top(0).Size(w, h).Background(s.Scrim)
		if scrim.Clicked() {
			a.ask = nil
		}
		sw := min(w, 560)
		_, _, bottom, _ := c.SafeArea()
		sheet := ui.Column(c.Key("ask")).Absolute().Left((w-sw)/2).Bottom(0).Width(sw).
			Padding(10, 24, 24+bottom, 24).Gap(16).Background(s.Sheet).Radius(appui.SheetRadius, appui.SheetRadius, 0, 0)
		if !s.Dark {
			sheet.Shadow(0, -8, 40, -8, ui.RGBA(20, 20, 30, 0.18))
		} else {
			sheet.Border(1, s.Line)
		}
		sheet.Children(func() {
			ui.Row(c).Justify(ui.Center).Children(func() {
				ui.Box(c).Size(36, 5).Radius(2.5).Background(s.Line2)
			})
			if q.split {
				s.paneTitle(c, q.title, s.Type.RowName).SingleLine().Ellipsis("...")
				a.splitChoices(c, s, q)
				return
			}
			s.Txt(c, q.title, s.Type.RowName, s.Text).Wrap()
			if q.note != "" {
				s.Txt(c, q.note, s.Type.RowLine, s.Text2).Wrap()
			}
			done := false
			if q.input {
				ui.Row(c).Height(52).Radius(26).Background(s.Well).Padding(0, 20).AlignItems(ui.Center).Children(func() {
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
			ui.Row(c).Gap(12).Children(func() {
				if s.Pill(c.Key("ask-cancel"), "Cancel", btnSecondary, 50).Grow(1).Basis(0).Clicked() {
					a.ask = nil
				}
				kind := btnPrimary
				if q.risky {
					kind = btnDanger
				}
				ok := s.Pill(c.Key("ask-ok"), q.ok, kind, 50).Grow(1).Basis(0)
				if q.risky {
					ok.Background(s.Fill2)
				}
				if ok.Clicked() {
					done = true
				}
			})
			if done && (!q.input || strings.TrimSpace(q.value) != "") {
				a.ask = nil
				v := strings.TrimSpace(q.value)
				go q.run(v)
			}
		})
	})
}

func (a *App) do(machine, verb string, params map[string]any, fail string) (map[string]any, bool) {
	out, err := a.B.Do(machine, verb, params)
	if err != nil {
		a.Toast(fail + ": " + err.Error())
		return nil, false
	}
	a.pending <- func() { a.listGen++ }
	a.B.Refresh()
	a.redraw()
	return out, true
}

func (a *App) renamePane(r Route, name string) {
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

func (a *App) closePane(r Route, name string) {
	a.askSure("Close the pane "+name+"?", "The program in the pane stops.", "Close the pane", func() {
		if _, ok := a.do(r.Machine, "close-window", map[string]any{"session": r.Session, "window": r.Window}, "The pane did not close"); ok {
			a.pending <- func() {
				if top := a.top(); top != nil && top.key() == r.key() {
					a.Back()
				}
			}
		}
	})
}

func (a *App) newPane(machine, session string) {
	go func() {
		out, ok := a.do(machine, "new-window", map[string]any{"session": session, "focus": false}, "The pane did not open")
		if !ok {
			return
		}
		id, _ := out["window_id"].(string)
		name, _ := out["name"].(string)
		if id != "" {
			a.pending <- func() { a.openPane(machine, session, id, name, "") }
		}
	}()
}

func (a *App) newSession(machine string) {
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
	go func() {
		ws, _ := a.B.Windows(r.Machine, r.Session)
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
	b := s.IconButton(c.Key("new-session"), "plus", "New session", 48, true)
	if len(up) == 1 {
		if b.Clicked() {
			a.newSession(up[0])
		}
		return
	}
	b.PopoverMenuButton(func(m *ui.Menu) {
		for _, name := range up {
			if m.Item("New session on " + name).Chosen() {
				a.newSession(name)
			}
		}
	}, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd})
}

func (a *App) sessionMenu(c *ui.Context, s *Style, r Route) {
	s.IconButton(c.Key("session-menu"), "ellipsis", "Session menu", 48, true).PopoverMenuButton(func(m *ui.Menu) {
		if m.Item("New pane").Chosen() {
			a.newPane(r.Machine, r.Session)
		}
		if a.canPreview() && m.Item("Preview").Chosen() {
			a.Open(Route{Kind: routePreview, Machine: r.Machine, Session: r.Session, Title: r.Session}, false)
		}
		if m.Item("Rename the session").Chosen() {
			a.renameSession(r)
		}
		if m.Item("End the session").Chosen() {
			a.endSession(r)
		}
	}, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd})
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

func (a *App) splitButton(c *ui.Context, s *Style, r Route) {
	button := ui.ButtonBase(c.Key("split-" + r.Window)).Label("Split").Height(48).Shrink(0).Center()
	button.Children(func() {
		ui.Row(c).Height(32).Radius(16).PaddingX(10).Gap(6).AlignItems(ui.Center).Background(s.Fill2).Children(func() {
			splitDiagram(c, s, false, 18, 15)
			s.Txt(c, "Split", fontNav, s.Text)
		})
	})
	if button.Clicked() {
		a.ask = &askState{split: true, title: "Split " + r.Title, run: func(side string) {
			out, ok := a.do(r.Machine, "split-window", map[string]any{"session": r.Session, "window": r.Window, "focus": false, "side": side}, "The pane did not split")
			if !ok {
				return
			}
			id, _ := out["window_id"].(string)
			if id == "" {
				a.Toast("The pane ID is missing. Open the session again.")
				return
			}
			name, _ := out["name"].(string)
			if name == "" {
				name = id
			}
			a.pending <- func() {
				top := a.top()
				if top == nil || top.Machine != r.Machine || top.Session != r.Session {
					return
				}
				if top.Kind == routePane && top.Window != r.Window {
					return
				}
				a.selectPane(r, id, name)
			}
			a.redraw()
		}}
	}
}

func (a *App) selectPane(r Route, id, title string) {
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

func (a *App) splitChoices(c *ui.Context, s *Style, q *askState) {
	ui.Row(c).Gap(12).Children(func() {
		for _, choice := range []struct{ label, side string }{{"Right", "right"}, {"Below", "down"}} {
			b := ui.ButtonBase(c.Key(choice.side)).Label(choice.label).Grow(1).Basis(0).Height(108).Column().Center().Gap(10).Radius(18).Background(s.Fill)
			b.Children(func() {
				splitDiagram(c, s, choice.side == "down", 58, 40)
				s.Txt(c, choice.label, s.Type.RowName, s.Text)
			})
			if b.Clicked() {
				a.ask = nil
				go q.run(choice.side)
			}
		}
	})
	if s.Pill(c.Key("ask-cancel"), "Cancel", btnSecondary, 50).Clicked() {
		a.ask = nil
	}
}
