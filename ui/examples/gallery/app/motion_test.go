package app

import (
	"math"
	"testing"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui/token"
	"tuios.dev/ui/uitest"
)

// TestPresenceMotionSmooth plays the Presence card in and out at the full
// and basic motion levels, every frame at 60 frames a second, and bounds how
// much of the whole change one frame carries. A part that pops puts most of
// its change in one frame: a fill that never fades and goes in one cut, or a
// slow tail that ends in a jump. Once the motion ends, nothing asks for a
// frame.
func TestPresenceMotionSmooth(t *testing.T) {
	for _, lv := range []struct {
		name    string
		keys    []string
		largest float64
		last    float64
	}{
		{"full", nil, 0.40, 0.20},
		{"basic", []string{"m"}, 0.30, 0.20},
	} {
		for _, theme := range []string{"tokyonight", "light"} {
			ti := ThemeIndex(theme)
			m := New(132, 40)
			m.Show(PageIndex("motion"), ti, 0)
			h := uitest.New(m.UI(), 132, 40, Fitted(ti, 0))
			h.Now = ShotTime
			h.Draw()
			if len(lv.keys) > 0 {
				h.Press(lv.keys...)
			}
			h.Advance(2 * time.Second)
			x0, y0, ok := h.Find("Hidden")
			x1, _, ok1 := h.Find("p shows and hides")
			if !ok || !ok1 {
				t.Fatalf("%s %s: no Presence card on screen", lv.name, theme)
			}
			area := cell.Rect{X: x0 - 1, Y: y0 + 1, W: x1 + len("p shows and hides") - x0 + 2, H: 12}
			for _, phase := range []string{"enter", "exit"} {
				frames := [][]float64{light(h, area)}
				h.Press("p")
				frames = append(frames, light(h, area))
				for range 40 {
					h.Advance(time.Second / 60)
					frames = append(frames, light(h, area))
				}
				largest, last, moving := jumps(frames)
				if moving < 4 {
					t.Errorf("%s %s %s: moves in %d frames, want a motion", lv.name, theme, phase, moving)
				}
				if largest > lv.largest {
					t.Errorf("%s %s %s: one frame carries %.2f of the change, want at most %.2f", lv.name, theme, phase, largest, lv.largest)
				}
				if last > lv.last {
					t.Errorf("%s %s %s: the last frame carries %.2f of the change, want at most %.2f", lv.name, theme, phase, last, lv.last)
				}
				if _, ok := h.Animating(); ok {
					t.Errorf("%s %s %s: still asks for frames after the motion", lv.name, theme, phase)
				}
			}
		}
	}
}

// light is the lightness of every cell in r: its ground, and its ink where
// it shows a glyph.
func light(h *uitest.Host, r cell.Rect) []float64 {
	th := h.Frame.Theme
	ground := th.Shown(token.Default)
	ink := th.Shown(th.Ink(token.Canvas, 0).Fg.Color)
	out := make([]float64, 0, 2*r.W*r.H)
	for y := r.Y; y < r.Y+r.H; y++ {
		for x := r.X; x < r.X+r.W; x++ {
			c := h.Cell(x, y)
			bg, fg := ground, ink
			if c.Style.Bg != cell.Default {
				bg = th.Shown(token.Color(c.Style.Bg))
			}
			if c.Style.Fg != cell.Default {
				fg = th.Shown(token.Color(c.Style.Fg))
			}
			g := lum(bg)
			if c.Text != " " && c.Text != "" {
				g = lum(fg)
			}
			out = append(out, lum(bg), g)
		}
	}
	return out
}

func lum(c token.RGB) float64 { return c.Lab().L }

// jumps returns the share of the whole change that the largest frame and
// the last changing frame carry, and how many frames change.
func jumps(frames [][]float64) (largest, last float64, moving int) {
	total, top, end := 0.0, 0.0, 0.0
	for i := 1; i < len(frames); i++ {
		d := 0.0
		for k := range frames[i] {
			d += math.Abs(frames[i][k] - frames[i-1][k])
		}
		if d > 0 {
			moving++
			end = d
		}
		total += d
		top = max(top, d)
	}
	if total == 0 {
		return 0, 0, 0
	}
	return top / total, end / total, moving
}
