package phone

import (
	"errors"
	"slices"
	"strconv"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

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
	a.askName("New project on "+machine, "Create", "", func(v string) {
		out, ok := a.do(machine, "new-session", map[string]any{"name": v}, "The project did not start")
		if !ok {
			return
		}
		if name, _ := out["session"].(string); name != "" {
			a.later(func() { a.Open(Route{Kind: routeSession, Machine: machine, Session: name, Title: name}, false) })
		}
	})
}

func (a *App) renameSession(r Route) {
	if !a.may(r.Machine, "write") {
		return
	}
	id := a.idOf(r)
	a.askName("Rename the project", "Rename", r.Session, func(v string) {
		if v == r.Session {
			return
		}
		if a.doIn(r, id, "rename-session", map[string]any{"name": v}, "The name of the project did not change") {
			a.later(func() { a.sessionRenamed(r.Machine, r.Session, v) })
		}
	})
}

func (a *App) sessionRenamed(machine, was, now string) {
	a.moveSessions(machine, func(session, _ string) string {
		if session == was {
			return now
		}
		return session
	})
}

var errEnded = errors.New("The project ended before.")

func (a *App) idOf(r Route) string {
	if m := a.machineOf(r.Machine); m != nil {
		for _, ss := range m.State.Sessions {
			if ss.Name == r.Session {
				return ss.ID
			}
		}
	}
	return ""
}

func (a *App) nameNow(machine, id, name string) (string, error) {
	if id == "" {
		return name, nil
	}
	var out struct{ Sessions []dc.SessionRow }
	if err := a.B.Call(machine, "list-sessions", nil, &out); err != nil {
		return "", err
	}
	for _, ss := range out.Sessions {
		if ss.ID == id {
			return ss.Name, nil
		}
	}
	return "", errEnded
}

func (a *App) doIn(r Route, id, verb string, params map[string]any, fail string) bool {
	name, err := a.nameNow(r.Machine, id, r.Session)
	if err != nil {
		a.fail(r.Machine, fail, err)
		return false
	}
	params["session"] = name
	_, ok := a.do(r.Machine, verb, params, fail)
	return ok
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

func (a *App) endSession(r Route) {
	if !a.may(r.Machine, "write") {
		return
	}
	id := a.idOf(r)
	go func() {
		ws, err := a.windowsOf(r.Machine, r.Session)
		if err != nil {
			a.fail(r.Machine, "The project did not end", err)
			return
		}
		a.later(func() {
			a.askSure("End "+r.Session+"?", endNote(len(ws)), "End the project", func() {
				if a.doIn(r, id, "kill-session", map[string]any{}, "The project did not end") {
					a.later(func() { a.leaveSession(r.Machine, r.Session) })
				}
			})
		})
	}()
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
