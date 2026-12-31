package start

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/menu"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

type rig struct {
	st  *Start
	reg *actions.Registry
	ran []string
	tt  *ui.Tester
}

func setup(t *testing.T) *rig {
	t.Helper()
	r := &rig{reg: actions.NewRegistry()}
	cfg := config.DefaultConfig()
	for _, id := range []string{"session.new", "host.add", "palette.open", "project.open", "settings.open", "pane.split.right", "learn.tutor"} {
		r.reg.Handle(func() { r.ran = append(r.ran, id) }, id)
	}
	r.st = New(Deps{Reg: r.reg, Config: func() *config.UserConfig { return cfg }})
	r.tt = ui.NewTester(func() {
		theme.Apply()
		menu.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.TextColor(theme.Text))
		ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill)).Children(r.st.Screen)
		r.st.TourView()
		r.st.HelpView()
	}, 1100, 760)
	t.Cleanup(r.tt.Close)
	t.Cleanup(func() {
		if w := r.tt.OwnedWrites(); len(w) > 0 {
			t.Errorf("writes in owned scopes: %v", w)
		}
	})
	return r
}

func TestTheButtonsRunTheirActions(t *testing.T) {
	r := setup(t)
	r.tt.Frame()
	if !r.tt.HasText("Start a session") {
		t.Fatal("the start screen does not show")
	}
	for _, label := range []string{"New session", "Connect to a machine", "Search", "Open project", "Settings"} {
		if err := r.tt.Click(label); err != nil {
			t.Fatal(err)
		}
		r.tt.Frame()
	}
	want := []string{"session.new", "host.add", "palette.open", "project.open", "settings.open"}
	if len(r.ran) != len(want) {
		t.Fatalf("ran %v, want %v", r.ran, want)
	}
	for i := range want {
		if r.ran[i] != want[i] {
			t.Fatalf("ran %v, want %v", r.ran, want)
		}
	}
}

func TestTheTourMovesWhenTheUserTriesAKey(t *testing.T) {
	r := setup(t)
	r.st.StartTour()
	r.tt.Frame()
	if !r.tt.HasText(locales.TourPaletteTitle()) {
		t.Fatal("the tour does not show its first step")
	}
	r.reg.Run(entry("pane.split.right"))
	r.tt.Frame()
	if !r.tt.HasText(locales.TourPaletteTitle()) {
		t.Fatal("a key of another step moved the tour")
	}
	r.reg.Run(entry("palette.open"))
	r.tt.Frame()
	if !r.tt.HasText(locales.TourSplitTitle()) {
		t.Fatal("the tour did not move to the next step")
	}
	if err := r.tt.Click(locales.TourSkip()); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	if !r.tt.HasText(locales.TourMoveTitle()) {
		t.Fatal("skip did not move the tour")
	}
	if err := r.tt.Click(locales.TourClose()); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	if r.tt.HasText(locales.TourMoveTitle()) || r.st.Step.Peek() != -1 {
		t.Fatal("the tour did not close")
	}
}

func TestTheKeysListFinds(t *testing.T) {
	r := setup(t)
	r.st.OpenHelp()
	r.tt.Frame()
	if !r.tt.HasText(locales.HelpTitle()) || !r.tt.HasText("tuios · Window mode") {
		t.Fatal("the keys list does not show the tuios keys")
	}
	r.st.query.Set("zoom")
	r.tt.Frame()
	if r.tt.HasText("tuios · Copy mode") {
		t.Fatal("the search keeps groups with no match")
	}
	r.st.query.Set("qqqqzzzz")
	r.tt.Frame()
	if !r.tt.HasText(locales.PaletteNoMatches()) {
		t.Fatal("no message for no match")
	}
}

// TestStartFrame writes 2x frames of the start screen, the tour and the
// keys list to $GUIOS2_FRAMES.
func TestStartFrame(t *testing.T) {
	dir := os.Getenv("GUIOS2_FRAMES")
	if dir == "" {
		t.Skip("GUIOS2_FRAMES is not set")
	}
	for _, view := range []string{"screen", "tour", "help"} {
		for _, dark := range []bool{true, false} {
			r := setup(t)
			switch view {
			case "tour":
				r.st.StartTour()
			case "help":
				r.st.OpenHelp()
			}
			r.tt.SetScale(2)
			r.tt.SetDark(dark)
			r.tt.Frame()
			r.tt.Advance(300 * time.Millisecond)
			r.tt.Frame()
			name := "start-" + view + "-light.png"
			if dark {
				name = "start-" + view + "-dark.png"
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
}

func TestStartAndTourWithoutAgents(t *testing.T) {
	r := setup(t)
	r.tt.Frame()
	if r.tt.HasText("Agents") {
		t.Fatal("the start screen promotes agents")
	}
	r.st.StartTour()
	for _, id := range []string{"palette.open", "pane.split.right", "pane.next", "pane.zoom", "find.open"} {
		r.st.saw(id)
	}
	r.tt.Frame()
	if !r.tt.HasText(locales.TourDoneTitle()) {
		t.Fatal("the terminal tour did not finish after Find")
	}
}
