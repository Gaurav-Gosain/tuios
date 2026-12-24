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
		{"Agents", "columns-2", "Compare agents", "Give one task to several agents", "race versus", a.goTo(routeCompare, "Compare agents")},
		{"Files", "folder", "Open files", "", "browse send upload download", a.goTo(routeFiles, "Files")},
		{"Files", "arrow-down", "Show transfers", "", "upload download", a.goTo(routeTransfers, "Transfers")},
		{"This device", "plus", "Add a machine", "", "pair connect scan code host computer", a.goTo(routePair, "Add a machine")},
		{"This device", "bell", "Notifications", "", "alerts push sound", a.goTo(routeNotifications, "Notifications")},
		{"This device", "settings-2", "Settings", "", "look dark light keys terminal", a.goTo(routeSettings, "Settings")},
	}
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
	a.main(fixed("More"), nil, false, func() {
		tap("Search all actions", a.goTo(routeActions, "All actions")).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Start), s.MinHeight(48), s.MarginTop(8), s.Gap(10), s.PaddingX(16), s.Radius(24), s.Background(tone.Fill)).Children(func() {
			Icon("search", 19, tone.Text3)
			txt("Search all actions", font.Body, tone.Text3)
		})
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
				item{Icon: "layout-grid", Name: fixed("Board"), Line: fixed("Tasks to do and at work"), First: true, Tap: a.goTo(routeBoard, "Board")}.show()
				item{Icon: "folder", Name: fixed("Files"), Line: fixed("Browse, open and send files"), Tap: a.goTo(routeFiles, "Files")}.show()
				item{Icon: "arrow-down", Name: fixed("Transfers"), Line: fixed("Files on their way"), Tap: a.goTo(routeTransfers, "Transfers")}.show()
				item{Icon: "columns-2", Name: fixed("Compare agents"), Line: fixed("Give one task to several agents"), Tap: a.goTo(routeCompare, "Compare agents")}.show()
			})
		}
		ui.Show(func() bool { return a.lay.Get().Width >= appui.Expanded }, func() {
			a.columns(func() { machines(); device() }, work)
		}, func() {
			machines()
			work()
			device()
		})
	})
}

func (a *App) notifyWord() string {
	a.on()
	switch {
	case !a.Settings().Notifications:
		return "Off"
	case a.Settings().NotifyAsked && a.Hooks.NotifyBlocked != nil && a.Hooks.NotifyBlocked():
		return "Blocked"
	}
	return "On"
}

func (a *App) machineRows() {
	names := a.machineItems(machineWords)
	ui.Show(func() bool { return len(names.Get()) > 0 }, func() { hairline(52) })
	item{Icon: "plus", Name: fixed("Add a machine"), First: true, Tap: a.goTo(routePair, "Add a machine")}.show()
}

// machineItems are the rows of the machines, each with a line of words.
func (a *App) machineItems(words func(Machine) string) *ui.Memo[[]string] {
	names := ui.NewMemoFunc(func() []string {
		a.on()
		var out []string
		for _, m := range a.snap.Machines {
			out = append(out, m.Name)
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
		item{Icon: "laptop", Name: fixed(n), First: ui.Untrack(names.Get)[0] == n, Line: func() string { return words(of()) }, Dot: func() s.Color { return machineLamp(of()).color() },
			Tap: func() { a.Open(Route{Kind: routeMachine, Machine: n, Title: n}, false) }}.show()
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

// agentsIn counts the agents of a machine. A shell that nothing is known of is
// not one.
func agentsIn(m Machine) int {
	n := 0
	for _, ag := range m.State.Agents {
		if ag.Host == "" && (ag.Harness != "" || ag.State != "" && ag.State != dc.AgentIdle) {
			n++
		}
	}
	return n
}

func (a *App) actionsPage() {
	query := ui.NewSignal("")
	a.sub(fixed("All actions"), func() {
		field(query, "Search", "search").Focus()
		all := a.actions()
		found := ui.NewMemoFunc(func() []int {
			var out []int
			for i, x := range all {
				if x.match(query.Get()) {
					out = append(out, i)
				}
			}
			return out
		}, slices.Equal)
		ui.DynamicOn(func() string {
			var b strings.Builder
			for _, i := range found.Get() {
				b.WriteString(strconv.Itoa(i) + " ")
			}
			return b.String()
		}, func(string) {
			list := found.Peek()
			if len(list) == 0 {
				txt("No action has these words. Try fewer words.", font.Body, tone.Text2).Style(s.PaddingTop(32))
			}
			for len(list) > 0 {
				group, n := all[list[0]].group, 0
				for n < len(list) && all[list[n]].group == group {
					n++
				}
				part := list[:n]
				list = list[n:]
				section(group, "")
				card(func() {
					for at, i := range part {
						x := all[i]
						it := item{Icon: x.icon, Name: fixed(x.name), First: at == 0, Tap: x.run}
						if x.line != "" {
							it.Line = fixed(x.line)
						}
						it.show()
					}
				})
			}
		})
	})
}
