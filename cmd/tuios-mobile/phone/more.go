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

// action is something the app can do, for the search of all actions.
type action struct {
	group, icon, name, line, also string
	run                           func()
}

func (a *App) goTo(kind routeKind, title string) func() {
	return func() { a.Open(Route{Kind: kind, Title: title}, false) }
}

// actions are all the actions, in the order of their groups. words after a name
// are other words that find it.
func (a *App) actions() []action {
	return []action{
		{"Agents", "plus", "Start an agent", "", "new run task", func() { a.newOpen.Set(true) }},
		{"Agents", "layout-grid", "Open the board", "", "tasks to do kanban", a.goTo(routeBoard, "Board")},
		{"Screens", "folder", "Show the projects", "", "sessions workspaces", func() { a.SetTab(TabProjects) }},
		{"Screens", "terminal", "Show the terminal", "", "shell pane command", func() { a.SetTab(TabTerminal) }},
		{"Screens", "layout-template", "Change the look of Home", "", "view questions projects", func() { a.SetTab(TabHome); a.homeOpen.Set(true) }},
		{"Files", "folder", "Open files", "", "browse send upload download", a.goTo(routeFiles, "Files")},
		{"Files", "arrow-down", "Show transfers", "", "upload download", a.goTo(routeTransfers, "Transfers")},
		{"This device", "plus", "Add a machine", "", "pair connect scan code host computer", a.goTo(routePair, "Add a machine")},
		{"This device", "bell", "Notifications", "", "alerts push sound", a.goTo(routeNotifications, "Notifications")},
		{"This device", "settings-2", "Settings", "", "look dark light keys terminal", a.goTo(routeSettings, "Settings")},
	}
}

// settingActions are the single settings, which a search finds by their names.
// Each opens the page that has it.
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
	if a.Hooks.KeepOn != nil {
		out = append(out, action{"Settings", "settings-2", "Keep the screen on while an agent works", "", "awake sleep lock dim display", page})
	}
	if a.Hooks.Feel != nil {
		out = append(out, action{"Settings", "settings-2", "Haptics", "", "vibration vibrate touch feedback", page})
	}
	if a.Hooks.LiveCard {
		out = append(out, action{"Settings", "bot", "Live card", "", "agents at work lock screen dynamic island tilly look", a.goTo(routeLiveCard, "Live card")})
	}
	if a.Hooks.PushStatus != nil {
		out = append(out, action{"Settings", "bell", "Notifications while the app is closed", "", "push unifiedpush ntfy background", a.goTo(routeNotifications, "Notifications")})
	}
	if a.Hooks.Version != "" {
		out = append(out, action{"Settings", "settings-2", "Version", a.Hooks.Version, "about build", page})
	}
	return out
}

// things are the machines, the projects and the agents, which a search finds by
// their names.
func (a *App) things() []action {
	var agents, projects, machines []action
	for _, m := range a.snap.Machines {
		machines = append(machines, action{"Machines", "laptop", m.Name, "", "computer host", func() { a.Open(Route{Kind: routeMachine, Machine: m.Name, Title: m.Name}, false) }})
		for _, x := range m.State.Sessions {
			projects = append(projects, action{"Projects", "folder", x.Name, "On " + m.Name, "session", func() { a.Open(Route{Kind: routeSession, Machine: m.Name, Session: x.Name, Title: x.Name}, false) }})
		}
	}
	b := a.inbox.Get()
	for _, rows := range [][]Row{questions(b), b.Failed, b.Working, b.Done, b.Ready, b.Snoozed} {
		for _, r := range rows {
			agents = append(agents, action{"Your agents", "message-square", r.Name(), meta(r.Session(), r.Machine), "conversation", func() { a.Open(routeOf(r), false) }})
		}
	}
	return slices.Concat(agents, projects, machines)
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
	a.mainWith(mainHead{title: fixed("More"), noSearch: true}, func() {
		tap("Search all actions", a.goTo(routeActions, "All actions")).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Start), s.MinHeight(48), s.MarginTop(8), s.Gap(10), s.PaddingX(16), s.Radius(24), s.Background(tone.Fill)).Children(func() {
			Icon("search", 19, tone.Text3)
			txt("Search all actions", font.Body, tone.Text3)
		})
		a.whileMore()
		machines := func() {
			section("Machines", "")
			card(a.machineRows)
		}
		device := func() {
			section("This device", "")
			card(func() {
				item{Icon: "bell", Name: fixed("Notifications"), Value: a.notifyWord, First: true, Tap: a.goTo(routeNotifications, "Notifications")}.show()
				item{Icon: "settings-2", Name: fixed("Settings"), Line: fixed("Look, keys and terminal"), Tap: a.goTo(routeSettings, "Settings")}.show()
			})
		}
		work := func() {
			section("Work", "")
			card(func() {
				item{Icon: "layout-grid", Name: fixed("Board"), Line: a.boardWords, First: true, Tap: a.goTo(routeBoard, "Board")}.show()
				item{Icon: "folder", Name: fixed("Files"), Line: fixed("Browse, open and send files"), Tap: a.goTo(routeFiles, "Files")}.show()
				item{Icon: "arrow-down", Name: fixed("Transfers"), Line: a.fs.line, Tap: a.goTo(routeTransfers, "Transfers")}.show()
			})
		}
		ui.Show(func() bool { return a.lay.Get().Width >= appui.Expanded }, func() {
			a.columns(func() { machines(); device() }, func() { work(); a.limitsPart() })
		}, func() {
			machines()
			work()
			device()
			a.limitsPart()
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
	names := a.machineItems(many, func(m Machine) string {
		a.clock.Get()
		if seen := a.lastSeen(m); seen != "" && m.NoRoute && !m.SignIn {
			return seen
		}
		return machineWords(m)
	})
	ui.Show(func() bool { return len(names.Get()) > 0 }, func() { hairline(52) })
	ui.Show(many, func() {
		words := func() string { a.on(); return "Show all " + itoa(len(a.snap.Machines)) + " machines" }
		item{Icon: "laptop", Name: words, First: true, Tap: func() { all.Set(true) }}.show()
		hairline(52)
	})
	item{Icon: "plus", Name: fixed("Add a machine"), First: true, Tap: a.goTo(routePair, "Add a machine")}.show()
}

// machineItems are the rows of the machines, each with a line of words. While
// many is true, only the first ones show.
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
		a.holdMachine(it.show(), of, func() { alone.show() })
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

// machineWords is the line under the name of a machine: its agents, how the app
// reaches it and how fast it answers, or why it does not.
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
	parts := []string{agentCount(agentsIn(m))}
	if way := m.wayWords(); way != "" {
		parts = append(parts, way)
	}
	if m.Status.RTTMillis > 0 {
		parts = append(parts, strconv.Itoa(m.Status.RTTMillis)+" ms")
	}
	return strings.Join(parts, ", ")
}

// agentsIn counts the agents of a machine.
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
	a.sub(fixed("All actions"), func() {
		field(query, "Search", "search")
		find := func() []action {
			a.on()
			q := query.Get()
			all := a.actions()
			if strings.TrimSpace(q) != "" {
				all = slices.Concat(a.things(), all, a.settingActions())
			}
			return slices.DeleteFunc(all, func(x action) bool { return !x.match(q) })
		}
		ui.DynamicOn(func() string {
			var b strings.Builder
			for _, x := range find() {
				b.WriteString(x.group + "\x00" + x.name + "\x00" + x.line + "\x01")
			}
			return b.String()
		}, func(string) {
			var groups [][]action
			for _, x := range ui.Untrack(find) {
				if n := len(groups); n > 0 && groups[n-1][0].group == x.group {
					groups[n-1] = append(groups[n-1], x)
				} else {
					groups = append(groups, []action{x})
				}
			}
			if len(groups) == 0 {
				txt("Nothing has these words. Try fewer words.", font.Body, tone.Text2).Style(s.PaddingTop(32))
				return
			}
			half := (len(groups) + 1) / 2
			a.columns(func() { actionGroups(groups[:half]) }, func() { actionGroups(groups[half:]) })
		})
	})
}

// foundShown is how many things of one kind a search shows.
const foundShown = 12

func actionGroups(groups [][]action) {
	for _, g := range groups {
		section(g[0].group, "")
		card(func() {
			for i, x := range g[:min(len(g), foundShown)] {
				it := item{Icon: x.icon, Name: fixed(x.name), First: i == 0, Tap: x.run}
				if x.line != "" {
					it.Line = fixed(x.line)
				}
				it.show()
			}
		})
		if more := len(g) - foundShown; more > 0 {
			txt(strconv.Itoa(more)+" more. Type more of the name.", font.Small, tone.Text3).Style(s.Padding(8, 4))
		}
	}
}
