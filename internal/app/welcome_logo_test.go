package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/charmbracelet/x/ansi"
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

func welcomeBoxLines(m *OS, w, h int) []string {
	return strings.Split(ansi.Strip(m.welcomeBox(w, h)), "\n")
}

func colOf(line, sub string) int {
	before, _, ok := strings.Cut(line, sub)
	if !ok {
		return -1
	}
	return ansi.StringWidth(before)
}

// TestWelcomeLogoKeepsTheFirstLineIndent checks the first art line keeps its
// leading spaces, and that only blank first and last lines are dropped.
func TestWelcomeLogoKeepsTheFirstLineIndent(t *testing.T) {
	m := newNarrowOS(t, 100, 40)
	w, h := m.ViewContentWidth(), m.ViewUsableHeight()
	withWelcomeLogo(t, m, markerLogo)

	lines := welcomeBoxLines(m, w, h)
	top := rowWith(lines, "▄▄▄▄▄▀")
	if top < 0 || rowWith(lines, "▄▄▄▄███████▀▀") != top+1 {
		t.Fatalf("the logo's first two lines are not on adjacent rows:\n%s", strings.Join(lines, "\n"))
	}
	if got := colOf(lines[top], "▄▄▄▄▄▀") - colOf(lines[top+1], "▄▄▄▄███████▀▀"); got != 10 {
		t.Errorf("the first line starts %d columns right of the second, want 10:\n%s", got, strings.Join(lines, "\n"))
	}

	withWelcomeLogo(t, m, "  AB\nCD")
	want := m.welcomeBox(w, h)
	plain := strings.Split(ansi.Strip(want), "\n")
	ab := rowWith(plain, "AB")
	if ab < 0 || ab+1 >= len(plain) || colOf(plain[ab], "AB")-colOf(plain[ab+1], "CD") != 2 {
		t.Errorf("the indented first line lost its two spaces:\n%s", strings.Join(plain, "\n"))
	}
	for _, logo := range []string{"\n  AB\nCD\n", "   \n\t\n  AB\nCD\n  \n", "  AB\r\nCD\r\n"} {
		withWelcomeLogo(t, m, logo)
		if got := m.welcomeBox(w, h); got != want {
			t.Errorf("logo %q did not draw like %q:\n%s", logo, "  AB\nCD", ansi.Strip(got))
		}
	}
}

// TestWelcomeLogoDrawsWholeOrFallsBack checks that at every height the splash
// draws the whole art or the word TUIOS, never the hints alone, and that the
// art needs the same six rows under it as the built-in art.
func TestWelcomeLogoDrawsWholeOrFallsBack(t *testing.T) {
	m := newNarrowOS(t, 100, 40)
	withWelcomeLogo(t, m, "AAAA\nBBBB\nCCCC")
	for h := 6; h <= 20; h++ {
		lines := welcomeBoxLines(m, 100, h)
		a := rowWith(lines, "AAAA")
		whole := a >= 0 && a+2 < len(lines) &&
			colOf(lines[a+1], "BBBB") == colOf(lines[a], "AAAA") &&
			colOf(lines[a+2], "CCCC") == colOf(lines[a], "AAAA")
		fallback := rowWith(lines, "TUIOS") >= 0
		if whole == fallback {
			t.Errorf("height %d: art whole %v, TUIOS %v, want exactly one:\n%s", h, whole, fallback, strings.Join(lines, "\n"))
		}
		if wantArt := h-boxRows >= 3+6; whole != wantArt {
			t.Errorf("height %d: art whole %v, want %v", h, whole, wantArt)
		}
	}
}

// TestWelcomeLogoMeasuresTabsAsDrawn checks a tab counts as the four columns
// it draws as: the 34-column art fits a 40-column region whole and gives way
// to TUIOS at 39 columns instead of being clipped.
func TestWelcomeLogoMeasuresTabsAsDrawn(t *testing.T) {
	m := newNarrowOS(t, 100, 40)
	withWelcomeLogo(t, m, "▛\t\t\t\t\t\t\t\t▜")

	lines := welcomeBoxLines(m, 40, 30)
	r := rowWith(lines, "▛")
	if r < 0 || colOf(lines[r], "▜")-colOf(lines[r], "▛") != 33 {
		t.Errorf("the art did not draw whole with each tab as four columns:\n%s", strings.Join(lines, "\n"))
	}

	lines = welcomeBoxLines(m, 39, 30)
	if rowWith(lines, "TUIOS") < 0 || rowWith(lines, "▛") >= 0 || rowWith(lines, "▜") >= 0 {
		t.Errorf("the art too wide once its tabs draw did not give way to TUIOS:\n%s", strings.Join(lines, "\n"))
	}
}

// TestWelcomeLogoDropsEscapeSequences checks a control string or character in
// the art does not reach the host terminal, and that the text around it stays.
func TestWelcomeLogoDropsEscapeSequences(t *testing.T) {
	m := newNarrowOS(t, 100, 40)
	for _, seq := range []string{"\x1bPq1\x1b\\", "\x1b_Ga=d\x1b\\", "\x1bXsos\x1b\\", "\x1b^pm\x1b\\", "\x1b]2;t\x07", "\x1b[31m", "\a", "\x00", string(rune(0x9b))} {
		withWelcomeLogo(t, m, "AAAA")
		want := m.welcomeBox(100, 30)
		withWelcomeLogo(t, m, "AA"+seq+"AA")
		if got := m.welcomeBox(100, 30); got != want {
			t.Errorf("art with %q drew %q, want %q", seq, got, want)
		}
	}
	if got := welcomeLogoArt("AA\x1bPopen\nBB"); got != "AA\nBB" {
		t.Errorf("a control string left open drew %q, want the next line kept", got)
	}
}
