package menus

import (
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/menu"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

type rig struct {
	tt  *ui.Tester
	ran []string
	acc *ui.Signal[string]
}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{acc: ui.NewSignal("blue")}
	run := func(name string) func() { return func() { r.ran = append(r.ran, name) } }
	r.tt = ui.NewTester(func() {
		theme.Apply()
		menu.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.TextColor(theme.Text), s.Padding(40))
		ui.Row().Style(s.Width(220), s.Height(36), s.Padding(0, 12), s.Background(theme.Fill), s.Radius(8)).
			ContextMenu(SessionMenu(func() Session {
				return Session{
					Accent: r.acc.Peek(), Theme: "tokyonight",
					Rename: run("rename"), SetAccent: func(n string) { r.acc.Set(n) },
					CopyID: run("copy id"), CopyDir: run("copy dir"), Close: run("close"),
				}
			})).
			Children(func() { ui.Text("web") })
	}, 900, 640)
	t.Cleanup(r.tt.Close)
	t.Cleanup(func() {
		if w := r.tt.OwnedWrites(); len(w) > 0 {
			t.Errorf("writes in owned scopes: %v", w)
		}
	})
	r.tt.Frame()
	return r
}

func (r *rig) open(t *testing.T) {
	t.Helper()
	if err := r.tt.RightClick("web"); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
}

func TestTheMenuDrawsInTheWindow(t *testing.T) {
	r := newRig(t)
	r.open(t)
	if m := r.tt.Menu(); m != nil {
		t.Fatalf("the system's menu shows: %v", m)
	}
	for _, want := range []string{"Rename", "Accent color", "Move to a project", "Copy session ID", "Copy directory", "Kill session"} {
		if !r.tt.HasText(want) {
			t.Errorf("the menu has no %q", want)
		}
	}
}

func TestTheMenuRunsAndSkipsOffRows(t *testing.T) {
	r := newRig(t)
	r.open(t)
	if err := r.tt.Click("Move to a project"); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	if len(r.ran) != 0 {
		t.Fatalf("an off row ran: %v", r.ran)
	}
	if err := r.tt.Click("Copy directory"); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	if !slices.Equal(r.ran, []string{"copy dir"}) {
		t.Fatalf("ran %v", r.ran)
	}
	if r.tt.HasText("Kill session") {
		t.Fatal("the menu stays open after a choice")
	}
}

func TestTheMenuKeys(t *testing.T) {
	r := newRig(t)
	r.open(t)
	r.tt.Key(0, ui.KeyDown)
	r.tt.Key(0, ui.KeyEnter)
	r.tt.Frame()
	if !slices.Equal(r.ran, []string{"rename"}) {
		t.Fatalf("Down, Enter ran %v", r.ran)
	}
	r.open(t)
	r.tt.Key(0, ui.KeyK)
	r.tt.Key(0, ui.KeyI)
	r.tt.Key(0, ui.KeyEnter)
	r.tt.Frame()
	if !slices.Equal(r.ran, []string{"rename", "close"}) {
		t.Fatalf("typing ki ran %v", r.ran)
	}
	r.open(t)
	r.tt.Key(0, ui.KeyEscape)
	r.tt.Frame()
	if r.tt.HasText("Copy session ID") {
		t.Fatal("Esc leaves the menu open")
	}
}

func TestTheColorSubmenu(t *testing.T) {
	r := newRig(t)
	r.open(t)
	if err := r.tt.Hover("Accent color"); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	if !r.tt.HasText("Bright green") && !r.tt.HasText("Bright Green") {
		t.Fatal("the colour submenu does not show")
	}
	if err := r.tt.Click("Green"); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	if got := r.acc.Peek(); got != "green" {
		t.Fatalf("accent %q, want green", got)
	}
}

func TestOutsidePressCloses(t *testing.T) {
	r := newRig(t)
	r.open(t)
	r.tt.ClickAt(ui.Point{X: 880, Y: 620})
	r.tt.Frame()
	if r.tt.HasText("Copy session ID") {
		t.Fatal("a press outside leaves the menu open")
	}
}

// TestFrame writes 2x frames of the session menu with its colour submenu
// to $GUIOS2_FRAMES. It does nothing without the variable.
func TestFrame(t *testing.T) {
	dir := os.Getenv("GUIOS2_FRAMES")
	if dir == "" {
		t.Skip("GUIOS2_FRAMES is not set")
	}
	for _, dark := range []bool{true, false} {
		r := newRig(t)
		r.tt.SetScale(2)
		r.tt.SetDark(dark)
		r.open(t)
		if err := r.tt.Hover("Accent color"); err != nil {
			t.Fatal(err)
		}
		r.tt.Frame()
		name := "menu-light.png"
		if dark {
			name = "menu-dark.png"
		}
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, r.tt.Image()); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
}
