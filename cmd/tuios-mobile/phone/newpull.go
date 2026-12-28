package phone

import (
	"math"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

type pullSample struct {
	at time.Time
	p  ui.Point
}

func pullVelocity(samples []pullSample, middle bool, now time.Time) float32 {
	end := samples[0]
	if middle && now.Sub(end.at) > 50*time.Millisecond {
		return 0
	}
	first := end
	for _, p := range samples[1:] {
		if end.at.Sub(p.at) > 100*time.Millisecond {
			break
		}
		first = p
	}
	seconds := end.at.Sub(first.at).Seconds()
	if seconds <= 0 {
		return 0
	}
	dy := end.p.Y - first.p.Y
	if !middle {
		return dy / float32(seconds)
	}
	vx, vy := float32(float64(end.p.X-first.p.X)/seconds), float32(float64(dy)/seconds)
	if speed := math.Hypot(float64(vx), float64(vy)); speed > 8000 {
		vy *= float32(8000 / speed)
	}
	return vy
}

func (a *App) newPull(back, panel ui.Element, detent func() float32) {
	c := ui.Current()
	size, tall := c.Size(), panel.Size()
	span := func() float32 {
		if a.inMiddle() {
			return tall.Get().Height
		}
		return detent() * size.Get().Height
	}
	offset := ui.NewAnimated(0, sheetSpring)
	var last [8]pullSample
	var n int
	var from ui.Point
	var start float32
	var moved bool
	ui.Watch(size.Get, func(_, _ ui.Size) {
		n = 0
		offset.Jump(0)
		offset.Stop()
	})
	ui.Watch(span, func(now, was float32) {
		if n > 0 && !a.inMiddle() {
			start -= now - was
			offset.Jump(offset.Peek() + now - was)
		}
	})
	back.Style(s.Background(func() s.Color {
		fraction := float32(1)
		if !a.inMiddle() {
			fraction = min(1, max(0, 1-offset.Get()/max(1, span())))
		}
		return s.RGBA(0, 0, 0, 0.4*fraction)
	}))
	panel.Style(ui.LivePose(ui.AnimatedPose{Y: offset})).DragAxis(s.Vertical).OnPointer(func(ev ui.PointerEvent) {
		if ev.Button != 0 {
			return
		}
		middle := a.inMiddle()
		p, now := ev.Window, c.Now()
		if ev.Kind == ui.PointerPress {
			offset.Stop()
			from, start, moved = p, p.Y-offset.Peek(), false
			n = 0
		} else if n == 0 {
			return
		}
		if middle && ev.Kind == ui.PointerMove && !moved {
			dx, dy := p.X-from.X, p.Y-from.Y
			if dx*dx+dy*dy < 9 {
				return
			}
			moved = true
		}
		if !middle || n == 0 || last[0].p != p {
			copy(last[1:], last[:len(last)-1])
			last[0] = pullSample{now, p}
			n = min(n+1, len(last))
		}
		height := ui.Untrack(span)
		switch ev.Kind {
		case ui.PointerMove:
			if middle {
				offset.Jump(ui.Rubberband(p.Y-start, 0, 4000, size.Peek().Height))
				return
			}
			dy := p.Y - from.Y
			if n == 2 {
				start += dy
			}
			moved = moved || dy > 8 || dy < -8
			pos := p.Y - start
			edge := min(height, max(0, pos))
			offset.Jump(edge + (pos-edge)/3)
		case ui.PointerRelease, ui.PointerCancel:
			count := n
			n = 0
			if ev.Kind == ui.PointerCancel || !moved {
				offset.Stop()
				offset.Set(0)
				return
			}
			if !middle {
				count = min(count, 4)
			}
			v := pullVelocity(last[:count], middle, now)
			pos := offset.Peek()
			window := size.Peek().Height
			var dismiss bool
			if middle {
				dismiss = ui.Project(pos, v) > min(window, height)*pullAway
			} else {
				to := pos + 2*(v*0.15)
				rest := height - ui.Untrack(detent)*window
				dismiss = math.Abs(float64(height-to)) < math.Abs(float64(rest-to))
			}
			if dismiss {
				a.newOpen.Set(false)
				return
			}
			motion := sheetSpring
			motion.Spring.Velocity = v
			offset.Animate(0, motion)
		}
	})
}
