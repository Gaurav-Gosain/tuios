package slot

import (
	"slices"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

func TestHeaderNilOptionalSignalsSafe(t *testing.T) {
	p := Pane{
		Pane: &store.Pane{
			ID:     "p1",
			Title:  ui.NewSignal("p1"),
			Dir:    ui.NewSignal("~"),
			Agent:  ui.NewSignal(""),
			Status: ui.NewSignal(proto.Status("")),
		},
		Session: &store.Session{
			ID:     "s1",
			Panes:  ui.NewSignalFunc([]string{"p1", "p2"}, slices.Equal),
			Zoomed: ui.NewSignal(""),
		},
		Focused: ui.NewSignal(true),
	}
	if PaneRunning(p.Pane) {
		t.Fatal("PaneRunning returned true for pane with nil Process and Data")
	}
	tt := ui.NewTesterWith(func() {
		theme.Apply()
		Header(p)
	}, 600, 120, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)
	tt.Frame()
	if !tt.HasText("p1") {
		t.Fatalf("header did not render pane title: %q", tt.Texts())
	}
}
