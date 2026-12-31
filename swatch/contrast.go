package swatch

import (
	"image/color"
	"math"
	"sync"
)

// Linearize turns an sRGB channel in 0..1 into linear light.
func Linearize(c float64) float64 {
	if c <= 0.03928 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

// Delinearize turns linear light in 0..1 back into an sRGB channel.
func Delinearize(c float64) float64 {
	if c <= 0.0031308 {
		return c * 12.92
	}
	return 1.055*math.Pow(c, 1/2.4) - 0.055
}

const linearSteps = 4096

type transferTables struct {
	toLinear [256]float64
	toSRGB   [linearSteps + 1]float64
}

var (
	transferOnce sync.Once
	transferVal  *transferTables
)

func transfer() *transferTables {
	transferOnce.Do(func() {

		t := new(transferTables)
		for i := range t.toLinear {
			t.toLinear[i] = Linearize(float64(i) / 255)
		}
		for i := range t.toSRGB {
			t.toSRGB[i] = Delinearize(float64(i) / linearSteps)
		}
		transferVal = t
		return
	})
	return transferVal
}

// LinearChannel is Linearize for a 16-bit channel as color.Color.RGBA returns
// it. An 8-bit channel reads from a table.
func LinearChannel(v uint32) float64 {
	if hi := v >> 8; v == hi*0x101 {
		return transfer().toLinear[hi]
	}
	return Linearize(float64(v) / 65535)
}

// EncodeLinear turns linear light into an 8-bit sRGB channel, clamped to
// 0..255.
func EncodeLinear(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 1 {
		return 255
	}
	t := &transfer().toSRGB
	x := v * linearSteps
	i := int(x)
	f := x - float64(i)
	s := t[i]*(1-f) + t[min(i+1, linearSteps)]*f
	return uint8(math.Round(s * 255))
}

// Luminance is the WCAG 2.1 relative luminance of c: 0 for black, 1 for
// white, measured in linear light.
func Luminance(c color.Color) float64 {
	r, g, b, _ := c.RGBA()
	return 0.2126*LinearChannel(r) + 0.7152*LinearChannel(g) + 0.0722*LinearChannel(b)
}

// Contrast is the WCAG 2.1 contrast ratio of two colours: 1 for a pair that
// are the same, 21 for black against white.
func Contrast(a, b color.Color) float64 {
	la, lb := Luminance(a), Luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// MidGrey is the luminance of the sRGB grey halfway between black and white.
// A ground above it is light.
var MidGrey = Linearize(0.5)

// IsLight reports whether c is lighter than the sRGB mid grey.
func IsLight(c color.Color) bool {
	return Luminance(c) > MidGrey
}

// OKLab is a colour in the OKLab space: L is lightness in 0..1, A and B are
// the green-red and blue-yellow axes.
type OKLab struct{ L, A, B float64 }

// ToOKLab converts c to OKLab.
func ToOKLab(c color.Color) OKLab {
	r16, g16, b16, _ := c.RGBA()
	r, g, b := LinearChannel(r16), LinearChannel(g16), LinearChannel(b16)
	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	m := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	s := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	return OKLab{
		L: 0.2104542553*l + 0.7936177850*m - 0.0040720468*s,
		A: 1.9779984951*l - 2.4285922050*m + 0.4505937099*s,
		B: 0.0259040371*l + 0.7827717662*m - 0.8086757660*s,
	}
}

func (c OKLab) linear() (r, g, b float64) {
	l := c.L + 0.3963377774*c.A + 0.2158037573*c.B
	m := c.L - 0.1055613458*c.A - 0.0638541728*c.B
	s := c.L - 0.0894841775*c.A - 1.2914855480*c.B
	l, m, s = l*l*l, m*m*m, s*s*s
	return +4.0767416621*l - 3.3077115913*m + 0.2309699292*s,
		-1.2684380046*l + 2.6097574011*m - 0.3413193965*s,
		-0.0041960863*l - 0.7034186147*m + 1.7076147010*s
}

// RGBA converts c to the nearest 8-bit sRGB colour, clamping each channel.
func (c OKLab) RGBA() color.RGBA {
	r, g, b := c.linear()
	return color.RGBA{R: EncodeLinear(r), G: EncodeLinear(g), B: EncodeLinear(b), A: 0xFF}
}

// InGamut reports whether sRGB holds c without clamping a channel.
func (c OKLab) InGamut() bool {
	r, g, b := c.linear()
	const eps = 1e-4
	for _, v := range [3]float64{r, g, b} {
		if v < -eps || v > 1+eps {
			return false
		}
	}
	return true
}

// Mix blends a toward b by t in 0..1, in OKLab, and rounds to the nearest
// 8-bit colour.
func Mix(a, b color.Color, t float64) color.RGBA {
	if t <= 0 {
		return rgba8(a)
	}
	if t >= 1 {
		return rgba8(b)
	}
	x, y := ToOKLab(a), ToOKLab(b)
	return OKLab{
		L: x.L + (y.L-x.L)*t,
		A: x.A + (y.A-x.A)*t,
		B: x.B + (y.B-x.B)*t,
	}.RGBA()
}

func rgba8(c color.Color) color.RGBA {
	r, g, b, _ := c.RGBA()
	return color.RGBA{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8), A: 0xFF}
}
