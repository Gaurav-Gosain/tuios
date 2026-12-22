package phone

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

// TestFullScreenHidesTheList: on an unfolded foldable, in portrait and in
// landscape, Full screen in the rail gives the pane the whole window, and
// Back gives the list back beside the same pane.
func TestFullScreenHidesTheList(t *testing.T) {
	for _, size := range [][2]int{{700, 880}, {880, 700}} {
		term := termview.New(24, 12, termview.Palette{}, nil)
		a := New(&artBackend{t: term}, Hooks{}, Settings{})
		a.Open(Route{Kind: routePane, Machine: "m", Session: "s", Window: "w", Title: "art"}, true)
		tt := ui.NewTesterWith(a.View, size[0], size[1], ui.TesterOptions{Dark: true})
		tt.Frame()
		if !tt.HasText("Pair a machine") || !tt.HasText("Sessions") {
			t.Fatalf("%v: no list and rail beside the pane: %q", size, tt.Texts())
		}
		if err := tt.Click("Full screen"); err != nil {
			t.Fatalf("%v: %v: %q", size, err, tt.Texts())
		}
		tt.Frame()
		if tt.HasText("Pair a machine") || tt.HasText("Sessions") || !tt.HasText("art") {
			t.Fatalf("%v: full screen shows %q", size, tt.Texts())
		}
		if !a.Back() {
			t.Fatalf("%v: Back did nothing in full screen", size)
		}
		tt.Frame()
		if !tt.HasText("Pair a machine") || !tt.HasText("art") {
			t.Fatalf("%v: Back from full screen shows %q", size, tt.Texts())
		}
	}
}

// TestFullScreenNotOnAPhone: a phone shows one screen at a time, so it has no
// Full screen button.
func TestFullScreenNotOnAPhone(t *testing.T) {
	term := termview.New(24, 12, termview.Palette{}, nil)
	a := New(&artBackend{t: term}, Hooks{}, Settings{})
	a.Open(Route{Kind: routePane, Machine: "m", Session: "s", Window: "w", Title: "art"}, false)
	tt := ui.NewTesterWith(a.View, 420, 820, ui.TesterOptions{Dark: true})
	tt.Frame()
	if !tt.HasText("art") || tt.HasText("Full screen") {
		t.Fatalf("a phone shows %q", tt.Texts())
	}
}

// TestFullScreenFromTheRail: the tiles of a session have no pane menu. Full
// screen in the rail gives them the whole window, and Exit full screen gives
// the list back.
func TestFullScreenFromTheRail(t *testing.T) {
	b := &tilesBackend{panes: map[string]*typedPane{}}
	a := New(b, Hooks{}, Settings{})
	a.Open(Route{Kind: routeSession, Machine: "m", Session: "s", Title: "s"}, true)
	tt := ui.NewTesterWith(a.View, 880, 700, ui.TesterOptions{Dark: true})
	for end := time.Now().Add(5 * time.Second); !tt.HasText("three"); tt.Frame() {
		if time.Now().After(end) {
			t.Fatalf("the session shows no tiles: %q", tt.Texts())
		}
		time.Sleep(time.Millisecond)
	}
	if !tt.HasText("Pair a machine") {
		t.Fatalf("no list beside the tiles: %q", tt.Texts())
	}
	if err := tt.Click("Full screen"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Frame()
	if tt.HasText("Pair a machine") || tt.HasText("Sessions") || !tt.HasText("three") {
		t.Fatalf("full screen shows %q", tt.Texts())
	}
	if err := tt.Click("Exit full screen"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Frame()
	if !tt.HasText("Pair a machine") || !tt.HasText("three") {
		t.Fatalf("Exit full screen shows %q", tt.Texts())
	}
}
