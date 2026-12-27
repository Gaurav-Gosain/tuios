package awakeart

import (
	"image/color"
	"math"
	"sync"
)

var cube = [6]float64{0, 95.0 / 255, 135.0 / 255, 175.0 / 255, 215.0 / 255, 1}

type lab struct{ L, A, B float64 }

func linear(v float64) float64 {
	if v <= 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

func oklab(c rgb) lab {
	r, g, b := linear(c.R), linear(c.G), linear(c.B)
	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	m := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	s := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	return lab{
		0.2104542553*l + 0.7936177850*m - 0.0040720468*s,
		1.9779984951*l - 2.4285922050*m + 0.4505937099*s,
		0.0259040371*l + 0.7827717662*m - 0.8086757660*s,
	}
}

type entry struct {
	c rgb
	k lab
}

var paletteOnce sync.Once
var greys256, colours256 []entry

func initPalette256() {
	greys, colours := make([]entry, 0, 30), make([]entry, 0, 210)
	add := func(list *[]entry, c rgb) { *list = append(*list, entry{c, oklab(c)}) }
	for i := range 24 {
		v := float64(8+10*i) / 255
		add(&greys, rgb{v, v, v})
	}
	for _, r := range cube {
		for _, g := range cube {
			for _, b := range cube {
				if r == g && g == b {
					add(&greys, rgb{r, g, b})
					continue
				}
				add(&colours, rgb{r, g, b})
			}
		}
	}
	greys256, colours256 = greys, colours
}

func (p *Player) out(c rgb) color.Color {
	if !p.st.Colors256 {
		return c.col()
	}
	key := uint32(clamp(c.R, 0, 1)*63)<<12 | uint32(clamp(c.G, 0, 1)*63)<<6 | uint32(clamp(c.B, 0, 1)*63)
	if q, ok := p.q256[key]; ok {
		return q
	}
	q := quantize256(c).col()
	if p.q256 == nil {
		p.q256 = map[uint32]color.Color{}
	}
	p.q256[key] = q
	return q
}

func quantize256(c rgb) rgb {
	k := oklab(c)
	best, bd := rgb{}, math.Inf(1)
	hue := math.Atan2(k.B, k.A)
	try := func(list []entry) {
		for _, e := range list {
			if list[0].k != greys256[0].k {
				dh := math.Abs(math.Remainder(math.Atan2(e.k.B, e.k.A)-hue, 2*math.Pi))
				if dh > 0.5 {
					continue
				}
			}
			dl, da, db := k.L-e.k.L, k.A-e.k.A, k.B-e.k.B
			if d := dl*dl + da*da + db*db; d < bd {
				best, bd = e.c, d
			}
		}
	}
	try(greys256)
	if math.Hypot(k.A, k.B) >= 0.035 {
		try(colours256)
	}
	return best
}
