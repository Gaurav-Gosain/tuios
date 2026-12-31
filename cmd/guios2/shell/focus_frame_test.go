package shell

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/slot"
)

func TestFocusKeepsTextOrigin(t *testing.T) {
	slot.Register(slot.Terminal, func(p slot.Pane) { ui.Text("line " + p.ID) })
	defer slot.Register(slot.Terminal, nil)
	tt, st, _ := setup(t)
	tt.Advance(time.Second)
	a, ok := tt.Find("line a")
	st.FocusPane("s0", "b")
	tt.Advance(time.Second)
	b, found := tt.Find("line a")
	if !ok || !found || a.X != b.X || a.Y != b.Y {
		t.Fatalf("text moved from %v to %v", a, b)
	}
}
