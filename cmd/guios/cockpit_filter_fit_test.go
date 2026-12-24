package main

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

func TestAgentFiltersFitFleet(t *testing.T) {
	for _, width := range []int{ckFleetMinW, ckFleetW} {
		a := &App{}
		a.ck.groupN[ckWorking], a.ck.groupN[ckNeeds] = 123, 45
		tester := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Width(float32(width)).AlignItems(ui.Stretch).Children(func() {
				a.ckFilterBar(c, paletteFor(c), float32(width))
			})
		}, width, 200)
		for range 3 {
			tester.Frame()
		}
		for _, label := range []string{locales.CockpitFilterAll(), "168", locales.CockpitGroupNeeds(), "45", locales.CockpitGroupWorking(), "123"} {
			r, ok := tester.Find(label)
			if !ok || r.X < 0 || r.X+r.W > float32(width) || r.W <= 0 {
				t.Errorf("filter %q does not fit width %d: %+v", label, width, r)
			}
		}
	}
}
