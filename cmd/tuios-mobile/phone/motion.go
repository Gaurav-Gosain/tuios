package phone

import (
	"slices"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

// The moves of the app. Each time and each spring of a screen is one of these,
// so that things of one kind move alike. A spring turns around from where it is
// at the speed it has. When the device asks for less motion, MyGo goes to the
// end of a move at once, and what fades still fades.
var (
	// pressIn and pressOut are the answer to a touch: down at once, back with
	// a little life.
	pressIn  = ui.Animation{Duration: 70 * time.Millisecond, Ease: ui.EaseOut}
	pressOut = ui.Animation{Spring: ui.SpringOptions{Duration: 320 * time.Millisecond, Bounce: 0.25}}
	// sheetSpring moves what a finger throws: a sheet, a row that is swiped.
	sheetSpring = ui.Animation{Spring: ui.SpringOptions{Duration: 380 * time.Millisecond}}
	// overSpring brings in what stands over a page: a menu, a dialog, a notice.
	overSpring = ui.Animation{Spring: ui.SpringOptions{Duration: 250 * time.Millisecond, Bounce: 0.1}}
	// rowSpring moves rows and tabs to their new places.
	rowSpring = ui.Animation{Spring: ui.SpringOptions{Duration: 340 * time.Millisecond}}
	// paneTime moves and opens panes. It has no tail, as the text of a pane is
	// only sharp at rest.
	paneTime = ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut}
	// boardTime moves a page with the keyboard. The system says only where the
	// keyboard ends, so this is the time that it takes on a phone.
	boardTime = ui.Animation{Duration: 260 * time.Millisecond, Ease: ui.EaseOut}
	// pageSpring moves pages.
	pageSpring = ui.Animation{Spring: ui.SpringOptions{Duration: 400 * time.Millisecond}}
	// quick is a change of color or light.
	quick = ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut, NonMotion: true}
)

// outTime is how long a thing takes to go. It is shorter than the way in, as
// the person is done with it.
const outTime = 130 * time.Millisecond

var (
	overMove  = &ui.Transition{Animation: overSpring, Opacity: true, Pose: true, ExitDuration: outTime, ExitEase: ui.EaseOut}
	rowMove   = &ui.Transition{Animation: rowSpring, Opacity: true, ExitDuration: 200 * time.Millisecond, ExitEase: ui.EaseOut}
	orderMove = &ui.Transition{Animation: rowSpring, Opacity: true, Position: true, ExitDuration: 200 * time.Millisecond, ExitEase: ui.EaseOut}
	placeMove = &ui.Transition{Animation: paneTime, Position: true, Size: true, Opacity: true, Pose: true}
	colorMove = &ui.Transition{Animation: quick, Colors: true, Opacity: true}
)

// rises is for a notice: it comes up from the edge and goes back to it.
func rises() s.Attr {
	return s.Of(ui.Animate(overMove), s.Enter(s.Opacity(0), s.Y(24), s.Scale(0.96)), s.Exit(s.Opacity(0), s.Y(12)))
}

// grows is for a menu: it grows from the point or the button that opened it.
func grows() s.Attr {
	return s.Of(ui.Animate(overMove), s.Enter(s.Opacity(0), s.Scale(0.93)), s.Exit(s.Opacity(0), s.Scale(0.93)))
}

// comesFrom is for a dialog: it comes a part of the way from the last touch,
// which is the button that opened it, to its place in the middle. Its ground
// fades it in, so it has no fade of its own.
func (a *App) comesFrom(size ui.Size) s.Attr {
	var dx, dy float32
	if at := a.touched; at != (ui.Point{}) {
		dx, dy = (at.X-size.Width/2)*0.16, (at.Y-size.Height/2)*0.16
	}
	return s.Of(ui.Animate(overMove), s.Enter(s.Scale(0.93), s.X(dx), s.Y(dy)), s.Exit(s.Opacity(0), s.Scale(0.96)))
}

// flows is for a row of a list that changes, and for a group of rows: a new one
// opens its place and one that goes closes it, and what is below goes along.
func flows() s.Attr { return flowsBy(rowMove) }

func flowsBy(move *ui.Transition) s.Attr {
	return s.Of(ui.Animate(move), s.Enter(s.Opacity(0), s.Collapse(true)), s.Exit(s.Opacity(0), s.Collapse(true)))
}

// head is an agent whose icon and name go from its row to the head of its page.
type head struct{ machine, session, window string }

func headOf(r Route) head { return head{r.Machine, r.Session, r.Window} }

// headPart is one of the things that go. ui.Transition.Match compares it.
type headPart struct {
	head
	part string
}

const (
	headIcon = "icon"
	headName = "name"
)

// goes is for the icon and the name of a row that opens the page of an agent.
// While they are on their way, the row does not show them.
func (a *App) goes(r Route, part string) s.Attr {
	at := headOf(r)
	return s.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: time.Millisecond}, Match: headPart{at, part}}),
		s.Opacity(func() float32 {
			if a.flight.Get() == at {
				return 0
			}
			return 1
		}))
}

// arrives is for the icon and the name in the head of that page. They come from
// the row while the page slides in, and stand on their own after it.
func (a *App) arrives(r Route, part string) s.Attr {
	at := headOf(r)
	fly := ui.Animate(&ui.Transition{Animation: pageSpring, Match: headPart{at, part}, Fly: true, ScaleContent: part == headIcon})
	return s.Dynamic(func() s.Attr {
		if a.flight.Get() == at {
			return fly
		}
		return s.Of()
	})
}

// opensHead opens the page of r. On a phone the row becomes the head of it.
func (a *App) opensHead(r Route) {
	if !a.isWide() {
		a.flight.Set(headOf(r))
		if a.landed != nil {
			a.landed()
		}
		a.landed = a.after(headTime, func() { a.flight.Set(head{}) })
	}
	a.Open(r, a.isWide())
}

// headTime is longer than pageSpring takes to rest.
const headTime = 600 * time.Millisecond

const (
	// breath is the time of one breath of the sign of an agent at work.
	breath = 2600 * time.Millisecond
	// beat is the time between two pictures of a sign that turns. A sign that
	// breathes changes less, and takes every second one.
	beat       = 50 * time.Millisecond
	breathBeat = 2 * beat
)

// beats paints a sign again at the next beat. The beats come from the clock and
// not from the sign, so that all signs of a screen share their pictures, however
// many there are and whenever each of them came.
func beats(p *ui.Painter, every time.Duration) {
	wait := every - p.Now().Sub(p.Now().Truncate(every))
	if wait < every/4 {
		wait += every
	}
	p.RepaintAfter(wait)
}

// breathes draws a dot that gets lighter and darker slowly. It paints only
// itself, and only while it is on the screen.
func breathes(size float32, color s.Color) ui.Element {
	return ui.Box().Style(s.Size(s.Px(size))).Draw(func(p *ui.Painter, r ui.Rect) {
		k := float32(1)
		if !p.ReduceMotion() {
			at := float32(p.Now().UnixMilli()%breath.Milliseconds()) / float32(breath.Milliseconds())
			k = 1 - 0.3*ui.Bounce(ui.EaseInOut)(at)
			beats(p, breathBeat)
		}
		p.Fill(r, color.Alpha(k), r.W/2)
	})
}

const (
	checkGrow  = 180 * time.Millisecond
	checkDraw  = 260 * time.Millisecond
	checkRests = 900 * time.Millisecond
	checkEnds  = 1100 * time.Millisecond
)

// checks draws the dot of an agent that finished at done: it gets larger, draws
// its check, and is a dot again. After that it paints nothing more.
func checks(size float32, under s.Color, done time.Time) ui.Element {
	box := 2*size + 8
	return ui.Box().Style(s.Position(s.Absolute), s.Left((size+4-box)/2), s.Top((size+4-box)/2), s.Size(s.Px(box))).Draw(func(p *ui.Painter, r ui.Rect) {
		at, x, y := max(0, p.Now().Sub(done)), r.X+r.W/2, r.Y+r.H/2
		dot := func(d float32, c s.Color) { p.Fill(ui.Rect{X: x - d/2, Y: y - d/2, W: d, H: d}, c, d/2) }
		if at >= checkEnds || p.ReduceMotion() {
			dot(size, tone.Ok)
			return
		}
		k := ui.EaseOut(min(1, float32(at)/float32(checkGrow)))
		if at > checkRests {
			k = 1 - ui.EaseInOut(float32(at-checkRests)/float32(checkEnds-checkRests))
		}
		d := size * (1 + 0.8*k)
		dot(d+4, under)
		dot(d, tone.Ok)
		if drawn := min(1, float32(at-checkGrow/2)/float32(checkDraw)); drawn > 0 {
			var path ui.Path
			path.MoveTo(x-0.23*d, y+0.02*d).LineTo(x-0.06*d, y+0.18*d).LineTo(x+0.24*d, y-0.16*d).Cap(ui.RoundCap).Join(ui.RoundJoin).Trim(0, drawn)
			p.StrokePath(&path, 0.13*d, under.Alpha(k))
		}
		p.AnimationFrame()
	})
}

// seenLamp is the state that the app showed last for an agent, and when the
// agent finished its work.
type seenLamp struct {
	last lamp
	done time.Time
}

// finished keeps the state of the agent at r, and returns when its work ended.
func (a *App) finished(r Route, now lamp) time.Time {
	x := a.lamps[r.key()]
	if x.last == lampWork && now == lampOk {
		x.done = ui.Current().Now()
	}
	x.last = now
	a.lamps[r.key()] = x
	return x.done
}

// waitsAfter is how long a machine may take before the screen shows a skeleton.
const waitsAfter = 200 * time.Millisecond

// waits stands in for what a machine still reads. An answer that comes at once
// shows nothing of it. name tells a screen reader what the app waits for, and
// tiles gives each row the place of an icon.
func waits(name string, tiles bool) {
	slow := ui.NewSignal(false)
	ui.OnCleanup(ui.Current().After(waitsAfter, func() { slow.Set(true) }))
	ui.Show(slow.Get, func() {
		ui.Box().Label(name).Role(ui.RoleStatus).Style(s.Width(s.Fill), s.Height(skeletonRow*float32(len(skeletonBars))), s.Shrink(1), s.MinHeight(0), s.Overflow(s.Clip),
			ui.Animate(colorMove), s.Enter(s.Opacity(0))).Draw(func(p *ui.Painter, r ui.Rect) { skeleton(p, r, tiles) })
	})
}

const skeletonRow = 64

var skeletonBars = [...][2]float32{{0.42, 0.78}, {0.55, 0.64}, {0.34, 0.86}, {0.48, 0.58}, {0.38, 0.72}}

func skeleton(p *ui.Painter, r ui.Rect, tiles bool) {
	k := float32(1)
	if !p.ReduceMotion() {
		at := float32(p.Now().UnixMilli()%breath.Milliseconds()) / float32(breath.Milliseconds())
		k = 1 - 0.4*ui.Bounce(ui.EaseInOut)(at)
		beats(p, breathBeat)
	}
	ink := tone.Fill2.Alpha(k)
	for i, wide := range skeletonBars {
		x, y := r.X, r.Y+float32(i)*skeletonRow+12
		if tiles {
			p.Fill(ui.Rect{X: x, Y: y, W: 40, H: 40}, ink, 12)
			x += 54
		}
		room := r.X + r.W - x
		p.Fill(ui.Rect{X: x, Y: y + 4, W: room * wide[0], H: 12}, ink, 6)
		p.Fill(ui.Rect{X: x, Y: y + 24, W: room * wide[1], H: 12}, ink, 6)
	}
}

// rolls is how a number changes: only the digits that change roll.
var rolls = ui.ContentTransition{Numeric: true, Animation: overSpring}

// order is the keys of a list. moved says that the last change only moved rows:
// then they glide. In other changes the rows follow the place that opens.
type order[K comparable] struct {
	keys  []K
	moved bool
}

// list shows rows that come, go and move with motion. A row whose words change
// stays where it is: only its content is made again. row gets the row as it is
// now, for a handler, and content draws it.
func list[T, K comparable](rows *ui.Memo[[]T], key func(T) K, row func(k K, now func() T, content func(func(T)))) {
	var before []K
	keys := ui.NewMemoFunc(func() order[K] {
		all := rows.Get()
		out := make([]K, len(all))
		for i, r := range all {
			out[i] = key(r)
		}
		moved := len(out) == len(before) && !slices.Equal(out, before) && !slices.ContainsFunc(out, func(k K) bool { return !slices.Contains(before, k) })
		before = out
		return order[K]{out, moved}
	}, func(x, y order[K]) bool { return slices.Equal(x.keys, y.keys) })
	ui.For(func() []K { return keys.Get().keys }, func(k K) K { return k }, func(k K) {
		var last T
		now := ui.NewMemo(func() T {
			for _, r := range rows.Get() {
				if key(r) == k {
					last = r
					break
				}
			}
			return last
		})
		column(s.Dynamic(func() s.Attr {
			if keys.Get().moved {
				return flowsBy(orderMove)
			}
			return flows()
		})).Children(func() {
			row(k, now.Peek, func(show func(T)) { ui.DynamicOn(now.Get, show) })
		})
	})
}
