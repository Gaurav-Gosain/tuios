package phone

import (
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui/arrange"
)

func (p *stagePart) glide(id string, at func() arrange.Rect) func() arrange.Rect {
	st := p.st
	c := ui.Current()
	first := ui.Untrack(at)
	edges := []*ui.Animated{
		ui.NewAnimated(first.X, paneTime), ui.NewAnimated(first.Y, paneTime),
		ui.NewAnimated(first.W, paneTime), ui.NewAnimated(first.H, paneTime),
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
			edges[axis].Animate(pos, paneTime)
			edges[axis+2].Animate(size, paneTime)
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
			r.X += st.finger.X - st.grab.X
			r.Y += st.finger.Y - st.grab.Y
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
				edge.Animate(v, paneTime)
			}
		}
	})
	return func() arrange.Rect {
		return arrange.Rect{X: edges[0].Get(), Y: edges[1].Get(), W: edges[2].Get(), H: edges[3].Get()}
	}
}
