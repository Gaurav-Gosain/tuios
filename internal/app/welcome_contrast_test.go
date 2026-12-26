package app

import (
	"fmt"
	"image/color"
	"strings"
	"testing"
	"unicode"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

func welcomeHex(c color.Color) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("#%02X%02X%02X", r>>8, g>>8, b>>8)
}

// TestWelcomeReadsOnEveryTheme draws the first-start welcome screen on every
// built-in theme and measures each drawn cell against the ground it lands on.
// C64 names its background colour as its bright blue, the accent the logo and
// the choice titles were drawn in, so the logo and the titles vanished.
func TestWelcomeReadsOnEveryTheme(t *testing.T) {
	prev := theme.CurrentThemeID()
	t.Cleanup(func() { _ = theme.Initialize(prev) })

	for _, id := range theme.AvailableThemes() {
		if err := theme.Initialize(id); err != nil {
			t.Fatalf("theme %s: %v", id, err)
		}
		m := newNarrowOS(t, 120, 40)
		m.welcomeAsk = true
		checkWelcomeContrast(t, id, m, theme.RailGround())
	}
}

func TestWelcomeFollowsTheHostBackgroundWithoutATheme(t *testing.T) {
	prev := theme.CurrentThemeID()
	t.Cleanup(func() { _ = theme.Initialize(prev) })
	if err := theme.Initialize(theme.NoneID); err != nil {
		t.Fatal(err)
	}
	m := newNarrowOS(t, 80, 24)
	for _, ask := range []bool{true, false} {
		m.welcomeAsk = ask
		for _, bg := range []color.RGBA{{30, 30, 46, 255}, {239, 241, 245, 255}} {
			m.setHostBg(bg)
			checkWelcomeContrast(t, fmt.Sprintf("question=%v", ask), m, bg)
		}
	}
}

func checkWelcomeContrast(t *testing.T, id string, m *OS, ground color.Color) {
	t.Helper()
	layer := splashLayer(t, m)
	worst := map[string]float64{}
	for _, row := range strings.Split(layer.GetContent(), "\n") {
		w := ansi.StringWidth(row)
		if w == 0 {
			continue
		}
		buf := uv.NewScreenBuffer(w, 1)
		buf.Method = ansi.GraphemeWidth
		uv.NewStyledString(row).Draw(buf, uv.Rect(0, 0, w, 1))
		for x := range w {
			cell := buf.CellAt(x, 0)
			if cell == nil || strings.TrimSpace(cell.Content) == "" || cell.Style.Fg == nil {
				continue
			}
			bg := ground
			if cell.Style.Bg != nil {
				bg = cell.Style.Bg
			}
			kind, floor := "text", theme.ContrastFloor
			if r := []rune(cell.Content)[0]; !unicode.IsLetter(r) && !unicode.IsDigit(r) {
				kind, floor = "mark", theme.MarkFloor
			}
			got := theme.ContrastRatio(cell.Style.Fg, bg)
			if got < floor {
				if w, ok := worst[kind]; !ok || got < w {
					worst[kind] = got
					t.Errorf("%s: %s %q in %s on %s measures %.2f:1, under %.1f:1",
						id, kind, cell.Content, welcomeHex(cell.Style.Fg), welcomeHex(bg), got, floor)
				}
			}
		}
	}
}
