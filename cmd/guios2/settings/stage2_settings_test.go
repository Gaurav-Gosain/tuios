package settings

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
)

func TestSettingsSearchLiveApplyStatesAndKeyboard(t *testing.T) {
	sig := ui.NewSignalFunc(settings.Default(), func(a, b settings.Settings) bool { return false })
	var saved []settings.Settings
	w := New(Deps{
		Settings:          sig,
		Save:              func(v settings.Settings) error { saved = append(saved, v); return nil },
		Service:           func() string { return "Running" },
		AtLogin:           func() bool { return false },
		SetAtLogin:        func(bool) error { return nil },
		Skills:            func() []Skill { return nil },
		Machines:          func() []Machine { return []Machine{{Name: "juniper-lab", Addr: "juniper-lab", Status: "Connected"}} },
		LoadConfig:        func() (*config.UserConfig, error) { return config.DefaultConfig(), nil },
		SaveConfig:        func(*config.UserConfig) error { return nil },
		OS:                "darwin",
		ShowTrafficLights: true,
	})
	w.SaveDelay = 0
	tt := ui.NewTesterWith(func() {
		theme.Apply()
		w.View()
	}, 1020, 720, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)
	tt.Frame()

	w.Page.Set("terminal")
	tt.Frame()
	if sig.Peek().Ligatures {
		t.Fatal("default ligatures should be off")
	}
	if err := tt.Click("Ligatures"); err != nil {
		t.Fatalf("click Ligatures toggle: %v", err)
	}
	tt.Frame()
	if !sig.Peek().Ligatures || len(saved) == 0 {
		t.Fatalf("Ligatures did not apply immediately: lig=%v saved=%d", sig.Peek().Ligatures, len(saved))
	}

	w.Query.Set("ligatures")
	tt.Frame()
	if !tt.HasText("Ligatures") {
		t.Fatalf("search for ligatures missed row: %q", tt.Texts())
	}

	w.Query.Set("zzzz-no-match")
	tt.Frame()
	if !tt.HasText("No results") {
		t.Fatalf("empty search missing No results: %q", tt.Texts())
	}

	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if w.Query.Peek() != "" {
		t.Fatalf("Esc did not clear search query: %q", w.Query.Peek())
	}

	w.Page.Set("keys")
	tt.Frame()
	if !tt.HasText("⌘") && !tt.HasText("⌃") {
		t.Fatalf("Mac settings preview missing Mac shortcut glyphs: %q", tt.Texts())
	}

	w.SetLoading(true)
	tt.Frame()
	if !tt.HasText("Loading settings…") {
		t.Fatalf("missing loading state: %q", tt.Texts())
	}
	w.SetLoading(false)
	w.SetError("config.toml: line 12: unexpected token")
	tt.Frame()
	if !tt.HasText("Could not load settings") {
		t.Fatalf("missing error state: %q", tt.Texts())
	}
}
