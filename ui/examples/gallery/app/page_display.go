package app

import (
	"strconv"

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
	addBreadcrumb(d)
	addPagination(d)
	addSteps(d)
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

func addBreadcrumb(d *formsDemo) {
	full := []string{"tuios", "sessions", "work", "agents", "fix-focus-ring"}
	bc := kit.Breadcrumb{ID: hit.Key("gallery.breadcrumb"), Name: "path", Items: full, At: len(full) - 1}
	narrow := kit.Breadcrumb{Items: full}
	d.add(panel{title: "Breadcrumb", note: "←→ move, ↵ opens", rows: func(int) int { return 5 },
		draw: func(f *ui.Frame, r cell.Rect) {
			bc.Draw(f, cell.Rect{X: r.X, Y: r.Y, W: r.W, H: 1})
			f.TextCut(r.X, r.Y+2, "Narrow:", f.Style(ui.TextFaint, 0), 8)
			narrow.Draw(f, cell.Rect{X: r.X + 8, Y: r.Y + 2, W: min(30, r.W-8), H: 1})
			f.TextCut(r.X, r.Y+4, "Press r to show the full path.", f.Style(ui.TextFaint, 0), r.W)
		}},
		func(ev ui.Event) ui.Action {
			if ev.Is("r") {
				bc.Items, bc.At = full, len(full)-1
				return ui.Action{Kind: ui.Handled}
			}
			a := bc.Update(ev)
			if a.Kind == ui.Activate {
				bc.Items = bc.Items[:a.Index+1]
				bc.At = a.Index
			}
			return a
		},
		func(on bool) { bc.Focused = on })
}

func addPagination(d *formsDemo) {
	pg := kit.Pagination{ID: hit.Key("gallery.pages"), Name: "runs page", Pages: 12, Page: 4}
	small := kit.Pagination{ID: hit.Key("gallery.pages.small"), Pages: 12, Page: 4}
	d.add(panel{title: "Pagination", note: "←→ page", rows: func(int) int { return 5 },
		draw: func(f *ui.Frame, r cell.Rect) {
			pg.Draw(f, cell.Rect{X: r.X, Y: r.Y, W: r.W, H: 1})
			small.Page = pg.Page
			f.TextCut(r.X, r.Y+2, "Narrow:", f.Style(ui.TextFaint, 0), 8)
			small.Draw(f, cell.Rect{X: r.X + 8, Y: r.Y + 2, W: 14, H: 1})
			from := pg.Page*10 + 1
			f.TextCut(r.X, r.Y+4, "Runs "+strconv.Itoa(from)+" to "+strconv.Itoa(min(from+9, 118))+" of 118.", f.Style(ui.TextMuted, 0), r.W)
		}},
		func(ev ui.Event) ui.Action {
			if a := small.Update(ev); a.Kind == ui.Change {
				pg.Page = a.Index
				return a
			}
			return pg.Update(ev)
		},
		func(on bool) { pg.Focused = on })
}

func addSteps(d *formsDemo) {
	items := []string{"Plan", "Build", "Review", "Land"}
	st := kit.Steps{ID: hit.Key("gallery.steps"), Name: "flow", Items: items, At: 1}
	small := kit.Steps{Items: items, At: 1}
	d.add(panel{title: "Steps", note: "←→ step", rows: func(int) int { return st.Height() + 2 },
		draw: func(f *ui.Frame, r cell.Rect) {
			st.Draw(f, cell.Rect{X: r.X, Y: r.Y, W: r.W, H: st.Height()})
			small.At = st.At
			f.TextCut(r.X, r.Y+3, "Narrow:", f.Style(ui.TextFaint, 0), 8)
			small.Draw(f, cell.Rect{X: r.X + 8, Y: r.Y + 3, W: min(24, r.W-8), H: 1})
		}},
		func(ev ui.Event) ui.Action {
			switch {
			case ev.Is("right", "l"):
				st.At = min(st.At+1, len(items))
			case ev.Is("left", "h"):
				st.At = max(st.At-1, 0)
			default:
				a := st.Update(ev)
				if a.Kind == ui.Select {
					st.At = a.Index
				}
				return a
			}
			return ui.Action{Kind: ui.Handled}
		},
		func(bool) {})
}
