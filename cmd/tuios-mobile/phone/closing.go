package phone

import (
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// paneWork is what the person loses when a pane closes: words for it, or none,
// and the agent of it.
type paneWork struct {
	words string
	agent dc.Expect
	asks  bool
}

func (w paneWork) same(o paneWork) bool { return w.words == o.words && !w.agent.Other(o.agent) }

// closing is what the machine compares as it closes a pane: nothing works there,
// or the work is still the one that the person gave up.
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

// closeSeen closes a pane when it has no work, or the work in saw that the
// person gave up. It asks again for other work. Call it on the main thread.
func (a *App) closeSeen(r Route, t Target, saw paneWork) {
	if w := a.workIn(r, dc.WindowRow{}); w.words != "" && !w.same(saw) {
		a.askClose(r, t, w)
		return
	}
	go func() {
		ws, err := a.B.Windows(r.Machine, r.Session)
		if err != nil {
			a.fail(r.Machine, "The pane did not close", err)
			return
		}
		var w dc.WindowRow
		if i := slices.IndexFunc(ws, func(w dc.WindowRow) bool { return w.ID == r.Window }); i >= 0 {
			w = ws[i]
		}
		a.later(func() {
			if now := a.workIn(r, w); now.words != "" && !now.same(saw) {
				a.askClose(r, t, now)
				return
			}
			name, dir := a.paneName(r), a.dirOf(r)
			a.hidePane(r)
			go a.shutPane(r, t, name, dir, saw)
		})
	}()
}

// workIn is the work in the pane at r, from what the app knows and from w, the
// pane as the machine told it just now, when that is newer.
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
	return out
}

func (a *App) askClose(r Route, t Target, work paneWork) {
	a.askSure(work.words+". Close it?", "The program in the pane stops.", "Close pane", func() {
		a.later(func() { a.closeSeen(r, t, work) })
	})
}

func (a *App) dirOf(r Route) string {
	ws := a.stageOf(r).ws
	if i := slices.IndexFunc(ws, func(w dc.WindowRow) bool { return w.ID == r.Window }); i >= 0 {
		return ws[i].Cwd
	}
	return ""
}

func (a *App) hidePane(r Route) {
	st := a.stageOf(r)
	if st.pane == "" {
		st.pane = a.paneIn(st, a.panes(st))
	}
	a.known.gone[r.key()] = true
	st.enlarged = false
	a.hideClosed()
	a.look()
}

func (a *App) shutPane(r Route, t Target, name, dir string, saw paneWork) {
	_, err := a.actOn(t, "close-window", saw.closing().On(map[string]any{"window": r.Window}))
	if dc.ExpectFailed(err) != "" {
		a.closeChanged(r, t, name)
		return
	}
	if dc.VerbErrCode(err) == "window_not_found" {
		a.B.Refresh()
	} else if err != nil {
		a.later(func() { delete(a.known.gone, r.key()) })
		a.fail(r.Machine, "The pane did not close", err)
		return
	}
	a.later(func() {
		a.known.rev++
		a.sayWith("Closed "+name+".", "Open again", func() error {
			a.later(func() { a.openAgain(r, dir) })
			return undone("")
		})
	})
}

// closeChanged shows the pane again and asks with what is in it now, because the
// machine saw other work there as it had to close it.
func (a *App) closeChanged(r Route, t Target, name string) {
	ws, _ := a.B.Windows(r.Machine, r.Session)
	var w dc.WindowRow
	if i := slices.IndexFunc(ws, func(w dc.WindowRow) bool { return w.ID == r.Window }); i >= 0 {
		w = ws[i]
	}
	a.B.Refresh()
	a.later(func() {
		delete(a.known.gone, r.key())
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
	a.addPane(r, "new-window", params, "The pane did not open", func(t *Tree, id string) *Tree { return t.With(id) })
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
