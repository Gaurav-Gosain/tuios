package phone

import (
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const (
	awakeFor  = 2 * time.Minute
	awakeLook = 30 * time.Second
)

type awake struct {
	front Route
	shows func(AgentKey) bool
	acted time.Time
	on    bool
	due   bool
	low   bool
	read  time.Time
}

func (a *App) stayAwake() {
	if a.Hooks.KeepOn == nil {
		return
	}
	w := &a.awake
	want := a.wantsAwake()
	if want && a.Hooks.LowBattery != nil {
		if now := a.now(); w.read.IsZero() || now.Sub(w.read) >= awakeLook {
			w.low, w.read = a.Hooks.LowBattery(), now
		}
	}
	if want && !w.due {
		w.due = true
		a.after(awakeLook, func() {
			w.due = false
			a.stayAwake()
		})
	}
	if on := want && !w.low; on != w.on {
		w.on = on
		a.Hooks.KeepOn(on)
	}
}

func (a *App) wantsAwake() bool {
	w := &a.awake
	switch w.front.Kind {
	case routeTalk, routeThread, routePane, routeSession:
	default:
		return false
	}
	if w.front.Machine == "" || a.away.Peek() || a.Settings().NoAwake {
		return false
	}
	if !w.acted.IsZero() && a.now().Sub(w.acted) < awakeFor {
		return true
	}
	m := a.snap.machine(w.front.Machine)
	if m == nil || !m.Up() {
		return false
	}
	for _, ag := range m.State.Agents {
		if ag.State == dc.AgentWorking && (ag.Session == w.front.Session && ag.Window == w.front.Window || w.shows != nil && w.shows(AgentKey{m.Name, ag.Session, ag.Window})) {
			return true
		}
	}
	return false
}
