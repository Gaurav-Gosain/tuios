package awakeart

import (
	"image/color"
	"math"
)

type rgb struct{ R, G, B float64 }

func toRGB(c color.Color) rgb {
	if c == nil {
		return rgb{}
	}
	r, g, b, _ := c.RGBA()
	return rgb{float64(r) / 0xffff, float64(g) / 0xffff, float64(b) / 0xffff}
}

func (c rgb) col() color.Color {
	f := func(v float64) uint8 { return uint8(clamp(v, 0, 1)*255 + 0.5) }
	return color.RGBA{f(c.R), f(c.G), f(c.B), 0xff}
}

func mix(a, b rgb, t float64) rgb {
	t = clamp(t, 0, 1)
	return rgb{a.R + (b.R-a.R)*t, a.G + (b.G-a.G)*t, a.B + (b.B-a.B)*t}
}

func (c rgb) mul(k float64) rgb { return rgb{c.R * k, c.G * k, c.B * k} }
func (c rgb) add(d rgb) rgb     { return rgb{c.R + d.R, c.G + d.G, c.B + d.B} }
func (c rgb) times(d rgb) rgb   { return rgb{c.R * d.R, c.G * d.G, c.B * d.B} }
func (c rgb) lin() rgb          { return rgb{math.Pow(c.R, 2.2), math.Pow(c.G, 2.2), math.Pow(c.B, 2.2)} }
func (c rgb) luma() float64     { return 0.2126*c.R + 0.7152*c.G + 0.0722*c.B }
func (c rgb) near(d rgb) bool   { return math.Abs(c.R-d.R)+math.Abs(c.G-d.G)+math.Abs(c.B-d.B) < 0.012 }
func srgb(v float64) float64    { return math.Pow(clamp(v, 0, 1), 1/2.2) }
func tonemap(v float64) float64 { return srgb(1 - math.Exp(-v*1.25)) }
func (c rgb) tone() rgb         { return rgb{tonemap(c.R), tonemap(c.G), tonemap(c.B)} }

type vec struct{ X, Y, Z float64 }

func (a vec) add(b vec) vec     { return vec{a.X + b.X, a.Y + b.Y, a.Z + b.Z} }
func (a vec) mul(k float64) vec { return vec{a.X * k, a.Y * k, a.Z * k} }
func (a vec) dot(b vec) float64 { return a.X*b.X + a.Y*b.Y + a.Z*b.Z }
func (a vec) norm() vec         { return a.mul(1 / math.Sqrt(a.dot(a))) }

func rotY(p vec, a float64) vec {
	c, s := math.Cos(a), math.Sin(a)
	return vec{c*p.X + s*p.Z, p.Y, -s*p.X + c*p.Z}
}

func sdCyl(p vec, r, y0, y1 float64) float64 {
	dx := math.Hypot(p.X, p.Z) - r
	dy := math.Max(y0-p.Y, p.Y-y1)
	return math.Min(math.Max(dx, dy), 0) + math.Hypot(math.Max(dx, 0), math.Max(dy, 0))
}

const (
	matNone = iota
	matGlaze
	matCream
	matCoffee
	matCrema
)

var (
	cream     = rgb{0.937, 0.906, 0.863}
	coffeeLo  = rgb{0.169, 0.090, 0.051}
	coffeeHi  = rgb{0.290, 0.173, 0.098}
	cremaTone = rgb{0.659, 0.455, 0.247}
	sky       = rgb{0.235, 0.247, 0.388}.lin()
	bounce    = rgb{0.353, 0.275, 0.212}.lin()
	keyLight  = rgb{1, 0.953, 0.902}.lin()
	lightDir  = vec{-0.55, 0.78, 0.45}.norm()
	fillDir   = vec{0.8, 0.2, 0.3}.norm()
	camF      = vec{0, -math.Sin(pitch), -math.Cos(pitch)}
	camU      = vec{0, math.Cos(pitch), -math.Sin(pitch)}
)

func ray(sx, sy float64) vec { return vec{sx, 0, 0}.add(camU.mul(sy)).add(camF.mul(-6)) }

type mug struct {
	glaze, tint rgb
}

func (m *mug) sdf(p vec) (float64, int) {
	q := rotY(p, -yaw)
	outer := sdCyl(q, 1.0, 0.04, mugH) - 0.04
	inner := sdCyl(q, 0.84, 0.16, mugH+2)
	body := math.Max(outer, -inner)
	hx := math.Hypot(q.X-1.06, (q.Y-0.64)/0.92) - 0.34
	handle := math.Hypot(hx, q.Z*1.15) - 0.085
	handle = math.Max(handle, -sdCyl(q, 0.96, -1, mugH+2))
	d, mat := body, matCream
	if math.Hypot(q.X, q.Z) > 0.95 && q.Y < mugH-0.01 {
		mat = matGlaze
	}
	if handle < d {
		d, mat = handle, matGlaze
	}
	if s := sdCyl(p, 1.45, -0.07, -0.03) - 0.03; s < d {
		d, mat = s, matCream
	}
	return d, mat
}

func (m *mug) dist(p vec) float64 { d, _ := m.sdf(p); return d }

func (m *mug) normal(p vec) vec {
	const e = 0.0015
	return vec{
		m.dist(vec{p.X + e, p.Y, p.Z}) - m.dist(vec{p.X - e, p.Y, p.Z}),
		m.dist(vec{p.X, p.Y + e, p.Z}) - m.dist(vec{p.X, p.Y - e, p.Z}),
		m.dist(vec{p.X, p.Y, p.Z + e}) - m.dist(vec{p.X, p.Y, p.Z - e}),
	}.norm()
}

func (m *mug) shadow(p, l vec) float64 {
	res, t := 1.0, 0.02
	for i := 0; i < 40 && t < 4; i++ {
		h := m.dist(p.add(l.mul(t)))
		if h < 0.0005 {
			return 0
		}
		res = math.Min(res, 10*h/t)
		t += clamp(h, 0.01, 0.2)
	}
	return clamp(res, 0, 1)
}

func (m *mug) ao(p, n vec) float64 {
	occ, sca := 0.0, 1.0
	for i := 1; i <= 5; i++ {
		h := 0.03 * float64(i)
		occ += (h - m.dist(p.add(n.mul(h)))) * sca
		sca *= 0.75
	}
	return clamp(1-2.2*occ, 0, 1)
}

func (m *mug) trace(sx, sy float64) (rgb, float64, int) {
	if math.Abs(sx) > 1.62 {
		return rgb{}, -1, matNone
	}
	o := ray(sx, sy)
	t := 0.0
	for range 160 {
		p := o.add(camF.mul(t))
		d, mat := m.sdf(p)
		if d < 0.0008 {
			return m.light(p, mat), t, mat
		}
		t += d * 0.9
		if t > 14 {
			break
		}
	}
	return rgb{}, -1, matNone
}

func (m *mug) shade(n vec, albedo rgb, spec, shin, sh, ao float64) rgb {
	v := camF.mul(-1)
	diff := math.Max(n.dot(lightDir), 0)
	h := lightDir.add(v).norm()
	sp := math.Pow(math.Max(n.dot(h), 0), shin) * spec * sh
	f := 1 - math.Max(n.dot(v), 0)
	fres := f * f * f
	amb := mix(bounce, sky, n.Y*0.5+0.5).mul(0.9 * ao)
	key := keyLight.mul(1.6 * diff * sh).add(m.tint.mul(0.35 * math.Max(n.dot(fillDir), 0) * ao))
	c := albedo.times(amb.add(key))
	c = c.add(rgb{sp, sp, sp}.mul(1.4))
	return c.add(m.tint.mul(fres * 0.22 * ao)).tone()
}

func (m *mug) light(p vec, mat int) rgb {
	n := m.normal(p)
	albedo, spec, shin := cream.lin(), 0.35, 50.0
	if mat == matGlaze {
		albedo, spec, shin = m.glaze.lin(), 0.55, 90
	}
	sh := 1.0
	if n.dot(lightDir) > 0 {
		sh = m.shadow(p.add(n.mul(0.004)), lightDir)
	}
	return m.shade(n, albedo, spec, shin, sh, m.ao(p, n))
}

func (m *mug) coffee(p vec, r float64) (rgb, int) {
	albedo := mix(coffeeLo, coffeeHi, smooth(0.6, 0, r)).lin()
	crema := smooth(0.72, 0.95, r)
	albedo = mix(albedo, cremaTone.lin(), crema*0.85)
	mat := matCoffee
	if crema > 0.5 {
		mat = matCrema
	}
	sh := 1.0
	lx, lz := lightDir.X, lightDir.Z
	a := lx*lx + lz*lz
	b := 2 * (p.X*lx + p.Z*lz)
	c := p.X*p.X + p.Z*p.Z - 0.84*0.84
	if disc := b*b - 4*a*c; disc >= 0 {
		s := (-b + math.Sqrt(disc)) / (2 * a)
		sh = smooth(-0.06, 0.04, p.Y+lightDir.Y*s-mugH)
	}
	ao := 0.72 + 0.28*smooth(0.84, 0.55, r)
	return m.shade(vec{0, 1, 0}, albedo, 0.9, 140, sh, ao), mat
}

type sample struct {
	c   rgb
	t   float32
	mat uint8
}

type body struct {
	s []sample
}

type pxbuf struct {
	c   []rgb
	a   []float64
	mat []int
	lum []float64
}

func (p *Player) renderBody() *body {
	m := &mug{glaze: p.glaze, tint: p.tint}
	b := &body{s: make([]sample, pxW*pxH*ss*ss)}
	parallelRows(pxH, func(y int) {
		for x := range pxW {
			for j := range ss {
				for i := range ss {
					sx, sy := p.view(float64(x)+(float64(i)+0.5)/ss, float64(y)+(float64(j)+0.5)/ss)
					c, t, mat := m.trace(sx, sy)
					b.s[((y*pxW+x)*ss+j)*ss+i] = sample{c: c, t: float32(t), mat: uint8(mat)}
				}
			}
		}
	})
	return b
}

func (b *body) composite(p *Player, fill float64, out *pxbuf) *pxbuf {
	if out == nil {
		n := pxW * pxH
		out = &pxbuf{c: make([]rgb, n), a: make([]float64, n), mat: make([]int, n), lum: make([]float64, n)}
	}
	m := &mug{glaze: p.glaze, tint: p.tint}
	fy := 0.14 + fill*(mugH-0.14-0.12)
	for y := range pxH {
		for x := range pxW {
			var acc rgb
			hits := 0
			var mats [5]int
			for j := range ss {
				for i := range ss {
					s := b.s[((y*pxW+x)*ss+j)*ss+i]
					c, mat, hit := s.c, int(s.mat), s.t >= 0
					if fill > 0.001 {
						sx, sy := p.view(float64(x)+(float64(i)+0.5)/ss, float64(y)+(float64(j)+0.5)/ss)
						o := ray(sx, sy)
						t := (fy - o.Y) / camF.Y
						q := o.add(camF.mul(t))
						if r := math.Hypot(q.X, q.Z); r <= 0.842 && (!hit || t < float64(s.t)) {
							c, mat = m.coffee(q, r/0.84)
							hit = true
						}
					}
					if !hit {
						continue
					}
					acc = acc.add(c)
					hits++
					mats[mat]++
				}
			}
			k := y*pxW + x
			if hits == 0 {
				out.a[k], out.mat[k] = 0, matNone
				continue
			}
			out.c[k] = acc.mul(1 / float64(hits))
			out.a[k] = float64(hits) / (ss * ss)
			best := 0
			for mt, n := range mats {
				if n > mats[best] {
					best = mt
				}
			}
			out.mat[k] = best
			out.lum[k] = out.c[k].luma()
		}
	}
	return out
}
