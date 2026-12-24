package app

import (
	"strconv"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/token"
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
	addPopover(d)
	addSheet(d)
	addAccordion(d)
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
	lastPage := -1
	summary := ""
	d.add(panel{title: "Pagination", note: "←→ page", rows: func(int) int { return 5 },
		draw: func(f *ui.Frame, r cell.Rect) {
			pg.Draw(f, cell.Rect{X: r.X, Y: r.Y, W: r.W, H: 1})
			small.Page = pg.Page
			f.TextCut(r.X, r.Y+2, "Narrow:", f.Style(ui.TextFaint, 0), 8)
			small.Draw(f, cell.Rect{X: r.X + 8, Y: r.Y + 2, W: 14, H: 1})
			if lastPage != pg.Page {
				lastPage = pg.Page
				from := pg.Page*10 + 1
				summary = "Runs " + strconv.Itoa(from) + " to " + strconv.Itoa(min(from+9, 118)) + " of 118."
			}
			f.TextCut(r.X, r.Y+4, summary, f.Style(ui.TextMuted, 0), r.W)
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

func addPopover(d *formsDemo) {
	pop := kit.Popover{ID: hit.Key("gallery.popover"), Gap: 1}
	var btn, copyAt cell.Rect
	copied := false
	focused := false
	d.add(panel{title: "Popover", note: "↵ opens", rows: func(int) int { return 3 },
		draw: func(f *ui.Frame, r cell.Rect) {
			f.TextCut(r.X, r.Y, "The card opens beside the button.", f.Style(ui.TextFaint, 0), r.W)
			btn = cell.Rect{X: r.X, Y: r.Y + 2, W: kit.ButtonWidth("Share"), H: 1}
			var st token.State
			if focused {
				st = token.Focused
			}
			kit.Button(f, btn.X, btn.Y, "Share", kit.Secondary, st)
			f.Region(hit.Region{Rect: btn, ID: hit.Key("gallery.popover.button"), Kind: hit.Button, Cursor: hit.CursorPointer})
			pop.Anchor = btn
		}},
		func(ev ui.Event) ui.Action {
			if pop.IsOpen() {
				if ev.Kind == ui.MouseEvent && ev.Mouse.Action == ui.Press && inRect(copyAt, ev.Mouse.X, ev.Mouse.Y) || ev.Is("enter") {
					copied = true
					return ui.Action{Kind: ui.Handled}
				}
				if ev.Kind == ui.MouseEvent && ev.Mouse.Action == ui.Press && inRect(btn, ev.Mouse.X, ev.Mouse.Y) {
					pop.Close(d.now)
					return ui.Action{Kind: ui.Handled}
				}
				return pop.Update(ev)
			}
			if ev.Is("enter", "space") || ev.Kind == ui.MouseEvent && ev.Mouse.Action == ui.Press && inRect(btn, ev.Mouse.X, ev.Mouse.Y) {
				copied = false
				pop.Open(d.now)
				return ui.Action{Kind: ui.Handled}
			}
			return ui.Action{}
		},
		func(on bool) {
			focused = on
			if !on && pop.IsOpen() {
				pop.Close(d.now)
			}
		})
	d.late = append(d.late, func(f *ui.Frame, bounds cell.Rect) {
		pop.Draw(f, bounds, 36, 6, func(f *ui.Frame, r cell.Rect) {
			f.TextCut(r.X, r.Y, "Share this session", f.Style(ui.TextStrong, 0), r.W)
			f.TextCut(r.X, r.Y+1, "People with the link can watch it.", f.Style(ui.TextMuted, 0), r.W)
			link := cell.Rect{X: r.X, Y: r.Y + 3, W: r.W - kit.ButtonWidth("Copy") - 1, H: 1}
			f.TextCut(link.X, link.Y, "tuios://work/fix-focus-ring", f.Style(ui.TextMuted, 0), link.W)
			copyAt = cell.Rect{X: link.X + link.W + 1, Y: link.Y, W: kit.ButtonWidth("Copy"), H: 1}
			kit.Button(f, copyAt.X, copyAt.Y, "Copy", kit.Primary, 0)
			if copied {
				f.TextCut(r.X, r.Y+5, "Copied the link.", f.Style(ui.TextFaint, 0), r.W)
			} else {
				f.TextCut(r.X, r.Y+5, "Press enter to copy. Esc closes.", f.Style(ui.TextFaint, 0), r.W)
			}
		})
	})
}

func inRect(r cell.Rect, x, y int) bool { return x >= r.X && y >= r.Y && x < r.X+r.W && y < r.Y+r.H }

func addSheet(d *formsDemo) {
	sh := kit.Sheet{ID: hit.Key("gallery.sheet"), Title: "Pane settings", Width: 46}
	theme := kit.RadioGroup{ID: hit.Key("gallery.sheet.theme"), Name: "theme", Value: 0, Focused: true, Options: []kit.RadioOption{
		{Label: "Follow the system", Help: "Light by day, dark by night"},
		{Label: "Dark"},
		{Label: "Light"},
	}}
	var btn cell.Rect
	focused := false
	modal := func(ev ui.Event) ui.Action {
		if a := theme.Update(ev); a.Used() {
			return a
		}
		a := sh.Update(ev)
		if a.Kind == ui.Dismiss {
			d.modal = nil
		}
		return a
	}
	open := func() {
		sh.Open(d.now)
		d.modal = modal
	}
	d.add(panel{title: "Sheet", note: "↵ opens", rows: func(int) int { return 3 },
		draw: func(f *ui.Frame, r cell.Rect) {
			f.TextCut(r.X, r.Y, "A panel opens at the right.", f.Style(ui.TextFaint, 0), r.W)
			btn = cell.Rect{X: r.X, Y: r.Y + 2, W: kit.ButtonWidth("Settings"), H: 1}
			var st token.State
			if focused {
				st = token.Focused
			}
			kit.Button(f, btn.X, btn.Y, "Settings", kit.Secondary, st)
			f.Region(hit.Region{Rect: btn, ID: hit.Key("gallery.sheet.button"), Kind: hit.Button, Cursor: hit.CursorPointer})
		}},
		func(ev ui.Event) ui.Action {
			if ev.Is("enter", "space") || ev.Kind == ui.MouseEvent && ev.Mouse.Action == ui.Press && inRect(btn, ev.Mouse.X, ev.Mouse.Y) {
				open()
				return ui.Action{Kind: ui.Handled}
			}
			return ui.Action{}
		},
		func(on bool) { focused = on })
	d.late = append(d.late, func(f *ui.Frame, bounds cell.Rect) {
		sh.Draw(f, bounds, func(f *ui.Frame, r cell.Rect) {
			f.TextCut(r.X, r.Y, "Theme", f.Style(ui.TextStrong, 0), r.W)
			theme.Draw(f, cell.Rect{X: r.X, Y: r.Y + 2, W: r.W, H: theme.Height(r.W)})
			y := r.Y + 3 + theme.Height(r.W)
			f.TextCut(r.X, y, "Changes apply to every pane at once.", f.Style(ui.TextMuted, 0), r.W)
			f.TextCut(r.X, r.Y+r.H-2, "Up and down pick. Esc closes.", f.Style(ui.TextFaint, 0), r.W)
		})
	})
}

func addAccordion(d *formsDemo) {
	acc := kit.Accordion{ID: hit.Key("gallery.accordion"), Name: "faq", Items: []kit.AccordionItem{
		{Title: "Do agents stop when I quit?", Body: "No. The daemon keeps every session and its agents. Attach again to see them."},
		{Title: "Can two people share one?", Body: "Yes. Send the session link. Each person gets a cursor and can type."},
		{Title: "Where are the files?", Body: "Config is in the config folder. Sessions and scrollback are in the state folder."},
	}}
	d.add(panel{title: "Accordion", note: "↑↓ move, ↵ opens", rows: func(w int) int { return acc.Height(w, d.now) - 1 },
		draw: func(f *ui.Frame, r cell.Rect) { acc.Draw(f, cell.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H + 1}) }},
		acc.Update,
		func(on bool) { acc.Focused = on })
}
