package main

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

func jsonUnmarshal(raw []byte, out any) error { return json.Unmarshal(raw, out) }

func (a *App) cockpitSide(c *ui.Context, pal *palette) {
	ag, ok := a.ckSelectedAgent()
	ui.Column(c.Key("side")).Width(ckSideW).Shrink(0).Gap(10).Padding(16, 16).Background(ckGround(pal)).Children(func() {
		if !ok {
			return
		}
		ui.Text(c, locales.CockpitDetails()).FontSize(fsSmall).FontWeight(wMedium).TextColor(pal.textMuted).SingleLine()
		row := func(k, v string) {
			if v == "" {
				return
			}
			ui.Row(c).Gap(8).Children(func() {
				oneLine(c, k, fsSmall, 0).TextColor(pal.textFaint).Width(88).Shrink(0)
				oneLine(c, v, fsSmall, 0).TextColor(pal.text)
			})
		}
		if m, ok := ag.Meta["model"].(string); ok {
			row(locales.CockpitDetailModel(), m)
		}
		if s := a.sessionOfPane(ag.Window); s != nil && ag.Host == "" {
			g := sessionGit(s)
			if p := s.PaneByID(ag.Window); p != nil && p.Git != nil {
				g = p.Git
			}
			if g != nil {
				row(locales.CockpitDetailBranch(), gitShort(g))
			}
		}
		folder := ag.Cwd
		if ag.Host == "" {
			folder = proto.ShortDir(folder)
		}
		row(locales.CockpitDetailFolder(), folder)
		if ag.StateAt > 0 {
			row(locales.CockpitDetailSince(), time.Unix(0, ag.StateAt).Format("15:04"))
		}
		if ckSourceShown(ag.Source) {
			row(locales.CockpitDetailSource(), ckSource(ag.Source))
		}
		if ag.Unread > 0 {
			row(locales.CockpitDetailMail(), fmt.Sprint(ag.Unread))
		}
		if ag.Queued > 0 {
			row(locales.CockpitDetailQueued(), fmt.Sprint(ag.Queued))
		}
		a.ckRecap(c, pal, ag)
		if len(ag.SubagentList) > 0 {
			ui.Text(c, locales.CockpitSubagents()).FontSize(fsSmall).FontWeight(wMedium).TextColor(pal.textMuted).SingleLine().Margin(8, 0, 0, 0)
			for i, s := range ag.SubagentList {
				mark := "├"
				if i == len(ag.SubagentList)-1 {
					mark = "└"
				}
				ui.Row(c).Gap(6).Children(func() {
					ui.Text(c, mark).FontSize(fsSmall).TextColor(pal.textFaint)
					ui.Text(c, s.Type).FontSize(fsSmall).FontWeight(wMedium).TextColor(pal.text).SingleLine().Shrink(0)
					oneLine(c, s.Description, fsSmall, 0).TextColor(pal.textMuted)
				})
			}
		}
	})
}
