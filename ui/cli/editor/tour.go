package editor

import (
	"slices"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

type tour struct {
	on bool
	at int
}

func (e *Editor) stops() []target {
	var out []target
	for _, t := range e.targets {
		switch t.id {
		case "cell", "add", "menu", "field", "wish", "idea":
			continue
		}
		if t.do == nil || t.tile <= -2 {
			continue
		}
		dup := false
		for _, o := range out {
			if o.r == t.r {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, t)
		}
	}
	return out
}

func (e *Editor) startTour() {
	if e.mode == starting || e.menu != nil || e.drag != nil || e.wish.look {
		return
	}
	if e.typing != nil && !e.endTyping(true) {
		return
	}
	from := e.barFrom
	if e.side != nil {
		e.side.press(&target{id: "side"})
		for i, t := range e.targets {
			if t.id == "panel" {
				from = i + 1
			}
		}
	}
	e.wish.on = false
	list, at := e.stops(), 0
	if from > 0 && from < len(e.targets) {
		at = -1
		for idx, t := range list {
			if slices.ContainsFunc(e.targets[from:], func(o target) bool { return o.r == t.r }) {
				at = idx
				break
			}
		}
		if e.side != nil && at+1 < len(list) {
			at++
		}
	}
	e.tour = tour{on: len(list) > 0, at: max(at, 0)}
}

func (e *Editor) tourKey(ev ui.Event) bool {
	switch {
	case ev.Is("f4") && !e.tour.on:
		e.startTour()
		return true
	case !e.tour.on:
		return false
	}
	list := e.stops()
	n := len(list)
	switch {
	case n == 0 || ev.Is("esc"):
		e.tour.on = false
	case ev.Is("right", "down", "tab", "f4"):
		e.tour.at = (e.tour.at + 1) % n
	case ev.Is("left", "up", "shift+tab"):
		e.tour.at = (min(e.tour.at, n) + n - 1) % n
	case ev.Is("enter", "space"):
		e.tour.on = false
		list[min(e.tour.at, n-1)].do()
	default:
		e.tour.on = false
		return false
	}
	return true
}

func (e *Editor) drawTour() {
	list := e.stops()
	if !e.tour.on || e.menu != nil || len(list) == 0 {
		return
	}
	p, h, r := &e.p, e.p.h, list[min(e.tour.at, len(list)-1)].r
	if r.W <= 2 {
		p.over(r.X-1, r.Y, "‹", h.ink, h.bg, true)
		p.over(r.X+1, r.Y, "›", h.ink, h.bg, true)
		return
	}
	p.mark(r, h.green, h.on)
}

func (p *paint) mark(r cell.Rect, bg, fg token.RGB) {
	b := p.f.Buf
	for y := r.Y; y < min(r.Y+r.H, b.H); y++ {
		for x := max(r.X, 0); x < min(r.X+r.W, b.W); x++ {
			c := b.At(x, y)
			if c.Rune >= 0xe000 && c.Rune < 0xf900 {
				c.Style = p.pen(bg, p.h.bg, 0)
			} else {
				c.Style = p.pen(fg, bg, cell.Bold)
			}
			b.Set(x, y, c)
		}
	}
	if r.H != 1 || r.Y < 0 || r.Y >= b.H {
		return
	}
	blank := func(x int) bool { return x >= 0 && x < b.W && (b.At(x, r.Y).Rune == ' ' || b.At(x, r.Y).Rune == 0) }
	at := r.X
	if c := b.At(max(r.X, 0), r.Y).Rune; c >= 0xe000 && c < 0xf900 {
		for at+2 < r.X+r.W && blank(at+1) {
			at++
		}
	}
	switch {
	case at > r.X:
		p.over(at, r.Y, "›", fg, bg, true)
	case blank(r.X - 1):
		p.over(r.X-1, r.Y, "›", p.h.ink, p.h.bg, true)
	}
}
