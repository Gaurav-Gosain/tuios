package phone

import (
	"maps"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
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
	r, over := a.peekTop()
	wide := a.lay != nil && a.isWide()
	if !over && a.tab.Peek() == TabTerminal {
		r = a.lastStage()
		over = r.Machine != ""
	}
	if over && !covered && r.full() {
		if r.Kind == routeSession || r.Kind == routePane {
			st := a.stageOf(r)
			r = st.route(a.paneIn(st, a.panes(st)))
		}
		now.page = r.key()
	}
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
			if shown || home && a.lit[k] > 0 || it.Window != "" && now.page == (Route{Machine: m.Name, Session: it.Session, Window: it.Window}).key() {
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
	a.later(func() {
		a.newOpen.Set(false)
		a.start(TabHome, routeOf(r))
	})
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
