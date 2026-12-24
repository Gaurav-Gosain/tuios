package phone

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

const cardRows = 4

type project struct {
	machine, name, where string
	away                 bool
}

func (p project) route(kind routeKind) Route {
	return Route{Kind: kind, Machine: p.machine, Session: p.name, Title: p.name}
}

func projectsOf(ms []Machine, only string) []project {
	var out []project
	for _, m := range ms {
		if only != "" && m.Name != only {
			continue
		}
		for _, ss := range m.State.Sessions {
			out = append(out, project{machine: m.Name, name: ss.Name, where: meta(m.Name, shortPath(cmp.Or(ss.Folder(), ss.Dir))), away: !m.Up()})
		}
	}
	return out
}

func (a *App) agentsOf(b Inbox, m *Machine, session string) []entry {
	if m == nil {
		return nil
	}
	var out []entry
	listed := map[string]bool{}
	for _, rows := range [][]Row{questions(b), b.Failed, b.Working, b.Done, b.Snoozed} {
		for _, r := range rows {
			if r.Machine == m.Name && r.Session() == session {
				out = append(out, a.entries([]Row{r})...)
				listed[r.Window()] = true
			}
		}
	}
	for _, ag := range m.State.Agents {
		if ag.Session == session && ag.Host == "" && !listed[ag.Window] && !bare(ag) {
			out = append(out, entryOf(Row{Machine: m.Name, Agent: &ag, State: ag.State, Since: ag.StateAt}))
		}
	}
	return out
}

func (a *App) projects() {
	known := func() bool {
		a.on()
		return len(a.snap.Machines) > 0
	}
	a.main(fixed("Projects"), nil, true, func() {
		ui.Show(func() bool { return !known() }, func() { column(s.MaxWidth(440)).Children(a.connect) })
		a.awayMachines()
		a.projectList(func() bool { return a.lay.Get().Width >= appui.Expanded }, func() bool { return true }, func(to Route) { a.Open(to, false) })
	})
}

func (a *App) projectList(two, answers func() bool, to func(Route)) {
	only := ui.NewSignal("")
	chosen, menu := ui.NewSignal(project{}), ui.NewSignal(false)
	list := ui.NewMemoFunc(func() []project {
		a.on()
		one := only.Get()
		if a.machineOf(one) == nil {
			one = ""
		}
		return projectsOf(a.snap.Machines, one)
	}, slices.Equal)
	known := func() bool {
		a.on()
		return len(a.snap.Machines) > 0
	}
	open := func(p project) {
		chosen.Set(p)
		menu.Set(true)
	}
	still := a.still(func() string {
		var keys []string
		for _, p := range list.Get() {
			keys = append(keys, p.machine+"/"+p.name)
			for _, e := range a.agentsOf(a.inbox.Get(), a.machineOf(p.machine), p.name) {
				keys = append(keys, e.key)
			}
		}
		return strings.Join(keys, "\n")
	})
	first := ui.NewMemo(func() string {
		for _, p := range list.Get() {
			for _, e := range a.agentsOf(a.inbox.Get(), a.machineOf(p.machine), p.name) {
				if e.waits {
					return e.key
				}
			}
		}
		return ""
	})
	agent := func(e entry) {
		hairline(16)
		a.projectAgent(e, to)
		if !e.waits {
			return
		}
		ui.Show(answers, func() {
			q := a.askedAt(e.key)
			column(s.Gap(12), s.Padding(0, 16, 14, 16)).Children(func() {
				q.says()
				a.cardAnswers(q, func() bool { return first.Get() == e.key }, still, func() { to(e.to) })
			})
		})
	}
	a.machineFilter(only)
	cards := func(keep func(i int) bool) func() {
		return func() {
			part := ui.NewMemoFunc(func() []project {
				var out []project
				for i, p := range list.Get() {
					if keep(i) {
						out = append(out, p)
					}
				}
				return out
			}, slices.Equal)
			column(s.PaddingTop(12), s.Gap(12)).Children(func() {
				ui.For(part, func(p project) string { return p.machine + "\x00" + p.name }, func(p project) { a.projectCard(p, open, agent) })
			})
		}
	}
	ui.Show(two, func() {
		a.columns(cards(func(i int) bool { return i%2 == 0 }), cards(func(i int) bool { return i%2 == 1 }))
	}, cards(func(int) bool { return true }))
	ui.Show(func() bool { return known() && len(list.Get()) == 0 }, func() {
		column(s.Padding(40, 0, 0, 0), s.Gap(8)).Children(func() {
			txt("No projects yet", font.Sheet, tone.Text)
			txt("A project is a place on a machine where your agents and terminals work.", font.Body, tone.Text2)
		})
	})
	ui.Show(func() bool { return known() && len(a.upMachines(only.Get())) > 0 }, func() {
		row(s.PaddingTop(20)).Children(func() {
			button("New project", lookPlain, func() { a.newProject(only.Peek()) })
		})
	})
	ui.DynamicOn(chosen.Get, func(p project) {
		if p.name != "" {
			a.sheet(menu, p.name, 0.62, func() { a.projectMenu(p, menu) })
		}
	})
}

func (a *App) machineFilter(only *ui.Signal[string]) {
	names := ui.NewMemoFunc(func() []string {
		a.on()
		out := []string{""}
		for _, m := range a.snap.Machines {
			out = append(out, m.Name)
		}
		return out
	}, slices.Equal)
	ui.Show(func() bool { return len(names.Get()) > 2 }, func() {
		ui.Row().Style(s.Overflow(s.ScrollX), s.NoShrink(true), s.MarginX(-margin), s.PaddingX(margin), s.PaddingBottom(4), s.Gap(6)).Children(func() {
			ui.For(names, func(n string) string { return n }, func(n string) {
				on := func() bool { return only.Get() == n }
				word := n
				if n == "" {
					word = "All"
				}
				chip := tap(word, func() { only.Set(n) }).AccessSelected(on)
				chip.Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(8), s.PaddingX(16), s.Radius(22), s.Background(func() s.Color {
					if on() {
						return tone.Fill2
					}
					return tone.Fill
				})).Children(func() {
					if n != "" {
						ui.Box().Style(s.Size(s.Px(8)), s.Radius(4), s.NoShrink(true), s.Background(func() s.Color {
							a.on()
							if m := a.machineOf(n); m != nil {
								return machineLamp(*m).color()
							}
							return tone.Text3
						}))
					}
					txt(word, font.Line, tone.Text2).Style(s.NoWrap(true), s.TextColor(func() s.Color {
						if on() {
							return tone.Text
						}
						return tone.Text2
					}))
				})
			})
		})
	})
}

func (a *App) projectCard(p project, menu func(project), agent func(entry)) {
	all := ui.NewSignal(false)
	agents := ui.NewMemoFunc(func() []entry {
		a.on()
		return a.agentsOf(a.inbox.Get(), a.machineOf(p.machine), p.name)
	}, equalEntries)
	shown := ui.NewMemoFunc(func() []entry {
		if es := agents.Get(); !all.Get() && len(es) > cardRows+1 {
			return es[:cardRows]
		}
		return agents.Get()
	}, equalEntries)
	card(func() {
		row(s.Gap(8), s.Padding(8, 12, 8, 6)).Children(func() {
			tap("Menu of "+p.name+", "+p.where, func() { menu(p) }).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Padding(4, 10), s.Radius(14), s.Direction(s.Vertical), s.Align(s.Stretch), s.Gap(1)).Children(func() {
				row(s.Gap(5)).Children(func() {
					line(p.name, font.Header, tone.Text).Style(s.Shrink(1), s.MinWidth(0))
					Icon("chevron-down", 16, tone.Text3)
				})
				line(p.where, font.Small, tone.Text3)
			})
			iconButton("terminal", "Open the terminal of "+p.name, func() { a.Open(p.route(routeSession), false) })
			iconButton("plus", "Start an agent in "+p.name, func() { a.startIn(p.route(routeSession)) }).Disabled(p.away)
		})
		ui.For(shown, func(e entry) string { return e.key }, agent)
		ui.Show(func() bool { return len(agents.Get()) > len(shown.Get()) }, func() {
			hairline(16)
			more := func() string { return "Show all " + strconv.Itoa(len(agents.Get())) + " agents" }
			tap(more, func() { all.Set(true) }).Style(s.Padding(12, 16)).Children(func() { txt(more, font.Line, tone.Text2) })
		})
	})
}

func (a *App) projectAgent(e entry, to func(Route)) {
	open := func() bool {
		r, ok := a.top()
		return ok && a.wide() && a.path(r) == a.path(e.to)
	}
	face := tap(strings.TrimSuffix(e.name+", "+strings.TrimSpace(e.asks+" "+e.words), ", "), func() { to(e.to) }).AccessSelected(open).
		Style(s.Direction(s.Horizontal), s.Align(s.Start), s.Gap(12), s.Padding(12, 16), s.Background(func() s.Color {
			if open() {
				return tone.Sel
			}
			return s.Transparent
		})).Children(func() {
		ui.Box().Style(s.PaddingTop(2)).Children(func() { tile(e.harness, appui.PhoneTile, e.lamp, tone.Raised) })
		column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
			row(s.Gap(8)).Children(func() {
				line(e.name, font.Name, tone.Text).Style(s.Grow(1), s.Basis(0))
				txt(func() string {
					a.clock.Get()
					return Age(a.now(), e.since, e.timer)
				}, font.Line, tone.Text3).Style(s.FontFeatures("cv11, ss01, tnum"), s.NoWrap(true))
			})
			e.about()
		})
	})
	if e.seen != "" {
		a.lights(face, e.seen)
	}
}

func (a *App) projectMenu(p project, open *ui.Signal[bool]) {
	then := func(fn func()) func() {
		return func() {
			open.Set(false)
			fn()
		}
	}
	to := func(kind routeKind) func() { return then(func() { a.Open(p.route(kind), false) }) }
	look := func() bool {
		a.on()
		return a.viewOnly(p.machine)
	}
	ui.Show(look, func() {
		card(func() {
			item{Icon: "circle-alert", Name: fixed(onlyLook), Value: fixed("Allow"), First: true, Tap: then(func() { a.offerAccess(p.machine, a.lastGrantOf(p.machine, "write")) })}.show()
		})
	})
	card(func() {
		item{Icon: "terminal", Name: fixed("Open the terminal"), First: true, NoChevron: true, Tap: to(routeSession)}.show()
		item{Icon: "folder", Name: fixed("Files"), NoChevron: true, Tap: to(routeFiles)}.show()
	})
	card(func() {
		item{Icon: "pencil", Name: fixed("Rename the project"), First: true, NoChevron: true, Tap: then(func() { a.renameSession(p.route(routeSession)) })}.show().Disabled(look)
		item{Icon: "trash-2", Name: fixed("End the project"), Line: fixed("Its terminals close, and the programs in them stop"), NoChevron: true, Tap: then(func() { a.endSession(p.route(routeSession)) })}.show().Disabled(look)
	})
}

func (a *App) upMachines(only string) []string {
	a.on()
	var out []string
	for _, m := range a.snap.Machines {
		if m.Up() && (only == "" || m.Name == only) {
			out = append(out, m.Name)
		}
	}
	return out
}
