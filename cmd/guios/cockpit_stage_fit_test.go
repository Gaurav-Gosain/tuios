package main

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/review"
)

func TestStageLongHeading(t *testing.T) {
	a := paletteTestApp()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().AlignItems(ui.Stretch).Children(func() {
			a.hunkBar(c, paletteFor(c), client.Agent{}, &ckDiff{files: []ckFile{{Hunks: []review.Hunk{{Header: strings.Repeat("heading ", 40)}}}}}, 0, 0)
		})
	}, 310, 120)
	tt.Frame()
	if r, ok := tt.Find(locales.CockpitStage()); !ok || r.W == 0 || r.X+r.W > 310 {
		t.Fatalf("Stage %v", r)
	}
}
