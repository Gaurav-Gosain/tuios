package voiceui

import (
	"math"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

type pen struct {
	*ui.Painter
	x, y, k float32
}

func (p pen) rect(x, y, w, h, r float32, c s.Color) {
	p.Fill(ui.Rect{X: p.x + x*p.k, Y: p.y + y*p.k, W: w * p.k, H: h * p.k}, c, r*p.k)
}
func (p pen) dot(x, y, r float32, c s.Color) { p.rect(x-r, y-r, 2*r, 2*r, r, c) }
func (p pen) line(x, y, u, v, w float32, c s.Color) {
	p.StrokePolyline([][2]float32{{p.x + x*p.k, p.y + y*p.k}, {p.x + u*p.k, p.y + v*p.k}}, w*p.k, c)
}

var hex = s.Hex

type angle struct{ x, y, s2, c2, s3, c3 float64 }

const segments = 144

var circle = func() [segments + 1]angle {
	var points [segments + 1]angle
	for j := range points {
		t := 2 * math.Pi * float64(j) / segments
		y, x := math.Sincos(t)
		s2, c2 := math.Sincos(2 * t)
		s3, c3 := math.Sincos(3 * t)
		points[j] = angle{x, y, s2, c2, s3, c3}
	}
	return points
}()

func (p pen) shell(m Meter, dark bool) {
	a, b, c := hex("#ff876e"), hex("#9571ff"), hex("#44ead7")
	if !dark {
		a, b, c = hex("#e6414a"), hex("#522be7"), hex("#009893")
	}
	var pts [len(circle)][2]float32
	rings := min(28, max(10, int(27*p.k)))
	for i := range rings {
		d := float64(i) / float64(rings-1)
		ink := a.Mix(b, min(1, float32(d)*1.8)).Mix(c, max(0, float32(d)*2.25-1.25))
		v := m.History[i]
		phase := d*2.65 + float64(v.Pitch)*1.35
		sn, cs := math.Sincos(phase)
		sn2, cs2 := math.Sincos(2 * phase)
		for j, t := range circle {
			wave := t.s3*cs + t.c3*sn + .55*(t.s2*cs2-t.c2*sn2)
			radius := 30 + d*73 + (5+10*float64(v.Power))*wave + 13*float64(m.History[0].Power)
			x := float32(radius*t.x + 9*cs)
			y := float32(radius*t.y + 9*sn)
			pts[j] = [2]float32{p.x + x*p.k, p.y + y*p.k}
		}
		p.StrokePolyline(pts[:], max(.95, 1.4*p.k), ink)
	}
}

func (p pen) trace(m Meter, dark bool) {
	a, b := hex("#153495"), hex("#ef5423")
	if dark {
		a, b = hex("#93bbff"), hex("#ff8553")
	}
	if p.ReduceMotion() {
		for i, height := range [...]float32{8, 15, 28, 18, 41, 62, 36, 26, 53, 75, 48, 27, 37, 22, 13, 8, 6} {
			x := float32(i-8) * 15
			p.rect(x-4, -height-3, 8, height, 4, a)
			p.rect(x-4, 3, 8, height*.7, 4, b)
		}
		return
	}
	for i := range 81 {
		x := float32(i-40) * 4
		v := m.History[80-i]
		h := v.Power * (60 + v.Pitch*40)
		low := v.Power * (84 - v.Pitch*42)
		p.rect(x-1.35, -h-2, 2.7, h+3, 1.35, a)
		p.rect(x-1.35, 4, 2.7, low+2, 1.35, b)
		if i%2 == 0 {
			l := float32(2)
			if i%10 == 0 {
				l = 7
			}
			p.rect(x-.5, 100, 1, l, 0, a.Alpha(.55))
			p.rect(x-.5, -110-l, 1, l, 0, a.Alpha(.55))
		}
	}
	p.line(165, -114, 165, 106, 1, b)
	p.dot(165, -114, 3, b)
}

func (p pen) tilly(m Meter, dark bool) {
	ink, body, shadow, screen, light := hex("#212130"), hex("#ffbf41"), hex("#e57933"), hex("#202c39"), hex("#95ffdb")
	if dark {
		ink = hex("#080b15")
	}
	a := m.History[0]
	p.rect(-82, 98, 164, 7, 3.5, ink.Alpha(.18))
	p.rect(-60, 83, 31, 18, 4, ink)
	p.rect(29, 83, 31, 18, 4, ink)
	p.line(-25, -63, -50, -101, 6, ink)
	p.line(-50, -101, -67, -101, 6, ink)
	p.dot(-69, -101, 11, ink)
	p.dot(-69, -101, 7, shadow)
	for i := range 3 {
		l := float32(9) + m.History[i*2].Power*19
		x := float32(i-1) * 15
		p.line(-69+x, -117, -69+x*1.6, -117-l, 3, shadow)
	}
	p.rect(-100, -76, 200, 168, 30, ink)
	p.rect(-94, -70, 188, 156, 25, shadow)
	p.rect(-94, -70, 188, 146, 25, body)
	p.rect(-81, -56, 162, 111, 22, ink)
	p.rect(-75, -50, 150, 99, 18, screen)
	for j := range 21 {
		p.rect(-65, -41+float32(j)*4, 130, 1, 0, light.Alpha(.06))
	}
	for _, sign := range []float32{-1, 1} {
		p.rect(sign*100-15, -35, 30, 79, 13, ink)
		p.rect(sign*103-7, -25, 14, 56, 6, hex("#7774de"))
		p.rect(sign*107-3, -15, 6, 35, 3, hex("#b3acff"))
		x := sign*32 + (a.Pitch-.5)*8*a.Power
		h := 18 + a.Power*12
		p.rect(x-8, -12-h/2, 16, h, 7, light)
		p.rect(sign*48-8, 11, 16, 4, 1, shadow)
		for j := range 4 {
			n := max(m.History[j*2].Power, m.History[j*2+1].Power)
			if m.Seconds > 0 {
				u := sign * (125 + float32(j)*9)
				height := 3 + n*float32(40-6*j)
				p.rect(u-2, 3-height, 4, height*2, 2, shadow)
			}
		}
	}
	for j := range 9 {
		h := 3 + m.History[j].Power*14
		p.rect(float32(j)*5-22, 22-h/2, 4, h, 1, light)
	}
	for j := range 7 {
		p.rect(-68+float32(j)*7, 62, 4, 8, 1, ink)
	}
	p.dot(60, 66, 6, ink)
	p.dot(60, 66, 3, light)
}
