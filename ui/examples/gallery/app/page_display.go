package app

import (
	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
)

func init() {
	register(Page{Name: "display", Order: 3, New: newDisplayDemo})
}

func newDisplayDemo() Demo {
	d := &formsDemo{}
	addAlerts(d)
	d.ring.set(0)
	return d
}

func addAlerts(d *formsDemo) {
	alerts := []*kit.Alert{
		{Tone: ui.Info, Title: "Heads up", Body: "Agents keep running when you close the window."},
		{Tone: ui.Warning, Title: "Disk almost full", Body: "Scrollback stops at 90 percent. Free some space to keep it."},
		{ID: hit.Key("gallery.alert.error"), Tone: ui.Danger, Title: "The daemon stopped",
			Body: "Sessions are safe on disk. Run tuios to start it again."},
	}
	shown := true
	d.add(panel{title: "Alert", note: "click × to close", rows: func(w int) int {
		n := 0
		for i, a := range alerts {
			if i == 2 && !shown {
				n += 1
				continue
			}
			n += a.Height(w) + 1
		}
		return n - 1
	},
		draw: func(f *ui.Frame, r cell.Rect) {
			y := r.Y
			for i, a := range alerts {
				if i == 2 && !shown {
					f.TextCut(r.X, y, "Press enter to show the alert again.", f.Style(ui.TextFaint, 0), r.W)
					break
				}
				a.Draw(f, cell.Rect{X: r.X, Y: y, W: r.W, H: a.Height(r.W)})
				y += a.Height(r.W) + 1
			}
		}},
		func(ev ui.Event) ui.Action {
			if shown {
				if a := alerts[2].Update(ev); a.Kind == ui.Dismiss {
					shown = false
					return ui.Action{Kind: ui.Handled}
				}
				return ui.Action{}
			}
			if ev.Is("enter") {
				shown = true
				return ui.Action{Kind: ui.Handled}
			}
			return ui.Action{}
		},
		func(bool) {})
}
