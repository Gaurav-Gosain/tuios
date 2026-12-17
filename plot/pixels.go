package plot

// Pixels is a canvas of half-block pixels. A cell holds two pixels, one
// above the other, so a canvas W pixels wide and H pixels tall paints into
// W by H/2 cells. A pixel holds a role, and None is a clear pixel that shows
// the ground.
type Pixels struct {
	W, H int
	Px   []Role // row-major
}

// Reset resizes p to w by h pixels and clears every pixel. It keeps the
// pixels it has when they are enough. A nil p gets a new canvas. Each side
// is cut to twice MaxSide.
func (p *Pixels) Reset(w, h int) *Pixels {
	if p == nil {
		p = &Pixels{}
	}
	w, h = min(max(w, 0), MaxSide), min(max(h, 0), 2*MaxSide)
	if n := w * h; cap(p.Px) >= n {
		p.Px = p.Px[:n]
		clear(p.Px)
	} else {
		p.Px = make([]Role, n)
	}
	p.W, p.H = w, h
	return p
}

// Set sets the pixel at x, y. A pixel outside the canvas is ignored.
func (p *Pixels) Set(x, y int, r Role) {
	if x >= 0 && y >= 0 && x < p.W && y < p.H {
		p.Px[y*p.W+x] = r
	}
}

// At returns the pixel at x, y, or None outside the canvas.
func (p *Pixels) At(x, y int) Role {
	if x < 0 || y < 0 || x >= p.W || y >= p.H {
		return None
	}
	return p.Px[y*p.W+x]
}

// Paint draws the canvas into g with its top left at cell x, y. A cell with
// two clear pixels keeps what g has there. A cell with one clear pixel is
// an upper or lower half block in the other pixel's role. A cell with two
// pixels is an upper half block on the lower pixel's background.
func (p *Pixels) Paint(g *Grid, x, y int) {
	for cy := range (p.H + 1) / 2 {
		for cx := range p.W {
			top, bot := p.At(cx, cy*2), p.At(cx, cy*2+1)
			switch {
			case top == None && bot == None:
			case top == bot:
				g.setBg(x+cx, y+cy, "", None, top)
			case top == None:
				g.set(x+cx, y+cy, "▄", bot)
			case bot == None:
				g.set(x+cx, y+cy, "▀", top)
			default:
				g.setBg(x+cx, y+cy, "▀", top, bot)
			}
		}
	}
}

var bayer4 = [16]uint8{0, 8, 2, 10, 12, 4, 14, 6, 3, 11, 1, 9, 15, 7, 13, 5}

// Dither returns level t, from 0 to 1, as a whole step from 0 to n for the
// pixel at x, y. It rounds up or down by a 4 by 4 Bayer matrix, so a
// gradient of n+1 steps reads as a smooth fade.
func Dither(x, y int, t float64, n int) int {
	if !(t > 0) {
		return 0
	}
	v := t * float64(n)
	k := int(v)
	if float64(bayer4[(y&3)*4+(x&3)])+0.5 < (v-float64(k))*16 {
		k++
	}
	return min(k, n)
}
