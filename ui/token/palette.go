package token

import "math"

// Color is a colour as the terminal is told it: its own default, one of the
// sixteen ANSI slots, a 256-colour index, or 24-bit RGB. The zero Color is
// the terminal's default, so an unset field writes no colour.
type Color uint32

// Kind says how a Color reaches the terminal.
type Kind uint8

const (
	// KindDefault is the terminal's own foreground or background.
	KindDefault Kind = iota
	// KindANSI is one of the sixteen slots the terminal paints from its palette.
	KindANSI
	// KindIndexed is an entry of the xterm 256-colour palette, 16 to 255.
	KindIndexed
	// KindRGB is a 24-bit colour.
	KindRGB
)

// Default is the terminal's own colour.
const Default Color = 0

// ANSI is slot i of the sixteen-colour palette. i is taken modulo 16.
func ANSI(i uint8) Color { return Color(KindANSI)<<24 | Color(i&15) }

// Indexed is entry i of the 256-colour palette. Entries below 16 are the ANSI
// slots and come back as ANSI(i).
func Indexed(i uint8) Color {
	if i < 16 {
		return ANSI(i)
	}
	return Color(KindIndexed)<<24 | Color(i)
}

// Truecolor is c as a 24-bit colour.
func Truecolor(c RGB) Color {
	return Color(KindRGB)<<24 | Color(c.R)<<16 | Color(c.G)<<8 | Color(c.B)
}

// Kind says how c reaches the terminal.
func (c Color) Kind() Kind { return Kind(c >> 24) } // #nosec G115 -- the kind is the top byte.

// Index is the slot or palette entry of an ANSI or Indexed colour.
func (c Color) Index() uint8 { return uint8(c) } // #nosec G115 -- the index is the low byte.

// RGB is the 24-bit value of a KindRGB colour.
func (c Color) RGB() (RGB, bool) {
	if c.Kind() != KindRGB {
		return RGB{}, false
	}
	return RGB{uint8(c >> 16), uint8(c >> 8), uint8(c)}, true // #nosec G115 -- each channel is one byte.
}

// String spells c for tests and debugging: "default", "ansi:N", "256:N" or #rrggbb.
func (c Color) String() string {
	switch c.Kind() {
	case KindANSI:
		return "ansi:" + itoa(int(c.Index()))
	case KindIndexed:
		return "256:" + itoa(int(c.Index()))
	case KindRGB:
		v, _ := c.RGB()
		return v.String()
	}
	return "default"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [4]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// Attr is a set of text attributes. At 16 colours and with no colour, states
// and status marks are drawn with these instead of fills.
type Attr uint8

const (
	Bold Attr = 1 << iota
	Faint
	Italic
	Underline
	Reverse
)

// XTerm is the xterm 256-colour palette, as a terminal with stock settings
// shows it. Slots 0 to 15 are the terminal's own and differ per theme.
var XTerm = func() (t [256]RGB) {
	copy(t[:], xtermANSI[:])
	lv := [6]uint8{0, 95, 135, 175, 215, 255}
	for i := range 216 {
		t[16+i] = RGB{lv[i/36], lv[(i/6)%6], lv[i%6]}
	}
	for i := range 24 {
		v := uint8(8 + 10*i) // #nosec G115 -- at most 238.
		t[232+i] = RGB{v, v, v}
	}
	return
}()

var xtermANSI = [16]RGB{
	{0, 0, 0}, {205, 0, 0}, {0, 205, 0}, {205, 205, 0}, {0, 0, 238}, {205, 0, 205}, {0, 205, 205}, {229, 229, 229},
	{127, 127, 127}, {255, 0, 0}, {0, 255, 0}, {255, 255, 0}, {92, 92, 255}, {255, 0, 255}, {0, 255, 255}, {255, 255, 255},
}

type entry struct {
	lab    Lab
	lum    float64
	c, hue float64
	idx    uint8
	grey   bool
}

func hueDistTo(v Lab, vc float64, e *entry) float64 {
	dl, dc := v.L-e.lab.L, vc-e.c
	da, db := v.A-e.lab.A, v.B-e.lab.B
	dh2 := max(da*da+db*db-dc*dc, 0)
	return dl*dl + dc*dc + 4*dh2
}

func hueGapTo(h float64, e *entry) float64 {
	d := math.Abs(h - e.hue)
	if d > 180 {
		d = 360 - d
	}
	return d
}

var cube = func() (t [240]entry) {
	for i := range t {
		idx := uint8(16 + i) // #nosec G115 -- at most 255.
		c := XTerm[idx]
		v := c.Lab()
		t[i] = entry{lab: v, lum: Luminance(c), c: v.Chroma(), hue: v.Hue(), idx: idx, grey: greyEntry(int(idx))}
	}
	return
}()

var greys = func() []entry {
	out := []entry{cube[0]}
	for i := 232; i < 256; i++ {
		out = append(out, cube[i-16])
	}
	out = append(out, cube[231-16])
	return out
}()

func greyEntry(i int) bool {
	if i >= 232 {
		return true
	}
	if i < 16 {
		return false
	}
	j := i - 16
	return j/36 == (j/6)%6 && (j/6)%6 == j%6
}

const (
	greyChroma = 0.035
	tintChroma = 0.06
)

// To256 places c on the 256-colour palette: a colour with little chroma goes
// to the grey ramp by luminance, anything else to the cube entry nearest in
// hue. A faintly tinted colour takes the grey when the grey is closer, so a
// blue-grey never turns navy.
func To256(c RGB) uint8 {
	v := c.Lab()
	ch := v.Chroma()
	if ch < greyChroma {
		return nearestGrey(c)
	}
	best, bd := uint8(16), math.Inf(1)
	for i := range 216 {
		e := &cube[i]
		if e.grey {
			continue
		}
		if d := hueDistTo(v, ch, e); d < bd {
			best, bd = e.idx, d
		}
	}
	if ch < tintChroma {
		if g := nearestGrey(c); dist2(v, cube[g-16].lab) < dist2(v, cube[best-16].lab) {
			return g
		}
	}
	return best
}

func nearestGrey(c RGB) uint8 {
	t := Luminance(c)
	best, bd := uint8(16), 2.0
	for _, e := range greys {
		if d := math.Abs(e.lum - t); d < bd {
			best, bd = e.idx, d
		}
	}
	return best
}
