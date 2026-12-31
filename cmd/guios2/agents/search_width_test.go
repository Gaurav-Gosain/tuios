package agents

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

func TestCompactSearchWidth(t *testing.T) {
	c := New("Local", nil)
	defer c.Close()
	tt := ui.NewTester(func() { theme.Apply(); c.View() }, 640, 400)
	defer tt.Close()
	for _, w := range []float32{640, 820, 480} {
		tt.Resize(w, 400)
		tt.Frame()
		r, ok := tt.Find("Find an agent")
		if !ok || r.W < 90 {
			t.Errorf("window width %v, search field %v, found %v", w, r, ok)
		}
	}
}
