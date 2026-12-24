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
	register(Page{Name: "dialog", Order: 10, New: newDialogDemo})
	register(Page{Name: "menu", Order: 11, New: newMenuDemo})
	register(Page{Name: "palette", Order: 12, New: newPaletteDemo})
	register(Page{Name: "toasts", Order: 13, New: newToastsDemo})
}

var (
	ovRun     = ui.DefineSlot("gallery.run", ui.Spec{Bg: ui.Fill, Fg: ui.Ink})
	ovOk      = ui.DefineSlot("gallery.ok", ui.Spec{Bg: ui.Fill, Fg: ui.Mark, Tone: ui.Success})
	ovBad     = ui.DefineSlot("gallery.bad", ui.Spec{Bg: ui.Fill, Fg: ui.Mark, Tone: ui.Danger})
	ovBusy    = ui.DefineSlot("gallery.busy", ui.Spec{Bg: ui.Fill, Fg: ui.Mark, Tone: ui.Info})
	ovLabel   = ui.DefineSlot("gallery.label", ui.Spec{Bg: ui.Rest, Fg: ui.Muted})
	openedAt  = ShotTime.Add(-time.Second)
	runRows   = [][3]string{{"e2e/tui", "main", "passed"}, {"unit", "fix/focus-ring", "passed"}, {"lint", "feat/kit-tokens", "running"}, {"bench", "perf/cell-encode", "passed"}, {"e2e/tui", "fix/palette-hover", "failed"}, {"size", "main", "passed"}, {"unit", "fix/header-focus-ring-when-pane-closes", "passed"}}
	fileRows  = []string{"ui", "  kit", "    list.go", "    palette.go", "    dialog.go", "    old_menu.go", "  token", "cell", "go.mod"}
	fileMarks = map[int]string{3: "M", 4: "A", 5: "D"}
)

func backdrop(f *ui.Frame, r cell.Rect) (runs, files cell.Rect) {
	lw := min(64, r.W*55/100)
	runs = cell.Rect{X: r.X + 2, Y: r.Y, W: lw, H: min(r.H, 3+len(runRows)+1)}
	files = cell.Rect{X: runs.X + lw + 2, Y: runs.Y, W: r.X + r.W - 2 - (runs.X + lw + 2), H: min(r.H, 3+len(fileRows)+1)}
	prev := kit.Card(f, runs, token.Surface)
	f.Text(runs.X+2, runs.Y+1, "Recent runs", f.Style(ui.TextStrong, 0), 30)
	f.TextR(runs.X+runs.W-2, runs.Y+1, "7 today", f.Style(ui.TextFaint, 0))
	for i, rr := range runRows {
		y := runs.Y + 3 + i
		var st token.State
		if i == 2 {
			st = token.Selected
		}
		f.Fill(cell.Rect{X: runs.X + 1, Y: y, W: runs.W - 2, H: 1}, f.Style(ovRun, st))
		tone := ovOk
		switch rr[2] {
		case "failed":
			tone = ovBad
		case "running":
			tone = ovBusy
		}
		f.Text(runs.X+2, y, rr[0], f.Style(ovRun, st), 10)
		f.TextCut(runs.X+12, y, rr[1], f.Style(ui.TextMuted, st), runs.W-26)
		f.Set(runs.X+runs.W-12, y, '●', f.Style(tone, st))
		f.Text(runs.X+runs.W-10, y, rr[2], f.Style(ovRun, st), 8)
	}
	f.Restore(prev)
	if files.W > 12 {
		prev = kit.Card(f, files, token.Surface)
		f.Text(files.X+2, files.Y+1, "Files", f.Style(ui.TextStrong, 0), 20)
		for i, n := range fileRows {
			f.TextCut(files.X+2, files.Y+3+i, n, f.Style(ui.TextInk, 0), files.W-6)
			if m, ok := fileMarks[i]; ok {
				f.TextR(files.X+files.W-2, files.Y+3+i, m, f.Style(ui.TextMuted, 0))
			}
		}
		f.Restore(prev)
	}
	return runs, files
}

type dialogDemo struct {
	d    kit.Dialog
	name kit.Input
	sel  kit.Select
	now  time.Time
	held bool
}

func newDialogDemo() Demo {
	d := &dialogDemo{}
	d.name = kit.Input{ID: hit.Key("gallery.dialog.name"), Name: "name", Icon: '›'}
	d.name.SetValue("fix-focus-ring")
	d.sel = kit.Select{ID: hit.Key("gallery.model"), Options: []string{"opus", "sonnet", "haiku"}}
	d.d = kit.Dialog{
		ID:      hit.Key("gallery.dialog"),
		Title:   "Start an agent",
		Text:    "The agent runs in a new pane in this session.",
		BodyH:   7,
		Fields:  2,
		Actions: []kit.DialogButton{{Label: "Cancel"}, {Label: "Start agent", Kind: kit.Primary}},
		Default: 1,
		Hint:    "↵ start",
		Body:    d.body,
	}
	d.d.Open(openedAt)
	return d
}

func (d *dialogDemo) body(f *ui.Frame, r cell.Rect) {
	f.Text(r.X, r.Y, "Name", f.Style(ovLabel, 0), r.W)
	var st token.State
	if d.d.Focus == 0 {
		st = token.Focused
	}
	d.name.Draw(f, cell.Rect{X: r.X, Y: r.Y + 2, W: r.W, H: 1}, st)
	f.Text(r.X, r.Y+4, "Model", f.Style(ovLabel, 0), r.W)
	d.sel.Focused = d.d.Focus == 1
	d.sel.Draw(f, cell.Rect{X: r.X, Y: r.Y + 6, W: r.W, H: 1})
}

func (d *dialogDemo) Update(ev ui.Event) ui.Action {
	if !d.d.IsOpen() {
		if ev.Is("o") {
			d.d.Open(d.now)
			return ui.Action{Kind: ui.Handled}
		}
		return ui.Action{}
	}
	if d.d.Focus == 0 && !d.sel.IsOpen() && ev.Kind == ui.KeyEvent && !ev.Is("tab", "shift+tab", "esc", "enter") {
		if a := d.name.Update(ev); a.Used() {
			return ui.Action{Kind: ui.Handled}
		}
	}
	if d.sel.IsOpen() || (d.d.Focus == 1 && ev.Kind == ui.KeyEvent && !ev.Is("tab", "shift+tab", "esc")) {
		if a := d.sel.Update(ev); a.Used() {
			return ui.Action{Kind: ui.Handled}
		}
	}
	if ev.Kind == ui.MouseEvent {
		if ev.Mouse.Action == ui.Press {
			d.held = true
		} else if ev.Mouse.Action == ui.Release {
			d.held = false
		}
		if a := d.name.Update(ev); a.Used() {
			d.d.Focus = 0
			return ui.Action{Kind: ui.Handled}
		}
		if a := d.sel.Update(ev); a.Used() {
			return ui.Action{Kind: ui.Handled}
		}
		if ev.Mouse.Action == ui.Motion && !d.held {
			return ui.Action{}
		}
	}
	switch a := d.d.Update(ev); a.Kind {
	case ui.Activate, ui.Dismiss:
		d.d.Close(d.now)
		return ui.Action{Kind: ui.Handled}
	default:
		return a
	}
}

func (d *dialogDemo) Draw(f *ui.Frame, r cell.Rect) {
	d.now = f.Now
	backdrop(f, r)
	d.d.Draw(f, r)
	if d.d.Visible(f.Now) {
		d.sel.DrawMenu(f, r)
	}
}

type menuDemo struct {
	m   kit.Menu
	now time.Time
}

func newMenuDemo() Demo {
	sub := &kit.Menu{Items: []kit.MenuItem{{Label: "Copy the name"}, {Label: "Copy the path", Key: "p"}, {Label: "Copy as a link", Key: "l"}}}
	d := &menuDemo{m: kit.Menu{ID: hit.Key("gallery.menu"), Items: []kit.MenuItem{
		{Icon: 0xf15b, Label: "Open the file", Key: "↵"},
		{Icon: 0xf0c5, Label: "Copy", Sub: sub},
		{Icon: 0xf021, Label: "Show the changes", Key: "c"},
		{Separator: true},
		{Icon: 0xf126, Label: "Merge", Key: "m", Disabled: true},
		{Icon: 0xf1f8, Label: "Delete the file", Key: "d", Danger: true},
	}}}
	d.m.Open(openedAt)
	d.m.Cursor = 1
	d.m.Update(ui.Key("right"))
	return d
}

func (d *menuDemo) Update(ev ui.Event) ui.Action {
	if !d.m.IsOpen() {
		if ev.Is("o") || (ev.Kind == ui.MouseEvent && ev.Mouse.Action == ui.Press && ev.Mouse.Button == ui.Right) {
			if ev.Kind == ui.MouseEvent {
				d.m.Anchor = cell.Rect{X: ev.Mouse.X, Y: ev.Mouse.Y, W: 1, H: 1}
			}
			d.m.Open(d.now)
			d.m.Cursor = -1
			d.m.Move(1)
			return ui.Action{Kind: ui.Handled}
		}
		return ui.Action{}
	}
	if ev.Kind == ui.MouseEvent && ev.Mouse.Action == ui.Motion {
		prevCur := d.m.Cursor
		prevSub := d.m.SubOpen()
		prevSubCur := -1
		if prevSub != nil {
			prevSubCur = prevSub.Cursor
		}
		d.m.Update(ev)
		curSub := d.m.SubOpen()
		curSubCur := -1
		if curSub != nil {
			curSubCur = curSub.Cursor
		}
		if d.m.Cursor != prevCur || curSub != prevSub || curSubCur != prevSubCur {
			return ui.Action{Kind: ui.Handled}
		}
		return ui.Action{}
	}
	switch a := d.m.Update(ev); a.Kind {
	case ui.Activate, ui.Dismiss:
		d.m.Close(d.now)
		return ui.Action{Kind: ui.Handled}
	default:
		return a
	}
}

func (d *menuDemo) Draw(f *ui.Frame, r cell.Rect) {
	d.now = f.Now
	_, files := backdrop(f, r)
	if d.m.Anchor.Empty() {
		d.m.Anchor = cell.Rect{X: files.X + files.W - 8, Y: files.Y + 7, W: 1, H: 1}
	}
	d.m.Draw(f, r)
	if !d.m.IsOpen() {
		f.Text(r.X+4, r.Y+r.H-2, "Press o or click with the right button to open the menu.", f.Style(ui.TextFaint, 0), r.W-8)
	}
}

type paletteDemo struct {
	p   kit.Palette
	now time.Time
}

func newPaletteDemo() Demo {
	d := &paletteDemo{p: kit.Palette{ID: hit.Key("gallery.palette"), Placeholder: "Type a command", Groups: []string{"View", "Window", "Agents"}, Items: []kit.PaletteItem{
		{Icon: 0xf1fc, Label: "Pick a theme", Group: 0, Keys: []string{"prefix", "t"}},
		{Icon: 0xf04b, Label: "Preview the next theme", Group: 0, Keys: []string{"prefix", "]"}},
		{Icon: 0xf108, Label: "Follow the terminal theme", Group: 0, Toggle: true, On: true},
		{Icon: 0xf0e2, Label: "Reset the theme of this window", Group: 1},
		{Icon: 0xf0c5, Label: "Copy the theme of this window", Group: 1, Keys: []string{"prefix", "y"}},
		{Icon: 0xf0d0, Label: "Ask an agent to make a theme", Group: 2},
		{Icon: 0xf2d2, Label: "New window", Group: 1, Keys: []string{"prefix", "c"}},
		{Icon: 0xf00d, Label: "Close the window", Group: 1, Keys: []string{"prefix", "x"}},
		{Icon: 0xf0e7, Label: "Start an agent", Group: 2, Detail: "claude"},
		{Icon: 0xf0e8, Label: "Split the pane", Group: 1, Keys: []string{"prefix", "%"}},
		{Icon: 0xf06e, Label: "Show the agents", Group: 2, Keys: []string{"prefix", "i"}},
		{Icon: 0xf013, Label: "Open the settings", Group: 0, Keys: []string{"prefix", ","}},
	}, Recent: []int{8, 0}}}
	d.p.Open(openedAt)
	d.p.SetQuery("theme")
	return d
}

func (d *paletteDemo) Update(ev ui.Event) ui.Action {
	if !d.p.IsOpen() {
		if ev.Is("o") {
			d.p.SetQuery("")
			d.p.Open(d.now)
			return ui.Action{Kind: ui.Handled}
		}
		return ui.Action{}
	}
	if ev.Kind == ui.MouseEvent && ev.Mouse.Action == ui.Motion {
		return ui.Action{}
	}
	switch a := d.p.Update(ev); a.Kind {
	case ui.Activate, ui.Dismiss:
		d.p.Close(d.now)
		return ui.Action{Kind: ui.Handled}
	case ui.None:
		return a
	default:
		return ui.Action{Kind: ui.Handled}
	}
}

func (d *paletteDemo) Draw(f *ui.Frame, r cell.Rect) {
	d.now = f.Now
	backdrop(f, r)
	d.p.Draw(f, r)
}

type toastsDemo struct {
	t     kit.Toasts
	tip   kit.Tip
	at    cell.Rect
	now   time.Time
	n     int
	move  bool
	shown []shownToast
}

type shownToast struct {
	id    int
	until time.Time
}

func (d *toastsDemo) room() {
	live := d.shown[:0]
	for _, s := range d.shown {
		if s.until.IsZero() || d.now.Before(s.until) {
			live = append(live, s)
		}
	}
	d.shown = live
	for len(d.shown) >= kit.MaxToasts {
		d.t.Dismiss(d.now, d.shown[0].id)
		d.shown = d.shown[1:]
	}
}

var demoToasts = []kit.Toast{
	{Tone: ui.Success, Title: "Build passed", Body: "fix/focus-ring in 4m 12s"},
	{Tone: ui.Warning, Title: "Review needs you", Body: "Keep the hover?", Action: "Open", ActionKey: "o"},
	{Tone: ui.Danger, Title: "e2e/tui failed", Body: "palette hover, 3 tests", Action: "Show the log"},
	{Tone: ui.Info, Title: "Waiting in the queue"},
}

func newToastsDemo() Demo {
	d := &toastsDemo{t: kit.Toasts{ID: hit.Key("gallery.toasts")}}
	for i, t := range demoToasts[:kit.MaxToasts] {
		t.ID, t.For = i, -1
		d.t.Push(openedAt, t)
		d.shown = append(d.shown, shownToast{id: i})
	}
	d.n = kit.MaxToasts
	return d
}

func (d *toastsDemo) Update(ev ui.Event) ui.Action {
	if ev.Kind == ui.MouseEvent && ev.Mouse.Action == ui.Motion {
		var id hit.ID
		if !d.at.Intersect(cell.Rect{X: ev.Mouse.X, Y: ev.Mouse.Y, W: 1, H: 1}).Empty() {
			id = 1
		}
		prevTarget := d.tip.Target()
		firstMove := !d.move
		d.move = true
		d.tip.Point(d.now, id, ev.Mouse.X, ev.Mouse.Y)
		a := d.t.Update(ev)
		if firstMove || id != prevTarget || a.Used() {
			return ui.Action{Kind: ui.Handled}
		}
		return ui.Action{}
	}
	if ev.Is("n") {
		t := demoToasts[d.n%len(demoToasts)]
		t.ID = d.n
		d.n++
		d.room()
		d.t.Push(d.now, t)
		d.shown = append(d.shown, shownToast{id: t.ID, until: d.now.Add(5 * time.Second)})
		return ui.Action{Kind: ui.Handled}
	}
	switch a := d.t.Update(ev); a.Kind {
	case ui.Activate, ui.Dismiss:
		d.t.Dismiss(d.now, a.Index)
		for i, s := range d.shown {
			if s.id == a.Index {
				d.shown = append(d.shown[:i], d.shown[i+1:]...)
				break
			}
		}
		return ui.Action{Kind: ui.Handled}
	default:
		return a
	}
}

func (d *toastsDemo) Draw(f *ui.Frame, r cell.Rect) {
	d.now = f.Now
	runs, _ := backdrop(f, r)
	row := cell.Rect{X: runs.X + 12, Y: runs.Y + 9, W: runs.W - 26, H: 1}
	kit.Unfold(f, row, runRows[6][1])
	d.at = cell.Rect{X: runs.X + 2, Y: runs.Y + 1, W: 11, H: 1}
	if !d.move {
		d.tip.Point(openedAt, 1, d.at.X+3, d.at.Y)
	}
	d.tip.Draw(f, d.at, "Press n to add a toast.")
	d.t.Draw(f, r)
}
