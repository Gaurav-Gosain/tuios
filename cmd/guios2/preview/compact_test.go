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
	if !tt.HasText("No page to preview") || tt.HasText("Select a dev server") {
		t.Fatal(tt.Texts())
	}
	initial := sc.Path.Peek()
	_ = tt.Click("Page path")
	tt.Type("docs")
	if sc.Path.Peek() != initial {
		t.Fatal("path input accepts text without a server")
	}
	sc.Servers.Set([]Server{{Port: 3000}})
	tt.Frame()
	for _, label := range []string{"Page path", "Load path", "Select a dev server"} {
		r, ok := tt.Find(label)
		if !ok || r.X < 0 || r.X+r.W > 444 || r.Y+r.H > 342 || r.W < 35 {
			t.Errorf("%s: %v", label, r)
		}
	}
	sc.Selected.Set(3000)
	tt.Frame()
	if err := tt.Click("Page path"); err != nil {
		t.Fatal(err)
	}
	tt.Type("docs")
	if sc.Path.Peek() == initial {
		t.Fatal("path input stays disabled after selection")
	}
}
