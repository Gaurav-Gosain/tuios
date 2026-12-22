package main

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

func TestBrowserControlsFitSplit(t *testing.T) {
	for _, width := range []int{136, 270, 650} {
		a := paletteTestApp()
		a.prefs.Side = sideChanges
		s := &proto.Session{ID: "session"}
		p := &proto.Pane{ID: "browser"}
		e := &webEntry{url: proto.BlankURL}
		a.motion.width = map[string]float32{p.ID: float32(width)}
		tester := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Fill().AlignItems(ui.Stretch).Children(func() {
				a.browserBar(c, paletteFor(c), ui.TitleBar{}, 0, s, p, e, true, false, true, true, true, true)
			})
		}, width, 200)
		for range 6 {
			tester.Frame()
		}
		for _, label := range []string{locales.BrowserAddress(), locales.BrowserReload(), a.tip(locales.ActionSplitRight(), "pane.split.right"), a.tip(locales.ActionSplitDown(), "pane.split.down"), a.tip(locales.ActionZoomPane(), "pane.zoom"), a.tip(locales.PaneClose(), "pane.close")} {
			r, ok := tester.Find(label)
			if !ok || r.X < 0 || r.X+r.W > float32(width) || r.W <= 0 {
				t.Errorf("width %d: %q bounds %+v, found %v", width, label, r, ok)
			}
		}
	}
}

func TestBrowserTitleSurvivesState(t *testing.T) {
	h := &host{}
	a := &App{hosts: []*host{h}, webs: map[string]*webEntry{"web": {url: "http://localhost/", title: "Orders"}}}
	a.mergeState(h, proto.State{Sessions: []proto.Session{{ID: "s", Panes: []proto.Pane{{ID: "web", URL: "http://localhost/"}}}}})
	if got := a.session("s").Panes[0].Title; got != "Orders" {
		t.Errorf("title %q", got)
	}
}
