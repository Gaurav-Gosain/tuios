package svg

import (
	"math"
	"strings"

	"tuios.dev/sketch/internal/js"
	"tuios.dev/sketch/internal/layout"
)

type ShapeSize struct {
	W float64
	H float64
	// Vertical shift of the label from the shape's center.
	Dy float64
}

const (
	PAD_X       = 18
	PAD_Y       = 12
	shapeCorner = 12
	sqrt1_2     = 0.7071067811865476
)

func flat(w, h float64, sideways bool) float64 {
	if sideways {
		return h - 2*shapeCorner
	}
	return w - 2*shapeCorner
}

func bulge(t, half, depth float64) float64 {
	k := math.Min(1, math.Abs(t)/half)
	return depth * (1 - math.Sqrt(1-float64(k*k)))
}

func roundInset(w, h float64, side int, t float64) float64 {
	if side&1 != 0 {
		return bulge(t, h/2, w/2)
	}
	return bulge(t, w/2, h/2)
}

func roundSpan(w, h float64, sideways bool) float64 {
	if sideways {
		return h * 0.6
	}
	return w * 0.6
}

func capInset(w float64, side int, t float64) float64 {
	if side&1 != 0 {
		return 0
	}
	return bulge(t, w/2, math.Min(12, math.Max(6, w/14)))
}

func triSize(tw, th float64, flip bool) ShapeSize {
	w := math.Max(float64(1.6*tw)+40, 80)
	h := (th + 10) / (1 - (tw+8)/w)
	dy := h/2 - 10 - th/2
	if flip {
		dy = -dy
	}
	return ShapeSize{w, h, dy}
}

func path(d, a string) string {
	return `<path d="` + d + `"` + a + `/>`
}

func linePath(d, line string) string {
	return `<path d="` + d + `" fill="none"` + line + `/>`
}

func box(tw, th float64) ShapeSize {
	return ShapeSize{math.Max(tw+2*PAD_X, 2*PAD_X+12), th + 2*PAD_Y, 0}
}

func leanSize(tw, th float64) ShapeSize {
	h := th + 2*PAD_Y
	return ShapeSize{tw + 2*PAD_X + h/2, h, 0}
}

func poly(points []float64, a string) string {
	var d []byte
	for i := 0; i < len(points); i += 2 {
		if i != 0 {
			d = append(d, ' ')
		}
		d = AppendNum(d, points[i])
		d = append(d, ',')
		d = AppendNum(d, points[i+1])
	}
	return `<polygon points="` + string(d) + `"` + a + `/>`
}

func rect(w, h float64, a string, rx string) string {
	return Fmt(`<rect x="%" y="%" width="%" height="%"`, -w/2, -h/2, w, h) + rx + a + `/>`
}

func brace(x, h, dir float64, line string) string {
	y := h / 2
	k := 6 * dir
	return linePath(Fmt("M%,%q%,0 %,6V-6q0,6 %,6q%,0 %,6V%q0,6 %,6", x, -y, k, k, k, -k, -k, y-6, -k), line)
}

func wave(w, h float64, a string) string {
	x := w / 2
	q := w / 4
	return path(Fmt("M%,%H%V%q%,-12 %,0t%,0Z", -x, -h/2, x, h/2-10, -q, -2*q, -2*q), a)
}

func ShapeSizeOf(shape string, tw, th float64) ShapeSize {
	switch shape {
	case "rect", "rounded", "notch-rect", "datastore", "tag-rect":
		return box(tw, th)
	case "stadium":
		h := th + 2*PAD_Y
		return ShapeSize{tw + float64(h*0.5) + 2*PAD_X - 8, h, 0}
	case "fr-rect":
		return ShapeSize{tw + 2*PAD_X + 16, th + 2*PAD_Y, 0}
	case "cyl":
		w := math.Max(tw+2*PAD_X, 56)
		ry := math.Min(12, math.Max(6, w/14))
		return ShapeSize{w, th + 2*PAD_Y + float64(2*ry), ry / 2}
	case "circle":
		d := math.Max(math.Sqrt(float64(tw*tw)+float64(th*th))+16, 44)
		return ShapeSize{d, d, 0}
	case "dbl-circ":
		d := math.Max(math.Sqrt(float64(tw*tw)+float64(th*th))+26, 54)
		return ShapeSize{d, d, 0}
	case "ellipse":
		return ShapeSize{float64(tw*1.3) + 2*PAD_X, float64(th*1.2) + 2*PAD_Y, 0}
	case "diam":
		a := tw + 16
		b := th + 8
		return ShapeSize{a + float64(1.6*b), a/1.6 + b, 0}
	case "hex":
		h := th + 2*PAD_Y
		return ShapeSize{tw + 2*PAD_X + h/2, h, 0}
	case "odd", "delay":
		h := th + 2*PAD_Y
		return ShapeSize{tw + 2*PAD_X + h/4, h, 0}
	case "lean-r", "lean-l", "trap-b", "trap-t":
		return leanSize(tw, th)
	case "text":
		return ShapeSize{tw + 8, th + 8, 0}
	case "sm-circ", "f-circ":
		return ShapeSize{14, 14, 0}
	case "fr-circ":
		return ShapeSize{18, 18, 0}
	case "fork":
		return ShapeSize{72, 8, 0}
	case "lin-rect":
		return ShapeSize{tw + 2*PAD_X + 8, th + 2*PAD_Y, 0}
	case "div-rect":
		return ShapeSize{tw + 2*PAD_X, th + 2*PAD_Y + 8, 4}
	case "win-pane", "st-rect":
		return ShapeSize{tw + 2*PAD_X + 8, th + 2*PAD_Y + 8, 4}
	case "tri":
		return triSize(tw, th, false)
	case "flip-tri":
		return triSize(tw, th, true)
	case "sl-rect":
		return ShapeSize{tw + 2*PAD_X, th + 2*PAD_Y + 10, 5}
	case "notch-pent":
		return ShapeSize{tw + 2*PAD_X, th + 2*PAD_Y, 0}
	case "hourglass":
		return ShapeSize{32, 40, 0}
	case "h-cyl":
		h := th + 2*PAD_Y
		rx := math.Min(12, h/4)
		return ShapeSize{tw + 2*PAD_X + float64(2*rx), h, 0}
	case "cross-circ":
		return ShapeSize{44, 44, 0}
	case "doc", "tag-doc":
		return ShapeSize{tw + 2*PAD_X, th + 2*PAD_Y + 10, -5}
	case "flag":
		return ShapeSize{tw + 2*PAD_X, th + 2*PAD_Y + 16, 0}
	case "folder":
		return ShapeSize{math.Max(tw+2*PAD_X, 64), th + 2*PAD_Y + 8, 4}
	case "bucket":
		return ShapeSize{tw + 2*PAD_X + 20, th + 2*PAD_Y + 10, 3}
	case "console", "browser":
		return ShapeSize{math.Max(tw+2*PAD_X, 72), th + 2*PAD_Y + 12, 6}
	case "person":
		return ShapeSize{math.Max(tw+2*PAD_X, 56), th + 2*PAD_Y + 26, 13}
	case "bang":
		return ShapeSize{tw + 2*PAD_X + 28, th + 2*PAD_Y + 24, 0}
	case "cloud":
		return ShapeSize{tw + 2*PAD_X + 32, th + 2*PAD_Y + 24, 0}
	case "brace", "brace-r":
		return ShapeSize{tw + 2*PAD_X + 12, th + 2*PAD_Y, 0}
	case "braces":
		return ShapeSize{tw + 2*PAD_X + 24, th + 2*PAD_Y, 0}
	case "bolt":
		return ShapeSize{36, 56, 0}
	case "lin-cyl":
		w := math.Max(tw+2*PAD_X, 56)
		ry := math.Min(12, math.Max(6, w/14))
		return ShapeSize{w, th + 2*PAD_Y + float64(2*ry) + 8, ry/2 + 4}
	case "curv-trap":
		h := th + 2*PAD_Y
		return ShapeSize{tw + 2*PAD_X + float64(h*0.6), h, 0}
	case "docs":
		return ShapeSize{tw + 2*PAD_X + 8, th + 2*PAD_Y + 18, -1}
	case "bow-rect":
		h := th + 2*PAD_Y
		return ShapeSize{tw + 2*PAD_X + float64(h*0.4), h, 0}
	case "lin-doc":
		return ShapeSize{tw + 2*PAD_X + 8, th + 2*PAD_Y + 10, -5}
	case "collapsedGroup":
		return ShapeSize{tw + 2*PAD_X + 8, th + 2*PAD_Y + 8, -2}
	default:
		return box(tw, th)
	}
}

func DrawShape(shape string, w, h float64, a, line string) string {
	switch shape {
	case "rounded":
		return rect(w, h, a, Fmt(` rx="%"`, math.Min(12, h/2)))
	case "stadium":
		return rect(w, h, a, Fmt(` rx="%"`, h/2))
	case "fr-rect":
		x := w/2 - 8
		return rect(w, h, Rounded(a), "") + linePath(Fmt("M%,%V%M%,%V%", -x, -h/2, h/2, x, -h/2, h/2), line)
	case "cyl":
		rx := w / 2
		ry := math.Min(12, math.Max(6, w/14))
		top, bottom := -h/2+ry, h/2-ry
		return path(Fmt("M%,%A%,% 0 0 1 %,%V%A%,% 0 0 1 %,%Z", -rx, top, rx, ry, rx, top, bottom, rx, ry, -rx, bottom), a) +
			linePath(Fmt("M%,%A%,% 0 0 0 %,%", -rx, top, rx, ry, rx, top), line)
	case "circle", "sm-circ":
		return Fmt(`<circle r="%"`, w/2) + a + `/>`
	case "dbl-circ":
		return Fmt(`<circle r="%"`, w/2) + a + Fmt(`/><circle r="%" fill="none"`, w/2-5) + line + `/>`
	case "ellipse":
		return Fmt(`<ellipse rx="%" ry="%"`, w/2, h/2) + a + `/>`
	case "diam":
		return poly([]float64{0, -h / 2, w / 2, 0, 0, h / 2, -w / 2, 0}, a)
	case "hex":
		m := h / 4
		return poly([]float64{-w/2 + m, -h / 2, w/2 - m, -h / 2, w / 2, 0, w/2 - m, h / 2, -w/2 + m, h / 2, -w / 2, 0}, a)
	case "odd":
		notch := h / 4
		return poly([]float64{-w / 2, -h / 2, w / 2, -h / 2, w / 2, h / 2, -w / 2, h / 2, -w/2 + notch, 0}, a)
	case "lean-r":
		s := h / 4
		return poly([]float64{-w/2 + s, -h / 2, w / 2, -h / 2, w/2 - s, h / 2, -w / 2, h / 2}, a)
	case "lean-l":
		s := h / 4
		return poly([]float64{-w / 2, -h / 2, w/2 - s, -h / 2, w / 2, h / 2, -w/2 + s, h / 2}, a)
	case "trap-b":
		s := h / 4
		return poly([]float64{-w/2 + s, -h / 2, w/2 - s, -h / 2, w / 2, h / 2, -w / 2, h / 2}, a)
	case "trap-t":
		s := h / 4
		return poly([]float64{-w / 2, -h / 2, w / 2, -h / 2, w/2 - s, h / 2, -w/2 + s, h / 2}, a)
	case "text":
		return rect(w, h, ` fill="none" stroke="none"`, "")
	case "f-circ":
		return Fmt(`<circle r="%" fill="var(--_l)"`, w/2) + line + `/>`
	case "fr-circ":
		return Fmt(`<circle r="%"`, w/2) + a + Fmt(`/><circle r="%" fill="var(--_l)"`, w/2-4) + line + `/>`
	case "fork":
		return rect(w, h, ` fill="var(--_l)"`+line, ` rx="2"`)
	case "notch-rect":
		c := 10.0
		return poly([]float64{-w/2 + c, -h / 2, w / 2, -h / 2, w / 2, h / 2, -w / 2, h / 2, -w / 2, -h/2 + c}, a)
	case "lin-rect":
		return rect(w, h, Rounded(a), "") + linePath(Fmt("M%,%V%", -w/2+8, -h/2, h/2), line)
	case "div-rect":
		return rect(w, h, Rounded(a), "") + linePath(Fmt("M%,%H%", -w/2, -h/2+8, w/2), line)
	case "win-pane":
		return rect(w, h, Rounded(a), "") + linePath(Fmt("M%,%V%M%,%H%", -w/2+8, -h/2, h/2, -w/2, -h/2+8, w/2), line)
	case "tri":
		return poly([]float64{0, -h / 2, w / 2, h / 2, -w / 2, h / 2}, a)
	case "flip-tri":
		return poly([]float64{-w / 2, -h / 2, w / 2, -h / 2, 0, h / 2}, a)
	case "sl-rect":
		return poly([]float64{-w / 2, -h/2 + 10, w / 2, -h / 2, w / 2, h / 2, -w / 2, h / 2}, a)
	case "notch-pent":
		c := 10.0
		return poly([]float64{-w/2 + c, -h / 2, w/2 - c, -h / 2, w / 2, -h/2 + c, w / 2, h / 2, -w / 2, h / 2, -w / 2, -h/2 + c}, a)
	case "hourglass":
		return poly([]float64{-w / 2, -h / 2, w / 2, -h / 2, -w / 2, h / 2, w / 2, h / 2}, a)
	case "delay":
		r := h / 2
		return path(Fmt("M%,%H%A%,% 0 0 1 %,%H%Z", -w/2, -r, w/2-r, r, r, w/2-r, r, -w/2), a)
	case "h-cyl":
		ry := h / 2
		rx := math.Min(12, h/4)
		l, r := -w/2+rx, w/2-rx
		return path(Fmt("M%,%H%A%,% 0 0 1 %,%H%A%,% 0 0 1 %,%Z", l, -ry, r, rx, ry, r, ry, l, rx, ry, l, -ry), a) +
			linePath(Fmt("M%,%A%,% 0 0 0 %,%", r, -ry, rx, ry, r, ry), line)
	case "cross-circ":
		r := w / 2
		k := r * sqrt1_2
		return Fmt(`<circle r="%"`, r) + a + `/>` + linePath(Fmt("M%,%L%,%M%,%L%,%", -k, -k, k, k, k, -k, -k, k), line)
	case "st-rect":
		bw, bh := w-8, h-8
		ra := Rounded(a)
		var out strings.Builder
		for i := 0; i < 3; i++ {
			out.WriteString(Fmt(`<rect x="%" y="%" width="%" height="%"`, -w/2+float64(2-i)*4, -h/2+float64(i)*4, bw, bh))
			out.WriteString(ra)
			out.WriteString(`/>`)
		}
		return out.String()
	case "doc":
		return wave(w, h, a)
	case "flag":
		x, y, q := w/2, h/2-8, w/4
		return path(Fmt("M%,%q%,-10 %,0t%,0V%q%,10 %,0t%,0Z", -x, -y, q, 2*q, 2*q, y, -q, -2*q, -2*q), a)
	case "datastore":
		return rect(w, h, strings.Replace(a, `stroke="var(--_b)"`, `stroke="none"`, 1), "") +
			linePath(Fmt("M%,%H%M%,%H%", -w/2, -h/2, w/2, -w/2, h/2, w/2), line)
	case "folder":
		x, y := w/2, h/2
		tab := math.Min(w*0.4, 48)
		return path(Fmt("M%,%H%L%,%H%V%H%Z", -x, -y, -x+tab, -x+tab+8, -y+8, x, y, -x), a)
	case "bucket":
		x, y, ry, taper := w/2, h/2, 5.0, h/6
		return path(Fmt("M%,%A%,% 0 0 1 %,%L%,%A%,% 0 0 1 %,%Z", -x, -y+ry, x, ry, x, -y+ry, x-taper, y-ry, x-taper, ry, -x+taper, y-ry), a) +
			linePath(Fmt("M%,%A%,% 0 0 0 %,%", -x, -y+ry, x, ry, x, -y+ry), line)
	case "console":
		return rect(w, h, Rounded(a), "") +
			linePath(Fmt("M%,%H%M%,%l3,2.5l-3,2.5M%,%h4", -w/2, -h/2+12, w/2, -w/2+7, -h/2+4, -w/2+13, -h/2+9), line)
	case "browser":
		var out strings.Builder
		out.WriteString(rect(w, h, Rounded(a), ""))
		out.WriteString(linePath(Fmt("M%,%H%", -w/2, -h/2+12, w/2), line))
		for i := 0; i < 3; i++ {
			out.WriteString(Fmt(`<circle cx="%" cy="%" r="1.5" fill="none"`, -w/2+8+float64(i)*7, -h/2+6))
			out.WriteString(line)
			out.WriteString(`/>`)
		}
		return out.String()
	case "person":
		top := -h / 2
		return Fmt(`<rect x="%" y="%" width="%" height="%" rx="12"`, -w/2, top+26, w, h-26) + a +
			Fmt(`/><circle cy="%" r="13"`, top+14) + a + `/>`
	case "bang":
		const spikes = 14
		pts := make([]float64, 0, spikes*4)
		for i := 0; i < spikes*2; i++ {
			angle := (math.Pi*float64(i))/spikes - math.Pi/2
			k := 0.82
			if i%2 == 0 {
				k = 1
			}
			pts = append(pts, js.Cos(angle)*(w/2)*k, js.Sin(angle)*(h/2)*k)
		}
		return poly(pts, a)
	case "cloud":
		x, y := w/2, h/2
		r := float64(y * 0.55)
		return path(Fmt("M%,%A%,% 0 0 1 %,%A%,% 0 0 1 %,%A%,% 0 0 1 %,%A%,% 0 0 1 %,%Z",
			-x+r, y, r, r, -x+float64(r*0.6), -y*0.1, x*0.42, y*0.7, -x*0.1, -y*0.72, x*0.4, y*0.62, x*0.62, -y*0.42, r*1.05, r*1.05, x-r, y), a)
	case "brace":
		return rect(w, h, ` fill="none" stroke="none"`, "") + brace(-w/2+12, h, -1, line)
	case "brace-r":
		return rect(w, h, ` fill="none" stroke="none"`, "") + brace(w/2-12, h, 1, line)
	case "braces":
		return rect(w, h, ` fill="none" stroke="none"`, "") + brace(-w/2+12, h, -1, line) + brace(w/2-12, h, 1, line)
	case "bolt":
		return poly([]float64{w * 0.15, -h / 2, -w / 2, h * 0.08, -w * 0.05, h * 0.08, -w * 0.15, h / 2, w / 2, -h * 0.08, w * 0.05, -h * 0.08}, a)
	case "lin-cyl":
		rx := w / 2
		ry := math.Min(12, math.Max(6, w/14))
		top, bottom := -h/2+ry, h/2-ry
		return path(Fmt("M%,%A%,% 0 0 1 %,%V%A%,% 0 0 1 %,%Z", -rx, top, rx, ry, rx, top, bottom, rx, ry, -rx, bottom), a) +
			linePath(Fmt("M%,%A%,% 0 0 0 %,%M%,%A%,% 0 0 0 %,%", -rx, top, rx, ry, rx, top, -rx, top+8, rx, ry, rx, top+8), line)
	case "curv-trap":
		x, y, k := w/2, h/2, float64(h*0.3)
		return path(Fmt("M%,%H%A%,% 0 0 1 %,%H%L%,0Z", -x+k, -y, x-k, k, y, x-k, y, -x+k, -x), a)
	case "docs":
		wv := wave(w-8, h-8, a)
		var out strings.Builder
		for i := 0; i < 3; i++ {
			out.WriteString(`<g transform="translate(` + js.Int((1-i)*4) + `,` + js.Int((i-1)*4) + `)">`)
			out.WriteString(wv)
			out.WriteString(`</g>`)
		}
		return out.String()
	case "bow-rect":
		x, y, k := w/2, h/2, float64(h*0.2)
		return path(Fmt("M%,%H%A%,% 0 0 0 %,%H%A%,% 0 0 1 %,%Z", -x+k, -y, x, k, y, x, y, -x+k, k, y, -x+k, -y), a)
	case "tag-rect":
		return rect(w, h, Rounded(a), "") + linePath(Fmt("M%,%L%,%", w/2-12, h/2, w/2, h/2-12), line)
	case "tag-doc":
		return wave(w, h, a) + linePath(Fmt("M%,%L%,%", w/2-12, h/2-14, w/2, h/2-26), line)
	case "lin-doc":
		return wave(w, h, a) + linePath(Fmt("M%,%V%", -w/2+8, -h/2, h/2-6), line)
	case "collapsedGroup":
		ra := Rounded(a)
		return Fmt(`<rect x="%" y="%" width="%" height="%"`, -w/2+6, -h/2+8, w-12, h-8) + ra +
			Fmt(`/><rect x="%" y="%" width="%" height="%"`, -w/2, -h/2, w, h-4) + ra + `/>`
	default:
		return rect(w, h, Rounded(a), "")
	}
}

func ShapeInset(shape string, w, h float64, side int, t float64) float64 {
	odd := side&1 != 0
	switch shape {
	case "stadium":
		if odd {
			return bulge(t, h/2, h/2)
		}
	case "cyl", "lin-cyl":
		return capInset(w, side, t)
	case "circle", "dbl-circ", "ellipse", "sm-circ", "f-circ", "fr-circ", "cross-circ":
		return roundInset(w, h, side, t)
	case "diam":
		if odd {
			return (math.Abs(t) * w) / h
		}
		return (math.Abs(t) * h) / w
	case "hex":
		if odd {
			return math.Abs(t) / 2
		}
	case "odd":
		if side == 3 {
			return h / 4
		}
	case "lean-r", "lean-l", "trap-b", "trap-t":
		if odd {
			return h / 8
		}
	case "tri", "flip-tri", "bolt":
		if odd {
			return w / 4
		}
	case "sl-rect":
		if side == 0 {
			return 5
		}
	case "hourglass":
		if odd {
			return w / 2
		}
	case "doc", "docs", "tag-doc", "lin-doc":
		if side == 2 {
			return 10
		}
	case "flag":
		if !odd {
			return 8
		}
	case "bucket":
		if odd {
			return h / 12
		}
	case "bang":
		return 3
	case "cloud":
		if odd {
			return 2
		}
		return 1
	case "bow-rect":
		if side == 1 {
			return h * 0.2
		}
	}
	return 0
}

// ShapeSpan is how much of a side of the shape edges may spread along, when the flow runs down or, if `sideways`, across.
func ShapeSpan(shape string, w, h float64, sideways bool) float64 {
	var v float64
	switch shape {
	case "rect", "rounded", "fr-rect", "text", "notch-rect", "lin-rect", "div-rect", "win-pane", "notch-pent", "datastore", "console", "browser", "tag-rect":
		v = flat(w, h, sideways)
	case "stadium":
		if sideways {
			v = h * 0.6
		} else {
			v = w - h
		}
	case "cyl":
		if sideways {
			v = h - 2*shapeCorner - 12
		} else {
			v = w * 0.6
		}
	case "lin-cyl":
		if sideways {
			v = h - 2*shapeCorner - 20
		} else {
			v = w * 0.6
		}
	case "circle", "dbl-circ", "ellipse", "diam", "sm-circ", "f-circ", "fr-circ", "cross-circ":
		v = roundSpan(w, h, sideways)
	case "hex":
		if sideways {
			v = h * 0.5
		} else {
			v = w - h/2 - shapeCorner
		}
	case "odd":
		if !sideways {
			v = w - 2*shapeCorner
		}
	case "lean-r", "lean-l", "trap-b", "trap-t":
		if !sideways {
			v = w - float64(2*(h/4)) - 2*shapeCorner
		}
	case "fork":
		if sideways {
			v = h - 8
		} else {
			v = w - 8
		}
	case "st-rect":
		if sideways {
			v = h - 2*shapeCorner - 8
		} else {
			v = w - 2*shapeCorner - 8
		}
	}
	return math.Max(0, v)
}

func ShapeHasLabel(shape string) bool {
	switch shape {
	case "sm-circ", "f-circ", "fr-circ", "fork", "hourglass", "cross-circ", "bolt":
		return false
	}
	return true
}

// ShapeFilled reports whether a shape takes a style's fill.
func ShapeFilled(shape string) bool {
	switch shape {
	case "text", "brace", "brace-r", "braces":
		return false
	}
	return true
}

// EndSide is the side of a node's layout box that a route end lies on: 0 top, 1 right, 2 bottom, 3 left, or -1 for none.
func EndSide(route []float64, at int, c *layout.CNode) int {
	dx := route[at] - c.X
	dy := route[at+1] - c.Y
	if math.Abs(math.Abs(dy)-c.H/2) < 0.5 {
		if dy < 0 {
			return 0
		}
		return 2
	}
	if math.Abs(math.Abs(dx)-c.W/2) < 0.5 {
		if dx < 0 {
			return 3
		}
		return 1
	}
	return -1
}

// ShapeView is the shape drawn in a node and its drawn size.
type ShapeView struct {
	Shape string
	W, H  float64
}

// InsetRoute moves a route end from a node's layout box onto the outline of the shape drawn in it.
func InsetRoute(route []float64, at int, view ShapeView, c *layout.CNode) {
	if c.IsGroup {
		return
	}
	side := EndSide(route, at, c)
	if side == 0 || side == 2 {
		amount := ShapeInset(view.Shape, view.W, view.H, side, route[at]-c.X) + (c.H-view.H)/2
		if side == 0 {
			route[at+1] += amount
		} else {
			route[at+1] -= amount
		}
	} else if side >= 0 {
		amount := ShapeInset(view.Shape, view.W, view.H, side, route[at+1]-c.Y) + (c.W-view.W)/2
		if side == 3 {
			route[at] += amount
		} else {
			route[at] -= amount
		}
	}
}
