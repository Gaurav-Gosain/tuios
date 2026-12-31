package app

import (
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/token"
)

func init() {
	register(Page{Name: "tour", Order: 14, New: newTourDemo})
}

type tourDemo struct {
	t    kit.Tour
	now  time.Time
	runs int
}

func newTourDemo() Demo {
	d := &tourDemo{t: kit.Tour{ID: hit.Key("gallery.tour"), Name: "tour", Steps: []kit.TourStep{
		{Title: "A short look around", Text: "Five steps show the parts of this page.", Note: "It takes less than one minute."},
		{Title: "Runs", Text: "Each row is one run, and the newest run is at the top.", Around: true},
		{Title: "Files", Text: "A letter marks each file that changed.", Around: true},
		{Title: "Start a run", Text: "Press `n` or click the button.", Around: true, Wait: true},
		{Title: "That is all", Text: "Press `o` to see the tour again.", Action: "Again", ActionKey: "a"},
	}}}
	d.t.Start(openedAt)
	d.t.Go(1)
	return d
}

func (d *tourDemo) Update(ev ui.Event) ui.Action {
	switch a := d.t.Update(ev); a.Kind {
	case ui.Dismiss:
		d.t.Close(d.now)
		return ui.Action{Kind: ui.Handled}
	case ui.Activate:
		if a.Index < len(d.t.Steps) {
			d.t.Go(0)
		} else {
			d.t.Close(d.now)
		}
		return ui.Action{Kind: ui.Handled}
	case ui.None:
	default:
		return a
	}
	click := ev.Kind == ui.MouseEvent && ev.Mouse.Action == ui.Press && !d.t.Steps[3].Target.Intersect(cell.Rect{X: ev.Mouse.X, Y: ev.Mouse.Y, W: 1, H: 1}).Empty()
	switch {
	case ev.Is("n") || click:
		d.runs++
		d.t.Did(d.now)
		return ui.Action{Kind: ui.Handled}
	case ev.Is("o") && !d.t.IsOpen():
		d.t.Start(d.now)
		return ui.Action{Kind: ui.Handled}
	}
	return ui.Action{}
}

func (d *tourDemo) Draw(f *ui.Frame, r cell.Rect) {
	d.now = f.Now
	runs, files := backdrop(f, cell.Rect{X: r.X, Y: r.Y + 1, W: r.W, H: r.H - 1})
	by := min(runs.Y+runs.H+2, r.Y+r.H-2)
	btn := cell.Rect{X: runs.X + 1, Y: by, W: kit.ButtonKeyWidth("n", "Start a run"), H: 1}
	kit.ButtonKey(f, btn.X, btn.Y, "n", "Start a run", kit.Secondary, token.State(0))
	if d.runs > 0 {
		f.TextCut(btn.X+btn.W+2, by, "Started.", f.Style(ui.TextFaint, 0), 10)
	}
	d.t.Steps[1].Target, d.t.Steps[2].Target, d.t.Steps[3].Target = runs, files, btn
	if files.W <= 12 {
		d.t.Steps[2].Target = cell.Rect{}
	}
	d.t.Advance(f.Now)
	d.t.Draw(f, r)
}
