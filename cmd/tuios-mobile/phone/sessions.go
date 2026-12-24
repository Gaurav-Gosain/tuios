package phone

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/arrange"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// keptTerminal names the small file with the session of the Terminal screen.
const keptTerminal = "terminal"

// stages is what the app knows of the panes of each session.
type stages struct {
	all     map[string]*stage
	last    Route
	closing *closingPane
	// gone holds the panes that the person closed. The machine may list one
	// for a moment more.
	gone map[string]bool
	rev  int
	// stepper counts the pages that took the keys for the next pane.
	stepper int
}

// stage is a session as its page shows it. It stays when the page goes, so
// that the person comes back to the same pane. Only the main thread uses it.
type stage struct {
	at Route
	// id is the session, and was its name before the person changed it here,
	// which the machine may list for a moment more.
	id, was string

	ws     []dc.WindowRow
	titles map[string]string
	names  map[int]string

	// tree is the layout of the workspace treeSpace, and save writes a change
	// of its ratios. Save is nil for a layout that the app made up.
	tree      *Tree
	treeSpace int
	save      func() error

	pane, prev string
	space      int
	last       map[int]string
	zoomed     string
	enlarged   bool

	loaded, busy, again bool
	err                 string
	rev                 int

	drag   *arrange.Drag
	finger arrange.Point
	pull   *arrange.Pull
}

func (a *App) stageOf(r Route) *stage {
	k := Route{Machine: r.Machine, Session: r.Session}.key()
	st := a.known.all[k]
	if st == nil {
		st = &stage{at: Route{Kind: routeSession, Machine: r.Machine, Session: r.Session, Title: r.Session}, titles: map[string]string{}, last: map[int]string{}}
		if a.known.all == nil {
			a.known.all, a.known.gone = map[string]*stage{}, map[string]bool{}
		}
		a.known.all[k] = st
	}
	return st
}

func (st *stage) route(pane string) Route {
	r := st.at
	r.Kind, r.Window, r.Title = routePane, pane, st.titles[pane]
	return r
}

// panes are the panes of the session that are open, in the order of their
// workspaces. A device that may not close a pane keeps one that ended, to read
// its last text.
func (a *App) panes(st *stage) []dc.WindowRow {
	m := a.machineOf(st.at.Machine)
	look := a.viewOnly(st.at.Machine)
	out := slices.DeleteFunc(slices.Clone(st.ws), func(w dc.WindowRow) bool {
		p := a.openOf(st.route(w.ID))
		ended := w.Exited || p != nil && p.Closed()
		return ended && !w.KeepOpen && !look || a.known.gone[st.route(w.ID).key()] || m != nil && m.State.Gone[w.ID]
	})
	slices.SortStableFunc(out, func(x, y dc.WindowRow) int { return x.Workspace - y.Workspace })
	return out
}

// apart reports whether w is out of the layout of its workspace.
func apart(w dc.WindowRow) bool {
	return w.Minimized || w.Popup || w.Scratch || w.Rail != "" || w.Stack != ""
}

func has(ws []dc.WindowRow, pane string) bool {
	return slices.ContainsFunc(ws, func(w dc.WindowRow) bool { return w.ID == pane })
}

// paneIn is the pane in use: the one that the person chose, or the best one of
// ws after that one closed.
func (a *App) paneIn(st *stage, ws []dc.WindowRow) string {
	if has(ws, st.pane) {
		return st.pane
	}
	near := slices.DeleteFunc(slices.Clone(ws), apart)
	if len(near) == 0 {
		near = ws
	}
	if len(near) == 0 {
		return ""
	}
	focus := max(0, slices.IndexFunc(near, func(w dc.WindowRow) bool { return w.Focused }))
	space := near[focus].Workspace
	if st.pane != "" {
		space = nextSpace(near, st.space)
	}
	near = slices.DeleteFunc(near, func(w dc.WindowRow) bool { return w.Workspace != space })
	if has(near, st.prev) {
		return st.prev
	}
	best := near[0]
	for _, w := range near {
		switch {
		case a.paneRow(st.route(w.ID)).Item != nil:
			return w.ID
		case w.Focused:
			best = w
		}
	}
	return best.ID
}

// nextSpace is space while it has a pane, or the workspace after it that does.
func nextSpace(ws []dc.WindowRow, space int) int {
	first, after := ws[0].Workspace, 0
	for _, w := range ws {
		if w.Workspace == space {
			return space
		}
		first = min(first, w.Workspace)
		if w.Workspace > space && (after == 0 || w.Workspace < after) {
			after = w.Workspace
		}
	}
	return cmp.Or(after, first)
}

// treeOf is the layout that shows the panes ws of a workspace. Own says that
// the machine has the same one.
func (st *stage) treeOf(ws []dc.WindowRow, pane string, space int) (tree *Tree, own bool) {
	if st.treeSpace == space {
		tree = st.tree
	}
	for _, id := range tree.Leaves() {
		if !slices.ContainsFunc(ws, func(w dc.WindowRow) bool { return w.ID == id && w.Workspace == space }) {
			tree = tree.Without(id)
		}
	}
	for _, w := range ws {
		if w.Workspace == space && (!apart(w) || w.ID == pane) {
			tree = tree.With(w.ID)
		}
	}
	return tree, tree != nil && tree == st.tree && st.save != nil
}

// paneRow is a pane with its agent and its question.
func (a *App) paneRow(r Route) Row {
	row := Row{Machine: r.Machine}
	m := a.machineOf(r.Machine)
	if m == nil {
		return row
	}
	for i := range m.State.Agents {
		if ag := &m.State.Agents[i]; ag.Host == "" && ag.Session == r.Session && ag.Window == r.Window {
			row.Agent, row.State, row.Since = ag, ag.State, ag.StateAt
		}
	}
	for i := range m.State.Items {
		if it := &m.State.Items[i]; it.Host == "" && it.Session == r.Session && it.Window == r.Window && appui.NeedsItem(it) {
			row.Item, row.Since = it, it.Since
		}
	}
	return row
}

func (a *App) paneName(r Route) string {
	if ag := a.paneRow(r).Agent; ag != nil && ag.Name != "" {
		return ag.Name
	}
	return cmp.Or(a.stageOf(r).titles[r.Window], r.Title, "Shell")
}

// choosePane makes a pane the one in use. It opens the session when that is not
// on the screen.
func (a *App) choosePane(r Route) {
	st := a.stageOf(r)
	if st.pane == r.Window {
		return
	}
	a.change(func() { a.choose(st, r.Window) })
	a.look()
}

func (a *App) choose(st *stage, pane string) {
	ws := a.panes(st)
	if now := a.paneIn(st, ws); now != pane {
		st.prev = now
	}
	st.pane = pane
	if i := slices.IndexFunc(ws, func(w dc.WindowRow) bool { return w.ID == pane }); i >= 0 {
		st.space = ws[i].Workspace
		st.last[st.space] = pane
	}
}

// lastStage is the session that the Terminal screen shows: the one used last on
// this device, or else on the machines.
func (a *App) lastStage() Route {
	if a.known.last.Machine == "" && a.Hooks.Kept != nil {
		if m, name, ok := strings.Cut(string(a.Hooks.Kept(keptTerminal)), "\n"); ok {
			a.known.last = Route{Kind: routeSession, Machine: m, Session: name, Title: name}
		}
	}
	last := a.known.last
	if a.machineOf(last.Machine) != nil {
		if name := a.whereIs(a.stageOf(last)); name != "" {
			last.Session, last.Title = name, name
			return last
		}
	}
	var best Route
	var at int64 = -1
	for _, m := range a.snap.Machines {
		for _, ss := range m.State.Sessions {
			if m.Up() && ss.LastActive > at {
				best, at = Route{Kind: routeSession, Machine: m.Name, Session: ss.Name, Title: ss.Name}, ss.LastActive
			}
		}
	}
	return best
}

func (a *App) usedNow(r Route) {
	if last := a.known.last; last.Machine == r.Machine && last.Session == r.Session {
		return
	}
	a.known.last = Route{Kind: routeSession, Machine: r.Machine, Session: r.Session, Title: r.Session}
	if a.Hooks.Keep != nil {
		_ = a.Hooks.Keep(keptTerminal, []byte(r.Machine+"\n"+r.Session))
	}
}

// panesMark changes when a list of panes may be old.
func (a *App) panesMark(r Route) [2]uint64 {
	mark := [2]uint64{uint64(a.known.rev)}
	if m := a.machineOf(r.Machine); m != nil {
		mark[1] = m.State.PanesMark(r.Session)
		if m.Up() {
			mark[1]++
		}
	}
	return mark
}

// readStage reads the panes and the layout of a session again.
func (a *App) readStage(st *stage) {
	if st.busy {
		st.again = true
		return
	}
	if st.drag != nil || st.pull != nil {
		return
	}
	st.busy = true
	r, rev := st.at, st.rev
	ws := a.panes(st)
	r.Window = a.paneIn(st, ws)
	space := st.space
	known := st.loaded
	may := a.machineOf(r.Machine) != nil && !a.viewOnly(r.Machine)
	go func() {
		ws, err := a.windowsOf(r.Machine, r.Session)
		if i := slices.IndexFunc(ws, func(w dc.WindowRow) bool { return w.ID == r.Window }); i >= 0 {
			space = ws[i].Workspace
			if ws[i].Exited && !ws[i].KeepOpen && may {
				_, _ = a.B.Do(r.Machine, "close-window", map[string]any{"session": r.Session, "window": r.Window})
			}
		} else if i := slices.IndexFunc(ws, func(w dc.WindowRow) bool { return w.Focused }); i >= 0 && !known {
			space = ws[i].Workspace
		} else if len(ws) > 0 {
			space = nextSpace(ws, space)
		}
		var tree *Tree
		var save func() error
		names := map[int]string{}
		if err == nil && len(ws) > 0 {
			tree, save = a.layoutOf(r, ws, space)
			if slices.ContainsFunc(ws, func(w dc.WindowRow) bool { return w.Workspace != space }) {
				var info struct {
					Names map[int]string `json:"workspace_names"`
				}
				if a.B.Call(r.Machine, "session-info", map[string]any{"session": r.Session}, &info) == nil {
					maps.Copy(names, info.Names)
				}
			}
		}
		a.later(func() {
			st.busy = false
			if st.again || st.rev != rev || st.drag != nil || st.pull != nil {
				st.again = false
				if st.drag == nil && st.pull == nil {
					a.readStage(st)
				}
				return
			}
			if err != nil {
				st.err = a.listWords(r.Machine, err)
				return
			}
			st.err, st.loaded = "", true
			st.ws, st.tree, st.save, st.treeSpace, st.names = ws, tree, save, space, names
			for _, w := range ws {
				st.titles[w.ID] = windowTitle(w)
			}
			if !has(ws, st.pane) {
				a.choose(st, a.paneIn(st, a.panes(st)))
			}
			a.followZoom(st)
		})
	}()
}

func (a *App) listWords(machine string, err error) string {
	if m := a.machineOf(machine); m != nil && !m.Up() {
		return machine + " does not answer. The app connects again."
	}
	return refusedWords(machine, "list", err)
}

// followZoom shows one pane alone when the session does.
func (a *App) followZoom(st *stage) {
	zoomed := ""
	for _, w := range st.ws {
		if w.Zoomed && !w.Minimized && w.Workspace == st.space {
			zoomed = w.ID
		}
	}
	if zoomed == st.zoomed {
		return
	}
	st.zoomed, st.enlarged = zoomed, zoomed != ""
	if zoomed != "" {
		a.choose(st, zoomed)
	}
}

// layoutOf reads the layout of a workspace. The short call gives the one that
// the session shows, and any other workspace needs the long one.
func (a *App) layoutOf(r Route, ws []dc.WindowRow, space int) (*Tree, func() error) {
	tree, err := a.B.Layout(r.Machine, r.Session)
	if err == nil && slices.ContainsFunc(ws, func(w dc.WindowRow) bool {
		return w.Workspace == space && slices.Contains(tree.Leaves(), w.ID)
	}) {
		return tree, func() error { return a.B.SetLayout(r.Machine, r.Session, tree) }
	}
	var data struct {
		Tree   map[string]any
		Leaves map[string]string
	}
	params := map[string]any{"session": r.Session, "workspace": space}
	err = a.B.Call(r.Machine, "layout-tree", params, &data)
	root, _ := data.Tree["root"].(map[string]any)
	if root == nil || err != nil {
		return nil, nil
	}
	nodes := map[*Tree]map[string]any{}
	var parse func(map[string]any) *Tree
	parse = func(n map[string]any) *Tree {
		left, _ := n["left"].(map[string]any)
		right, _ := n["right"].(map[string]any)
		if left == nil || right == nil {
			id, _ := n["window_id"].(float64)
			return &Tree{Pane: data.Leaves[itoa(int(id))]}
		}
		ratio, _ := n["split_ratio"].(float64)
		t := &Tree{Row: n["split_type"] == float64(1), Ratio: ratio, A: parse(left), B: parse(right)}
		nodes[t] = n
		return t
	}
	return parse(root), func() error {
		for t, n := range nodes {
			n["split_ratio"] = t.Ratio
		}
		return a.B.Call(r.Machine, "set-layout-tree", map[string]any{"session": r.Session, "workspace": space, "tree": data.Tree, "leaves": data.Leaves}, nil)
	}
}
