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

func (p pen) shell(m Meter, dark bool) {
	a, b, c := hex("#ff876e"), hex("#9571ff"), hex("#44ead7")
	if !dark {
		a, b, c = hex("#e6414a"), hex("#522be7"), hex("#009893")
	}
	var pts [97][2]float32
	for i := range 32 {
		d := float64(i) / 31
		ink := a.Mix(b, min(1, float32(d)*1.8)).Mix(c, max(0, float32(d)*2.25-1.25))
		v := m.History[i]
		phase := d*2.9 + float64(v.Pitch)*1.8
		for j := range pts {
			t := 2 * math.Pi * float64(j) / 96
			wave := math.Sin(3*t+phase) + .6*math.Sin(2*t-2*phase)
			radius := 29 + d*71 + (5+14*float64(v.Power))*wave + 14*float64(m.History[0].Power)
			x := float32(radius*math.Cos(t) + 13*math.Cos(phase))
			y := float32(radius*math.Sin(t) + 12*math.Sin(phase))
			pts[j] = [2]float32{p.x + x*p.k, p.y + y*p.k}
		}
		p.StrokePolyline(pts[:], 1.35*p.k, ink)
	}
}

func (p pen) trace(m Meter, dark bool) {
	a, b := hex("#153495"), hex("#ef5423")
	if dark {
		a, b = hex("#93bbff"), hex("#ff8553")
	}
	for i := range 81 {
		x := float32(i-40) * 4
		v := m.History[80-i]
		h := v.Power * (68 + v.Pitch*62)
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
	p.line(160, -114, 160, 106, 1, b)
	p.dot(160, -114, 3, b)
}

func (p pen) tilly(m Meter, dark bool) {
	ink, body, shadow, screen, light := hex("#212130"), hex("#ffbf41"), hex("#e57933"), hex("#202c39"), hex("#95ffdb")
	if dark {
		ink = hex("#080b15")
	}
	a := m.History[0]
	p.rect(-91, 99, 182, 7, 4, ink.Alpha(.14))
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
		p.rect(-68, -43+float32(j)*4, 136, 1, 0, light.Alpha(.07))
	}
	for _, sign := range []float32{-1, 1} {
		p.rect(sign*100-15, -35, 30, 79, 13, ink)
		p.rect(sign*103-7, -25, 14, 56, 6, hex("#7774de"))
		p.rect(sign*107-3, -15, 6, 35, 3, hex("#b3acff"))
		x := sign*32 + a.Pitch*9 - 4
		h := 18 + a.Power*12
		p.rect(x-8, -12-h/2, 16, h, 4, light)
		p.rect(sign*48-8, 11, 16, 4, 1, shadow)
		for j := range 4 {
			n := m.History[j*3].Power
			if n > .075 {
				u := sign * (125 + float32(j)*9)
				p.rect(u-2, 3-n*39, 4, n*78, 2, shadow)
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
