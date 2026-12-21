package overlay

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/kitlook"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/ui"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/token"
)

// Hint is one key/label pair shown in a panel footer. Priority says what a
// strip too narrow for every hint gives up first (see fitHints).
type Hint struct {
	Key      string
	Label    string
	Priority HintPriority
}

// FieldGround is the fill of a panel's sunken field and of its footer band.
func FieldGround(pal chromekit.Palette) color.Color { return pal.Panel }

// MinPanelWidth is the narrowest inner content width a panel is asked to lay
// itself out at. Below this the rows have nowhere to put a marker and a label,
// so a screen this narrow gets a panel as wide as the screen and nothing more.
const MinPanelWidth = 12

// FitWidth returns the inner content width for a panel that would prefer
// preferred columns on a screen screenW columns wide. A panel is Width plus
// twice its padding cells across, so anything wider than the screen minus that
// padding draws
// outside the screen with its right-hand side simply missing. Callers pass the
// width they want and get the width they can have.
func FitWidth(preferred, screenW int) int {
	if screenW <= 0 {
		return preferred
	}
	avail := screenW - 2*sidePad()
	if avail < preferred {
		preferred = avail
	}
	return max(preferred, 1)
}

func chipKeys() bool {
	switch chromekit.CurrentLook().Keys {
	case token.KeysText:
		return false
	case token.KeysChips:
		return filled()
	}
	return filled() && !chromekit.FramePanels()
}

func hintWidth(h Hint) int {
	w := lipgloss.Width(hintKey(h.Key))
	if chipKeys() {
		w += 2
	}
	if h.Label != "" {
		w += 1 + lipgloss.Width(h.Label)
	}
	return w
}

func renderHints(f fittedHints, sep int, bg color.Color, pal chromekit.Palette) (string, int) {
	w := hintsWidth(f.Hints, sep, f.Truncated)
	if chipKeys() {
		return kitlook.Inline(pal, bg, UseNerdFonts(), w, func(fr *ui.Frame) {
			x := 0
			for i, h := range f.Hints {
				if i > 0 {
					x += sep
				}
				if h.Label == "" {
					x += kit.Kbd(fr, x, 0, hintKey(h.Key))
				} else {
					x += kit.DrawHint(fr, x, 0, kit.Hint{Key: hintKey(h.Key), Label: h.Label})
				}
			}
			if f.Truncated {
				if len(f.Hints) > 0 {
					x += sep
				}
				fr.Text(x, 0, chromekit.Ellipsis(), fr.Style(ui.SlotOf("hint"), 0), w-x)
			}
		}), w
	}
	keyStyle := Style(bg).Foreground(chromekit.Readable(pal.AccentBright, bg)).Bold(true)
	labelStyle := Style(bg).Foreground(pal.FgDim)
	gap := labelStyle.Render(strings.Repeat(" ", sep))
	var b strings.Builder
	for i, h := range f.Hints {
		if i > 0 {
			b.WriteString(gap)
		}
		b.WriteString(keyStyle.Render(hintKey(h.Key)))
		if h.Label != "" {
			b.WriteString(labelStyle.Render(" " + h.Label))
		}
	}
	if f.Truncated {
		if len(f.Hints) > 0 {
			b.WriteString(gap)
		}
		b.WriteString(labelStyle.Render(chromekit.Ellipsis()))
	}
	return b.String(), w
}

// FrameBlock gives a block the panel frame when the palette asks for one
// (Palette.Framed): rows is the block, each totalW cells
// wide with at least one blank cell of padding on every side, and the frame
// takes that outermost cell, so the block keeps its size. On a palette that
// needs no frame the rows come back as they are.
func FrameBlock(rows []string, totalW int, bg color.Color, pal chromekit.Palette) []string {
	if !pal.Framed || len(rows) < 2 || totalW < 2 {
		return rows
	}
	tl, tr, bl, br, h, v := PanelFrame(pal)
	edge := Style(bg).Foreground(pal.FrameInk(pal.Edge))
	side := edge.Render(v)
	out := make([]string, len(rows))
	out[0] = edge.Render(tl + strings.Repeat(h, totalW-2) + tr)
	for i := 1; i < len(rows)-1; i++ {
		out[i] = side + chromekit.Fill(ansi.Cut(rows[i], 1, totalW-1), totalW-2, bg) + side
	}
	out[len(rows)-1] = edge.Render(bl + strings.Repeat(h, totalW-2) + br)
	return out
}
