package app

import (
	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/layout"
)

func init() {
	register(Page{Name: "forms", Order: 2, New: newFormsDemo})
}

type focusPart struct {
	update func(ui.Event) ui.Action
	focus  func(bool)
}

type focusRing struct {
	fields []focusPart
	at     []cell.Rect
	owner  []int
	cur    int
}

func (r *focusRing) set(i int) {
	if len(r.fields) == 0 {
		return
	}
	r.cur = (i%len(r.fields) + len(r.fields)) % len(r.fields)
	for k, fl := range r.fields {
		fl.focus(k == r.cur)
	}
}

func (r *focusRing) update(ev ui.Event) ui.Action {
	switch {
	case ev.Is("]"):
		r.set(r.cur + 1)
		return ui.Action{Kind: ui.Handled}
	case ev.Is("["):
		r.set(r.cur - 1)
		return ui.Action{Kind: ui.Handled}
	}
	if ev.Kind == ui.MouseEvent {
		m := ev.Mouse
		if m.Action == ui.Press {
			for i, a := range r.at {
				if i < len(r.owner) && r.owner[i] >= 0 && m.X >= a.X && m.Y >= a.Y && m.X < a.X+a.W && m.Y < a.Y+a.H {
					r.set(r.owner[i])
				}
			}
		}
		var out ui.Action
		for _, fl := range r.fields {
			if a := fl.update(ev); a.Used() {
				out = a
			}
		}
		return out
	}
	if len(r.fields) == 0 {
		return ui.Action{}
	}
	return r.fields[r.cur].update(ev)
}

type formsDemo struct {
	ring   focusRing
	radio  kit.RadioGroup
	cols   []cell.Rect
	hs     []int
	panels []panel
}

func newFormsDemo() Demo {
	d := &formsDemo{}
	d.radio = kit.RadioGroup{ID: hit.Key("gallery.radio"), Name: "plan", Value: 1, Options: []kit.RadioOption{
		{Label: "Hobby", Help: "One machine, no sharing"},
		{Label: "Team", Help: "Shared sessions for five people"},
		{Label: "Company", Help: "Ask us first", Disabled: true},
	}}
	d.ring.fields = []focusPart{
		{update: d.radio.Update, focus: func(on bool) { d.radio.Focused = on }},
	}
	d.ring.set(0)
	d.panels = []panel{
		{title: "Radio group", note: "↑↓ pick", rows: func(w int) int { return d.radio.Height(w) },
			draw: func(f *ui.Frame, r cell.Rect) { d.radio.Draw(f, r) }},
	}
	d.ring.owner = []int{0}
	return d
}

func (d *formsDemo) Update(ev ui.Event) ui.Action { return d.ring.update(ev) }

func (d *formsDemo) Draw(f *ui.Frame, r cell.Rect) {
	d.cols = layout.Grid(layout.Inset(r, 0, 2, 1, 2), 3, 30, 4, d.cols)
	d.hs = d.hs[:0]
	for _, p := range d.panels {
		d.hs = append(d.hs, p.height(d.cols[0].W))
	}
	d.ring.at = layout.Pack(d.cols, 2, d.hs, d.ring.at)
	for i, p := range d.panels {
		if !d.ring.at[i].Empty() {
			p.render(f, d.ring.at[i])
		}
	}
	f.TextCut(r.X+2, r.Y+r.H-1, "] and [ move the focus. A click focuses a part.", f.Style(ui.TextFaint, 0), r.W-4)
}
