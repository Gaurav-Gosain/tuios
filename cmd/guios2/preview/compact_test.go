package preview

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

func TestCompactPreviewControls(t *testing.T) {
	sc := New(Options{})
	defer sc.Close()
	tt := ui.NewTester(func() { theme.Apply(); sc.View() }, 444, 342)
	defer tt.Close()
	tt.Frame()
	for _, label := range []string{"Page path", "Load path", "Select a dev server"} {
		r, ok := tt.Find(label)
		if !ok || r.X < 0 || r.X+r.W > 444 || r.Y+r.H > 342 || r.W < 35 {
			t.Errorf("%s: %v", label, r)
		}
	}
}
