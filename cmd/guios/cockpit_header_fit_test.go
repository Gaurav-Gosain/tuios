package main

import (
	"fmt"
	"testing"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

// TestAgentsHeaderKeepsNewAgentAndClose is a regression test. At 800
// wide the agents header showed "New ag", cut at the edge, and no close
// button; at 560 both were gone. The header must drop its count labels and
// the New agent label first, so that New agent and close stay in the
// window at every width.
//
// How this could pass wrongly: the header could drop the New agent label
// at every width. At 1100 the label must still show.
func TestAgentsHeaderKeepsNewAgentAndClose(t *testing.T) {
	for _, w := range []int{1100, 800, 560} {
		t.Run(fmt.Sprint(w), func(t *testing.T) {
			a := &App{hosts: []*host{{conn: connConnecting}}}
			a.ck.rows = []ckRow{
				{kind: ckRowHead, group: ckReview, count: 1, agent: -1},
				{kind: ckRowHead, group: ckWorking, count: 1, agent: -1},
				{kind: ckRowHead, group: ckIdle, count: 1, agent: -1},
			}
			a.ck.view = viewAgents
			cw := float32(w)
			a.side.rowW = cw
			a.ck.stacked, a.ck.narrow = cw < ckStackBelow, cw < ckNarrowBelow
			bar := ui.TitleBar{Height: 52, Left: 78}
			a.chrome = chromeFor(0, 260, bar)
			tester := ui.NewTester(func(c *ui.Context) {
				ui.Column(c).Grow(1).AlignItems(ui.Stretch).Children(func() {
					a.cockpitHeader(c, paletteFor(c), bar, 0)
				})
			}, w, 400)
			tester.SetTitleBar(bar)
			for range 8 {
				tester.Frame()
			}
			newAgent := locales.CockpitNewAgent()
			if _, ok := tester.Find(newAgent); !ok {
				newAgent = a.tip(locales.CockpitNewAgent(), "agents.new")
			}
			for _, label := range []string{newAgent, a.tip(locales.CockpitClose(), "agents.toggle")} {
				r, ok := tester.Find(label)
				if !ok {
					t.Errorf("ASSERTION: at %d wide the header has no %q", w, label)
					continue
				}
				t.Logf("%d: %q at %.0f..%.0f", w, label, r.X, r.X+r.W)
				if r.X+r.W > cw+0.5 {
					t.Errorf("ASSERTION: at %d wide %q ends at %.0f, past the window", w, label, r.X+r.W)
				}
			}
			if w == 1100 && !tester.HasText(locales.CockpitNewAgent()) {
				t.Errorf("at 1100 wide the header lost the New agent label: %q", tester.Texts())
			}
		})
	}
}
