package phone

import (
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const (
	// awakeFor is how long the screen stays on after a touch or a key in a
	// conversation or a terminal.
	awakeFor = 2 * time.Minute
	// awakeLook is how often the app looks again whether the screen stays on,
	// and at the battery.
	awakeLook = 30 * time.Second
)

// awake is what the app knows to keep the screen on.
type awake struct {
	// front is the conversation or the terminal in front, and shows has the
	// other panes that show beside it.
	front Route
	shows func(AgentKey) bool
	acted time.Time
	on    bool
	due   bool
	// low is what the battery said at read.
	low  bool
	read time.Time
}

// stayAwake keeps the screen on while an agent in front works, and just after
// the person did something there. On Home, at rest and with a low battery the
// device does as it always does.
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
