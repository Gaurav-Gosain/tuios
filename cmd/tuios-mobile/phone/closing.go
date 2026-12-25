package phone

import (
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func (a *App) closePane(r Route) {
	if !a.may(r.Machine, "write") {
		return
	}
	if m := a.machineOf(r.Machine); m == nil || !m.Up() {
		a.say(r.Machine+" does not answer. The pane did not close.", nil)
		return
	}
	t := a.stageTarget(a.stageOf(r), r.Window)
	if words := stillWorks(a.paneRow(r), dc.WindowRow{}); words != "" {
		a.askClose(r, t, words)
		return
	}
	row, name, dir := a.paneRow(r), a.paneName(r), a.dirOf(r)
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
		if words := stillWorks(row, w); words != "" {
			a.later(func() { a.askClose(r, t, words) })
			return
		}
		a.later(func() { a.hidePane(r) })
		a.shutPane(r, t, name, dir)
	}()
}

func stillWorks(row Row, w dc.WindowRow) string {
	name := row.Name()
	switch {
	case row.Item != nil || row.Agent != nil && row.Agent.State == dc.AgentNeedsInput:
		return name + " waits for your answer"
	case row.Agent != nil && row.Agent.State == dc.AgentWorking:
		return name + " still works here"
	case row.Agent == nil && programOf(w) != "" && !w.Exited:
		return programOf(w) + " still runs here"
	}
	return ""
}

func (a *App) askClose(r Route, t Target, words string) {
	name, dir := a.paneName(r), a.dirOf(r)
	a.askSure(words+". Close it?", "The program in the pane stops.", "Close pane", func() {
		a.later(func() { a.hidePane(r) })
		a.shutPane(r, t, name, dir)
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

func (a *App) shutPane(r Route, t Target, name, dir string) {
	_, err := a.actOn(t, "close-window", map[string]any{"window": r.Window})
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
