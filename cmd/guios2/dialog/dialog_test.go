package dialog

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

func tester(t *testing.T, view func()) *ui.Tester {
	t.Helper()
	tt := ui.NewTester(func() {
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.TextColor(theme.Text))
		view()
	}, 1440, 900)
	t.Cleanup(tt.Close)
	t.Cleanup(func() {
		if w := tt.OwnedWrites(); len(w) > 0 {
			t.Errorf("writes in owned scopes: %v", w)
		}
	})
	return tt
}

func pluginAsk(open *ui.Signal[bool], typed *ui.Signal[string], ran *[]string) {
	Show(open, Frame{
		Icon: IconPlugin, FocusBody: true, Title: "Allow the plugin Build status?", Subtitle: "dev.build-status 1.2.0 · ~/plugins/build-status",
		Danger:  &Button{Label: "Deny", Run: func() { *ran = append(*ran, "deny") }},
		Primary: &Button{Label: "Allow", Keys: "↵", Run: func() { *ran = append(*ran, "allow") }, Disabled: func() bool { return typed.Get() != "allow" }},
	}, func() {
		Label("It runs on its own, with your rights")
		Well(func() { Pair("startup", "sh watch.sh", true) })
		Label("It can use tuios with these grants")
		Well(func() { Pair("ui", "Shows cells, panels and messages. It cannot type or read panes.", false) })
		Warn("Grants are not a sandbox. It can read your files.")
		Label("To allow it, type ", "allow")
		Input(typed, "", true).Label("Confirmation")
		Note("Not now leaves it off. You can answer later with ", "tuios plugins approve", ".")
	})
}

func TestEnterRunsThePrimaryOnlyWhenItIsOn(t *testing.T) {
	open, typed := ui.NewSignal(true), ui.NewSignal("")
	var ran []string
	tt := tester(t, func() { pluginAsk(open, typed, &ran) })
	if !tt.HasText("Allow the plugin Build status?") {
		t.Fatalf("no title in %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if len(ran) != 0 || !open.Peek() {
		t.Fatalf("Enter ran %v with no confirmation typed", ran)
	}
	tt.Type("allow")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if len(ran) != 1 || ran[0] != "allow" || open.Peek() {
		t.Fatalf("after typing allow, Enter ran %v and open is %v", ran, open.Peek())
	}
}

func TestDangerAndCancel(t *testing.T) {
	open, typed := ui.NewSignal(true), ui.NewSignal("")
	var ran []string
	tt := tester(t, func() { pluginAsk(open, typed, &ran) })
	if err := tt.Click("Deny"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(ran) != 1 || ran[0] != "deny" || open.Peek() {
		t.Fatalf("Deny ran %v, open %v", ran, open.Peek())
	}
	open.Set(true)
	tt.Frame()
	if err := tt.Click("Not now"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(ran) != 1 || open.Peek() {
		t.Fatalf("Not now ran %v, open %v", ran, open.Peek())
	}
	open.Set(true)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if open.Peek() {
		t.Fatal("Escape did not close the dialog")
	}
}

func TestAsker(t *testing.T) {
	a := NewAsker()
	ran := 0
	tt := tester(t, a.View)
	a.Ask(Ask{Title: "End the session web?", Detail: "Its panes stop.", Action: "End session", Destroy: true, Run: func() { ran++ }})
	tt.Frame()
	if !tt.HasText("End the session web?") || !tt.HasText("Its panes stop.") {
		t.Fatalf("no question in %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if ran != 0 {
		t.Fatal("Enter ran a destructive action")
	}
	a.Ask(Ask{Title: "End the session web?", Action: "End session", Destroy: true, Run: func() { ran++ }})
	tt.Frame()
	if err := tt.Click("End session"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ran != 1 || a.Shown.Peek() != nil || tt.HasText("End the session web?") {
		t.Fatalf("ran %d, shown %v", ran, a.Shown.Peek())
	}
	a.Ask(Ask{Title: "Restart the daemon?", Action: "Restart", Run: func() { ran++ }})
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if ran != 2 || a.Shown.Peek() != nil {
		t.Fatalf("Enter on a plain question: ran %d, shown %v", ran, a.Shown.Peek())
	}
}

func TestToasts(t *testing.T) {
	var c *ui.Context
	tt := tester(t, func() {
		Toasts()
		c = ui.Current()
	})
	c.Toast("Copied")
	tt.Frame()
	if !tt.HasText("Copied") {
		t.Fatalf("no toast in %q", tt.Texts())
	}
	tt.Advance(5 * time.Second)
	tt.Frame()
	if tt.HasText("Copied") {
		t.Fatal("the toast stayed past its time")
	}
	undone := false
	c.ToastAction("Pane closed", "Undo", func() { undone = true })
	tt.Frame()
	if err := tt.Click("Undo"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !undone || tt.HasText("Pane closed") {
		t.Fatalf("Undo: ran %v, texts %q", undone, tt.Texts())
	}
}

// TestFrame writes 2x frames of the dialog to $GUIOS2_FRAMES, to look at
// next to the v3 mock. It does nothing without the variable.
func TestFrame(t *testing.T) {
	dir := os.Getenv("GUIOS2_FRAMES")
	if dir == "" {
		t.Skip("GUIOS2_FRAMES is not set")
	}
	for _, dark := range []bool{true, false} {
		open, typed := ui.NewSignal(true), ui.NewSignal("allow")
		var ran []string
		tt := tester(t, func() {
			Toasts()
			pluginAsk(open, typed, &ran)
		})
		tt.SetScale(2)
		tt.SetDark(dark)
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		name := "dialog-light.png"
		if dark {
			name = "dialog-dark.png"
		}
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
}
