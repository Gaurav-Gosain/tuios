package app

import (
	"strconv"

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
	volume kit.Slider
	fps    kit.Slider
	off    kit.Slider
	view   kit.ToggleGroup
	marks  kit.ToggleGroup
	count  kit.NumberInput
	delay  kit.NumberInput
	cols   []cell.Rect
	hs     []int
	panels []panel
}

func (d *formsDemo) add(p panel, update func(ui.Event) ui.Action, focus func(bool)) {
	d.panels = append(d.panels, p)
	if update == nil {
		d.ring.owner = append(d.ring.owner, -1)
		return
	}
	d.ring.fields = append(d.ring.fields, focusPart{update: update, focus: focus})
	d.ring.owner = append(d.ring.owner, len(d.ring.fields)-1)
}

func newFormsDemo() Demo {
	d := &formsDemo{}
	d.addRadio()
	d.addSlider()
	d.addToggle()
	d.addNumber()
	d.ring.set(0)
	return d
}

func (d *formsDemo) addRadio() {
	d.radio = kit.RadioGroup{ID: hit.Key("gallery.radio"), Name: "plan", Value: 1, Options: []kit.RadioOption{
		{Label: "Hobby", Help: "One machine, no sharing"},
		{Label: "Team", Help: "Shared sessions for five people"},
		{Label: "Company", Help: "Ask us first", Disabled: true},
	}}
	d.add(panel{title: "Radio group", note: "↑↓ pick", rows: func(w int) int { return d.radio.Height(w) },
		draw: func(f *ui.Frame, r cell.Rect) { d.radio.Draw(f, r) }},
		d.radio.Update, func(on bool) { d.radio.Focused = on })
}

func (d *formsDemo) addSlider() {
	d.volume = kit.Slider{ID: hit.Key("gallery.slider.volume"), Name: "volume", Max: 100, Step: 5, Value: 60,
		Format: func(v float64) string { return strconv.Itoa(int(v)) + "%" }}
	d.fps = kit.Slider{ID: hit.Key("gallery.slider.fps"), Name: "frame rate", Min: 30, Max: 240, Step: 30, Value: 120,
		Format: func(v float64) string { return strconv.Itoa(int(v)) + " fps" }}
	d.off = kit.Slider{ID: hit.Key("gallery.slider.off"), Name: "brightness", Max: 100, Value: 30, Disabled: true,
		Format: func(v float64) string { return strconv.Itoa(int(v)) + "%" }}
	both := func(ev ui.Event) ui.Action {
		if a := d.volume.Update(ev); a.Used() {
			return a
		}
		return d.fps.Update(ev)
	}
	d.add(panel{title: "Slider", note: "←→ step, drag", rows: func(int) int { return 8 },
		draw: func(f *ui.Frame, r cell.Rect) {
			f.Text(r.X, r.Y, "Volume", f.Style(ui.TextMuted, 0), r.W)
			d.volume.Draw(f, cell.Rect{X: r.X, Y: r.Y + 1, W: r.W, H: 1})
			f.Text(r.X, r.Y+3, "Frame rate", f.Style(ui.TextMuted, 0), r.W)
			d.fps.Draw(f, cell.Rect{X: r.X, Y: r.Y + 4, W: r.W, H: 1})
			f.Text(r.X, r.Y+6, "Brightness (disabled)", f.Style(ui.TextFaint, 0), r.W)
			d.off.Draw(f, cell.Rect{X: r.X, Y: r.Y + 7, W: r.W, H: 1})
		}},
		both, func(on bool) { d.volume.Focused = on })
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

func (d *formsDemo) addToggle() {
	d.view = kit.ToggleGroup{ID: hit.Key("gallery.toggle.view"), Name: "view", Value: 1, Items: []kit.ToggleItem{
		{Label: "List"}, {Label: "Board"}, {Label: "Table"}, {Label: "Map", Disabled: true}}}
	d.marks = kit.ToggleGroup{ID: hit.Key("gallery.toggle.marks"), Name: "text style", Multiple: true, On: []bool{true, false, true},
		Items: []kit.ToggleItem{{Label: "Bold"}, {Label: "Italic"}, {Label: "Underline"}}}
	focus := 0
	d.add(panel{title: "Toggle group", note: "←→ move, space flips", rows: func(int) int { return 7 },
		draw: func(f *ui.Frame, r cell.Rect) {
			f.Text(r.X, r.Y, "One of", f.Style(ui.TextMuted, 0), r.W)
			d.view.Draw(f, cell.Rect{X: r.X, Y: r.Y + 2, W: r.W, H: 1})
			f.Text(r.X, r.Y+4, "Any of", f.Style(ui.TextMuted, 0), r.W)
			d.marks.Draw(f, cell.Rect{X: r.X, Y: r.Y + 6, W: r.W, H: 1})
		}},
		func(ev ui.Event) ui.Action {
			if ev.Is("up", "down") {
				focus = 1 - focus
				d.view.Focused, d.marks.Focused = focus == 0, focus == 1
				return ui.Action{Kind: ui.Handled}
			}
			if ev.Kind == ui.MouseEvent {
				if a := d.view.Update(ev); a.Used() {
					return a
				}
				return d.marks.Update(ev)
			}
			if focus == 0 {
				return d.view.Update(ev)
			}
			return d.marks.Update(ev)
		},
		func(on bool) { d.view.Focused, d.marks.Focused = on && focus == 0, on && focus == 1 })
}

const numberSide = 32

func (d *formsDemo) addNumber() {
	d.count = kit.NumberInput{ID: hit.Key("gallery.number.count"), Name: "agents", Value: 3, Min: 1, Max: 12}
	d.delay = kit.NumberInput{ID: hit.Key("gallery.number.delay"), Name: "delay", Value: 1.25, Min: 0, Max: 10, Step: 0.25, Decimals: 2, Unit: "s"}
	focus := 0
	d.add(panel{title: "Number input", note: "↑↓ step, type", rows: func(w int) int {
		if w < numberSide {
			return 10
		}
		return 6
	},
		draw: func(f *ui.Frame, r cell.Rect) {
			lw, dy := 14, 0
			if r.W < numberSide {
				lw, dy = 0, 2
			}
			fw := min(18, r.W-lw)
			f.Text(r.X, r.Y, "Agents", f.Style(ui.TextMuted, 0), 14)
			d.count.Draw(f, cell.Rect{X: r.X + lw, Y: r.Y + dy, W: fw, H: 1})
			y := r.Y + 3 + dy
			f.Text(r.X, y, "Retry delay", f.Style(ui.TextMuted, 0), 14)
			d.delay.Draw(f, cell.Rect{X: r.X + lw, Y: y + dy, W: fw, H: 1})
			f.TextCut(r.X, y+dy+2, "1 to 12 agents. 0 to 10 s.", f.Style(ui.TextFaint, 0), r.W)
		}},
		func(ev ui.Event) ui.Action {
			if ev.Is("tab") {
				focus = 1 - focus
				d.count.Focused, d.delay.Focused = focus == 0, focus == 1
				return ui.Action{Kind: ui.Handled}
			}
			if ev.Kind == ui.MouseEvent {
				if a := d.count.Update(ev); a.Used() {
					return a
				}
				return d.delay.Update(ev)
			}
			if focus == 0 {
				return d.count.Update(ev)
			}
			return d.delay.Update(ev)
		},
		func(on bool) { d.count.Focused, d.delay.Focused = on && focus == 0, on && focus == 1 })
}
