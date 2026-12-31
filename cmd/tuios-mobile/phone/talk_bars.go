package phone

import (
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

const (
	barFade       = 16
	rowsUnderBars = 1
	clearOfEdge   = 1
	talkTopGap    = 8
	talkBottomGap = 12 - clearOfEdge
	bigTile       = 32
	compactHead   = 56
)

var barMove = ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut}

type talkBars struct {
	small, reveal    *ui.Animated
	head, foot       *ui.Signal[float32]
	name, plan, rows *ui.Signal[float32]
}

func newTalkBars(t *talk) *talkBars {
	n := func() *ui.Signal[float32] { return ui.NewSignal(float32(0)) }
	b := &talkBars{small: ui.NewAnimated(0, barMove), reveal: ui.NewAnimated(0, barMove), head: n(), foot: n(), name: n(), plan: n(), rows: n()}
	t.bars = b
	ui.Watch(t.reading.Get, func(on, _ bool) {
		to := float32(0)
		if on {
			to = 1
		}
		b.small.Set(to)
	})
	return b
}

func slides(by func() (x, y float32)) s.Attr {
	return s.Dynamic(func() s.Attr { return s.Translate(by()) })
}

func (b *talkBars) trim() float32 {
	return b.small.Get() * min(8, max(0, b.name.Get()-compactHead))
}

func (b *talkBars) headGone() float32 {
	return b.small.Get()*b.plan.Get() + b.trim()
}

func (b *talkBars) footGone() float32 { return b.small.Get() * b.rows.Get() }

func (b *talkBars) fades() float32 { return max(0, 1-2*b.small.Get()) }

func (b *talkBars) room() s.Edges {
	return s.Edges{Top: b.head.Get() + talkTopGap, Bottom: b.foot.Get() + talkBottomGap}
}

func (b *talkBars) leaves(tall *ui.Signal[float32], down float32) ui.Element {
	hidden := func() bool { return b.fades() == 0 }
	var pressID uint64
	ui.Watch(hidden, func(_, _ bool) { pressID++ })
	el := column(s.NoShrink(true), s.Opacity(b.fades), slides(func() (float32, float32) {
		if down > 0 {
			return 0, b.small.Get() * down
		}
		return 0, 0
	})).IgnoreInput(hidden).AccessHidden(hidden).PressKey(func() uint64 { return pressID })
	size := el.Size()
	ui.Watch(func() float32 { return size.Get().Height }, func(h, _ float32) { tall.Set(h) })
	ui.OnCleanup(func() { tall.Set(0) })
	return el
}

func (b *talkBars) ground(a *App, gone func() float32, top bool) {
	ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Bottom(0), slides(func() (float32, float32) { return 0, gone() })).Children(func() {
		ui.DynamicOn(a.pageTone, func(c s.Color) {
			ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Bottom(0), s.Background(c))
			edge, angle := s.Top(-barFade), float32(180)
			if top {
				edge, angle = s.Bottom(-barFade), 0
			}
			ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Left(0), s.Right(0), edge, s.Height(barFade), ui.GradientFill(ui.LinearGradient{From: c.Alpha(0), To: c, Angle: angle}))
		})
	})
}

func (b *talkBars) top(a *App, content func()) {
	bar := column(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.ZIndex(1)).PassThrough(true)
	bar.Children(func() {
		b.ground(a, func() float32 { return -b.headGone() }, true)
		content()
	})
	tallOf(bar, b.head)
}

func (b *talkBars) bottom(a *App, room func() float32, content func()) {
	bar := column(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.ZIndex(1), s.MaxHeight(func() s.Length { return s.Px(room()) })).PassThrough(true)
	bar.Children(func() {
		b.ground(a, b.footGone, false)
		content()
	})
	tallOf(bar, b.foot)
}

func (b *talkBars) between() ui.Element {
	return column(s.Grow(1), s.Basis(0), s.MinHeight(0), s.PaddingTop(b.head.Get), s.PaddingBottom(b.foot.Get))
}

func (b *talkBars) over() ui.Element {
	return ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(b.head.Get), s.Bottom(b.foot.Get))
}
