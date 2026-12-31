package slot

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/layout"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

func TestCompactHeaderKeepsZoom(t *testing.T) {
	spy := &closeSpy{}
	st := store.New(spy)
	st.Apply(&proto.State{Viewed: "s", Sessions: []proto.Session{{ID: "s", Focus: "a", Panes: []proto.Pane{{ID: "a", Title: "Shell"}, {ID: "b"}}}}})
	box := ui.NewSignal(layout.Rect{W: 56, H: 74})
	tt := ui.NewTester(func() {
		Header(Pane{Pane: st.Pane("a"), Session: st.Session("s"), Store: st, Focused: ui.NewSignal(true), Rect: box})
	}, 56, 74)
	defer tt.Close()
	tt.Frame()
	checkTitle := func() {
		t.Helper()
		if !tt.HasText("Shell") {
			t.Fatal("the title is missing without hover")
		}
		for _, label := range []string{locales.ActionZoomPane(), locales.PaneClose()} {
			if _, ok := tt.Find(label); ok {
				t.Fatalf("%s visible without hover", label)
			}
		}
	}
	hover := func() {
		t.Helper()
		checkTitle()
		tt.MoveTo(ui.Point{X: 12, Y: 10})
		for _, label := range []string{locales.ActionZoomPane(), locales.PaneClose()} {
			b, ok := tt.Find(label)
			if !ok || b.X < 0 || b.X+b.W > box.Peek().W || b.Y < 0 || b.Y+b.H > layout.ThinHeader || b.W < 20 || b.H < 20 {
				t.Fatalf("%s outside thin header: %v", label, b)
			}
		}
	}
	hover()
	if tt.HasText("Shell") {
		t.Fatal("the title did not give way to the controls")
	}
	if err := tt.Click(locales.ActionZoomPane()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if st.Session("s").Zoomed.Peek() != "a" {
		t.Fatal("the compact button did not zoom the pane")
	}
	if err := tt.Click(locales.PaneShowAll()); err != nil {
		t.Fatal(err)
	}
	tt.MoveTo(ui.Point{X: 20, Y: 50})
	checkTitle()
	tt.Resize(56, 240)
	box.Set(layout.Rect{W: 56, H: 240})
	tt.Frame()
	hover()
	tt.MoveTo(ui.Point{X: 20, Y: 50})
	tt.Resize(350, 140)
	box.Set(layout.Rect{W: 350, H: 140})
	tt.Frame()
	hover()
	if err := tt.Click(locales.PaneClose()); err != nil {
		t.Fatal(err)
	}
	if len(spy.closed) != 1 || spy.closed[0] != "a" {
		t.Fatalf("closed %v, want a", spy.closed)
	}
}
