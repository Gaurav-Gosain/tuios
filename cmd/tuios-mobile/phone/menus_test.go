package phone

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

// TestPaneMenuOpensOnTap taps the pane menu's button, as a finger does: a
// touch screen has no secondary button and no menu key, so the menu must
// open on a plain tap.
func TestPaneMenuOpensOnTap(t *testing.T) {
	term := termview.New(24, 12, termview.Palette{}, nil)
	a := New(&artBackend{t: term}, Hooks{}, Settings{})
	a.Open(Route{Kind: routePane, Machine: "m", Session: "s", Window: "w", Title: "art"}, false)
	tt := ui.NewTesterWith(a.View, 420, 820, ui.TesterOptions{Dark: true})
	tt.Frame()
	if err := tt.Click("Pane menu"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Larger text") {
		t.Fatalf("a tap on the pane menu shows no menu: %q", tt.Texts())
	}
	before := a.fontScale
	if err := tt.Click("Larger text"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.fontScale <= before {
		t.Fatalf("Larger text left the text size at %v", a.fontScale)
	}
}
