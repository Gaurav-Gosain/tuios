package phone

import (
	"slices"
	"strconv"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func (a *App) do(machine, verb string, params map[string]any, fail string) (map[string]any, bool) {
	out, err := a.B.Do(machine, verb, params)
	if err != nil {
		a.fail(machine, fail, err)
		return nil, false
	}
	a.B.Refresh()
	a.redraw()
	return out, true
}

func (a *App) startIn(r Route) {
	if !a.may(r.Machine, "open") {
		return
	}
	a.NewIn(r.Machine, a.folderOf(r.Machine, r.Session, r.Window))
}

func (a *App) newProject(only string) {
	up := ui.Untrack(func() []string { return a.upMachines(only) })
	switch len(up) {
	case 0:
	case 1:
		a.newSession(up[0])
	default:
		a.pickMachine.Set(true)
	}
}

func (a *App) machinePicker() {
	a.sheet(a.pickMachine, "Where is the project?", 0.62, func() {
		names := ui.NewMemoFunc(func() []string { return a.upMachines("") }, slices.Equal)
		card(func() {
			ui.For(names, func(n string) string { return n }, func(n string) {
				item{Icon: "laptop", Name: fixed(n), Line: func() string { return a.projectCount(n) }, First: ui.Untrack(names.Get)[0] == n, Tap: func() {
					a.pickMachine.Set(false)
					a.newSession(n)
				}}.show()
			})
		})
	})
}

func (a *App) newSession(machine string) {
	if !a.may(machine, "open") {
		return
	}
	a.dialog.Set(&dialog{title: "New project on " + machine, ok: "Create", input: true, submit: func(v string) {
		a.createSession(machine, map[string]any{"name": v}, "The project did not start")
	}})
}

func (a *App) createSession(machine string, params map[string]any, fail string) {
	turn := a.beginNavigation()
	go func() {
		out, ok := a.do(machine, "new-session", params, fail)
		if !ok {
			return
		}
		if name, _ := out["session"].(string); name != "" {
			a.later(func() {
				if turn == a.navSeq.Load() {
					a.showPage(Route{Kind: routeSession, Machine: machine, Session: name, Title: name}, false)
				}
			})
		}
	}()
}

func (a *App) renameSession(t Target) {
	if !a.may(t.Machine, "write") {
		return
	}
	now, err := a.check(t)
	if err != nil {
		a.fail(t.Machine, "The name of the project did not change", err)
		return
	}
	a.askRename(now, now.Session, "")
}

func (a *App) askRename(t Target, value, note string) {
	a.dialog.Set(&dialog{title: "Rename the project", note: note, ok: "Rename", value: value, input: true, run: func(v string) {
		if v == t.Session {
			return
		}
		was, err := a.actOn(t, "rename-session", map[string]any{"name": v})
		if err == nil {
			a.later(func() { a.sessionRenamed(t.Machine, was.Session, v) })
			return
		}
		a.later(func() {
			now := t
			now.Daemon = ""
			now, gone := a.check(now)
			if gone != nil || len(appui.MissingGrant(err).Missing) > 0 {
				a.fail(t.Machine, "The name of the project did not change", err)
				return
			}
			a.askRename(now, v, "The name did not change: "+refusedWords(t.Machine, "write", err))
		})
	}})
}

func (a *App) sessionRenamed(machine, was, now string) {
	a.moveSessions(machine, func(session, _ string) string {
		if session == was {
			return now
		}
		return session
	})
}

func endNote(panes int) string {
	switch panes {
	case 0:
		return "It has no terminals."
	case 1:
		return "Its terminal closes, and the program in it stops."
	}
	return "Its " + itoa(panes) + " terminals close, and the programs in them stop."
}

func (a *App) endSession(t Target) {
	const fail = "The project did not end"
	if !a.may(t.Machine, "write") {
		return
	}
	now, err := a.check(t)
	if err != nil {
		a.fail(t.Machine, fail, err)
		return
	}
	go func() {
		ws, err := a.windowsOf(now.Machine, now.Session)
		a.later(func() {
			if err == nil {
				now, err = a.check(now)
			}
			if err != nil {
				a.fail(t.Machine, fail, err)
				return
			}
			a.askEnd(now, ws, fail)
		})
	}()
}

// askEnd asks before a project ends. It asks again when the project got other
// terminals since the person read the question.
func (a *App) askEnd(t Target, saw []dc.WindowRow, fail string) {
	ids := func(ws []dc.WindowRow) []string {
		var out []string
		for _, w := range ws {
			out = append(out, w.ID)
		}
		slices.Sort(out)
		return out
	}
	a.askSure("End "+t.Session+"?", endNote(len(saw)), "End the project", func() {
		ws, err := a.windowsOf(t.Machine, t.Session)
		if err == nil && slices.ContainsFunc(ids(ws), func(id string) bool { return !slices.Contains(ids(saw), id) }) {
			a.later(func() { a.askEnd(t, ws, fail) })
			return
		}
		was, err := a.actOn(t, "kill-session", map[string]any{})
		if err != nil {
			a.fail(t.Machine, fail, err)
			return
		}
		a.later(func() { a.leaveSession(was.Machine, was.Session) })
	})
}

func (a *App) leaveSession(machine, session string) {
	for _, rt := range a.routers {
		for ui.Untrack(rt.CanGoBack) {
			r, ok := a.routeAt(ui.Untrack(rt.Path))
			if !ok || r.Machine != machine || r.Session != session {
				break
			}
			rt.Back()
		}
	}
}

func (a *App) projectCount(machine string) string {
	a.on()
	m := a.machineOf(machine)
	switch {
	case m == nil || len(m.State.Sessions) == 0:
		return "No projects yet"
	case len(m.State.Sessions) == 1:
		return "1 project"
	}
	return strconv.Itoa(len(m.State.Sessions)) + " projects"
}
