package phone

import (
	"slices"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// closingPane is a pane that the person closed and can still get back. The
// machine closes it when the offer ends.
type closingPane struct {
	r    Route
	note int
	end  func()
	stop func() bool
}

// closePane takes a pane off the screen at once, and closes it on the machine
// when the person does not take it back.
func (a *App) closePane(r Route) {
	if !a.may(r.Machine, "write") {
		return
	}
	if m := a.machineOf(r.Machine); m == nil || !m.Up() {
		a.say(r.Machine+" does not answer. The pane did not close.", nil)
		return
	}
	a.endClosing()
	st, name := a.stageOf(r), a.paneName(r)
	var once sync.Once
	cl := &closingPane{r: r, end: func() { once.Do(func() { a.endPane(r) }) }}
	late := time.AfterFunc(undoWindow+time.Second, cl.end)
	cl.stop = func() bool {
		undone := false
		once.Do(func() { undone = true })
		late.Stop()
		return undone
	}
	a.change(func() {
		if st.pane == "" {
			st.pane = a.paneIn(st, a.panes(st))
		}
		a.known.closing, a.known.gone[r.key()] = cl, true
		st.enlarged = false
		a.hideClosed()
	})
	a.say("Closed "+name+".", func() error {
		if !cl.stop() {
			return undone(name + " is closed already.")
		}
		a.later(func() {
			a.known.closing = nil
			delete(a.known.gone, r.key())
			a.choose(st, r.Window)
		})
		return undone("")
	})
	cl.note = a.noteN
	a.after(undoWindow, func() {
		if a.known.closing == cl {
			a.endClosing()
		}
	})
	a.look()
}

func (a *App) endPane(r Route) {
	_, err := a.B.Do(r.Machine, "close-window", map[string]any{"session": r.Session, "window": r.Window})
	if err != nil && dc.VerbErrCode(err) != "window_not_found" {
		a.later(func() { delete(a.known.gone, r.key()) })
		a.fail(r.Machine, "The pane did not close", err)
	}
	a.later(func() { a.known.rev++ })
	a.B.Refresh()
}

// endClosing closes the pane that waits for Undo now.
func (a *App) endClosing() {
	if cl := a.known.closing; cl != nil {
		a.known.closing = nil
		go cl.end()
	}
}

// watchClosing ends the offer of Undo when another notice takes its place.
func (a *App) watchClosing() {
	ui.Watch(a.note.Get, func(n, _ notice) {
		if cl := a.known.closing; cl != nil && n.n != 0 && n.n != cl.note && cl.note != 0 {
			a.endClosing()
		}
	})
}

// hideClosed takes the agents and the questions of the closed panes out of what
// the screens show.
func (a *App) hideClosed() {
	if len(a.known.gone) == 0 {
		return
	}
	a.snap.Machines = slices.Clone(a.snap.Machines)
	for i := range a.snap.Machines {
		m := &a.snap.Machines[i]
		gone := func(session, window string) bool {
			return a.known.gone[Route{Machine: m.Name, Session: session, Window: window}.key()]
		}
		m.State.Agents = slices.DeleteFunc(slices.Clone(m.State.Agents), func(ag dc.Agent) bool { return ag.Host == "" && gone(ag.Session, ag.Window) })
		m.State.Items = slices.DeleteFunc(slices.Clone(m.State.Items), func(it dc.AttentionItem) bool { return it.Host == "" && gone(it.Session, it.Window) })
	}
}
