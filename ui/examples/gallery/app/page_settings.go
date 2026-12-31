package app

import (
	"strconv"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/layout"
	"tuios.dev/ui/token"
)

func init() {
	register(Page{Name: "settings", Order: -50, New: newSettingsDemo, App: true, Icon: 0xf013, Label: "Settings"})
}

var (
	setSection = ui.DefineSlot("gallery.settings.section", ui.Spec{Bg: ui.Fill, Fg: ui.Text})
	setSaved   = ui.DefineSlot("gallery.settings.saved", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Success})
)

type setRow struct {
	label, help string
	h           int
	update      func(ui.Event) ui.Action
	focus       func(bool)
	draw        func(f *ui.Frame, r cell.Rect, st token.State)
	sel         *kit.Select
}

type setGroup struct {
	name string
	icon rune
	rows []setRow
}

type settingsDemo struct {
	m       *Model
	groups  []setGroup
	group   int
	cur     int
	now     time.Time
	saved   time.Time
	nav     []cell.Rect
	rows    []cell.Rect
	cols    []cell.Rect
	menuCol cell.Rect

	name    kit.Input
	start   kit.Select
	lang    kit.Select
	theme   kit.Select
	depth   kit.ToggleGroup
	motionG kit.ToggleGroup
	density kit.ToggleGroup
	size    kit.NumberInput
	volume  kit.Slider
	quiet   kit.NumberInput
	digest  kit.RadioGroup
	flags   [6]bool
	cleared bool
}

const (
	flagRestore = iota
	flagAlerts
	flagSound
	flagUsage
	flagCrash
	flagBeta
)

func (d *settingsDemo) attach(m *Model) {
	d.m = m
	d.theme.Options = d.theme.Options[:0]
	for _, t := range themes {
		d.theme.Options = append(d.theme.Options, t.Name)
	}
	d.start.Options = d.start.Options[:0]
	for _, p := range pages {
		d.start.Options = append(d.start.Options, p.Title())
	}
	d.depth.Items = d.depth.Items[:0]
	for _, dp := range Depths {
		d.depth.Items = append(d.depth.Items, kit.ToggleItem{Label: dp.String()})
	}
}

func newSettingsDemo() Demo {
	d := &settingsDemo{}
	d.flags[flagRestore], d.flags[flagAlerts], d.flags[flagCrash] = true, true, true
	d.name = kit.Input{ID: hit.Key("gallery.set.name"), Placeholder: "Your name", Name: "display name", Icon: 0xf007}
	d.name.SetValue("Ada Kestrel")
	d.start = kit.Select{ID: hit.Key("gallery.set.start"), Name: "start page"}
	d.lang = kit.Select{ID: hit.Key("gallery.set.lang"), Name: "language", Value: 0,
		Options: []string{"English", "Deutsch", "Español", "Français", "日本語"}}
	d.theme = kit.Select{ID: hit.Key("gallery.set.theme"), Name: "theme"}
	d.depth = kit.ToggleGroup{ID: hit.Key("gallery.set.depth"), Name: "colour depth"}
	d.motionG = kit.ToggleGroup{ID: hit.Key("gallery.set.motion"), Name: "motion",
		Items: []kit.ToggleItem{{Label: "Full"}, {Label: "Basic"}, {Label: "Off"}}}
	d.density = kit.ToggleGroup{ID: hit.Key("gallery.set.density"), Name: "density", Value: 1,
		Items: []kit.ToggleItem{{Label: "Compact"}, {Label: "Cosy"}, {Label: "Roomy"}}}
	d.size = kit.NumberInput{ID: hit.Key("gallery.set.size"), Name: "font size", Value: 13, Min: 8, Max: 24, Unit: "pt"}
	d.volume = kit.Slider{ID: hit.Key("gallery.set.volume"), Name: "volume", Max: 100, Step: 5, Value: 40,
		Format: func(v float64) string { return strconv.Itoa(int(v)) + "%" }}
	d.quiet = kit.NumberInput{ID: hit.Key("gallery.set.quiet"), Name: "quiet hours", Value: 22, Min: 0, Max: 23, Unit: ":00"}
	d.digest = kit.RadioGroup{ID: hit.Key("gallery.set.digest"), Name: "digest", Value: 1, Options: []kit.RadioOption{
		{Label: "Every day"}, {Label: "Every week"}, {Label: "Never"}}}

	sw := func(i int, label string) func(*ui.Frame, cell.Rect, token.State) {
		return func(f *ui.Frame, r cell.Rect, st token.State) {
			label := "Off"
			if d.flags[i] {
				label = "On"
			}
			kit.Switch(f, r.X, r.Y, label, d.flags[i], st)
		}
	}
	flip := func(i int) func(ui.Event) ui.Action {
		return func(ev ui.Event) ui.Action {
			if ev.Is("space", "enter") || (ev.Kind == ui.MouseEvent && ev.Mouse.Action == ui.Press) {
				d.flags[i] = !d.flags[i]
				return ui.Action{Kind: ui.Change}
			}
			return ui.Action{}
		}
	}
	check := func(i int) func(*ui.Frame, cell.Rect, token.State) {
		return func(f *ui.Frame, r cell.Rect, st token.State) {
			kit.Checkbox(f, r.X, r.Y, "Allow", d.flags[i], st)
		}
	}
	none := func(bool) {}
	d.groups = []setGroup{
		{"General", 0xf0ad, []setRow{
			{label: "Display name", help: "Other people see this name.", h: 1, update: d.name.Update,
				focus: func(bool) {}, draw: func(f *ui.Frame, r cell.Rect, st token.State) { d.name.Draw(f, r, st) }},
			{label: "Start page", help: "The page that opens first.", update: d.start.Update, sel: &d.start,
				focus: func(on bool) { d.start.Focused = on }, draw: func(f *ui.Frame, r cell.Rect, _ token.State) { d.start.Draw(f, r) }},
			{label: "Language", help: "The language of menus and messages.", update: d.lang.Update, sel: &d.lang,
				focus: func(on bool) { d.lang.Focused = on }, draw: func(f *ui.Frame, r cell.Rect, _ token.State) { d.lang.Draw(f, r) }},
			{label: "Restore the last page", help: "Open the page you used last.", update: flip(flagRestore), focus: none, draw: sw(flagRestore, "")},
		}},
		{"Appearance", 0xf1fc, []setRow{
			{label: "Theme", help: "The colours of the whole gallery.", update: d.theme.Update, sel: &d.theme,
				focus: func(on bool) { d.theme.Focused = on }, draw: func(f *ui.Frame, r cell.Rect, _ token.State) { d.theme.Draw(f, r) }},
			{label: "Colour depth", help: "Fewer colours for older terminals.", update: d.depth.Update,
				focus: func(on bool) { d.depth.Focused = on }, draw: func(f *ui.Frame, r cell.Rect, _ token.State) { d.depth.Draw(f, r) }},
			{label: "Motion", help: "Basic keeps fades. Off stops all motion.", update: d.motionG.Update,
				focus: func(on bool) { d.motionG.Focused = on }, draw: func(f *ui.Frame, r cell.Rect, _ token.State) { d.motionG.Draw(f, r) }},
			{label: "Density", help: "The space between rows.", update: d.density.Update,
				focus: func(on bool) { d.density.Focused = on }, draw: func(f *ui.Frame, r cell.Rect, _ token.State) { d.density.Draw(f, r) }},
			{label: "Font size", help: "The size of text in the editor.", update: d.size.Update,
				focus: func(on bool) { d.size.Focused = on }, draw: func(f *ui.Frame, r cell.Rect, _ token.State) { d.size.Draw(f, r) }},
		}},
		{"Notifications", 0xf0f3, []setRow{
			{label: "Desktop alerts", help: "Show an alert when a task ends.", update: flip(flagAlerts), focus: none, draw: sw(flagAlerts, "")},
			{label: "Sound", help: "Play a sound with each alert.", update: flip(flagSound), focus: none, draw: sw(flagSound, "")},
			{label: "Volume", help: "The volume of alert sounds.", update: d.volume.Update,
				focus: func(on bool) { d.volume.Focused = on }, draw: func(f *ui.Frame, r cell.Rect, _ token.State) { d.volume.Draw(f, r) }},
			{label: "Quiet hours", help: "No alerts from this hour until 07:00.", update: d.quiet.Update,
				focus: func(on bool) { d.quiet.Focused = on }, draw: func(f *ui.Frame, r cell.Rect, _ token.State) { d.quiet.Draw(f, r) }},
			{label: "Email digest", help: "A summary of the alerts you missed.", h: 3, update: d.digest.Update,
				focus: func(on bool) { d.digest.Focused = on }, draw: func(f *ui.Frame, r cell.Rect, _ token.State) { d.digest.Draw(f, r) }},
		}},
		{"Privacy", 0xf023, []setRow{
			{label: "Usage data", help: "Send counts of the pages you open.", update: flip(flagUsage), focus: none, draw: check(flagUsage)},
			{label: "Crash reports", help: "Send a report when the app stops.", update: flip(flagCrash), focus: none, draw: check(flagCrash)},
			{label: "Early features", help: "Try features before they are done.", update: flip(flagBeta), focus: none, draw: check(flagBeta)},
			{label: "History", help: "Remove the pages and searches you used.", update: func(ev ui.Event) ui.Action {
				if ev.Is("space", "enter") || (ev.Kind == ui.MouseEvent && ev.Mouse.Action == ui.Press) {
					d.cleared = true
					return ui.Action{Kind: ui.Change}
				}
				return ui.Action{}
			}, focus: none, draw: func(f *ui.Frame, r cell.Rect, st token.State) {
				if d.cleared {
					kit.Badge(f, r.X, r.Y, "History is clear", ui.Success)
					return
				}
				kit.Button(f, r.X, r.Y, "Clear history", kit.Danger, st)
			}},
		}},
	}
	d.setFocus(0)
	return d
}

func (d *settingsDemo) rowsOf() []setRow { return d.groups[d.group].rows }

func (d *settingsDemo) setFocus(i int) {
	rows := d.rowsOf()
	d.cur = (i%len(rows) + len(rows)) % len(rows)
	for k, r := range rows {
		r.focus(k == d.cur)
	}
}

func (d *settingsDemo) setGroup(g int) {
	for _, r := range d.rowsOf() {
		r.focus(false)
	}
	d.group = (g%len(d.groups) + len(d.groups)) % len(d.groups)
	d.setFocus(0)
}

func (d *settingsDemo) open() *kit.Select {
	for _, r := range d.rowsOf() {
		if r.sel != nil && r.sel.IsOpen() {
			return r.sel
		}
	}
	return nil
}

func (d *settingsDemo) changed(a ui.Action) ui.Action {
	if a.Kind == ui.Change || a.Kind == ui.Cut {
		d.apply()
		d.saved = d.now
	}
	if a.Kind == ui.Copy || a.Kind == ui.Cut || a.Kind == ui.Paste {
		return a
	}
	if a.Used() {
		return ui.Action{Kind: ui.Handled}
	}
	return a
}

func (d *settingsDemo) apply() {
	if d.m == nil {
		return
	}
	if d.theme.Value != d.m.theme {
		d.m.theme, d.m.themeSet = d.theme.Value, true
	}
	d.m.depth = d.depth.Value
	d.m.motion = motionLevels[d.motionG.Value]
}

func (d *settingsDemo) sync() {
	if d.m == nil {
		return
	}
	d.theme.Value, d.depth.Value = d.m.theme, d.m.depth
	for i, l := range motionLevels {
		if l == d.m.motion {
			d.motionG.Value = i
		}
	}
	d.start.Value = max(d.start.Value, 0)
}

func (d *settingsDemo) Update(ev ui.Event) ui.Action {
	if s := d.open(); s != nil {
		return d.changed(s.Update(ev))
	}
	if d.group == 0 && d.cur == 0 && ev.Is("j", "k") {
		return d.changed(d.name.Update(ev))
	}
	if ev.Kind == ui.MouseEvent && ev.Mouse.Action == ui.Press {
		m := ev.Mouse
		for i, r := range d.nav {
			if inRect(r, m.X, m.Y) {
				d.setGroup(i)
				return ui.Action{Kind: ui.Handled}
			}
		}
		for i, r := range d.rows {
			if inRect(r, m.X, m.Y) {
				d.setFocus(i)
				return d.changed(d.rowsOf()[i].update(ev))
			}
		}
		return ui.Action{}
	}
	switch {
	case ev.Is("up", "k"):
		d.setFocus(d.cur - 1)
		return ui.Action{Kind: ui.Handled}
	case ev.Is("down", "j"):
		d.setFocus(d.cur + 1)
		return ui.Action{Kind: ui.Handled}
	case ev.Is("pgdown", "]"):
		d.setGroup(d.group + 1)
		return ui.Action{Kind: ui.Handled}
	case ev.Is("pgup", "["):
		d.setGroup(d.group - 1)
		return ui.Action{Kind: ui.Handled}
	}
	if ev.Kind == ui.MouseEvent {
		var out ui.Action
		for _, r := range d.rowsOf() {
			if a := r.update(ev); a.Used() {
				out = a
			}
		}
		return d.changed(out)
	}
	return d.changed(d.rowsOf()[d.cur].update(ev))
}

var setColItems = [2]layout.Item{{Min: 22, Max: 24, Priority: 1}, {Min: 40, Grow: 1, Priority: 2}}

func (d *settingsDemo) Draw(f *ui.Frame, r cell.Rect) {
	d.now = f.Now
	d.sync()
	in := layout.Inset(r, 1, 2, 1, 2)
	if in.W < 40 || in.H < 8 {
		return
	}
	d.cols = layout.Row(in, 2, setColItems[:], d.cols)
	d.drawNav(f, d.cols[0])
	d.drawGroup(f, d.cols[1])
	if s := d.open(); s != nil {
		s.DrawMenu(f, cell.Rect{X: d.menuCol.X - 1, Y: r.Y, W: d.menuCol.W + 2, H: r.H})
	}
	if until := d.saved.Add(2 * time.Second); f.Now.Before(until) {
		f.Wake(until)
	}
}

func (d *settingsDemo) drawNav(f *ui.Frame, r cell.Rect) {
	d.nav = d.nav[:0]
	if r.Empty() {
		return
	}
	in, prev := chartCard(f, r, "Settings", "")
	defer f.Restore(prev)
	for i, g := range d.groups {
		y := in.Y + i*2
		row := cell.Rect{X: r.X + 1, Y: y, W: r.W - 2, H: 1}
		d.nav = append(d.nav, row)
		var st token.State
		if i == d.group {
			st = token.Selected
		}
		id := hit.Key("gallery.set.nav").Sub(i)
		if f.Hovered(id) {
			st |= token.Hover
		}
		f.Fill(row, f.Style(setSection, st))
		f.Region(hit.Region{Rect: row, ID: id, Kind: hit.Row, Cursor: hit.CursorPointer, Index: i})
		f.Set(in.X, y, g.icon, f.Style(ui.TextMuted, st))
		f.Text(in.X+2, y, g.name, f.Style(setSection, st), in.W-2)
	}
	hy := in.Y + in.H - 2
	if hy > in.Y+len(d.groups)*2 {
		f.TextCut(in.X, hy, "[ ] change section", f.Style(ui.TextFaint, 0), in.W)
		f.TextCut(in.X, hy+1, "↑↓ move", f.Style(ui.TextFaint, 0), in.W)
	}
}

func (d *settingsDemo) drawGroup(f *ui.Frame, r cell.Rect) {
	g := d.groups[d.group]
	in, prev := chartCard(f, r, g.name, "")
	defer f.Restore(prev)
	if f.Now.Before(d.saved.Add(2 * time.Second)) {
		w := kit.BadgeWidth(f, "Saved")
		kit.Badge(f, r.X+r.W-2-w, r.Y+1, "Saved", ui.Success)
	}
	d.rows = d.rows[:0]
	lw := min(44, in.W/2)
	y := in.Y + 1
	for i, row := range g.rows {
		h := max(row.h, 1)
		box := cell.Rect{X: r.X + 1, Y: y - 1, W: r.W - 2, H: h + 2}
		if box.Y+box.H > in.Y+in.H+1 {
			d.rows = append(d.rows, cell.Rect{})
			continue
		}
		d.rows = append(d.rows, box)
		var st token.State
		if i == d.cur {
			st = token.Focused
			f.Fill(cell.Rect{X: r.X + 1, Y: y - 1, W: 1, H: h + 2}, f.Style(setSaved, token.Selected))
		}
		f.Text(in.X+1, y, row.label, f.Style(ui.TextStrong, 0), lw-2)
		f.TextCut(in.X+1, y+1, row.help, f.Style(ui.TextMuted, 0), lw-2)
		cw := min(in.W-lw-1, 48)
		d.menuCol = cell.Rect{X: in.X + lw, W: cw}
		row.draw(f, cell.Rect{X: in.X + lw, Y: y, W: cw, H: h}, st)
		y += max(h, 2) + 2
		if i < len(g.rows)-1 {
			kit.Separator(f, cell.Rect{X: in.X + 1, Y: y - 2, W: in.W - 2, H: 1})
		}
	}
}
