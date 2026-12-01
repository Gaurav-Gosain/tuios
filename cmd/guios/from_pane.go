package main

import (
	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

func (a *App) fromPaneNotice(c *ui.Context, pal *palette) {
	if !a.fromPane {
		return
	}
	ui.Column(c.Key("from-pane")).Padding(8, 16, 8, 16).Shrink(0).Children(func() {
		ui.Text(c, locales.RailFromPane()).FontSize(fsSmall).TextColor(pal.attnText).MaxLines(4)
	})
}
