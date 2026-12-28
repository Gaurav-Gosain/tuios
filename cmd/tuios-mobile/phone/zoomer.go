package phone

import (
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

const (
	mostZoom = 8
	tapZoom  = 2.5
)

type zoomer struct {
	room func() ui.Rect
	fit  func() ui.Size
	k    *ui.Animated
	x, y *ui.Animated
	last ui.Point
}

func newZoomer(room func() ui.Rect, fit func() ui.Size) *zoomer {
	return &zoomer{room: room, fit: fit, k: ui.NewAnimated(1, sheetSpring), x: ui.NewAnimated(0, sheetSpring), y: ui.NewAnimated(0, sheetSpring)}
}

func (z *zoomer) large() bool { return z.k.Target() > 1.01 }

func (z *zoomer) held(k, x, y float32) (float32, float32) {
	in, size := z.room(), z.fit()
	mx, my := max(0, (size.Width*k-in.W)/2), max(0, (size.Height*k-in.H)/2)
	return max(-mx, min(x, mx)), max(-my, min(y, my))
}

func (z *zoomer) at(p ui.Point, k float32) (float32, float32, float32) {
	k = max(1, min(k, mostZoom))
	in, was := z.room(), z.k.Peek()
	cx, cy := p.X-in.W/2, p.Y-in.H/2
	x, y := z.held(k, cx-(cx-z.x.Peek())*k/was, cy-(cy-z.y.Peek())*k/was)
	return k, x, y
}

func (z *zoomer) pinch(p ui.Pinch) {
	k, x, y := z.at(ui.Point{X: p.X, Y: p.Y}, z.k.Peek()*p.Scale)
	z.k.Jump(k)
	z.x.Jump(x)
	z.y.Jump(y)
}

func (z *zoomer) double(p ui.Point) {
	if z.large() {
		z.whole()
		return
	}
	k, x, y := z.at(p, tapZoom)
	z.k.Set(k)
	z.x.Set(x)
	z.y.Set(y)
}

func (z *zoomer) pan(dx, dy float32) {
	x, y := z.held(z.k.Peek(), z.x.Peek()+dx, z.y.Peek()+dy)
	z.x.Jump(x)
	z.y.Jump(y)
}

func (z *zoomer) whole() {
	z.k.Set(1)
	z.x.Set(0)
	z.y.Set(0)
}

func (z *zoomer) pose() s.Attr {
	return s.Dynamic(func() s.Attr { return s.Of(s.Translate(z.x.Get(), z.y.Get()), s.Scale(z.k.Get())) })
}

func zooms(fit func(room ui.Size) ui.Size, content func()) ui.Element {
	box := ui.Box().Style(s.Grow(1), s.Overflow(s.Clip)).Role(ui.RoleImage)
	z := newZoomer(box.Bounds, func() ui.Size { b := box.Bounds(); return fit(ui.Size{Width: b.W, Height: b.H}) })
	box.OnPinch(z.pinch)
	box.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			z.last = ev.Window
			if ev.Clicks == 2 {
				z.double(ui.Point{X: ev.X, Y: ev.Y})
			}
		case ui.PointerMove:
			if z.large() {
				z.pan(ev.Window.X-z.last.X, ev.Window.Y-z.last.Y)
			}
			z.last = ev.Window
		}
	})
	box.Children(func() { ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), z.pose()).Children(content) })
	return box
}

func pictureIn(w, h float32, room ui.Size) ui.Size {
	if w <= 0 || h <= 0 || room.Width <= 0 || room.Height <= 0 {
		return ui.Size{}
	}
	k := min(room.Width/w, room.Height/h, 3)
	return ui.Size{Width: w * k, Height: h * k}
}

type speed struct {
	x, y float32
	at   time.Time
}

func (v *speed) moved(dx, dy float32, now time.Time) {
	since := float32(now.Sub(v.at).Seconds())
	v.at = now
	if since <= 0 || since > 0.1 {
		v.x, v.y = 0, 0
		return
	}
	v.x, v.y = v.x*0.4+dx/since*0.6, v.y*0.4+dy/since*0.6
}

func abs32(v float32) float32 { return max(v, -v) }
