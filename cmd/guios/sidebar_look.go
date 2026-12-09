package main

import (
	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

const railDotSize = 7

func railDot(c *ui.Context, pal *palette, st proto.Status) {
	switch st {
	case proto.Waiting:
		needDot(c, pal, railDotSize).Label(locales.StatusNeedsYou())
	case proto.Failed:
		ui.Box(c).Size(railDotSize, railDotSize).Radius(railDotSize / 2).Background(pal.danger).Shrink(0).Label(locales.StatusFailed())
	}
}

func dotted(st proto.Status) bool { return st == proto.Waiting || st == proto.Failed }

func agentIcon(c *ui.Context, pal *palette, harness string) {
	ui.Row(c).Size(20, 20).Radius(rRow).Background(pal.chip).Justify(ui.Center).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Icon(c, harnessIcon(harness)).Size(12, 12).TextColor(pal.textMuted)
	})
}

func (a *App) agentPaneRow(c *ui.Context, pal *palette, s *proto.Session, ag client.Agent, need *ckNeed, focused bool) {
	it := a.ckItemOf(ag)
	if need != nil {
		it = need.Item
	}
	st, unread := a.ckShownStatus(ag, it)
	if need != nil && st != proto.Failed {
		st, unread = proto.Waiting, true
	}
	row := ui.Row(c.Key("pn-"+ag.Window)).Height(sbPaneH).Padding(0, 10, 0, sbPaneInset).Gap(9).AlignItems(ui.Center).Radius(rControl).
		Cursor(ui.CursorPointer).Label(ag.Name)
	switch {
	case focused:
		row.Background(pal.rowSelected)
	case row.Hovered():
		row.Background(pal.rowHover)
	}
	if row.DoubleClicked() {
		a.showInCockpit(ag.Key())
	} else if row.Clicked() {
		c.Invalidate()
		a.enterPane(s.ID, ag.Window)
	}
	pointerTooltip(c, row, "pn-tip-"+ag.Window, locales.SidebarAgentTip())
	row.Children(func() {
		ui.Row(c).Width(14).Shrink(0).Justify(ui.Center).Children(func() {
			if st == proto.Idle && !unread || dotted(st) {
				ui.Icon(c, lucideTerminal).Size(14, 14).TextColor(pal.textFaint)
			} else {
				ckMark(c, pal, st, unread, 12)
			}
		})
		name := oneLine(c, sbAgentName(a.ckAgentName(ag), ag.Harness), fsBody, wRegular).TextColor(pal.textMuted)
		if focused {
			name.TextColor(pal.text)
		}
		smallDot(c, pal, st, sbPaneDot)
		ui.Spacer(c)
	})
}

func (a *App) treeShown(s *proto.Session) bool {
	if s.ID != a.selected {
		return false
	}
	panes, _ := a.shellPanes(s)
	return len(panes)+len(a.sessionAgents(s, a.sbNeeds)) > 0
}

func (a *App) sessionLine2(s *proto.Session, g *proto.GitInfo) string {
	where := a.hostOf(s.ID).shortDir(s.WorkDir())
	if g != nil {
		where = gitShort(g)
	}
	if k := s.Checkout; k != nil && k.Locked {
		lock := locales.RailLocked()
		if k.LockStale {
			lock = locales.RailStaleLock()
		}
		where = lock + " · " + where
	}
	if h := a.hostOf(s.ID); h.remote() && h.name != "" {
		if where == "" {
			return h.name
		}
		return h.name + " · " + where
	}
	return where
}

func (a *App) sessionState(s *proto.Session) proto.Status {
	st := s.Status
	for i := range s.Panes {
		switch s.Panes[i].Status {
		case proto.Waiting:
			return proto.Waiting
		case proto.Failed:
			st = proto.Failed
		}
	}
	if a.sessionNeeds(s) > 0 {
		return proto.Waiting
	}
	return st
}

func needMark(c *ui.Context, pal *palette, size float32) ui.Element {
	box := ui.Box(c).Size(size, size).Shrink(0).Label(locales.StatusNeedsYou())
	rad := min(float32(railDotSize), size) / 2
	on := needPulses(c)
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		var dot ui.Path
		dot.Circle(r.X+r.W/2, r.Y+r.H/2, rad)
		p.FillPath(&dot, pal.attention.Alpha(needPulse(p, on)))
	})
	return box
}
