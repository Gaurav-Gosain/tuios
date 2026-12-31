package phone

import (
	"cmp"
	"errors"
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
	st := a.stageOf(r)
	t := a.stageTarget(st, r.Window)
	a.dialog.Set(&dialog{title: "Rename the pane", ok: "Rename", value: a.paneName(r), input: true, submit: func(v string) {
		a.rename(st, t, "set-window", map[string]any{"name": v}, "The pane name did not change", func() { st.setTitle(st.real(r.Window), v) })
	}})
}

func (a *App) renameSpace(st *stage, n int, was string) {
	if !a.may(st.at.Machine, "write") {
		return
	}
	t := a.stageTarget(st, "")
	a.dialog.Set(&dialog{title: "Rename the workspace", ok: "Rename", value: was, input: true, submit: func(v string) {
		a.rename(st, t, "set-workspace-name", map[string]any{"workspace": n, "name": v}, "The workspace name did not change", func() {
			st.names = maps.Clone(st.names)
			if st.names == nil {
				st.names = map[int]string{}
			}
			st.names[n] = v
		})
	}})
}

func (a *App) newPane(r Route) {
	a.addPane(r, "new-window", map[string]any{}, "The pane did not open", nil)
}

func (a *App) newSpace(st *stage) {
	n := 1
	for slices.ContainsFunc(st.ws, func(w dc.WindowRow) bool { return w.Workspace == n }) {
		n++
	}
	a.addPane(st.at, "new-window", map[string]any{"workspace": n}, "The workspace did not open", nil)
}

func (a *App) splitPane(r Route, side arrange.Side) {
	a.addPane(r, "split-window", map[string]any{"window": r.Window, "side": string(side)}, "The pane did not split", nil)
}

func (a *App) addPane(r Route, verb string, params map[string]any, fail string, input []byte) {
	if !a.may(r.Machine, "open") {
		return
	}
	st := a.stageOf(r)
	st.serial++
	local := "opening:" + itoa(st.serial)
	space, _ := params["workspace"].(int)
	if space == 0 {
		space = st.space
	}
	if verb == "new-window" && space > 0 {
		params["workspace"] = space
	}
	params["focus"] = false
	title := "Shell"
	if len(input) > 0 {
		a.pane(st.route(local)).Send(input)
	}
	a.edit(st, stageEdit{apply: func() {
		id := st.real(local)
		tree, _ := st.treeOf(st.ws, st.real(r.Window), space)
		if side, ok := params["side"].(string); ok {
			tree = tree.Beside(id, st.real(r.Window), arrange.Side(side))
		}
		st.tree, st.treeSpace, st.save = tree.With(id), space, nil
		st.ws = append(slices.Clone(st.ws), dc.WindowRow{ID: id, DisplayName: title, Workspace: space})
		st.setTitle(id, title)
	}, start: func(finish func(bool)) {
		params["session"] = st.at.Session
		target := st.real(r.Window)
		if verb == "split-window" {
			params["window"] = target
		}
		go func() {
			var out map[string]any
			err := errClosed
			if verb != "split-window" || !provisional(target) {
				out, err = a.B.Do(r.Machine, verb, params)
			}
			id, _ := out["window_id"].(string)
			given, _ := out["name"].(string)
			if err == nil && (id == "" || provisional(id)) {
				err = errors.New("The machine did not identify the pane. Check the layout.")
			}
			a.later(func() {
				if err != nil {
					a.keepOpening(st, local)
					finish(false)
					return
				}
				if !defaultTitle(given, id) {
					title = cmp.Or(given, "Shell")
				}
				a.bindPane(st, local, id)
				finish(true)
			})
			if err != nil {
				a.fail(r.Machine, fail, err)
			} else {
				a.B.Refresh()
			}
		}()
	}})
	a.change(func() { st.enlarged = false; a.choose(st, local) })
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
	a.edit(st, stageEdit{apply: func() {
		id := st.real(p.ID)
		dest := t
		dest.Pane = st.real(t.Pane)
		switch t.Kind {
		case arrange.Swap, arrange.Beside:
			if st.treeSpace == f.Workspace && !f.Fitted {
				field := f
				field.Tree = st.tree
				st.tree, st.save = field.After(arrange.Pane{ID: id}, dest), nil
			}
		case arrange.ToWorkspace:
			st.ws = slices.Clone(st.ws)
			for i := range st.ws {
				if st.ws[i].ID == id {
					st.ws[i].Workspace = t.Workspace
				}
			}
			st.tree, st.save = st.tree.Without(id), nil
		case arrange.ToSession:
			st.remove(id)
		}
	}, start: func(finish func(bool)) {
		dest := t
		dest.Pane = st.real(t.Pane)
		id := st.real(p.ID)
		verb, params = dest.Request(st.at.Session, id)
		go func() {
			ok := false
			if !provisional(id) && !provisional(dest.Pane) {
				_, ok = a.do(machine, verb, params, "The pane did not move")
			}
			a.later(func() {
				finish(ok)
				if ok {
					switch t.Kind {
					case arrange.ToWorkspace:
						a.say(name+" is in workspace "+itoa(t.Workspace)+" now.", nil)
					case arrange.ToSession:
						a.say(name+" is in "+t.Session+" now.", nil)
					}
				}
			})
		}()
	}})
	a.change(func() {
		if t.Kind == arrange.Swap || t.Kind == arrange.Beside {
			a.choose(st, p.ID)
		} else {
			a.stay(st, p.ID)
		}
	})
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
