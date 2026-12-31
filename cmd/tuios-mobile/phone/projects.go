package phone

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const cardRows = 4

type project struct {
	machine, name, dir string
	id, daemon         string
	away, tells        bool
}

func (p project) target() Target {
	return Target{Machine: p.machine, Daemon: p.daemon, Session: p.name, SessionID: p.id}
}

func (p project) key() string { return p.machine + "\x00" + cmp.Or(p.id, p.name) }

func (p project) where() string { return meta(p.machine, p.dir) }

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
			out = append(out, project{machine: m.Name, name: ss.Name, id: ss.ID, daemon: m.State.Daemon, dir: shortPath(cmp.Or(ss.Folder(), ss.Dir)), away: !m.Up()})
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
			out = append(out, a.entries([]Row{{Machine: m.Name, Agent: &ag, State: ag.State, Since: ag.StateAt}})...)
		}
	}
	return out
}

func (a *App) projects() {
	known := func() bool {
		a.on()
		return len(a.snap.Machines) > 0
	}
	only := ui.NewSignal("")
	roomy := func() bool { return a.lay.Get().Width >= appui.Medium && a.scale() < hugeText }
	a.mainWith(mainHead{title: fixed("Projects"), refresh: true, buttons: func() {
		ui.Show(func() bool {
			a.on()
			return slices.ContainsFunc(a.snap.Machines, Machine.Up) && slices.ContainsFunc(a.snap.Machines, func(m Machine) bool {
				return len(m.State.Sessions) > 0 && (only.Get() == "" || only.Get() == m.Name)
			})
		}, func() {
			fresh := func() { a.newProject(only.Peek()) }
			ui.Show(roomy, func() {
				tap("New project", fresh).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.MinHeight(48), s.Padding(8, 18, 8, 16), s.Radius(controlRadius), raisedStyle).Children(func() {
					Icon("folder-plus", 20, tone.Text2)
					txt("New project", font.Button, tone.Text)
				})
			}, func() { iconButton("folder-plus", "New project", fresh) })
		})
	}}, func() {
		ui.Show(func() bool { return !known() }, a.connectUnder)
		a.awayBut(func(m Machine) bool { return len(m.State.Sessions) > 0 })
		a.projectList(func() bool { return a.lay.Get().Width >= appui.Expanded }, only, func(to Route) { a.Open(to, false) })
	})
}

func (a *App) projectList(two func() bool, only *ui.Signal[string], to func(Route)) {
	foot := only == nil
	if foot {
		only = ui.NewSignal("")
	}
	chosen, menu := ui.NewSignal(project{}), ui.NewSignal(false)
	every := ui.NewMemoFunc(func() []project {
		a.on()
		one := only.Get()
		if a.machineOf(one) == nil {
			one = ""
		}
		out := projectsOf(a.snap.Machines, one)
		waits := map[string]bool{}
		for _, r := range questions(a.inbox.Get()) {
			waits[r.Machine+"\x00"+r.Session()] = true
		}
		slices.SortStableFunc(out, func(x, y project) int {
			return after(waits[x.machine+"\x00"+x.name]) - after(waits[y.machine+"\x00"+y.name])
		})
		told := map[string]bool{}
		for i := range out {
			out[i].tells = out[i].away && !told[out[i].machine]
			told[out[i].machine] = true
		}
		return out
	}, slices.Equal)
	known := func() bool {
		a.on()
		return len(a.snap.Machines) > 0
	}
	open := func(p project) {
		chosen.Set(p)
		menu.Set(true)
	}
	a.machineFilter(only)
	cards := func(keep func(i int) bool) func() {
		return func() {
			const firstCards = 2
			part := ui.NewMemoFunc(func() []project {
				var out []project
				for i, p := range every.Get() {
					if keep(i) {
						out = append(out, p)
					}
				}
				return out
			}, slices.Equal)
			head := ui.NewMemoFunc(func() []project {
				ps := part.Get()
				if len(ps) > firstCards {
					return ps[:firstCards]
				}
				return ps
			}, slices.Equal)
			tail := ui.NewMemoFunc(func() []project {
				ps := part.Get()
				if len(ps) <= firstCards {
					return nil
				}
				return ps[firstCards:]
			}, slices.Equal)
			tailReady := ui.NewSignal(false)
			dead := false
			ui.OnCleanup(func() { dead = true })
			ui.AfterFrame(func() {
				if !dead {
					tailReady.Set(true)
				}
			})
			column(s.PaddingTop(12), s.Gap(16)).Children(func() {
				list(head, project.key, func(_ string, _ func() project, content func(func(project))) {
					content(func(p project) { a.projectCard(p, open, to) })
				})
				ui.Show(func() bool { return tailReady.Get() && len(tail.Get()) > 0 }, func() {
					column(s.Gap(16)).Children(func() {
						list(tail, project.key, func(_ string, _ func() project, content func(func(project))) {
							content(func(p project) { a.projectCard(p, open, to) })
						})
					})
				})
			})
		}
	}
	ui.Show(two, func() {
		a.columns(cards(func(i int) bool { return i%2 == 0 }), cards(func(i int) bool { return i%2 == 1 }))
	}, cards(func(int) bool { return true }))
	ui.Show(func() bool { return known() && len(every.Get()) == 0 }, func() {
		column(s.Align(s.Center), s.PaddingTop(a.stepTop(40)), s.Gap(12)).Children(func() {
			Icon("folder", 36, tone.Text2)
			txt("No projects yet", font.Sheet, tone.Text)
			txt("A project keeps your terminals and agents together in one folder.", font.Body, tone.Text2).Style(s.TextAlign(s.Center), s.MaxWidth(360))
		})
		if !foot {
			ui.Show(func() bool { return len(a.upMachines(only.Get())) > 0 }, func() {
				row(s.PaddingTop(20), s.Justify(s.Center)).Children(func() { button("New project", lookMain, func() { a.newProject(only.Peek()) }) })
			})
		}
	})
	if foot {
		ui.Show(func() bool { return known() && len(a.upMachines(only.Get())) > 0 }, func() {
			row(s.PaddingTop(20)).Children(func() {
				button("New project", lookPlain, func() { a.newProject(only.Peek()) })
			})
		})
	}
	ui.DynamicOn(chosen.Get, func(p project) {
		if p.name != "" {
			a.sheet(menu, p.name, 0.78, func() { a.projectMenu(p, menu) })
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
		at := ui.NewScrollState()
		withMark(ui.Row().TrackScroll(at).Style(s.Overflow(s.ScrollX), s.NoShrink(true), s.MarginX(-margin), s.PaddingX(margin), s.PaddingBottom(4), s.Gap(8)), MarkWide).Children(func() {
			ui.For(names, func(n string) string { return n }, func(n string) {
				on := func() bool { return only.Get() == n }
				word := n
				if n == "" {
					word = "All machines"
				}
				chip := tap(word, func() { only.Set(n) }).Role(ui.RoleTab).AccessSelected(on)
				inSight(chip, on, at)
				chip.Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(8), s.MinHeight(func() s.Length { return s.Px(min(48, touch*max(1, a.scale()))) }), s.PaddingX(12), s.Radius(12), s.Background(func() s.Color {
					if on() {
						return tone.PrimBg
					}
					return tone.Fill
				})).Children(func() {
					away := func() bool {
						a.on()
						m := a.machineOf(n)
						return m != nil && !m.Up()
					}
					ink := func() s.Color {
						if on() {
							return tone.PrimFg
						}
						return tone.Text
					}
					ui.Show(away, func() {
						Icon("wifi-off", 18, tone.Err).Style(s.TextColor(func() s.Color {
							if on() {
								return tone.PrimFg
							}
							return tone.Err
						}))
					})
					label := txt(word, font.Small, tone.Text).Style(s.TextColor(ink), s.SingleLine(true), s.FontWeight(600))
					if n != "" {
						label.Style(s.MaxWidth(func() s.Length { return s.Px(max(144, min(280, a.width()-192))) })).TruncateMiddle()
					}
				})
			})
		})
	})
}

func (a *App) projectCard(p project, menu func(project), to func(Route)) {
	all := ui.NewSignal(false)
	agents := ui.NewMemoFunc(func() []entry {
		a.on()
		return a.agentsOf(a.inbox.Get(), a.machineOf(p.machine), p.name)
	}, equalEntries)
	shown := ui.NewMemoFunc(func() []entry {
		es := agents.Get()
		if !all.Get() && len(es) > cardRows+1 {
			es = es[:cardRows]
		}
		if p.away {
			es = slices.Clone(es)
			for i := range es {
				es[i] = es[i].asPast()
			}
		}
		return es
	}, equalEntries)
	panel := column(cardStyle)
	panel.Children(func() {
		long := len([]rune(p.name)) > 16 || len([]rune(p.machine)) > 20
		stackActions := func() bool {
			w := panel.Size().Get().Width
			return w < 264 || long && w < 480
		}
		tight := func() bool { return stackActions() || panel.Size().Get().Width < 192+140*a.scale() }
		roomForFolder := func() bool { return stackActions() || panel.Size().Get().Width >= 320 }
		title := func() {
			row(s.Align(s.Start), s.Gap(4)).Children(func() {
				name := func(f appui.Font) {
					line(p.name, f, tone.Text).Style(s.Shrink(1)).TruncateMiddle()
					firstLine(f, func() { Icon("chevron-down", 18, tone.Text3) })
				}
				ui.Show(func() bool { return tight() && a.scale() >= hugeText }, func() { name(font.Name) }, func() { name(font.Sheet) })
			})
			row(s.Align(s.Center), s.Wrap(tight)).Children(func() {
				if p.away && !p.tells {
					ui.Box().Style(s.PaddingRight(6), s.NoShrink(true)).Children(func() { Icon("wifi-off", 14, tone.Err) })
				}
				pathLine(p.machine, font.Small, tone.Text3).Style(s.Shrink(1), s.MinWidth(0))
				if p.dir == "" {
					return
				}
				withMark(txt(func() string {
					if i := strings.LastIndex(p.dir, "/"); i > 0 && tight() && a.scale() >= hugeText {
						return "..." + p.dir[i:]
					}
					if tight() {
						return p.dir
					}
					return " · " + p.dir
				}, font.Small, tone.Text3).Style(s.SingleLine(true), s.NoShrink(true), s.MaxWidth(func() s.Length {
					if tight() {
						return s.Percent(100)
					}
					return s.Percent(65)
				}), s.Basis(func() s.Length {
					if tight() {
						return s.Percent(100)
					}
					return s.Auto
				})).TruncateMiddle(), MarkPath)
			})
		}
		head := row(s.Wrap(stackActions), s.Justify(s.End), s.Gap(4), s.Padding(8, 12, 8, 8), s.Dynamic(func() s.Attr {
			if tight() && a.scale() >= hugeText {
				return s.Of(s.PaddingY(4))
			}
			return s.Of()
		}), s.Background(tone.Accent.Alpha(0.07))).Children(func() {
			row(s.Grow(1), s.Basis(func() s.Length {
				if stackActions() {
					return s.Percent(100)
				}
				return s.Px(0)
			}), s.MinWidth(0), s.PaddingLeft(4), s.Gap(4)).Children(func() {
				ui.Show(roomForFolder, func() {
					tap("Files of "+p.name+" on "+p.machine, func() {
						a.Open(p.route(routeFiles), false)
					}).Style(s.Size(s.Px(48)), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(12)).Children(func() {
						row(s.Size(s.Px(homeTile)), s.Justify(s.Center), s.Radius(12), s.Background(tone.Accent.Alpha(0.1))).Children(func() { Icon("folder", 22, tone.Accent) })
					})
				})
				tap("Menu of "+p.name+", "+p.where(), func() { menu(p) }).Style(columnStyle, s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(48), s.Padding(4), s.Justify(s.Center), s.Radius(12), s.Gap(2)).Children(title)
			})
			act := func(icon, label string, fn func()) {
				iconButton(icon, label, func() {
					if p.away {
						if m := a.machineOf(p.machine); m != nil {
							a.say(awayWords(*m)+".", nil)
						}
						return
					}
					fn()
				}).Style(s.Radius(12), s.Background(tone.Raised), s.When(p.away, s.Opacity(0.55)))
			}
			act("terminal", "Open the terminal of "+p.name, func() { a.Open(p.route(routeSession), false) })
			if a.agentsOn(p.machine) {
				act("plus", "Start an agent in "+p.name, func() { a.startIn(p.route(routeSession)) })
			}
		})
		a.onHold(head, p.name, func() { column(s.Gap(1), s.Padding(16, 20)).Children(title) }, func() []act { return a.projectActs(p) })
		if p.tells {
			a.awayLine(p.machine)
		}
		ui.Show(func() bool { return len(shown.Get()) > 0 }, func() {
			column(s.PaddingY(4)).Children(func() {
				a.workRows(shown, func(e entry) {
					lines := 1
					if e.waits {
						lines = 2
					}
					a.projectAgent(e, lines, to)
				}, to, nil)
			})
		})
		ui.Show(func() bool { return len(agents.Get()) > len(shown.Get()) }, func() {
			more := func() string { return "Show all " + strconv.Itoa(len(agents.Get())) + " agents" }
			hairline(16)
			tap(more, func() { all.Set(true) }).Style(s.Padding(12, 20), s.MinHeight(48), s.Justify(s.Center)).Children(func() { txt(more, font.Line, tone.Accent).Style(s.FontWeight(600)) })
		})
	})
}

func (a *App) projectActs(p project) []act {
	if p.away {
		return nil
	}
	at := p.route(routeSession)
	out := []act{
		{icon: "terminal", name: "Open the terminal", run: func() { a.Open(at, false) }},
	}
	if a.agentsOn(p.machine) {
		out = append(out, act{icon: "plus", name: "Start an agent", run: func() { a.startIn(at) }})
	}
	out = append(out, act{icon: "folder", name: "Files", run: func() { a.Open(p.route(routeFiles), false) }})
	if a.viewOnly(p.machine) {
		return out
	}
	return append(out,
		act{icon: "pencil", name: "Rename the project", run: func() { a.renameSession(p.target()) }},
		act{icon: "trash-2", name: "End the project", danger: true, run: func() { a.endSession(p.target()) }})
}

func (e entry) asPast() entry {
	if e.timer {
		e.timer = false
		if first, rest, _ := strings.Cut(e.words, " "); strings.HasSuffix(first, "ing") {
			e.words = strings.TrimSpace("Was " + strings.ToLower(first) + " " + rest)
		}
	}
	e.lamp, e.waits, e.past = lampAway, false, true
	return e
}

func (a *App) awayLine(machine string) {
	now := func() Machine {
		a.on()
		if m := a.machineOf(machine); m != nil {
			return *m
		}
		return Machine{Name: machine}
	}
	down := func() bool { return now().Status.State == dc.TransportDown }
	below := func() bool { return a.scale() >= hugeText && a.lay.Get().Width < appui.Medium }
	again := func() {
		button("Try again", lookPlain, func() { a.B.Retry(machine) }).Label("Connect to "+machine+" again").Style(s.MinHeight(touch), s.Padding(8, 16))
	}
	column(s.Gap(10), s.Padding(8, 20, 10, 20)).Role(ui.RoleStatus).Children(func() {
		row(s.Gap(14)).Children(func() {
			ui.Show(down, func() { Icon("wifi-off", 20, tone.Err) }, func() { ui.Spinner().Style(s.Size(s.Px(18))) })
			column(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
				txt(func() string { return awayWords(now()) }, font.Line, tone.Text).Style(s.FontWeight(600))
				ui.Show(func() bool { return a.lastSeen(now()) != "" }, func() {
					txt(func() string { return a.lastSeen(now()) }, font.Small, tone.Text2)
				})
			})
			ui.Show(func() bool { return down() && !below() }, again)
		})
		ui.Show(func() bool { return down() && below() }, again)
	})
}

func (a *App) projectAgent(e entry, lines int, to func(Route)) {
	ink := tone.Text
	if e.past {
		ink = tone.Text2
	}
	open := func() bool {
		r, ok := a.top()
		return ok && a.wide() && a.path(r) == a.path(e.to)
	}
	alone := func() bool { return e.asks+e.words+e.why == "" && a.scale() < largeText }
	across := func() s.Alignment {
		if alone() {
			return s.Center
		}
		return s.Start
	}
	face := tap(strings.TrimSuffix(e.name+", "+strings.TrimSpace(e.asks+" "+e.words), ", "), func() { to(e.to) }).AccessSelected(open).
		Style(s.Direction(s.Horizontal), s.Align(across), s.Gap(12), s.Padding(8, 16), s.MinHeight(64), s.Background(func() s.Color {
			if open() {
				return tone.Sel
			}
			return s.Transparent
		})).Children(func() {
		ui.Box().Style(s.PaddingTop(func() float32 {
			if alone() {
				return 0
			}
			return 2
		})).Children(func() { a.tileOf(e.to, e.harness, homeTile, e.lamp, tone.Raised).Style(s.When(e.past, s.Opacity(0.6))) })
		column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
			row(s.Align(s.Start), s.Gap(8)).Children(func() {
				txt(e.name, font.Name, ink).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MaxLines(2))
				if e.past {
					return
				}
				firstLine(font.Name, func() {
					txt(func() string {
						a.clock.Get()
						return Age(a.now(), e.since, e.timer)
					}, font.Small, tone.Text3).Style(tabular, s.NoWrap(true))
				})
			})
			ui.Show(func() bool { return !alone() }, func() { a.doing(e, lines) })
		})
	})
	if e.seen != "" {
		a.lights(face, e.seen)
	}
}

func (a *App) doing(e entry, lines int) {
	color := tone.Text2
	switch e.lamp {
	case lampNeed:
		color = tone.Need
	case lampErr:
		color = tone.Err
	}
	txt(cmp.Or(e.asks, e.words), font.Line, color).Style(s.MaxLines(func() int {
		if a.scale() >= largeText {
			return max(lines, 2)
		}
		return lines
	}))
}

func firstLine(f appui.Font, content func()) ui.Element {
	size := textSize(f)
	return row(s.NoShrink(true), s.Height(func() s.Length { return s.Px(size() * f.Line / f.Size) })).Children(content)
}

func after(first bool) int {
	if first {
		return 0
	}
	return 1
}

func (a *App) projectMenu(p project, open *ui.Signal[bool]) {
	then := func(fn func()) func() {
		return func() {
			open.Set(false)
			fn()
		}
	}
	to := func(kind routeKind) func() {
		return then(func() {
			p.name = a.nameOf(p.target())
			a.Open(p.route(kind), false)
		})
	}
	look := func() bool {
		a.on()
		return a.viewOnly(p.machine)
	}
	still := func() bool {
		a.on()
		m := a.machineOf(p.machine)
		return look() || m == nil || !m.Up() || !m.State.Fresh()
	}
	ui.Watch(func() bool { return a.ended(p.target()) }, func(over, _ bool) {
		if over && open.Peek() {
			open.Set(false)
			a.say("The project "+p.name+" ended.", nil)
		}
	})
	ui.Show(look, func() {
		card(func() {
			item{Icon: "circle-alert", Name: fixed("Limited access"), Line: fixed(onlyLook), Value: fixed("Allow"), First: true, Tap: then(func() { a.offerAccess(p.machine, a.lastGrantOf(p.machine, "write")) })}.show()
		})
	})
	card(func() {
		item{Icon: "terminal", Name: fixed("Open the terminal"), First: true, NoChevron: true, Tap: to(routeSession)}.show()
		item{Icon: "folder", Name: fixed("Files"), NoChevron: true, Tap: to(routeFiles)}.show()
		if a.canPreview() {
			item{Icon: "monitor", Name: fixed("Preview"), Line: fixed("The web pages that run here"), NoChevron: true, Tap: to(routePreview)}.show()
		}
	})
	card(func() {
		item{Icon: "pencil", Name: fixed("Rename the project"), First: true, NoChevron: true, Tap: then(func() { a.renameSession(p.target()) })}.show().Disabled(still)
		item{Icon: "trash-2", Name: fixed("End the project"), Line: fixed("All its programs stop"), NoChevron: true, Danger: true, Tap: then(func() { a.endSession(p.target()) })}.show().Disabled(still)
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
