package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

const markerLogo = `                   ▄▄▄▄▄▀
         ▄▄▄▄███████▀▀                           ▄▄▄▄▄▄▄
 ▄▄██████████▀▀                ▄█▀          ▄▄████▀▀ ▄█▀
▀▀▀    ▄██▀             ▄▀    ▀▀          ▄██▀     ▀▀
      ▄██▀    ▄▀      ▄█▀  ▄█▀    ▄▄▄▄▄   ▀██▄▄▄
     ▄██▀   ▄█▀     ▄██▀ ▄██▀   ▄█▀▀▀██▌     ▀▀███▄
    ▄██▀   ▄█▀    ▄███▀ ▄██▀  ▄██   ▄██▀       ▄██▀
   ▄██▀   ▟█▀  ▄▄█▀██▀ ▄██▀  ▟█▀  ▄██▀     ▄▄███▀
  ▄██▀    ██▄▄██▀ ██▀ ▐██▄▄▀ ██▄▄██▀   ▄▄███▀▀
 ▄██▀      ▀▀▀   ██▀   ▀▀     ▀▀▀  ▄▄▄███▀▀
▐█▀             ▐█▌       ▄▄▄▄████▀▀▀
 ▀               ▀▄▄██████▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀█▄
         ▄▄▄████▀▀▀                          ▄▀
       ▀▀▀`

func withWelcomeLogo(t *testing.T, m *OS, logo string) {
	t.Helper()
	cfg := config.DefaultConfig()
	cfg.Appearance.WelcomeLogo = logo
	m.UserConfig = cfg
	config.ApplyAppearanceConfig(cfg, &m.Settings)
}

// TestWelcomeLogoReplacesTheBuiltInArt checks a set logo draws in place of the
// TUIOS mark, and an empty setting keeps the built-in art byte for byte.
func TestWelcomeLogoReplacesTheBuiltInArt(t *testing.T) {
	m := newNarrowOS(t, 100, 40)
	withWelcomeLogo(t, m, markerLogo)

	box := m.welcomeBox(m.ViewContentWidth(), m.ViewUsableHeight())
	if !strings.Contains(box, "▄▄▄▄▄▀") {
		t.Errorf("the custom logo did not draw:\n%s", box)
	}
	if strings.Contains(box, "████████╗") {
		t.Errorf("the built-in art drew in place of the logo:\n%s", box)
	}

	empty := newNarrowOS(t, 100, 40)
	emptyBox := empty.welcomeBox(empty.ViewContentWidth(), empty.ViewUsableHeight())
	firstBuiltIn := strings.Split(builtInWelcomeArt, "\n")[0]
	if !strings.Contains(emptyBox, firstBuiltIn) {
		t.Errorf("the default splash lost the built-in art:\n%s", emptyBox)
	}
}

// TestWelcomeLogoFallsBackWhenTooWide checks art wider than the content
// region falls back to the word TUIOS rather than clipping. With the old
// fixed 38-column check restored, this 56-column logo would still draw.
func TestWelcomeLogoFallsBackWhenTooWide(t *testing.T) {
	m := newNarrowOS(t, 60, 30)
	withWelcomeLogo(t, m, markerLogo)

	box := m.welcomeBox(m.ViewContentWidth(), m.ViewUsableHeight())
	if !strings.Contains(box, "TUIOS") {
		t.Errorf("the word TUIOS did not replace the too-wide logo:\n%s", box)
	}
	if strings.Contains(box, "▄▄▄▄▄▀") {
		t.Errorf("the too-wide logo clipped into the splash:\n%s", box)
	}
}

// TestWelcomeLogoFallsBackWhenTooTall checks art taller than the content
// region falls back to the word TUIOS as well.
func TestWelcomeLogoFallsBackWhenTooTall(t *testing.T) {
	tallLogo := strings.Repeat("XXXXXXXXXX\n", 29) + "XXXXXXXXXX"
	m := newNarrowOS(t, 100, 24)
	withWelcomeLogo(t, m, tallLogo)

	box := m.welcomeBox(m.ViewContentWidth(), m.ViewUsableHeight())
	if !strings.Contains(box, "TUIOS") {
		t.Errorf("the word TUIOS did not replace the too-tall logo:\n%s", box)
	}
}

// TestWelcomeLogoChangeRedrawsTheSplash holds the logo in the welcome box's
// cache key: with the logo dropped from welcomeKey, a config reload that
// swaps the art keeps serving the box drawn for the old one.
func TestWelcomeLogoChangeRedrawsTheSplash(t *testing.T) {
	m := newNarrowOS(t, 100, 40)
	withWelcomeLogo(t, m, "▚▚▚▚▚")

	if layers := m.renderOverlays(); len(layers) == 0 {
		t.Fatal("the first render drew nothing")
	}
	boxA := m.welcome.box
	if !strings.Contains(boxA, "▚▚▚▚▚") {
		t.Errorf("the first logo did not draw:\n%s", boxA)
	}

	withWelcomeLogo(t, m, "▞▞▞▞▞")
	if layers := m.renderOverlays(); len(layers) == 0 {
		t.Fatal("the second render drew nothing")
	}
	boxB := m.welcome.box
	if strings.Contains(boxB, "▚▚▚▚▚") {
		t.Fatal("the splash still serves the box cached for the old logo")
	}
	if !strings.Contains(boxB, "▞▞▞▞▞") {
		t.Errorf("the new logo did not draw:\n%s", boxB)
	}
}
