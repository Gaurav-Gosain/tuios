package app

import (
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/layout"
	"tuios.dev/ui/motion"
	"tuios.dev/ui/token"
)

func init() {
	register(Page{Name: "motion", Order: -40, New: newMotionDemo, App: true, Icon: 0xf04b, Label: "Motion"})
}

var (
	mpTrack = ui.DefineSlot("gallery.motion.track", ui.Spec{Bg: ui.Fill, Fg: ui.Faint})
	mpDone  = ui.DefineSlot("gallery.motion.done", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Accent})
	mpDot   = ui.DefineSlot("gallery.motion.dot", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Accent, Attrs: cell.Bold})
	mpTick  = ui.DefineSlot("gallery.motion.tick", ui.Spec{Bg: ui.Fill, Fg: ui.Muted})
	mpBall  = ui.DefineSlot("gallery.motion.ball", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Info, Attrs: cell.Bold})
	mpTrail = ui.DefineSlot("gallery.motion.trail", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Info})
	mpAim   = ui.DefineSlot("gallery.motion.aim", ui.Spec{Bg: ui.Fill, Fg: ui.Faint})
)

var mpEases = []struct {
	name string
	ease motion.Ease
}{{"Linear", motion.Linear}, {"Out cubic", motion.OutCubic}, {"In-out cubic", motion.InOutCubic}, {"Exit", motion.Exit}}

var mpDurs = []struct {
	name  string
	label string
	d     time.Duration
}{
	{name: "Fast", label: "Fast " + motion.Fast.String(), d: motion.Fast},
	{name: "Base", label: "Base " + motion.Base.String(), d: motion.Base},
	{name: "Slow", label: "Slow " + motion.Slow.String(), d: motion.Slow},
}

var (
	mpRowItems = [2]layout.Item{{Min: 14, Max: 20, Grow: 1, Priority: 2}, {Min: 10, Grow: 1, Priority: 1}}
	mpColItems = [2]layout.Item{{Min: 40, Grow: 3, Priority: 2}, {Min: 26, Grow: 2, Priority: 1}}
)

const mpTrailN = 14

type motionDemo struct {
	m       *Model
	play    time.Time
	played  bool
	dur     int
	sx, sy  motion.Spring
	soft    bool
	trail   [mpTrailN][2]int
	trailN  int
	area    cell.Rect
	panel   motion.Presence
	cards   []cell.Rect
	rows    []cell.Rect
	cols    []cell.Rect
	bcols   []cell.Rect
	now     time.Time
	started bool
	level   kit.RadioGroup
}

func (d *motionDemo) attach(m *Model) { d.m = m }

func newMotionDemo() Demo {
	d := &motionDemo{dur: 2}
	d.panel = motion.NewPresence(motion.Slow)
	d.level = kit.RadioGroup{ID: hit.Key("gallery.motion.level"), Name: "motion level", Options: []kit.RadioOption{
		{Label: "Full", Help: "Moves, fades and springs."},
		{Label: "Basic", Help: "Fades only. Nothing moves."},
		{Label: "Off", Help: "Each end state shows at once."},
	}}
	return d
}

func (d *motionDemo) springs() motion.Spring {
	if d.soft {
		return motion.Soft
	}
	return motion.Snappy
}

func (d *motionDemo) aim(x, y int) {
	if d.area.Empty() {
		return
	}
	x = min(max(x, d.area.X), d.area.X+d.area.W-1)
	y = min(max(y, d.area.Y), d.area.Y+d.area.H-1)
	d.sx.Target, d.sy.Target = float64(x-d.area.X), float64(y-d.area.Y)
	d.sx.Update(d.now)
	d.sy.Update(d.now)
}

func (d *motionDemo) Update(ev ui.Event) ui.Action {
	if ev.Kind == ui.MouseEvent {
		m := ev.Mouse
		if m.Action == ui.Press && inRect(d.area, m.X, m.Y) {
			d.aim(m.X, m.Y)
			return ui.Action{Kind: ui.Handled}
		}
		if m.Action == ui.Press && len(d.cards) > 0 && inRect(d.cards[0], m.X, m.Y) {
			d.play = d.now
			return ui.Action{Kind: ui.Handled}
		}
		if a := d.level.Update(ev); a.Used() && d.m != nil {
			d.m.motion = motionLevels[max(d.level.Value, 0)]
			d.play = d.now
			return ui.Action{Kind: ui.Handled}
		}
		if m.Action == ui.Press && len(d.cards) > 1 && inRect(d.cards[1], m.X, m.Y) {
			d.toggle()
			return ui.Action{Kind: ui.Handled}
		}
		return ui.Action{}
	}
	switch {
	case ev.Is("space", "enter"):
		d.play = d.now
	case ev.Is("d"):
		d.dur = (d.dur + 1) % len(mpDurs)
		d.play = d.now
	case ev.Is("p"):
		d.toggle()
	case ev.Is("s"):
		d.soft = !d.soft
		k, c := d.springs().Stiffness, d.springs().Damping
		d.sx.Stiffness, d.sx.Damping, d.sy.Stiffness, d.sy.Damping = k, c, k, c
	case ev.Is("m"):
		if d.m != nil {
			for i, l := range motionLevels {
				if l == d.m.motion {
					d.m.motion = motionLevels[(i+1)%len(motionLevels)]
					break
				}
			}
			d.play = d.now
		}
	case ev.Is("left", "right", "up", "down"):
		step := map[string][2]int{"left": {-8, 0}, "right": {8, 0}, "up": {0, -3}, "down": {0, 3}}[ev.Key]
		d.aim(d.area.X+int(d.sx.Target)+step[0], d.area.Y+int(d.sy.Target)+step[1])
	default:
		return ui.Action{}
	}
	return ui.Action{Kind: ui.Handled}
}

func (d *motionDemo) toggle() {
	if d.panel.Shown(d.now) {
		d.panel.Hide(d.now)
	} else {
		d.panel.Show(d.now)
	}
}

func (d *motionDemo) Draw(f *ui.Frame, r cell.Rect) {
	d.now = f.Now
	if !d.played {
		d.played, d.play = true, f.Now
	}
	in := layout.Inset(r, 1, 2, 1, 2)
	if in.W < 40 || in.H < 12 {
		return
	}
	d.rows = layout.Column(in, 2, mpRowItems[:], d.rows)
	d.cards = d.cards[:0]
	top := layout.Row(d.rows[0], 2, mpColItems[:], d.cols)
	d.cards = append(d.cards, top[0], top[1])
	d.cols = top
	bottom := d.rows[1]
	var b0, b1 cell.Rect
	if !bottom.Empty() {
		d.bcols = layout.Row(bottom, 2, mpColItems[:], d.bcols)
		b0, b1 = d.bcols[0], d.bcols[1]
	}
	d.cards = append(d.cards, b0, b1)
	d.drawEasing(f, top[0])
	d.drawSpring(f, b0)
	d.drawPresence(f, top[1])
	d.drawLevel(f, b1)
}

func (d *motionDemo) drawEasing(f *ui.Frame, r cell.Rect) {
	if r.Empty() {
		return
	}
	dur := f.Motion.Dur(mpDurs[d.dur].d * 4)
	in, prev := chartCard(f, r, "Easing", "space plays · d changes the time")
	defer f.Restore(prev)
	t := 1.0
	if dur > 0 {
		t = min(float64(f.Now.Sub(d.play))/float64(dur), 1)
		if t < 1 {
			f.Wake(f.Now.Add(time.Second / 60))
		}
	}
	lw := 14
	tw := in.W - lw - 1
	for i, e := range mpEases {
		y := in.Y + 1 + i*3
		if y >= in.Y+in.H || tw < 10 {
			break
		}
		f.Text(in.X, y, e.name, f.Style(ui.TextStrong, 0), lw)
		for x := range tw {
			f.Set(in.X+lw+x, y, '─', f.Style(mpTrack, 0))
		}
		for k := 0; k <= 10; k++ {
			x := int(e.ease.At(float64(k)/10) * float64(tw-1))
			f.Set(in.X+lw+x, y+1, '╵', f.Style(mpTick, 0))
		}
		pos := int(e.ease.At(t) * float64(tw-1))
		for x := range pos {
			f.Set(in.X+lw+x, y, '━', f.Style(mpDone, 0))
		}
		f.Set(in.X+lw+pos, y, '●', f.Style(mpDot, 0))
	}
	ny := in.Y + 1 + len(mpEases)*3
	if ny < in.Y+in.H {
		x := in.X
		for i, dd := range mpDurs {
			tone := ui.Neutral
			if i == d.dur {
				tone = ui.Accent
			}
			x += kit.Badge(f, x, ny, dd.label, tone) + 1
		}
		f.TextCut(x+1, ny, "shown four times slower", f.Style(ui.TextFaint, 0), in.X+in.W-x-1)
	}
}

func (d *motionDemo) drawSpring(f *ui.Frame, r cell.Rect) {
	d.area = cell.Rect{}
	if r.Empty() {
		return
	}
	title := "Spring · Snappy"
	if d.soft {
		title = "Spring · Soft"
	}
	in, prev := chartCard(f, r, title, "click or arrows move the target · s changes the spring")
	defer f.Restore(prev)
	d.area = cell.Rect{X: in.X, Y: in.Y + 1, W: in.W, H: in.H - 1}
	if !d.started {
		d.started = true
		d.sx = motion.NewSpring(d.springs(), float64(d.area.W/4))
		d.sy = motion.NewSpring(d.springs(), float64(d.area.H/2))
		d.sx.Target, d.sy.Target = float64(d.area.W*3/4), float64(d.area.H/2)
	}
	f.Region(hit.Region{Rect: d.area, ID: hit.Key("gallery.motion.area"), Cursor: hit.CursorPointer})
	for y := d.area.Y; y < d.area.Y+d.area.H; y += 2 {
		for x := d.area.X; x < d.area.X+d.area.W; x += 4 {
			f.Set(x, y, '·', f.Style(mpAim, 0))
		}
	}
	if f.Motion == motion.Off {
		d.sx.Pos, d.sy.Pos, d.sx.Vel, d.sy.Vel = d.sx.Target, d.sy.Target, 0, 0
	}
	d.sx.Update(f.Now)
	d.sy.Update(f.Now)
	if t, ok := d.sx.Next(f.Now); ok {
		f.Wake(t)
	}
	if t, ok := d.sy.Next(f.Now); ok {
		f.Wake(t)
	}
	bx := d.area.X + min(max(int(d.sx.Pos+0.5), 0), d.area.W-1)
	by := d.area.Y + min(max(int(d.sy.Pos+0.5), 0), d.area.H-1)
	moving := !d.sx.Settled() || !d.sy.Settled()
	if moving {
		d.trail[d.trailN%mpTrailN] = [2]int{bx, by}
		d.trailN++
	} else if d.trailN > 0 {
		d.trailN = 0
	}
	for i := range min(d.trailN, mpTrailN) {
		p := d.trail[i]
		f.Set(p[0], p[1], '•', f.Style(mpTrail, 0))
	}
	tx, ty := d.area.X+int(d.sx.Target), d.area.Y+int(d.sy.Target)
	f.Set(tx, ty, '+', f.Style(mpAim, 0))
	f.Set(bx, by, '●', f.Style(mpBall, 0))
}

func (d *motionDemo) drawPresence(f *ui.Frame, r cell.Rect) {
	if r.Empty() {
		return
	}
	in, prev := chartCard(f, r, "Presence", "p shows and hides")
	defer f.Restore(prev)
	d.panel.Dur = f.Motion.Dur(motion.Slow)
	if t, ok := d.panel.Next(f.Now); ok {
		f.Wake(t)
	}
	v := d.panel.Value(f.Now)
	label := "Hidden"
	if d.panel.Shown(f.Now) {
		label = "Shown"
	}
	f.Text(in.X, in.Y, label, f.Style(ui.TextMuted, 0), in.W)
	kit.Progress(f, in.X+8, in.Y, in.W-8, v, ui.Accent)
	if !d.panel.Visible(f.Now) {
		f.TextCut(in.X, in.Y+3, "Press p or click here to show the panel.", f.Style(ui.TextFaint, 0), in.W)
		return
	}
	m := f.Motion.Mover(v)
	pw, ph := min(in.W-4, 34), min(in.H-5, 7)
	if ph < 3 {
		return
	}
	drop := 0
	if m.Pos < 0.5 {
		drop = 1
	}
	box := cell.Rect{X: in.X + (in.W-pw)/2, Y: in.Y + 3 + drop, W: pw, H: ph}
	var under ui.Layer
	if m.Alpha < 1 {
		under = f.Layer(cell.Rect{X: box.X, Y: box.Y - 1, W: box.W, H: box.H + 2})
	}
	pc := kit.Card(f, box, token.Overlay)
	f.Text(box.X+2, box.Y+1, "Your changes are saved", f.Style(ui.TextStrong, 0), box.W-4)
	f.TextCut(box.X+2, box.Y+2, "The panel fades in and rises a row.", f.Style(ui.TextMuted, 0), box.W-4)
	if box.H > 4 {
		kit.Button(f, box.X+2, box.Y+box.H-2, "Close", kit.Secondary, 0)
	}
	f.Restore(pc)
	if m.Alpha < 1 {
		f.Blend(under, m.Alpha)
	}
}

func (d *motionDemo) drawLevel(f *ui.Frame, r cell.Rect) {
	if r.Empty() {
		return
	}
	in, prev := chartCard(f, r, "Motion level", "m changes it for the whole gallery")
	defer f.Restore(prev)
	for i, l := range motionLevels {
		if l == f.Motion {
			d.level.Value = i
		}
	}
	d.level.Draw(f, cell.Rect{X: in.X, Y: in.Y + 1, W: in.W, H: in.H - 1})
}
