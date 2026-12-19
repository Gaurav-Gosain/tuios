package cellconv

import (
	"image/color"
	"math/rand"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/cell"
)

func randomStyle(rng *rand.Rand) uv.Style {
	pick := func() color.Color {
		switch rng.Intn(5) {
		case 0:
			return nil
		case 1:
			return ansi.BasicColor(rng.Intn(16))
		case 2:
			return ansi.IndexedColor(rng.Intn(256))
		default:
			return ansi.RGBColor{R: uint8(rng.Intn(256)), G: uint8(rng.Intn(256)), B: uint8(rng.Intn(256))}
		}
	}
	var s uv.Style
	if rng.Intn(3) > 0 {
		s.Fg = pick()
	}
	if rng.Intn(3) > 0 {
		s.Bg = pick()
	}
	if rng.Intn(6) == 0 {
		s.UnderlineColor = pick()
	}
	if rng.Intn(4) == 0 {
		s.Underline = uv.Underline(rng.Intn(6))
	}
	if rng.Intn(3) == 0 {
		s.Attrs = uint8(rng.Intn(256))
	}
	return s
}

func toCell(s *uv.Style) cell.Style {
	return cell.Style{
		Fg: Color(s.Fg), Bg: Color(s.Bg), Ul: Color(s.UnderlineColor),
		Attrs: cell.Attr(s.Attrs), Underline: cell.Underline(s.Underline),
	}
}

func rgbaTie(a, b color.Color) bool {
	if a == nil || b == nil || Color(a) == Color(b) {
		return false
	}
	ar, ag, ab, aa := a.RGBA()
	br, bg, bb, ba := b.RGBA()
	return ar == br && ag == bg && ab == bb && aa == ba
}

// TestStyleDiffMatchesUltraviolet holds StyleDiff to Ultraviolet's bytes over
// random pairs of styles.
func TestStyleDiffMatchesUltraviolet(t *testing.T) {
	rng := rand.New(rand.NewSource(5))
	for round := range 5000 {
		a, b := randomStyle(rng), randomStyle(rng)
		if rgbaTie(a.Fg, b.Fg) || rgbaTie(a.Bg, b.Bg) || rgbaTie(a.UnderlineColor, b.UnderlineColor) {
			continue
		}
		ca, cb := toCell(&a), toCell(&b)
		if got, want := StyleDiff(&ca, &cb), uv.StyleDiff(&a, &b); got != want {
			t.Fatalf("round %d: %+v to %+v: got %q, want %q", round, a, b, got, want)
		}
	}
}

// TestRendererMemoIsExact: a transition seen twice gives the same bytes as
// one seen once, and a full memo starts over instead of growing.
func TestRendererMemoIsExact(t *testing.T) {
	var r Renderer
	a := cell.Style{Fg: Color(ansi.Red)}
	b := cell.Style{Fg: Color(ansi.Blue), Attrs: cell.Bold}
	first := r.diff(&a, &b)
	if first != StyleDiff(&a, &b) {
		t.Fatalf("diff %q, want %q", first, StyleDiff(&a, &b))
	}
	if again := r.diff(&a, &b); again != first {
		t.Fatalf("memoised diff %q, want %q", again, first)
	}
	for i := range maxDiffMemo + 10 {
		s := cell.Style{Fg: Color(ansi.IndexedColor(i % 256)), Attrs: cell.Attr(i / 256)}
		r.diff(&a, &s)
	}
	if len(r.diffs) > maxDiffMemo {
		t.Fatalf("memo grew to %d entries", len(r.diffs))
	}
}
