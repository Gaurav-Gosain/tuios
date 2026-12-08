package phone

import (
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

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
					s.Txt(c, m.Status.Text, s.Type.Meta, s.Text3).Wrap()
					continue
				}
				for _, ss := range m.State.Sessions {
					a.sessionRow(c, s, m, ss)
				}
			}
		})
	})
}

func (a *App) sessionRow(c *ui.Context, s *Style, m Machine, ss dc.SessionRow) {
	agents, need := 0, false
	for _, ag := range m.State.Agents {
		if ag.Session == ss.Name && ag.Harness != "" {
			agents++
			need = need || ag.State == dc.AgentNeedsInput
		}
	}
	sel := false
	if r := a.top(); r != nil && r.Kind == routeSession && r.Machine == m.Name && r.Session == ss.Name {
		sel = true
	}
	el := ui.Row(c.Key("sess-"+m.Name+ss.Name)).Gap(12).Padding(12, 12).Radius(appui.PhoneSelRadius).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Size(appui.PhoneTile, appui.PhoneTile).Radius(appui.TileRadius(appui.PhoneTile)).Background(s.Fill2).Center().Children(func() {
			Icon(c, "layers", 16, s.Text2)
			if need {
				ui.Box(c).Absolute().Top(-3).Right(-3).Size(12, 12).Radius(6).Background(s.Need).Border(2, s.Ground)
			}
		})
		ui.Column(c).Grow(1).Basis(0).Children(func() {
			s.Txt(c, ss.Name, s.Type.RowName, s.Text).SingleLine().Ellipsis("...")
			line := shortPath(ss.Dir)
			if agents > 0 {
				if line != "" {
					line += " · "
				}
				line += plural(agents, "agent", "agents")
			}
			s.Txt(c, line, s.Type.RowLine, s.Text2)
		})
		Icon(c, "chevron-right", 18, s.Text3)
	})
	if sel {
		el.Background(s.Sel)
		if !s.Dark {
			el.Shadow(0, 4, 14, -4, ui.RGBA(20, 20, 30, 0.10))
		}
	}
	if el.Clicked() {
		a.Open(Route{Kind: routeSession, Machine: m.Name, Session: ss.Name, Title: ss.Name}, a.lay.Regions > 1)
	}
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return itoa(n) + " " + many
}

type windowsState struct {
	gen    int
	ws     []dc.WindowRow
	err    string
	at     time.Time
	loaded bool
}

func (a *App) sessionScreen(c *ui.Context, s *Style, r Route, alone bool) {
	if (!alone || a.tabletopOn()) && a.lay.Panes != 1 {
		a.stage(c, s, r)
		return
	}
	a.header(c, s, r.Session, r.Machine, alone, func() { a.sessionMenu(c, s, r) })
	body := ui.Scroll(c.Key("windows-" + r.key())).Grow(1).Basis(0)
	st := ui.Local(body, "windows", func() windowsState { return windowsState{} })
	a.loadWindows(r, st)
	body.Children(func() {
		ui.Column(c).Padding(0, appui.PhoneMargin, 24, appui.PhoneMargin).Children(func() {
			if st.err != "" {
				s.Txt(c, st.err, s.Type.Meta, s.Need).Wrap()
			}
			for _, w := range st.ws {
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
				el := ui.Row(c.Key("w-"+w.ID)).Gap(12).Padding(12, 0, 0, 0).Children(func() {
					s.Tile(c, row.Harness(), appui.PhoneTile, s.StateColor(row.State, it), s.Ground)
					ui.Column(c).Grow(1).Basis(0).Gap(2).Children(func() {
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
						ui.Box(c).Height(12)
						s.Hairline(c, 0)
					})
				})
				if el.Clicked() {
					a.openPane(r.Machine, r.Session, w.ID, row.Name(), row.Harness())
				}
			}
		})
	})
}

func (a *App) loadWindows(r Route, st *windowsState) {
	if st.loaded && st.gen == a.listGen && a.now().Sub(st.at) < 5*time.Second {
		return
	}
	st.loaded, st.at, st.gen = true, a.now(), a.listGen
	go func() {
		ws, err := a.B.Windows(r.Machine, r.Session)
		a.pending <- func() {
			st.ws, st.err = ws, ""
			for _, w := range ws {
				a.titles[Route{Machine: r.Machine, Session: r.Session, Window: w.ID}.key()] = windowTitle(w)
			}
			if err != nil {
				st.err = err.Error()
			}
		}
		a.redraw()
	}()
}

type stageState struct {
	tree   *Tree
	err    string
	at     time.Time
	loaded bool
	titles map[string]string
}

func (a *App) stage(c *ui.Context, s *Style, r Route) {
	body := ui.Column(c.Key("stage-" + r.Machine + r.Session)).Grow(1).Basis(0).Padding(appui.StageGap)
	st := ui.Local(body, "stage", func() stageState { return stageState{titles: map[string]string{}} })
	if !st.loaded || a.now().Sub(st.at) > 4*time.Second {
		st.loaded, st.at = true, a.now()
		go func() {
			t, err := a.B.Layout(r.Machine, r.Session)
			ws, _ := a.B.Windows(r.Machine, r.Session)
			a.pending <- func() {
				st.tree, st.err = t, ""
				if err != nil {
					st.err = err.Error()
				}
				for _, w := range ws {
					st.titles[w.ID] = windowTitle(w)
					a.titles[Route{Machine: r.Machine, Session: r.Session, Window: w.ID}.key()] = windowTitle(w)
				}
				if st.tree == nil && len(ws) > 0 {
					st.tree = chain(ws)
				}
			}
			a.redraw()
		}()
	}
	tree := st.tree
	focus := r.Window
	waits := func(w string) bool {
		_, it := a.agentOf(r.Machine, r.Session, w)
		return it != nil && appui.Answerable(it)
	}
	if leaves := tree.Leaves(); focus == "" && len(leaves) > 0 {
		focus = leaves[0]
		if i := slices.IndexFunc(leaves, waits); i >= 0 {
			focus = leaves[i]
		}
	}
	if a.lay.Panes == 2 && tree != nil {
		tree = neighbours(tree, focus)
	}
	var hidden []string
	b := body.Bounds()
	if tree != nil && b.W == 0 {
		c.Invalidate()
	}
	if tree != nil && b.W > 0 {
		h := b.H
		if a.keyBarShown() && !a.tabletopOn() {
			h -= appui.KeyBarHeight
		}
		cols := max(1, int(b.W/minTileW))
		rows := max(1, int(h/minTileH))
		tree, hidden = fit(tree, focus, cols, rows, waits)
		if hidden == nil && !roomy(tree, float64(b.W), float64(h)) {
			tree = grid(tree.Leaves(), cols)
		}
	}
	a.stageKeys = a.stageKeys[:0]
	body.Children(func() {
		if st.err != "" {
			s.Txt(c, st.err, s.Type.Meta, s.Need).Wrap()
		}
		if tree == nil {
			a.emptyDetail(c, s)
			return
		}
		if len(hidden) > 0 {
			a.hiddenPanes(c, s, hidden, st, waits)
		}
		ui.Column(c).Grow(1).Basis(0).Children(func() {
			a.drawTree(c, s, r, tree, focus, st, nil)
		})
		pr := Route{Kind: routePane, Machine: r.Machine, Session: r.Session, Window: focus, Title: st.titles[focus]}
		a.stageFocus = &pr
		if p := a.panes[pr.key()]; p != nil && a.keyBarShown() && !a.tabletopOn() {
			a.keyBar(c, s, p, pr)
		}
	})
}

const (
	minTileW   = 420
	minTileH   = 280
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
			return tile(t.A, w*r, h) && tile(t.B, w*(1-r), h)
		}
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
				chip := ui.ButtonBase(c.Key(id)).Height(36).PaddingX(14).Radius(18).Background(s.Fill).Label(name).Row().AlignItems(ui.Center).Gap(8)
				chip.Children(func() {
					if waits(id) {
						ui.Box(c).Size(8, 8).Radius(4).Background(s.Need)
					}
					s.Txt(c, name, fontNav, s.Text)
				})
				if chip.Clicked() {
					w := id
					a.pending <- func() {
						if top := a.top(); top != nil {
							top.Window = w
						}
					}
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

func neighbours(t *Tree, focus string) *Tree {
	leaves := t.Leaves()
	if len(leaves) < 2 {
		return t
	}
	i := 0
	for j, l := range leaves {
		if l == focus {
			i = j
		}
	}
	j := i + 1
	if j >= len(leaves) {
		j = i - 1
	}
	a, b := leaves[min(i, j)], leaves[max(i, j)]
	return &Tree{Row: true, Ratio: 0.5, A: &Tree{Pane: a}, B: &Tree{Pane: b}}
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
			gap.Width(appui.StageGap).Cursor(ui.CursorResizeColumn)
		} else {
			gap.Height(appui.StageGap).Cursor(ui.CursorResizeRow)
		}
		if a.lay.Resize {
			if dx, dy, ok := gap.Dragged(); ok {
				w, h := box.Bounds().W, box.Bounds().H
				if t.Row && w > 0 {
					t.Ratio = float64(min(max(ratio+dx/w, 0.15), 0.85))
				} else if h > 0 {
					t.Ratio = float64(min(max(ratio+dy/h, 0.15), 0.85))
				}
			}
			if _, _, ended := gap.DragEnded(); ended {
				tree := root
				go func() {
					if err := a.B.SetLayout(r.Machine, r.Session, tree); err != nil {
						a.Toast("The layout did not change: " + err.Error())
					}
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
		card.Border(1.5, s.Line2)
	} else {
		card.Border(1, s.Line)
	}
	card.Children(func() {
		ui.Row(c).Height(36).Padding(0, 12).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
			s.Tile(c, harness, 20, s.StateColor(stateOf(ag), it), s.Pane)
			s.Txt(c, name, appui.Font{Size: 14, Line: 18, Weight: 500}, s.Text).SingleLine().Ellipsis("...").Grow(1).Basis(0)
		})
		if a.terminal(c.Key("t-"+window), s, pr, p) && window != focus {
			a.focusStage(window)
		}
		if it != nil && appui.Answerable(it) && !(a.tabletopOn() && window == focus) {
			row := Row{Machine: r.Machine, Agent: ag, Item: it, Since: it.Since, State: stateOf(ag)}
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
