package config

import (
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

const welcomeLogoTOML = `
[appearance]
welcome_logo = '''
  ▄▄▄▄▄▀
 ▄▄▄▄███████▀▀
▀▀▀    ▄██▀
'''


[appearance.sidebar]
enabled = true
`

// TestWelcomeLogoParsesAndReachesSettings holds the whole TOML-to-Settings
// path for welcome_logo: a ”' literal keeps the art's leading spaces, the
// value lands in Settings, and a key left out keeps the built-in art.
func TestWelcomeLogoParsesAndReachesSettings(t *testing.T) {
	var cfg UserConfig
	if err := toml.Unmarshal([]byte(welcomeLogoTOML), &cfg); err != nil {
		t.Fatal(err)
	}

	art := strings.Trim(cfg.Appearance.WelcomeLogo, "\n")
	got := strings.Split(art, "\n")
	want := []string{"  ▄▄▄▄▄▀", " ▄▄▄▄███████▀▀", "▀▀▀    ▄██▀"}
	if len(got) != len(want) {
		t.Fatalf("the art is %d lines, want %d: %q", len(got), len(want), art)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d = %q, want %q (the ''' literal ate the leading spaces)", i, got[i], want[i])
		}
	}

	var s Settings
	ApplyAppearanceConfig(&cfg, &s)
	if strings.Trim(s.WelcomeLogo, "\n") != art {
		t.Errorf("Settings.WelcomeLogo = %q, want the config file's art", s.WelcomeLogo)
	}

	var sDefaults Settings
	ApplyAppearanceConfig(DefaultConfig(), &sDefaults)
	if sDefaults.WelcomeLogo != "" {
		t.Errorf("the default WelcomeLogo = %q, want empty", sDefaults.WelcomeLogo)
	}
}

// TestWelcomeLogoSetOptionValueRoundtrips the art through the option path the
// settings page and `tuios set-option` take.
func TestWelcomeLogoSetOptionValueRoundtrips(t *testing.T) {
	cfg := DefaultConfig()
	art := "▄▄▄▄▄▀\n▀▀▀"
	if err := SetOptionValue(cfg, "appearance.welcome_logo", art); err != nil {
		t.Fatalf("SetOptionValue: %v", err)
	}
	if cfg.Appearance.WelcomeLogo != art {
		t.Errorf("the option set %q, want %q", cfg.Appearance.WelcomeLogo, art)
	}
	got, ok := GetOptionValue(cfg, "appearance.welcome_logo")
	if !ok || got != art {
		t.Errorf("GetOptionValue = %q,%v, want the art back", got, ok)
	}
}
