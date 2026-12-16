package chromekit

import (
	"image/color"
	"math"

	"tuios.dev/swatch"
)

type lab struct{ l, a, b float64 }

func toLab(c color.Color) lab {
	v := swatch.ToOKLab(c)
	return lab{v.L, v.A, v.B}
}

func (c lab) rgba() color.RGBA {
	return swatch.OKLab{L: c.l, A: c.a, B: c.b}.RGBA()
}

// Distance is how far apart two colours sit in OKLab, the same space the
// package blends in. A pair under 0.05 is hard to tell apart in one cell.
func Distance(a, b color.Color) float64 {
	x, y := toLab(a), toLab(b)
	return math.Sqrt((x.l-y.l)*(x.l-y.l) + (x.a-y.a)*(x.a-y.a) + (x.b-y.b)*(x.b-y.b))
}

func okChroma(c color.Color) float64 {
	v := toLab(c)
	return math.Hypot(v.a, v.b)
}

// Chroma is c's chroma in OKLab: 0 for a grey, about 0.3 for the most
// saturated sRGB colours.
func Chroma(c color.Color) float64 { return okChroma(c) }

// MixColors blends a toward b by t in 0..1, in OKLab. t at 0 is a, t at 1 is
// b, and the result is rounded to the nearest 8-bit colour.
func MixColors(a, b color.Color, t float64) color.Color {
	return mixLab(a, b, t)
}

func mixLab(a, b color.Color, t float64) color.RGBA {
	return swatch.Mix(a, b, t)
}

// FixLightness moves c's OKLab lightness, and only its lightness, until c
// clears floor against bg. Hue and chroma stay, so a fixed red is a lighter or
// darker red, not a pink. Both directions are tried and the smaller move that
// clears wins. Contrast is measured on the colours the depth shows, so at 256
// colours the palette entries clear the floor. A colour that already clears
// comes back as it is. When no lightness clears it, a saturated colour that
// cannot get light or dark enough, chroma goes too, as little as clears.
func FixLightness(c, bg color.Color, floor float64) color.Color {
	ground := Shown(bg)
	ratio := func(x color.Color) float64 { return ContrastRatio(Shown(x), ground) }
	if ratio(c) >= floor {
		return c
	}
	start := toLab(c)
	var best color.Color
	bestMove, bestRatio := math.Inf(1), 0.0
	for _, step := range []float64{0.005, -0.005} {
		l := start
		for {
			l.l = math.Max(0, math.Min(1, l.l+step))
			out := l.rgba()
			r, move := ratio(out), math.Abs(l.l-start.l)
			if r >= floor {
				if move < bestMove {
					best, bestMove, bestRatio = out, move, r
				}
				break
			}
			if l.l == 0 || l.l == 1 {
				if math.IsInf(bestMove, 1) && r > bestRatio {
					best, bestRatio = out, r
				}
				break
			}
		}
	}
	if !math.IsInf(bestMove, 1) {
		return best
	}
	for k := 1; k <= 20; k++ {
		for _, end := range []float64{1, 0} {
			l := lab{end, start.a * float64(20-k) / 20, start.b * float64(20-k) / 20}
			if out := l.rgba(); ratio(out) >= floor {
				return out
			}
		}
	}
	return best
}

func (c lab) inGamut() bool {
	return swatch.OKLab{L: c.l, A: c.a, B: c.b}.InGamut()
}

// Vivid is c's hue at OKLab lightness l with the most chroma sRGB holds there,
// up to maxChroma. Unlike WithLightness it never clamps a channel, so the
// result sits at l. A grey stays a grey.
func Vivid(c color.Color, l, maxChroma float64) color.Color {
	v := toLab(c)
	v.l = math.Max(0, math.Min(1, l))
	ch := math.Hypot(v.a, v.b)
	if ch < 1e-4 {
		v.a, v.b = 0, 0
		return v.rgba()
	}
	ua, ub := v.a/ch, v.b/ch
	lo, hi := 0.0, maxChroma
	if (lab{v.l, ua * hi, ub * hi}).inGamut() {
		lo = hi
	} else {
		for range 20 {
			mid := (lo + hi) / 2
			if (lab{v.l, ua * mid, ub * mid}).inGamut() {
				lo = mid
			} else {
				hi = mid
			}
		}
	}
	return lab{v.l, ua * lo, ub * lo}.rgba()
}

// Desaturate takes t of c's chroma away in OKLab, with lightness and hue kept.
// t at 0 is c, t at 1 is the grey of the same lightness.
func Desaturate(c color.Color, t float64) color.Color {
	v := toLab(c)
	k := 1 - math.Max(0, math.Min(1, t))
	v.a, v.b = v.a*k, v.b*k
	return v.rgba()
}

// Lightness is c's OKLab lightness, 0 for black and 1 for white.
func Lightness(c color.Color) float64 { return toLab(c).l }

// WithLightness is c with its OKLab lightness set to l and its hue and chroma
// kept. A colour the sRGB gamut cannot hold at l is clamped per channel, so a
// caller that cares measures Lightness of the result.
func WithLightness(c color.Color, l float64) color.Color {
	v := toLab(c)
	v.l = math.Max(0, math.Min(1, l))
	return v.rgba()
}
