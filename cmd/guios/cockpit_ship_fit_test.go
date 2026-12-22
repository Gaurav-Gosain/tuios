package main

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
)

func TestShipNarrow(t *testing.T) {
	a := paletteTestApp()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().AlignItems(ui.Stretch).Children(func() { a.shipBar(c, paletteFor(c), client.Agent{}, &ckDiff{base: "main"}) })
	}, 284, 120)
	tt.Frame()
	if r, ok := tt.Find(locales.CockpitShipPush()); !ok || r.W == 0 || r.X+r.W > 284 {
		t.Fatalf("Push %v", r)
	}
}
