package main

import (
	"cmp"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/mygo/ui"
	"github.com/Gaurav-Gosain/mygo/ui/chart"

	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

func sparkline(c *ui.Context, key string, s series, top float32, col ui.Color, w, h float32) ui.Element {
	box := ui.Box(c.Key(key)).Height(h).Shrink(0).Unselectable()
	if w > 0 {
		box.Width(w)
	}
	if !moves(s) {
		return box
	}
	if top <= 0 {
		top = slices.Max(s) * 4 / 3
	}
	top = max(top, 1e-6)
	n := len(s)
	xs := make([]float32, n)
	ys := make([]float32, n)
	for i, v := range s {
		xs[i] = float32(i) / float32(max(n-1, 1))
		ys[i] = min(v/top, 1)*0.9 + 0.05
	}
	box.Radius(rChip).Background(col.Alpha(0.06))
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		p.FillPath(chart.Area(r, xs, nil, ys, chart.CurveMonotone), col.Alpha(0.14))
		p.StrokePath(chart.Line(r, xs, ys, chart.CurveMonotone), 1.5, col)
	})
	return box
}

func trendline(c *ui.Context, pal *palette, key string, s series, top float32, w, h float32) ui.Element {
	box := ui.Box(c.Key(key)).Size(w, h).Shrink(0).Unselectable()
	if top <= 0 && len(s) > 0 {
		top = slices.Max(s) * 4 / 3
	}
	top = max(top, 1e-6)
	n := len(s)
	xs := make([]float32, n)
	ys := make([]float32, n)
	for i, v := range s {
		xs[i] = float32(i) / float32(max(n-1, 1))
		ys[i] = min(v/top, 1)*0.85 + 0.08
	}
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		p.Line(r.X, r.Y+r.H-0.5, r.X+r.W, r.Y+r.H-0.5, 1, pal.textFaint.Alpha(0.5))
		switch {
		case n == 1:
			p.Line(r.X, chart.Y(r, ys[0]), r.X+r.W, chart.Y(r, ys[0]), 1.25, pal.textMuted)
		case n > 1:
			p.FillPath(chart.Area(r, xs, nil, ys, chart.CurveMonotone), pal.textMuted.Alpha(0.12))
			p.StrokePath(chart.Line(r, xs, ys, chart.CurveMonotone), 1.25, pal.textMuted)
		}
	})
	return box
}

func moves(s series) bool {
	if len(s) < 3 {
		return false
	}
	lo, hi := slices.Min(s), slices.Max(s)
	return hi-lo > max(hi*0.02, 1e-3)
}

func meter(c *ui.Context, pal *palette, frac float64, col ui.Color, w float32) {
	frac = min(max(frac, 0), 1)
	ui.Box(c).Size(w, 5).Shrink(0).Radius(rChip).Background(pal.divider).Children(func() {
		ui.Box(c).Width(w * float32(frac)).Height(5).Radius(rChip).Background(col)
	})
}

func usageFigure(c *ui.Context, pal *palette, key, label string, s series, top float32, figure string) {
	ui.Row(c.Key(key)).Gap(7).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, label).FontSize(fsSmall).TextColor(pal.textFaint).SingleLine()
		if moves(s) {
			trendline(c, pal, "spark", s, top, 32, 14)
		}
		ui.Text(c, figure).FontSize(fsSmall).FontWeight(wSemibold).TextColor(pal.text).FontFeatures("tnum").SingleLine()
	})
}

func (a *App) agentUsage(c *ui.Context, pal *palette, ag client.Agent) {
	var pu *paneUsage
	if u := a.usage; u != nil && ag.Host == "" {
		pu = u.panes[usageKey(ag.Session, ag.Window)]
	}
	ctx, hasCtx := metaPercent(ag.Meta["context"])
	cost, _ := ag.Meta["cost"].(string)
	cost = agentCost(strings.TrimSpace(cost))
	if pu == nil && !hasCtx && cost == "" {
		return
	}
	ui.Row(c.Key("usage")).GapX(18).GapY(6).AlignItems(ui.Center).Margin(6, 0, 0, 0).Wrap().Children(func() {
		if pu != nil {
			usageFigure(c, pal, "cpu", locales.UsageCPU(), pu.cpu, 100, cpuText(pu.cpuNow))
			usageFigure(c, pal, "mem", locales.UsageMemory(), pu.mem, max(256, slices.Max(append(series{0}, pu.mem...))), bytesText(pu.rss))
		}
		if hasCtx {
			col := pal.textMuted
			if ctx >= 80 {
				col = pal.attention
			}
			ui.Row(c.Key("ctx")).Gap(7).AlignItems(ui.Center).Children(func() {
				ui.Text(c, locales.UsageContext()).FontSize(fsSmall).TextColor(pal.textFaint)
				meter(c, pal, ctx/100, col, 44)
				ui.Text(c, strconv.Itoa(int(ctx+0.5))+"%").FontSize(fsSmall).FontWeight(wSemibold).TextColor(pal.text).FontFeatures("tnum")
			})
		}
		if cost != "" {
			ui.Row(c.Key("cost")).Gap(7).AlignItems(ui.Center).Children(func() {
				ui.Text(c, locales.UsageCost()).FontSize(fsSmall).TextColor(pal.textFaint)
				ui.Text(c, cost).FontSize(fsSmall).FontWeight(wSemibold).TextColor(pal.text).FontFeatures("tnum")
			})
		}
	})
}

func metaPercent(v any) (float64, bool) {
	s, ok := v.(string)
	if !ok {
		return 0, false
	}
	f, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(s), "%"), 64)
	return f, err == nil
}

func (a *App) toggleUsage() {
	a.usageOpen = !a.usageOpen
	a.syncUsage()
}

func (a *App) usagePanel(c *ui.Context, pal *palette) {
	if !a.usageOpen {
		return
	}
	u := a.usage
	ui.Column(c.Key("usage-panel")).Shrink(0).Margin(0, 10, 6, 10).Padding(10, 12, 12, 12).Gap(8).Radius(rCard).
		Background(ckGround(pal)).Border(1, pal.divider).Label(locales.UsageTitle()).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Text(c, locales.UsageTitle()).FontSize(fsSmall).FontWeight(wSemibold).TextColor(pal.textMuted)
			ui.Spacer(c)
			cl := ui.ButtonBase(c.Key("close")).Size(20, 20).Radius(rChip).Center().Label(locales.UsageHide()).Tooltip(locales.UsageHide())
			if cl.Hovered() {
				cl.Background(pal.rowHover)
			}
			cl.Children(func() { ui.Icon(c, closeIcon).Size(12, 12).TextColor(pal.textMuted) })
			if cl.Clicked() {
				c.Invalidate()
				a.toggleUsage()
			}
		})
		switch {
		case u == nil:
			ui.Text(c, locales.UsageReading()).FontSize(fsSmall).TextColor(pal.textFaint)
			return
		case !u.supported:
			ui.Text(c, locales.UsageNotSupported()).FontSize(fsSmall).TextColor(pal.textFaint).LineHeight(1.4)
		}
		ui.Text(c, locales.UsageMachine()).FontSize(fsSmall).TextColor(pal.textFaint)
		if u.loadOK && u.cores > 0 {
			usageRow(c, pal, "load", locales.UsageLoad(), u.load, 100, pal.accent, strconv.FormatFloat(u.load1, 'f', 1, 64), locales.UsageOfCores(u.cores))
		}
		memory := "N/A"
		if u.memPct > 0 {
			memory = strconv.Itoa(int(u.memPct+0.5)) + "%"
		}
		usageRow(c, pal, "mem", locales.UsageMemory(), u.mem, 100, pal.attention, memory, "")
		if len(u.hosts) > 0 {
			ui.Text(c, locales.UsageHosts()).FontSize(fsSmall).TextColor(pal.textFaint).Margin(4, 0, 0, 0)
			for _, h := range u.hosts {
				ui.Row(c.Key("host-" + h.name)).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, h.name).FontSize(fsBody).TextColor(pal.text).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
					if !h.connected || !h.ok {
						ui.Text(c, locales.UsageOffline()).FontSize(fsSmall).TextColor(pal.textFaint)
						return
					}
					pct := 100 * h.load1 / float64(h.cores)
					meter(c, pal, pct/100, pal.accent, 48)
					ui.Text(c, strconv.Itoa(int(pct+0.5))+"%").FontSize(fsSmall).TextColor(pal.text).FontFeatures("tnum").Width(34).TextAlign(ui.End)
				})
			}
		}
		s := a.workSession()
		if s == nil || !u.supported {
			return
		}
		rows := u.sessionRows(s, a.sessionName)
		ui.Text(c, locales.UsagePanes()).FontSize(fsSmall).TextColor(pal.textFaint).Margin(4, 0, 0, 0)
		if len(rows) == 0 {
			ui.Text(c, locales.UsageNoPanes()).FontSize(fsSmall).TextColor(pal.textFaint)
		}
		for i, r := range rows {
			if i >= 6 {
				break
			}
			name := r.p.Process
			if name == "" {
				name = cmp.Or(r.p.Shell, "shell")
				if r.p.Dir != "" {
					name += " · " + filepath.Base(r.p.Dir)
				}
			}
			ui.Column(c.Key("pane-" + r.p.ID)).Gap(3).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, name).FontSize(fsBody).TextColor(pal.text).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
					ui.Text(c, bytesText(r.pu.rss)).FontSize(fsSmall).TextColor(pal.textMuted).FontFeatures("tnum").SingleLine()
				})
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					sparkline(c, "cpu", r.pu.cpu, 100, pal.accent, 0, 16).Grow(1).MinWidth(40)
					ui.Text(c, cpuText(r.pu.cpuNow)).FontSize(fsSmall).FontWeight(wSemibold).TextColor(pal.text).FontFeatures("tnum").Width(44).TextAlign(ui.End)
				})
			})
		}
	})
}

func usageRow(c *ui.Context, pal *palette, key, label string, s series, top float32, col ui.Color, figure, note string) {
	ui.Row(c.Key(key)).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).FontSize(fsBody).TextColor(pal.text).Width(58).SingleLine()
		sparkline(c, "spark", s, top, col, 0, 18).Grow(1).MinWidth(40)
		ui.Column(c).AlignItems(ui.End).Children(func() {
			ui.Text(c, figure).FontSize(fsSmall).FontWeight(wSemibold).TextColor(pal.text).FontFeatures("tnum")
			if note != "" {
				ui.Text(c, note).FontSize(fsCaption).TextColor(pal.textFaint)
			}
		})
	})
}

type paneUsageRow struct {
	p  proto.Pane
	pu *paneUsage
}

func (u *usageView) sessionRows(s *proto.Session, sessionName func(string) string) []paneUsageRow {
	var rows []paneUsageRow
	name := sessionName(s.ID)
	for _, p := range s.Panes {
		if pu := u.panes[usageKey(name, p.ID)]; pu != nil {
			rows = append(rows, paneUsageRow{p, pu})
		}
	}
	slices.SortStableFunc(rows, func(x, y paneUsageRow) int { return cmp.Compare(y.pu.cpuNow, x.pu.cpuNow) })
	return rows
}
