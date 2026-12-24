package phone

import (
	"math"
	"strings"
	"unicode/utf8"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

const (
	armNone = iota
	armLight
	armHeavy
	armDouble
)

var boxArms = [128]string{
	"0101", "0202", "1010", "2020", "", "", "", "", "", "", "", "", "0110", "0210", "0120", "0220",
	"0011", "0012", "0021", "0022", "1100", "1200", "2100", "2200", "1001", "1002", "2001", "2002", "1110", "1210", "2110", "1120",
	"2120", "2210", "1220", "2220", "1011", "1012", "2011", "1021", "2021", "2012", "1022", "2022", "0111", "0112", "0211", "0212",
	"0121", "0122", "0221", "0222", "1101", "1102", "1201", "1202", "2101", "2102", "2201", "2202", "1111", "1112", "1211", "1212",
	"2111", "1121", "2121", "2112", "2211", "1122", "1221", "2212", "1222", "2122", "2221", "2222", "", "", "", "",
	"0303", "3030", "0310", "0130", "0330", "0013", "0031", "0033", "1300", "3100", "3300", "1003", "3001", "3003", "1310", "3130",
	"3330", "1013", "3031", "3033", "0313", "0131", "0333", "1303", "3101", "3303", "1313", "3131", "3333", "", "", "",
	"", "", "", "", "0001", "1000", "0100", "0010", "0002", "2000", "0200", "0020", "0201", "1020", "0102", "2010",
}

func drawn(r rune) bool {
	switch {
	case 0x2500 <= r && r <= 0x257f:
		return boxArms[r-0x2500] != "" || 0x256d <= r && r <= 0x2573
	case 0x2580 <= r && r <= 0x259f:
		return true
	case 0x2800 <= r && r <= 0x28ff:
		return true
	case r == 0x23af, 0x23ba <= r && r <= 0x23bd:
		return true
	case 0x1fb00 <= r && r <= 0x1fb3b:
		return true
	case 0xe0b0 <= r && r <= 0xe0bf:
		return true
	}
	return false
}

func drawBox(p *ui.Painter, r rune, c ui.Rect, col s.Color) {
	k := p.Scale()
	x0, y0 := float32(math.Round(float64(c.X*k))), float32(math.Round(float64(c.Y*k)))
	x1, y1 := float32(math.Round(float64((c.X+c.W)*k))), float32(math.Round(float64((c.Y+c.H)*k)))
	fill := func(ax, ay, bx, by float32) {
		if bx > ax && by > ay {
			p.Fill(ui.Rect{X: ax / k, Y: ay / k, W: (bx - ax) / k, H: (by - ay) / k}, col, 0)
		}
	}
	w, h := x1-x0, y1-y0
	switch {
	case 0x2580 <= r && r <= 0x259f:
		drawBlock(r, x0, y0, w, h, fill, p, col, k)
		return
	case 0x1fb00 <= r && r <= 0x1fb3b:
		drawSextant(r, x0, y0, w, h, fill)
		return
	case 0x2800 <= r && r <= 0x28ff:
		drawBraille(p, r, c, col)
		return
	case r == 0x23af, 0x23ba <= r && r <= 0x23bd:
		t := max(1, float32(math.Round(float64(k))))
		at := map[rune]float32{0x23ba: 0, 0x23bb: 0.25, 0x23af: 0.5, 0x23bc: 0.75, 0x23bd: 1}[r]
		y := y0 + float32(math.Round(float64((h-t)*at)))
		fill(x0, y, x1, y+t)
		return
	case 0xe0b0 <= r && r <= 0xe0b3:
		var path ui.Path
		if r == 0xe0b0 || r == 0xe0b1 {
			path.MoveTo(x0/k, y0/k).LineTo(x1/k, (y0+h/2)/k).LineTo(x0/k, y1/k)
		} else {
			path.MoveTo(x1/k, y0/k).LineTo(x0/k, (y0+h/2)/k).LineTo(x1/k, y1/k)
		}
		if r == 0xe0b0 || r == 0xe0b2 {
			path.Close()
			p.FillPath(&path, col)
		} else {
			p.StrokePath(&path, max(1, float32(math.Round(float64(k))))/k, col)
		}
		return
	case 0xe0b4 <= r && r <= 0xe0b7:
		const round = 0.5523
		ym := y0 + h/2
		ex, fx := x1, x0
		if r >= 0xe0b6 {
			ex, fx = x0, x1
		}
		kx, ky := fx+(ex-fx)*round, h/2*round
		var path ui.Path
		path.MoveTo(fx/k, y0/k).
			CubeTo(kx/k, y0/k, ex/k, (ym-ky)/k, ex/k, ym/k).
			CubeTo(ex/k, (ym+ky)/k, kx/k, y1/k, fx/k, y1/k)
		if r == 0xe0b4 || r == 0xe0b6 {
			path.Close()
			p.FillPath(&path, col)
		} else {
			p.StrokePath(&path, max(1, float32(math.Round(float64(k))))/k, col)
		}
		return
	}
	if 0xe0b8 <= r && r <= 0xe0bf {
		drawCorner(p, r, x0/k, y0/k, x1/k, y1/k, max(1, float32(math.Round(float64(k))))/k, col)
		return
	}
	light := max(1, float32(math.Round(float64(k))))
	cx := x0 + float32(math.Floor(float64(w-light)/2))
	cy := y0 + float32(math.Floor(float64(h-light)/2))
	if 0x256d <= r && r <= 0x2573 {
		var path ui.Path
		mx, my := (cx+light/2)/k, (cy+light/2)/k
		rad := min(w, h) / 2 / k
		switch r {
		case 0x256d:
			path.MoveTo(mx, y1/k).LineTo(mx, my+rad).QuadTo(mx, my, mx+rad, my).LineTo(x1/k, my)
		case 0x256e:
			path.MoveTo(mx, y1/k).LineTo(mx, my+rad).QuadTo(mx, my, mx-rad, my).LineTo(x0/k, my)
		case 0x256f:
			path.MoveTo(mx, y0/k).LineTo(mx, my-rad).QuadTo(mx, my, mx-rad, my).LineTo(x0/k, my)
		case 0x2570:
			path.MoveTo(mx, y0/k).LineTo(mx, my-rad).QuadTo(mx, my, mx+rad, my).LineTo(x1/k, my)
		case 0x2571:
			path.MoveTo(x1/k, y0/k).LineTo(x0/k, y1/k)
		case 0x2572:
			path.MoveTo(x0/k, y0/k).LineTo(x1/k, y1/k)
		case 0x2573:
			path.MoveTo(x1/k, y0/k).LineTo(x0/k, y1/k)
			p.StrokePath(&path, light/k, col)
			path = ui.Path{}
			path.MoveTo(x0/k, y0/k).LineTo(x1/k, y1/k)
		}
		p.StrokePath(&path, light/k, col)
		return
	}
	arms := boxArms[r-0x2500]
	if arms == "" {
		return
	}
	drawArms(fill, [4]int{int(arms[0] - '0'), int(arms[1] - '0'), int(arms[2] - '0'), int(arms[3] - '0')}, x0, y0, x1, y1, cx+light/2, cy+light/2, light)
}

func drawCorner(p *ui.Painter, r rune, x0, y0, x1, y1, light float32, col s.Color) {
	var path ui.Path
	if (r-0xe0b8)%2 != 0 {
		if r == 0xe0b9 || r == 0xe0bf {
			path.MoveTo(x0, y0).LineTo(x1, y1)
		} else {
			path.MoveTo(x0, y1).LineTo(x1, y0)
		}
		p.StrokePath(&path, light, col)
		return
	}
	switch r {
	case 0xe0b8:
		path.MoveTo(x0, y0).LineTo(x1, y1).LineTo(x0, y1)
	case 0xe0ba:
		path.MoveTo(x1, y0).LineTo(x1, y1).LineTo(x0, y1)
	case 0xe0bc:
		path.MoveTo(x0, y0).LineTo(x1, y0).LineTo(x0, y1)
	default:
		path.MoveTo(x0, y0).LineTo(x1, y0).LineTo(x1, y1)
	}
	path.Close()
	p.FillPath(&path, col)
}

func drawArms(fill func(ax, ay, bx, by float32), a [4]int, x0, y0, x1, y1, mx, my, light float32) {
	up, right, down, left := a[0], a[1], a[2], a[3]
	off := light
	vDouble := up == armDouble || down == armDouble
	hDouble := left == armDouble || right == armDouble
	thick := func(w int) float32 {
		switch w {
		case armHeavy:
			return 2 * light
		case armDouble:
			return 2*off + light
		}
		return light
	}
	hw := max(thick(left), thick(right))
	vw := max(thick(up), thick(down))
	single := func(w int) bool { return w == armLight || w == armHeavy }
	if single(up) {
		t, end := thick(up), my+hw/2
		if hDouble && down == armNone {
			end = my - off + light/2
		}
		fill(mx-t/2, y0, mx+t/2, end)
	}
	if single(down) {
		t, start := thick(down), my-hw/2
		if hDouble && up == armNone {
			start = my + off - light/2
		}
		fill(mx-t/2, start, mx+t/2, y1)
	}
	if single(left) {
		t, end := thick(left), mx+vw/2
		if vDouble && right == armNone {
			end = mx - off + light/2
		}
		fill(x0, my-t/2, end, my+t/2)
	}
	if single(right) {
		t, start := thick(right), mx-vw/2
		if vDouble && left == armNone {
			start = mx + off - light/2
		}
		fill(start, my-t/2, x1, my+t/2)
	}
	for _, side := range []float32{-1, 1} {
		if vDouble {
			lx := mx + side*off - light/2
			across := left
			if side > 0 {
				across = right
			}
			if up == armDouble && down == armDouble && across != armDouble {
				fill(lx, y0, lx+light, y1)
			} else {
				in, out := my-off+light/2, my+off+light/2
				if across == armDouble {
					out = in
				} else if !hDouble {
					out = my + light/2
				}
				if up == armDouble {
					fill(lx, y0, lx+light, out)
				}
				in, out = my+off-light/2, my-off-light/2
				if across == armDouble {
					out = in
				} else if !hDouble {
					out = my - light/2
				}
				if down == armDouble {
					fill(lx, out, lx+light, y1)
				}
			}
		}
		if hDouble {
			ly := my + side*off - light/2
			across := up
			if side > 0 {
				across = down
			}
			if left == armDouble && right == armDouble && across != armDouble {
				fill(x0, ly, x1, ly+light)
			} else {
				in, out := mx-off+light/2, mx+off+light/2
				if across == armDouble {
					out = in
				} else if !vDouble {
					out = mx + light/2
				}
				if left == armDouble {
					fill(x0, ly, out, ly+light)
				}
				in, out = mx+off-light/2, mx-off-light/2
				if across == armDouble {
					out = in
				} else if !vDouble {
					out = mx - light/2
				}
				if right == armDouble {
					fill(out, ly, x1, ly+light)
				}
			}
		}
	}
}

func drawBraille(p *ui.Painter, r rune, c ui.Rect, col s.Color) {
	dot := min(c.W/2, c.H/4) * 0.56
	for i := range 8 {
		if r&(1<<i) == 0 {
			continue
		}
		x, y := i/3, i%3
		if i >= 6 {
			x, y = i-6, 3
		}
		p.Fill(ui.Rect{
			X: c.X + c.W*(float32(x)*2+1)/4 - dot/2,
			Y: c.Y + c.H*(float32(y)*2+1)/8 - dot/2,
			W: dot, H: dot,
		}, col, dot/2)
	}
}

func plainSymbol(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if r < 0x2010 || r > 0x2bff || n == len(s) {
		return s
	}
	return strings.TrimRightFunc(s, func(r rune) bool { return r == 0xfe0e || r == 0xfe0f })
}

func drawSextant(r rune, x0, y0, w, h float32, fill func(ax, ay, bx, by float32)) {
	idx := int(r - 0x1fb00)
	pattern := idx + idx/20 + 1
	rx := func(f float32) float32 { return x0 + float32(math.Round(float64(w*f))) }
	ry := func(f float32) float32 { return y0 + float32(math.Round(float64(h*f))) }
	xm := rx(0.5)
	ya, yb := ry(1.0/3), ry(2.0/3)
	xs := [...]float32{x0, xm, x0 + w}
	ys := [...]float32{y0, ya, yb, y0 + h}
	for i := range 6 {
		if pattern&(1<<i) == 0 {
			continue
		}
		col, row := i%2, i/2
		fill(xs[col], ys[row], xs[col+1], ys[row+1])
	}
}

func drawBlock(r rune, x0, y0, w, h float32, fill func(ax, ay, bx, by float32), p *ui.Painter, col s.Color, k float32) {
	rx := func(f float32) float32 { return x0 + float32(math.Round(float64(w*f))) }
	ry := func(f float32) float32 { return y0 + float32(math.Round(float64(h*f))) }
	x1, y1 := x0+w, y0+h
	switch {
	case r == 0x2580:
		fill(x0, y0, x1, ry(0.5))
	case 0x2581 <= r && r <= 0x2588:
		fill(x0, ry(1-float32(r-0x2580)/8), x1, y1)
	case 0x2589 <= r && r <= 0x258f:
		fill(x0, y0, rx(float32(0x2590-r)/8), y1)
	case r == 0x2590:
		fill(rx(0.5), y0, x1, y1)
	case 0x2591 <= r && r <= 0x2593:
		a := float32(r-0x2590) / 4
		p.Fill(ui.Rect{X: x0 / k, Y: y0 / k, W: w / k, H: h / k}, col.Alpha(a), 0)
	case r == 0x2594:
		fill(x0, y0, x1, ry(1.0/8))
	case r == 0x2595:
		fill(rx(7.0/8), y0, x1, y1)
	default:
		q := map[rune]string{0x2596: "0010", 0x2597: "0001", 0x2598: "1000", 0x2599: "1011", 0x259a: "1001",
			0x259b: "1110", 0x259c: "1101", 0x259d: "0100", 0x259e: "0110", 0x259f: "0111"}[r]
		mx, my := rx(0.5), ry(0.5)
		if len(q) == 4 {
			if q[0] == '1' {
				fill(x0, y0, mx, my)
			}
			if q[1] == '1' {
				fill(mx, y0, x1, my)
			}
			if q[2] == '1' {
				fill(x0, my, mx, y1)
			}
			if q[3] == '1' {
				fill(mx, my, x1, y1)
			}
		}
	}
}
