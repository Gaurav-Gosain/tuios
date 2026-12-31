package slot

import (
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/layout"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"testing"
)

func TestCompactHeaderKeepsZoom(t *testing.T) {
	st := store.New(nil)
	st.Apply(&proto.State{Viewed: "s", Sessions: []proto.Session{{ID: "s", Focus: "a", Panes: []proto.Pane{{ID: "a", Title: "Shell"}, {ID: "b"}}}}})
	box := ui.NewSignal(layout.Rect{W: 56, H: 74})
	tt := ui.NewTester(func() {
		Header(Pane{Pane: st.Pane("a"), Session: st.Session("s"), Store: st, Focused: ui.NewSignal(true), Rect: box})
	}, 56, 74)
	defer tt.Close()
	tt.Frame()
	if b, ok := tt.Find(locales.ActionZoomPane()); !ok || b.X < 0 || b.X+b.W > 56 || b.W < 20 {
		t.Fatalf("zoom: %v", b)
	}
	tt.Resize(350, 140)
	box.Set(layout.Rect{W: 350, H: 140})
	tt.Frame()
	if b, ok := tt.Find(locales.PaneClose()); !ok || b.W < 20 {
		t.Fatalf("close: %v", b)
	}
}
