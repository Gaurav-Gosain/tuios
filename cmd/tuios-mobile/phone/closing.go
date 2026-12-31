package phone

import (
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type paneWork struct {
	words string
	agent dc.Expect
	asks  bool
}

func (w paneWork) same(o paneWork) bool { return w.words == o.words && !w.agent.Other(o.agent) }

func (w paneWork) closing() dc.Expect {
	if w.words == "" {
		return dc.Expect{AtRest: true}
	}
	x := w.agent
	x.NoQuestion = !w.asks
	return x
}

func (a *App) closePane(r Route) {
	if !a.may(r.Machine, "write") {
		return
	}
	if m := a.machineOf(r.Machine); m == nil || !m.Up() {
		a.say(r.Machine+" does not answer. The pane did not close.", nil)
		return
	}
	a.closeSeen(r, a.stageTarget(a.stageOf(r), r.Window), paneWork{})
}

func quietShell(w dc.WindowRow) bool {
	return w.ID != "" && w.Harness == "" && w.Agent == "" && programOf(w) == ""
}

func (a *App) closeSeen(r Route, t Target, saw paneWork) {
	st := a.stageOf(r)
	var cached dc.WindowRow
	for _, w := range st.ws {
		if w.ID == r.Window {
			cached = w
		}
	}
	if w := a.workIn(r, cached); w.words != "" && !w.same(saw) {
		a.askClose(r, t, w)
		return
	}
	name, dir := a.paneName(r), cached.Cwd
	key := r.Window
	a.hideClosed()
	a.edit(st, stageEdit{apply: func() { st.remove(st.real(key)) }, start: func(finish func(bool)) {
		r.Window = st.real(key)
		t.Window = r.Window
		go func() {
			if provisional(r.Window) {
				a.later(func() { finish(false) })
				return
			}
			ws, err := a.B.Windows(r.Machine, r.Session)
			if err != nil {
				a.later(func() { finish(false) })
				a.fail(r.Machine, "The pane did not close", err)
				return
			}
			var w dc.WindowRow
			if i := slices.IndexFunc(ws, func(w dc.WindowRow) bool { return w.ID == r.Window }); i >= 0 {
				w = ws[i]
			}
			a.later(func() {
				if now := a.workIn(r, w); now.words != "" && !now.same(saw) {
					finish(false)
					a.askClose(r, t, now)
					return
				}
				go a.shutPane(r, t, name, dir, saw, quietShell(w) && saw.words == "", finish)
			})
		}()
	}})
}

func (a *App) workIn(r Route, w dc.WindowRow) paneWork {
	row, name := a.paneRow(r), a.paneName(r)
	out := paneWork{agent: a.sawAgent(r), asks: row.Item != nil}
	state := ""
	if row.Agent != nil {
		state = row.Agent.State
	}
	if w.Agent != "" && (row.Agent == nil || w.AgentAt >= row.Agent.StateAt) {
		state = w.Agent
	}
	if w.Harness != "" && w.Harness != out.agent.Harness {
		out.agent = dc.Expect{Harness: w.Harness}
	}
	out.asks = out.asks || state == dc.AgentNeedsInput
	switch {
	case out.asks:
		out.words = name + " waits for your answer"
	case state == dc.AgentWorking:
		out.words = name + " still works here"
	case row.Agent == nil && programOf(w) != "" && !w.Exited:
		out.words, out.agent = programOf(w)+" still runs here", dc.Expect{}
	}
	if !a.agentsOn(r.Machine) && (w.Harness != "" || out.asks || state == dc.AgentWorking) {
		out.words = "A program still runs here"
	}
	return out
}

func (a *App) askClose(r Route, t Target, work paneWork) {
	a.askSure(work.words+". Close it?", "The program in the pane stops.", "Close pane", func() {
		a.later(func() { a.closeSeen(r, t, work) })
	})
}

func (a *App) shutPane(r Route, t Target, name, dir string, saw paneWork, shell bool, finish func(bool)) {
	_, err := a.actOn(t, "close-window", saw.closing().On(map[string]any{"window": r.Window}))
	if shell && dc.ExpectFailed(err) == dc.ExpectAtRest {
		if ws, readErr := a.B.Windows(r.Machine, r.Session); readErr == nil && slices.ContainsFunc(ws, func(w dc.WindowRow) bool {
			return w.ID == r.Window && quietShell(w)
		}) {
			a.shutPane(r, t, name, dir, saw, false, finish)
			return
		}
	}
	if dc.ExpectFailed(err) != "" {
		a.later(func() { finish(false) })
		a.closeChanged(r, t, name)
		return
	}
	if dc.VerbErrCode(err) == "window_not_found" {
		a.B.Refresh()
	} else if err != nil {
		a.later(func() { finish(false) })
		a.fail(r.Machine, "The pane did not close", err)
		return
	}
	a.later(func() {
		a.known.gone[r.key()] = true
		a.hideClosed()
		finish(true)
		a.sayWith("Closed "+name+".", "Open again", func() error {
			a.later(func() { a.openAgain(r, dir) })
			return undone("")
		})
	})
}

func (a *App) closeChanged(r Route, t Target, name string) {
	ws, _ := a.B.Windows(r.Machine, r.Session)
	var w dc.WindowRow
	if i := slices.IndexFunc(ws, func(w dc.WindowRow) bool { return w.ID == r.Window }); i >= 0 {
		w = ws[i]
	}
	a.B.Refresh()
	a.later(func() {

		work := a.workIn(r, w)
		if work.words == "" {
			work.words = name + " changed just now"
		}
		a.askClose(r, t, work)
	})
}

func (a *App) openAgain(r Route, dir string) {
	params := map[string]any{"session": r.Session, "focus": false}
	if dir != "" {
		params["cwd"] = dir
	}
	a.addPane(r, "new-window", params, "The pane did not open", nil)
}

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
		m.State.Inbox = appui.BuildInbox(m.State.Agents, m.State.Items)
	}
}
