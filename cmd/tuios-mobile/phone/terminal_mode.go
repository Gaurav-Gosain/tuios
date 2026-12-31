package phone

import (
	"cmp"
	"slices"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func (a *App) terminalsOnly() bool {
	return a.Settings().OnlyTerminals || len(a.snap.Machines) > 0 && len(a.eligible) == 0
}

func (a *App) sessionWord() string {
	if a.terminalsOnly() {
		return "session"
	}
	return "project"
}

func (a *App) agentsOn(machine string) bool {
	if a.terminalsOnly() {
		return false
	}
	m := a.machineOf(machine)
	return m == nil || !m.State.AgentsDisabled
}

func (a *App) readSnapshot() {
	a.snap = a.B.Snapshot()
	a.noteSeen()
	a.eligible = make([]Machine, 0, len(a.snap.Machines))
	for i := range a.snap.Machines {
		st := &a.snap.Machines[i].State
		if a.Settings().OnlyTerminals || st.AgentsDisabled {
			st.AgentsDisabled = true
			st.Agents, st.Items, st.Inbox = nil, nil, appui.Inbox{}
			st.Grown, st.Tasked = nil, 0
		} else {
			a.eligible = append(a.eligible, a.snap.Machines[i])
		}
	}
}

func (a *App) screenMode() string {
	a.on()
	if a.Settings().ChooseMode {
		return "first"
	}
	if a.Settings().OnlyTerminals {
		return "terminals"
	}
	var off strings.Builder
	for _, m := range a.snap.Machines {
		if m.State.AgentsDisabled {
			off.WriteString(m.Name)
			off.WriteByte(0)
		}
	}
	if a.terminalsOnly() {
		off.WriteByte(0)
	}
	return off.String()
}

func (a *App) available(r Route) Route {
	if a.agentsOn(r.Machine) {
		return r
	}
	if r.Harness != "" {
		r.Title, r.Harness = r.Session, ""
	}
	switch r.Kind {
	case routeTalk, routeThread, routeItem, routeStep, routeReview, routeCheckpoint, routeCheckpoints,
		routeBoard, routeOutbox, routeNotifications, routeLiveCard:
		if r.Session != "" {
			return Route{Kind: routeSession, Machine: r.Machine, Session: r.Session, Window: r.Window, Title: r.Session}
		}
		if last := a.lastStage(); last.Machine != "" && (r.Machine == "" || r.Machine == last.Machine) {
			return last
		}
		if m := a.machineOf(r.Machine); m != nil {
			for _, ss := range m.State.Sessions {
				return Route{Kind: routeSession, Machine: r.Machine, Session: ss.Name, Title: ss.Name}
			}
			return Route{Kind: routeMachine, Machine: r.Machine, Title: r.Machine}
		}
		return Route{Kind: routeSession, Title: "Terminals"}
	case routePane, routeSession:
		r.Title, r.Harness = r.Session, ""
	}
	return r
}

func (a *App) tabsShown() []Tab {
	if a.terminalsOnly() {
		return []Tab{TabHome, TabTerminal, TabMore}
	}
	return []Tab{TabHome, TabProjects, TabTerminal, TabMore}
}

func (a *App) chooseMode() {
	a.warmFonts()
	a.scroll(false, func() {
		column(s.Width(s.Fill), s.MaxWidth(readWidth), s.AlignSelf(s.Center), s.PaddingTop(40), s.Gap(12)).Children(func() {
			a.lead(fixed("How do you want to use tuios?"), fixed("You can change this later in Settings."))
			pick := func(only bool) func() {
				return func() {
					a.setSettings(func(x *Settings) { x.OnlyTerminals = only; x.ChooseMode = false })
					if len(a.snap.Machines) == 0 {
						a.start(TabHome, Route{Kind: routePair, N: firstPair, Title: "Connect a machine"})
					}
				}
			}
			button("Terminals and agents", lookMain, pick(false))
			button("Only terminals", lookPlain, pick(true))
		})
	})
}

func (a *App) terminalHome() {
	grid := func() bool { return a.wide() && !a.lay.Get().Short }
	buttons := func() {
		ui.Show(func() bool { a.on(); return !grid() && a.lastStage().Session != "" }, func() {
			ui.DynamicOn(func() bool { a.on(); return a.Settings().PhonePreview }, func(on bool) {
				label := "Show preview"
				if on {
					label = "Hide preview"
				}
				el := iconButton("monitor", label, func() { a.setSettings(func(x *Settings) { x.PhonePreview = !on }) })
				if on {
					el.Style(s.Background(tone.Fill))
				}
			})
		})
	}
	a.mainWith(mainHead{title: fixed("Terminals"), refresh: true, buttons: buttons}, func() {
		recent := ui.NewMemoFunc(func() []Machine { a.on(); return a.recentMachines() }, func(x, y []Machine) bool {
			return slices.EqualFunc(x, y, func(a, b Machine) bool { return a.Name == b.Name && slices.Equal(a.State.Sessions, b.State.Sessions) })
		})
		known := func() bool { a.on(); return len(a.snap.Machines) > 0 }
		ui.Show(known, func() {
			ui.Show(grid, func() {
				a.sessionGrid(recent)
			}, func() {
				column(s.MaxWidth(readWidth), s.Width(s.Fill), s.AlignSelf(s.Center)).Children(func() {
					ui.DynamicOn(func() Route {
						a.on()
						if a.Settings().PhonePreview {
							return a.lastStage()
						}
						return Route{}
					}, func(r Route) {
						if r.Session != "" {
							column(s.PaddingTop(12)).Children(func() { a.sessionCard(r, "", 4, func() int { return 4 }, make(chan struct{}, 1)) })
						}
					})
					names := ui.NewMemoFunc(func() []string {
						var out []string
						for _, m := range recent.Get() {
							out = append(out, m.Name)
						}
						return out
					}, slices.Equal)
					ui.For(names, func(n string) string { return n }, func(n string) { a.terminalMachine(n, recent) })
				})
			})
		}, a.connectUnder)
	})
}

func (a *App) recentMachines() []Machine {
	ms := slices.Clone(a.snap.Machines)
	last := a.lastStage()
	for i := range ms {
		m := &ms[i]
		m.State.Sessions = slices.Clone(m.State.Sessions)
		slices.SortStableFunc(m.State.Sessions, func(x, y dc.SessionRow) int {
			if m.Name == last.Machine {
				if d := after(x.Name == last.Session) - after(y.Name == last.Session); d != 0 {
					return d
				}
			}
			return cmp.Compare(y.LastActive, x.LastActive)
		})
	}
	recent := func(m Machine) int64 {
		if len(m.State.Sessions) > 0 {
			return m.State.Sessions[0].LastActive
		}
		return -1
	}
	slices.SortStableFunc(ms, func(x, y Machine) int {
		return cmp.Or(after(x.Name == last.Machine)-after(y.Name == last.Machine), cmp.Compare(recent(y), recent(x)))
	})
	return ms
}

func (a *App) terminalMachine(name string, recent *ui.Memo[[]Machine]) {
	of := a.machineIn(name)
	column(s.PaddingTop(12), s.Gap(8)).Children(func() {
		card(func() {
			item{Icon: "laptop", Name: fixed(name), Line: func() string { return machineWords(of()) }, First: true, Dot: func() s.Color { return machineLamp(of()).color() }, Tap: func() { a.Open(Route{Kind: routeMachine, Machine: name, Title: name}, false) }}.show().Style(s.Background(tone.Accent.Alpha(0.07)))
			ui.Show(func() bool {
				state := of().Status.State
				return state == dc.TransportDown || state == dc.TransportConnecting
			}, func() {
				hairline(16)
				button("Try again", lookQuiet, func() { a.B.Retry(name) }).Disabled(func() bool { return of().Status.State != dc.TransportDown })
			})
			sessions := ui.NewMemoFunc(func() []dc.SessionRow {
				for _, m := range recent.Get() {
					if m.Name == name {
						return m.State.Sessions
					}
				}
				return nil
			}, slices.Equal)
			ui.For(sessions, func(ss dc.SessionRow) string { return ss.Name + "\x00" + ss.Cwd }, func(ss dc.SessionRow) {
				r := Route{Kind: routeSession, Machine: name, Session: ss.Name, Title: ss.Name}
				it := item{Icon: "terminal", Name: fixed(ss.Name), Tap: func() { a.openFromHome(r) }, Path: true}
				if dir := ss.Folder(); dir != "" {
					it.Line = fixed(a.fs.short(name, dir))
				}
				it.show()
			})
			ui.Show(func() bool { return of().Up() && len(sessions.Get()) == 0 }, func() {
				column(s.Padding(16), s.Gap(12)).Children(func() {
					txt("No terminal is open.", font.Body, tone.Text2)
					button("New terminal", lookMain, func() { a.newSession(name) })
				})
			})
		})
	})
}
