package phone

import (
	"maps"
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// AlertGroup is a group of Inbox items with one switch for its notifications.
type AlertGroup int

const (
	// AlertNever is an item that never gets a notification.
	AlertNever AlertGroup = iota
	// AlertAnswer is an agent that stands still until the person answers.
	AlertAnswer
	// AlertFinished is a finished turn that the person asked for.
	AlertFinished
	// AlertProblem is an agent that stopped, or trouble on a machine.
	AlertProblem
)

// GroupOfAlert is the group of an Inbox item. Mail, notices and the finished
// turns of agents that other agents lead are in none.
func GroupOfAlert(it *dc.AttentionItem) AlertGroup {
	switch {
	case Alerts(it):
		return AlertAnswer
	case it == nil || it.SnoozedUntil != 0 || it.WithParentUntil != 0:
		return AlertNever
	case it.Kind == dc.AttentionFinished && it.Talked:
		return AlertFinished
	case it.Kind == dc.AttentionErrored || it.Kind == dc.AttentionResume:
		return AlertProblem
	}
	return AlertNever
}

// Notifies reports whether a group has its switch on.
func (x Settings) Notifies() bool {
	return !x.OnlyTerminals && (x.Notifications || x.NotifyFinished || x.NotifyProblems)
}

// AlertsFor reports whether the person wants a notification about an item of
// machine.
func (x Settings) AlertsFor(machine string, it *dc.AttentionItem) bool {
	if x.OnlyTerminals || it == nil || x.Mutes(machine, it.Window) {
		return false
	}
	switch GroupOfAlert(it) {
	case AlertAnswer:
		return x.Notifications
	case AlertFinished:
		return x.NotifyFinished
	case AlertProblem:
		return x.NotifyProblems
	}
	return false
}

func muteKey(machine, window string) string { return machine + "\x00" + window }

// Mutes reports whether the person muted the agent in a pane.
func (x Settings) Mutes(machine, window string) bool {
	return window != "" && x.Muted[muteKey(machine, window)] != ""
}

func (x *Settings) mute(machine, window, name string) {
	all := maps.Clone(x.Muted)
	if all == nil {
		all = map[string]string{}
	}
	if name == "" {
		delete(all, muteKey(machine, window))
	} else {
		all[muteKey(machine, window)] = name
	}
	x.Muted = all
}

// Mute stops the notifications about the agent of r on this device. Its
// questions stay in the app.
func (a *App) Mute(r Row) {
	name := r.Name()
	if name == "" {
		name = "The agent"
	}
	a.later(func() { a.setMute(r.Machine, r.Window(), name) })
}

func (a *App) setMute(machine, window, name string) {
	if window == "" {
		return
	}
	was := a.Settings().Muted[muteKey(machine, window)]
	a.setSettings(func(x *Settings) { x.mute(machine, window, name) })
	back := func() error {
		a.later(func() { a.setSettings(func(x *Settings) { x.mute(machine, window, was) }) })
		return nil
	}
	if name == "" {
		a.say("Unmuted "+was+".", back)
		return
	}
	a.say("Muted "+name+". Its questions still show in tuios.", back)
}

func (a *App) muteAct(r Route, name string) act {
	if a.Settings().Mutes(r.Machine, r.Window) {
		return act{icon: "bell", name: "Unmute this agent", run: func() { a.setMute(r.Machine, r.Window, "") }}
	}
	return act{icon: "bell-off", name: "Mute this agent", run: func() { a.setMute(r.Machine, r.Window, name) }}
}

type mutedAgent struct{ machine, window, name string }

func (a *App) mutedAgents() []mutedAgent {
	var out []mutedAgent
	for k, name := range a.Settings().Muted {
		machine, window, _ := strings.Cut(k, "\x00")
		if a.agentsOn(machine) {
			out = append(out, mutedAgent{machine, window, name})
		}
	}
	slices.SortFunc(out, func(x, y mutedAgent) int {
		return strings.Compare(x.name+"\x00"+x.machine+x.window, y.name+"\x00"+y.machine+y.window)
	})
	return out
}

func (a *App) mutedList() {
	rows := ui.NewMemoFunc(func() []mutedAgent { a.on(); return a.mutedAgents() }, slices.Equal)
	ui.Show(func() bool { return len(rows.Get()) > 0 }, func() {
		section("Muted agents", "")
		card(func() {
			ui.For(rows, func(m mutedAgent) string { return m.machine + m.window }, func(m mutedAgent) {
				item{Icon: "bell-off", Name: fixed(m.name), Line: fixed(m.machine), Value: fixed("Unmute"), First: true, NoChevron: true,
					Tap: func() { a.setMute(m.machine, m.window, "") }}.show()
			})
		})
	})
}

func (al *Alert) news(r Row) bool {
	it := r.Item
	switch GroupOfAlert(it) {
	case AlertFinished:
		al.Title = r.Name() + " finished"
	case AlertProblem:
		t := appui.TextOf(r.Machine, r.Name(), it)
		al.Title = t.Title
		if it.Window == "" {
			al.Title = r.Name() + " on " + r.Machine
		}
		if al.Body == "" {
			al.Body = t.Body
		}
	default:
		return false
	}
	al.News = true
	return true
}
