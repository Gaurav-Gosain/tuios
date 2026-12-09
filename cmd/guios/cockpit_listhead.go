package main

import (
	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

const (
	ckRowR          = 10
	fsRowName       = 14
	ckHeadTitleMinW = 300
)

func (a *App) ckListHead(c *ui.Context, pal *palette) {
	ui.Row(c.Key("ck-list-head")).Height(52).Shrink(0).Padding(0, 12, 0, 18).Gap(10).AlignItems(ui.Center).Children(func() {
		if a.ck.view != viewAgents || a.ck.stacked || a.ck.fleetW >= ckHeadTitleMinW {
			ui.Text(c, locales.CockpitTitle()).FontSize(fsTitle).FontWeight(wMedium).TextColor(pal.text).SingleLine().Shrink(0)
		}
		ui.Spacer(c)
		ui.Row(c).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
			a.ckViewTab(c, pal, viewAgents, locales.CockpitTabList(), 0)
			a.ckViewTab(c, pal, viewBoard, locales.CockpitTabBoard(), 0)
			a.ckViewTab(c, pal, viewMail, locales.CockpitTabMail(), a.ck.mailNeeds())
		})
		b := ui.ButtonBase(c.Key("ck-new")).Size(28, 28).Radius(7).Center().Shrink(0).TextColor(pal.textMuted).
			Label(locales.CockpitNewAgent()).Tooltip(a.tip(locales.CockpitNewAgent(), "agents.new"))
		if b.Hovered() {
			b.Background(pal.rowHover).TextColor(pal.text)
		}
		b.Children(func() { ui.Icon(c, lucidePlus).Size(16, 16) })
		if b.Clicked() {
			a.newAgent()
		}
	})
}

func (a *App) ckViewTab(c *ui.Context, pal *palette, v int, label string, n int) {
	on := a.ck.view == v
	b := ui.ButtonBase(c.Key("ck-tab-"+label)).Height(28).Padding(0, 11).Gap(6).Radius(7).AlignItems(ui.Center).Shrink(0).Label(label)
	switch {
	case on:
		b.Background(pal.chip)
	case b.Hovered():
		b.Background(pal.rowHover)
	}
	b.Children(func() {
		col := pal.textFaint
		if on {
			col = pal.text
		}
		ui.Text(c, label).FontSize(fsBody).TextColor(col).SingleLine()
		if n > 0 {
			quietCount(c, n, pal)
		}
	})
	if b.Clicked() && !on {
		c.Invalidate()
		a.ckSetView(v)
	}
}
