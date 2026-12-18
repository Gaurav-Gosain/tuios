package app

import (
	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/token"
)

type caretPicker struct {
	mode, shape, blink kit.ToggleGroup
}

const caretPickerH = 9

func newCaretPicker(id string) caretPicker {
	return caretPicker{
		mode: kit.ToggleGroup{ID: hit.Key("gallery." + id + ".caret.mode"), Name: "caret", Items: []kit.ToggleItem{
			{Label: "Auto"}, {Label: "Terminal"}, {Label: "Drawn"}}},
		shape: kit.ToggleGroup{ID: hit.Key("gallery." + id + ".caret.shape"), Name: "caret shape", Items: []kit.ToggleItem{
			{Label: "Auto"}, {Label: "Bar"}, {Label: "Block"}, {Label: "Line"}}},
		blink: kit.ToggleGroup{ID: hit.Key("gallery." + id + ".caret.blink"), Name: "caret blink", Items: []kit.ToggleItem{
			{Label: "Auto"}, {Label: "Blink"}, {Label: "Steady"}}},
	}
}

var (
	caretLabels = [...]string{"cursor", "shape", "blink"}
	caretModes  = [...]ui.CursorMode{ui.CursorAuto, ui.CursorTerminal, ui.CursorDrawn}
	caretShapes = [...]ui.CursorShape{ui.ShapeDefault, ui.ShapeBar, ui.ShapeBlock, ui.ShapeUnderline}
	caretBlinks = [...]ui.Blink{ui.BlinkDefault, ui.BlinkOn, ui.BlinkOff}
)

func (p *caretPicker) Update(ev ui.Event) ui.Action {
	if ev.Is("alt+c") {
		p.mode.Value = (p.mode.Value + 1) % len(p.mode.Items)
		return ui.Action{Kind: ui.Change}
	}
	if ev.Kind != ui.MouseEvent {
		return ui.Action{}
	}
	for _, g := range []*kit.ToggleGroup{&p.mode, &p.shape, &p.blink} {
		if a := g.Update(ev); a.Used() {
			return a
		}
	}
	return ui.Action{}
}

func (p *caretPicker) Cursor() (ui.CursorMode, ui.CursorStyle) {
	return caretModes[p.mode.Value], ui.CursorStyle{Shape: caretShapes[p.shape.Value], Blink: caretBlinks[p.blink.Value]}
}

func (p *caretPicker) Draw(f *ui.Frame, r cell.Rect) {
	r.H = min(r.H, caretPickerH)
	if r.H < caretPickerH || r.W < 28 {
		return
	}
	prev := kit.Card(f, r, token.Surface)
	x, w := r.X+2, r.W-4
	f.Text(x, r.Y+1, "Caret", f.Style(ui.TextStrong, 0), w)
	f.TextR(r.X+r.W-2, r.Y+1, "alt c", f.Style(ui.TextFaint, 0))
	groups := [...]*kit.ToggleGroup{&p.mode, &p.shape, &p.blink}
	labels := true
	for i, g := range groups {
		labels = labels && g.Width()+2+ui.Width(caretLabels[i]) <= w
	}
	for i, g := range groups {
		y := r.Y + 3 + 2*i
		g.Draw(f, cell.Rect{X: x, Y: y, W: w, H: 1})
		if labels {
			f.TextR(x+w, y, caretLabels[i], f.Style(ui.TextFaint, 0))
		}
	}
	f.Restore(prev)
}
