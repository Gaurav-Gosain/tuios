package phone

import (
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

const (
	// barFade is the soft edge of the text at a bar.
	barFade = 16
	// rowsUnderBars are the rows that the list draws under the bars.
	rowsUnderBars = 4
	// clearOfEdge keeps the list away from the safe area. A list that ends there
	// gets longer by that area after its first layout, and its end moves.
	clearOfEdge = 1
	// bigTile is the size of the icon of the agent, and smallTile the part of it
	// that stays while the person reads back.
	bigTile   = 36
	smallTile = 0.67
)

var barMove = ui.Animation{Duration: 220 * time.Millisecond, Ease: ui.EaseOut}

// talkBars lie over the ends of a conversation. The list goes under them from the
// top of the page to its end, with a room at each end that has the height of the
// large bars. While the person reads back, the bars get small. That moves only
// the bars: the list keeps its size, and no line of it moves.
type talkBars struct {
	// small goes from 0 for large bars to 1 for small ones.
	small *ui.Animated
	// head and foot are the heights of the large bars.
	head, foot *ui.Signal[float32]
	// name is the height of the line with the name, plan that of the plan under
	// it, and rows that of the messages that wait over the message box.
	name, plan, rows *ui.Signal[float32]
}

func newTalkBars(t *talk) *talkBars {
	n := func() *ui.Signal[float32] { return ui.NewSignal(float32(0)) }
	b := &talkBars{small: ui.NewAnimated(0, barMove), head: n(), foot: n(), name: n(), plan: n(), rows: n()}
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

// slides moves a part without a new layout.
func slides(by func() (x, y float32)) s.Attr {
	return s.Dynamic(func() s.Attr { return s.Translate(by()) })
}

// nameGone, headGone and footGone are how much lower the bars are now.
func (b *talkBars) nameGone() float32 { return b.small.Get() * max(0, b.name.Get()-touch) }

func (b *talkBars) headGone() float32 { return b.nameGone() + b.small.Get()*b.plan.Get() }

func (b *talkBars) footGone() float32 { return b.small.Get() * b.rows.Get() }

// fades is how much shows of a part that small bars do not have.
func (b *talkBars) fades() float32 { return max(0, 1-2*b.small.Get()) }

// room is the space at each end of the list.
func (b *talkBars) room() s.Edges {
	return s.Edges{Top: b.head.Get() + 8, Bottom: b.foot.Get() + 12}
}

// leaves holds a part that small bars do not have, and keeps its height in tall.
// It goes down by down while it fades.
func (b *talkBars) leaves(tall *ui.Signal[float32], down float32) ui.Element {
	hidden := func() bool { return b.fades() == 0 }
	var pressID uint64
	ui.Watch(hidden, func(_, _ bool) { pressID++ })
	el := column(s.NoShrink(true), s.Opacity(b.fades), slides(func() (float32, float32) {
		if down > 0 {
			return 0, b.small.Get() * down
		}
		return 0, -b.nameGone()
	})).IgnoreInput(hidden).AccessHidden(hidden).PressKey(func() uint64 { return pressID })
	size := el.Size()
	ui.Watch(func() float32 { return size.Get().Height }, func(h, _ float32) { tall.Set(h) })
	ui.OnCleanup(func() { tall.Set(0) })
	return el
}

// ground is the page behind a bar, with a soft edge to the text.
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

// between holds what stands in place of the messages, between the bars.
func (b *talkBars) between() ui.Element {
	return column(s.Grow(1), s.Basis(0), s.MinHeight(0), s.PaddingTop(b.head.Get), s.PaddingBottom(b.foot.Get))
}

// over holds what floats over the messages, between the bars.
func (b *talkBars) over() ui.Element {
	return ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(b.head.Get), s.Bottom(b.foot.Get))
}
