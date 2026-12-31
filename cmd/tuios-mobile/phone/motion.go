package phone

import (
	"slices"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

var (
	pressIn     = ui.Animation{Duration: 60 * time.Millisecond, Ease: ui.EaseOut}
	pressOut    = ui.Animation{Spring: ui.SpringOptions{Duration: 200 * time.Millisecond, Bounce: 0.06}}
	sheetSpring = ui.Animation{Spring: ui.SpringOptions{Duration: 280 * time.Millisecond}}
	overSpring  = ui.Animation{Spring: ui.SpringOptions{Duration: 200 * time.Millisecond}}
	rowSpring   = ui.Animation{Spring: ui.SpringOptions{Duration: 240 * time.Millisecond}}
	answerTime  = ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseInOut}
	paneTime    = ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut}
	boardTime   = ui.Animation{Duration: 260 * time.Millisecond, Ease: ui.EaseOut}
	headMove    = ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseInOut}
	pageSpring  = ui.Animation{Spring: ui.SpringOptions{Duration: 320 * time.Millisecond}}
	quick       = ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut, NonMotion: true}
)

const outTime = 120 * time.Millisecond

var (
	answerSwap = &ui.Transition{Animation: ui.Animation{Duration: 120 * time.Millisecond, Delay: 60 * time.Millisecond, Ease: ui.EaseOut}, ExitDuration: 60 * time.Millisecond, ExitDelay: -1, Opacity: true, Pose: true}
	overMove   = &ui.Transition{Animation: overSpring, Opacity: true, Pose: true, ExitDuration: outTime, ExitEase: ui.EaseOut}
	rowMove    = &ui.Transition{Animation: rowSpring, Opacity: true, ExitDuration: outTime, ExitEase: ui.EaseOut}
	orderMove  = &ui.Transition{Animation: rowSpring, Opacity: true, Position: true, ExitDuration: outTime, ExitEase: ui.EaseOut}
	placeMove  = &ui.Transition{Animation: paneTime, Position: true, Size: true, Opacity: true, Pose: true}
	colorMove  = &ui.Transition{Animation: quick, Colors: true, Opacity: true}
)

func rises() s.Attr {
	return s.Of(ui.Animate(overMove), s.Enter(s.Opacity(0), s.Y(12)), s.Exit(s.Opacity(0), s.Y(6)))
}

func dimBehind(motion ui.Animation) s.Attr {
	clear := s.Of(s.Background(s.Transparent), s.Opacity(1))
	return s.Of(ui.Animate(&ui.Transition{Animation: motion, Colors: true}), s.Enter(clear), s.Exit(clear))
}

func grows() s.Attr {
	return s.Of(ui.Animate(overMove), s.Enter(s.Scale(0.98)), s.Exit(s.Scale(0.98)))
}

func (a *App) comesFrom(size ui.Size) s.Attr {
	var dx, dy float32
	if at := a.touched; at != (ui.Point{}) {
		shift := func(v float32) float32 { return min(12, max(-12, v*0.06)) }
		dx, dy = shift(at.X-size.Width/2), shift(at.Y-size.Height/2)
	}
	return s.Of(ui.Animate(overMove), s.Enter(s.Scale(0.98), s.X(dx), s.Y(dy)), s.Exit(s.Scale(0.98)))
}

func flows() s.Attr { return flowsBy(rowMove) }

func flowsBy(move *ui.Transition) s.Attr {
	return s.Of(ui.Animate(move), s.Enter(s.Opacity(0), s.Collapse(true)), s.Exit(s.Opacity(0), s.Collapse(true)))
}

type head struct{ machine, session, window string }

func headOf(r Route) head { return head{r.Machine, r.Session, r.Window} }

type headPart struct {
	head
	part string
}

const (
	headIcon = "icon"
	headName = "name"
)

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

func (a *App) arrives(r Route, part string) s.Attr {
	at := headOf(r)
	move := pageSpring
	if r.Kind == routeTalk {
		move = headMove
	}
	fly := ui.Animate(&ui.Transition{Animation: move, Match: headPart{at, part}, Fly: true, ScaleContent: part == headIcon})
	return s.Dynamic(func() s.Attr {
		if a.flight.Get() == at {
			return fly
		}
		return s.Of()
	})
}

func (a *App) opensHead(r Route) {
	if !a.isWide() && !ui.Current().Preferences().ReduceMotion {
		a.flight.Set(headOf(r))
		if a.landed != nil {
			a.landed()
		}
		duration := headTime
		if r.Kind == routeTalk {
			duration = headMove.Duration + 20*time.Millisecond
		}
		a.landed = a.after(duration, func() { a.flight.Set(head{}) })
	}
	a.Open(r, a.isWide())
}

const headTime = 600 * time.Millisecond

const (
	breath     = 2600 * time.Millisecond
	beat       = 50 * time.Millisecond
	breathBeat = 2 * beat
)

func beats(p *ui.Painter, every time.Duration) {
	wait := every - p.Now().Sub(p.Now().Truncate(every))
	if wait < every/4 {
		wait += every
	}
	p.RepaintAfter(wait)
}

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

type seenLamp struct {
	last lamp
	done time.Time
}

func (a *App) finished(r Route, now lamp) time.Time {
	x := a.lamps[r.key()]
	if x.last == lampWork && now == lampOk {
		x.done = ui.Current().Now()
	}
	x.last = now
	a.lamps[r.key()] = x
	return x.done
}

const waitsAfter = 200 * time.Millisecond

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

var rolls = ui.ContentTransition{Numeric: true, Animation: overSpring}

type order[K comparable] struct {
	keys  []K
	moved bool
}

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

func transientScroll(el ui.Element, horizontal bool) *ui.ScrollState {
	sc := ui.NewScrollState()
	trackTransient(el, sc, horizontal)
	return sc
}

func trackTransient(el ui.Element, sc *ui.ScrollState, horizontal bool) {
	el.TrackScroll(sc).Scrollbars(false)
	position := sc.Y
	if horizontal {
		position = sc.X
	}
	visible := ui.NewAnimated(0, quick)
	ui.Watch(position, func(now, prev float32) {
		if now == prev {
			return
		}
		visible.Jump(1)
		ui.OnCleanup(ui.Current().After(350*time.Millisecond, func() { visible.Set(0) }))
	})
	ui.Watch(visible.Get, func(alpha, prev float32) {
		if alpha == 0 || prev == 0 {
			el.Scrollbars(alpha > 0)
		}
		el.ScrollbarStyle(ui.ScrollbarStyle{ThumbWidth: 2, TrackWidth: 6, Thumb: tone.Text3.Alpha(0.65 * alpha), Flush: true})
	})
}

func (a *App) pageEdges(el ui.Element, sc *ui.ScrollState) {
	type edge struct {
		top, bottom bool
		ink         s.Color
	}
	ui.Watch(func() edge { return edge{sc.Y() > 1, sc.MaxY()-sc.Y() > 1, a.pageTone()} }, func(now, _ edge) {
		el.DrawOver(func(p *ui.Painter, box ui.Rect) {
			h := min(float32(12), box.H/4)
			if now.top {
				p.FillGradient(ui.Rect{X: box.X, Y: box.Y, W: box.W, H: h}, ui.LinearGradient{From: now.ink, To: now.ink.Alpha(0), Angle: 180}, 0)
			}
			if now.bottom {
				p.FillGradient(ui.Rect{X: box.X, Y: box.Y + box.H - h, W: box.W, H: h}, ui.LinearGradient{From: now.ink.Alpha(0), To: now.ink, Angle: 180}, 0)
			}
		})
	})
}
