package phone

import (
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui/arrange"
)

var glideTime = ui.Animation{Duration: 112 * time.Millisecond, Ease: ui.EaseOut}

func (p *stagePart) glide(id string, at func() arrange.Rect) func() arrange.Rect {
	st := p.st
	c := ui.Current()
	first := ui.Untrack(at)
	edges := []*ui.Animated{
		ui.NewAnimated(first.X, glideTime), ui.NewAnimated(first.Y, glideTime),
		ui.NewAnimated(first.W, glideTime), ui.NewAnimated(first.H, glideTime),
	}
	if provisional(st.real(id)) && !c.Preferences().ReduceMotion {
		for _, g := range p.view.Peek().tree.Grips(p.view.Peek().box) {
			if g.Split.B.Pane != id {
				continue
			}
			axis, pos, size := 1, first.Y, first.H
			if g.Split.Row {
				axis, pos, size = 0, first.X, first.W
			}
			edges[axis].Jump(pos + 0.92*size)
			edges[axis+2].Jump(0.08 * size)
			edges[axis].Animate(pos, glideTime)
			edges[axis+2].Animate(size, glideTime)
			break
		}
	}
	ui.OnCleanup(func() {
		for _, edge := range edges {
			edge.Stop()
		}
	})
	ui.Watch(func() arrange.Rect {
		r := at()
		p.drag.Get()
		if d := st.drag; d != nil && d.Live && d.Pane.ID == st.real(id) {
			box := p.view.Get().box
			r.X = max(box.X, min(r.X+st.finger.X-st.grab.X, box.X+box.W-r.W))
			r.Y = max(box.Y, min(r.Y+st.finger.Y-st.grab.Y, box.Y+box.H-r.H))
		}
		return r
	}, func(to, _ arrange.Rect) {
		if to.W <= 0 || to.H <= 0 {
			return
		}
		direct := st.pull != nil || st.drag != nil || p.slide.on.Peek() || c.Preferences().ReduceMotion
		for i, v := range []float32{to.X, to.Y, to.W, to.H} {
			edge := edges[i]
			if direct {
				edge.Jump(v)
			} else if edge.Target() != v {
				edge.Jump(edge.Peek() + (v-edge.Peek())*0.08)
				edge.Animate(v, glideTime)
			}
		}
	})
	return func() arrange.Rect {
		return arrange.Rect{X: edges[0].Get(), Y: edges[1].Get(), W: edges[2].Get(), H: edges[3].Get()}
	}
}
