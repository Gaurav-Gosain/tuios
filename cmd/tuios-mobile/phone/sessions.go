//go:build mygo0

package phone

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func (a *App) sessions(c *ui.Context, s *Style, compact bool) {
	a.screenTitle(c, s, "Sessions", func() { a.newSessionButton(c, s) })
	ui.Scroll(c.Key("sessions")).Grow(1).Basis(0).Children(func() {
		ui.Column(c).Padding(0, appui.PhoneMargin, 24, appui.PhoneMargin).Children(func() {
			if len(a.snap.Machines) == 0 {
				a.noMachines(c, s)
				return
			}
			for _, m := range a.snap.Machines {
				if a.filter != "" && m.Name != a.filter {
					continue
				}
				s.Section(c, m.Name, len(m.State.Sessions))
				if !m.Up() {
					s.Txt(c, m.Status.Text, s.Type.Meta, s.Text3).Wrap().PaddingBottom(8)
				} else if a.viewOnly(m.Name) {
					s.Txt(c, "View only. "+deniedTitle(m.Name, []string{"write"}), s.Type.Meta, s.Text3).Wrap().Margin(0, 0, 8, 0)
				}
				for i, ss := range m.State.Sessions {
					last := i == len(m.State.Sessions)-1 || a.sessionOpen(m.Name, m.State.Sessions[i+1].Name)
					a.sessionRow(c, s, m, ss, last)
				}
			}
		})
	})
}

func (a *App) sessionRow(c *ui.Context, s *Style, m Machine, ss dc.SessionRow, last bool) {
	agents, need := 0, false
	for _, ag := range m.State.Agents {
		if ag.Session == ss.Name && ag.Harness != "" {
			agents++
			need = need || ag.State == dc.AgentNeedsInput
		}
	}
	var dot *ui.Color
	if need {
		dot = &s.Need
	}
	el := s.listRow(c, ui.Row(c.Key("sess-"+m.Name+ss.Name)), a.sessionOpen(m.Name, ss.Name), last, func(under ui.Color) { s.iconTile(c, "layers", dot, under) }, func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			s.Txt(c, ss.Name, s.Type.RowName, s.Text).SingleLine().Ellipsis("...").Grow(1).Basis(0)
			if agents > 0 {
				s.Txt(c, plural(agents, "agent", "agents"), s.Type.Meta, s.Text3).SingleLine().Shrink(0).FontFeatures("tnum")
			}
		})
		line := shortPath(ss.Dir)
		if a.sharedName(m.Name, ss.Name) {
			line = meta(m.Name, line)
		}
		if line != "" {
			s.Txt(c, line, s.Type.RowLine, s.Text2).SingleLine().Ellipsis("...")
		}
	})
	if el.Clicked() {
		r := Route{Kind: routeSession, Machine: m.Name, Session: ss.Name, Title: ss.Name}
		a.direct = r.key()
		a.Open(r, a.lay.Regions > 1)
	}
}

func (a *App) sharedName(machine, session string) bool {
	return slices.ContainsFunc(a.snap.Machines, func(m Machine) bool {
		return m.Name != machine && slices.ContainsFunc(m.State.Sessions, func(ss dc.SessionRow) bool { return ss.Name == session })
	})
}

func (a *App) openOnly(r Route, st *windowsState) {
	if a.direct != r.key() || !st.loaded || st.err != "" {
		return
	}
	a.direct = ""
	if len(st.ws) == 1 {
		w := st.ws[0]
		a.pending <- func() {
			if t := a.top(); t != nil && t.Kind == routeSession && t.key() == r.key() {
				a.openPane(r.Machine, r.Session, w.ID, windowTitle(w), w.Harness)
			}
		}
		a.redraw()
	}
}

func (a *App) sessionOpen(machine, session string) bool {
	r := a.top()
	return r != nil && a.lay.Regions > 1 && r.Machine == machine && r.Session == session
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return itoa(n) + " " + many
}

type windowsState struct {
	gen     paneGen
	ws      []dc.WindowRow
	loading bool
	err     string
	at      time.Time
	loaded  bool
}

func (a *App) sessionScreen(c *ui.Context, s *Style, r Route, alone bool) {
	if (!alone || a.tabletopOn()) && a.lay.Panes != 1 {
		a.stage(c, s, r)
		return
	}
	page := ui.Column(c.Key("session-" + r.key())).Grow(1).Basis(0)
	st := ui.Local(page, "windows", func() windowsState { return windowsState{} })
	a.loadWindows(r, st)
	if alone {
		a.openOnly(r, st)
	}
	page.Children(func() {
		if st.loaded && st.err == "" && len(st.ws) == 0 {
			a.noPanes(c, s, r, func() {
				if alone && s.IconButton(c.Key("back"), "chevron-left", "Back", 48, false).Clicked() {
					a.leavePage()
				}
			})
			return
		}
		a.header(c, s, r.Session, r.Machine, alone, func() { a.sessionMenu(c, s, r, true) })
		a.windowList(c, s, r, st)
	})
}

func (a *App) windowList(c *ui.Context, s *Style, r Route, st *windowsState) {
	ui.Scroll(c.Key("windows-" + r.key())).Grow(1).Basis(0).Children(func() {
		ui.Column(c).Padding(0, appui.PhoneMargin, 24, appui.PhoneMargin).Children(func() {
			if !st.loaded {
				s.Txt(c, "Loading panes", s.Type.RowLine, s.Text2)
				return
			}
			if st.err != "" {
				s.Txt(c, st.err, s.Type.Meta, s.Need).Wrap()
			}
			for i, w := range st.ws {
				ag, it := a.agentOf(r.Machine, r.Session, w.ID)
				row := Row{Machine: r.Machine, Agent: ag, Item: it}
				if ag == nil {
					row.Agent = &dc.Agent{Session: r.Session, Window: w.ID, Name: windowTitle(w), Harness: w.Harness}
				} else {
					row.State, row.Since = ag.State, ag.StateAt
				}
				if row.Agent.Name == "" {
					row.Agent.Name = windowTitle(w)
				}
				lead := func(under ui.Color) { s.Tile(c, row.Harness(), appui.PhoneTile, s.StateColor(row.State, it), under) }
				el := s.listRow(c, ui.Row(c.Key("w-"+w.ID)), false, i == len(st.ws)-1, lead, func() {
					s.Txt(c, row.Name(), s.Type.RowName, s.Text).SingleLine().Ellipsis("...")
					recs := w.Program
					if ag != nil && len(ag.Program) > 0 {
						recs = ag.Program
					}
					pg, hasPg := programOf(recs)
					line := row.Line()
					if line == "" && hasPg {
						line = pg.text
					}
					if line == "" {
						line = w.Title
					}
					if line != "" && line != row.Name() {
						s.Txt(c, line, s.Type.RowLine, s.Text2).SingleLine().Ellipsis("...")
					}
					if hasPg && pg.pct >= 0 {
						s.progressBar(c, pg.pct)
					}
				})
				if el.Clicked() {
					a.openPane(r.Machine, r.Session, w.ID, row.Name(), row.Harness())
				}
			}
		})
	})
}

func (a *App) offline(machine string) bool {
	m := a.machineOf(machine)
	return m != nil && !m.Up()
}

func (a *App) listWords(machine string, err error) string {
	if a.offline(machine) {
		return machine + " is offline. The app connects again."
	}
	return refusedWords(machine, "list", err)
}

func (a *App) loadWindows(r Route, st *windowsState) {
	gen := a.paneGen(r)
	if len(a.gone) > 0 {
		st.ws = a.withoutGone(r, st.ws)
	}
	if st.loading || st.loaded && st.gen == gen && a.now().Sub(st.at) < 5*time.Second {
		return
	}
	st.loading, st.at, st.gen = true, a.now(), gen
	go func() {
		ws, err := a.windowsOf(r.Machine, r.Session)
		a.pending <- func() {
			st.loading, st.loaded = false, true
			st.err = ""
			if err != nil {
				st.err = a.listWords(r.Machine, err)
				if a.offline(r.Machine) {
					return
				}
			}
			st.ws = a.withoutGone(r, ws)
			a.noteWindows(r, ws)
		}
		a.redraw()
	}()
}

type stageState struct {
	tree                      *Tree
	err                       string
	at                        time.Time
	titles                    map[string]string
	names                     map[int]string
	gen                       paneGen
	zoomed                    string
	workspace                 int
	tabs                      []int
	selected                  map[int]string
	loading, saving, dragging bool
	enlarged, empty           bool
	save                      func() error
	ease                      *stageEase
	hold                      func()
}

func (a *App) loadStage(r Route, st *stageState) {
	gen := a.paneGen(r)
	if a.leaving != "" || st.ease != nil || st.hold != nil || st.loading || st.dragging || st.saving || st.gen == gen && !st.at.IsZero() && a.now().Sub(st.at) < 4*time.Second {
		return
	}
	st.loading, st.at, st.gen = true, a.now(), gen
	r = a.stageRoute(r)
	workspace, gone := st.workspace, maps.Clone(a.gone)
	go func() {
		ws, err := a.windowsOf(r.Machine, r.Session)
		ws = slices.DeleteFunc(ws, func(w dc.WindowRow) bool {
			return gone[Route{Machine: r.Machine, Session: r.Session, Window: w.ID}.key()]
		})
		groups := map[int][]dc.WindowRow{}
		var tabs []int
		for _, w := range ws {
			if _, ok := groups[w.Workspace]; !ok {
				tabs = append(tabs, w.Workspace)
			}
			groups[w.Workspace] = append(groups[w.Workspace], w)
			if w.ID == r.Window || r.Window == "" && w.Focused && workspace == 0 {
				workspace = w.Workspace
			}
		}
		slices.Sort(tabs)
		if len(groups[workspace]) == 0 && len(tabs) > 0 {
			workspace = tabs[0]
		}
		rows := groups[workspace]
		tree, layoutErr := a.B.Layout(r.Machine, r.Session)
		save := func() error { return a.B.SetLayout(r.Machine, r.Session, tree) }
		leaves := tree.Leaves()
		if len(tabs) > 1 && !slices.ContainsFunc(rows, func(w dc.WindowRow) bool { return slices.Contains(leaves, w.ID) }) {
			tree, save, layoutErr = a.workspaceLayout(r, workspace)
		}
		if tree == nil || layoutErr != nil {
			save = nil
			tree = chain(rows)
		}
		for _, id := range tree.Leaves() {
			if gone[(Route{Machine: r.Machine, Session: r.Session, Window: id}).key()] {
				tree, save = tree.Without(id), nil
			}
		}
		if whole := withAll(tree, rows, r.Window); whole != tree {
			tree, save = whole, nil
		}
		a.pending <- func() {
			st.loading = false
			if st.dragging || st.saving {
				return
			}
			if a.leaving != "" || a.move != nil && a.stageRoute(r).Window != r.Window {
				st.at = time.Time{}
				return
			}
			if err != nil && (st.tree != nil || a.offline(r.Machine)) {
				if st.tree == nil {
					st.err = a.listWords(r.Machine, err)
				}
				return
			}
			a.putTree(st, tree, workspace, func() {
				st.tree, st.save = tree, save
				st.workspace, st.tabs = workspace, tabs
			})
			st.err, st.empty = "", err == nil && len(ws) == 0
			if err != nil {
				st.err = a.listWords(r.Machine, err)
			} else if st.empty {
				st.tree, st.save = nil, nil
			} else if tree == nil && layoutErr != nil {
				st.err = layoutErr.Error()
			}
			a.noteWindows(r, ws)
			a.followZoom(r, st, rows)
			for _, w := range ws {
				st.titles[w.ID] = windowTitle(w)
				if !slices.ContainsFunc(groups[w.Workspace], func(row dc.WindowRow) bool { return row.ID == st.selected[w.Workspace] }) {
					st.selected[w.Workspace] = w.ID
				}
			}
		}
		a.redraw()
		var info struct {
			Names map[int]string `json:"workspace_names"`
		}
		if err == nil && len(tabs) > 0 && a.B.Call(r.Machine, "session-info", map[string]any{"session": r.Session}, &info) == nil {
			a.pending <- func() { st.names = info.Names }
			a.redraw()
		}
	}()
}

func withAll(tree *Tree, rows []dc.WindowRow, want string) *Tree {
	leaves := tree.Leaves()
	for _, w := range rows {
		apart := w.Minimized || w.Popup || w.Scratch || w.Rail != "" || w.Stack != ""
		if n := len(leaves); n > 0 && (!apart || w.ID == want) && !slices.Contains(leaves, w.ID) {
			tree = &Tree{Row: true, Ratio: float64(n) / float64(n+1), A: tree, B: &Tree{Pane: w.ID}}
			leaves = append(leaves, w.ID)
		}
	}
	return tree
}

func (a *App) followZoom(r Route, st *stageState, rows []dc.WindowRow) {
	zoomed := ""
	if i := slices.IndexFunc(rows, func(w dc.WindowRow) bool { return w.Zoomed && !w.Minimized }); i >= 0 {
		zoomed = rows[i].ID
	}
	if zoomed == st.zoomed {
		return
	}
	st.zoomed = zoomed
	if zoomed == "" {
		st.enlarged = false
		return
	}
	if top := a.top(); a.typing == "" && top != nil && top.Kind == routeSession && top.Machine == r.Machine && top.Session == r.Session {
		top.Window, st.enlarged = zoomed, true
	}
}

func (a *App) workspaceLayout(r Route, workspace int) (*Tree, func() error, error) {
	var data struct {
		Tree   map[string]any
		Leaves map[string]string
	}
	params := map[string]any{"session": r.Session, "workspace": workspace}
	err := a.B.Call(r.Machine, "layout-tree", params, &data)
	root, _ := data.Tree["root"].(map[string]any)
	if root == nil || err != nil {
		return nil, nil, err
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
		params["tree"], params["leaves"] = data.Tree, data.Leaves
		return a.B.Call(r.Machine, "set-layout-tree", params, nil)
	}, nil
}

func (a *App) showSidebarButton(c *ui.Context, s *Style) {
	if a.sidebarHidden && s.IconButton(c.Key("show-sidebar"), "columns-2", "Show sidebar", 48, false).Clicked() {
		a.sidebarHidden = false
		c.Invalidate()
	}
}

func (a *App) workspaceTabs(c *ui.Context, s *Style, st *stageState) {
	strip := ui.ScrollHorizontal(c.Key("workspaces")).Scrollbars(false)
	fadeStrip(strip)
	strip.Height(48).Grow(1).Basis(0).Gap(8).Children(func() {
		for _, id := range st.tabs {
			key := "Workspace " + itoa(id)
			label := key
			if n := st.names[id]; n != "" {
				label = n
			}
			b := paneTab(c.Key(key), s, label, id == st.workspace).Shrink(0)
			b.Children(func() { s.Txt(c, label, fontNav, s.Text).SingleLine() })
			if b.Clicked() && id != st.workspace {
				st.enlarged = false
				a.focusStage(st.selected[id])
				st.at = time.Time{}
			}
		}
	})
}

func fadeStrip(strip ui.Element) {
	pos := ui.Local(strip, "position", func() ui.ScrollState { return ui.ScrollState{} })
	strip.TrackScroll(pos)
	if pos.X < pos.MaxX {
		opaque := ui.RGB(0, 0, 0)
		strip.MaskLinearGradient(ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{{At: 0, Color: opaque}, {At: 0.89, Color: opaque}, {At: 1, Color: ui.Color{}}}})
	}
}

func (a *App) stage(c *ui.Context, s *Style, r Route) {
	body := ui.Column(c.Key("stage-" + r.Machine + "\x00" + r.Session)).Grow(1).Basis(0).Padding(appui.StageGap)
	st := ui.Local(body, "stage", func() stageState { return stageState{titles: map[string]string{}, selected: map[int]string{}} })
	if a.tightTyping() {
		body.Padding(0)
	}
	a.stepEase(c, st)
	a.loadStage(r, st)
	a.easing = st.ease != nil
	tree := st.tree
	if mv := a.move; mv != nil && mv.to.Kind == routeSession && slices.Contains(tree.Leaves(), mv.to.Window) {
		a.commitMove()
		r = *a.top()
	}
	focus := r.Window
	waits := func(w string) bool {
		_, it := a.agentOf(r.Machine, r.Session, w)
		return it != nil && appui.Answerable(it)
	}
	if leaves := tree.Leaves(); !slices.Contains(leaves, focus) && len(leaves) > 0 {
		focus = leaves[0]
		if i := slices.IndexFunc(leaves, waits); i >= 0 {
			focus = leaves[i]
		}
	}
	if focus != "" && (r.Window == "" || r.Window == focus) {
		st.selected[st.workspace] = focus
	}
	var hidden []string
	b := body.Bounds()
	if tree != nil && b.W == 0 {
		c.Invalidate()
	}
	multi, tight := len(tree.Leaves()) > 1, a.tightTyping()
	if st.enlarged && multi {
		a.onBack("enlarged", func() { st.enlarged = false })
	}
	if (st.enlarged || tight) && multi {
		tree = &Tree{Pane: focus}
	} else if tree != nil && b.W > 0 {
		h := b.H - 48 - 3*appui.StageGap
		if a.barFor(r) && !a.tabletopOn() {
			h -= appui.KeyBarHeight
		}
		width := b.W - 2*appui.StageGap
		cols := max(1, int(width/minTileW))
		rows := max(1, int(h/minTileH))
		tree, hidden = fit(tree, focus, cols, rows, waits)
		if hidden == nil && !roomy(tree, float64(width), float64(h)) {
			tree = grid(tree.Leaves(), cols)
		}
	}
	a.stageKeys = a.stageKeys[:0]
	body.Children(func() {
		if st.err != "" {
			s.Txt(c, st.err, s.Type.Meta, s.Need).Wrap()
		}
		if st.empty {
			a.noPanes(c, s, r, func() { a.showSidebarButton(c, s) })
			return
		}
		if tree == nil {
			a.showSidebarButton(c, s)
			if st.err != "" {
				return
			}
			if st.loading {
				s.Txt(c, "Loading panes", s.Type.RowLine, s.Text2).Padding(12)
				return
			}
			a.emptyDetail(c, s)
			return
		}
		bar := func() {
			a.showSidebarButton(c, s)
			if len(st.tabs) > 1 {
				a.workspaceTabs(c, s, st)
			} else {
				ui.Column(c.Key("session-title")).Grow(1).Basis(0).PaddingLeft(6).Children(func() {
					s.paneTitle(c, r.Session, fontHeader).SingleLine().Ellipsis("...")
					s.Txt(c, meta(st.names[st.workspace], r.Machine), fontSubhead, s.Text2).SingleLine().Ellipsis("...")
				})
			}
			if multi {
				label := "Enlarge pane"
				if st.enlarged {
					label = "Show workspace"
				}
				if s.Pill(c.Key("enlarge"), label, btnSecondary, 48).Clicked() {
					st.enlarged = !st.enlarged
					a.focusTerm = Route{Machine: r.Machine, Session: r.Session, Window: focus}.key()
					c.Invalidate()
				}
			}
			a.sessionMenu(c, s, r, true)
		}
		if !tight {
			ui.Row(c.Key("workspace-bar")).Gap(8).AlignItems(ui.Center).Shrink(0).Margin(0, 0, appui.StageGap, 0).Children(bar)
		}
		if !tight && !st.enlarged && (tree != st.tree || st.save == nil && len(tree.Leaves()) > 1) {
			s.Txt(c, "Fitted view", s.Type.Meta, s.Text2).Padding(0, 6, 6, 6)
		}
		if len(hidden) > 0 {
			a.hiddenPanes(c, s, hidden, st, waits)
		}
		ui.Column(c).Grow(1).Basis(0).Children(func() {
			a.drawTree(c, s, r, tree, focus, st, nil)
		})
		pr := Route{Kind: routePane, Machine: r.Machine, Session: r.Session, Window: focus, Title: st.titles[focus]}
		a.stageFocus = &pr
		if p := a.panes[pr.key()]; p != nil && a.barFor(pr) && !a.tabletopOn() {
			var zoom func()
			if multi {
				zoom = func() { st.enlarged = !st.enlarged }
			}
			a.keyBar(c, s, p, pr, zoom)
		}
	})
}

const (
	minTileW   = 300
	minTileH   = 176
	narrowTile = 560
)

func fit(t *Tree, focus string, cols, rows int, waits func(string) bool) (*Tree, []string) {
	leaves := t.Leaves()
	n := cols * rows
	if len(leaves) <= n {
		return t, nil
	}
	i := max(0, slices.Index(leaves, focus))
	ring := append(append([]string{}, leaves[i:]...), leaves[:i]...)
	order := []string{ring[0]}
	for _, l := range ring[1:] {
		if waits(l) {
			order = append(order, l)
		}
	}
	for _, l := range ring[1:] {
		if !waits(l) {
			order = append(order, l)
		}
	}
	shown, rest := order[:n], order[n:]
	hidden := make([]string, 0, len(rest))
	for _, l := range leaves {
		if slices.Contains(rest, l) {
			hidden = append(hidden, l)
		}
	}
	return grid(shown, cols), hidden
}

func roomy(t *Tree, w, h float64) bool {
	if t == nil || t.A == nil || t.B == nil {
		return true
	}
	var tile func(t *Tree, w, h float64) bool
	tile = func(t *Tree, w, h float64) bool {
		if t.A == nil && t.B == nil {
			return w >= minTileW && h >= minTileH
		}
		r := t.Ratio
		if r <= 0.05 || r >= 0.95 {
			r = 0.5
		}
		if t.Row {
			w -= appui.StageGap
			return tile(t.A, w*r, h) && tile(t.B, w*(1-r), h)
		}
		h -= appui.StageGap
		return tile(t.A, w, h*r) && tile(t.B, w, h*(1-r))
	}
	return tile(t, w, h)
}

func grid(ids []string, cols int) *Tree {
	if len(ids) <= cols {
		return line(ids, true)
	}
	var rows []*Tree
	for len(ids) > 0 {
		k := min(cols, len(ids))
		rows = append(rows, line(ids[:k], true))
		ids = ids[k:]
	}
	return stack(rows)
}

func line(ids []string, row bool) *Tree {
	if len(ids) == 1 {
		return &Tree{Pane: ids[0]}
	}
	return &Tree{Row: row, Ratio: 1 / float64(len(ids)), A: &Tree{Pane: ids[0]}, B: line(ids[1:], row)}
}

func stack(ts []*Tree) *Tree {
	if len(ts) == 1 {
		return ts[0]
	}
	return &Tree{Ratio: 1 / float64(len(ts)), A: ts[0], B: stack(ts[1:])}
}

func (a *App) hiddenPanes(c *ui.Context, s *Style, ids []string, st *stageState, waits func(string) bool) {
	ui.Scroll(c.Key("hidden")).ScrollbarAxes(true, false).Scrollbars(false).Shrink(0).Margin(0, 0, appui.StageGap, 0).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			for _, id := range ids {
				name := st.titles[id]
				if name == "" {
					name = id
				}
				chip := paneTab(c.Key(id), s, name, false)
				chip.Children(func() {
					if waits(id) {
						ui.Box(c).Size(8, 8).Radius(4).Background(s.Need)
					}
					s.paneTitle(c, name, fontNav)
				})
				s.press(chip)
				if chip.Clicked() {
					a.focusStage(id)
				}
			}
		})
	})
}

func chain(ws []dc.WindowRow) *Tree {
	if len(ws) == 0 {
		return nil
	}
	if len(ws) == 1 {
		return &Tree{Pane: ws[0].ID}
	}
	return &Tree{Row: true, Ratio: 1 / float64(len(ws)), A: &Tree{Pane: ws[0].ID}, B: chain(ws[1:])}
}

func (a *App) drawTree(c *ui.Context, s *Style, r Route, t *Tree, focus string, st *stageState, root *Tree) {
	if root == nil {
		root = t
	}
	if t.A == nil && t.B == nil {
		a.stagePane(c, s, r, t.Pane, focus, st)
		return
	}
	ratio := float32(t.Ratio)
	if ratio <= 0.05 || ratio >= 0.95 {
		ratio = 0.5
	}
	ratio, space := a.eased(st, t, ratio, appui.StageGap)
	key := strings.Join(t.Leaves(), ",")
	var box ui.Element
	if t.Row {
		box = ui.Row(c.Key("row-" + key)).Grow(1).Basis(0).AlignItems(ui.Stretch)
	} else {
		box = ui.Column(c.Key("col-" + key)).Grow(1).Basis(0)
	}
	box.Children(func() {
		ui.Column(c.Key("a")).Grow(ratio).Basis(0).Children(func() { a.drawTree(c, s, r, t.A, focus, st, root) })
		gap := ui.Box(c.Key("gap"))
		if t.Row {
			gap.Width(space).Cursor(ui.CursorResizeColumn)
		} else {
			gap.Height(space).Cursor(ui.CursorResizeRow)
		}
		if a.lay.Resize && st.ease == nil && st.save != nil && root == st.tree && !st.saving && !st.loading {
			handle := ui.Box(c.Key("divider")).Absolute().ZIndex(1).Center()
			w, h := box.Bounds().W-appui.StageGap, box.Bounds().H-appui.StageGap
			if t.Row {
				handle.Width(44).Top(0).Bottom(0).Left(w*ratio - 18).Cursor(ui.CursorResizeColumn)
			} else {
				handle.Height(44).Left(0).Right(0).Top(h*ratio - 18).Cursor(ui.CursorResizeRow)
			}
			handle.Children(func() {
				grip := ui.Box(c).Radius(2).Background(s.Text3)
				if t.Row {
					grip.Size(4, 36)
				} else {
					grip.Size(36, 4)
				}
			})
			if handle.PressCanceled() {
				st.dragging = false
				st.at = time.Time{}
			}
			if dx, dy, ok := handle.Dragged(); ok && w > 0 && h > 0 {
				delta := dy / h
				if t.Row {
					delta = dx / w
				}
				if delta != 0 {
					next := *t
					next.Ratio = float64(min(max(ratio+delta, 0.06), 0.94))
					if roomy(&next, float64(w+appui.StageGap), float64(h+appui.StageGap)) {
						st.dragging = true
						t.Ratio = next.Ratio
					}
					c.Invalidate()
				}
			}
			if _, _, ended := handle.DragEnded(); ended && st.dragging {
				st.dragging, st.saving = false, true
				save := st.save
				go func() {
					err := save()
					a.pending <- func() {
						st.saving = false
						if err != nil {
							st.at = time.Time{}
							a.Toast("The layout did not change. Try again.")
						}
					}
					a.redraw()
				}()
			}
		}
		ui.Column(c.Key("b")).Grow(1 - ratio).Basis(0).Children(func() { a.drawTree(c, s, r, t.B, focus, st, root) })
	})
}

func (a *App) stagePane(c *ui.Context, s *Style, r Route, window, focus string, st *stageState) {
	pr := Route{Kind: routePane, Machine: r.Machine, Session: r.Session, Window: window, Title: st.titles[window]}
	a.stageKeys = append(a.stageKeys, pr.key())
	p := a.pane(pr)
	ag, it := a.agentOf(r.Machine, r.Session, window)
	harness := ""
	name := pr.Title
	if ag != nil {
		harness = ag.Harness
		if ag.Name != "" {
			name = ag.Name
		}
	}
	if name == "" {
		name = window
	}
	pr.Title, pr.Harness = name, harness
	card := ui.Column(c.Key("p-" + window)).Grow(1).Basis(0).Radius(appui.PaneRadius).Background(s.Pane).Clip()
	if window == focus {
		card.Border(2, s.Accent)
	} else {
		card.Border(2, s.Line)
	}
	card.Children(func() {
		if a.tightTyping() {
			a.tightOffline(c, s, p)
		} else {
			ui.Row(c.Key("title")).Height(48).Padding(0, 8, 0, 12).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
				s.Tile(c, harness, 20, s.StateColor(stateOf(ag), it), s.Pane)
				ui.Column(c).Grow(1).Basis(0).Children(func() {
					s.paneTitle(c, name, appui.Font{Size: 14, Line: 18, Weight: 500}).SingleLine().Ellipsis("...")
					a.offlineLine(c, s, p)
				})
				a.splitButton(c, s, pr, 36)
				a.closeButton(c, s, pr, name, 44)
			})
		}
		a.typingRefused(c, s, pr, p)
		a.unsentKeys(c, s, p)
		if a.terminal(c.Key("t-"+window), s, pr, p, window == focus) && window != focus {
			a.focusStage(window)
		}
		if row := (Row{Machine: r.Machine, Agent: ag, Item: it, State: stateOf(ag)}); it != nil && appui.Answerable(it) && !(window == focus && (a.tabletopOn() || a.barAnswers(row))) {
			row.Since = it.Since
			w := card.Bounds().W
			if w == 0 {
				c.Invalidate()
			}
			a.floatingCard(c, s, row, w < narrowTile)
		}
	})
	if card.Clicked() && window != focus {
		a.focusStage(window)
	}
}

func (a *App) focusStage(window string) {
	a.pending <- func() {
		if top := a.top(); top != nil {
			top.Window = window
			a.focusTerm = top.key()
		}
	}
	a.redraw()
}

func stateOf(ag *dc.Agent) string {
	if ag == nil {
		return ""
	}
	return ag.State
}

func (a *App) paneSwitcher(c *ui.Context, s *Style, r Route) {
	ui.Row(c.Key("panes")).AlignItems(ui.Center).Shrink(0).Children(func() {
		a.paneTabs(c, s, r)
	})
}

const closeWidth = 80

func (a *App) paneTabs(c *ui.Context, s *Style, r Route) {
	strip := ui.ScrollHorizontal(c.Key("switch-" + r.Machine + "-" + r.Session)).Scrollbars(false).Shrink(0)
	st := ui.Local(strip, "panes", func() windowsState { return windowsState{} })
	a.loadWindows(r, st)
	i := slices.IndexFunc(st.ws, func(w dc.WindowRow) bool { return w.ID == r.Window })
	if i < 0 {
		return
	}
	var panes []dc.WindowRow
	for _, w := range st.ws {
		if w.Workspace == st.ws[i].Workspace {
			panes = append(panes, w)
		}
	}
	if len(panes) < 2 {
		return
	}
	fadeStrip(strip)
	strip.Height(50).Gap(8).PaddingX(14).Grow(1).Basis(0).Children(func() {
		for n, w := range panes {
			name := windowTitle(w)
			b := paneTab(c.Key(w.ID), s, name, r.Window == w.ID).Shrink(0)
			b.Children(func() {
				s.Txt(c, itoa(n+1), fontNav, s.Text2)
				s.paneTitle(c, name, fontNav).SingleLine().Ellipsis("...").MaxWidth(150)
			})
			if b.Clicked() && r.Window != w.ID {
				a.selectPane(r, w.ID, name)
			}
		}
	})
	if a.viewOnly(r.Machine) {
		return
	}
	name := windowTitle(st.ws[i])
	end := ui.ButtonBase(c.Key("close-pane")).Row().Size(closeWidth, 48).Gap(5).Shrink(0).Center().Label("Close " + name).KeepFocus().Children(func() {
		Icon(c, "x", 15, s.Text2)
		s.Txt(c, "Close", fontNav, s.Text2)
	})
	s.press(end)
	if end.Clicked() {
		a.closePane(r, name)
	}
}

func paneTab(c *ui.Context, s *Style, label string, active bool) ui.Element {
	b := ui.ButtonBase(c).Height(48).PaddingX(14).Radius(16).Background(s.Fill).Label(label).Row().AlignItems(ui.Center).Gap(8).AccessSelected(active)
	if active {
		b.Border(1.5, s.Accent).PaddingX(12.5).Background(s.Sel)
	}
	showOnce(b, active)
	s.press(b)
	return b
}

func showOnce(b ui.Element, active bool) {
	last := ui.Local(b, "selected", func() bool { return false })
	if active && !*last {
		b.ScrollIntoView()
	}
	*last = active
}
