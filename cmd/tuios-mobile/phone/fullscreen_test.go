//go:build mygo0

package phone

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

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
		if err := tt.Click("Hide sidebar"); err != nil {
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

func TestFullScreenNotOnAPhone(t *testing.T) {
	term := termview.New(24, 12, termview.Palette{}, nil)
	a := New(&artBackend{t: term}, Hooks{}, Settings{})
	a.Open(Route{Kind: routePane, Machine: "m", Session: "s", Window: "w", Title: "art"}, false)
	tt := ui.NewTesterWith(a.View, 420, 820, ui.TesterOptions{Dark: true})
	tt.Frame()
	if !tt.HasText("art") || tt.HasText("Hide sidebar") {
		t.Fatalf("a phone shows %q", tt.Texts())
	}
}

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
	if err := tt.Click("Hide sidebar"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Frame()
	if tt.HasText("Pair a machine") || tt.HasText("Sessions") || !tt.HasText("three") {
		t.Fatalf("full screen shows %q", tt.Texts())
	}
	if err := tt.Click("Show sidebar"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Frame()
	if !tt.HasText("Pair a machine") || !tt.HasText("three") {
		t.Fatalf("Show sidebar shows %q", tt.Texts())
	}
}

func TestHideSidebarKeepsTheEnlargedPane(t *testing.T) {
	a, b, tt := splitView(t, true)
	a.focusStage("logs")
	frames(tt)
	logs := b.panes["logs"]
	click(t, tt, "Enlarge pane")
	click(t, tt, "Hide sidebar")
	if len(a.stageKeys) != 1 || !tt.HasText("Show workspace") || b.panes["logs"] != logs {
		t.Fatal(tt.Texts())
	}
	click(t, tt, "Show workspace")
	if len(a.stageKeys) != 2 || !tt.HasText("Show sidebar") {
		t.Fatal(tt.Texts())
	}
	tt.Key(0, ui.KeyBack)
	frames(tt)
	if !tt.HasText("Hide sidebar") || a.stageFocus == nil || a.stageFocus.Window != "logs" {
		t.Fatal(tt.Texts())
	}
}
