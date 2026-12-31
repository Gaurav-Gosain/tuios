package phone

import (
	"slices"
	"strconv"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type action struct {
	group, icon, name, line, also string
	run                           func()
}

func (a *App) goTo(kind routeKind, title string) func() {
	return func() { a.Open(Route{Kind: kind, Title: title}, false) }
}

func (a *App) actions() []action {
	var out []action
	if a.terminalsOnly() {
		out = append(out,
			action{"Screens", "plus", "New terminal", "", "new project session shell", func() { a.newProject("") }},
			action{"Screens", "house", "Show all terminals", "", "home sessions", func() { a.SetTab(TabHome) }})
	} else {
		out = append(out,
			action{"Agents", "plus", "Start an agent", "", "new run task", func() { a.newOpen.Set(true) }},
			action{"Agents", "layout-grid", "Open the board", "", "tasks to do kanban", a.goTo(routeBoard, "Board")},
			action{"Screens", "folder", "Show the projects", "", "sessions workspaces", func() { a.SetTab(TabProjects) }})
	}
	out = append(out,
		action{"Screens", "terminal", "Show the terminal", "", "shell pane command", func() { a.SetTab(TabTerminal) }})
	if !a.terminalsOnly() {
		out = append(out,
			action{"Screens", "layout-template", "Change the look of Home", "", "view questions projects", func() { a.SetTab(TabHome); a.homeOpen.Set(true) }})
	}
	out = append(out,
		action{"Files", "folder", "Open files", "", "browse send upload download", a.goTo(routeFiles, "Files")},
		action{"Files", "arrow-down", "Show transfers", "", "upload download", a.goTo(routeTransfers, "Transfers")},
		action{"This device", "plus", "Add a machine", "", "pair connect scan code host computer", a.goTo(routePair, "Add a machine")})
	if !a.terminalsOnly() {
		out = append(out,
			action{"This device", "bell", "Notifications", "", "alerts push sound", a.goTo(routeNotifications, "Notifications")})
	}
	return append(out, action{"This device", "settings-2", "Settings", "", "look dark light keys terminal", a.goTo(routeSettings, "Settings")})
}

func (a *App) settingActions() []action {
	page := a.goTo(routeSettings, "Settings")
	out := []action{
		{"Settings", "settings-2", "Appearance", "System, dark or light", "theme mode night day", page},
		{"Settings", "settings-2", "Colors", "tuios or gray", "theme grey", page},
		{"Settings", "terminal", "Fit terminals to this device", "", "size resize", page},
		{"Settings", "terminal", "Key bar", "When needed or always", "keyboard keys order esc ctrl", page},
		{"Settings", "command", "Keyboard shortcuts", "", "hotkeys chords", a.goTo(routeShortcuts, "Keyboard shortcuts")},
		{"Settings", "settings-2", "Key of this device", "", "public ssh copy", page},
	}
	if !a.terminalsOnly() && a.Hooks.KeepOn != nil {
		out = append(out, action{"Settings", "settings-2", "Keep the screen on while an agent works", "", "awake sleep lock dim display", page})
	}
	if a.Hooks.Feel != nil {
		out = append(out, action{"Settings", "settings-2", "Haptics", "", "vibration vibrate touch feedback", page})
	}
	if !a.terminalsOnly() && a.Hooks.LiveCard {
		out = append(out, action{"Settings", "bot", "Live card", "", "agents at work lock screen dynamic island tilly look", a.goTo(routeLiveCard, "Live card")})
	}
	if !a.terminalsOnly() && a.Hooks.PushStatus != nil {
		out = append(out, action{"Settings", "bell", "Notifications while the app is closed", "", "push unifiedpush ntfy background", a.goTo(routeNotifications, "Notifications")})
	}
	if a.Hooks.Version != "" {
		out = append(out, action{"Settings", "settings-2", "Version", a.Hooks.Version, "about build", page})
	}
	return out
}

func (a *App) things() []action {
	var projects, machines []action
	group := sentence(a.sessionWord()) + "s"
	for _, m := range a.snap.Machines {
		machines = append(machines, action{"Machines", "laptop", m.Name, "", "computer host", func() { a.Open(Route{Kind: routeMachine, Machine: m.Name, Title: m.Name}, false) }})
		for _, x := range m.State.Sessions {
			projects = append(projects, action{group, "folder", x.Name, "On " + m.Name, "session", func() { a.Open(Route{Kind: routeSession, Machine: m.Name, Session: x.Name, Title: x.Name}, false) }})
		}
	}
	return slices.Concat(projects, machines)
}

type searchResult struct {
	action
	agent *entry
}

func (a *App) matchingAgents(q string) []searchResult {
	b := a.inbox.Get()
	var agents []searchResult
	for _, group := range []struct {
		state string
		rows  []Row
	}{{"Needs you", questions(b)}, {"Stopped", b.Failed}, {"At work", b.Working}, {"Finished", b.Done}, {"Ready", b.Ready}, {"Snoozed", b.Snoozed}} {
		for _, r := range group.rows {
			x := action{group: "Your agents", name: r.Name(), line: group.state + " · " + meta(r.Session(), r.Machine), also: "conversation"}
			if x.match(q) {
				e := entryOf(r)
				x.run = func() { a.Open(e.to, false) }
				agents = append(agents, searchResult{x, &e})
			}
		}
	}
	return agents
}

func (x action) match(q string) bool {
	hay := strings.ToLower(x.name + " " + x.line + " " + x.also + " " + x.group)
	for _, w := range strings.Fields(strings.ToLower(q)) {
		if !strings.Contains(hay, w) {
			return false
		}
	}
	return true
}

func (a *App) more() {
	quick := func() bool { return !a.terminalsOnly() && a.lay.Get().Width < appui.Expanded }
	alerts := func() {
		item{Icon: "bell", Name: fixed("Notifications"), Value: a.notifyWord, First: true, Tap: a.goTo(routeNotifications, "Notifications")}.show()
	}
	a.mainWith(mainHead{title: fixed("More"), noSearch: true}, func() {
		tap("Search all actions", a.goTo(routeActions, "All actions")).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Start), s.MinHeight(48), s.MarginTop(4), s.Gap(12), s.Padding(8, 16), s.Radius(12), s.Background(tone.Fill)).Children(func() {
			Icon("search", 20, tone.Text2)
			txt(func() string {
				if a.scale() >= hugeText {
					return "Search"
				}
				return "Search all actions"
			}, font.Body, tone.Text2).Style(s.Shrink(1), s.MinWidth(0))
		})
		if !a.terminalsOnly() {
			ui.Show(quick, func() {
				tap(func() string { return "Notifications, " + a.notifyWord() }, a.goTo(routeNotifications, "Notifications")).Style(cardStyle, s.Direction(s.Horizontal), s.Align(s.Center), s.MarginTop(12), s.MinHeight(52), s.Padding(10, 16), s.Gap(12)).Children(func() {
					Icon("bell", 20, tone.Text2)
					column(s.Grow(1), s.Basis(0)).Children(func() {
						txt("Notifications", font.Line, tone.Text).Style(s.FontWeight(500))
						txt(a.notifyWord, font.Small, tone.Text2)
					})
					Icon("chevron-right", 18, tone.Text3)
				})
			})
			a.whileMore()
		}
		machines := func() {
			add := a.goTo(routePair, "Add a machine")
			known := func() bool { a.on(); return len(a.snap.Machines) > 0 }
			row(s.Wrap(true), s.Justify(s.SpaceBetween), s.PaddingTop(4)).Children(func() {
				section("Machines", "").Style(s.Padding(0), s.MinHeight(44))
				ui.Show(known, func() {
					tap("Add a machine", add).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4), s.MinHeight(48), s.Radius(12), s.MaxWidth(s.Percent(100))).Children(func() {
						Icon("plus", 18, tone.Accent)
						txt("Add a machine", font.Line, tone.Accent).Style(s.Shrink(1), s.MinWidth(0), s.FontWeight(600))
					})
				})
			})
			ui.Show(known, func() { card(a.machineRows) }, func() { button("Add a machine", lookMain, add) })
		}
		device := func() {
			section("This device", "").Style(s.PaddingTop(16))
			card(func() {
				if !a.terminalsOnly() {
					ui.Show(func() bool { return !quick() }, alerts)
				}
				item{Icon: "settings-2", Name: fixed("Settings"), First: a.terminalsOnly() || ui.Untrack(quick), Line: fixed("Look, keys and terminal"), Tap: a.goTo(routeSettings, "Settings")}.show().Style(s.PaddingY(8), s.MinHeight(64))
			})
		}
		work := func() {
			section("Work", "").Style(s.PaddingTop(16), s.MinHeight(func() s.Length {
				if a.lay.Get().Width >= appui.Expanded {
					return s.Px(52)
				}
				return s.Auto
			}))
			a.workLinks()
		}
		ui.Show(func() bool { return a.lay.Get().Width >= appui.Expanded }, func() {
			a.columns(func() { machines(); device() }, func() {
				work()
				if !a.terminalsOnly() {
					a.limitsPart()
				}
			})
		}, func() {
			work()
			machines()
			device()
			if !a.terminalsOnly() {
				a.limitsPart()
			}
		})
	})
}

func (a *App) workLinks() {
	outer := column()
	across := func() bool { return outer.Size().Get().Width >= 328*a.scale() && a.lay.Get().Width < appui.Expanded }
	outer.Children(func() {
		ui.Show(across, func() {
			row(s.Gap(8), s.Align(s.Stretch)).Children(func() {
				link := func(kind routeKind, name, icon string, note func() string) {
					tap(func() string { return inWords(name, note()) }, a.goTo(kind, name)).Style(cardStyle, s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(4), s.Padding(8, 12, 12, 12), s.Radius(16)).Children(func() {
						Icon(icon, 22, tone.Accent).Style(s.AlignSelf(s.Start))
						txt(name, font.Line, tone.Text).Style(s.FontWeight(600))
						txt(note, font.Small, tone.Text2).Style(tabular)
					})
				}
				if !a.terminalsOnly() {
					link(routeBoard, "Board", "layout-grid", a.boardWords)
				}
				link(routeFiles, "Files", "folder", fixed("Open or send files"))
				link(routeTransfers, "Transfers", "arrow-down", a.fs.line)
			})
		}, func() {
			card(func() {
				if !a.terminalsOnly() {
					item{Icon: "layout-grid", Name: fixed("Board"), Line: a.boardWords, First: true, Tap: a.goTo(routeBoard, "Board")}.show()
				}
				item{Icon: "folder", Name: fixed("Files"), First: a.terminalsOnly(), Line: fixed("Browse, open and send files"), Tap: a.goTo(routeFiles, "Files")}.show()
				item{Icon: "arrow-down", Name: fixed("Transfers"), Line: a.fs.line, Tap: a.goTo(routeTransfers, "Transfers")}.show()
			})
		})
	})
}

func (a *App) notifyWord() string {
	a.on()
	switch {
	case !a.Settings().Notifies(), a.unasked(a.Settings()):
		return "Off"
	case a.Settings().NotifyAsked && a.Hooks.NotifyBlocked != nil && a.Hooks.NotifyBlocked():
		return "Blocked"
	}
	return "On"
}

func (a *App) machineRows() {
	all := ui.NewSignal(false)
	many := func() bool { a.on(); return !all.Get() && len(a.snap.Machines) > homeShown }
	a.machineItems(many, func(m Machine) string {
		a.clock.Get()
		if seen := a.lastSeen(m); seen != "" && m.NoRoute && !m.SignIn {
			return seen
		}
		return machineWords(m)
	})
	ui.Show(many, func() {
		hairline(48)
		words := func() string { a.on(); return "Show all " + itoa(len(a.snap.Machines)) + " machines" }
		item{Icon: "laptop", Name: words, First: true, Tap: func() { all.Set(true) }}.show()
	})
}

func (a *App) machineItems(many func() bool, words func(Machine) string) *ui.Memo[[]string] {
	names := ui.NewMemoFunc(func() []string {
		a.on()
		var out []string
		for _, m := range a.snap.Machines {
			out = append(out, m.Name)
		}
		if many() {
			out = out[:homeShown]
		}
		return out
	}, slices.Equal)
	ui.For(names, func(n string) string { return n }, func(n string) {
		of := func() Machine {
			a.on()
			if m := a.machineOf(n); m != nil {
				return *m
			}
			return Machine{Name: n}
		}
		it := item{Icon: "laptop", Name: fixed(n), First: ui.Untrack(names.Get)[0] == n, Line: func() string { return words(of()) }, Dot: func() s.Color { return machineLamp(of()).color() },
			Tap: func() { a.Open(Route{Kind: routeMachine, Machine: n, Title: n}, false) }}
		alone := it
		alone.First = true
		a.holdMachine(it.show().Style(s.PaddingY(8), s.MinHeight(64)), of, func() { alone.show() })
	})
	return names
}

func machineLamp(m Machine) lamp {
	switch m.Status.State {
	case dc.TransportUp:
		return lampOk
	case dc.TransportDown:
		return lampErr
	}
	return lampOff
}

func machineWords(m Machine) string {
	switch {
	case m.Status.State == dc.TransportConnecting:
		return "Connecting"
	case !m.Up():
		if m.Advice != "" {
			return m.Advice
		}
		return "Not connected"
	}
	count := agentCount(agentsIn(m))
	if m.State.AgentsDisabled {
		count = countOf(len(m.State.Sessions), "session", "sessions")
	}
	parts := []string{count}
	if way := m.wayWords(); way != "" {
		parts = append(parts, way)
	}
	if m.Status.RTTMillis > 0 {
		parts = append(parts, strconv.Itoa(m.Status.RTTMillis)+" ms")
	}
	return strings.Join(parts, ", ")
}

func agentsIn(m Machine) int {
	n := 0
	for _, ag := range m.State.Agents {
		if isAgent(ag) {
			n++
		}
	}
	return n
}

func (a *App) actionsPage() {
	query := ui.NewSignal("")
	a.smallHead(fixed("All actions"), fixed(""), nil)
	column(s.Padding(0, margin, 8, margin), s.NoShrink(true)).Children(func() {
		field(query, "Search", "search").Focus()
	})
	a.scroll(false, func() {
		ui.Show(func() bool { return strings.TrimSpace(query.Get()) == "" }, func() {
			hint := "Find an agent, project, machine or setting."
			if a.terminalsOnly() {
				hint = "Find a session, machine or setting."
			}
			txt(hint, font.Line, tone.Text2).Style(s.PaddingX(4))
		})
		find := func() []searchResult {
			a.on()
			q := query.Get()
			all := a.actions()
			var results []searchResult
			if strings.TrimSpace(q) != "" {
				if !a.terminalsOnly() {
					results = a.matchingAgents(q)
				}
				all = slices.Concat(a.things(), all, a.settingActions())
			}
			for _, x := range all {
				if x.match(q) {
					results = append(results, searchResult{action: x})
				}
			}
			return results
		}
		ui.DynamicOn(func() string {
			var b strings.Builder
			for _, x := range find() {
				b.WriteString(x.group + "\x00" + x.name + "\x00" + x.line + "\x01")
				if e := x.agent; e != nil {
					b.WriteString(e.key + "\x00" + e.harness + "\x00" + strconv.FormatInt(e.since, 10))
				}
			}
			return b.String()
		}, func(string) {
			var groups [][]searchResult
			for _, x := range ui.Untrack(find) {
				if n := len(groups); n > 0 && groups[n-1][0].group == x.group {
					groups[n-1] = append(groups[n-1], x)
				} else {
					groups = append(groups, []searchResult{x})
				}
			}
			if len(groups) == 0 {
				column(s.Gap(8), s.PaddingTop(32), s.Align(s.Center)).Role(ui.RoleStatus).Children(func() {
					Icon("search", 24, tone.Text2)
					txt("Nothing has these words.", font.Name, tone.Text).Style(s.TextAlign(s.Center))
					txt("Try part of a name.", font.Line, tone.Text2).Style(s.TextAlign(s.Center))
				})
				return
			}
			half := (len(groups) + 1) / 2
			a.columns(func() { a.actionGroups(groups[:half]) }, func() { a.actionGroups(groups[half:]) })
		})
	})
}

const foundShown = 12

func (a *App) actionGroups(groups [][]searchResult) {
	for _, g := range groups {
		section(g[0].group, "")
		card(func() {
			show := func(start int, xs []searchResult) {
				for i, x := range xs {
					if x.agent != nil {
						if start+i > 0 {
							hairline(60)
						}
						a.foundAgent(x)
						continue
					}
					it := item{Icon: x.icon, Name: fixed(x.name), First: start+i == 0, Tap: x.run}
					if x.line != "" {
						it.Line = fixed(x.line)
					}
					it.show()
				}
			}
			n := min(len(g), foundShown)
			show(0, g[:n])
			if n < len(g) {
				all := ui.NewSignal(false)
				ui.Show(all, func() { show(n, g[n:]) }, func() {
					hairline(48)
					button("Show all "+itoa(len(g)), lookQuiet, func() { all.Set(true) })
				})
			}
		})
	}
}

func (a *App) foundAgent(x searchResult) {
	e := x.agent
	tap(x.name+", "+x.line, x.run).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.MinHeight(64), s.Padding(8, 16)).Children(func() {
		tile(e.harness, 32, e.lamp, tone.Raised)
		column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
			line(x.name, font.Name, tone.Text).TruncateMiddle()
			txt(x.line, font.Line, tone.Text2).Style(s.MaxLines(2))
		})
		txt(func() string {
			a.clock.Get()
			return Age(a.now(), e.since, e.timer)
		}, font.Small, tone.Text3).Style(tabular, s.NoWrap(true))
	})
}
