package settings

import (
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/menu"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
)

type rig struct {
	tt    *ui.Tester
	w     *Window
	set   *ui.Signal[settings.Settings]
	saved []settings.Settings
}

func setup(t *testing.T, page string) *rig {
	t.Helper()
	r := &rig{set: ui.NewSignalFunc(settings.Default(), func(a, b settings.Settings) bool { return reflect.DeepEqual(a, b) })}
	r.w = New(Deps{
		Settings:   r.set,
		Save:       func(v settings.Settings) error { r.saved = append(r.saved, v); return nil },
		Service:    func() string { return "Running" },
		Reveal:     func(string) {},
		Open:       func(string) error { return nil },
		AtLogin:    func() bool { return false },
		SetAtLogin: func(bool) error { return nil },
	})
	r.w.SaveDelay = 0
	r.w.Page.Set(page)
	r.tt = ui.NewTester(func() {
		theme.Apply()
		menu.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.TextColor(theme.Text))
		r.w.View()
	}, 1000, 1500)
	t.Cleanup(r.tt.Close)
	t.Cleanup(func() {
		if w := r.tt.OwnedWrites(); len(w) > 0 {
			t.Errorf("writes in owned scopes: %v", w)
		}
	})
	r.tt.Frame()
	return r
}

func (r *rig) click(t *testing.T, label string) {
	t.Helper()
	if err := r.tt.Click(label); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
}

func (r *rig) on(t *testing.T, name string) bool {
	t.Helper()
	for _, a := range r.tt.AccessAll() {
		if a.Name == name && (a.Role == ui.RoleSwitch || a.Role == ui.RoleRadio) {
			return a.Checked || a.Selected
		}
	}
	t.Fatalf("no switch or radio named %q", name)
	return false
}

func (r *rig) last(t *testing.T) settings.Settings {
	t.Helper()
	if len(r.saved) == 0 {
		t.Fatal("nothing saved")
	}
	return r.saved[len(r.saved)-1]
}

func TestASwitchSavesAndFollowsTheFile(t *testing.T) {
	r := setup(t, "general")
	label := locales.SetFocusFollowsMouse()
	r.click(t, label)
	if !r.set.Peek().FocusFollowsMouse || !r.last(t).FocusFollowsMouse {
		t.Fatalf("FocusFollowsMouse = %v, saved %v; want both on", r.set.Peek().FocusFollowsMouse, r.last(t).FocusFollowsMouse)
	}
	if !r.on(t, label) {
		t.Fatal("the switch is off after a click")
	}
	v := r.set.Peek().Clone()
	v.FocusFollowsMouse = false
	r.set.Set(v)
	r.tt.Frame()
	if r.on(t, label) {
		t.Fatal("the switch does not follow the file")
	}
}

func TestAMenuChoiceSaves(t *testing.T) {
	r := setup(t, "terminal")
	r.click(t, "Right click")
	r.click(t, "Copies, or pastes")
	if got := r.last(t).RightClick; got != "copyOrPaste" {
		t.Fatalf("RightClick = %q, want copyOrPaste", got)
	}
	if !r.tt.HasText("Copies, or pastes") {
		t.Fatal("the button does not show the choice")
	}
}

func TestASegmentSaves(t *testing.T) {
	r := setup(t, "terminal")
	r.click(t, "Bar")
	if got := r.last(t).Cursor; got != "bar" {
		t.Fatalf("Cursor = %q, want bar", got)
	}
}

func TestSearchFindsRowsOnEveryPage(t *testing.T) {
	r := setup(t, "general")
	if err := r.tt.Focus(locales.SettingsSearchLabel()); err != nil {
		t.Fatal(err)
	}
	r.tt.Type("blink")
	r.tt.Frame()
	if !r.tt.HasText("Blink") {
		t.Fatal("the search does not show the Blink row")
	}
	if r.tt.HasText("Ligatures") {
		t.Fatal("the search shows a row that does not match")
	}
	if got := r.w.navPages(); !reflect.DeepEqual(got, []string{"terminal"}) {
		t.Fatalf("nav pages = %v, want [terminal]", got)
	}
	r.w.Query.Set("zzzz")
	r.tt.Frame()
	if !r.tt.HasText("No results") {
		t.Fatal("no message for a search with no rows")
	}
	r.tt.Key(0, ui.KeyEscape)
	r.tt.Frame()
	if r.w.Query.Peek() != "" {
		t.Fatal("Escape does not clear the search")
	}
}

func TestThemeCardsAndAccent(t *testing.T) {
	r := setup(t, "appearance")
	r.click(t, "Gruvbox Dark")
	if got := r.last(t); got.DarkTheme != "gruvbox_dark" || got.LightTheme != Tuios {
		t.Fatalf("themes = %q/%q, want gruvbox_dark/tuios", got.DarkTheme, got.LightTheme)
	}
	r.click(t, "Catppuccin Latte")
	if got := r.last(t); got.LightTheme != "catppuccin_latte" || got.DarkTheme != "gruvbox_dark" {
		t.Fatalf("themes = %q/%q, want gruvbox_dark/catppuccin_latte", got.DarkTheme, got.LightTheme)
	}
	r.click(t, "Same as tuios")
	if got := r.last(t); got.LightTheme != Tuios || got.DarkTheme != Tuios {
		t.Fatalf("themes = %q/%q, want tuios for both", got.DarkTheme, got.LightTheme)
	}
	r.click(t, "Teal")
	if got := r.last(t).Accent; got != "teal" {
		t.Fatalf("Accent = %q, want teal", got)
	}
	if !r.on(t, "Teal") {
		t.Fatal("the teal dot is not selected")
	}
}

func TestResetAsksFirstAndKeepsHosts(t *testing.T) {
	r := setup(t, "advanced")
	v := r.set.Peek().Clone()
	v.FontSize, v.Hosts = 20, []settings.Host{{Name: "box", Addr: "ssh://box"}}
	r.set.Set(v)
	r.tt.Frame()
	r.click(t, "Reset…")
	if r.set.Peek().FontSize != 20 {
		t.Fatal("reset ran before the question")
	}
	r.click(t, "Reset")
	got := r.set.Peek()
	if got.FontSize != settings.Default().FontSize || len(got.Hosts) != 1 {
		t.Fatalf("after reset: size %v, hosts %v", got.FontSize, got.Hosts)
	}
}

func TestSavesWaitForTheLastChange(t *testing.T) {
	r := setup(t, "general")
	r.w.SaveDelay = 20 * time.Millisecond
	for _, size := range []float32{14, 15, 16} {
		r.w.update(func(s *settings.Settings) { s.FontSize = size })
	}
	if len(r.saved) != 0 {
		t.Fatalf("saved %d times before the delay", len(r.saved))
	}
	time.Sleep(60 * time.Millisecond)
	r.w.mu.Lock()
	n := len(r.saved)
	r.w.mu.Unlock()
	if n != 1 || r.saved[0].FontSize != 16 {
		t.Fatalf("saved %d times, want once with 16", n)
	}
}

// TestSettingsFrame writes 2x frames of the settings window to
// $GUIOS2_FRAMES.
func TestSettingsFrame(t *testing.T) {
	dir := os.Getenv("GUIOS2_FRAMES")
	if dir == "" {
		t.Skip("GUIOS2_FRAMES is not set")
	}
	for _, page := range []string{"appearance", "terminal"} {
		for _, dark := range []bool{true, false} {
			r := setup(t, page)
			r.tt.Resize(1000, 680)
			r.tt.SetScale(2)
			r.tt.SetDark(dark)
			r.tt.Frame()
			name := "settings-" + page + "-light.png"
			if dark {
				name = "settings-" + page + "-dark.png"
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
