package app

import (
	"strconv"
	"strings"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/layout"
	"tuios.dev/ui/token"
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
		if m.Action == ui.Wheel {
			for i, a := range r.at {
				if i < len(r.owner) && r.owner[i] >= 0 && inRect(a, m.X, m.Y) {
					return r.fields[r.owner[i]].update(ev)
				}
			}
			return ui.Action{}
		}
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
	name   kit.Input
	branch kit.Input
	sent   string
	create cell.Rect
	cols   []cell.Rect
	packed []cell.Rect
	hs     []int
	scroll kit.Scroll
	shown  int
	panels []panel
	late   []func(f *ui.Frame, bounds cell.Rect)
	now    time.Time
	modal  func(ui.Event) ui.Action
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
	d.addField()
	d.addCombobox()
	d.addTags()
	d.addCalendar()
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

func (d *formsDemo) Update(ev ui.Event) ui.Action {
	if d.modal != nil {
		return d.modal(ev)
	}
	if ev.Kind == ui.MouseEvent && ev.Mouse.Action == ui.Wheel {
		if a := d.ring.update(ev); a.Used() {
			return a
		}
	}
	if ev.Kind == ui.MouseEvent || ev.Is("pgup", "pgdown") {
		if a := d.scroll.Update(ev); a.Used() {
			return a
		}
	}
	return d.ring.update(ev)
}

func (d *formsDemo) Draw(f *ui.Frame, r cell.Rect) {
	d.now = f.Now
	area := layout.Inset(r, 0, 0, 2, 1)
	d.cols = layout.Grid(cell.Rect{X: area.X + 1, W: area.W - 3, H: 1 << 14}, 3, 30, 4, d.cols)
	d.hs = d.hs[:0]
	for _, p := range d.panels {
		d.hs = append(d.hs, p.height(d.cols[0].W))
	}
	d.packed = layout.Pack(d.cols, 2, d.hs, d.packed)
	bottom := 0
	for _, a := range d.packed {
		if !a.Empty() {
			bottom = max(bottom, a.Y+a.H)
		}
	}
	d.scroll.SetSize(bottom+2, area.H)
	if d.ring.cur != d.shown {
		d.shown = d.ring.cur
		for i, a := range d.packed {
			if i < len(d.ring.owner) && d.ring.owner[i] == d.ring.cur && !a.Empty() {
				d.scroll.Reveal(a.Y+a.H+1, 0)
				d.scroll.Reveal(a.Y, 0)
			}
		}
	}
	d.scroll.Draw(f, area, func(f *ui.Frame, view cell.Rect, first int) {
		d.ring.at = d.ring.at[:0]
		prev := f.Cut(view)
		for i, p := range d.panels {
			a := d.packed[i]
			if a.Empty() {
				d.ring.at = append(d.ring.at, a)
				continue
			}
			a.Y += view.Y + 1 - first
			shown := a.Intersect(view)
			d.ring.at = append(d.ring.at, shown)
			if !shown.Empty() {
				p.render(f, a)
			}
		}
		f.Restore(prev)
	})
	for _, fn := range d.late {
		fn(f, r)
	}
	hint := "] and [ move the focus. A click focuses a part."
	if d.scroll.Overflows() {
		hint = "] and [ move the focus. The wheel and the page keys scroll."
	}
	f.TextCut(r.X+2, r.Y+r.H-1, hint, f.Style(ui.TextFaint, 0), r.W-4)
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
			fields := [2]*kit.NumberInput{&d.count, &d.delay}
			next := focus
			if ev.Is("tab") {
				next = 1 - focus
			} else if m := ev.Mouse; ev.Kind == ui.MouseEvent && m.Action == ui.Press && m.Button == ui.Left && inRect(fields[1-focus].Rect(), m.X, m.Y) {
				next = 1 - focus
			}
			if next != focus {
				fields[focus].Update(ui.Key("tab"))
				focus = next
				d.count.Focused, d.delay.Focused = focus == 0, focus == 1
				if ev.Is("tab") {
					return ui.Action{Kind: ui.Handled}
				}
			}
			if ev.Kind == ui.MouseEvent {
				if a := d.count.Update(ev); a.Used() {
					return a
				}
				return d.delay.Update(ev)
			}
			return fields[focus].Update(ev)
		},
		func(on bool) { d.count.Focused, d.delay.Focused = on && focus == 0, on && focus == 1 })
}

func (d *formsDemo) addField() {
	d.name = kit.Input{ID: hit.Key("gallery.field.name"), Name: "agent name", Placeholder: "fix-focus-ring", Quiet: true,
		Validate: func(s string) string {
			switch {
			case s == "":
				return "Type a name for the agent."
			case strings.ContainsAny(s, " /"):
				return "Use letters, digits and dashes."
			}
			return ""
		}}
	d.branch = kit.Input{ID: hit.Key("gallery.field.branch"), Name: "branch", Quiet: true,
		Validate: func(s string) string {
			if s == "main" {
				return "Pick a branch other than main."
			}
			return ""
		}}
	d.branch.SetValue("main")
	focus, on := 0, false
	nameF := kit.Field{Label: "Name", Required: true, Help: "Shown on the pane and in the rail."}
	branchF := kit.Field{Label: "Branch", Optional: true, Help: "A new worktree starts from it."}
	state := func(i int) token.State {
		if on && focus == i {
			return token.Focused
		}
		return 0
	}
	d.add(panel{title: "Form field", note: "↵ checks", rows: func(w int) int {
		nameF.Error, branchF.Error = d.name.Message(), d.branch.Message()
		return nameF.Height(w, 1) + branchF.Height(w, 1) + 3
	},
		draw: func(f *ui.Frame, r cell.Rect) {
			nameF.Error, branchF.Error = d.name.Message(), d.branch.Message()
			d.name.Draw(f, nameF.Draw(f, r, 1), state(0))
			r.Y += nameF.Height(r.W, 1) + 1
			d.branch.Draw(f, branchF.Draw(f, r, 1), state(1))
			y := r.Y + branchF.Height(r.W, 1) + 1
			d.create = cell.Rect{X: r.X, Y: y, W: kit.ButtonWidth("Create"), H: 1}
			kit.Button(f, r.X, y, "Create", kit.Primary, 0)
			if d.sent != "" {
				f.TextCut(r.X+d.create.W+2, y, d.sent, f.Style(ui.TextMuted, 0), r.W-d.create.W-2)
			}
		}},
		func(ev ui.Event) ui.Action {
			submit := func() ui.Action {
				d.sent = ""
				if kit.Check(&d.name, &d.branch) {
					d.sent = "Started " + d.name.Value() + "."
				}
				return ui.Action{Kind: ui.Handled}
			}
			if ev.Kind == ui.MouseEvent {
				m := ev.Mouse
				if m.Action == ui.Press && m.X >= d.create.X && m.X < d.create.X+d.create.W && m.Y == d.create.Y {
					return submit()
				}
				if a := d.name.Update(ev); a.Used() {
					focus = 0
					return a
				}
				if a := d.branch.Update(ev); a.Used() {
					focus = 1
					return a
				}
				return ui.Action{}
			}
			switch {
			case ev.Is("tab"):
				focus = 1 - focus
				return ui.Action{Kind: ui.Handled}
			case ev.Is("enter"):
				return submit()
			}
			if focus == 0 {
				return d.name.Update(ev)
			}
			return d.branch.Update(ev)
		},
		func(o bool) { on = o })
}

func (d *formsDemo) addCombobox() {
	cb := kit.Combobox{ID: hit.Key("gallery.combobox"), Name: "language", Value: -1, Placeholder: "Pick a language",
		Options: []string{"Go", "Rust", "Zig", "TypeScript", "Python", "Haskell", "OCaml", "Elixir", "Swift", "Kotlin", "Gleam"}}
	picked := ""
	d.add(panel{title: "Combobox", note: "type to filter", rows: func(int) int { return 4 },
		draw: func(f *ui.Frame, r cell.Rect) {
			f.TextCut(r.X, r.Y, "Language", f.Style(ui.TextStrong, 0), r.W)
			cb.Draw(f, cell.Rect{X: r.X, Y: r.Y + 2, W: min(r.W, 28), H: 1})
			if picked != "" {
				f.TextCut(r.X, r.Y+4, "Picked "+picked+".", f.Style(ui.TextMuted, 0), r.W)
			}
		}},
		func(ev ui.Event) ui.Action {
			a := cb.Update(ev)
			if a.Kind == ui.Change {
				picked = a.Text
			}
			return a
		},
		func(on bool) {
			cb.Focused = on
			if !on && cb.IsOpen() {
				cb.Close()
			}
		})
	d.late = append(d.late, func(f *ui.Frame, bounds cell.Rect) { cb.DrawMenu(f, bounds) })
}

func (d *formsDemo) addTags() {
	tags := kit.TagInput{ID: hit.Key("gallery.tags"), Name: "labels", Tags: []string{"bug", "ui"}, Placeholder: "Add a label", Max: 6,
		Validate: func(s string) string {
			if strings.ContainsAny(s, " /") {
				return "Use one word per label."
			}
			return ""
		}}
	fl := kit.Field{Label: "Labels", Help: "Enter or a comma adds a label."}
	d.add(panel{title: "Tag input", note: "⌫ removes", rows: func(w int) int { return fl.Height(w, 1) },
		draw: func(f *ui.Frame, r cell.Rect) {
			fl.Error = tags.Message()
			tags.Draw(f, fl.Draw(f, r, 1))
		}},
		tags.Update,
		func(on bool) { tags.Focused = on })
}

func (d *formsDemo) addCalendar() {
	cal := kit.Calendar{ID: hit.Key("gallery.calendar"), Name: "due date", WeekStart: time.Monday}
	d.add(panel{title: "Date picker", note: "arrows move, ↵ picks", rows: func(int) int { return kit.CalendarHeight + 2 },
		draw: func(f *ui.Frame, r cell.Rect) {
			cal.Draw(f, cell.Rect{X: r.X, Y: r.Y, W: kit.CalendarWidth, H: kit.CalendarHeight})
			text := "Pick a due date."
			if !cal.Value.IsZero() {
				text = "Due " + cal.Value.Format("Monday 2 January") + "."
			}
			f.TextCut(r.X, r.Y+kit.CalendarHeight+1, text, f.Style(ui.TextMuted, 0), r.W)
		}},
		cal.Update,
		func(on bool) { cal.Focused = on })
}
