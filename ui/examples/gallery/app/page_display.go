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
	addSkeleton(d)
	addAvatars(d)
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

func addSkeleton(d *formsDemo) {
	loaded := false
	d.add(panel{title: "Skeleton", note: "space loads", rows: func(int) int { return 11 },
		draw: func(f *ui.Frame, r cell.Rect) {
			if loaded {
				f.TextCut(r.X, r.Y, "fix-focus-ring", f.Style(ui.TextStrong, 0), r.W)
				f.TextCut(r.X, r.Y+2, "Claude, 4 tools, 12 min", f.Style(ui.TextMuted, 0), r.W)
				f.TextCut(r.X, r.Y+4, "The focus ring now follows the pane", f.Style(ui.TextMuted, 0), r.W)
				f.TextCut(r.X, r.Y+6, "that has the keyboard.", f.Style(ui.TextMuted, 0), r.W)
				f.TextCut(r.X, r.Y+8, "Press space to show the skeleton again.", f.Style(ui.TextFaint, 0), r.W)
				return
			}
			kit.Skeleton(f, cell.Rect{X: r.X, Y: r.Y, W: min(18, r.W), H: 1})
			kit.Skeleton(f, cell.Rect{X: r.X, Y: r.Y + 2, W: min(26, r.W), H: 1})
			kit.Skeleton(f, cell.Rect{X: r.X, Y: r.Y + 4, W: r.W, H: 1})
			kit.Skeleton(f, cell.Rect{X: r.X, Y: r.Y + 6, W: r.W * 2 / 3, H: 1})
			kit.Skeleton(f, cell.Rect{X: r.X, Y: r.Y + 8, W: r.W, H: 3})
		}},
		func(ev ui.Event) ui.Action {
			if ev.Is("space") {
				loaded = !loaded
				return ui.Action{Kind: ui.Handled}
			}
			return ui.Action{}
		},
		func(bool) {})
}

func addAvatars(d *formsDemo) {
	people := []struct{ name, role string }{
		{"Ada Lovelace", "Owner"},
		{"grace-hopper", "Reviewer"},
		{"Linus", "Agent"},
		{"Margaret Hamilton", "Agent"},
	}
	d.add(panel{title: "Avatar", rows: func(int) int { return len(people)*2 - 1 + 2 },
		draw: func(f *ui.Frame, r cell.Rect) {
			for i, p := range people {
				y := r.Y + i*2
				w := kit.Avatar(f, r.X, y, p.name)
				f.TextCut(r.X+w+1, y, p.name, f.Style(ui.TextStrong, 0), r.W-w-12)
				f.TextR(r.X+r.W, y, p.role, f.Style(ui.TextMuted, 0))
			}
			y := r.Y + len(people)*2
			names := []string{"Ada Lovelace", "grace-hopper", "Linus", "Margaret Hamilton", "Ken", "Rob"}
			x := r.X + kit.AvatarGroup(f, r.X, y, names, 4)
			f.TextCut(x+2, y, "6 people", f.Style(ui.TextFaint, 0), r.X+r.W-x-2)
		}}, nil, nil)
}
