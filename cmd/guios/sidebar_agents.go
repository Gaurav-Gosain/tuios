package main

import (
	"sort"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

const sbAgentsMax = 5

const sbAgentH = 38

const sbMoreH = 24

type sbAgent struct {
	i    int
	need *ckNeed
}

func (a *App) sessionAgents(s *proto.Session, needs []ckNeed) []sbAgent {
	ck := &a.ck
	if !ck.loaded || a.hostOf(s.ID).remote() {
		return nil
	}
	in := map[string]bool{}
	for _, p := range s.Panes {
		in[p.ID] = true
	}
	for _, p := range s.Others {
		in[p.ID] = true
	}
	byAgent := map[int]*ckNeed{}
	for k := range needs {
		if needs[k].Agent >= 0 {
			byAgent[needs[k].Agent] = &needs[k]
		}
	}
	var out []sbAgent
	for i, ag := range ck.agents {
		if ag.Host == "" && in[ag.Window] {
			out = append(out, sbAgent{i: i, need: byAgent[i]})
		}
	}
	pos := paneRank(s)
	sort.SliceStable(out, func(x, y int) bool {
		return pos[ck.agents[out[x].i].Window] < pos[ck.agents[out[y].i].Window]
	})
	return out
}

func (a *App) agentRow(c *ui.Context, pal *palette, ag client.Agent, need *ckNeed) {
	it := a.ckItemOf(ag)
	if need != nil {
		it = need.Item
	}
	if a.set.SidebarRows == "compact" {
		st, unread := a.ckShownStatus(ag, it)
		if need != nil && st != proto.Failed {
			st, unread = proto.Waiting, true
		}
		a.agentLine(c, pal, ag, st, unread)
		return
	}
	row := ui.Row(c.Key("ag-"+ag.Window)).Height(sbAgentH).Padding(0, 10, 0, rowInset+4).Gap(8).AlignItems(ui.Center).Radius(rRow).
		Cursor(ui.CursorPointer).Label(ag.Name)
	if row.Hovered() {
		row.Background(pal.rowHover)
	}
	if row.DoubleClicked() {
		a.goToAgent(ag)
	} else if row.Clicked() {
		c.Invalidate()
		a.showInCockpit(ag.Key())
	}
	verb, rest := ckLine2(ag, it)
	if ckSilent(ag) && it == nil {
		c.After(time.Second)
	}
	pointerTooltip(c, row, "ag-tip-"+ag.Window, locales.SidebarAgentTip())
	st, unread := a.ckShownStatus(ag, it)
	if need != nil && st != proto.Failed {
		st, unread = proto.Waiting, true
	}
	row.Children(func() {
		ui.Column(c).Width(12).Shrink(0).AlignSelf(ui.Start).Padding(4, 0, 0, 0).Children(func() {
			ckMark(c, pal, st, unread, 12)
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				if l := a.ckAttemptLetter(ag); l != "" {
					attemptChip(c, pal, l)
				}
				name := oneLine(c, sbAgentName(a.ckAgentName(ag), ag.Harness), fsSmall, wMedium).TextColor(pal.text)
				if need != nil {
					name.FontWeight(wSemibold)
				}
				ui.Spacer(c)
				if ag.StateAt > 0 && need != nil {
					ui.Text(c, ago(ag.StateAt/int64(time.Millisecond), c.Now())).FontSize(fsSmall).TextColor(pal.textFaint).FontFeatures("tnum").SingleLine().Shrink(0)
				}
			})
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				if ag.Harness != "" {
					if a.ck.agentHarnesses() > 1 {
						ui.Icon(c, harnessIcon(ag.Harness)).Size(12, 12).TextColor(pal.textMuted).Shrink(0).Tooltip(harnessName(ag.Harness))
					}
					if verb == "" && rest == "" {
						ui.Text(c, harnessName(ag.Harness)).FontSize(fsSmall).TextColor(pal.textMuted).SingleLine().Shrink(0)
					}
				}
				if verb != "" {
					col := pal.text
					if it != nil {
						col = pal.attnText
					}
					ui.Text(c, verb).FontSize(fsSmall).FontWeight(wMedium).TextColor(col).SingleLine().Shrink(0)
				}
				if rest != "" {
					col := pal.textMuted
					if ckStopped(ag, it) {
						col = pal.textFaint
					}
					ui.Text(c, flat(rest)).FontSize(fsSmall).TextColor(col).SingleLine().Ellipsis("…").MinWidth(0).Shrink(1)
				}
				a.agentFigures(c, pal, ag)
			})
		})
	})
}

func (a *App) agentLine(c *ui.Context, pal *palette, ag client.Agent, st proto.Status, unread bool) {
	row := ui.Row(c.Key("ag-"+ag.Window)).Height(sbLineH).Padding(0, 10, 0, sbLineInset).Gap(8).AlignItems(ui.Center).Radius(rRow).
		Cursor(ui.CursorPointer).Label(ag.Name)
	if row.Hovered() {
		row.Background(pal.rowHover)
	}
	if row.DoubleClicked() {
		a.goToAgent(ag)
	} else if row.Clicked() {
		c.Invalidate()
		a.showInCockpit(ag.Key())
	}
	pointerTooltip(c, row, "ag-tip-"+ag.Window, locales.SidebarAgentTip())
	row.Children(func() {
		agentTile(c, pal, ag.Harness, 16, ckTileDot(pal, st, unread))
		oneLine(c, sbAgentName(a.ckAgentName(ag), ag.Harness), fsBody, wMedium).TextColor(pal.text)
		ui.Spacer(c)
		switch st {
		case proto.Waiting:
			ui.Text(c, locales.StatusNeedsYou()).FontSize(fsSmall).FontWeight(wMedium).TextColor(pal.attnText).SingleLine().Shrink(0)
		case proto.Failed:
			ui.Text(c, locales.StatusFailed()).FontSize(fsSmall).FontWeight(wMedium).TextColor(pal.dangerText).SingleLine().Shrink(0)
		}
	})
}

func sbAgentName(name, harness string) string {
	if at := strings.IndexByte(name, '@'); at > 0 && strings.Contains(name[at:], ":") && !strings.Contains(name[:at], " ") {
		if harness != "" {
			return harnessName(harness)
		}
	}
	if name == "" {
		return locales.CockpitUnnamed()
	}
	return name
}

func (a *App) showInCockpit(key string) {
	ck := &a.ck
	if !ck.open {
		a.toggleCockpit()
	}
	ck.view = viewAgents
	if key != "" {
		ck.jumpTo = &ckJump{agent: key}
	}
	a.moveKeys("view")
}

func (a *App) sessionNeeds(s *proto.Session) int {
	n := 0
	for _, r := range a.sessionAgents(s, a.sbNeeds) {
		if r.need != nil {
			n++
		}
	}
	return n
}
