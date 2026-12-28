package phone

import (
	"cmp"
	"maps"
	"slices"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui/arrange"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func (a *App) renamePane(r Route) {
	if !a.may(r.Machine, "write") {
		return
	}
	t := a.stageTarget(a.stageOf(r), r.Window)
	a.askName("Rename the pane", "Rename", a.paneName(r), func(v string) {
		if _, err := a.actOn(t, "set-window", map[string]any{"window": r.Window, "name": v}); err != nil {
			a.fail(r.Machine, "The pane name did not change", err)
			return
		}
		a.later(func() {
			a.stageOf(r).titles[r.Window] = v
			a.known.rev++
		})
	})
}

func (a *App) renameSpace(st *stage, n int, was string) {
	if !a.may(st.at.Machine, "write") {
		return
	}
	t := a.stageTarget(st, "")
	a.askName("Rename the workspace", "Rename", was, func(v string) {
		if _, err := a.actOn(t, "set-workspace-name", map[string]any{"workspace": n, "name": v}); err != nil {
			a.fail(t.Machine, "The workspace name did not change", err)
			return
		}
		a.later(func() {
			st.names = maps.Clone(st.names)
			if st.names == nil {
				st.names = map[int]string{}
			}
			st.names[n] = v
			a.known.rev++
		})
	})
}

func (a *App) newPane(r Route) {
	a.addPane(r, "new-window", map[string]any{"session": r.Session, "focus": false}, "The pane did not open", func(t *Tree, id string) *Tree { return t.With(id) })
}

func (a *App) newSpace(st *stage) {
	n := 1
	for slices.ContainsFunc(st.ws, func(w dc.WindowRow) bool { return w.Workspace == n }) {
		n++
	}
	a.addPane(st.at, "new-window", map[string]any{"session": st.at.Session, "focus": false, "workspace": n}, "The workspace did not open", func(t *Tree, id string) *Tree { return t.With(id) })
}

func (a *App) splitPane(r Route, side arrange.Side) {
	a.addPane(r, "split-window", map[string]any{"session": r.Session, "window": r.Window, "focus": false, "side": string(side)}, "The pane did not split",
		func(t *Tree, id string) *Tree { return t.Beside(id, r.Window, side) })
}

func (a *App) addPane(r Route, verb string, params map[string]any, fail string, put func(*Tree, string) *Tree) {
	if !a.may(r.Machine, "open") {
		return
	}
	go func() {
		out, ok := a.do(r.Machine, verb, params, fail)
		if !ok {
			return
		}
		id, _ := out["window_id"].(string)
		given, _ := out["name"].(string)
		if defaultTitle(given, id) {
			given = ""
		}
		a.later(func() {
			st := a.stageOf(r)
			st.rev++
			a.known.rev++
			if id == "" {
				return
			}
			if !has(st.ws, id) {
				space := st.space
				if n, ok := params["workspace"].(int); ok {
					space, st.tree = n, nil
				}
				st.ws = append(slices.Clone(st.ws), dc.WindowRow{ID: id, DisplayName: cmp.Or(given, "Shell"), Workspace: space})
				st.titles[id] = cmp.Or(st.titles[id], given, "Shell")
				st.tree, st.save, st.treeSpace = put(st.tree, id), nil, space
			}
			st.enlarged = false
			a.choose(st, id)
		})
	}()
}

func (a *App) steps(st *stage) {
	a.known.stepper++
	mine := a.known.stepper
	ui.OnCleanup(func() {
		if a.known.stepper == mine {
			a.term.stage = nil
		}
	})
	a.term.stage = func(id string) bool {
		by := 1
		if id == actionPrevWindow || id == actionPrevSession {
			by = -1
		}
		if id == actionNextWindow || id == actionPrevWindow {
			if !st.loaded {
				return false
			}
			ws := a.panes(st)
			now := a.paneIn(st, ws)
			if i := slices.IndexFunc(ws, func(w dc.WindowRow) bool { return w.ID == now }); i >= 0 {
				a.choosePane(st.route(ws[(i+by+len(ws))%len(ws)].ID))
			}
			return true
		}
		m := a.machineOf(st.at.Machine)
		if m == nil {
			return true
		}
		all := m.State.Sessions
		if i := slices.IndexFunc(all, func(ss dc.SessionRow) bool { return ss.Name == st.at.Session }); i >= 0 && len(all) > 1 {
			name := all[(i+by+len(all))%len(all)].Name
			a.showSession(Route{Kind: routeSession, Machine: m.Name, Session: name, Title: name})
		}
		return true
	}
}

func (a *App) enlargePane(r Route) {
	st := a.stageOf(r)
	a.change(func() {
		on := !st.enlarged || a.paneIn(st, a.panes(st)) != r.Window
		a.choose(st, r.Window)
		st.enlarged = on
	})
}

func (a *App) field(st *stage, v stageView, sessions bool) arrange.Field {
	f := arrange.Field{Tree: v.tree, Box: v.box, Fitted: !v.own, Workspace: v.space}
	if v.single {
		f.Tree, f.Fitted = v.whole, !v.own
		f.Box = arrange.Rect{W: 4 * arrange.MinW, H: 4 * arrange.MinH}
	}
	for _, n := range v.spaces {
		if !st.scratch(n) {
			f.Zones = append(f.Zones, arrange.Zone{Workspace: n})
		}
	}
	if m := a.machineOf(st.at.Machine); sessions && m != nil {
		for _, ss := range m.State.Sessions {
			if ss.Name != st.at.Session {
				f.Zones = append(f.Zones, arrange.Zone{Session: ss.Name})
			}
		}
	}
	return f
}

func (a *App) moved(st *stage, id string) arrange.Pane {
	i := slices.IndexFunc(st.ws, func(w dc.WindowRow) bool { return w.ID == id })
	if i < 0 {
		return arrange.Pane{ID: id}
	}
	w := st.ws[i]
	return arrange.Pane{ID: id, Host: w.Host, Loose: apart(w) || w.Floating, Popup: w.Popup, Scratch: w.Scratch, TML: w.Surface != ""}
}

func (a *App) movePane(st *stage, f arrange.Field, p arrange.Pane, t arrange.Target) {
	verb, params := t.Request(st.at.Session, p.ID)
	if verb == "" || !a.may(st.at.Machine, "write") {
		return
	}
	r := st.route(p.ID)
	name, machine := a.paneName(r), st.at.Machine
	a.change(func() {
		st.rev++
		switch t.Kind {
		case arrange.Swap, arrange.Beside:
			if st.treeSpace == f.Workspace && !f.Fitted {
				st.tree, st.save = f.After(p, t), nil
			}
			a.choose(st, p.ID)
		case arrange.ToWorkspace:
			st.ws = slices.Clone(st.ws)
			for i := range st.ws {
				if st.ws[i].ID == p.ID {
					st.ws[i].Workspace = t.Workspace
				}
			}
			a.stay(st, p.ID)
		case arrange.ToSession:
			st.ws = slices.DeleteFunc(slices.Clone(st.ws), func(w dc.WindowRow) bool { return w.ID == p.ID })
			a.stay(st, p.ID)
		}
	})
	go func() {
		if _, ok := a.do(machine, verb, params, "The pane did not move"); ok {
			switch t.Kind {
			case arrange.ToWorkspace:
				a.Toast(name + " is in workspace " + itoa(t.Workspace) + " now.")
			case arrange.ToSession:
				a.Toast(name + " is in " + t.Session + " now.")
			}
		}
		a.later(func() {
			st.rev++
			a.known.rev++
		})
	}()
}

func (a *App) stay(st *stage, left string) {
	if st.pane != left {
		return
	}
	ws := slices.DeleteFunc(a.panes(st), func(w dc.WindowRow) bool { return w.ID == left })
	if len(ws) > 0 {
		a.choose(st, a.paneIn(st, ws))
	}
}
