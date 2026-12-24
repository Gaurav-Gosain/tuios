package phone

import (
	"slices"
	"strconv"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

// do asks a machine for a change and reads the machine again. It says what did
// not work with fail. It is not for the main thread.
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

// startIn opens New with the place of r set.
func (a *App) startIn(r Route) {
	if !a.may(r.Machine, "open") {
		return
	}
	a.NewIn(r.Machine, a.folderOf(r.Machine, r.Session, r.Window))
}

// newProject makes a session on a machine: on the only one that answers, or on
// the one that the person picks.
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
	a.askName("Rename the project", "Rename", r.Session, func(v string) {
		if v == r.Session {
			return
		}
		if _, ok := a.do(r.Machine, "rename-session", map[string]any{"session": r.Session, "name": v}, "The name of the project did not change"); ok {
			a.later(func() { a.sessionRenamed(r.Machine, r.Session, v) })
		}
	})
}

func (a *App) sessionRenamed(machine, was, now string) {
	from, to := Route{Machine: machine, Session: was}, Route{Machine: machine, Session: now}
	if st := a.known.all[from.key()]; st != nil {
		delete(a.known.all, from.key())
		a.known.all[to.key()] = st
		st.at.Session, st.at.Title, st.was = now, now, was
	}
	if last := a.known.last; last.Machine == machine && last.Session == was {
		a.usedNow(to)
	}
	for i := range a.places {
		if p := &a.places[i]; p.Machine == machine && p.Session == was {
			p.Session = now
			if p.Title == was {
				p.Title = now
			}
		}
	}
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
	go func() {
		ws, err := a.windowsOf(r.Machine, r.Session)
		if err != nil {
			a.fail(r.Machine, "The project did not end", err)
			return
		}
		a.later(func() {
			a.askSure("End "+r.Session+"?", endNote(len(ws)), "End the project", func() {
				if _, ok := a.do(r.Machine, "kill-session", map[string]any{"session": r.Session}, "The project did not end"); ok {
					a.later(func() { a.leaveSession(r.Machine, r.Session) })
				}
			})
		})
	}()
}

// leaveSession takes the pages of a session that is gone off each main screen.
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
