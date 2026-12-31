package voiceui

import (
	"fmt"
	"time"
	"unicode/utf8"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/voice"
)

type Stage int

const (
	Starting Stage = iota
	Listening
	Finishing
)

type Frame struct {
	Meter Meter
	Text  voice.Text
	Stage Stage
	Held  bool
}

func (f Frame) state() string {
	switch f.Stage {
	case Starting:
		return "Starting"
	case Finishing:
		return "Checking words"
	}
	if f.Held {
		return "Release to finish"
	}
	return "Listening"
}

var Names = [...]string{"Shell", "Trace", "Tilly"}

type Screen struct {
	Recipient    string
	Design       int
	Value        *ui.Signal[Frame]
	Cancel, Stop func()
}

func (v Screen) View() {
	c := ui.Current()
	safe := c.SafeArea()
	d := drawing{design: v.Design, name: v.Recipient}
	root := ui.Box().Style(s.Size(s.Fill)).Modal()
	root.Children(func() {
		canvas := ui.Box().Style(s.Grow(1)).Role(ui.RoleStatus).Label(func() string {
			f := v.Value.Get()
			return v.Recipient + ". " + f.state() + ". Speech stays on this device. " + f.Text.String()
		})
		canvas.Draw(func(p *ui.Painter, r ui.Rect) {
			in := safe.Peek()
			d.draw(p, r, v.Value.Peek(), c.Theme().Dark, in.Top, in.Bottom)
		})
		ui.Watch(func() float32 { return c.Preferences().TextScale }, func(scale, was float32) { d.scale = scale; canvas.Repaint() })
		d.scale = c.Preferences().TextScale
		ui.Watch(v.Value.Get, func(f, prev Frame) { canvas.Repaint() })
		ui.Row().Style(s.Position(s.Absolute), s.Bottom(func() float32 { return safe.Get().Bottom + 24 }), s.Left(0), s.Right(0), s.Justify(s.Center), s.Align(s.Center), s.Gap(16)).Children(func() {
			control := func(label string, w float32, fn func()) ui.Element {
				return ui.ButtonBase().Label(label).OnClick(fn).Style(s.Width(w), s.Height(60), s.Radius(30), s.Pressed(s.Background(s.RGBA(128, 128, 128, .22))))
			}
			control("Cancel", 60, v.Cancel).Description("Discard this recording and keep the previous draft.")
			control("Finish dictation", 168, v.Stop).Description("Add the words to your draft.").Disabled(func() bool { return v.Value.Get().Stage != Listening })
		})
	})
}

type drawing struct {
	scale          float32
	design         int
	name           string
	stage          Stage
	since, changed time.Time
	prev, settled  int
	last           Meter
	clock          time.Time
}

func ease(t float32) float32 { t = min(1, max(0, t)); return t * t * (3 - 2*t) }

func (d *drawing) draw(p *ui.Painter, r ui.Rect, f Frame, dark bool, top, bottom float32) {
	bg, ink, accent := hex("#f7f7f3"), hex("#162139"), hex("#284bba")
	if d.design == 2 {
		bg, ink, accent = hex("#fff3d9"), hex("#272136"), hex("#7440aa")
	}
	if dark {
		bg, ink, accent = hex("#101426"), hex("#f3f6ff"), hex("#56ead2")
		if d.design == 2 {
			bg, accent = hex("#241c32"), hex("#ffcb58")
		}
	}
	p.Fill(r, bg, 0)
	now := p.Now()
	if f.Stage != d.stage {
		d.stage = f.Stage
		d.since = now
	}
	age := float32(now.Sub(d.since).Seconds())
	if d.settled != utf8.RuneCountInString(f.Text.Settled) {
		d.prev, d.settled = d.settled, utf8.RuneCountInString(f.Text.Settled)
		d.changed = now
	}
	settle := ease(float32(now.Sub(d.changed).Seconds()) * 5)
	fold := float32(0)
	if d.stage == Finishing {
		fold = ease(age * 2.8)
	}
	if p.ReduceMotion() {
		fold = 0
		settle = 1
	} else if settle < 1 || d.stage == Finishing && fold < 1 {
		p.AnimationFrame()
	}
	w, h := min(r.W, 540), r.H-top-bottom
	x, y := r.X+r.W/2, r.Y+top
	pad := min(25, w*.065)
	left, right := x-w/2+pad, x+w/2-pad
	quiet := ink.Mix(bg, .32)
	label := func(t string, c s.Color, x, y, size float32, weight int, align float32) {
		l := p.ShapeText(t, s.Of(s.FontSize(size), s.FontWeight(weight), s.SingleLine(true)), 0)
		p.Text(l, x-align*l.Width, y-l.Height/2, c)
	}
	scale := min(2, max(1, d.scale))
	small := min(scale, 1.35)
	head := y + max(23, min(44, h*.077))
	icon := pen{p, left + 15, head, 1}
	icon.rect(-15, -15, 30, 30, 10, ink)
	icon.line(-7, -5, -2, 0, 2, bg)
	icon.line(-2, 0, -7, 5, 2, bg)
	icon.line(1, 5, 7, 5, 2, bg)
	titleWidth := max(48, right-left-54-92*small)
	title := p.ShapeText(d.name, s.Of(s.FontSize(17*small), s.FontWeight(600), s.SingleLine(true), s.MaxLines(1)), titleWidth)
	p.Clip(ui.Rect{X: left + 41, Y: head - 20, W: titleWidth, H: 40}, 0, func() { p.Text(title, left+41, head-title.Height/2, ink) })
	label("On device", quiet, right, head, 14*small, 500, 1)
	lock := pen{p, right - 80*small, head, 1}
	p.Border(ui.Rect{X: lock.x - 3, Y: head - 7, W: 6, H: 9}, quiet, 1.5, 4)
	lock.rect(-5, -1, 10, 8, 2, quiet)
	status := y + max(66, min(h*.554, h-148-110*scale))
	cy := (head + status) / 2
	k := max(0, min((status-head-38)/297, (w-24)/330))
	meter := f.Meter
	if p.ReduceMotion() {
		meter = Meter{}
	} else {
		dt := float32(now.Sub(d.clock).Seconds())
		if dt > 0 && dt < .08 {
			moving := false
			for i, v := range meter.History {
				u := d.last.History[i]
				if v.Power-u.Power > .003 || u.Power-v.Power > .003 || v.Pitch-u.Pitch > .003 || u.Pitch-v.Pitch > .003 {
					moving = true
				}
				t := min(1, dt*22)
				meter.History[i] = sample{u.Power + (v.Power-u.Power)*t, u.Pitch + (v.Pitch-u.Pitch)*t}
			}
			if moving {
				p.AnimationFrame()
			}
		}
		d.last, d.clock = meter, now
	}
	art := pen{p, x, cy, k * (1 - .2*fold)}
	if art.k > .20 {
		switch d.design {
		case 1:
			art.trace(meter, dark)
		case 2:
			art.tilly(meter, dark)
		default:
			art.shell(meter, dark)
		}
	}
	sec := int(f.Meter.Seconds + .001)
	p.Fill(ui.Rect{X: left, Y: status - 4, W: 8, H: 8}, accent, 4)
	label(f.state(), accent, left+16, status, 15*small, 600, 0)
	label(fmt.Sprintf("%d:%02d", sec/60, sec%60), quiet, right, status, 15*small, 500, 1)
	text := f.Text.String()
	if text == "" && f.Stage == Listening {
		text = "Speak now"
	}
	size := min(30, max(19, w/15)) * scale
	l := p.ShapeText(text, s.Of(s.FontSize(size), s.FontWeight(500)), right-left)
	yy := status + 16*small
	end := y + h - 128
	p.Clip(ui.Rect{X: left, Y: yy - 3, W: right - left, H: max(1, end-yy+5)}, 0, func() {
		tx := left
		ty := yy
		if len(l.Lines) > 1 {
			for _, line := range l.Lines {
				ty = yy - (line.Baseline - l.Lines[0].Baseline)
				if ty+l.Height <= end {
					break
				}
			}
		}
		paint := func(rise float32, settling bool) {
			p.TextColored(l, tx, ty+rise, ink, func(i int) (s.Color, bool) {
				if (i >= d.prev && i < d.settled && settle < 1) != settling {
					return s.Transparent, true
				}
				if settling {
					return accent.Mix(ink, settle), true
				}
				if i >= d.settled {
					return accent, true
				}
				return ink, true
			})
		}
		paint(0, false)
		if settle < 1 {
			paint(2*(1-settle), true)
		}
	})
	by := y + h - 54
	z := pen{p, x - 92, by, 1}
	z.dot(0, 0, 30, ink.Mix(bg, .91))
	z.line(-7, -7, 7, 7, 2, ink)
	z.line(-7, 7, 7, -7, 2, ink)
	z.x = x + 38
	control := accent
	if f.Stage != Listening {
		control = ink.Mix(bg, .32)
	}
	z.rect(-84, -30, 168, 60, 30, control)
	z.rect(-40-32*(small-1), -8, 16, 16, 4, bg)
	label("Finish", bg, z.x+13, by, 18*small, 650, .5)
	hint := "Finish to edit your draft"
	if f.Held {
		hint = "Slide away to cancel"
	}
	if f.Stage == Starting {
		hint = "Loading speech files…"
	}
	if f.Stage == Finishing {
		hint = "Adding text to your draft…"
	}
	label(hint, quiet, x, by-52, 14*small, 500, .5)
}
