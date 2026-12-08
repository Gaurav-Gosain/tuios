package main

import (
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

type navigator struct {
	open   bool
	scope  string
	layout string
	query  string
	index  int
	list   ui.ListState
	reveal bool
}

type navRow struct {
	head   bool
	sid    string
	pane   *proto.Pane
	ws     int
	min    bool
	title  string
	detail string
}

const (
	navW, navH      = 980, 620
	navCardW        = 300
	navCardH        = 190
	navCardsMax     = 24
	navPreviewFont  = 11
	navCardFont     = 8
	navShotAge      = 2 * time.Second
	navPreviewMinW  = 360
	navListFraction = 0.42
)

func (a *App) openNavigator(sid string) {
	layout := config.NavigatorLayoutTree
	if a.tk.reg != nil && a.tk.reg.GetConfig() != nil {
		layout = a.tk.reg.GetConfig().Panes.NavigatorLayoutInUse()
	}
	if a.nav.layout != "" {
		layout = a.nav.layout
	}
	a.nav = navigator{open: true, scope: sid, layout: layout, reveal: true}
	a.dropShots()
	if s := a.session(a.selected); s != nil {
		focus := a.focusOf(s)
		for i, r := range a.navRows() {
			if !r.head && r.pane.ID == focus {
				a.nav.index = i
				break
			}
		}
	}
}

func (a *App) navSessions() []*proto.Session {
	var out []*proto.Session
	for _, g := range a.groups() {
		for _, s := range g.sessions {
			if a.nav.scope == "" || s.ID == a.nav.scope {
				out = append(out, s)
			}
		}
	}
	return out
}

func (a *App) navRows() []navRow {
	q := strings.ToLower(strings.TrimSpace(a.nav.query))
	heads := a.nav.layout == config.NavigatorLayoutTree && q == ""
	var rows []navRow
	for _, s := range a.navSessions() {
		name, label := a.railName(s), a.railLabel(s)
		h := a.hostOf(s.ID)
		multiWS := len(s.Workspaces) > 1 || len(s.Others) > 0
		var panes []navRow
		add := func(p *proto.Pane, ws int, minimized bool) {
			if p.Surface != "" {
				return
			}
			var detail []string
			if !heads && a.nav.scope == "" {
				detail = append(detail, label)
			}
			if multiWS {
				detail = append(detail, locales.PaletteWorkspace(itoa(ws)))
			}
			if minimized {
				detail = append(detail, locales.NavMinimized())
			}
			if dir := h.shortDir(p.WorkDir()); dir != "" && dir != p.PaneName() && dir != name {
				detail = append(detail, dir)
			}
			r := navRow{sid: s.ID, pane: p, ws: ws, min: minimized, title: p.PaneName(), detail: strings.Join(detail, " · ")}
			if q != "" && !strings.Contains(strings.ToLower(r.title+" "+r.detail+" "+name+" "+p.Process+" "+p.Agent), q) {
				return
			}
			panes = append(panes, r)
		}
		for i := range s.Panes {
			add(&s.Panes[i], s.Workspace, false)
		}
		for i := range s.Others {
			add(&s.Others[i], s.Others[i].Workspace, false)
		}
		for i := range s.Minimized {
			add(&s.Minimized[i], s.Workspace, true)
		}
		slices.SortStableFunc(panes, func(x, y navRow) int { return x.ws - y.ws })
		if len(panes) == 0 {
			continue
		}
		if heads {
			rows = append(rows, navRow{head: true, sid: s.ID, title: label, detail: locales.NavPaneCount(len(panes))})
		}
		rows = append(rows, panes...)
	}
	return rows
}

func (a *App) navStep(rows []navRow, d int) {
	if len(rows) == 0 {
		return
	}
	i := a.nav.index
	for range len(rows) {
		i = (i + d + len(rows)) % len(rows)
		if !rows[i].head {
			break
		}
	}
	a.nav.index, a.nav.reveal = i, true
}

func (a *App) navCycleLayout() {
	ls := config.NavigatorLayouts
	i := slices.Index(ls, a.nav.layout)
	a.nav.layout = ls[(i+1)%len(ls)]
	a.nav.reveal = true
}

func (a *App) navGo(r navRow) {
	a.nav.open = false
	if r.min {
		a.restorePane(r.sid, r.pane.ID)
	}
	a.jumpToPane(r.sid, r.pane.ID)
	a.focusTerminal()
}

func (a *App) navigatorView(c *ui.Context, pal *palette) {
	if !a.nav.open {
		return
	}
	rows := a.navRows()
	a.nav.index = min(max(a.nav.index, 0), max(len(rows)-1, 0))
	if len(rows) > 0 && rows[a.nav.index].head {
		a.navStep(rows, 1)
	}
	cards := a.nav.layout == config.NavigatorLayoutCards
	ww, wh := c.Size()
	width, height := min(float32(navW), ww-2*sp4), min(float32(navH), wh*0.82)
	perRow := max(int((width-2*sp4)/(navCardW+sp3)), 1)
	var chosen *navRow
	label := locales.NavLabel()
	if a.nav.scope != "" {
		label = locales.NavSessionLabel()
	}
	ui.DialogBase(c.Key("navigator"), &a.nav.open, func(backdrop, panel ui.Element) {
		dialogMotion(backdrop, panel, pal.overlay)
		backdrop.Justify(ui.Start).Padding(max(wh*0.08, 32), 0, 0, 0)
		floating(panel.Width(width).Height(height).Radius(rSheet).Background(pal.popover), pal).Clip().Label(label)
		ui.Row(c).Height(44).Shrink(0).Padding(0, sp4).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, searchIcon).Size(16, 16).TextColor(pal.textMuted).Shrink(0)
			in := ui.TextInputBase(c.Key("q"), &a.nav.query).Grow(1).MinWidth(0).FontSize(fsProse).Placeholder(label).AutoFocus()
			if in.Changed() {
				a.nav.index, a.nav.reveal = 0, true
			}
			step := 1
			if cards {
				step = perRow
			}
			switch {
			case c.Shortcut(0, ui.KeyDown) || c.Shortcut(ui.Ctrl, ui.KeyN):
				a.navStep(rows, step)
			case c.Shortcut(0, ui.KeyUp) || c.Shortcut(ui.Ctrl, ui.KeyP):
				a.navStep(rows, -step)
			case cards && c.Shortcut(0, ui.KeyRight):
				a.navStep(rows, 1)
			case cards && c.Shortcut(0, ui.KeyLeft):
				a.navStep(rows, -1)
			case c.Shortcut(0, ui.KeyTab):
				a.navCycleLayout()
			}
			if (in.Submitted() || c.Shortcut(0, ui.KeyEnter)) && len(rows) > 0 && !rows[a.nav.index].head {
				r := rows[a.nav.index]
				chosen = &r
			}
			for _, l := range config.NavigatorLayouts {
				on := a.nav.layout == l
				b := ui.ButtonBase(c.Key("layout-"+l)).Height(hChip).Padding(0, 8).Radius(rRow).Label(navLayoutName(l)).
					Tooltip(locales.NavLayoutTip())
				bg := ui.Color{}
				if on {
					bg = pal.accent.Alpha(0.15)
				} else if b.Hovered() {
					bg = pal.rowHover
				}
				fg := pal.textMuted
				if on {
					fg = pal.accentText
				}
				b.Background(bg).Children(func() {
					oneLine(c, navLayoutName(l), fsSmall, wMedium).TextColor(fg)
				})
				if b.Clicked() {
					l := l
					a.defer_(func() { a.nav.layout, a.nav.reveal = l, true })
				}
			}
		})
		ui.Box(c).Height(1).Shrink(0).Background(pal.divider)
		if len(rows) == 0 {
			ui.Text(c, locales.NavNoPanes()).FontSize(fsBody).TextColor(pal.textFaint).Padding(18, 18)
			return
		}
		if cards {
			if r := a.navCards(c, pal, rows, perRow); r != nil {
				chosen = r
			}
			return
		}
		ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			listW := max(width*navListFraction, width-navPreviewMinW*1.8)
			ls := &a.nav.list
			if a.nav.reveal {
				ls.ScrollIntoView(a.nav.index)
				a.nav.reveal = false
			}
			ui.Column(c).Width(listW).Shrink(0).MinHeight(0).Children(func() {
				ui.List(c.Key("rows"), ls, len(rows), func(i int) {
					if r := a.navListRow(c, pal, rows, i); r != nil {
						chosen = r
					}
				}).Grow(1).MinHeight(0).Padding(6)
			})
			ui.Box(c).Width(1).Shrink(0).Background(pal.divider)
			sel := rows[a.nav.index]
			ui.Column(c.Key("preview")).Grow(1).MinWidth(0).Padding(sp3).Gap(sp2).Children(func() {
				ui.Row(c).Gap(sp2).AlignItems(ui.Center).Shrink(0).Children(func() {
					a.paneIcon(c, pal, sel.pane, 14)
					oneLine(c, sel.title, fsBody, wSemibold).TextColor(pal.text)
					oneLine(c, sel.detail, fsSmall, 0).TextColor(pal.textFaint).Shrink(2).MinWidth(0)
				})
				sh := a.shot(sel.sid, sel.pane.ID, navShotAge)
				c.After(navShotAge)
				ui.Column(c.Key("shot-" + sel.pane.ID)).Grow(1).MinHeight(0).Radius(rPane).Clip().Children(func() {
					a.shotView(c, pal, sh, navPreviewFont)
				})
			})
		})
	})
	if chosen != nil {
		r := *chosen
		a.defer_(func() { a.navGo(r) })
		return
	}
	if !a.nav.open {
		a.focusTerminal()
	}
}

func (a *App) navListRow(c *ui.Context, pal *palette, rows []navRow, i int) *navRow {
	r := rows[i]
	if r.head {
		ui.Row(c.Key(i)).Height(hRow).Padding(8, 10, 2, 10).Gap(sp2).AlignItems(ui.Center).Children(func() {
			oneLine(c, r.title, fsSmall, wSemibold).TextColor(pal.textMuted)
			oneLine(c, r.detail, fsSmall, 0).TextColor(pal.textFaint)
		})
		return nil
	}
	pad := float32(10)
	if a.nav.layout == config.NavigatorLayoutTree && a.nav.query == "" {
		pad = 22
	}
	row := ui.Row(c.Key(i)).Height(hRow+2).Padding(0, 10, 0, pad).Gap(10).AlignItems(ui.Center).Radius(rRow).Label(r.title)
	switch {
	case i == a.nav.index:
		row.Background(pal.accent.Alpha(0.15))
	case row.Hovered():
		row.Background(pal.rowHover)
	}
	var chosen *navRow
	if row.Clicked() {
		if c.Modifiers() == 0 && i == a.nav.index || row.DoubleClicked() {
			chosen = &r
		}
		a.nav.index = i
	}
	row.Children(func() {
		a.paneIcon(c, pal, r.pane, 14)
		oneLine(c, r.title, fsBody, 0).TextColor(pal.text).Shrink(1).MinWidth(48)
		oneLine(c, r.detail, fsSmall, 0).TextColor(pal.textFaint).Shrink(3).MinWidth(0)
		ui.Spacer(c)
		if r.pane.Status == proto.Waiting || r.pane.Status == proto.Working || r.pane.Status == proto.Failed {
			statusIcon(c, pal, r.pane.Status, false, 12)
		}
	})
	return chosen
}

func (a *App) navCards(c *ui.Context, pal *palette, rows []navRow, perRow int) *navRow {
	var chosen *navRow
	var panes []int
	for i := range rows {
		if !rows[i].head {
			panes = append(panes, i)
		}
	}
	shown := panes[:min(len(panes), navCardsMax)]
	ui.Scroll(c.Key("cards")).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).Padding(sp3).Gap(sp3).Children(func() {
			for at := 0; at < len(shown); at += perRow {
				ui.Row(c.Key(at)).Gap(sp3).Children(func() {
					for _, i := range shown[at:min(at+perRow, len(shown))] {
						r := rows[i]
						card := ui.Column(c.Key(r.pane.ID)).Width(navCardW).Height(navCardH).Radius(rPane).Clip().
							Background(pal.card).Border(1, pal.kbdBorder).Label(r.title)
						if i == a.nav.index {
							card.Border(2, pal.accent)
						} else if card.Hovered() {
							card.Border(1, pal.focusLine)
						}
						if card.Clicked() {
							chosen = &r
						}
						card.Children(func() {
							ui.Row(c).Height(28).Shrink(0).Padding(0, 10).Gap(sp2).AlignItems(ui.Center).Children(func() {
								statusIcon(c, pal, r.pane.Status, false, 11)
								oneLine(c, r.title, fsSmall, wSemibold).TextColor(pal.text).Shrink(1).MinWidth(0)
							})
							a.shotView(c, pal, a.shot(r.sid, r.pane.ID, navShotAge), navCardFont)
							oneLine(c, r.detail, fsCaption, 0).TextColor(pal.textFaint).Padding(4, 10).Shrink(0)
						})
					}
				})
			}
			if len(panes) > len(shown) {
				ui.Text(c, locales.NavMoreCards(len(panes)-len(shown))).FontSize(fsSmall).TextColor(pal.textFaint)
			}
		})
	})
	c.After(navShotAge)
	return chosen
}

func navLayoutName(l string) string {
	switch l {
	case config.NavigatorLayoutFlat:
		return locales.NavLayoutFlat()
	case config.NavigatorLayoutCards:
		return locales.NavLayoutCards()
	}
	return locales.NavLayoutTree()
}
