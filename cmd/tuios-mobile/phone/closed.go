//go:build mygo0

package phone

import (
	"cmp"
	"slices"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type paneGen struct {
	acts int
	mark uint64
}

func (a *App) paneGen(r Route) paneGen {
	g := paneGen{acts: a.listGen}
	if m := a.machineOf(r.Machine); m != nil {
		g.mark = m.State.PanesMark(r.Session)
	}
	return g
}

type leftPane struct {
	key string
	gen paneGen
}

func (a *App) leaveClosed() {
	r, ok := a.shownPane()
	if !ok || r.Window == "" || a.move != nil {
		return
	}
	p, m := a.panes[r.key()], a.machineOf(r.Machine)
	if p == nil || m == nil || !m.Up() || !p.Closed() && !m.State.Ended[r.Window] {
		return
	}
	at := leftPane{r.key(), a.paneGen(r)}
	if a.left == at {
		return
	}
	a.left, a.leaving, a.leavingAt = at, r.key(), a.now()
	if ws := a.knownPanes(r, m); m.State.Gone[r.Window] && len(ws) > 0 {
		a.leavePane(r, ws)
		return
	}
	may := m.Rights.May["write"]
	go func() {
		stay := func() {
			a.pending <- func() {
				if a.leaving == r.key() {
					a.leaving = ""
				}
			}
			a.redraw()
		}
		ws, err := a.B.Windows(r.Machine, r.Session)
		if err != nil {
			stay()
			return
		}
		if i := slices.IndexFunc(ws, func(w dc.WindowRow) bool { return w.ID == r.Window }); i >= 0 {
			if !ws[i].Exited || ws[i].KeepOpen {
				stay()
				return
			}
			if may && slices.ContainsFunc(ws, func(w dc.WindowRow) bool { return w.ID != r.Window && !w.Minimized }) {
				a.pending <- func() { a.leavePane(r, ws) }
				a.redraw()
			}
			if _, err := a.B.Do(r.Machine, "close-window", map[string]any{"session": r.Session, "window": r.Window}); err != nil {
				stay()
				return
			}
		}
		a.pending <- func() { a.leavePane(r, ws) }
		a.redraw()
	}()
}

func (a *App) leavePane(r Route, ws []dc.WindowRow) {
	shown, ok := a.shownPane()
	if !ok || r.Window == "" || shown.key() != r.key() || a.move != nil && a.move.from == r.key() {
		return
	}
	top := a.top()
	ws = slices.DeleteFunc(slices.Clone(ws), func(w dc.WindowRow) bool { return w.ID == r.Window })
	a.leaving, a.gone[r.key()] = "", true
	a.toast, a.toastAt = "The pane "+a.paneName(r)+" closed.", a.now()
	next, ok := a.nextPane(r, ws)
	switch {
	case ok:
		to := *top
		to.Window, to.Harness = next.ID, next.Harness
		if to.Kind == routePane {
			to.Title = windowTitle(next)
		}
		a.startMove(r.key(), to)
	case top.Kind == routePane:
		a.stack = a.stack[:len(a.stack)-1]
		if under := a.top(); len(ws) == 0 && (under == nil || under.Kind != routeSession || under.Machine != r.Machine || under.Session != r.Session) {
			a.stack = append(a.stack, Route{Kind: routeSession, Machine: r.Machine, Session: r.Session, Title: r.Session})
		}
	default:
		top.Window = ""
	}
}

func (a *App) paneName(r Route) string {
	if t := a.titles[r.key()]; t != "" {
		return t
	}
	if r.Kind == routePane && r.Title != "" {
		return r.Title
	}
	return r.Window
}

func (a *App) nextPane(r Route, ws []dc.WindowRow) (dc.WindowRow, bool) {
	ws = slices.DeleteFunc(slices.Clone(ws), func(w dc.WindowRow) bool { return w.ID == r.Window || w.Minimized })
	space := a.spaces[r.key()]
	if near := slices.DeleteFunc(slices.Clone(ws), func(w dc.WindowRow) bool { return w.Workspace != space }); len(near) > 0 {
		ws = near
	} else if len(ws) > 0 {
		space = nextSpace(ws, space)
		ws = slices.DeleteFunc(ws, func(w dc.WindowRow) bool { return w.Workspace != space })
	}
	if l := a.lastPane; l != nil && l.Machine == r.Machine && l.Session == r.Session {
		if i := slices.IndexFunc(ws, func(w dc.WindowRow) bool { return w.ID == l.Window }); i >= 0 {
			return ws[i], true
		}
	}
	if i := slices.IndexFunc(ws, func(w dc.WindowRow) bool { return w.Focused }); i >= 0 {
		return ws[i], true
	}
	if len(ws) == 0 {
		return dc.WindowRow{}, false
	}
	return ws[0], true
}

func nextSpace(ws []dc.WindowRow, space int) int {
	first, after := ws[0].Workspace, 0
	for _, w := range ws {
		first = min(first, w.Workspace)
		if w.Workspace > space && (after == 0 || w.Workspace < after) {
			after = w.Workspace
		}
	}
	return cmp.Or(after, first)
}

func (a *App) knownPanes(r Route, m *Machine) []dc.WindowRow {
	return slices.DeleteFunc(a.withoutGone(r, a.windows[r.Machine+"\x00"+r.Session]), func(w dc.WindowRow) bool {
		return w.ID == r.Window || w.Minimized || m != nil && m.State.Gone[w.ID]
	})
}

func (a *App) noteWindows(r Route, ws []dc.WindowRow) {
	a.windows[r.Machine+"\x00"+r.Session] = ws
	for _, w := range ws {
		k := Route{Machine: r.Machine, Session: r.Session, Window: w.ID}.key()
		a.titles[k], a.spaces[k] = windowTitle(w), w.Workspace
	}
}

func (a *App) followSessions() {
	for _, m := range a.snap.Machines {
		if !m.Up() || !m.State.Fresh() {
			continue
		}
		now := map[string]string{}
		for _, ss := range m.State.Sessions {
			now[ss.Name] = ss.ID
		}
		was := a.sessionIDs[m.Name]
		a.sessionIDs[m.Name] = now
		for i := range a.stack {
			r := &a.stack[i]
			id := was[r.Session]
			if r.Machine != m.Name || id == "" || now[r.Session] != "" {
				continue
			}
			for name, other := range now {
				if other == id {
					if r.Kind == routeSession {
						r.Title = name
					}
					r.Session = name
				}
			}
		}
		a.stack = slices.DeleteFunc(a.stack, func(r Route) bool {
			gone := r.Machine == m.Name && was[r.Session] != "" && now[r.Session] == "" && (r.Kind == routePane || r.Kind == routeSession)
			if gone {
				a.toast, a.toastAt = "The session "+r.Session+" ended.", a.now()
			}
			return gone
		})
	}
}
