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
	return s.Of(ui.Animate(overMove), s.Enter(s.Opacity(0.5), s.Scale(0.4)), s.Exit(s.Opacity(0), s.Scale(0.92)))
}

// comesFrom is for a dialog: it comes a part of the way from the last touch,
// which is the button that opened it, to its place in the middle. Its ground
// fades it in, so it has no fade of its own.
func (a *App) comesFrom(size ui.Size) s.Attr {
	var dx, dy float32
	if at := a.touched; at != (ui.Point{}) {
		dx, dy = (at.X-size.Width/2)*0.16, (at.Y-size.Height/2)*0.16
	}
	return s.Of(ui.Animate(overMove), s.Enter(s.Scale(0.8), s.X(dx), s.Y(dy)), s.Exit(s.Opacity(0), s.Scale(0.96)))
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
	// stepBack is how much smaller a page is under a sheet.
	stepBack = 0.045
	// breath is the time of one breath of the sign of an agent at work, and
	// breathRate the pictures a second that it needs.
	breath     = 2600 * time.Millisecond
	breathRate = 20
)

// breathes draws a dot that gets lighter and darker slowly. It paints only
// itself, and only while it is on the screen.
func breathes(size float32, color s.Color) ui.Element {
	return ui.Box().Style(s.Size(s.Px(size))).Draw(func(p *ui.Painter, r ui.Rect) {
		k := float32(1)
		if !p.ReduceMotion() {
			at := float32(p.Now().UnixMilli()%breath.Milliseconds()) / float32(breath.Milliseconds())
			k = 1 - 0.3*ui.Bounce(ui.EaseInOut)(at)
			p.AnimationFrameRate(breathRate)
		}
		p.Fill(r, color.Alpha(k), r.W/2)
	})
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
