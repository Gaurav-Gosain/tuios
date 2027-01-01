package phone

import (
	"cmp"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/arrange"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const keptTerminal = "terminal"

type stages struct {
	all     map[string]*stage
	last    Route
	lastID  string
	read    bool
	lists   map[string]sessionList
	gone    map[string]bool
	rev     int
	stepper int
}

type stage struct {
	edits
	at      Route
	id, was string
	over    bool
	shows   func(AgentKey) bool

	ws     []dc.WindowRow
	titles map[string]string
	names  map[int]string

	tree      *Tree
	treeSpace int
	save      func(*Tree) error

	pane, prev string
	space      int
	last       map[int]string
	zoomed     string
	enlarged   bool

	loaded, busy, again bool
	err, from           string
	rev                 int

	drag         *arrange.Drag
	finger, grab arrange.Point
	pull         *arrange.Pull
	pulledFrom   float64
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

func apart(w dc.WindowRow) bool {
	return w.Minimized || w.Popup || w.Scratch || w.Rail != "" || w.Stack != ""
}

func has(ws []dc.WindowRow, pane string) bool {
	return slices.ContainsFunc(ws, func(w dc.WindowRow) bool { return w.ID == pane })
}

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

func ago(age string) string {
	if age == "" || age == "now" {
		return age
	}
	return age + " ago"
}

func (a *App) paneNote(st *stage, id string) string {
	r := a.paneRow(st.route(id))
	age := func() string { return ago(Age(a.now(), r.Since, false)) }
	switch {
	case r.Item != nil && lampOf(r) == lampNeed:
		return "needs you"
	case r.Agent != nil && r.State == dc.AgentWorking:
		return "at work"
	case r.Agent != nil && lampOf(r) == lampErr:
		return "stopped " + age()
	case r.Agent != nil && r.Since > 0:
		return "finished " + age()
	}
	i := slices.IndexFunc(st.ws, func(w dc.WindowRow) bool { return w.ID == id })
	if i < 0 {
		return ""
	}
	if dir := shortPath(st.ws[i].Cwd); !strings.Contains(a.paneName(st.route(id)), dir) {
		return dir
	}
	return ""
}

func bare(ag dc.Agent) bool {
	return (ag.State == "" || ag.State == "none") && ag.Harness == "" && ag.Source == ""
}

func (a *App) paneRow(r Route) Row {
	row := Row{Machine: r.Machine}
	m := a.machineOf(r.Machine)
	if m == nil {
		return row
	}
	for i := range m.State.Agents {
		if ag := &m.State.Agents[i]; ag.Host == "" && ag.Session == r.Session && ag.Window == r.Window && !bare(*ag) {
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
	st := a.stageOf(r)
	if !a.agentsOn(r.Machine) {
		for _, w := range st.ws {
			if w.ID == r.Window && agentWindow(w) {
				w.Foreground = ""
				return cmp.Or(w.CustomName, plainName(w))
			}
		}
	}
	if len(st.pending) > 0 && st.titles[r.Window] != "" {
		return st.titles[r.Window]
	}
	if ag := a.paneRow(r).Agent; ag != nil && ag.Name != "" && !defaultTitle(ag.Name, r.Window) {
		return ag.Name
	}
	title := r.Title
	if defaultTitle(title, r.Window) {
		title = ""
	}
	return cmp.Or(st.titles[r.Window], title, "Shell")
}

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

func (a *App) lastStage() Route {
	if !a.known.read && a.Hooks.Kept != nil {
		a.known.read = true
		if p := strings.Split(string(a.Hooks.Kept(keptTerminal)), "\n"); len(p) > 1 && a.known.last.Machine == "" {
			a.known.last = Route{Kind: routeSession, Machine: p[0], Session: p[1], Title: p[1]}
			if len(p) > 2 {
				a.known.lastID = p[2]
				a.stageOf(a.known.last).id = p[2]
			}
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
	id := a.stageOf(r).id
	if last := a.known.last; last.Machine == r.Machine && last.Session == r.Session && a.known.lastID == id {
		return
	}
	a.known.lastID = id
	a.known.last = Route{Kind: routeSession, Machine: r.Machine, Session: r.Session, Title: r.Session}
	if a.Hooks.Keep != nil {
		_ = a.Hooks.Keep(keptTerminal, []byte(r.Machine+"\n"+r.Session+"\n"+id))
	}
}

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

func (a *App) readStage(st *stage) {
	if len(st.pending) > 0 {
		return
	}
	if st.busy {
		st.again = true
		return
	}
	if st.drag != nil || st.pull != nil {
		return
	}
	st.busy = true
	r, rev, edits := st.at, st.rev, a.known.rev
	r.Window = cmp.Or(st.pane, a.paneIn(st, a.panes(st)))
	target := a.stageTarget(st, r.Window)
	space := st.space
	known := st.loaded
	agents := a.agentsOn(r.Machine)
	may := a.machineOf(r.Machine) != nil && !a.viewOnly(r.Machine)
	go func() {
		laid := make(chan layoutRead, 1)
		go func() {
			tree, err := a.B.Layout(r.Machine, r.Session)
			laid <- layoutRead{tree, err}
		}()
		ws, err := a.windowsOf(r.Machine, r.Session, agents)
		if i := slices.IndexFunc(ws, func(w dc.WindowRow) bool { return w.ID == r.Window }); i >= 0 {
			space = ws[i].Workspace
			if w := ws[i]; err == nil && may && w.Exited && !w.KeepOpen && w.PTY != "" {
				a.closeExited(target, w.PTY)
			}
		} else if i := slices.IndexFunc(ws, func(w dc.WindowRow) bool { return w.Focused }); i >= 0 && !known {
			space = ws[i].Workspace
		} else if len(ws) > 0 {
			space = nextSpace(ws, space)
		}
		var tree *Tree
		var save func(*Tree) error
		names := map[int]string{}
		if err == nil && len(ws) > 0 {
			tree, save = a.layoutOf(r, ws, space, <-laid)
			if slices.ContainsFunc(ws, func(w dc.WindowRow) bool { return w.Workspace != space }) {
				var info struct {
					Names map[int]string `json:"workspace_names"`
				}
				if a.B.Call(r.Machine, "session-info", map[string]any{"session": r.Session}, &info) == nil {
					maps.Copy(names, info.Names)
				}
			}
		}
		a.soon(func() {
			st.busy = false
			held := st.drag != nil || st.pull != nil
			old := held || st.rev != rev || a.known.rev != edits || agents != a.agentsOn(r.Machine)
			if (st.again || old) && !held {
				defer a.readStage(st)
			}
			st.again = false
			if old {
				return
			}
			if err != nil {
				if words := a.listWords(r.Machine, err); words != st.err {
					a.change(func() { st.err = words })
				}
				return
			}
			if st.loaded && st.err == "" && st.from == r.Session && st.treeSpace == space && has(ws, st.pane) &&
				reflect.DeepEqual(st.ws, ws) && reflect.DeepEqual(st.tree, tree) && maps.Equal(st.names, names) && (st.save == nil) == (save == nil) {
				st.save = save
				return
			}
			a.change(func() {
				st.err, st.loaded, st.from = "", true, r.Session
				st.ws, st.tree, st.save, st.treeSpace, st.names = ws, tree, save, space, names
				for local, id := range st.bound {
					if !has(ws, id) {
						delete(st.bound, local)
					}
				}
				for _, w := range ws {
					st.titles[w.ID] = windowTitle(w)
					if w.ID == st.pane && st.space != w.Workspace {
						st.space, st.last[w.Workspace] = w.Workspace, w.ID
					}
				}
				if !has(ws, st.pane) {
					a.choose(st, a.paneIn(st, a.panes(st)))
				}
				a.followZoom(st)
			})
			a.look()
		})
	}()
}

func (a *App) closeExited(t Target, pty string) {
	ws, err := a.B.Windows(t.Machine, t.Session)
	if err != nil {
		return
	}
	for _, w := range ws {
		if w.ID == t.Window && w.PTY == pty && w.Exited && !w.KeepOpen {
			expect := dc.Expect{NoQuestion: true, AtRest: w.Harness != "" || w.Agent != "" && w.Agent != "none"}
			_ = a.B.CallAs(t, "close-window", expect.On(map[string]any{"session": t.Session, "window": t.Window}), nil)
			return
		}
	}
}

func (a *App) listWords(machine string, err error) string {
	if m := a.machineOf(machine); m != nil && !m.Up() {
		return machine + " does not answer. The app connects again."
	}
	return refusedWords(machine, "list", err)
}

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

type layoutRead struct {
	tree *Tree
	err  error
}

func (a *App) layoutOf(r Route, ws []dc.WindowRow, space int, laid layoutRead) (*Tree, func(*Tree) error) {
	tree := laid.tree
	if laid.err == nil && slices.ContainsFunc(ws, func(w dc.WindowRow) bool {
		return w.Workspace == space && slices.Contains(tree.Leaves(), w.ID)
	}) {
		return cloneLayout(tree), func(next *Tree) error { copyRatios(tree, next); return a.B.SetLayout(r.Machine, r.Session, tree) }
	}
	var data struct {
		Tree   map[string]any
		Leaves map[string]string
	}
	params := map[string]any{"session": r.Session, "workspace": space}
	err := a.B.Call(r.Machine, "layout-tree", params, &data)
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
	tree = parse(root)
	return cloneLayout(tree), func(next *Tree) error {
		copyRatios(tree, next)
		for t, n := range nodes {
			n["split_ratio"] = t.Ratio
		}
		return a.B.Call(r.Machine, "set-layout-tree", map[string]any{"session": r.Session, "workspace": space, "tree": data.Tree, "leaves": data.Leaves}, nil)
	}
}
