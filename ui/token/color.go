package token

import (
	"image/color"
	"math"
)

// RGB is an sRGB colour, 8 bits a channel.
type RGB struct{ R, G, B uint8 }

// RGBA makes RGB a color.Color. It is always opaque.
func (c RGB) RGBA() (r, g, b, a uint32) {
	r, g, b = uint32(c.R), uint32(c.G), uint32(c.B)
	return r<<8 | r, g<<8 | g, b<<8 | b, 0xffff
}

// RGBOf converts any color.Color to RGB, dropping alpha.
func RGBOf(c color.Color) RGB {
	if v, ok := c.(RGB); ok {
		return v
	}
	r, g, b, _ := c.RGBA()
	return RGB{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8)} // #nosec G115 -- r, g and b are 16-bit.
}

// ParseHex reads #rrggbb or #rgb, in either case.
func ParseHex(s string) (RGB, bool) {
	if len(s) == 0 || s[0] != '#' {
		return RGB{}, false
	}
	s = s[1:]
	var v [6]uint8
	switch len(s) {
	case 6:
		for i := range 6 {
			d, ok := unhex(s[i])
			if !ok {
				return RGB{}, false
			}
			v[i] = d
		}
	case 3:
		for i := range 3 {
			d, ok := unhex(s[i])
			if !ok {
				return RGB{}, false
			}
			v[2*i], v[2*i+1] = d, d
		}
	default:
		return RGB{}, false
	}
	return RGB{v[0]<<4 | v[1], v[2]<<4 | v[3], v[4]<<4 | v[5]}, true
}

// Hex is ParseHex for literals: it panics on a malformed string.
func Hex(s string) RGB {
	c, ok := ParseHex(s)
	if !ok {
		panic("token: bad hex colour " + s)
	}
	return c
}

func unhex(c byte) (uint8, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

// String spells c as #rrggbb.
func (c RGB) String() string {
	const digits = "0123456789abcdef"
	return string([]byte{'#', digits[c.R>>4], digits[c.R&15], digits[c.G>>4], digits[c.G&15], digits[c.B>>4], digits[c.B&15]})
}

// Lab is a colour in OKLab. L runs from 0 (black) to 1 (white).
type Lab struct{ L, A, B float64 }

var linTable = func() (t [256]float64) {
	for i := range t {
		c := float64(i) / 255
		if c <= 0.04045 {
			t[i] = c / 12.92
		} else {
			t[i] = math.Pow((c+0.055)/1.055, 2.4)
		}
	}
	return
}()

func encode(v float64) uint8 {
	v = max(0, min(1, v))
	if v <= 0.0031308 {
		v *= 12.92
	} else {
		v = 1.055*math.Pow(v, 1/2.4) - 0.055
	}
	return uint8(math.Round(v * 255)) // #nosec G115 -- v is within [0, 1].
}

// Lab converts c to OKLab.
func (c RGB) Lab() Lab {
	r, g, b := linTable[c.R], linTable[c.G], linTable[c.B]
	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	m := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	s := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	return Lab{
		0.2104542553*l + 0.7936177850*m - 0.0040720468*s,
		1.9779984951*l - 2.4285922050*m + 0.4505937099*s,
		0.0259040371*l + 0.7827717662*m - 0.8086757660*s,
	}
}

func (c Lab) linear() (r, g, b float64) {
	l := c.L + 0.3963377774*c.A + 0.2158037573*c.B
	m := c.L - 0.1055613458*c.A - 0.0638541728*c.B
	s := c.L - 0.0894841775*c.A - 1.2914855480*c.B
	l, m, s = l*l*l, m*m*m, s*s*s
	return 4.0767416621*l - 3.3077115913*m + 0.2309699292*s,
		-1.2684380046*l + 2.6097574011*m - 0.3413193965*s,
		-0.0041960863*l - 0.7034186147*m + 1.7076147010*s
}

func (c Lab) inGamut() bool {
	r, g, b := c.linear()
	const e = 1e-4
	return r >= -e && r <= 1+e && g >= -e && g <= 1+e && b >= -e && b <= 1+e
}

// RGB maps c to sRGB. A colour outside sRGB keeps its lightness and hue and
// loses chroma until it fits.
func (c Lab) RGB() RGB {
	r, g, b := c.gamut().linear()
	return RGB{encode(r), encode(g), encode(b)}
}

func (c Lab) gamut() Lab {
	c.L = max(0, min(1, c.L))
	if c.inGamut() {
		return c
	}
	lo, hi := 0.0, 1.0
	for range 20 {
		mid := (lo + hi) / 2
		if (Lab{c.L, c.A * mid, c.B * mid}).inGamut() {
			lo = mid
		} else {
			hi = mid
		}
	}
	c.A, c.B = c.A*lo, c.B*lo
	return c
}

func (c Lab) luminance() float64 {
	r, g, b := c.gamut().linear()
	return 0.2126*max(0, min(1, r)) + 0.7152*max(0, min(1, g)) + 0.0722*max(0, min(1, b))
}

func ratio(x, y float64) float64 {
	if x < y {
		x, y = y, x
	}
	return (x + 0.05) / (y + 0.05)
}

// Chroma is the distance of c from the neutral axis.
func (c Lab) Chroma() float64 { return math.Hypot(c.A, c.B) }

// Hue is the hue angle of c in degrees, 0 to 360.
func (c Lab) Hue() float64 {
	h := math.Atan2(c.B, c.A) * 180 / math.Pi
	if h < 0 {
		h += 360
	}
	return h
}

// LCh builds an OKLab colour from lightness, chroma and hue in degrees.
func LCh(l, c, h float64) Lab {
	r := h * math.Pi / 180
	return Lab{l, c * math.Cos(r), c * math.Sin(r)}
}

// Luminance is the WCAG 2 relative luminance of c.
func Luminance(c RGB) float64 {
	return 0.2126*linTable[c.R] + 0.7152*linTable[c.G] + 0.0722*linTable[c.B]
}

// Contrast is the WCAG 2 contrast ratio of a and b, 1 to 21.
func Contrast(a, b RGB) float64 { return ratio(Luminance(a), Luminance(b)) }

// Mix goes t of the way from a to b in OKLab.
func Mix(a, b RGB, t float64) RGB {
	if t <= 0 {
		return a
	}
	if t >= 1 {
		return b
	}
	p, q := a.Lab(), b.Lab()
	return Lab{p.L + (q.L-p.L)*t, p.A + (q.A-p.A)*t, p.B + (q.B-p.B)*t}.RGB()
}

func dist2(a, b Lab) float64 {
	dl, da, db := a.L-b.L, a.A-b.A, a.B-b.B
	return dl*dl + da*da + db*db
}

func hueDist(a, b Lab) float64 {
	ac, bc := a.Chroma(), b.Chroma()
	dl, dc := a.L-b.L, ac-bc
	dh2 := max(dist2(Lab{0, a.A, a.B}, Lab{0, b.A, b.B})-dc*dc, 0)
	return dl*dl + dc*dc + 4*dh2
}
