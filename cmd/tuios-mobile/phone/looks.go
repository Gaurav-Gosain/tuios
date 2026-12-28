package phone

import (
	"maps"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// seen is what the person looks at now: the questions on the screen, those the
// app knows, and the agent whose page is open.
type seen struct {
	lit, known map[string]bool
	page       string
}

// lights counts key as on the screen while el shows in the window, so that no
// notification tells the person what they look at.
func (a *App) lights(el ui.Element, key string) {
	in := el.InView(ui.InViewOptions{Amount: 0.5})
	held := false
	set := func(on bool) {
		if on == held {
			return
		}
		held = on
		if on {
			a.lit[key]++
		} else if a.lit[key]--; a.lit[key] <= 0 {
			delete(a.lit, key)
		}
	}
	ui.Watch(in.Get, func(on, _ bool) {
		set(on)
		a.redraw()
	})
	ui.OnCleanup(func() { set(false) })
}

// look works out what the person looks at, and tells the notifications when it
// changed.
func (a *App) look() {
	now := &seen{lit: map[string]bool{}, known: map[string]bool{}}
	covered := a.newOpen.Peek()
	var shows func(AgentKey) bool
	r, over := a.peekTop()
	wide := a.lay != nil && a.isWide()
	if !over && a.tab.Peek() == TabTerminal {
		r = a.lastStage()
		over = r.Machine != ""
	}
	a.awake.front, a.awake.shows = Route{}, nil
	if over && !covered && r.full() {
		if r.Kind == routeSession || r.Kind == routePane {
			st := a.stageOf(r)
			r, shows = st.route(a.paneIn(st, a.panes(st))), st.shows
		}
		now.page = r.key()
		a.awake.front, a.awake.shows = r, shows
	}
	a.stayAwake()
	home := a.tab.Peek() == TabHome && !covered && (wide || !over)
	for _, m := range a.snap.Machines {
		for i := range m.State.Items {
			it := &m.State.Items[i]
			if !Alerts(it) {
				continue
			}
			k := seenKey(m.Name, it.ID)
			now.known[k] = true
			shown := over && !covered && r.Kind == routeItem && r.Machine == m.Name && r.Label == it.ID
			if shown || home && a.lit[k] > 0 || shows != nil && it.Window != "" && shows(AgentKey{m.Name, it.Session, it.Window}) || it.Window != "" && now.page == (Route{Machine: m.Name, Session: it.Session, Window: it.Window}).key() {
				now.lit[k] = true
			}
		}
	}
	if old := a.judged.Load(); old != nil && old.page == now.page && maps.Equal(old.lit, now.lit) && maps.Equal(old.known, now.known) {
		return
	}
	a.judged.Store(now)
	if a.Hooks.Looked != nil {
		a.Hooks.Looked()
	}
}

// OnScreen reports whether the question id of machine is on the screen, and
// whether the app has seen it at all. It is safe on any goroutine.
func (a *App) OnScreen(machine, id string) (on, known bool) {
	j := a.judged.Load()
	if j == nil {
		return false, false
	}
	k := seenKey(machine, id)
	return j.lit[k], j.known[k]
}

// LooksAt reports whether the page of an agent is open. It is safe on any
// goroutine.
func (a *App) LooksAt(machine, session, window string) bool {
	j := a.judged.Load()
	return j != nil && window != "" && j.page == (Route{Machine: machine, Session: session, Window: window}).key()
}

// OpenAlert shows the thing that a notification is about, over Home. It is safe
// on any goroutine.
func (a *App) OpenAlert(r Row) {
	turn := a.navSeq.Add(1)
	a.later(func() {
		if turn != a.navSeq.Load() {
			return
		}
		a.newOpen.Set(false)
		a.wantAsk = nil
		if r.Item == nil {
			a.start(TabHome, routeOf(r))
			return
		}
		w := &wanted{r: r}
		a.wantAsk = w
		if a.after != nil {
			a.after(wantFor, func() {
				if a.wantAsk == w {
					w.late = true
					a.change(a.openWanted)
				}
			})
		}
	})
}

// wanted is a request that a notification asked for. The app waits for the link
// of its machine.
type wanted struct {
	r          Row
	late, said bool
}

const wantFor = 20 * time.Second

func (a *App) openWanted() {
	w := a.wantAsk
	if w == nil {
		return
	}
	m := a.machineOf(w.r.Machine)
	switch {
	case m != nil && m.Up() && m.State.Fresh():
		a.wantAsk = nil
		if live, ok := a.liveRow(w.r); ok {
			a.start(TabHome, routeOf(withAgent(*m, live)))
			return
		}
		a.home0("This is closed. Someone answered it, or the agent went on.")
	case m == nil:
		a.wantAsk = nil
		a.home0(w.r.Machine + " is not paired with this device.")
	case m.Status.State == dc.TransportDown || w.late:
		a.wantAsk = nil
		a.home0(w.r.Machine + " is not connected. The request shows on Home when it connects.")
	case !w.said:
		w.said = true
		a.home0("Connecting to " + w.r.Machine)
	}
}

func (a *App) home0(words string) {
	a.routers[TabHome].Reset("/")
	a.visited[TabHome].Set(true)
	a.tab.Set(TabHome)
	a.say(words, nil)
}

func withAgent(m Machine, r Row) Row {
	for i := range m.State.Agents {
		if ag := m.State.Agents[i]; r.Item.Window != "" && ag.Session == r.Item.Session && ag.Window == r.Item.Window {
			r.Agent, r.State = &ag, ag.State
		}
	}
	r.Since = r.Item.Since
	return r
}

// OpenLink starts to pair with the machine of a tuios://pair link. It is safe
// on any goroutine.
func (a *App) OpenLink(link string) {
	a.later(func() {
		a.newOpen.Set(false)
		if !a.pair.busy {
			a.startPair(link, "")
			a.pair.fresh = true
		}
		a.start(TabMore, Route{Kind: routePair, Title: "Add a machine"})
	})
}
